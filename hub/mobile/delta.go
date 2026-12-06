package mobile

import (
	"encoding/json"
	"reflect"
	"slices"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

type deltaParams struct {
	Since uint64 `json:"since"`
}

// chatOmit 记录非全量 state.delta 中因未变化而省略编码的大字段位掩码。
// 省略的字段在 JSON 中不出现；字段被清空时对应位为 0，JSON 中显式写出 [] 或 null 通知客户端清空。
type chatOmit uint16

const (
	omitCommands chatOmit = 1 << iota
	omitComposer
	omitRawUsage
	omitTasks
	omitTodos
	omitArtifacts
	omitSwarm
	omitPrompts
	omitRawQueued
)

// explicitPtr 用于在非全量 deltaChat 编码中区分「字段省略（外层指针为 nil）」与「字段显式置空（V 为 nil，编成 null）」。
type explicitPtr[T any] struct{ V *T }

func (p explicitPtr[T]) MarshalJSON() ([]byte, error) {
	if p.V == nil {
		return []byte("null"), nil
	}
	return json.Marshal(p.V)
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// MarshalJSON 在全量快照（!ch.delta）时原样编码；
// 在非全量 state.delta 中（ch.delta == true）通过外层字段遮蔽省略未变化的大字段，
// 并对未省略但已清空的字段显式写出 [] 或 null（即使 omit == 0 也不会被 omitempty 吞掉）。
func (ch Chat) MarshalJSON() ([]byte, error) {
	type plain Chat
	if !ch.delta {
		return json.Marshal(plain(ch))
	}
	type deltaChat struct {
		plain
		Commands  *[]chat.Command           `json:"commands,omitempty"`
		Composer  *explicitPtr[Composer]    `json:"composer,omitempty"`
		RawUsage  *explicitPtr[usage.Usage] `json:"raw_usage,omitempty"`
		Tasks     *[]tasks.Task             `json:"tasks,omitempty"`
		Todos     *[]Todo                   `json:"todos,omitempty"`
		Artifacts *[]coreapi.ArtifactInfo   `json:"artifacts,omitempty"`
		Swarm     *explicitPtr[ChatSwarm]   `json:"swarm,omitempty"`
		Prompts   *[]prompt.Prompt          `json:"prompts,omitempty"`
		RawQueued *[]coreapi.Message        `json:"raw_queued,omitempty"`
	}
	w := deltaChat{plain: plain(ch)}
	if ch.omit&omitCommands == 0 {
		v := nonNilSlice(ch.Commands)
		w.Commands = &v
	}
	if ch.omit&omitComposer == 0 {
		w.Composer = &explicitPtr[Composer]{V: ch.Composer}
	}
	if ch.omit&omitRawUsage == 0 {
		w.RawUsage = &explicitPtr[usage.Usage]{V: ch.RawUsage}
	}
	if ch.omit&omitTasks == 0 {
		v := nonNilSlice(ch.Tasks)
		w.Tasks = &v
	}
	if ch.omit&omitTodos == 0 {
		v := nonNilSlice(ch.Todos)
		w.Todos = &v
	}
	if ch.omit&omitArtifacts == 0 {
		v := nonNilSlice(ch.Artifacts)
		w.Artifacts = &v
	}
	if ch.omit&omitSwarm == 0 {
		w.Swarm = &explicitPtr[ChatSwarm]{V: ch.Swarm}
	}
	if ch.omit&omitPrompts == 0 {
		v := nonNilSlice(ch.Prompts)
		w.Prompts = &v
	}
	if ch.omit&omitRawQueued == 0 {
		v := nonNilSlice(ch.RawQueued)
		w.RawQueued = &v
	}
	return json.Marshal(w)
}

func chatOmitFromKeys(present map[string]json.RawMessage) chatOmit {
	var m chatOmit
	if _, ok := present["commands"]; !ok {
		m |= omitCommands
	}
	if _, ok := present["composer"]; !ok {
		m |= omitComposer
	}
	if _, ok := present["raw_usage"]; !ok {
		m |= omitRawUsage
	}
	if _, ok := present["tasks"]; !ok {
		m |= omitTasks
	}
	if _, ok := present["todos"]; !ok {
		m |= omitTodos
	}
	if _, ok := present["artifacts"]; !ok {
		m |= omitArtifacts
	}
	if _, ok := present["swarm"]; !ok {
		m |= omitSwarm
	}
	if _, ok := present["prompts"]; !ok {
		m |= omitPrompts
	}
	if _, ok := present["raw_queued"]; !ok {
		m |= omitRawQueued
	}
	return m
}

// StateDelta 是方法 state.delta 的结果：
//   - Full 为真时携带完整 State（客户端首次拉取、序号断层、换对话或 resync 后回退全量对齐）；
//   - Full 为假时只携带本期间发生变化的顶层块，未变化的指针字段经 omitempty 省略；
//     Chat 与 Background 中未变化的大字段也会省略，客户端沿用上一份值。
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

// UnmarshalJSON 解码 StateDelta，并在 Full 为假时根据 JSON 键存在性还原 Chat 与 Background 的省略位掩码，
// 供 ApplyDelta 保留客户端上一份未变化的大字段。
func (d *StateDelta) UnmarshalJSON(data []byte) error {
	type plain StateDelta
	if err := json.Unmarshal(data, (*plain)(d)); err != nil {
		return err
	}
	if d.Full || (d.Chat == nil && len(d.Background) == 0) {
		return nil
	}
	var raw struct {
		Chat       map[string]json.RawMessage   `json:"chat"`
		Background []map[string]json.RawMessage `json:"background"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if d.Chat != nil && raw.Chat != nil {
		d.Chat.omit = chatOmitFromKeys(raw.Chat)
	}
	for i := range d.Background {
		if i < len(raw.Background) && raw.Background[i] != nil {
			d.Background[i].omit = chatOmitFromKeys(raw.Background[i])
		}
	}
	return nil
}

// stateBaseline 记录上次交付给客户端的稳态快照（瞬态一次性事件已归零），用于零序列化地按块计算最小增量。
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
	side      Side
	chat      *Chat
	bg        map[string]Chat // 订阅着的后台对话按编号的稳态快照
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
	if !slices.Equal(next.sessions, prev.sessions) {
		sessions := cur.Sessions
		d.Sessions = &sessions
	}
	if next.problem != prev.problem {
		problem := cur.Problem
		d.Problem = &problem
	}
	if !sideEqual(next.side, prev.side) || hasTransientSide(cur.Side) {
		side := cur.Side
		d.Side = &side
	}
	if cur.Chat != nil {
		if prev.chat == nil {
			ch := *cur.Chat
			ch.delta = true
			d.Chat = &ch
		} else if deltaChat, changed := diffChat(*prev.chat, *cur.Chat); changed {
			d.Chat = &deltaChat
		}
	}
	for _, bg := range cur.Background {
		prevBg, hadPrev := prev.bg[bg.ConvID]
		if !hadPrev {
			bg.delta = true
			d.Background = append(d.Background, bg)
			continue
		}
		if deltaBg, changed := diffChat(prevBg, bg); changed {
			d.Background = append(d.Background, deltaBg)
		}
	}
	return d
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
		side:      stableSide(st.Side),
	}
	if st.Chat != nil {
		ch := stableChat(*st.Chat)
		b.chat = &ch
	}
	if len(st.Background) > 0 {
		b.bg = make(map[string]Chat, len(st.Background))
		for _, bg := range st.Background {
			b.bg[bg.ConvID] = stableChat(bg)
		}
	}
	return b
}

func stableSide(s Side) Side {
	s.Alerts = nil
	s.Failed = ""
	s.DraftsForgotten = nil
	return s
}

func sideEqual(a, b Side) bool {
	return a.Sort == b.Sort &&
		a.Searching == b.Searching &&
		a.Search == b.Search &&
		slices.Equal(a.Background, b.Background)
}

func stableChat(ch Chat) Chat {
	ch = withoutOneShots(ch)
	ch.Items = nil
	ch.LastActivity = 0
	ch.delta = false
	ch.omit = 0
	return ch
}

// withoutOneShots 是 ch 去掉一次性事件（Failed、Finished）以后的样子：这一轮没带它的对话照这个留着。
func withoutOneShots(ch Chat) Chat {
	ch.Failed = ""
	ch.Finished = []string{}
	return ch
}

// chatCore 返回剥离一次性事件、条目增量、LastActivity 与 9 个可省略大字段后的副本，
// 供零序列化地对比标量/小字段；Chat 新增字段自动落在此比较范围内，不会漏判。
func chatCore(ch Chat) Chat {
	ch.delta = false
	ch.omit = 0
	ch.Items = nil
	ch.Failed = ""
	ch.Finished = nil
	ch.LastActivity = 0
	ch.Commands = nil
	ch.Composer = nil
	ch.RawUsage = nil
	ch.Tasks = nil
	ch.Todos = nil
	ch.Artifacts = nil
	ch.Swarm = nil
	ch.Prompts = nil
	ch.RawQueued = nil
	return ch
}

// sameSliceHeader 用 O(1) 判断两份只读切片是否同为空或指向完全相同的底层数组区间。
func sameSliceHeader[T any](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

func sameComparableSlice[T comparable](a, b []T) bool {
	return sameSliceHeader(a, b) || slices.Equal(a, b)
}

func sameDeepSlice[T any](a, b []T) bool {
	return sameSliceHeader(a, b) || reflect.DeepEqual(a, b)
}

func sameDeepPtr[T any](a, b *T) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

func sameUsage(a, b *usage.Usage) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if sameSliceHeader(a.Turns, b.Turns) {
		ac, bc := *a, *b
		ac.Turns, bc.Turns = nil, nil
		return reflect.DeepEqual(ac, bc)
	}
	return reflect.DeepEqual(a, b)
}

// diffChat 零序列化地对比上次稳态快照 prev 与本次 cur：
// 剥离 LastActivity（避免每秒无意义整块重发），并将未变化的大字段标记到 omit 掩码中省略编码。
func diffChat(prev, cur Chat) (delta Chat, changed bool) {
	var omit chatOmit
	anyBigChanged := false

	if sameComparableSlice(prev.Commands, cur.Commands) {
		omit |= omitCommands
	} else {
		anyBigChanged = true
	}
	if sameDeepPtr(prev.Composer, cur.Composer) {
		omit |= omitComposer
	} else {
		anyBigChanged = true
	}
	if sameUsage(prev.RawUsage, cur.RawUsage) {
		omit |= omitRawUsage
	} else {
		anyBigChanged = true
	}
	if sameDeepSlice(prev.Tasks, cur.Tasks) {
		omit |= omitTasks
	} else {
		anyBigChanged = true
	}
	if sameComparableSlice(prev.Todos, cur.Todos) {
		omit |= omitTodos
	} else {
		anyBigChanged = true
	}
	if sameDeepSlice(prev.Artifacts, cur.Artifacts) {
		omit |= omitArtifacts
	} else {
		anyBigChanged = true
	}
	if sameDeepPtr(prev.Swarm, cur.Swarm) {
		omit |= omitSwarm
	} else {
		anyBigChanged = true
	}
	if sameDeepSlice(prev.Prompts, cur.Prompts) {
		omit |= omitPrompts
	} else {
		anyBigChanged = true
	}
	if sameDeepSlice(prev.RawQueued, cur.RawQueued) {
		omit |= omitRawQueued
	} else {
		anyBigChanged = true
	}

	coreChanged := !reflect.DeepEqual(chatCore(prev), chatCore(cur))
	if !coreChanged && !anyBigChanged && !hasTransientChat(&cur) {
		return Chat{}, false
	}
	delta = cur
	delta.delta = true
	delta.omit = omit
	return delta, true
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

// ApplyDelta 把一次增量 StateDelta 应用到上一份客户端状态 prev 上，得到最新状态（用于跨端对齐验证与参考实现）。
// 瞬态一次性事件（Alerts、Side.Failed、Chat.Failed、Chat.Finished）在未携带新块时自动清空，
// Chat.Items 会按 ItemsChange（Full 覆盖 / Splice 增量 / Append 流式追加）合并到已有条目列表上，
// Chat 中被省略的大字段沿用 prev 中对应字段的值。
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
		next.Side = resetOneShotSide(next.Side)
	}
	if d.Chat != nil {
		merged := applyChatDelta(prev.Chat, *d.Chat)
		next.Chat = &merged
	} else if next.Chat != nil {
		kept := withoutOneShots(*next.Chat)
		next.Chat = &kept
	}
	next.Background = mergeBackground(prev.Background, d.Background)
	return next
}

func resetOneShotSide(s Side) Side {
	s.Alerts = []Alert{}
	s.Failed = ""
	s.DraftsForgotten = nil
	return s
}

func applyChatDelta(prev *Chat, delta Chat) Chat {
	merged := delta
	omit := delta.omit
	merged.delta = false
	merged.omit = 0
	if prev != nil {
		if omit&omitCommands != 0 {
			merged.Commands = prev.Commands
		}
		if omit&omitComposer != 0 {
			merged.Composer = prev.Composer
		}
		if omit&omitRawUsage != 0 {
			merged.RawUsage = prev.RawUsage
		}
		if omit&omitTasks != 0 {
			merged.Tasks = prev.Tasks
		}
		if omit&omitTodos != 0 {
			merged.Todos = prev.Todos
		}
		if omit&omitArtifacts != 0 {
			merged.Artifacts = prev.Artifacts
		}
		if omit&omitSwarm != 0 {
			merged.Swarm = prev.Swarm
		}
		if omit&omitPrompts != 0 {
			merged.Prompts = prev.Prompts
		}
		if omit&omitRawQueued != 0 {
			merged.RawQueued = prev.RawQueued
		}
		merged.Items = mergeChatItems(prev.Items, delta.Items)
	}
	// 与 state.snapshot（omitempty）经 JSON 反序列化后的零值对齐
	if omit&omitCommands == 0 && len(merged.Commands) == 0 {
		merged.Commands = nil
	}
	if omit&omitRawQueued == 0 && len(merged.RawQueued) == 0 {
		merged.RawQueued = nil
	}
	return merged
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
			out = append(out, applyChatDelta(nil, bg))
			continue
		}
		out[i] = applyChatDelta(&out[i], bg)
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
		if ch.Append != nil {
			if next, err := items.ApplyAppend(current, ch.At, *ch.Append); err == nil {
				current = next
			}
			continue
		}
		at := min(max(ch.At, 0), len(current))
		end := min(at+max(ch.Remove, 0), len(current))
		current = slices.Replace(current, at, end, ch.Items...)
	}
	return []chat.ItemsChange{{Full: true, Items: current}}
}
