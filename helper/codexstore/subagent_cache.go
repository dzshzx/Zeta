package codexstore

import (
	"bufio"
	"bytes"
	"container/list"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/klauspost/compress/zstd"
)

const (
	subagentStateCacheMaxPaths         = 128
	subagentStateMaxCheckpointsPerPath = 4
	subagentAnchorBytes                = 512

	subagentZstCacheMaxEntries   = 32
	subagentZstCacheMaxBytes     = 32 * 1024 * 1024
	subagentZstCacheMaxItemBytes = 16 * 1024 * 1024
)

type subagentCacheMetrics struct {
	stateHits      atomic.Int64
	stateFullScans atomic.Int64
	stateSeedLines atomic.Int64
	zstHits        atomic.Int64
	zstMisses      atomic.Int64
	zstParseHits   atomic.Int64
}

var (
	defaultSubagentStateCache = newSubagentStateCache(subagentStateCacheMaxPaths)
	defaultSubagentZstCache   = newSubagentZstCache(subagentZstCacheMaxEntries, subagentZstCacheMaxBytes, subagentZstCacheMaxItemBytes)
	defaultSubagentMetrics    subagentCacheMetrics
)

// cloneSubagentState 生成仅保留跨块续读必需状态的 timelineBuilder 深拷贝快照：
// 不保留已输出的 Events/Owners，且清空所有 pendingView.result 指针，防止跨块修改已发送事件或产生并发数据竞争。
func (b *timelineBuilder) cloneSubagentState() *timelineBuilder {
	if b == nil {
		return nil
	}
	cp := *b
	if b.tl != nil {
		cp.tl = &Timeline{
			Model:      b.tl.Model,
			Effort:     b.tl.Effort,
			Speed:      b.tl.Speed,
			codexDir:   b.tl.codexDir,
			sessionID:  b.tl.sessionID,
			mainTokens: b.tl.mainTokens,
			openTurnID: b.tl.openTurnID,
			auth:       b.tl.auth,
		}
	}
	cp.threads = maps.Clone(b.threads)
	cp.pendingSubagent = maps.Clone(b.pendingSubagent)
	cp.items = b.items.cloneForSubagent()
	return &cp
}

func (s itemState) cloneForSubagent() itemState {
	cp := s
	if len(s.userImages) > 0 {
		cp.userImages = make([]transcript.Block, len(s.userImages))
		for i, blk := range s.userImages {
			cp.userImages[i] = cloneTranscriptBlock(blk)
		}
	} else {
		cp.userImages = nil
	}
	if len(s.calls) > 0 {
		cp.calls = make([]pendingCall, len(s.calls))
		for i, c := range s.calls {
			cp.calls[i] = c.cloneForSubagent()
		}
	} else {
		cp.calls = nil
	}
	cp.stepIDs = maps.Clone(s.stepIDs)
	cp.agentPaths = maps.Clone(s.agentPaths)
	return cp
}

func (c pendingCall) cloneForSubagent() pendingCall {
	cp := c
	cp.input = cloneAnyMap(c.input)
	if len(c.views) > 0 {
		cp.views = make([]pendingView, len(c.views))
		for i, v := range c.views {
			cp.views[i] = pendingView{id: v.id, result: nil}
		}
	} else {
		cp.views = nil
	}
	return cp
}

func cloneAnyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = cloneAnyValue(v)
	}
	return dst
}

func cloneAnyValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneAnyMap(x)
	case []any:
		if x == nil {
			return nil
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneAnyValue(item)
		}
		return out
	case []string:
		return slices.Clone(x)
	case []byte:
		return bytes.Clone(x)
	default:
		return v
	}
}

func cloneTranscriptBlock(blk transcript.Block) transcript.Block {
	if blk.Input != nil {
		blk.Input = bytes.Clone(blk.Input)
	}
	if len(blk.Content.Blocks) > 0 {
		blocks := make([]transcript.Block, len(blk.Content.Blocks))
		for i, child := range blk.Content.Blocks {
			blocks[i] = cloneTranscriptBlock(child)
		}
		blk.Content.Blocks = blocks
	}
	return blk
}

func cloneSubagentEvents(src []conv.SubagentEvent) []conv.SubagentEvent {
	if src == nil {
		return nil
	}
	out := make([]conv.SubagentEvent, len(src))
	for i, ev := range src {
		cp := ev
		if len(ev.Message.Content.Blocks) > 0 {
			blocks := make([]transcript.Block, len(ev.Message.Content.Blocks))
			for j, blk := range ev.Message.Content.Blocks {
				blocks[j] = cloneTranscriptBlock(blk)
			}
			cp.Message.Content.Blocks = blocks
		}
		if ev.ToolUseResult != nil {
			res := *ev.ToolUseResult
			if len(res.StructuredPatch) > 0 {
				res.StructuredPatch = slices.Clone(res.StructuredPatch)
				for j, raw := range res.StructuredPatch {
					res.StructuredPatch[j] = bytes.Clone(raw)
				}
			}
			cp.ToolUseResult = &res
		}
		out[i] = cp
	}
	return out
}

type subagentStateCheckpoint struct {
	stat       fsutil.FileStat
	line       int64
	offset     int64 // 仅普通 .jsonl 使用，一定对齐在 '\n' 之后
	headAnchor []byte
	tailAnchor []byte
	isZst      bool
	hasPrompt  bool
	builder    *timelineBuilder // 不可变深拷贝快照
}

type subagentPathEntry struct {
	path        string
	checkpoints []*subagentStateCheckpoint
}

type subagentStateCache struct {
	mu      sync.Mutex
	maxSize int
	order   *list.List
	byPath  map[string]*list.Element
}

func newSubagentStateCache(maxSize int) *subagentStateCache {
	return &subagentStateCache{
		maxSize: maxSize,
		order:   list.New(),
		byPath:  map[string]*list.Element{},
	}
}

func (c *subagentStateCache) clear() {
	c.mu.Lock()
	c.order.Init()
	clear(c.byPath)
	c.mu.Unlock()
}

func (c *subagentStateCache) len() int {
	c.mu.Lock()
	n := len(c.byPath)
	c.mu.Unlock()
	return n
}

func (c *subagentStateCache) lookupCandidates(cleanPath string, startLine int64) []*subagentStateCheckpoint {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem := c.byPath[cleanPath]
	if elem == nil {
		return nil
	}
	c.order.MoveToFront(elem)
	entry := elem.Value.(*subagentPathEntry)
	var out []*subagentStateCheckpoint
	for _, cp := range entry.checkpoints {
		if cp.line <= startLine {
			out = append(out, cp)
		}
	}
	slices.SortFunc(out, func(a, b *subagentStateCheckpoint) int {
		if a.line > b.line {
			return -1
		}
		if a.line < b.line {
			return 1
		}
		return 0
	})
	return out
}

func (c *subagentStateCache) invalidate(cleanPath string) {
	c.mu.Lock()
	if elem := c.byPath[cleanPath]; elem != nil {
		c.order.Remove(elem)
		delete(c.byPath, cleanPath)
	}
	c.mu.Unlock()
}

func (c *subagentStateCache) put(cleanPath string, cp *subagentStateCheckpoint, replaceLine int64, resetPath bool) {
	if cleanPath == "" || cp == nil || cp.builder == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	elem := c.byPath[cleanPath]
	if elem == nil {
		entry := &subagentPathEntry{
			path:        cleanPath,
			checkpoints: []*subagentStateCheckpoint{cp},
		}
		c.byPath[cleanPath] = c.order.PushFront(entry)
		for c.order.Len() > c.maxSize {
			back := c.order.Back()
			if back == nil {
				break
			}
			old := back.Value.(*subagentPathEntry)
			c.order.Remove(back)
			delete(c.byPath, old.path)
		}
		return
	}
	c.order.MoveToFront(elem)
	entry := elem.Value.(*subagentPathEntry)
	if !resetPath && len(entry.checkpoints) > 0 {
		first := entry.checkpoints[0]
		if !sameFileIdentity(first, cp) {
			resetPath = true
		}
	}
	if resetPath {
		entry.checkpoints = []*subagentStateCheckpoint{cp}
		return
	}
	kept := make([]*subagentStateCheckpoint, 0, len(entry.checkpoints)+1)
	for _, existing := range entry.checkpoints {
		if existing.line == cp.line || (replaceLine > 0 && existing.line == replaceLine) {
			continue
		}
		kept = append(kept, existing)
	}
	kept = append(kept, cp)
	if len(kept) > subagentStateMaxCheckpointsPerPath {
		kept = kept[len(kept)-subagentStateMaxCheckpointsPerPath:]
	}
	entry.checkpoints = kept
}

func sameFileIdentity(a, b *subagentStateCheckpoint) bool {
	if a.isZst != b.isZst {
		return false
	}
	if a.stat.Ino != 0 && b.stat.Ino != 0 && a.stat.Ino != b.stat.Ino {
		return false
	}
	n := min(len(a.headAnchor), len(b.headAnchor))
	if n > 0 && !bytes.Equal(a.headAnchor[:n], b.headAnchor[:n]) {
		return false
	}
	if a.isZst && a.stat != b.stat {
		return false
	}
	return true
}

func makeHeadAnchor(data []byte) []byte {
	n := min(len(data), subagentAnchorBytes)
	return bytes.Clone(data[:n])
}

func makeTailAnchor(data []byte) []byte {
	if len(data) <= subagentAnchorBytes {
		return bytes.Clone(data)
	}
	return bytes.Clone(data[len(data)-subagentAnchorBytes:])
}

func extendHeadAnchor(prev, appended []byte) []byte {
	if len(prev) >= subagentAnchorBytes || len(appended) == 0 {
		return prev
	}
	need := min(subagentAnchorBytes-len(prev), len(appended))
	out := make([]byte, len(prev)+need)
	copy(out, prev)
	copy(out[len(prev):], appended[:need])
	return out
}

func extendTailAnchor(prev, appended []byte) []byte {
	if len(appended) == 0 {
		return prev
	}
	if len(appended) >= subagentAnchorBytes {
		return bytes.Clone(appended[len(appended)-subagentAnchorBytes:])
	}
	keepPrev := min(len(prev), subagentAnchorBytes-len(appended))
	out := make([]byte, keepPrev+len(appended))
	copy(out, prev[len(prev)-keepPrev:])
	copy(out[keepPrev:], appended)
	return out
}

func readFileAnchors(f *os.File, size int64) (head, tail []byte, ok bool) {
	if size <= 0 {
		return nil, nil, true
	}
	headLen := int(min(size, subagentAnchorBytes))
	head = make([]byte, headLen)
	if _, err := f.ReadAt(head, 0); err != nil {
		return nil, nil, false
	}
	if size <= subagentAnchorBytes {
		return head, bytes.Clone(head), true
	}
	tail = make([]byte, subagentAnchorBytes)
	if _, err := f.ReadAt(tail, size-subagentAnchorBytes); err != nil {
		return nil, nil, false
	}
	return head, tail, true
}

func matchFileAnchor(f *os.File, off int64, want []byte) bool {
	if len(want) == 0 {
		return true
	}
	buf := make([]byte, len(want))
	if _, err := f.ReadAt(buf, off); err != nil {
		return false
	}
	return bytes.Equal(buf, want)
}

func matchFileAnchors(f *os.File, size int64, head, tail []byte) bool {
	if !matchFileAnchor(f, 0, head) {
		return false
	}
	if size > int64(len(head)) && len(tail) > 0 {
		if !matchFileAnchor(f, size-int64(len(tail)), tail) {
			return false
		}
	}
	return true
}

func validatePlainCheckpoint(path string, cp *subagentStateCheckpoint) (*os.File, fsutil.FileStat, bool) {
	if cp == nil || cp.isZst || cp.offset <= 0 {
		return nil, fsutil.FileStat{}, false
	}
	f, curStat, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, fsutil.FileStat{}, false
	}
	if !curStat.Exists || !curStat.Regular || curStat.Size < cp.offset {
		_ = f.Close()
		return nil, fsutil.FileStat{}, false
	}
	if cp.stat.Ino != 0 && curStat.Ino != cp.stat.Ino {
		_ = f.Close()
		return nil, fsutil.FileStat{}, false
	}
	if !matchFileAnchor(f, 0, cp.headAnchor) {
		_ = f.Close()
		return nil, fsutil.FileStat{}, false
	}
	if cp.offset > int64(len(cp.headAnchor)) && len(cp.tailAnchor) > 0 {
		if !matchFileAnchor(f, cp.offset-int64(len(cp.tailAnchor)), cp.tailAnchor) {
			_ = f.Close()
			return nil, fsutil.FileStat{}, false
		}
	}
	return f, curStat, true
}

func validateZstCheckpoint(path string, cp *subagentStateCheckpoint) (fsutil.FileStat, bool) {
	if cp == nil || !cp.isZst {
		return fsutil.FileStat{}, false
	}
	f, curStat, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return fsutil.FileStat{}, false
	}
	defer f.Close()
	if curStat != cp.stat {
		return fsutil.FileStat{}, false
	}
	if !matchFileAnchors(f, curStat.Size, cp.headAnchor, cp.tailAnchor) {
		return fsutil.FileStat{}, false
	}
	return curStat, true
}

type subagentSeedOutcome struct {
	builder     *timelineBuilder
	hasPrompt   bool
	stat        fsutil.FileStat
	offset      int64 // >= 0 表示普通 .jsonl 已对齐到 '\n' 后的精确偏移；-1 表示不写检查点
	headAnchor  []byte
	tailAnchor  []byte
	isZst       bool
	matchedLine int64
	invalidated bool
}

func seedSubagentState(cleanPath, codexDir, sid string, startLine int64) subagentSeedOutcome {
	isZst := strings.HasSuffix(cleanPath, ".zst")
	candidates := defaultSubagentStateCache.lookupCandidates(cleanPath, startLine)
	invalidated := false

	if isZst {
		for _, cp := range candidates {
			curStat, ok := validateZstCheckpoint(cleanPath, cp)
			if !ok {
				invalidated = true
				continue
			}
			if cp.line == startLine {
				defaultSubagentMetrics.stateHits.Add(1)
				return subagentSeedOutcome{
					builder:     cp.builder.cloneSubagentState(),
					hasPrompt:   cp.hasPrompt,
					stat:        curStat,
					offset:      -1,
					headAnchor:  cp.headAnchor,
					tailAnchor:  cp.tailAnchor,
					isZst:       true,
					matchedLine: cp.line,
					invalidated: invalidated,
				}
			}
		}
		if invalidated {
			defaultSubagentStateCache.invalidate(cleanPath)
		}
		return fullSeedZstSubagentState(cleanPath, codexDir, sid, startLine, invalidated)
	}

	for _, cp := range candidates {
		f, curStat, ok := validatePlainCheckpoint(cleanPath, cp)
		if !ok {
			invalidated = true
			continue
		}
		if cp.line == startLine {
			_ = f.Close()
			defaultSubagentMetrics.stateHits.Add(1)
			return subagentSeedOutcome{
				builder:     cp.builder.cloneSubagentState(),
				hasPrompt:   cp.hasPrompt,
				stat:        curStat,
				offset:      cp.offset,
				headAnchor:  cp.headAnchor,
				tailAnchor:  cp.tailAnchor,
				matchedLine: cp.line,
				invalidated: invalidated,
			}
		}
		// 部分命中：从 cp.offset 续扫 [cp.line, startLine) 之间的增量行，避免回退第 0 行。
		if _, err := f.Seek(cp.offset, io.SeekStart); err != nil {
			_ = f.Close()
			invalidated = true
			continue
		}
		defaultSubagentMetrics.stateHits.Add(1)
		b := cp.builder.cloneSubagentState()
		hasPrompt, endOff, head, tail, complete := scanPlainPrefix(f, b, cp.line, startLine, cp.offset, cp.headAnchor, cp.tailAnchor)
		_ = f.Close()
		clearPendingViewResults(b)
		if !complete {
			endOff = -1
		}
		return subagentSeedOutcome{
			builder:     b,
			hasPrompt:   cp.hasPrompt || hasPrompt,
			stat:        curStat,
			offset:      endOff,
			headAnchor:  head,
			tailAnchor:  tail,
			matchedLine: cp.line,
			invalidated: invalidated,
		}
	}

	if invalidated {
		defaultSubagentStateCache.invalidate(cleanPath)
	}
	return fullSeedPlainSubagentState(cleanPath, codexDir, sid, startLine, invalidated)
}

func scanPlainPrefix(
	f *os.File,
	b *timelineBuilder,
	fromLine, stopLine int64,
	startOffset int64,
	headAnchor, tailAnchor []byte,
) (hasPrompt bool, endOffset int64, head, tail []byte, complete bool) {
	br := bufio.NewReaderSize(f, 64*1024)
	curOffset := startOffset
	head, tail = headAnchor, tailAnchor
	scanned := fromLine
	allNewline := true
	for scanned < stopLine {
		raw, rerr := readBufferedLine(br)
		if rerr != nil {
			allNewline = false
			break
		}
		defaultSubagentMetrics.stateSeedLines.Add(1)
		curOffset += int64(len(raw))
		if len(raw) == 0 || raw[len(raw)-1] != '\n' {
			allNewline = false
		}
		head = extendHeadAnchor(head, raw)
		tail = extendTailAnchor(tail, raw)
		b.consumeRaw(raw, 0)
		scanned++
	}
	return slices.ContainsFunc(b.tl.Events, isUserPromptEvent), curOffset, head, tail, scanned == stopLine && allNewline
}

func readBufferedLine(br *bufio.Reader) ([]byte, error) {
	line, err := br.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(line) == 0 && err == io.EOF {
		return nil, io.EOF
	}
	return line, nil
}

func fullSeedPlainSubagentState(cleanPath, codexDir, sid string, stopLine int64, invalidated bool) subagentSeedOutcome {
	defaultSubagentMetrics.stateFullScans.Add(1)
	b := newSubagentTimelineBuilder(codexDir, sid)
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		return subagentSeedOutcome{builder: b, offset: -1, invalidated: invalidated}
	}
	defer f.Close()
	hasPrompt, endOff, head, tail, complete := scanPlainPrefix(f, b, 0, stopLine, 0, nil, nil)
	clearPendingViewResults(b)
	if !complete {
		endOff = -1
	}
	return subagentSeedOutcome{
		builder:     b,
		hasPrompt:   hasPrompt,
		stat:        curStat,
		offset:      endOff,
		headAnchor:  head,
		tailAnchor:  tail,
		invalidated: invalidated,
	}
}

func fullSeedZstSubagentState(cleanPath, codexDir, sid string, stopLine int64, invalidated bool) subagentSeedOutcome {
	defaultSubagentMetrics.stateFullScans.Add(1)
	b := newSubagentTimelineBuilder(codexDir, sid)
	raw, st, head, tail, err := readSubagentZstCached(cleanPath)
	if err != nil {
		return subagentSeedOutcome{builder: b, offset: -1, isZst: true, invalidated: invalidated}
	}
	data := raw
	for i := int64(0); i < stopLine && len(data) > 0; i++ {
		nl := bytes.IndexByte(data, '\n')
		var line []byte
		if nl >= 0 {
			line, data = data[:nl], data[nl+1:]
		} else {
			line, data = data, nil
		}
		defaultSubagentMetrics.stateSeedLines.Add(1)
		b.consumeRaw(line, 0)
	}
	hasPrompt := slices.ContainsFunc(b.tl.Events, isUserPromptEvent)
	clearPendingViewResults(b)
	return subagentSeedOutcome{
		builder:     b,
		hasPrompt:   hasPrompt,
		stat:        st,
		offset:      -1,
		headAnchor:  head,
		tailAnchor:  tail,
		isZst:       true,
		invalidated: invalidated,
	}
}

func newSubagentTimelineBuilder(codexDir, sid string) *timelineBuilder {
	return &timelineBuilder{
		tl:       &Timeline{codexDir: codexDir, sessionID: sid},
		codexDir: codexDir,
	}
}

func clearPendingViewResults(b *timelineBuilder) {
	for _, c := range b.items.calls {
		for i := range c.views {
			c.views[i].result = nil
		}
	}
}

type subagentZstEntry struct {
	path       string
	stat       fsutil.FileStat
	headAnchor []byte
	tailAnchor []byte
	raw        []byte
	parsed     bool
	events     []conv.SubagentEvent
	nextLine   int64
}

type subagentZstCache struct {
	mu           sync.Mutex
	maxEntries   int
	maxBytes     int64
	maxItemBytes int64
	totalBytes   int64
	order        *list.List
	byPath       map[string]*list.Element
}

func newSubagentZstCache(maxEntries int, maxBytes, maxItemBytes int64) *subagentZstCache {
	return &subagentZstCache{
		maxEntries:   maxEntries,
		maxBytes:     maxBytes,
		maxItemBytes: maxItemBytes,
		order:        list.New(),
		byPath:       map[string]*list.Element{},
	}
}

func (c *subagentZstCache) clear() {
	c.mu.Lock()
	c.order.Init()
	clear(c.byPath)
	c.totalBytes = 0
	c.mu.Unlock()
}

func (c *subagentZstCache) stats() (entries int, totalBytes int64) {
	c.mu.Lock()
	entries = len(c.byPath)
	totalBytes = c.totalBytes
	c.mu.Unlock()
	return entries, totalBytes
}

func (c *subagentZstCache) get(cleanPath string) *subagentZstEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem := c.byPath[cleanPath]
	if elem == nil {
		return nil
	}
	c.order.MoveToFront(elem)
	return elem.Value.(*subagentZstEntry)
}

func (c *subagentZstCache) put(entry *subagentZstEntry) {
	if entry == nil || entry.path == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if int64(len(entry.raw)) > c.maxItemBytes {
		if elem := c.byPath[entry.path]; elem != nil {
			old := elem.Value.(*subagentZstEntry)
			c.order.Remove(elem)
			delete(c.byPath, old.path)
			c.totalBytes -= int64(len(old.raw))
		}
		return
	}
	if elem := c.byPath[entry.path]; elem != nil {
		old := elem.Value.(*subagentZstEntry)
		c.totalBytes -= int64(len(old.raw))
		elem.Value = entry
		c.totalBytes += int64(len(entry.raw))
		c.order.MoveToFront(elem)
	} else {
		c.byPath[entry.path] = c.order.PushFront(entry)
		c.totalBytes += int64(len(entry.raw))
	}
	for c.order.Len() > c.maxEntries || (c.totalBytes > c.maxBytes && c.order.Len() > 1) {
		back := c.order.Back()
		if back == nil {
			break
		}
		old := back.Value.(*subagentZstEntry)
		c.order.Remove(back)
		delete(c.byPath, old.path)
		c.totalBytes -= int64(len(old.raw))
	}
}

func (c *subagentZstCache) lookupParsed(cleanPath string, data []byte) ([]conv.SubagentEvent, int64, bool) {
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		return nil, 0, false
	}
	defer f.Close()

	c.mu.Lock()
	elem := c.byPath[cleanPath]
	if elem == nil {
		c.mu.Unlock()
		return nil, 0, false
	}
	entry := elem.Value.(*subagentZstEntry)
	if entry.stat != curStat || !entry.parsed || len(entry.raw) != len(data) {
		c.mu.Unlock()
		return nil, 0, false
	}
	c.order.MoveToFront(elem)
	c.mu.Unlock()

	if !bytes.Equal(entry.raw, data) || !matchFileAnchors(f, curStat.Size, entry.headAnchor, entry.tailAnchor) {
		return nil, 0, false
	}
	defaultSubagentMetrics.zstParseHits.Add(1)
	return cloneSubagentEvents(entry.events), entry.nextLine, true
}

func (c *subagentZstCache) storeParsed(cleanPath string, data []byte, events []conv.SubagentEvent, nextLine int64) (fsutil.FileStat, []byte, []byte, bool) {
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		return fsutil.FileStat{}, nil, nil, false
	}
	defer f.Close()

	c.mu.Lock()
	elem := c.byPath[cleanPath]
	if elem == nil {
		c.mu.Unlock()
		return fsutil.FileStat{}, nil, nil, false
	}
	entry := elem.Value.(*subagentZstEntry)
	if entry.stat != curStat {
		c.mu.Unlock()
		return fsutil.FileStat{}, nil, nil, false
	}
	c.mu.Unlock()

	exact := bytes.Equal(entry.raw, data)
	prefix := !exact && bytes.HasPrefix(entry.raw, data)
	if (!exact && !prefix) || !matchFileAnchors(f, curStat.Size, entry.headAnchor, entry.tailAnchor) {
		return fsutil.FileStat{}, nil, nil, false
	}
	if exact {
		cloned := cloneSubagentEvents(events)
		c.mu.Lock()
		if cur := c.byPath[cleanPath]; cur != nil && cur.Value.(*subagentZstEntry) == entry {
			updated := *entry
			updated.parsed = true
			updated.events = cloned
			updated.nextLine = nextLine
			cur.Value = &updated
		}
		c.mu.Unlock()
	}
	return curStat, entry.headAnchor, entry.tailAnchor, prefix
}

func readSubagentZstCached(path string) (raw []byte, st fsutil.FileStat, head, tail []byte, err error) {
	cleanPath := filepath.Clean(path)
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		return nil, fsutil.FileStat{}, nil, nil, err
	}
	defer f.Close()

	if cached := defaultSubagentZstCache.get(cleanPath); cached != nil && cached.stat == curStat {
		if matchFileAnchors(f, curStat.Size, cached.headAnchor, cached.tailAnchor) {
			defaultSubagentMetrics.zstHits.Add(1)
			return bytes.Clone(cached.raw), curStat, cached.headAnchor, cached.tailAnchor, nil
		}
	}

	defaultSubagentMetrics.zstMisses.Add(1)
	head, tail, _ = readFileAnchors(f, curStat.Size)
	raw, err = decompressZstFile(f)
	if err != nil {
		return nil, fsutil.FileStat{}, nil, nil, err
	}
	defaultSubagentZstCache.put(&subagentZstEntry{
		path:       cleanPath,
		stat:       curStat,
		headAnchor: head,
		tailAnchor: tail,
		raw:        bytes.Clone(raw),
	})
	return raw, curStat, head, tail, nil
}

func decompressZstFile(f *os.File) ([]byte, error) {
	var dec *zstd.Decoder
	var err error
	if pooled, ok := zstdDecoderPool.Get().(*zstd.Decoder); ok && pooled != nil {
		if err = pooled.Reset(f); err != nil {
			pooled.Close()
			return nil, err
		}
		dec = pooled
	} else {
		dec, err = zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, err
		}
	}
	data, readErr := io.ReadAll(dec)
	if readErr != nil {
		dec.Close()
		return nil, readErr
	}
	if dec.Reset(nil) == nil {
		zstdDecoderPool.Put(dec)
	} else {
		dec.Close()
	}
	return data, nil
}
