package chatpage

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/ui"
)

// 整条链路（sshtest 上真起 zeta-helper serve 和核心，核心起纯 Go tools/fake-agy）走一遍收进核心的对话规则。

// 假 AGY 下发 ACP plan 通知列出清单：核心归并成 conv.state 的 todos（保留 priority 与完整 6 态），右侧会话详情轨自动展开并展示完整任务进度。
func TestTodosThroughCore(t *testing.T) {
	f := newCoreFixture(t, 860)
	f.tt.Resize(summaryWindowWidth, 860)
	f.fakeAgy(t, `{"steps":[{"plan":{"entries":[`+
		`{"content":"读登录页的代码","status":"completed","priority":"low"},`+
		`{"content":"修表单校验","status":"in_progress","priority":"high"},`+
		`{"content":"跑测试","status":"pending","priority":"medium"}]}},`+
		`{"text":"先列了清单"}]}
`)
	app := f.app
	f.hub.NewChat()
	f.until(t, "打开新对话", func() bool { return app.pane != nil && app.pane.src.Conv != nil && app.pane.connected })
	f.click(t, "消息")
	f.tt.Type("把登录页修好")
	f.tt.Key(0, ui.KeyEnter)
	f.until(t, "任务进度在右侧轨自动展开", func() bool {
		return f.shows("待办 2/3") && f.shows("任务进度") && f.shows("修表单校验")
	})
	if l := app.pane.state.Todos; len(l) != 3 || todoAt(l, sessionproto.TodoInProgress) != 1 || l[1].Content != "修表单校验" || l[1].Priority != "high" {
		t.Fatalf("核心给的清单：%+v", l)
	}
	f.see(t, "读登录页的代码", "跑测试")
	// 等这一轮答完再点击顶栏胶囊验证收起与重新展开：回答和状态行还在推来时布局会挪。
	f.until(t, "这一轮答完", func() bool { return !app.pane.state.Busy && f.shows("先列了清单") })
	f.click(t, "隐藏摘要")
	f.notSee(t, "任务进度", "读登录页的代码", "跑测试")
	f.see(t, "待办 2/3", "显示摘要")
	f.click(t, "显示摘要")
	f.see(t, "任务进度", "读登录页的代码", "跑测试")
}
