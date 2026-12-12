package conv

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// stateFields 是 conv.state 的各个字段（见 docs/core.md）。每个字段都写出来，变成零值时客户端也收得到。
func (c *Conversation) stateFields() map[string]json.RawMessage {
	queued := make([]messageView, len(c.queued))
	for i, m := range c.queued {
		queued[i] = m.queuedView(c.canCancelQueued(m))
	}
	var recalled *messageView
	if c.recalled != nil {
		v := c.recalled.view()
		recalled = &v
	}
	return map[string]json.RawMessage{
		"key":             raw(c.ID),
		"harness":         raw(c.harness),
		"session":         raw(c.session),
		"title":           raw(c.title),
		"cwd":             raw(c.cwd),
		"process":         raw(c.proc != nil),
		"busy":            raw(c.busy),
		"turn_started_at": raw(turnStartedAt(c.busy, c.turnStartedAt)),
		"status":          raw(statusText(c.status)),
		"status_code":     raw(c.status.Key),
		"status_args":     raw(c.status.Args),
		"blocked":         raw(c.blocked),
		"host_key":        raw(c.hostKey()),
		"loading_history": raw(c.loadingHistory),
		"earlier":         raw(c.earlier),
		"earlier_loading": raw(c.earlierLoading),
		"todos":           raw(todosOf(c.todoSeed, c.r.Items)),
		"occupant":        raw(c.occupantView()),
		"tasks":           raw(nonNilSlice(c.tasks.Tasks())),
		"queued":          raw(queued),
		"steering":        raw(c.steeringUUID != ""),
		"prompts":         raw(nonNilSlice(c.prompts)),
		"recalled":        raw(recalled),
		"model":           raw(c.model),
		"reported_model":  raw(c.reportedModel),
		"effort":          raw(nilIfEmpty(c.effort)),
		"ultracode":       raw(c.ultracodeView()),
		"speed":           raw(c.speedView()),
		"agent":           raw(nilIfEmpty(c.agent)),
		"extra_dirs":      raw(nonNilSlice(c.extraDirs)),
		"sandbox":         raw(c.sandbox),
		"artifacts":       raw(c.listArtifacts()),
		"swarm":           raw(c.swarm.view()),
		"agent_tree":      c.agentTree.stateRaw(),
		"mode":            raw(c.modes.view()),
		"allow_all":       raw(c.allowAllView()),
		"commands":        nonNull(c.commands, "null"),
		"models":          nonNull(c.models, "null"),
		"usage":           raw(c.usageView()),
		"can_rewind":      raw(c.canRewind()),

		"rewinding":          raw(c.rewind != nil),
		"last_activity":      raw(publishedActivity(c.lastActivity)),
		"model_from_session": raw(c.resumed() && c.model == nil),
	}
}

// turnStartedAt 是推出去的 turn_started_at：在忙时是本轮开始的主机时刻，闲着或不知道时为 0。
// 中枢拿它和执行树根节点的开始时刻（同一台主机的时钟）比，判断哪些子代理是本轮派出的。
func turnStartedAt(busy bool, at int64) int64 {
	if !busy {
		return 0
	}
	return at
}

// publishedActivity 是推出去的 last_activity：取整到秒。流式回答时每批输出都更新最近活动的时刻，
// 客户端只拿它算「已等待 N 秒」，取整以后最多每秒多推一次，不是每批输出都推。
func publishedActivity(ms int64) int64 { return ms - ms%1000 }

// nilIfEmpty：没选的（空串）编成 null，和 model 一样。
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nonNull(v json.RawMessage, empty string) json.RawMessage {
	if len(v) == 0 {
		return json.RawMessage(empty)
	}
	return v
}

// messageView 是排队的、撤回的消息在 conv.state 里的样子。
type messageView struct {
	UUID      string   `json:"uuid"`
	Text      string   `json:"text"`
	Images    []Image  `json:"images"`
	Files     []string `json:"files"`
	WaitMode  string   `json:"wait_mode,omitempty"`
	CanCancel *bool    `json:"can_cancel,omitempty"`
}

// itemAppend 是单条流式文本/思考的追加增量：把下标 At 的条目（核对 ID）的 Text 追加 Text；
// StepID 非空时追加到该工作组对应思考步骤的 Text。
type itemAppend struct {
	ID     string `json:"id"`
	StepID string `json:"step_id,omitempty"`
	Text   string `json:"text"`
}

// stepPatchUpdate 描述工作组里一个已有下标位置的单步变更。
type stepPatchUpdate struct {
	Index int              `json:"index"`
	Step  *transcript.Step `json:"step"`
}

// stepPatch 描述单个工作组条目的增量变更：修改若干已有下标步骤与/或尾部追加新步骤。
type stepPatch struct {
	ID      string             `json:"id"`
	Updates []stepPatchUpdate  `json:"updates,omitempty"`
	Append  []*transcript.Step `json:"append,omitempty"`
}

// itemsMsg 是 conv.items：Full 时 Items 是整份，Append 非空时是单条文本追加，StepPatch 非空时是单个工作组单步变更，否则从 At 起去掉 Remove 项、换成 Items。
type itemsMsg struct {
	Type      string             `json:"type"`
	Conv      string             `json:"conv"`
	Full      bool               `json:"full,omitempty"`
	At        int                `json:"at"`
	Remove    int                `json:"remove"`
	Items     []*transcript.Item `json:"items"`
	Append    *itemAppend        `json:"append,omitempty"`
	StepPatch *stepPatch         `json:"step_patch,omitempty"`
}

type publishedSnap struct {
	rev        int
	appendRev  int
	kind       transcript.Kind
	id         string
	text       string
	stepsLen   int
	lastStep   *transcript.Step
	lastStepID string
	lastText   string
	stepPtrs   []*transcript.Step
	stepRevs   []int
}

func snapOf(it *transcript.Item) publishedSnap {
	s := publishedSnap{
		rev:       it.Rev(),
		appendRev: it.AppendRev(),
		kind:      it.Kind,
		id:        it.ID,
		text:      it.Text,
		stepsLen:  len(it.Steps),
	}
	if n := len(it.Steps); n > 0 {
		last := it.Steps[n-1]
		s.lastStep = last
		s.lastStepID = last.ID
		s.lastText = last.Text
		s.stepPtrs = make([]*transcript.Step, n)
		s.stepRevs = make([]int, n)
		for i, st := range it.Steps {
			s.stepPtrs[i] = st
			s.stepRevs[i] = st.Rev()
		}
	}
	return s
}

func tryItemAppend(idx int, prev publishedSnap, it *transcript.Item) *itemsMsg {
	revDelta := it.Rev() - prev.rev
	if revDelta <= 0 || revDelta != it.AppendRev()-prev.appendRev {
		return nil
	}
	if it.Kind != prev.kind || it.ID != prev.id {
		return nil
	}
	switch it.Kind {
	case transcript.KindAnswer, transcript.KindThought:
		if len(it.Text) <= len(prev.text) || !strings.HasPrefix(it.Text, prev.text) {
			return nil
		}
		return &itemsMsg{
			At:     idx,
			Items:  []*transcript.Item{},
			Append: &itemAppend{ID: it.ID, Text: it.Text[len(prev.text):]},
		}
	case transcript.KindWork:
		if len(it.Steps) != prev.stepsLen || len(it.Steps) == 0 {
			return nil
		}
		last := it.Steps[len(it.Steps)-1]
		if last != prev.lastStep || last.Kind != transcript.StepThinking || last.ID != prev.lastStepID {
			return nil
		}
		if len(last.Text) <= len(prev.lastText) || !strings.HasPrefix(last.Text, prev.lastText) {
			return nil
		}
		return &itemsMsg{
			At:     idx,
			Items:  []*transcript.Item{},
			Append: &itemAppend{ID: it.ID, StepID: last.ID, Text: last.Text[len(prev.lastText):]},
		}
	}
	return nil
}

func tryStepPatch(idx int, prev publishedSnap, it *transcript.Item) *itemsMsg {
	if it.Kind != transcript.KindWork || prev.kind != transcript.KindWork || it.ID != prev.id {
		return nil
	}
	prevLen, curLen := len(prev.stepPtrs), len(it.Steps)
	if prevLen == 0 || curLen < prevLen {
		return nil
	}
	for i := range prevLen {
		if it.Steps[i] != prev.stepPtrs[i] {
			return nil
		}
	}
	var updates []stepPatchUpdate
	for i := range prevLen {
		if it.Steps[i].Rev() != prev.stepRevs[i] {
			updates = append(updates, stepPatchUpdate{Index: i, Step: it.Steps[i]})
		}
	}
	var appended []*transcript.Step
	if curLen > prevLen {
		appended = slices.Clone(it.Steps[prevLen:])
	}
	total := len(updates) + len(appended)
	if total == 0 || total >= curLen {
		return nil
	}
	return &itemsMsg{
		At:        idx,
		Items:     []*transcript.Item{},
		StepPatch: &stepPatch{ID: it.ID, Updates: updates, Append: appended},
	}
}

func itemsMsgFor(opts Options, d *itemsMsg) *itemsMsg {
	if !opts.ImageRefs && !opts.LeanSteps {
		return d
	}
	copied := *d
	copied.Items = itemsFor(opts, d.Items)
	return &copied
}

func stepPatchFor(opts Options, sp *itemsMsg) *itemsMsg {
	if !opts.ImageRefs && !opts.LeanSteps {
		return sp
	}
	patch := &stepPatch{ID: sp.StepPatch.ID}
	if len(sp.StepPatch.Updates) > 0 {
		patch.Updates = make([]stepPatchUpdate, len(sp.StepPatch.Updates))
		for i, u := range sp.StepPatch.Updates {
			patch.Updates[i] = stepPatchUpdate{Index: u.Index, Step: transcript.LeanStepWith(u.Step, opts.ImageRefs, opts.LeanSteps)}
		}
	}
	if len(sp.StepPatch.Append) > 0 {
		patch.Append = make([]*transcript.Step, len(sp.StepPatch.Append))
		for i, s := range sp.StepPatch.Append {
			patch.Append[i] = transcript.LeanStepWith(s, opts.ImageRefs, opts.LeanSteps)
		}
	}
	copied := *sp
	copied.StepPatch = patch
	return &copied
}

// publishedItems 记着上次推出去的条目（哪一项、改到第几次与文本快照），下次只推变了的那一段、流式追加增量或单步增量。
type publishedItems struct {
	items []*transcript.Item
	snaps []publishedSnap
}

// delta 是从上次推出去的到 now 的一次替换：前后都没变的部分不动，中间这段换掉。没变时为 nil。
// 当本次变更完全等价于单条条目的纯流式文本追加时，第二个返回值给出极小的追加增量；
// 当本次变更属于已有工作组的单步更新/尾部追加时，第三个返回值给出 step_patch 增量。
func (p *publishedItems) delta(now []*transcript.Item) (splice, appendOnly, stepPatchMsg *itemsMsg) {
	same := func(i, j int) bool { return now[i] == p.items[j] && now[i].Rev() == p.snaps[j].rev }
	head := 0
	for head < len(now) && head < len(p.items) && same(head, head) {
		head++
	}
	tail := 0
	for tail < len(now)-head && tail < len(p.items)-head && same(len(now)-1-tail, len(p.items)-1-tail) {
		tail++
	}
	if head == len(now) && head == len(p.items) {
		return nil, nil, nil
	}
	remove := len(p.items) - head - tail
	changed := now[head : len(now)-tail]
	if remove == 1 && len(changed) == 1 && changed[0] == p.items[head] {
		appendOnly = tryItemAppend(head, p.snaps[head], changed[0])
		stepPatchMsg = tryStepPatch(head, p.snaps[head], changed[0])
	}
	d := &itemsMsg{At: head, Remove: remove, Items: nonNilSlice(changed)}
	p.update(now, head, tail)
	return d, appendOnly, stepPatchMsg
}

// update 只重算变更区间 [head : len(now)-tail] 的快照，复用途中已确认未变的前后缀区间。
func (p *publishedItems) update(now []*transcript.Item, head, tail int) {
	oldLen, newLen := len(p.items), len(now)
	if cap(p.items) < newLen || cap(p.snaps) < newLen {
		items := make([]*transcript.Item, newLen)
		copy(items, p.items[:head])
		if tail > 0 {
			copy(items[newLen-tail:], p.items[oldLen-tail:])
		}
		p.items = items
		snaps := make([]publishedSnap, newLen)
		copy(snaps, p.snaps[:head])
		if tail > 0 {
			copy(snaps[newLen-tail:], p.snaps[oldLen-tail:])
		}
		p.snaps = snaps
	} else {
		if newLen > oldLen {
			p.items = p.items[:newLen]
			p.snaps = p.snaps[:newLen]
		}
		if tail > 0 && newLen != oldLen {
			copy(p.items[newLen-tail:], p.items[oldLen-tail:oldLen])
			copy(p.snaps[newLen-tail:], p.snaps[oldLen-tail:oldLen])
		}
		if newLen < oldLen {
			clear(p.items[newLen:oldLen])
			clear(p.snaps[newLen:oldLen])
			p.items = p.items[:newLen]
			p.snaps = p.snaps[:newLen]
		}
	}
	for i := head; i < newLen-tail; i++ {
		p.items[i] = now[i]
		p.snaps[i] = snapOf(now[i])
	}
}

// usageView 是用量快照：Claude Code 报了上下文窗口就记进这台主机学到的那份（别的对话、下次进程还没报时用）。
func (c *Conversation) usageView() usage.Usage {
	if c.deps.Store.Windows != nil {
		if model, window, ok := c.usage.LearnedWindow(); ok {
			_ = c.deps.Store.Windows.LearnFor(c.harness, model, window)
		}
	}
	return c.usage.SnapshotFor(c.deps.Store.Windows, c.harness)
}

// hostKey 是接着的托管进程的标识（host-run 的 --key，托管目录 ~/.cache/<ZETA_NAME>/hosts/<key>）；没接着进程时为空。
// 客户端拿它找进程（比如看新挂上的共享文件夹进程看不看得到）。
func (c *Conversation) hostKey() string {
	if c.proc == nil {
		return ""
	}
	return c.proc.link.Key()
}

// statusText 是 conv.state 的 status：源语言的那句，给不认 status_code 的旧客户端；没有时为空。
func statusText(m locales.Msg) string {
	if m.Key == "" {
		return ""
	}
	return m.String()
}
