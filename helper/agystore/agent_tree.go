package agystore

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	maxSubagentRegBytes      = 64 * 1024
	maxAgentMsgReadMapBytes  = 256 * 1024
	maxAgentMsgBytes         = 2 * 1024 * 1024
	agentMsgPreviewMaxRunes  = 400
	agentMsgCacheMaxNodes    = 1024
	agentRegCacheMaxEntries  = 2048
	agentSnapCacheMaxEntries = 256

	stopAllSubagentsNotice = "[Notice] All your subagents and background tasks have been stopped"
)

var (
	agentMsgErrorRe = regexp.MustCompile(`with id "([0-9a-fA-F-]{36})" encountered an error[^\n:]*:?[ \t]*([^\n]*)`)
	agentMsgErrTail = regexp.MustCompile(`encountered an error[^\n:]*:?[ \t]*([^\n]*)`)
)

type rawSubagentReg struct {
	ConversationID string `json:"conversationId"`
	Descriptor     struct {
		TypeName string `json:"typeName"`
		Role     string `json:"role"`
	} `json:"subagentDescriptor"`
	State          string `json:"state"`
	SpawnStepIndex *int   `json:"spawnStepIndex"`
}

type subagentRegEntry struct {
	stat fsutil.FileStat
	reg  rawSubagentReg
	ok   bool
}

type rawAgentMsg struct {
	ID            string `json:"id"`
	Recipient     string `json:"recipient"`
	Sender        string `json:"sender"`
	Timestamp     string `json:"timestamp"`
	Content       string `json:"content"`
	RenderDetails *struct {
		MessageTitle string `json:"messageTitle"`
	} `json:"renderDetails"`
	SourceMetadata *struct {
		ConversationID string `json:"conversationId"`
	} `json:"sourceMetadata"`
}

type cachedAgentMsg struct {
	id              string
	recipient       string
	sender          string
	timestamp       string
	tsMs            int64
	tsTime          time.Time
	title           string
	preview         string
	truncated       bool
	isError         bool
	errorTargetID   string
	errorText       string
	isStopAllNotice bool
	skip            bool
}

type nodeMessagesCache struct {
	mu       sync.Mutex
	readStat fsutil.FileStat
	readMap  map[string]bool
	msgs     map[string]*cachedAgentMsg
}

type agentTreeSnapEntry struct {
	dbStamps        map[string]string
	dbChildren      map[string][]string
	subagentDirs    map[string]fsutil.FileStat
	subagentFiles   map[string]fsutil.FileStat
	msgDirs         map[string]fsutil.FileStat
	readMapStats    map[string]fsutil.FileStat
	swarmStat       fsutil.FileStat
	transcriptStats map[string]fsutil.FileStat
	liveConvDBStats map[string]fsutil.FileStat
	lastNow         time.Time
	nextAlertAt     time.Time
	snap            *sessionproto.AgentTreeSnapshot
}

type agentTreeMetrics struct {
	rebuilds int
}

// AgentTreeReader 是带缓存、并发安全的 Antigravity 多代理执行树只读读取器。
// 底层与 SwarmReader 共用 SharedCache，磁盘 I/O 期间不持锁。
type AgentTreeReader struct {
	cache *SharedCache
	now   func() time.Time

	regMu sync.Mutex
	regs  map[string]*subagentRegEntry

	snapMu    sync.Mutex
	snaps     map[string]*agentTreeSnapEntry
	ownedDirs map[string][]string
	metrics   agentTreeMetrics
}

// NewAgentTreeReader 构造多代理执行树读取器；cache 或 now 为 nil 时使用默认值。
func NewAgentTreeReader(cache *SharedCache, now func() time.Time) *AgentTreeReader {
	if cache == nil {
		cache = NewSharedCache()
	}
	if now == nil {
		now = time.Now
	}
	return &AgentTreeReader{
		cache:     cache,
		now:       now,
		regs:      map[string]*subagentRegEntry{},
		snaps:     map[string]*agentTreeSnapEntry{},
		ownedDirs: map[string][]string{},
	}
}

func (r *AgentTreeReader) stats() agentTreeMetrics {
	r.snapMu.Lock()
	defer r.snapMu.Unlock()
	return r.metrics
}

// KnownDescendants 返回缓存中已知属于 sessionID 的后代会话 ID 列表，供删盘后同步清理其他读取器缓存。
func (r *AgentTreeReader) KnownDescendants(agyDir, sessionID string) []string {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	keyPrefix := filepath.Clean(agyDir) + "\x00" + sessionID
	r.snapMu.Lock()
	nodes := slices.Clone(r.ownedDirs[keyPrefix])
	r.snapMu.Unlock()
	return nodes
}

// Forget 按会话精准淘汰执行树缓存、注册表项与消息预览缓存。
func (r *AgentTreeReader) Forget(agyDir, sessionID string) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return
	}
	cleanDir := filepath.Clean(agyDir)
	keyPrefix := cleanDir + "\x00" + sessionID

	r.snapMu.Lock()
	delete(r.snaps, keyPrefix+"\x000")
	delete(r.snaps, keyPrefix+"\x001")
	nodes := r.ownedDirs[keyPrefix]
	delete(r.ownedDirs, keyPrefix)
	r.snapMu.Unlock()

	allNodes := append([]string{sessionID}, nodes...)
	for _, nid := range allNodes {
		subDir := subagentsDirPath(agyDir, nid)
		r.cache.DeleteDir(subDir)
		r.cache.DeleteTranscript(TranscriptPath(agyDir, nid))
		r.cache.deleteSwarmSession(agyDir, nid)

		prefix := subDir + string(os.PathSeparator)
		r.regMu.Lock()
		for k := range r.regs {
			if strings.HasPrefix(k, prefix) {
				delete(r.regs, k)
			}
		}
		r.regMu.Unlock()
	}
}

// Read 读取会话 sessionID 的完整多代理执行树快照（含树内消息流预览与已读位）；无子节点时返回 nil。
func (r *AgentTreeReader) Read(agyDir, sessionID string) *sessionproto.AgentTreeSnapshot {
	return r.readSession(agyDir, sessionID, true)
}

// ReadSummary 读取会话 sessionID 的轻量执行树快照（不读取常规消息正文预览与 read.json，仍采集报错与全停通知）；无子节点时返回 nil。
func (r *AgentTreeReader) ReadSummary(agyDir, sessionID string) *sessionproto.AgentTreeSnapshot {
	return r.readSession(agyDir, sessionID, false)
}

func (r *AgentTreeReader) readSession(agyDir, sessionID string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	cleanDir := filepath.Clean(agyDir)
	modeBit := "0"
	if includeMessages {
		modeBit = "1"
	}
	snapKey := cleanDir + "\x00" + sessionID + "\x00" + modeBit
	ownerKey := cleanDir + "\x00" + sessionID

	db := readDB(agyDir)
	now := r.now()

	r.snapMu.Lock()
	prev := r.snaps[snapKey]
	var fullPrev *agentTreeSnapEntry
	if !includeMessages {
		fullPrev = r.snaps[ownerKey+"\x001"]
	}
	r.snapMu.Unlock()

	if prev != nil && r.canReuseSnap(agyDir, sessionID, prev, db, now) {
		return prev.snap
	}
	if !includeMessages && fullPrev != nil && r.canReuseSnap(agyDir, sessionID, fullPrev, db, now) {
		return fullPrev.snap.Summary()
	}

	built, entry, owned := r.buildSessionTree(agyDir, sessionID, db, includeMessages, now)
	r.snapMu.Lock()
	r.metrics.rebuilds++
	if len(r.snaps) >= agentSnapCacheMaxEntries {
		clear(r.snaps)
		clear(r.ownedDirs)
	}
	r.snaps[snapKey] = entry
	r.ownedDirs[ownerKey] = owned
	r.snapMu.Unlock()
	return built
}

func (r *AgentTreeReader) canReuseSnap(agyDir, sessionID string, prev *agentTreeSnapEntry, db dbCacheEntry, now time.Time) bool {
	if now.Before(prev.lastNow) || (!prev.nextAlertAt.IsZero() && !now.Before(prev.nextAlertAt)) {
		return false
	}
	if fsutil.StatFile(swarmMembersPath(agyDir, sessionID)) != prev.swarmStat {
		return false
	}
	return dbMapsMatch(prev, db) && snapFSStatsMatch(prev)
}

func dbMapsMatch(prev *agentTreeSnapEntry, db dbCacheEntry) bool {
	for id, wantStamp := range prev.dbStamps {
		if db.stamps[id] != wantStamp {
			return false
		}
	}
	for id, wantChildren := range prev.dbChildren {
		if !slices.Equal(db.children[id], wantChildren) {
			return false
		}
	}
	return true
}

func snapFSStatsMatch(prev *agentTreeSnapEntry) bool {
	return dirStatsMatch(prev.subagentDirs) &&
		fileStatsMatch(prev.subagentFiles) &&
		dirStatsMatch(prev.msgDirs) &&
		fileStatsMatch(prev.readMapStats) &&
		fileStatsMatch(prev.transcriptStats) &&
		fileStatsMatch(prev.liveConvDBStats)
}

func dirStatsMatch(m map[string]fsutil.FileStat) bool {
	for dir, want := range m {
		if fsutil.StatDir(dir) != want {
			return false
		}
	}
	return true
}

func fileStatsMatch(m map[string]fsutil.FileStat) bool {
	for path, want := range m {
		if fsutil.StatFile(path) != want {
			return false
		}
	}
	return true
}

func subagentsDirPath(agyDir, sessionID string) string {
	return filepath.Join(agyDir, "brain", sessionID, ".system_generated", "subagents")
}

func messagesDirPath(agyDir, sessionID string) string {
	return filepath.Join(agyDir, "brain", sessionID, ".system_generated", "messages")
}

type discoveredNode struct {
	id             string
	parentID       string
	depth          int
	reg            *rawSubagentReg
	regMtimeNs     int64
	rawCallArgs    map[string]any
	spawnAt        string
	spawnStepIndex int
	orderIndex     int
}

type subagentRegLoaded struct {
	reg     rawSubagentReg
	mtimeNs int64
}

type agyDiscoveredTree struct {
	nodes            map[string]*discoveredNode
	order            []string
	childrenByParent map[string][]string
	scans            map[string]*transcriptScanSnapshot
}

type agyCollectedSignals struct {
	msgErrors      map[string]subagentError
	nodeSignals    map[string]nodeMessageSignal
	stopAllByOwner map[string]time.Time
	rawTreeMsgs    []collectedTreeMsg
}

type agyStopPropagation struct {
	killed           map[string]bool
	ancestorKilled   map[string]bool
	effectiveStopAll map[string]time.Time
}

func (r *AgentTreeReader) buildSessionTree(
	agyDir, sessionID string,
	db dbCacheEntry,
	includeMessages bool,
	now time.Time,
) (*sessionproto.AgentTreeSnapshot, *agentTreeSnapEntry, []string) {
	entry := newAgentTreeSnapEntry(agyDir, sessionID, now)
	swarmMembers := r.cache.ReadSwarmMemberIDs(agyDir, sessionID)

	tree := r.discoverSessionTree(agyDir, sessionID, db, entry)
	if len(tree.order) == 0 {
		entry.snap = nil
		return nil, entry, nil
	}

	allTreeIDs, inTree := buildTreeMembership(sessionID, tree.order)
	signals := r.collectTreeSignals(agyDir, tree.nodes, allTreeIDs, includeMessages, entry)
	parentEndsMap := collectParentEnds(agyDir, sessionID, allTreeIDs, tree.childrenByParent)
	trByID := r.readTreeTranscripts(agyDir, tree.order)
	stops := propagateTreeStops(sessionID, tree, db.rows, parentEndsMap, signals.stopAllByOwner)

	builtByID, alerts, nextAlertAt := evaluateTreeNodes(
		agyDir, r.cache, tree, db.rows, trByID, entry.transcriptStats, entry.liveConvDBStats, tree.scans,
		swarmMembers, parentEndsMap, signals.msgErrors, signals.nodeSignals, stops, now,
	)

	snap := assembleSessionSnapshot(sessionID, db.rows, tree, inTree, builtByID, alerts, signals.rawTreeMsgs, includeMessages)
	entry.nextAlertAt = nextAlertAt
	entry.snap = snap
	return snap, entry, tree.order
}

func newAgentTreeSnapEntry(agyDir, sessionID string, now time.Time) *agentTreeSnapEntry {
	return &agentTreeSnapEntry{
		dbStamps:        map[string]string{},
		dbChildren:      map[string][]string{},
		subagentDirs:    map[string]fsutil.FileStat{},
		subagentFiles:   map[string]fsutil.FileStat{},
		msgDirs:         map[string]fsutil.FileStat{},
		readMapStats:    map[string]fsutil.FileStat{},
		swarmStat:       fsutil.StatFile(swarmMembersPath(agyDir, sessionID)),
		transcriptStats: map[string]fsutil.FileStat{},
		liveConvDBStats: map[string]fsutil.FileStat{},
		lastNow:         now,
	}
}

func (r *AgentTreeReader) discoverSessionTree(
	agyDir, sessionID string,
	db dbCacheEntry,
	entry *agentTreeSnapEntry,
) agyDiscoveredTree {
	tree := agyDiscoveredTree{
		nodes:            map[string]*discoveredNode{},
		childrenByParent: map[string][]string{},
		scans:            map[string]*transcriptScanSnapshot{},
	}
	queue := []string{sessionID}
	depthOf := map[string]int{sessionID: 0}

	addNode := func(cid, pid string, reg *rawSubagentReg, regMtimeNs int64, args map[string]any, spawnAt string) {
		if !IsSessionID(cid) || cid == sessionID || cid == pid {
			return
		}
		n := tree.nodes[cid]
		if n == nil {
			n = &discoveredNode{
				id:         cid,
				parentID:   pid,
				depth:      depthOf[pid] + 1,
				orderIndex: len(tree.order),
			}
			tree.nodes[cid] = n
			tree.order = append(tree.order, cid)
			depthOf[cid] = n.depth
			tree.childrenByParent[pid] = append(tree.childrenByParent[pid], cid)
			queue = append(queue, cid)
		}
		if reg != nil && n.reg == nil {
			cp := *reg
			n.reg = &cp
			n.regMtimeNs = regMtimeNs
			if reg.SpawnStepIndex != nil {
				n.spawnStepIndex = *reg.SpawnStepIndex
			}
		}
		if args != nil && n.rawCallArgs == nil {
			n.rawCallArgs = args
		}
		if spawnAt != "" && n.spawnAt == "" {
			n.spawnAt = spawnAt
		}
	}

	for i := 0; i < len(queue); i++ {
		r.expandDiscoveredNode(agyDir, queue[i], db, entry, &tree, addNode)
	}
	return tree
}

func (r *AgentTreeReader) expandDiscoveredNode(
	agyDir, cur string,
	db dbCacheEntry,
	entry *agentTreeSnapEntry,
	tree *agyDiscoveredTree,
	addNode func(cid, pid string, reg *rawSubagentReg, regMtimeNs int64, args map[string]any, spawnAt string),
) {
	entry.dbStamps[cur] = db.stamps[cur]
	entry.dbChildren[cur] = slices.Clone(db.children[cur])
	trPath := TranscriptPath(agyDir, cur)
	entry.transcriptStats[trPath] = fsutil.StatFile(trPath)

	subDir := subagentsDirPath(agyDir, cur)
	entry.subagentDirs[subDir] = fsutil.StatDir(subDir)
	if regNames, hasSubDir := r.cache.ReadDirJSONNames(subDir); hasSubDir {
		for _, item := range r.loadSubagentRegs(subDir, regNames, entry.subagentFiles) {
			cp := item.reg
			addNode(cp.ConversationID, cur, &cp, item.mtimeNs, nil, "")
		}
	}

	// 始终按偏移增量扫描 invoke_subagent，避免混合 subagents/ 目录时漏掉仅出现在 transcript.jsonl 中的子代理。
	scan := r.cache.ReadIncrementalScan(agyDir, cur)
	tree.scans[cur] = scan
	if scan != nil {
		for _, c := range scan.invokedCalls {
			addNode(c.childID, cur, nil, 0, c.rawArgs, c.createdAt)
		}
	}

	for _, ch := range db.children[cur] {
		addNode(ch, cur, nil, 0, nil, "")
	}
}

func buildTreeMembership(sessionID string, order []string) ([]string, map[string]bool) {
	allTreeIDs := make([]string, 0, len(order)+1)
	allTreeIDs = append(allTreeIDs, sessionID)
	allTreeIDs = append(allTreeIDs, order...)
	inTree := make(map[string]bool, len(allTreeIDs))
	for _, id := range allTreeIDs {
		inTree[id] = true
	}
	return allTreeIDs, inTree
}

func (r *AgentTreeReader) collectTreeSignals(
	agyDir string,
	nodes map[string]*discoveredNode,
	allTreeIDs []string,
	includeMessages bool,
	entry *agentTreeSnapEntry,
) agyCollectedSignals {
	sig := agyCollectedSignals{
		msgErrors:      map[string]subagentError{},
		nodeSignals:    map[string]nodeMessageSignal{},
		stopAllByOwner: map[string]time.Time{},
	}
	parentOf := func(id string) string {
		if dn := nodes[id]; dn != nil {
			return dn.parentID
		}
		return ""
	}
	for _, nid := range allTreeIDs {
		msgDir := messagesDirPath(agyDir, nid)
		entry.msgDirs[msgDir] = fsutil.StatDir(msgDir)
		msgs, readMap, readStat := r.cache.readNodeMessages(msgDir, includeMessages)
		if includeMessages {
			entry.readMapStats[filepath.Join(msgDir, "read.json")] = readStat
		}
		recordNodeMessages(nid, parentOf, msgs, readMap, includeMessages, &sig)
	}
	return sig
}

func recordNodeMessages(
	nid string,
	parentOf func(string) string,
	msgs []*cachedAgentMsg,
	readMap map[string]bool,
	includeMessages bool,
	sig *agyCollectedSignals,
) {
	stopAllAt := sig.stopAllByOwner[nid]
	onKeep := func(m *cachedAgentMsg) {
		if !m.tsTime.IsZero() {
			recordInterAgentMessageSignal(m, nid, "", parentOf, sig.nodeSignals)
		}
		if includeMessages {
			sig.rawTreeMsgs = append(sig.rawTreeMsgs, collectedTreeMsg{
				ownerID: nid,
				msg:     m,
				read:    readMap[m.id],
			})
		}
	}
	accumulateMessageSignals(msgs, "", sig.msgErrors, &stopAllAt, onKeep)
	if !stopAllAt.IsZero() {
		sig.stopAllByOwner[nid] = stopAllAt
	}
}

type nodeMessageSignal struct {
	replyAt      time.Time
	replySummary string
	promptAt     time.Time
}

func recordInterAgentMessageSignal(
	m *cachedAgentMsg,
	ownerID, filterTarget string,
	parentOf func(string) string,
	nodeSignals map[string]nodeMessageSignal,
) {
	if nodeSignals == nil || m == nil || m.tsTime.IsZero() || m.isError || m.isStopAllNotice || !IsSessionID(m.sender) {
		return
	}
	toID := cmp.Or(m.recipient, ownerID)
	if toID != "" && toID != m.sender && (filterTarget == "" || toID == filterTarget) {
		sig := nodeSignals[toID]
		if m.tsTime.After(sig.promptAt) {
			sig.promptAt = m.tsTime
			nodeSignals[toID] = sig
		}
	}
	if ownerID != "" && m.sender != "" && m.sender != ownerID && toID == ownerID &&
		(filterTarget == "" || m.sender == filterTarget) &&
		parentOf != nil && parentOf(m.sender) == ownerID {
		sig := nodeSignals[m.sender]
		if !m.tsTime.Before(sig.replyAt) {
			sig.replyAt = m.tsTime
			if summary := fsutil.TruncateRunes(strings.TrimSpace(m.preview), sessionproto.AgentNodeSummaryMaxRunes); summary != "" {
				sig.replySummary = summary
			}
			nodeSignals[m.sender] = sig
		}
	}
}

func collectParentEnds(agyDir, sessionID string, allTreeIDs []string, childrenByParent map[string][]string) map[string]subagentEnds {
	parentEndsMap := map[string]subagentEnds{}
	for _, id := range allTreeIDs {
		if id == sessionID || len(childrenByParent[id]) > 0 {
			parentEndsMap[id] = parentSubagentEnds(agyDir, id)
		}
	}
	return parentEndsMap
}

func (r *AgentTreeReader) readTreeTranscripts(agyDir string, order []string) map[string]*transcriptSummary {
	trByID := make(map[string]*transcriptSummary, len(order))
	for _, nid := range order {
		tr, _ := r.cache.ReadTranscriptSummary(agyDir, nid)
		trByID[nid] = tr
	}
	return trByID
}

func propagateTreeStops(
	sessionID string,
	tree agyDiscoveredTree,
	rows map[string]dbSummaryRow,
	parentEndsMap map[string]subagentEnds,
	stopAllByOwner map[string]time.Time,
) agyStopPropagation {
	out := agyStopPropagation{
		killed:           make(map[string]bool, len(tree.order)),
		ancestorKilled:   make(map[string]bool, len(tree.order)),
		effectiveStopAll: make(map[string]time.Time, len(tree.order)),
	}
	for _, nid := range tree.order {
		dn := tree.nodes[nid]
		pid := dn.parentID
		row, hasRow := rows[nid]
		pEnds := parentEndsMap[pid]
		sk := (dn.reg != nil && dn.reg.State == "SUBAGENT_STATE_KILLED") ||
			(hasRow && bool(row.Killed)) ||
			pEnds.killed[nid]
		ak := out.killed[pid]
		out.ancestorKilled[nid] = ak
		out.killed[nid] = sk || ak

		stAll := stopAllByOwner[sessionID]
		if t := out.effectiveStopAll[pid]; t.After(stAll) {
			stAll = t
		}
		if t := stopAllByOwner[pid]; t.After(stAll) {
			stAll = t
		}
		out.effectiveStopAll[nid] = stAll
	}
	return out
}

func evaluateTreeNodes(
	agyDir string,
	cache *SharedCache,
	tree agyDiscoveredTree,
	rows map[string]dbSummaryRow,
	trByID map[string]*transcriptSummary,
	trStats map[string]fsutil.FileStat,
	liveConvDBStats map[string]fsutil.FileStat,
	scans map[string]*transcriptScanSnapshot,
	swarmMembers map[string]bool,
	parentEndsMap map[string]subagentEnds,
	msgErrors map[string]subagentError,
	nodeSignals map[string]nodeMessageSignal,
	stops agyStopPropagation,
	now time.Time,
) (map[string]sessionproto.AgentTreeNode, []sessionproto.AgentTreeAlert, time.Time) {
	builtByID := make(map[string]sessionproto.AgentTreeNode, len(tree.order))
	hasRunningDesc := make(map[string]bool, len(tree.order))
	hasWaitingDesc := make(map[string]bool, len(tree.order))
	hasStoppedDesc := make(map[string]bool, len(tree.order))

	var nextAlertAt time.Time
	recordNext := func(t time.Time) {
		if !t.IsZero() && now.Before(t) && (nextAlertAt.IsZero() || t.Before(nextAlertAt)) {
			nextAlertAt = t
		}
	}

	var alerts []sessionproto.AgentTreeAlert
	for i := len(tree.order) - 1; i >= 0; i-- {
		nid := tree.order[i]
		dn := tree.nodes[nid]
		pid := dn.parentID
		row, hasRow := rows[nid]
		tr := trByID[nid]
		nodeSig := nodeSignals[nid]

		lastStepAt := nodeEffectiveLastStepAt(tr, row, hasRow, nodeSig)
		res := evaluateSingleNode(
			nid, lastStepAt, dn.regMtimeNs, dn.spawnAt,
			rows, row, hasRow, tr, parentEndsMap[pid], msgErrors[nid], nodeSig,
			stops.killed[nid], stops.ancestorKilled[nid], stops.effectiveStopAll[nid],
			hasRunningDesc[nid], hasWaitingDesc[nid], hasStoppedDesc[nid], now,
		)
		if cache != nil && res.status == sessionproto.AgentNodeRunning {
			var convDBNextAt time.Time
			tr, convDBNextAt = cache.overlayLiveConvDB(agyDir, nid, tr, trStats[TranscriptPath(agyDir, nid)], now, liveConvDBStats)
			recordNext(convDBNextAt)
		}
		recordNext(res.failNextAt)
		propagateDescendantFlags(pid, nid, res.status, hasRunningDesc, hasWaitingDesc, hasStoppedDesc)

		node := assembleTreeNode(agyDir, dn, row, hasRow, tr, scans[nid], swarmMembers[nid], nodeSig, res.status, res.waitReason, stops.killed[nid], res.failure)
		builtByID[nid] = node
		if alert, ok, nextAt := nodeAlertOf(node, tr, now); ok {
			alerts = append(alerts, alert)
		} else {
			recordNext(nextAt)
		}
	}
	slices.Reverse(alerts)
	return builtByID, alerts, nextAlertAt
}

type evaluatedNodeState struct {
	stop       subagentStopState
	failure    *sessionproto.AgentFailure
	failNextAt time.Time
	status     string
	waitReason string
}

func evaluateSingleNode(
	nid, lastStepAt string,
	regMtimeNs int64,
	spawnAt string,
	rows map[string]dbSummaryRow,
	row dbSummaryRow,
	hasRow bool,
	tr *transcriptSummary,
	parentEnds subagentEnds,
	msgErr subagentError,
	nodeSig nodeMessageSignal,
	isKilled, ancestorKilled bool,
	stopAllAt time.Time,
	hasRunningDesc, hasWaitingDesc, hasStoppedDesc bool,
	now time.Time,
) evaluatedNodeState {
	stop := resolveNodeStop(rows, parentEnds, msgErr, nid, lastStepAt, isKilled)
	failure, failNextAt := resolveAgentFailure(tr, stop, isKilled, now)
	terminalFailure := resolveTerminalAgentFailure(tr, stop, isKilled, failure)

	ownTurnIdle := nodeOwnTurnIdle(row, hasRow, tr, nodeSig)
	resumedAfterStopAll := isResumedAfterStopAll(lastStepAt, regMtimeNs, spawnAt, nodeSig.promptAt, stopAllAt)
	hasAnyDesc := hasRunningDesc || hasWaitingDesc || hasStoppedDesc
	stoppedByNotice := !stopAllAt.IsZero() && !resumedAfterStopAll && (!ownTurnIdle || (tr != nil && tr.SwarmWait) || hasAnyDesc)

	cleanlyCompleted := ((tr != nil && !tr.Unreadable && tr.Idle && !tr.SwarmWait) || (tr == nil && ownTurnIdle)) &&
		!hasAnyDesc && failure == nil && stop.stopped != SubagentFailed && !stoppedByNotice

	status, waitReason := computeNodeStatus(
		isKilled, ancestorKilled, cleanlyCompleted,
		terminalFailure, stoppedByNotice, ownTurnIdle,
		tr, hasRunningDesc, hasWaitingDesc,
	)
	return evaluatedNodeState{
		stop:       stop,
		failure:    failure,
		failNextAt: failNextAt,
		status:     status,
		waitReason: waitReason,
	}
}

// resolveTerminalAgentFailure 仅在存在权威停止信号或不可重试的 ERROR_MESSAGE 时返回终态失败，
// 普通步骤 status=="ERROR" 静置超时只挂在 node.Failure 用于告警，不触发不可逆的 AgentNodeFailed。
func resolveTerminalAgentFailure(tr *transcriptSummary, stop subagentStopState, killed bool, stepFailure *sessionproto.AgentFailure) *sessionproto.AgentFailure {
	if killed {
		return nil
	}
	if stop.stopped == SubagentFailed {
		if stepFailure != nil {
			return stepFailure
		}
		return sessionproto.ClassifyAgentFailure(cmp.Or(stop.reason, "model error"))
	}
	if hasTerminalTranscriptError(tr) {
		return stepFailure
	}
	return nil
}

func isResumedAfterStopAll(lastStepAt string, regMtimeNs int64, spawnAt string, promptAt, stopAllAt time.Time) bool {
	if stopAllAt.IsZero() {
		return false
	}
	if !promptAt.IsZero() && promptAt.After(stopAllAt) {
		return true
	}
	if lastStepAt != "" {
		return isAfterTime(lastStepAt, stopAllAt)
	}
	if regMtimeNs > 0 && time.Unix(0, regMtimeNs).After(stopAllAt) {
		return true
	}
	return isAfterTime(spawnAt, stopAllAt)
}

func nodeEffectiveLastStepAt(tr *transcriptSummary, row dbSummaryRow, hasRow bool, sig nodeMessageSignal) string {
	if s := nodeLastStepAt(tr, row, hasRow); s != "" {
		return s
	}
	if tr == nil && !sig.replyAt.IsZero() {
		return sig.replyAt.Format(time.RFC3339Nano)
	}
	return ""
}

func nodeLastStepAt(tr *transcriptSummary, row dbSummaryRow, hasRow bool) string {
	if tr != nil && tr.LastStepAt != "" {
		return tr.LastStepAt
	}
	if hasRow {
		return row.LastModifiedTime
	}
	return ""
}

func propagateDescendantFlags(pid, nid, status string, running, waiting, stopped map[string]bool) {
	switch status {
	case sessionproto.AgentNodeRunning:
		running[pid] = true
	case sessionproto.AgentNodeWaiting:
		waiting[pid] = true
	case sessionproto.AgentNodeStopped:
		stopped[pid] = true
	}
	if running[nid] {
		running[pid] = true
	}
	if waiting[nid] {
		waiting[pid] = true
	}
	if stopped[nid] {
		stopped[pid] = true
	}
}

func nodeAlertOf(node sessionproto.AgentTreeNode, tr *transcriptSummary, now time.Time) (sessionproto.AgentTreeAlert, bool, time.Time) {
	if node.Killed {
		return sessionproto.AgentTreeAlert{}, false, time.Time{}
	}
	if a, ok := node.FailureAlert(); ok {
		return a, true, time.Time{}
	}
	if node.Status == sessionproto.AgentNodeRunning && tr != nil && tr.MtimeNs > 0 {
		stuck, sinceMs, stuckNext := agentStuckAlert(tr.MtimeNs, now)
		if stuck {
			return sessionproto.AgentTreeAlert{
				ID:     "sys-" + node.ID + "-stuck",
				Kind:   "stuck",
				NodeID: node.ID,
				Label:  node.Label,
				Since:  sinceMs,
			}, true, time.Time{}
		}
		return sessionproto.AgentTreeAlert{}, false, stuckNext
	}
	return sessionproto.AgentTreeAlert{}, false, time.Time{}
}

func assembleSessionSnapshot(
	sessionID string,
	rows map[string]dbSummaryRow,
	tree agyDiscoveredTree,
	inTree map[string]bool,
	builtByID map[string]sessionproto.AgentTreeNode,
	alerts []sessionproto.AgentTreeAlert,
	rawTreeMsgs []collectedTreeMsg,
	includeMessages bool,
) *sessionproto.AgentTreeSnapshot {
	outNodes := make([]sessionproto.AgentTreeNode, 0, len(tree.order))
	labelOf := make(map[string]string, len(tree.order)+1)
	labelOf[sessionID] = cmp.Or(strings.TrimSpace(rows[sessionID].Title), "main")

	for _, nid := range tree.order {
		n := builtByID[nid]
		outNodes = append(outNodes, n)
		labelOf[nid] = n.Label
	}

	var outMsgs []sessionproto.AgentTreeMessage
	if includeMessages && len(rawTreeMsgs) > 0 {
		outMsgs = assembleTreeMessages(sessionID, inTree, tree.nodes, labelOf, rawTreeMsgs)
	}
	return sessionproto.NewAgentTreeSnapshot(sessionID, outNodes, outMsgs, alerts, len(outMsgs))
}

func resolveNodeStop(
	rows map[string]dbSummaryRow,
	parentEnds subagentEnds,
	msgErr subagentError,
	nid, lastStepAt string,
	isKilled bool,
) subagentStopState {
	if isKilled {
		return subagentStopState{stopped: SubagentKilled}
	}
	stop := resolveSubagentStop(rows, parentEnds, nid, lastStepAt)
	if msgErr.text == "" && msgErr.at.IsZero() {
		return stop
	}
	// 如果 messages/*.json 中的报错更新，优先使用它（除非节点在报错后继续写了新步骤或 DB 显示正在运行）
	row, hasRow := rows[nid]
	if hasRow && isRowRunning(row) {
		return stop
	}
	if !msgErr.at.IsZero() && isAfterTime(lastStepAt, msgErr.at) {
		return stop
	}
	if stop.stopped != SubagentFailed || msgErr.at.After(stop.errorAt) {
		return subagentStopState{stopped: SubagentFailed, reason: msgErr.text, errorAt: msgErr.at}
	}
	return stop
}

func nodeOwnTurnIdle(row dbSummaryRow, hasRow bool, tr *transcriptSummary, sig nodeMessageSignal) bool {
	if hasRow && isRowRunning(row) {
		return false
	}
	if tr != nil {
		if tr.Unreadable {
			return false
		}
		return tr.Idle
	}
	if hasRow {
		if row.StepCount > 0 {
			return true
		}
		return !sig.replyAt.IsZero() && !sig.promptAt.After(sig.replyAt)
	}
	return !sig.replyAt.IsZero() && !sig.promptAt.After(sig.replyAt)
}

func computeNodeStatus(
	isKilled, ancestorKilled, cleanlyCompleted bool,
	failure *sessionproto.AgentFailure,
	stoppedByNotice, ownTurnIdle bool,
	tr *transcriptSummary,
	hasRunningDesc, hasWaitingDesc bool,
) (status, waitReason string) {
	if isKilled {
		if ancestorKilled && cleanlyCompleted {
			return sessionproto.AgentNodeCompleted, ""
		}
		return sessionproto.AgentNodeKilled, ""
	}
	if failure != nil {
		return sessionproto.AgentNodeFailed, ""
	}
	if stoppedByNotice {
		return sessionproto.AgentNodeStopped, ""
	}
	if !ownTurnIdle {
		return sessionproto.AgentNodeRunning, ""
	}
	if hasRunningDesc || hasWaitingDesc {
		return sessionproto.AgentNodeWaiting, "subagent"
	}
	if tr != nil && tr.SwarmWait {
		return sessionproto.AgentNodeWaiting, "board"
	}
	return sessionproto.AgentNodeCompleted, ""
}

func resolveNodeIdentity(agyDir string, dn *discoveredNode, row dbSummaryRow, hasRow bool, tr *transcriptSummary) (typeName, role, label, model, effort string) {
	if dn.reg != nil {
		typeName = strings.TrimSpace(dn.reg.Descriptor.TypeName)
		role = strings.TrimSpace(dn.reg.Descriptor.Role)
	}
	if dn.rawCallArgs != nil {
		if typeName == "" {
			typeName = trimmedDecodedArg(dn.rawCallArgs, "TypeName")
		}
		if role == "" {
			role = trimmedDecodedArg(dn.rawCallArgs, "Role")
		}
	}
	title := ""
	if hasRow {
		title = strings.TrimSpace(row.Title)
	}
	label = cmp.Or(role, typeName, title)
	if label == "" {
		label = strings.TrimSpace(ReadZetaMeta(agyDir, dn.id).Title)
	}
	if tr != nil {
		model = tr.Model
		effort = tr.Effort
	}
	if model == "" && dn.rawCallArgs != nil {
		if m := trimmedDecodedArg(dn.rawCallArgs, "Model"); m != "" && m != "inherit" {
			model = m
			effort = ""
		}
	}
	return typeName, role, label, model, effort
}

func decodedArgString(raw map[string]any, key string) string {
	if raw == nil {
		return ""
	}
	v, ok := raw[key]
	if !ok {
		return ""
	}
	s, _ := decodeArgValue(v).(string)
	return s
}

func trimmedDecodedArg(raw map[string]any, key string) string {
	return strings.TrimSpace(decodedArgString(raw, key))
}

func labelFromRawCallArgs(raw map[string]any) string {
	return cmp.Or(trimmedDecodedArg(raw, "Role"), trimmedDecodedArg(raw, "TypeName"))
}

func assembleTreeNode(
	agyDir string,
	dn *discoveredNode,
	row dbSummaryRow,
	hasRow bool,
	tr *transcriptSummary,
	scan *transcriptScanSnapshot,
	isSwarm bool,
	nodeSig nodeMessageSignal,
	status, waitReason string,
	isKilled bool,
	failure *sessionproto.AgentFailure,
) sessionproto.AgentTreeNode {
	typeName, role, label, model, effort := resolveNodeIdentity(agyDir, dn, row, hasRow, tr)
	steps, activity, activityKind, activityMsg, summary, trMtimeMs, updatedAt := nodeTranscriptMetrics(row, hasRow, tr, status)
	if status == sessionproto.AgentNodeCompleted {
		if summary == "" && nodeSig.replySummary != "" {
			summary = nodeSig.replySummary
		}
		if updatedAt == 0 && !nodeSig.replyAt.IsZero() {
			updatedAt = nodeSig.replyAt.UnixMilli()
		}
	}

	toolUses := 0
	var tokens int64
	var startedAt int64
	if scan != nil {
		toolUses = scan.toolUses
		tokens = scan.tokens
		startedAt = parseISOMillis(scan.firstStepAt)
	}
	if startedAt == 0 {
		startedAt = updatedAt
	}

	return sessionproto.AgentTreeNode{
		ID:              dn.id,
		ParentID:        dn.parentID,
		Depth:           dn.depth,
		TypeName:        typeName,
		Role:            role,
		Label:           label,
		Tokens:          tokens,
		Model:           model,
		Effort:          effort,
		Status:          status,
		WaitReason:      waitReason,
		Killed:          isKilled,
		SwarmMember:     isSwarm,
		Steps:           steps,
		ToolUses:        toolUses,
		Activity:        activity,
		ActivityKind:    activityKind,
		ActivityMsg:     activityMsg,
		Summary:         summary,
		Failure:         failure,
		SpawnStepIndex:  dn.spawnStepIndex,
		StartedAt:       startedAt,
		UpdatedAt:       updatedAt,
		TranscriptMtime: trMtimeMs,
	}
}

func nodeTranscriptMetrics(
	row dbSummaryRow,
	hasRow bool,
	tr *transcriptSummary,
	status string,
) (steps int, activity, activityKind string, activityMsg *locales.Msg, summary string, trMtimeMs, updatedAt int64) {
	if tr != nil {
		steps = tr.Steps
		trMtimeMs = tr.MtimeNs / int64(time.Millisecond)
		updatedAt = cmp.Or(parseISOMillis(tr.LastStepAt), trMtimeMs)
		if status == sessionproto.AgentNodeRunning {
			activity = tr.Activity
			activityKind = tr.ActivityKind
			activityMsg = tr.ActivityMsg.Clone()
		}
		if tr.LastAnswer != "" {
			summary = fsutil.TruncateRunes(strings.TrimSpace(tr.LastAnswer), sessionproto.AgentNodeSummaryMaxRunes)
		}
	}
	if steps == 0 && hasRow && row.StepCount > 0 {
		steps = row.StepCount
	}
	if updatedAt == 0 && hasRow {
		updatedAt = parseISOMillis(row.LastModifiedTime)
	}
	return steps, activity, activityKind, activityMsg, summary, trMtimeMs, updatedAt
}

func (r *AgentTreeReader) loadSubagentRegs(subDir string, names []string, statOut map[string]fsutil.FileStat) []subagentRegLoaded {
	var regs []subagentRegLoaded
	for _, name := range names {
		path := filepath.Join(subDir, name)
		st := fsutil.StatFile(path)
		statOut[path] = st
		if !st.Exists || !st.Regular {
			continue
		}
		reg, ok := r.readSubagentRegCached(path, st)
		if !ok || !IsSessionID(reg.ConversationID) {
			continue
		}
		regs = append(regs, subagentRegLoaded{reg: reg, mtimeNs: st.MtimeNs})
	}
	spawnIdx := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p
	}
	slices.SortStableFunc(regs, func(a, b subagentRegLoaded) int {
		if c := cmp.Compare(spawnIdx(a.reg.SpawnStepIndex), spawnIdx(b.reg.SpawnStepIndex)); c != 0 {
			return c
		}
		return cmp.Compare(a.reg.ConversationID, b.reg.ConversationID)
	})
	return regs
}

func (r *AgentTreeReader) readSubagentRegCached(path string, st fsutil.FileStat) (rawSubagentReg, bool) {
	r.regMu.Lock()
	if hit := r.regs[path]; hit != nil && hit.stat == st {
		reg, ok := hit.reg, hit.ok
		r.regMu.Unlock()
		return reg, ok
	}
	r.regMu.Unlock()

	realStat, data, _, readErr := readRegularFileBounded(path, maxSubagentRegBytes)
	var reg rawSubagentReg
	ok := readErr == "" && json.Unmarshal(bytes.TrimSpace(data), &reg) == nil && IsSessionID(reg.ConversationID)
	if !realStat.Exists {
		realStat = st
	}
	r.regMu.Lock()
	if len(r.regs) >= agentRegCacheMaxEntries {
		clear(r.regs)
	}
	r.regs[path] = &subagentRegEntry{stat: realStat, reg: reg, ok: ok}
	r.regMu.Unlock()
	return reg, ok
}

func readNodeReadMap(nc *nodeMessagesCache, readPath string) (map[string]bool, fsutil.FileStat) {
	st := fsutil.StatFile(readPath)
	if !st.Exists || !st.Regular {
		nc.mu.Lock()
		nc.readStat = st
		nc.readMap = nil
		nc.mu.Unlock()
		return nil, st
	}
	nc.mu.Lock()
	if nc.readStat == st && nc.readMap != nil {
		out := nc.readMap
		nc.mu.Unlock()
		return out, st
	}
	nc.mu.Unlock()

	realStat, data, _, readErr := readRegularFileBounded(readPath, maxAgentMsgReadMapBytes)
	if readErr != "" {
		return nil, st
	}
	var m map[string]bool
	if json.Unmarshal(bytes.TrimSpace(data), &m) != nil {
		return nil, realStat
	}
	nc.mu.Lock()
	nc.readStat = realStat
	nc.readMap = m
	nc.mu.Unlock()
	return m, realStat
}

func parseAgentMessageFile(path, filename string) *cachedAgentMsg {
	_, data, tooLarge, readErr := readRegularFileBounded(path, maxAgentMsgBytes)
	if readErr != "" || tooLarge {
		return &cachedAgentMsg{skip: true}
	}
	var raw rawAgentMsg
	if json.Unmarshal(bytes.TrimSpace(data), &raw) != nil {
		return &cachedAgentMsg{skip: true}
	}
	msgID := cmp.Or(strings.TrimSpace(raw.ID), strings.TrimSuffix(filename, ".json"))
	sender := strings.TrimSpace(raw.Sender)
	recipient := strings.TrimSpace(raw.Recipient)
	content := strings.TrimSpace(raw.Content)
	title := ""
	if raw.RenderDetails != nil {
		title = strings.TrimSpace(raw.RenderDetails.MessageTitle)
	}
	tsTime, okTime := parseAgyTime(raw.Timestamp)
	var tsMs int64
	if okTime {
		tsMs = tsTime.UnixMilli()
	}

	// 白名单 1：system 报错通知与全量停止通知
	if sender == "system" {
		if strings.Contains(content, "encountered an error") {
			targetID := ""
			if raw.SourceMetadata != nil && IsSessionID(raw.SourceMetadata.ConversationID) {
				targetID = raw.SourceMetadata.ConversationID
			}
			errText := content
			if m := agentMsgErrorRe.FindStringSubmatch(content); m != nil {
				if targetID == "" && IsSessionID(m[1]) {
					targetID = strings.ToLower(m[1])
				}
				if strings.TrimSpace(m[2]) != "" {
					errText = strings.TrimSpace(m[2])
				}
			} else if m := agentMsgErrTail.FindStringSubmatch(content); m != nil && strings.TrimSpace(m[1]) != "" {
				errText = strings.TrimSpace(m[1])
			}
			preview, truncated := fsutil.ClipPreview(content, agentMsgPreviewMaxRunes)
			return &cachedAgentMsg{
				id:            msgID,
				recipient:     recipient,
				sender:        sender,
				timestamp:     raw.Timestamp,
				tsMs:          tsMs,
				tsTime:        tsTime,
				title:         title,
				preview:       preview,
				truncated:     truncated,
				isError:       true,
				errorTargetID: targetID,
				errorText:     errText,
			}
		}
		if strings.Contains(content, stopAllSubagentsNotice) {
			preview, truncated := fsutil.ClipPreview(content, agentMsgPreviewMaxRunes)
			return &cachedAgentMsg{
				id:              msgID,
				recipient:       recipient,
				sender:          sender,
				timestamp:       raw.Timestamp,
				tsMs:            tsMs,
				tsTime:          tsTime,
				title:           title,
				preview:         preview,
				truncated:       truncated,
				isStopAllNotice: true,
			}
		}
		// 其余系统消息（含 [swarm] 广播等）一律过滤
		return &cachedAgentMsg{skip: true}
	}

	// 白名单 2：树内节点间消息（sender 须为合法会话号，自动排除 */task-* 与 user；正文非空，自动排除仅 stepPayload 空记录）
	if !IsSessionID(sender) || content == "" || strings.HasPrefix(content, "[swarm]") {
		return &cachedAgentMsg{skip: true}
	}
	preview, truncated := fsutil.ClipPreview(content, agentMsgPreviewMaxRunes)
	return &cachedAgentMsg{
		id:        msgID,
		recipient: recipient,
		sender:    sender,
		timestamp: raw.Timestamp,
		tsMs:      tsMs,
		tsTime:    tsTime,
		title:     title,
		preview:   preview,
		truncated: truncated,
	}
}

type collectedTreeMsg struct {
	ownerID string
	msg     *cachedAgentMsg
	read    bool
}

func classifyTreeMessage(
	rootID string,
	inTree map[string]bool,
	nodes map[string]*discoveredNode,
	labelOf map[string]string,
	m *cachedAgentMsg,
	toID string,
) (kind, fromID, fromLabel string, ok bool) {
	switch {
	case m.isError:
		if m.errorTargetID != "" {
			if !inTree[m.errorTargetID] {
				return "", "", "", false
			}
			return "error", m.errorTargetID, labelOf[m.errorTargetID], true
		}
		return "error", m.sender, labelOf[m.sender], true
	case m.isStopAllNotice:
		return "notice", "system", "system", true
	default:
		if !inTree[m.sender] {
			return "", "", "", false
		}
		kind = sessionproto.AgentMessageKindByDepth(nodeDepth(rootID, nodes, m.sender), nodeDepth(rootID, nodes, toID))
		return kind, m.sender, labelOf[m.sender], true
	}
}

func nodeDepth(rootID string, nodes map[string]*discoveredNode, id string) int {
	if id == rootID {
		return 0
	}
	if n := nodes[id]; n != nil {
		return n.depth
	}
	return -1
}

func assembleTreeMessages(
	rootID string,
	inTree map[string]bool,
	nodes map[string]*discoveredNode,
	labelOf map[string]string,
	collected []collectedTreeMsg,
) []sessionproto.AgentTreeMessage {
	dedup := make(map[string]sessionproto.AgentTreeMessage, len(collected))
	for _, item := range collected {
		m := item.msg
		toID := cmp.Or(m.recipient, item.ownerID)
		if !inTree[toID] {
			continue
		}
		kind, fromID, fromLabel, ok := classifyTreeMessage(rootID, inTree, nodes, labelOf, m, toID)
		if !ok {
			continue
		}
		out := sessionproto.AgentTreeMessage{
			ID:        m.id,
			NodeID:    item.ownerID,
			FromID:    fromID,
			FromLabel: fromLabel,
			ToID:      toID,
			ToLabel:   labelOf[toID],
			Kind:      kind,
			Title:     m.title,
			Preview:   m.preview,
			Truncated: m.truncated,
			Read:      item.read,
			Timestamp: m.tsMs,
			Time:      m.timestamp,
		}
		if prev, exists := dedup[m.id]; !exists || (!prev.Read && out.Read) {
			dedup[m.id] = out
		}
	}

	out := make([]sessionproto.AgentTreeMessage, 0, len(dedup))
	for _, m := range dedup {
		out = append(out, m)
	}
	sessionproto.SortAgentTreeMessages(out)
	return out
}

func isAfterTime(iso string, ref time.Time) bool {
	if iso == "" || ref.IsZero() {
		return false
	}
	t, ok := parseAgyTime(iso)
	return ok && t.After(ref)
}

// ReadMessageContent 校验 nodeID 归属 rootSessions 任一执行树后，安全读取单条消息全文。
func (r *AgentTreeReader) ReadMessageContent(
	agyDir string,
	rootSessions []string,
	nodeID, messageID string,
) (sessionproto.AgentTreeMessageContent, error) {
	if agyDir == "" || !IsSessionID(nodeID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeInvalidNode")
	}
	if !isSafeMessageFilename(messageID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeInvalidMessage")
	}
	if !r.nodeInSessions(agyDir, rootSessions, nodeID) {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeNodeNotInConv")
	}

	msgDir := messagesDirPath(agyDir, nodeID)
	target := filepath.Join(msgDir, messageID+".json")
	realTarget, err := fsutil.ResolveContainedPath(msgDir, target)
	if err != nil {
		if errors.Is(err, fsutil.ErrPathOutsideBase) {
			return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreePathOutOfBounds")
		}
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageNotFound")
	}

	_, data, tooLarge, readErr := readRegularFileBounded(realTarget, maxAgentMsgBytes)
	if tooLarge {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageTooLarge")
	}
	if readErr != "" {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageReadFailed", "detail", readErr)
	}
	var raw rawAgentMsg
	if err := json.Unmarshal(bytes.TrimSpace(data), &raw); err != nil {
		return sessionproto.AgentTreeMessageContent{}, locales.Err("errAgentTreeMessageReadFailed", "detail", err.Error())
	}
	title := ""
	if raw.RenderDetails != nil {
		title = strings.TrimSpace(raw.RenderDetails.MessageTitle)
	}
	var tsMs int64
	if t, ok := parseAgyTime(raw.Timestamp); ok {
		tsMs = t.UnixMilli()
	}
	return sessionproto.AgentTreeMessageContent{
		ID:        cmp.Or(strings.TrimSpace(raw.ID), messageID),
		NodeID:    nodeID,
		FromID:    strings.TrimSpace(raw.Sender),
		ToID:      cmp.Or(strings.TrimSpace(raw.Recipient), nodeID),
		Title:     title,
		Content:   raw.Content,
		Timestamp: tsMs,
		Time:      raw.Timestamp,
	}, nil
}

func isSafeMessageFilename(id string) bool {
	return fsutil.IsSafePathSegment(id) && id != "read" && !strings.HasSuffix(id, ".json")
}

func (r *AgentTreeReader) nodeInSessions(agyDir string, rootSessions []string, nodeID string) bool {
	for _, root := range rootSessions {
		if !IsSessionID(root) {
			continue
		}
		if root == nodeID {
			return true
		}
		if snap := r.ReadSummary(agyDir, root); snap != nil {
			if _, ok := snap.NodeByID(nodeID); ok {
				return true
			}
		}
	}
	return false
}

// InspectProgress 查询子代理 rootID 及其后代树的实时进度快照（复用缓存，不再无缓存全树扫盘）。
func (r *AgentTreeReader) InspectProgress(agyDir, parentID, rootID string) SubagentProgress {
	if agyDir == "" || !IsSessionID(rootID) {
		return SubagentProgress{}
	}
	if IsSessionID(parentID) && parentID != rootID {
		if snap := r.ReadSummary(agyDir, parentID); snap != nil {
			if prog, ok := r.ProgressFromSnapshot(agyDir, parentID, rootID, snap); ok {
				return prog
			}
		}
	}
	return r.inspectStandaloneRoot(agyDir, parentID, rootID)
}

// ProgressFromSnapshot 直接从已读取的父会话快照 snap 中提取某个根子代理 rootID 及后代子树的进度，
// 供 agybridge 每轮轮询只读一次树后给全部活跃后台任务复用。
func (r *AgentTreeReader) ProgressFromSnapshot(agyDir, parentID, rootID string, snap *sessionproto.AgentTreeSnapshot) (SubagentProgress, bool) {
	if snap == nil || !IsSessionID(rootID) {
		return SubagentProgress{}, false
	}
	rootNode, ok := snap.NodeByID(rootID)
	if !ok {
		return SubagentProgress{}, false
	}
	// 收集 rootID 及其全部后代
	inSubtree := map[string]bool{rootID: true}
	var subtree []sessionproto.AgentTreeNode
	for _, n := range snap.Nodes {
		if n.ID == rootID || inSubtree[n.ParentID] {
			inSubtree[n.ID] = true
			subtree = append(subtree, n)
		}
	}
	var stop subagentStopState
	if rootNode.Status == sessionproto.AgentNodeFailed && IsSessionID(parentID) {
		if e, ok := parentSubagentEnds(agyDir, parentID).errors[rootNode.ID]; ok {
			stop.errorAt = e.at
		}
		msgs, _, _ := r.cache.readNodeMessages(messagesDirPath(agyDir, parentID), false)
		for _, m := range msgs {
			if m != nil && !m.skip && m.isError && m.errorTargetID == rootNode.ID && m.tsTime.After(stop.errorAt) {
				stop.errorAt = m.tsTime
			}
		}
	}
	return buildSubagentProgress(rootNode, subtree, stop), true
}

func (r *AgentTreeReader) loadStandaloneParentSignals(
	agyDir, parentID, rootID string,
) (pEnds subagentEnds, msgErr subagentError, nodeSig nodeMessageSignal, stopAllAt time.Time, reg *rawSubagentReg, regMtimeNs int64) {
	if !IsSessionID(parentID) {
		return pEnds, msgErr, nodeSig, stopAllAt, nil, 0
	}
	pEnds = parentSubagentEnds(agyDir, parentID)
	subFile := filepath.Join(subagentsDirPath(agyDir, parentID), rootID+".json")
	if st := fsutil.StatFile(subFile); st.Exists && st.Regular {
		if parsed, ok := r.readSubagentRegCached(subFile, st); ok {
			reg = &parsed
			regMtimeNs = st.MtimeNs
		}
	}
	errs := map[string]subagentError{}
	nodeSigs := map[string]nodeMessageSignal{}
	parentOf := func(id string) string {
		if id == rootID {
			return parentID
		}
		return ""
	}
	if msgs, _, _ := r.cache.readNodeMessages(messagesDirPath(agyDir, parentID), false); len(msgs) > 0 {
		accumulateMessageSignals(msgs, rootID, errs, &stopAllAt, func(m *cachedAgentMsg) {
			recordInterAgentMessageSignal(m, parentID, rootID, parentOf, nodeSigs)
		})
	}
	if IsSessionID(rootID) && rootID != parentID {
		if msgs, _, _ := r.cache.readNodeMessages(messagesDirPath(agyDir, rootID), false); len(msgs) > 0 {
			accumulateMessageSignals(msgs, rootID, nil, nil, func(m *cachedAgentMsg) {
				recordInterAgentMessageSignal(m, rootID, rootID, nil, nodeSigs)
			})
		}
	}
	return pEnds, errs[rootID], nodeSigs[rootID], stopAllAt, reg, regMtimeNs
}

func summarizeChildSnapStatuses(childSnap *sessionproto.AgentTreeSnapshot) (descendants []sessionproto.AgentTreeNode, hasRunning, hasWaiting, hasStopped bool) {
	if childSnap == nil {
		return nil, false, false, false
	}
	descendants = childSnap.Nodes
	for _, n := range descendants {
		switch n.Status {
		case sessionproto.AgentNodeRunning:
			hasRunning = true
		case sessionproto.AgentNodeWaiting:
			hasWaiting = true
		case sessionproto.AgentNodeStopped:
			hasStopped = true
		}
	}
	return descendants, hasRunning, hasWaiting, hasStopped
}

func (r *AgentTreeReader) inspectStandaloneRoot(agyDir, parentID, rootID string) SubagentProgress {
	db := readDB(agyDir)
	row, hasRow := db.rows[rootID]
	if parentID == "" && hasRow && IsSessionID(row.ParentID) {
		parentID = row.ParentID
	}
	hasTranscript := fileExists(TranscriptPath(agyDir, rootID))
	if !hasRow && !hasTranscript && !IsSessionID(parentID) {
		return SubagentProgress{}
	}

	pEnds, msgErr, nodeSig, stopAllAt, reg, regMtimeNs := r.loadStandaloneParentSignals(agyDir, parentID, rootID)
	if !hasRow && !hasTranscript && reg == nil && !pEnds.killed[rootID] &&
		msgErr.at.IsZero() && nodeSig.replyAt.IsZero() && nodeSig.promptAt.IsZero() {
		return SubagentProgress{}
	}

	childSnap := r.ReadSummary(agyDir, rootID)
	trPath := TranscriptPath(agyDir, rootID)
	trStat := fsutil.StatFile(trPath)
	tr, _ := r.cache.ReadTranscriptSummary(agyDir, rootID)
	scan := r.cache.ReadIncrementalScan(agyDir, rootID)

	lastStepAt := nodeEffectiveLastStepAt(tr, row, hasRow, nodeSig)
	isKilled := (reg != nil && reg.State == "SUBAGENT_STATE_KILLED") || (hasRow && bool(row.Killed)) || pEnds.killed[rootID]
	descendants, hasRunningDesc, hasWaitingDesc, hasStoppedDesc := summarizeChildSnapStatuses(childSnap)
	now := r.now()
	res := evaluateSingleNode(
		rootID, lastStepAt, regMtimeNs, "",
		db.rows, row, hasRow, tr, pEnds, msgErr, nodeSig,
		isKilled, false, stopAllAt,
		hasRunningDesc, hasWaitingDesc, hasStoppedDesc, now,
	)
	if r.cache != nil && res.status == sessionproto.AgentNodeRunning {
		tr, _ = r.cache.overlayLiveConvDB(agyDir, rootID, tr, trStat, now, nil)
	}

	dn := &discoveredNode{id: rootID, parentID: parentID, depth: 1, reg: reg}
	rootNode := assembleTreeNode(agyDir, dn, row, hasRow, tr, scan, false, nodeSig, res.status, res.waitReason, isKilled, res.failure)
	all := make([]sessionproto.AgentTreeNode, 0, 1+len(descendants))
	all = append(all, rootNode)
	all = append(all, descendants...)

	return buildSubagentProgress(rootNode, all, res.stop)
}

func buildSubagentProgress(rootNode sessionproto.AgentTreeNode, subtree []sessionproto.AgentTreeNode, stop subagentStopState) SubagentProgress {
	running := false
	totalTools := 0
	activeProgress := ""

	for _, n := range subtree {
		totalTools += n.ToolUses
		nodeActive := (n.Status == sessionproto.AgentNodeRunning || n.Status == sessionproto.AgentNodeWaiting) && !n.Killed
		if nodeActive {
			running = true
		}
		if n.ID != rootNode.ID && n.Status == sessionproto.AgentNodeRunning && !n.Killed {
			activeProgress = formatAgentNodeProgress(n.Label, n.Activity, n.Summary)
		}
	}
	if activeProgress == "" && running {
		activeProgress = formatAgentNodeProgress("", rootNode.Activity, rootNode.Summary)
	}

	prog := SubagentProgress{
		Known:    true,
		Running:  running,
		Progress: activeProgress,
		ToolUses: totalTools,
		Summary:  rootNode.Summary,
	}
	if !running {
		switch rootNode.Status {
		case sessionproto.AgentNodeKilled:
			prog.Stopped = SubagentKilled
		case sessionproto.AgentNodeStopped:
			prog.Stopped = SubagentStopped
		case sessionproto.AgentNodeFailed:
			prog.Stopped = SubagentFailed
			if rootNode.Failure != nil {
				prog.Error = rootNode.Failure.Text
			}
			prog.ErrorAt = stop.errorAt
		}
		if stop.stopped != "" {
			prog.Stopped = stop.stopped
			prog.Error = cmp.Or(stop.reason, prog.Error)
			prog.ErrorAt = stop.errorAt
		}
	}
	return prog
}

func formatAgentNodeProgress(label, activity, summary string) string {
	label = strings.TrimSpace(label)
	detail := strings.TrimSpace(activity)
	if detail == "" && summary != "" {
		detail = fsutil.TruncateRunes(fsutil.FirstLine(summary), 60)
	}
	switch {
	case label != "" && detail != "" && label != detail:
		return label + " · " + detail
	case label != "":
		return label
	default:
		return detail
	}
}

func (r *AgentTreeReader) findDirectParentLabel(agyDir, parentID, id string) string {
	if !IsSessionID(parentID) {
		return ""
	}
	subFile := filepath.Join(subagentsDirPath(agyDir, parentID), id+".json")
	if st := fsutil.StatFile(subFile); st.Exists && st.Regular {
		if reg, ok := r.readSubagentRegCached(subFile, st); ok {
			if lbl := cmp.Or(strings.TrimSpace(reg.Descriptor.Role), strings.TrimSpace(reg.Descriptor.TypeName)); lbl != "" {
				return lbl
			}
		}
	}
	if scan := r.cache.ReadIncrementalScan(agyDir, parentID); scan != nil {
		for _, c := range scan.invokedCalls {
			if c.childID == id {
				if lbl := labelFromRawCallArgs(c.rawArgs); lbl != "" {
					return lbl
				}
			}
		}
	}
	return ""
}

func (r *AgentTreeReader) findLabelInRoots(agyDir, id string, roots []string) string {
	for _, root := range roots {
		if !IsSessionID(root) {
			continue
		}
		if snap := r.ReadSummary(agyDir, root); snap != nil {
			if n, ok := snap.NodeByID(id); ok && strings.TrimSpace(n.Label) != "" {
				return strings.TrimSpace(n.Label)
			}
		}
	}
	return ""
}

// FindLabel 经缓存执行树查找任意子代理的可读名称（Role / TypeName / 标题）。
func (r *AgentTreeReader) FindLabel(agyDir, id string, roots ...string) string {
	if agyDir == "" || !IsSessionID(id) {
		return ""
	}
	db := readDB(agyDir)
	parentID := cmp.Or(db.rows[id].ParentID, ReadZetaMeta(agyDir, id).Parent)
	if lbl := r.findDirectParentLabel(agyDir, parentID, id); lbl != "" {
		return lbl
	}
	if lbl := r.findLabelInRoots(agyDir, id, roots); lbl != "" {
		return lbl
	}
	if row, ok := db.rows[id]; ok && strings.TrimSpace(row.Title) != "" {
		return strings.TrimSpace(row.Title)
	}
	return strings.TrimSpace(ReadZetaMeta(agyDir, id).Title)
}

// FindAncestorTask 判断子代理 subagentID 归属 taskIDs 中的哪一个顶层后台任务。
func (r *AgentTreeReader) FindAncestorTask(agyDir, subagentID string, taskIDs []string) string {
	if agyDir == "" || !IsSessionID(subagentID) || len(taskIDs) == 0 {
		return ""
	}
	if slices.Contains(taskIDs, subagentID) {
		return subagentID
	}
	rows := readDBRows(agyDir)
	if hit := ancestorTaskInDB(subagentID, taskIDs, rows); hit != "" {
		return hit
	}
	for _, tid := range taskIDs {
		if !IsSessionID(tid) {
			continue
		}
		if snap := r.ReadSummary(agyDir, tid); snap != nil {
			if _, ok := snap.NodeByID(subagentID); ok {
				return tid
			}
		}
	}
	return ""
}

// FindChildMeta 验证 childID 是否属于父会话 parentID 的后代树，并返回可读描述与类型。
func (r *AgentTreeReader) FindChildMeta(agyDir, parentID, childID string) (description, agentType string, ok bool) {
	if agyDir == "" || !IsSessionID(parentID) || !IsSessionID(childID) || parentID == childID {
		return "", "", false
	}
	snap := r.ReadSummary(agyDir, parentID)
	if snap == nil {
		return "", "", false
	}
	n, found := snap.NodeByID(childID)
	if !found {
		return "", "", false
	}
	return strings.TrimSpace(cmp.Or(n.Role, n.Label)), strings.TrimSpace(n.TypeName), true
}

func collectUniqueSessionRoots(toolUse string, sessions []string) []string {
	roots := make([]string, 0, len(sessions)+1)
	seen := map[string]bool{}
	add := func(id string) {
		if IsSessionID(id) && !seen[id] {
			seen[id] = true
			roots = append(roots, id)
		}
	}
	if sid := sessionIDFromToolUseID(toolUse); sid != "" {
		add(sid)
	}
	for _, s := range sessions {
		add(s)
	}
	return roots
}

func (r *AgentTreeReader) collectSubagentSearchSpace(
	agyDir string,
	roots []string,
) (allParents []string, nodesByID map[string]sessionproto.AgentTreeNode, callsByParent map[string][]subagentCall) {
	nodesByID = map[string]sessionproto.AgentTreeNode{}
	allParents = make([]string, 0, len(roots))
	seen := map[string]bool{}
	add := func(id string) {
		if IsSessionID(id) && !seen[id] {
			seen[id] = true
			allParents = append(allParents, id)
		}
	}
	for _, root := range roots {
		add(root)
		snap := r.ReadSummary(agyDir, root)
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
	callsByParent = make(map[string][]subagentCall, len(allParents))
	for _, pid := range allParents {
		if scan := r.cache.ReadIncrementalScan(agyDir, pid); scan != nil && len(scan.invokedCalls) > 0 {
			callsByParent[pid] = scan.invokedCalls
		}
	}
	return allParents, nodesByID, callsByParent
}

func findInvokedRawCallArgs(allParents []string, callsByParent map[string][]subagentCall, tu, childID string) map[string]any {
	for _, pid := range allParents {
		calls := callsByParent[pid]
		for _, c := range calls {
			if c.matchesToolUse(tu) && c.rawArgs != nil {
				return c.rawArgs
			}
		}
		for _, c := range calls {
			if c.childID == childID && c.rawArgs != nil {
				return c.rawArgs
			}
		}
	}
	return nil
}

// FindSubagent 按发起它的 invoke_subagent 调用 toolUse（或已知的会话号 hint）在父会话 sessions 及其缓存执行树下找子代理记录，
// 并准确保留 failed / stopped / finished 终态。
func (r *AgentTreeReader) FindSubagent(agyDir, toolUse, hint string, sessions []string) (SubagentFound, bool) {
	if agyDir == "" {
		return SubagentFound{}, false
	}
	roots := collectUniqueSessionRoots(toolUse, sessions)
	allParents, nodesByID, callsByParent := r.collectSubagentSearchSpace(agyDir, roots)
	rows := readDBRows(agyDir)
	defaultParent := ""
	if len(sessions) > 0 {
		defaultParent = sessions[0]
	}

	if IsSessionID(hint) {
		rawArgs := findInvokedRawCallArgs(allParents, callsByParent, toolUse, hint)
		if f, ok := r.subagentFoundFromID(agyDir, hint, defaultParent, rawArgs, rows, nodesByID); ok {
			return f, true
		}
		if toolUse == hint {
			return SubagentFound{}, false
		}
	}
	if f, ok := r.findSubagentByToolUse(agyDir, allParents, callsByParent, toolUse, rows, nodesByID); ok {
		return f, true
	}
	for _, parent := range sessions {
		if calls := callsByParent[parent]; len(calls) > 0 {
			c := calls[len(calls)-1]
			if f, ok := r.subagentFoundFromID(agyDir, c.childID, parent, c.rawArgs, rows, nodesByID); ok {
				return f, true
			}
		}
	}
	return SubagentFound{}, false
}

func (r *AgentTreeReader) findSubagentByToolUse(
	agyDir string,
	allParents []string,
	callsByParent map[string][]subagentCall,
	toolUse string,
	rows map[string]dbSummaryRow,
	nodesByID map[string]sessionproto.AgentTreeNode,
) (SubagentFound, bool) {
	for _, pid := range allParents {
		for _, c := range callsByParent[pid] {
			if c.matchesToolUse(toolUse) {
				if f, ok := r.subagentFoundFromID(agyDir, c.childID, pid, c.rawArgs, rows, nodesByID); ok {
					return f, true
				}
			}
		}
	}
	return SubagentFound{}, false
}

func (r *AgentTreeReader) subagentFoundFromID(
	agyDir, id, parentHint string,
	rawCallArgs map[string]any,
	rows map[string]dbSummaryRow,
	nodesByID map[string]sessionproto.AgentTreeNode,
) (SubagentFound, bool) {
	p := TranscriptPath(agyDir, id)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return SubagentFound{}, false
	}
	meta := conv.SubagentMeta{AgentID: id}
	node, inTree := nodesByID[id]
	if inTree {
		meta.AgentType = node.TypeName
		meta.Description = cmp.Or(node.Role, node.Label)
		meta.Model = node.Model
		meta.Effort = node.Effort
	}
	if meta.AgentType == "" {
		if t := decodedArgString(rawCallArgs, "TypeName"); t != "" {
			meta.AgentType = t
		}
	}
	if meta.Description == "" {
		if role := decodedArgString(rawCallArgs, "Role"); role != "" {
			meta.Description = role
		}
	}
	if meta.Model == "" {
		if m := decodedArgString(rawCallArgs, "Model"); m != "" && m != "inherit" {
			meta.Model = m
			meta.Effort = ""
		}
	}
	if row, ok := rows[id]; ok && row.Title != "" && meta.Description == "" {
		meta.Description = row.Title
	}

	if len(ActiveHolders(agyDir, id)) == 0 {
		if inTree {
			switch node.Status {
			case sessionproto.AgentNodeFailed:
				meta.Failed = true
			case sessionproto.AgentNodeKilled, sessionproto.AgentNodeStopped:
				meta.Stopped = true
			case sessionproto.AgentNodeCompleted:
				meta.Finished = true
			}
		} else {
			prog := r.InspectProgress(agyDir, parentHint, id)
			if prog.Known && !prog.Running {
				switch prog.Stopped {
				case SubagentFailed:
					meta.Failed = true
				case SubagentKilled, SubagentStopped:
					meta.Stopped = true
				default:
					meta.Finished = true
				}
			}
		}
	}
	return SubagentFound{Path: p, Meta: meta}, true
}

// DiscoverDescendantIDs 经缓存执行树与共享缓存发现会话 sessionID 的全部后代会话号（不含 sessionID 自身），
// 覆盖 .system_generated/subagents/*.json、增量 invoke_subagent 扫描、SQLite 后代与 /swarm 成员及其递归子树。
func (r *AgentTreeReader) DiscoverDescendantIDs(agyDir, sessionID string) []string {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	seen := map[string]bool{sessionID: true}
	treeExpanded := map[string]bool{}
	var out []string
	queue := []string{sessionID}

	enqueue := func(id string) {
		if !IsSessionID(id) || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
		queue = append(queue, id)
	}

	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		if !treeExpanded[cur] {
			treeExpanded[cur] = true
			if snap := r.ReadSummary(agyDir, cur); snap != nil {
				for _, n := range snap.Nodes {
					treeExpanded[n.ID] = true
					enqueue(n.ID)
				}
			}
		}
		if roster, ok := r.cache.ReadSwarmRoster(agyDir, cur); ok {
			for _, name := range sortedRosterNames(roster) {
				if m := roster.Members[name]; m != nil {
					enqueue(m.ConversationID)
				}
			}
		}
	}
	return out
}

// DirectChildEdges 返回单个父会话 parentID 经 subagents/*.json（及可选的增量 invoke_subagent 扫描）发现的直接子会话边。
func (r *AgentTreeReader) DirectChildEdges(agyDir, parentID string, includeScan bool) []ChildSessionRef {
	if agyDir == "" || !IsSessionID(parentID) {
		return nil
	}
	var out []ChildSessionRef
	seen := map[string]bool{}
	subDir := subagentsDirPath(agyDir, parentID)
	if regNames, hasSubDir := r.cache.ReadDirJSONNames(subDir); hasSubDir {
		regs := r.loadSubagentRegs(subDir, regNames, map[string]fsutil.FileStat{})
		for _, item := range regs {
			reg := item.reg
			if !IsSessionID(reg.ConversationID) || reg.ConversationID == parentID || seen[reg.ConversationID] {
				continue
			}
			seen[reg.ConversationID] = true
			lbl := cmp.Or(strings.TrimSpace(reg.Descriptor.Role), strings.TrimSpace(reg.Descriptor.TypeName), "subagent")
			out = append(out, ChildSessionRef{
				ParentID: parentID,
				ChildID:  reg.ConversationID,
				Agent:    lbl,
				Source:   "subagents",
			})
		}
	}
	if includeScan {
		if scan := r.cache.ReadIncrementalScan(agyDir, parentID); scan != nil {
			for _, c := range scan.invokedCalls {
				if !IsSessionID(c.childID) || c.childID == parentID || seen[c.childID] {
					continue
				}
				seen[c.childID] = true
				lbl := cmp.Or(labelFromRawCallArgs(c.rawArgs), "subagent")
				out = append(out, ChildSessionRef{
					ParentID: parentID,
					ChildID:  c.childID,
					Agent:    lbl,
					Source:   "invoke_subagent",
				})
			}
		}
	}
	return out
}

var defaultAgentTreeReader = NewAgentTreeReader(nil, nil)
