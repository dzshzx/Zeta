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

// toolCall 让归约器收到一次工具调用 name(input)，返回归约器和那一步。
func toolCall(t *testing.T, name, input string, clipped bool) (*Reducer, *Step) {
	t.Helper()
	r := New("p")
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: name, Input: rawJSON(input), Clipped: clipped},
	}}}, false)
	return r, r.Items[0].Steps[0]
}

// finishTool 让归约器收到 t1 的结果；result 是事件上的 tool_use_result（JSON，可空），blocks 是结果的内容。
func finishTool(r *Reducer, result string, isError bool, blocks ...Block) {
	var res *ToolUseResult
	if result != "" {
		res = &ToolUseResult{}
		_ = json.Unmarshal([]byte(result), res)
	}
	r.ApplyUser(Message{Content: Content{Blocks: []Block{
		{Type: "tool_result", ToolUseID: "t1", IsError: isError, Content: Content{Blocks: blocks}},
	}}}, false, UserOptions{Result: res})
}

// diffWant 是对一份 Diff 的期望：标记和增、删的行数。
type diffWant struct {
	path                                                string
	created, overwrite, numbered, truncated, replaceAll bool
	added, removed                                      int
}

func assertDiff(t *testing.T, label string, p *Diff, want diffWant) {
	t.Helper()
	if p == nil {
		t.Fatalf("%s: 没有 Diff", label)
	}
	got := diffWant{path: p.Path, created: p.Created, overwrite: p.Overwrite, numbered: p.Numbered,
		truncated: p.Truncated, replaceAll: p.ReplaceAll}
	for _, h := range p.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case DiffAdded:
				got.added++
			case DiffRemoved:
				got.removed++
			}
		}
	}
	if got != want {
		t.Fatalf("%s: Diff = %+v，想要 %+v", label, got, want)
	}
}

// Claude Code 给了 structuredPatch 时照它画（真实行号），不按参数重算。
func TestStructuredPatchUsedAsIs(t *testing.T) {
	given := `{"filePath":"/w/a.txt","type":"update","structuredPatch":[
		{"oldStart":40,"oldLines":3,"newStart":40,"newLines":3,"lines":[" a","-b","+c"," d","\\ No newline at end of file"]}]}`
	// 参数里的新旧内容和 structuredPatch 不一样：用的是 structuredPatch
	r, s := toolCall(t, "Edit", `{"file_path":"/w/a.txt","old_string":"x\ny","new_string":"z","replace_all":true}`, false)
	assertDiff(t, "Edit 还在跑", s.Diff, diffWant{path: "/w/a.txt", replaceAll: true, added: 1, removed: 2})
	finishTool(r, given, false)
	assertDiff(t, "Edit 有结果", s.Diff, diffWant{path: "/w/a.txt", numbered: true, replaceAll: true, added: 1, removed: 1})
	wantLines := []DiffLine{
		{Kind: DiffContext, Text: "a", Old: 40, New: 40},
		{Kind: DiffRemoved, Text: "b", Old: 41},
		{Kind: DiffAdded, Text: "c", New: 41},
		{Kind: DiffContext, Text: "d", Old: 42, New: 42},
	}
	if !reflect.DeepEqual(s.Diff.Hunks[0].Lines, wantLines) {
		t.Fatalf("lines = %+v，想要 %+v", s.Diff.Hunks[0].Lines, wantLines)
	}

	// 参数后到（同一调用再来一遍终稿）时重算，结构化的改动照旧
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "Edit", Input: rawJSON(`{"file_path":"/w/a.txt","old_string":"q","new_string":"r"}`)},
	}}}, false)
	s.derive()
	if !s.Diff.Numbered || !reflect.DeepEqual(s.Diff.Hunks[0].Lines, wantLines) {
		t.Fatalf("重算后不该丢掉 structuredPatch：%+v", s.Diff)
	}

	// 不是改文件的工具、或参数里没有文件时，结果里带了 structuredPatch 也不画
	r, s = toolCall(t, "Grep", `{"pattern":"x"}`, false)
	finishTool(r, given, false)
	if s.Diff != nil {
		t.Fatalf("Grep 不该有对比：%+v", s.Diff)
	}
	r, s = toolCall(t, "Edit", `{"old_string":"x","new_string":"y"}`, false)
	finishTool(r, given, false)
	if s.Diff != nil {
		t.Fatalf("没有文件的 Edit 不该有对比：%+v", s.Diff)
	}
}

func TestWriteDiff(t *testing.T) {
	const in = `{"file_path":"/tmp/x/notes.md","content":"one\r\ntwo\r\nthree\r\n"}`
	newFile := diffWant{path: "/tmp/x/notes.md", created: true, numbered: true, added: 3}

	r, s := toolCall(t, "Write", in, false)
	assertDiff(t, "Write 还在跑", s.Diff, newFile)
	// 新建文件时 structuredPatch 是空的，整份内容照参数画
	finishTool(r, `{"type":"create","structuredPatch":[]}`, false)
	assertDiff(t, "Write 新建", s.Diff, newFile)

	r, s = toolCall(t, "Write", in, false)
	finishTool(r, `{"type":"update","structuredPatch":[{"oldStart":1,"oldLines":1,"newStart":1,"newLines":1,"lines":["-old","+one"]}]}`, false)
	assertDiff(t, "Write 重写", s.Diff, diffWant{path: "/tmp/x/notes.md", overwrite: true, numbered: true, added: 1, removed: 1})
	// 原样重写已有的文件：对比是空的，画成没有改动的重写，不当新文件
	r, s = toolCall(t, "Write", in, false)
	finishTool(r, `{"type":"update","structuredPatch":[]}`, false)
	assertDiff(t, "Write 原样重写", s.Diff, diffWant{path: "/tmp/x/notes.md", overwrite: true, numbered: true})

	_, s = toolCall(t, "write_to_file", `{"TargetFile":"/w/new.txt","CodeContent":"hello\n"}`, false)
	assertDiff(t, "write_to_file", s.Diff, diffWant{path: "/w/new.txt", created: true, numbered: true, added: 1})
	_, s = toolCall(t, "write_file", `{"Path":"/w/n.txt","Content":"a\nb"}`, false)
	assertDiff(t, "write_file", s.Diff, diffWant{path: "/w/n.txt", created: true, numbered: true, added: 2})
	// 空文件也是新文件
	_, s = toolCall(t, "Write", `{"file_path":"/w/empty","content":""}`, false)
	assertDiff(t, "空的 Write", s.Diff, diffWant{path: "/w/empty", created: true, numbered: true})
}

func TestEditDiffs(t *testing.T) {
	cases := []struct {
		name, input string
		clipped     bool
		want        diffWant
	}{
		{"Edit", `{"file_path":"/a","old_string":"x","new_string":"y\n…"}`, true,
			diffWant{path: "/a", truncated: true, added: 1, removed: 1}},
		{"Edit", `{"file_path":"/a","old_string":"x","new_string":"y\n…"}`, false,
			diffWant{path: "/a", added: 2, removed: 1}},
		{"MultiEdit", `{"file_path":"/a","edits":[{"old_string":"a","new_string":"b"},{"old_string":"c\nd","new_string":"c\ne","replace_all":true}]}`, false,
			diffWant{path: "/a", replaceAll: true, added: 2, removed: 2}},
		{"edit_file", `{"Path":"/w/Main.kt","Target":"val a = 1","Replacement":"val a = 2","ReplaceAll":true}`, false,
			diffWant{path: "/w/Main.kt", replaceAll: true, added: 1, removed: 1}},
		{"replace_file_content", `{"TargetFile":"/w/b.go","TargetContent":"x","ReplacementContent":"y","AllowMultiple":true}`, false,
			diffWant{path: "/w/b.go", replaceAll: true, added: 1, removed: 1}},
		{"multi_replace_file_content", `{"TargetFile":"/w/a.go","ReplacementChunks":[{"TargetContent":"x","ReplacementContent":"y","AllowMultiple":true},{"TargetContent":"p","ReplacementContent":"q"}]}`, false,
			diffWant{path: "/w/a.go", replaceAll: true, added: 2, removed: 2}},
		{"NotebookEdit", `{"notebook_path":"/w/demo.ipynb","new_source":"print(1)\nprint(2)"}`, false,
			diffWant{path: "/w/demo.ipynb", added: 2}},
		{"NotebookEdit", `{"notebook_path":"/w/demo.ipynb","old_source":"x = 1","new_source":"x = 2"}`, false,
			diffWant{path: "/w/demo.ipynb", added: 1, removed: 1}},
	}
	for _, c := range cases {
		_, s := toolCall(t, c.name, c.input, c.clipped)
		assertDiff(t, c.name+c.input, s.Diff, c.want)
	}

	// MultiEdit 的每一处各是一段，行号是那一处新旧文字里的
	_, s := toolCall(t, "MultiEdit", `{"file_path":"/a","edits":[{"old_string":"a","new_string":"b"},{"old_string":"c\nd","new_string":"c\ne"}]}`, false)
	if len(s.Diff.Hunks) != 2 || s.Diff.Hunks[1].Lines[1] != (DiffLine{Kind: DiffRemoved, Text: "d", Old: 2}) {
		t.Fatalf("MultiEdit 的对比 = %+v", s.Diff.Hunks)
	}

	// 没改成的不画；还没收到参数、不是改文件的工具、没什么可画的没有 Diff
	r, s := toolCall(t, "Edit", `{"file_path":"/a","old_string":"x","new_string":"y"}`, false)
	finishTool(r, "", true, Block{Type: "text", Text: "String to replace not found"})
	if s.Diff != nil {
		t.Fatalf("没改成的那一步不该有 Diff：%+v", s.Diff)
	}
	r, s = toolCall(t, "Edit", `{"file_path":"/a","old_string":"x","new_string":"y"}`, false)
	r.FinishTurn(false)
	if s.Status != ToolFailed || s.Diff != nil {
		t.Fatalf("中断了的那一步不该有 Diff：%+v", s)
	}
	for _, c := range [][2]string{
		{"Edit", `{"file_path":"/a"}`},
		{"Edit", `{"old_string":"x","new_string":"y"}`},
		{"Edit", `{"file_path":"/a","old_string":"same","new_string":"same"}`},
		{"Read", `{"file_path":"/a","old_string":"x","new_string":"y"}`},
	} {
		if _, s := toolCall(t, c[0], c[1], false); s.Diff != nil {
			t.Fatalf("%s(%s) 不该有 Diff：%+v", c[0], c[1], s.Diff)
		}
	}
	r = New("p")
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{{Type: "tool_use", ID: "t1", Name: "Edit"}}}}, false)
	if p := r.Items[0].Steps[0].Diff; p != nil {
		t.Fatalf("还没收到参数时不该有 Diff：%+v", p)
	}

	// 推送里省掉为假的标记
	_, s = toolCall(t, "Edit", `{"file_path":"/a","old_string":"x","new_string":"y"}`, false)
	b, err := json.Marshal(s.Diff)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"path":"/a","hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}`; string(b) != want {
		t.Fatalf("Diff 的 JSON = %s，想要 %s", b, want)
	}
}

// Patch 只是 Claude Code 给的 structuredPatch，留给只认它的旧客户端：核心合成的对比（还在跑的、会话记录里读来的、Antigravity 的、
// Write 新建时的整份内容）只在 Diff 里；步骤的 JSON 里 patch 只有 created 和 hunks。
func TestPatchIsOnlyWhatClaudeCodeGave(t *testing.T) {
	stepJSON := func(s *Step) map[string]json.RawMessage {
		t.Helper()
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	r, s := toolCall(t, "Edit", `{"file_path":"/w/a.txt","old_string":"b","new_string":"c"}`, false)
	if _, ok := stepJSON(s)["patch"]; ok || s.Diff == nil {
		t.Fatalf("还在跑的 Edit：patch 该没有、diff 该有：patch=%+v diff=%+v", s.Patch, s.Diff)
	}
	finishTool(r, `{"type":"update","structuredPatch":[{"oldStart":40,"oldLines":1,"newStart":40,"newLines":1,"lines":["-b","+c"]}]}`, false)
	if _, ok := stepJSON(s)["patch"]; ok {
		t.Fatalf("Edit 有结果时不应再下发 patch：%s", stepJSON(s)["patch"])
	}
	if s.Patch == nil || len(s.Patch.Hunks) != 1 || s.Diff == nil || !s.Diff.Numbered {
		t.Fatalf("Edit 有结果时内部 Patch 与 Diff 不对：patch=%+v diff=%+v", s.Patch, s.Diff)
	}

	// Write 新建：Claude Code 给的是空的 structuredPatch，整份内容只在 diff 里，不下发 patch
	r, s = toolCall(t, "Write", `{"file_path":"/w/n.txt","content":"one\ntwo"}`, false)
	finishTool(r, `{"type":"create","structuredPatch":[]}`, false)
	if _, ok := stepJSON(s)["patch"]; ok {
		t.Fatalf("Write 新建时不应再下发 patch：%s", stepJSON(s)["patch"])
	}
	if s.Patch == nil || !s.Patch.Created {
		t.Fatalf("Write 新建时内部 Patch 不对：%+v", s.Patch)
	}
	assertDiff(t, "Write 新建", s.Diff, diffWant{path: "/w/n.txt", created: true, numbered: true, added: 2})

	// 会话记录里读来的（没有 tool_use_result，Claude Code 的和 Antigravity 的）：没有 patch
	for _, c := range [][2]string{
		{"Edit", `{"file_path":"/w/a.txt","old_string":"b","new_string":"c"}`},
		{"replace_file_content", `{"TargetFile":"/w/b.go","TargetContent":"x","ReplacementContent":"y"}`},
	} {
		r, s = toolCall(t, c[0], c[1], false)
		finishTool(r, "", false, Block{Type: "text", Text: "ok"})
		if s.Patch != nil || s.Diff == nil || s.Diff.Numbered {
			t.Fatalf("%s 没有 structuredPatch：patch=%+v diff=%+v", c[0], s.Patch, s.Diff)
		}
	}
}

// 读图片的工具读到的图带上读的那个文件；别的工具结果里的图不带。
func TestReadImagePath(t *testing.T) {
	image := Block{Type: "image", Source: struct {
		Data string `json:"data"`
	}{Data: "AAAA"}}
	for _, c := range []struct{ name, input, want string }{
		{"Read", `{"file_path":"/w/shot.png"}`, "/w/shot.png"},
		{"read_file", `{"Path":"/w/a.png"}`, "/w/a.png"},
		{"view_file", `{"AbsolutePath":"/w/b.png"}`, "/w/b.png"},
		{"mcp__phone__screen", `{"file_path":"/w/c.png"}`, ""},
	} {
		r, s := toolCall(t, c.name, c.input, false)
		finishTool(r, "", false, image, image)
		if len(s.Images) != 2 || s.Images[0].ReadFrom != c.want || s.Images[1].ReadFrom != c.want {
			t.Fatalf("%s 的图 = %+v，路径想要 %q", c.name, s.Images, c.want)
		}
	}

	// 结果先于名字和参数到（名字后到）时，参数到了再补上
	r := New("p")
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{{Type: "tool_use", ID: "t1", Name: "tool"}}}}, false)
	finishTool(r, "", false, image)
	r.ApplyAssistant(Message{ID: "m1", Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: "t1", Name: "read_file", Input: rawJSON(`{"Path":"/w/late.png"}`)},
	}}}, false)
	if s := r.Items[0].Steps[0]; s.Images[0].ReadFrom != "/w/late.png" {
		t.Fatalf("参数后到时图的路径 = %q", s.Images[0].ReadFrom)
	}
}

// 工具卡片的详情、改文件的对比、读到的图是哪个文件查同一张表（harnessdef.ToolNamed）：同一份参数三处认得一样。
func TestLookDiffAndImageReadTheSameKeys(t *testing.T) {
	image := Block{Type: "image", Source: struct {
		Data string `json:"data"`
	}{Data: "AAAA"}}
	r, s := toolCall(t, "view_file", `{"File":"/w/a.png"}`, false)
	finishTool(r, "", false, image)
	if s.Images[0].ReadFrom != "/w/a.png" || s.Present("").Detail != "/w/a.png" {
		t.Fatalf("view_file：图 %q，详情 %q", s.Images[0].ReadFrom, s.Present("").Detail)
	}

	// 内容键有两个时取同一个
	_, s = toolCall(t, "write_to_file", `{"Path":"/w/n.txt","Content":"one","content":"two"}`, false)
	if d := s.Present("").Detail; d != "/w/n.txt\n\none" || s.Diff == nil || s.Diff.Hunks[0].Lines[0].Text != "one" {
		t.Fatalf("write_to_file：详情 %q，对比 %+v", d, s.Diff)
	}

	// 只给旧内容时两处都当作删掉它，改多处的每一处也一样
	_, s = toolCall(t, "edit_file", `{"Path":"/w/b.go","Target":"x"}`, false)
	if d := s.Present("").Detail; d != "/w/b.go\n\n- x\n+ " || s.Diff == nil || s.Diff.Hunks[0].Lines[0].Kind != DiffRemoved {
		t.Fatalf("只有旧内容的 edit_file：详情 %q，对比 %+v", d, s.Diff)
	}
	_, s = toolCall(t, "multi_replace_file_content", `{"Path":"/w/c.go","ReplacementChunks":[{"TargetContent":"y"}]}`, false)
	if s.Diff == nil || len(s.Diff.Hunks) != 1 || s.Diff.Hunks[0].Lines[0].Kind != DiffRemoved {
		t.Fatalf("没给新内容的那一处：%+v", s.Diff)
	}
}
