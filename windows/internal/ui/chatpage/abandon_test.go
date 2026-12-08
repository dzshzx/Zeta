package chatpage

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
)

// goneChat 打开新对话后让窗格拿着一个中枢里已经没有的对话编号，模拟发请求时对话已被关掉或换走。
func goneChat(t *testing.T) (*chatFixture, *chatPane) {
	t.Helper()
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	p.convID = "gone"
	return f, p
}

// 发送时对话已经不在了：字放回输入框，说没发出去，不悄悄丢掉。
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

// 回应确认卡时对话已经不在了：卡片不再一直「发送中」，可以再点。
func TestAnswerUnlocksTheCardWhenTheChatIsGone(t *testing.T) {
	f, p := goneChat(t)
	p.form.id = "r1"
	f.app.answer(p, prompt.Prompt{RequestID: "r1"}, prompt.Reply{Kind: prompt.ReplyAllow})
	f.tt.Frame()
	if p.form.sending || p.failed == nil {
		t.Fatalf("对话不在了：sending=%v，原因 %v", p.form.sending, p.failed)
	}
}

// 协同工作板载入更早的帖子时对话已经不在了：不再一直显示正在载入，说出原因。
func TestSwarmEarlierStopsLoadingWhenTheChatIsGone(t *testing.T) {
	f, p := goneChat(t)
	v := newSwarmView(f.app.scope.Child())
	f.app.loadSwarmEarlier(p, v)
	f.tt.Frame()
	if v.loadingEarlier || v.earlierError == "" {
		t.Fatalf("对话不在了：loadingEarlier=%v，原因 %q", v.loadingEarlier, v.earlierError)
	}
}
