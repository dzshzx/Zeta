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
