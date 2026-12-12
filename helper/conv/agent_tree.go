package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	defaultAgentTreePoll      = 3 * time.Second
	defaultAgentTreeWatchPoll = time.Second
	defaultAgentTreeIdlePoll  = 10 * time.Second
	agentTreeMaxMessages      = 200
)

type agentTreeWatcher struct {
	started  bool
	pushJSON []byte
}

// agentTreeHost 是 agentTreeObserver 与主对话之间的窄回调接缝。
type agentTreeHost struct {
	do          func(func())
	bgAdd       func(int)
	bgDone      func()
	poll        PollConfig
	session     func() string
	allSessions func() []string
	reader      func() func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot
	context     func() (hasProc, busy, loadingHistory, blocked, allAway bool, holderCount int)
	allSilent   func() bool
	isSilent    func(client int) bool
	holderName  func(client int) (string, bool)
	send        Send
	onChanged   func()
	onLiveUsage func(stateChanged bool)
	onSnapshot  func(*sessionproto.AgentTreeSnapshot)
}

// agentTreeObserver 管一个对话的多代理执行树慢变摘要、看板订阅与自适应落盘轮询，只在对话的 goroutine 里读写。
type agentTreeObserver struct {
	diskPoller
	host         agentTreeHost
	state        *sessionproto.AgentTreeState
	stateJSON    json.RawMessage
	snap         *sessionproto.AgentTreeSnapshot
	hasApplied   bool
	lastPush     sessionproto.AgentTreePush
	lastPushJSON []byte
	loadedOnce   bool
	pendingRead  bool
	watchers     map[int]*agentTreeWatcher
}

func newAgentTreeObserver(h agentTreeHost) agentTreeObserver {
	return agentTreeObserver{
		host:      h,
		stateJSON: json.RawMessage("null"),
		watchers:  map[int]*agentTreeWatcher{},
	}
}

func (a *agentTreeObserver) isAllSilent() bool {
	return a.host.allSilent != nil && a.host.allSilent()
}

func (a *agentTreeObserver) isClientSilent(client int) bool {
	return a.host.isSilent != nil && a.host.isSilent(client)
}

func (a *agentTreeObserver) hasNonSilentWatcher() bool {
	for client := range a.watchers {
		if !a.isClientSilent(client) {
			return true
		}
	}
	return false
}

// stateRaw 返回预序列化的 conv.state.agent_tree 字节切片，避免流式 flush 高频重复编码。
func (a *agentTreeObserver) stateRaw() json.RawMessage {
	if len(a.stateJSON) == 0 {
		return json.RawMessage("null")
	}
	return a.stateJSON
}

// activeAgentIDs 返回当前存活进程下执行树中处于 running 状态的节点 ID 列表（供去重活跃计数）。
func (a *agentTreeObserver) activeAgentIDs() []string {
	if a.snap == nil || a.host.context == nil {
		return nil
	}
	hasProc, _, _, _, _, _ := a.host.context()
	if !hasProc {
		return nil
	}
	return a.snap.ActiveNodeIDs()
}

// ensureLoaded 在 conv.Hold 或需要首读时异步加载执行树摘要，不阻塞 Hold 且与 loadHistory 去重。
func (a *agentTreeObserver) ensureLoaded() {
	if a.host.session == nil || a.host.reader == nil || a.host.context == nil {
		return
	}
	if a.host.session() == "" || a.host.reader() == nil {
		return
	}
	_, _, loadingHistory, _, _, _ := a.host.context()
	if loadingHistory {
		return
	}
	if !a.loadedOnce && !a.reading {
		a.readAsync(a.hasNonSilentWatcher())
		return
	}
	a.syncPoll()
}

// wakeFromAway 在客户端切回前台时立即恢复执行树状态刷新与轮询。
func (a *agentTreeObserver) wakeFromAway() {
	if a.host.session == nil || a.host.reader == nil || a.host.context == nil {
		return
	}
	if a.host.session() == "" || a.host.reader() == nil {
		return
	}
	hasProc, _, loadingHistory, blocked, allAway, _ := a.host.context()
	if a.isAllSilent() || loadingHistory || (allAway && !a.hasNonSilentWatcher()) {
		return
	}
	if hasProc || blocked || !a.loadedOnce || a.hasNonSilentWatcher() {
		a.refreshAsync()
		return
	}
	a.syncPoll()
}

func (a *agentTreeObserver) republishWatcher(client int) {
	if a.isClientSilent(client) || a.watchers[client] == nil || !a.hasApplied {
		return
	}
	a.publishWatch(a.snap)
}

func (a *agentTreeObserver) wakeClient(client int) {
	if a.isClientSilent(client) || a.watchers[client] == nil {
		return
	}
	a.republishWatcher(client)
	a.syncPoll()
	a.wakeFromAway()
}

// refreshAsync 异步刷新一次执行树（进程事件、历史加载完成、回合结束等时机调用）；
// 若已有在途读，登记 pending 在其结束后补读一次，不丢失终态变化。
func (a *agentTreeObserver) refreshAsync() {
	if a.host.session == nil || a.host.reader == nil {
		return
	}
	if a.host.session() == "" || a.host.reader() == nil {
		a.applySnapshot(nil)
		a.stopPoll()
		return
	}
	if a.reading {
		a.pendingRead = true
		return
	}
	a.readAsync(a.hasNonSilentWatcher())
}

// sessionChanged 在会话号变化时重置首读标记并重新异步加载。
func (a *agentTreeObserver) sessionChanged() {
	a.readGen++
	a.loadedOnce = false
	a.pendingRead = false
	a.snap = nil
	a.hasApplied = false
	a.lastPush = sessionproto.AgentTreePush{}
	a.lastPushJSON = nil
	if a.state != nil {
		a.state = nil
		a.stateJSON = json.RawMessage("null")
	}
	a.refreshAsync()
}

// processEnded 在托管进程退出后刷新一次终态，避免旧运行态滞留。
func (a *agentTreeObserver) processEnded() {
	a.loadedOnce = false
	a.refreshAsync()
}

// watch：客户端 client 开始（watch 为真）或停止订阅当前对话的执行树看板（conv.agent_tree）。
func (a *agentTreeObserver) watch(client int, watch bool) error {
	if !watch {
		a.unwatch(client)
		a.syncPoll()
		return nil
	}
	if a.watchers == nil {
		a.watchers = map[int]*agentTreeWatcher{}
	}
	a.watchers[client] = &agentTreeWatcher{}
	if a.isClientSilent(client) {
		a.syncPoll()
		return nil
	}
	a.readGen++
	if a.reading {
		a.pendingRead = true
		return nil
	}
	a.readAsync(true)
	return nil
}

func (a *agentTreeObserver) unwatch(client int) {
	delete(a.watchers, client)
}

func (a *agentTreeObserver) pollInterval() (time.Duration, bool) {
	if a.host.session == nil || a.host.reader == nil || a.host.context == nil {
		return 0, false
	}
	if a.host.session() == "" || a.host.reader() == nil {
		return 0, false
	}
	if a.isAllSilent() {
		return 0, false
	}
	if a.hasNonSilentWatcher() {
		return firstPositive(a.host.poll.AgentTreeWatch, a.host.poll.AgentTree, defaultAgentTreeWatchPoll), true
	}
	hasProc, busy, loadingHistory, blocked, allAway, holders := a.host.context()
	if allAway || loadingHistory {
		return 0, false
	}
	if !hasProc {
		if blocked && holders > 0 {
			return firstPositive(a.host.poll.AgentTreeIdle, defaultAgentTreeIdlePoll), true
		}
		if !a.loadedOnce {
			return firstPositive(a.host.poll.AgentTree, defaultAgentTreePoll), true
		}
		return 0, false
	}
	if holders > 0 && !busy && len(a.activeAgentIDs()) == 0 {
		return firstPositive(a.host.poll.AgentTreeIdle, defaultAgentTreeIdlePoll), true
	}
	return firstPositive(a.host.poll.AgentTree, defaultAgentTreePoll), true
}

func (a *agentTreeObserver) syncPoll() {
	a.diskPoller.syncPoll(a.host.do, a.pollInterval, func() {
		a.readAsync(a.hasNonSilentWatcher())
	})
}

func (a *agentTreeObserver) readAsync(includeMessages bool) {
	if _, ok := a.pollInterval(); !ok {
		a.stopPoll()
		return
	}
	if a.host.session == nil || a.host.reader == nil {
		return
	}
	session, read := a.host.session(), a.host.reader()
	if session == "" || read == nil {
		a.stopPoll()
		return
	}
	a.stopPoll()
	var snap *sessionproto.AgentTreeSnapshot
	a.diskPoller.startAsync(
		a.host.do,
		a.host.bgAdd,
		a.host.bgDone,
		func() {
			snap = read(session, includeMessages)
		},
		func(gen uint64) {
			if gen == a.readGen && session == a.host.session() {
				a.loadedOnce = true
				if a.applySnapshot(snap) && a.host.onChanged != nil {
					a.host.onChanged()
				}
			}
			if a.pendingRead {
				a.pendingRead = false
				a.readAsync(a.hasNonSilentWatcher())
				return
			}
			a.syncPoll()
		},
	)
}

func (a *agentTreeObserver) allWatchersStarted() bool {
	for client, w := range a.watchers {
		if a.isClientSilent(client) {
			continue
		}
		if !w.started {
			return false
		}
	}
	return true
}

func (a *agentTreeObserver) applySnapshot(snap *sessionproto.AgentTreeSnapshot) bool {
	prevSnap := a.snap
	sameSnap := a.hasApplied && snap == prevSnap
	if sameSnap && a.allWatchersStarted() {
		return false
	}
	a.snap = snap
	a.hasApplied = true
	stateChanged := false
	if !sameSnap {
		a.lastPush = sessionproto.AgentTreePush{}
		a.lastPushJSON = nil
		next := snap.State()
		stateChanged = !agentTreeStateEqual(a.state, next)
		if stateChanged {
			a.state = sessionproto.CloneAgentTreeState(next)
			a.stateJSON = raw(a.state)
		}
	}
	a.publishWatch(snap)
	if !sameSnap {
		if a.host.onSnapshot != nil {
			a.host.onSnapshot(snap)
		}
		if a.host.onLiveUsage != nil {
			a.host.onLiveUsage(stateChanged)
		}
	}
	return stateChanged
}

func agentTreeStateEqual(a, b *sessionproto.AgentTreeState) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.TotalNodes == b.TotalNodes &&
		a.ActiveCount == b.ActiveCount &&
		a.AlertCount == b.AlertCount &&
		a.ActiveLabel == b.ActiveLabel &&
		a.ActiveAction == b.ActiveAction &&
		slices.Equal(a.Roots, b.Roots) &&
		slices.EqualFunc(a.Workflows, b.Workflows, sessionproto.WorkflowRunSummary.Same)
}

const agentTreePushPrefix = `{"type":"conv.agent_tree",`

func agentTreePushForConv(encoded []byte, convName string) json.RawMessage {
	convJSON := raw(convName)
	buf := make([]byte, 0, len(encoded)+len(convJSON)+8)
	buf = append(buf, agentTreePushPrefix...)
	buf = append(buf, `"conv":`...)
	buf = append(buf, convJSON...)
	buf = append(buf, ',')
	buf = append(buf, encoded[len(agentTreePushPrefix):]...)
	return json.RawMessage(buf)
}

func (a *agentTreeObserver) publishWatch(snap *sessionproto.AgentTreeSnapshot) {
	if !a.hasNonSilentWatcher() {
		return
	}
	if len(a.lastPushJSON) == 0 {
		a.lastPush = buildAgentTreePush(snap)
		a.lastPush.Type = "conv.agent_tree"
		a.lastPush.Conv = ""
		a.lastPushJSON = raw(a.lastPush)
	}
	push := a.lastPush
	encoded := a.lastPushJSON
	canSplice := bytes.HasPrefix(encoded, []byte(agentTreePushPrefix))
	for client, w := range a.watchers {
		if a.isClientSilent(client) {
			continue
		}
		name, ok := a.host.holderName(client)
		if !ok {
			continue
		}
		if w.started && bytes.Equal(w.pushJSON, encoded) {
			continue
		}
		w.started = true
		w.pushJSON = encoded
		if canSplice {
			a.host.send(client, agentTreePushForConv(encoded, name))
			continue
		}
		out := push
		out.Type = "conv.agent_tree"
		out.Conv = name
		a.host.send(client, &out)
	}
}

func buildAgentTreePush(snap *sessionproto.AgentTreeSnapshot) sessionproto.AgentTreePush {
	if snap == nil {
		return sessionproto.AgentTreePush{
			Nodes: []sessionproto.AgentTreeNode{},
		}
	}
	msgs := capAgentTreeMessages(snap.Messages, agentTreeMaxMessages)
	nodes := snap.Nodes
	if nodes == nil {
		nodes = []sessionproto.AgentTreeNode{}
	}
	return sessionproto.AgentTreePush{
		SessionID:     snap.SessionID,
		Nodes:         nodes,
		Messages:      msgs,
		Alerts:        snap.Alerts,
		TotalNodes:    snap.TotalNodes,
		ActiveCount:   snap.ActiveCount,
		AlertCount:    snap.AlertCount,
		TotalMessages: cmp.Or(snap.TotalMessages, len(snap.Messages)),
		ReadError:     snap.ReadError,
		Stale:         snap.Stale,
	}
}

// capAgentTreeMessages 对超过上限的消息做确定性裁剪：
// 优先保留每个节点的首条委派（delegate）与最新阶段汇报（report）以及全部错误/停止通知，
// 剩余配额按时间倒序保留最新消息，最终按原时间顺序输出。
func capAgentTreeMessages(msgs []sessionproto.AgentTreeMessage, limit int) []sessionproto.AgentTreeMessage {
	if limit <= 0 || len(msgs) <= limit {
		return msgs
	}
	keep := make([]bool, len(msgs))
	kept := 0
	mark := func(i int) {
		if !keep[i] && kept < limit {
			keep[i] = true
			kept++
		}
	}

	firstDelegate := map[string]int{}
	latestReport := map[string]int{}
	for i, m := range msgs {
		switch m.Kind {
		case "delegate":
			if m.ToID != "" {
				if _, seen := firstDelegate[m.ToID]; !seen {
					firstDelegate[m.ToID] = i
				}
			}
		case "report":
			if m.FromID != "" {
				latestReport[m.FromID] = i
			}
		case "error", "notice":
			mark(i)
		}
	}
	for _, idx := range sortedMapValues(firstDelegate) {
		mark(idx)
	}
	for _, idx := range sortedMapValues(latestReport) {
		mark(idx)
	}
	for i := len(msgs) - 1; i >= 0 && kept < limit; i-- {
		mark(i)
	}
	out := make([]sessionproto.AgentTreeMessage, 0, kept)
	for i, m := range msgs {
		if keep[i] {
			out = append(out, m)
		}
	}
	return out
}

func sortedMapValues(m map[string]int) []int {
	if len(m) == 0 {
		return nil
	}
	out := make([]int, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

// lookupNode 核对会话号 nodeID 是否归属当前对话（含 pastSessions 与 forkSource）的执行树。
func (a *agentTreeObserver) lookupNode(nodeID string) (sessionproto.AgentTreeNode, bool) {
	if nodeID == "" {
		return sessionproto.AgentTreeNode{}, false
	}
	if a.snap != nil {
		if n, ok := a.snap.NodeByID(nodeID); ok {
			return n, true
		}
	}
	if a.host.reader == nil || a.host.allSessions == nil {
		return sessionproto.AgentTreeNode{}, false
	}
	read := a.host.reader()
	if read == nil {
		return sessionproto.AgentTreeNode{}, false
	}
	for _, sid := range a.host.allSessions() {
		if snap := read(sid, false); snap != nil {
			if n, ok := snap.NodeByID(nodeID); ok {
				return n, true
			}
		}
	}
	return sessionproto.AgentTreeNode{}, false
}

// agentTreeMessage 答 conv.agent_tree_message：按 conv.state 的 key 免持对话走大块通道按需读取单条消息全文。
func (m *Manager) agentTreeMessage(r request) (any, error) {
	if r.Key == "" {
		return nil, errors.New("缺 key")
	}
	if r.NodeID == "" || r.MessageID == "" {
		return nil, errors.New("缺 node_id 或 message_id")
	}
	m.mu.Lock()
	c := m.byKey(r.Key)
	m.mu.Unlock()
	if c == nil {
		return nil, errGone
	}
	var (
		sessions []string
		readFn   func([]string, string, string) (sessionproto.AgentTreeMessageContent, error)
		snap     *sessionproto.AgentTreeSnapshot
	)
	if _, err := c.Call(func() (any, error) {
		sessions = c.subagents.allSessions()
		readFn = c.tool().ReadAgentTreeMessage
		snap = c.agentTree.snap
		return nil, nil
	}); err != nil {
		return nil, err
	}
	if readFn == nil {
		return nil, locales.Err("errAgentTreeUnsupported")
	}
	return Pending(func() (any, error) {
		res, err := readFn(sessions, r.NodeID, r.MessageID)
		if err != nil {
			return nil, err
		}
		if snap != nil {
			if n, ok := snap.NodeByID(res.FromID); ok && res.FromLabel == "" {
				res.FromLabel = cmp.Or(n.Label, n.Role, n.TypeName)
			}
			if n, ok := snap.NodeByID(res.ToID); ok && res.ToLabel == "" {
				res.ToLabel = cmp.Or(n.Label, n.Role, n.TypeName)
			}
		}
		return res, nil
	}), nil
}
