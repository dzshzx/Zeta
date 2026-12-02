package conv

import (
	"bytes"
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

// 协同工作板看板订阅（conv.swarm）与更早帖子分页（conv.swarm_earlier）：
// 客户端发 conv.swarm {watch: true} 后先推整份快照（默认最新 200 条帖子与省略条数），
// 之后在有人看着时按轮询节奏检查落盘，只推增量或变化；取消订阅、放开对话或断开连接时自动停看。

const (
	swarmSnapshotWindow      = 200
	defaultSwarmEarlierLimit = 200
	maxSwarmEarlierLimit     = 500
	defaultSwarmPoll         = 3 * time.Second
	defaultSwarmWatchPoll    = time.Second
	// defaultSwarmIdlePoll：没有成员在干活时，成员只会被不经协调者输出流的事唤醒（比如它自己的后台任务做完），
	// 这时落盘轮询是发现它醒来的唯一途径，只影响任务数、活动状态这些计数晚几秒更新，所以放慢。
	defaultSwarmIdlePoll = 10 * time.Second
)

// swarmBoardMember 是 conv.swarm 推送中单个成员的动态视图。
type swarmBoardMember struct {
	Name           string                 `json:"name"`
	Role           string                 `json:"role,omitempty"`
	Model          string                 `json:"model,omitempty"`
	Status         string                 `json:"status"`
	WakeMode       string                 `json:"wakeMode,omitempty"`
	ConversationID string                 `json:"conversationId,omitempty"`
	Steps          int                    `json:"steps,omitempty"`
	Activity       string                 `json:"activity,omitempty"`
	ActivityKind   string                 `json:"activityKind,omitempty"`
	Posts          int                    `json:"posts,omitempty"`
	LastPostSeq    int                    `json:"lastPostSeq,omitempty"`
	LastPostTime   string                 `json:"lastPostTime,omitempty"`
	Unread         int                    `json:"unread,omitempty"`
	Channels       []string               `json:"channels,omitempty"`
	Failure        *agystore.SwarmFailure `json:"failure,omitempty"`
	IsRoleWorker   bool                   `json:"isRoleWorker,omitempty"`
}

// swarmBoardMeta 是 conv.swarm 推送中除增量帖子与 omitted 外的整份状态，
// 同时用于比较两次快照之间元数据、成员、计划或告警是否发生变化。
type swarmBoardMeta struct {
	ID                string                  `json:"id,omitempty"`
	Title             string                  `json:"title,omitempty"`
	Backend           string                  `json:"backend,omitempty"`
	RemoteUnsupported bool                    `json:"remoteUnsupported,omitempty"`
	Head              int                     `json:"head"`
	BoardEpoch        int                     `json:"boardEpoch,omitempty"`
	WorkingCount      int                     `json:"workingCount,omitempty"`
	AlertCount        int                     `json:"alertCount,omitempty"`
	Total             int                     `json:"total"`
	ReadError         string                  `json:"readError,omitempty"`
	Stale             bool                    `json:"stale,omitempty"`
	LastPostTime      string                  `json:"lastPostTime,omitempty"`
	Plan              *agystore.SwarmPlan     `json:"plan,omitempty"`
	Channels          []agystore.SwarmChannel `json:"channels,omitempty"`
	Alerts            []agystore.SwarmAlert   `json:"alerts,omitempty"`
	Members           []swarmBoardMember      `json:"members"`
}

// swarmMsg 是 conv.swarm 推送：Full 为真时 Messages 是最新 200 条完整窗口且 Omitted 为其之前省略的条数；
// Full 为假时 Messages 仅带新增帖子（无新帖时省略），客户端保留本地 Omitted。
type swarmMsg struct {
	Type string `json:"type"`
	Conv string `json:"conv"`
	Full bool   `json:"full,omitempty"`
	swarmBoardMeta
	Omitted  int                     `json:"omitted"`
	Messages []agystore.SwarmMessage `json:"messages,omitempty"`
}

// swarmEarlierResult 是 conv.swarm_earlier 的应答结果。
type swarmEarlierResult struct {
	Messages   []agystore.SwarmMessage `json:"messages"`
	Omitted    int                     `json:"omitted"`
	Total      int                     `json:"total"`
	BoardEpoch int                     `json:"boardEpoch,omitempty"`
	Stale      bool                    `json:"stale,omitempty"`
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

// swarmWatchState 管一个对话的看板订阅者与统一的 swarm 落盘轮询定时器，只在对话的 goroutine 里读写。
type swarmWatchState struct {
	watchers map[int]*swarmWatcher
	reading  bool
	readGen  uint64
	timer    *time.Timer
	interval time.Duration
}

// watchSwarm：客户端 client 开始（watch 为真）或停止订阅当前对话的协同工作板。
// 开始时先同步读一次落盘并推整份快照，随后由单条轮询线按节奏刷新；再发一次 watch:true 从整份重推。
func (c *Conversation) watchSwarm(client int, watch bool) error {
	if !watch {
		c.unwatchSwarm(client)
		c.syncSwarmPoll()
		return nil
	}
	if c.swarmWatch.watchers == nil {
		c.swarmWatch.watchers = map[int]*swarmWatcher{}
	}
	c.swarmWatch.watchers[client] = &swarmWatcher{}
	c.refreshSwarm()
	return nil
}

// unwatchSwarm：客户端 client 退订或放开对话。
func (c *Conversation) unwatchSwarm(client int) {
	delete(c.swarmWatch.watchers, client)
}

func (c *Conversation) stopSwarmPoll() {
	if c.swarmWatch.timer != nil {
		c.swarmWatch.timer.Stop()
		c.swarmWatch.timer = nil
	}
	c.swarmWatch.interval = 0
}

// swarmPollInterval 返回当前应采用的 swarm 落盘轮询间隔：
// 有看板订阅者时用看板高频间隔；否则在已有落盘 swarm 且进程存活或有客户端看着时用低频间隔，
// 其中有客户端拿着、没有成员在干活、协调者也没在回答时再放慢到空闲间隔；其余情况停轮询。
// 没人拿着时不放慢：对话闲着满 releaseAfter 就会连进程一起收掉，被唤醒的成员要赶在那之前发现。
func (c *Conversation) swarmPollInterval() (time.Duration, bool) {
	if c.session == "" || c.tool().Swarm == nil {
		return 0, false
	}
	if len(c.swarmWatch.watchers) > 0 {
		return firstPositive(c.deps.SwarmWatchPoll, c.deps.SwarmPoll, defaultSwarmWatchPoll), true
	}
	if c.swarm == nil || (c.proc == nil && len(c.holders) == 0) {
		return 0, false
	}
	if len(c.holders) > 0 && !c.busy && c.swarmWorkingCount() == 0 {
		return firstPositive(c.deps.SwarmIdlePoll, defaultSwarmIdlePoll), true
	}
	return firstPositive(c.deps.SwarmPoll, defaultSwarmPoll), true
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

func (c *Conversation) syncSwarmPoll() {
	interval, ok := c.swarmPollInterval()
	if !ok {
		c.stopSwarmPoll()
		return
	}
	if c.swarmWatch.reading {
		return
	}
	if c.swarmWatch.timer != nil {
		if c.swarmWatch.interval == interval {
			return
		}
		c.stopSwarmPoll()
	}
	var t *time.Timer
	t = time.AfterFunc(interval, func() {
		c.do(func() {
			if c.swarmWatch.timer != t {
				return
			}
			c.swarmWatch.timer = nil
			c.swarmWatch.interval = 0
			c.readSwarmAsync()
		})
	})
	c.swarmWatch.timer = t
	c.swarmWatch.interval = interval
}

func (c *Conversation) readSwarmAsync() {
	if _, ok := c.swarmPollInterval(); !ok || c.swarmWatch.reading {
		return
	}
	session, read := c.session, c.tool().Swarm
	gen := c.swarmWatch.readGen
	c.swarmWatch.reading = true
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		snap := read(session)
		c.do(func() {
			c.swarmWatch.reading = false
			if gen == c.swarmWatch.readGen && session == c.session {
				if c.applySwarmSnapshot(snap) {
					c.changed()
				}
			}
			c.syncSwarmPoll()
		})
	}()
}

// applySwarmSnapshot 用最新落盘快照同步慢变状态、看板推送和正在查看的 swarm 成员子代理；
// 慢变状态有变化时返回 true。
func (c *Conversation) applySwarmSnapshot(snap *agystore.SwarmSnapshot) bool {
	next := snap.State()
	stateChanged := !swarmStateEqual(c.swarm, next)
	if stateChanged {
		c.swarm = next
	}
	c.publishSwarmWatch(snap)
	c.syncSwarmSubagents(snap)
	if stateChanged {
		c.refreshLiveUsage()
	} else {
		c.syncLiveUsagePoll()
	}
	return stateChanged
}

func (c *Conversation) publishSwarmWatch(snap *agystore.SwarmSnapshot) {
	if len(c.swarmWatch.watchers) == 0 {
		return
	}
	meta := buildSwarmBoardMeta(snap)
	metaJSON := raw(meta)
	for client, w := range c.swarmWatch.watchers {
		name, ok := c.holders[client]
		if !ok {
			continue
		}
		if msg := w.next(snap, meta, metaJSON); msg != nil {
			msg.Type, msg.Conv = "conv.swarm", name
			c.send(client, msg)
		}
	}
}

func (w *swarmWatcher) next(snap *agystore.SwarmSnapshot, meta swarmBoardMeta, metaJSON []byte) *swarmMsg {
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
		var msgs []agystore.SwarmMessage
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
	var added []agystore.SwarmMessage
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

func (w *swarmWatcher) needsFull(snap *agystore.SwarmSnapshot, id string, total int) bool {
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

func buildSwarmBoardMeta(snap *agystore.SwarmSnapshot) swarmBoardMeta {
	if snap == nil {
		return swarmBoardMeta{Members: []swarmBoardMember{}}
	}
	members := make([]swarmBoardMember, len(snap.Members))
	for i, m := range snap.Members {
		members[i] = swarmBoardMember{
			Name:           m.Name,
			Role:           m.Role,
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

func lastBoardPostTime(msgs []agystore.SwarmMessage) string {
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

// startSwarmEarlier 校验参数并在 Pending 中读取落盘切片，不阻塞同一连接上的后续请求。
func startSwarmEarlier(c *Conversation, r request) (any, error) {
	if r.BeforeSeq <= 0 {
		return nil, errors.New("缺 beforeSeq")
	}
	var read func(string) *agystore.SwarmSnapshot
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
		var snap *agystore.SwarmSnapshot
		if session != "" && read != nil {
			snap = read(session)
		}
		return sliceSwarmEarlier(snap, r.BeforeSeq, r.Limit, r.FromSeq, r.BoardEpoch), nil
	}), nil
}

// sliceSwarmEarlier 从快照中切出严格早于 beforeSeq 的帖子：
// 指定 fromSeq > 0 时返回覆盖 [fromSeq, beforeSeq) 的连续区间，便于中枢一次定位 #序号；
// 否则按 limit（默认 200，上限 500）返回紧邻 beforeSeq 之前的最多 limit 条。
func sliceSwarmEarlier(snap *agystore.SwarmSnapshot, beforeSeq, limit, fromSeq, clientEpoch int) swarmEarlierResult {
	if snap == nil {
		return swarmEarlierResult{
			Messages: []agystore.SwarmMessage{},
			Stale:    clientEpoch > 0,
		}
	}
	msgs := snap.Messages
	endIdx := countBeforeSeq(msgs, beforeSeq)
	startIdx := earlierStartIndex(msgs, endIdx, beforeSeq, limit, fromSeq)
	out := make([]agystore.SwarmMessage, endIdx-startIdx)
	copy(out, msgs[startIdx:endIdx])
	stale := snap.Stale || (clientEpoch > 0 && snap.BoardEpoch != clientEpoch)
	return swarmEarlierResult{
		Messages:   out,
		Omitted:    startIdx,
		Total:      len(msgs),
		BoardEpoch: snap.BoardEpoch,
		Stale:      stale,
	}
}

func countBeforeSeq(msgs []agystore.SwarmMessage, beforeSeq int) int {
	n := 0
	for n < len(msgs) && msgs[n].Seq < beforeSeq {
		n++
	}
	return n
}

func earlierStartIndex(msgs []agystore.SwarmMessage, endIdx, beforeSeq, limit, fromSeq int) int {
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

// lookupSwarmMember 严格核对会话号 convID 是否属于当前对话的本地 swarm 名册。
func (c *Conversation) lookupSwarmMember(convID string) (*agystore.SwarmSnapshot, agystore.SwarmMemberDetail, bool) {
	read := c.tool().Swarm
	if c.session == "" || read == nil || !agystore.IsSessionID(convID) {
		return nil, agystore.SwarmMemberDetail{}, false
	}
	snap := read(c.session)
	if snap == nil || snap.RemoteUnsupported {
		return nil, agystore.SwarmMemberDetail{}, false
	}
	m, ok := snap.MemberByConversationID(convID)
	return snap, m, ok
}

func swarmMemberMeta(snap *agystore.SwarmSnapshot, m agystore.SwarmMemberDetail) *subagentMeta {
	desc := m.Name
	if snap != nil && snap.Plan != nil {
		if task := strings.TrimSpace(snap.Plan.Tasks[m.Name]); task != "" {
			desc = m.Name + " · " + task
		}
	}
	return &subagentMeta{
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
	meta   *subagentMeta
	status string
	prompt string
}

func swarmMemberViewOf(snap *agystore.SwarmSnapshot, m agystore.SwarmMemberDetail) swarmMemberView {
	return swarmMemberView{meta: swarmMemberMeta(snap, m), status: m.Status, prompt: snap.MemberBrief(m.Name)}
}

func (v swarmMemberView) equal(o swarmMemberView) bool {
	return v.status == o.status && v.prompt == o.prompt && subagentMetaEqual(v.meta, o.meta)
}

// syncSwarmSubagents 在落盘快照更新时同步正在查看的 swarm 成员元信息、看板状态与交办。
func (c *Conversation) syncSwarmSubagents(snap *agystore.SwarmSnapshot) {
	if snap == nil || len(c.subagents.logs) == 0 {
		return
	}
	for _, l := range c.subagents.logs {
		if !l.swarmMember {
			continue
		}
		m, ok := snap.MemberByConversationID(l.toolUseID)
		if !ok {
			continue
		}
		next := swarmMemberViewOf(snap, m)
		changed := !next.equal(l.swarm)
		l.swarm = next
		if changed && len(l.watchers) > 0 {
			c.publishSubagent(l)
			c.followSubagent(l)
		}
	}
}

func subagentMetaEqual(a, b *subagentMeta) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.AgentID == b.AgentID &&
		a.AgentType == b.AgentType &&
		a.Description == b.Description &&
		a.Model == b.Model &&
		a.Stopped == b.Stopped
}
