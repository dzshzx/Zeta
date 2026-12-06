package hub

import (
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
)

// 回答到一半时结束对话（终端里的 /exit；手机聊天页「更多 → 结束对话」确认后发的就是它）：托管的进程退出、托管目录清掉，
// 对话不再忙、不再接着进程。闲着时结束见 TestConversationThroughCore 的最后一段。
func TestEndWhileAnswering(t *testing.T) {
	e := newE2E(t, `{"steps":[{"text":"开始了。"},{"pause":60000}]}
`)
	h := e.hub
	convID := h.NewChat()
	e.until(t, "打开新对话", func() bool { c := h.Conv(convID); return c != nil && !c.Opening })
	e.send(t, "停在半路")
	e.until(t, "开始回答", func() bool { return e.state.Busy && e.last() == "answer:开始了。" })
	pid := hostedPID(t, e.server.Home)

	e.do(t, func(conv *chat.Conversation) error { return conv.End(e.ctx()) })
	e.until(t, "结束后不再忙、不再接着进程", func() bool { return !e.state.Busy && !e.state.Process })
	pids := filepath.Join(e.server.Home, ".cache", host.LinuxName, "hosts", "*", "pid")
	e.until(t, "托管的进程退出、托管目录清掉", func() bool {
		left, _ := filepath.Glob(pids)
		return !running(pid) && len(left) == 0
	})
	h.CloseChat()
}
