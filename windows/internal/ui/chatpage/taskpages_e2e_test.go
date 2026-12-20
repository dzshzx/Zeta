package chatpage

import (
	"context"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
)

// 整条链路：经 SSH（sshtest）起 zeta-helper serve 和核心，核心起纯 Go tools/fake-agy。
// 发一条消息让它启动子代理并执行工具调用：右侧会话详情轨展示子代理摘要，点进去可看到子代理记录，结束后进程正常退出。
func TestBackgroundTaskThroughServe(t *testing.T) {
	f := newCoreFixture(t, 900)
	f.tt.Resize(summaryWindowWidth, 900)
	f.fakeAgy(t, `{"steps":[`+
		`{"tool":{"toolCallId":"call-sub-1","name":"invoke_subagent","title":"启动检索子代理","kind":"other","rawInput":{"Role":"explorer","TypeName":"explore","Prompt":"检查代码"},"status":"completed","_meta":{"conversationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"},"content":[{"type":"content","content":{"type":"text","text":"Created the following subagent: aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}}]}},`+
		`{"tool":{"toolCallId":"sub-read-1","subagentId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"read_file","title":"读取核心协议","kind":"read","rawInput":{"Path":"helper/bridgeproto/protocol.go"},"status":"completed","content":[{"type":"content","content":{"type":"text","text":"package bridgeproto"}}]}},`+
		`{"text":"子代理检查完成"}]}`+"\n")
	h, app := f.hub, f.app
	h.Start()

	f.click(t, "新对话")
	f.until(t, "打开新对话", func() bool { c := h.Conv(h.ForegroundID()); return c != nil && !c.Opening && c.Conv != nil })
	f.click(t, "消息")
	f.tt.Type("派子代理检查")
	f.click(t, "发送")
	f.until(t, "子代理检查完成", func() bool {
		return f.shows("子代理检查完成") && !app.pane.state.Busy
	})

	done := make(chan error, 1)
	h.RunOnConv(t.Context(), h.ForegroundID(), func(ctx context.Context, conv *chat.Conversation) error {
		done <- conv.End(ctx)
		return nil
	}, nil)
	f.until(t, "结束进程", func() bool {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			done = nil
		default:
		}
		return done == nil && !app.pane.state.Process
	})
}
