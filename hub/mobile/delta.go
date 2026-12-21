package mobile

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"math"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/i18n"
)

type deltaParams struct {
	Since  uint64 `json:"since"`
	Cursor string `json:"cursor,omitempty"`
}

// StateDelta 是方法 state.delta 的结果：
//   - Full 为真时携带完整 State（首次拉取 since=0、游标无效/断层、语言切换或日志超窗时自动回退全量对齐）；
//   - Full 为假时只携带本期间发生变化的顶层块与对话增量，Conversations 中未变化的 9 个大字段经 OptionalField + omitzero 省略；
//   - RemovedConvIDs 列出自上次游标以来从活跃对话表移除的对话编号；
//   - Cursor 是本次读取在 conv.mu 内原子锚定的只读游标，客户端下一次原样传回即可杜绝重复 Append 并保持无状态幂等。
type StateDelta struct {
	Seq              uint64     `json:"seq"`
	BaseSeq          uint64     `json:"base_seq"`
	Full             bool       `json:"full"`
	Cursor           string     `json:"cursor,omitempty"`
	State            *State     `json:"state,omitempty"`
	Devices          *[]Device  `json:"devices,omitempty"`
	DevicesDegraded  bool       `json:"devices_degraded,omitempty"`
	BusySendMode     *string    `json:"busy_send_mode,omitempty"`
	Listed           *string    `json:"listed,omitempty"`
	Backend          *string    `json:"backend,omitempty"`
	Sessions         *[]Session `json:"sessions,omitempty"`
	Problem          *string    `json:"problem,omitempty"`
	ForegroundConvID *string    `json:"foreground_conv_id,omitempty"`
	Conversations    []Chat     `json:"conversations,omitempty"`
	RemovedConvIDs   []string   `json:"removed_conv_ids,omitempty"`
	Side             *Side      `json:"side,omitempty"`
	// AccountsChanged 为真表示自上次交付后账号、中转或订阅额度有过变化，客户端按需同步 accounts 视图。
	AccountsChanged bool `json:"accounts_changed,omitempty"`
}

type convCursor struct {
	Gen            uint64 `json:"g,omitempty"`
	Meta           uint64 `json:"m,omitempty"`
	ConnProb       uint64 `json:"p,omitempty"`
	ItemSeq        uint64 `json:"i,omitempty"`
	RecordSteps    uint64 `json:"rs,omitempty"`
	Core           uint64 `json:"c,omitempty"`
	Conn           uint64 `json:"n,omitempty"`
	Cmd            uint64 `json:"cm,omitempty"`
	Usage          uint64 `json:"u,omitempty"`
	Tasks          uint64 `json:"tk,omitempty"`
	Todos          uint64 `json:"td,omitempty"`
	Art            uint64 `json:"ar,omitempty"`
	Swarm          uint64 `json:"sw,omitempty"`
	AgentTree      uint64 `json:"at,omitempty"`
	TaskOutput     uint64 `json:"to,omitempty"`
	Subagent       uint64 `json:"sa,omitempty"`
	SwarmBoard     uint64 `json:"sb,omitempty"`
	AgentTreeBoard uint64 `json:"ab,omitempty"`
	Workflow       uint64 `json:"wf,omitempty"`
	Prompts        uint64 `json:"pr,omitempty"`
	Queued         uint64 `json:"q,omitempty"`
	Comp           uint64 `json:"cp,omitempty"`
}

type fgActiveSnap struct {
	Session        string `json:"s,omitempty"`
	Wait           bool   `json:"w,omitempty"`
	Pending        int    `json:"p,omitempty"`
	PendingSummary string `json:"ps,omitempty"`
	Busy           bool   `json:"b,omitempty"`
	Tasks          int    `json:"t,omitempty"`
	Swarm          string `json:"sw,omitempty"`
	SwarmDetail    string `json:"sd,omitempty"`
}

type deltaCursor struct {
	Seq       uint64                `json:"s"`
	Locale    string                `json:"l"`
	FGID      string                `json:"f,omitempty"`
	FGActive  fgActiveSnap          `json:"fa,omitzero"`
	Hub       hub.StateRevs         `json:"h"`
	BusySend  uint64                `json:"bs,omitempty"`
	Tomb      uint64                `json:"tb,omitempty"`
	Side      uint64                `json:"sd,omitempty"`
	Acct      uint64                `json:"ac,omitempty"`
	Quota     uint64                `json:"qt,omitempty"`
	DraftsRow uint64                `json:"dr,omitempty"`
	Convs     map[string]convCursor `json:"cv,omitempty"`
}

func encodeCursor(cur deltaCursor) string {
	b, err := json.Marshal(cur)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw string) (deltaCursor, bool) {
	if raw == "" {
		return deltaCursor{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return deltaCursor{}, false
	}
	var cur deltaCursor
	if err := json.Unmarshal(b, &cur); err != nil {
		return deltaCursor{}, false
	}
	return cur, true
}

func (c *Core) stateDelta(since uint64, rawCursor string) StateDelta {
	h := c.hub
	seq := c.seq.Load()
	locale := i18n.Locale()
	fgID := h.ForegroundID()
	hubRevs := h.StateRevs()
	tombHead := h.TombstoneHead()
	sideHead := c.sidebar.headSeq()
	acctSeq := c.accountsSeqValue()
	quotaSeq := h.QuotaSeq()
	busySend := c.busySendRev
	draftsRow := c.draftsRowRev

	curSess, curLocal := c.currentActiveSource()
	var fgActive fgActiveSnap
	if curLocal.Waiting || curLocal.PendingCount > 0 || curLocal.Busy || curLocal.Tasks > 0 || curLocal.SwarmAlertKind != "" {
		fgActive = fgActiveSnap{
			Session:        curSess.ID,
			Wait:           curLocal.Waiting,
			Pending:        curLocal.PendingCount,
			PendingSummary: curLocal.PendingSummary,
			Busy:           curLocal.Busy,
			Tasks:          curLocal.Tasks,
			Swarm:          curLocal.SwarmAlertKind,
			SwarmDetail:    curLocal.SwarmAlertDetail,
		}
	}
	nextCur := deltaCursor{
		Seq:       seq,
		Locale:    locale,
		FGID:      fgID,
		FGActive:  fgActive,
		Hub:       hubRevs,
		BusySend:  busySend,
		Tomb:      tombHead,
		Side:      sideHead,
		Acct:      acctSeq,
		Quota:     quotaSeq,
		DraftsRow: draftsRow,
	}

	prevCur, cursorOK := decodeCursor(rawCursor)
	var removed []string
	canIncremental := since > 0 && since <= seq && cursorOK && prevCur.Seq == since && prevCur.Locale == locale && c.sidebar.canRead(prevCur.Side)
	if canIncremental {
		var tombOK bool
		removed, _, tombOK = h.RemovedConvsSince(prevCur.Tomb)
		if !tombOK {
			canIncremental = false
		}
	}

	convs := h.Convs()
	if len(convs) > 0 {
		nextCur.Convs = make(map[string]convCursor, len(convs))
	}

	if !canIncremental {
		st := c.buildFullState(seq, fgID, convs, locale, nextCur.Convs, curSess, curLocal)
		return StateDelta{
			Seq:     seq,
			BaseSeq: since,
			Full:    true,
			Cursor:  encodeCursor(nextCur),
			State:   &st,
		}
	}

	d := StateDelta{
		Seq:     seq,
		BaseSeq: since,
	}
	c.fillTopLevelDelta(&d, prevCur, nextCur, removed, locale, curSess, curLocal)

	env := deltaEnvFlags{
		devices:  hubRevs.Devices != prevCur.Hub.Devices,
		models:   hubRevs.Models != prevCur.Hub.Models,
		accounts: acctSeq != prevCur.Acct,
	}
	for _, ch := range convs {
		if patch, changed := c.diffConversation(ch, fgID, prevCur, nextCur.Convs, env, locale); changed {
			d.Conversations = append(d.Conversations, patch)
		}
	}
	if d.Side == nil && fgActiveChanged(prevCur, nextCur) {
		side := c.sideSince(prevCur.Side, false, curSess, curLocal)
		d.Side = &side
	}

	d.Cursor = encodeCursor(nextCur)
	return d
}

func fgActiveChanged(prev, next deltaCursor) bool {
	return prev.FGActive != next.FGActive
}

type deltaEnvFlags struct {
	devices  bool
	models   bool
	accounts bool
}

func (e deltaEnvFlags) any() bool {
	return e.devices || e.models || e.accounts
}

func (c *Core) fillTopLevelDelta(d *StateDelta, prev, next deltaCursor, removed []string, locale string, curSess hostlink.Session, curLocal hub.Local) {
	h := c.hub
	if next.Hub.Devices != prev.Hub.Devices {
		devices := c.buildDevices()
		d.Devices = &devices
		d.DevicesDegraded = h.Settings().LoadError() != nil
	}
	if next.BusySend != prev.BusySend {
		mode := string(h.Settings().BusySendMode())
		d.BusySendMode = &mode
	}
	if next.Hub.Listed != prev.Hub.Listed {
		listed := ""
		if !h.AllHosts() {
			listed = h.Backend()
		}
		d.Listed = &listed
	}
	if next.Hub.Backend != prev.Hub.Backend {
		backend := h.Backend()
		d.Backend = &backend
	}
	if next.Hub.Sessions != prev.Hub.Sessions || next.DraftsRow != prev.DraftsRow {
		sessions := c.buildSessions(locale)
		d.Sessions = &sessions
	}
	if next.Hub.Problem != prev.Hub.Problem {
		problem := h.Problem()
		d.Problem = &problem
	}
	if next.Hub.Foreground != prev.Hub.Foreground || next.FGID != prev.FGID {
		fg := next.FGID
		d.ForegroundConvID = &fg
	}
	if next.Hub.Side != prev.Hub.Side || c.sidebar.hasSince(prev.Side) {
		side := c.sideSince(prev.Side, false, curSess, curLocal)
		d.Side = &side
	}
	if len(removed) > 0 {
		d.RemovedConvIDs = removed
	}
	if next.Acct != prev.Acct || next.Quota != prev.Quota {
		d.AccountsChanged = true
	}
}

func (c *Core) diffConversation(ch *hub.Chat, fgID string, prevCur deltaCursor, nextConvs map[string]convCursor, env deltaEnvFlags, locale string) (Chat, bool) {
	prevCC, existed := prevCur.Convs[ch.ConvID]
	isFG := ch.ConvID == fgID
	wasFG := existed && ch.ConvID == prevCur.FGID
	connProb := c.hub.ConvProblemRev(ch.Backend)

	var curGen uint64
	if ch.Conv != nil {
		curGen = ch.Conv.Gen()
	}

	if !existed || prevCC.Gen != curGen {
		if ch.Conv == nil {
			nextConvs[ch.ConvID] = convCursor{Meta: ch.MetaRev, ConnProb: connProb}
			if existed && prevCC.Gen != 0 && (ch.Parked || ch.Opening) {
				return c.buildChat(ch, isFG, nil, chatFieldMask{}, false, locale), true
			}
			return c.buildChat(ch, isFG, nil, allChatFields, true, locale), true
		}
		u := ch.Conv.ReadSinceIn(0, 0, true, locale)
		nextConvs[ch.ConvID] = convCursorFromUpdate(curGen, ch.MetaRev, connProb, u)
		return c.buildChat(ch, isFG, &u, allChatFields, true, locale), true
	}

	if ch.Conv == nil {
		nextConvs[ch.ConvID] = convCursor{Meta: ch.MetaRev, ConnProb: connProb}
		if ch.MetaRev != prevCC.Meta || connProb != prevCC.ConnProb || env.devices {
			return c.buildChat(ch, isFG, nil, chatFieldMask{}, false, locale), true
		}
		return Chat{}, false
	}

	if !env.any() && isFG == wasFG && ch.MetaRev == prevCC.Meta && connProb == prevCC.ConnProb {
		revs, itemSeq, _ := ch.Conv.Versions()
		if cc := convCursorFromRevs(curGen, ch.MetaRev, connProb, revs, itemSeq); cc == prevCC {
			nextConvs[ch.ConvID] = cc
			return Chat{}, false
		}
	}

	u := ch.Conv.ReadSinceIn(prevCC.ItemSeq, math.MaxUint64, false, locale)
	nextConvs[ch.ConvID] = convCursorFromUpdate(curGen, ch.MetaRev, connProb, u)

	mask := convFieldMask(ch, prevCC, u, isFG, wasFG, env)
	coreChanged := u.Revs.Core != prevCC.Core ||
		u.Revs.Connected != prevCC.Conn ||
		u.Revs.TaskOutput != prevCC.TaskOutput ||
		u.Revs.Subagent != prevCC.Subagent ||
		u.Revs.SwarmBoard != prevCC.SwarmBoard ||
		u.Revs.AgentTreeBoard != prevCC.AgentTreeBoard ||
		u.Revs.Workflow != prevCC.Workflow ||
		ch.MetaRev != prevCC.Meta ||
		connProb != prevCC.ConnProb ||
		env.devices
	if coreChanged || mask.any() || len(u.Items) > 0 {
		return c.buildChat(ch, isFG, &u, mask, false, locale), true
	}
	return Chat{}, false
}

func convFieldMask(ch *hub.Chat, prevCC convCursor, u chat.Update, isFG, wasFG bool, env deltaEnvFlags) chatFieldMask {
	composerDirty := u.Revs.Composer != prevCC.Comp ||
		u.Revs.Usage != prevCC.Usage ||
		u.Revs.Queued != prevCC.Queued ||
		u.Revs.Connected != prevCC.Conn ||
		ch.MetaRev != prevCC.Meta ||
		env.models ||
		env.accounts
	return chatFieldMask{
		commands:      u.Revs.Commands != prevCC.Cmd,
		tasks:         u.Revs.Tasks != prevCC.Tasks,
		todos:         u.Revs.Todos != prevCC.Todos,
		artifacts:     u.Revs.Artifacts != prevCC.Art,
		swarm:         u.Revs.Swarm != prevCC.Swarm,
		agentTree:     u.Revs.AgentTree != prevCC.AgentTree || (u.Revs.Swarm != prevCC.Swarm && u.State.AgentTree != nil),
		crews:         u.Revs.Tasks != prevCC.Tasks || u.Revs.Swarm != prevCC.Swarm || u.Revs.AgentTree != prevCC.AgentTree,
		recordSteps:   u.Revs.RecordSteps != prevCC.RecordSteps,
		prompts:       u.Revs.Prompts != prevCC.Prompts,
		rawQueued:     u.Revs.Queued != prevCC.Queued,
		composer:      (isFG != wasFG) || (isFG && composerDirty),
		configOptions: u.Revs.Composer != prevCC.Comp,
	}
}

func convCursorFromUpdate(gen, meta, connProb uint64, u chat.Update) convCursor {
	return convCursorFromRevs(gen, meta, connProb, u.Revs, u.ItemSeq)
}

func convCursorFromRevs(gen, meta, connProb uint64, r chat.Revs, itemSeq uint64) convCursor {
	return convCursor{
		Gen:            gen,
		Meta:           meta,
		ConnProb:       connProb,
		ItemSeq:        itemSeq,
		RecordSteps:    r.RecordSteps,
		Core:           r.Core,
		Conn:           r.Connected,
		Cmd:            r.Commands,
		Usage:          r.Usage,
		Tasks:          r.Tasks,
		Todos:          r.Todos,
		Art:            r.Artifacts,
		Swarm:          r.Swarm,
		AgentTree:      r.AgentTree,
		TaskOutput:     r.TaskOutput,
		Subagent:       r.Subagent,
		SwarmBoard:     r.SwarmBoard,
		AgentTreeBoard: r.AgentTreeBoard,
		Workflow:       r.Workflow,
		Prompts:        r.Prompts,
		Queued:         r.Queued,
		Comp:           r.Composer,
	}
}

func (c *Core) buildFullState(seq uint64, fgID string, convs []*hub.Chat, locale string, cursors map[string]convCursor, curSess hostlink.Session, curLocal hub.Local) State {
	h := c.hub
	st := State{
		Seq:              seq,
		BusySendMode:     string(h.Settings().BusySendMode()),
		Backend:          h.Backend(),
		Problem:          h.Problem(),
		Devices:          c.buildDevices(),
		DevicesDegraded:  h.Settings().LoadError() != nil,
		Sessions:         c.buildSessions(locale),
		ForegroundConvID: fgID,
		Conversations:    make([]Chat, 0, len(convs)),
		Side:             c.sideSince(0, true, curSess, curLocal),
	}
	if !h.AllHosts() {
		st.Listed = h.Backend()
	}
	for _, ch := range convs {
		isFG := ch.ConvID == fgID
		connProb := h.ConvProblemRev(ch.Backend)
		if ch.Conv == nil {
			if cursors != nil {
				cursors[ch.ConvID] = convCursor{Meta: ch.MetaRev, ConnProb: connProb}
			}
			mask := allChatFields
			if ch.Parked {
				mask = chatFieldMask{}
			}
			st.Conversations = append(st.Conversations, c.buildChat(ch, isFG, nil, mask, true, locale))
			continue
		}
		u := ch.Conv.ReadSinceIn(0, 0, true, locale)
		if cursors != nil {
			cursors[ch.ConvID] = convCursorFromUpdate(ch.Conv.Gen(), ch.MetaRev, connProb, u)
		}
		st.Conversations = append(st.Conversations, c.buildChat(ch, isFG, &u, allChatFields, true, locale))
	}
	return st
}

// ApplyDelta 把一次增量 StateDelta 应用到上一份客户端状态 prev 上，得到最新状态（用于跨端对齐验证与参考实现）。
// 瞬态一次性事件（Side.Failed、Side.DraftsForgotten）在未携带新块时自动清空，
// Chat.Items 按 ItemsChange（Full 覆盖 / Splice 增量 / Append 流式追加）合并到已有条目列表上，
// Chat 中被省略的 OptionalField 沿用 prev 中对应字段的值，RemovedConvIDs 中的对话从集合中移除。
func ApplyDelta(prev State, d StateDelta) State {
	if d.Full && d.State != nil {
		return applyFullStateSnapshot(prev, *d.State)
	}
	next := prev
	next.Seq = d.Seq
	if d.Devices != nil {
		next.Devices = slices.Clone(*d.Devices)
		next.DevicesDegraded = d.DevicesDegraded
	}
	if d.BusySendMode != nil {
		next.BusySendMode = *d.BusySendMode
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
	if d.ForegroundConvID != nil {
		next.ForegroundConvID = *d.ForegroundConvID
	}
	if d.Side != nil {
		next.Side = *d.Side
	} else {
		next.Side = resetOneShotSide(next.Side)
	}
	next.Conversations = mergeConversations(prev.Conversations, d.Conversations, d.RemovedConvIDs)
	return next
}

func resetOneShotSide(s Side) Side {
	s.Failed = ""
	s.DraftsForgotten = nil
	return s
}

func applyOptional[T any](dst *OptionalField[T], prev OptionalField[T]) {
	if !dst.Set {
		*dst = prev
	}
}

func applyFullStateSnapshot(prev, full State) State {
	if len(prev.Conversations) == 0 || len(full.Conversations) == 0 {
		return full
	}
	full.Conversations = slices.Clone(full.Conversations)
	for i := range full.Conversations {
		ch := &full.Conversations[i]
		old := prev.ConvByID(ch.ConvID)
		if old == nil {
			continue
		}
		if ch.Parked {
			copyOmittedChatFields(ch, old)
		}
		if len(ch.Items) == 0 && (ch.Parked || ch.Opening) && len(old.Items) > 0 {
			ch.Items = slices.Clone(old.Items)
		}
	}
	return full
}

func copyOmittedChatFields(dst, prev *Chat) {
	applyOptional(&dst.Commands, prev.Commands)
	applyOptional(&dst.Composer, prev.Composer)
	applyOptional(&dst.ConfigOptions, prev.ConfigOptions)
	if dst.Background == nil && !dst.Tasks.Set {
		dst.ActiveTasks = prev.ActiveTasks
		if prev.Background != nil {
			bg := *prev.Background
			dst.Background = &bg
		}
	}
	applyOptional(&dst.Tasks, prev.Tasks)
	applyOptional(&dst.Todos, prev.Todos)
	applyOptional(&dst.Artifacts, prev.Artifacts)
	applyOptional(&dst.Swarm, prev.Swarm)
	applyOptional(&dst.AgentTree, prev.AgentTree)
	applyOptional(&dst.Workflows, prev.Workflows)
	applyOptional(&dst.SwarmCrew, prev.SwarmCrew)
	applyOptional(&dst.CrewRecords, prev.CrewRecords)
	applyOptional(&dst.Prompts, prev.Prompts)
	applyOptional(&dst.RawQueued, prev.RawQueued)
}

func applyChatDelta(prev *Chat, delta Chat) Chat {
	merged := delta
	if prev != nil {
		copyOmittedChatFields(&merged, prev)
		merged.Items = mergeChatItems(prev.Items, delta.Items)
	}
	return merged
}

func mergeConversations(prev, delta []Chat, removed []string) []Chat {
	out := make([]Chat, 0, len(prev)+len(delta))
	for _, p := range prev {
		if slices.Contains(removed, p.ConvID) {
			continue
		}
		out = append(out, p)
	}
	for _, patch := range delta {
		i := slices.IndexFunc(out, func(x Chat) bool { return x.ConvID == patch.ConvID })
		if i < 0 {
			out = append(out, applyChatDelta(nil, patch))
			continue
		}
		out[i] = applyChatDelta(&out[i], patch)
	}
	slices.SortFunc(out, func(a, b Chat) int { return cmp.Compare(a.ConvID, b.ConvID) })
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
		if ch.StepPatch != nil {
			if next, err := items.ApplyStepPatch(current, ch.At, *ch.StepPatch); err == nil {
				current = next
			}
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
