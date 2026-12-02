package agystore

import (
	"encoding/json"
	"maps"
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

type transcriptUsageEntry struct {
	stat            fileStat
	total           [3]int64
	byModel         map[string][3]int64
	latestModel     string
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
	r.mu.Lock()
	defer r.mu.Unlock()

	mainEntry := r.readTranscriptLocked(agyDir, sessionID)
	dbChildren := childrenMapFromRows(readDBRows(agyDir))

	seen := map[string]bool{sessionID: true}
	var queue []string
	enqueue := func(ids []string) {
		for _, id := range ids {
			if IsSessionID(id) && !seen[id] {
				seen[id] = true
				queue = append(queue, id)
			}
		}
	}
	if mainEntry != nil {
		enqueue(mainEntry.invokedChildren)
	}
	enqueue(r.readSwarmMembersLocked(agyDir, sessionID))
	enqueue(dbChildren[sessionID])

	childModels := map[string][3]int64{}
	for len(queue) > 0 {
		cid := queue[0]
		queue = queue[1:]
		entry := r.readTranscriptLocked(agyDir, cid)
		if entry != nil {
			mergeModelTokens(childModels, entry.byModel)
			enqueue(entry.invokedChildren)
		}
		enqueue(r.readSwarmMembersLocked(agyDir, cid))
		enqueue(dbChildren[cid])
	}

	out := &SessionUsage{ChildModels: childModels}
	if mainEntry != nil {
		out.MainTotal = mainEntry.total
		out.MainLatestModel = mainEntry.latestModel
	}
	return out
}

func (r *UsageReader) readTranscriptLocked(agyDir, sessionID string) *transcriptUsageEntry {
	path := TranscriptPath(agyDir, sessionID)
	st := statFile(path)
	if !st.exists || !st.regular {
		delete(r.files, path)
		return nil
	}
	if hit, ok := r.files[path]; ok && hit.stat == st {
		return hit
	}
	steps, err := readSteps(path)
	if err != nil {
		return nil
	}
	entry := summarizeTranscriptUsage(agyDir, sessionID, st, steps)
	if len(r.files) >= usageCacheMaxEntries {
		clear(r.files)
	}
	r.files[path] = entry
	return entry
}

func summarizeTranscriptUsage(agyDir, sessionID string, st fileStat, steps []rawStep) *transcriptUsageEntry {
	entry := &transcriptUsageEntry{
		stat:    st,
		byModel: map[string][3]int64{},
	}
	var pending callQueue
	for _, step := range steps {
		switch step.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			inTok, outTok, cacheRead, _ := NormalizeUsage(step.InputTokens, step.OutputTokens, step.CacheReadTokens, 0, step.ThoughtTokens)
			tok := [3]int64{inTok, outTok, cacheRead}
			entry.total[0] += tok[0]
			entry.total[1] += tok[1]
			entry.total[2] += tok[2]
			if realModelName(step.Model) {
				addModelTokens(entry.byModel, step.Model, tok)
				entry.latestModel = step.Model
			}
			pending.push(sessionID, step)
		case "GENERIC":
			if call, ok := pending.pop(step); ok {
				if cid := invokedChildID(agyDir, call, step); IsSessionID(cid) {
					entry.invokedChildren = append(entry.invokedChildren, cid)
				}
			}
		}
	}
	return entry
}

func (r *UsageReader) readSwarmMembersLocked(agyDir, sessionID string) []string {
	path := filepath.Join(agyDir, "brain", sessionID, ".system_generated", "swarm", "members.json")
	st := statFile(path)
	if !st.exists || !st.regular {
		delete(r.rosters, path)
		return nil
	}
	if hit, ok := r.rosters[path]; ok && hit.stat == st {
		return hit.ids
	}
	_, data, tooLarge, readErr := readRegularFileBounded(path, maxSwarmMembersBytes)
	if tooLarge || readErr != "" {
		return nil
	}
	ids := parseSwarmMemberIDs(data, sessionID)
	if len(r.rosters) >= usageCacheMaxEntries {
		clear(r.rosters)
	}
	r.rosters[path] = &rosterIDsEntry{stat: st, ids: ids}
	return ids
}

func parseSwarmMemberIDs(data []byte, selfID string) []string {
	var roster rawSwarmRoster
	if json.Unmarshal(data, &roster) != nil {
		return nil
	}
	var ids []string
	for _, m := range roster.Members {
		if m != nil && IsSessionID(m.ConversationID) && m.ConversationID != selfID {
			ids = append(ids, m.ConversationID)
		}
	}
	return ids
}

func readSwarmMemberIDsDirect(agyDir, sessionID string) []string {
	path := filepath.Join(agyDir, "brain", sessionID, ".system_generated", "swarm", "members.json")
	_, data, tooLarge, readErr := readRegularFileBounded(path, maxSwarmMembersBytes)
	if tooLarge || readErr != "" {
		return nil
	}
	return parseSwarmMemberIDs(data, sessionID)
}

func mergeModelTokens(dst, src map[string][3]int64) {
	for m, v := range src {
		addModelTokens(dst, m, v)
	}
}

// HistoryUsage 统计父会话历史回放所需的子代理/swarm 用量与全量落盘基线。
func HistoryUsage(agyDir, parentTranscript string) SessionHistoryUsage {
	out := SessionHistoryUsage{
		ByCall:      map[string]map[string][3]int64{},
		Unmatched:   map[string][3]int64{},
		ChildModels: map[string][3]int64{},
	}
	steps, err := readSteps(parentTranscript)
	if err != nil {
		return out
	}
	_, sid, _ := ParseTranscriptPath(parentTranscript)
	dbChildren := childrenMapFromRows(readDBRows(agyDir))
	claimed := map[string]bool{sid: true}

	var pending callQueue
	for _, st := range steps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
		case "PLANNER_RESPONSE":
			inTok, outTok, cacheRead, _ := NormalizeUsage(st.InputTokens, st.OutputTokens, st.CacheReadTokens, 0, st.ThoughtTokens)
			out.MainTotal[0] += inTok
			out.MainTotal[1] += outTok
			out.MainTotal[2] += cacheRead
			pending.push(sid, st)
		case "GENERIC":
			call, ok := pending.pop(st)
			if !ok {
				continue
			}
			childID := invokedChildID(agyDir, call, st)
			if !IsSessionID(childID) || claimed[childID] {
				continue
			}
			totals := sumDescendantTree(agyDir, childID, dbChildren, claimed)
			if len(totals) > 0 {
				out.ByCall[call.id] = totals
				mergeModelTokens(out.ChildModels, totals)
			}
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
	totals := map[string][3]int64{}
	queue := []string{rootID}
	claimed[rootID] = true
	enqueue := func(ids []string) {
		for _, id := range ids {
			if IsSessionID(id) && !claimed[id] {
				claimed[id] = true
				queue = append(queue, id)
			}
		}
	}
	for len(queue) > 0 {
		cid := queue[0]
		queue = queue[1:]
		if steps, err := readSteps(TranscriptPath(agyDir, cid)); err == nil {
			entry := summarizeTranscriptUsage(agyDir, cid, fileStat{}, steps)
			mergeModelTokens(totals, entry.byModel)
			enqueue(entry.invokedChildren)
		}
		enqueue(readSwarmMemberIDsDirect(agyDir, cid))
		enqueue(dbChildren[cid])
	}
	return maps.Clone(totals)
}
