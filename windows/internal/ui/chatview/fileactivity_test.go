package chatview

import (
	"fmt"
	"strings"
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

func TestFileActivityParsers(t *testing.T) {
	t.Run("read_claude_cat_n", func(t *testing.T) {
		lines := ParseReadLines("     10→package main\n     11→func main() {}", &items.FileActivity{Kind: items.FileActivityRead, StartLine: 10})
		if len(lines) != 2 || lines[0].Num != 10 || lines[0].Text != "package main" || lines[1].Num != 11 {
			t.Fatalf("unexpected ParseReadLines: %+v", lines)
		}
	})
	t.Run("read_agy_header", func(t *testing.T) {
		lines := ParseReadLines("Showing lines 5-6 of 20\nalpha\nbeta", &items.FileActivity{Kind: items.FileActivityRead})
		if len(lines) != 2 || lines[0].Num != 5 || lines[0].Text != "alpha" || lines[1].Num != 6 {
			t.Fatalf("unexpected Agy ParseReadLines: %+v", lines)
		}
	})
	t.Run("grep_entries", func(t *testing.T) {
		entries := ParseGrepEntries("a.go:12:foo := 1\n--\nb.go:3:4:bar := 2\nc.go")
		if len(entries) != 3 || entries[0].File != "a.go" || entries[0].Line != 12 || entries[0].Text != "foo := 1" ||
			entries[1].File != "b.go" || entries[1].Line != 3 || entries[1].Text != "bar := 2" ||
			entries[2].File != "c.go" || entries[2].Line != 0 {
			t.Fatalf("unexpected ParseGrepEntries: %+v", entries)
		}
	})
	t.Run("glob_paths", func(t *testing.T) {
		paths := ParseGlobPaths("Found 2 results\nsrc/a.go\nsrc/b.go")
		if len(paths) != 2 || paths[0] != "src/a.go" || paths[1] != "src/b.go" {
			t.Fatalf("unexpected ParseGlobPaths: %+v", paths)
		}
	})
	t.Run("list_dir_entries", func(t *testing.T) {
		entries := ParseDirEntries("total 16\ndrwxr-xr-x 2 u g 4096 Jan 1 00:00 cmd\nlrwxrwxrwx 1 u g 10 Jan 1 00:00 link -> real.go\nREADME.md\nSummary: 3 items")
		if len(entries) != 3 || !entries[0].IsDir || entries[0].Name != "cmd" || entries[1].IsDir || entries[1].Name != "link" || entries[2].IsDir || entries[2].Name != "README.md" {
			t.Fatalf("unexpected ParseDirEntries: %+v", entries)
		}
	})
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
	t.Run("read_preview_tail_preserves_running_line_number", func(t *testing.T) {
		var buf strings.Builder
		for i := 1; i <= 16; i++ {
			if i == 14 {
				buf.WriteString("   50→jumped-line\n")
			} else if i > 14 {
				fmt.Fprintf(&buf, "plain-after-%d\n", i)
			} else {
				fmt.Fprintf(&buf, "line-%d\n", i)
			}
		}
		win := parseReadPreview(strings.TrimSuffix(buf.String(), "\n"), &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1})
		if len(win.tail) != fileActPreviewTail {
			t.Fatalf("unexpected tail len: %d", len(win.tail))
		}
		// tail 包含第 13, 14(50→), 15(51), 16(52) 行
		if win.tail[1].Num != 50 || win.tail[2].Num != 51 || win.tail[3].Num != 52 {
			t.Fatalf("tail running line number not preserved: %+v", win.tail)
		}
	})
	t.Run("stat_fields", func(t *testing.T) {
		fields := ParseStatLines("Size: 4096\nMode: -rw-r--r--\nplain note")
		if len(fields) != 3 || fields[0].Key != "Size" || fields[0].Value != "4096" || fields[2].Key != "" || fields[2].Value != "plain note" {
			t.Fatalf("unexpected ParseStatLines: %+v", fields)
		}
	})
	t.Run("body_strips_head_and_trunc_mark", func(t *testing.T) {
		val := ToolDetailValue{Head: `{"pattern":"foo"}`, Text: "{\"pattern\":\"foo\"}\n\na.go:1:foo\n…"}
		body, clipped := FileActivityBody(items.Step{}, val, "zh-CN")
		if body != "a.go:1:foo" || !clipped {
			t.Fatalf("FileActivityBody = (%q, %v), want (%q, true)", body, clipped, "a.go:1:foo")
		}
	})
	t.Run("body_preserves_leading_blank_lines", func(t *testing.T) {
		val := ToolDetailValue{Head: `{"path":"/w/a.go"}`, Text: "{\"path\":\"/w/a.go\"}\n\n\npackage main"}
		body, clipped := FileActivityBody(items.Step{}, val, "zh-CN")
		if clipped || body != "\npackage main" {
			t.Fatalf("FileActivityBody = (%q, %v), want (%q, false)", body, clipped, "\npackage main")
		}
		lines := ParseReadLines(body, &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1})
		if len(lines) != 2 || lines[0].Num != 1 || lines[0].Text != "" || lines[1].Num != 2 || lines[1].Text != "package main" {
			t.Fatalf("leading blank line shifted line numbers: %+v", lines)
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

	var readBuf strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&readBuf, "%5d→line-%02d-content\n", i, i)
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
				Result:       readBuf.String(),
				FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 20, TotalLines: 100, Truncated: true},
			},
			{
				Kind:         items.Tool,
				ID:           "st-grep",
				Name:         "Grep",
				Title:        "搜 foo",
				Icon:         "search",
				Status:       items.ToolSuccess,
				Result:       "src/a.go:12:foo()\nsrc/b.go:8:foo()",
				FileActivity: &items.FileActivity{Kind: items.FileActivityGrep, MatchCount: 2, FileCount: 2},
			},
			{
				Kind:         items.Tool,
				ID:           "st-glob",
				Name:         "Glob",
				Title:        "找 *.go",
				Icon:         "search",
				Status:       items.ToolSuccess,
				Result:       "cmd/app/main.go\npkg/util.go",
				FileActivity: &items.FileActivity{Kind: items.FileActivityGlob, FileCount: 2},
			},
			{
				Kind:         items.Tool,
				ID:           "st-ls",
				Name:         "list_dir",
				Title:        "列目录 src",
				Icon:         "folder",
				Path:         "/w/src",
				Status:       items.ToolSuccess,
				Result:       "internal/\nmain.go",
				FileActivity: &items.FileActivity{Kind: items.FileActivityListDir, EntryCount: 2},
			},
			{
				Kind:         items.Tool,
				ID:           "st-stat",
				Name:         "stat",
				Title:        "查看文件信息",
				Icon:         "info",
				Path:         "/w/main.go",
				Status:       items.ToolSuccess,
				Result:       "Size: 1024\nLines: 100",
				FileActivity: &items.FileActivity{Kind: items.FileActivityStat, EntryCount: 2},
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

	// 点「查看完整内容」应触发 L3 弹窗回调
	uitest.Click(t, tt, locales.ChatFileActInspectFull())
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
