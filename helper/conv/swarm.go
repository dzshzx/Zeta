package conv

import (
	"bytes"
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 协同工作板看板订阅（conv.swarm）、慢变状态刷新（conv.state.swarm）与更早帖子分页（conv.swarm_earlier）：
// 客户端发 conv.swarm {watch: true} 后先推整份快照（默认最新 200 条帖子与省略条数），
// 之后在有人看着时按轮询节奏检查磁盘状态，只推增量或变化；取消订阅、放开对话或断开连接时自动停看。

const (
	swarmSnapshotWindow      = 200
	defaultSwarmEarlierLimit = 200
	maxSwarmEarlierLimit     = 500
	defaultSwarmPoll         = 3 * time.Second
	defaultSwarmWatchPoll    = time.Second
	// defaultSwarmIdlePoll：没有成员在干活时，成员只会被不经协调者输出流的事唤醒（比如它自己的后台任务做完），
	// 这时磁盘轮询是发现它醒来的唯一途径，只影响任务数、活动状态这些计数晚几秒更新，所以放慢。
	defaultSwarmIdlePoll = 10 * time.Second
)

// swarmBoardMeta 是 conv.swarm 推送中除增量帖子与 omitted 外的整份状态，
// 同时用于比较两次快照之间元数据、成员、计划或告警是否发生变化。
type swarmBoardMeta struct {
	ID                string                          `json:"id,omitempty"`
	Title             string                          `json:"title,omitempty"`
	Backend           string                          `json:"backend,omitempty"`
	RemoteUnsupported bool                            `json:"remoteUnsupported,omitempty"`
	Head              int                             `json:"head"`
	BoardEpoch        int                             `json:"boardEpoch,omitempty"`
	WorkingCount      int                             `json:"workingCount,omitempty"`
	AlertCount        int                             `json:"alertCount,omitempty"`
	Total             int                             `json:"total"`
	ReadError         string                          `json:"readError,omitempty"`
	Stale             bool                            `json:"stale,omitempty"`
	LastPostTime      string                          `json:"lastPostTime,omitempty"`
	Plan              *sessionproto.SwarmPlan         `json:"plan,omitempty"`
	Channels          []sessionproto.SwarmChannel     `json:"channels,omitempty"`
	Alerts            []sessionproto.SwarmAlert       `json:"alerts,omitempty"`
	Members           []sessionproto.SwarmBoardMember `json:"members"`
}

// swarmMsg 是 conv.swarm 推送：Full 为真时 Messages 是最新 200 条完整窗口且 Omitted 为其之前省略的条数；
// Full 为假时 Messages 仅带新增帖子（无新帖时省略），客户端保留本地 Omitted。
type swarmMsg struct {
	Type string `json:"type"`
	Conv string `json:"conv"`
	Full bool   `json:"full,omitempty"`
	swarmBoardMeta
	Omitted  int                         `json:"omitted"`
	Messages []sessionproto.SwarmMessage `json:"messages,omitempty"`
}

// swarmWatcher 记着推给一个客户端的最后一份基线，用于判断推增量还是全量。
type swarmWatcher struct {
	started    bool
	id         string
	boardEpoch int
	msgCount   int
	lastSeq    int
	omitted    int
	metaJSON   []byte
}

// swarmHost 是 swarmObserver 与主对话之间的窄回调接缝。
type swarmHost struct {
	do          func(func())
	bgAdd       func(int)
	bgDone      func()
	poll        PollConfig
	session     func() string
	reader      func() func(string) *sessionproto.SwarmSnapshot
	context     func() (hasProc, busy, allAway bool, holderCount int)
	allSilent   func() bool
	isSilent    func(client int) bool
	holderName  func(client int) (string, bool)
	send        Send
	onChanged   func()
	onLiveUsage func(stateChanged bool)
	onSnapshot  func(*sessionproto.SwarmSnapshot)
}

// swarmObserver 管一个对话的协同工作板慢变状态、看板订阅者与统一的磁盘轮询定时器，只在对话的 goroutine 里读写。
type swarmObserver struct {
	diskPoller
	host     swarmHost
	state    *sessionproto.SwarmState
	snap     *sessionproto.SwarmSnapshot
	toolIDs  map[string]bool
	watchers map[int]*swarmWatcher
}

func newSwarmObserver(h swarmHost) swarmObserver {
	return swarmObserver{
		host:     h,
		toolIDs:  map[string]bool{},
		watchers: map[int]*swarmWatcher{},
	}
}

func (s *swarmObserver) isAllSilent() bool {
	return s.host.allSilent != nil && s.host.allSilent()
}

func (s *swarmObserver) isClientSilent(client int) bool {
	return s.host.isSilent != nil && s.host.isSilent(client)
}

func (s *swarmObserver) hasNonSilentWatcher() bool {
	for client := range s.watchers {
		if !s.isClientSilent(client) {
			return true
		}
	}
	return false
}

// view 是推出去的工作板慢变状态；只有工具读得到工作板（Harness.Swarm）时才会有。
func (s *swarmObserver) view() *sessionproto.SwarmState {
	return sessionproto.CloneSwarm(s.state)
}

// workingAgentIDs 返回当前存活进程下正在工作的 swarm 成员标识集合（供去重活跃计数）。
func (s *swarmObserver) workingAgentIDs() []string {
	if s.state == nil || s.host.context == nil {
		return nil
	}
	hasProc, _, _, _ := s.host.context()
	if !hasProc || s.state.WorkingCount == 0 {
		return nil
	}
	var ids []string
	for _, m := range s.state.Members {
		if m.Role == "coordinator" || m.Status != "working" {
			continue
		}
		if m.ConversationID != "" {
			ids = append(ids, m.ConversationID)
		} else if m.Name != "" {
			ids = append(ids, "swarm:"+m.Name)
		}
	}
	return ids
}

func (s *swarmObserver) readSnapshot() *sessionproto.SwarmSnapshot {
	if s.host.session == nil || s.host.reader == nil {
		return nil
	}
	session := s.host.session()
	read := s.host.reader()
	if session == "" || read == nil {
		return nil
	}
	return read(session)
}

// refreshOnly 从磁盘同步慢变 swarm 状态与活跃看板订阅，返回慢变状态是否有变化（不触发 onChanged 和轮询启停）。
func (s *swarmObserver) refreshOnly() bool {
	s.readGen++
	return s.applySnapshot(s.readSnapshot())
}

// refresh 从磁盘刷新 swarm 状态，变化时通知主对话并同步轮询状态。
func (s *swarmObserver) refresh() {
	if s.refreshOnly() && s.host.onChanged != nil {
		s.host.onChanged()
	}
	s.syncPoll()
}

// processEnded 在进程结束时清理在途 swarm 工具追踪并刷新终态。
func (s *swarmObserver) processEnded() {
	clear(s.toolIDs)
	s.refresh()
}

// observeAssistant 记录新发起的 swarm 相关工具调用并在磁盘有记录时顺手刷新。
func (s *swarmObserver) observeAssistant(m *transcript.Message) {
	if s.host.reader == nil || s.host.reader() == nil || m == nil {
		return
	}
	hit := false
	for _, b := range m.Content.Blocks {
		if b.Type == "tool_use" && harnessdef.IsSwarmTool(b.Name) {
			if b.ID != "" {
				if s.toolIDs == nil {
					s.toolIDs = map[string]bool{}
				}
				s.toolIDs[b.ID] = true
			}
			hit = true
		}
	}
	if hit {
		s.refresh()
	}
}

// observeUser 在 swarm 相关工具调用返回结果后立即刷新磁盘状态（第一次 swarm 调用完成后对应目录已存在）。
func (s *swarmObserver) observeUser(m *transcript.Message) {
	if s.host.reader == nil || s.host.reader() == nil || m == nil || len(s.toolIDs) == 0 {
		return
	}
	hit := false
	for _, b := range m.Content.Blocks {
		if b.Type == "tool_result" && s.toolIDs[b.ToolUseID] {
			delete(s.toolIDs, b.ToolUseID)
			hit = true
		}
	}
	if hit {
		s.refresh()
	}
}

// watch：客户端 client 开始（watch 为真）或停止订阅当前对话的协同工作板。
// 开始时先同步读一次磁盘并推整份快照，随后由单条轮询线按节奏刷新；再发一次 watch:true 从整份重推。
func (s *swarmObserver) watch(client int, watch bool) error {
	if !watch {
		s.unwatch(client)
		s.syncPoll()
		return nil
	}
	if s.watchers == nil {
		s.watchers = map[int]*swarmWatcher{}
	}
	s.watchers[client] = &swarmWatcher{}
	if s.isClientSilent(client) {
		s.syncPoll()
		return nil
	}
	s.refresh()
	return nil
}

// unwatch：客户端 client 退订或放开对话。
func (s *swarmObserver) unwatch(client int) {
	delete(s.watchers, client)
}

func (s *swarmObserver) workingCount() int {
	if s.state == nil || s.host.context == nil {
		return 0
	}
	hasProc, _, _, _ := s.host.context()
	if !hasProc {
		return 0
	}
	return s.state.WorkingCount
}

// wakeFromAway 在客户端切回前台时立即恢复协同工作板磁盘刷新与轮询。
func (s *swarmObserver) wakeFromAway() {
	if s.host.session == nil || s.host.reader == nil || s.host.context == nil {
		return
	}
	if s.host.session() == "" || s.host.reader() == nil {
		return
	}
	_, _, allAway, _ := s.host.context()
	if s.isAllSilent() || (allAway && !s.hasNonSilentWatcher()) {
		return
	}
	if s.state == nil && !s.hasNonSilentWatcher() {
		return
	}
	s.readAsync()
}

func (s *swarmObserver) republishWatcher(client int) {
	if s.isClientSilent(client) || s.watchers[client] == nil || s.snap == nil {
		return
	}
	s.publishWatch(s.snap)
}

func (s *swarmObserver) wakeClient(client int) {
	if s.isClientSilent(client) || s.watchers[client] == nil {
		return
	}
	s.republishWatcher(client)
	s.syncPoll()
	s.wakeFromAway()
}

// pollInterval 返回当前应采用的 swarm 磁盘轮询间隔：
// 有非静默看板订阅者时用看板高频间隔；全员静默时立即暂停；否则在磁盘已有 swarm 记录且进程存活或有客户端看着时用低频间隔，
// 其中没有成员在干活、协调者也没在回答时，全员退后台则暂停轮询，前台持有者则放慢到空闲间隔；其余情况停轮询。
// 没人拿着时不放慢：对话闲着满 releaseAfter 就会连进程一起收掉，被唤醒的成员要赶在那之前发现。
func (s *swarmObserver) pollInterval() (time.Duration, bool) {
	if s.host.session == nil || s.host.reader == nil || s.host.context == nil {
		return 0, false
	}
	if s.host.session() == "" || s.host.reader() == nil {
		return 0, false
	}
	if s.isAllSilent() {
		return 0, false
	}
	if s.hasNonSilentWatcher() {
		return firstPositive(s.host.poll.SwarmWatch, s.host.poll.Swarm, defaultSwarmWatchPoll), true
	}
	hasProc, busy, allAway, holders := s.host.context()
	if s.state == nil || (!hasProc && holders == 0) {
		return 0, false
	}
	if !busy && s.workingCount() == 0 {
		if allAway {
			return 0, false
		}
		if holders > 0 {
			return firstPositive(s.host.poll.SwarmIdle, defaultSwarmIdlePoll), true
		}
	}
	return firstPositive(s.host.poll.Swarm, defaultSwarmPoll), true
}

// firstPositive 是 ds 里第一个大于 0 的间隔；都不是时为 0。
func firstPositive(ds ...time.Duration) time.Duration {
	for _, d := range ds {
		if d > 0 {
			return d
		}
	}
	return 0
}

func (s *swarmObserver) syncPoll() {
	s.diskPoller.syncPoll(s.host.do, s.pollInterval, s.readAsync)
}

func (s *swarmObserver) readAsync() {
	if _, ok := s.pollInterval(); !ok || s.reading {
		return
	}
	session, read := s.host.session(), s.host.reader()
	var snap *sessionproto.SwarmSnapshot
	s.diskPoller.startAsync(
		s.host.do,
		s.host.bgAdd,
		s.host.bgDone,
		func() {
			snap = read(session)
		},
		func(gen uint64) {
			if gen == s.readGen && session == s.host.session() {
				if s.applySnapshot(snap) && s.host.onChanged != nil {
					s.host.onChanged()
				}
			}
			s.syncPoll()
		},
	)
}

// applySnapshot 用最新磁盘快照同步慢变状态、看板推送和正在查看的 swarm 成员子代理；
// 慢变状态有变化时返回 true。
func (s *swarmObserver) applySnapshot(snap *sessionproto.SwarmSnapshot) bool {
	s.snap = snap
	next := snap.State()
	stateChanged := !swarmStateEqual(s.state, next)
	if stateChanged {
		s.state = next
	}
	s.publishWatch(snap)
	if s.host.onSnapshot != nil {
		s.host.onSnapshot(snap)
	}
	if s.host.onLiveUsage != nil {
		s.host.onLiveUsage(stateChanged)
	}
	return stateChanged
}

func swarmStateEqual(a, b *sessionproto.SwarmState) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Title == b.Title &&
		a.WorkingCount == b.WorkingCount &&
		a.AlertCount == b.AlertCount &&
		a.RemoteUnsupported == b.RemoteUnsupported &&
		a.Backend == b.Backend &&
		a.ReadError == b.ReadError &&
		slices.Equal(a.Members, b.Members)
}

func (s *swarmObserver) publishWatch(snap *sessionproto.SwarmSnapshot) {
	if !s.hasNonSilentWatcher() {
		return
	}
	meta := buildSwarmBoardMeta(snap)
	metaJSON := raw(meta)
	for client, w := range s.watchers {
		if s.isClientSilent(client) {
			continue
		}
		name, ok := s.host.holderName(client)
		if !ok {
			continue
		}
		if msg := w.next(snap, meta, metaJSON); msg != nil {
			msg.Type, msg.Conv = "conv.swarm", name
			s.host.send(client, msg)
		}
	}
}

func (w *swarmWatcher) next(snap *sessionproto.SwarmSnapshot, meta swarmBoardMeta, metaJSON []byte) *swarmMsg {
	if snap == nil {
		return w.nextEmpty(meta, metaJSON)
	}
	total := len(snap.Messages)
	lastSeq := 0
	if total > 0 {
		lastSeq = snap.Messages[total-1].Seq
	}
	if w.needsFull(snap, meta.ID, total) {
		start := max(0, total-swarmSnapshotWindow)
		w.started = true
		w.id = meta.ID
		w.boardEpoch = snap.BoardEpoch
		w.msgCount = total
		w.lastSeq = lastSeq
		w.omitted = start
		w.metaJSON = metaJSON
		var msgs []sessionproto.SwarmMessage
		if start < total {
			msgs = slices.Clone(snap.Messages[start:])
		}
		return &swarmMsg{
			Full:           true,
			swarmBoardMeta: meta,
			Omitted:        start,
			Messages:       msgs,
		}
	}
	var added []sessionproto.SwarmMessage
	if total > w.msgCount {
		added = slices.Clone(snap.Messages[w.msgCount:])
	}
	if len(added) == 0 && bytes.Equal(metaJSON, w.metaJSON) {
		return nil
	}
	w.msgCount = total
	w.lastSeq = lastSeq
	w.metaJSON = metaJSON
	return &swarmMsg{
		swarmBoardMeta: meta,
		Omitted:        w.omitted,
		Messages:       added,
	}
}

func (w *swarmWatcher) nextEmpty(meta swarmBoardMeta, metaJSON []byte) *swarmMsg {
	if w.started && w.id == "" && w.msgCount == 0 && w.boardEpoch == 0 && bytes.Equal(metaJSON, w.metaJSON) {
		return nil
	}
	w.started = true
	w.id = ""
	w.boardEpoch = 0
	w.msgCount = 0
	w.lastSeq = 0
	w.omitted = 0
	w.metaJSON = metaJSON
	return &swarmMsg{
		Full:           true,
		swarmBoardMeta: meta,
		Omitted:        0,
	}
}

func (w *swarmWatcher) needsFull(snap *sessionproto.SwarmSnapshot, id string, total int) bool {
	if !w.started || id != w.id || snap.BoardEpoch != w.boardEpoch || total < w.msgCount {
		return true
	}
	if w.msgCount > 0 && snap.Messages[w.msgCount-1].Seq != w.lastSeq {
		return true
	}
	if total-w.msgCount > swarmSnapshotWindow {
		return true
	}
	for _, m := range snap.Messages[w.msgCount:] {
		if m.Control != nil {
			return true
		}
	}
	return false
}

func buildSwarmBoardMeta(snap *sessionproto.SwarmSnapshot) swarmBoardMeta {
	if snap == nil {
		return swarmBoardMeta{Members: []sessionproto.SwarmBoardMember{}}
	}
	members := make([]sessionproto.SwarmBoardMember, len(snap.Members))
	for i, m := range snap.Members {
		members[i] = sessionproto.SwarmBoardMember{
			Name:           m.Name,
			Role:           m.Role,
			Identity:       m.Identity,
			Kind:           m.Kind,
			Model:          m.Model,
			Status:         m.Status,
			WakeMode:       m.WakeMode,
			ConversationID: m.ConversationID,
			Steps:          m.Steps,
			Activity:       m.Activity,
			ActivityKind:   m.ActivityKind,
			Posts:          m.Posts,
			LastPostSeq:    m.LastPostSeq,
			LastPostTime:   m.LastPostTime,
			Unread:         m.Unread,
			Channels:       slices.Clone(m.Channels),
			Failure:        m.Failure,
			IsRoleWorker:   m.IsRoleWorker,
		}
	}
	return swarmBoardMeta{
		ID:                cmp.Or(snap.SwarmID, snap.SessionID),
		Title:             snap.Title,
		Backend:           snap.Backend,
		RemoteUnsupported: snap.RemoteUnsupported,
		Head:              snap.Head,
		BoardEpoch:        snap.BoardEpoch,
		WorkingCount:      snap.WorkingCount,
		AlertCount:        snap.AlertCount,
		Total:             len(snap.Messages),
		ReadError:         snap.ReadError,
		Stale:             snap.Stale,
		LastPostTime:      lastBoardPostTime(snap.Messages),
		Plan:              snap.Plan,
		Channels:          snap.Channels,
		Alerts:            snap.Alerts,
		Members:           members,
	}
}

func lastBoardPostTime(msgs []sessionproto.SwarmMessage) string {
	fallback := ""
	for _, m := range slices.Backward(msgs) {
		if m.Time == "" {
			continue
		}
		if m.Control == nil {
			return m.Time
		}
		if fallback == "" {
			fallback = m.Time
		}
	}
	return fallback
}

// startSwarmEarlier 校验参数并在 Pending 中读取磁盘切片，不阻塞同一连接上的后续请求。
func startSwarmEarlier(c *Conversation, r request) (any, error) {
	if r.BeforeSeq <= 0 {
		return nil, errors.New("缺 beforeSeq")
	}
	var read func(string) *sessionproto.SwarmSnapshot
	v, err := c.Call(func() (any, error) {
		read = c.tool().Swarm
		if c.session == "" || read == nil {
			return "", nil
		}
		return c.session, nil
	})
	if err != nil {
		return nil, err
	}
	session := v.(string)
	return Pending(func() (any, error) {
		var snap *sessionproto.SwarmSnapshot
		if session != "" && read != nil {
			snap = read(session)
		}
		return sliceSwarmEarlier(snap, r.BeforeSeq, r.Limit, r.FromSeq, r.BoardEpoch), nil
	}), nil
}

// sliceSwarmEarlier 从快照中切出严格早于 beforeSeq 的帖子：
// 指定 fromSeq > 0 时返回覆盖 [fromSeq, beforeSeq) 的连续区间，便于中枢一次定位 #序号；
// 否则按 limit（默认 200，上限 500）返回紧邻 beforeSeq 之前的最多 limit 条。
func sliceSwarmEarlier(snap *sessionproto.SwarmSnapshot, beforeSeq, limit, fromSeq, clientEpoch int) sessionproto.SwarmEarlier {
	if snap == nil {
		return sessionproto.SwarmEarlier{
			Messages: []sessionproto.SwarmMessage{},
			Stale:    clientEpoch > 0,
		}
	}
	msgs := snap.Messages
	endIdx := countBeforeSeq(msgs, beforeSeq)
	startIdx := earlierStartIndex(msgs, endIdx, beforeSeq, limit, fromSeq)
	out := make([]sessionproto.SwarmMessage, endIdx-startIdx)
	copy(out, msgs[startIdx:endIdx])
	stale := snap.Stale || (clientEpoch > 0 && snap.BoardEpoch != clientEpoch)
	return sessionproto.SwarmEarlier{
		Messages:   out,
		Omitted:    startIdx,
		Total:      len(msgs),
		BoardEpoch: snap.BoardEpoch,
		Stale:      stale,
	}
}

func countBeforeSeq(msgs []sessionproto.SwarmMessage, beforeSeq int) int {
	n := 0
	for n < len(msgs) && msgs[n].Seq < beforeSeq {
		n++
	}
	return n
}

func earlierStartIndex(msgs []sessionproto.SwarmMessage, endIdx, beforeSeq, limit, fromSeq int) int {
	if fromSeq > 0 {
		if fromSeq >= beforeSeq {
			return endIdx
		}
		return countBeforeSeq(msgs[:endIdx], fromSeq)
	}
	if limit <= 0 {
		limit = defaultSwarmEarlierLimit
	} else if limit > maxSwarmEarlierLimit {
		limit = maxSwarmEarlierLimit
	}
	return max(0, endIdx-limit)
}

// lookupMember 严格核对会话号 convID 是否属于当前对话的本地 swarm 名册。
func (s *swarmObserver) lookupMember(convID string) (*sessionproto.SwarmSnapshot, sessionproto.SwarmMemberDetail, bool) {
	if s.host.session == nil || s.host.reader == nil || !fsutil.IsSessionID(convID) {
		return nil, sessionproto.SwarmMemberDetail{}, false
	}
	session, read := s.host.session(), s.host.reader()
	if session == "" || read == nil {
		return nil, sessionproto.SwarmMemberDetail{}, false
	}
	snap := read(session)
	if snap == nil || snap.RemoteUnsupported {
		return nil, sessionproto.SwarmMemberDetail{}, false
	}
	m, ok := snap.MemberByConversationID(convID)
	return snap, m, ok
}

func swarmMemberMeta(snap *sessionproto.SwarmSnapshot, m sessionproto.SwarmMemberDetail) *SubagentMeta {
	desc := m.Name
	if snap != nil && snap.Plan != nil {
		if task := strings.TrimSpace(snap.Plan.Tasks[m.Name]); task != "" {
			desc = m.Name + " · " + task
		}
	}
	return &SubagentMeta{
		AgentID:     m.ConversationID,
		AgentType:   m.Role,
		Description: desc,
		Model:       m.Model,
		Stopped:     m.Status == "killed",
	}
}

// swarmMemberView 是成员页从协同工作板取的部分：名册里的说明、看板上的状态（working、waiting、killed）
// 和消息板上交给它的那一帖交办的正文。成员记录里第一条是唤醒通知（「[swarm] new board message #N」），
// 不是交给它的任务，所以指令以交办帖为准。
type swarmMemberView struct {
	meta    *SubagentMeta
	status  string
	prompt  string
	failure string
}

func swarmMemberViewOf(snap *sessionproto.SwarmSnapshot, m sessionproto.SwarmMemberDetail) swarmMemberView {
	var failure string
	if m.Failure != nil {
		failure = m.Failure.Text
	}
	return swarmMemberView{
		meta:    swarmMemberMeta(snap, m),
		status:  m.Status,
		prompt:  snap.MemberBrief(m.Name),
		failure: failure,
	}
}

func (v swarmMemberView) equal(o swarmMemberView) bool {
	return v.status == o.status && v.prompt == o.prompt && v.failure == o.failure && subagentMetaEqual(v.meta, o.meta)
}

func subagentMetaEqual(a, b *SubagentMeta) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.AgentID == b.AgentID &&
		a.AgentType == b.AgentType &&
		a.Description == b.Description &&
		a.Model == b.Model &&
		a.Finished == b.Finished &&
		a.Stopped == b.Stopped &&
		a.Failed == b.Failed
}
