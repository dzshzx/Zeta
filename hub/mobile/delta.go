package mobile

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

type deltaParams struct {
	Since uint64 `json:"since"`
}

// StateDelta 是方法 state.delta 的结果：
//   - Full 为真时携带完整 State（客户端首次拉取、序号断层、换对话或 resync 后回退全量对齐）；
//   - Full 为假时只携带本期间发生变化的顶层块，未变化的指针字段经 omitempty 省略。
type StateDelta struct {
	Seq       uint64     `json:"seq"`
	BaseSeq   uint64     `json:"base_seq"`
	Full      bool       `json:"full"`
	State     *State     `json:"state,omitempty"`
	Devices   *[]Device  `json:"devices,omitempty"`
	LocalName *string    `json:"local_name,omitempty"`
	Listed    *string    `json:"listed,omitempty"`
	Backend   *string    `json:"backend,omitempty"`
	Sessions  *[]Session `json:"sessions,omitempty"`
	Problem   *string    `json:"problem,omitempty"`
	Chat      *Chat      `json:"chat,omitempty"`
	Side      *Side      `json:"side,omitempty"`
	// Background 只带订阅着的后台对话里这期间有变化的那几个（条目是各自的增量），没带的照旧。
	Background []Chat `json:"background,omitempty"`
}

// stateBaseline 记录上次交付给客户端的稳态快照（瞬态一次性事件已归零），用于按顶层块计算最小增量。
// Device、Session 只有可比较的字段，直接存切片逐项比；Side、Chat 含切片和指针，存 JSON 指纹比。
type stateBaseline struct {
	seq       uint64
	conv      *chat.Conversation
	hasChat   bool
	devices   []Device
	localName string
	listed    string
	backend   string
	sessions  []Session
	problem   string
	side      []byte
	chat      []byte
	bg        map[string][]byte // 订阅着的后台对话按编号的稳态指纹
}

func (c *Core) currentConv() (hasChat bool, conv *chat.Conversation) {
	ch := c.hub.Chat()
	if ch == nil {
		return false, nil
	}
	return true, ch.Conv
}

// stateSnapshot 构建全量 State（先重置 c.shown 确保聊天条目整份下发）并刷新增量基准。
func (c *Core) stateSnapshot() State {
	c.forgetShown()
	st := c.state()
	c.resynced = false
	c.baseline = c.makeBaseline(st)
	return st
}

// stateDelta 计算自序号 since 以来的增量状态；条件不满足时回退 Full: true + 全量 State。
func (c *Core) stateDelta(since uint64) StateDelta {
	hasChat, conv := c.currentConv()
	if c.needsFullDelta(since, hasChat, conv) {
		st := c.stateSnapshot()
		return StateDelta{Seq: st.Seq, BaseSeq: since, Full: true, State: &st}
	}

	cur := c.state()
	prev := c.baseline
	next := c.makeBaseline(cur)
	c.baseline = next

	d := StateDelta{Seq: cur.Seq, BaseSeq: since}
	if !slices.Equal(next.devices, prev.devices) {
		devices := cur.Devices
		d.Devices = &devices
	}
	if next.localName != prev.localName {
		localName := cur.LocalName
		d.LocalName = &localName
	}
	if next.listed != prev.listed {
		listed := cur.Listed
		d.Listed = &listed
	}
	if next.backend != prev.backend {
		backend := cur.Backend
		d.Backend = &backend
	}
	if !slices.EqualFunc(next.sessions, prev.sessions, sessionsEqual) {
		sessions := cur.Sessions
		d.Sessions = &sessions
	}
	if next.problem != prev.problem {
		problem := cur.Problem
		d.Problem = &problem
	}
	if !bytes.Equal(next.side, prev.side) || hasTransientSide(cur.Side) {
		side := cur.Side
		d.Side = &side
	}
	if cur.Chat != nil && (!bytes.Equal(next.chat, prev.chat) || hasTransientChat(cur.Chat)) {
		d.Chat = cur.Chat
	}
	for _, bg := range cur.Background {
		if !bytes.Equal(next.bg[bg.ConvID], prev.bg[bg.ConvID]) || hasTransientChat(&bg) {
			d.Background = append(d.Background, bg)
		}
	}
	return d
}

func sessionsEqual(a, b Session) bool {
	if (a.Rank == nil) != (b.Rank == nil) {
		return false
	}
	if a.Rank != nil && *a.Rank != *b.Rank {
		return false
	}
	a.Rank, b.Rank = nil, nil
	return a == b
}

func (c *Core) needsFullDelta(since uint64, hasChat bool, conv *chat.Conversation) bool {
	if since == 0 || c.baseline == nil || c.resynced {
		return true
	}
	if since != c.baseline.seq {
		return true
	}
	if hasChat != c.baseline.hasChat || conv != c.baseline.conv {
		return true
	}
	return false
}

func hasTransientSide(s Side) bool {
	return len(s.Alerts) > 0 || s.Failed != "" || len(s.DraftsForgotten) > 0
}

func hasTransientChat(ch *Chat) bool {
	return len(ch.Items) > 0 || ch.Failed != "" || len(ch.Finished) > 0
}

func (c *Core) makeBaseline(st State) *stateBaseline {
	hasChat, conv := c.currentConv()
	b := &stateBaseline{
		seq:       st.Seq,
		conv:      conv,
		hasChat:   hasChat,
		devices:   st.Devices,
		localName: st.LocalName,
		listed:    st.Listed,
		backend:   st.Backend,
		sessions:  st.Sessions,
		problem:   st.Problem,
		side:      mustJSON(stableSide(st.Side)),
	}
	if st.Chat != nil {
		b.chat = mustJSON(stableChat(*st.Chat))
	}
	if len(st.Background) > 0 {
		b.bg = make(map[string][]byte, len(st.Background))
		for _, bg := range st.Background {
			b.bg[bg.ConvID] = mustJSON(stableChat(bg))
		}
	}
	return b
}

func stableSide(s Side) Side {
	s.Alerts = []Alert{}
	s.Failed = ""
	s.DraftsForgotten = nil
	return s
}

func stableChat(ch Chat) Chat {
	ch = withoutOneShots(ch)
	ch.Items = []chat.ItemsChange{}
	return ch
}

// withoutOneShots 是 ch 去掉一次性事件（Failed、Finished）以后的样子：这一轮没带它的对话照这个留着。
func withoutOneShots(ch Chat) Chat {
	ch.Failed = ""
	ch.Finished = []string{}
	return ch
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

// ApplyDelta 把一次增量 StateDelta 应用到上一份客户端状态 prev 上，得到最新状态（用于跨端对齐验证与参考实现）。
// 瞬态一次性事件（Alerts、Side.Failed、Chat.Failed、Chat.Finished）在未携带新块时自动清空，
// Chat.Items 会按 ItemsChange（Full 覆盖 / Splice 增量）合并到已有条目列表上。
func ApplyDelta(prev State, d StateDelta) State {
	if d.Full && d.State != nil {
		return *d.State
	}
	next := prev
	next.Seq = d.Seq
	if d.Devices != nil {
		next.Devices = slices.Clone(*d.Devices)
	}
	if d.LocalName != nil {
		next.LocalName = *d.LocalName
	}
	if d.Listed != nil {
		next.Listed = *d.Listed
	}
	if d.Backend != nil {
		next.Backend = *d.Backend
	}
	if d.Sessions != nil {
		next.Sessions = slices.Clone(*d.Sessions)
	}
	if d.Problem != nil {
		next.Problem = *d.Problem
	}
	if d.Side != nil {
		next.Side = *d.Side
	} else {
		next.Side = stableSide(next.Side)
	}
	if d.Chat != nil {
		merged := *d.Chat
		if prev.Chat != nil {
			merged.Items = mergeChatItems(prev.Chat.Items, d.Chat.Items)
		}
		next.Chat = &merged
	} else if next.Chat != nil {
		kept := withoutOneShots(*next.Chat)
		next.Chat = &kept
	}
	next.Background = mergeBackground(prev.Background, d.Background)
	return next
}

// mergeBackground 把增量里的后台对话按编号套到上一份上：带了的条目照 mergeChatItems 合并，没带的清掉瞬态一次性事件。
func mergeBackground(prev, delta []Chat) []Chat {
	if len(prev) == 0 && len(delta) == 0 {
		return nil
	}
	out := make([]Chat, 0, len(prev)+len(delta))
	for _, p := range prev {
		out = append(out, withoutOneShots(p))
	}
	for _, bg := range delta {
		i := slices.IndexFunc(out, func(x Chat) bool { return x.ConvID == bg.ConvID })
		if i < 0 {
			out = append(out, bg)
			continue
		}
		bg.Items = mergeChatItems(out[i].Items, bg.Items)
		out[i] = bg
	}
	return out
}

func mergeChatItems(prevChanges, deltaChanges []chat.ItemsChange) []chat.ItemsChange {
	if len(deltaChanges) == 0 {
		return prevChanges
	}
	var current []items.Item
	if len(prevChanges) > 0 && prevChanges[0].Full {
		current = slices.Clone(prevChanges[0].Items)
	}
	for _, ch := range deltaChanges {
		if ch.Full {
			current = slices.Clone(ch.Items)
			continue
		}
		at := min(max(ch.At, 0), len(current))
		end := min(at+max(ch.Remove, 0), len(current))
		current = slices.Replace(current, at, end, ch.Items...)
	}
	return []chat.ItemsChange{{Full: true, Items: current}}
}
