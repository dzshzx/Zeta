package transcript

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// DiffLine.Kind 的取值。
const (
	DiffContext = "context"
	DiffAdded   = "added"
	DiffRemoved = "removed"
)

// 行级对比与截断标记的默认参数。
const (
	// ClipMarker 是 核心读历史时截断过长参数时附加的尾巴；只在 Clipped 为真时剥离。
	ClipMarker = "\n…"
	// DiffMaxEdits 是 Myers 差分允许的最大编辑步数；超过时退回整段替换，避免大文件卡顿。
	DiffMaxEdits = 400
	// DiffMaxLines 是去掉公共前后缀后允许运行 Myers 的总行数上限。
	DiffMaxLines = 100_000
	// DefaultDiffContext 是按新旧字符串自算对比时，每处改动前后保留的上下文行数。
	DefaultDiffContext = 3
)

// LabelIn 返回改动方式在语言 lang 下的说明标签；普通局部编辑返回空串。
func (p *Patch) LabelIn(lang string) string {
	if p == nil {
		return ""
	}
	switch {
	case p.Created:
		return locales.M("diffNewFile").In(lang)
	case p.Overwrite:
		return locales.M("diffRewritten").In(lang)
	case p.ReplaceAll:
		return locales.M("diffReplaceAll").In(lang)
	}
	return ""
}

// ParsePatch 解析改文件工具结果里的 structuredPatch：Created 是新建了文件，Hunks 带文件里的真实行号。不是改文件结果时返回 nil。
func ParsePatch(result *ToolUseResult) *Patch {
	if result == nil || result.StructuredPatch == nil {
		return nil
	}
	p := &Patch{Created: result.Type == "create", Hunks: []Hunk{}}
	for _, raw := range result.StructuredPatch {
		if h, ok := parsePatchHunk(raw); ok {
			p.Hunks = append(p.Hunks, h)
		}
	}
	return p
}

// ParsePatchJSON 从原始 JSON 对象解析 tool_use_result 里的 structuredPatch；格式不匹配时返回 nil。
func ParsePatchJSON(raw json.RawMessage) *Patch {
	if len(raw) == 0 {
		return nil
	}
	var res ToolUseResult
	if json.Unmarshal(raw, &res) != nil {
		return nil
	}
	return ParsePatch(&res)
}

func parsePatchHunk(raw json.RawMessage) (Hunk, bool) {
	var h patchHunk
	if json.Unmarshal(raw, &h) != nil || h.OldStart == nil || h.NewStart == nil {
		return Hunk{}, false
	}
	oldLine, newLine := *h.OldStart, *h.NewStart
	var lines []DiffLine
	for _, line := range h.Lines {
		if line == "" {
			continue
		}
		text := line[1:]
		switch line[0] {
		case '+':
			lines = append(lines, DiffLine{Kind: DiffAdded, Text: text, New: newLine})
			newLine++
		case '-':
			lines = append(lines, DiffLine{Kind: DiffRemoved, Text: text, Old: oldLine})
			oldLine++
		case ' ':
			lines = append(lines, DiffLine{Kind: DiffContext, Text: text, Old: oldLine, New: newLine})
			oldLine++
			newLine++
		}
		// 跳过 "\ No newline at end of file" 等补丁说明行
	}
	if len(lines) == 0 {
		return Hunk{}, false
	}
	return Hunk{Lines: lines}, true
}

// 改文件的工具按改法分的几类（Claude Code 的和 Antigravity 的）。参数的写法见 patchOf。
func isWriteFileTool(name string) bool {
	switch name {
	case "Write", "write_file", "write_to_file":
		return true
	}
	return false
}

func isSingleEditTool(name string) bool {
	switch name {
	case "Edit", "edit_file", "replace_file_content":
		return true
	}
	return false
}

func isMultiEditTool(name string) bool {
	return name == "MultiEdit" || name == "multi_replace_file_content"
}

// editedPath 是改文件的工具改的那个文件。
func editedPath(input map[string]any) string {
	return firstNonEmpty(input, "file_path", "notebook_path", "Path", "TargetFile", "path")
}

// isReadImageTool：名为 name 的工具读文件，读的是图片时结果里带着那张图。
func isReadImageTool(name string) bool {
	switch name {
	case "Read", "read_file", "view_file":
		return true
	}
	return false
}

// readPath 是读文件的工具读的那个文件。
func readPath(input map[string]any) string {
	return firstNonEmpty(input, "file_path", "Path", "AbsolutePath")
}

// patchOf 算出一次工具调用改了什么，客户端照着画；不是改文件的工具、参数还没到、没什么可画时为 nil。
// given 是 Claude Code 给的 structuredPatch：有改动（或说新建了文件）时照它画，带真实行号；否则按参数里的新旧内容对比：
//
//   - Write、write_file、write_to_file：content、Content、CodeContent 是整份新内容。还不知道是不是新建的先当作新文件画，
//     结果说是改写已有的文件时换成 Claude Code 给的对比。
//   - Edit、edit_file、replace_file_content：old_string 和 new_string、Target 和 Replacement、TargetContent 和
//     ReplacementContent 三种写法之一。
//   - MultiEdit、multi_replace_file_content：edits（old_string、new_string）或 ReplacementChunks（TargetContent、
//     ReplacementContent）里的每一处。
//   - NotebookEdit：new_source（有 old_source 时和它对比），或同 Edit 的写法。
//
// 文件是 file_path、notebook_path、Path、TargetFile、path 里先有的那个；全部替换看 replace_all、ReplaceAll、AllowMultiple。
func patchOf(name string, input map[string]any, given *Patch, clipped bool) *Patch {
	path := editedPath(input)
	if given != nil && (len(given.Hunks) > 0 || given.Created) {
		return givenPatch(name, path, input, given, clipped)
	}
	if path == "" {
		return nil
	}
	var p *Patch
	switch {
	case isWriteFileTool(name):
		p = writeAsNewFile(path, input, clipped)
	case isSingleEditTool(name):
		p = singleEditChange(path, input, clipped)
	case name == "NotebookEdit":
		p = notebookEditChange(path, input, clipped)
	case isMultiEditTool(name):
		p = multiEditChange(path, input, clipped)
	}
	if p == nil || (len(p.Hunks) == 0 && !p.Created) {
		return nil
	}
	return p
}

func givenPatch(name, path string, input map[string]any, given *Patch, clipped bool) *Patch {
	switch {
	case isWriteFileTool(name) && given.Created:
		// Claude Code 新建文件时 structuredPatch 是空的：整份内容在参数里
		if p := writeAsNewFile(path, input, clipped); p != nil {
			return p
		}
		return &Patch{Path: path, Created: true, Numbered: true, Hunks: given.Hunks}
	case isWriteFileTool(name):
		return &Patch{Path: path, Overwrite: true, Numbered: true, Hunks: given.Hunks}
	default:
		return &Patch{Path: path, Created: given.Created, Numbered: true, ReplaceAll: replaceAllOf(input), Hunks: given.Hunks}
	}
}

// addedLines 是整段新内容：每行都是加上的，行号从 1 起。
func addedLines(text string) []Hunk {
	lines := SplitDiffLines(text)
	if len(lines) == 0 {
		return []Hunk{}
	}
	diffLines := make([]DiffLine, len(lines))
	for i, line := range lines {
		diffLines[i] = DiffLine{Kind: DiffAdded, Text: line, New: i + 1}
	}
	return []Hunk{{Lines: diffLines}}
}

func writeAsNewFile(path string, input map[string]any, clipped bool) *Patch {
	raw, ok := firstStrPresent(input, "content", "Content", "CodeContent")
	if !ok {
		return nil
	}
	content, truncated := unclipText(raw, clipped)
	return &Patch{Path: path, Created: true, Numbered: true, Truncated: truncated, Hunks: addedLines(content)}
}

// editPair 是一处改动的新旧内容：old_string 和 new_string、Target 和 Replacement、TargetContent 和 ReplacementContent
// 里两样都有的第一对。
func editPair(m map[string]any) (oldText, newText string, ok bool) {
	for _, pair := range [][2]string{{"old_string", "new_string"}, {"Target", "Replacement"}, {"TargetContent", "ReplacementContent"}} {
		o, okOld := strPresent(m, pair[0])
		n, okNew := strPresent(m, pair[1])
		if okOld && okNew {
			return o, n, true
		}
	}
	return "", "", false
}

func singleEditChange(path string, input map[string]any, clipped bool) *Patch {
	oldRaw, newRaw, ok := editPair(input)
	if !ok {
		return nil
	}
	oldText, oldTrunc := unclipText(oldRaw, clipped)
	newText, newTrunc := unclipText(newRaw, clipped)
	return &Patch{Path: path, Truncated: oldTrunc || newTrunc, ReplaceAll: replaceAllOf(input),
		Hunks: DiffHunks(oldText, newText, DefaultDiffContext)}
}

func notebookEditChange(path string, input map[string]any, clipped bool) *Patch {
	if p := singleEditChange(path, input, clipped); p != nil {
		return p
	}
	newRaw, ok := strPresent(input, "new_source")
	if !ok {
		return nil
	}
	newText, newTrunc := unclipText(newRaw, clipped)
	if oldRaw, okOld := strPresent(input, "old_source"); okOld {
		oldText, oldTrunc := unclipText(oldRaw, clipped)
		return &Patch{Path: path, Truncated: oldTrunc || newTrunc, Hunks: DiffHunks(oldText, newText, DefaultDiffContext)}
	}
	return &Patch{Path: path, Truncated: newTrunc, Hunks: addedLines(newText)}
}

func multiEditChange(path string, input map[string]any, clipped bool) *Patch {
	edits, _ := input["edits"].([]any)
	if len(edits) == 0 {
		edits, _ = input["ReplacementChunks"].([]any)
	}
	p := &Patch{Path: path, ReplaceAll: replaceAllOf(input)}
	for _, elem := range edits {
		m, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		oldRaw, _ := firstStrPresent(m, "old_string", "TargetContent")
		newRaw, _ := firstStrPresent(m, "new_string", "ReplacementContent")
		oldText, oldTrunc := unclipText(oldRaw, clipped)
		newText, newTrunc := unclipText(newRaw, clipped)
		p.Truncated = p.Truncated || oldTrunc || newTrunc
		p.ReplaceAll = p.ReplaceAll || replaceAllOf(m)
		p.Hunks = append(p.Hunks, DiffHunks(oldText, newText, DefaultDiffContext)...)
	}
	return p
}

func replaceAllOf(m map[string]any) bool {
	return boolOf(m, "replace_all") || boolOf(m, "ReplaceAll") || boolOf(m, "AllowMultiple")
}

func boolOf(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func unclipText(text string, clipped bool) (string, bool) {
	if !clipped {
		return text, false
	}
	return strings.CutSuffix(text, ClipMarker)
}

// SplitDiffLines 把文本按行切分；兼容 \r\n、\r、\n 换行符，结尾的单个换行不算多出一个空行。
func SplitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSuffix(text, "\n")
	return strings.Split(text, "\n")
}

// DiffOp 是行级编辑序列里的一步操作。
type DiffOp int

const (
	DiffOpEqual DiffOp = iota
	DiffOpInsert
	DiffOpDelete
)

// LineEdit 表示行级差分的一步：DiffOpEqual/DiffOpDelete 的 OldIndex 有效，DiffOpEqual/DiffOpInsert 的 NewIndex 有效（从 0 起）。
type LineEdit struct {
	Op       DiffOp
	OldIndex int
	NewIndex int
}

// DiffLines 计算两份行序列的最短编辑序列（Myers 差分），超过默认上限 DiffMaxEdits 或 DiffMaxLines 时退回整段删旧加新。
func DiffLines(oldLines, newLines []string) []LineEdit {
	return DiffLinesWithLimit(oldLines, newLines, DiffMaxEdits)
}

// DiffLinesWithLimit 同 DiffLines，显式指定 Myers 的最大编辑步数上限。
func DiffLinesWithLimit(oldLines, newLines []string, maxEdits int) []LineEdit {
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	a := oldLines[prefix : len(oldLines)-suffix]
	b := newLines[prefix : len(newLines)-suffix]
	var middle []LineEdit
	if len(a)+len(b) <= DiffMaxLines {
		middle = myersDiff(a, b, maxEdits)
	}
	if middle == nil {
		middle = replaceAllEdits(len(a), len(b))
	}
	edits := make([]LineEdit, 0, prefix+len(middle)+suffix)
	for i := range prefix {
		edits = append(edits, LineEdit{Op: DiffOpEqual, OldIndex: i, NewIndex: i})
	}
	for _, e := range middle {
		oi, ni := e.OldIndex, e.NewIndex
		if oi >= 0 {
			oi += prefix
		}
		if ni >= 0 {
			ni += prefix
		}
		edits = append(edits, LineEdit{Op: e.Op, OldIndex: oi, NewIndex: ni})
	}
	for i := range suffix {
		edits = append(edits, LineEdit{
			Op:       DiffOpEqual,
			OldIndex: len(oldLines) - suffix + i,
			NewIndex: len(newLines) - suffix + i,
		})
	}
	return edits
}

// DiffHunks 对比两段文字并切成带 context 行上下文的若干段；context < 0 时使用 DefaultDiffContext。
func DiffHunks(oldText, newText string, context int) []Hunk {
	if context < 0 {
		context = DefaultDiffContext
	}
	a := SplitDiffLines(oldText)
	b := SplitDiffLines(newText)
	edits := DiffLines(a, b)
	lines := make([]DiffLine, len(edits))
	for i, e := range edits {
		switch e.Op {
		case DiffOpEqual:
			lines[i] = DiffLine{Kind: DiffContext, Text: a[e.OldIndex], Old: e.OldIndex + 1, New: e.NewIndex + 1}
		case DiffOpDelete:
			lines[i] = DiffLine{Kind: DiffRemoved, Text: a[e.OldIndex], Old: e.OldIndex + 1}
		case DiffOpInsert:
			lines[i] = DiffLine{Kind: DiffAdded, Text: b[e.NewIndex], New: e.NewIndex + 1}
		}
	}
	return GroupDiffLines(lines, context)
}

// GroupDiffLines 只保留改动行及它们前后 context 行；相隔不超过 2*context 行的改动合并成同一段。
func GroupDiffLines(lines []DiffLine, context int) []Hunk {
	if context < 0 {
		context = DefaultDiffContext
	}
	var hunks []Hunk
	start, end := -1, -1 // [start, end)
	for i, l := range lines {
		if l.Kind == DiffContext {
			continue
		}
		from, to := max(i-context, 0), min(i+context+1, len(lines))
		if start >= 0 && from > end {
			hunks = append(hunks, Hunk{Lines: append([]DiffLine(nil), lines[start:end]...)})
			start = -1
		}
		if start < 0 {
			start = from
		}
		end = to
	}
	if start >= 0 {
		hunks = append(hunks, Hunk{Lines: append([]DiffLine(nil), lines[start:end]...)})
	}
	return hunks
}

func replaceAllEdits(oldSize, newSize int) []LineEdit {
	edits := make([]LineEdit, 0, oldSize+newSize)
	for i := range oldSize {
		edits = append(edits, LineEdit{Op: DiffOpDelete, OldIndex: i, NewIndex: -1})
	}
	for j := range newSize {
		edits = append(edits, LineEdit{Op: DiffOpInsert, OldIndex: -1, NewIndex: j})
	}
	return edits
}

// myersDiff 是 Myers O((N+M)·D) 差分；超过 maxEdits 步时返回 nil。
// 每轮仅保留 k ∈ [-d-1, d+1] 的切片用于回溯，空间复杂度 O(D²)。
func myersDiff(a, b []string, maxEdits int) []LineEdit {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return replaceAllEdits(n, m)
	}
	trace, found := myersSearch(a, b, maxEdits)
	if found < 0 {
		return nil
	}
	return myersBacktrack(trace, found, n, m)
}

func myersSearch(a, b []string, maxEdits int) ([][]int, int) {
	n, m := len(a), len(b)
	maxD := n + m
	limit := min(maxD, maxEdits)
	offset := maxD + 1
	v := make([]int, 2*maxD+3)
	trace := make([][]int, 0, min(limit+1, 256))
	for d := 0; d <= limit; d++ {
		snap := make([]int, 2*d+3)
		copy(snap, v[offset-d-1:offset+d+2])
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			start := v[offset+k-1] + 1
			if myersFromAbove(k, d, v[offset+k-1], v[offset+k+1]) {
				start = v[offset+k+1]
			}
			x := myersFollowSnake(a, b, start, k)
			v[offset+k] = x
			if x >= n && x-k >= m {
				return trace, d
			}
		}
	}
	return nil, -1
}

func myersFromAbove(k, d, left, right int) bool {
	return k == -d || (k != d && left < right)
}

func myersFollowSnake(a, b []string, start, k int) int {
	x := start
	y := x - k
	for x < len(a) && y < len(b) && a[x] == b[y] {
		x++
		y++
	}
	return x
}

func myersBacktrack(trace [][]int, found, n, m int) []LineEdit {
	edits := make([]LineEdit, 0, n+m)
	x, y := n, m
	for d := found; d >= 0; d-- {
		snap := trace[d]
		at := func(k int) int { return snap[k+d+1] }
		k := x - y
		prevK := k - 1
		if myersFromAbove(k, d, at(k-1), at(k+1)) {
			prevK = k + 1
		}
		prevX := at(prevK)
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			edits = append(edits, LineEdit{Op: DiffOpEqual, OldIndex: x, NewIndex: y})
		}
		if d > 0 {
			if x == prevX {
				edits = append(edits, LineEdit{Op: DiffOpInsert, OldIndex: -1, NewIndex: prevY})
			} else {
				edits = append(edits, LineEdit{Op: DiffOpDelete, OldIndex: prevX, NewIndex: -1})
			}
		}
		x, y = prevX, prevY
	}
	slices.Reverse(edits)
	return edits
}
