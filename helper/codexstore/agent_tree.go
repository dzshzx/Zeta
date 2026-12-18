package codexstore

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	codexPathCacheMaxEntries = 2048
	codexScanCacheMaxEntries = 1024
	codexSnapCacheMaxEntries = 256
	codexMsgPreviewMaxRunes  = 400
	codexNotifErrorMaxRunes  = 512
)

func isSendInputToolName(name string) bool {
	switch harnessdef.NormalizeCodexCollabToolName(name) {
	case "send_input", "followup_task", "send_message":
		return true
	}
	return false
}

func isWaitAgentToolName(name string) bool {
	return harnessdef.NormalizeCodexCollabToolName(name) == "wait_agent"
}

func isCloseAgentToolName(name string) bool {
	switch harnessdef.NormalizeCodexCollabToolName(name) {
	case "close_agent", "interrupt_agent":
		return true
	}
	return false
}

func extractSendInputArgs(in map[string]any) (target, body string) {
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := in[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	target = str("id", "target", "agent_id", "agentId", "thread_id", "threadId", "receiver", "to", "receiver_thread_id", "receiverThreadId")
	body = str("message", "input", "content", "text", "prompt")
	if body == "" {
		if items, ok := in["items"].([]any); ok {
			var parts []string
			for _, it := range items {
				if m, ok := it.(map[string]any); ok {
					if s, ok := m["text"].(string); ok && strings.TrimSpace(s) != "" {
						parts = append(parts, strings.TrimSpace(s))
					}
				}
			}
			body = strings.TrimSpace(strings.Join(parts, "\n"))
		}
	}
	return target, body
}

func extractSpawnPrompt(in map[string]any) string {
	for _, k := range []string{"prompt", "message"} {
		if s, ok := in[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

type codexPendingSpawn struct {
	callID    string
	spec      subagentCallSpec
	preview   string
	truncated bool
	hasPrompt bool
	tsMs      int64
	timeStr   string
}

type codexSpawnEdge struct {
	callID    string
	childID   string
	spec      subagentCallSpec
	preview   string
	truncated bool
	hasPrompt bool
	tsMs      int64
	timeStr   string
}

type codexSendRecord struct {
	id        string
	target    string
	preview   string
	truncated bool
	tsMs      int64
	timeStr   string
}

type codexParentStamp struct {
	tsMs   int64
	lineNo int64
}

type codexParentTermSignal struct {
	tsMs      int64
	lineNo    int64
	kind      string
	summary   string
	errorText string
}

type codexRolloutScan struct {
	stat              fsutil.FileStat
	offset            int64
	lineNo            int64
	metaRole          string
	metaNickname      string
	model             string
	effort            string
	steps             int
	toolUses          int
	startedAt         int64
	updatedAt         int64
	lastActivity      string
	lastActivityKind  string
	lastAnswer        string
	lastAnswerTs      int64
	lastAnswerTime    string
	inTurn            bool
	completed         bool
	aborted           bool
	failed            bool
	errorText         string
	lastUserTs        int64
	lastAbortTs       int64
	pendingTools      map[string]string
	pendingToolNames  map[string]string
	pendingSpawns     map[string]codexPendingSpawn
	pendingSends      map[string]int
	pendingSendStamps map[string]codexParentStamp
	pendingCloses     map[string]int64
	pendingWaits      map[string]int64
	spawns            []codexSpawnEdge
	sends             []codexSendRecord
	closedTargets     map[string]int64
	childTerminals    map[string]codexParentTermSignal
	sendStamps        map[string]codexParentStamp
	threads           subAgentThreads
	own               ownLines
	nested            bool // exec 脚本里跑的命令都另有条目，步骤数按条目算
}

type codexTreeSnapEntry struct {
	fileStats       map[string]fsutil.FileStat
	missingIDs      []string
	missingDirStats map[string]fsutil.FileStat
	snap            *sessionproto.AgentTreeSnapshot
}

type codexScanCacheEntry struct {
	committed *codexRolloutScan
	view      *codexRolloutScan
}

// AgentTreeReader 是带文件级 stat 缓存、并发安全的 Codex 多层执行树只读读取器。
// 磁盘 I/O 期间不持锁，避免高频轮询重复全量扫描未变化的 rollout 文件。
type AgentTreeReader struct {
	pathMu    sync.Mutex
	pathCache map[string]string

	scanMu    sync.Mutex
	scanCache map[string]*codexScanCacheEntry
	scanReads int
	scanLines int64

	snapMu   sync.Mutex
	snaps    map[string]*codexTreeSnapEntry
	rebuilds int
}

// NewAgentTreeReader 构造 Codex 多层执行树读取器。
func NewAgentTreeReader() *AgentTreeReader {
	return &AgentTreeReader{
		pathCache: map[string]string{},
		scanCache: map[string]*codexScanCacheEntry{},
		snaps:     map[string]*codexTreeSnapEntry{},
	}
}

// Read 读取 Codex 会话 sessionID 的完整多层执行树快照（含 spawn_agent / send_input / 汇报消息预览）；无子代理时返回 nil。
func (r *AgentTreeReader) Read(codexDir, sessionID string) *sessionproto.AgentTreeSnapshot {
	return r.readSession(codexDir, sessionID, true)
}

// ReadSummary 读取 Codex 会话 sessionID 的轻量多层执行树快照（不含消息流）；无子代理时返回 nil。
func (r *AgentTreeReader) ReadSummary(codexDir, sessionID string) *sessionproto.AgentTreeSnapshot {
	return r.readSession(codexDir, sessionID, false)
}

func (r *AgentTreeReader) readSession(codexDir, sessionID string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
	if codexDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	modeBit := "0"
	if includeMessages {
		modeBit = "1"
	}
	baseKey := filepath.Clean(codexDir) + "\x00" + strings.ToLower(sessionID)
	snapKey := baseKey + "\x00" + modeBit

	r.snapMu.Lock()
	prev := r.snaps[snapKey]
	var fullPrev *codexTreeSnapEntry
	if !includeMessages {
		fullPrev = r.snaps[baseKey+"\x001"]
	}
	r.snapMu.Unlock()

	if prev != nil {
		if reuse, refreshedDirs := r.canReuseSnap(codexDir, prev); reuse {
			r.refreshSnapMissingDirs(snapKey, prev, refreshedDirs)
			return prev.snap
		}
	}
	if !includeMessages && fullPrev != nil {
		fullKey := baseKey + "\x001"
		if reuse, refreshedDirs := r.canReuseSnap(codexDir, fullPrev); reuse {
			r.refreshSnapMissingDirs(fullKey, fullPrev, refreshedDirs)
			return fullPrev.snap.Summary()
		}
	}

	built, entry := r.buildSessionTree(codexDir, sessionID, includeMessages)
	r.snapMu.Lock()
	r.rebuilds++
	if len(r.snaps) >= codexSnapCacheMaxEntries {
		clear(r.snaps)
	}
	if entry != nil {
		r.snaps[snapKey] = entry
	} else {
		delete(r.snaps, snapKey)
	}
	r.snapMu.Unlock()
	return built
}

func (r *AgentTreeReader) refreshSnapMissingDirs(snapKey string, prev *codexTreeSnapEntry, refreshedDirs map[string]fsutil.FileStat) {
	if refreshedDirs == nil {
		return
	}
	r.snapMu.Lock()
	if r.snaps[snapKey] == prev {
		cp := *prev
		cp.missingDirStats = refreshedDirs
		r.snaps[snapKey] = &cp
	}
	r.snapMu.Unlock()
}

func (r *AgentTreeReader) canReuseSnap(codexDir string, prev *codexTreeSnapEntry) (reuse bool, refreshedDirs map[string]fsutil.FileStat) {
	if prev == nil {
		return false, nil
	}
	for p, want := range prev.fileStats {
		if fsutil.StatFile(p) != want {
			return false, nil
		}
	}
	if len(prev.missingIDs) == 0 {
		return true, nil
	}
	dirChanged := len(prev.missingDirStats) == 0
	for dir, want := range prev.missingDirStats {
		if fsutil.StatDir(dir) != want {
			dirChanged = true
			break
		}
	}
	if !dirChanged {
		return true, nil
	}
	// 先采样目录 stat 再单次遍历批量查找 missingIDs，既避免 O(M×F) 遍历也避免竞态漏检新文件。
	freshDirs := collectCodexMissingDirStats(codexDir, prev.fileStats)
	if len(r.findRolloutPathsBatch(codexDir, prev.missingIDs)) > 0 {
		return false, nil
	}
	return true, freshDirs
}

func collectCodexMissingDirStats(codexDir string, fileStats map[string]fsutil.FileStat) map[string]fsutil.FileStat {
	stats := map[string]fsutil.FileStat{}
	add := func(dir string) {
		if dir == "" {
			return
		}
		if _, seen := stats[dir]; !seen {
			stats[dir] = fsutil.StatDir(dir)
		}
	}
	for _, dir := range WatchDirs(codexDir, 32) {
		if dir != codexDir {
			add(dir)
		}
	}
	add(filepath.Join(codexDir, "archived_sessions"))
	for p := range fileStats {
		add(filepath.Dir(p))
	}
	return stats
}

func (r *AgentTreeReader) findRolloutPathsBatch(codexDir string, ids []string) map[string]string {
	if codexDir == "" || len(ids) == 0 {
		return nil
	}
	cleanDir := filepath.Clean(codexDir)
	want := make(map[string]struct{}, len(ids))
	found := map[string]string{}
	for _, id := range ids {
		if !IsSessionID(id) {
			continue
		}
		lower := strings.ToLower(id)
		if _, ok := found[lower]; ok {
			continue
		}
		if _, ok := want[lower]; ok {
			continue
		}
		r.pathMu.Lock()
		cached := r.pathCache[cleanDir+"\x00"+lower]
		r.pathMu.Unlock()
		if cached != "" {
			if st := fsutil.StatFile(cached); st.Exists && st.Regular {
				found[lower] = cached
				continue
			}
		}
		want[lower] = struct{}{}
	}
	if len(want) == 0 {
		return found
	}
	walkMissingRollouts(codexDir, want, found)
	if len(found) > 0 {
		r.cacheRolloutPaths(cleanDir, found)
	}
	return found
}

func walkMissingRollouts(codexDir string, want map[string]struct{}, found map[string]string) {
	match := func(path string) bool {
		_, gotID, ok := ParseTranscriptPath(path)
		if !ok {
			return true
		}
		lower := strings.ToLower(gotID)
		if _, needed := want[lower]; needed {
			found[lower] = path
			delete(want, lower)
			return len(want) > 0
		}
		return true
	}
	walkRolloutDir(filepath.Join(codexDir, "sessions"), match)
	if len(want) > 0 {
		walkRolloutDir(filepath.Join(codexDir, "archived_sessions"), match)
	}
}

func (r *AgentTreeReader) cacheRolloutPaths(cleanDir string, found map[string]string) {
	r.pathMu.Lock()
	if len(r.pathCache)+len(found) >= codexPathCacheMaxEntries {
		clear(r.pathCache)
	}
	for lower, p := range found {
		r.pathCache[cleanDir+"\x00"+lower] = p
	}
	r.pathMu.Unlock()
}

func (r *AgentTreeReader) resolveRolloutPath(codexDir, id string) string {
	p, _ := r.resolveRolloutPathWithStat(codexDir, id)
	return p
}

func (r *AgentTreeReader) resolveRolloutPathWithStat(codexDir, id string) (string, fsutil.FileStat) {
	if codexDir == "" || !IsSessionID(id) {
		return "", fsutil.FileStat{}
	}
	key := filepath.Clean(codexDir) + "\x00" + strings.ToLower(id)
	r.pathMu.Lock()
	cached := r.pathCache[key]
	r.pathMu.Unlock()
	if cached != "" {
		if st := fsutil.StatFile(cached); st.Exists && st.Regular {
			return cached, st
		}
	}
	files := RecordsNamed(codexDir, id)
	if len(files) == 0 {
		if cached != "" {
			r.pathMu.Lock()
			delete(r.pathCache, key)
			r.pathMu.Unlock()
		}
		return "", fsutil.FileStat{}
	}
	found := files[0]
	st := fsutil.StatFile(found)
	if !st.Exists || !st.Regular {
		if cached != "" {
			r.pathMu.Lock()
			if r.pathCache[key] == cached {
				delete(r.pathCache, key)
			}
			r.pathMu.Unlock()
		}
		return "", fsutil.FileStat{}
	}
	r.pathMu.Lock()
	if len(r.pathCache) >= codexPathCacheMaxEntries {
		clear(r.pathCache)
	}
	r.pathCache[key] = found
	r.pathMu.Unlock()
	return found, st
}

type discoveredCodexNode struct {
	id       string
	parentID string
	depth    int
	spawn    codexSpawnEdge
}

type codexDiscoveredTree struct {
	nodes   map[string]*discoveredCodexNode
	order   []string
	depthOf map[string]int
	scans   map[string]*codexRolloutScan
	paths   map[string]string
}

func (r *AgentTreeReader) buildSessionTree(codexDir, sessionID string, includeMessages bool) (*sessionproto.AgentTreeSnapshot, *codexTreeSnapEntry) {
	rootPath, rootStat := r.resolveRolloutPathWithStat(codexDir, sessionID)
	if rootPath == "" {
		return nil, nil
	}
	entry := &codexTreeSnapEntry{
		fileStats: map[string]fsutil.FileStat{rootPath: rootStat},
	}
	tree := r.discoverCodexTree(codexDir, sessionID, rootPath, entry)
	if len(entry.missingIDs) > 0 {
		entry.missingDirStats = collectCodexMissingDirStats(codexDir, entry.fileStats)
	}
	if len(tree.order) == 0 {
		entry.snap = nil
		return nil, entry
	}
	builtByID, alerts := computeCodexNodesAndAlerts(codexDir, sessionID, tree, entry.fileStats)
	snap := assembleCodexSnapshot(codexDir, sessionID, tree, builtByID, alerts, includeMessages)
	entry.snap = snap
	return snap, entry
}

func (r *AgentTreeReader) discoverCodexTree(
	codexDir, sessionID, rootPath string,
	entry *codexTreeSnapEntry,
) codexDiscoveredTree {
	tree := codexDiscoveredTree{
		nodes:   map[string]*discoveredCodexNode{},
		depthOf: map[string]int{sessionID: 0},
		scans:   map[string]*codexRolloutScan{},
		paths:   map[string]string{sessionID: rootPath},
	}
	loadScan := func(id string) *codexRolloutScan {
		if sc, ok := tree.scans[id]; ok {
			return sc
		}
		p, resolved := tree.paths[id]
		var st fsutil.FileStat
		if !resolved {
			p, st = r.resolveRolloutPathWithStat(codexDir, id)
			tree.paths[id] = p
		} else if p != "" {
			var hasStat bool
			if st, hasStat = entry.fileStats[p]; !hasStat {
				st = fsutil.StatFile(p)
			}
		}
		if p == "" || !st.Exists || !st.Regular {
			tree.paths[id] = ""
			entry.missingIDs = append(entry.missingIDs, id)
			tree.scans[id] = nil
			return nil
		}
		entry.fileStats[p] = st
		sc := r.readRolloutScan(codexDir, p, st)
		tree.scans[id] = sc
		return sc
	}

	queue := []string{sessionID}
	visited := map[string]bool{sessionID: true}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		sc := loadScan(cur)
		if sc == nil {
			continue
		}
		var newIDs []string
		for _, sp := range sc.spawns {
			cid := sp.childID
			if !IsSessionID(cid) || cid == sessionID || cid == cur || visited[cid] {
				continue
			}
			visited[cid] = true
			d := tree.depthOf[cur] + 1
			tree.depthOf[cid] = d
			tree.nodes[cid] = &discoveredCodexNode{
				id:       cid,
				parentID: cur,
				depth:    d,
				spawn:    sp,
			}
			tree.order = append(tree.order, cid)
			queue = append(queue, cid)
			newIDs = append(newIDs, cid)
		}
		if len(newIDs) > 0 {
			found := r.findRolloutPathsBatch(codexDir, newIDs)
			for _, cid := range newIDs {
				tree.paths[cid] = found[strings.ToLower(cid)]
			}
		}
	}
	for _, id := range tree.order {
		loadScan(id)
	}
	return tree
}

func codexScanCutoffTs(sc *codexRolloutScan) int64 {
	if sc == nil {
		return 0
	}
	return max(sc.lastUserTs, sc.lastAbortTs)
}

func computeCodexAncestorStopInfo(sessionID string, tree codexDiscoveredTree) (cutoffTs map[string]int64, aborted map[string]bool) {
	cutoffTs = make(map[string]int64, len(tree.order)+1)
	aborted = make(map[string]bool, len(tree.order)+1)
	rootScan := tree.scans[sessionID]
	cutoffTs[sessionID] = codexScanCutoffTs(rootScan)
	aborted[sessionID] = rootScan != nil && rootScan.aborted
	for _, id := range tree.order {
		pid := tree.nodes[id].parentID
		sc := tree.scans[id]
		cutoffTs[id] = max(cutoffTs[pid], codexScanCutoffTs(sc))
		aborted[id] = aborted[pid] || (sc != nil && sc.aborted)
	}
	return cutoffTs, aborted
}

func isNewerCodexStamp(cur, prev codexParentStamp) bool {
	return cur.tsMs > prev.tsMs || (cur.tsMs == prev.tsMs && cur.lineNo >= prev.lineNo)
}

func resolveCodexParentSignals(
	pScan *codexRolloutScan,
	dn *discoveredCodexNode,
	sc *codexRolloutScan,
) (closeTs int64, term codexParentTermSignal, lastSend codexParentStamp) {
	if pScan == nil || dn == nil {
		return 0, codexParentTermSignal{}, codexParentStamp{}
	}
	closeTs = max(pScan.closedTargets[dn.id], pScan.closedTargets[strings.ToLower(dn.id)])

	candidates := make([]string, 0, 3)
	candidates = append(candidates, strings.ToLower(dn.id))
	if sc != nil && strings.TrimSpace(sc.metaNickname) != "" {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(sc.metaNickname)))
	}
	if desc := strings.TrimSpace(dn.spawn.spec.description); desc != "" {
		candidates = append(candidates, strings.ToLower(desc))
	}
	for _, key := range candidates {
		if t, ok := pScan.childTerminals[key]; ok {
			if term.kind == "" || isNewerCodexStamp(codexParentStamp{tsMs: t.tsMs, lineNo: t.lineNo}, codexParentStamp{tsMs: term.tsMs, lineNo: term.lineNo}) {
				term = t
			}
		}
		if s, ok := pScan.sendStamps[key]; ok {
			if isNewerCodexStamp(s, lastSend) {
				lastSend = s
			}
		}
	}
	return closeTs, term, lastSend
}

func codexParentStoppedAfter(
	dn *discoveredCodexNode,
	sc *codexRolloutScan,
	lastSend codexParentStamp,
	parentCutoffTs int64,
	parentAborted bool,
) bool {
	childRefTs := dn.spawn.tsMs
	if sc != nil && sc.updatedAt > 0 {
		childRefTs = sc.updatedAt
	}
	if lastSend.tsMs > childRefTs {
		childRefTs = lastSend.tsMs
	}
	if childRefTs > 0 && parentCutoffTs > childRefTs {
		return true
	}
	return parentAborted && (parentCutoffTs == 0 || childRefTs == 0 || parentCutoffTs >= childRefTs)
}

func computeCodexNodesAndAlerts(
	codexDir, sessionID string,
	tree codexDiscoveredTree,
	fileStats map[string]fsutil.FileStat,
) (map[string]sessionproto.AgentTreeNode, []sessionproto.AgentTreeAlert) {
	builtByID := make(map[string]sessionproto.AgentTreeNode, len(tree.order))
	hasRunningDesc := map[string]bool{}
	hasWaitingDesc := map[string]bool{}
	ancestorCutoffTs, ancestorAborted := computeCodexAncestorStopInfo(sessionID, tree)
	var alerts []sessionproto.AgentTreeAlert

	for i := len(tree.order) - 1; i >= 0; i-- {
		id := tree.order[i]
		dn := tree.nodes[id]
		pid := dn.parentID
		sc := tree.scans[id]
		closeTs, term, lastSend := resolveCodexParentSignals(tree.scans[pid], dn, sc)
		parentStopped := codexParentStoppedAfter(dn, sc, lastSend, ancestorCutoffTs[pid], ancestorAborted[pid])
		status, waitReason, failure := computeCodexNodeStatus(
			sc, closeTs, parentStopped, hasRunningDesc[id], hasWaitingDesc[id], term, lastSend,
		)
		if status == sessionproto.AgentNodeRunning || hasRunningDesc[id] {
			hasRunningDesc[pid] = true
		}
		if status == sessionproto.AgentNodeWaiting || hasWaitingDesc[id] {
			hasWaitingDesc[pid] = true
		}

		node := buildCodexTreeNode(codexDir, dn, sc, fileStats[tree.paths[id]], status, waitReason, failure, term, lastSend)
		builtByID[id] = node
		if a, ok := node.FailureAlert(); ok {
			alerts = append(alerts, a)
		}
	}
	slices.Reverse(alerts)
	return builtByID, alerts
}

func buildCodexTreeNode(
	codexDir string,
	dn *discoveredCodexNode,
	sc *codexRolloutScan,
	st fsutil.FileStat,
	status, waitReason string,
	failure *sessionproto.AgentFailure,
	term codexParentTermSignal,
	lastSend codexParentStamp,
) sessionproto.AgentTreeNode {
	typeName := dn.spawn.spec.agentType
	role := dn.spawn.spec.description
	model := dn.spawn.spec.model
	trMtime := st.MtimeNs / int64(time.Millisecond)

	var steps, toolUses int
	var activity, activityKind, summary string
	var startedAt, updatedAt int64
	if sc != nil {
		typeName = cmp.Or(sc.metaRole, typeName)
		role = cmp.Or(sc.metaNickname, role)
		model = cmp.Or(sc.model, model)
		steps = sc.steps
		toolUses = sc.toolUses
		startedAt = sc.startedAt
		updatedAt = sc.updatedAt
		if status == sessionproto.AgentNodeRunning {
			activity = sc.lastActivity
			activityKind = sc.lastActivityKind
		}
		if sc.lastAnswer != "" {
			summary = fsutil.TruncateRunes(strings.TrimSpace(sc.lastAnswer), sessionproto.AgentNodeSummaryMaxRunes)
		}
	}
	if status == sessionproto.AgentNodeCompleted && summary == "" && strings.TrimSpace(term.summary) != "" {
		summary = fsutil.TruncateRunes(strings.TrimSpace(term.summary), sessionproto.AgentNodeSummaryMaxRunes)
	}
	label := cmp.Or(role, typeName, ReadTitle(codexDir, dn.id), dn.id)
	if startedAt == 0 {
		startedAt = dn.spawn.tsMs
	}
	if updatedAt == 0 {
		updatedAt = cmp.Or(trMtime, max(startedAt, term.tsMs, lastSend.tsMs))
	}
	return sessionproto.AgentTreeNode{
		ID:              dn.id,
		ParentID:        dn.parentID,
		Depth:           dn.depth,
		TypeName:        typeName,
		Role:            role,
		Label:           label,
		Model:           model,
		Status:          status,
		WaitReason:      waitReason,
		Steps:           steps,
		ToolUses:        toolUses,
		Activity:        activity,
		ActivityKind:    activityKind,
		Summary:         summary,
		Failure:         failure,
		StartedAt:       startedAt,
		UpdatedAt:       updatedAt,
		TranscriptMtime: trMtime,
	}
}

func assembleCodexSnapshot(
	codexDir, sessionID string,
	tree codexDiscoveredTree,
	builtByID map[string]sessionproto.AgentTreeNode,
	alerts []sessionproto.AgentTreeAlert,
	includeMessages bool,
) *sessionproto.AgentTreeSnapshot {
	outNodes := make([]sessionproto.AgentTreeNode, 0, len(tree.order))
	labelOf := make(map[string]string, len(tree.order)+1)
	labelOf[sessionID] = cmp.Or(ReadTitle(codexDir, sessionID), "main")
	inTree := make(map[string]bool, len(tree.order)+1)
	inTree[sessionID] = true

	for _, id := range tree.order {
		n := builtByID[id]
		outNodes = append(outNodes, n)
		labelOf[id] = n.Label
		inTree[id] = true
	}

	var outMsgs []sessionproto.AgentTreeMessage
	if includeMessages {
		outMsgs = assembleCodexTreeMessages(sessionID, tree, inTree, labelOf, builtByID)
	}
	return sessionproto.NewAgentTreeSnapshot(sessionID, outNodes, outMsgs, alerts, len(outMsgs))
}

func hasCodexNonWaitTool(sc *codexRolloutScan) bool {
	for _, name := range sc.pendingToolNames {
		if !isWaitAgentToolName(name) && !isSubagentToolName(name) {
			return true
		}
	}
	return false
}

func isCodexParentTermActive(
	sc *codexRolloutScan,
	term codexParentTermSignal,
	lastSend codexParentStamp,
	hasRunningDesc, hasWaitingDesc bool,
) bool {
	if term.kind == "" || hasRunningDesc || hasWaitingDesc {
		return false
	}
	if sc != nil && sc.updatedAt > term.tsMs {
		return false
	}
	if lastSend.tsMs > term.tsMs {
		return false
	}
	if lastSend.tsMs == term.tsMs && lastSend.lineNo > term.lineNo {
		return false
	}
	return true
}

func codexStatusFromParentTerm(term codexParentTermSignal) (status, waitReason string, failure *sessionproto.AgentFailure) {
	switch term.kind {
	case "completed":
		return sessionproto.AgentNodeCompleted, "", nil
	case "failed":
		errText := cmp.Or(strings.TrimSpace(term.errorText), "subagent errored")
		return sessionproto.AgentNodeFailed, "", sessionproto.ClassifyAgentFailure(errText)
	default:
		return sessionproto.AgentNodeStopped, "", nil
	}
}

func isCodexClosedByParent(sc *codexRolloutScan, closeTs int64, lastSend codexParentStamp) bool {
	if closeTs <= 0 {
		return false
	}
	if sc != nil && sc.updatedAt > closeTs {
		return false
	}
	return lastSend.tsMs == 0 || lastSend.tsMs <= closeTs
}

func computeCodexNodeStatus(
	sc *codexRolloutScan,
	closeTs int64,
	parentStoppedAfter bool,
	hasRunningDesc, hasWaitingDesc bool,
	term codexParentTermSignal,
	lastSend codexParentStamp,
) (status, waitReason string, failure *sessionproto.AgentFailure) {
	termActive := isCodexParentTermActive(sc, term, lastSend, hasRunningDesc, hasWaitingDesc)
	closedByParent := isCodexClosedByParent(sc, closeTs, lastSend)
	if sc == nil {
		if hasRunningDesc || hasWaitingDesc {
			return sessionproto.AgentNodeWaiting, "subagent", nil
		}
		if termActive {
			return codexStatusFromParentTerm(term)
		}
		if closedByParent || parentStoppedAfter {
			return sessionproto.AgentNodeStopped, "", nil
		}
		return sessionproto.AgentNodeRunning, "", nil
	}
	if sc.failed && sc.errorText != "" {
		return sessionproto.AgentNodeFailed, "", sessionproto.ClassifyAgentFailure(sc.errorText)
	}
	if sc.aborted {
		return sessionproto.AgentNodeStopped, "", nil
	}
	if closedByParent {
		if sc.completed && !sc.inTurn {
			return sessionproto.AgentNodeCompleted, "", nil
		}
		if termActive {
			return codexStatusFromParentTerm(term)
		}
		return sessionproto.AgentNodeStopped, "", nil
	}
	if hasRunningDesc || hasWaitingDesc {
		if hasCodexNonWaitTool(sc) {
			return sessionproto.AgentNodeRunning, "", nil
		}
		return sessionproto.AgentNodeWaiting, "subagent", nil
	}
	if sc.completed && len(sc.pendingTools) == 0 {
		return sessionproto.AgentNodeCompleted, "", nil
	}
	if termActive {
		return codexStatusFromParentTerm(term)
	}
	if parentStoppedAfter {
		return sessionproto.AgentNodeStopped, "", nil
	}
	return sessionproto.AgentNodeRunning, "", nil
}

type codexMsgBuilder struct {
	tree    codexDiscoveredTree
	inTree  map[string]bool
	labelOf map[string]string
	dedup   map[string]sessionproto.AgentTreeMessage
}

func (b *codexMsgBuilder) add(m sessionproto.AgentTreeMessage) {
	if m.ID == "" || m.Preview == "" {
		return
	}
	if _, exists := b.dedup[m.ID]; !exists {
		b.dedup[m.ID] = m
	}
}

func (b *codexMsgBuilder) resolveTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if b.inTree[raw] {
		return raw
	}
	for _, id := range b.tree.order {
		if strings.EqualFold(id, raw) || strings.EqualFold(b.labelOf[id], raw) {
			return id
		}
	}
	return ""
}

func (b *codexMsgBuilder) kindByDepth(fromID, toID string) string {
	if !b.inTree[fromID] || !b.inTree[toID] {
		return "message"
	}
	return sessionproto.AgentMessageKindByDepth(b.tree.depthOf[fromID], b.tree.depthOf[toID])
}

func assembleCodexTreeMessages(
	rootID string,
	tree codexDiscoveredTree,
	inTree map[string]bool,
	labelOf map[string]string,
	built map[string]sessionproto.AgentTreeNode,
) []sessionproto.AgentTreeMessage {
	b := &codexMsgBuilder{
		tree:    tree,
		inTree:  inTree,
		labelOf: labelOf,
		dedup:   map[string]sessionproto.AgentTreeMessage{},
	}
	for _, id := range tree.order {
		b.appendSpawnAndReport(id, tree.nodes[id], built[id], tree.scans[id])
	}
	b.appendSends(rootID, tree.scans[rootID])
	for _, id := range tree.order {
		b.appendSends(id, tree.scans[id])
	}

	out := make([]sessionproto.AgentTreeMessage, 0, len(b.dedup))
	for _, m := range b.dedup {
		out = append(out, m)
	}
	sessionproto.SortAgentTreeMessages(out)
	return out
}

func (b *codexMsgBuilder) appendSpawnAndReport(
	id string,
	dn *discoveredCodexNode,
	node sessionproto.AgentTreeNode,
	sc *codexRolloutScan,
) {
	pid := dn.parentID
	if dn.spawn.hasPrompt {
		b.add(sessionproto.AgentTreeMessage{
			ID:        "spawn-" + cmp.Or(dn.spawn.callID, id),
			NodeID:    pid,
			FromID:    pid,
			FromLabel: b.labelOf[pid],
			ToID:      id,
			ToLabel:   b.labelOf[id],
			Kind:      "delegate",
			Title:     b.labelOf[id],
			Preview:   dn.spawn.preview,
			Truncated: dn.spawn.truncated,
			Read:      true,
			Timestamp: dn.spawn.tsMs,
			Time:      dn.spawn.timeStr,
		})
	}
	if node.Status == sessionproto.AgentNodeCompleted && sc != nil && strings.TrimSpace(sc.lastAnswer) != "" {
		preview, trunc := fsutil.ClipPreview(strings.TrimSpace(sc.lastAnswer), codexMsgPreviewMaxRunes)
		b.add(sessionproto.AgentTreeMessage{
			ID:        "report-" + id,
			NodeID:    id,
			FromID:    id,
			FromLabel: b.labelOf[id],
			ToID:      pid,
			ToLabel:   b.labelOf[pid],
			Kind:      "report",
			Title:     b.labelOf[id],
			Preview:   preview,
			Truncated: trunc,
			Read:      true,
			Timestamp: sc.lastAnswerTs,
			Time:      sc.lastAnswerTime,
		})
	}
}

func (b *codexMsgBuilder) appendSends(ownerID string, sc *codexRolloutScan) {
	if sc == nil {
		return
	}
	for _, sm := range sc.sends {
		toID := b.resolveTarget(sm.target)
		toLabel := sm.target
		if toID != "" {
			toLabel = b.labelOf[toID]
		} else {
			toID = sm.target
		}
		b.add(sessionproto.AgentTreeMessage{
			ID:        sm.id,
			NodeID:    ownerID,
			FromID:    ownerID,
			FromLabel: b.labelOf[ownerID],
			ToID:      toID,
			ToLabel:   toLabel,
			Kind:      b.kindByDepth(ownerID, toID),
			Preview:   sm.preview,
			Truncated: sm.truncated,
			Read:      true,
			Timestamp: sm.tsMs,
			Time:      sm.timeStr,
		})
	}
}

func (r *AgentTreeReader) readRolloutScan(codexDir, path string, st fsutil.FileStat) *codexRolloutScan {
	if !st.Exists || !st.Regular {
		return nil
	}
	r.scanMu.Lock()
	hit := r.scanCache[path]
	if hit != nil && hit.view.stat == st {
		view := hit.view
		r.scanMu.Unlock()
		return view
	}
	r.scanMu.Unlock()

	var committed, view *codexRolloutScan
	var linesRead int64
	if strings.HasSuffix(path, ".zst") {
		z := scanCodexZstRollout(codexDir, path, st)
		committed, view = z, z
		if z != nil {
			linesRead = z.lineNo
		}
	} else {
		var base codexRolloutScan
		if hit != nil && st.Size >= hit.committed.offset && hit.committed.offset > 0 &&
			(hit.committed.stat.Ino == 0 || st.Ino == hit.committed.stat.Ino) {
			base = cloneCodexScan(hit.committed)
		} else {
			base = newCodexScan()
		}
		committed, view, linesRead = scanCodexPlainRolloutFrom(codexDir, path, base)
	}
	if committed == nil {
		if hit != nil {
			return hit.view
		}
		return nil
	}

	r.scanMu.Lock()
	r.scanReads++
	r.scanLines += linesRead
	if len(r.scanCache) >= codexScanCacheMaxEntries {
		clear(r.scanCache)
	}
	r.scanCache[path] = &codexScanCacheEntry{committed: committed, view: view}
	r.scanMu.Unlock()
	return view
}

func newCodexScan() codexRolloutScan {
	return codexRolloutScan{
		pendingTools:     map[string]string{},
		pendingToolNames: map[string]string{},
		pendingSpawns:    map[string]codexPendingSpawn{},
		pendingSends:     map[string]int{},
		pendingCloses:    map[string]int64{},
		closedTargets:    map[string]int64{},
	}
}

func cloneCodexScan(src *codexRolloutScan) codexRolloutScan {
	cp := *src
	cp.pendingTools = maps.Clone(src.pendingTools)
	cp.pendingToolNames = maps.Clone(src.pendingToolNames)
	cp.pendingSpawns = maps.Clone(src.pendingSpawns)
	cp.pendingSends = maps.Clone(src.pendingSends)
	cp.pendingSendStamps = maps.Clone(src.pendingSendStamps)
	cp.pendingCloses = maps.Clone(src.pendingCloses)
	cp.pendingWaits = maps.Clone(src.pendingWaits)
	cp.closedTargets = maps.Clone(src.closedTargets)
	cp.childTerminals = maps.Clone(src.childTerminals)
	cp.sendStamps = maps.Clone(src.sendStamps)
	cp.spawns = slices.Clone(src.spawns)
	cp.sends = slices.Clone(src.sends)
	cp.threads = maps.Clone(src.threads)
	return cp
}

func scanCodexPlainRolloutFrom(codexDir, path string, state codexRolloutScan) (committed, view *codexRolloutScan, linesRead int64) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, nil, 0
	}
	defer rr.Close()
	fi, err := rr.file.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, nil, 0
	}
	st := fsutil.StatFromInfo(fi)
	if st.Size < state.offset || (state.stat.Ino != 0 && st.Ino != state.stat.Ino) {
		state = newCodexScan()
	}
	if state.offset > 0 {
		if _, err := rr.file.Seek(state.offset, io.SeekStart); err != nil {
			return nil, nil, 0
		}
		rr.r.Reset(rr.file)
	}
	var eofLine *rolloutLine
	for {
		line, rerr := rr.nextLine()
		if len(line) == 0 {
			break
		}
		linesRead++
		// 仅将带换行符的完整行提交进缓存状态；未换行 EOF 完整尾行仅应用到本次返回的副本，避免下次续扫重复累加。
		hasNL := line[len(line)-1] == '\n'
		if !hasNL {
			var rl rolloutLine
			if json.Unmarshal(line, &rl) == nil {
				eofLine = &rl
			}
			break
		}
		state.offset += int64(len(line))
		state.lineNo++
		var rl rolloutLine
		if json.Unmarshal(line, &rl) == nil {
			applyCodexScanLine(codexDir, rl, state.lineNo, &state)
		}
		if rerr != nil {
			break
		}
	}
	state.stat = st
	if eofLine != nil {
		v := cloneCodexScan(&state)
		applyCodexScanLine(codexDir, *eofLine, state.lineNo+1, &v)
		return &state, &v, linesRead
	}
	return &state, &state, linesRead
}

func scanCodexZstRollout(codexDir, path string, st fsutil.FileStat) *codexRolloutScan {
	rr, err := openRollout(path)
	if err != nil {
		return nil
	}
	defer rr.Close()
	state := newCodexScan()
	for {
		line, rerr := rr.nextLine()
		if len(line) > 0 {
			state.lineNo++
			var rl rolloutLine
			if json.Unmarshal(line, &rl) == nil {
				applyCodexScanLine(codexDir, rl, state.lineNo, &state)
			}
		}
		if rerr != nil {
			break
		}
	}
	state.stat = st
	return &state
}

type codexTreeEventPayload struct {
	Type             string          `json:"type"`
	Message          string          `json:"message"`
	Reason           string          `json:"reason"`
	Error            codexEventError `json:"error"`
	WillRetry        bool            `json:"will_retry"`
	LastAgentMessage string          `json:"last_agent_message"`
}

// codexEventError 是 event_msg 里的 error 字段：旧格式是字符串；新格式的 task_complete 用它表示这一轮出错结束，形如
// {"message": "...", "codex_error_info": "server_overloaded"} 或 {"codex_error_info": {"http_connection_failed": {...}}}。
// 按字符串声明时新格式整行解析失败，task_complete 被丢掉，出错结束的子代理就一直显示运行中。
type codexEventError struct {
	message string
	info    string // codex_error_info 的类别名
}

func (e *codexEventError) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		e.message = strings.TrimSpace(s)
		return nil
	}
	var obj struct {
		Message string          `json:"message"`
		Info    json.RawMessage `json:"codex_error_info"`
	}
	if json.Unmarshal(b, &obj) != nil {
		return nil
	}
	e.message = strings.TrimSpace(obj.Message)
	if json.Unmarshal(obj.Info, &e.info) != nil {
		var m map[string]json.RawMessage
		if json.Unmarshal(obj.Info, &m) == nil && len(m) > 0 {
			e.info = slices.Sorted(maps.Keys(m))[0]
		}
	}
	return nil
}

func (e codexEventError) text() string {
	if e.message == "" {
		return e.info
	}
	if e.info != "" && !agentQuotaLike(e.message) && agentQuotaLike(e.info) {
		return e.message + " (" + e.info + ")"
	}
	return e.message
}

func agentQuotaLike(s string) bool {
	f := sessionproto.ClassifyAgentFailure(s)
	return f != nil && f.Kind == "quota"
}

func applyCodexScanLine(codexDir string, rl rolloutLine, lineNo int64, st *codexRolloutScan) {
	tsMs := parseTimestampMillis(rl.Timestamp)
	consumedOnly := false
	if st.own.inherited(rl) {
		if rl.Type == "turn_context" {
			applyCodexScanTurnContext(rl.Payload, st)
		}
		return
	}
	switch rl.Type {
	case "session_meta":
		applyCodexScanSessionMeta(rl.Payload, st)
	case "turn_context":
		applyCodexScanTurnContext(rl.Payload, st)
	case "event_msg":
		if act, ok := parseSubAgentActivity(rl.Payload); ok {
			applyCodexSubAgentActivity(act, lineNo, tsMs, st)
			return
		}
		if bytes.Contains(rl.Payload, []byte(`"item_completed"`)) {
			if st.nested {
				countCodexStep(rl.Payload, st)
			}
		} else {
			consumedOnly = applyCodexScanEventMsg(rl.Payload, rl.Timestamp, lineNo, tsMs, st)
		}
	case "response_item":
		consumedOnly = applyCodexResponseItem(codexDir, rl, lineNo, tsMs, st)
	}
	if !consumedOnly && tsMs > 0 {
		if st.startedAt == 0 || tsMs < st.startedAt {
			st.startedAt = tsMs
		}
		if tsMs > st.updatedAt {
			st.updatedAt = tsMs
		}
	}
}

// countCodexStep 数一条步骤条目：一次改几个文件算几步，和对话里的卡片一致；直接调用的工具由 applyCodexToolCall 数过一步。
func countCodexStep(payload json.RawMessage, st *codexRolloutScan) {
	var ev struct {
		Item json.RawMessage `json:"item"`
	}
	if json.Unmarshal(payload, &ev) != nil {
		return
	}
	it := codexitem.ParseHead(ev.Item)
	if it.Type == "collabAgentToolCall" {
		return
	}
	n := len(it.Steps())
	if _, direct := st.pendingTools[it.ID]; direct && n > 0 {
		n--
	}
	st.toolUses += n
}

func applyCodexScanSessionMeta(payload json.RawMessage, st *codexRolloutScan) {
	var sm sessionMetaPayload
	if json.Unmarshal(payload, &sm) != nil {
		return
	}
	st.nested = sm.nestedItems()
	role, nick := parseSubagentSource(sm.Source)
	st.metaRole = cmp.Or(st.metaRole, role, sm.AgentRole)
	st.metaNickname = cmp.Or(st.metaNickname, nick, sm.AgentNickname)
	if mts := parseTimestampMillis(sm.Timestamp); mts > 0 && (st.startedAt == 0 || mts < st.startedAt) {
		st.startedAt = mts
	}
}

func applyCodexScanTurnContext(payload json.RawMessage, st *codexRolloutScan) {
	var tc turnContextPayload
	if json.Unmarshal(payload, &tc) != nil {
		return
	}
	if tc.Model != "" {
		st.model = tc.Model
	}
	if tc.Effort != "" {
		st.effort = tc.Effort
	}
}

func applyCodexScanEventMsg(payload json.RawMessage, timeStr string, lineNo, tsMs int64, st *codexRolloutScan) bool {
	var ev codexTreeEventPayload
	if json.Unmarshal(payload, &ev) != nil {
		return false
	}
	switch ev.Type {
	case "task_started":
		st.inTurn = true
		st.completed = false
		st.aborted = false
		st.failed = false
		st.errorText = ""
	case "user_message":
		if consumeCodexSubagentNotifications(ev.Message, lineNo, tsMs, st) {
			return true
		}
		st.completed = false
		st.aborted = false
		st.failed = false
		st.errorText = ""
		if tsMs > st.lastUserTs {
			st.lastUserTs = tsMs
		}
	case "task_complete":
		if errText := ev.Error.text(); errText != "" {
			st.inTurn = false
			st.failed = true
			st.completed = false
			st.aborted = false
			st.errorText = errText
			return false
		}
		st.inTurn = false
		st.completed = true
		st.aborted = false
		st.failed = false
		st.errorText = ""
		if txt := strings.TrimSpace(ev.LastAgentMessage); txt != "" {
			st.lastAnswer = txt
			st.lastAnswerTs = tsMs
			st.lastAnswerTime = timeStr
		}
		if len(st.pendingTools) == 0 {
			st.lastActivity = ""
			st.lastActivityKind = ""
		}
	case "turn_aborted":
		st.inTurn = false
		st.aborted = true
		st.completed = false
		st.failed = false
		st.errorText = ""
		if tsMs > st.lastAbortTs {
			st.lastAbortTs = tsMs
		}
	case "error", "turn_failed", "task_failed":
		if ev.Type == "error" && ev.WillRetry {
			return false
		}
		st.inTurn = false
		st.failed = true
		st.completed = false
		st.aborted = false
		st.errorText = cmp.Or(strings.TrimSpace(ev.Message), ev.Error.text(), strings.TrimSpace(ev.Reason), "turn failed")
	}
	return false
}

func applyCodexResponseItem(codexDir string, rl rolloutLine, lineNo, tsMs int64, st *codexRolloutScan) bool {
	var ri responseItemPayload
	if json.Unmarshal(rl.Payload, &ri) != nil {
		return false
	}
	switch ri.Type {
	case "function_call", "custom_tool_call":
		applyCodexToolCall(ri, rl.Timestamp, lineNo, tsMs, st)
	case "function_call_output", "custom_tool_call_output":
		applyCodexToolOutput(codexDir, ri, lineNo, tsMs, st)
	case "web_search_call", "local_shell_call", "image_generation_call", "mcp_call", "mcp_tool_call":
		st.toolUses++
		st.completed = false
		st.aborted = false
		st.failed = false
		st.errorText = ""
		st.lastActivity = cmp.Or(ri.Tool, ri.Name, ri.Type)
		st.lastActivityKind = "tool"
	case "reasoning":
		if txt := cmp.Or(extractContentText(ri.Summary), extractContentText(ri.Content)); txt != "" && len(st.pendingTools) == 0 {
			st.lastActivity = fsutil.TruncateRunes(fsutil.FirstLine(txt), 80)
			st.lastActivityKind = "thinking"
		}
	case "message":
		return applyCodexMessageItem(ri, rl.Timestamp, lineNo, tsMs, st)
	}
	return false
}

func updateCodexSendStamp(dst *map[string]codexParentStamp, target string, stamp codexParentStamp) {
	key := strings.ToLower(strings.TrimSpace(target))
	if key == "" {
		return
	}
	if *dst == nil {
		*dst = map[string]codexParentStamp{}
	}
	if prev, ok := (*dst)[key]; !ok || isNewerCodexStamp(stamp, prev) {
		(*dst)[key] = stamp
	}
}

// applyCodexSubAgentActivity 记下新格式父会话里的 SubAgentActivity：调用与子会话的对应，以及父会话看到的子代理终态
// （completed、interrupted；与实时桥 codexbridge 的口径一致）。子会话自己的记录没写到终态（进程被杀、应用退出）时靠它收尾。
func applyCodexSubAgentActivity(act subAgentActivity, lineNo, tsMs int64, st *codexRolloutScan) {
	st.threads.record(act)
	kind := ""
	switch act.kind {
	case "completed":
		kind = "completed"
	case "interrupted":
		kind = "stopped"
	case "failed", "errored":
		kind = "failed"
	}
	if kind != "" {
		recordCodexChildTerminal(st, act.threadID, codexParentTermSignal{tsMs: tsMs, lineNo: lineNo, kind: kind})
	}
}

func recordCodexChildTerminal(st *codexRolloutScan, target string, sig codexParentTermSignal) {
	key := strings.ToLower(strings.TrimSpace(target))
	if key == "" || sig.kind == "" {
		return
	}
	if st.childTerminals == nil {
		st.childTerminals = map[string]codexParentTermSignal{}
	}
	if sig.summary != "" {
		sig.summary = strings.Clone(fsutil.TruncateRunes(strings.TrimSpace(sig.summary), sessionproto.AgentNodeSummaryMaxRunes))
	}
	if sig.errorText != "" {
		sig.errorText = strings.Clone(fsutil.TruncateRunes(strings.TrimSpace(sig.errorText), codexNotifErrorMaxRunes))
	}
	cur := codexParentStamp{tsMs: sig.tsMs, lineNo: sig.lineNo}
	if prev, ok := st.childTerminals[key]; !ok || isNewerCodexStamp(cur, codexParentStamp{tsMs: prev.tsMs, lineNo: prev.lineNo}) {
		st.childTerminals[key] = sig
	}
}

func applyCodexToolCall(ri responseItemPayload, timeStr string, lineNo, tsMs int64, st *codexRolloutScan) {
	callID := cmp.Or(ri.CallID, "l"+strconv.FormatInt(lineNo, 10))
	in := decodeToolInputFor(ri.Name, ri.Arguments, ri.Input)
	if !hiddenCall(ri.Name, st.nested) {
		st.toolUses++
	}
	st.completed = false
	st.aborted = false
	st.failed = false
	st.errorText = ""

	act := codexToolActivity(ri.Name, in)
	st.pendingTools[callID] = act
	st.pendingToolNames[callID] = ri.Name
	st.lastActivity = act
	st.lastActivityKind = "tool"

	switch {
	case isSubagentToolName(ri.Name):
		prompt := extractSpawnPrompt(in)
		preview, trunc := fsutil.ClipPreview(prompt, codexMsgPreviewMaxRunes)
		st.pendingSpawns[callID] = codexPendingSpawn{
			callID:    callID,
			spec:      extractSpawnSpec(ri.Name, in),
			preview:   preview,
			truncated: trunc,
			hasPrompt: prompt != "",
			tsMs:      tsMs,
			timeStr:   timeStr,
		}
	case isSendInputToolName(ri.Name):
		target, body := extractSendInputArgs(in)
		stamp := codexParentStamp{tsMs: tsMs, lineNo: lineNo}
		// 新格式 send_message 的 target 是任务名而不是子会话 ID，要等输出或 SubAgentActivity 给出 ID
		byID := IsSessionID(target)
		if target != "" {
			// 不是 ID 时先按名字记（之后按标签对上节点），拿到 ID 后再按 ID 补记一次
			updateCodexSendStamp(&st.sendStamps, target, stamp)
		}
		if !byID {
			if st.pendingSendStamps == nil {
				st.pendingSendStamps = map[string]codexParentStamp{}
			}
			st.pendingSendStamps[callID] = stamp
		}
		if body == "" {
			return
		}
		preview, trunc := fsutil.ClipPreview(body, codexMsgPreviewMaxRunes)
		idx := len(st.sends)
		st.sends = append(st.sends, codexSendRecord{
			id:        "send-" + callID,
			target:    target,
			preview:   preview,
			truncated: trunc,
			tsMs:      tsMs,
			timeStr:   timeStr,
		})
		if !byID {
			st.pendingSends[callID] = idx
		}
	case isWaitAgentToolName(ri.Name):
		if st.pendingWaits == nil {
			st.pendingWaits = map[string]int64{}
		}
		st.pendingWaits[callID] = tsMs
	case isCloseAgentToolName(ri.Name):
		target, _ := extractSendInputArgs(in)
		if IsSessionID(target) {
			key := strings.ToLower(strings.TrimSpace(target))
			if tsMs > st.closedTargets[key] {
				st.closedTargets[key] = tsMs
			}
		} else {
			st.pendingCloses[callID] = tsMs
		}
	}
}

func applyCodexToolOutput(codexDir string, ri responseItemPayload, lineNo, tsMs int64, st *codexRolloutScan) {
	callID := ri.CallID
	delete(st.pendingTools, callID)
	delete(st.pendingToolNames, callID)
	outText := outputText(ri.Output)
	var resolvedCID string
	var resolvedDone bool
	resolveChildID := func() string {
		if !resolvedDone {
			resolvedCID = st.threads.childOf(codexDir, callID, outText)
			resolvedDone = true
		}
		return resolvedCID
	}
	if ps, ok := st.pendingSpawns[callID]; ok {
		delete(st.pendingSpawns, callID)
		if cid := resolveChildID(); cid != "" {
			st.spawns = append(st.spawns, codexSpawnEdge{
				callID:    ps.callID,
				childID:   cid,
				spec:      ps.spec,
				preview:   ps.preview,
				truncated: ps.truncated,
				hasPrompt: ps.hasPrompt,
				tsMs:      ps.tsMs,
				timeStr:   ps.timeStr,
			})
		}
	}
	if idx, ok := st.pendingSends[callID]; ok {
		delete(st.pendingSends, callID)
		if idx >= 0 && idx < len(st.sends) && !IsSessionID(st.sends[idx].target) {
			if cid := resolveChildID(); cid != "" {
				st.sends[idx].target = cid
			}
		}
	}
	if stamp, ok := st.pendingSendStamps[callID]; ok {
		delete(st.pendingSendStamps, callID)
		if cid := resolveChildID(); cid != "" {
			updateCodexSendStamp(&st.sendStamps, cid, stamp)
		}
	}
	if closeTs, ok := st.pendingCloses[callID]; ok {
		delete(st.pendingCloses, callID)
		if cid := strings.ToLower(strings.TrimSpace(resolveChildID())); cid != "" && closeTs > st.closedTargets[cid] {
			st.closedTargets[cid] = closeTs
		}
	}
	if waitCallTs, ok := st.pendingWaits[callID]; ok {
		delete(st.pendingWaits, callID)
		applyCodexWaitAgentOutput(outText, cmp.Or(tsMs, waitCallTs), lineNo, st)
	}
}

func applyCodexWaitAgentOutput(outText string, tsMs, lineNo int64, st *codexRolloutScan) {
	trimmed := strings.TrimSpace(outText)
	if !strings.HasPrefix(trimmed, "{") {
		return
	}
	var payload struct {
		Status map[string]json.RawMessage `json:"status"`
	}
	if json.Unmarshal([]byte(trimmed), &payload) != nil || len(payload.Status) == 0 {
		return
	}
	for rawID, rawStatus := range payload.Status {
		kind, summary, errText, ok := parseCodexParentAgentStatus(rawStatus)
		if !ok {
			continue
		}
		recordCodexChildTerminal(st, rawID, codexParentTermSignal{
			tsMs:      tsMs,
			lineNo:    lineNo,
			kind:      kind,
			summary:   summary,
			errorText: errText,
		})
	}
}

func mapCodexParentStatusKind(name string) (string, bool) {
	switch strings.TrimSpace(name) {
	case "completed":
		return "completed", true
	case "errored", "failed":
		return "failed", true
	case "shutdown", "not_found", "notFound", "interrupted":
		return "stopped", true
	default:
		return "", false
	}
}

func parseCodexParentAgentStatus(raw json.RawMessage) (kind, summary, errorText string, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", "", "", false
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) != nil {
			return "", "", "", false
		}
		k, matched := mapCodexParentStatusKind(s)
		return k, "", "", matched
	}
	if trimmed[0] != '{' {
		return "", "", "", false
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(trimmed, &obj) != nil {
		return "", "", "", false
	}
	for _, key := range []string{"completed", "errored", "failed", "shutdown", "not_found", "notFound", "interrupted"} {
		v, has := obj[key]
		if !has {
			continue
		}
		k, _ := mapCodexParentStatusKind(key)
		switch k {
		case "completed":
			return k, decodeCodexStatusText(v), "", true
		case "failed":
			return k, "", decodeCodexStatusText(v), true
		default:
			return k, "", "", true
		}
	}
	return "", "", "", false
}

func decodeCodexStatusText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Message string `json:"message"`
		Text    string `json:"text"`
		Summary string `json:"summary"`
		Error   string `json:"error"`
		Reason  string `json:"reason"`
	}
	if json.Unmarshal(trimmed, &obj) == nil {
		return cmp.Or(
			strings.TrimSpace(obj.Message),
			strings.TrimSpace(obj.Text),
			strings.TrimSpace(obj.Summary),
			strings.TrimSpace(obj.Error),
			strings.TrimSpace(obj.Reason),
		)
	}
	return ""
}

func consumeCodexSubagentNotifications(txt string, lineNo, tsMs int64, st *codexRolloutScan) bool {
	if !strings.Contains(txt, "<subagent_notification>") {
		return false
	}
	rest := txt
	var rem strings.Builder
	matched := false
	for {
		start := strings.Index(rest, "<subagent_notification>")
		if start < 0 {
			rem.WriteString(rest)
			break
		}
		rem.WriteString(rest[:start])
		afterOpen := rest[start+len("<subagent_notification>"):]
		end := strings.Index(afterOpen, "</subagent_notification>")
		if end < 0 {
			rem.WriteString(rest[start:])
			break
		}
		matched = true
		parseCodexSubagentNotificationJSON(afterOpen[:end], lineNo, tsMs, st)
		rest = afterOpen[end+len("</subagent_notification>"):]
	}
	return matched && strings.TrimSpace(rem.String()) == ""
}

func parseCodexSubagentNotificationJSON(body string, lineNo, tsMs int64, st *codexRolloutScan) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") {
		return
	}
	var notif struct {
		AgentID    string          `json:"agent_id"`
		AgentID2   string          `json:"agentId"`
		AgentPath  string          `json:"agent_path"`
		AgentPath2 string          `json:"agentPath"`
		ThreadID   string          `json:"thread_id"`
		ThreadID2  string          `json:"threadId"`
		ID         string          `json:"id"`
		Target     string          `json:"target"`
		Status     json.RawMessage `json:"status"`
	}
	if json.Unmarshal([]byte(trimmed), &notif) != nil {
		return
	}
	id := cmp.Or(
		strings.TrimSpace(notif.AgentID),
		strings.TrimSpace(notif.AgentID2),
		strings.TrimSpace(notif.AgentPath),
		strings.TrimSpace(notif.AgentPath2),
		strings.TrimSpace(notif.ThreadID),
		strings.TrimSpace(notif.ThreadID2),
		strings.TrimSpace(notif.ID),
		strings.TrimSpace(notif.Target),
	)
	if id == "" {
		return
	}
	kind, summary, errText, ok := parseCodexParentAgentStatus(notif.Status)
	if !ok {
		return
	}
	recordCodexChildTerminal(st, id, codexParentTermSignal{
		tsMs:      tsMs,
		lineNo:    lineNo,
		kind:      kind,
		summary:   summary,
		errorText: errText,
	})
}

func applyCodexMessageItem(ri responseItemPayload, timeStr string, lineNo, tsMs int64, st *codexRolloutScan) bool {
	txt := extractContentText(ri.Content)
	if txt == "" {
		return false
	}
	switch ri.Role {
	case "user":
		if consumeCodexSubagentNotifications(txt, lineNo, tsMs, st) {
			return true
		}
		if !isInternalUserContext(txt) {
			st.completed = false
			st.aborted = false
			st.failed = false
			st.errorText = ""
			if tsMs > st.lastUserTs {
				st.lastUserTs = tsMs
			}
		}
	case "assistant":
		st.steps++
		st.lastAnswer = txt
		st.lastAnswerTs = tsMs
		st.lastAnswerTime = timeStr
		// 仅在无未完结 turn 且无悬空工具调用时，允许无 task_complete 的简化 rollout 以 assistant 文本收敛完成态。
		if !st.inTurn && len(st.pendingTools) == 0 {
			st.completed = true
		}
		st.failed = false
		st.errorText = ""
		if len(st.pendingTools) == 0 {
			st.lastActivity = ""
			st.lastActivityKind = ""
		}
	}
	return false
}

func codexToolActivity(name string, in map[string]any) string {
	if script, ok := in["command"].(string); ok && name == "exec" {
		in = map[string]any{"command": cmp.Or(scriptCommand(script), scriptTool(script))}
	}
	for _, k := range []string{"description", "cmd", "command", "path", "query"} {
		if s, ok := in[k].(string); ok && strings.TrimSpace(s) != "" {
			return fsutil.TruncateRunes(fsutil.FirstLine(s), 80)
		}
	}
	return name
}

// FindSubagent 经缓存多层执行树按发起调用 toolUse 或规范线程 ID（hint / toolUse）查找任意层级的 Codex 子线程记录与元信息。
func (r *AgentTreeReader) FindSubagent(codexDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	if codexDir == "" {
		return SubagentFound{}, false
	}
	allParents, nodesByID := r.collectSubagentParents(codexDir, sessions)
	if IsSessionID(hint) {
		sp, _ := r.findSpawnEdgeInParents(codexDir, allParents, toolUse, hint)
		if f, ok := r.buildFoundByID(codexDir, hint, sp.spec, nodesByID); ok {
			return f, true
		}
		if toolUse == hint {
			return SubagentFound{}, false
		}
	}
	if IsSessionID(toolUse) && toolUse != hint {
		sp, _ := r.findSpawnEdgeInParents(codexDir, allParents, "", toolUse)
		if f, ok := r.buildFoundByID(codexDir, toolUse, sp.spec, nodesByID); ok {
			return f, true
		}
	}
	if sp, ok := r.findSpawnEdgeInParents(codexDir, allParents, toolUse, hint); ok {
		return r.buildFoundByID(codexDir, sp.childID, sp.spec, nodesByID)
	}
	return SubagentFound{}, false
}

func (r *AgentTreeReader) collectSubagentParents(codexDir string, sessions []string) ([]string, map[string]sessionproto.AgentTreeNode) {
	nodesByID := map[string]sessionproto.AgentTreeNode{}
	allParents := make([]string, 0, len(sessions))
	seen := map[string]bool{}
	add := func(id string) {
		if IsSessionID(id) && !seen[id] {
			seen[id] = true
			allParents = append(allParents, id)
		}
	}
	for _, sid := range sessions {
		add(sid)
		snap := r.ReadSummary(codexDir, sid)
		if snap == nil {
			continue
		}
		for _, n := range snap.Nodes {
			if _, exists := nodesByID[n.ID]; !exists {
				nodesByID[n.ID] = n
			}
			add(n.ID)
		}
	}
	return allParents, nodesByID
}

func (r *AgentTreeReader) findSpawnEdgeInParents(codexDir string, parents []string, toolUse, childID string) (codexSpawnEdge, bool) {
	for _, pid := range parents {
		sc := r.scanByID(codexDir, pid)
		if sc == nil {
			continue
		}
		for _, sp := range sc.spawns {
			if (toolUse != "" && sp.callID == toolUse) || (childID != "" && strings.EqualFold(sp.childID, childID)) {
				return sp, true
			}
		}
	}
	return codexSpawnEdge{}, false
}

func (r *AgentTreeReader) scanByID(codexDir, id string) *codexRolloutScan {
	p, st := r.resolveRolloutPathWithStat(codexDir, id)
	if p == "" {
		return nil
	}
	return r.readRolloutScan(codexDir, p, st)
}

func (sc *codexRolloutScan) subagentMeta(id string) conv.SubagentMeta {
	meta := conv.SubagentMeta{AgentID: id}
	if sc == nil {
		return meta
	}
	meta.AgentType = sc.metaRole
	meta.Description = sc.metaNickname
	meta.Model = sc.model
	meta.Effort = sc.effort
	meta.Finished = sc.completed
	meta.Stopped = sc.aborted
	meta.Failed = sc.failed
	return meta
}

func isActiveCodexHolder(id string) bool {
	for _, h := range ActiveHolders() {
		if strings.EqualFold(h.Session, id) {
			return true
		}
	}
	return false
}

func (r *AgentTreeReader) inspectChildRollout(codexDir, id, path string) conv.SubagentMeta {
	meta := r.readRolloutScan(codexDir, path, fsutil.StatFile(path)).subagentMeta(id)
	if meta.Finished && isActiveCodexHolder(id) {
		meta.Finished = false
	}
	return meta
}

func (r *AgentTreeReader) buildFoundByID(
	codexDir, id string,
	spec subagentCallSpec,
	nodesByID map[string]sessionproto.AgentTreeNode,
) (SubagentFound, bool) {
	p, st := r.resolveRolloutPathWithStat(codexDir, id)
	if p == "" {
		return SubagentFound{}, false
	}
	meta := r.readRolloutScan(codexDir, p, st).subagentMeta(id)
	if meta.AgentType == "" {
		meta.AgentType = spec.agentType
	}
	if meta.Description == "" {
		meta.Description = spec.description
	}
	if meta.Model == "" {
		meta.Model = spec.model
	}
	if meta.Description == "" {
		meta.Description = ReadTitle(codexDir, id)
	}
	if n, ok := nodesByID[id]; ok {
		active := n.Status == sessionproto.AgentNodeCompleted && isActiveCodexHolder(id)
		meta.ApplyTreeNode(n, active)
	} else if meta.Finished && isActiveCodexHolder(id) {
		meta.Finished = false
	}
	return SubagentFound{Path: p, Meta: meta}, true
}

// ReadMessageContent 校验 nodeID 归属 rootSessions 任一执行树后，按需从对应 rollout 读取单条消息全文。
func (r *AgentTreeReader) ReadMessageContent(
	codexDir string,
	rootSessions []string,
	nodeID, messageID string,
) (sessionproto.AgentTreeMessageContent, error) {
	if codexDir == "" || !IsSessionID(nodeID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeInvalidNode")
	}
	if !fsutil.IsSafePathSegment(messageID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeInvalidMessage")
	}
	if !r.nodeInSessions(codexDir, rootSessions, nodeID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeNodeNotInConv")
	}
	path := r.resolveRolloutPath(codexDir, nodeID)
	if path == "" {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageNotFound")
	}
	realPath, err := fsutil.ResolveContainedPath(codexDir, path)
	if err != nil {
		if errors.Is(err, fsutil.ErrPathOutsideBase) {
			return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreePathOutOfBounds")
		}
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageNotFound")
	}
	return readCodexMessageFromRollout(codexDir, realPath, nodeID, messageID)
}

// InvalidateSession 清理 codexDir 下 sessionID 及其已缓存后代子线程的快照、路径与扫描缓存，
// 并返回关联到的 rollout 文件路径列表及是否命中过快照缓存。
func (r *AgentTreeReader) InvalidateSession(codexDir, sessionID string) (paths []string, hadSnap bool) {
	if r == nil || codexDir == "" || !IsSessionID(sessionID) {
		return nil, false
	}
	cleanDir := filepath.Clean(codexDir)
	lowerID := strings.ToLower(sessionID)
	baseKey := cleanDir + "\x00" + lowerID

	ids := map[string]bool{lowerID: true}
	pathSet := map[string]bool{}
	addPath := func(p string) {
		if p != "" && !pathSet[p] {
			pathSet[p] = true
			paths = append(paths, p)
		}
	}

	r.snapMu.Lock()
	for _, bit := range []string{"0", "1"} {
		snapKey := baseKey + "\x00" + bit
		if entry := r.snaps[snapKey]; entry != nil {
			hadSnap = true
			for p := range entry.fileStats {
				addPath(p)
			}
			if entry.snap != nil {
				for _, n := range entry.snap.Nodes {
					if IsSessionID(n.ID) {
						ids[strings.ToLower(n.ID)] = true
					}
				}
			}
			delete(r.snaps, snapKey)
		}
	}
	r.snapMu.Unlock()

	r.pathMu.Lock()
	for id := range ids {
		key := cleanDir + "\x00" + id
		if p := r.pathCache[key]; p != "" {
			addPath(p)
		}
		delete(r.pathCache, key)
	}
	r.pathMu.Unlock()

	r.scanMu.Lock()
	for p := range pathSet {
		delete(r.scanCache, p)
	}
	r.scanMu.Unlock()

	return paths, hadSnap
}

// DiscoverCachedTreePaths 从 seedPaths 出发顺着 spawn_agent / SubAgentActivity 向下追踪，
// 找出 candidatePaths（来自 SubagentCache）中属于 sessionID 后代子树的 rollout 路径，避免扫描无关目录。
// knownPaths 提供调用方已知路径（如执行树回收路径），便于未在 candidatePaths 中命中的中间节点直接复用而无需回盘查找。
func DiscoverCachedTreePaths(codexDir, sessionID string, seedPaths, knownPaths, candidatePaths []string) []string {
	if !IsSessionID(sessionID) || len(candidatePaths) == 0 {
		return nil
	}
	byID := map[string][]string{}
	for _, p := range candidatePaths {
		if _, sid, ok := ParseTranscriptPath(p); ok {
			low := strings.ToLower(sid)
			byID[low] = append(byID[low], p)
		}
	}
	if len(byID) == 0 {
		return nil
	}
	var knownByID map[string][]string
	if len(knownPaths) > 0 {
		knownByID = make(map[string][]string, len(knownPaths))
		for _, p := range knownPaths {
			if _, sid, ok := ParseTranscriptPath(p); ok {
				low := strings.ToLower(sid)
				knownByID[low] = append(knownByID[low], p)
			}
		}
	}

	rootID := strings.ToLower(sessionID)
	visited := map[string]bool{rootID: true}
	var out []string
	outSeen := map[string]bool{}
	addOut := func(p string) {
		if p != "" && !outSeen[p] {
			outSeen[p] = true
			out = append(out, p)
		}
	}

	if ps := byID[rootID]; len(ps) > 0 {
		for _, p := range ps {
			addOut(p)
		}
		delete(byID, rootID)
	}
	if len(byID) == 0 {
		return out
	}

	var level []string
	if len(seedPaths) > 0 {
		level = slices.Clone(seedPaths)
	} else if codexDir != "" {
		level = RecordsNamed(codexDir, sessionID)
	}

	for len(level) > 0 && len(byID) > 0 {
		var nextLevel []string
		var missing map[string][]string
		var missingIDs []string
		for _, p := range level {
			for _, cid := range scanRolloutSpawnedChildren(codexDir, p) {
				if visited[cid] {
					continue
				}
				visited[cid] = true
				var nextPaths []string
				if cached := byID[cid]; len(cached) > 0 {
					for _, cp := range cached {
						addOut(cp)
						nextPaths = append(nextPaths, cp)
					}
					delete(byID, cid)
				}
				if len(byID) == 0 {
					break
				}
				if len(nextPaths) == 0 && len(knownByID) > 0 {
					nextPaths = knownByID[cid]
				}
				if len(nextPaths) > 0 {
					nextLevel = append(nextLevel, nextPaths...)
				} else if codexDir != "" {
					if missing == nil {
						missing = map[string][]string{}
					}
					if _, exists := missing[cid]; !exists {
						missing[cid] = nil
						missingIDs = append(missingIDs, cid)
					}
				}
			}
			if len(byID) == 0 {
				break
			}
		}
		if len(byID) > 0 && len(missing) > 0 {
			AppendRecordsNamed(context.Background(), codexDir, missing)
			for _, cid := range missingIDs {
				nextLevel = append(nextLevel, missing[cid]...)
			}
		}
		level = nextLevel
	}
	return out
}

func scanRolloutSpawnedChildren(codexDir, path string) []string {
	rr, err := openRollout(path)
	if err != nil {
		return nil
	}
	defer rr.Close()

	var (
		threads  subAgentThreads
		own      ownLines
		children []string
	)
	pending := map[string]bool{}
	seen := map[string]bool{}
	addChild := func(cid string) {
		if !IsSessionID(cid) {
			return
		}
		low := strings.ToLower(cid)
		if !seen[low] {
			seen[low] = true
			children = append(children, low)
		}
	}

	for {
		raw, rerr := rr.nextLine()
		if len(raw) > 0 && fsutil.HasAny(raw, `"session_meta"`, `"SubAgentActivity"`, `"function_call"`, `"function_call_output"`, `"custom_tool_call"`, `"custom_tool_call_output"`) {
			var rl rolloutLine
			if json.Unmarshal(raw, &rl) == nil && !own.skips(rl) {
				switch rl.Type {
				case "event_msg":
					threads.observe(rl.Payload)
					if act, ok := parseSubAgentActivity(rl.Payload); ok {
						addChild(act.threadID)
					}
				case "response_item":
					var ri responseItemPayload
					if json.Unmarshal(rl.Payload, &ri) == nil {
						switch ri.Type {
						case "function_call", "custom_tool_call":
							if isSubagentToolName(ri.Name) && ri.CallID != "" {
								pending[ri.CallID] = true
							}
						case "function_call_output", "custom_tool_call_output":
							if pending[ri.CallID] {
								delete(pending, ri.CallID)
								addChild(threads.childOf(codexDir, ri.CallID, outputText(ri.Output)))
							}
						}
					}
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	return children
}

func (r *AgentTreeReader) nodeInSessions(codexDir string, rootSessions []string, nodeID string) bool {
	for _, root := range rootSessions {
		if !IsSessionID(root) {
			continue
		}
		if strings.EqualFold(root, nodeID) {
			return true
		}
		if snap := r.ReadSummary(codexDir, root); snap != nil {
			if _, ok := snap.NodeByID(nodeID); ok {
				return true
			}
		}
	}
	return false
}

type codexMsgLookup struct {
	codexDir       string
	nodeID         string
	messageID      string
	wantSpawn      string
	isSpawn        bool
	wantSend       string
	isSend         bool
	isReport       bool
	lastAnswer     string
	lastAnswerTs   int64
	lastAnswerTime string
	pendingSend    *sessionproto.AgentTreeMessageContent
	pendingSendID  string
	threads        subAgentThreads
	own            ownLines
}

func newCodexMsgLookup(codexDir, nodeID, messageID string) codexMsgLookup {
	wantSpawn, isSpawn := strings.CutPrefix(messageID, "spawn-")
	wantSend, isSend := strings.CutPrefix(messageID, "send-")
	_, isReport := strings.CutPrefix(messageID, "report-")
	return codexMsgLookup{
		codexDir:  codexDir,
		nodeID:    nodeID,
		messageID: messageID,
		wantSpawn: wantSpawn,
		isSpawn:   isSpawn,
		wantSend:  wantSend,
		isSend:    isSend,
		isReport:  isReport,
	}
}

func readCodexMessageFromRollout(codexDir, path, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, error) {
	rr, err := openRollout(path)
	if err != nil {
		return sessionproto.AgentTreeMessageContent{}, err
	}
	defer rr.Close()

	lk := newCodexMsgLookup(codexDir, nodeID, messageID)
	var lineNo int64
	for {
		raw, rerr := rr.nextLine()
		if len(raw) > 0 {
			lineNo++
			if res, hit := lk.inspectRaw(raw, lineNo); hit {
				return res, nil
			}
		}
		if rerr != nil {
			break
		}
	}
	if lk.pendingSend != nil {
		return *lk.pendingSend, nil
	}
	if lk.isReport && lk.lastAnswer != "" {
		return sessionproto.AgentTreeMessageContent{
			ID:        messageID,
			NodeID:    nodeID,
			FromID:    nodeID,
			Content:   lk.lastAnswer,
			Timestamp: lk.lastAnswerTs,
			Time:      lk.lastAnswerTime,
		}, nil
	}
	return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageNotFound")
}

func (lk *codexMsgLookup) inspectRaw(raw []byte, lineNo int64) (sessionproto.AgentTreeMessageContent, bool) {
	var rl rolloutLine
	if json.Unmarshal(raw, &rl) != nil {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	if lk.own.inherited(rl) {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	tsMs := parseTimestampMillis(rl.Timestamp)
	switch rl.Type {
	case "event_msg":
		lk.threads.observe(rl.Payload)
		lk.inspectEventMsg(rl.Payload, rl.Timestamp, tsMs)
	case "response_item":
		return lk.inspectResponseItem(rl.Payload, rl.Timestamp, lineNo, tsMs)
	}
	return sessionproto.AgentTreeMessageContent{}, false
}

func (lk *codexMsgLookup) inspectEventMsg(payload json.RawMessage, timeStr string, tsMs int64) {
	if !lk.isReport {
		return
	}
	var ev codexTreeEventPayload
	if json.Unmarshal(payload, &ev) == nil && ev.Type == "task_complete" && strings.TrimSpace(ev.LastAgentMessage) != "" {
		lk.lastAnswer = strings.TrimSpace(ev.LastAgentMessage)
		lk.lastAnswerTs = tsMs
		lk.lastAnswerTime = timeStr
	}
}

func (lk *codexMsgLookup) inspectResponseItem(payload json.RawMessage, timeStr string, lineNo, tsMs int64) (sessionproto.AgentTreeMessageContent, bool) {
	var ri responseItemPayload
	if json.Unmarshal(payload, &ri) != nil {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	switch ri.Type {
	case "function_call", "custom_tool_call":
		return lk.inspectToolCall(ri, timeStr, lineNo, tsMs)
	case "function_call_output", "custom_tool_call_output":
		if lk.pendingSend != nil && ri.CallID == lk.pendingSendID {
			if cid := lk.threads.childOf(lk.codexDir, ri.CallID, outputText(ri.Output)); cid != "" {
				lk.pendingSend.ToID = cid
			}
			return *lk.pendingSend, true
		}
	case "message":
		if lk.isReport && ri.Role == "assistant" {
			if txt := extractContentText(ri.Content); txt != "" {
				lk.lastAnswer = txt
				lk.lastAnswerTs = tsMs
				lk.lastAnswerTime = timeStr
			}
		}
	}
	return sessionproto.AgentTreeMessageContent{}, false
}

func (lk *codexMsgLookup) inspectToolCall(ri responseItemPayload, timeStr string, lineNo, tsMs int64) (sessionproto.AgentTreeMessageContent, bool) {
	callID := cmp.Or(ri.CallID, "l"+strconv.FormatInt(lineNo, 10))
	in := decodeToolInputFor(ri.Name, ri.Arguments, ri.Input)
	if lk.isSpawn && isSubagentToolName(ri.Name) && callID == lk.wantSpawn {
		spec := extractSpawnSpec(ri.Name, in)
		return sessionproto.AgentTreeMessageContent{
			ID:        lk.messageID,
			NodeID:    lk.nodeID,
			FromID:    lk.nodeID,
			Title:     cmp.Or(spec.description, spec.agentType),
			Content:   extractSpawnPrompt(in),
			Timestamp: tsMs,
			Time:      timeStr,
		}, true
	}
	if lk.isSend && isSendInputToolName(ri.Name) && callID == lk.wantSend {
		target, body := extractSendInputArgs(in)
		res := sessionproto.AgentTreeMessageContent{
			ID:        lk.messageID,
			NodeID:    lk.nodeID,
			FromID:    lk.nodeID,
			ToID:      target,
			Content:   body,
			Timestamp: tsMs,
			Time:      timeStr,
		}
		if IsSessionID(target) {
			return res, true
		}
		lk.pendingSend = &res
		lk.pendingSendID = callID
	}
	return sessionproto.AgentTreeMessageContent{}, false
}
