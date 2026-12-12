package chatpage

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
)

func goneChat(t *testing.T) (*chatFixture, *chatPane) {
	t.Helper()
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	p.convID = "gone"
	return f, p
}

func TestSendPutsTheDraftBackWhenTheChatIsGone(t *testing.T) {
	f, p := goneChat(t)
	if !f.app.sendWith("你好", nil) {
		t.Fatal("没发")
	}
	f.tt.Frame()
	if p.draft != "你好" || p.failed == nil {
		t.Fatalf("对话不在了：输入框 %q，原因 %v", p.draft, p.failed)
	}
	if got := f.sent("conv.send"); got != nil {
		t.Fatalf("不该发出去：%v", got)
	}
}

func TestAnswerUnlocksTheCardWhenTheChatIsGone(t *testing.T) {
	f, p := goneChat(t)
	p.form.id = "r1"
	f.app.answer(p, prompt.Prompt{RequestID: "r1"}, prompt.Reply{Kind: prompt.ReplyAllow})
	f.tt.Frame()
	if p.form.sending || p.failed == nil {
		t.Fatalf("对话不在了：sending=%v，原因 %v", p.form.sending, p.failed)
	}
}

func TestSwarmEarlierStopsLoadingWhenTheChatIsGone(t *testing.T) {
	f, p := goneChat(t)
	v := newSwarmView(f.app.scope.Child())
	f.app.loadSwarmEarlier(p, v)
	f.tt.Frame()
	if v.loadingEarlier || v.earlierError == "" {
		t.Fatalf("对话不在了：loadingEarlier=%v，原因 %q", v.loadingEarlier, v.earlierError)
	}
}
