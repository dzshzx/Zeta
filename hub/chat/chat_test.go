package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

type fakeLink struct {
	mu      sync.Mutex
	calls   []call
	results map[string]string
	errs    map[string]error
	onCall  func(method string, params map[string]any)
	// hook 非空时短路 onCall、results 与 errs。
	hook func(ctx context.Context, method string, params map[string]any) (json.RawMessage, error)
}

func (l *fakeLink) setHook(fn func(ctx context.Context, method string, params map[string]any) (json.RawMessage, error)) {
	l.mu.Lock()
	l.hook = fn
	l.mu.Unlock()
}

type call struct {
	method string
	params string
}

func (l *fakeLink) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	b, _ := json.Marshal(params)
	l.mu.Lock()
	l.calls = append(l.calls, call{method, string(b)})
	onCall := l.onCall
	hook := l.hook
	result, err := l.results[method], l.errs[method]
	l.mu.Unlock()
	if hook != nil {
		return hook(ctx, method, params)
	}
	if onCall != nil {
		onCall(method, params)
	}
	if err != nil {
		return nil, err
	}
	if result == "" {
		return nil, nil
	}
	return json.RawMessage(result), nil
}

func (l *fakeLink) took() []call {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.calls
	l.calls = nil
	return c
}

func opened(t *testing.T) (*fakeLink, *Client, *Conversation, *int) {
	t.Helper()
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	notified := 0
	client := NewClient(link, func() { notified++ })
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s1","title":"修 bug","busy":false,"mode":{"user":"default","process":"default"},"queued":[]}`))
			client.Handle(line(`{"type":"conv.items","conv":"` + name + `","full":true,"at":0,"remove":0,"items":[{"kind":"user","id":"a"},{"kind":"answer","id":"b"}]}`))
		}
	}
	conv, err := client.Open(context.Background(), Spec{Session: "s1", File: "/h/.gemini/antigravity/conversations/s1.pb", Cwd: "/h/p",
		Options: coreapi.Options{ImageRefs: true}})
	if err != nil {
		t.Fatal(err)
	}
	link.took()
	return link, client, conv, &notified
}

func line(s string) []byte { return []byte(s) }

func ids(t *testing.T, list []items.Item) string {
	t.Helper()
	out := make([]string, len(list))
	for i, it := range list {
		out[i] = it.ID
	}
	return strings.Join(out, ",")
}

func TestOpenSendsSpecAndKeepsPushesBeforeReply(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	link.onCall = func(_ string, params map[string]any) {
		client.Handle(line(`{"type":"conv.state","conv":"` + params["conv"].(string) + `","full":true,"session":"s9"}`))
	}
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h/p", Options: coreapi.Options{ImageRefs: true}})
	if err != nil {
		t.Fatal(err)
	}
	want := []call{{"conv.open", `{"conv":"w1","cwd":"/h/p","options":{"image_refs":true}}`}}
	if got := link.took(); !reflect.DeepEqual(got, want) {
		t.Fatalf("请求 %v，要 %v", got, want)
	}
	if v := conv.ReadSince(0, 0, false); v.State.Session != "s9" || !v.Connected {
		t.Fatalf("应答前推来的状态丢了：%+v", v)
	}
}

func TestOpenFailureForgetsConversation(t *testing.T) {
	link := &fakeLink{errs: map[string]error{"conv.open": errors.New("这条连接已经有叫 w1 的对话")}}
	client := NewClient(link, nil)
	if _, err := client.Open(context.Background(), Spec{}); err == nil {
		t.Fatal("打开失败没报错")
	}
	if n := len(client.Conversations()); n != 0 {
		t.Fatalf("打开失败的对话还留着 %d 个", n)
	}
}

func TestStateMergesPartialAndReplacesFull(t *testing.T) {
	_, client, conv, notified := opened(t)
	before := *notified
	client.Handle(line(`{"type":"conv.state","conv":"w1","busy":true,"status":"正在重试","model":"opus"}`))
	s := conv.State()
	if !s.Busy || s.Status != "正在重试" || s.Title != "修 bug" || s.Session != "s1" || s.Model == nil || *s.Model != "opus" {
		t.Fatalf("部分更新没合进去或丢了别的字段：%+v", s)
	}
	if *notified != before+1 {
		t.Fatalf("合并后没通知界面")
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","model":null}`))
	if s := conv.State(); s.Model != nil {
		t.Fatalf("model 推成 null 后还是 %v", *s.Model)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"session":"s1"}`))
	if s := conv.State(); s.Busy || s.Title != "" {
		t.Fatalf("整份没替掉旧字段：%+v", s)
	}
}

func TestItemsAreACopy(t *testing.T) {
	_, client, conv, _ := opened(t)
	v := conv.Items()
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":0,"remove":1,"items":[{"id":"新"}]}`))
	if got := ids(t, v); got != "a,b" {
		t.Fatalf("拿着的条目被后来的推送改成了 %s", got)
	}
}

func TestReadSinceHandsOverChangesInOrderAndIsIdempotent(t *testing.T) {
	_, client, conv, _ := opened(t)
	first := conv.ReadSince(0, 0, false)
	if len(first.Items) != 1 || !first.Items[0].Full || ids(t, first.Items[0].Items) != "a,b" {
		t.Fatalf("打开后的第一份：%+v", first.Items)
	}
	if again := conv.ReadSince(0, 0, false); !reflect.DeepEqual(again.Items, first.Items) || again.ItemSeq != first.ItemSeq {
		t.Fatalf("重复读取不幂等：%+v vs %+v", again, first)
	}
	curSeq := first.ItemSeq
	shown := first.Items[0].Items
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":1,"remove":1,"items":[{"kind":"answer","id":"b2"}]}`))
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":2,"remove":0,"items":[{"kind":"work","id":"c"}]}`))
	u := conv.ReadSince(curSeq, 0, false)
	if len(u.Items) != 2 {
		t.Fatalf("两次增量交来 %d 次", len(u.Items))
	}
	if u2 := conv.ReadSince(curSeq, 0, false); !reflect.DeepEqual(u2.Items, u.Items) {
		t.Fatalf("增量重读不幂等：%+v", u2.Items)
	}
	curSeq = u.ItemSeq
	for _, ch := range u.Items {
		var err error
		if shown, err = items.Splice(shown, ch.At, ch.Remove, ch.Items); err != nil {
			t.Fatal(err)
		}
	}
	if ids(t, shown) != ids(t, conv.Items()) {
		t.Fatalf("套上增量后是 %s，协议层是 %s", ids(t, shown), ids(t, conv.Items()))
	}
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"id":"z"}]}`))
	client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"items":[{"id":"x"}]}`))
	uFull := conv.ReadSince(curSeq, 0, false)
	if len(uFull.Items) != 1 || !uFull.Items[0].Full {
		t.Fatalf("整份之前的增量没丢：%+v", uFull.Items)
	}
	if uEmpty := conv.ReadSince(uFull.ItemSeq, uFull.TurnSeq, false); uEmpty.Items != nil || uEmpty.State.Session != "s1" {
		t.Fatalf("对齐后还有变化：%+v", uEmpty)
	}
}

func TestReadSinceMergesAppendsFallsBackOnOverflowAndTracksRevs(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":1,"remove":1,"items":[{"kind":"answer","id":"b","text":"起","streaming":true}]}`))
	u0 := conv.ReadSince(0, 0, true)
	urgent0, struct0, conn0 := conv.AwayRevs()

	client.Handle(line(`{"type":"conv.items","conv":"w1","at":1,"remove":0,"items":[],"append":{"id":"b","text":"A"}}`))
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":1,"remove":0,"items":[],"append":{"id":"b","text":"B"}}`))
	u1 := conv.ReadSince(u0.ItemSeq, u0.TurnSeq, false)
	if len(u1.Items) != 1 || u1.Items[0].Append == nil || u1.Items[0].Append.Text != "AB" {
		t.Fatalf("连续 Append 应合并为 AB：%+v", u1.Items)
	}
	urgent1, struct1, conn1 := conv.AwayRevs()
	if urgent1 != urgent0 || struct1 != struct0 || conn1 != conn0 {
		t.Fatalf("纯 Append 不应推进退后台正交版本号：got (%d,%d,%d) want (%d,%d,%d)", urgent1, struct1, conn1, urgent0, struct0, conn0)
	}

	revsBefore := u1.Revs
	client.Handle(line(`{"type":"conv.state","conv":"w1","last_activity":123456}`))
	if got := conv.ReadSince(u1.ItemSeq, u1.TurnSeq, false).Revs; got != revsBefore {
		t.Fatalf("仅 last_activity 不应推进 Revs：%+v vs %+v", got, revsBefore)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","commands":[{"name":"review"}]}`))
	revsCmd := conv.ReadSince(u1.ItemSeq, u1.TurnSeq, false).Revs
	if revsCmd.Commands <= revsBefore.Commands || revsCmd.Tasks != revsBefore.Tasks || revsCmd.StateUrgent != revsBefore.StateUrgent {
		t.Fatalf("commands 应仅推进 Commands 版本号：%+v vs %+v", revsCmd, revsBefore)
	}

	for range maxItemLogEntries + 5 {
		client.Handle(line(`{"type":"conv.items","conv":"w1","at":1,"remove":0,"items":[],"append":{"id":"b","text":"."}}`))
	}
	uOverflow := conv.ReadSince(u0.ItemSeq, u0.TurnSeq, false)
	if len(uOverflow.Items) != 1 || !uOverflow.Items[0].Full {
		t.Fatalf("超窗游标应自动回退 Full: true，实际 %+v", uOverflow.Items)
	}
}

func TestItemsSplice(t *testing.T) {
	_, client, conv, _ := opened(t)
	steps := []struct{ push, want string }{
		{`{"at":1,"remove":1,"items":[{"kind":"answer","id":"b2"}]}`, "a,b2"},
		{`{"at":2,"remove":0,"items":[{"kind":"work","id":"c"}]}`, "a,b2,c"},
		{`{"at":0,"remove":0,"items":[{"kind":"user","id":"z"}]}`, "z,a,b2,c"},
		{`{"at":1,"remove":2,"items":[]}`, "z,c"},
		{`{"full":true,"items":[{"kind":"user","id":"x"}]}`, "x"},
	}
	for _, s := range steps {
		client.Handle(line(`{"type":"conv.items","conv":"w1",` + s.push[1:]))
		if got := ids(t, conv.Items()); got != s.want {
			t.Fatalf("推 %s 后是 %s，要 %s", s.push, got, s.want)
		}
	}
}

func TestItemsOutOfRangeReopens(t *testing.T) {
	link, client, conv, _ := opened(t)
	done := make(chan struct{})
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"items":[{"id":"fresh"}]}`))
			close(done)
		}
	}
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":1,"remove":5,"items":[]}`))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("对不上以后没重新打开")
	}
	calls := link.took()
	if len(calls) != 2 || calls[0].method != "conv.close" || calls[1].method != "conv.open" ||
		!strings.Contains(calls[1].params, `"session":"s1"`) {
		t.Fatalf("重新打开的请求不对：%v", calls)
	}
	if got := ids(t, conv.Items()); got != "fresh" {
		t.Fatalf("重新打开后条目是 %s", got)
	}
}

func TestTurns(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"started"}`))
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","text":"已完成"}`))
	want := []Turn{{Phase: TurnStarted}, {Phase: TurnFinished, Outcome: OutcomeDone, Text: "已完成"}}
	u := conv.ReadSince(0, 0, false)
	if !reflect.DeepEqual(u.Turns, want) {
		t.Fatalf("一轮的起止 %+v，要 %+v", u.Turns, want)
	}
	if got := conv.ReadSince(u.ItemSeq, u.TurnSeq, false).Turns; got != nil {
		t.Fatalf("游标推进后还有 %+v", got)
	}
}

func TestHandleLeavesOtherPushes(t *testing.T) {
	client := NewClient(&fakeLink{}, nil)
	for _, l := range []string{`{"type":"zeta_sessions","full":true}`, `{"type":"zeta_hello","protocol":2}`, `不是 JSON`} {
		if client.Handle(line(l)) {
			t.Fatalf("%s 被当成了对话的推送", l)
		}
	}
}

func TestDisconnectAndReconnect(t *testing.T) {
	link, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","session":"s2"}`))
	client.Disconnected()
	if conv.Connected() {
		t.Fatal("断线后还标着连上")
	}
	if err := conv.Interrupt(context.Background()); !errors.Is(err, errNotConnected) {
		t.Fatalf("断线时的请求：%v", err)
	}
	if len(link.took()) != 0 {
		t.Fatal("断线时还发了请求")
	}
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.open" || !strings.Contains(calls[0].params, `"session":"s2"`) || strings.Contains(calls[0].params, `"file"`) ||
		!strings.Contains(calls[0].params, `"conv":"w1"`) || !strings.Contains(calls[0].params, `"image_refs":true`) {
		t.Fatalf("重连后的打开：%v", calls)
	}
	if !conv.Connected() {
		t.Fatal("重连后没标回连上")
	}
}

func TestChoicesMadeOfflineGoWithTheReopen(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h/p"})
	if err != nil {
		t.Fatal(err)
	}
	link.took()
	client.Disconnected()
	ctx := context.Background()
	sonnet := "sonnet"
	if err := conv.SetModel(ctx, &sonnet); !errors.Is(err, errNotConnected) {
		t.Fatalf("断线时选模型：%v", err)
	}
	if err := conv.SetEffort(ctx, nil); !errors.Is(err, errNotConnected) {
		t.Fatalf("断线时选思考强度：%v", err)
	}
	if err := client.Reconnected(ctx); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.open" || !strings.Contains(calls[0].params, `"choices":{"model":"sonnet","effort":""}`) {
		t.Fatalf("重连后的打开：%v", calls)
	}
}

func TestRequests(t *testing.T) {
	link, _, conv, _ := opened(t)
	ctx := context.Background()
	opus := "opus"
	run := []struct {
		do   func() error
		want call
	}{
		{func() error {
			return conv.Send(ctx, coreapi.Outgoing{Text: "看图", Images: []coreapi.Image{{MediaType: "image/png", Data: []byte("hi")}}, Files: []string{"/h/a.go"}})
		}, call{"conv.send", `{"conv":"w1","files":["/h/a.go"],"images":[{"media_type":"image/png","data":"aGk="}],"text":"看图"}`}},
		{func() error { return conv.Send(ctx, coreapi.Outgoing{Text: "好"}) }, call{"conv.send", `{"conv":"w1","text":"好"}`}},
		{func() error { return conv.Interrupt(ctx) }, call{"conv.interrupt", `{"conv":"w1"}`}},
		{func() error { return conv.Steer(ctx) }, call{"conv.steer", `{"conv":"w1"}`}},
		{func() error { return conv.Cancel(ctx, "q1", true) }, call{"conv.cancel", `{"conv":"w1","recall":true,"uuid":"q1"}`}},
		{func() error {
			return conv.Answer(ctx, "r1", prompt.Reply{Kind: prompt.ReplyDeny, Feedback: "换个做法"})
		}, call{"conv.answer", `{"conv":"w1","reply":{"kind":"deny","feedback":"换个做法"},"request_id":"r1"}`}},
		{func() error {
			return conv.Answer(ctx, "r2", prompt.Reply{Kind: prompt.ReplyAnswer, Answers: map[string]string{"用哪个？": "A"}})
		}, call{"conv.answer", `{"conv":"w1","reply":{"kind":"answer","answers":{"用哪个？":"A"}},"request_id":"r2"}`}},
		{func() error { return conv.SetModel(ctx, &opus) }, call{"conv.model", `{"conv":"w1","value":"opus"}`}},
		{func() error { return conv.SetMode(ctx, nil) }, call{"conv.mode", `{"conv":"w1","value":null}`}},
		{func() error { return conv.SetEffort(ctx, nil) }, call{"conv.effort", `{"conv":"w1","value":null}`}},
		{func() error { return conv.SetOptions(ctx, coreapi.Options{Away: true}) }, call{"conv.options", `{"conv":"w1","options":{"away":true}}`}},
		{func() error { return conv.Compact(ctx) }, call{"conv.compact", `{"conv":"w1"}`}},
		{func() error { return conv.StopTask(ctx, "t1") }, call{"conv.stop_task", `{"conv":"w1","task":"t1"}`}},
		{func() error { return conv.End(ctx) }, call{"conv.end", `{"conv":"w1"}`}},
	}
	for _, r := range run {
		if err := r.do(); err != nil {
			t.Fatal(err)
		}
		if got := link.took(); len(got) != 1 || got[0] != r.want {
			t.Fatalf("发出 %v，要 %v", got, r.want)
		}
	}
}

func TestRequestResults(t *testing.T) {
	link, _, conv, _ := opened(t)
	ctx := context.Background()

	if m, err := conv.TakeRecalled(ctx); err != nil || m != nil {
		t.Fatalf("没有撤回的消息时 %v、%v", m, err)
	}
	link.results["conv.take_recalled"] = `{"uuid":"q1","text":"再看看","images":null,"files":null}`
	if m, err := conv.TakeRecalled(ctx); err != nil || m == nil || m.Text != "再看看" {
		t.Fatalf("撤回的消息 %+v、%v", m, err)
	}

	link.results["conv.elicit"] = `{"errors":{"port":"要填整数","host":"必填"}}`
	err := conv.Elicit(ctx, "e1", prompt.ElicitAccept, map[string][]string{"port": {"x"}})
	var fe FormError
	if !errors.As(err, &fe) || fe["port"] != "要填整数" || err.Error() != "表单存在无效项：host：必填；port：要填整数" {
		t.Fatalf("表单的问题 %v", err)
	}
	if got := link.took(); got[len(got)-1] != (call{"conv.elicit", `{"action":"accept","conv":"w1","request_id":"e1","values":{"port":["x"]}}`}) {
		t.Fatalf("表单的请求 %v", got[len(got)-1])
	}
	link.results["conv.elicit"] = ""
	if err := conv.Elicit(ctx, "e1", prompt.ElicitDecline, nil); err != nil {
		t.Fatal(err)
	}

	link.errs["conv.compact"] = errors.New("没有打开这个对话")
	if err := conv.Compact(ctx); err == nil || err.Error() != "没有打开这个对话" {
		t.Fatalf("核心拒绝的原因没带回来：%v", err)
	}
}

func TestCloseForgetsAndSends(t *testing.T) {
	link, client, conv, _ := opened(t)
	if err := conv.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 1 || got[0] != (call{"conv.close", `{"conv":"w1"}`}) {
		t.Fatalf("关掉时发出 %v", got)
	}
	if len(client.Conversations()) != 0 {
		t.Fatal("关掉后还在")
	}
	if err := conv.Send(context.Background(), coreapi.Outgoing{Text: "x"}); !errors.Is(err, errNotConnected) {
		t.Fatalf("关掉后还能发：%v", err)
	}
}

func TestStateDecodesHelperTypes(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1",` +
		`"prompts":[{"kind":"permission","request_id":"r1","tool_name":"Bash","input":{"command":"ls"},"notice":"要运行命令"}],` +
		`"tasks":[{"id":"t1","type":"local_bash","kind":"bash","description":"跑测试","started_at":1,"state":"running","running":true,"readable":true}],` +
		`"usage":{"context_tokens":1000,"context_window":200000,"total":{"input":1,"output":2,"cache_read":0,"cache_write":0,"total":3},"level":"normal"}}`))
	s := conv.State()
	if len(s.Prompts) != 1 || s.Prompts[0].Kind != prompt.KindPermission || s.Prompts[0].ToolName != "Bash" {
		t.Fatalf("确认没解对：%+v", s.Prompts)
	}
	if len(s.Tasks) != 1 || s.Tasks[0].ID != "t1" || !s.Tasks[0].Running() {
		t.Fatalf("后台任务没解对：%+v", s.Tasks)
	}
	if s.Usage.ContextTokens == nil || *s.Usage.ContextTokens != 1000 || s.Usage.Total.Total() != 3 || s.Usage.Total.CacheRead != 0 {
		t.Fatalf("用量没解对：%+v", s.Usage)
	}
}

func TestReconnectOnlyReopensOpenedConversations(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	reopened := make(chan error, 1)
	link.onCall = func(method string, _ map[string]any) {
		if method == "conv.open" && len(client.Conversations()) == 1 {
			reopened <- client.Reconnected(context.Background())
		}
	}
	first, err := client.Open(context.Background(), Spec{Cwd: "/h"})
	if err != nil || <-reopened != nil {
		t.Fatal(err)
	}
	if calls := link.took(); len(calls) != 1 {
		t.Fatalf("同一个对话开了 %d 次：%v", len(calls), calls)
	}
	link.onCall = nil
	second, err := client.Open(context.Background(), Spec{Cwd: "/h"})
	if err != nil {
		t.Fatal(err)
	}
	client.Disconnected()
	if err := first.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	link.took()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || !strings.Contains(calls[0].params, `"conv":"`+second.Name()+`"`) {
		t.Fatalf("重连后打开的：%v", calls)
	}
}

func TestFirstConnectHandledAfterOpenLeavesConversation(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h"})
	if err != nil {
		t.Fatal(err)
	}
	link.took()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls := link.took(); len(calls) != 0 {
		t.Fatalf("第一次连上的处理又打开了一次：%v", calls)
	}
	if !conv.Connected() {
		t.Fatal("在这条连接上打开成的对话被标成了没连上")
	}
}

func TestDropBetweenOpenReplyAndBookkeepingReopens(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	link.onCall = func(method string, _ map[string]any) {
		if method == "conv.open" {
			link.onCall = nil
			client.Disconnected()
		}
	}
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h"})
	if err != nil {
		t.Fatal(err)
	}
	link.took()
	if conv.Connected() {
		t.Fatal("应答在断掉的连接上，却标成了连着")
	}
	for i, want := range []int{1, 0} {
		if err := client.Reconnected(context.Background()); err != nil {
			t.Fatal(err)
		}
		if calls := link.took(); len(calls) != want {
			t.Fatalf("第 %d 次连上后发了 %v，要 %d 个 conv.open", i+1, calls, want)
		}
	}
	if !conv.Connected() {
		t.Fatal("重连后重新打开了却没标成连着")
	}
}

func TestLoadEarlier(t *testing.T) {
	link, client, conv, _ := opened(t)
	ctx := context.Background()
	if err := conv.LoadEarlier(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := conv.LoadEarlier(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got := link.took(); len(got) != 2 || got[0] != (call{"conv.earlier", `{"conv":"w1"}`}) || got[1] != (call{"conv.earlier", `{"conv":"w1","rest":true}`}) {
		t.Fatalf("请求 %v", got)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","earlier":120,"earlier_loading":true}`))
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":0,"remove":0,"items":[{"kind":"user","id":"old"}]}`))
	if u := conv.ReadSince(0, 0, false); u.State.Earlier != 120 || !u.State.EarlierLoading || ids(t, conv.Items()) != "old,a,b" {
		t.Fatalf("更早的一页：%+v %s", u.State, ids(t, conv.Items()))
	}
	if !IsEarlierStale(codeErr{sessionproto.CodeHistoryChanged}) || IsEarlierStale(errors.New("会话记录在别处改过")) {
		t.Error("认不出会话记录在别处改过")
	}
}

func TestStateIncrementsDoNotTouchTakenStates(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.state","conv":"w1","model":"opus","mode":{"user":"plan","process":"default"},
		"queued":[{"uuid":"q1","text":"一"},{"uuid":"q2","text":"二"}],"todos":[{"key":"1","content":"读代码","active_form":"读代码","status":"pending"}]}`))
	old := conv.State()
	client.Handle(line(`{"type":"conv.state","conv":"w1","model":"haiku","mode":{"user":"default"},
		"queued":[{"uuid":"q3","text":"三"}],"todos":[{"key":"1","content":"读代码","active_form":"读代码","status":"completed"}]}`))
	s := conv.State()
	if *old.Model != "opus" || old.Mode.User != "plan" || len(old.Queued) != 2 || old.Queued[0].Text != "一" || old.Todos[0].Status != "pending" {
		t.Fatalf("拿走的那份被改了：%+v", old)
	}
	if *s.Model != "haiku" || s.Mode != (Mode{User: "default"}) || len(s.Queued) != 1 || s.Queued[0].Text != "三" ||
		s.Todos[0].Status != "completed" || s.Title != "修 bug" {
		t.Fatalf("新的一份：%+v", s)
	}
}

type codeErr struct{ code string }

func (e codeErr) Error() string { return "出错了：" + e.code }
func (e codeErr) Code() string  { return e.code }

func TestReconnectReattachesUnnamedConversationByKey(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h/p"})
	if err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"key":"k-new","busy":true}`))
	link.took()
	client.Disconnected()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.open" || !strings.Contains(calls[0].params, `"key":"k-new"`) {
		t.Fatalf("重连后的打开：%v", calls)
	}

	link.mu.Lock()
	link.errs = map[string]error{"conv.open": codeErr{code: "conversation_gone"}}
	link.onCall = func(string, map[string]any) {
		link.mu.Lock()
		defer link.mu.Unlock()
		link.errs = nil
	}
	link.mu.Unlock()
	client.Disconnected()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatalf("回退成新对话打开也该成：%v", err)
	}
	calls = link.took()
	if len(calls) != 2 || !strings.Contains(calls[0].params, `"key":"k-new"`) || strings.Contains(calls[1].params, `"key"`) {
		t.Fatalf("应先按 key、再不带 key 打开：%v", calls)
	}
	_ = conv
}

func TestReconnectedSerializesAndClosesBeforeRetry(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h/p"})
	if err != nil {
		t.Fatal(err)
	}
	link.took()
	client.Disconnected()
	if !client.HasStale() {
		t.Fatal("断线后 HasStale 应为真")
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	link.mu.Lock()
	link.errs = map[string]error{"conv.open": errors.New("timeout")}
	link.onCall = func(method string, _ map[string]any) {
		if method == "conv.open" {
			close(entered)
			<-release
		}
	}
	link.mu.Unlock()

	firstErr := make(chan error, 1)
	go func() { firstErr <- client.Reconnected(context.Background()) }()
	<-entered

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.Reconnected(cancelCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("并发被取消的 Reconnected 应返回 context.Canceled，实际 %v", err)
	}
	close(release)
	if err := <-firstErr; err == nil {
		t.Fatal("第一次应返回失败")
	}
	if !client.HasStale() || conv.Connected() {
		t.Fatal("失败后应仍保持 stale 且未连上")
	}
	link.took()

	link.mu.Lock()
	link.errs = nil
	link.onCall = nil
	link.mu.Unlock()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatalf("重试应成功：%v", err)
	}
	calls := link.took()
	if len(calls) != 2 || calls[0].method != "conv.close" || calls[1].method != "conv.open" {
		t.Fatalf("同连接重试应先 close 再 open：%v", calls)
	}
	if client.HasStale() || !conv.Connected() {
		t.Fatal("重试成功后应恢复 connected 且不再 stale")
	}
}

func TestDisconnectResetsCloseBeforeReopenFlag(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	if _, err := client.Open(context.Background(), Spec{Cwd: "/h/p"}); err != nil {
		t.Fatal(err)
	}
	client.Disconnected()
	link.mu.Lock()
	link.errs = map[string]error{"conv.open": errors.New("fail once")}
	link.mu.Unlock()
	_ = client.Reconnected(context.Background())

	client.Disconnected()
	link.took()
	link.mu.Lock()
	link.errs = nil
	link.mu.Unlock()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.open" {
		t.Fatalf("新连接首次重连不应发 conv.close：%v", calls)
	}
}

func TestReadSinceMergesAppendRunsPerItemWithoutTouchingLog(t *testing.T) {
	_, client, conv, _ := opened(t)
	client.Handle(line(`{"type":"conv.items","conv":"w1","at":0,"remove":2,"items":[{"kind":"answer","id":"a","streaming":true},{"kind":"answer","id":"b","streaming":true}]}`))
	u0 := conv.ReadSince(0, 0, true)
	for _, p := range []struct {
		at       int
		id, text string
	}{{1, "b", "1"}, {1, "b", "2"}, {0, "a", "x"}, {1, "b", "3"}, {1, "b", "4"}, {1, "b", "5"}} {
		client.Handle(line(fmt.Sprintf(`{"type":"conv.items","conv":"w1","at":%d,"remove":0,"items":[],"append":{"id":%q,"text":%q}}`, p.at, p.id, p.text)))
	}
	got := func() string {
		u := conv.ReadSince(u0.ItemSeq, u0.TurnSeq, false)
		var parts []string
		for _, ch := range u.Items {
			if ch.Append == nil {
				t.Fatalf("应只有 Append：%+v", ch)
			}
			parts = append(parts, ch.Append.ID+":"+ch.Append.Text)
		}
		return strings.Join(parts, ",")
	}
	if g := got(); g != "b:12,a:x,b:345" {
		t.Fatalf("分段合并结果 %s", g)
	}
	if g := got(); g != "b:12,a:x,b:345" {
		t.Fatalf("重读结果变了（合并改到了日志）：%s", g)
	}
	if u := conv.ReadSince(u0.ItemSeq+4, u0.TurnSeq, false); len(u.Items) != 1 || u.Items[0].Append.Text != "45" {
		t.Fatalf("中间游标：%+v", u.Items)
	}
	revs, itemSeq, turnSeq := conv.Versions()
	u := conv.ReadSince(0, 0, true)
	if revs != u.Revs || itemSeq != u.ItemSeq || turnSeq != u.TurnSeq {
		t.Fatalf("Versions=(%+v,%d,%d) 与 ReadSince=(%+v,%d,%d) 不一致", revs, itemSeq, turnSeq, u.Revs, u.ItemSeq, u.TurnSeq)
	}
	if text := u.Items[0].Items[1].Text; text != "12345" {
		t.Fatalf("条目 b 的文字 %q", text)
	}
}

func TestStateRefsHydratesAcrossConversationsAndClearsOnDisconnect(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv1, err := client.Open(context.Background(), Spec{Cwd: "/w1"})
	if err != nil {
		t.Fatal(err)
	}
	conv2, err := client.Open(context.Background(), Spec{Cwd: "/w2"})
	if err != nil {
		t.Fatal(err)
	}

	// First conversation receives full commands + models along with digests.
	client.Handle(line(`{"type":"conv.state","conv":"` + conv1.Name() + `","full":true,"commands":[{"name":"review","description":"Code review"}],"commands_digest":"aaaa1111bbbb2222","models":[{"value":"claude-opus-4-6","displayName":"Claude Opus 4.6"}],"models_digest":"cccc3333dddd4444"}`))
	st1 := conv1.State()
	if len(st1.Commands) != 1 || st1.Commands[0].Name != "review" || len(st1.Models) != 1 || st1.Models[0].Value != "claude-opus-4-6" {
		t.Fatalf("conv1 state not decoded: %+v", st1)
	}

	// Second conversation on the same connection receives only digests -> hydrated from connection cache.
	client.Handle(line(`{"type":"conv.state","conv":"` + conv2.Name() + `","full":true,"commands_digest":"aaaa1111bbbb2222","models_digest":"cccc3333dddd4444"}`))
	st2 := conv2.State()
	if len(st2.Commands) != 1 || st2.Commands[0].Name != "review" || len(st2.Models) != 1 || st2.Models[0].Value != "claude-opus-4-6" {
		t.Fatalf("conv2 state not hydrated from client ref cache: %+v", st2)
	}

	// Delta with empty list clears commands, then digest-only delta restores and bumps Revs.Commands & Revs.Composer.
	uBefore := conv2.ReadSince(0, 0, true)
	client.Handle(line(`{"type":"conv.state","conv":"` + conv2.Name() + `","commands":[]}`))
	if len(conv2.State().Commands) != 0 {
		t.Fatalf("expected commands cleared: %+v", conv2.State().Commands)
	}
	uCleared := conv2.ReadSince(uBefore.ItemSeq, uBefore.TurnSeq, false)
	client.Handle(line(`{"type":"conv.state","conv":"` + conv2.Name() + `","commands_digest":"aaaa1111bbbb2222","models_digest":"cccc3333dddd4444"}`))
	uRestored := conv2.ReadSince(uCleared.ItemSeq, uCleared.TurnSeq, false)
	if len(conv2.State().Commands) != 1 || conv2.State().Commands[0].Name != "review" {
		t.Fatalf("expected commands hydrated on delta: %+v", conv2.State().Commands)
	}
	if uRestored.Revs.Commands <= uCleared.Revs.Commands || uRestored.Revs.Composer <= uCleared.Revs.Composer {
		t.Fatalf("hydrated delta should bump Commands & Composer revs: before=%+v after=%+v", uCleared.Revs, uRestored.Revs)
	}

	// Disconnect clears per-connection stateRefs cache.
	client.Disconnected()
	if _, ok := client.stateRefs.load("commands", "aaaa1111bbbb2222"); ok {
		t.Fatal("Disconnected must clear stateRefs cache")
	}
}

func TestReconnectedClearsOpenSlotFenceAfterOpen(t *testing.T) {
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, nil)
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"session":"s-` + name + `","busy":false}`))
			client.Handle(line(`{"type":"conv.items","conv":"` + name + `","full":true,"items":[]}`))
		}
	}

	c1, err := client.Open(context.Background(), Spec{Session: "s1", Cwd: "/w1", Slot: "fg"})
	if err != nil {
		t.Fatalf("open c1: %v", err)
	}
	c1.mu.Lock()
	c1Slot, c1Fence := c1.slot, c1.fence
	c1.mu.Unlock()
	if c1Slot != "" || c1Fence != 0 {
		t.Fatalf("after markOpened, c1 still retained slot=%q fence=%d", c1Slot, c1Fence)
	}

	// Open c2 in foreground slot with higher fence=2 while c1 stays open in background.
	c2, err := client.Open(context.Background(), Spec{Session: "s2", Cwd: "/w2", Slot: "fg"})
	if err != nil {
		t.Fatalf("open c2: %v", err)
	}
	link.took()

	// Active/keepAlive c1 still accepts live updates without opening slot/fence.
	if ok := client.Handle(line(`{"type":"conv.items","conv":"` + c1.Name() + `","at":0,"remove":0,"items":[{"kind":"answer","id":"a1","text":"live"}]}`)); !ok {
		t.Fatal("client.Handle returned false for live background item")
	}
	if got := ids(t, c1.Items()); got != "a1" {
		t.Fatalf("c1 background items = %q, want a1", got)
	}

	// Disconnect and reconnect MUST succeed for both c1 and c2 without context.Canceled.
	client.Disconnected()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatalf("Reconnected failed: %v", err)
	}
	if !c1.Connected() || !c2.Connected() {
		t.Fatalf("after Reconnected: c1=%v c2=%v", c1.Connected(), c2.Connected())
	}
	for _, c := range link.took() {
		if c.method == "conv.open" && strings.Contains(c.params, `"conv":"`+c1.Name()+`"`) {
			if strings.Contains(c.params, `"slot"`) || strings.Contains(c.params, `"fence"`) {
				t.Fatalf("reopened c1 unexpectedly carried opening slot/fence: %s", c.params)
			}
		}
	}
}

func TestStateRefsObservedFromForgottenConvHydratesNextConv(t *testing.T) {
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, nil)
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.items","conv":"` + name + `","full":true,"items":[]}`))
		}
	}

	w1, err := client.Open(context.Background(), Spec{Session: "s1", Cwd: "/w1"})
	if err != nil {
		t.Fatalf("open w1: %v", err)
	}
	w1Name := w1.Name()
	// Fast switch forgets w1 BEFORE its conv.state containing full commands & models arrives.
	client.Forget(w1)

	client.Handle(line(`{"type":"conv.state","conv":"` + w1Name + `","full":true,"commands_digest":"cmd-d1","commands":[{"name":"/plan","description":"Plan work"}],"models_digest":"mod-d1","models":[{"value":"claude-sonnet","displayName":"Sonnet","description":"Fast"}]}`))

	w2, err := client.Open(context.Background(), Spec{Session: "s2", Cwd: "/w2"})
	if err != nil {
		t.Fatalf("open w2: %v", err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"` + w2.Name() + `","full":true,"commands_digest":"cmd-d1","models_digest":"mod-d1"}`))

	st := w2.State()
	if len(st.Commands) != 1 || st.Commands[0].Name != "/plan" {
		t.Fatalf("w2 Commands = %+v, want [/plan]", st.Commands)
	}
	if len(st.Models) != 1 || st.Models[0].Value != "claude-sonnet" {
		t.Fatalf("w2 Models = %+v, want [claude-sonnet]", st.Models)
	}
}

func TestClientStateRefsLRUEvictionAndRevisit(t *testing.T) {
	t.Run("models_lru", func(t *testing.T) {
		_, client, w1, _ := opened(t)
		w1Name := w1.Name()
		storeModel := func(i int) {
			d := fmt.Sprintf("mod-%03d", i)
			client.Handle(line(fmt.Sprintf(
				`{"type":"conv.state","conv":%q,"models_digest":%q,"models":[{"value":%q,"displayName":%q,"description":"m"}]}`,
				w1Name, d, d, d,
			)))
		}
		for i := range maxStateRefEntries {
			storeModel(i)
		}
		// 1) Cache hit (load) on 000 MUST promote 000 to MRU front.
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"models_digest":"mod-000"}`, w1Name)))
		if st := w1.State(); len(st.Models) != 1 || st.Models[0].Value != "mod-000" {
			t.Fatalf("load mod-000 failed: models=%+v", st.Models)
		}
		// Insert 128: cap is 128 so 001 (LRU) must be evicted while 000 stays cached.
		storeModel(maxStateRefEntries)
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"models_digest":"mod-000"}`, w1Name)))
		if st := w1.State(); len(st.Models) != 1 || st.Models[0].Value != "mod-000" {
			t.Fatalf("mod-000 was evicted despite recent load hit: models=%+v", st.Models)
		}
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"models_digest":"mod-001"}`, w1Name)))
		if st := w1.State(); len(st.Models) != 0 {
			t.Fatalf("mod-001 stayed cached after LRU eviction: models=%+v", st.Models)
		}
		// 2) Existing-key store on 002 MUST also promote 002 to MRU front.
		storeModel(2)
		storeModel(maxStateRefEntries + 1)
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"models_digest":"mod-002"}`, w1Name)))
		if st := w1.State(); len(st.Models) != 1 || st.Models[0].Value != "mod-002" {
			t.Fatalf("mod-002 was evicted despite recent store update: models=%+v", st.Models)
		}
	})

	t.Run("commands_lru", func(t *testing.T) {
		_, client, w1, _ := opened(t)
		w1Name := w1.Name()
		storeCmd := func(i int) {
			d := fmt.Sprintf("cmd-%03d", i)
			client.Handle(line(fmt.Sprintf(
				`{"type":"conv.state","conv":%q,"commands_digest":%q,"commands":[{"name":%q,"description":"c"}]}`,
				w1Name, d, "/"+d,
			)))
		}
		for i := range maxStateRefEntries {
			storeCmd(i)
		}
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"commands_digest":"cmd-000"}`, w1Name)))
		if st := w1.State(); len(st.Commands) != 1 || st.Commands[0].Name != "/cmd-000" {
			t.Fatalf("load cmd-000 failed: commands=%+v", st.Commands)
		}
		storeCmd(maxStateRefEntries)
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"commands_digest":"cmd-000"}`, w1Name)))
		if st := w1.State(); len(st.Commands) != 1 || st.Commands[0].Name != "/cmd-000" {
			t.Fatalf("cmd-000 was evicted despite recent load hit: commands=%+v", st.Commands)
		}
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"full":true,"commands_digest":"cmd-001"}`, w1Name)))
		if st := w1.State(); len(st.Commands) != 0 {
			t.Fatalf("cmd-001 stayed cached after LRU eviction: commands=%+v", st.Commands)
		}
		storeCmd(2)
		storeCmd(maxStateRefEntries + 1)
		client.Handle(line(fmt.Sprintf(`{"type":"conv.state","conv":%q,"commands_digest":"cmd-002"}`, w1Name)))
		if st := w1.State(); len(st.Commands) != 1 || st.Commands[0].Name != "/cmd-002" {
			t.Fatalf("cmd-002 was evicted despite recent store update: commands=%+v", st.Commands)
		}
	})
}

func TestTurnFinishReceivesLargeAnswerAfterConvItems(t *testing.T) {
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, nil)
	var gotAnswer string
	var gotTurn Turn
	client.SetEvents(Events{
		OnTurnFinish: func(_ *Conversation, turn Turn, answer string, clearBusy func()) {
			gotTurn = turn
			gotAnswer = answer
			clearBusy()
		},
	})
	link.onCall = func(method string, params map[string]any) {
		if method == "conv.open" {
			name := params["conv"].(string)
			client.Handle(line(`{"type":"conv.state","conv":"` + name + `","full":true,"busy":true}`))
			client.Handle(line(`{"type":"conv.items","conv":"` + name + `","full":true,"items":[]}`))
		}
	}
	c, err := client.Open(context.Background(), Spec{Session: "s1", Cwd: "/w"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	bigText := strings.Repeat("Z", 20*1024)
	client.Handle(line(`{"type":"conv.items","conv":"` + c.Name() + `","at":0,"remove":0,"items":[{"kind":"user","id":"u1","text":"hi"},{"kind":"answer","id":"a1","text":"` + bigText + `"}]}`))
	client.Handle(line(`{"type":"conv.turn","conv":"` + c.Name() + `","phase":"finished","outcome":"done"}`))

	if gotTurn.Outcome != OutcomeDone || len(gotAnswer) != len(bigText) {
		t.Fatalf("OnTurnFinish outcome=%q len(answer)=%d, want %d", gotTurn.Outcome, len(gotAnswer), len(bigText))
	}
}

// 连着选两项权限：核心还没推新状态、或连接断着时，后一项都要在前一项的结果上算。
func TestTogglePermissionBuildsOnLastPick(t *testing.T) {
	const both = "approval_policy=on-request,sandbox_mode=read-only"
	ctx := context.Background()
	toggle := func(t *testing.T, conv *Conversation, want error) {
		t.Helper()
		for _, pick := range [][2]string{{"approval_policy", "on-request"}, {"sandbox_mode", "read-only"}} {
			if err := conv.TogglePermission(ctx, pick[0], pick[1]); !errors.Is(err, want) {
				t.Fatalf("选 %v：%v，要 %v", pick, err, want)
			}
		}
		if got := conv.State().Mode.Effective(); got != both {
			t.Fatalf("选完两项是 %q，要 %q", got, both)
		}
	}
	codex := func(t *testing.T) (*fakeLink, *Client, *Conversation) {
		link, client, conv, _ := opened(t)
		// 后台运行以完全放行起的进程，用户自己没选过：不能把它的权限当成用户选的
		client.Handle(line(`{"type":"conv.state","conv":"w1","harness":"codex","mode":{"user":"","process":"approval_policy=never,sandbox_mode=danger-full-access","shown":"config"}}`))
		return link, client, conv
	}

	link, _, conv := codex(t)
	toggle(t, conv, nil)
	want := []call{{"conv.mode", `{"conv":"w1","value":"approval_policy=on-request"}`}, {"conv.mode", `{"conv":"w1","value":"` + both + `"}`}}
	if got := link.took(); !reflect.DeepEqual(got, want) {
		t.Fatalf("请求 %v，要 %v", got, want)
	}

	_, client, conv := codex(t)
	client.Disconnected()
	toggle(t, conv, errNotConnected)
	if got := conv.spec.Choices.Mode; got == nil || *got != both {
		t.Fatalf("重开时带的模式 %v，要 %q", got, both)
	}

	// 核心没收下的不算数
	link, _, conv = codex(t)
	link.errs["conv.mode"] = errors.New("拒绝")
	if err := conv.TogglePermission(ctx, "sandbox_mode", "read-only"); err == nil {
		t.Fatal("应报错")
	}
	if got := conv.State().Mode.Effective(); got != "config" {
		t.Fatalf("没收下时仍应是照设置，实际 %q", got)
	}
}

func TestOpenRejectsInvalidHarnessFailClosed(t *testing.T) {
	link := &fakeLink{results: map[string]string{}, errs: map[string]error{}}
	client := NewClient(link, nil)
	if _, err := client.Open(context.Background(), Spec{Cwd: "/w", Harness: "bogus"}); err == nil {
		t.Fatal("Open 对非法非空 harness 应 fail-closed 返回错误")
	}
	if got := link.took(); len(got) != 0 {
		t.Fatalf("Open 非法 harness 不应发出任何请求，实际 %v", got)
	}

	prepared := client.Prepare(Spec{Cwd: "/w", Harness: "bogus"})
	if prepared.State().Harness != "" {
		t.Fatalf("Prepare 非法 harness 不得静默回退为 %q", prepared.State().Harness)
	}
	if err := client.Attach(context.Background(), prepared); err == nil {
		t.Fatal("Attach 对非法 harness 的 Prepare 对话应 fail-closed 返回错误")
	}
}

func TestNextSuggestionStateDeltaAndRevBump(t *testing.T) {
	_, client, conv, _ := opened(t)

	// 1. 全量推送携带 next_suggestion
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"busy":false,"next_suggestion":"继续补全单测"}`))
	if got := conv.State().NextSuggestion; got != "继续补全单测" {
		t.Fatalf("full conv.state next_suggestion = %q, want 继续补全单测", got)
	}

	// 2. 增量推送不包含 next_suggestion 时，保留原值
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"title":"标题更新"}`))
	if got := conv.State().NextSuggestion; got != "继续补全单测" {
		t.Fatalf("不含 next_suggestion 的增量不应清空原值，got %q", got)
	}

	// 3. 增量推送仅更新 next_suggestion：更新值并推进 Revs.Core（不误推 Revs.Composer）
	beforeUpdate, _, _ := conv.Versions()
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"next_suggestion":"跑一次 race 测试"}`))
	afterUpdate, _, _ := conv.Versions()
	if got := conv.State().NextSuggestion; got != "跑一次 race 测试" {
		t.Fatalf("增量更新 next_suggestion = %q, want 跑一次 race 测试", got)
	}
	if afterUpdate.Core <= beforeUpdate.Core {
		t.Fatalf("仅更新 next_suggestion 应推进 Revs.Core：before=%d after=%d", beforeUpdate.Core, afterUpdate.Core)
	}
	if afterUpdate.Composer != beforeUpdate.Composer {
		t.Fatalf("仅更新 next_suggestion 不应误推 Revs.Composer：before=%d after=%d", beforeUpdate.Composer, afterUpdate.Composer)
	}

	// 4. 增量推送显式清空为 ""：覆写为空串并推进 Revs.Core
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":false,"next_suggestion":""}`))
	afterClear, _, _ := conv.Versions()
	if got := conv.State().NextSuggestion; got != "" {
		t.Fatalf("增量清空 next_suggestion 后应为空串，got %q", got)
	}
	if afterClear.Core <= afterUpdate.Core {
		t.Fatalf("增量清空 next_suggestion 应推进 Revs.Core：before=%d after=%d", afterUpdate.Core, afterClear.Core)
	}
}
