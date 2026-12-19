package chatview

import (
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// GrepLoc 格式化 grep 命中的位置文案（path 或 path:line）。
func GrepLoc(e items.FileActivityGrepEntry) string {
	if e.Line > 0 {
		return e.Path + ":" + strconv.Itoa(e.Line)
	}
	return e.Path
}

type fileActivitySnap struct {
	view      *items.FileActivityView
	errText   string
	pending   bool
	truncated bool
	wrap      bool
}

func (ch *Chat) fileActivitySnapshot(s items.Step, locale string) fileActivitySnap {
	fa := s.FileActivity
	truncated := fa != nil && fa.Truncated
	if ch.hasToolDetailLoader() && s.ID != "" && s.HasDetail && s.ResultInDetail {
		val, pending := ch.asyncStepDetailValue(s.ID, locale, s.Status == items.ToolRunning, s.ResultInDetail, false, s.DetailVer)
		var errText string
		if s.Status == items.ToolFailed {
			errText = val.Result
			if errText == "" {
				errText = s.ResultSaid(locale)
			}
		}
		return fileActivitySnap{
			view:      val.FileActivityView,
			errText:   errText,
			pending:   pending,
			truncated: truncated || val.Truncated,
		}
	}
	var errText string
	if s.Status == items.ToolFailed {
		errText = s.ResultSaid(locale)
	}
	return fileActivitySnap{
		view:      s.FileActivityPreview,
		errText:   errText,
		truncated: truncated,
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

// fileActivityCard 画 5 类只读文件工具的 L2 头尾结构化预览卡（直接消费核心下发的 FileActivityView，无嵌套纵向滚动）。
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
		ch.renderFileActivityCard(s, fa, snap)
	})
}

func (ch *Chat) renderFileActivityCard(s items.Step, fa *items.FileActivity, snap fileActivitySnap) {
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
			case snap.pending && snap.view == nil && snap.errText == "":
				ui.Row().Style(style.Padding(6, 0), style.Gap(8), style.Align(style.Center)).Children(func() {
					widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
					ui.Text(locales.CommonLoading()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
				})
			case s.Status == items.ToolFailed && snap.errText != "":
				ui.Text(snap.errText).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Error))
			default:
				ch.fileActivityPreviewBody(s, fa, snap.view, snap.wrap)
			}
		})

		// 底栏：截断提示、read 一键跳工作区与 L3 全量检视入口
		if canInspect || canOpenRead || snap.truncated {
			ui.Divider()
			ui.Row().Style(style.Width(style.Fill), style.Padding(4, 10), style.Gap(8), style.Align(style.Center)).Children(func() {
				if snap.truncated {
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

func (ch *Chat) fileActivityPreviewBody(s items.Step, fa *items.FileActivity, view *items.FileActivityView, wrap bool) {
	if view == nil || view.Empty {
		fileActivityEmptyLine()
		return
	}
	k := widget.Of()
	openFull := func() {
		if ch.OpenFileActivity != nil {
			ch.OpenFileActivity(s)
		}
	}
	kind := view.Kind
	if kind == "" {
		kind = fa.Kind
	}
	switch kind {
	case items.FileActivityRead:
		if len(view.ReadLines) == 0 {
			fileActivityEmptyLine()
			return
		}
		gutterWidth := ReadGutterWidth(view.ReadLines, 6)
		renderRead := func(ln items.FileActivityReadLine) {
			numText := ""
			if ln.Num > 0 {
				numText = strconv.Itoa(ln.Num)
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start)).Children(func() {
				ui.Text(numText).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Width(gutterWidth), style.TextAlign(style.End), style.SingleLine(true), style.NoShrink(true))
				t := ui.Text(ln.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
				if !wrap {
					t.Style(style.SingleLine(true), style.Ellipsis("…"))
				}
			})
		}
		renderViewWindow(view.ReadLines, view.HeadCount, view.Omitted, renderRead, func(omitted int) {
			fileActivityOmittedRow(locales.ChatOmittedLines(omitted), ch.OpenFileActivity != nil, openFull)
		})

	case items.FileActivityGrep:
		if len(view.GrepEntries) == 0 {
			fileActivityEmptyLine()
			return
		}
		renderGrep := func(e items.FileActivityGrepEntry) {
			loc := GrepLoc(e)
			row := ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center))
			if ch.canOpenWorkspaceFile() && e.Path != "" {
				btn := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(loc).Style(style.Width(style.Fill), style.Padding(2, 4), style.Gap(8), style.Align(style.Center)))
				btn.OnClick(viewstate.Action(func() { ch.openFileActivityPath(e.Path, e.Line, e.Line) }))
				row = btn
			}
			row.Children(func() {
				ui.Icon(FileIcon(e.Path)).Style(style.Width(13), style.Height(13), style.TextColor(k.Tertiary), style.NoShrink(true))
				ui.Text(loc).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.PrimaryText), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
				if e.Text != "" {
					ui.Text(e.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				}
			})
		}
		renderViewWindow(view.GrepEntries, view.HeadCount, view.Omitted, renderGrep, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})

	case items.FileActivityGlob:
		if len(view.GlobPaths) == 0 {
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
		renderViewWindow(view.GlobPaths, view.HeadCount, view.Omitted, renderGlob, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})

	case items.FileActivityListDir:
		if len(view.DirEntries) == 0 {
			fileActivityEmptyLine()
			return
		}
		renderDir := func(e items.FileActivityDirEntry) {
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
		renderViewWindow(view.DirEntries, view.HeadCount, view.Omitted, renderDir, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})

	default: // FileActivityStat 或未来扩展类型
		if len(view.StatFields) == 0 {
			fileActivityEmptyLine()
			return
		}
		renderStat := func(f items.FileActivityStatField) {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Start)).Children(func() {
				if f.Key != "" {
					ui.Text(f.Key).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
				}
				ui.Text(f.Value).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
			})
		}
		renderViewWindow(view.StatFields, view.HeadCount, view.Omitted, renderStat, func(omitted int) {
			fileActivityOmittedRow(locales.ChatFileActOmittedEntries(omitted), ch.OpenFileActivity != nil, openFull)
		})
	}
}

func splitFileActivitySlice[T any](list []T, headCount, omitted int) (head, tail []T, showOmitted int) {
	if omitted <= 0 || headCount < 0 || headCount > len(list) {
		return list, nil, 0
	}
	return list[:headCount], list[headCount:], omitted
}

func renderViewWindow[T any](list []T, headCount, omitted int, draw func(T), drawOmitted func(int)) {
	head, tail, omit := splitFileActivitySlice(list, headCount, omitted)
	for _, item := range head {
		draw(item)
	}
	if omit > 0 {
		drawOmitted(omit)
	}
	for _, item := range tail {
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
func ReadGutterWidth(lines []items.FileActivityReadLine, pad float32) float32 {
	maxNum := 0
	for _, ln := range lines {
		if ln.Num > maxNum {
			maxNum = ln.Num
		}
	}
	digits := len(strconv.Itoa(max(maxNum, 1)))
	return float32(max(digits, 2)*8) + pad
}
