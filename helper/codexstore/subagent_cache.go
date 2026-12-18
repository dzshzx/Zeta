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

// SubagentCacheStats 描述 Codex 子线程增量与 .zst 缓存的当前容量占用及命中计数快照。
type SubagentCacheStats struct {
	StatePaths     int
	ZstEntries     int
	ZstBytes       int64
	StateHits      int64
	StateFullScans int64
	StateSeedLines int64
	ZstHits        int64
	ZstMisses      int64
	ZstParseHits   int64
}

// SubagentCache 管理 Codex 子线程分段增量解析状态与 .jsonl.zst 解压/解析结果的有界内存缓存。
// 允许对 nil 接收者调用，此时退化为无缓存直读，不保留任何包级全局状态。
type SubagentCache struct {
	state   *subagentStateCache
	zst     *subagentZstCache
	metrics subagentCacheMetrics
}

// NewSubagentCache 构造一个独立生命周期的 Codex 子线程增量与 .zst 缓存实例。
func NewSubagentCache() *SubagentCache {
	return &SubagentCache{
		state: newSubagentStateCache(subagentStateCacheMaxPaths),
		zst:   newSubagentZstCache(subagentZstCacheMaxEntries, subagentZstCacheMaxBytes, subagentZstCacheMaxItemBytes),
	}
}

func (c *SubagentCache) hasState() bool { return c != nil && c.state != nil }
func (c *SubagentCache) hasZst() bool   { return c != nil && c.zst != nil }

// Clear 清空当前实例持有的所有增量解析检查点与 .zst 缓存条目。
func (c *SubagentCache) Clear() {
	if c == nil {
		return
	}
	if c.state != nil {
		c.state.clear()
	}
	if c.zst != nil {
		c.zst.clear()
	}
}

// Invalidate 从增量状态缓存与 .zst 缓存中移除指定 rollout 文件路径的条目。
func (c *SubagentCache) Invalidate(paths ...string) {
	if c == nil {
		return
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if c.state != nil {
			c.state.invalidate(clean)
		}
		if c.zst != nil {
			c.zst.invalidate(clean)
		}
	}
}

// HasEntries 报告当前缓存实例是否持有任意增量状态或 .zst 条目。
func (c *SubagentCache) HasEntries() bool {
	if c == nil {
		return false
	}
	if c.state != nil && c.state.len() > 0 {
		return true
	}
	if c.zst != nil {
		n, _ := c.zst.stats()
		return n > 0
	}
	return false
}

// CachedPaths 返回当前缓存中所有已登记的 rollout 文件路径快照（已去重）。
func (c *SubagentCache) CachedPaths() []string {
	if c == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	if c.state != nil {
		for _, p := range c.state.cachedPaths() {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	if c.zst != nil {
		for _, p := range c.zst.cachedPaths() {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// Stats 返回当前缓存的条目数、字节占用与累计命中指标快照。
func (c *SubagentCache) Stats() SubagentCacheStats {
	if c == nil {
		return SubagentCacheStats{}
	}
	var s SubagentCacheStats
	if c.state != nil {
		s.StatePaths = c.state.len()
	}
	if c.zst != nil {
		s.ZstEntries, s.ZstBytes = c.zst.stats()
	}
	s.StateHits = c.metrics.stateHits.Load()
	s.StateFullScans = c.metrics.stateFullScans.Load()
	s.StateSeedLines = c.metrics.stateSeedLines.Load()
	s.ZstHits = c.metrics.zstHits.Load()
	s.ZstMisses = c.metrics.zstMisses.Load()
	s.ZstParseHits = c.metrics.zstParseHits.Load()
	return s
}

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
	stat      fsutil.FileStat
	line      int64
	offset    int64 // 一定对齐在 '\n' 之后
	anchors   fsutil.FileAnchors
	hasPrompt bool
	builder   *timelineBuilder // 不可变深拷贝快照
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

func (c *subagentStateCache) cachedPaths() []string {
	c.mu.Lock()
	out := make([]string, 0, len(c.byPath))
	for p := range c.byPath {
		out = append(out, p)
	}
	c.mu.Unlock()
	return out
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
	if a.stat.Ino != 0 && b.stat.Ino != 0 && a.stat.Ino != b.stat.Ino {
		return false
	}
	return a.anchors.SameHeadPrefix(b.anchors)
}

func validatePlainCheckpoint(path string, cp *subagentStateCheckpoint) (*os.File, fsutil.FileStat, bool) {
	if cp == nil || cp.offset <= 0 {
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
	if !cp.anchors.Match(f, cp.offset) {
		_ = f.Close()
		return nil, fsutil.FileStat{}, false
	}
	return f, curStat, true
}

type subagentSeedOutcome struct {
	builder     *timelineBuilder
	hasPrompt   bool
	stat        fsutil.FileStat
	offset      int64 // >= 0 表示已对齐到 '\n' 后的精确偏移；-1 表示不写检查点
	anchors     fsutil.FileAnchors
	matchedLine int64
	invalidated bool
}

func (c *SubagentCache) seedSubagentState(cleanPath, codexDir, sid string, startLine int64) subagentSeedOutcome {
	if strings.HasSuffix(cleanPath, ".zst") {
		return c.fullSeedZstSubagentState(cleanPath, codexDir, sid, startLine)
	}
	if !c.hasState() {
		return c.fullSeedPlainSubagentState(cleanPath, codexDir, sid, startLine, false)
	}
	candidates := c.state.lookupCandidates(cleanPath, startLine)
	invalidated := false
	for _, cp := range candidates {
		f, curStat, ok := validatePlainCheckpoint(cleanPath, cp)
		if !ok {
			invalidated = true
			continue
		}
		if cp.line == startLine {
			_ = f.Close()
			c.metrics.stateHits.Add(1)
			return subagentSeedOutcome{
				builder:     cp.builder.cloneSubagentState(),
				hasPrompt:   cp.hasPrompt,
				stat:        curStat,
				offset:      cp.offset,
				anchors:     cp.anchors,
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
		c.metrics.stateHits.Add(1)
		b := cp.builder.cloneSubagentState()
		hasPrompt, endOff, anchors, complete := c.scanPlainPrefix(f, b, cp.line, startLine, cp.offset, cp.anchors)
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
			anchors:     anchors,
			matchedLine: cp.line,
			invalidated: invalidated,
		}
	}

	if invalidated {
		c.state.invalidate(cleanPath)
	}
	return c.fullSeedPlainSubagentState(cleanPath, codexDir, sid, startLine, invalidated)
}

func (c *SubagentCache) scanPlainPrefix(
	src io.Reader,
	b *timelineBuilder,
	fromLine, stopLine int64,
	startOffset int64,
	anchors fsutil.FileAnchors,
) (hasPrompt bool, endOffset int64, nextAnchors fsutil.FileAnchors, complete bool) {
	br := bufio.NewReaderSize(src, 64*1024)
	curOffset := startOffset
	nextAnchors = anchors
	scanned := fromLine
	allNewline := true
	for scanned < stopLine {
		raw, rerr := readBufferedLine(br)
		if rerr != nil {
			allNewline = false
			break
		}
		if c != nil {
			c.metrics.stateSeedLines.Add(1)
		}
		curOffset += int64(len(raw))
		if len(raw) == 0 || raw[len(raw)-1] != '\n' {
			allNewline = false
		}
		nextAnchors = nextAnchors.Extend(raw, subagentAnchorBytes)
		b.consumeRaw(raw, 0)
		if !hasPrompt && slices.ContainsFunc(b.tl.Events, isUserPromptEvent) {
			hasPrompt = true
		}
		b.tl.Events = b.tl.Events[:0]
		b.tl.Owners = b.tl.Owners[:0]
		scanned++
	}
	return hasPrompt, curOffset, nextAnchors, scanned == stopLine && allNewline
}

func (c *SubagentCache) fullSeedPlainSubagentState(cleanPath, codexDir, sid string, stopLine int64, invalidated bool) subagentSeedOutcome {
	if c != nil {
		c.metrics.stateFullScans.Add(1)
	}
	b := newSubagentTimelineBuilder(codexDir, sid)
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		return subagentSeedOutcome{builder: b, offset: -1, invalidated: invalidated}
	}
	defer f.Close()
	hasPrompt, endOff, anchors, complete := c.scanPlainPrefix(f, b, 0, stopLine, 0, fsutil.FileAnchors{})
	clearPendingViewResults(b)
	if !complete {
		endOff = -1
	}
	return subagentSeedOutcome{
		builder:     b,
		hasPrompt:   hasPrompt,
		stat:        curStat,
		offset:      endOff,
		anchors:     anchors,
		invalidated: invalidated,
	}
}

// fullSeedZstSubagentState 从归档全文扫到 stopLine。生产读归档总是整份从头解析（见 harness 的 ReadSubagentChunk），这里不留检查点。
func (c *SubagentCache) fullSeedZstSubagentState(cleanPath, codexDir, sid string, stopLine int64) subagentSeedOutcome {
	if c != nil {
		c.metrics.stateFullScans.Add(1)
	}
	out := subagentSeedOutcome{builder: newSubagentTimelineBuilder(codexDir, sid), offset: -1}
	if raw, _, err := c.readSubagentZst(cleanPath); err == nil {
		out.hasPrompt, _, _, _ = c.scanPlainPrefix(bytes.NewReader(raw), out.builder, 0, stopLine, 0, fsutil.FileAnchors{})
		clearPendingViewResults(out.builder)
	}
	return out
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
	path     string
	stat     fsutil.FileStat
	anchors  fsutil.FileAnchors
	raw      []byte
	parsed   bool
	events   []conv.SubagentEvent
	nextLine int64
}

// cost 是条目占的内存：解析出的事件约和原文一样大。
func (e *subagentZstEntry) cost() int64 {
	n := int64(len(e.raw))
	if e.parsed {
		n *= 2
	}
	return n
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

func (c *subagentZstCache) cachedPaths() []string {
	c.mu.Lock()
	out := make([]string, 0, len(c.byPath))
	for p := range c.byPath {
		out = append(out, p)
	}
	c.mu.Unlock()
	return out
}

func (c *subagentZstCache) invalidate(cleanPath string) {
	c.mu.Lock()
	if elem := c.byPath[cleanPath]; elem != nil {
		c.drop(elem)
	}
	c.mu.Unlock()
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
			c.drop(elem)
		}
		return
	}
	if elem := c.byPath[entry.path]; elem != nil {
		c.drop(elem)
	}
	c.byPath[entry.path] = c.order.PushFront(entry)
	c.totalBytes += entry.cost()
	c.evict()
}

func (c *subagentZstCache) drop(elem *list.Element) {
	old := elem.Value.(*subagentZstEntry)
	c.order.Remove(elem)
	delete(c.byPath, old.path)
	c.totalBytes -= old.cost()
}

func (c *subagentZstCache) evict() {
	for c.order.Len() > c.maxEntries || (c.totalBytes > c.maxBytes && c.order.Len() > 1) {
		c.drop(c.order.Back())
	}
}

func (c *SubagentCache) lookupZstParsed(cleanPath string, data []byte) ([]conv.SubagentEvent, int64, bool) {
	if !c.hasZst() {
		return nil, 0, false
	}
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		c.zst.invalidate(cleanPath)
		return nil, 0, false
	}
	defer f.Close()

	c.zst.mu.Lock()
	elem := c.zst.byPath[cleanPath]
	if elem == nil {
		c.zst.mu.Unlock()
		return nil, 0, false
	}
	entry := elem.Value.(*subagentZstEntry)
	if entry.stat != curStat || !entry.parsed || len(entry.raw) != len(data) {
		c.zst.mu.Unlock()
		return nil, 0, false
	}
	c.zst.order.MoveToFront(elem)
	c.zst.mu.Unlock()

	if !bytes.Equal(entry.raw, data) || !entry.anchors.Match(f, curStat.Size) {
		return nil, 0, false
	}
	c.metrics.zstParseHits.Add(1)
	return cloneSubagentEvents(entry.events), entry.nextLine, true
}

// storeParsed 记下归档全文 data 解析出的事件；data 不是缓存里那一份全文时不记。
func (c *subagentZstCache) storeParsed(cleanPath string, data []byte, events []conv.SubagentEvent, nextLine int64) {
	entry := c.get(cleanPath)
	if entry == nil || entry.parsed || !bytes.Equal(entry.raw, data) {
		return
	}
	updated := *entry
	updated.parsed = true
	updated.events = cloneSubagentEvents(events)
	updated.nextLine = nextLine
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur := c.byPath[cleanPath]; cur != nil && cur.Value.(*subagentZstEntry) == entry {
		cur.Value = &updated
		c.totalBytes += updated.cost() - entry.cost()
		c.evict()
	}
}

func (c *SubagentCache) readSubagentZst(path string) (raw []byte, st fsutil.FileStat, err error) {
	cleanPath := filepath.Clean(path)
	f, curStat, err := fsutil.OpenRegularFile(cleanPath)
	if err != nil {
		if c.hasZst() {
			c.zst.invalidate(cleanPath)
		}
		return nil, fsutil.FileStat{}, err
	}
	defer f.Close()

	if c.hasZst() {
		if cached := c.zst.get(cleanPath); cached != nil && cached.stat == curStat {
			if cached.anchors.Match(f, curStat.Size) {
				c.metrics.zstHits.Add(1)
				return cached.raw, curStat, nil
			}
		}
		c.metrics.zstMisses.Add(1)
	}

	anchors, _ := fsutil.ReadFileAnchors(f, curStat.Size, subagentAnchorBytes)
	raw, err = decompressZstFile(f)
	if err != nil {
		if c.hasZst() {
			c.zst.invalidate(cleanPath)
		}
		return nil, fsutil.FileStat{}, err
	}
	if c.hasZst() {
		c.zst.put(&subagentZstEntry{
			path:    cleanPath,
			stat:    curStat,
			anchors: anchors,
			raw:     raw,
		})
	}
	return raw, curStat, nil
}

func decompressZstFile(f *os.File) ([]byte, error) {
	dec, err := acquireZstdDecoder(f)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(dec)
	if readErr != nil {
		dec.Close()
		return nil, readErr
	}
	releaseZstdDecoder(dec)
	return data, nil
}
