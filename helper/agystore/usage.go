package agystore

import (
	"path/filepath"
	"sync"
)

const usageCacheMaxEntries = 1024

// SessionUsage 是某个 agy 会话落盘的主会话与全部后代子会话（invoke_subagent、/swarm 成员及嵌套子代理）累计用量。
// 每个 [3]int64 依次为未缓存输入、输出、缓存读取。
type SessionUsage struct {
	MainTotal       [3]int64
	MainLatestModel string
	ChildModels     map[string][3]int64
}

// SessionHistoryUsage 是历史回放时统计出的子会话用量及全量落盘基线。
type SessionHistoryUsage struct {
	ByCall      map[string]map[string][3]int64
	Unmatched   map[string][3]int64
	MainTotal   [3]int64
	ChildModels map[string][3]int64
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

// UsageReader 带 stat 缓存读取 agy 会话及全部后代子会话的落盘 token 累计。并发安全。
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

// ReadSession 读取主会话 sessionID 与其全部后代子会话（invoke_subagent、/swarm 成员、数据库后代）的落盘累计用量。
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

// HistoryUsage 统计父会话历史回放所需的子代理/swarm 用量与全量落盘基线。
func HistoryUsage(agyDir, parentTranscript string) SessionHistoryUsage {
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return emptyHistoryUsage()
	}
	return historyUsageFromSteps(agyDir, parentTranscript, steps)
}

// HistoryUsage 复用 ReadTimeline 已读解的父会话步骤统计子代理/swarm 用量与全量落盘基线，避免二次读解父记录。
func (tl *Timeline) HistoryUsage(agyDir, parentTranscript string) SessionHistoryUsage {
	if tl == nil || tl.steps == nil {
		return HistoryUsage(agyDir, parentTranscript)
	}
	return historyUsageFromSteps(agyDir, parentTranscript, tl.steps)
}

func emptyHistoryUsage() SessionHistoryUsage {
	return SessionHistoryUsage{
		ByCall:      map[string]map[string][3]int64{},
		Unmatched:   map[string][3]int64{},
		ChildModels: map[string][3]int64{},
	}
}

func historyUsageFromSteps(agyDir, parentTranscript string, steps []rawStep) SessionHistoryUsage {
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
