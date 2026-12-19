package transcript

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func TestFileActivityKindsAndSizeUnder120B(t *testing.T) {
	// 1. Read with Claude toolUseResult rich counts (even when Result is clipped at 6000 chars)
	clipped := strings.Repeat("x\n", 100) + fsutil.TruncMark
	readStep := &Step{
		Kind:   StepTool,
		ID:     "r1",
		Name:   "Read",
		Input:  rawJSON(`{"file_path":"/repo/main.go","offset":10,"limit":50}`),
		Status: ToolSuccess,
		Result: clipped,
		fileMeta: &ToolUseResult{
			File: &ToolUseResultFile{
				FilePath:   "/repo/main.go",
				StartLine:  10,
				NumLines:   50,
				TotalLines: 420,
			},
		},
	}
	readStep.derive()
	if readStep.FileActivity == nil || readStep.FileActivity.Kind != FileActivityRead {
		t.Fatalf("read FileActivity = %+v", readStep.FileActivity)
	}
	if readStep.FileActivity.StartLine != 10 || readStep.FileActivity.EndLine != 59 || readStep.FileActivity.TotalLines != 420 || !readStep.FileActivity.Truncated {
		t.Fatalf("unexpected read FileActivity: %+v", readStep.FileActivity)
	}

	// 2. Agy read_file header parsing
	agyRead := &Step{
		Kind:   StepTool,
		ID:     "r2",
		Name:   "read_file",
		Input:  rawJSON(`{"Path":"/repo/a.go"}`),
		Status: ToolSuccess,
		Result: "Showing lines 1-200 of 548\npackage main\n",
	}
	agyRead.derive()
	if agyRead.FileActivity == nil || agyRead.FileActivity.StartLine != 1 || agyRead.FileActivity.EndLine != 200 || agyRead.FileActivity.TotalLines != 548 || !agyRead.FileActivity.Truncated {
		t.Fatalf("agy read FileActivity = %+v", agyRead.FileActivity)
	}

	// 3. Grep with Claude toolUseResult
	grepStep := &Step{
		Kind:   StepTool,
		ID:     "g1",
		Name:   "Grep",
		Input:  rawJSON(`{"pattern":"HunkGapLines","path":"/repo/hub"}`),
		Status: ToolSuccess,
		Result: clipped,
		fileMeta: &ToolUseResult{
			Mode:       "content",
			NumFiles:   7,
			NumMatches: 23,
			Truncated:  true,
		},
	}
	grepStep.derive()
	if grepStep.FileActivity == nil || grepStep.FileActivity.Kind != FileActivityGrep || grepStep.FileActivity.FileCount != 7 || grepStep.FileActivity.MatchCount != 23 || !grepStep.FileActivity.Truncated {
		t.Fatalf("grep FileActivity = %+v", grepStep.FileActivity)
	}

	// 4. Glob
	globStep := &Step{
		Kind:   StepTool,
		ID:     "gl1",
		Name:   "Glob",
		Input:  rawJSON(`{"pattern":"**/*.go","path":"/repo"}`),
		Status: ToolSuccess,
		Result: "a.go\nb.go\nc.go\n",
	}
	globStep.derive()
	if globStep.FileActivity == nil || globStep.FileActivity.Kind != FileActivityGlob || globStep.FileActivity.FileCount != 3 || globStep.FileActivity.Truncated {
		t.Fatalf("glob FileActivity = %+v", globStep.FileActivity)
	}

	// 5. list_dir (Agy) and Codex exec_command list_path
	listDirStep := &Step{
		Kind:   StepTool,
		ID:     "ld1",
		Name:   "list_dir",
		Input:  rawJSON(`{"DirectoryPath":"/repo/helper"}`),
		Status: ToolSuccess,
		Result: "conv/\ntranscript/\nserve.go\n",
	}
	listDirStep.derive()
	if listDirStep.Icon != IconFolder || listDirStep.FileActivity == nil || listDirStep.FileActivity.Kind != FileActivityListDir || listDirStep.FileActivity.EntryCount != 3 {
		t.Fatalf("list_dir step = icon:%q fa:%+v", listDirStep.Icon, listDirStep.FileActivity)
	}

	codexListStep := &Step{
		Kind:   StepTool,
		ID:     "ld2",
		Name:   "exec_command",
		Input:  rawJSON(`{"command":"ls /repo","list_path":"/repo"}`),
		Status: ToolSuccess,
		Result: "total 16\nREADME.md\ngo.mod\n",
	}
	codexListStep.derive()
	if codexListStep.Icon != IconFolder || codexListStep.FileActivity == nil || codexListStep.FileActivity.Kind != FileActivityListDir || codexListStep.FileActivity.EntryCount != 2 {
		t.Fatalf("codex list_path step = icon:%q fa:%+v", codexListStep.Icon, codexListStep.FileActivity)
	}

	// 6. ToolSearch and LSP must NOT be treated as ToolGrep / FileActivity
	for _, name := range []string{"ToolSearch", "LSP"} {
		st := &Step{Kind: StepTool, ID: "x", Name: name, Input: rawJSON(`{"query":"foo"}`), Status: ToolSuccess, Result: "ok"}
		st.derive()
		if st.FileActivity != nil {
			t.Errorf("%s should be excluded from FileActivity, got %+v", name, st.FileActivity)
		}
		if def, ok := harnessdef.ToolNamed(name); !ok || def.Kind == harnessdef.ToolGrep {
			t.Errorf("%s ToolKind = %q, must not be ToolGrep", name, def.Kind)
		}
	}

	// 7. Wire JSON size strictly < 120B for every FileActivity kind (including stat reserved)
	samples := []FileActivity{
		*readStep.FileActivity,
		*grepStep.FileActivity,
		*globStep.FileActivity,
		*listDirStep.FileActivity,
		{Kind: FileActivityStat, TotalLines: 120, Truncated: false},
	}
	for _, fa := range samples {
		b, err := json.Marshal(fa)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) >= 120 {
			t.Errorf("FileActivity(%s) serialized to %d bytes (>=120B): %s", fa.Kind, len(b), b)
		}
	}

	// 8. stepDetailVer changes when FileActivity changes
	s1 := *readStep
	v1 := stepDetailVer(&s1)
	s2 := *readStep
	fa2 := *readStep.FileActivity
	fa2.TotalLines = 999
	s2.FileActivity = &fa2
	v2 := stepDetailVer(&s2)
	if v1 == v2 {
		t.Fatalf("stepDetailVer must change when FileActivity changes (both %s)", v1)
	}
}

func TestCommandTitleSkipsHashComments(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want string
	}{
		{"leading-comment", "# check git status\ngit status", "git status"},
		{"comment-then-cd", "# enter dir\ncd /repo && go test ./...", "go test ./..."},
		{"cd-then-comment", "cd /repo\n# run tests\ngo test ./...", "go test ./..."},
		{"only-comments", "# only comment\n# second", "# only comment"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, _ := json.Marshal(map[string]any{"command": tc.cmd})
			got := PresentLook("Bash", in, "zh-Hans").Title
			if got != tc.want {
				t.Errorf("title = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPhoneShellOutcomeAndExitCode(t *testing.T) {
	okStep := &Step{
		Kind:   StepTool,
		ID:     "ps1",
		Name:   "mcp__zeta-phone-use__shell",
		Input:  rawJSON(`{"command":"getprop ro.product.model"}`),
		Status: ToolSuccess,
		Result: "line1\nXiaomi 17\n",
	}
	okStep.derive()
	if okStep.Outcome != "Xiaomi 17" || okStep.ExitCode != nil {
		t.Fatalf("phone shell success: outcome=%q exit=%v", okStep.Outcome, okStep.ExitCode)
	}

	failStep := &Step{
		Kind:   StepTool,
		ID:     "ps2",
		Name:   "mcp__zeta-phone-use__shell",
		Input:  rawJSON(`{"command":"false"}`),
		Status: ToolFailed,
		Result: "permission denied\nExit code 13",
	}
	failStep.derive()
	if failStep.Outcome != "permission denied" || failStep.ExitCode == nil || *failStep.ExitCode != 13 {
		t.Fatalf("phone shell failed: outcome=%q exit=%v", failStep.Outcome, failStep.ExitCode)
	}
}

func TestPhoneToolsSemanticIconsAndLocalizedTitles(t *testing.T) {
	allPhoneTools := []string{
		"shell", "release_gui", "screen", "tap", "long_press", "swipe", "scroll",
		"type_text", "press_key", "wait", "open_app", "show_to_user", "screen_record",
		BrowserTool, "clipboard", "find_apps", "device_state", "media", "clock",
		"system_setting", "app_control", "device_info", "logcat", "app_tools", "app_tool",
		"edit_note", "search_personal", "view_media", "edit_calendar",
		"create_scheduled_task", "list_scheduled_tasks", "update_scheduled_task",
		"delete_scheduled_task", "run_scheduled_task", "report_scheduled_run",
	}
	distinctIcons := map[ToolIcon]bool{}
	for _, tool := range allPhoneTools {
		zh := PresentLook("mcp__zeta-phone-use__"+tool, rawJSON(`{}`), "zh-Hans")
		en := PresentLook("mcp__zeta-phone-use__"+tool, rawJSON(`{}`), "en")
		if zh.Title == "手机 · "+tool || zh.TitleCode == "chatToolPhone" {
			t.Errorf("phone tool %q fell back to generic title %q", tool, zh.Title)
		}
		if en.Title == "" || en.Title == "Phone · "+tool {
			t.Errorf("phone tool %q en title = %q", tool, en.Title)
		}
		distinctIcons[zh.Icon] = true
	}
	if len(distinctIcons) < 12 {
		t.Errorf("expected rich semantic icons for phone tools, got only %d distinct icons: %v", len(distinctIcons), distinctIcons)
	}
}
