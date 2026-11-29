package transcript

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// replayEdits 重放编辑序列，核对重建结果与 newLines 完全一致并返回改动步数。
func replayEdits(t *testing.T, oldLines, newLines []string, edits []LineEdit) int {
	t.Helper()
	var rebuilt []string
	changes, oldCur, newCur := 0, 0, 0
	for _, e := range edits {
		switch e.Op {
		case DiffOpEqual:
			if e.OldIndex != oldCur || e.NewIndex != newCur || oldLines[e.OldIndex] != newLines[e.NewIndex] {
				t.Fatalf("invalid equal %+v at (%d,%d)", e, oldCur, newCur)
			}
			rebuilt = append(rebuilt, oldLines[oldCur])
			oldCur++
			newCur++
		case DiffOpDelete:
			if e.OldIndex != oldCur {
				t.Fatalf("invalid delete %+v at old=%d", e, oldCur)
			}
			oldCur++
			changes++
		case DiffOpInsert:
			if e.NewIndex != newCur {
				t.Fatalf("invalid insert %+v at new=%d", e, newCur)
			}
			rebuilt = append(rebuilt, newLines[newCur])
			newCur++
			changes++
		}
	}
	if oldCur != len(oldLines) {
		t.Fatalf("oldCur = %d, want %d", oldCur, len(oldLines))
	}
	if len(rebuilt) == 0 && len(newLines) == 0 {
		return changes
	}
	if !reflect.DeepEqual(rebuilt, newLines) {
		t.Fatalf("rebuilt = %v, want %v", rebuilt, newLines)
	}
	return changes
}

func lcsLen(a, b []string) int {
	dp := make([][]int, len(a)+1)
	for i := range dp {
		dp[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	return dp[0][0]
}

func TestDiffLinesMinimalAndExhaustive(t *testing.T) {
	// Myers 论文示例：最短编辑距离为 5
	old := strings.Split("a b c a b b a", " ")
	nw := strings.Split("c b a b a c", " ")
	if got := replayEdits(t, old, nw, DiffLines(old, nw)); got != 5 {
		t.Fatalf("myers paper example edits = %d, want 5", got)
	}

	// 空边界与完全相同
	if got := replayEdits(t, nil, nil, DiffLines(nil, nil)); got != 0 {
		t.Fatalf("empty/empty = %d", got)
	}
	if got := replayEdits(t, nil, []string{"x", "y"}, DiffLines(nil, []string{"x", "y"})); got != 2 {
		t.Fatalf("empty/two = %d", got)
	}
	if got := replayEdits(t, []string{"x"}, nil, DiffLines([]string{"x"}, nil)); got != 1 {
		t.Fatalf("one/empty = %d", got)
	}
	if got := replayEdits(t, []string{"same"}, []string{"same"}, DiffLines([]string{"same"}, []string{"same"})); got != 0 {
		t.Fatalf("same/same = %d", got)
	}

	// 二元字母表长度 <= 5 全穷举：每对均可重放且等于 LCS 最短编辑距离
	var words [][]string
	for length := 0; length <= 5; length++ {
		for bits := range 1 << length {
			w := make([]string, length)
			for i := range length {
				if (bits>>i)&1 == 1 {
					w[i] = "x"
				} else {
					w[i] = "y"
				}
			}
			words = append(words, w)
		}
	}
	for _, a := range words {
		for _, b := range words {
			got := replayEdits(t, a, b, DiffLines(a, b))
			want := len(a) + len(b) - 2*lcsLen(a, b)
			if got != want {
				t.Fatalf("%v -> %v: edits = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestDiffLinesLargeInputsAndFallback(t *testing.T) {
	// 完全不同的 20000 行：超过编辑上限退回整段删旧加新
	old := make([]string, 20_000)
	nw := make([]string, 20_000)
	for i := range old {
		old[i] = fmt.Sprintf("old line %d", i)
		nw[i] = fmt.Sprintf("new line %d", i)
	}
	if got := replayEdits(t, old, nw, DiffLines(old, nw)); got != 40_000 {
		t.Fatalf("disjoint large = %d, want 40000", got)
	}

	// 隔行相同的 20000 行：超过上限只保留第 0 行公共前缀，其余整段替换
	sameOld := make([]string, 20_000)
	sameNew := make([]string, 20_000)
	for i := range sameOld {
		if i%2 == 0 {
			sameOld[i] = fmt.Sprintf("same %d", i)
			sameNew[i] = sameOld[i]
		} else {
			sameOld[i] = fmt.Sprintf("old %d", i)
			sameNew[i] = fmt.Sprintf("new %d", i)
		}
	}
	edits := DiffLines(sameOld, sameNew)
	if got := replayEdits(t, sameOld, sameNew, edits); got != 39_998 {
		t.Fatalf("fallback edits = %d, want 39998", got)
	}
	equals := 0
	for _, e := range edits {
		if e.Op == DiffOpEqual {
			equals++
		}
	}
	if equals != 1 {
		t.Fatalf("fallback equals = %d, want 1", equals)
	}

	// 上限以内（前 300 行需 300 步）保持精确最短
	few := DiffLines(sameOld[:300], sameNew[:300])
	if got := replayEdits(t, sameOld[:300], sameNew[:300], few); got != 300 {
		t.Fatalf("within limit edits = %d, want 300", got)
	}

	// 50000 行大文件少量改动保持精确
	bigOld := make([]string, 50_000)
	for i := range bigOld {
		bigOld[i] = fmt.Sprintf("line %d", i)
	}
	bigNew := append([]string(nil), bigOld...)
	bigNew[10] = "changed 10"
	bigNew = append(bigNew[:30_000], append([]string{"inserted"}, bigNew[30_000:]...)...)
	bigNew = append(bigNew[:40_001], bigNew[40_002:]...)
	if got := replayEdits(t, bigOld, bigNew, DiffLines(bigOld, bigNew)); got != 4 {
		t.Fatalf("large file small change = %d, want 4", got)
	}
}

func TestSplitDiffLinesAndSpecialLineEndings(t *testing.T) {
	if got := SplitDiffLines(""); got != nil {
		t.Fatalf("empty = %v", got)
	}
	if got := SplitDiffLines("\n"); !reflect.DeepEqual(got, []string{""}) {
		t.Fatalf("single LF = %q", got)
	}
	if got := SplitDiffLines("\r\n"); !reflect.DeepEqual(got, []string{""}) {
		t.Fatalf("single CRLF = %q", got)
	}
	if got := SplitDiffLines("a\r\nb\r\n"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("CRLF = %q", got)
	}
	if got := SplitDiffLines("a\rb\rc"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("CR = %q", got)
	}
	if got := SplitDiffLines("a\n\nb\n"); !reflect.DeepEqual(got, []string{"a", "", "b"}) {
		t.Fatalf("blank middle = %q", got)
	}
}

func TestDiffHunksContextAndMerging(t *testing.T) {
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	oldText := strings.Join(lines, "\n")
	newText := strings.Replace(oldText, "line 5\n", "line five\n", 1)
	newText = strings.Replace(newText, "line 18\n", "", 1)

	hunks := DiffHunks(oldText, newText, DefaultDiffContext)
	if len(hunks) != 2 {
		t.Fatalf("hunks len = %d, want 2", len(hunks))
	}
	first := hunks[0].Lines
	wantPrefix := []string{"line 2", "line 3", "line 4"}
	for i, w := range wantPrefix {
		if first[i].Text != w || first[i].Kind != DiffContext {
			t.Fatalf("first[%d] = %+v, want context %q", i, first[i], w)
		}
	}
	if first[3] != (DiffLine{Kind: DiffRemoved, Text: "line 5", Old: 5}) {
		t.Fatalf("first[3] = %+v", first[3])
	}
	if first[4] != (DiffLine{Kind: DiffAdded, Text: "line five", New: 5}) {
		t.Fatalf("first[4] = %+v", first[4])
	}
	if first[5] != (DiffLine{Kind: DiffContext, Text: "line 6", Old: 6, New: 6}) {
		t.Fatalf("first[5] = %+v", first[5])
	}

	// 相邻改动间隔 <= 2*context 合并为同一段
	if merged := DiffHunks("a\nb\nc\nd\ne", "A\nb\nc\nd\nE", 3); len(merged) != 1 {
		t.Fatalf("merged hunks = %d, want 1", len(merged))
	}
	if same := DiffHunks("same", "same", 3); len(same) != 0 {
		t.Fatalf("same hunks = %d, want 0", len(same))
	}
}

func TestParsePatchAndStructuredPatchFileChange(t *testing.T) {
	patch := ParsePatchJSON(rawJSON(`{
		"filePath":"/w/a.txt",
		"type":"update",
		"structuredPatch":[
			{"oldStart":40,"oldLines":3,"newStart":40,"newLines":3,"lines":[" a","-b","+c"," d","\\ No newline at end of file"]}
		]
	}`))
	if patch == nil || patch.Created || len(patch.Hunks) != 1 {
		t.Fatalf("ParsePatchJSON = %+v", patch)
	}
	fc := FileChangeOf("Edit", rawJSON(`{"file_path":"/w/a.txt","old_string":"b","new_string":"c","replace_all":true}`), patch, false)
	if fc == nil || fc.Kind != FileChangeEdit || !fc.Numbered || !fc.ReplaceAll || fc.Added != 1 || fc.Removed != 1 || fc.LineCount != 4 {
		t.Fatalf("patched Edit FileChange = %+v", fc)
	}
	wantLines := []DiffLine{
		{Kind: DiffContext, Text: "a", Old: 40, New: 40},
		{Kind: DiffRemoved, Text: "b", Old: 41},
		{Kind: DiffAdded, Text: "c", New: 41},
		{Kind: DiffContext, Text: "d", Old: 42, New: 42},
	}
	if !reflect.DeepEqual(fc.Hunks[0].Lines, wantLines) {
		t.Fatalf("lines = %+v, want %+v", fc.Hunks[0].Lines, wantLines)
	}
	if fc.LabelIn("zh-Hans") != "全部替换" || fc.LabelIn("en") != "Replace all" {
		t.Fatalf("replaceAll labels = %q / %q", fc.LabelIn("zh-Hans"), fc.LabelIn("en"))
	}

	// 非改文件工具结果不是 patch
	if p := ParsePatchJSON(rawJSON(`{"stdout":"ok","stderr":""}`)); p != nil {
		t.Fatalf("non-patch = %+v, want nil", p)
	}
}

func assertFileChange(t *testing.T, label string, fc *FileChange, kind FileChangeKind, numbered, truncated, replaceAll bool, added, removed int) {
	t.Helper()
	if fc == nil {
		t.Fatalf("%s: got nil FileChange", label)
	}
	if fc.Kind != kind || fc.Numbered != numbered || fc.Truncated != truncated || fc.ReplaceAll != replaceAll {
		t.Fatalf("%s: flags = (kind=%q numbered=%v trunc=%v replaceAll=%v), want (%q %v %v %v)",
			label, fc.Kind, fc.Numbered, fc.Truncated, fc.ReplaceAll, kind, numbered, truncated, replaceAll)
	}
	if fc.Added != added || fc.Removed != removed {
		t.Fatalf("%s: counts = (+%d -%d), want (+%d -%d)", label, fc.Added, fc.Removed, added, removed)
	}
}

func TestFileChangeWriteAndClipped(t *testing.T) {
	writeIn := rawJSON(`{"file_path":"/tmp/x/notes.md","content":"one\r\ntwo\r\nthree\r\n"}`)
	running := FileChangeOf("Write", writeIn, nil, false)
	assertFileChange(t, "Write running", running, FileChangeCreate, true, false, false, 3, 0)
	if running.LabelIn("zh-Hans") != "新文件" || running.LabelIn("en") != "New file" {
		t.Fatalf("create labels = %q / %q", running.LabelIn("zh-Hans"), running.LabelIn("en"))
	}

	created := FileChangeOf("Write", writeIn, &Patch{Created: true}, false)
	assertFileChange(t, "Write created", created, FileChangeCreate, true, false, false, 3, 0)

	overwritePatch := ParsePatchJSON(rawJSON(`{"type":"update","structuredPatch":[{"oldStart":1,"oldLines":1,"newStart":1,"newLines":1,"lines":["-old","+one"]}]}`))
	updated := FileChangeOf("Write", writeIn, overwritePatch, false)
	assertFileChange(t, "Write overwrite", updated, FileChangeOverwrite, true, false, false, 1, 1)
	if updated.LabelIn("zh-Hans") != "整份重写" || updated.LabelIn("en") != "Rewritten" {
		t.Fatalf("overwrite labels = %q / %q", updated.LabelIn("zh-Hans"), updated.LabelIn("en"))
	}

	clippedIn := rawJSON(`{"file_path":"/a","old_string":"x","new_string":"y\n…"}`)
	assertFileChange(t, "clipped", FileChangeOf("Edit", clippedIn, nil, true), FileChangeEdit, false, true, false, 1, 1)
	assertFileChange(t, "unclipped", FileChangeOf("Edit", clippedIn, nil, false), FileChangeEdit, false, false, false, 2, 1)
}

func TestFileChangeMultiAgyNotebookAndStep(t *testing.T) {
	multi := FileChangeOf("MultiEdit", rawJSON(`{"file_path":"/a","edits":[{"old_string":"a","new_string":"b"},{"old_string":"c\nd","new_string":"c\ne"}]}`), nil, false)
	assertFileChange(t, "MultiEdit", multi, FileChangeEdit, false, false, false, 2, 2)
	if len(multi.Hunks) != 2 {
		t.Fatalf("MultiEdit hunks = %d, want 2", len(multi.Hunks))
	}

	agyEdit := FileChangeOf("edit_file", rawJSON(`{"Path":"/w/Main.kt","Target":"val a = 1","Replacement":"val a = 2","ReplaceAll":true}`), nil, false)
	assertFileChange(t, "edit_file", agyEdit, FileChangeEdit, false, false, true, 1, 1)

	agyMulti := FileChangeOf("multi_replace_file_content", rawJSON(`{"TargetFile":"/w/a.go","ReplacementChunks":[{"TargetContent":"x","ReplacementContent":"y","AllowMultiple":true}]}`), nil, false)
	assertFileChange(t, "multi_replace_file_content", agyMulti, FileChangeEdit, false, false, true, 1, 1)

	agyWrite := FileChangeOf("write_to_file", rawJSON(`{"TargetFile":"/w/new.txt","CodeContent":"hello\n"}`), nil, false)
	assertFileChange(t, "write_to_file", agyWrite, FileChangeCreate, true, false, false, 1, 0)

	nb := FileChangeOf("NotebookEdit", rawJSON(`{"notebook_path":"/w/demo.ipynb","new_source":"print(1)\nprint(2)"}`), nil, false)
	assertFileChange(t, "NotebookEdit new_source", nb, FileChangeEdit, false, false, false, 2, 0)
	nbDiff := FileChangeOf("NotebookEdit", rawJSON(`{"notebook_path":"/w/demo.ipynb","old_source":"x = 1","new_source":"x = 2"}`), nil, false)
	assertFileChange(t, "NotebookEdit diff", nbDiff, FileChangeEdit, false, false, false, 1, 1)

	failedStep := Step{Kind: StepTool, Name: "Edit", Input: rawJSON(`{"file_path":"/a","old_string":"x","new_string":"y"}`), Status: ToolFailed}
	if failedStep.FileChange() != nil {
		t.Fatal("failed step should return nil FileChange")
	}
	okStep := failedStep
	okStep.Status = ToolSuccess
	fc := okStep.FileChange()
	assertFileChange(t, "okStep", fc, FileChangeEdit, false, false, false, 1, 1)

	b, err := json.Marshal(fc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "truncated") || strings.Contains(string(b), "replace_all") {
		t.Fatalf("zero omitempty fields should be omitted: %s", b)
	}

	for _, nilCase := range []struct {
		name  string
		input json.RawMessage
	}{
		{"Read", rawJSON(`{"file_path":"/a"}`)},
		{"Edit", nil},
		{"Edit", rawJSON(`{"file_path":"/a"}`)},
	} {
		if got := FileChangeOf(nilCase.name, nilCase.input, nil, false); got != nil {
			t.Fatalf("expected nil for %s(%s), got %+v", nilCase.name, nilCase.input, got)
		}
	}
}
