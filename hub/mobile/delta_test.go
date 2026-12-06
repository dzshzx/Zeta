package mobile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func setupDeltaCore(t *testing.T) (*Core, *hubtest.Devices, chan struct{}, string) {
	t.Helper()
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", call.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[OKReply](t, c, "add", map[string]string{"token": p.Token})
	st := call[State](t, c, "state", nil)
	return c, d, changed, st.Devices[0].ID
}

func waitModelCatalogReady(t *testing.T, c *Core, changed chan struct{}) {
	t.Helper()
	until(t, c, changed, func() bool {
		return !c.hub.ModelsPending()
	})
}

// waitHarnessesFetched 等设备 id 的对话连接问到核心的工具描述、存进中枢（连上后另起一路取，晚到时设备块会跟着变）。
func waitHarnessesFetched(t *testing.T, c *Core, changed chan struct{}, id string) {
	t.Helper()
	builtin := &hub.BuiltinHarnesses()[0]
	until(t, c, changed, func() bool { return &c.hub.Harnesses(id)[0] != builtin })
}

func assertEmptyDeltaJSON(t *testing.T, c *Core, seq uint64) {
	t.Helper()
	raw := c.Call("state.delta", mustJSON(map[string]any{"since": seq}))
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal empty delta: %v", err)
	}
	if len(obj) != 3 || obj["full"] != false {
		t.Fatalf("empty delta should only have seq/base_seq/full, got %s", raw)
	}
	var d StateDelta
	_ = json.Unmarshal(raw, &d)
	if d.Seq != seq || d.BaseSeq != seq {
		t.Fatalf("empty delta seq mismatch: %+v (want %d)", d, seq)
	}
}

func TestStateDeltaEmptyAndSingleBlockUpdates(t *testing.T) {
	c, d, _ := newWatchedCore(t)

	// since=0 回退全量
	d0 := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !d0.Full || d0.State == nil || d0.Seq == 0 || d0.State.Seq != d0.Seq {
		t.Fatalf("since=0 delta = %+v", d0)
	}
	cur := ApplyDelta(State{}, d0)
	assertEmptyDeltaJSON(t, c, cur.Seq)

	// 添加设备：仅下发 devices/listed/backend
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[OKReply](t, c, "add", map[string]string{"token": p.Token})
	dAdd := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dAdd.Full || dAdd.Seq <= cur.Seq || dAdd.BaseSeq != cur.Seq {
		t.Fatalf("add delta header = %+v", dAdd)
	}
	if dAdd.Devices == nil || dAdd.Listed == nil || dAdd.Backend == nil ||
		dAdd.Sessions != nil || dAdd.Side != nil || dAdd.Chat != nil || dAdd.Problem != nil {
		t.Fatalf("unexpected blocks in add delta: %+v", dAdd)
	}
	cur = ApplyDelta(cur, dAdd)
	id := cur.Devices[0].ID

	// 仅改会话列表：只发 sessions
	d.Push(id, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{ID: "s1", Title: "第一条", Cwd: "/home/me/app", Updated: 100}},
	})
	c.Do(func() {})
	dSess := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dSess.Full || dSess.Seq <= cur.Seq || dSess.Sessions == nil || len(*dSess.Sessions) != 1 ||
		dSess.Devices != nil || dSess.Listed != nil || dSess.Backend != nil || dSess.Side != nil || dSess.Chat != nil {
		t.Fatalf("only sessions should be sent: %+v", dSess)
	}
	cur = ApplyDelta(cur, dSess)

	// 仅改排序：只发 side
	call[OKReply](t, c, "sort", map[string]string{"sort": "created"})
	dSide := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dSide.Full || dSide.Seq <= cur.Seq || dSide.Side == nil || dSide.Side.Sort != "created" ||
		dSide.Devices != nil || dSide.Sessions != nil || dSide.Chat != nil {
		t.Fatalf("only side should be sent: %+v", dSide)
	}
}

func TestStateDeltaChatAlignmentAndFallbacks(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	d0 := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	cur := ApplyDelta(State{}, d0)

	// 打开新对话：换对话必须回退 full=true
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dOpen := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if !dOpen.Full || dOpen.State == nil || dOpen.State.Chat == nil ||
		len(dOpen.State.Chat.Items) != 1 || !dOpen.State.Chat.Items[0].Full {
		t.Fatalf("opening chat should fallback to full delta: %+v", dOpen)
	}
	cur = ApplyDelta(cur, dOpen)

	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed)
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	// 推来一轮条目：仅发 chat 增量块
	l := d.Chat(id)
	for _, line := range hubtest.Recorded("turn", "w1") {
		l.Push(line)
	}
	c.Do(func() {})
	dTurn := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dTurn.Full || dTurn.Chat == nil || len(dTurn.Chat.Items) == 0 ||
		dTurn.Devices != nil || dTurn.Sessions != nil || dTurn.Side != nil {
		t.Fatalf("expected chat-only incremental delta: %+v", dTurn)
	}
	cur = ApplyDelta(cur, dTurn)
	assertEmptyDeltaJSON(t, c, cur.Seq)

	// 序号落后回退 full=true
	staleSeq := cur.Seq - 1
	dStale := call[StateDelta](t, c, "state.delta", map[string]any{"since": staleSeq})
	if !dStale.Full || dStale.State == nil || dStale.BaseSeq != staleSeq {
		t.Fatalf("stale since=%d should fallback to full: %+v", staleSeq, dStale)
	}

	// 显式全量快照 state.snapshot 与多次增量应用结果完全一致
	snap := call[State](t, c, "state.snapshot", nil)
	if snap.Seq != cur.Seq {
		t.Fatalf("snapshot seq=%d != incremental seq=%d", snap.Seq, cur.Seq)
	}
	cur = ApplyDelta(cur, StateDelta{Seq: cur.Seq, BaseSeq: cur.Seq})
	if !reflect.DeepEqual(cur, snap) {
		t.Fatalf("applied state differs from snapshot:\napplied: %s\nsnapshot: %s", mustJSON(cur), mustJSON(snap))
	}

	// resync 后下一次 state.delta 强制回退 full=true
	call[OKReply](t, c, "resync", nil)
	dResync := call[StateDelta](t, c, "state.delta", map[string]any{"since": snap.Seq})
	if !dResync.Full || dResync.State == nil {
		t.Fatalf("after resync, state.delta should return full: %+v", dResync)
	}
}

// fullItems 是 chat 的条目变化里打头的整份（没有整份时 ok 为假）。
func fullItems(ch *Chat) (n int, ok bool) {
	if ch == nil || len(ch.Items) == 0 || !ch.Items[0].Full {
		return 0, false
	}
	return len(ch.Items[0].Items), true
}

// 混用 state 和 state.delta（同一份条目变化两边都会取走）：哪一边取走了，另一边下一次整份交条目，不丢；不混用时各自照常只交变化，
// 不会每次都是整份。iOS 只用 state，Android 只用 state.delta / state.snapshot。
func TestStateAndDeltaMixedDoNotLoseItems(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	// 假核心像真的一样：每次 conv.open（连上时中枢会再开一次）交状态和到现在为止的全部条目
	var mu sync.Mutex
	var pushed []string
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				mu.Lock()
				all := strings.Join(pushed, ",")
				mu.Unlock()
				l.Push(hubtest.Recorded("open", call.Conv())[0])
				l.Push(`{"type":"conv.items","conv":"` + call.Conv() + `","full":true,"items":[` + all + `]}`)
			}
			return nil, nil
		})
	}
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	waitModelCatalogReady(t, c, changed)
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))
	l := d.Chat(id)
	// push 在对话末尾加一条回答（核心推来的 conv.items）
	push := func(text string) {
		item := fmt.Sprintf(`{"kind":"answer","id":"a-%s","text":"%s"}`, text, text)
		mu.Lock()
		n := len(pushed)
		pushed = append(pushed, item)
		mu.Unlock()
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":%d,"remove":0,"items":[%s]}`, n, item))
		until(t, c, changed, func() bool {
			return slices.ContainsFunc(c.hub.Conv(c.hub.ForegroundID()).Conv.Items(), func(it items.Item) bool { return it.ID == "a-"+text })
		})
	}

	// state 取走了这一轮的条目变化：下一次 state.delta 整份，套上后和快照一样
	push("一")
	if st := call[State](t, c, "state", nil); st.Chat == nil || len(st.Chat.Items) == 0 {
		t.Fatalf("state 应交出这一轮的条目变化：%+v", st.Chat)
	}
	dAfterState := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if !dAfterState.Full || dAfterState.State == nil {
		t.Fatalf("调过 state 后 state.delta 应回退整份：%+v", dAfterState)
	}
	cur = ApplyDelta(cur, dAfterState)
	got, ok := fullItems(cur.Chat)
	snap := call[State](t, c, "state.snapshot", nil)
	want, _ := fullItems(snap.Chat)
	if !ok || got != want || got == 0 {
		t.Fatalf("整份的条目 %d 项，快照 %d 项", got, want)
	}
	// 不再混用时照常是增量
	push("二")
	if dNext := call[StateDelta](t, c, "state.delta", map[string]any{"since": snap.Seq}); dNext.Full || dNext.Chat == nil {
		t.Fatalf("只用 state.delta 时应是增量：%+v", dNext)
	}

	// state.delta 取走了条目变化：下一次 state 整份交条目
	push("三")
	_ = call[StateDelta](t, c, "state.delta", map[string]any{"since": c.Seq()})
	st := call[State](t, c, "state", nil)
	n, ok := fullItems(st.Chat)
	all := call[State](t, c, "state.snapshot", nil)
	total, _ := fullItems(all.Chat)
	if !ok || n != total {
		t.Fatalf("调过 state.delta 后 state 应整份交条目：%d 项（全部 %d 项）", n, total)
	}
	// 只用 state 时照常只交变化：刚取过整份、没有新变化时没有条目变化
	call[State](t, c, "state", nil)
	if again := call[State](t, c, "state", nil); again.Chat == nil || len(again.Chat.Items) != 0 {
		t.Fatalf("只用 state 时不该每次整份：%+v", again.Chat.Items)
	}
}

// TestStateDeltaOmitsUnchangedLargeFieldsAndMeasuresBytes 验证：
// 1. 流式增量 state.delta 省略未变化的 Commands/Composer/RawUsage/Tasks/Todos/Artifacts/Swarm/Prompts/RawQueued，字节数大幅下降；
// 2. 仅 last_activity 变化时不重发整块 Chat；
// 3. 大字段从非空变为空时显式下发 [] / null，ApplyDelta 与 state.snapshot 完全一致；
// 4. conv.items 的 append 增量经 hub/chat 合并并透传到 state.delta。
func TestStateDeltaOmitsUnchangedLargeFieldsAndMeasuresBytes(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed)
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	// 注入贴近手机真机大小的 80 条斜杠命令（~65 KB）+ tasks/todos/artifacts/prompts/usage/queued
	l := d.Chat(id)
	var cmds []map[string]string
	desc := strings.Repeat("详细说明文字用于模拟真实技能与斜杠命令体积，包含用法与触发条件。", 25)
	for i := range 80 {
		cmds = append(cmds, map[string]string{
			"name":         fmt.Sprintf("skill-%02d", i),
			"description":  desc,
			"argumentHint": "[参数]",
		})
	}
	l.Push(string(mustJSON(map[string]any{
		"type":          "conv.state",
		"conv":          "w1",
		"busy":          true,
		"process":       true,
		"commands":      cmds,
		"tasks":         []map[string]any{{"id": "t1", "kind": "bash", "description": "build", "state": "running"}},
		"todos":         []map[string]any{{"key": "k1", "content": "优化增量", "status": "in_progress"}},
		"artifacts":     []map[string]any{{"name": "plan.md", "kind": "markdown", "group": "document", "size": 120}},
		"prompts":       []map[string]any{{"request_id": "p1", "kind": "permission", "tool_name": "Bash"}},
		"queued":        []map[string]any{{"uuid": "q1", "text": "排队消息", "images": []any{}, "files": []string{}}},
		"last_activity": 1700000001000,
		"usage": map[string]any{
			"context_tokens": 80000,
			"context_window": 200000,
			"model":          "claude-opus-4-6",
			"total":          map[string]int{"input": 1000, "output": 500, "total": 1500},
			"level":          "normal",
		},
	})))
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"开头","streaming":true}]}`)
	c.Do(func() {})

	// 首轮变化会带上完整 commands 等字段；记录旧版整块 Chat 序列化体积作对照基线
	rawFirst := c.Call("state.delta", mustJSON(map[string]any{"since": cur.Seq}))
	fullChatDeltaBytes := len(rawFirst)
	var dFirst StateDelta
	if err := json.Unmarshal(rawFirst, &dFirst); err != nil {
		t.Fatal(err)
	}
	cur = ApplyDelta(cur, dFirst)
	if len(cur.Chat.Commands) != 80 {
		t.Fatalf("commands 应有 80 条，得到 %d", len(cur.Chat.Commands))
	}

	// 仅 last_activity 变化：不重发 chat（返回空 delta）
	l.Push(`{"type":"conv.state","conv":"w1","last_activity":1700000002000}`)
	c.Do(func() {})
	rawActivityOnly := c.Call("state.delta", mustJSON(map[string]any{"since": cur.Seq}))
	var actObj map[string]any
	_ = json.Unmarshal(rawActivityOnly, &actObj)
	if _, hasChat := actObj["chat"]; hasChat {
		t.Fatalf("仅 last_activity 变化不应重发 chat：%d B", len(rawActivityOnly))
	}
	var actDelta StateDelta
	_ = json.Unmarshal(rawActivityOnly, &actDelta)
	cur = ApplyDelta(cur, actDelta)

	// 流式连续 append 5 次，验证 state.delta 省略全部 9 个未变大字段且合并后与 snapshot 一致
	totalDeltaBytes := 0
	for i := range 5 {
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"第%d段文字内容"}}`, i))
		c.Do(func() {})
		raw := c.Call("state.delta", mustJSON(map[string]any{"since": cur.Seq}))
		totalDeltaBytes += len(raw)

		var outer map[string]json.RawMessage
		if err := json.Unmarshal(raw, &outer); err != nil {
			t.Fatal(err)
		}
		var chatKeys map[string]json.RawMessage
		if err := json.Unmarshal(outer["chat"], &chatKeys); err != nil {
			t.Fatalf("delta 缺少 chat：%s", raw)
		}
		for _, omitted := range []string{"commands", "composer", "raw_usage", "tasks", "todos", "artifacts", "swarm", "prompts", "raw_queued"} {
			if _, present := chatKeys[omitted]; present {
				t.Fatalf("未变化的大字段 %q 不应出现在流式 state.delta 中", omitted)
			}
		}
		var dStream StateDelta
		if err := json.Unmarshal(raw, &dStream); err != nil {
			t.Fatal(err)
		}
		cur = ApplyDelta(cur, dStream)
	}

	avgDeltaBytes := totalDeltaBytes / 5
	t.Logf("流式增量 state.delta 体积对比：整块 Chat 增量(旧版口径)=%d B，优化后单次流式增量均值=%d B（下降 %.2f%%）",
		fullChatDeltaBytes, avgDeltaBytes, float64(fullChatDeltaBytes-avgDeltaBytes)*100/float64(fullChatDeltaBytes))
	if avgDeltaBytes*20 >= fullChatDeltaBytes {
		t.Fatalf("流式增量体积降幅不够：fullChat=%d B, avgDelta=%d B", fullChatDeltaBytes, avgDeltaBytes)
	}
	if cur.Chat.Items[0].Items[0].Text != "开头第0段文字内容第1段文字内容第2段文字内容第3段文字内容第4段文字内容" {
		t.Fatalf("append 合并文本不对：%q", cur.Chat.Items[0].Items[0].Text)
	}

	// 清空大字段时，增量 JSON 必须显式输出 []，且 ApplyDelta 后与 snapshot 完全一致
	l.Push(string(mustJSON(map[string]any{
		"type":      "conv.state",
		"conv":      "w1",
		"commands":  []any{},
		"tasks":     []any{},
		"todos":     []any{},
		"artifacts": []any{},
		"prompts":   []any{},
		"queued":    []any{},
	})))
	c.Do(func() {})
	rawClear := c.Call("state.delta", mustJSON(map[string]any{"since": cur.Seq}))
	var clearOuter map[string]json.RawMessage
	_ = json.Unmarshal(rawClear, &clearOuter)
	var clearChat map[string]json.RawMessage
	_ = json.Unmarshal(clearOuter["chat"], &clearChat)
	for _, cleared := range []string{"commands", "tasks", "todos", "artifacts", "prompts", "raw_queued"} {
		if string(clearChat[cleared]) != "[]" {
			t.Fatalf("清空字段 %q 应显式下发 []，实际 %s", cleared, clearChat[cleared])
		}
	}
	var dClear StateDelta
	if err := json.Unmarshal(rawClear, &dClear); err != nil {
		t.Fatal(err)
	}
	cur = ApplyDelta(cur, dClear)
	snap := call[State](t, c, "state.snapshot", nil)
	if !reflect.DeepEqual(cur, snap) {
		t.Fatalf("清空并应用增量后与 snapshot 不一致：\napplied=%s\nsnapshot=%s", mustJSON(cur), mustJSON(snap))
	}
}

// TestStateDeltaExplicitClearWhenAllLargeFieldsChange 验证即使同一增量里全部 9 个大字段同时变化（omit == 0），
// 被清空的 commands、raw_usage、raw_queued 仍显式输出 [] / null，不会被 omitempty 吞掉。
func TestStateDeltaExplicitClearWhenAllLargeFieldsChange(t *testing.T) {
	ch := Chat{
		ConvID:    "r1/w1",
		Backend:   "r1",
		delta:     true,
		omit:      0,
		Commands:  nil,
		RawUsage:  nil,
		RawQueued: nil,
	}
	raw, err := json.Marshal(ch)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	if string(obj["commands"]) != "[]" {
		t.Fatalf("omit==0 时清空 commands 应显式输出 []，实际 %q", obj["commands"])
	}
	if string(obj["raw_usage"]) != "null" {
		t.Fatalf("omit==0 时清空 raw_usage 应显式输出 null，实际 %q", obj["raw_usage"])
	}
	if string(obj["raw_queued"]) != "[]" {
		t.Fatalf("omit==0 时清空 raw_queued 应显式输出 []，实际 %q", obj["raw_queued"])
	}
}

// TestAwayThrottlesStreamingChangedButNotCriticalOrBgWatch 验证退后台（away=true）且无 bg.watch 时，
// 流式 conv.items 不会高频唤醒 changed；关键变化（prompts、turnFinished/busy 翻转）、切回前台或有 bg.watch 时立即唤醒。
func TestAwayThrottlesStreamingChangedButNotCriticalOrBgWatch(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed)
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"w1","busy":true,"process":true}`)
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"头","streaming":true}]}`)
	c.Do(func() {})
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	// 退后台（无 bg.watch）
	call[OKReply](t, c, "away", map[string]any{"away": true})
	for len(changed) > 0 {
		<-changed
	}

	// 推送 5 次流式文本追加 + last_activity：不应触发 changed 唤醒
	for i := range 5 {
		l.Push(fmt.Sprintf(`{"type":"conv.state","conv":"w1","last_activity":%d}`, 1700000010000+i*1000))
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"%d"}}`, i))
	}
	// 用 reading 同步确保核心 goroutine 已消化完前面所有 post（reading 本身是 quiet，不触发 changed）
	_ = call[State](t, c, "state.snapshot", nil)
	// 重新建立 delta 基准后再推 3 次流式
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	for len(changed) > 0 {
		<-changed
	}
	for i := range 3 {
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"+%d"}}`, i))
	}
	// 等待队列消化：使用 reading 方法不会触发 changed
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
		t.Fatal("退后台且无 bg.watch 时，纯流式 conv.items 不应唤醒 changed")
	default:
	}

	// 等待确认到达（prompts 从 0 -> 1）：必须立即唤醒 changed
	l.Push(`{"type":"conv.state","conv":"w1","prompts":[{"request_id":"req1","kind":"permission","tool_name":"Bash"}]}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("退后台时等待确认到来必须立即唤醒 changed")
	}
	dPrompt := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dPrompt.Full || dPrompt.Chat == nil || len(dPrompt.Chat.Prompts) != 1 {
		t.Fatalf("应增量拿到 prompts 与攒下的流式追加：%+v", dPrompt)
	}
	cur = ApplyDelta(cur, dPrompt)
	if !strings.HasSuffix(cur.Chat.Items[0].Items[0].Text, "+0+1+2") {
		t.Fatalf("攒下的流式追加应合并完整：%q", cur.Chat.Items[0].Items[0].Text)
	}

	// 退后台期间切换工具步骤或 status 变化必须立即唤醒 changed（刷新超级岛/通知栏进度）
	for len(changed) > 0 {
		<-changed
	}
	l.Push(`{"type":"conv.items","conv":"w1","at":1,"remove":0,"items":[{"kind":"work","id":"w:t1","steps":[{"kind":"tool","id":"t1","name":"Bash","status":"running"}]}]}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("退后台时新工具步骤到来必须立即唤醒 changed")
	}
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	for len(changed) > 0 {
		<-changed
	}
	l.Push(`{"type":"conv.state","conv":"w1","status":"正在压缩"}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("退后台时 status 变化必须立即唤醒 changed")
	}
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	// 再推流式被抑制，切回前台（away=false）后立即唤醒并一次拉齐
	for len(changed) > 0 {
		<-changed
	}
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"尾"}}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
		t.Fatal("退后台流式追加不应唤醒 changed")
	default:
	}
	call[OKReply](t, c, "away", map[string]any{"away": false})
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("切回前台必须立即唤醒 changed")
	}
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))
	if !strings.HasSuffix(cur.Chat.Items[0].Items[0].Text, "尾") {
		t.Fatalf("切回前台后应拿到后台攒下的文本：%q", cur.Chat.Items[0].Items[0].Text)
	}

	// 有 bg.watch 时退后台不抑制 changed
	call[OKReply](t, c, "bg.watch", map[string]any{"conv_ids": []string{"other/1"}})
	call[OKReply](t, c, "away", map[string]any{"away": true})
	for len(changed) > 0 {
		<-changed
	}
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"!"}}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("存在 bg.watch 观看者时，退后台不应抑制 changed")
	}
}

// TestStateDeltaAccountsChangedFlag 验证 accounts_changed 仅在账号/额度变化时为 true，
// 纯聊天/last_activity 更新保持 false，且与聊天增量合并时不会丢掉账号变更信号。
func TestStateDeltaAccountsChangedFlag(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed)
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"w1","busy":true,"process":true}`)
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"你好","streaming":true}]}`)
	c.Do(func() {})
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	// 纯聊天更新：accounts_changed 为 false
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"啊"}}`)
	c.Do(func() {})
	dChat := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dChat.AccountsChanged {
		t.Fatal("纯聊天更新不应置 accounts_changed")
	}
	cur = ApplyDelta(cur, dChat)

	// 账号命令触发变更 + 同窗口聊天更新合并：accounts_changed 仍必须为 true
	call[OKReply](t, c, "accounts.dismiss", map[string]any{"id": id})
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"世界"}}`)
	c.Do(func() {})
	dBoth := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if !dBoth.AccountsChanged || dBoth.Chat == nil {
		t.Fatalf("账号与聊天合并增量应同时带 accounts_changed=true 与 chat，实际 %+v", dBoth)
	}
	cur = ApplyDelta(cur, dBoth)

	// 后续纯聊天更新再次恢复 false
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"!"}}`)
	c.Do(func() {})
	dNext := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dNext.AccountsChanged {
		t.Fatal("账号变更交付后，后续纯聊天更新不应继续带 accounts_changed")
	}
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}
