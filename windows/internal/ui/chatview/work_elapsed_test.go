package chatview

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestWorkStepElapsedDisplay(t *testing.T) {
	now := time.UnixMilli(100_000)
	ch := New()
	ch.Now = func() time.Time { return now }
	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				// 已完成且耗时 < 1 秒：不显示耗时
				{ID: "s-fast", Kind: items.Tool, Name: "Read", Title: "读取 fast.go", Status: items.ToolSuccess, StartedAt: 10_000, EndedAt: 10_500},
				// 已完成且耗时 >= 1 秒：在状态旁显示耗时
				{ID: "s-done", Kind: items.Tool, Name: "Bash", Title: "跑单测", Status: items.ToolSuccess, StartedAt: 20_000, EndedAt: 25_000},
				// 失败且耗时 >= 1 秒：在失败旁显示耗时
				{ID: "s-fail", Kind: items.Tool, Name: "Bash", Title: "发布", Status: items.ToolFailed, StartedAt: 30_000, EndedAt: 95_000},
				// 运行中：摘要行与步骤行都显示已执行时间，并随时间推进更新
				{ID: "s-run", Kind: items.Tool, Name: "Bash", Title: "等待部署", Status: items.ToolRunning, StartedAt: 17_000},
			},
		},
	})

	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.Frame()

	if !tt.HasText("1 分 23 秒") {
		t.Fatalf("运行中步骤应显示 1 分 23 秒，实际文字：%q", tt.Texts())
	}
	uitest.Click(t, tt, "正在处理第 4 步 · 等待部署")
	if !tt.HasText("5 秒") {
		t.Fatalf("耗时 5 秒的已完成步骤应显示「5 秒」，实际文字：%q", tt.Texts())
	}
	if tt.HasText("已完成") {
		t.Fatalf("已完成步骤不应再显示「已完成」标签，实际文字：%q", tt.Texts())
	}
	if !tt.HasText("失败 · 1 分 05 秒") {
		t.Fatalf("耗时 65 秒的失败步骤应显示「失败 · 1 分 05 秒」，实际文字：%q", tt.Texts())
	}
	if tt.HasText("0 秒") {
		t.Fatalf("不足 1 秒的已完成步骤不应显示 0 秒，实际文字：%q", tt.Texts())
	}

	now = time.UnixMilli(102_000)
	tt.Advance(2 * time.Second)
	if !tt.HasText("1 分 25 秒") {
		t.Fatalf("推进 2 秒后运行中步骤应更新为 1 分 25 秒，实际文字：%q", tt.Texts())
	}
}
