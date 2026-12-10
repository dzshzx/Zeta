package mobile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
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
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	st := fullState(t, c)
	return c, d, changed, st.Devices[0].ID
}

func waitModelCatalogReady(t *testing.T, c *Core, changed chan struct{}, backend, tool string) {
	t.Helper()
	until(t, c, changed, func() bool {
		s := c.hub.CachedModelSource(backend, tool)
		return s != nil && !s.Pending()
	})
}

// waitHarnessesFetched 等设备 id 的对话连接问到核心的工具描述、存进中枢（连上后另起一路取，晚到时设备块会跟着变）。
func waitHarnessesFetched(t *testing.T, c *Core, changed chan struct{}, id string) {
	t.Helper()
	builtin := &hub.BuiltinHarnesses()[0]
	until(t, c, changed, func() bool { return &c.hub.Harnesses(id)[0] != builtin })
}

func assertEmptyDeltaJSON(t *testing.T, c *Core, dc *deltaClient) {
	t.Helper()
	raw := c.Call("state.delta", mustJSON(map[string]any{"since": dc.state.Seq, "cursor": dc.cursor}))
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal empty delta: %v", err)
	}
	for k := range obj {
		switch k {
		case "seq", "base_seq", "full", "cursor":
		default:
			t.Fatalf("empty delta should not carry block %q: %s", k, raw)
		}
	}
	if obj["full"] != false {
		t.Fatalf("empty delta should have full=false, got %s", raw)
	}
	var d StateDelta
	_ = json.Unmarshal(raw, &d)
	if d.Seq != dc.state.Seq || d.BaseSeq != dc.state.Seq {
		t.Fatalf("empty delta seq mismatch: %+v (want %d)", d, dc.state.Seq)
	}
	// 没有变化时各对话只比版本号、游标原样沿用
	if d.Cursor != dc.cursor {
		t.Fatalf("empty delta should keep cursor:\n got  %s\n want %s", d.Cursor, dc.cursor)
	}
}

func TestStateDeltaEmptyAndSingleBlockUpdates(t *testing.T) {
	c, d, _ := newWatchedCore(t)

	// since=0 回退全量并颁发 cursor
	dc := newDeltaClient(t, c)
	if dc.state.Seq == 0 || dc.cursor == "" {
		t.Fatalf("initial full delta missing seq/cursor: seq=%d cursor=%q", dc.state.Seq, dc.cursor)
	}
	assertEmptyDeltaJSON(t, c, dc)

	// 添加设备：仅下发 devices/listed/backend
	p := call[Probed](t, c, "probe.via", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	prevSeq := dc.state.Seq
	dAdd := dc.pull(t, c)
	if dAdd.Full || dAdd.Seq <= prevSeq || dAdd.BaseSeq != prevSeq {
		t.Fatalf("add delta header = %+v", dAdd)
	}
	if dAdd.Devices == nil || dAdd.Listed == nil || dAdd.Backend == nil ||
		dAdd.Sessions != nil || dAdd.Side != nil || len(dAdd.Conversations) != 0 || dAdd.Problem != nil {
		t.Fatalf("unexpected blocks in add delta: %+v", dAdd)
	}
	id := dc.state.Devices[0].ID

	// 仅改会话列表：只发 sessions
	d.Push(id, hostlink.SessionsUpdate{
		Full:   true,
		Upsert: []hostlink.Session{{ID: "s1", Title: "第一条", Cwd: "/home/me/app", Updated: 100}},
	})
	c.Do(func() {})
	prevSeq = dc.state.Seq
	dSess := dc.pull(t, c)
	if dSess.Full || dSess.Seq <= prevSeq || dSess.Sessions == nil || len(*dSess.Sessions) != 1 ||
		dSess.Devices != nil || dSess.Listed != nil || dSess.Backend != nil || dSess.Side != nil || len(dSess.Conversations) != 0 {
		t.Fatalf("only sessions should be sent: %+v", dSess)
	}

	// 触发搜索：下发 side 与过滤后的 sessions，不重发 devices/conversations
	call[OKReply](t, c, "search", map[string]string{"query": "one"})
	prevSeq = dc.state.Seq
	dSide := dc.pull(t, c)
	if dSide.Full || dSide.Seq <= prevSeq || dSide.Side == nil || !dSide.Side.Searching ||
		dSide.Devices != nil || len(dSide.Conversations) != 0 {
		t.Fatalf("unexpected blocks on search change: %+v", dSide)
	}
}

func TestStateDeltaUnifiedConversationsIdempotencyAndFallbacks(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	dc := newDeltaClient(t, c)

	// 打开新对话：增量下发 foreground_conv_id + conversations（带 Full:true 完整条目），无需回退整份 full:true
	openRep := call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dOpen := dc.pull(t, c)
	if dOpen.Full || dOpen.ForegroundConvID == nil || *dOpen.ForegroundConvID != openRep.ConvID ||
		len(dOpen.Conversations) != 1 || len(dOpen.Conversations[0].Items) != 1 || !dOpen.Conversations[0].Items[0].Full {
		t.Fatalf("opening chat should deliver new conversation incrementally: %+v", dOpen)
	}

	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed, id, "")
	dc.pull(t, c)

	// 推来一轮条目：仅发 conversations 增量块；且用相同 (since, cursor) 连续读取两次结果完全一致（纯只读幂等）
	l := d.Chat(id)
	for _, line := range hubtest.Recorded("turn", "w1") {
		l.Push(line)
	}
	c.Do(func() {})
	savedSeq, savedCursor := dc.state.Seq, dc.cursor
	raw1 := c.Call("state.delta", mustJSON(map[string]any{"since": savedSeq, "cursor": savedCursor}))
	raw2 := c.Call("state.delta", mustJSON(map[string]any{"since": savedSeq, "cursor": savedCursor}))
	if string(raw1) != string(raw2) {
		t.Fatalf("state.delta with same (since, cursor) must be pure and idempotent:\nfirst:  %s\nsecond: %s", raw1, raw2)
	}
	dTurn := dc.pull(t, c)
	if dTurn.Full || len(dTurn.Conversations) != 1 || len(dTurn.Conversations[0].Items) == 0 ||
		dTurn.Devices != nil || dTurn.Side != nil {
		t.Fatalf("expected conversation incremental delta: %+v", dTurn)
	}
	assertEmptyDeltaJSON(t, c, dc)

	// 纯条目追加：只发 conversations，不重发 devices/sessions/side
	l.Push(`{"type":"conv.items","conv":"w1","at":3,"remove":0,"items":[{"kind":"answer","id":"a-extra","text":"纯条目"}]}`)
	c.Do(func() {})
	dItems := dc.pull(t, c)
	if dItems.Full || len(dItems.Conversations) != 1 || len(dItems.Conversations[0].Items) != 1 ||
		dItems.Devices != nil || dItems.Sessions != nil || dItems.Side != nil {
		t.Fatalf("expected pure conversation-only incremental delta: %+v", dItems)
	}
	assertEmptyDeltaJSON(t, c, dc)

	// 同时开一个后台对话，再关闭它：验证同一 conversations 通道交付增量与 removed_conv_ids 墓碑
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-bg", "text": "后台跑一下"})
	dBg := dc.pull(t, c)
	if dBg.Full || len(dBg.Conversations) != 1 || dBg.Conversations[0].ConvID != bg.ConvID {
		t.Fatalf("bg open delta = %+v", dBg)
	}
	if dc.state.ConvByID(bg.ConvID) == nil || dc.state.ForegroundConvID != openRep.ConvID {
		t.Fatalf("bg conv not merged or foreground disturbed: fg=%q convs=%d", dc.state.ForegroundConvID, len(dc.state.Conversations))
	}
	call[OKReply](t, c, "bg.leave", map[string]string{"conv_id": bg.ConvID})
	dLeave := dc.pull(t, c)
	if dLeave.Full || len(dLeave.RemovedConvIDs) != 1 || dLeave.RemovedConvIDs[0] != bg.ConvID {
		t.Fatalf("bg leave should emit removed_conv_ids=[%s], got %+v", bg.ConvID, dLeave)
	}
	if dc.state.ConvByID(bg.ConvID) != nil {
		t.Fatalf("removed conv still present after ApplyDelta: %+v", dc.state.Conversations)
	}

	// 缺少 cursor 或序号与 cursor 不匹配时自动回退 full=true
	dNoCursor := call[StateDelta](t, c, "state.delta", map[string]any{"since": dc.state.Seq})
	if !dNoCursor.Full || dNoCursor.State == nil {
		t.Fatalf("missing cursor should fallback to full: %+v", dNoCursor)
	}
	staleSeq := dc.state.Seq - 1
	dStale := call[StateDelta](t, c, "state.delta", map[string]any{"since": staleSeq, "cursor": dc.cursor})
	if !dStale.Full || dStale.State == nil || dStale.BaseSeq != staleSeq {
		t.Fatalf("stale since=%d should fallback to full: %+v", staleSeq, dStale)
	}

	// 全量快照 (since=0) 与多次增量 ApplyDelta 结果完全一致
	snap := fullState(t, c)
	if snap.Seq != dc.state.Seq {
		t.Fatalf("snapshot seq=%d != incremental seq=%d", snap.Seq, dc.state.Seq)
	}
	curClean := ApplyDelta(dc.state, StateDelta{Seq: dc.state.Seq, BaseSeq: dc.state.Seq})
	if !reflect.DeepEqual(curClean, snap) {
		t.Fatalf("applied state differs from snapshot:\napplied: %s\nsnapshot: %s", mustJSON(curClean), mustJSON(snap))
	}
}

// TestStateDeltaOmitsUnchangedLargeFieldsAndMeasuresBytes 验证：
// 1. 流式增量 state.delta 省略未变化的 Commands/Composer/RawUsage/Tasks/Todos/Artifacts/Swarm/Prompts/RawQueued，字节数大幅下降；
// 2. 仅 last_activity 变化时不重发整块 Chat；
// 3. 大字段从非空变为空时显式下发 [] / null，ApplyDelta 与 since=0 全量快照完全一致；
// 4. conv.items 的 append 增量经 hub/chat 合并并透传到 state.delta。
func TestStateDeltaOmitsUnchangedLargeFieldsAndMeasuresBytes(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	dc := newDeltaClient(t, c)
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dc.pull(t, c)
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed, id, "")
	dc.pull(t, c)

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

	// 首轮变化会带上完整 commands 等字段；记录整块 Chat 序列化体积作对照基线
	rawFirst, _ := dc.pullRaw(t, c)
	fullChatDeltaBytes := len(rawFirst)
	fg := dc.state.ForegroundChat()
	if fg == nil || len(fg.Commands.Value) != 80 {
		t.Fatalf("commands 应有 80 条，得到 %+v", fg)
	}

	// 仅 last_activity 变化：不重发 conversations（返回空 delta）
	l.Push(`{"type":"conv.state","conv":"w1","last_activity":1700000002000}`)
	c.Do(func() {})
	rawActivityOnly, _ := dc.pullRaw(t, c)
	var actObj map[string]any
	_ = json.Unmarshal(rawActivityOnly, &actObj)
	if _, hasConvs := actObj["conversations"]; hasConvs {
		t.Fatalf("仅 last_activity 变化不应重发 conversations：%d B", len(rawActivityOnly))
	}

	// 流式连续 append 5 次，验证 state.delta 省略全部 9 个未变大字段且合并后与全量一致
	totalDeltaBytes := 0
	for i := range 5 {
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"第%d段文字内容"}}`, i))
		c.Do(func() {})
		raw, _ := dc.pullRaw(t, c)
		totalDeltaBytes += len(raw)

		var outer map[string]json.RawMessage
		if err := json.Unmarshal(raw, &outer); err != nil {
			t.Fatal(err)
		}
		var convList []map[string]json.RawMessage
		if err := json.Unmarshal(outer["conversations"], &convList); err != nil || len(convList) != 1 {
			t.Fatalf("delta 缺少 conversations：%s", raw)
		}
		chatKeys := convList[0]
		for _, omitted := range []string{"commands", "composer", "tasks", "todos", "artifacts", "swarm", "prompts", "raw_queued"} {
			if _, present := chatKeys[omitted]; present {
				t.Fatalf("未变化的大字段 %q 不应出现在流式 state.delta 中", omitted)
			}
		}
	}

	avgDeltaBytes := totalDeltaBytes / 5
	t.Logf("流式增量 state.delta 体积对比：整块 Chat 增量=%d B，单次流式增量均值=%d B（下降 %.2f%%）",
		fullChatDeltaBytes, avgDeltaBytes, float64(fullChatDeltaBytes-avgDeltaBytes)*100/float64(fullChatDeltaBytes))
	if avgDeltaBytes*20 >= fullChatDeltaBytes {
		t.Fatalf("流式增量体积降幅不够：fullChat=%d B, avgDelta=%d B", fullChatDeltaBytes, avgDeltaBytes)
	}
	fg = dc.state.ForegroundChat()
	if fg.Items[0].Items[0].Text != "开头第0段文字内容第1段文字内容第2段文字内容第3段文字内容第4段文字内容" {
		t.Fatalf("append 合并文本不对：%q", fg.Items[0].Items[0].Text)
	}

	// 清空大字段时，增量 JSON 必须显式输出 []，且 ApplyDelta 后与 since=0 全量完全一致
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
	rawClear, _ := dc.pullRaw(t, c)
	var clearOuter map[string]json.RawMessage
	_ = json.Unmarshal(rawClear, &clearOuter)
	var clearConvs []map[string]json.RawMessage
	_ = json.Unmarshal(clearOuter["conversations"], &clearConvs)
	if len(clearConvs) != 1 {
		t.Fatalf("clear delta missing conversation: %s", rawClear)
	}
	for _, cleared := range []string{"commands", "tasks", "todos", "artifacts", "prompts", "raw_queued"} {
		if string(clearConvs[0][cleared]) != "[]" {
			t.Fatalf("清空字段 %q 应显式下发 []，实际 %s", cleared, clearConvs[0][cleared])
		}
	}
	snap := fullState(t, c)
	if !reflect.DeepEqual(dc.state, snap) {
		t.Fatalf("清空并应用增量后与 snapshot 不一致：\napplied=%s\nsnapshot=%s", mustJSON(dc.state), mustJSON(snap))
	}
}

// TestOptionalFieldExplicitClearAndOmit 验证 OptionalField + omitzero：
// Set=false 时完全省略；Set=true 且为空时显式输出 [] / null。
func TestOptionalFieldExplicitClearAndOmit(t *testing.T) {
	ch := Chat{
		ConvID:    "r1/w1",
		Backend:   "r1",
		Commands:  SomeSlice[chat.Command](nil),
		Swarm:     SomeField[*ChatSwarm](nil),
		RawQueued: SomeSlice[coreapi.Message](nil),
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
		t.Fatalf("清空 commands 应显式输出 []，实际 %q", obj["commands"])
	}
	if string(obj["swarm"]) != "null" {
		t.Fatalf("清空 swarm 应显式输出 null，实际 %q", obj["swarm"])
	}
	if string(obj["raw_queued"]) != "[]" {
		t.Fatalf("清空 raw_queued 应显式输出 []，实际 %q", obj["raw_queued"])
	}
	for _, unset := range []string{"prompts", "tasks", "todos", "artifacts", "agent_tree", "composer"} {
		if _, present := obj[unset]; present {
			t.Fatalf("未设置字段 %q 应被 omitzero 省略，实际 %s", unset, obj[unset])
		}
	}
}

// TestAwayThrottlesStreamingChangedButNotCriticalOrWatching 验证退后台（away=true, watching=false）时，
// 流式 conv.items 不会高频唤醒 changed；关键变化（prompts、新工具步骤、status 变化）、切回前台或 away{watching:true} 时立即唤醒。
func TestAwayThrottlesStreamingChangedButNotCriticalOrWatching(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	dc := newDeltaClient(t, c)
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dc.pull(t, c)
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed, id, "")
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"w1","busy":true,"process":true}`)
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"头","streaming":true}]}`)
	c.Do(func() {})
	dc.pull(t, c)

	// 退后台（无 watching）
	drainChanged := func() {
		// reading("prompts") 在下一批 loop 跑，确保上一批的 maybeNotifyChanged 已执行完再清通道。
		_ = call[Prompts](t, c, "prompts", nil)
		for len(changed) > 0 {
			<-changed
		}
	}
	call[OKReply](t, c, "away", map[string]any{"away": true, "watching": false})
	drainChanged()

	// 推送流式文本追加 + last_activity：不应触发 changed 唤醒
	for i := range 3 {
		l.Push(fmt.Sprintf(`{"type":"conv.state","conv":"w1","last_activity":%d}`, 1700000010000+i*1000))
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"+%d"}}`, i))
	}
	// 使用 reading 方法同步消化队列（reading 是 quiet，不触发 changed）
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
		t.Fatal("退后台且 watching=false 时，纯流式 conv.items 不应唤醒 changed")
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
	dPrompt := dc.pull(t, c)
	if dPrompt.Full || len(dPrompt.Conversations) != 1 || len(dPrompt.Conversations[0].Prompts.Value) != 1 {
		t.Fatalf("应增量拿到 prompts 与攒下的流式追加：%+v", dPrompt)
	}
	if !strings.HasSuffix(dc.state.ForegroundChat().Items[0].Items[0].Text, "+0+1+2") {
		t.Fatalf("攒下的流式追加应合并完整：%q", dc.state.ForegroundChat().Items[0].Items[0].Text)
	}

	// 退后台期间切换工具步骤（itemsStructRev）或 status 变化（stateUrgentRev）必须立即唤醒 changed
	drainChanged()
	l.Push(`{"type":"conv.items","conv":"w1","at":1,"remove":0,"items":[{"kind":"work","id":"w:t1","steps":[{"kind":"tool","id":"t1","name":"Bash","status":"running"}]}]}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("退后台时新工具步骤到来必须立即唤醒 changed")
	}
	dc.pull(t, c)

	drainChanged()
	l.Push(`{"type":"conv.state","conv":"w1","status":"正在压缩"}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("退后台时 status 变化必须立即唤醒 changed")
	}
	dc.pull(t, c)

	// 再推流式被抑制，切回前台（away=false）后立即唤醒并一次性同步最新状态
	drainChanged()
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
	dc.pull(t, c)
	if !strings.HasSuffix(dc.state.ForegroundChat().Items[0].Items[0].Text, "尾") {
		t.Fatalf("切回前台后应拿到后台攒下的文本：%q", dc.state.ForegroundChat().Items[0].Items[0].Text)
	}

	// away{away:true, watching:true} 时退后台不抑制 changed
	call[OKReply](t, c, "away", map[string]any{"away": true, "watching": true})
	drainChanged()
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"!"}}`)
	_ = call[Prompts](t, c, "prompts", nil)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("存在 watching=true 观看者时，退后台不应抑制 changed")
	}
}

// TestStateDeltaAccountsChangedFlag 验证 accounts_changed 仅在账号/额度变化时为 true，
// 纯聊天/last_activity 更新保持 false，且与聊天增量合并时不会丢掉账号变更信号。
func TestStateDeltaAccountsChangedFlag(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	dc := newDeltaClient(t, c)
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	dc.pull(t, c)
	waitHarnessesFetched(t, c, changed, id)
	waitModelCatalogReady(t, c, changed, id, "")
	l := d.Chat(id)
	l.Push(`{"type":"conv.state","conv":"w1","busy":true,"process":true}`)
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"你好","streaming":true}]}`)
	c.Do(func() {})
	dc.pull(t, c)

	// 纯聊天更新：accounts_changed 为 false
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"啊"}}`)
	c.Do(func() {})
	dChat := dc.pull(t, c)
	if dChat.AccountsChanged {
		t.Fatal("纯聊天更新不应置 accounts_changed")
	}

	// 账号命令触发变更 + 同窗口聊天更新合并：accounts_changed 仍必须为 true
	call[OKReply](t, c, "accounts.dismiss", map[string]any{"id": id})
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"世界"}}`)
	c.Do(func() {})
	dBoth := dc.pull(t, c)
	if !dBoth.AccountsChanged || len(dBoth.Conversations) != 1 {
		t.Fatalf("账号与聊天合并增量应同时带 accounts_changed=true 与 conversations，实际 %+v", dBoth)
	}

	// 后续纯聊天更新再次恢复 false
	l.Push(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[],"append":{"id":"a1","text":"!"}}`)
	c.Do(func() {})
	dNext := dc.pull(t, c)
	if dNext.AccountsChanged {
		t.Fatal("账号变更交付后，后续纯聊天更新不应继续带 accounts_changed")
	}
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}
