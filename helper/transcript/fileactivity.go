package transcript

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// FileActivityKind 标识 5 类只读文件工具（stat 协议预留）。
type FileActivityKind string

const (
	FileActivityRead    FileActivityKind = "read"
	FileActivityGrep    FileActivityKind = "grep"
	FileActivityGlob    FileActivityKind = "glob"
	FileActivityListDir FileActivityKind = "list_directory"
	FileActivityStat    FileActivityKind = "stat"
)

// FileActivity 是只读文件工具在步骤列表里携带的轻量元数据（序列化后 <120B），
// 用于两端 L1 行尾计数徽标与 L2/L3 结构化展示，不携带正文。
type FileActivity struct {
	Kind       FileActivityKind `json:"kind"`
	StartLine  int              `json:"start_line,omitempty"`
	EndLine    int              `json:"end_line,omitempty"`
	TotalLines int              `json:"total_lines,omitempty"`
	MatchCount int              `json:"match_count,omitempty"`
	FileCount  int              `json:"file_count,omitempty"`
	EntryCount int              `json:"entry_count,omitempty"`
	Truncated  bool             `json:"truncated,omitempty"`
}

const (
	// FileActivityPreviewMax 是 L2 预览视图保留全部行的上限；超出后转为头尾采样。
	FileActivityPreviewMax = 10
	// FileActivityPreviewHead 是 L2 头尾采样时保留的头部行数。
	FileActivityPreviewHead = 6
	// FileActivityPreviewTail 是 L2 头尾采样时保留的尾部行数。
	FileActivityPreviewTail = 3
	// fileActivityPreviewMaxLineRunes 限制 L2 预览模式单行文本长度，防止超长压缩行撑大推送。
	fileActivityPreviewMaxLineRunes = 240
)

// FileActivityReadLine 是 read 工具输出解析出的一行源码及行号（Num <= 0 表示无行号）。
type FileActivityReadLine struct {
	Num  int    `json:"num,omitempty"`
	Text string `json:"text"`
}

// FileActivityGrepEntry 是 grep 工具输出解析出的一条命中（Line <= 0 表示仅文件路径）。
type FileActivityGrepEntry struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
	Text string `json:"text,omitempty"`
}

// FileActivityDirEntry 是 list_directory 输出解析出的单个目录或文件项。
// ls -l 符号链接的 " -> <target>" 已从 Name 剥离。
type FileActivityDirEntry struct {
	Name  string `json:"name"`
	IsDir bool   `json:"is_dir,omitempty"`
	Meta  string `json:"meta,omitempty"`
	Raw   string `json:"raw,omitempty"`
}

// FileActivityStatField 是 stat 工具输出解析出的一行键值对（或纯文本行）。
type FileActivityStatField struct {
	Key   string `json:"key,omitempty"`
	Value string `json:"value"`
}

// FileActivityView 是 5 类只读文件工具输出经核心统一解析后的结构化视图。
// Omitted == 0 表示完整列表；Omitted > 0 表示切片 [:HeadCount] 为头部、[HeadCount:] 为尾部，中间省略 Omitted 项。
type FileActivityView struct {
	Kind        FileActivityKind        `json:"kind"`
	Empty       bool                    `json:"empty,omitempty"`
	ReadLines   []FileActivityReadLine  `json:"read_lines,omitempty"`
	GrepEntries []FileActivityGrepEntry `json:"grep_entries,omitempty"`
	GlobPaths   []string                `json:"glob_paths,omitempty"`
	DirEntries  []FileActivityDirEntry  `json:"dir_entries,omitempty"`
	StatFields  []FileActivityStatField `json:"stat_fields,omitempty"`
	HeadCount   int                     `json:"head_count,omitempty"`
	Omitted     int                     `json:"omitted,omitempty"`
}

var (
	agyShowingLinesRe    = regexp.MustCompile(`^Showing lines (\d+)-(\d+) of (\d+)`)
	agyPartialReadRe     = regexp.MustCompile(`^Partial read \(lines (\d+)-(\d+) of (\d+)\)`)
	agyTimestampLineRe   = regexp.MustCompile(`^(?:Created|Completed) At:\s+\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}`)
	claudeCatLineRe      = regexp.MustCompile(`^\s*(\d+)[→\t](.*)$`)
	grepMatchLineRe      = regexp.MustCompile(`^(.+?):(\d+)(?::(\d+))?:(.*)$`)
	foundResultsHeaderRe = regexp.MustCompile(`^Found \d+ results?$`)
	lsTotalLineRe        = regexp.MustCompile(`^total\s+\d+$`)
	lsLongLineRe         = regexp.MustCompile(`^([dlcbps-][rwxstST@-]{9})\s+\d+\s+\S+\s+\S+\s+(\S+)\s+(\S+\s+\S+\s+\S+)\s+(.+)$`)
)

func commandFileAction(in map[string]any, labelKeys []string) (kind FileActivityKind, arg string, ok bool) {
	if strings.TrimSpace(firstNonEmpty(in, labelKeys...)) != "" {
		return "", "", false
	}
	switch {
	case strOf(in, "read_path") != "":
		return FileActivityRead, strOf(in, "read_path"), true
	case strOf(in, "search_query") != "":
		return FileActivityGrep, strOf(in, "search_query"), true
	case strOf(in, "list_path") != "":
		return FileActivityListDir, strOf(in, "list_path"), true
	}
	return "", "", false
}

func toolMayHaveFileActivity(name string) bool {
	t, ok := harnessdef.ToolNamed(name)
	if !ok {
		return false
	}
	switch t.Kind {
	case harnessdef.ToolRead:
		return name != "view_image" && name != "list_items"
	case harnessdef.ToolGrep, harnessdef.ToolGlob, harnessdef.ToolListDir, harnessdef.ToolCommand:
		return true
	}
	return false
}

func fileActivityKindOf(name string, in map[string]any, images int) (FileActivityKind, bool) {
	t, ok := harnessdef.ToolNamed(name)
	if !ok {
		return "", false
	}
	switch t.Kind {
	case harnessdef.ToolRead:
		if images > 0 || name == "view_image" || name == "list_items" {
			return "", false
		}
		return FileActivityRead, true
	case harnessdef.ToolGrep:
		return FileActivityGrep, true
	case harnessdef.ToolGlob:
		return FileActivityGlob, true
	case harnessdef.ToolListDir:
		return FileActivityListDir, true
	case harnessdef.ToolCommand:
		kind, _, ok := commandFileAction(in, t.Label)
		return kind, ok
	}
	return "", false
}

func deriveFileActivity(s *Step, in map[string]any) *FileActivity {
	if s == nil || s.Kind != StepTool {
		return nil
	}
	kind, ok := fileActivityKindOf(s.Name, in, len(s.Images))
	if !ok {
		return nil
	}
	fa := &FileActivity{Kind: kind}
	if kind == FileActivityRead {
		applyReadInputRange(fa, in)
	}
	if s.Status != ToolSuccess {
		return fa
	}
	raw, clipped := strings.CutSuffix(s.Result, fsutil.TruncMark)
	if clipped {
		fa.Truncated = true
	}
	switch kind {
	case FileActivityRead:
		fillReadActivity(fa, raw, clipped, s.fileMeta)
	case FileActivityGrep:
		fillGrepActivity(fa, raw, s.fileMeta)
	case FileActivityGlob:
		fillGlobActivity(fa, raw, s.fileMeta)
	case FileActivityListDir:
		fillListDirActivity(fa, raw)
	}
	return fa
}

func forEachLine(s string, fn func(line string)) {
	for {
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			fn(strings.TrimSuffix(s, "\r"))
			return
		}
		fn(strings.TrimSuffix(s[:idx], "\r"))
		s = s[idx+1:]
	}
}

func applyReadInputRange(fa *FileActivity, in map[string]any) {
	if in == nil {
		return
	}
	if start, ok := positiveIntArg(in, "StartLine"); ok {
		fa.StartLine = int(start)
	} else if offset, ok := positiveIntArg(in, "offset"); ok {
		fa.StartLine = int(offset)
	}
	if end, ok := positiveIntArg(in, "EndLine"); ok {
		fa.EndLine = int(end)
	} else if limit, ok := positiveIntArg(in, "limit"); ok && fa.StartLine > 0 {
		fa.EndLine = fa.StartLine + int(limit) - 1
	}
}

func fillReadActivity(fa *FileActivity, raw string, clipped bool, meta *ToolUseResult) {
	fillReadActivityBody(fa, raw, clipped, meta)
	if fa.TotalLines > 0 && fa.EndLine > 0 && fa.EndLine < fa.TotalLines {
		fa.Truncated = true
	}
}

func matchClaudeCatLine(ln string) (num int, text string, ok bool) {
	m := claudeCatLineRe.FindStringSubmatch(ln)
	if len(m) != 3 {
		return 0, "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0, "", false
	}
	return n, m[2], true
}

func matchGrepMatchLine(ln string) (path string, line, col int, text string, ok bool) {
	m := grepMatchLineRe.FindStringSubmatch(ln)
	if len(m) != 5 {
		return "", 0, 0, "", false
	}
	lineNum, _ := strconv.Atoi(m[2])
	if m[3] != "" {
		col, _ = strconv.Atoi(m[3])
	}
	return m[1], lineNum, col, m[4], true
}

func fillReadActivityBody(fa *FileActivity, raw string, clipped bool, meta *ToolUseResult) {
	if meta != nil && meta.File != nil {
		f := meta.File
		if f.StartLine > 0 {
			fa.StartLine = f.StartLine
		} else if fa.StartLine == 0 && f.NumLines > 0 {
			fa.StartLine = 1
		}
		if f.NumLines > 0 {
			start := max(fa.StartLine, 1)
			fa.StartLine = start
			fa.EndLine = start + f.NumLines - 1
		}
		if f.TotalLines > 0 {
			fa.TotalLines = f.TotalLines
		}
		return
	}
	clean := strings.TrimRight(raw, "\r\n")
	if clean == "" {
		return
	}
	// Antigravity read_file header: optional "Created At:"/"Completed At:" + "Showing lines A-B of C" or "Partial read (lines A-B of C)..."
	if body, a, b, c, partial, ok := stripAgyReadPreamble(clean); ok {
		if a > 0 {
			fa.StartLine = a
		}
		if c > 0 {
			fa.TotalLines = c
		}
		if partial {
			fa.Truncated = true
			if body != "" {
				bodyLines := 0
				forEachLine(body, func(string) { bodyLines++ })
				if bodyLines > 0 {
					fa.EndLine = max(fa.StartLine, 1) + bodyLines - 1
				}
			}
		} else if b > 0 {
			fa.EndLine = b
		}
		return
	}
	// Claude Read cat -n numbered lines: "     1→..."
	firstNum, lastNum, numberedCount, total := 0, 0, 0, 0
	forEachLine(clean, func(ln string) {
		total++
		if n, _, ok := matchClaudeCatLine(ln); ok {
			if firstNum == 0 {
				firstNum = n
			}
			lastNum = n
			numberedCount++
		}
	})
	if numberedCount > 0 {
		fa.StartLine = firstNum
		fa.EndLine = lastNum
		if !clipped && firstNum == 1 && fa.TotalLines == 0 {
			fa.TotalLines = lastNum
		}
		return
	}
	if fa.StartLine == 0 {
		fa.StartLine = 1
	}
	fa.EndLine = fa.StartLine + total - 1
	if !clipped && fa.StartLine == 1 && fa.TotalLines == 0 {
		fa.TotalLines = total
	}
}

func fillGrepActivity(fa *FileActivity, raw string, meta *ToolUseResult) {
	if meta != nil && (meta.NumFiles > 0 || meta.NumMatches > 0 || meta.NumLines > 0 || len(meta.Filenames) > 0 || meta.Truncated || meta.Mode != "") {
		fa.FileCount = max(meta.NumFiles, len(meta.Filenames))
		fa.MatchCount = meta.NumMatches
		if fa.MatchCount == 0 && meta.NumLines > 0 && meta.Mode == "content" {
			fa.MatchCount = meta.NumLines
		}
		if meta.Truncated {
			fa.Truncated = true
		}
		if meta.AppliedLimit > 0 && (fa.FileCount >= meta.AppliedLimit || fa.MatchCount >= meta.AppliedLimit) {
			fa.Truncated = true
		}
		return
	}
	clean := strings.TrimSpace(stripAgyTimestampHeader(raw))
	if clean == "" || isEmptySearchText(clean) {
		return
	}
	files := map[string]struct{}{}
	matches := 0
	pathOnly := 0
	forEachLine(clean, func(rawLine string) {
		ln := strings.TrimSpace(rawLine)
		if ln == "" || ln == "--" {
			return
		}
		if path, _, _, _, ok := matchGrepMatchLine(ln); ok {
			files[path] = struct{}{}
			matches++
		} else if !isGrepHeaderLine(ln) {
			pathOnly++
		}
	})
	if matches > 0 {
		fa.MatchCount = matches
		fa.FileCount = len(files)
		return
	}
	fa.FileCount = pathOnly
}

func fillGlobActivity(fa *FileActivity, raw string, meta *ToolUseResult) {
	if meta != nil && (meta.NumFiles > 0 || len(meta.Filenames) > 0 || meta.Truncated) {
		fa.FileCount = max(meta.NumFiles, len(meta.Filenames))
		if meta.Truncated {
			fa.Truncated = true
		}
		return
	}
	clean := strings.TrimSpace(stripAgyTimestampHeader(raw))
	if clean == "" || isEmptySearchText(clean) {
		return
	}
	count := 0
	forEachLine(clean, func(rawLine string) {
		ln := strings.TrimSpace(rawLine)
		if ln == "" || isGlobHeaderLine(ln) {
			return
		}
		count++
	})
	fa.FileCount = count
}

func fillListDirActivity(fa *FileActivity, raw string) {
	clean := strings.TrimSpace(stripAgyTimestampHeader(raw))
	if clean == "" {
		return
	}
	count := 0
	forEachLine(clean, func(rawLine string) {
		ln := strings.TrimSpace(rawLine)
		if ln == "" || isListDirHeaderLine(ln) {
			return
		}
		count++
	})
	fa.EntryCount = count
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func isEmptySearchText(s string) bool {
	trimmed := strings.TrimSpace(s)
	return strings.EqualFold(trimmed, "no files found") ||
		hasPrefixFold(trimmed, "no matches found") ||
		hasPrefixFold(trimmed, "found 0 ")
}

func isGlobHeaderLine(ln string) bool {
	return strings.HasPrefix(ln, "Found ") && foundResultsHeaderRe.MatchString(ln)
}

func isGrepHeaderLine(ln string) bool {
	return strings.HasPrefix(ln, "Summary:") || isGlobHeaderLine(ln)
}

func isListDirHeaderLine(ln string) bool {
	return strings.HasPrefix(ln, "Summary:") || (strings.HasPrefix(ln, "total") && lsTotalLineRe.MatchString(ln))
}

func deriveFileActivityPreview(s *Step) *FileActivityView {
	if s == nil || s.FileActivity == nil || s.Status == ToolRunning || s.Status == ToolFailed {
		return nil
	}
	if s.Result == "" || s.ResultCode != "" || s.ResultInDetail {
		return nil
	}
	return ParseFileActivityView(s.FileActivity.Kind, s.Result, s.FileActivity.StartLine, true)
}

// ParseFileActivityView 将 5 类只读文件工具的纯输出正文统一解析为结构化视图。
// previewOnly 为真时按 FileActivityPreviewMax/Head/Tail 做流式头尾采样并截断超长单行文本。
func ParseFileActivityView(kind FileActivityKind, body string, startLine int, previewOnly bool) *FileActivityView {
	raw, _ := strings.CutSuffix(body, fsutil.TruncMark)
	raw = strings.TrimRight(raw, "\r\n")
	switch kind {
	case FileActivityRead:
		return parseReadView(raw, startLine, previewOnly)
	case FileActivityGrep:
		return parseGrepView(raw, previewOnly)
	case FileActivityGlob:
		return parseGlobView(raw, previewOnly)
	case FileActivityListDir:
		return parseListDirView(raw, previewOnly)
	default:
		return parseStatViewWithKind(kind, raw, previewOnly)
	}
}

func previewClip(s string, previewOnly bool) string {
	if !previewOnly {
		return s
	}
	return fsutil.TruncateRunes(s, fileActivityPreviewMaxLineRunes)
}

type indexedViewLine struct {
	idx  int
	text string
}

// sampleViewLines 流式遍历文本并可选头尾采样：总行数 <= FileActivityPreviewMax 或非 previewOnly 时保留全部。
func sampleViewLines(body string, previewOnly bool, skipFirst func(string) bool, keep func(string) bool) (head, tail []indexedViewLine, omitted int) {
	first := true
	idx := 0
	keepAll := true
	var all []indexedViewLine
	var ring [FileActivityPreviewTail]indexedViewLine
	ringPos := 0
	forEachLine(body, func(raw string) {
		if first {
			first = false
			if skipFirst != nil && skipFirst(raw) {
				return
			}
		}
		if keep != nil && !keep(raw) {
			return
		}
		entry := indexedViewLine{idx: idx, text: raw}
		idx++
		if keepAll {
			all = append(all, entry)
			if previewOnly && len(all) > FileActivityPreviewMax {
				keepAll = false
				head = append([]indexedViewLine(nil), all[:FileActivityPreviewHead]...)
				copy(ring[:], all[len(all)-FileActivityPreviewTail:])
				all = nil
			}
			return
		}
		ring[ringPos] = entry
		ringPos = (ringPos + 1) % FileActivityPreviewTail
	})
	if keepAll {
		return all, nil, 0
	}
	tail = make([]indexedViewLine, FileActivityPreviewTail)
	for i := range FileActivityPreviewTail {
		tail[i] = ring[(ringPos+i)%FileActivityPreviewTail]
	}
	return head, tail, idx - len(head) - len(tail)
}

// sampleParsedItems 流式解析并可选头尾采样：非 previewOnly 时直接写入结果切片；
// previewOnly 时使用栈上环形缓冲保留尾部项，避免中间 []indexedViewLine 分配。
func sampleParsedItems[T any](body string, previewOnly bool, parse func(string) (T, bool)) (items []T, headCount, omitted int) {
	if !previewOnly {
		forEachLine(body, func(raw string) {
			if item, ok := parse(raw); ok {
				items = append(items, item)
			}
		})
		return items, 0, 0
	}
	var head []T
	var ring [FileActivityPreviewTail]T
	ringPos := 0
	total := 0
	keepAll := true
	forEachLine(body, func(raw string) {
		item, ok := parse(raw)
		if !ok {
			return
		}
		if keepAll {
			head = append(head, item)
			total++
			if len(head) > FileActivityPreviewMax {
				keepAll = false
				copy(ring[:], head[len(head)-FileActivityPreviewTail:])
				head = head[:FileActivityPreviewHead]
			}
			return
		}
		ring[ringPos] = item
		ringPos = (ringPos + 1) % FileActivityPreviewTail
		total++
	})
	if keepAll {
		return head, 0, 0
	}
	items = make([]T, len(head)+FileActivityPreviewTail)
	copy(items, head)
	for i := range FileActivityPreviewTail {
		items[len(head)+i] = ring[(ringPos+i)%FileActivityPreviewTail]
	}
	return items, len(head), total - len(head) - FileActivityPreviewTail
}

func buildSampledView[T any](kind FileActivityKind, body string, previewOnly bool, parse func(string) (T, bool), assign func(*FileActivityView, []T)) *FileActivityView {
	items, headCount, omitted := sampleParsedItems(body, previewOnly, parse)
	if len(items) == 0 {
		return &FileActivityView{Kind: kind, Empty: true}
	}
	view := &FileActivityView{Kind: kind}
	assign(view, items)
	if omitted > 0 {
		view.HeadCount = headCount
		view.Omitted = omitted
	}
	return view
}

func stripAgyTimestampHeader(raw string) string {
	rest := raw
	for range 2 {
		line := rest
		after := ""
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			line = rest[:nl]
			after = rest[nl+1:]
		}
		if agyTimestampLineRe.MatchString(strings.TrimSpace(line)) {
			rest = after
			continue
		}
		break
	}
	return rest
}

func stripAgyReadPreamble(raw string) (body string, start, end, total int, partial, ok bool) {
	rest := raw
	for step := range 3 {
		line := rest
		after := ""
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			line = rest[:nl]
			after = rest[nl+1:]
		}
		trimmed := strings.TrimSpace(line)
		if m := agyShowingLinesRe.FindStringSubmatch(trimmed); len(m) == 4 {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			c, _ := strconv.Atoi(m[3])
			return after, a, b, c, false, true
		}
		if m := agyPartialReadRe.FindStringSubmatch(trimmed); len(m) == 4 {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			c, _ := strconv.Atoi(m[3])
			return after, a, b, c, true, true
		}
		if step < 2 && (strings.HasPrefix(trimmed, "Created At:") || strings.HasPrefix(trimmed, "Completed At:")) && after != "" {
			rest = after
			continue
		}
		break
	}
	return raw, 0, 0, 0, false, false
}

func parseReadViewLine(ln string, fallback int, previewOnly bool) FileActivityReadLine {
	if n, text, ok := matchClaudeCatLine(ln); ok {
		return FileActivityReadLine{Num: n, Text: previewClip(text, previewOnly)}
	}
	return FileActivityReadLine{Num: fallback, Text: previewClip(ln, previewOnly)}
}

func parseReadView(raw string, startLine int, previewOnly bool) *FileActivityView {
	if raw == "" {
		return &FileActivityView{Kind: FileActivityRead, Empty: true}
	}
	start := max(startLine, 1)
	if stripped, hdrStart, _, _, _, ok := stripAgyReadPreamble(raw); ok {
		if hdrStart > 0 {
			start = hdrStart
		}
		raw = stripped
		if raw == "" {
			return &FileActivityView{Kind: FileActivityRead, Empty: true}
		}
	}
	headRaw, tailRaw, omitted := sampleViewLines(raw, previewOnly, nil, nil)
	if len(headRaw) == 0 && len(tailRaw) == 0 {
		return &FileActivityView{Kind: FileActivityRead, Empty: true}
	}
	lines := make([]FileActivityReadLine, 0, len(headRaw)+len(tailRaw))
	next := start
	for _, item := range headRaw {
		rl := parseReadViewLine(item.text, next, previewOnly)
		lines = append(lines, rl)
		next = rl.Num + 1
	}
	tailNext := 0
	for i, item := range tailRaw {
		fallback := start + item.idx
		if i > 0 {
			fallback = tailNext
		}
		rl := parseReadViewLine(item.text, fallback, previewOnly)
		lines = append(lines, rl)
		tailNext = rl.Num + 1
	}
	view := &FileActivityView{
		Kind:      FileActivityRead,
		ReadLines: lines,
	}
	if omitted > 0 {
		view.HeadCount = len(headRaw)
		view.Omitted = omitted
	}
	return view
}

func parseGrepLine(line string, previewOnly bool) (FileActivityGrepEntry, bool) {
	ln := strings.TrimSpace(line)
	if ln == "" || ln == "--" {
		return FileActivityGrepEntry{}, false
	}
	if path, lineNum, col, text, ok := matchGrepMatchLine(ln); ok {
		return FileActivityGrepEntry{
			Path: path,
			Line: lineNum,
			Col:  col,
			Text: previewClip(strings.TrimSpace(text), previewOnly),
		}, true
	}
	if isGrepHeaderLine(ln) {
		return FileActivityGrepEntry{}, false
	}
	return FileActivityGrepEntry{Path: ln}, true
}

func parseGrepView(raw string, previewOnly bool) *FileActivityView {
	raw = stripAgyTimestampHeader(raw)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || isEmptySearchText(trimmed) {
		return &FileActivityView{Kind: FileActivityGrep, Empty: true}
	}
	return buildSampledView(FileActivityGrep, raw, previewOnly,
		func(line string) (FileActivityGrepEntry, bool) {
			return parseGrepLine(line, previewOnly)
		},
		func(v *FileActivityView, items []FileActivityGrepEntry) {
			v.GrepEntries = items
		},
	)
}

func parseGlobView(raw string, previewOnly bool) *FileActivityView {
	raw = stripAgyTimestampHeader(raw)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || isEmptySearchText(trimmed) {
		return &FileActivityView{Kind: FileActivityGlob, Empty: true}
	}
	return buildSampledView(FileActivityGlob, raw, previewOnly,
		func(line string) (string, bool) {
			ln := strings.TrimSpace(line)
			if ln == "" || isGlobHeaderLine(ln) {
				return "", false
			}
			return ln, true
		},
		func(v *FileActivityView, items []string) {
			v.GlobPaths = items
		},
	)
}

func parseDirViewLine(ln string, previewOnly bool) FileActivityDirEntry {
	if m := lsLongLineRe.FindStringSubmatch(ln); len(m) == 5 {
		perms := m[1]
		size := m[2]
		date := m[3]
		name := strings.TrimSpace(m[4])
		if strings.HasPrefix(perms, "l") {
			if linkName, _, ok := strings.Cut(name, " -> "); ok {
				name = strings.TrimSpace(linkName)
			}
		}
		isDir := strings.HasPrefix(perms, "d") || strings.HasSuffix(name, "/")
		return FileActivityDirEntry{
			Name:  strings.TrimSuffix(name, "/"),
			IsDir: isDir,
			Meta:  perms + " " + size + " " + date,
			Raw:   previewClip(ln, previewOnly),
		}
	}
	isDir := strings.HasSuffix(ln, "/")
	return FileActivityDirEntry{
		Name:  strings.TrimSuffix(ln, "/"),
		IsDir: isDir,
	}
}

func parseListDirView(raw string, previewOnly bool) *FileActivityView {
	raw = stripAgyTimestampHeader(raw)
	if strings.TrimSpace(raw) == "" {
		return &FileActivityView{Kind: FileActivityListDir, Empty: true}
	}
	return buildSampledView(FileActivityListDir, raw, previewOnly,
		func(line string) (FileActivityDirEntry, bool) {
			ln := strings.TrimSpace(line)
			if ln == "" || isListDirHeaderLine(ln) {
				return FileActivityDirEntry{}, false
			}
			return parseDirViewLine(ln, previewOnly), true
		},
		func(v *FileActivityView, items []FileActivityDirEntry) {
			v.DirEntries = items
		},
	)
}

func parseStatViewLine(ln string, previewOnly bool) FileActivityStatField {
	if k, v, ok := strings.Cut(ln, ":"); ok && strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
		return FileActivityStatField{
			Key:   strings.TrimSpace(k),
			Value: previewClip(strings.TrimSpace(v), previewOnly),
		}
	}
	return FileActivityStatField{Value: previewClip(ln, previewOnly)}
}

func parseStatViewWithKind(kind FileActivityKind, raw string, previewOnly bool) *FileActivityView {
	raw = stripAgyTimestampHeader(raw)
	if strings.TrimSpace(raw) == "" {
		return &FileActivityView{Kind: kind, Empty: true}
	}
	return buildSampledView(kind, raw, previewOnly,
		func(line string) (FileActivityStatField, bool) {
			ln := strings.TrimSpace(line)
			if ln == "" {
				return FileActivityStatField{}, false
			}
			return parseStatViewLine(ln, previewOnly), true
		},
		func(v *FileActivityView, items []FileActivityStatField) {
			v.StatFields = items
		},
	)
}
