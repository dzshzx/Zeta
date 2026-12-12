package chat

import (
	"context"
	"strings"
	"testing"
)

// 新对话里在线时选好的模型（conv.model 已经送到核心）：核心那份没了以后（核心重启，还没发过消息的对话随它没了），
// 重连时按 key 打开答 conversation_gone，照新对话再开的那次在 choices 里带着这个模型，核心照它起进程
// （带 --model，见 helper 的 TestModelChoiceSurvivesHandover）。
func TestAModelChosenOnlineGoesWithTheReopenAfterTheCoreLostIt(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h/p"})
	if err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"key":"k-new"}`))
	sonnet := "sonnet"
	if err := conv.SetModel(context.Background(), &sonnet); err != nil {
		t.Fatal(err)
	}
	if calls := link.took(); len(calls) != 2 || calls[1] != (call{"conv.model", `{"conv":"w1","value":"sonnet"}`}) {
		t.Fatalf("在线选模型：%v", calls)
	}

	link.mu.Lock()
	link.errs = map[string]error{"conv.open": codeErr{code: "conversation_gone"}}
	link.onCall = func(string, map[string]any) { // 只有第一次（带 key 的）答 conversation_gone
		link.mu.Lock()
		defer link.mu.Unlock()
		link.errs = nil
	}
	link.mu.Unlock()
	client.Disconnected()
	if err := client.Reconnected(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 2 || !strings.Contains(calls[0].params, `"key":"k-new"`) {
		t.Fatalf("应先按 key 打开：%v", calls)
	}
	if reopen := calls[1]; reopen.method != "conv.open" || strings.Contains(reopen.params, `"key"`) ||
		!strings.Contains(reopen.params, `"choices":{"model":"sonnet"}`) {
		t.Fatalf("核心那份没了以后照新对话打开，该带着选的模型：%v", reopen)
	}
}

func TestSetHarnessClearsLaunchChoicesBeforeReopen(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/h/p"})
	if err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"key":"k-new"}`))
	if err := conv.SetAgent(context.Background(), "reviewer"); err != nil {
		t.Fatal(err)
	}
	if err := conv.SetSandbox(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","ultracode":{"on":false,"available":true}}`))
	if err := conv.SetUltracode(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if err := conv.SetHarness(context.Background(), "agy"); err != nil {
		t.Fatal(err)
	}
	if u := conv.State().Ultracode; u != nil {
		t.Fatalf("切工具后不该留着 Ultracode：%+v", u)
	}
	link.took()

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
		t.Fatal(err)
	}
	calls := link.took()
	if len(calls) != 2 {
		t.Fatalf("重连应先按 key 打开再以新对话重开：%v", calls)
	}
	reopen := calls[1]
	if reopen.method != "conv.open" || strings.Contains(reopen.params, `"agent"`) || strings.Contains(reopen.params, `"sandbox"`) || strings.Contains(reopen.params, `"ultracode"`) {
		t.Fatalf("切引擎后重开不应残留旧 agent、sandbox 或 ultracode：%v", reopen)
	}
	if !strings.Contains(reopen.params, `"harness":"agy"`) {
		t.Fatalf("切引擎后重开应保留新 harness：%v", reopen)
	}
}

// 本地连接可以先收到核心切好工具后的状态，再收到操作成功。此时不能清掉新工具的速度。
func TestHarnessReplyKeepsReportedSpeed(t *testing.T) {
	link := &fakeLink{}
	client := NewClient(link, nil)
	conv, err := client.Open(context.Background(), Spec{Cwd: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.state","conv":"w1","full":true,"harness":"claude"}`))
	link.onCall = func(method string, _ map[string]any) {
		if method == "conv.harness" {
			client.Handle(line(`{"type":"conv.state","conv":"w1","harness":"codex","speed":"default"}`))
		}
	}
	if err := conv.SetHarness(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	if s := conv.State(); s.Speed == nil || *s.Speed != "default" {
		t.Fatalf("切到 %s 后速度丢失", s.Harness)
	}
}
