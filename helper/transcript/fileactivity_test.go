package transcript

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func TestFileActivityAgyPreambleAndTimestampStripping(t *testing.T) {
	// 1. AGY read_file with Created At / Completed At + Showing lines header
	readRaw := "Created At: 2026-12-21T08:09:51+08:00\nCompleted At: 2026-12-21T08:09:55+08:00\nShowing lines 45-47 of 143\n-rw------- 1 ubuntu ubuntu 3264 Dec 20 11:07 .env\n-rw-r--r-- 1 ubuntu ubuntu 276 Dec 20 10:58 Dockerfile\nREADME.md"
	readStep := &Step{
		Kind:   StepTool,
		ID:     "agy-ts-read",
		Name:   "read_file",
		Input:  rawJSON(`{"Path":"/tmp/output.txt","StartLine":45}`),
		Status: ToolSuccess,
		Result: readRaw,
	}
	readStep.derive()
	if readStep.FileActivity == nil || readStep.FileActivity.StartLine != 45 || readStep.FileActivity.EndLine != 47 || readStep.FileActivity.TotalLines != 143 || !readStep.FileActivity.Truncated {
		t.Fatalf("agy read with timestamps FileActivity = %+v", readStep.FileActivity)
	}
	rv := ParseFileActivityView(FileActivityRead, readRaw, 45, false)
	if rv == nil || len(rv.ReadLines) != 3 || rv.ReadLines[0].Num != 45 || !strings.Contains(rv.ReadLines[0].Text, ".env") {
		t.Fatalf("agy read view leaked preamble: %+v", rv)
	}

	// 2. AGY byte-truncated Partial read header
	partialRaw := "Partial read (lines 1-780 of 780). Showing bytes 0-46080 of 115056 in /tmp/SKILL.md\nline-a\nline-b"
	partialStep := &Step{
		Kind:   StepTool,
		ID:     "agy-partial-read",
		Name:   "read_file",
		Input:  rawJSON(`{"Path":"/tmp/SKILL.md"}`),
		Status: ToolSuccess,
		Result: partialRaw,
	}
	partialStep.derive()
	if partialStep.FileActivity == nil || partialStep.FileActivity.StartLine != 1 || partialStep.FileActivity.EndLine != 2 || partialStep.FileActivity.TotalLines != 780 || !partialStep.FileActivity.Truncated {
		t.Fatalf("agy partial read FileActivity = %+v", partialStep.FileActivity)
	}
	pv := ParseFileActivityView(FileActivityRead, partialRaw, 1, false)
	if pv == nil || len(pv.ReadLines) != 2 || pv.ReadLines[0].Num != 1 || pv.ReadLines[0].Text != "line-a" {
		t.Fatalf("agy partial read view leaked header: %+v", pv)
	}

	// 3. Ordinary user file starting with "Created At:" without Showing lines must NOT be stripped
	userFileRaw := "Created At: 2026-12-21T08:09:51+08:00\nhello world"
	uv := ParseFileActivityView(FileActivityRead, userFileRaw, 1, false)
	if uv == nil || len(uv.ReadLines) != 2 || !strings.HasPrefix(uv.ReadLines[0].Text, "Created At:") {
		t.Fatalf("ordinary user file should keep Created At line: %+v", uv)
	}

	// 4. Non-read tools (grep, glob, list_directory, stat) strip AGY ISO timestamp headers cleanly
	grepRaw := "Created At: 2026-12-21T08:09:51+08:00\nCompleted At: 2026-12-21T08:09:55+08:00\nsrc/a.go:12:match one\nsrc/b.go:34:match two\n"
	grepStep := &Step{Kind: StepTool, ID: "agy-ts-grep", Name: "grep_search", Input: rawJSON(`{"query":"match"}`), Status: ToolSuccess, Result: grepRaw}
	grepStep.derive()
	if grepStep.FileActivity == nil || grepStep.FileActivity.MatchCount != 2 || grepStep.FileActivity.FileCount != 2 {
		t.Fatalf("grep with timestamps = %+v", grepStep.FileActivity)
	}
	gv := ParseFileActivityView(FileActivityGrep, grepRaw, 0, false)
	if gv == nil || len(gv.GrepEntries) != 2 || gv.GrepEntries[0].Path != "src/a.go" {
		t.Fatalf("grep view leaked timestamps: %+v", gv)
	}

	globRaw := "Created At: 2026-12-21T08:09:51+08:00\nCompleted At: 2026-12-21T08:09:55+08:00\na.go\nb.go\n"
	globStep := &Step{Kind: StepTool, ID: "agy-ts-glob", Name: "find_by_name", Input: rawJSON(`{"pattern":"*.go"}`), Status: ToolSuccess, Result: globRaw}
	globStep.derive()
	if globStep.FileActivity == nil || globStep.FileActivity.FileCount != 2 {
		t.Fatalf("glob with timestamps = %+v", globStep.FileActivity)
	}
	glv := ParseFileActivityView(FileActivityGlob, globRaw, 0, false)
	if glv == nil || len(glv.GlobPaths) != 2 || glv.GlobPaths[0] != "a.go" {
		t.Fatalf("glob view leaked timestamps: %+v", glv)
	}

	lsRaw := "Created At: 2026-12-21T08:09:51+08:00\nCompleted At: 2026-12-21T08:09:55+08:00\nREADME.md\nsrc/\n"
	lsStep := &Step{Kind: StepTool, ID: "agy-ts-ls", Name: "list_dir", Input: rawJSON(`{"DirectoryPath":"/repo"}`), Status: ToolSuccess, Result: lsRaw}
	lsStep.derive()
	if lsStep.FileActivity == nil || lsStep.FileActivity.EntryCount != 2 {
		t.Fatalf("list_dir with timestamps = %+v", lsStep.FileActivity)
	}
	lsv := ParseFileActivityView(FileActivityListDir, lsRaw, 0, false)
	if lsv == nil || len(lsv.DirEntries) != 2 || lsv.DirEntries[0].Name != "README.md" {
		t.Fatalf("list_dir view leaked timestamps: %+v", lsv)
	}
}

func TestFileActivityKindsAndSizeUnder120B(t *testing.T) {
	// 1. read_file with toolUseResult rich counts (even when Result is clipped at 6000 chars)
	clipped := strings.Repeat("x\n", 100) + fsutil.TruncMark
	readStep := &Step{
		Kind:   StepTool,
		ID:     "r1",
		Name:   "read_file",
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

	// 3. grep_search with toolUseResult
	grepStep := &Step{
		Kind:   StepTool,
		ID:     "g1",
		Name:   "grep_search",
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

	// 4. find_by_name
	globStep := &Step{
		Kind:   StepTool,
		ID:     "gl1",
		Name:   "find_by_name",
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

	// 6. Non-file tools must NOT be treated as ToolGrep / FileActivity
	for _, name := range []string{"search_web", "manage_task"} {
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
			got := PresentLook("run_command", in, "zh-Hans").Title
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
		"shell", "release_gui", "run_gui_task", "screen", "tap", "long_press", "swipe", "scroll",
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

func TestParseFileActivityViewAllKindsAndPreview(t *testing.T) {
	// 1. Read: Antigravity header + cat -n continuous numbering + CRLF + TruncMark
	readBody := "Showing lines 10-15 of 42\r\n" +
		"    10→alpha\r\n" +
		"plain after 10\r\n" +
		"    20\tbeta\r\n" +
		"plain after 20\r\n" +
		fsutil.TruncMark
	rv := ParseFileActivityView(FileActivityRead, readBody, 1, false)
	if rv.Kind != FileActivityRead || rv.Empty || rv.Omitted != 0 || rv.HeadCount != 0 || len(rv.ReadLines) != 4 {
		t.Fatalf("read full view unexpected: %+v", rv)
	}
	wantRead := []FileActivityReadLine{
		{Num: 10, Text: "alpha"},
		{Num: 11, Text: "plain after 10"},
		{Num: 20, Text: "beta"},
		{Num: 21, Text: "plain after 20"},
	}
	for i, w := range wantRead {
		if rv.ReadLines[i] != w {
			t.Errorf("ReadLines[%d] = %+v, want %+v", i, rv.ReadLines[i], w)
		}
	}

	// Read: leading blank line preserved when no header
	leadBlank := ParseFileActivityView(FileActivityRead, "\nline2\nline3\n", 1, false)
	if len(leadBlank.ReadLines) != 3 || leadBlank.ReadLines[0] != (FileActivityReadLine{Num: 1, Text: ""}) || leadBlank.ReadLines[1].Num != 2 {
		t.Fatalf("leading blank line shifted: %+v", leadBlank.ReadLines)
	}

	// Read: previewOnly sampling (20 lines -> 6 head + 3 tail, 11 omitted) + long line clipped only in preview
	longLine := strings.Repeat("a", 300)
	var b strings.Builder
	b.WriteString("Showing lines 50-69 of 100\n")
	b.WriteString(longLine + "\n")
	for i := 1; i < 20; i++ {
		b.WriteString("line\n")
	}
	rp := ParseFileActivityView(FileActivityRead, b.String(), 1, true)
	if rp.HeadCount != FileActivityPreviewHead || rp.Omitted != 11 || len(rp.ReadLines) != FileActivityPreviewHead+FileActivityPreviewTail {
		t.Fatalf("read preview unexpected: head=%d omitted=%d len=%d", rp.HeadCount, rp.Omitted, len(rp.ReadLines))
	}
	if rp.ReadLines[0].Num != 50 || rp.ReadLines[6].Num != 67 || rp.ReadLines[8].Num != 69 {
		t.Fatalf("read preview line numbers unexpected: first=%+v tail0=%+v last=%+v", rp.ReadLines[0], rp.ReadLines[6], rp.ReadLines[8])
	}
	if !strings.HasSuffix(rp.ReadLines[0].Text, "…") || len([]rune(rp.ReadLines[0].Text)) > fileActivityPreviewMaxLineRunes+1 {
		t.Fatalf("read preview should clip oversized single line, len=%d", len([]rune(rp.ReadLines[0].Text)))
	}
	rf := ParseFileActivityView(FileActivityRead, b.String(), 1, false)
	if rf.Omitted != 0 || rf.HeadCount != 0 || len(rf.ReadLines) != 20 || rf.ReadLines[0].Text != longLine {
		t.Fatalf("read full should keep all lines verbatim: omitted=%d len=%d firstLen=%d", rf.Omitted, len(rf.ReadLines), len(rf.ReadLines[0].Text))
	}

	// Read: empty & header-only
	if v := ParseFileActivityView(FileActivityRead, "", 1, false); !v.Empty || len(v.ReadLines) != 0 {
		t.Fatalf("empty read unexpected: %+v", v)
	}
	if v := ParseFileActivityView(FileActivityRead, "Showing lines 1-0 of 0\n", 1, false); !v.Empty {
		t.Fatalf("header-only read should be Empty: %+v", v)
	}

	// 2. Grep: col, line-only, Windows drive path, headers/separators skipped, match containing "Summary:" kept
	grepBody := strings.Join([]string{
		"Found 4 results",
		"Summary: matched files",
		"a.go:12:4:  hello: world  ",
		"b.go:7:plain match",
		"--",
		`C:\repo\c.go:9:2:win hit`,
		"Summary:1:keep this match",
		"only/path.go",
	}, "\n")
	gv := ParseFileActivityView(FileActivityGrep, grepBody, 0, false)
	if gv.Kind != FileActivityGrep || gv.Empty || len(gv.GrepEntries) != 5 {
		t.Fatalf("grep view unexpected: %+v", gv)
	}
	if gv.GrepEntries[0] != (FileActivityGrepEntry{Path: "a.go", Line: 12, Col: 4, Text: "hello: world"}) {
		t.Errorf("grep[0] = %+v", gv.GrepEntries[0])
	}
	if gv.GrepEntries[1] != (FileActivityGrepEntry{Path: "b.go", Line: 7, Col: 0, Text: "plain match"}) {
		t.Errorf("grep[1] = %+v", gv.GrepEntries[1])
	}
	if gv.GrepEntries[2] != (FileActivityGrepEntry{Path: `C:\repo\c.go`, Line: 9, Col: 2, Text: "win hit"}) {
		t.Errorf("grep[2] = %+v", gv.GrepEntries[2])
	}
	if gv.GrepEntries[3] != (FileActivityGrepEntry{Path: "Summary", Line: 1, Col: 0, Text: "keep this match"}) {
		t.Errorf("grep[3] = %+v", gv.GrepEntries[3])
	}
	if gv.GrepEntries[4] != (FileActivityGrepEntry{Path: "only/path.go"}) {
		t.Errorf("grep[4] = %+v", gv.GrepEntries[4])
	}
	for _, empty := range []string{"", "No matches found", "No matches found for foo", "Found 0 results"} {
		if v := ParseFileActivityView(FileActivityGrep, empty, 0, true); !v.Empty || len(v.GrepEntries) != 0 {
			t.Errorf("grep empty %q -> %+v", empty, v)
		}
	}

	// 3. Glob: header skipped + preview sampling
	var globBuf strings.Builder
	globBuf.WriteString("Found 12 results\n")
	for i := 1; i <= 12; i++ {
		globBuf.WriteString("pkg/f" + string(rune('a'+i-1)) + ".go\n")
	}
	glp := ParseFileActivityView(FileActivityGlob, globBuf.String(), 0, true)
	if glp.Kind != FileActivityGlob || glp.HeadCount != 6 || glp.Omitted != 3 || len(glp.GlobPaths) != 9 {
		t.Fatalf("glob preview unexpected: %+v", glp)
	}
	if glp.GlobPaths[0] != "pkg/fa.go" || glp.GlobPaths[8] != "pkg/fl.go" {
		t.Fatalf("glob preview bounds unexpected: %+v", glp.GlobPaths)
	}
	if v := ParseFileActivityView(FileActivityGlob, "No files found", 0, false); !v.Empty {
		t.Fatalf("glob empty unexpected: %+v", v)
	}

	// 4. list_directory: ls -l meta + symlink stripping + total/Summary skip + plain dirs
	lsBody := strings.Join([]string{
		"total 24",
		"Summary: 3 entries",
		"drwxr-xr-x 2 ubuntu ubuntu 4096 Dec 19 16:50 conv",
		"-rw-r--r-- 1 ubuntu ubuntu 1234 Dec 19 16:51 main.go",
		"lrwxrwxrwx 1 ubuntu ubuntu 10 Dec 19 16:52 latest -> release-v2/",
		"subdir/",
	}, "\n")
	lv := ParseFileActivityView(FileActivityListDir, lsBody, 0, false)
	if lv.Kind != FileActivityListDir || lv.Empty || len(lv.DirEntries) != 4 {
		t.Fatalf("list_dir view unexpected: %+v", lv)
	}
	if !lv.DirEntries[0].IsDir || lv.DirEntries[0].Name != "conv" || lv.DirEntries[0].Meta != "drwxr-xr-x 4096 Dec 19 16:50" {
		t.Errorf("dir[0] = %+v", lv.DirEntries[0])
	}
	if lv.DirEntries[1].IsDir || lv.DirEntries[1].Name != "main.go" || lv.DirEntries[1].Meta != "-rw-r--r-- 1234 Dec 19 16:51" {
		t.Errorf("dir[1] = %+v", lv.DirEntries[1])
	}
	if lv.DirEntries[2].IsDir || lv.DirEntries[2].Name != "latest" || lv.DirEntries[2].Meta != "lrwxrwxrwx 10 Dec 19 16:52" || !strings.Contains(lv.DirEntries[2].Raw, " -> release-v2/") {
		t.Errorf("dir[2] symlink = %+v", lv.DirEntries[2])
	}
	if !lv.DirEntries[3].IsDir || lv.DirEntries[3].Name != "subdir" || lv.DirEntries[3].Meta != "" {
		t.Errorf("dir[3] plain = %+v", lv.DirEntries[3])
	}

	// 5. Stat: Key: Value + plain line
	statBody := "File: main.go\nSize: 1234\nplain note\n"
	sv := ParseFileActivityView(FileActivityStat, statBody, 0, false)
	if sv.Kind != FileActivityStat || sv.Empty || len(sv.StatFields) != 3 {
		t.Fatalf("stat view unexpected: %+v", sv)
	}
	if sv.StatFields[0] != (FileActivityStatField{Key: "File", Value: "main.go"}) ||
		sv.StatFields[1] != (FileActivityStatField{Key: "Size", Value: "1234"}) ||
		sv.StatFields[2] != (FileActivityStatField{Value: "plain note"}) {
		t.Fatalf("stat fields unexpected: %+v", sv.StatFields)
	}
}

func TestStepInlineFileActivityPreviewAndLeanStripping(t *testing.T) {
	var body strings.Builder
	for i := 1; i <= 15; i++ {
		body.WriteString("pkg/file.go\n")
	}
	st := &Step{
		Kind:   StepTool,
		ID:     "gl-inline",
		Name:   "find_by_name",
		Input:  rawJSON(`{"pattern":"**/*.go"}`),
		Status: ToolSuccess,
		Result: body.String(),
	}
	st.derive()
	if st.FileActivityPreview == nil || st.FileActivityPreview.Kind != FileActivityGlob || st.FileActivityPreview.HeadCount != 6 || st.FileActivityPreview.Omitted != 6 {
		t.Fatalf("inline FileActivityPreview unexpected: %+v", st.FileActivityPreview)
	}

	// Non-lean keeps inline preview
	full := LeanStepWith(st, false, false)
	if full.FileActivityPreview == nil {
		t.Fatalf("non-lean step should retain FileActivityPreview")
	}

	// Lean strips Result AND FileActivityPreview (client loads FileActivityView via conv.tool_detail)
	lean := LeanStepWith(st, false, true)
	if lean.Result != "" || !lean.ResultInDetail || lean.FileActivityPreview != nil {
		t.Fatalf("lean step should strip Result and FileActivityPreview: result=%q inDetail=%v preview=%+v", lean.Result, lean.ResultInDetail, lean.FileActivityPreview)
	}

	// Failed step must not attach FileActivityPreview
	failStep := &Step{
		Kind:   StepTool,
		ID:     "r-fail",
		Name:   "read_file",
		Input:  rawJSON(`{"file_path":"/nope"}`),
		Status: ToolFailed,
		Result: "file not found",
	}
	failStep.derive()
	if failStep.FileActivityPreview != nil {
		t.Fatalf("failed step must not populate FileActivityPreview: %+v", failStep.FileActivityPreview)
	}
}

func TestReadActivityCatLinesWithoutMeta(t *testing.T) {
	st := &Step{
		Kind:   StepTool,
		ID:     "r-cat",
		Name:   "read_file",
		Input:  rawJSON(`{"file_path":"/repo/main.go","offset":15}`),
		Status: ToolSuccess,
		Result: "    15→package main\n    16→\n    17→func main() {}\n",
	}
	st.derive()
	if st.FileActivity == nil || st.FileActivity.Kind != FileActivityRead {
		t.Fatalf("read cat -n FileActivity = %+v", st.FileActivity)
	}
	if st.FileActivity.StartLine != 15 || st.FileActivity.EndLine != 17 || st.FileActivity.TotalLines != 0 {
		t.Fatalf("unexpected cat -n line range without meta.File: %+v", st.FileActivity)
	}

	// 从第 1 行起且未截断时应推断 TotalLines。
	stTop := &Step{
		Kind:   StepTool,
		ID:     "r-cat-top",
		Name:   "read_file",
		Input:  rawJSON(`{"file_path":"/repo/main.go"}`),
		Status: ToolSuccess,
		Result: "     1\talpha\n     2\tbeta\n",
	}
	stTop.derive()
	if stTop.FileActivity == nil || stTop.FileActivity.StartLine != 1 || stTop.FileActivity.EndLine != 2 || stTop.FileActivity.TotalLines != 2 {
		t.Fatalf("unexpected cat -n top range without meta.File: %+v", stTop.FileActivity)
	}
}
