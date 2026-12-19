package chatview

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	fileActPreviewMax  = 12
	fileActPreviewHead = 6
	fileActPreviewTail = 4
	fileActTruncMark   = "\n…"
)

var (
	fileActAgyShowingRe = regexp.MustCompile(`^Showing lines (\d+)-(\d+) of (\d+)`)
	fileActCatLineRe    = regexp.MustCompile(`^\s*(\d+)[→\t](.*)$`)
	fileActGrepMatchRe  = regexp.MustCompile(`^(.+?):(\d+)(?::\d+)?:(.*)$`)
	fileActLsTotalRe    = regexp.MustCompile(`^total\s+\d+$`)
	fileActLsLongRe     = regexp.MustCompile(`^([dlcbps-][rwxstST@-]{9})\s+\d+\s+\S+\s+\S+\s+\S+\s+\S+\s+\S+\s+\S+\s+(.+)$`)
)

// FileActivityBadge 返回 5 类只读文件工具在 L1 折叠行尾显示的计数徽标文案；无有效计数时返回空串。
func FileActivityBadge(fa *items.FileActivity, status items.ToolStatus) string {
	if fa == nil {
		return ""
	}
	switch fa.Kind {
	case items.FileActivityRead:
		if fa.StartLine > 0 && fa.EndLine >= fa.StartLine {
			if fa.StartLine == 1 && fa.TotalLines > 0 && fa.EndLine >= fa.TotalLines && !fa.Truncated {
				return locales.ChatFileActLines(fa.TotalLines)
			}
			if fa.TotalLines > 0 && (fa.StartLine > 1 || fa.EndLine < fa.TotalLines) {
				return locales.ChatFileActLineRangeOf(fa.StartLine, fa.EndLine, fa.TotalLines)
			}
			if fa.StartLine > 1 || fa.Truncated {
				return locales.ChatFileActLineRange(fa.StartLine, fa.EndLine)
			}
			return locales.ChatFileActLines(fa.EndLine)
		}
		if fa.TotalLines > 0 {
			return locales.ChatFileActLines(fa.TotalLines)
		}
	case items.FileActivityGrep:
		if fa.MatchCount > 0 && fa.FileCount > 0 {
			return locales.ChatFileActMatchesInFiles(fa.MatchCount, fa.FileCount)
		}
		if fa.MatchCount > 0 {
			return locales.ChatFileActMatches(fa.MatchCount)
		}
		if fa.FileCount > 0 {
			return locales.ChatFileActFiles(fa.FileCount)
		}
		if status == items.ToolSuccess {
			return locales.ChatFileActMatches(0)
		}
	case items.FileActivityGlob:
		if fa.FileCount > 0 {
			return locales.ChatFileActFiles(fa.FileCount)
		}
		if status == items.ToolSuccess {
			return locales.ChatFileActFiles(0)
		}
	case items.FileActivityListDir:
		if fa.EntryCount > 0 {
			return locales.ChatFileActEntries(fa.EntryCount)
		}
		if status == items.ToolSuccess {
			return locales.ChatFileActEntries(0)
		}
	case items.FileActivityStat:
		if fa.EntryCount > 0 {
			return locales.ChatFileActEntries(fa.EntryCount)
		}
		if fa.FileCount > 0 {
			return locales.ChatFileActFiles(fa.FileCount)
		}
		if fa.TotalLines > 0 {
			return locales.ChatFileActLines(fa.TotalLines)
		}
	}
	return ""
}

// FileActivityCountBadge 绘制只读文件工具 L1/L3 共用的等宽计数徽标。
func FileActivityCountBadge(badge string) {
	if badge == "" {
		return
	}
	k := widget.Of()
	widget.Surface{Shape: widget.ShapeMicro, Fill: k.Chip}.Paint(ui.Box()).
		Style(style.Padding(1, 6), style.NoShrink(true)).Children(func() {
		widget.NumericMeta(badge, k.Secondary)
	})
}

// FileActivityBody 从步骤与拉取到的工具详情中提取纯输出正文（剥离 Head 参数前缀与尾部截断标记），并返回是否存在截断标记。
// 仅剥离 Head 后单次拼接分隔符，保留文件自身的前导空行以确保行号不偏移。
func FileActivityBody(s items.Step, val ToolDetailValue, locale string) (body string, clipped bool) {
	raw := val.Text
	if val.Head != "" && strings.HasPrefix(raw, val.Head) {
		rest := strings.TrimPrefix(raw, val.Head)
		switch {
		case strings.HasPrefix(rest, "\r\n\r\n"):
			rest = rest[4:]
		case strings.HasPrefix(rest, "\n\n"):
			rest = rest[2:]
		case strings.HasPrefix(rest, "\r\n"):
			rest = rest[2:]
		case strings.HasPrefix(rest, "\n"):
			rest = rest[1:]
		}
		raw = rest
	}
	if raw == "" {
		raw = s.ResultSaid(locale)
	}
	if strings.HasSuffix(raw, fileActTruncMark) {
		clipped = true
		raw = strings.TrimSuffix(raw, fileActTruncMark)
	}
	if val.Truncated {
		clipped = true
	}
	return strings.TrimRight(raw, "\r\n"), clipped
}

// ReadLine 是 read 文件活动解析出的一行源码及行号（Num <= 0 表示无行号）。
type ReadLine struct {
	Num  int
	Text string
}

// forEachLine 按 '\n' 逐行遍历并剥离行尾 '\r'，避免对整段大文本做 strings.ReplaceAll 拷贝。
func forEachLine(body string, fn func(line string)) {
	for {
		nl := strings.IndexByte(body, '\n')
		if nl < 0 {
			fn(strings.TrimSuffix(body, "\r"))
			return
		}
		fn(strings.TrimSuffix(body[:nl], "\r"))
		body = body[nl+1:]
	}
}

type previewWindow[T any] struct {
	head    []T
	tail    []T
	total   int
	omitted int
}

type indexedLine struct {
	idx  int
	text string
}

func sampleIndexedLines(body string, skipFirst func(string) bool, keep func(string) bool) (all []indexedLine, head []indexedLine, tail []indexedLine, total int) {
	first := true
	idx := 0
	keepAll := true
	ring := make([]indexedLine, 0, fileActPreviewTail)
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
		entry := indexedLine{idx: idx, text: raw}
		idx++
		total++
		if keepAll {
			all = append(all, entry)
			if len(all) > fileActPreviewMax {
				keepAll = false
				head = append([]indexedLine(nil), all[:fileActPreviewHead]...)
				ring = append(ring, all[len(all)-fileActPreviewTail:]...)
				all = nil
			}
			return
		}
		ring[ringPos] = entry
		ringPos = (ringPos + 1) % fileActPreviewTail
	})
	if keepAll {
		return all, nil, nil, total
	}
	tail = make([]indexedLine, len(ring))
	for i := range ring {
		tail[i] = ring[(ringPos+i)%len(ring)]
	}
	return nil, head, tail, total
}

func parseReadLine(ln string, fallback int) ReadLine {
	if m := fileActCatLineRe.FindStringSubmatch(ln); len(m) == 3 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return ReadLine{Num: n, Text: m[2]}
		}
	}
	return ReadLine{Num: fallback, Text: ln}
}

func parseReadHeader(first string, fa *items.FileActivity) (start int, skipped bool) {
	start = 1
	if fa != nil && fa.StartLine > 0 {
		start = fa.StartLine
	}
	if m := fileActAgyShowingRe.FindStringSubmatch(strings.TrimSpace(first)); len(m) == 4 {
		if a, err := strconv.Atoi(m[1]); err == nil && a > 0 {
			start = a
		}
		return start, true
	}
	return start, false
}

// ParseReadLines 解析 read 工具输出为带行号的行列表，兼容 Antigravity 页眉与 Claude cat -n 编号前缀。
func ParseReadLines(body string, fa *items.FileActivity) []ReadLine {
	if body == "" {
		return nil
	}
	start := 1
	if fa != nil && fa.StartLine > 0 {
		start = fa.StartLine
	}
	var out []ReadLine
	first := true
	next := start
	forEachLine(body, func(ln string) {
		if first {
			first = false
			var skipped bool
			next, skipped = parseReadHeader(ln, fa)
			if skipped {
				return
			}
		}
		rl := parseReadLine(ln, next)
		out = append(out, rl)
		next = rl.Num + 1
	})
	return out
}

func parseReadPreview(body string, fa *items.FileActivity) previewWindow[ReadLine] {
	if body == "" {
		return previewWindow[ReadLine]{}
	}
	start := 1
	if fa != nil && fa.StartLine > 0 {
		start = fa.StartLine
	}
	all, headRaw, tailRaw, total := sampleIndexedLines(body, func(first string) bool {
		var skipped bool
		start, skipped = parseReadHeader(first, fa)
		return skipped
	}, nil)
	if all != nil {
		out := make([]ReadLine, 0, len(all))
		next := start
		for _, item := range all {
			rl := parseReadLine(item.text, next)
			out = append(out, rl)
			next = rl.Num + 1
		}
		return previewWindow[ReadLine]{head: out, total: total}
	}
	head := make([]ReadLine, 0, len(headRaw))
	next := start
	for _, item := range headRaw {
		rl := parseReadLine(item.text, next)
		head = append(head, rl)
		next = rl.Num + 1
	}
	tail := make([]ReadLine, 0, len(tailRaw))
	tailNext := 0
	for i, item := range tailRaw {
		fallback := start + item.idx
		if i > 0 {
			fallback = tailNext
		}
		rl := parseReadLine(item.text, fallback)
		tail = append(tail, rl)
		tailNext = rl.Num + 1
	}
	return previewWindow[ReadLine]{
		head:    head,
		tail:    tail,
		total:   total,
		omitted: total - len(head) - len(tail),
	}
}

// GrepEntry 是 grep 工具输出解析出的一条命中（Line > 0 表示行内命中，否则为仅文件路径）。
type GrepEntry struct {
	File string
	Line int
	Text string
}

func parseGrepLine(ln string) GrepEntry {
	if m := fileActGrepMatchRe.FindStringSubmatch(ln); len(m) == 4 {
		n, _ := strconv.Atoi(m[2])
		return GrepEntry{File: m[1], Line: n, Text: strings.TrimSpace(m[3])}
	}
	return GrepEntry{File: ln}
}

// ParseGrepEntries 解析 grep 输出为结构化命中条目列表，自动跳过空行与分隔线。
func ParseGrepEntries(body string) []GrepEntry {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || isEmptyFileActivityText(trimmed) {
		return nil
	}
	var out []GrepEntry
	forEachLine(body, func(raw string) {
		ln := strings.TrimSpace(raw)
		if ln == "" || ln == "--" {
			return
		}
		out = append(out, parseGrepLine(ln))
	})
	return out
}

func parseFilteredPreview[T any](body string, skipEmpty bool, keep func(trimmed string) bool, parse func(trimmed string) T) previewWindow[T] {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || (skipEmpty && isEmptyFileActivityText(trimmed)) {
		return previewWindow[T]{}
	}
	all, headRaw, tailRaw, total := sampleIndexedLines(body, nil, func(raw string) bool {
		ln := strings.TrimSpace(raw)
		return ln != "" && keep(ln)
	})
	if all != nil {
		out := make([]T, len(all))
		for i, item := range all {
			out[i] = parse(strings.TrimSpace(item.text))
		}
		return previewWindow[T]{head: out, total: total}
	}
	head := make([]T, len(headRaw))
	for i, item := range headRaw {
		head[i] = parse(strings.TrimSpace(item.text))
	}
	tail := make([]T, len(tailRaw))
	for i, item := range tailRaw {
		tail[i] = parse(strings.TrimSpace(item.text))
	}
	return previewWindow[T]{
		head:    head,
		tail:    tail,
		total:   total,
		omitted: total - len(head) - len(tail),
	}
}

// ParseGlobPaths 解析 glob 输出为文件路径列表，自动跳过 "Found N results" 页眉。
func ParseGlobPaths(body string) []string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || isEmptyFileActivityText(trimmed) {
		return nil
	}
	var out []string
	forEachLine(body, func(raw string) {
		ln := strings.TrimSpace(raw)
		if ln == "" || (strings.HasPrefix(ln, "Found ") && strings.HasSuffix(ln, " results")) {
			return
		}
		out = append(out, ln)
	})
	return out
}

// DirEntry 是 list_directory 输出解析出的单个目录或文件项。
type DirEntry struct {
	Name  string
	IsDir bool
	Raw   string
}

func parseDirLine(ln string) DirEntry {
	if m := fileActLsLongRe.FindStringSubmatch(ln); len(m) == 3 {
		name := strings.TrimSpace(m[2])
		if strings.HasPrefix(m[1], "l") {
			if linkName, _, ok := strings.Cut(name, " -> "); ok {
				name = strings.TrimSpace(linkName)
			}
		}
		isDir := strings.HasPrefix(m[1], "d") || strings.HasSuffix(name, "/")
		return DirEntry{Name: strings.TrimSuffix(name, "/"), IsDir: isDir, Raw: ln}
	}
	isDir := strings.HasSuffix(ln, "/")
	return DirEntry{Name: strings.TrimSuffix(ln, "/"), IsDir: isDir, Raw: ln}
}

// JoinPath 拼接目录路径与目录项名称：保留 POSIX 与 Windows 分隔符写法，避免 path.Join 误规整反斜杠或前缀双斜杠。
func JoinPath(dir, name string) string {
	if name == "" {
		return dir
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\\`) || (len(name) >= 3 && name[1] == ':' && (name[2] == '\\' || name[2] == '/')) {
		return name
	}
	if dir == "" {
		return name
	}
	if strings.HasSuffix(dir, "/") || strings.HasSuffix(dir, `\`) {
		return dir + name
	}
	if strings.Contains(dir, `\`) && !strings.Contains(dir, "/") {
		return dir + `\` + name
	}
	return dir + "/" + name
}

// ParseDirEntries 解析目录列表输出，兼容普通名称列表与 ls -l 输出格式。
func ParseDirEntries(body string) []DirEntry {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return nil
	}
	var out []DirEntry
	forEachLine(body, func(raw string) {
		ln := strings.TrimSpace(raw)
		if ln == "" || fileActLsTotalRe.MatchString(ln) || strings.HasPrefix(ln, "Summary:") {
			return
		}
		out = append(out, parseDirLine(ln))
	})
	return out
}

// StatField 是 stat 工具输出解析出的一行键值对（或纯文本行）。
type StatField struct {
	Key   string
	Value string
}

func parseStatLine(ln string) StatField {
	if k, v, ok := strings.Cut(ln, ":"); ok && strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
		return StatField{Key: strings.TrimSpace(k), Value: strings.TrimSpace(v)}
	}
	return StatField{Value: ln}
}

// ParseStatLines 解析 stat 输出为键值行列表。
func ParseStatLines(body string) []StatField {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return nil
	}
	var out []StatField
	forEachLine(body, func(raw string) {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			return
		}
		out = append(out, parseStatLine(ln))
	})
	return out
}

func isEmptyFileActivityText(s string) bool {
	lower := strings.ToLower(s)
	return lower == "no files found" || lower == "no matches found" || strings.HasPrefix(lower, "no matches found") || strings.HasPrefix(lower, "found 0 ")
}

type fileActivitySnap struct {
	val     ToolDetailValue
	pending bool
	wrap    bool
}

func (ch *Chat) fileActivitySnapshot(s items.Step, locale string) fileActivitySnap {
	if ch.hasToolDetailLoader() && s.ID != "" && s.HasDetail && s.ResultInDetail {
		val, pending := ch.asyncStepDetailValue(s.ID, locale, s.Status == items.ToolRunning, s.ResultInDetail, false, s.DetailVer)
		return fileActivitySnap{
			val:     val,
			pending: pending,
		}
	}
	return fileActivitySnap{
		val: ToolDetailValue{Text: s.ResultSaid(locale)},
	}
}

func (ch *Chat) openFileActivityPath(filePath string, startLine, endLine int) {
	if strings.TrimSpace(filePath) == "" {
		return
	}
	if startLine > 0 && ch.OnOpenFileAt != nil {
		ch.OnOpenFileAt(filePath, startLine, endLine)
		return
	}
	if ch.OnOpenFile != nil {
		ch.OnOpenFile(filePath)
		return
	}
	if ch.OnOpenFileAt != nil {
		ch.OnOpenFileAt(filePath, startLine, endLine)
	}
}

func (ch *Chat) canOpenWorkspaceFile() bool {
	return ch.OnOpenFileAt != nil || ch.OnOpenFile != nil
}

// fileActivityCard 画 5 类只读文件工具的 L2 头尾结构化预览卡（无嵌套纵向滚动，不抢聊天列表滚动）。
func (ch *Chat) fileActivityCard(s items.Step, locale string) {
	fa := s.FileActivity
	if fa == nil {
		return
	}
	wrap := viewstate.Bind(ch.wrapLines)
	ui.DynamicOn(func() fileActivitySnap {
		snap := ch.fileActivitySnapshot(s, locale)
		snap.wrap = wrap()
		return snap
	}, func(snap fileActivitySnap) {
		body, clipped := FileActivityBody(s, snap.val, locale)
		truncated := fa.Truncated || clipped
		ch.renderFileActivityCard(s, fa, body, snap.pending, truncated, snap.wrap)
	})
}

func (ch *Chat) renderFileActivityCard(s items.Step, fa *items.FileActivity, body string, pending, truncated, wrap bool) {
	k := widget.Of()
	canOpenRead := fa.Kind == items.FileActivityRead && s.Path != "" && ch.canOpenWorkspaceFile()
	canInspect := ch.OpenFileActivity != nil

	widget.Surface{Shape: widget.ShapeBlock, Fill: k.NestedBlock, Edge: k.Divider}.Paint(ui.Column()).
		Style(style.Width(style.Fill), style.Overflow(style.Clip)).Children(func() {
		// 顶栏：路径或类别 + 快捷操作键
		ui.Row().Style(style.Width(style.Fill), style.Padding(6, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
			if s.Path != "" {
				widget.PathLabel(s.Path, widget.SizeBodyXS, k.Secondary).Style(style.Font(widget.Mono)).Tooltip(s.Path)
			} else {
				ui.Text(locales.ChatFileActKindLabel(string(fa.Kind))).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true))
				if badge := FileActivityBadge(fa, s.Status); badge != "" {
					widget.NumericMeta(badge, k.Tertiary)
				}
				ui.Spacer()
			}
			if s.Path != "" {
				widget.FlatButton(widget.IconCopy, locales.ChatCopyFilePath(), widget.FlatSM).OnClick(func() {
					CopyFilePath(s.Path)
				})
			}
			if canOpenRead {
				widget.FlatButton(widget.IconExternal, locales.ChatFileActOpenInWorkspace(), widget.FlatSM).OnClick(viewstate.Action(func() {
					ch.openFileActivityPath(s.Path, fa.StartLine, fa.EndLine)
				}))
			}
			if canInspect {
				widget.FlatButton(widget.IconExpand, locales.ChatFileActInspectFull(), widget.FlatSM).OnClick(viewstate.Action(func() {
					ch.OpenFileActivity(s)
				}))
			}
		})
		ui.Divider()

		// 正文区：纯流式列布局，头尾折叠，零嵌套纵向滚动
		ui.Column().Style(style.Width(style.Fill), style.Padding(6, 10), style.Gap(2)).Children(func() {
			switch {
			case pending && body == "":
				ui.Row().Style(style.Padding(6, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
					widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
					ui.Text(locales.CommonLoading()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
				})
			case s.Status == items.ToolFailed && body != "":
				ui.Text(body).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Error))
			default:
				ch.fileActivityPreviewBody(s, fa, body, wrap)
			}
		})

		// 底栏：截断提示、read 一键跳工作区与 L3 全量检视入口
		if canInspect || canOpenRead || truncated {
			ui.Divider()
			ui.Row().Style(style.Width(style.Fill), style.Padding(4, 10), style.Gap(8), style.Align(style.Center)).Children(func() {
				if truncated {
					ui.Text(locales.ChatFileActTruncatedHint()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				}
				ui.Spacer()
				if canOpenRead {
					widget.TextButton(locales.ChatFileActOpenInWorkspace()).OnClick(viewstate.Action(func() {
						ch.openFileActivityPath(s.Path, fa.StartLine, fa.EndLine)
					}))
				}
				if canInspect {
					widget.TextButton(locales.ChatFileActInspectFull()).OnClick(viewstate.Action(func() {
						ch.OpenFileActivity(s)
					}))
				}
			})
		}
	})
}

func (ch *Chat) fileActivityPreviewBody(s items.Step, fa *items.FileActivity, body string, wrap bool) {
	k := widget.Of()
	openFull := func() {
		if ch.OpenFileActivity != nil {
			ch.OpenFileActivity(s)
		}
	}
	switch fa.Kind {
	case items.FileActivityRead:
		win := parseReadPreview(body, fa)
		if win.total == 0 {
			fileActivityEmptyLine()
			return
		}
		gutterWidth := max(ReadGutterWidth(win.head, 6), ReadGutterWidth(win.tail, 6))
		renderRead := func(ln ReadLine) {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start)).Children(func() {
				ui.Text(strconv.Itoa(ln.Num)).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Width(gutterWidth), style.TextAlign(style.End), style.SingleLine(true), style.NoShrink(true))
				t := ui.Text(ln.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
				if !wrap {
					t.Style(style.SingleLine(true), style.Ellipsis("…"))
				}
			})
		}
		renderPreviewWindow(win, renderRead, func(omitted int) {
			fileActivityOmittedRow(locales.ChatOmittedLines(omitted), ch.OpenFileActivity != nil, openFull)
		})

	case items.FileActivityGrep:
		win := parseFilteredPreview(body, true, func(ln string) bool { return ln != "--" }, parseGrepLine)
		if win.total == 0 {
			fileActivityEmptyLine()
			return
		}
		renderGrep := func(e GrepEntry) {
			loc := e.File
			if e.Line > 0 {
				loc = e.File + ":" + strconv.Itoa(e.Line)
			}
			row := ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center))
			if ch.canOpenWorkspaceFile() && e.File != "" {
				btn := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(loc).Style(style.Width(style.Fill), style.Padding(2, 4), style.Gap(8), style.Align(style.Center)))
				btn.OnClick(viewstate.Action(func() { ch.openFileActivityPath(e.File, e.Line, e.Line) }))
				row = btn
			}
			row.Children(func() {
				ui.Icon(FileIcon(e.File)).Style(style.Width(13), style.Height(13), style.TextColor(k.Tertiary), style.NoShrink(true))
				ui.Text(loc).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.PrimaryText), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
				if e.Text != "" {
					ui.Text(e.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				}
			})
		}
		renderPreviewWindow(win, renderGrep, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})

	case items.FileActivityGlob:
		win := parseFilteredPreview(body, true, func(ln string) bool {
			return !(strings.HasPrefix(ln, "Found ") && strings.HasSuffix(ln, " results"))
		}, func(ln string) string { return ln })
		if win.total == 0 {
			fileActivityEmptyLine()
			return
		}
		renderGlob := func(p string) {
			row := ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center))
			if ch.canOpenWorkspaceFile() {
				btn := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(p).Style(style.Width(style.Fill), style.Padding(2, 4), style.Gap(6), style.Align(style.Center)))
				btn.OnClick(viewstate.Action(func() { ch.openFileActivityPath(p, 0, 0) }))
				row = btn
			}
			row.Children(func() {
				ui.Icon(FileIcon(p)).Style(style.Width(13), style.Height(13), style.TextColor(k.Tertiary), style.NoShrink(true))
				widget.PathLabel(p, widget.SizeBodyXS, k.Text).Style(style.Font(widget.Mono)).Tooltip(p)
			})
		}
		renderPreviewWindow(win, renderGlob, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})

	case items.FileActivityListDir:
		win := parseFilteredPreview(body, false, func(ln string) bool {
			return !fileActLsTotalRe.MatchString(ln) && !strings.HasPrefix(ln, "Summary:")
		}, parseDirLine)
		if win.total == 0 {
			fileActivityEmptyLine()
			return
		}
		renderDir := func(e DirEntry) {
			ic := FileIcon(e.Name)
			if e.IsDir {
				ic = iconFolder
			}
			fullPath := ""
			if !e.IsDir && s.Path != "" && e.Name != "" {
				fullPath = JoinPath(s.Path, e.Name)
			}
			row := ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center))
			if fullPath != "" && ch.canOpenWorkspaceFile() {
				btn := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(e.Name).Style(style.Width(style.Fill), style.Padding(2, 4), style.Gap(6), style.Align(style.Center)))
				btn.OnClick(viewstate.Action(func() { ch.openFileActivityPath(fullPath, 0, 0) }))
				row = btn
			}
			row.Children(func() {
				ui.Icon(ic).Style(style.Width(13), style.Height(13), style.TextColor(k.Tertiary), style.NoShrink(true))
				label := e.Name
				if e.IsDir {
					label += "/"
				}
				ui.Text(label).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			})
		}
		renderPreviewWindow(win, renderDir, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})

	default: // FileActivityStat 或未来扩展类型
		win := parseFilteredPreview(body, false, func(string) bool { return true }, parseStatLine)
		if win.total == 0 {
			fileActivityEmptyLine()
			return
		}
		renderStat := func(f StatField) {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start)).Children(func() {
				if f.Key != "" {
					ui.Text(f.Key).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
				}
				ui.Text(f.Value).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
			})
		}
		renderPreviewWindow(win, renderStat, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})
	}
}

func renderPreviewWindow[T any](win previewWindow[T], draw func(T), drawOmitted func(int)) {
	for _, item := range win.head {
		draw(item)
	}
	if win.omitted > 0 {
		drawOmitted(win.omitted)
	}
	for _, item := range win.tail {
		draw(item)
	}
}

func fileActivityOmittedRow(label string, clickable bool, onClick func()) {
	k := widget.Of()
	ui.Row().Style(style.Width(style.Fill), style.Padding(3, 0), style.Justify(style.Center)).Children(func() {
		if clickable && onClick != nil {
			b := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(label).Style(style.Padding(1, 8)))
			b.OnClick(viewstate.Action(onClick)).Children(func() {
				ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.PrimaryText), style.SingleLine(true))
			})
			return
		}
		ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.SingleLine(true))
	})
}

func fileActivityEmptyLine() {
	ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.Of().Tertiary), style.Padding(4, 0))
}

// ReadGutterWidth 计算 read 文件活动行号列宽度，供 L2 预览卡与 L3 全量弹窗复用。
func ReadGutterWidth(lines []ReadLine, pad float32) float32 {
	maxNum := 0
	for _, ln := range lines {
		if ln.Num > maxNum {
			maxNum = ln.Num
		}
	}
	digits := len(strconv.Itoa(max(maxNum, 1)))
	return float32(max(digits, 2)*8) + pad
}
