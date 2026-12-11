package chatview

import (
	"bytes"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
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
	tt := tester.New(func(c *ui.Context) {
		builds++
		ch.View(c)
	}, 800, 600)
	tt.Frame()
	if !tt.HasText("Bash") {
		t.Fatalf("未找到进行中的单步工作组标题：%q", tt.Texts())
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

// 等待权限审批时，运行中的文件编辑步骤（editStepRow）应暂停图标呼吸重绘。
func TestEditStepPausesAnimationWhileWaitingPrompt(t *testing.T) {
	widget.SetAnimationsPaused(false)
	widget.SetAnimationsSlow(false)
	t.Cleanup(func() {
		widget.SetAnimationsPaused(false)
		widget.SetAnimationsSlow(false)
	})

	fixedNow := time.UnixMilli(100_000)
	ch := New()
	ch.Now = func() time.Time { return fixedNow }
	ch.ExpandWork = true
	ch.WaitingPrompt = true
	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				{
					ID:        "e1",
					Kind:      items.Tool,
					Name:      "Edit",
					Icon:      "edit",
					Title:     "编辑 main.go",
					Status:    items.ToolRunning,
					StartedAt: fixedNow.Add(-2 * time.Second).UnixMilli(),
					Diff: &items.Diff{
						Path: "/w/main.go",
						Hunks: []items.Hunk{
							{Lines: []items.Line{{Kind: items.Added, Text: "x := 1"}}},
						},
					},
				},
			},
		},
	})

	tt := tester.New(func(c *ui.Context) { ch.View(c) }, 800, 600)
	tt.Frame()
	if !tt.HasText("编辑 main.go") {
		t.Fatalf("未渲染文件编辑步骤：%q", tt.Texts())
	}
	beforeWait := append([]byte(nil), tt.Image().Pix...)
	tt.Advance(400 * time.Millisecond)
	afterWait := tt.Image().Pix
	if !bytes.Equal(beforeWait, afterWait) {
		t.Fatal("WaitingPrompt=true 时，文件编辑步骤图标不应继续呼吸重绘")
	}

	ch.WaitingPrompt = false
	tt.Frame()
	beforeRun := append([]byte(nil), tt.Image().Pix...)
	// 呼吸动画是 16 步对称三角波，推进奇数步（3 * StepTick）保证不会落到与起始相位对称的相同透明度。
	tt.Advance(3 * widget.StepTick)
	afterRun := tt.Image().Pix
	if bytes.Equal(beforeRun, afterRun) {
		t.Fatal("WaitingPrompt=false 时，运行中的文件编辑步骤图标应恢复呼吸重绘")
	}
}
