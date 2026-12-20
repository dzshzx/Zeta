package chatview

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
)

func TestWorkAgyNativeStepCapabilities(t *testing.T) {
	ch := New()
	var openedPath string
	var openedStart, openedEnd int
	ch.OnOpenFileAt = func(path string, start, end int) {
		openedPath, openedStart, openedEnd = path, start, end
	}
	line := 42
	exitCode := 2
	sec := 3
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w-agy-native",
		Steps: []items.Step{
			{
				Kind:          items.Thinking,
				ID:            "th-1",
				Text:          "核对多文件修改和终端输出",
				Seconds:       &sec,
				ThoughtTokens: 1500,
			},
			{
				Kind:   items.Tool,
				ID:     "t-inprog",
				Name:   "run_command",
				Title:  "执行构建",
				Status: items.ToolInProgress,
			},
			{
				Kind:   items.Tool,
				ID:     "t-rich",
				Name:   "edit_files",
				Title:  "更新多个文件",
				Status: items.ToolSuccess,
				Diffs: []items.Diff{
					{Path: "/work/a.go", Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "var a = 1"}}}}},
					{Path: "/work/b.go", Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, Text: "var b = 2"}}}}},
				},
				Locations: []items.ToolLocation{
					{Path: "/work/a.go", Line: &line},
				},
				Terminals: []items.ToolTerminalBlock{
					{
						TerminalID: "term-1",
						Command:    "go test ./...",
						Cwd:        "/work",
						Output:     "FAIL pkg/a",
						ExitCode:   &exitCode,
					},
				},
			},
		},
	}})

	tt := newTester(t, ch, 900, 900, false)
	tt.Frame()
	// 展开工作组，验证 ToolInProgress 运行中态、ThoughtTokens、多 Diff、Location 点击跳转与 Terminal 块展示。
	ch.flag("work:w-agy-native", false).Set(true)
	ch.editOpen("t-rich").Set(true)
	tt.Frame()

	for _, want := range []string{
		locales.ChatThoughtTokens("1.5k"),
		"/work/a.go",
		"/work/b.go",
		"/work/a.go:42",
		"go test ./...",
		"FAIL pkg/a",
		locales.ChatStepExitCode(2),
	} {
		if !tt.HasText(want) {
			t.Fatalf("缺少 AGY 原生步骤渲染 %q：%q", want, tt.Texts())
		}
	}

	uitest.Click(t, tt, "/work/a.go:42")
	if openedPath != "/work/a.go" || openedStart != 42 || openedEnd != 42 {
		t.Fatalf("点击 Location 跳转参数不符：path=%q start=%d end=%d", openedPath, openedStart, openedEnd)
	}
}
