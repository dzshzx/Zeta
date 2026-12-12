package transcript

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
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

// diffOf 算出一次工具调用改了什么、客户端该怎么画；不是改文件的工具、参数还没到、没什么可画时为 nil。
// 工具按两种工具的表认（harnessdef.ToolNamed），参数键也从表里取。patch 是工具结果里的 structuredPatch（Step.Patch）：
// 有改动（或说新建了文件）时照它画，带真实行号；否则按参数里的新旧内容对比：
//
//   - 整份写（harnessdef.ToolWrite）：Content 是整份新内容。还不知道是不是新建的先当作新文件画，结果说是改写已有的文件时换成
//     Claude Code 给的对比。
//   - 改一处（ToolEdit）：Edits 里有旧内容的第一对（新内容没给时是删掉）；都没有、只有 Content 时当作整段加上的。
//   - 改多处（ToolMultiEdit）：Chunks 列表里的每一处，各按 Edits 认。
//   - 删除（ToolDelete）：Content 是删掉的整份内容。
//   - 改名（ToolMove）：参数里没有改动，只按 patch 画。
//
// 全部替换看 ReplaceAll（改多处时每一处也看）。
func diffOf(name string, input map[string]any, patch *Patch, clipped bool) *Diff {
	t, _ := harnessdef.ToolNamed(name)
	var change func(harnessdef.Tool, string, map[string]any, bool) *Diff
	switch t.Kind {
	case harnessdef.ToolWrite:
		change = writeAsNewFile
	case harnessdef.ToolEdit:
		change = singleEditChange
	case harnessdef.ToolMultiEdit:
		change = multiEditChange
	case harnessdef.ToolDelete:
		change = deletedFile
	case harnessdef.ToolMove:
		change = func(harnessdef.Tool, string, map[string]any, bool) *Diff { return nil } // 改了内容时结果里带着对比
	default:
		return nil
	}
	path := firstNonEmpty(input, t.Path...)
	if path == "" {
		return nil
	}
	if patch != nil && (len(patch.Hunks) > 0 || patch.Created) {
		return patchDiff(t, path, input, patch, clipped)
	}
	if patch != nil && t.Kind == harnessdef.ToolWrite {
		// 整份重写已有的文件、内容没变：Claude Code 给的对比是空的，不当新文件画
		return &Diff{Path: path, Overwrite: true, Numbered: true, Hunks: []Hunk{}}
	}
	p := change(t, path, input, clipped)
	if p == nil || (len(p.Hunks) == 0 && !p.Created) {
		return nil
	}
	return p
}

func patchDiff(t harnessdef.Tool, path string, input map[string]any, patch *Patch, clipped bool) *Diff {
	switch {
	case t.Kind == harnessdef.ToolWrite && patch.Created:
		// Claude Code 新建文件时 structuredPatch 是空的：整份内容在参数里
		if p := writeAsNewFile(t, path, input, clipped); p != nil {
			return p
		}
		return &Diff{Path: path, Created: true, Numbered: true, Hunks: patch.Hunks}
	case t.Kind == harnessdef.ToolWrite:
		return &Diff{Path: path, Overwrite: true, Numbered: true, Hunks: patch.Hunks}
	default:
		return &Diff{Path: path, Created: patch.Created, Numbered: true, ReplaceAll: anyTrue(input, t.ReplaceAll), Hunks: patch.Hunks}
	}
}

// wholeText 是整段内容都是 kind（加上的或去掉的），行号从 1 起。
func wholeText(text, kind string) []Hunk {
	lines := SplitDiffLines(text)
	if len(lines) == 0 {
		return []Hunk{}
	}
	diffLines := make([]DiffLine, len(lines))
	for i, line := range lines {
		diffLines[i] = DiffLine{Kind: kind, Text: line}
		if kind == DiffRemoved {
			diffLines[i].Old = i + 1
		} else {
			diffLines[i].New = i + 1
		}
	}
	return []Hunk{{Lines: diffLines}}
}

func deletedFile(t harnessdef.Tool, path string, input map[string]any, clipped bool) *Diff {
	return wholeFile(t, path, input, clipped, DiffRemoved)
}

func writeAsNewFile(t harnessdef.Tool, path string, input map[string]any, clipped bool) *Diff {
	return wholeFile(t, path, input, clipped, DiffAdded)
}

// wholeFile 是整个文件加上（新建）或去掉（删除）的改动，内容在参数里；没给内容时为 nil。
func wholeFile(t harnessdef.Tool, path string, input map[string]any, clipped bool, kind string) *Diff {
	raw, ok := firstStrPresent(input, t.Content...)
	if !ok {
		return nil
	}
	content, truncated := unclipText(raw, clipped)
	return &Diff{Path: path, Created: kind == DiffAdded, Numbered: true, Truncated: truncated, Hunks: wholeText(content, kind)}
}

// editPair 是一处改动的新旧内容：pairs（旧内容键、新内容键）里有旧内容的第一对；新内容没给时是空串（删掉旧内容）。
func editPair(m map[string]any, pairs [][2]string) (oldText, newText string, ok bool) {
	for _, pair := range pairs {
		if o, ok := strPresent(m, pair[0]); ok {
			n, _ := strPresent(m, pair[1])
			return o, n, true
		}
	}
	return "", "", false
}

func singleEditChange(t harnessdef.Tool, path string, input map[string]any, clipped bool) *Diff {
	oldRaw, newRaw, ok := editPair(input, t.Edits)
	if !ok {
		// 只给新内容（往笔记本里插一格）：整段是加上的
		newRaw, ok := firstStrPresent(input, t.Content...)
		if !ok {
			return nil
		}
		newText, truncated := unclipText(newRaw, clipped)
		return &Diff{Path: path, Truncated: truncated, Hunks: wholeText(newText, DiffAdded)}
	}
	oldText, oldTrunc := unclipText(oldRaw, clipped)
	newText, newTrunc := unclipText(newRaw, clipped)
	return &Diff{Path: path, Truncated: oldTrunc || newTrunc, ReplaceAll: anyTrue(input, t.ReplaceAll),
		Hunks: DiffHunks(oldText, newText, DefaultDiffContext)}
}

func multiEditChange(t harnessdef.Tool, path string, input map[string]any, clipped bool) *Diff {
	var edits []any
	for _, key := range t.Chunks {
		if edits, _ = input[key].([]any); len(edits) > 0 {
			break
		}
	}
	p := &Diff{Path: path, ReplaceAll: anyTrue(input, t.ReplaceAll)}
	for _, elem := range edits {
		m, ok := elem.(map[string]any)
		if !ok {
			continue
		}
		oldRaw, newRaw, ok := editPair(m, t.Edits)
		if !ok {
			continue
		}
		oldText, oldTrunc := unclipText(oldRaw, clipped)
		newText, newTrunc := unclipText(newRaw, clipped)
		p.Truncated = p.Truncated || oldTrunc || newTrunc
		p.ReplaceAll = p.ReplaceAll || anyTrue(m, t.ReplaceAll)
		p.Hunks = append(p.Hunks, DiffHunks(oldText, newText, DefaultDiffContext)...)
	}
	return p
}

// anyTrue：m 里 keys 有一个是 true。
func anyTrue(m map[string]any, keys []string) bool {
	for _, key := range keys {
		if v, _ := m[key].(bool); v {
			return true
		}
	}
	return false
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
