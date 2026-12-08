package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const usageCacheMaxEntries = 1024

// SessionUsage 是某个 agy 会话磁盘记录里的主会话与全部后代子会话（invoke_subagent、/swarm 成员及嵌套子代理）累计用量。
// 每个 [3]int64 依次为未缓存输入、输出、缓存读取。
type SessionUsage struct {
	MainTotal       [3]int64
	MainLatestModel string
	ChildModels     map[string][3]int64
}

type invokedChildCall struct {
	callID  string
	childID string
}

type transcriptUsageEntry struct {
	stat            fileStat
	total           [3]int64
	byModel         map[string][3]int64
	latestModel     string
	invokedCalls    []invokedChildCall
	invokedChildren []string
}

type rosterIDsEntry struct {
	stat fileStat
	ids  []string
}

// UsageReader 带 stat 缓存读取 agy 会话及全部后代子会话的磁盘 token 累计。并发安全。
type UsageReader struct {
	mu      sync.Mutex
	files   map[string]*transcriptUsageEntry
	rosters map[string]*rosterIDsEntry
}

// NewUsageReader 构造带文件 stat 缓存的 agy 用量读取器。
func NewUsageReader() *UsageReader {
	return &UsageReader{
		files:   map[string]*transcriptUsageEntry{},
		rosters: map[string]*rosterIDsEntry{},
	}
}

// ReadSession 读取主会话 sessionID 与其全部后代子会话（invoke_subagent、/swarm 成员、数据库后代）的磁盘累计用量。
func (r *UsageReader) ReadSession(agyDir, sessionID string) *SessionUsage {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}

	mainEntry := r.readTranscript(agyDir, sessionID)
	dbChildren := readDBChildren(agyDir)

	var seeds []string
	if mainEntry != nil {
		seeds = append(seeds, mainEntry.invokedChildren...)
	}
	seeds = append(seeds, r.readSwarmMembers(agyDir, sessionID)...)
	seeds = append(seeds, dbChildren[sessionID]...)

	childModels := walkDescendantUsage(
		seeds,
		dbChildren,
		map[string]bool{sessionID: true},
		func(cid string) *transcriptUsageEntry { return r.readTranscript(agyDir, cid) },
		func(cid string) []string { return r.readSwarmMembers(agyDir, cid) },
	)

	out := &SessionUsage{ChildModels: childModels}
	if mainEntry != nil {
		out.MainTotal = mainEntry.total
		out.MainLatestModel = mainEntry.latestModel
	}
	return out
}

func readCachedByStat[T any](
	mu *sync.Mutex,
	cache map[string]T,
	path string,
	statOf func(T) fileStat,
	load func(string) (T, fileStat, bool),
) (T, bool) {
	var zero T
	st := statFile(path)
	mu.Lock()
	if !st.exists || !st.regular {
		delete(cache, path)
		mu.Unlock()
		return zero, false
	}
	if hit, ok := cache[path]; ok && statOf(hit) == st {
		mu.Unlock()
		return hit, true
	}
	mu.Unlock()

	val, realStat, ok := load(path)
	if !ok {
		return zero, false
	}
	mu.Lock()
	if statFile(path) == realStat {
		if len(cache) >= usageCacheMaxEntries {
			clear(cache)
		}
		cache[path] = val
	}
	mu.Unlock()
	return val, true
}

func (r *UsageReader) readTranscript(agyDir, sessionID string) *transcriptUsageEntry {
	path := TranscriptPath(agyDir, sessionID)
	entry, ok := readCachedByStat(
		&r.mu,
		r.files,
		path,
		func(e *transcriptUsageEntry) fileStat { return e.stat },
		func(p string) (*transcriptUsageEntry, fileStat, bool) {
			realStat, steps, err := readStepsWithStat(p)
			if err != nil {
				return nil, fileStat{}, false
			}
			return summarizeTranscriptUsage(agyDir, sessionID, realStat, steps), realStat, true
		},
	)
	if !ok {
		return nil
	}
	return entry
}

func summarizeTranscriptUsage(agyDir, sessionID string, st fileStat, steps []rawStep) *transcriptUsageEntry {
	entry := &transcriptUsageEntry{
		stat:    st,
		byModel: map[string][3]int64{},
	}
	var realModel string
	if m := ReadZetaMeta(agyDir, sessionID).Model; !isInternalWorkerModel(m) && realModelName(m) {
		realModel = m
		entry.latestModel = m
	}
	for _, step := range steps {
		if step.Type != "PLANNER_RESPONSE" {
			continue
		}
		inTok, outTok, cacheRead, _ := NormalizeUsage(step.InputTokens, step.OutputTokens, step.CacheReadTokens, 0, step.ThoughtTokens)
		tok := [3]int64{inTok, outTok, cacheRead}
		entry.total[0] += tok[0]
		entry.total[1] += tok[1]
		entry.total[2] += tok[2]
		worker := isInternalWorkerModel(step.Model)
		model := step.Model
		if worker && realModel != "" {
			model = realModel
		}
		if !worker && realModelName(step.Model) {
			realModel = step.Model
			entry.latestModel = step.Model
		}
		if tok != [3]int64{} && realModelName(model) {
			addModelTokens(entry.byModel, model, tok)
		}
	}
	for _, c := range collectSubagentCalls(agyDir, sessionID, steps, false) {
		if IsSessionID(c.childID) {
			entry.invokedCalls = append(entry.invokedCalls, invokedChildCall{callID: c.callID, childID: c.childID})
			entry.invokedChildren = append(entry.invokedChildren, c.childID)
		}
	}
	return entry
}

func swarmMembersPath(agyDir, sessionID string) string {
	return filepath.Join(swarmDirPath(agyDir, sessionID), "members.json")
}

func (r *UsageReader) readSwarmMembers(agyDir, sessionID string) []string {
	path := swarmMembersPath(agyDir, sessionID)
	entry, ok := readCachedByStat(
		&r.mu,
		r.rosters,
		path,
		func(e *rosterIDsEntry) fileStat { return e.stat },
		func(p string) (*rosterIDsEntry, fileStat, bool) {
			realStat, ids, loaded := readSwarmMemberIDsFile(p, sessionID)
			if !loaded {
				return nil, fileStat{}, false
			}
			return &rosterIDsEntry{stat: realStat, ids: ids}, realStat, true
		},
	)
	if !ok {
		return nil
	}
	return entry.ids
}

func readSwarmMemberIDsFile(path, selfID string) (fileStat, []string, bool) {
	st, data, _, readErr := readRegularFileBounded(path, maxSwarmMembersBytes)
	if readErr != "" {
		return fileStat{}, nil, false
	}
	roster, err := parseSwarmRoster(data)
	if err != nil {
		return st, nil, true
	}
	var ids []string
	for _, m := range roster.Members {
		if m != nil && IsSessionID(m.ConversationID) && m.ConversationID != selfID {
			ids = append(ids, m.ConversationID)
		}
	}
	return st, ids, true
}

func readSwarmMemberIDsDirect(agyDir, sessionID string) []string {
	_, ids, _ := readSwarmMemberIDsFile(swarmMembersPath(agyDir, sessionID), sessionID)
	return ids
}

func addModelTokens(totals map[string][3]int64, model string, add [3]int64) {
	cur := totals[model]
	cur[0] += add[0]
	cur[1] += add[1]
	cur[2] += add[2]
	totals[model] = cur
}

func mergeModelTokens(dst, src map[string][3]int64) {
	for m, v := range src {
		addModelTokens(dst, m, v)
	}
}

// HistoryUsage 统计父会话历史回放所需的子代理/swarm 用量与全量磁盘基线。
func HistoryUsage(agyDir, parentTranscript string) conv.SessionHistoryUsage {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return emptyHistoryUsage()
	}
	return historyUsageFromSteps(agyDir, parentTranscript, steps)
}

// HistoryUsage 复用 ReadTimeline 已读解的父会话步骤统计子代理/swarm 用量与全量磁盘基线，避免二次读解父记录。
func (tl *Timeline) HistoryUsage(agyDir, parentTranscript string) conv.SessionHistoryUsage {
	if tl == nil || tl.steps == nil {
		return HistoryUsage(agyDir, parentTranscript)
	}
	return historyUsageFromSteps(agyDir, parentTranscript, tl.steps)
}

func emptyHistoryUsage() conv.SessionHistoryUsage {
	return conv.SessionHistoryUsage{
		ByCall:      map[string]map[string][3]int64{},
		Unmatched:   map[string][3]int64{},
		ChildModels: map[string][3]int64{},
	}
}

func historyUsageFromSteps(agyDir, parentTranscript string, steps []rawStep) conv.SessionHistoryUsage {
	out := emptyHistoryUsage()
	_, sid, _ := ParseTranscriptPath(parentTranscript)
	dbChildren := readDBChildren(agyDir)
	claimed := map[string]bool{sid: true}

	parent := summarizeTranscriptUsage(agyDir, sid, fileStat{}, steps)
	out.MainTotal = parent.total
	for _, call := range parent.invokedCalls {
		if claimed[call.childID] {
			continue
		}
		totals := sumDescendantTree(agyDir, call.childID, dbChildren, claimed)
		if len(totals) > 0 {
			out.ByCall[call.callID] = totals
			mergeModelTokens(out.ChildModels, totals)
		}
	}

	// 补齐 /swarm 成员和数据库里记录但未挂在 invoke_subagent 调用上的后代子会话。
	var extraRoots []string
	extraRoots = append(extraRoots, readSwarmMemberIDsDirect(agyDir, sid)...)
	extraRoots = append(extraRoots, dbChildren[sid]...)
	for _, cid := range extraRoots {
		if !IsSessionID(cid) || claimed[cid] {
			continue
		}
		totals := sumDescendantTree(agyDir, cid, dbChildren, claimed)
		if len(totals) > 0 {
			mergeModelTokens(out.Unmatched, totals)
			mergeModelTokens(out.ChildModels, totals)
		}
	}
	return out
}

func sumDescendantTree(agyDir, rootID string, dbChildren map[string][]string, claimed map[string]bool) map[string][3]int64 {
	return walkDescendantUsage(
		[]string{rootID},
		dbChildren,
		claimed,
		func(cid string) *transcriptUsageEntry {
			steps, err := readSteps(TranscriptPath(agyDir, cid))
			if err != nil {
				return nil
			}
			return summarizeTranscriptUsage(agyDir, cid, fileStat{}, steps)
		},
		func(cid string) []string { return readSwarmMemberIDsDirect(agyDir, cid) },
	)
}

func walkDescendantUsage(
	seeds []string,
	dbChildren map[string][]string,
	seen map[string]bool,
	readTranscript func(string) *transcriptUsageEntry,
	readSwarm func(string) []string,
) map[string][3]int64 {
	totals := map[string][3]int64{}
	var queue []string
	enqueue := func(ids []string) {
		for _, id := range ids {
			if IsSessionID(id) && !seen[id] {
				seen[id] = true
				queue = append(queue, id)
			}
		}
	}
	enqueue(seeds)
	for len(queue) > 0 {
		cid := queue[0]
		queue = queue[1:]
		if entry := readTranscript(cid); entry != nil {
			mergeModelTokens(totals, entry.byModel)
			enqueue(entry.invokedChildren)
		}
		enqueue(readSwarm(cid))
		enqueue(dbChildren[cid])
	}
	return totals
}

// StepUsage 是从 Antigravity transcript.jsonl 的单步 PLANNER_RESPONSE 提取的正交 token 用量。
type StepUsage struct {
	Ukey               string
	StepIndex          int
	Ts                 float64
	File               string
	SessionID          string
	ParentSessionID    string
	RootSessionID      string
	Model              string
	RawModel           string
	IsWorkerModel      bool
	Effort             string
	Agent              string
	FreshInputTokens   int64
	CachedInputTokens  int64
	CacheWrite5mTokens int64
	CacheWrite1hTokens int64
	CacheWriteTokens   int64
	OutputTokens       int64
	ReasoningTokens    int64
}

// ChildSessionRef 记录会话内部或辅助索引发现的直接后代关系。
type ChildSessionRef struct {
	ParentID string `json:"parent_id"`
	ChildID  string `json:"child_id"`
	Agent    string `json:"agent,omitempty"`
	Source   string `json:"source,omitempty"`
}

// PendingCallState 保存增量扫描跨越工具调用与结果之间的待配对调用。
type PendingCallState struct {
	ID        string         `json:"id"`
	StepIndex int            `json:"step_index"`
	Idx       int            `json:"idx"`
	ToolName  string         `json:"tool_name"`
	Args      map[string]any `json:"args,omitempty"`
}

// TranscriptUsageState 保存单个 Antigravity transcript.jsonl 的增量读取位点、文件指纹与模型归因状态。
type TranscriptUsageState struct {
	Offset          int64              `json:"offset,omitempty"`
	Scanned         bool               `json:"scanned,omitempty"`
	Ino             uint64             `json:"ino,omitempty"`
	MtimeNs         int64              `json:"mtime_ns,omitempty"`
	HeadAnchor      []byte             `json:"head_anchor,omitempty"`
	TailAnchor      []byte             `json:"tail_anchor,omitempty"`
	RealModel       string             `json:"real_model,omitempty"`
	Effort          string             `json:"effort,omitempty"`
	InvokedChildren []ChildSessionRef  `json:"invoked_children,omitempty"`
	PendingCalls    []PendingCallState `json:"pending_calls,omitempty"`
}

// TranscriptUsageResult 是单次增量扫描 Antigravity transcript.jsonl 的返回结果。
type TranscriptUsageResult struct {
	Steps     []StepUsage
	State     TranscriptUsageState
	FilesRead bool
}

// StableFileKey 返回不含主目录的稳定 transcript 标识（"<sessionID>/transcript.jsonl"）。
func StableFileKey(path string) string {
	if _, id, ok := ParseTranscriptPath(path); ok {
		return id + "/transcript.jsonl"
	}
	if strings.TrimSpace(path) == "" {
		return ""
	}
	return filepath.Base(filepath.Clean(path))
}

// AllTranscriptFiles 列出 agyDir/brain 下所有存在 transcript.jsonl 的会话文件路径（含顶层与后代子会话），按修改时间升序排序。
func AllTranscriptFiles(agyDir string) []string {
	if agyDir == "" {
		return nil
	}
	type timedFile struct {
		id   string
		path string
		ms   int64
	}
	seen := map[string]bool{}
	var list []timedFile
	add := func(id string) {
		if seen[id] || !IsSessionID(id) {
			return
		}
		p := TranscriptPath(agyDir, id)
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			return
		}
		seen[id] = true
		list = append(list, timedFile{id: id, path: p, ms: fi.ModTime().UnixMilli()})
	}
	entries, _ := os.ReadDir(filepath.Join(agyDir, "brain"))
	for _, e := range entries {
		add(e.Name())
	}
	for id := range readDBRows(agyDir) {
		add(id)
	}
	slices.SortStableFunc(list, func(a, b timedFile) int {
		if c := cmp.Compare(a.ms, b.ms); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	out := make([]string, len(list))
	for i, it := range list {
		out[i] = it.path
	}
	return out
}

// ScanTranscriptUsage 按 state.Offset 增量读取单个 Antigravity transcript.jsonl 的步骤用量与 invoke_subagent 子会话边。
// 文件被截断、原子替换或原地重写时校验 inode 与头尾锚点并自动回退到文件开头重扫。
func ScanTranscriptUsage(agyDir, path string, state TranscriptUsageState) (TranscriptUsageResult, error) {
	parsedDir, sid, ok := ParseTranscriptPath(path)
	if !ok {
		return TranscriptUsageResult{State: state}, fmt.Errorf("invalid agy transcript path: %q", path)
	}
	if agyDir == "" {
		agyDir = parsedDir
	}
	if unchanged, err := usageStateUnchanged(path, state); err != nil {
		return TranscriptUsageResult{State: state}, err
	} else if unchanged {
		return TranscriptUsageResult{State: state}, nil
	}

	f, realStat, err := openRegularFile(path)
	if err != nil {
		return TranscriptUsageResult{State: state}, err
	}
	defer f.Close()

	rewritten := usageStateRewritten(f, realStat, state)
	if rewritten {
		state = TranscriptUsageState{}
	}

	prevOffset := state.Offset
	steps, nextOffset, err := readTranscriptSteps(f, state.Offset, realStat.size)
	if err != nil {
		return TranscriptUsageResult{State: state}, err
	}
	headAnchor, tailAnchor, ok := refreshUsageAnchors(f, state, rewritten, prevOffset, nextOffset)
	if !ok {
		return TranscriptUsageResult{State: state}, io.ErrUnexpectedEOF
	}
	res := extractStepsUsage(agyDir, sid, path, steps, state)
	res.State.Offset = nextOffset
	res.State.Scanned = true
	res.State.Ino = realStat.ino
	res.State.MtimeNs = realStat.mtimeNs
	res.State.HeadAnchor, res.State.TailAnchor = headAnchor, tailAnchor
	res.FilesRead = true
	return res, nil
}

func usageStateUnchanged(path string, state TranscriptUsageState) (bool, error) {
	if !state.Scanned {
		return false, nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	st := statFromInfo(fi)
	if !st.regular {
		return false, os.ErrInvalid
	}
	sameMeta := (state.Ino == 0 || state.Ino == st.ino) &&
		(state.MtimeNs == 0 || state.MtimeNs == st.mtimeNs)
	return st.size == state.Offset && sameMeta, nil
}

func usageStateRewritten(f *os.File, realStat fileStat, state TranscriptUsageState) bool {
	if realStat.size < state.Offset {
		return true
	}
	if state.Offset <= 0 {
		return false
	}
	if (state.Ino != 0 || state.MtimeNs != 0) && (len(state.HeadAnchor) == 0 || len(state.TailAnchor) == 0) {
		return true
	}
	if state.Ino != 0 && state.Ino != realStat.ino {
		return true
	}
	return !anchorsMatch(f, state.Offset, state.HeadAnchor, state.TailAnchor)
}

func readTranscriptSteps(f *os.File, offset, size int64) ([]rawStep, int64, error) {
	var steps []rawStep
	nextOffset, err := readCompleteLinesFromFile(f, offset, size, func(line []byte) {
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			var st rawStep
			if json.Unmarshal(trimmed, &st) == nil {
				steps = append(steps, st)
			}
		}
	})
	if err != nil {
		return nil, offset, err
	}
	return steps, nextOffset, nil
}

func refreshUsageAnchors(f *os.File, state TranscriptUsageState, rewritten bool, prevOffset, nextOffset int64) ([]byte, []byte, bool) {
	if nextOffset <= 0 {
		return nil, nil, true
	}
	if !rewritten && nextOffset == prevOffset && len(state.HeadAnchor) > 0 && len(state.TailAnchor) > 0 {
		return state.HeadAnchor, state.TailAnchor, true
	}
	return readAnchors(f, nextOffset)
}

func extractStepsUsage(agyDir, sid, path string, steps []rawStep, state TranscriptUsageState) TranscriptUsageResult {
	seedZetaMetaState(agyDir, sid, &state)
	pending := restorePendingCalls(state.PendingCalls)
	childSeen := make(map[string]bool, len(state.InvokedChildren))
	for _, c := range state.InvokedChildren {
		childSeen[c.ChildID] = true
	}

	var out []StepUsage
	fileKey := StableFileKey(path)
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			pending.push(sid, st)
			if su, ok := stepToUsage(sid, fileKey, st, &state); ok {
				out = append(out, su)
			}
		case "GENERIC":
			if call, ok := pending.pop(st); ok {
				if cid := invokedChildID(agyDir, call, st); cid != "" && cid != sid && !childSeen[cid] {
					childSeen[cid] = true
					lbl := cmp.Or(labelFromCallArgs(DecodeToolArgs(call.tool.Args)), "subagent")
					state.InvokedChildren = append(state.InvokedChildren, ChildSessionRef{
						ParentID: sid,
						ChildID:  cid,
						Agent:    lbl,
						Source:   "invoke_subagent",
					})
				}
			}
		}
	}
	state.PendingCalls = savePendingCalls(pending)
	return TranscriptUsageResult{Steps: out, State: state}
}

func seedZetaMetaState(agyDir, sid string, state *TranscriptUsageState) {
	if state.RealModel != "" && state.Effort != "" {
		return
	}
	zmeta := ReadZetaMeta(agyDir, sid)
	if state.RealModel == "" && !isInternalWorkerModel(zmeta.Model) && realModelName(zmeta.Model) {
		state.RealModel = zmeta.Model
	}
	if state.Effort == "" && strings.TrimSpace(zmeta.Effort) != "" {
		state.Effort = strings.TrimSpace(zmeta.Effort)
	}
}

func restorePendingCalls(in []PendingCallState) callQueue {
	if len(in) == 0 {
		return nil
	}
	out := make(callQueue, 0, len(in))
	for _, p := range in {
		out = append(out, queuedCall{
			id:        p.ID,
			stepIndex: p.StepIndex,
			idx:       p.Idx,
			tool:      rawTool{Name: p.ToolName, Args: p.Args},
		})
	}
	return out
}

func savePendingCalls(q callQueue) []PendingCallState {
	if len(q) == 0 {
		return nil
	}
	out := make([]PendingCallState, 0, len(q))
	for _, c := range q {
		var args map[string]any
		if c.tool.Name == "invoke_subagent" {
			args = c.tool.Args
		}
		out = append(out, PendingCallState{
			ID:        c.id,
			StepIndex: c.stepIndex,
			Idx:       c.idx,
			ToolName:  c.tool.Name,
			Args:      args,
		})
	}
	return out
}

func stepToUsage(sid, fileKey string, st rawStep, state *TranscriptUsageState) (StepUsage, bool) {
	rawCW5m := max(int64(0), st.CacheWrite5mTokens)
	rawCW1h := max(int64(0), st.CacheWrite1hTokens)
	rawCWTotal := max(int64(0), st.CacheWriteTokens)
	if rawCWTotal == 0 && (rawCW5m > 0 || rawCW1h > 0) {
		rawCWTotal = rawCW5m + rawCW1h
	}
	inTok, outTok, cRead, cWrite := NormalizeUsage(st.InputTokens, st.OutputTokens, st.CacheReadTokens, rawCWTotal, st.ThoughtTokens)
	if rawCW5m == 0 && rawCW1h == 0 && cWrite > 0 {
		rawCW5m = cWrite
	}
	if inTok == 0 && outTok == 0 && cRead == 0 && cWrite == 0 && rawCW5m == 0 && rawCW1h == 0 {
		return StepUsage{}, false
	}

	worker := isInternalWorkerModel(st.Model)
	model := st.Model
	if (worker || !realModelName(model)) && state.RealModel != "" {
		model = state.RealModel
	}
	if !worker && realModelName(st.Model) {
		state.RealModel = st.Model
	}
	if st.Effort != "" {
		state.Effort = st.Effort
	}
	effort := cmp.Or(st.Effort, variantEffort(model), variantEffort(st.Model), state.Effort)

	return StepUsage{
		Ukey:               fmt.Sprintf("agy:%s:%d", sid, st.StepIndex),
		StepIndex:          st.StepIndex,
		Ts:                 parseAgyTimestampSeconds(st.CreatedAt),
		File:               fileKey,
		SessionID:          sid,
		Model:              model,
		RawModel:           st.Model,
		IsWorkerModel:      worker,
		Effort:             effort,
		FreshInputTokens:   inTok,
		CachedInputTokens:  cRead,
		CacheWrite5mTokens: rawCW5m,
		CacheWrite1hTokens: rawCW1h,
		CacheWriteTokens:   max(cWrite, rawCW5m+rawCW1h),
		OutputTokens:       outTok,
		ReasoningTokens:    max(int64(0), st.ThoughtTokens),
	}, true
}

func variantEffort(model string) string {
	if _, level, ok := sessionproto.SplitEffortVariant(model); ok {
		return level
	}
	return ""
}

func parseAgyTimestampSeconds(s string) float64 {
	if t, ok := parseAgyTime(s); ok {
		return float64(t.UnixMicro()) / 1e6
	}
	return 0
}

// SessionGraph 描述 agyDir 下全部顶层会话与 invoke_subagent / swarm / 数据库 / .zeta_meta.json 后代拓扑。
type SessionGraph struct {
	parents     map[string]string
	roots       map[string]string
	agents      map[string]string
	children    map[string][]string
	rootOrder   []string
	descendants map[string][]string
}

// RootOf 返回会话 sessionID 所属的顶层根会话 ID；若本身为顶层会话则返回 sessionID。
func (g *SessionGraph) RootOf(sessionID string) string {
	if g == nil {
		return sessionID
	}
	if r, ok := g.roots[sessionID]; ok && r != "" {
		return r
	}
	return sessionID
}

// ParentOf 返回会话 sessionID 的直接父会话 ID；顶层会话为空。
func (g *SessionGraph) ParentOf(sessionID string) string {
	if g == nil {
		return ""
	}
	return g.parents[sessionID]
}

// AgentOf 返回会话的角色标签（顶层为 "main"，子会话为 invoke_subagent / swarm 角色或 "subagent"）。
func (g *SessionGraph) AgentOf(sessionID string) string {
	if g == nil || g.parents[sessionID] == "" {
		return "main"
	}
	return cmp.Or(g.agents[sessionID], "subagent")
}

// RootSessions 返回全部有本地记录的顶层会话 ID 列表。
func (g *SessionGraph) RootSessions() []string {
	if g == nil {
		return nil
	}
	return slices.Clone(g.rootOrder)
}

// DescendantsOf 返回根会话 rootID 下按广度优先顺序排列的全部后代会话 ID（不含 rootID 自身）。
func (g *SessionGraph) DescendantsOf(rootID string) []string {
	if g == nil {
		return nil
	}
	return slices.Clone(g.descendants[rootID])
}

// BuildSessionGraph 结合 conversation_summaries.db、brain/*/.zeta_meta.json、swarm/members.json
// 与 invoke_subagent 调用边构建完整会话拓扑；当 invokedByParent 为 nil 时会读取本地记录提取 invoke_subagent 边。
func BuildSessionGraph(agyDir string, invokedByParent map[string][]ChildSessionRef) *SessionGraph {
	g := &SessionGraph{
		parents:     map[string]string{},
		roots:       map[string]string{},
		agents:      map[string]string{},
		children:    map[string][]string{},
		descendants: map[string][]string{},
	}
	if agyDir == "" {
		return g
	}
	allIDs, hasTranscript := collectSessionIDs(agyDir, invokedByParent)
	addEdge := g.makeEdgeAdder()

	applyInvokedEdges(agyDir, allIDs, hasTranscript, invokedByParent, addEdge)
	applySwarmEdges(agyDir, allIDs, addEdge)
	applyDBAndMetaEdges(agyDir, allIDs, addEdge)
	g.finalizeGraph(allIDs, hasTranscript)
	return g
}

func collectSessionIDs(agyDir string, invokedByParent map[string][]ChildSessionRef) ([]string, map[string]bool) {
	seen := map[string]bool{}
	hasTranscript := map[string]bool{}
	var ordered []string
	add := func(id string) {
		if !IsSessionID(id) || seen[id] {
			return
		}
		seen[id] = true
		ordered = append(ordered, id)
	}
	entries, _ := os.ReadDir(filepath.Join(agyDir, "brain"))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		add(e.Name())
	}
	for id := range readDBRows(agyDir) {
		add(id)
	}
	for pid, refs := range invokedByParent {
		add(pid)
		for _, r := range refs {
			add(r.ChildID)
		}
	}
	slices.Sort(ordered)
	for _, id := range ordered {
		if info, err := os.Stat(TranscriptPath(agyDir, id)); err == nil && !info.IsDir() {
			hasTranscript[id] = true
		}
	}
	return ordered, hasTranscript
}

func (g *SessionGraph) makeEdgeAdder() func(parent, child, agent string) {
	childSeen := map[string]bool{}
	return func(parent, child, agent string) {
		if !IsSessionID(parent) || !IsSessionID(child) || parent == child {
			return
		}
		if g.parents[child] == "" && !wouldCreateCycle(g.parents, parent, child) {
			g.parents[child] = parent
			key := parent + "\x00" + child
			if !childSeen[key] {
				childSeen[key] = true
				g.children[parent] = append(g.children[parent], child)
			}
		}
		if agent != "" && g.agents[child] == "" {
			g.agents[child] = agent
		}
	}
}

func wouldCreateCycle(parents map[string]string, parent, child string) bool {
	seen := map[string]bool{child: true}
	for cur := parent; cur != ""; cur = parents[cur] {
		if seen[cur] {
			return true
		}
		seen[cur] = true
	}
	return false
}

func applyInvokedEdges(
	agyDir string,
	allIDs []string,
	hasTranscript map[string]bool,
	invokedByParent map[string][]ChildSessionRef,
	addEdge func(parent, child, agent string),
) {
	if invokedByParent != nil {
		for pid, refs := range invokedByParent {
			for _, ref := range refs {
				addEdge(pid, ref.ChildID, ref.Agent)
			}
		}
		return
	}
	for _, pid := range allIDs {
		if !hasTranscript[pid] {
			continue
		}
		steps, err := readSteps(TranscriptPath(agyDir, pid))
		if err != nil {
			continue
		}
		for _, c := range collectSubagentCalls(agyDir, pid, steps, false) {
			lbl := cmp.Or(labelFromCallArgs(DecodeToolArgs(c.rawArgs)), "subagent")
			addEdge(pid, c.childID, lbl)
		}
	}
}

func applySwarmEdges(agyDir string, allIDs []string, addEdge func(parent, child, agent string)) {
	for _, pid := range allIDs {
		_, data, _, readErr := readRegularFileBounded(swarmMembersPath(agyDir, pid), maxSwarmMembersBytes)
		if readErr != "" {
			continue
		}
		roster, err := parseSwarmRoster(data)
		if err != nil {
			continue
		}
		for _, name := range sortedRosterNames(roster) {
			m := roster.Members[name]
			if m == nil || !IsSessionID(m.ConversationID) || m.ConversationID == pid {
				continue
			}
			role := cmp.Or(strings.TrimSpace(m.Role), strings.TrimSpace(name), "subagent")
			addEdge(pid, m.ConversationID, role)
		}
	}
}

func applyDBAndMetaEdges(agyDir string, allIDs []string, addEdge func(parent, child, agent string)) {
	for pid, children := range readDBChildren(agyDir) {
		for _, cid := range children {
			addEdge(pid, cid, "subagent")
		}
	}
	for _, cid := range allIDs {
		if pid := ReadZetaMeta(agyDir, cid).Parent; pid != "" {
			addEdge(pid, cid, "subagent")
		}
	}
}

func (g *SessionGraph) finalizeGraph(allIDs []string, hasTranscript map[string]bool) {
	for _, id := range allIDs {
		g.roots[id] = resolveRootID(g.parents, id)
	}
	for _, id := range allIDs {
		if g.parents[id] == "" && hasTranscript[id] {
			g.rootOrder = append(g.rootOrder, id)
		}
	}
	for _, root := range allIDs {
		if g.parents[root] != "" {
			continue
		}
		queue := append([]string(nil), g.children[root]...)
		seen := map[string]bool{root: true}
		var desc []string
		for i := 0; i < len(queue); i++ {
			cur := queue[i]
			if seen[cur] {
				continue
			}
			seen[cur] = true
			desc = append(desc, cur)
			queue = append(queue, g.children[cur]...)
		}
		if len(desc) > 0 {
			g.descendants[root] = desc
		}
	}
}

func resolveRootID(parents map[string]string, id string) string {
	cur := id
	seen := map[string]bool{cur: true}
	for {
		p := parents[cur]
		if p == "" || seen[p] {
			return cur
		}
		seen[p] = true
		cur = p
	}
}

// ReadSessionTreeUsage 读取根会话 rootID 及其全部后代会话（invoke_subagent、/swarm、数据库、.zeta_meta.json）的步骤用量。
func ReadSessionTreeUsage(agyDir, rootID string) ([]StepUsage, error) {
	if agyDir == "" || !IsSessionID(rootID) {
		return nil, nil
	}
	g := BuildSessionGraph(agyDir, nil)
	ids := append([]string{rootID}, g.DescendantsOf(rootID)...)
	var out []StepUsage
	for _, sid := range ids {
		steps, err := readWholeSessionUsage(agyDir, sid, g)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		out = append(out, steps...)
	}
	return out, nil
}

// WalkUsageSteps 扫描 agyDir 下全部顶层会话及其后代会话，逐条回调每个非零步骤用量（每个会话仅读取一次，已归属到根会话）。
func WalkUsageSteps(agyDir string, fn func(StepUsage) error) error {
	if agyDir == "" || fn == nil {
		return nil
	}
	stepsByID, invokedByParent, fileOrder, err := scanAllTranscriptSteps(agyDir)
	if err != nil {
		return err
	}
	g := BuildSessionGraph(agyDir, invokedByParent)
	visited := map[string]bool{}
	visit := func(sid string) error {
		if visited[sid] {
			return nil
		}
		visited[sid] = true
		return emitSessionSteps(stepsByID[sid], g.ParentOf(sid), g.RootOf(sid), g.AgentOf(sid), fn)
	}
	for _, root := range g.RootSessions() {
		if err := visit(root); err != nil {
			return err
		}
		for _, child := range g.DescendantsOf(root) {
			if err := visit(child); err != nil {
				return err
			}
		}
	}
	for _, sid := range fileOrder {
		if err := visit(sid); err != nil {
			return err
		}
	}
	return nil
}

func scanAllTranscriptSteps(agyDir string) (map[string][]StepUsage, map[string][]ChildSessionRef, []string, error) {
	files := AllTranscriptFiles(agyDir)
	stepsByID := make(map[string][]StepUsage, len(files))
	invokedByParent := make(map[string][]ChildSessionRef, len(files))
	fileOrder := make([]string, 0, len(files))
	for _, p := range files {
		_, sid, ok := ParseTranscriptPath(p)
		if !ok {
			continue
		}
		steps, err := readSteps(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, nil, nil, err
		}
		res := extractStepsUsage(agyDir, sid, p, steps, TranscriptUsageState{})
		stepsByID[sid] = res.Steps
		if len(res.State.InvokedChildren) > 0 {
			invokedByParent[sid] = res.State.InvokedChildren
		}
		fileOrder = append(fileOrder, sid)
	}
	return stepsByID, invokedByParent, fileOrder, nil
}

func emitSessionSteps(steps []StepUsage, parent, root, agent string, fn func(StepUsage) error) error {
	for _, su := range steps {
		su.ParentSessionID = parent
		su.RootSessionID = root
		su.Agent = agent
		if err := fn(su); err != nil {
			return err
		}
	}
	return nil
}

func readWholeSessionUsage(agyDir, sid string, g *SessionGraph) ([]StepUsage, error) {
	p := TranscriptPath(agyDir, sid)
	steps, err := readSteps(p)
	if err != nil {
		return nil, err
	}
	res := extractStepsUsage(agyDir, sid, p, steps, TranscriptUsageState{})
	parent := g.ParentOf(sid)
	root := g.RootOf(sid)
	agent := g.AgentOf(sid)
	for i := range res.Steps {
		res.Steps[i].ParentSessionID = parent
		res.Steps[i].RootSessionID = root
		res.Steps[i].Agent = agent
	}
	return res.Steps, nil
}
