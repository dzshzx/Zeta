package chatview

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 进行中的工作组步骤图标呼吸与空回答跳动点都在绘制层按 StepTick 重画，不触发整窗视图树重建。
func TestRunningWorkAndTypingDotsDoNotRebuildView(t *testing.T) {
	widget.SetAnimationsPaused(false)
	t.Cleanup(func() { widget.SetAnimationsPaused(false) })

	ch := New()
	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				{ID: "s1", Kind: items.Tool, Name: "Bash", Status: items.ToolRunning, Input: map[string]any{"description": "跑测试"}},
			},
		},
		{ID: "a1", Kind: items.Answer, Streaming: true},
	})

	builds := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ch.View(c)
	}, 800, 600)
	tt.Frame()
	if !tt.HasText("正在处理第 1 步") {
		t.Fatalf("未找到进行中的工作组标题：%q", tt.Texts())
	}

	baseBuilds := builds
	tt.Advance(time.Second)
	if builds != baseBuilds {
		t.Fatalf("运行中工作组与等待点动画 1 秒内重建了 %d 次视图树，期望 0 次", builds-baseBuilds)
	}

	widget.SetAnimationsPaused(true)
	tt.Frame()
	baseBuilds = builds
	tt.Advance(2 * time.Second)
	if builds != baseBuilds {
		t.Fatalf("窗口不可见时仍重建了 %d 次视图树，期望 0 次", builds-baseBuilds)
	}
}
