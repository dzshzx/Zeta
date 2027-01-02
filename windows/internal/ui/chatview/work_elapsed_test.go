package chatview

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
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

func TestWorkStepExitCodeDisplay(t *testing.T) {
	exitCode := func(v int) *int { return &v }
	ch := New()
	ch.SetItems([]items.Item{
		{
			ID:   "w1",
			Kind: items.Work,
			Steps: []items.Step{
				// 失败且带非零退出码（无耗时）：展示退出码文案
				{ID: "s-exit", Kind: items.Tool, Name: "Bash", Title: "check", Status: items.ToolFailed, ExitCode: exitCode(2)},
				// 失败且带非零退出码与耗时：退出码与耗时并列
				{ID: "s-exit-elapsed", Kind: items.Tool, Name: "Bash", Title: "deploy", Status: items.ToolFailed, ExitCode: exitCode(127), StartedAt: 30_000, EndedAt: 95_000},
				// 失败但退出码为 0 或缺失：回退显示「失败」
				{ID: "s-zero", Kind: items.Tool, Name: "Bash", Title: "zero", Status: items.ToolFailed, ExitCode: exitCode(0)},
				// 成功步骤即使误带非零退出码也不显示退出码
				{ID: "s-ok", Kind: items.Tool, Name: "Bash", Title: "ok", Status: items.ToolSuccess, ExitCode: exitCode(9)},
			},
		},
	})

	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.Frame()
	uitest.Click(t, tt, "调用 4 个工具 · 3 个失败")

	if !tt.HasText(locales.In("zh-Hans").ChatStepExitCode(2)) {
		t.Fatalf("中文界面应显示退出码 2，实际文字：%q", tt.Texts())
	}
	if !tt.HasText(locales.In("zh-Hans").ChatStepExitCode(127) + " · 1 分 05 秒") {
		t.Fatalf("中文界面带耗时应显示「退出码 127 · 1 分 05 秒」，实际文字：%q", tt.Texts())
	}
	if !tt.HasText(locales.In("zh-Hans").ChatStepFailed()) {
		t.Fatalf("退出码为 0 的失败步骤应回退显示「失败」，实际文字：%q", tt.Texts())
	}
	if tt.HasText(locales.In("zh-Hans").ChatStepExitCode(9)) {
		t.Fatalf("成功步骤不应显示退出码 9，实际文字：%q", tt.Texts())
	}

	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText(locales.In("en").ChatStepExitCode(2)) {
		t.Fatalf("英文界面应显示 Exit 2，实际文字：%q", tt.Texts())
	}
	if !tt.HasText(locales.In("en").ChatStepExitCode(127) + " · 1 min 05 s") {
		t.Fatalf("英文界面带耗时应显示 Exit 127 与耗时，实际文字：%q", tt.Texts())
	}
	if !tt.HasText(locales.In("en").ChatStepFailed()) {
		t.Fatalf("英文界面退出码为 0 的失败步骤应回退显示 Failed，实际文字：%q", tt.Texts())
	}
}

func TestThinkingStallHints(t *testing.T) {
	now := time.UnixMilli(100_000)
	ch := New()
	ch.Now = func() time.Time { return now }

	// 1. 0 字首包等待 >= 20s 显示「等待回复 · 25 秒」
	emptyThink := items.Item{
		ID:   "w-empty",
		Kind: items.Work,
		Steps: []items.Step{
			{ID: "t-empty", Kind: items.Thinking, Thinking: true, StartedAt: 100_000, Text: ""},
		},
	}
	ch.SetItems([]items.Item{emptyThink})
	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.Frame()
	if tt.HasText("等待回复") {
		t.Fatalf("未满 20s 不应显示等待回复：%q", tt.Texts())
	}
	now = time.UnixMilli(125_000)
	tt.Advance(25 * time.Second)
	if !tt.HasText("等待回复 · 25 秒") {
		t.Fatalf("0 字停顿 25s 应显示「等待回复 · 25 秒」，实际文字：%q", tt.Texts())
	}

	// 2. 已有正文后停顿 >= 20s 显示「已等待 X 秒」
	ch.WaitingPrompt = false
	ch.SetItems([]items.Item{
		{
			ID:   "w-text",
			Kind: items.Work,
			Steps: []items.Step{
				{ID: "t-text", Kind: items.Thinking, Thinking: true, StartedAt: 100_000, Text: "分析索引结构"},
			},
		},
	})
	tt.Frame()
	now = time.UnixMilli(170_000)
	tt.Advance(45 * time.Second)
	if !tt.HasText("已等待 45 秒") {
		t.Fatalf("有字停顿 45s 应显示「已等待 45 秒」，实际文字：%q", tt.Texts())
	}

	// 3. WaitingPrompt 时不显示停顿提示并重置追踪
	ch.WaitingPrompt = true
	if got := ch.runningStepElapsedText("zh-Hans", true, 70_000, 45_000, false); got != "1 分 10 秒" {
		t.Fatalf("WaitingPrompt 时应回退普通耗时，got=%q", got)
	}
	if st, _ := ch.trackThinkingProgress(&items.Step{ID: "t-text", Kind: items.Thinking, Thinking: true, Text: "分析索引结构"}, 170_000); st != 0 {
		t.Fatalf("WaitingPrompt 时应重置停顿计时，got=%d", st)
	}
}

func TestThinkingProgressEvictionOnPatchAndSetItems(t *testing.T) {
	ch := New()
	running1 := items.Step{ID: "t1", Kind: items.Thinking, Thinking: true, Text: "a"}
	running2 := items.Step{ID: "t2", Kind: items.Thinking, Thinking: true, Text: "b"}
	ch.SetItems([]items.Item{{ID: "w1", Kind: items.Work, Steps: []items.Step{running1, running2}}})
	ch.trackThinkingProgress(&running1, 1000)
	ch.trackThinkingProgress(&running2, 1000)

	// PatchSteps 结束 t1 时立即回收，保留仍在运行的 t2。
	finished1 := running1
	finished1.Thinking = false
	if err := ch.PatchSteps(0, items.StepPatch{ID: "w1", Updates: []items.StepPatchUpdate{{Index: 0, Step: finished1}}}); err != nil {
		t.Fatalf("PatchSteps failed: %v", err)
	}
	if _, ok := ch.thinkingProgress["t1"]; ok {
		t.Fatal("PatchSteps 结束思考步骤后应回收 t1 的 thinkingProgress")
	}
	if _, ok := ch.thinkingProgress["t2"]; !ok {
		t.Fatal("仍在运行的 t2 不应被误删")
	}

	// SetItems 仅保留新列表中仍为运行中的思考步骤 ID。
	ch.trackThinkingProgress(&items.Step{ID: "t-stale", Kind: items.Thinking, Thinking: true, Text: "c"}, 1000)
	ch.SetItems([]items.Item{{ID: "w1", Kind: items.Work, Steps: []items.Step{running2}}})
	if _, ok := ch.thinkingProgress["t-stale"]; ok {
		t.Fatal("SetItems 后应回收不在新列表中的 t-stale")
	}
	if _, ok := ch.thinkingProgress["t2"]; !ok {
		t.Fatal("SetItems 后仍应保留运行中的 t2")
	}
	ch.SetItems(nil)
	if len(ch.thinkingProgress) != 0 {
		t.Fatalf("SetItems(nil) 后 thinkingProgress 应为空，got=%v", ch.thinkingProgress)
	}
}

func TestThinkingProgressSpliceRollbackDynamicEmptyAndParity(t *testing.T) {
	ch := New()
	running1 := items.Step{ID: "t1", Kind: items.Thinking, Thinking: true, StartedAt: 100_000, Text: ""}
	running2 := items.Step{ID: "t2", Kind: items.Thinking, Thinking: true, StartedAt: 100_000, Text: "keep"}
	ch.SetItems([]items.Item{{ID: "w1", Kind: items.Work, Steps: []items.Step{running1, running2}}})
	ch.trackThinkingProgress(&running1, 100_000)
	ch.trackThinkingProgress(&running2, 100_000)

	// 1. Splice 删除仍在运行的 t1，但 add 中保留了 t2：t1 必须被回收，t2 应保留。
	if err := ch.Splice(0, 1, []items.Item{{ID: "w1", Kind: items.Work, Steps: []items.Step{running2}}}); err != nil {
		t.Fatalf("Splice failed: %v", err)
	}
	if _, ok := ch.thinkingProgress["t1"]; ok {
		t.Fatal("Splice 删除运行中的思考步骤 t1 后应回收其 thinkingProgress")
	}
	if _, ok := ch.thinkingProgress["t2"]; !ok {
		t.Fatal("Splice add 中仍运行的 t2 应保留 thinkingProgress")
	}

	// 2. 时钟回拨时夹住 lastAdvanceMs，不产生负停顿也不阻塞后续正常计时。
	ch.trackThinkingProgress(&running2, 90_000)
	if got, _ := ch.trackThinkingProgress(&running2, 110_000); got != 20_000 {
		t.Fatalf("时钟回拨后应从 90s 重新计时，20s 后 stalledMs=%d want=20000", got)
	}

	// 3. C9 跨端一致性：0 字等待 >20s 与有字等待一样使用 stalledMs（而非 total elapsedMs）。
	if got := ch.runningStepElapsedText("zh-Hans", true, 90_000, 25_000, true); got != "等待回复 · 25 秒" {
		t.Fatalf("0 字停顿应按停顿秒数显示「等待回复 · 25 秒」，got=%q", got)
	}

	// 4. runningStepElapsed 每次 tick 动态重新评估 empty（0 字 -> 有字）。
	now := time.UnixMilli(100_000)
	ch.Now = func() time.Time { return now }
	emptyStep := items.Step{ID: "t-dyn", Kind: items.Thinking, Thinking: true, StartedAt: 100_000, Text: ""}
	ch.SetItems([]items.Item{{ID: "w-dyn", Kind: items.Work, Steps: []items.Step{emptyStep}}})
	tt := tester.New(t, func() { ch.View() }, 900, 600)
	tt.Frame()
	now = time.UnixMilli(125_000)
	tt.Advance(25 * time.Second)
	if !tt.HasText("等待回复 · 25 秒") {
		t.Fatalf("0 字停顿 25s 应显示「等待回复 · 25 秒」，实际文字：%q", tt.Texts())
	}
	nonEmpty := emptyStep
	nonEmpty.Text = "开始推导"
	if err := ch.PatchSteps(0, items.StepPatch{ID: "w-dyn", Updates: []items.StepPatchUpdate{{Index: 0, Step: nonEmpty}}}); err != nil {
		t.Fatalf("PatchSteps failed: %v", err)
	}
	// 先在 t=125s 渲染一帧以记录新正文起点，再推进 21s。
	tt.Frame()
	now = time.UnixMilli(146_000)
	tt.Advance(21 * time.Second)
	if !tt.HasText("已等待 21 秒") {
		t.Fatalf("动态变为有字并再停顿 21s 后应显示「已等待 21 秒」，实际文字：%q", tt.Texts())
	}
}
