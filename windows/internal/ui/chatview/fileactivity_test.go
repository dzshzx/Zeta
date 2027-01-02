package chatview

import (
	"fmt"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestFileActivityBadgesAllFiveKinds(t *testing.T) {
	tests := []struct {
		name   string
		fa     *items.FileActivity
		status items.ToolStatus
		want   string
	}{
		{
			name:   "read_full_lines",
			fa:     &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 45, TotalLines: 45},
			status: items.ToolSuccess,
			want:   locales.ChatFileActLines(45),
		},
		{
			name:   "read_partial_range_of_total",
			fa:     &items.FileActivity{Kind: items.FileActivityRead, StartLine: 10, EndLine: 50, TotalLines: 200, Truncated: true},
			status: items.ToolSuccess,
			want:   locales.ChatFileActLineRangeOf(10, 50, 200),
		},
		{
			name:   "read_range_without_total",
			fa:     &items.FileActivity{Kind: items.FileActivityRead, StartLine: 20, EndLine: 60},
			status: items.ToolSuccess,
			want:   locales.ChatFileActLineRange(20, 60),
		},
		{
			name:   "grep_matches_and_files",
			fa:     &items.FileActivity{Kind: items.FileActivityGrep, MatchCount: 12, FileCount: 3},
			status: items.ToolSuccess,
			want:   locales.ChatFileActMatchesInFiles(12, 3),
		},
		{
			name:   "grep_files_only",
			fa:     &items.FileActivity{Kind: items.FileActivityGrep, FileCount: 4},
			status: items.ToolSuccess,
			want:   locales.ChatFileActFiles(4),
		},
		{
			name:   "grep_zero_matches",
			fa:     &items.FileActivity{Kind: items.FileActivityGrep},
			status: items.ToolSuccess,
			want:   locales.ChatFileActMatches(0),
		},
		{
			name:   "glob_files",
			fa:     &items.FileActivity{Kind: items.FileActivityGlob, FileCount: 8},
			status: items.ToolSuccess,
			want:   locales.ChatFileActFiles(8),
		},
		{
			name:   "list_dir_entries",
			fa:     &items.FileActivity{Kind: items.FileActivityListDir, EntryCount: 15},
			status: items.ToolSuccess,
			want:   locales.ChatFileActEntries(15),
		},
		{
			name:   "stat_entries",
			fa:     &items.FileActivity{Kind: items.FileActivityStat, EntryCount: 3},
			status: items.ToolSuccess,
			want:   locales.ChatFileActEntries(3),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FileActivityBadge(tc.fa, tc.status); got != tc.want {
				t.Fatalf("FileActivityBadge = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFileActivityDisplayHelpers(t *testing.T) {
	t.Run("join_path_posix_and_windows", func(t *testing.T) {
		if got := JoinPath("/w/src", "main.go"); got != "/w/src/main.go" {
			t.Fatalf("JoinPath posix = %q", got)
		}
		if got := JoinPath("/w/src/", "main.go"); got != "/w/src/main.go" {
			t.Fatalf("JoinPath posix trailing slash = %q", got)
		}
		if got := JoinPath(`C:\work\src`, "main.go"); got != `C:\work\src\main.go` {
			t.Fatalf("JoinPath windows = %q", got)
		}
		if got := JoinPath(`C:\work\src\`, "main.go"); got != `C:\work\src\main.go` {
			t.Fatalf("JoinPath windows trailing backslash = %q", got)
		}
		if got := JoinPath(`C:\work`, `D:\other.go`); got != `D:\other.go` {
			t.Fatalf("JoinPath windows abs = %q", got)
		}
	})
	t.Run("grep_loc", func(t *testing.T) {
		if got := GrepLoc(items.FileActivityGrepEntry{Path: "a.go", Line: 42}); got != "a.go:42" {
			t.Fatalf("GrepLoc with line = %q", got)
		}
		if got := GrepLoc(items.FileActivityGrepEntry{Path: "a.go"}); got != "a.go" {
			t.Fatalf("GrepLoc without line = %q", got)
		}
	})
	t.Run("read_gutter_width", func(t *testing.T) {
		w2 := ReadGutterWidth([]items.FileActivityReadLine{{Num: 5}}, 6)
		w4 := ReadGutterWidth([]items.FileActivityReadLine{{Num: 1024}}, 6)
		if w2 != 22 || w4 != 38 {
			t.Fatalf("ReadGutterWidth = (%v, %v), want (22, 38)", w2, w4)
		}
	})
}

func TestFileActivityL1BadgeL2HeadTailAndCallbacks(t *testing.T) {
	ch := New()
	var jumpedPath string
	var jumpedStart, jumpedEnd int
	ch.OnOpenFileAt = func(p string, startLine, endLine int) {
		jumpedPath, jumpedStart, jumpedEnd = p, startLine, endLine
	}
	var inspected items.Step
	ch.OpenFileActivity = func(s items.Step) {
		inspected = s
	}

	readLines := make([]items.FileActivityReadLine, 0, 10)
	for i := 1; i <= 6; i++ {
		readLines = append(readLines, items.FileActivityReadLine{Num: i, Text: fmt.Sprintf("line-%02d-content", i)})
	}
	for i := 17; i <= 20; i++ {
		readLines = append(readLines, items.FileActivityReadLine{Num: i, Text: fmt.Sprintf("line-%02d-content", i)})
	}

	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-fa",
		Steps: []items.Step{
			{
				Kind:         items.Tool,
				ID:           "st-read",
				Name:         "Read",
				Title:        "读 main.go",
				Icon:         "code",
				Path:         "/w/main.go",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 20, TotalLines: 100, Truncated: true},
				FileActivityPreview: &items.FileActivityView{
					Kind:      items.FileActivityRead,
					ReadLines: readLines,
					HeadCount: 6,
					Omitted:   10,
				},
			},
			{
				Kind:         items.Tool,
				ID:           "st-grep",
				Name:         "Grep",
				Title:        "搜 foo",
				Icon:         "search",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityGrep, MatchCount: 2, FileCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind: items.FileActivityGrep,
					GrepEntries: []items.FileActivityGrepEntry{
						{Path: "src/a.go", Line: 12, Text: "foo()"},
						{Path: "src/b.go", Line: 8, Text: "foo()"},
					},
				},
			},
			{
				Kind:         items.Tool,
				ID:           "st-glob",
				Name:         "Glob",
				Title:        "找 *.go",
				Icon:         "search",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityGlob, FileCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind:      items.FileActivityGlob,
					GlobPaths: []string{"cmd/app/main.go", "pkg/util.go"},
				},
			},
			{
				Kind:         items.Tool,
				ID:           "st-ls",
				Name:         "list_dir",
				Title:        "列目录 src",
				Icon:         "folder",
				Path:         "/w/src",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityListDir, EntryCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind: items.FileActivityListDir,
					DirEntries: []items.FileActivityDirEntry{
						{Name: "internal", IsDir: true},
						{Name: "main.go", IsDir: false},
					},
				},
			},
			{
				Kind:         items.Tool,
				ID:           "st-stat",
				Name:         "stat",
				Title:        "查看文件信息",
				Icon:         "info",
				Path:         "/w/main.go",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityStat, EntryCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind: items.FileActivityStat,
					StatFields: []items.FileActivityStatField{
						{Key: "Size", Value: "1024"},
						{Key: "Lines", Value: "100"},
					},
				},
			},
		},
	}})

	// 展开整个工作组以核验 L1 行尾计数徽标
	ch.flag("work:wk-fa", false).Set(true)
	tt := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch.View() })
	}, 900, 1200)
	tt.Frame()

	for _, wantBadge := range []string{
		locales.ChatFileActLineRangeOf(1, 20, 100),
		locales.ChatFileActMatchesInFiles(2, 2),
		locales.ChatFileActFiles(2),
		locales.ChatFileActEntries(2),
	} {
		if !tt.HasText(wantBadge) {
			t.Fatalf("L1 缺少行尾计数徽标 %q；界面文字：%q", wantBadge, tt.Texts())
		}
	}

	// 展开 read 步骤：验证 L2 头 6 行 + 省略 10 行 + 尾 4 行结构化预览
	ch.flag("step:st-read", false).Set(true)
	tester.Refresh(tt)
	if !tt.HasText("line-01-content") || !tt.HasText("line-06-content") || !tt.HasText("line-17-content") || !tt.HasText("line-20-content") {
		t.Fatalf("L2 预览缺少头尾内容：%q", tt.Texts())
	}
	if tt.HasText("line-10-content") {
		t.Fatalf("L2 中间省略行不应直接渲染：%q", tt.Texts())
	}
	if !tt.HasText(locales.ChatOmittedLines(10)) {
		t.Fatalf("L2 缺少折叠省略提示 %q：%q", locales.ChatOmittedLines(10), tt.Texts())
	}

	// 点「在工作区打开」应直达右侧工作区回调并携带起止行号
	uitest.Click(t, tt, locales.ChatFileActOpenInWorkspace())
	if jumpedPath != "/w/main.go" || jumpedStart != 1 || jumpedEnd != 20 {
		t.Fatalf("read 跳转工作区参数不对：path=%q start=%d end=%d", jumpedPath, jumpedStart, jumpedEnd)
	}

	// 点「在工作区查看完整内容」应触发工作区检视回调（中缝省略条仅作纯提示，不再充当重复点击入口）
	uitest.Click(t, tt, locales.ChatFileActInspectInWorkspace())
	if inspected.ID != "st-read" {
		t.Fatalf("L3 全量检视回调未收到 st-read，实际 %q", inspected.ID)
	}

	// 展开其余 4 类（grep/glob/list_directory/stat）均正常渲染结构化 L2 预览
	for _, id := range []string{"st-grep", "st-glob", "st-ls", "st-stat"} {
		ch.flag("step:"+id, false).Set(true)
	}
	tester.Refresh(tt)
	for _, want := range []string{"src/a.go:12", "cmd/app/main.go", "internal/", "Size"} {
		if !tt.HasText(want) {
			t.Fatalf("L2 预览缺少 %q；界面文字：%q", want, tt.Texts())
		}
	}
}

func TestFileActivityL2EmptyViewAndWrapToggleReactivity(t *testing.T) {
	wrap := false
	ch := New()
	ch.WrapLines = func() bool { return wrap }
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-wrap",
		Steps: []items.Step{
			{
				Kind:         items.Tool,
				ID:           "st-empty",
				Name:         "Grep",
				Title:        "搜 empty",
				Icon:         "search",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityGrep},
				FileActivityPreview: &items.FileActivityView{
					Kind:  items.FileActivityGrep,
					Empty: true,
				},
			},
			{
				Kind:         items.Tool,
				ID:           "st-read-wrap",
				Name:         "Read",
				Title:        "读 long.go",
				Icon:         "code",
				Path:         "/w/long.go",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 1, TotalLines: 1},
				FileActivityPreview: &items.FileActivityView{
					Kind: items.FileActivityRead,
					ReadLines: []items.FileActivityReadLine{
						{Num: 1, Text: "const message = \"a very long line that responds to wrap toggle reactivity\""},
					},
				},
			},
		},
	}})
	ch.flag("work:wk-wrap", false).Set(true)
	ch.flag("step:st-empty", false).Set(true)
	ch.flag("step:st-read-wrap", false).Set(true)

	tt := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch.View() })
	}, 360, 600)
	tt.Frame()
	if !tt.HasText(locales.ChatFileActEmpty()) {
		t.Fatalf("Empty=true 应展示空态提示 %q；界面文字：%q", locales.ChatFileActEmpty(), tt.Texts())
	}

	const longLine = `const message = "a very long line that responds to wrap toggle reactivity"`
	lineUnwrapped, ok := tt.AccessNamed(longLine)
	if !ok {
		t.Fatalf("未找到 read 测试行；界面文字：%q", tt.Texts())
	}
	wrap = true
	tester.Refresh(tt)
	lineWrapped, ok := tt.AccessNamed(longLine)
	if !ok {
		t.Fatalf("切换换行后未找到 read 测试行；界面文字：%q", tt.Texts())
	}
	if lineWrapped.Bounds.H <= lineUnwrapped.Bounds.H {
		t.Fatalf("开启换行后长行高度应增大：unwrapped=%+v wrapped=%+v", lineUnwrapped.Bounds, lineWrapped.Bounds)
	}
}

func TestFileActivityL2SkipsRPCWhenResultNotInDetail(t *testing.T) {
	ch := New()
	rpcCalls := 0
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		rpcCalls++
		return ToolDetailValue{Text: `{"pattern":"secret-input-should-not-leak"}`}, nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-empty",
		Steps: []items.Step{
			{
				Kind:           items.Tool,
				ID:             "grep-empty",
				Name:           "Grep",
				Title:          "搜 nothing",
				Icon:           "search",
				Status:         items.ToolSuccess,
				HasDetail:      true,
				ResultInDetail: false,
				FileActivity:   &items.FileActivity{Kind: items.FileActivityGrep},
			},
		},
	}})
	ch.flag("step:grep-empty", false).Set(true)
	tt := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch.View() })
	}, 900, 600)
	tt.Frame()
	if rpcCalls != 0 {
		t.Fatalf("ResultInDetail=false 不应触发 L2 tool_detail RPC，实际 calls=%d", rpcCalls)
	}
	if tt.HasText("secret-input-should-not-leak") {
		t.Fatalf("不应把工具入参泄漏渲染为文件活动正文：%q", tt.Texts())
	}
	if !tt.HasText(locales.ChatFileActEmpty()) {
		t.Fatalf("空输出应展示空态提示 %q；界面文字：%q", locales.ChatFileActEmpty(), tt.Texts())
	}
}

func TestToolDetailStoreSkipsDegradedAndAsyncMissingDiff(t *testing.T) {
	store := NewToolDetailStore(1 << 20)
	k := ToolDetailKey{Scope: "s1", StepID: "st1", Locale: "zh-CN", Full: false}
	if store.PutDetail(k, ToolDetailValue{Text: "tmp", Degraded: true}) {
		t.Fatalf("PutDetail 不应缓存 Degraded=true 条目")
	}
	if store.Len() != 0 {
		t.Fatalf("Degraded=true 后缓存应为空，实际 Len=%d", store.Len())
	}

	ch := New()
	ch.ToolDetails = store
	ch.ToolDetailScope = func() string { return "s1" }
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		return ToolDetailValue{Text: "diff-missing", Diff: nil}, nil
	}
	tt := tester.New(t, func() {
		ch.asyncStepDetailValue("st-diff", "zh-CN", false, false, true, "v1")
	}, 200, 100)
	tt.Frame()
	ch.detailPending.Wait()
	diffKey := ToolDetailKey{Scope: "s1", StepID: "st-diff", Locale: "zh-CN", WantDiff: true, DetailVer: "v1", Full: false}
	if _, ok := store.Get(diffKey); ok {
		t.Fatalf("WantDiff=true 且返回 Diff==nil 时不应写入 ToolDetailStore")
	}
}

func TestFileActivityPlainTextFallbackAndDegradedSafety(t *testing.T) {
	stepInDetail := items.Step{
		Kind:           items.Tool,
		ID:             "st-plain",
		Name:           "Read",
		Status:         items.ToolSuccess,
		Result:         "inline-fallback",
		HasDetail:      true,
		ResultInDetail: true,
		FileActivity:   &items.FileActivity{Kind: items.FileActivityRead},
	}

	// 1. Degraded=true 且无 Result/View 时绝不泄漏 Head 或 Text（参数 JSON）。
	if got := FileActivityPlainText(stepInDetail, ToolDetailValue{
		Head:     `{"path":"/secret"}`,
		Text:     `{"path":"/secret"}`,
		Degraded: true,
	}, "zh-CN"); got != "" {
		t.Fatalf("Degraded=true 且 ResultInDetail=true 应返回空串，实际 %q", got)
	}
	stepInline := stepInDetail
	stepInline.ResultInDetail = false
	if got := FileActivityPlainText(stepInline, ToolDetailValue{
		Text:     `{"path":"/secret"}`,
		Degraded: true,
	}, "zh-CN"); got != "inline-fallback" {
		t.Fatalf("Degraded=true 且 ResultInDetail=false 应回退 ResultSaid，实际 %q", got)
	}

	// 2. 非降级且 View==nil、Result=="" 时安全剥离 Head 与换行分隔符。
	for _, sep := range []string{"\r\n\r\n", "\n\n", "\r\n", "\n"} {
		got := FileActivityPlainText(stepInDetail, ToolDetailValue{
			Head: "HEAD",
			Text: "HEAD" + sep + "alpha\r\nbeta\r\n",
		}, "zh-CN")
		if got != "alpha\r\nbeta\r\n" {
			t.Fatalf("sep=%q 剥离 Head 失败，实际 %q", sep, got)
		}
	}
	if got := FileActivityPlainText(stepInDetail, ToolDetailValue{Head: "HEAD", Text: "HEAD"}, "zh-CN"); got != "" {
		t.Fatalf("Text==Head 应返回空串，实际 %q", got)
	}

	// 3. FileActivityPlainLines 去掉末尾 \r。
	lines := FileActivityPlainLines("line1\r\nline2\r\n")
	if len(lines) != 2 || lines[0] != "line1" || lines[1] != "line2" {
		t.Fatalf("FileActivityPlainLines 结果不对：%q", lines)
	}

	// 4. L2 渲染：非降级纯文本兜底显示等宽文本行，降级空结果不泄漏参数 JSON。
	ch := New()
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		if stepID == "st-plain-ok" {
			return ToolDetailValue{
				Head: `{"path":"/w/plain.txt"}`,
				Text: "{\"path\":\"/w/plain.txt\"}\n\nplain-body-line-1\r\nplain-body-line-2",
			}, nil
		}
		return ToolDetailValue{
			Head:     `{"path":"/w/secret.txt"}`,
			Text:     `{"path":"/w/secret.txt"}`,
			Degraded: true,
		}, nil
	}
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-plain",
		Steps: []items.Step{
			{
				Kind:           items.Tool,
				ID:             "st-plain-ok",
				Name:           "Read",
				Title:          "读 plain.txt",
				Icon:           "code",
				Path:           "/w/plain.txt",
				Status:         items.ToolSuccess,
				HasDetail:      true,
				ResultInDetail: true,
				FileActivity:   &items.FileActivity{Kind: items.FileActivityRead},
			},
			{
				Kind:           items.Tool,
				ID:             "st-plain-deg",
				Name:           "Read",
				Title:          "读 secret.txt",
				Icon:           "code",
				Path:           "/w/secret.txt",
				Status:         items.ToolSuccess,
				HasDetail:      true,
				ResultInDetail: true,
				FileActivity:   &items.FileActivity{Kind: items.FileActivityRead},
			},
		},
	}})
	ch.flag("work:wk-plain", false).Set(true)
	ch.flag("step:st-plain-ok", false).Set(true)
	ch.flag("step:st-plain-deg", false).Set(true)
	tt := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch.View() })
	}, 900, 900)
	tt.Frame()
	ch.detailPending.Wait()
	tt.Frame()
	if !tt.HasText("plain-body-line-1") || !tt.HasText("plain-body-line-2") {
		t.Fatalf("L2 无 View 时应渲染剥离 Head 后的纯文本兜底：%q", tt.Texts())
	}
	if tt.HasText(`{"path":"/w/plain.txt"}`) || tt.HasText(`{"path":"/w/secret.txt"}`) {
		t.Fatalf("L2 不应泄漏 Head 或降级参数 JSON：%q", tt.Texts())
	}
	if !tt.HasText(locales.ChatFileActEmpty()) {
		t.Fatalf("降级且无正文时应展示空态提示：%q", tt.Texts())
	}
}

func TestFileActivityThreeTierThresholds(t *testing.T) {
	makeLines := func(prefix string, from, to int) []items.FileActivityReadLine {
		out := make([]items.FileActivityReadLine, 0, to-from+1)
		for i := from; i <= to; i++ {
			out = append(out, items.FileActivityReadLine{Num: i, Text: fmt.Sprintf("%s-%02d", prefix, i)})
		}
		return out
	}

	ch := New()
	var fullCalls int
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		if stepID == "st-mid" {
			if full {
				fullCalls++
				return ToolDetailValue{
					FileActivityView: &items.FileActivityView{
						Kind:      items.FileActivityRead,
						ReadLines: makeLines("mid", 1, 25),
					},
				}, nil
			}
			return ToolDetailValue{
				FileActivityView: &items.FileActivityView{
					Kind:      items.FileActivityRead,
					ReadLines: append(makeLines("mid", 1, 6), makeLines("mid", 23, 25)...),
					HeadCount: 6,
					Omitted:   16,
				},
			}, nil
		}
		return ToolDetailValue{}, nil
	}
	var inspectedID string
	ch.OnOpenFileAt = func(string, int, int) {}
	ch.OpenFileActivity = func(s items.Step) { inspectedID = s.ID }

	longSample := append(makeLines("long", 1, 6), makeLines("long", 58, 60)...)

	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-tiers",
		Steps: []items.Step{
			{
				Kind:         items.Tool,
				ID:           "st-short",
				Name:         "Read",
				Title:        "读 short.go",
				Icon:         "code",
				Path:         "/w/short.go",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 5, TotalLines: 5},
				FileActivityPreview: &items.FileActivityView{
					Kind:      items.FileActivityRead,
					ReadLines: makeLines("short", 1, 5),
				},
			},
			{
				Kind:           items.Tool,
				ID:             "st-mid",
				Name:           "Read",
				Title:          "读 mid.go",
				Icon:           "code",
				Path:           "/w/mid.go",
				Status:         items.ToolSuccess,
				HasDetail:      true,
				ResultInDetail: true,
				FileActivity:   &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 25, TotalLines: 25},
			},
			{
				Kind:         items.Tool,
				ID:           "st-long",
				Name:         "Read",
				Title:        "读 long.go",
				Icon:         "code",
				Path:         "/w/long.go",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 60, TotalLines: 60},
				FileActivityPreview: &items.FileActivityView{
					Kind:      items.FileActivityRead,
					ReadLines: longSample,
					HeadCount: 6,
					Omitted:   51,
				},
			},
		},
	}})

	ch.flag("work:wk-tiers", false).Set(true)
	// 1. 短结果（≤10 行且未截断）：完整展示，无省略条，无展开/工作区底栏。
	ch.flag("step:st-short", false).Set(true)
	tt := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch.View() })
	}, 900, 1200)
	tt.Frame()
	if !tt.HasText("short-01") || !tt.HasText("short-05") {
		t.Fatalf("短结果未完整展示：%q", tt.Texts())
	}
	if tt.HasText(locales.ChatFileActInspectInWorkspace()) || tt.HasText(locales.ChatFileActExpandAllLines(5)) {
		t.Fatalf("短结果不应展示多余底栏：%q", tt.Texts())
	}

	// 2. 中短结果（11-40 行且未截断）：中缝纯视觉标注省略 16 行（非按钮），底栏原位展开 25 行。
	ch.flag("step:st-short", false).Set(false)
	ch.flag("step:st-mid", false).Set(true)
	tester.Refresh(tt)
	ch.detailPending.Wait()
	tt.Frame()
	if !tt.HasText(locales.ChatOmittedLines(16)) {
		t.Fatalf("中短结果缺少中缝省略提示：%q", tt.Texts())
	}
	if _, isBtn := tt.AccessByRole(ui.RoleButton, locales.ChatOmittedLines(16)); isBtn {
		t.Fatalf("中缝省略提示应为纯视觉分割线，不应渲染为按钮")
	}
	if tt.HasText(locales.ChatFileActInspectInWorkspace()) {
		t.Fatalf("中短结果不应直接跳工作区底栏：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatFileActExpandAllLines(25))
	ch.detailPending.Wait()
	tt.Frame()
	if fullCalls != 1 {
		t.Fatalf("中短结果原位展开应拉取一次 full=true，实际 %d", fullCalls)
	}
	if !tt.HasText("mid-13") || !tt.HasText(locales.ChatCollapse()) {
		t.Fatalf("原位展开后应展示中间行与收起按钮：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatCollapse())
	if tt.HasText("mid-13") || !tt.HasText(locales.ChatFileActExpandAllLines(25)) {
		t.Fatalf("收起后应恢复头尾预览与展开底栏：%q", tt.Texts())
	}

	// 3. 长结果（>40 行）：中缝纯视觉省略 51 行，底栏单一「在工作区查看完整内容」入口。
	ch.flag("step:st-mid", false).Set(false)
	ch.flag("step:st-long", false).Set(true)
	tester.Refresh(tt)
	if !tt.HasText(locales.ChatOmittedLines(51)) {
		t.Fatalf("长结果缺少中缝省略提示：%q", tt.Texts())
	}
	if tt.HasText(locales.ChatFileActExpandAllLines(60)) {
		t.Fatalf("长结果不应出现原位展开按钮：%q", tt.Texts())
	}
	uitest.Click(t, tt, locales.ChatFileActInspectInWorkspace())
	if inspectedID != "st-long" {
		t.Fatalf("长结果底栏应触发 OpenFileActivity(st-long)，实际 %q", inspectedID)
	}
}

func TestFileActivityDegradedInlineExpandAndTruncatedNoInspectFallback(t *testing.T) {
	// 1. full=true 返回 Degraded=true 且无 Result/View 时，原位展开绝不能把已有预览清空。
	ch := New()
	ch.LoadToolDetailFull = func(stepID, locale string, full bool) (ToolDetailValue, error) {
		return ToolDetailValue{Text: `{"path":"/w/deg.go"}`, Degraded: full}, nil
	}
	ch.OpenFileActivity = func(items.Step) {}
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-deg-inline",
		Steps: []items.Step{{
			Kind:           items.Tool,
			ID:             "st-deg-mid",
			Name:           "Read",
			Title:          "读 deg.go",
			Icon:           "code",
			Path:           "/w/deg.go",
			Status:         items.ToolSuccess,
			HasDetail:      true,
			ResultInDetail: true,
			FileActivity:   &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 20, TotalLines: 20},
		}},
	}})
	// 预置 L2 预览在 toolDetails 缓存里，模拟仅 full=true 走旧适配器降级。
	ch.toolDetails["st-deg-mid"] = &DetailEntry{
		id:             "st-deg-mid",
		resultInDetail: true,
		done:           true,
		val: ToolDetailValue{
			FileActivityView: &items.FileActivityView{
				Kind: items.FileActivityRead,
				ReadLines: []items.FileActivityReadLine{
					{Num: 1, Text: "keep-head-line"},
					{Num: 20, Text: "keep-tail-line"},
				},
				HeadCount: 1,
				Omitted:   18,
			},
		},
	}
	ch.flag("work:wk-deg-inline", false).Set(true)
	ch.flag("step:st-deg-mid", false).Set(true)
	tt := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch.View() })
	}, 900, 800)
	tt.Frame()
	uitest.Click(t, tt, locales.ChatFileActExpandAllLines(20))
	ch.detailPending.Wait()
	tt.Frame()
	if !tt.HasText("keep-head-line") || !tt.HasText("keep-tail-line") {
		t.Fatalf("降级 full=true 不应清空已有预览：%q", tt.Texts())
	}

	// 2. 未接线 OpenFileActivity 且 Truncated=true 时，底栏仍须给出纯文本截断提示。
	ch2 := New()
	ch2.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "wk-trunc-noinspect",
		Steps: []items.Step{{
			Kind:         items.Tool,
			ID:           "st-trunc",
			Name:         "Read",
			Title:        "读 trunc.go",
			Icon:         "code",
			Path:         "/w/trunc.go",
			Status:       items.ToolSuccess,
			FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 3, TotalLines: 100, Truncated: true},
			FileActivityPreview: &items.FileActivityView{
				Kind:      items.FileActivityRead,
				ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "trunc-head"}},
			},
		}},
	}})
	ch2.flag("work:wk-trunc-noinspect", false).Set(true)
	ch2.flag("step:st-trunc", false).Set(true)
	tt2 := tester.New(t, func() {
		ui.Box().Style().Children(func() { ch2.View() })
	}, 900, 600)
	tt2.Frame()
	if !tt2.HasText(locales.ChatFileActFullTruncatedSimple()) {
		t.Fatalf("无 OpenFileActivity 且截断时应展示截断提示：%q", tt2.Texts())
	}
}
