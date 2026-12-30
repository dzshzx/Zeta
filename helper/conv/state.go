package conv

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// 每条连接登记的定义总数不得超过接收端的缓存容量。引用帧可能被同一对话的
// 大帧阻塞，期间其他对话的定义仍可先到，因此断线前不能淘汰已登记的定义。
const maxClientStateRefs = 64

type stateRefKey struct {
	field  string
	digest string
}

type clientStateRefs struct {
	sendMu sync.Mutex // 同一连接上的定义帧必须先于引用它的状态帧入队。
	seen   map[stateRefKey]bool
}

// stateRefCache 记录同一客户端连接上已发过的低频静态字段摘要（commands / models），
// 在 opts.StateRefs 开启时避免重开或切换对话重复推送同一份完整列表。
type stateRefCache struct {
	mu       sync.Mutex
	byClient map[int]*clientStateRefs
}

func newStateRefCache() *stateRefCache {
	return &stateRefCache{byClient: map[int]*clientStateRefs{}}
}

type stateRefField struct {
	field  string
	rawVal json.RawMessage
	digest string
}

func (sc *stateRefCache) entryFor(client int) *clientStateRefs {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	entry := sc.byClient[client]
	if entry == nil {
		entry = &clientStateRefs{seen: make(map[stateRefKey]bool)}
		sc.byClient[client] = entry
	}
	return entry
}

func (sc *stateRefCache) sendState(client int, fields map[string]json.RawMessage, send Send) {
	var refs [2]stateRefField
	n := 0
	for _, field := range []string{"commands", "models"} {
		rawVal, ok := fields[field]
		if !ok || !isNonEmptyJSONList(rawVal) {
			continue
		}
		refs[n] = stateRefField{
			field:  field,
			rawVal: rawVal,
			digest: stateFieldDigest(rawVal),
		}
		n++
	}
	if n == 0 {
		send(client, fields)
		return
	}

	entry := sc.entryFor(client)
	entry.sendMu.Lock()
	defer entry.sendMu.Unlock()

	var refDef map[string]json.RawMessage
	for i := range n {
		r := refs[i]
		key := stateRefKey{field: r.field, digest: r.digest}
		known := entry.seen[key]
		if !known && len(entry.seen) >= maxClientStateRefs {
			continue // 容量用尽后，新列表随状态帧直接发送原文。
		}
		digestRaw := raw(r.digest)
		fields[r.field+"_digest"] = digestRaw
		delete(fields, r.field)
		if !known {
			entry.seen[key] = true
			if refDef == nil {
				refDef = map[string]json.RawMessage{
					"type": raw("conv.state"),
				}
			}
			refDef[r.field] = r.rawVal
			refDef[r.field+"_digest"] = digestRaw
		}
	}
	if refDef != nil {
		send(client, refDef)
	}
	send(client, fields)
}

func (sc *stateRefCache) gone(client int) {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	delete(sc.byClient, client)
	sc.mu.Unlock()
}

func isNonEmptyJSONList(v json.RawMessage) bool {
	trimmed := bytes.TrimSpace(v)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) && !bytes.Equal(trimmed, []byte("[]"))
}

func stateFieldDigest(v json.RawMessage) string {
	sum := sha256.Sum256(v)
	return hex.EncodeToString(sum[:8])
}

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
	speed, speedInherited := c.speedView()
	return map[string]json.RawMessage{
		"key":                raw(c.ID),
		"harness":            raw(c.harness),
		"session":            raw(c.session),
		"title":              raw(c.title),
		"preview":            raw(c.preview),
		"cwd":                raw(c.cwd),
		"process":            raw(c.proc != nil),
		"agent_control":      raw(c.agentControlMode()),
		"busy":               raw(c.busy),
		"turn_started_at":    raw(turnStartedAt(c.busy, c.turnStartedAt)),
		"turn_end":           raw(c.turnEnd),
		"status":             raw(statusText(c.status)),
		"status_code":        raw(c.status.Key),
		"status_args":        raw(c.status.Args),
		"blocked":            raw(c.blocked),
		"host_key":           raw(c.hostKey()),
		"loading_history":    raw(c.loadingHistory),
		"earlier":            raw(c.earlier),
		"earlier_loading":    raw(c.earlierLoading),
		"todos":              raw(c.todos()),
		"occupant":           raw(c.occupantView()),
		"tasks":              raw(nonNilSlice(c.tasks.Tasks())),
		"queued":             raw(queued),
		"steering":           raw(c.steeringUUID != ""),
		"prompts":            raw(nonNilSlice(c.prompts)),
		"delegated_prompts":  raw(nonNilSlice(c.delegatedPrompts)),
		"recalled":           raw(recalled),
		"model":              raw(c.model),
		"reported_model":     raw(c.reportedModel),
		"effort":             raw(nilIfEmpty(c.effort)),
		"speed":              raw(speed),
		"speed_inherited":    raw(speedInherited),
		"config_options":     raw(nonNilSlice(c.configOptions)),
		"stop_reason":        raw(c.lastStopReason),
		"agent":              raw(nilIfEmpty(c.agent)),
		"extra_dirs":         raw(nonNilSlice(c.extraDirs)),
		"sandbox":            raw(c.sandbox),
		"artifacts":          raw(c.listArtifacts()),
		"swarm":              raw(c.swarm.view()),
		"agent_tree":         c.agentTree.stateRaw(),
		"mode":               raw(c.modes.view()),
		"allow_all":          raw(c.allowAllView()),
		"commands":           nonNull(c.commands, "null"),
		"models":             nonNull(c.models, "null"),
		"usage":              raw(c.usageView()),
		"last_activity":      raw(publishedActivity(c.lastActivity)),
		"model_from_session": raw(c.resumed() && c.model == nil),
		"next_suggestion":    raw(c.nextSuggestion),
	}
}

func turnStartedAt(busy bool, at int64) int64 {
	if !busy {
		return 0
	}
	return at
}

func publishedActivity(ms int64) int64 { return ms - ms%1000 }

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

type stepPatchUpdate struct {
	Index int              `json:"index"`
	Step  *transcript.Step `json:"step"`
}

type stepPatch struct {
	ID      string             `json:"id"`
	Updates []stepPatchUpdate  `json:"updates,omitempty"`
	Append  []*transcript.Step `json:"append,omitempty"`
}

// itemsMsg 是 conv.items：Full 时 Items 是整份，Append 非空时是单条文本追加，StepPatch 非空时是单个工作组单步变更，否则从 At 起去掉 Remove 项、换成 Items。
type itemsMsg struct {
	Type       string             `json:"type"`
	Conv       string             `json:"conv"`
	Slot       string             `json:"slot,omitempty"`
	Fence      uint64             `json:"fence,omitempty"`
	Full       bool               `json:"full,omitempty"`
	At         int                `json:"at"`
	Remove     int                `json:"remove"`
	Items      []*transcript.Item `json:"items"`
	Append     *itemAppend        `json:"append,omitempty"`
	StepPatch  *stepPatch         `json:"step_patch,omitempty"`
	Epoch      string             `json:"epoch,omitempty"`
	Digest     string             `json:"digest,omitempty"`
	PrevDigest string             `json:"prev_digest,omitempty"`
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

type publishedItems struct {
	items []*transcript.Item
	snaps []publishedSnap
}

func (p *publishedItems) delta(now []*transcript.Item) *itemsMsg {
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
		return nil
	}
	var d *itemsMsg
	remove := len(p.items) - head - tail
	changed := now[head : len(now)-tail]
	if remove == 1 && len(changed) == 1 && changed[0] == p.items[head] {
		d = tryItemAppend(head, p.snaps[head], changed[0])
		if d == nil {
			d = tryStepPatch(head, p.snaps[head], changed[0])
		}
	}
	if d == nil {
		d = &itemsMsg{At: head, Remove: remove, Items: nonNilSlice(changed)}
	}
	p.update(now, head, tail)
	return d
}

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

// usageView 是用量快照：CLI 报了上下文窗口就记进这台主机学到的那份（别的对话、下次进程还没报时用）。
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

func statusText(m locales.Msg) string {
	if m.Key == "" {
		return ""
	}
	return m.String()
}
