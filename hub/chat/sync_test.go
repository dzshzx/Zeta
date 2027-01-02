package chat

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func newConversation(client *Client, name string, spec Spec, slot string, fence uint64) *Conversation {
	resolved, h, harnessErr := resolveSpecHarness(spec)
	return newResolvedConversation(client, name, resolved, h, harnessErr, slot, fence)
}

func TestStatePushRejectsInvalidCursorAndReplacesFields(t *testing.T) {
	client := NewClient(nil, nil)
	c := newConversation(client, "w", Spec{}, "", 0)
	client.convs[c.name] = c
	send := func(body string) {
		t.Helper()
		if !client.Handle([]byte(`{"type":"conv.state","conv":"w",` + body + `}`)) {
			t.Fatal("未识别对话推送")
		}
	}
	send(`"full":true,"session":"s","model":"old","busy":true,"mode":{"user":"x","process":"y"}`)
	for _, bad := range []string{`"full":1`, `"items_sync":true`, `"items_epoch":{}`, `"items_digest":[]`, `"items_prev_digest":4`} {
		send(`"session":"bad",` + bad)
		if c.state.Session != "s" {
			t.Fatalf("错误的游标污染了状态 %s", bad)
		}
	}
	send(`"model":null,"busy":false,"mode":{"user":"z"}`)
	if c.state.Session != "s" || c.state.Model != nil || c.state.Busy || c.state.Mode != (Mode{User: "z"}) {
		t.Fatal("没有区分缺失字段、空值和整体替换")
	}
}

func TestSyncCursorAndSnapshotLifecycle(t *testing.T) {
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, func() {})
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s1","title":"旧标题","busy":true,"earlier":3,"mode":{"user":"default","process":"default"},"prompts":[{"id":"p1"}]}`))
			client.Handle(line(`{"type":"conv.items","conv":"` + name + `","full":true,"at":0,"remove":0,"epoch":"e1","digest":"d2","prev_digest":"d1","items":[{"kind":"user","id":"a","text":"问"},{"kind":"answer","id":"b","text":"答"}]}`))
		}
	}

	conv, err := client.Open(context.Background(), Spec{Session: "s1", Cwd: "/p"})
	if err != nil {
		t.Fatal(err)
	}
	cur := conv.SyncCursor()
	if cur.Epoch != "e1" || cur.Digest != "d2" || cur.PrevDigest != "d1" || cur.Count != 2 || cur.Earlier != 3 {
		t.Fatalf("游标未正确记录：%+v", cur)
	}

	// ReadSince 出来的 ItemsChange 不应携带 wire 层游标字段，保持本地增量干净
	u := conv.ReadSince(0, 0, false)
	if len(u.Items) != 1 || u.Items[0].Epoch != "" || u.Items[0].Digest != "" || u.Items[0].PrevDigest != "" {
		t.Fatalf("itemLog 不应残留服务游标字段：%+v", u.Items)
	}

	snap, ok := conv.Snapshot()
	if !ok {
		t.Fatal("已打开会话应产出 Snapshot")
	}
	if snap.State.Busy || len(snap.State.Prompts) != 0 || snap.State.Title != "旧标题" || snap.State.Earlier != 3 {
		t.Fatalf("Snapshot 状态清洗不对：%+v", snap.State)
	}
	if len(snap.Items) != 2 || snap.Cursor != cur {
		t.Fatalf("Snapshot 条目或游标不对：items=%d cur=%+v", len(snap.Items), snap.Cursor)
	}

	// 验证 Snapshot 不可变：修改 snap 不影响原对话也不反向污染后续 Prepare
	snapCopy := snap
	snap.Items[0].Text = "被篡改"
	_ = conv.Items()
	snapCopy, _ = conv.Snapshot()

	// Seeded Prepare 在 Attach 前即可立即可读，且 Open/Attach 带上 sync hint 并命中 unchanged
	link.took()
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s1","title":"新标题","earlier":3,"items_sync":"unchanged","items_epoch":"e1","items_digest":"d2","items_prev_digest":"d1"}`))
		}
	}
	seededConv := client.Prepare(Spec{Session: "s1", Cwd: "/p", Seed: &snapCopy})
	if !seededConv.Seeded() || seededConv.Opened() {
		t.Fatalf("Prepare 状态不对：seeded=%v opened=%v", seededConv.Seeded(), seededConv.Opened())
	}
	if _, ok := seededConv.Snapshot(); ok {
		t.Fatal("尚未 Attach 打开的 Seeded 对话不应再导出 Snapshot")
	}
	preU := seededConv.ReadSince(0, 0, false)
	if ids(t, preU.Items[0].Items) != "a,b" || preU.State.Title != "旧标题" || preU.State.Busy {
		t.Fatalf("Seeded 立即可读快照不对：%+v", preU)
	}

	if err := client.Attach(context.Background(), seededConv); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.open" {
		t.Fatalf("期望调用 conv.open，实际 %+v", calls)
	}
	var openParams map[string]any
	_ = json.Unmarshal([]byte(calls[0].params), &openParams)
	syncMap, _ := openParams["sync"].(map[string]any)
	if syncMap["epoch"] != "e1" || int(syncMap["count"].(float64)) != 2 || syncMap["digest"] != "d2" || syncMap["prev_digest"] != "d1" || int(syncMap["earlier"].(float64)) != 3 {
		t.Fatalf("conv.open 未携带期望的 sync hint：%s", calls[0].params)
	}
	if ids(t, seededConv.Items()) != "a,b" || seededConv.State().Title != "新标题" || !seededConv.Opened() {
		t.Fatalf("unchanged 应保留条目并更新状态：items=%s title=%s", ids(t, seededConv.Items()), seededConv.State().Title)
	}

	// Close 后重开或断线重连 reopen 仍会携带最新 SyncHint
	client.Disconnected()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	reCalls := link.took()
	if len(reCalls) != 2 || reCalls[1].method != "conv.open" {
		t.Fatalf("reopen 调用不对：%+v", reCalls)
	}
	var reopenParams map[string]any
	_ = json.Unmarshal([]byte(reCalls[1].params), &reopenParams)
	if reopenParams["sync"] == nil {
		t.Fatalf("reopen 应携带 sync hint：%s", reCalls[1].params)
	}
	_ = coreapi.SyncHint{}
}

func TestPrepareAbandonDuringAttachClosesCore(t *testing.T) {
	inFlight := make(chan struct{})
	allowReturn := make(chan struct{})
	var mu sync.Mutex
	var closedCalled int

	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, func() {})
	link.onCall = func(method string, params map[string]any) {
		switch method {
		case "conv.open":
			close(inFlight)
			<-allowReturn
		case "conv.close":
			mu.Lock()
			closedCalled++
			mu.Unlock()
		}
	}

	conv := client.Prepare(Spec{Session: "s1", Cwd: "/p"})
	attachErr := make(chan error, 1)
	go func() {
		attachErr <- client.Attach(context.Background(), conv)
	}()

	<-inFlight
	if err := conv.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(allowReturn)

	if err := <-attachErr; err != nil {
		t.Fatalf("并发关闭时的 Attach 不应返回意外错误：%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if closedCalled != 1 {
		t.Fatalf("conv.open 在 Close 之后返回时必须补发一次 conv.close 防止核心泄漏，实际 %d", closedCalled)
	}
	if client.ConversationByName(conv.Name()) != nil {
		t.Fatal("已关闭对话不应留在 Client 登记表")
	}
}

func TestConversationOpenedWithSlotAndDetachSlot(t *testing.T) {
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, func() {})

	bgConv, err := client.Open(context.Background(), Spec{Session: "sBG", Cwd: "/p"})
	if err != nil {
		t.Fatal(err)
	}
	if bgConv.OpenedWithSlot() {
		t.Fatal("无槽位打开的对话不应标记 OpenedWithSlot")
	}
	if bgConv.ClaimSlotDetach() {
		t.Fatal("无槽位打开的对话 ClaimSlotDetach 应返回 false")
	}

	fgConv, err := client.Open(context.Background(), Spec{Session: "sFG", Cwd: "/p", Slot: "fg"})
	if err != nil {
		t.Fatal(err)
	}
	if !fgConv.OpenedWithSlot() {
		t.Fatal("带 fg 槽位打开的对话应标记 OpenedWithSlot")
	}
	link.took()
	if err := fgConv.DetachSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fgConv.OpenedWithSlot() {
		t.Fatal("DetachSlot 后应清除 OpenedWithSlot")
	}
	if calls := link.took(); len(calls) != 1 || calls[0].method != "conv.detach_slot" {
		t.Fatalf("DetachSlot 应发送 conv.detach_slot，实际 %+v", calls)
	}

	// 断线重连后无槽位 reopen 必须清除 OpenedWithSlot。
	fgReopen, err := client.Open(context.Background(), Spec{Session: "sReopen", Cwd: "/p", Slot: "fg"})
	if err != nil {
		t.Fatal(err)
	}
	if !fgReopen.OpenedWithSlot() {
		t.Fatal("带 fg 槽位打开的对话应标记 OpenedWithSlot")
	}
	client.Disconnected()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fgReopen.OpenedWithSlot() {
		t.Fatal("无槽位 reopen 后应清除 OpenedWithSlot")
	}
}

func TestVacuumHistoryItemsSyncUnchangedClearsOpenedWithSlot(t *testing.T) {
	client := NewClient(nil, nil)
	c := newConversation(client, "c-empty", Spec{Session: "s-empty", Slot: "fg"}, "fg", 1)
	client.convs[c.name] = c
	if !client.Handle(line(`{"type":"conv.state","conv":"c-empty","full":true,"session":"s-empty","loading_history":true}`)) {
		t.Fatal("初始状态推送未识别")
	}
	if !client.Handle(line(`{"type":"conv.items","conv":"c-empty","full":true,"at":0,"remove":0,"items":[]}`)) {
		t.Fatal("初始空条目推送未识别")
	}
	if !c.OpenedWithSlot() {
		t.Fatal("加载历史期间空 conv.items 不应提前清除 openedWithSlot")
	}
	if !client.Handle(line(`{"type":"conv.state","conv":"c-empty","loading_history":false,"items_sync":"unchanged","items_epoch":"e0","items_digest":""}`)) {
		t.Fatal("真空历史完成推送未识别")
	}
	if c.ReadSince(0, 0, false).State.LoadingHistory || c.State().LoadingHistory {
		t.Fatal("真空历史完成后 LoadingHistory 必须为 false")
	}
	if c.OpenedWithSlot() {
		t.Fatal("items_sync=unchanged 且 !loading_history 时必须清除 openedWithSlot")
	}
}
