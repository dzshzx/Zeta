package agystore

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	dirCacheMaxEntries  = 1024
	scanCacheMaxEntries = 1024
)

type dirListEntry struct {
	stat  fsutil.FileStat
	names []string
}

type transcriptScanSnapshot struct {
	stat         fsutil.FileStat
	offset       int64
	anchors      fsutil.FileAnchors
	firstStepAt  string
	toolUses     int
	tokens       int64
	pending      callQueue
	invokedCalls []subagentCall
}

type scanCacheEntry struct {
	committed *transcriptScanSnapshot
	view      *transcriptScanSnapshot
}

type swarmRosterCacheEntry struct {
	stat   fsutil.FileStat
	roster rawSwarmRoster
	ok     bool
}

// SharedCache 是供 SwarmReader 与 AgentTreeReader 共用的并发安全文件缓存底座。
// 每个子缓存拥有独立叶子锁，所有磁盘 stat 与读取均在持锁之外执行，避免并发读写竞态与阻塞。
type SharedCache struct {
	smallMu    sync.Mutex
	smallFiles map[string]*smallFileEntry

	rosterMu sync.Mutex
	rosters  map[string]*swarmRosterCacheEntry

	transcriptMu sync.Mutex
	transcripts  map[string]*transcriptCacheEntry

	dirMu sync.Mutex
	dirs  map[string]*dirListEntry

	scanMu sync.Mutex
	scans  map[string]*scanCacheEntry

	msgMu    sync.Mutex
	msgNodes map[string]*nodeMessagesCache

	convDBMu           sync.Mutex
	convDBs            map[string]*convDBCacheEntry
	convDBTelemetry    map[string]*convDBTelemetry
	convDBGen          map[string]uint64
	convDBTelemetryGen map[string]uint64
	readLiveConvDBStep func(dbPath string) (livePlannerStep, liveStepOutcome)
}

// NewSharedCache 构造供多个读取器共享的底层缓存组件。
func NewSharedCache() *SharedCache {
	return &SharedCache{
		smallFiles:         map[string]*smallFileEntry{},
		rosters:            map[string]*swarmRosterCacheEntry{},
		transcripts:        map[string]*transcriptCacheEntry{},
		dirs:               map[string]*dirListEntry{},
		scans:              map[string]*scanCacheEntry{},
		msgNodes:           map[string]*nodeMessagesCache{},
		convDBs:            map[string]*convDBCacheEntry{},
		convDBTelemetry:    map[string]*convDBTelemetry{},
		convDBGen:          map[string]uint64{},
		convDBTelemetryGen: map[string]uint64{},
	}
}

// ReadSmallFile 按 fsutil.FileStat 缓存读取有上限的普通小文件；磁盘 I/O 期间不持锁。
func (c *SharedCache) ReadSmallFile(path string, maxBytes int64) smallFileResult {
	st := fsutil.StatFile(path)
	if !st.Exists {
		c.DeleteSmallFile(path)
		return smallFileResult{stat: st}
	}
	if !st.Regular {
		c.DeleteSmallFile(path)
		return smallFileResult{stat: st, readErr: "not a regular file"}
	}
	if st.Size > maxBytes {
		c.DeleteSmallFile(path)
		return smallFileResult{stat: st, readErr: "file too large"}
	}
	c.smallMu.Lock()
	if hit, ok := c.smallFiles[path]; ok && hit.stat == st {
		data := hit.data
		c.smallMu.Unlock()
		return smallFileResult{stat: st, data: data}
	}
	c.smallMu.Unlock()

	realStat, data, tooLarge, readErr := readRegularFileBounded(path, maxBytes)
	if readErr != "" {
		if !realStat.Exists {
			return smallFileResult{stat: st, readErr: readErr}
		}
		if !realStat.Regular || tooLarge {
			c.DeleteSmallFile(path)
		}
		return smallFileResult{stat: realStat, readErr: readErr}
	}
	c.smallMu.Lock()
	if len(c.smallFiles) >= swarmFileCacheMaxEntries {
		clear(c.smallFiles)
	}
	c.smallFiles[path] = &smallFileEntry{stat: realStat, data: data}
	c.smallMu.Unlock()
	return smallFileResult{stat: realStat, data: data}
}

// DeleteSmallFile 移除单个小文件缓存项。
func (c *SharedCache) DeleteSmallFile(path string) {
	c.smallMu.Lock()
	delete(c.smallFiles, path)
	c.smallMu.Unlock()
	c.deleteRoster(path)
}

func (c *SharedCache) deleteRoster(path string) {
	c.rosterMu.Lock()
	delete(c.rosters, path)
	c.rosterMu.Unlock()
}

// ReadDirJSONNames 按目录 fileStat（mtime/ino/size）剪枝枚举目录内非目录的 .json 文件名。
// 仅用于跳过 os.ReadDir；文件是否原地覆写须由调用方再做文件级 stat 核对。
func (c *SharedCache) ReadDirJSONNames(dir string) (names []string, exists bool) {
	st := fsutil.StatDir(dir)
	if !st.Exists {
		c.DeleteDir(dir)
		return nil, false
	}
	c.dirMu.Lock()
	if hit := c.dirs[dir]; hit != nil && hit.stat == st {
		out := hit.names
		c.dirMu.Unlock()
		return out, true
	}
	c.dirMu.Unlock()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	var list []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".json") {
			list = append(list, name)
		}
	}
	slices.Sort(list)

	c.dirMu.Lock()
	if len(c.dirs) >= dirCacheMaxEntries {
		clear(c.dirs)
	}
	c.dirs[dir] = &dirListEntry{stat: st, names: list}
	c.dirMu.Unlock()
	return list, true
}

// DeleteDir 移除目录枚举缓存项。
func (c *SharedCache) DeleteDir(dir string) {
	c.dirMu.Lock()
	delete(c.dirs, dir)
	c.dirMu.Unlock()
}

// ReadTranscriptSummary 增量或尾窗读取会话 transcript.jsonl 的轻量摘要；磁盘 I/O 期间不持锁。
// parsed 为真表示本次执行了新的解析并更新了缓存。
func (c *SharedCache) ReadTranscriptSummary(agyDir, convID string) (*transcriptSummary, bool) {
	if agyDir == "" || !IsSessionID(convID) {
		return nil, false
	}
	path := TranscriptPath(agyDir, convID)
	st := fsutil.StatFile(path)
	if !st.Exists || !st.Regular {
		// 仅清理 transcript 缓存，避免在 transcript.jsonl 尚未落盘时误删实时 convDBs 缓存及停顿计时。
		c.deleteTranscriptOnly(path)
		return nil, false
	}

	c.transcriptMu.Lock()
	hit := c.transcripts[path]
	if hit != nil && hit.stat == st {
		sum := hit.summary
		c.transcriptMu.Unlock()
		return sum, false
	}
	c.transcriptMu.Unlock()

	var next *transcriptCacheEntry
	if hit != nil && hit.readOffset > 0 && st.Size >= hit.stat.Size && st.Ino == hit.stat.Ino && st.Size-hit.readOffset <= swarmTranscriptTailBytes {
		if delta, ok := readAppendedTail(path, hit.stat, hit.readOffset, hit.anchors, hit.rem, swarmTranscriptMaxFullBytes); ok {
			next = applyTranscriptAppend(hit, delta)
		}
	}
	if next == nil && st.Size > swarmTranscriptTailBytes {
		next = readTranscriptTailFromEOF(path)
	}
	if next == nil {
		next = readTranscriptFullEntry(path, st)
	}

	c.transcriptMu.Lock()
	if len(c.transcripts) >= swarmTranscriptCacheMaxEntries {
		clear(c.transcripts)
	}
	c.transcripts[path] = next
	c.transcriptMu.Unlock()
	return next.summary, true
}

func readTranscriptFullEntry(path string, st fsutil.FileStat) *transcriptCacheEntry {
	full, _, _ := readFullBounded(path, swarmTranscriptMaxFullBytes)
	if full == nil {
		return &transcriptCacheEntry{stat: st, summary: &transcriptSummary{MtimeNs: st.MtimeNs, Unreadable: true}}
	}
	completeLines := nonEmptyTextLines(full.completeBuf)
	remText := string(full.remBuf)
	allLines := completeLines
	if strings.TrimSpace(remText) != "" {
		allLines = append(append([]string(nil), completeLines...), remText)
	}
	summary := summarizeTranscriptLines(allLines, len(allLines), full.stat.MtimeNs, false)
	isPartial := len(completeLines) > swarmTranscriptTailLines
	tailLines := completeLines
	if isPartial {
		tailLines = completeLines[len(completeLines)-swarmTranscriptTailLines:]
	}
	return &transcriptCacheEntry{
		stat:          full.stat,
		readOffset:    full.readOffset,
		anchors:       full.anchors,
		rem:           full.remBuf,
		completeCount: len(completeLines),
		tailLines:     tailLines,
		isPartial:     isPartial,
		summary:       summary,
	}
}

func (c *SharedCache) deleteTranscriptOnly(path string) {
	c.transcriptMu.Lock()
	delete(c.transcripts, path)
	c.transcriptMu.Unlock()
}

// DeleteTranscript 移除 transcript 摘要、增量扫描与实时 convDB 缓存项。
func (c *SharedCache) DeleteTranscript(path string) {
	c.deleteTranscriptOnly(path)
	c.scanMu.Lock()
	delete(c.scans, path)
	c.scanMu.Unlock()
	if agyDir, convID, ok := ParseTranscriptPath(path); ok {
		c.deleteConvDB(convDBPath(agyDir, convID))
	}
}

// ReadIncrementalScan 按字节偏移增量扫描 transcript.jsonl，返回累计工具数、首步时间与 invoke_subagent 调用边。
// 磁盘 I/O 期间不持锁；返回结构体及其切片均为只读快照。
func (c *SharedCache) ReadIncrementalScan(agyDir, convID string) *transcriptScanSnapshot {
	if agyDir == "" || !IsSessionID(convID) {
		return nil
	}
	path := TranscriptPath(agyDir, convID)
	st := fsutil.StatFile(path)
	if !st.Exists || !st.Regular {
		c.scanMu.Lock()
		delete(c.scans, path)
		c.scanMu.Unlock()
		return nil
	}

	c.scanMu.Lock()
	hit := c.scans[path]
	if hit != nil && hit.view.stat == st {
		view := hit.view
		c.scanMu.Unlock()
		return view
	}
	c.scanMu.Unlock()

	var base transcriptScanSnapshot
	if hit != nil && st.Ino == hit.committed.stat.Ino && st.Size >= hit.committed.offset {
		base = cloneTranscriptScan(hit.committed)
	}

	committed, view := scanTranscriptIncrementalFrom(agyDir, convID, path, base)
	if committed == nil {
		if hit != nil {
			return hit.view
		}
		return nil
	}

	c.scanMu.Lock()
	if len(c.scans) >= scanCacheMaxEntries {
		clear(c.scans)
	}
	c.scans[path] = &scanCacheEntry{committed: committed, view: view}
	c.scanMu.Unlock()
	return view
}

func cloneTranscriptScan(src *transcriptScanSnapshot) transcriptScanSnapshot {
	cp := *src
	cp.pending = slices.Clone(src.pending)
	cp.invokedCalls = slices.Clone(src.invokedCalls)
	return cp
}

func scanTranscriptIncrementalFrom(agyDir, sessionID, path string, base transcriptScanSnapshot) (committed, view *transcriptScanSnapshot) {
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	canAppend := base.offset > 0 &&
		st.Ino == base.stat.Ino &&
		st.Size >= base.offset &&
		base.anchors.Match(f, base.offset)
	if !canAppend {
		base = transcriptScanSnapshot{}
	}
	prevOffset := base.offset
	if base.offset > 0 {
		if _, err := f.Seek(base.offset, io.SeekStart); err != nil {
			return nil, nil
		}
	}
	br := bufio.NewReaderSize(f, 64*1024)
	var eofTail []byte
	for {
		line, rerr := br.ReadBytes('\n')
		if len(line) == 0 {
			break
		}
		// 仅将带换行符的完整行提交进缓存状态并推进 offset；未换行 EOF 完整尾行仅应用到本次返回的副本，避免下次续扫重复累加。
		hasNL := line[len(line)-1] == '\n'
		if !hasNL {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}' {
				eofTail = trimmed
			}
			break
		}
		base.offset += int64(len(line))
		applyIncrementalScanLine(agyDir, sessionID, line, &base)
		if rerr != nil {
			break
		}
	}
	base.anchors, _ = refreshAnchors(f, base.anchors, prevOffset, base.offset)
	base.stat = st
	if len(eofTail) > 0 {
		v := cloneTranscriptScan(&base)
		applyIncrementalScanLine(agyDir, sessionID, eofTail, &v)
		return &base, &v
	}
	return &base, &base
}

var (
	markToolCalls       = []byte(`"tool_calls"`)
	markInputTokens     = []byte(`"input_tokens"`)
	markOutputTokens    = []byte(`"output_tokens"`)
	markCacheReadTokens = []byte(`"cache_read_tokens"`)
	markThoughtTokens   = []byte(`"thought_tokens"`)
)

type plannerMetaStep struct {
	Type            string `json:"type"`
	CreatedAt       string `json:"created_at"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	CacheReadTokens int64  `json:"cache_read_tokens"`
	ThoughtTokens   int64  `json:"thought_tokens"`
}

func applyIncrementalScanLine(agyDir, sessionID string, line []byte, state *transcriptScanSnapshot) {
	needFirst := state.firstStepAt == ""
	isUser := bytes.Contains(line, markUserInput)
	isPlanner := bytes.Contains(line, markPlanner)
	isGeneric := bytes.Contains(line, markGeneric)
	if !needFirst && !isUser && !isPlanner && !(isGeneric && len(state.pending) > 0) {
		return
	}
	hasToolCalls := isPlanner && bytes.Contains(line, markToolCalls)
	if isPlanner && !hasToolCalls && !isUser && !(isGeneric && len(state.pending) > 0) {
		hasTokens := bytes.Contains(line, markInputTokens) ||
			bytes.Contains(line, markOutputTokens) ||
			bytes.Contains(line, markCacheReadTokens) ||
			bytes.Contains(line, markThoughtTokens)
		if !needFirst && !hasTokens {
			return
		}
		var meta plannerMetaStep
		if json.Unmarshal(bytes.TrimSpace(line), &meta) != nil {
			return
		}
		if state.firstStepAt == "" && meta.CreatedAt != "" {
			state.firstStepAt = meta.CreatedAt
		}
		if meta.Type == "PLANNER_RESPONSE" {
			inTok, outTok, cacheRead, _ := NormalizeUsage(meta.InputTokens, meta.OutputTokens, meta.CacheReadTokens, 0, meta.ThoughtTokens)
			state.tokens += inTok + outTok + cacheRead
		}
		return
	}
	var st rawStep
	if json.Unmarshal(bytes.TrimSpace(line), &st) != nil {
		return
	}
	if state.firstStepAt == "" && st.CreatedAt != "" {
		state.firstStepAt = st.CreatedAt
	}
	switch st.Type {
	case "USER_INPUT":
		state.pending = nil
	case "PLANNER_RESPONSE":
		state.toolUses += len(st.ToolCalls)
		inTok, outTok, cacheRead, _ := NormalizeUsage(st.InputTokens, st.OutputTokens, st.CacheReadTokens, 0, st.ThoughtTokens)
		state.tokens += inTok + outTok + cacheRead
		if len(st.ToolCalls) > 0 {
			state.pending.push(sessionID, st)
		}
	case "GENERIC":
		if cur, ok := state.pending.pop(st); ok {
			if cid := invokedChildID(agyDir, cur, st); cid != "" {
				state.invokedCalls = append(state.invokedCalls, subagentCall{
					callID:    cur.id,
					altCallID: cur.altID(),
					rawArgs:   cur.tool.Args,
					childID:   cid,
					output:    st.genericOutput(),
					createdAt: st.CreatedAt,
				})
			}
		}
	}
}

// ReadSwarmRoster 经共享缓存按 fsutil.FileStat 读取并解析会话的 swarm/members.json；文件不存在或解析失败时返回零值与 false。
func (c *SharedCache) ReadSwarmRoster(agyDir, sessionID string) (rawSwarmRoster, bool) {
	path := swarmMembersPath(agyDir, sessionID)
	st := fsutil.StatFile(path)
	if !st.Exists || !st.Regular || st.Size > maxSwarmMembersBytes {
		c.DeleteSmallFile(path)
		return rawSwarmRoster{}, false
	}
	c.rosterMu.Lock()
	if hit := c.rosters[path]; hit != nil && hit.stat == st {
		roster, ok := hit.roster, hit.ok
		c.rosterMu.Unlock()
		return roster, ok
	}
	c.rosterMu.Unlock()

	res := c.ReadSmallFile(path, maxSwarmMembersBytes)
	if !res.stat.Exists || res.readErr != "" {
		c.deleteRoster(path)
		return rawSwarmRoster{}, false
	}
	roster, err := parseSwarmRoster(res.data)
	ok := err == nil && len(roster.Members) > 0
	if !ok {
		roster = rawSwarmRoster{}
	}
	c.rosterMu.Lock()
	if len(c.rosters) >= swarmFileCacheMaxEntries {
		clear(c.rosters)
	}
	c.rosters[path] = &swarmRosterCacheEntry{stat: res.stat, roster: roster, ok: ok}
	c.rosterMu.Unlock()
	return roster, ok
}

// ReadSwarmMemberIDs 经共享小文件缓存读取会话 swarm/members.json 中的全部成员会话号集合。
func (c *SharedCache) ReadSwarmMemberIDs(agyDir, sessionID string) map[string]bool {
	roster, ok := c.ReadSwarmRoster(agyDir, sessionID)
	if !ok {
		return nil
	}
	out := make(map[string]bool, len(roster.Members))
	for _, m := range roster.Members {
		if m != nil && IsSessionID(m.ConversationID) && m.ConversationID != sessionID {
			out[m.ConversationID] = true
		}
	}
	return out
}

// DeleteMessages 移除指定节点消息目录的缓存项。
func (c *SharedCache) DeleteMessages(msgDir string) {
	c.msgMu.Lock()
	delete(c.msgNodes, msgDir)
	c.msgMu.Unlock()
}

// deleteSwarmSession 移除会话 sessionID 的协同队伍文件与消息目录的缓存项。
func (c *SharedCache) deleteSwarmSession(agyDir, sessionID string) {
	dir := swarmDirPath(agyDir, sessionID)
	for _, name := range []string{"swarm.json", "members.json", "plan.json"} {
		c.DeleteSmallFile(filepath.Join(dir, name))
	}
	msgDir := messagesDirPath(agyDir, sessionID)
	c.DeleteDir(msgDir)
	c.DeleteMessages(msgDir)
}

func (c *SharedCache) getOrCreateMsgNode(msgDir string) *nodeMessagesCache {
	c.msgMu.Lock()
	defer c.msgMu.Unlock()
	if nc := c.msgNodes[msgDir]; nc != nil {
		return nc
	}
	if len(c.msgNodes) >= agentMsgCacheMaxNodes {
		clear(c.msgNodes)
	}
	nc := &nodeMessagesCache{msgs: map[string]*cachedAgentMsg{}}
	c.msgNodes[msgDir] = nc
	return nc
}

func (c *SharedCache) readNodeMessages(msgDir string, includeReadMap bool) ([]*cachedAgentMsg, map[string]bool, fsutil.FileStat) {
	names, exists := c.ReadDirJSONNames(msgDir)
	if !exists {
		return nil, nil, fsutil.FileStat{}
	}
	nc := c.getOrCreateMsgNode(msgDir)

	var readMap map[string]bool
	var readStat fsutil.FileStat
	if includeReadMap {
		readMap, readStat = readNodeReadMap(nc, filepath.Join(msgDir, "read.json"))
	}

	var needRead []string
	var cached []*cachedAgentMsg
	nc.mu.Lock()
	for _, name := range names {
		if name == "read.json" {
			continue
		}
		if hit := nc.msgs[name]; hit != nil {
			cached = append(cached, hit)
			continue
		}
		needRead = append(needRead, name)
	}
	nc.mu.Unlock()

	if len(needRead) == 0 {
		return cached, readMap, readStat
	}

	// 磁盘 I/O 全部在锁外执行
	loaded := make(map[string]*cachedAgentMsg, len(needRead))
	for _, name := range needRead {
		path := filepath.Join(msgDir, name)
		m := parseAgentMessageFile(path, name)
		loaded[name] = m
		cached = append(cached, m)
	}

	nc.mu.Lock()
	for name, m := range loaded {
		nc.msgs[name] = m
	}
	nc.mu.Unlock()
	return cached, readMap, readStat
}

// accumulateMessageSignals 从一组缓存消息中归并最新子代理报错与全停通知；
// filterTarget 非空时仅归并该目标节点的报错信号，onKeep 非 nil 时对每条非跳过消息回调一次。
func accumulateMessageSignals(
	msgs []*cachedAgentMsg,
	filterTarget string,
	msgErrors map[string]subagentError,
	stopAllAt *time.Time,
	onKeep func(*cachedAgentMsg),
) {
	for _, m := range msgs {
		if m == nil || m.skip {
			continue
		}
		switch {
		case m.isError:
			recordMsgErrorSignal(m, filterTarget, msgErrors)
		case m.isStopAllNotice:
			if stopAllAt != nil && m.tsTime.After(*stopAllAt) {
				*stopAllAt = m.tsTime
			}
		}
		if onKeep != nil {
			onKeep(m)
		}
	}
}

func recordMsgErrorSignal(m *cachedAgentMsg, filterTarget string, msgErrors map[string]subagentError) {
	if msgErrors == nil || m.errorTargetID == "" || (filterTarget != "" && m.errorTargetID != filterTarget) {
		return
	}
	if prev, ok := msgErrors[m.errorTargetID]; !ok || !m.tsTime.Before(prev.at) {
		msgErrors[m.errorTargetID] = subagentError{at: m.tsTime, text: m.errorText}
	}
}

var retryableAPIErrorRe = regexp.MustCompile(`^API error \(attempt \d+\):`)

// isRetryableAPIError 识别 agy 在退避重试期间写入 transcript.jsonl 的瞬时 API 重试报错。
func isRetryableAPIError(text string) bool {
	return retryableAPIErrorRe.MatchString(strings.TrimSpace(text))
}

func hasTerminalTranscriptError(tr *transcriptSummary) bool {
	return tr != nil && !tr.Unreadable && tr.HasLast && tr.Last.Type == "ERROR_MESSAGE" && !isRetryableAPIError(tr.Last.Error)
}

// resolveStepFailure 根据 transcript 尾读摘要判断最后一步是否进入失败/告警态（非重试型 ERROR_MESSAGE 或静置超过阈值的 ERROR）。
func resolveStepFailure(tr *transcriptSummary, now time.Time) (*sessionproto.AgentFailure, time.Time) {
	if tr == nil || !tr.HasLast {
		return nil, time.Time{}
	}
	modelErr := tr.Last.Type == "ERROR_MESSAGE"
	if modelErr {
		if isRetryableAPIError(tr.Last.Error) {
			return nil, time.Time{}
		}
	} else {
		if tr.Last.Status != "ERROR" || tr.MtimeNs <= 0 {
			return nil, time.Time{}
		}
		settleAt := time.Unix(0, tr.MtimeNs).Add(swarmStepErrorSettle)
		if now.Before(settleAt) {
			return nil, settleAt
		}
	}
	text := tr.Last.Error
	if text == "" {
		if modelErr {
			text = "model error"
		} else {
			text = "step failed"
		}
	}
	return sessionproto.ClassifyAgentFailure(text), time.Time{}
}

func resolveAgentFailure(tr *transcriptSummary, stop subagentStopState, killed bool, now time.Time) (*sessionproto.AgentFailure, time.Time) {
	if killed {
		return nil, time.Time{}
	}
	failure, failNextAt := resolveStepFailure(tr, now)
	if failure != nil || stop.stopped != SubagentFailed {
		return failure, failNextAt
	}
	text := cmp.Or(stop.reason, "model error")
	return sessionproto.ClassifyAgentFailure(text), time.Time{}
}

func agentStuckAlert(trMtimeNs int64, now time.Time) (stuck bool, sinceMs int64, nextAt time.Time) {
	if trMtimeNs <= 0 {
		return false, 0, time.Time{}
	}
	if now.Sub(time.Unix(0, trMtimeNs)) > swarmStuckThreshold {
		return true, trMtimeNs / int64(time.Millisecond), time.Time{}
	}
	return false, 0, time.Unix(0, trMtimeNs).Add(swarmStuckThreshold).Add(1)
}
