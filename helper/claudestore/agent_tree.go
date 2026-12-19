package claudestore

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

const (
	claudeDirCacheMaxEntries   = 512
	claudeMetaCacheMaxEntries  = 2048
	claudeFileCacheMaxEntries  = 1024
	claudeSnapCacheMaxEntries  = 256
	claudeMsgPreviewMaxRunes   = 400
	claudeNotifResultMaxRunes  = 512
	claudeTransientErrorSettle = 60 * time.Second
)

var claudeTransientErrRe = regexp.MustCompile(`(?i)rate.?limit|overloaded|server_error|temporarily unavailable|service unavailable|too many requests|try again|retrying|\b429\b|\b50[0234]\b|\b529\b|timed? out|connection reset`)

type claudeDirCacheEntry struct {
	stat      fsutil.FileStat
	metaNames []string
}

type claudeAgentMeta struct {
	AgentType     string `json:"agentType"`
	Description   string `json:"description"`
	Model         string `json:"model"`
	Effort        string `json:"effort"`
	ToolUseID     string `json:"toolUseId"`
	ParentAgentID string `json:"parentAgentId"`
	SpawnDepth    int    `json:"spawnDepth"`
	Finished      bool   `json:"finished"`
	StoppedByUser bool   `json:"stoppedByUser"`
	WorkflowPhase string `json:"workflowPhase"`
}

type claudeMetaCacheEntry struct {
	stat fsutil.FileStat
	meta claudeAgentMeta
	ok   bool
}

type claudeSpawnInfo struct {
	description string
	preview     string
	truncated   bool
	hasPrompt   bool
	tsMs        int64
	timeStr     string
}

type claudeToolResultInfo struct {
	isError    bool
	isAsync    bool
	hasContent bool
	summary    string
	tsMs       int64
}

type claudeSendMsg struct {
	id        string
	to        string
	title     string
	preview   string
	truncated bool
	tsMs      int64
	timeStr   string
}

type claudePeerMsg struct {
	id        string
	fromName  string
	preview   string
	truncated bool
	tsMs      int64
	timeStr   string
}

type claudeTaskNotif struct {
	status  string
	summary string
	result  string
	tsMs    int64
}

type claudeTranscriptScan struct {
	stat                 fsutil.FileStat
	offset               int64
	lineNo               int64
	model                string
	steps                int
	toolUses             int
	tokens               int64 // 最后一条回答的上下文大小，与 Claude Code 报的子代理用量同口径
	startedAt            int64
	updatedAt            int64
	lastActivity         string
	lastActivityKind     string
	lastActivityMsg      *locales.Msg
	lastAnswer           string
	lastAnswerTs         int64
	lastAnswerTime       string
	lastStopReason       string
	lastEventKind        string
	lastError            string
	lastErrorTransient   bool
	lastErrorTs          int64
	lastUserTs           int64
	lastInterruptTs      int64
	hasFirstPrompt       bool
	firstPromptPreview   string
	firstPromptTruncated bool
	firstPromptTs        int64
	firstPromptTime      string
	seenMsgIDs           map[string]bool
	pendingTools         map[string]string
	pendingToolNames     map[string]string
	spawns               map[string]claudeSpawnInfo
	toolResults          map[string]claudeToolResultInfo
	taskNotifs           map[string]claudeTaskNotif
	workflowRuns         map[string]claudeWorkflowLaunch
	sendMsgs             []claudeSendMsg
	peerMsgs             []claudePeerMsg
}

type claudeTreeSnapEntry struct {
	subDir        string
	subDirStat    fsutil.FileStat
	watchDirs     map[string]fsutil.FileStat
	rootFile      string
	rootStat      fsutil.FileStat
	metaStats     map[string]fsutil.FileStat
	jsonlStats    map[string]fsutil.FileStat
	dirStats      map[string]fsutil.FileStat
	lastNow       time.Time
	nextRecheckAt time.Time
	snap          *sessionproto.AgentTreeSnapshot
}

type claudeScanCacheEntry struct {
	committed *claudeTranscriptScan
	view      *claudeTranscriptScan
}

// AgentTreeReader 是带文件级 stat 缓存、并发安全的 Claude Code 多层执行树只读读取器。
// 磁盘 I/O 期间不持锁，避免高频轮询重复全量扫描大文件。
type AgentTreeReader struct {
	now func() time.Time

	dirMu    sync.Mutex
	dirCache map[string]*claudeDirCacheEntry

	metaMu    sync.Mutex
	metaCache map[string]*claudeMetaCacheEntry

	workflowResults  statCache[*workflowResult]
	workflowJournals statCache[workflowJournal]

	fileMu    sync.Mutex
	fileCache map[string]*claudeScanCacheEntry

	snapMu   sync.Mutex
	snaps    map[string]*claudeTreeSnapEntry
	rebuilds int
}

// NewAgentTreeReader 构造 Claude Code 多层执行树读取器。
func NewAgentTreeReader() *AgentTreeReader {
	return newAgentTreeReaderWithClock(time.Now)
}

func newAgentTreeReaderWithClock(now func() time.Time) *AgentTreeReader {
	if now == nil {
		now = time.Now
	}
	return &AgentTreeReader{
		now:       now,
		dirCache:  map[string]*claudeDirCacheEntry{},
		metaCache: map[string]*claudeMetaCacheEntry{},
		fileCache: map[string]*claudeScanCacheEntry{},
		snaps:     map[string]*claudeTreeSnapEntry{},
	}
}

// Forget 清掉会话 sessionID 及它的子代理、工作流的快照与文件缓存。它们的路径都带会话号（<项目>/<会话>.jsonl 与 <项目>/<会话>/ 之下），按路径认。
func (r *AgentTreeReader) Forget(sessionID string) {
	if !fsutil.IsSafePathSegment(sessionID) {
		return
	}
	owned := func(path string) bool {
		return strings.HasSuffix(path, "/"+sessionID+".jsonl") || strings.Contains(path, "/"+sessionID+"/")
	}
	r.snapMu.Lock()
	maps.DeleteFunc(r.snaps, func(key string, _ *claudeTreeSnapEntry) bool { return strings.Split(key, "\x00")[1] == sessionID })
	r.snapMu.Unlock()
	r.dirMu.Lock()
	maps.DeleteFunc(r.dirCache, func(p string, _ *claudeDirCacheEntry) bool { return owned(p) })
	r.dirMu.Unlock()
	r.metaMu.Lock()
	maps.DeleteFunc(r.metaCache, func(p string, _ *claudeMetaCacheEntry) bool { return owned(p) })
	r.metaMu.Unlock()
	r.fileMu.Lock()
	maps.DeleteFunc(r.fileCache, func(p string, _ *claudeScanCacheEntry) bool { return owned(p) })
	r.fileMu.Unlock()
	r.workflowResults.forget(owned)
	r.workflowJournals.forget(owned)
}

func (r *AgentTreeReader) currentNow() time.Time {
	if r != nil && r.now != nil {
		return r.now()
	}
	return time.Now()
}

// Read 读取 Claude Code 会话 sessionID 的完整多层执行树快照（含代理间消息预览）；无子代理时返回 nil。
func (r *AgentTreeReader) Read(projectsDir, sessionID string) *sessionproto.AgentTreeSnapshot {
	return r.readSession(projectsDir, sessionID, true)
}

// ReadSummary 读取 Claude Code 会话 sessionID 的轻量多层执行树快照（不含消息流）；无子代理时返回 nil。
func (r *AgentTreeReader) ReadSummary(projectsDir, sessionID string) *sessionproto.AgentTreeSnapshot {
	return r.readSession(projectsDir, sessionID, false)
}

func (r *AgentTreeReader) readSession(projectsDir, sessionID string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
	if projectsDir == "" || !fsutil.IsSafePathSegment(sessionID) {
		return nil
	}
	modeBit := "0"
	if includeMessages {
		modeBit = "1"
	}
	cleanDir := filepath.Clean(projectsDir)
	snapKey := cleanDir + "\x00" + sessionID + "\x00" + modeBit

	now := r.currentNow()

	r.snapMu.Lock()
	prev := r.snaps[snapKey]
	var fullPrev *claudeTreeSnapEntry
	if !includeMessages {
		fullPrev = r.snaps[cleanDir+"\x00"+sessionID+"\x001"]
	}
	r.snapMu.Unlock()

	if prev != nil && canReuseClaudeSnap(prev, now) {
		return prev.snap
	}
	if !includeMessages && fullPrev != nil && canReuseClaudeSnap(fullPrev, now) {
		return fullPrev.snap.Summary()
	}

	built, entry := r.buildSessionTree(projectsDir, sessionID, includeMessages, now)
	r.snapMu.Lock()
	r.rebuilds++
	if len(r.snaps) >= claudeSnapCacheMaxEntries {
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

func collectClaudeNegativeWatchDirs(projectsDir, sessionID string, projects []string) map[string]fsutil.FileStat {
	watch := map[string]fsutil.FileStat{
		projectsDir: fsutil.StatDir(projectsDir),
	}
	for _, project := range projects {
		projDir := fsutil.JoinPath(projectsDir, project)
		watch[projDir] = fsutil.StatDir(projDir)
		sessDir := fsutil.JoinPath(projDir, sessionID)
		if st := fsutil.StatDir(sessDir); st.Exists {
			watch[sessDir] = st
		}
	}
	return watch
}

func canReuseClaudeSnap(prev *claudeTreeSnapEntry, now time.Time) bool {
	if prev == nil {
		return false
	}
	if now.Before(prev.lastNow) || (!prev.nextRecheckAt.IsZero() && !now.Before(prev.nextRecheckAt)) {
		return false
	}
	if prev.subDir == "" {
		if len(prev.watchDirs) == 0 {
			return false
		}
		for dir, want := range prev.watchDirs {
			if fsutil.StatDir(dir) != want {
				return false
			}
		}
		return true
	}
	if fsutil.StatDir(prev.subDir) != prev.subDirStat {
		return false
	}
	if prev.rootFile != "" && fsutil.StatFile(prev.rootFile) != prev.rootStat {
		return false
	}
	for dir, want := range prev.dirStats {
		if fsutil.StatDir(dir) != want {
			return false
		}
	}
	for p, want := range prev.metaStats {
		if fsutil.StatFile(p) != want {
			return false
		}
	}
	for p, want := range prev.jsonlStats {
		if fsutil.StatFile(p) != want {
			return false
		}
	}
	return true
}

type claudeAgentRecord struct {
	id        string
	meta      claudeAgentMeta
	metaPath  string
	jsonlPath string
	scan      *claudeTranscriptScan
}

type claudeTopology struct {
	order    []string
	parentOf map[string]string
	depthOf  map[string]int
}

func (r *AgentTreeReader) buildSessionTree(projectsDir, sessionID string, includeMessages bool, now time.Time) (*sessionproto.AgentTreeSnapshot, *claudeTreeSnapEntry) {
	projects := fsutil.GlobNames(projectsDir, true, nil)
	dirs := subagentDirsWithProjects(projectsDir, []string{sessionID}, projects)
	if len(dirs) == 0 {
		return nil, &claudeTreeSnapEntry{
			watchDirs: collectClaudeNegativeWatchDirs(projectsDir, sessionID, projects),
			lastNow:   now,
		}
	}
	subDir := dirs[0]
	subDirStat := fsutil.StatDir(subDir)
	metaNames := r.readSubagentMetaNames(subDir, subDirStat)
	rootFile, rootStat := locateClaudeRootFile(subDir)
	entry := &claudeTreeSnapEntry{
		subDir:     subDir,
		subDirStat: subDirStat,
		rootFile:   rootFile,
		rootStat:   rootStat,
		metaStats:  make(map[string]fsutil.FileStat, len(metaNames)),
		jsonlStats: make(map[string]fsutil.FileStat, len(metaNames)),
		dirStats:   map[string]fsutil.FileStat{},
		lastNow:    now,
	}

	records, rawIDs := r.loadClaudeAgentRecords(subDir, metaNames, entry)
	runs := r.loadWorkflowRuns(subDir, entry)
	if len(records) == 0 && len(runs) == 0 {
		return nil, entry
	}
	var rootScan *claudeTranscriptScan
	if rootStat.Exists && rootStat.Regular {
		rootScan = r.readTranscriptScan(rootFile, rootStat)
	}

	scanOf := func(id string) *claudeTranscriptScan {
		if id == sessionID {
			return rootScan
		}
		if rec := records[id]; rec != nil {
			return rec.scan
		}
		return nil
	}
	topo := buildClaudeTopology(sessionID, rawIDs, records, scanOf, entry.jsonlStats, entry.metaStats)
	builtByID, alerts, nextRecheckAt := computeClaudeNodesAndAlerts(sessionID, topo, records, entry.jsonlStats, entry.metaStats, scanOf, now)
	snap := assembleClaudeSnapshot(sessionID, topo, builtByID, alerts, includeMessages, scanOf, records)
	snap = addWorkflowRuns(snap, runs, rootScan)
	entry.nextRecheckAt = nextRecheckAt
	entry.snap = snap
	return snap, entry
}

// locateClaudeRootFile 始终返回预期的父会话 .jsonl 路径及对应 stat（不存在时 exists=false），
// 使 canReuseClaudeSnap 能感知根 .jsonl 后续新建。
func locateClaudeRootFile(subDir string) (string, fsutil.FileStat) {
	rootFile := filepath.Dir(subDir) + ".jsonl"
	return rootFile, fsutil.StatFile(rootFile)
}

func (r *AgentTreeReader) loadClaudeAgentRecords(
	subDir string,
	metaNames []string,
	entry *claudeTreeSnapEntry,
) (map[string]*claudeAgentRecord, []string) {
	records := make(map[string]*claudeAgentRecord, len(metaNames))
	var rawIDs []string
	for _, name := range metaNames {
		agentID := name[len("agent-") : len(name)-len(".meta.json")]
		if !fsutil.IsSafePathSegment(agentID) {
			continue
		}
		metaPath := filepath.Join(subDir, name)
		mst := fsutil.StatFile(metaPath)
		entry.metaStats[metaPath] = mst
		meta, ok := r.readMetaCached(metaPath, mst)
		if !ok {
			continue
		}
		jsonlPath := filepath.Join(subDir, "agent-"+agentID+".jsonl")
		jst := fsutil.StatFile(jsonlPath)
		entry.jsonlStats[jsonlPath] = jst
		var scan *claudeTranscriptScan
		if jst.Exists && jst.Regular {
			scan = r.readTranscriptScan(jsonlPath, jst)
		}
		records[agentID] = &claudeAgentRecord{
			id:        agentID,
			meta:      meta,
			metaPath:  metaPath,
			jsonlPath: jsonlPath,
			scan:      scan,
		}
		rawIDs = append(rawIDs, agentID)
	}
	return records, rawIDs
}

func buildClaudeTopology(
	sessionID string,
	rawIDs []string,
	records map[string]*claudeAgentRecord,
	scanOf func(string) *claudeTranscriptScan,
	jsonlStats, metaStats map[string]fsutil.FileStat,
) claudeTopology {
	spawnOwner := collectClaudeSpawnOwners(sessionID, rawIDs, records, scanOf(sessionID))
	parentOf := resolveClaudeParents(sessionID, rawIDs, records, spawnOwner)
	childrenOf := groupSortedClaudeChildren(rawIDs, parentOf, records, scanOf, jsonlStats, metaStats)

	order := make([]string, 0, len(records))
	depthOf := map[string]int{sessionID: 0}
	queue := []string{sessionID}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		for _, ch := range childrenOf[cur] {
			if _, seen := depthOf[ch]; seen {
				continue
			}
			d := depthOf[cur] + 1
			if cur == sessionID && records[ch].meta.SpawnDepth > 1 && strings.TrimSpace(records[ch].meta.ParentAgentID) != "" {
				d = records[ch].meta.SpawnDepth
			}
			depthOf[ch] = d
			order = append(order, ch)
			queue = append(queue, ch)
		}
	}
	for _, id := range rawIDs {
		if _, seen := depthOf[id]; !seen {
			depthOf[id] = 1
			parentOf[id] = sessionID
			order = append(order, id)
		}
	}
	return claudeTopology{order: order, parentOf: parentOf, depthOf: depthOf}
}

func collectClaudeSpawnOwners(
	sessionID string,
	rawIDs []string,
	records map[string]*claudeAgentRecord,
	rootScan *claudeTranscriptScan,
) map[string]string {
	spawnOwner := map[string]string{}
	if rootScan != nil {
		for tid := range rootScan.spawns {
			spawnOwner[tid] = sessionID
		}
	}
	for _, id := range rawIDs {
		if sc := records[id].scan; sc != nil {
			for tid := range sc.spawns {
				spawnOwner[tid] = id
			}
		}
	}
	return spawnOwner
}

func resolveClaudeParents(
	sessionID string,
	rawIDs []string,
	records map[string]*claudeAgentRecord,
	spawnOwner map[string]string,
) map[string]string {
	parentOf := make(map[string]string, len(records))
	for _, id := range rawIDs {
		m := records[id].meta
		pid := strings.TrimSpace(m.ParentAgentID)
		if (pid == "" || pid == id) && m.ToolUseID != "" {
			if owner := spawnOwner[m.ToolUseID]; owner != "" && owner != id {
				pid = owner
			}
		}
		if pid == "" || pid == id || (pid != sessionID && records[pid] == nil) {
			pid = sessionID
		}
		parentOf[id] = pid
	}
	for _, id := range rawIDs {
		if hasClaudeCycle(parentOf, sessionID, id) {
			parentOf[id] = sessionID
		}
	}
	return parentOf
}

func claudeNodeStartTs(
	rec *claudeAgentRecord,
	pScan *claudeTranscriptScan,
	jsonlStat, metaStat fsutil.FileStat,
) int64 {
	if rec == nil {
		return 0
	}
	if rec.scan != nil && rec.scan.startedAt > 0 {
		return rec.scan.startedAt
	}
	if pScan != nil && rec.meta.ToolUseID != "" {
		if ts := pScan.spawns[rec.meta.ToolUseID].tsMs; ts > 0 {
			return ts
		}
	}
	if rec.scan != nil && rec.scan.updatedAt > 0 {
		return rec.scan.updatedAt
	}
	if jsonlStat.MtimeNs > 0 {
		return jsonlStat.MtimeNs / int64(time.Millisecond)
	}
	if metaStat.MtimeNs > 0 {
		return metaStat.MtimeNs / int64(time.Millisecond)
	}
	return 0
}

func groupSortedClaudeChildren(
	rawIDs []string,
	parentOf map[string]string,
	records map[string]*claudeAgentRecord,
	scanOf func(string) *claudeTranscriptScan,
	jsonlStats, metaStats map[string]fsutil.FileStat,
) map[string][]string {
	childrenOf := map[string][]string{}
	for _, id := range rawIDs {
		pid := parentOf[id]
		childrenOf[pid] = append(childrenOf[pid], id)
	}
	startOf := func(id string) int64 {
		rec := records[id]
		if rec == nil {
			return 0
		}
		return claudeNodeStartTs(rec, scanOf(parentOf[id]), jsonlStats[rec.jsonlPath], metaStats[rec.metaPath])
	}
	for pid, list := range childrenOf {
		slices.SortFunc(list, func(a, b string) int {
			if c := cmp.Compare(startOf(a), startOf(b)); c != 0 {
				return c
			}
			return cmp.Compare(a, b)
		})
		childrenOf[pid] = list
	}
	return childrenOf
}

func claudeScanCutoffTs(sc *claudeTranscriptScan) int64 {
	if sc == nil {
		return 0
	}
	return max(sc.lastUserTs, sc.lastInterruptTs)
}

func computeClaudeAncestorCutoffs(
	sessionID string,
	topo claudeTopology,
	scanOf func(string) *claudeTranscriptScan,
) map[string]int64 {
	cutoffs := make(map[string]int64, len(topo.order)+1)
	cutoffs[sessionID] = claudeScanCutoffTs(scanOf(sessionID))
	for _, id := range topo.order {
		pid := topo.parentOf[id]
		cutoffs[id] = max(cutoffs[pid], claudeScanCutoffTs(scanOf(id)))
	}
	return cutoffs
}

func claudeChildRefTs(rec *claudeAgentRecord, pScan *claudeTranscriptScan) int64 {
	if rec.scan != nil && rec.scan.updatedAt > 0 {
		return rec.scan.updatedAt
	}
	if pScan != nil && rec.meta.ToolUseID != "" {
		return pScan.spawns[rec.meta.ToolUseID].tsMs
	}
	return 0
}

func computeClaudeNodesAndAlerts(
	sessionID string,
	topo claudeTopology,
	records map[string]*claudeAgentRecord,
	jsonlStats, metaStats map[string]fsutil.FileStat,
	scanOf func(string) *claudeTranscriptScan,
	now time.Time,
) (map[string]sessionproto.AgentTreeNode, []sessionproto.AgentTreeAlert, time.Time) {
	builtByID := make(map[string]sessionproto.AgentTreeNode, len(topo.order))
	hasRunningDesc := map[string]bool{}
	hasWaitingDesc := map[string]bool{}
	ancestorCutoffTs := computeClaudeAncestorCutoffs(sessionID, topo, scanOf)
	var alerts []sessionproto.AgentTreeAlert
	var nextRecheckAt time.Time
	recordNext := func(t time.Time) {
		if !t.IsZero() && now.Before(t) && (nextRecheckAt.IsZero() || t.Before(nextRecheckAt)) {
			nextRecheckAt = t
		}
	}

	rootScan := scanOf(sessionID)
	for i := len(topo.order) - 1; i >= 0; i-- {
		id := topo.order[i]
		rec := records[id]
		pid := topo.parentOf[id]
		pScan := scanOf(pid)

		var parentRes claudeToolResultInfo
		hasParentRes := false
		if pScan != nil && rec.meta.ToolUseID != "" {
			parentRes, hasParentRes = pScan.toolResults[rec.meta.ToolUseID]
		}
		parentNotif := lookupClaudeTaskNotif(id, pScan, rootScan)
		if !isClaudeParentNotifActive(rec.scan, parentNotif) {
			parentNotif = claudeTaskNotif{}
		}
		childRefTs := claudeChildRefTs(rec, pScan)
		parentStoppedAfter := childRefTs > 0 && ancestorCutoffTs[pid] > childRefTs
		status, waitReason, failure, recheckAt := computeClaudeNodeStatus(
			rec.meta, rec.scan, jsonlStats[rec.jsonlPath],
			parentRes, hasParentRes, parentNotif,
			parentStoppedAfter, hasRunningDesc[id], hasWaitingDesc[id], now,
		)
		recordNext(recheckAt)
		if status == sessionproto.AgentNodeRunning || hasRunningDesc[id] {
			hasRunningDesc[pid] = true
		}
		if status == sessionproto.AgentNodeWaiting || hasWaitingDesc[id] {
			hasWaitingDesc[pid] = true
		}

		node := buildClaudeTreeNode(
			rec, pid, topo.depthOf[id], pScan, parentNotif,
			jsonlStats[rec.jsonlPath], metaStats[rec.metaPath], status, waitReason, failure,
		)
		builtByID[id] = node
		if a, ok := node.FailureAlert(); ok {
			alerts = append(alerts, a)
		}
	}
	slices.Reverse(alerts)
	return builtByID, alerts, nextRecheckAt
}

func lookupClaudeTaskNotif(id string, pScan, rootScan *claudeTranscriptScan) claudeTaskNotif {
	var best claudeTaskNotif
	if pScan != nil {
		if n, ok := pScan.taskNotifs[id]; ok {
			best = n
		}
	}
	if rootScan != nil && rootScan != pScan {
		if n, ok := rootScan.taskNotifs[id]; ok && (best.status == "" || n.tsMs >= best.tsMs) {
			best = n
		}
	}
	return best
}

func isClaudeParentNotifActive(sc *claudeTranscriptScan, notif claudeTaskNotif) bool {
	if notif.status == "" {
		return false
	}
	if sc == nil || sc.updatedAt == 0 {
		return true
	}
	return notif.tsMs > 0 && sc.updatedAt <= notif.tsMs
}

func buildClaudeTreeNode(
	rec *claudeAgentRecord,
	pid string,
	depth int,
	pScan *claudeTranscriptScan,
	parentNotif claudeTaskNotif,
	st, metaStat fsutil.FileStat,
	status, waitReason string,
	failure *sessionproto.AgentFailure,
) sessionproto.AgentTreeNode {
	m := rec.meta
	sc := rec.scan
	label := cmp.Or(strings.TrimSpace(m.Description), strings.TrimSpace(m.AgentType), rec.id)
	model := strings.TrimSpace(m.Model)
	trMtime := st.MtimeNs / int64(time.Millisecond)

	var steps, toolUses int
	var activity, activityKind, summary string
	var updatedAt int64
	if sc != nil {
		if sc.model != "" {
			model = sc.model
		}
		steps = sc.steps
		toolUses = sc.toolUses
		updatedAt = sc.updatedAt
		if status == sessionproto.AgentNodeRunning {
			activity = sc.lastActivity
			activityKind = sc.lastActivityKind
		}
		if sc.lastAnswer != "" {
			summary = fsutil.TruncateRunes(strings.TrimSpace(sc.lastAnswer), sessionproto.AgentNodeSummaryMaxRunes)
		}
	}
	notifActive := parentNotif.status != ""
	if status == sessionproto.AgentNodeCompleted && summary == "" && parentNotif.status == "completed" {
		if notifSummary := strings.TrimSpace(cmp.Or(parentNotif.summary, parentNotif.result)); notifSummary != "" {
			summary = fsutil.TruncateRunes(notifSummary, sessionproto.AgentNodeSummaryMaxRunes)
		}
	}
	startedAt := claudeNodeStartTs(rec, pScan, st, metaStat)
	if updatedAt == 0 {
		if notifActive && parentNotif.tsMs > 0 {
			updatedAt = cmp.Or(trMtime, parentNotif.tsMs, startedAt)
		} else {
			updatedAt = cmp.Or(trMtime, startedAt)
		}
	}
	return sessionproto.AgentTreeNode{
		ID:              rec.id,
		ParentID:        pid,
		Depth:           depth,
		TypeName:        strings.TrimSpace(m.AgentType),
		Role:            strings.TrimSpace(m.Description),
		Label:           label,
		Model:           model,
		Effort:          strings.TrimSpace(m.Effort),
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

func assembleClaudeSnapshot(
	sessionID string,
	topo claudeTopology,
	builtByID map[string]sessionproto.AgentTreeNode,
	alerts []sessionproto.AgentTreeAlert,
	includeMessages bool,
	scanOf func(string) *claudeTranscriptScan,
	records map[string]*claudeAgentRecord,
) *sessionproto.AgentTreeSnapshot {
	outNodes := make([]sessionproto.AgentTreeNode, 0, len(topo.order))
	labelOf := make(map[string]string, len(topo.order)+1)
	labelOf[sessionID] = "main"
	inTree := make(map[string]bool, len(topo.order)+1)
	inTree[sessionID] = true

	for _, id := range topo.order {
		n := builtByID[id]
		outNodes = append(outNodes, n)
		labelOf[id] = n.Label
		inTree[id] = true
	}

	var outMsgs []sessionproto.AgentTreeMessage
	if includeMessages {
		outMsgs = assembleClaudeTreeMessages(sessionID, topo, inTree, labelOf, builtByID, scanOf, records)
	}
	return sessionproto.NewAgentTreeSnapshot(sessionID, outNodes, outMsgs, alerts, len(outMsgs))
}

func hasClaudeNonSubagentTool(sc *claudeTranscriptScan) bool {
	if sc == nil {
		return false
	}
	for _, name := range sc.pendingToolNames {
		if name != "Agent" && name != "Task" {
			return true
		}
	}
	return false
}

func isTransientClaudeAPIError(errKind, text string) bool {
	switch errKind {
	case "rate_limit", "server_error", "overloaded":
		return true
	case "":
		return claudeTransientErrRe.MatchString(text)
	default:
		return false
	}
}

func resolveClaudeNodeError(
	sc *claudeTranscriptScan,
	jsonlStat fsutil.FileStat,
	parentRes claudeToolResultInfo,
	syncErr, notifSuppressTransient bool,
	now time.Time,
) (errText string, errSettled bool, nextRecheckAt time.Time) {
	if sc == nil || sc.lastError == "" {
		if syncErr {
			return cmp.Or(parentRes.summary, "subagent error"), true, time.Time{}
		}
		return "", true, time.Time{}
	}
	if sc.lastErrorTransient {
		if notifSuppressTransient {
			return "", true, time.Time{}
		}
		errTs := cmp.Or(sc.lastErrorTs, sc.updatedAt, jsonlStat.MtimeNs/int64(time.Millisecond))
		if errTs > 0 {
			settleAt := time.UnixMilli(errTs).Add(claudeTransientErrorSettle)
			if now.Before(settleAt) {
				return "", false, settleAt
			}
		}
	}
	return sc.lastError, true, time.Time{}
}

func claudeParentNotifOutcome(
	sc *claudeTranscriptScan,
	notif claudeTaskNotif,
) (status string, failure *sessionproto.AgentFailure) {
	switch notif.status {
	case "completed":
		return sessionproto.AgentNodeCompleted, nil
	case "failed":
		var scErr string
		if sc != nil && sc.lastError != "" && sc.lastError != "API error" {
			scErr = sc.lastError
		}
		errMsg := cmp.Or(scErr, notif.summary, notif.result, "subagent failed")
		return sessionproto.AgentNodeFailed, sessionproto.ClassifyAgentFailure(errMsg)
	default:
		return sessionproto.AgentNodeStopped, nil
	}
}

func computeClaudeNodeStatus(
	meta claudeAgentMeta,
	sc *claudeTranscriptScan,
	jsonlStat fsutil.FileStat,
	parentRes claudeToolResultInfo,
	hasParentRes bool,
	parentNotif claudeTaskNotif,
	parentStoppedAfter bool,
	hasRunningDesc, hasWaitingDesc bool,
	now time.Time,
) (status, waitReason string, failure *sessionproto.AgentFailure, nextRecheckAt time.Time) {
	if meta.StoppedByUser {
		return sessionproto.AgentNodeStopped, "", nil, time.Time{}
	}

	notifActive := parentNotif.status != ""
	noLaterChildActivity := (sc == nil || parentRes.tsMs == 0 || sc.updatedAt <= parentRes.tsMs) &&
		(!notifActive || parentNotif.tsMs <= parentRes.tsMs)
	syncDone := hasParentRes && !parentRes.isAsync && (parentRes.hasContent || parentRes.isError) && noLaterChildActivity
	syncErr := hasParentRes && !parentRes.isAsync && parentRes.isError && noLaterChildActivity && !hasRunningDesc && !meta.Finished

	errText, errSettled, nextRecheckAt := resolveClaudeNodeError(
		sc, jsonlStat, parentRes, syncErr, notifActive && !hasRunningDesc && !hasWaitingDesc, now,
	)
	if errText != "" {
		return sessionproto.AgentNodeFailed, "", sessionproto.ClassifyAgentFailure(errText), time.Time{}
	}

	if hasRunningDesc || hasWaitingDesc {
		if hasClaudeNonSubagentTool(sc) {
			return sessionproto.AgentNodeRunning, "", nil, nextRecheckAt
		}
		return sessionproto.AgentNodeWaiting, "subagent", nil, nextRecheckAt
	}

	if notifActive {
		st, fail := claudeParentNotifOutcome(sc, parentNotif)
		return st, "", fail, time.Time{}
	}
	if (meta.Finished && errSettled) || syncDone {
		return sessionproto.AgentNodeCompleted, "", nil, time.Time{}
	}
	if sc != nil && len(sc.pendingTools) == 0 && sc.lastEventKind == "assistant_text" && (sc.lastStopReason == "" || sc.lastStopReason == "end_turn") {
		return sessionproto.AgentNodeCompleted, "", nil, time.Time{}
	}
	if (sc != nil && sc.lastEventKind == "interrupted") || parentStoppedAfter {
		return sessionproto.AgentNodeStopped, "", nil, time.Time{}
	}
	return sessionproto.AgentNodeRunning, "", nil, nextRecheckAt
}

type claudeMsgBuilder struct {
	topo    claudeTopology
	inTree  map[string]bool
	labelOf map[string]string
	dedup   map[string]sessionproto.AgentTreeMessage
}

func (b *claudeMsgBuilder) add(m sessionproto.AgentTreeMessage) {
	if m.ID == "" || m.Preview == "" {
		return
	}
	if _, exists := b.dedup[m.ID]; !exists {
		b.dedup[m.ID] = m
	}
}

func (b *claudeMsgBuilder) resolveTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if b.inTree[raw] {
		return raw
	}
	for _, id := range b.topo.order {
		if strings.EqualFold(b.labelOf[id], raw) {
			return id
		}
	}
	return ""
}

func (b *claudeMsgBuilder) kindByDepth(fromID, toID string) string {
	if !b.inTree[fromID] || !b.inTree[toID] {
		return "message"
	}
	return sessionproto.AgentMessageKindByDepth(b.topo.depthOf[fromID], b.topo.depthOf[toID])
}

func assembleClaudeTreeMessages(
	rootID string,
	topo claudeTopology,
	inTree map[string]bool,
	labelOf map[string]string,
	nodes map[string]sessionproto.AgentTreeNode,
	scanOf func(string) *claudeTranscriptScan,
	records map[string]*claudeAgentRecord,
) []sessionproto.AgentTreeMessage {
	b := &claudeMsgBuilder{
		topo:    topo,
		inTree:  inTree,
		labelOf: labelOf,
		dedup:   map[string]sessionproto.AgentTreeMessage{},
	}
	for _, id := range topo.order {
		b.appendDelegateAndReport(id, topo.parentOf[id], records[id].meta, nodes[id], scanOf(topo.parentOf[id]), scanOf(id))
	}
	b.appendSendAndPeer(rootID, scanOf(rootID))
	for _, id := range topo.order {
		b.appendSendAndPeer(id, scanOf(id))
	}

	out := make([]sessionproto.AgentTreeMessage, 0, len(b.dedup))
	for _, m := range b.dedup {
		out = append(out, m)
	}
	sessionproto.SortAgentTreeMessages(out)
	return out
}

func (b *claudeMsgBuilder) appendDelegateAndReport(
	id, pid string,
	m claudeAgentMeta,
	node sessionproto.AgentTreeNode,
	pScan, cScan *claudeTranscriptScan,
) {
	addedDelegate := false
	if pScan != nil && m.ToolUseID != "" {
		if sp, ok := pScan.spawns[m.ToolUseID]; ok && sp.hasPrompt {
			b.add(sessionproto.AgentTreeMessage{
				ID:        "delegate-" + m.ToolUseID,
				NodeID:    pid,
				FromID:    pid,
				FromLabel: b.labelOf[pid],
				ToID:      id,
				ToLabel:   b.labelOf[id],
				Kind:      "delegate",
				Title:     cmp.Or(sp.description, b.labelOf[id]),
				Preview:   sp.preview,
				Truncated: sp.truncated,
				Read:      true,
				Timestamp: sp.tsMs,
				Time:      sp.timeStr,
			})
			addedDelegate = true
		}
	}
	if !addedDelegate && cScan != nil && cScan.hasFirstPrompt {
		b.add(sessionproto.AgentTreeMessage{
			ID:        "delegate-prompt-" + id,
			NodeID:    id,
			FromID:    pid,
			FromLabel: b.labelOf[pid],
			ToID:      id,
			ToLabel:   b.labelOf[id],
			Kind:      "delegate",
			Title:     b.labelOf[id],
			Preview:   cScan.firstPromptPreview,
			Truncated: cScan.firstPromptTruncated,
			Read:      true,
			Timestamp: cScan.firstPromptTs,
			Time:      cScan.firstPromptTime,
		})
	}
	if node.Status == sessionproto.AgentNodeCompleted && cScan != nil && strings.TrimSpace(cScan.lastAnswer) != "" {
		preview, trunc := fsutil.ClipPreview(strings.TrimSpace(cScan.lastAnswer), claudeMsgPreviewMaxRunes)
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
			Timestamp: cScan.lastAnswerTs,
			Time:      cScan.lastAnswerTime,
		})
	}
}

func (b *claudeMsgBuilder) appendSendAndPeer(ownerID string, sc *claudeTranscriptScan) {
	if sc == nil {
		return
	}
	for _, sm := range sc.sendMsgs {
		toID := b.resolveTarget(sm.to)
		toLabel := sm.to
		if toID != "" {
			toLabel = b.labelOf[toID]
		} else {
			toID = sm.to
		}
		b.add(sessionproto.AgentTreeMessage{
			ID:        sm.id,
			NodeID:    ownerID,
			FromID:    ownerID,
			FromLabel: b.labelOf[ownerID],
			ToID:      toID,
			ToLabel:   toLabel,
			Kind:      b.kindByDepth(ownerID, toID),
			Title:     sm.title,
			Preview:   sm.preview,
			Truncated: sm.truncated,
			Read:      true,
			Timestamp: sm.tsMs,
			Time:      sm.timeStr,
		})
	}
	for _, pm := range sc.peerMsgs {
		fromID := b.resolveTarget(pm.fromName)
		fromLabel := pm.fromName
		if fromID != "" {
			fromLabel = b.labelOf[fromID]
		} else {
			fromID = pm.fromName
		}
		b.add(sessionproto.AgentTreeMessage{
			ID:        pm.id,
			NodeID:    ownerID,
			FromID:    fromID,
			FromLabel: fromLabel,
			ToID:      ownerID,
			ToLabel:   b.labelOf[ownerID],
			Kind:      b.kindByDepth(fromID, ownerID),
			Preview:   pm.preview,
			Truncated: pm.truncated,
			Read:      true,
			Timestamp: pm.tsMs,
			Time:      pm.timeStr,
		})
	}
}

func (r *AgentTreeReader) readSubagentMetaNames(subDir string, st fsutil.FileStat) []string {
	if !st.Exists {
		r.dirMu.Lock()
		delete(r.dirCache, subDir)
		r.dirMu.Unlock()
		return nil
	}
	r.dirMu.Lock()
	if hit := r.dirCache[subDir]; hit != nil && hit.stat == st {
		names := hit.metaNames
		r.dirMu.Unlock()
		return names
	}
	r.dirMu.Unlock()

	entries, err := os.ReadDir(subDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, "agent-") && strings.HasSuffix(n, ".meta.json") && len(n) >= len("agent-")+len(".meta.json")+1 {
			names = append(names, n)
		}
	}
	slices.Sort(names)

	r.dirMu.Lock()
	if len(r.dirCache) >= claudeDirCacheMaxEntries {
		clear(r.dirCache)
	}
	r.dirCache[subDir] = &claudeDirCacheEntry{stat: st, metaNames: names}
	r.dirMu.Unlock()
	return names
}

func (r *AgentTreeReader) readMetaCached(path string, st fsutil.FileStat) (claudeAgentMeta, bool) {
	if !st.Exists || !st.Regular {
		return claudeAgentMeta{}, false
	}
	r.metaMu.Lock()
	if hit := r.metaCache[path]; hit != nil && hit.stat == st {
		m, ok := hit.meta, hit.ok
		r.metaMu.Unlock()
		return m, ok
	}
	r.metaMu.Unlock()

	data, err := os.ReadFile(path)
	var m claudeAgentMeta
	ok := err == nil && len(bytes.TrimSpace(data)) > 0 && json.Unmarshal(bytes.TrimSpace(data), &m) == nil

	r.metaMu.Lock()
	if len(r.metaCache) >= claudeMetaCacheMaxEntries {
		clear(r.metaCache)
	}
	r.metaCache[path] = &claudeMetaCacheEntry{stat: st, meta: m, ok: ok}
	r.metaMu.Unlock()
	return m, ok
}

func (r *AgentTreeReader) readTranscriptScan(path string, st fsutil.FileStat) *claudeTranscriptScan {
	if !st.Exists || !st.Regular {
		return nil
	}
	r.fileMu.Lock()
	hit := r.fileCache[path]
	if hit != nil && hit.view.stat == st {
		view := hit.view
		r.fileMu.Unlock()
		return view
	}
	r.fileMu.Unlock()

	var base claudeTranscriptScan
	if hit != nil && st.Size >= hit.committed.offset && hit.committed.offset > 0 {
		base = cloneClaudeScan(hit.committed)
	} else {
		base = newClaudeScan()
	}

	committed, view := scanClaudeTranscriptFrom(path, base)
	if committed == nil {
		if hit != nil {
			return hit.view
		}
		return nil
	}

	r.fileMu.Lock()
	if len(r.fileCache) >= claudeFileCacheMaxEntries {
		clear(r.fileCache)
	}
	r.fileCache[path] = &claudeScanCacheEntry{committed: committed, view: view}
	r.fileMu.Unlock()
	return view
}

func newClaudeScan() claudeTranscriptScan {
	return claudeTranscriptScan{
		seenMsgIDs:       map[string]bool{},
		pendingTools:     map[string]string{},
		pendingToolNames: map[string]string{},
		spawns:           map[string]claudeSpawnInfo{},
		toolResults:      map[string]claudeToolResultInfo{},
	}
}

func cloneClaudeScan(src *claudeTranscriptScan) claudeTranscriptScan {
	cp := *src
	cp.seenMsgIDs = maps.Clone(src.seenMsgIDs)
	cp.pendingTools = maps.Clone(src.pendingTools)
	cp.pendingToolNames = maps.Clone(src.pendingToolNames)
	cp.spawns = maps.Clone(src.spawns)
	cp.toolResults = maps.Clone(src.toolResults)
	cp.taskNotifs = maps.Clone(src.taskNotifs)
	cp.workflowRuns = maps.Clone(src.workflowRuns)
	cp.sendMsgs = slices.Clone(src.sendMsgs)
	cp.peerMsgs = slices.Clone(src.peerMsgs)
	return cp
}

func scanClaudeTranscriptFrom(path string, state claudeTranscriptScan) (committed, view *claudeTranscriptScan) {
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	if st.Size < state.offset {
		state = newClaudeScan()
	}
	if state.offset > 0 {
		if _, err := f.Seek(state.offset, io.SeekStart); err != nil {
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
		// 仅将带换行符的完整行提交进缓存状态；未换行 EOF 完整尾行仅应用到本次返回的副本，避免下次续扫重复累加。
		hasNL := line[len(line)-1] == '\n'
		if !hasNL {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}' {
				eofTail = trimmed
			}
			break
		}
		state.offset += int64(len(line))
		state.lineNo++
		applyClaudeTranscriptLine(line, state.lineNo, &state)
		if rerr != nil {
			break
		}
	}
	state.stat = st
	if len(eofTail) > 0 {
		v := cloneClaudeScan(&state)
		applyClaudeTranscriptLine(eofTail, state.lineNo+1, &v)
		return &state, &v
	}
	return &state, &state
}

func applyClaudeTranscriptLine(raw []byte, lineNo int64, st *claudeTranscriptScan) {
	if !fsutil.HasAny(raw, `"type":"user"`, `"type":"assistant"`, `"type":"attachment"`, `"type":"queue-operation"`, `"type": "queue-operation"`, `"queued_command"`) &&
		!(fsutil.HasAny(raw, "<task-notification", `\u003ctask-notification`) && !fsutil.HasAny(raw, `"type":"api-request`, `"type": "api-request`, `"prompt_snapshot"`)) {
		return
	}
	o, ok := fsutil.ParseObject(raw)
	if !ok {
		return
	}
	typ := fsutil.AsString(o["type"])
	switch typ {
	case "attachment", "assistant", "user":
	case "queue-operation":
		if fsutil.AsString(o["operation"]) != "enqueue" {
			return
		}
	default:
		return
	}
	tsMs := timestampMillis(o)
	timeStr := fsutil.AsString(o["timestamp"])
	if typ != "queue-operation" && tsMs > 0 {
		if st.startedAt == 0 || tsMs < st.startedAt {
			st.startedAt = tsMs
		}
		if tsMs > st.updatedAt {
			st.updatedAt = tsMs
		}
	}

	switch typ {
	case "queue-operation":
		applyClaudeTaskNotificationText(RawUserText(o["content"]), tsMs, st)
	case "attachment":
		att := fsutil.AsObj(o["attachment"])
		if name, body, ok := AgentPeerMessage(att); ok && body != "" {
			st.lastError = ""
			st.lastErrorTransient = false
			st.lastErrorTs = 0
			st.lastEventKind = "peer_message"
			preview, trunc := fsutil.ClipPreview(body, claudeMsgPreviewMaxRunes)
			id := "peer-" + cmp.Or(fsutil.AsString(o["uuid"]), "l"+strconv.FormatInt(lineNo, 10))
			st.peerMsgs = append(st.peerMsgs, claudePeerMsg{
				id:        id,
				fromName:  name,
				preview:   preview,
				truncated: trunc,
				tsMs:      tsMs,
				timeStr:   timeStr,
			})
		} else if att["type"] == "queued_command" {
			notifTs := cmp.Or(tsMs, timestampMillis(att))
			applyClaudeTaskNotificationText(RawUserText(att["prompt"]), notifTs, st)
		}
	case "assistant":
		if fsutil.Truthy(o["isMeta"]) {
			return
		}
		applyClaudeAssistantLine(o, lineNo, tsMs, timeStr, st)
	case "user":
		if fsutil.Truthy(o["isMeta"]) || fsutil.Truthy(o["isCompactSummary"]) {
			return
		}
		applyClaudeUserLine(o, tsMs, timeStr, st)
	}
}

func applyClaudeAssistantLine(o fsutil.Obj, lineNo, tsMs int64, timeStr string, st *claudeTranscriptScan) {
	msg := fsutil.AsObj(o["message"])
	if len(msg) == 0 {
		return
	}
	msgID := fsutil.AsString(msg["id"])
	if msgID == "" || !st.seenMsgIDs[msgID] {
		if msgID != "" {
			st.seenMsgIDs[msgID] = true
		}
		st.steps++
	}
	if model := fsutil.AsString(msg["model"]); RealModel(model) {
		st.model = model
	}
	if sr := fsutil.AsString(msg["stop_reason"]); sr != "" {
		st.lastStopReason = sr
	}
	if u := fsutil.AsObj(msg["usage"]); len(u) > 0 {
		st.tokens = ctxusage.Tokens{
			Input: fsutil.ToInt64(u["input_tokens"]), Output: fsutil.ToInt64(u["output_tokens"]),
			CacheRead: fsutil.ToInt64(u["cache_read_input_tokens"]), CacheWrite: fsutil.ToInt64(u["cache_creation_input_tokens"]),
		}.Total()
	}

	isErrMsg := fsutil.Truthy(o["isApiErrorMessage"])
	var texts []string
	var thinking string
	sawTool := false
	for _, item := range fsutil.AsList(msg["content"]) {
		blk := fsutil.AsObj(item)
		switch blk["type"] {
		case "text":
			if t := strings.TrimSpace(fsutil.AsString(blk["text"])); t != "" {
				texts = append(texts, t)
			}
		case "thinking":
			if t := strings.TrimSpace(fsutil.AsString(blk["thinking"])); t != "" {
				thinking = t
			}
		case "tool_use", "server_tool_use":
			sawTool = true
			st.toolUses++
			tid := fsutil.AsString(blk["id"])
			tname := fsutil.AsString(blk["name"])
			tin := fsutil.AsObj(blk["input"])
			act := cmp.Or(ToolDetail(tname, tin, nil), tname)
			if tid != "" {
				st.pendingTools[tid] = act
				st.pendingToolNames[tid] = tname
			}
			st.lastActivity = act
			st.lastActivityKind = "tool"
			st.lastActivityMsg = nil
			if look := transcript.PresentLookMap(tname, tin, ""); look.TitleCode != "" {
				st.lastActivityMsg = &locales.Msg{Key: look.TitleCode, Args: look.TitleArgs}
			}
			recordClaudeToolMessage(tname, tid, lineNo, tsMs, timeStr, tin, st)
		}
	}

	joinedText := strings.TrimSpace(strings.Join(texts, "\n"))
	switch {
	case isErrMsg:
		errKind := strings.ToLower(strings.TrimSpace(fsutil.AsString(o["error"])))
		st.lastError = cmp.Or(joinedText, errKind, "API error")
		st.lastErrorTransient = isTransientClaudeAPIError(errKind, st.lastError)
		st.lastErrorTs = tsMs
		st.lastEventKind = "error"
	case sawTool:
		st.lastError = ""
		st.lastErrorTransient = false
		st.lastErrorTs = 0
		st.lastEventKind = "assistant_tool"
	case joinedText != "":
		st.lastError = ""
		st.lastErrorTransient = false
		st.lastErrorTs = 0
		st.lastAnswer = joinedText
		st.lastAnswerTs = tsMs
		st.lastAnswerTime = timeStr
		st.lastEventKind = "assistant_text"
		if len(st.pendingTools) == 0 {
			st.lastActivity = ""
			st.lastActivityKind = ""
		}
	case thinking != "":
		st.lastError = ""
		st.lastErrorTransient = false
		st.lastErrorTs = 0
		st.lastEventKind = "assistant_thinking"
		if len(st.pendingTools) == 0 {
			st.lastActivity = fsutil.TruncateRunes(fsutil.FirstLine(thinking), 80)
			st.lastActivityKind = "thinking"
		}
	}
}

func recordClaudeToolMessage(tname, tid string, lineNo, tsMs int64, timeStr string, tin fsutil.Obj, st *claudeTranscriptScan) {
	switch tname {
	case "Agent", "Task":
		if tid == "" {
			return
		}
		prompt := strings.TrimSpace(fsutil.AsString(tin["prompt"]))
		desc := strings.TrimSpace(cmp.Or(fsutil.AsString(tin["description"]), fsutil.AsString(tin["name"])))
		preview, trunc := fsutil.ClipPreview(prompt, claudeMsgPreviewMaxRunes)
		st.spawns[tid] = claudeSpawnInfo{
			description: desc,
			preview:     preview,
			truncated:   trunc,
			hasPrompt:   prompt != "",
			tsMs:        tsMs,
			timeStr:     timeStr,
		}
	case "SendMessage":
		to := strings.TrimSpace(cmp.Or(fsutil.AsString(tin["to"]), fsutil.AsString(tin["recipient"])))
		body := strings.TrimSpace(cmp.Or(fsutil.AsString(tin["message"]), fsutil.AsString(tin["content"])))
		if body == "" {
			return
		}
		title := strings.TrimSpace(fsutil.AsString(tin["summary"]))
		preview, trunc := fsutil.ClipPreview(body, claudeMsgPreviewMaxRunes)
		id := "send-" + cmp.Or(tid, "l"+strconv.FormatInt(lineNo, 10))
		st.sendMsgs = append(st.sendMsgs, claudeSendMsg{
			id:        id,
			to:        to,
			title:     title,
			preview:   preview,
			truncated: trunc,
			tsMs:      tsMs,
			timeStr:   timeStr,
		})
	}
}

func applyClaudeUserLine(o fsutil.Obj, tsMs int64, timeStr string, st *claudeTranscriptScan) {
	content := fsutil.AsObj(o["message"])["content"]
	if HasToolResult(content) {
		tuRes := fsutil.AsObj(o["toolUseResult"])
		recordClaudeWorkflowLaunch(content, tuRes, tsMs, st)
		resAsync := fsutil.AsString(tuRes["status"]) == "async_launched" || fsutil.Truthy(tuRes["isAsync"])
		for _, item := range fsutil.AsList(content) {
			blk := fsutil.AsObj(item)
			if blk["type"] != "tool_result" {
				continue
			}
			tid := fsutil.AsString(blk["tool_use_id"])
			if tid == "" {
				continue
			}
			delete(st.pendingTools, tid)
			delete(st.pendingToolNames, tid)
			txt := RawUserText(blk["content"])
			if strings.Contains(txt, "[Request interrupted") && tsMs > st.lastInterruptTs {
				st.lastInterruptTs = tsMs
			}
			isAsync := resAsync || strings.HasPrefix(txt, "Async agent launched")
			st.toolResults[tid] = claudeToolResultInfo{
				isError:    fsutil.Truthy(blk["is_error"]),
				isAsync:    isAsync,
				hasContent: strings.TrimSpace(txt) != "",
				summary:    fsutil.TruncateRunes(fsutil.FirstLine(txt), 160),
				tsMs:       tsMs,
			}
		}
		st.lastEventKind = "tool_result"
		return
	}
	rawText := strings.TrimSpace(RawUserText(content))
	if strings.HasPrefix(rawText, "[Request interrupted") {
		if tsMs > st.lastInterruptTs {
			st.lastInterruptTs = tsMs
		}
		st.lastError = ""
		st.lastErrorTransient = false
		st.lastErrorTs = 0
		st.lastEventKind = "interrupted"
		return
	}
	notifTs := cmp.Or(fsutil.ToInt64(o["sentAtMs"]), tsMs)
	applyClaudeUserTaskNotifications(content, rawText, notifTs, st)
	text := strings.TrimSpace(UserText(content))
	if text == "" {
		return
	}
	if tsMs > st.lastUserTs {
		st.lastUserTs = tsMs
	}
	if !st.hasFirstPrompt {
		st.hasFirstPrompt = true
		st.firstPromptPreview, st.firstPromptTruncated = fsutil.ClipPreview(text, claudeMsgPreviewMaxRunes)
		st.firstPromptTs = tsMs
		st.firstPromptTime = timeStr
	}
	st.lastEventKind = "user"
	st.lastError = ""
	st.lastErrorTransient = false
	st.lastErrorTs = 0
}

func applyClaudeUserTaskNotifications(content any, rawText string, tsMs int64, st *claudeTranscriptScan) {
	if hasClaudeTaskNotifPrefix(rawText) {
		applyClaudeTaskNotificationText(rawText, tsMs, st)
		return
	}
	for _, b := range fsutil.AsList(content) {
		if m, ok := b.(fsutil.Obj); ok && m["type"] == "text" {
			applyClaudeTaskNotificationText(fsutil.AsString(m["text"]), tsMs, st)
		}
	}
}

func hasClaudeTaskNotifPrefix(s string) bool {
	if !strings.HasPrefix(s, "<task-notification") {
		return false
	}
	rest := s[len("<task-notification"):]
	return rest != "" && (rest[0] == '>' || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '\r')
}

func applyClaudeTaskNotificationText(raw string, tsMs int64, st *claudeTranscriptScan) {
	rest := strings.TrimSpace(raw)
	for hasClaudeTaskNotifPrefix(rest) {
		block, tail := splitClaudeTaskNotifBlock(rest)
		parseClaudeTaskNotifBlock(block, tsMs, st)
		rest = strings.TrimSpace(tail)
	}
}

func splitClaudeTaskNotifBlock(s string) (block, tail string) {
	gt := strings.IndexByte(s, '>')
	if gt < 0 {
		return "", ""
	}
	inner := s[gt+1:]
	const closeNotif = "</task-notification>"
	closeIdx := strings.Index(inner, closeNotif)
	if closeIdx < 0 {
		return inner, ""
	}
	// 若首处 </task-notification> 之后紧跟新块开头，则不把前文（如 <summary>）里的孤立 <result> 跨块吞并进后续通知。
	if !hasClaudeTaskNotifPrefix(strings.TrimSpace(inner[closeIdx+len(closeNotif):])) {
		resMin := 0
		if _, _, _, sumCloseEnd, hasSum := findXMLTagSpan(inner[:closeIdx], "summary", false); hasSum {
			resMin = sumCloseEnd
		}
		if resRel := strings.Index(inner[resMin:closeIdx], "<result>"); resRel >= 0 {
			if endClose, ok := findTaskNotifResultClose(inner, resMin+resRel, closeNotif); ok {
				closeIdx = endClose
			}
		}
	}
	return inner[:closeIdx], inner[closeIdx+len(closeNotif):]
}

// findTaskNotifResultClose 顺序定位与外层通知配对的 </result> 后的 </task-notification> 偏移，
// 要求两标签间不再出现新的 <task-notification> 且闭合后为空或紧接下一块，防止多块均有 <result> 时跨块吞并。
func findTaskNotifResultClose(inner string, resOpen int, closeNotif string) (int, bool) {
	const closeResult = "</result>"
	pos := resOpen + len("<result>")
	for pos < len(inner) {
		rel := strings.Index(inner[pos:], closeResult)
		if rel < 0 {
			return 0, false
		}
		afterRes := pos + rel + len(closeResult)
		nextClose := strings.Index(inner[afterRes:], closeNotif)
		if nextClose < 0 {
			return 0, false
		}
		if !strings.Contains(inner[afterRes:afterRes+nextClose], "<task-notification") {
			rest := strings.TrimSpace(inner[afterRes+nextClose+len(closeNotif):])
			if rest == "" || hasClaudeTaskNotifPrefix(rest) {
				return afterRes + nextClose, true
			}
		}
		pos = afterRes
	}
	return 0, false
}

func findXMLTagSpan(s, tag string, lastClose bool) (start, openEnd, closeStart, closeEnd int, ok bool) {
	openTag := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	start = strings.Index(s, openTag)
	if start < 0 {
		return 0, 0, 0, 0, false
	}
	openEnd = start + len(openTag)
	var relClose int
	if lastClose {
		relClose = strings.LastIndex(s[openEnd:], closeTag)
	} else {
		relClose = strings.Index(s[openEnd:], closeTag)
	}
	if relClose < 0 {
		return 0, 0, 0, 0, false
	}
	closeStart = openEnd + relClose
	closeEnd = closeStart + len(closeTag)
	return start, openEnd, closeStart, closeEnd, true
}

func extractXMLTag(s, tag string) (string, bool) {
	_, openEnd, closeStart, _, ok := findXMLTagSpan(s, tag, false)
	if !ok {
		return "", false
	}
	return strings.Clone(strings.TrimSpace(s[openEnd:closeStart])), true
}

func extractAllXMLTags(s, tag string) []string {
	var out []string
	for len(s) > 0 {
		_, openEnd, closeStart, closeEnd, ok := findXMLTagSpan(s, tag, false)
		if !ok {
			break
		}
		if v := strings.TrimSpace(s[openEnd:closeStart]); v != "" {
			out = append(out, strings.Clone(v))
		}
		s = s[closeEnd:]
	}
	return out
}

func parseClaudeTaskNotifBlock(block string, tsMs int64, st *claudeTranscriptScan) {
	var result string
	metaText := block
	if start, openEnd, closeStart, closeEnd, ok := findXMLTagSpan(block, "result", true); ok {
		result = strings.Clone(fsutil.TruncateRunes(strings.TrimSpace(block[openEnd:closeStart]), claudeNotifResultMaxRunes))
		metaText = block[:start] + block[closeEnd:]
	}
	statusRaw, ok := extractXMLTag(metaText, "status")
	if !ok {
		return
	}
	status := strings.ToLower(statusRaw)
	switch status {
	case "completed", "failed", "killed", "stopped":
	default:
		return
	}
	summaryRaw, _ := extractXMLTag(metaText, "summary")
	summary := strings.Clone(fsutil.TruncateRunes(strings.TrimSpace(summaryRaw), sessionproto.AgentNodeSummaryMaxRunes))
	for _, taskID := range extractAllXMLTags(metaText, "task-id") {
		if strings.HasPrefix(taskID, "__orphan_summary__:") {
			continue
		}
		if st.taskNotifs == nil {
			st.taskNotifs = map[string]claudeTaskNotif{}
		}
		notif := claudeTaskNotif{
			status:  status,
			summary: summary,
			result:  result,
			tsMs:    tsMs,
		}
		if prev, exists := st.taskNotifs[taskID]; !exists || notif.tsMs >= prev.tsMs {
			st.taskNotifs[taskID] = notif
		}
	}
}

// ReadMessageContent 校验 nodeID 归属 rootSessions 任一执行树后，按需从对应记录文件读取单条执行树消息全文。
func (r *AgentTreeReader) ReadMessageContent(
	projectsDir string,
	rootSessions []string,
	nodeID, messageID string,
) (sessionproto.AgentTreeMessageContent, error) {
	if projectsDir == "" || !fsutil.IsSafePathSegment(nodeID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeInvalidNode")
	}
	if !fsutil.IsSafePathSegment(messageID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeInvalidMessage")
	}

	path, ok := r.resolveAuthorizedNodePath(projectsDir, rootSessions, nodeID)
	if !ok {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeNodeNotInConv")
	}
	realPath, err := fsutil.ResolveContainedPath(projectsDir, path)
	if err != nil {
		if errors.Is(err, fsutil.ErrPathOutsideBase) {
			return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreePathOutOfBounds")
		}
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageNotFound")
	}

	return readClaudeMessageFromFile(realPath, nodeID, messageID)
}

func (r *AgentTreeReader) resolveAuthorizedNodePath(projectsDir string, rootSessions []string, nodeID string) (string, bool) {
	for _, root := range rootSessions {
		if !fsutil.IsSafePathSegment(root) {
			continue
		}
		if root == nodeID {
			if files := RecordsNamed(projectsDir, root); len(files) > 0 {
				return files[0], true
			}
			continue
		}
		snap := r.ReadSummary(projectsDir, root)
		if snap == nil {
			continue
		}
		if _, found := snap.NodeByID(nodeID); !found {
			continue
		}
		for _, subDir := range subagentDirs(projectsDir, []string{root}) {
			p := filepath.Join(subDir, "agent-"+nodeID+".jsonl")
			if fsutil.IsRegularFollow(p) {
				return p, true
			}
		}
	}
	return "", false
}

type claudeMsgLookup struct {
	nodeID           string
	messageID        string
	wantDelegate     string
	isDelegate       bool
	isDelegatePrompt bool
	wantSend         string
	isSend           bool
	wantPeer         string
	isPeer           bool
	isReport         bool
	lastAnswer       string
	lastAnswerTs     int64
	lastAnswerTime   string
}

func newClaudeMsgLookup(nodeID, messageID string) claudeMsgLookup {
	wantDelegate, isDelegate := strings.CutPrefix(messageID, "delegate-")
	_, isDelegatePrompt := strings.CutPrefix(messageID, "delegate-prompt-")
	wantSend, isSend := strings.CutPrefix(messageID, "send-")
	wantPeer, isPeer := strings.CutPrefix(messageID, "peer-")
	_, isReport := strings.CutPrefix(messageID, "report-")
	return claudeMsgLookup{
		nodeID:           nodeID,
		messageID:        messageID,
		wantDelegate:     wantDelegate,
		isDelegate:       isDelegate && !isDelegatePrompt,
		isDelegatePrompt: isDelegatePrompt,
		wantSend:         wantSend,
		isSend:           isSend,
		wantPeer:         wantPeer,
		isPeer:           isPeer,
		isReport:         isReport,
	}
}

func readClaudeMessageFromFile(path, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, error) {
	f, err := os.Open(path)
	if err != nil {
		return sessionproto.AgentTreeMessageContent{}, err
	}
	defer f.Close()

	lk := newClaudeMsgLookup(nodeID, messageID)
	br := bufio.NewReaderSize(f, 64*1024)
	var lineNo int64
	for {
		line, rerr := br.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			if res, hit := lk.inspectLine(line, lineNo); hit {
				return res, nil
			}
		}
		if rerr != nil {
			break
		}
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

func (lk *claudeMsgLookup) inspectLine(line []byte, lineNo int64) (sessionproto.AgentTreeMessageContent, bool) {
	o, ok := fsutil.ParseObject(line)
	if !ok {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	tsMs := timestampMillis(o)
	timeStr := fsutil.AsString(o["timestamp"])
	switch o["type"] {
	case "attachment":
		return lk.inspectPeer(o, lineNo, tsMs, timeStr)
	case "assistant":
		return lk.inspectAssistant(o, lineNo, tsMs, timeStr)
	case "user":
		return lk.inspectUserPrompt(o, tsMs, timeStr)
	}
	return sessionproto.AgentTreeMessageContent{}, false
}

func (lk *claudeMsgLookup) inspectPeer(o fsutil.Obj, lineNo, tsMs int64, timeStr string) (sessionproto.AgentTreeMessageContent, bool) {
	if !lk.isPeer {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	name, body, ok := AgentPeerMessage(fsutil.AsObj(o["attachment"]))
	if !ok || body == "" {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	curKey := cmp.Or(fsutil.AsString(o["uuid"]), "l"+strconv.FormatInt(lineNo, 10))
	if curKey != lk.wantPeer {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	return sessionproto.AgentTreeMessageContent{
		ID:        lk.messageID,
		NodeID:    lk.nodeID,
		FromID:    name,
		FromLabel: name,
		ToID:      lk.nodeID,
		Content:   body,
		Timestamp: tsMs,
		Time:      timeStr,
	}, true
}

func (lk *claudeMsgLookup) inspectAssistant(o fsutil.Obj, lineNo, tsMs int64, timeStr string) (sessionproto.AgentTreeMessageContent, bool) {
	if fsutil.Truthy(o["isMeta"]) {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	msg := fsutil.AsObj(o["message"])
	var texts []string
	sawTool := false
	for _, item := range fsutil.AsList(msg["content"]) {
		blk := fsutil.AsObj(item)
		switch blk["type"] {
		case "text":
			if t := strings.TrimSpace(fsutil.AsString(blk["text"])); t != "" {
				texts = append(texts, t)
			}
		case "tool_use", "server_tool_use":
			sawTool = true
			if res, hit := lk.inspectToolUse(blk, lineNo, tsMs, timeStr); hit {
				return res, true
			}
		}
	}
	if !sawTool && lk.isReport && !fsutil.Truthy(o["isApiErrorMessage"]) && len(texts) > 0 {
		lk.lastAnswer = strings.TrimSpace(strings.Join(texts, "\n"))
		lk.lastAnswerTs = tsMs
		lk.lastAnswerTime = timeStr
	}
	return sessionproto.AgentTreeMessageContent{}, false
}

func (lk *claudeMsgLookup) inspectToolUse(blk fsutil.Obj, lineNo, tsMs int64, timeStr string) (sessionproto.AgentTreeMessageContent, bool) {
	tid := fsutil.AsString(blk["id"])
	tname := fsutil.AsString(blk["name"])
	tin := fsutil.AsObj(blk["input"])
	if lk.isDelegate && (tname == "Agent" || tname == "Task") && tid == lk.wantDelegate {
		return sessionproto.AgentTreeMessageContent{
			ID:        lk.messageID,
			NodeID:    lk.nodeID,
			FromID:    lk.nodeID,
			Title:     strings.TrimSpace(cmp.Or(fsutil.AsString(tin["description"]), fsutil.AsString(tin["name"]))),
			Content:   strings.TrimSpace(fsutil.AsString(tin["prompt"])),
			Timestamp: tsMs,
			Time:      timeStr,
		}, true
	}
	if lk.isSend && tname == "SendMessage" && cmp.Or(tid, "l"+strconv.FormatInt(lineNo, 10)) == lk.wantSend {
		return sessionproto.AgentTreeMessageContent{
			ID:        lk.messageID,
			NodeID:    lk.nodeID,
			FromID:    lk.nodeID,
			ToID:      strings.TrimSpace(cmp.Or(fsutil.AsString(tin["to"]), fsutil.AsString(tin["recipient"]))),
			Title:     strings.TrimSpace(fsutil.AsString(tin["summary"])),
			Content:   strings.TrimSpace(cmp.Or(fsutil.AsString(tin["message"]), fsutil.AsString(tin["content"]))),
			Timestamp: tsMs,
			Time:      timeStr,
		}, true
	}
	return sessionproto.AgentTreeMessageContent{}, false
}

func (lk *claudeMsgLookup) inspectUserPrompt(o fsutil.Obj, tsMs int64, timeStr string) (sessionproto.AgentTreeMessageContent, bool) {
	if !lk.isDelegatePrompt || fsutil.Truthy(o["isMeta"]) || fsutil.Truthy(o["isCompactSummary"]) {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	content := fsutil.AsObj(o["message"])["content"]
	if HasToolResult(content) {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	text := strings.TrimSpace(UserText(content))
	if text == "" {
		return sessionproto.AgentTreeMessageContent{}, false
	}
	return sessionproto.AgentTreeMessageContent{
		ID:        lk.messageID,
		NodeID:    lk.nodeID,
		ToID:      lk.nodeID,
		Content:   text,
		Timestamp: tsMs,
		Time:      timeStr,
	}, true
}

func hasClaudeCycle(parentOf map[string]string, rootID, id string) bool {
	seen := map[string]bool{id: true}
	cur := parentOf[id]
	for cur != "" && cur != rootID {
		if seen[cur] {
			return true
		}
		seen[cur] = true
		cur = parentOf[cur]
	}
	return false
}

// FindSubagent 在 Claude Code 会话目录下查找子代理记录，并同步缓存执行树的失败/停止/完成状态。
func (r *AgentTreeReader) FindSubagent(projectsDir, toolUse, hint string, sessions []string) (SubagentFound, bool, error) {
	found, ok, err := findSubagentFile(projectsDir, toolUse, hint, sessions)
	if err != nil || !ok {
		return found, ok, err
	}
	for _, sid := range sessions {
		if snap := r.ReadSummary(projectsDir, sid); snap != nil {
			if n, hit := snap.NodeByID(found.Meta.AgentID); hit {
				found.Meta.ApplyTreeNode(n, false)
				break
			}
		}
	}
	return found, true, nil
}
