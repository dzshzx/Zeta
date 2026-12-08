package agystore

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	dirCacheMaxEntries  = 1024
	scanCacheMaxEntries = 1024
)

type dirListEntry struct {
	stat  fileStat
	names []string
}

// transcriptScanSnapshot 是按偏移增量扫描 transcript.jsonl 得到的不可变快照：
// 用于无 subagents/ 目录的回退发现、累计工具数与首步时间戳。
type transcriptScanSnapshot struct {
	stat         fileStat
	offset       int64
	firstStepAt  string
	toolUses     int
	pending      callQueue
	invokedCalls []subagentCall
}

type scanCacheEntry struct {
	committed *transcriptScanSnapshot // 止于最后一个 \n 的状态与偏移，供下次增量续扫
	view      *transcriptScanSnapshot // 含本次临时应用的 EOF 未换行完整尾行（无尾行时与 committed 同指针）
}

type swarmRosterCacheEntry struct {
	stat   fileStat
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
}

// NewSharedCache 构造供多个读取器共享的底层缓存组件。
func NewSharedCache() *SharedCache {
	return &SharedCache{
		smallFiles:  map[string]*smallFileEntry{},
		rosters:     map[string]*swarmRosterCacheEntry{},
		transcripts: map[string]*transcriptCacheEntry{},
		dirs:        map[string]*dirListEntry{},
		scans:       map[string]*scanCacheEntry{},
	}
}

// ReadSmallFile 按 fileStat 缓存读取有上限的普通小文件；磁盘 I/O 期间不持锁。
func (c *SharedCache) ReadSmallFile(path string, maxBytes int64) smallFileResult {
	st := statFile(path)
	if !st.exists {
		c.DeleteSmallFile(path)
		return smallFileResult{stat: st}
	}
	if !st.regular {
		c.DeleteSmallFile(path)
		return smallFileResult{stat: st, readErr: "not a regular file"}
	}
	if st.size > maxBytes {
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
		if !realStat.exists {
			return smallFileResult{stat: st, readErr: readErr}
		}
		if !realStat.regular || tooLarge {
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
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		c.DeleteDir(dir)
		return nil, false
	}
	st := statFromInfo(fi)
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
	st := statFile(path)
	if !st.exists || !st.regular {
		c.DeleteTranscript(path)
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
	if hit != nil && hit.readOffset > 0 && st.size >= hit.stat.size && st.ino == hit.stat.ino && st.size-hit.readOffset <= swarmTranscriptTailBytes {
		if delta, ok := readAppendedTail(path, hit.stat, hit.readOffset, hit.headAnchor, hit.tailAnchor, hit.rem, swarmTranscriptMaxFullBytes); ok {
			next = applyTranscriptAppend(hit, delta)
		}
	}
	if next == nil && st.size > swarmTranscriptTailBytes {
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

func readTranscriptFullEntry(path string, st fileStat) *transcriptCacheEntry {
	full, _, _ := readFullBounded(path, swarmTranscriptMaxFullBytes)
	if full == nil {
		return &transcriptCacheEntry{stat: st, summary: &transcriptSummary{MtimeNs: st.mtimeNs, Unreadable: true}}
	}
	completeLines := nonEmptyTextLines(full.completeBuf)
	remText := string(full.remBuf)
	allLines := completeLines
	if strings.TrimSpace(remText) != "" {
		allLines = append(append([]string(nil), completeLines...), remText)
	}
	summary := summarizeTranscriptLines(allLines, len(allLines), full.stat.mtimeNs, false)
	isPartial := len(completeLines) > swarmTranscriptTailLines
	tailLines := completeLines
	if isPartial {
		tailLines = completeLines[len(completeLines)-swarmTranscriptTailLines:]
	}
	return &transcriptCacheEntry{
		stat:          full.stat,
		readOffset:    full.readOffset,
		headAnchor:    full.headAnchor,
		tailAnchor:    full.tailAnchor,
		rem:           full.remBuf,
		completeCount: len(completeLines),
		tailLines:     tailLines,
		isPartial:     isPartial,
		summary:       summary,
	}
}

// DeleteTranscript 移除 transcript 摘要与增量扫描缓存项。
func (c *SharedCache) DeleteTranscript(path string) {
	c.transcriptMu.Lock()
	delete(c.transcripts, path)
	c.transcriptMu.Unlock()
	c.scanMu.Lock()
	delete(c.scans, path)
	c.scanMu.Unlock()
}

// ReadIncrementalScan 按字节偏移增量扫描 transcript.jsonl，返回累计工具数、首步时间与 invoke_subagent 调用边。
// 磁盘 I/O 期间不持锁；返回结构体及其切片均为只读快照。
func (c *SharedCache) ReadIncrementalScan(agyDir, convID string) *transcriptScanSnapshot {
	if agyDir == "" || !IsSessionID(convID) {
		return nil
	}
	path := TranscriptPath(agyDir, convID)
	st := statFile(path)
	if !st.exists || !st.regular {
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
	if hit != nil && st.ino == hit.committed.stat.ino && st.size >= hit.committed.offset {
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
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil
	}
	st := statFromInfo(fi)
	if !st.regular {
		return nil, nil
	}
	if st.size < base.offset {
		base = transcriptScanSnapshot{}
	}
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
	base.stat = st
	if len(eofTail) > 0 {
		v := cloneTranscriptScan(&base)
		applyIncrementalScanLine(agyDir, sessionID, eofTail, &v)
		return &base, &v
	}
	return &base, &base
}

var markToolCalls = []byte(`"tool_calls"`)

func applyIncrementalScanLine(agyDir, sessionID string, line []byte, state *transcriptScanSnapshot) {
	needFirst := state.firstStepAt == ""
	isUser := bytes.Contains(line, markUserInput)
	isPlanner := bytes.Contains(line, markPlanner)
	isGeneric := bytes.Contains(line, markGeneric)
	if !needFirst && !isUser && !isPlanner && !(isGeneric && len(state.pending) > 0) {
		return
	}
	if !needFirst && isPlanner && !bytes.Contains(line, markToolCalls) {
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
				})
			}
		}
	}
}

// ReadSwarmRoster 经共享缓存按 fileStat 读取并解析会话的 swarm/members.json；文件不存在或解析失败时返回零值与 false。
func (c *SharedCache) ReadSwarmRoster(agyDir, sessionID string) (rawSwarmRoster, bool) {
	path := swarmMembersPath(agyDir, sessionID)
	st := statFile(path)
	if !st.exists || !st.regular || st.size > maxSwarmMembersBytes {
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
	if !res.stat.exists || res.readErr != "" {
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

// ---------------------------------------------------------------------------
// 公共失败归类与卡顿告警原语（SwarmReader 与 AgentTreeReader 共用）
// ---------------------------------------------------------------------------

// classifyAgentFailure 将失败原因文本归类为 quota 或 error。
func classifyAgentFailure(text string) string {
	if swarmQuotaRe.MatchString(text) {
		return "quota"
	}
	return "error"
}

// resolveStepFailure 根据 transcript 尾读摘要判断最后一步是否进入稳定失败态（ERROR_MESSAGE 或静置超过阈值的 ERROR）。
func resolveStepFailure(tr *transcriptSummary, now time.Time) (*sessionproto.AgentFailure, time.Time) {
	if tr == nil || !tr.HasLast {
		return nil, time.Time{}
	}
	modelErr := tr.Last.Type == "ERROR_MESSAGE"
	if !modelErr {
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
	return &sessionproto.AgentFailure{Kind: classifyAgentFailure(text), Text: text}, time.Time{}
}

// resolveAgentFailure 综合节点自身记录失败与父会话报错通知，返回统一的失败归类与下次重试判定时刻。
func resolveAgentFailure(tr *transcriptSummary, stop subagentStopState, killed bool, now time.Time) (*sessionproto.AgentFailure, time.Time) {
	if killed {
		return nil, time.Time{}
	}
	failure, failNextAt := resolveStepFailure(tr, now)
	if failure != nil || stop.stopped != SubagentFailed {
		return failure, failNextAt
	}
	text := cmp.Or(stop.reason, "model error")
	return &sessionproto.AgentFailure{Kind: classifyAgentFailure(text), Text: text}, time.Time{}
}

// agentStuckAlert 判断运行中的节点是否已超过卡顿无活动阈值，返回是否触发、起始毫秒与下次检查时刻。
func agentStuckAlert(trMtimeNs int64, now time.Time) (stuck bool, sinceMs int64, nextAt time.Time) {
	if trMtimeNs <= 0 {
		return false, 0, time.Time{}
	}
	if now.Sub(time.Unix(0, trMtimeNs)) > swarmStuckThreshold {
		return true, trMtimeNs / int64(time.Millisecond), time.Time{}
	}
	return false, 0, time.Unix(0, trMtimeNs).Add(swarmStuckThreshold).Add(1)
}
