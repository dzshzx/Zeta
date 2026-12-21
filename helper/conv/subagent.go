package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 子代理查看页：客户端发 conv.subagent {tool_use_id, watch} 开始或停止看一个子代理，核心在有客户端看着时
// 增量读它的记录（经 Deps.Store.Subagent），把归约出的条目和概要推给看着的客户端（conv.subagent）。
// 没人看着就不读；再有人看时从上次读到的地方接着读。输出流里子代理的事件、结局也在这里跟着。

const (
	subagentMaxLogs = 8
	subagentMaxIDs  = 128
)

// subagentPace 是读记录的节奏：在跑时隔 poll 读一次，连着 slowAfter 次没新内容就放慢到 slow；
// 不在跑了但记录还没收齐（最后几行可能还没写下），隔 settle 很快再看一眼。
type subagentPace struct {
	poll, slow, settle time.Duration
	slowAfter          int
}

var defaultSubagentPace = subagentPace{poll: 1500 * time.Millisecond, slow: 4 * time.Second,
	settle: 700 * time.Millisecond, slowAfter: 4}

func (p subagentPace) delay(running bool, idle int) time.Duration {
	switch {
	case !running:
		return p.settle
	case idle < p.slowAfter:
		return p.poll
	}
	return p.slow
}

type subagentHost struct {
	do               func(func())
	bgAdd            func(int)
	bgDone           func()
	now              func() int64
	send             Send
	cwd              func() string
	home             string
	fileVersion      func(path string) string
	sessionFile      func(session string) string
	reader           func() func(SubagentRequest) (SubagentResult, error)
	sessions         func() []string
	holderName       func(client int) (string, bool)
	holderOpts       func(client int) Options
	mainItems        func() []*transcript.Item
	subagentID       func(toolUseID string) string
	hasTask          func(id string) bool
	runState         func() (hasProc, busy bool, backgroundTasks int)
	lookupSwarm      func(convID string) (*sessionproto.SwarmSnapshot, sessionproto.SwarmMemberDetail, bool)
	lookupAgentTree  func(nodeID string) (sessionproto.AgentTreeNode, bool)
	lookupDelegated  func(nodeID string) (delegatedSubagentTarget, bool)
	onForkedCommand  func(taskID, name string, at int64)
	onForkedFinished func(taskID string, failed bool, at int64)
	onMarkSubagent   func(toolUse, taskID string)
}

// subagentObserver 是一个对话里的子代理观察器：看过的子代理、Agent 调用和子代理 id 的对应、输出流里报了结局的子代理，
// 以及 /clear 之前用过的会话号（那之前的子代理记录在那些会话的目录里）。只在对话的 goroutine 里用。
type subagentObserver struct {
	host         subagentHost
	logs         map[string]*subagentLog
	used         int
	ids          recent
	active       recent
	ended        recent
	endErr       recent
	eventSeq     uint64            // 实时结局与磁盘快照共享的单调逻辑序号，防止滞后快照抹除刚到的 task_notification
	endedSeq     map[string]uint64 // 子代理 id → 最近一次写入 ended 的逻辑序号
	endedSteps   map[string]int    // 子代理 id → 写入 ended 时观测到的步数基线
	parents      recent
	pastSessions []string
	pace         subagentPace
}

func newSubagentObserver(h subagentHost) subagentObserver {
	return subagentObserver{host: h}
}

// subagentLog 是一个子代理：归约前的内容、读记录的进度，和看着它的客户端。
// 内部优先按规范 AgentID 索引；早开但尚未解析出 AgentID 时暂以发起 callID 索引，关联后迁入规范键。
type subagentLog struct {
	key     string // s.logs 中的当前键（规范 AgentID 或尚未关联时的 callID）
	agentID string
	callID  string
	t       subagentTranscript
	used    int
	failure string
	running bool

	watchers   map[int]*subagentWatcher
	watchStart int64 // 首个客户端开始看这份日志的时间

	reading       bool // 正在读：同一个子代理不同时读两份，偏移才接得上
	rereadPending bool // 正在读期间收到新的补读请求，当前读完后立即再补读一次
	timer         *time.Timer
	idle          int
	items         []json.RawMessage
	readSeen      []json.RawMessage
	call          *agentCall

	swarmMember  bool
	swarm        swarmMemberView
	swarmSteps   int
	swarmSyncSeq uint64
	treeNode     *sessionproto.AgentTreeNode
	treeSyncSeq  uint64

	// 定稿条目按原文和目录缓存，空结果也能复用。
	lookupGen       uint64
	answerImages    map[subagentMarkdownKey]*sessionproto.MarkdownImages
	answerStatted   map[subagentMarkdownKey]bool
	convLinks       map[subagentMarkdownKey]cachedConvLinks
	convLinkStatted map[subagentMarkdownKey]bool
}

type subagentMarkdownKey struct {
	kind  transcript.Kind
	id    string
	stamp convLinkStamp
}

type cachedConvLinks struct {
	rendered string
	links    []sessionproto.ConversationLink
}

type subagentWatcher struct {
	toolUseID string
	started   bool
	items     []json.RawMessage
	status    []byte
}

type subagentStatus struct {
	Meta     *SubagentMeta `json:"meta"`
	Prompt   string        `json:"prompt"`
	ToolUses int           `json:"tool_uses"`
	Running  bool          `json:"running"`
	Loaded   bool          `json:"loaded"`
	Missing  bool          `json:"missing"`
	Failure  string        `json:"failure,omitempty"`
	Error    string        `json:"error,omitempty"`
	ErrorMsg *locales.Msg  `json:"error_msg,omitempty"`
	File     string        `json:"file"`
	Skipped  int           `json:"skipped"`
	// Outcome 是结局：completed、failed、stopped；还没结束时省掉
	Outcome string `json:"outcome,omitempty"`
	// State 是查看页显示的状态（sessionproto 的 Subagent*），见 subagentStateWithWaiting
	State string `json:"state"`
	// SwarmStatus 是 swarm 成员在协同工作板上的状态（working、waiting、killed），客户端照看板的说法显示；不是成员时省掉
	SwarmStatus string `json:"swarm_status,omitempty"`
}

// subagentMsg 是 conv.subagent 推送：条目同 conv.items（Full 时整份，否则从 At 起去掉 Remove 项、换成 Items）。
type subagentMsg struct {
	Type      string            `json:"type"`
	Conv      string            `json:"conv"`
	ToolUseID string            `json:"tool_use_id"`
	Full      bool              `json:"full,omitempty"`
	At        int               `json:"at"`
	Remove    int               `json:"remove"`
	Items     []json.RawMessage `json:"items"`
	subagentStatus
}

func (s *subagentObserver) log(key string) *subagentLog {
	if s.logs == nil {
		s.logs = map[string]*subagentLog{}
	}
	s.used++
	if l := s.logs[key]; l != nil {
		l.used = s.used
		return l
	}
	l := &subagentLog{key: key, used: s.used, watchers: map[int]*subagentWatcher{}}
	s.logs[key] = l
	for len(s.logs) > subagentMaxLogs {
		var oldest *subagentLog
		for _, x := range s.logs {
			if x != l && len(x.watchers) == 0 && !x.reading && (oldest == nil || x.used < oldest.used) {
				oldest = x
			}
		}
		if oldest == nil {
			break
		}
		delete(s.logs, oldest.key)
	}
	return l
}

// resolveLog 通过规范 AgentID、发起 callID 或任一订阅者持有的 toolUseID 查找已有 subagentLog。
func (s *subagentObserver) resolveLog(id string) *subagentLog {
	if id == "" || len(s.logs) == 0 {
		return nil
	}
	if l := s.logs[id]; l != nil {
		return l
	}
	if aid := s.ids.get(id); aid != "" {
		if l := s.logs[aid]; l != nil {
			return l
		}
	}
	for _, l := range s.logs {
		if l.agentID == id || l.callID == id {
			return l
		}
		for _, w := range l.watchers {
			if w.toolUseID == id {
				return l
			}
		}
	}
	return nil
}

// promoteToCanonical 将早开暂存于 callID 下的 subagentLog 迁入或合并到规范 AgentID 键下，
// 确保聊天步骤（callID）与看板直开（UUID）共享同一状态与实时事件流。
func (s *subagentObserver) promoteToCanonical(l *subagentLog, agentID string) *subagentLog {
	if l == nil || agentID == "" {
		return l
	}
	l.agentID = agentID
	l.t.agentID = agentID
	if l.key == agentID {
		return l
	}
	if s.logs == nil {
		s.logs = map[string]*subagentLog{}
	}
	oldKey := l.key
	if existing := s.logs[agentID]; existing != nil && existing != l {
		mergeSubagentLog(existing, l, agentID)
		delete(s.logs, oldKey)
		return existing
	}
	delete(s.logs, oldKey)
	l.key = agentID
	s.logs[agentID] = l
	return l
}

// 已发出的查询只向原日志回写。日志换源后由下次发布为缺失的条目重新发起。
func (l *subagentLog) invalidateLookups() {
	l.lookupGen++
	l.answerStatted = nil
	l.convLinkStatted = nil
}

func mergeSubagentLog(existing, l *subagentLog, agentID string) {
	l.invalidateLookups()
	if existing.callID == "" {
		existing.callID = l.callID
	}
	if existing.call == nil {
		existing.call = l.call
	}
	if !existing.swarmMember && l.swarmMember {
		existing.swarmMember = true
		existing.swarm = l.swarm
		existing.swarmSteps = l.swarmSteps
		existing.swarmSyncSeq = l.swarmSyncSeq
	}
	if existing.treeNode == nil && l.treeNode != nil {
		existing.treeNode = l.treeNode
		existing.treeSyncSeq = l.treeSyncSeq
	}
	if len(existing.watchers) == 0 && len(l.watchers) != 0 {
		existing.watchStart = l.watchStart
	}
	for client, w := range l.watchers {
		if _, exists := existing.watchers[client]; !exists {
			existing.watchers[client] = w
		}
	}
	clear(l.watchers)
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	if (!existing.t.loaded && l.t.loaded) || l.t.offset > existing.t.offset {
		prevLive := existing.t.liveEvents
		existing.t = l.t
		existing.t.agentID = agentID
		existing.failure = l.failure
		existing.invalidateLookups()
		existing.answerImages = l.answerImages
		existing.convLinks = l.convLinks
		for _, ev := range prevLive {
			existing.t.observeLive(ev)
		}
		return
	}
	for _, ev := range l.t.liveEvents {
		existing.t.observeLive(ev)
	}
	if existing.failure == "" && !existing.t.loaded && l.failure != "" {
		existing.failure = l.failure
	}
}

func (s *subagentObserver) allSessions() []string {
	var sessions []string
	if s.host.sessions != nil {
		sessions = append(sessions, s.host.sessions()...)
	}
	for _, ps := range s.pastSessions {
		if ps != "" && !slices.Contains(sessions, ps) {
			sessions = append(sessions, ps)
		}
	}
	return sessions
}

func (s *subagentObserver) agentID(l *subagentLog) string {
	if l.agentID != "" {
		return l.agentID
	}
	if l.t.meta != nil && l.t.meta.AgentID != "" {
		return l.t.meta.AgentID
	}
	if l.swarmMember && fsutil.IsSessionID(l.key) {
		return l.key
	}
	if l.callID != "" {
		if aid := s.ids.get(l.callID); aid != "" {
			return aid
		}
	}
	return s.ids.get(l.key)
}

func (s *subagentObserver) outcome(l *subagentLog) string {
	if id := s.agentID(l); id != "" {
		if o := s.ended.get(id); o != "" {
			return o
		}
		if s.active.get(id) != "" {
			return ""
		}
	}
	switch m := l.t.meta; {
	case m == nil:
		return ""
	case m.Failed:
		return sessionproto.SubagentFailed
	case m.Stopped:
		return sessionproto.SubagentStopped
	case m.Finished:
		return sessionproto.SubagentCompleted
	}
	return ""
}

func (s *subagentObserver) sessionCleared(previous string) {
	if previous != "" && !slices.Contains(s.pastSessions, previous) {
		s.pastSessions = append(s.pastSessions, previous)
	}
}

func (s *subagentObserver) currentPace() subagentPace {
	if s.pace == (subagentPace{}) {
		return defaultSubagentPace
	}
	return s.pace
}

func stopSubagentTimer(l *subagentLog) {
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
}

func (s *subagentObserver) isClientSilent(client int) bool {
	return s.host.holderOpts != nil && s.host.holderOpts(client).Silent
}

func (s *subagentObserver) hasNonSilentWatcher(l *subagentLog) bool {
	if l == nil {
		return false
	}
	for client := range l.watchers {
		if !s.isClientSilent(client) {
			return true
		}
	}
	return false
}

func (s *subagentObserver) stopTimers() {
	for _, l := range s.logs {
		stopSubagentTimer(l)
	}
}

func (s *subagentObserver) syncSilent() {
	for _, l := range s.logs {
		if !s.hasNonSilentWatcher(l) {
			stopSubagentTimer(l)
		}
	}
}

func (s *subagentObserver) wakeClient(client int) {
	if s.isClientSilent(client) {
		return
	}
	for _, l := range s.logs {
		if l.watchers[client] == nil {
			continue
		}
		s.publish(l)
		s.readNow(l)
	}
}

// watch：客户端 client 开始（watch）或停止看 Agent 调用 toolUseID 发起的子代理（或当前对话执行树 / swarm 名册内的任意后代会话号）。
// 开始时先推一份整份的，再接着读记录；再发一次开始也是从整份重来。
func (s *subagentObserver) watch(client int, toolUseID string, watch bool) error {
	if toolUseID == "" {
		return errors.New("缺 tool_use_id")
	}
	if !watch {
		if l := s.resolveLog(toolUseID); l != nil {
			s.unwatch(l, client)
		}
		return nil
	}
	desc, err := s.resolveDescendant(toolUseID)
	if err != nil {
		return err
	}
	l := s.resolveLog(cmp.Or(desc.agentID, toolUseID))
	if l == nil && desc.agentID != "" {
		l = s.resolveLog(toolUseID)
	}
	if l == nil {
		l = s.log(cmp.Or(desc.agentID, toolUseID))
	}
	if desc.agentID != "" {
		l = s.promoteToCanonical(l, desc.agentID)
	}
	if desc.callID != "" && l.callID == "" {
		l.callID = desc.callID
	}
	if desc.swarmMember {
		l.swarmMember = true
		l.swarm = desc.swarm
		l.swarmSteps = desc.swarmSteps
		if desc.swarm.status != "working" {
			l.swarmSyncSeq = s.nextSeq()
		}
	}
	if desc.treeNode != nil {
		cp := *desc.treeNode
		l.treeNode = &cp
		if treeNodeTerminalOutcome(cp.Status) != "" {
			l.treeSyncSeq = s.nextSeq()
		}
	}
	if len(l.watchers) == 0 {
		l.watchStart = s.now()
	}
	l.watchers[client] = &subagentWatcher{toolUseID: toolUseID}
	s.publish(l)
	s.readNow(l)
	return nil
}

type resolvedDescendant struct {
	agentID     string
	callID      string
	swarmMember bool
	swarm       swarmMemberView
	swarmSteps  int
	treeNode    *sessionproto.AgentTreeNode
}

// resolveDescendant 解析订阅入口 toolUseID：
// - 若为普通子代理 callID，关联已知 AgentID 并顺带补齐执行树 / swarm 视图；
// - 若为合法会话号或执行树节点 ID 且不属于普通 callID，统一核对协同工作板名册与多代理执行树归属，拒绝越权读取。
func (s *subagentObserver) resolveDescendant(toolUseID string) (resolvedDescendant, error) {
	if s.isNormalSubagent(toolUseID) {
		return s.resolveNormalDescendant(toolUseID), nil
	}
	return s.resolveTreeOrSwarmDescendant(toolUseID)
}

var directSessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)

func isDirectSessionID(s string) bool { return directSessionIDPattern.MatchString(s) }

func (s *subagentObserver) resolveNormalDescendant(toolUseID string) resolvedDescendant {
	aid := s.ids.get(toolUseID)
	if aid == "" && s.host.subagentID != nil {
		aid = s.host.subagentID(toolUseID)
	}
	if aid == "" && isDirectSessionID(toolUseID) {
		aid = toolUseID
	}
	res := resolvedDescendant{agentID: aid, callID: toolUseID}
	if aid != "" {
		s.enrichDescendant(&res, aid)
	}
	return res
}

func (s *subagentObserver) resolveTreeOrSwarmDescendant(toolUseID string) (resolvedDescendant, error) {
	if !isDirectSessionID(toolUseID) {
		if node, ok := s.lookupTreeNode(toolUseID); ok {
			return resolvedDescendant{
				agentID:  toolUseID,
				callID:   s.ids.keyOf(toolUseID),
				treeNode: &node,
			}, nil
		}
		if isDelegatedNodeID(toolUseID) {
			return resolvedDescendant{}, locales.Err("errSubagentNotInTree")
		}
		return resolvedDescendant{callID: toolUseID}, nil
	}
	var res resolvedDescendant
	if !s.enrichDescendant(&res, toolUseID) {
		return resolvedDescendant{}, locales.Err("errSubagentNotInTree")
	}
	res.agentID = toolUseID
	res.callID = s.ids.keyOf(toolUseID)
	return res, nil
}

func (s *subagentObserver) lookupTreeNode(id string) (sessionproto.AgentTreeNode, bool) {
	if s.host.lookupAgentTree == nil {
		return sessionproto.AgentTreeNode{}, false
	}
	return s.host.lookupAgentTree(id)
}

func (s *subagentObserver) enrichDescendant(res *resolvedDescendant, id string) bool {
	matched := false
	if s.host.lookupSwarm != nil {
		if snap, member, ok := s.host.lookupSwarm(id); ok {
			res.swarmMember = true
			res.swarm = swarmMemberViewOf(snap, member)
			res.swarmSteps = member.Steps
			matched = true
		}
	}
	if node, ok := s.lookupTreeNode(id); ok {
		cp := node
		res.treeNode = &cp
		matched = true
	}
	return matched
}

func (s *subagentObserver) isNormalSubagent(toolUseID string) bool {
	if s.ids.get(toolUseID) != "" {
		return true
	}
	if s.host.mainItems != nil && findAgentCallInItems(s.host.mainItems(), toolUseID) != nil {
		return true
	}
	for _, other := range s.logs {
		if len(other.t.findToolInput(toolUseID)) > 0 {
			return true
		}
	}
	return s.host.hasTask != nil && s.host.hasTask(toolUseID)
}

func (s *subagentObserver) unwatch(l *subagentLog, client int) {
	delete(l.watchers, client)
	if !s.hasNonSilentWatcher(l) {
		stopSubagentTimer(l)
	}
}

func (s *subagentObserver) unwatchClient(client int) {
	for _, l := range s.logs {
		s.unwatch(l, client)
	}
}

func (s *subagentObserver) syncSwarm(snap *sessionproto.SwarmSnapshot) {
	if snap == nil || len(s.logs) == 0 {
		return
	}
	for _, l := range s.logs {
		aid := s.agentID(l)
		if aid == "" {
			continue
		}
		m, ok := snap.MemberByConversationID(aid)
		if !ok {
			continue
		}
		l.swarmMember = true
		prevStatus := l.swarm.status
		next := swarmMemberViewOf(snap, m)
		changed := !next.equal(l.swarm) || l.swarmSteps != m.Steps
		if ended := s.ended.get(aid); ended != "" {
			switch m.Status {
			case "working":
				if m.Steps > s.endedSteps[aid] || (prevStatus != "" && prevStatus != "working") {
					s.clearEnded(aid)
					l.swarmSyncSeq = s.nextSeq()
					changed = true
				}
			case "waiting":
				s.clearEnded(aid)
				l.swarmSyncSeq = s.nextSeq()
				changed = true
			case "killed":
				l.swarmSyncSeq = s.nextSeq()
				if ended != sessionproto.SubagentStopped {
					s.clearEnded(aid)
					changed = true
				}
			}
		} else {
			l.swarmSyncSeq = s.nextSeq()
		}
		l.swarm = next
		l.swarmSteps = m.Steps
		if changed && len(l.watchers) > 0 {
			s.publish(l)
			s.follow(l)
		}
	}
}

func (s *subagentObserver) syncAgentTree(snap *sessionproto.AgentTreeSnapshot) {
	if snap == nil || len(s.logs) == 0 {
		return
	}
	for _, l := range s.logs {
		aid := s.agentID(l)
		if aid == "" {
			continue
		}
		if n, ok := snap.NodeByID(aid); ok {
			s.syncAgentTreeLog(l, aid, n)
		}
	}
}

func (s *subagentObserver) syncAgentTreeLog(l *subagentLog, aid string, n sessionproto.AgentTreeNode) {
	var prevSteps, prevRound int
	var prevStatus string
	if l.treeNode != nil {
		prevSteps = l.treeNode.Steps
		prevRound = l.treeNode.Round
		prevStatus = l.treeNode.Status
	}
	changed := treeNodeChanged(l.treeNode, n)
	if s.reconcileTreeEnded(l, aid, prevStatus, prevRound, n) {
		changed = true
	}
	cp := n
	l.treeNode = &cp
	if !changed || len(l.watchers) == 0 {
		return
	}
	s.publish(l)
	if l.running {
		s.follow(l)
	} else if n.Steps > prevSteps || n.Round > prevRound || prevStatus != n.Status {
		// 节点已处于非运行态但执行树报告了新步骤、新轮次或状态迁移（如追问轮次在树刷新前已完成或从旧终态自愈），主动补读一次增量条目与 meta
		s.readNow(l)
	}
}

func treeNodeChanged(prev *sessionproto.AgentTreeNode, next sessionproto.AgentTreeNode) bool {
	return prev == nil ||
		prev.Status != next.Status ||
		prev.Killed != next.Killed ||
		prev.Model != next.Model ||
		prev.Effort != next.Effort ||
		prev.Label != next.Label ||
		prev.TypeName != next.TypeName ||
		prev.SessionID != next.SessionID ||
		prev.Round != next.Round ||
		prev.Steps != next.Steps ||
		!prev.Failure.Equal(next.Failure)
}

func (s *subagentObserver) reconcileTreeEnded(l *subagentLog, aid, prevStatus string, prevRound int, n sessionproto.AgentTreeNode) bool {
	ended := s.ended.get(aid)
	if ended == "" {
		l.treeSyncSeq = s.nextSeq()
		return false
	}
	if term := treeNodeTerminalOutcome(n.Status); term != "" {
		if term == ended {
			l.treeSyncSeq = s.nextSeq()
			return false
		}
		if n.Steps > s.endedSteps[aid] || n.Round > prevRound || prevStatus != n.Status {
			l.treeSyncSeq = s.nextSeq()
			s.clearEnded(aid)
			return true
		}
		return false
	}
	if n.Steps > s.endedSteps[aid] || n.Round > prevRound || (prevStatus != "" && treeNodeTerminalOutcome(prevStatus) != "") {
		// 执行树在实时终态之后推进了新步骤、新轮次或从终态恢复，清除过时的 ended 以便自愈
		s.clearEnded(aid)
		l.treeSyncSeq = s.nextSeq()
		return true
	}
	return false
}

func (s *subagentObserver) nextSeq() uint64 {
	s.eventSeq++
	return s.eventSeq
}

func (s *subagentObserver) recordEnded(id, status, summary string) {
	if id == "" {
		return
	}
	s.ended.put(id, status)
	if status == sessionproto.SubagentFailed {
		if trimmed := strings.TrimSpace(summary); trimmed != "" {
			s.endErr.put(id, trimmed)
		} else {
			s.endErr.drop(id)
		}
	} else {
		s.endErr.drop(id)
	}
	if s.endedSeq == nil {
		s.endedSeq = map[string]uint64{}
	}
	if s.endedSteps == nil {
		s.endedSteps = map[string]int{}
	}
	s.endedSeq[id] = s.nextSeq()
	steps := 0
	for _, l := range s.logs {
		if s.agentID(l) != id {
			continue
		}
		if l.treeNode != nil && l.treeNode.Steps > steps {
			steps = l.treeNode.Steps
		}
		if l.swarmSteps > steps {
			steps = l.swarmSteps
		}
	}
	s.endedSteps[id] = steps
	if len(s.endedSeq) > subagentMaxIDs {
		for k := range s.endedSeq {
			if s.ended.get(k) == "" {
				delete(s.endedSeq, k)
				delete(s.endedSteps, k)
			}
		}
	}
}

func (s *subagentObserver) clearEnded(id string) {
	if id == "" {
		return
	}
	s.ended.drop(id)
	s.endErr.drop(id)
	delete(s.endedSeq, id)
	delete(s.endedSteps, id)
}

func treeNodeTerminalOutcome(status string) string {
	switch status {
	case sessionproto.AgentNodeCompleted:
		return sessionproto.SubagentCompleted
	case sessionproto.AgentNodeFailed:
		return sessionproto.SubagentFailed
	case sessionproto.AgentNodeStopped, sessionproto.AgentNodeKilled:
		return sessionproto.SubagentStopped
	default:
		return ""
	}
}

func (s *subagentObserver) follow(l *subagentLog) {
	if !s.hasNonSilentWatcher(l) {
		stopSubagentTimer(l)
		return
	}
	if l.reading || l.timer != nil || subagentSettled(l) {
		return
	}
	s.read(l)
}

func (s *subagentObserver) readNow(l *subagentLog) {
	if !s.hasNonSilentWatcher(l) {
		stopSubagentTimer(l)
		return
	}
	if l.reading {
		l.rereadPending = true
		return
	}
	if l.timer != nil {
		if !l.timer.Stop() {
			return
		}
		l.timer = nil
	}
	s.read(l)
}

func subagentSettled(l *subagentLog) bool {
	return !l.running && (!l.t.loaded || l.t.settled() || l.failure != "")
}

func isDelegatedLog(l *subagentLog) bool {
	if l == nil {
		return false
	}
	return (l.treeNode != nil && l.treeNode.Delegated) || isDelegatedNodeID(cmp.Or(l.callID, l.key))
}

func (s *subagentObserver) read(l *subagentLog) {
	if !s.hasNonSilentWatcher(l) {
		stopSubagentTimer(l)
		return
	}
	lookupKey := cmp.Or(l.callID, l.key)
	var cwd string
	if s.host.cwd != nil {
		cwd = s.host.cwd()
	}
	if isDelegatedLog(l) {
		s.readDelegated(l, lookupKey, cwd)
		return
	}
	sessions := s.allSessions()
	var readFn func(SubagentRequest) (SubagentResult, error)
	if s.host.reader != nil {
		readFn = s.host.reader()
	}
	if len(sessions) == 0 || readFn == nil {
		l.t.more = false // 这次读不了，没读完的等下次
		s.publish(l)
		s.schedule(l)
		return
	}
	// 输出流里没见过（载入历史后再看）时用那一步结果里带的
	var fallbackID string
	if s.host.subagentID != nil {
		fallbackID = s.host.subagentID(lookupKey)
	}
	req := SubagentRequest{
		Offset:   l.t.offset,
		Line:     l.t.line,
		ToolUse:  lookupKey,
		AgentID:  cmp.Or(s.agentID(l), fallbackID),
		Sessions: sessions,
		Cwd:      cwd,
	}
	l.reading = true
	go func() {
		res, err := readFn(req)
		s.host.do(func() {
			s.handleReadDone(l, req.Offset, res, err)
		})
	}()
}

func (s *subagentObserver) readDelegated(l *subagentLog, nodeID, fallbackCwd string) {
	var (
		target delegatedSubagentTarget
		ok     bool
	)
	if s.host.lookupDelegated != nil {
		target, ok = s.host.lookupDelegated(nodeID)
	}
	if !ok {
		l.t.more = false
		l.failure = locales.Err("errSubagentNotInTree").Error()
		s.publish(l)
		s.schedule(l)
		return
	}
	var readFn func(SubagentRequest) (SubagentResult, error)
	if s.host.reader != nil {
		readFn = s.host.reader()
	}
	if target.session == "" || readFn == nil {
		_, running := s.outcomeAndRunning(l)
		if !running && target.session == "" {
			applySubagentReadResult(l, l.t.offset, SubagentResult{
				Meta:   target.meta,
				IdleMs: subagentSettleMs,
			})
		} else {
			l.t.more = false
		}
		s.publish(l)
		s.schedule(l)
		return
	}
	sessions := s.allSessions()
	req := SubagentRequest{
		Offset:           l.t.offset,
		Line:             l.t.line,
		ToolUse:          nodeID,
		AgentID:          nodeID,
		DelegatedHarness: target.harness,
		DelegatedSession: target.session,
		Sessions:         sessions,
		Cwd:              cmp.Or(target.cwd, fallbackCwd),
	}
	l.reading = true
	go func() {
		res, err := readFn(req)
		s.host.do(func() {
			s.handleReadDone(l, req.Offset, res, err)
		})
	}()
}

func (s *subagentObserver) handleReadDone(l *subagentLog, reqOffset int64, res SubagentResult, err error) {
	l.reading = false
	reread := l.rereadPending
	l.rereadPending = false
	if s.logs[l.key] != l || !s.hasNonSilentWatcher(l) {
		stopSubagentTimer(l)
		return
	}
	if err != nil {
		l.t.more = false
		l.failure = err.Error()
	} else {
		if res.Meta.AgentID != "" {
			l = s.promoteToCanonical(l, res.Meta.AgentID)
			if s.logs[l.key] != l || !s.hasNonSilentWatcher(l) {
				stopSubagentTimer(l)
				return
			}
		}
		applySubagentReadResult(l, reqOffset, res)
	}
	s.publish(l)
	if reread || l.rereadPending {
		l.rereadPending = false
		s.read(l)
		return
	}
	s.schedule(l)
}

func applySubagentReadResult(l *subagentLog, reqOffset int64, res SubagentResult) {
	if !res.Missing && !res.Reset && l.t.loaded && !l.t.missing && l.t.file != "" && res.File == l.t.file && reqOffset != l.t.offset {
		if res.Offset <= l.t.offset || reqOffset != 0 {
			return
		}
		res.Reset = true
	}
	l.failure = ""
	if res.Reset || (l.t.file != "" && res.File != l.t.file) {
		l.invalidateLookups()
		l.answerImages = nil
		l.convLinks = nil
	}
	l.t.applyRead(res)
}

func (s *subagentObserver) schedule(l *subagentLog) {
	if l.reading || s.logs[l.key] != l {
		return
	}
	_, _, _, changed := rawDelta(l.readSeen, l.items)
	l.readSeen = l.items
	if changed {
		l.idle = 0
	} else {
		l.idle++
	}
	if !s.hasNonSilentWatcher(l) {
		stopSubagentTimer(l)
		return
	}
	if l.t.more {
		s.read(l)
		return
	}
	if subagentSettled(l) {
		return
	}
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	var t *time.Timer
	t = time.AfterFunc(s.currentPace().delay(l.running, l.idle), func() {
		s.host.do(func() {
			if l.timer != t {
				return
			}
			l.timer = nil
			if s.logs[l.key] != l || l.reading {
				return
			}
			s.read(l)
		})
	})
	l.timer = t
}

// outcomeAndRunning 是子代理 l 的结局和在不在跑（只读，不修改缓存状态）。
// 当执行树或 swarm 快照晚于实时终态（或无实时终态）时，优先信任快照的权威状态；
// 当实时 task_notification 刚到达而磁盘轮询快照尚未追上时，保留刚收到的实时终态与失败摘要。
func (s *subagentObserver) outcomeAndRunning(l *subagentLog) (string, bool) {
	var hasProc, busy bool
	var bgTasks int
	if s.host.runState != nil {
		hasProc, busy, bgTasks = s.host.runState()
	}
	aid := s.agentID(l)
	var ended string
	var endedSeq uint64
	if aid != "" {
		ended = s.ended.get(aid)
		endedSeq = s.endedSeq[aid]
	}
	if l.swarmMember {
		if ended != "" && endedSeq > l.swarmSyncSeq {
			return ended, false
		}
		switch l.swarm.status {
		case "working":
			return "", hasProc
		case "waiting":
			return "", false
		case "killed":
			return sessionproto.SubagentStopped, false
		}
		if l.treeNode == nil {
			return s.outcome(l), false
		}
	}
	if l.treeNode != nil {
		if aid != "" && s.active.get(aid) != "" {
			return "", hasProc
		}
		if ended != "" && endedSeq > l.treeSyncSeq {
			return ended, false
		}
		switch l.treeNode.Status {
		case sessionproto.AgentNodeRunning:
			return "", hasProc || l.treeNode.Delegated
		case sessionproto.AgentNodeWaiting:
			return "", false
		case sessionproto.AgentNodeCompleted:
			return sessionproto.SubagentCompleted, false
		case sessionproto.AgentNodeFailed:
			return sessionproto.SubagentFailed, false
		case sessionproto.AgentNodeStopped, sessionproto.AgentNodeKilled:
			return sessionproto.SubagentStopped, false
		}
		outcome := s.outcome(l)
		if outcome == "" && s.host.mainItems != nil && l.callID != "" {
			outcome = skillOutcome(s.host.mainItems(), l.callID)
		}
		return outcome, false
	}
	outcome := s.outcome(l)
	if outcome == "" && s.host.mainItems != nil && l.callID != "" {
		outcome = skillOutcome(s.host.mainItems(), l.callID)
	}
	return outcome, outcome == "" && hasProc && (busy || bgTasks > 0)
}

func (s *subagentObserver) publish(l *subagentLog) {
	outcome, running := s.outcomeAndRunning(l)
	l.running = running
	if !s.hasNonSilentWatcher(l) {
		return
	}
	items := l.t.items(l.running)
	s.applyMarkdown(l, items)
	l.items = make([]json.RawMessage, len(items))
	for i, it := range items {
		l.items[i] = raw(it)
	}
	nodeWaiting := l.treeNode != nil && l.treeNode.Status == sessionproto.AgentNodeWaiting
	missing := l.t.missing && l.t.meta == nil &&
		!(isDelegatedLog(l) && (outcome == sessionproto.SubagentFailed || outcome == sessionproto.SubagentStopped))
	status := subagentStatus{
		Prompt: l.t.prompt, ToolUses: l.t.toolUses(), Running: l.running, Loaded: l.t.loaded,
		Missing: missing, Failure: l.failure, File: l.t.file, Skipped: l.t.skipped, Outcome: outcome,
		SwarmStatus: l.swarm.status,
	}
	status.State = subagentStateWithWaiting(status, nodeWaiting)
	status.Error, status.ErrorMsg = s.subagentStatusError(l, status.State)
	s.fillStatus(l, &status)
	encoded := raw(status)
	var leanItems []json.RawMessage
	for client, w := range l.watchers {
		if s.isClientSilent(client) {
			continue
		}
		name, ok := s.host.holderName(client)
		if !ok {
			continue
		}
		watchItems := l.items
		if s.host.holderOpts != nil && s.host.holderOpts(client).LeanSteps {
			if leanItems == nil {
				leanItems = buildLeanSubagentItems(items, l.items)
			}
			watchItems = leanItems
		}
		if msg := w.next(watchItems, encoded); msg != nil {
			msg.Type, msg.Conv, msg.ToolUseID, msg.subagentStatus = "conv.subagent", name, cmp.Or(w.toolUseID, l.key), status
			s.host.send(client, msg)
		}
	}
}

func (s *subagentObserver) subagentStatusError(l *subagentLog, state string) (string, *locales.Msg) {
	if state == sessionproto.SubagentFailed {
		if l.treeNode != nil && l.treeNode.Failure != nil && l.treeNode.Failure.Text != "" {
			return l.treeNode.Failure.Text, l.treeNode.Failure.Msg
		}
		var endErr string
		if aid := s.agentID(l); aid != "" {
			endErr = s.endErr.get(aid)
		}
		return cmp.Or(l.swarm.failure, endErr), nil
	}
	if l.swarmMember && l.swarm.failure != "" {
		return l.swarm.failure, nil
	}
	return "", nil
}

func buildLeanSubagentItems(items []*transcript.Item, rawItems []json.RawMessage) []json.RawMessage {
	lean := itemsFor(Options{LeanSteps: true}, items)
	out := make([]json.RawMessage, len(lean))
	for i, it := range lean {
		if it == items[i] {
			out[i] = rawItems[i]
		} else {
			out[i] = raw(it)
		}
	}
	return out
}

func (w *subagentWatcher) next(items []json.RawMessage, status []byte) *subagentMsg {
	if !w.started {
		w.started, w.items, w.status = true, items, status
		return &subagentMsg{Full: true, Items: nonNilSlice(items)}
	}
	at, remove, replaced, changed := rawDelta(w.items, items)
	if !changed && bytes.Equal(status, w.status) {
		return nil
	}
	w.items, w.status = items, status
	return &subagentMsg{At: at, Remove: remove, Items: nonNilSlice(replaced)}
}

// rawDelta 是从 old 到 now 的一次替换（同 publishedItems.delta，按编好的 JSON 比）：从 at 起去掉 remove 项、
// 换成 replaced。没变时 changed 为 false。
func rawDelta(old, now []json.RawMessage) (at, remove int, replaced []json.RawMessage, changed bool) {
	for at < len(now) && at < len(old) && bytes.Equal(now[at], old[at]) {
		at++
	}
	tail := 0
	for tail < len(now)-at && tail < len(old)-at && bytes.Equal(now[len(now)-1-tail], old[len(old)-1-tail]) {
		tail++
	}
	if at == len(now) && at == len(old) {
		return 0, 0, nil, false
	}
	return at, len(old) - at - tail, now[at : len(now)-tail], true
}

type recent struct {
	keys   []string
	values map[string]string
}

func (r *recent) get(key string) string { return r.values[key] }

func (r *recent) keyOf(value string) string {
	for _, k := range slices.Backward(r.keys) {
		if r.values[k] == value {
			return k
		}
	}
	return ""
}

func (r *recent) drop(key string) bool {
	if _, ok := r.values[key]; !ok {
		return false
	}
	delete(r.values, key)
	r.keys = slices.DeleteFunc(r.keys, func(k string) bool { return k == key })
	return true
}

func (r *recent) put(key, value string) {
	if r.values == nil {
		r.values = map[string]string{}
	}
	if _, ok := r.values[key]; ok {
		r.keys = slices.DeleteFunc(r.keys, func(k string) bool { return k == key })
	}
	r.keys = append(r.keys, key)
	r.values[key] = value
	for len(r.keys) > subagentMaxIDs {
		delete(r.values, r.keys[0])
		r.keys = r.keys[1:]
	}
}

// subagentStateWithWaiting 计算查看页显示的状态（sessionproto 的 Subagent*），客户端只把它换成文案：在跑优先；还没读到记录时是正在读取，
// 读失败了是 read_failed；记录文件没有时是 missing；再看结局；swarm 成员或执行树节点（nodeWaiting）在等着被唤醒的是 waiting；
// 其余不在跑又不知道结局的，是进程没等它做完就没了。
func subagentStateWithWaiting(s subagentStatus, nodeWaiting bool) string {
	switch {
	case s.Running:
		return sessionproto.SubagentRunning
	case !s.Loaded && s.Failure != "":
		return sessionproto.SubagentReadFailed
	case !s.Loaded:
		return sessionproto.SubagentLoading
	case s.Missing:
		return sessionproto.SubagentMissing
	}
	switch s.Outcome {
	case sessionproto.SubagentCompleted, sessionproto.SubagentFailed, sessionproto.SubagentStopped:
		return s.Outcome
	}
	if s.SwarmStatus == "waiting" || nodeWaiting {
		return sessionproto.SubagentWaiting
	}
	return sessionproto.SubagentUnfinished
}

// applyMarkdown 为已定稿的子代理条目拆解图片，再改写展示正文中的文件和会话链接。
// 读盘阶段已采集过文件版本的直接复用，实时流定稿但尚未采集版本的则在后台 goroutine 异步 Stat 并回写后重推。
func (s *subagentObserver) applyMarkdown(l *subagentLog, list []*transcript.Item) {
	var cwd string
	if s.host.cwd != nil {
		cwd = s.host.cwd()
	}
	if isDelegatedLog(l) && s.host.lookupDelegated != nil {
		if target, ok := s.host.lookupDelegated(cmp.Or(l.callID, l.key)); ok && target.cwd != "" {
			cwd = target.cwd
		}
	}
	for _, it := range list {
		s.applySubagentAnswerItem(l, it, cwd)
		s.applySubagentConvLinkItem(l, it, cwd)
	}
}

func (s *subagentObserver) applySubagentAnswerItem(l *subagentLog, it *transcript.Item, cwd string) {
	if it.Kind != transcript.KindAnswer || it.Streaming {
		return
	}
	if !strings.Contains(it.Text, "![") {
		return
	}
	key := subagentMarkdownKey{it.Kind, it.ID, convLinkStamp{text: it.Text, cwd: cwd, home: s.host.home}}
	if cached, ok := l.answerImages[key]; ok {
		it.AnswerImages = cached
		return
	}
	if l.answerStatted[key] {
		return
	}
	parsed := sessionproto.SplitMarkdownImages(it.Text, cwd, s.host.home)
	paths := parsed.FilePaths()
	if len(paths) == 0 || s.host.fileVersion == nil {
		cacheSubagentAnswerImages(l, key, parsed)
		it.AnswerImages = parsed
		return
	}
	if l.t.fileVersionsKnown && len(l.t.liveEvents) == 0 {
		parsed.ApplyVersions(l.t.fileVersions)
		cacheSubagentAnswerImages(l, key, parsed)
		it.AnswerImages = parsed
		return
	}
	s.statSubagentImagesAsync(l, key, parsed, paths)
}

func cacheSubagentAnswerImages(l *subagentLog, key subagentMarkdownKey, parsed *sessionproto.MarkdownImages) {
	if l.answerImages == nil {
		l.answerImages = map[subagentMarkdownKey]*sessionproto.MarkdownImages{}
	}
	l.answerImages[key] = parsed
}

func (s *subagentObserver) statSubagentImagesAsync(l *subagentLog, key subagentMarkdownKey, parsed *sessionproto.MarkdownImages, paths []string) {
	if l.answerStatted == nil {
		l.answerStatted = map[subagentMarkdownKey]bool{}
	}
	l.answerStatted[key] = true
	gen := l.lookupGen
	statFn := s.host.fileVersion
	if s.host.bgAdd != nil {
		s.host.bgAdd(1)
	}
	go func() {
		if s.host.bgDone != nil {
			defer s.host.bgDone()
		}
		parsed.ApplyVersions(statFileVersions(paths, statFn))
		s.host.do(func() {
			if gen != l.lookupGen {
				return
			}
			delete(l.answerStatted, key)
			cacheSubagentAnswerImages(l, key, parsed)
			if len(l.watchers) > 0 {
				s.publish(l)
			}
		})
	}()
}

func (s *subagentObserver) applySubagentConvLinkItem(l *subagentLog, it *transcript.Item, cwd string) {
	base, ok := convLinkBaseText(it)
	if !ok {
		return
	}
	key := subagentMarkdownKey{it.Kind, it.ID, convLinkStamp{text: base, cwd: cwd, home: s.host.home}}
	if cached, hit := l.convLinks[key]; hit {
		it.RenderedText = cached.rendered
		it.ConversationLinks = cached.links
		return
	}
	if l.convLinkStatted[key] {
		return
	}
	parsed := sessionproto.ParseMarkdownLinks(base)
	ids := parsed.ConversationIDs()
	if len(ids) == 0 || s.host.sessionFile == nil || (l.t.sessionExistsKnown && len(l.t.liveEvents) == 0) {
		rendered, links := key.stamp.rewrite(parsed, l.t.sessionExists)
		cacheSubagentConvLinks(l, key, cachedConvLinks{rendered: rendered, links: links})
		it.RenderedText, it.ConversationLinks = rendered, links
		return
	}
	s.statSubagentLinksAsync(l, key, parsed, ids)
}

func cacheSubagentConvLinks(l *subagentLog, key subagentMarkdownKey, res cachedConvLinks) {
	if l.convLinks == nil {
		l.convLinks = map[subagentMarkdownKey]cachedConvLinks{}
	}
	l.convLinks[key] = res
}

func (s *subagentObserver) statSubagentLinksAsync(l *subagentLog, key subagentMarkdownKey, parsed sessionproto.MarkdownLinks, ids []string) {
	if l.convLinkStatted == nil {
		l.convLinkStatted = map[subagentMarkdownKey]bool{}
	}
	l.convLinkStatted[key] = true
	gen := l.lookupGen
	sessionFileFn := s.host.sessionFile
	if s.host.bgAdd != nil {
		s.host.bgAdd(1)
	}
	go func() {
		if s.host.bgDone != nil {
			defer s.host.bgDone()
		}
		exists := statSessionExists(ids, sessionFileFn)
		rendered, links := key.stamp.rewrite(parsed, exists)
		s.host.do(func() {
			if gen != l.lookupGen {
				return
			}
			delete(l.convLinkStatted, key)
			cacheSubagentConvLinks(l, key, cachedConvLinks{rendered: rendered, links: links})
			if len(l.watchers) > 0 {
				s.publish(l)
			}
		})
	}()
}
