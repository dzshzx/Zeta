package chatpage

import (
	"cmp"
	"strconv"
	"time"

	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const fileActivityDialogWidth float32 = 780

type fileActivityDialogState struct {
	open       bool
	step       items.Step
	subagentID string
	loading    bool
	err        error
	detail     chatview.ToolDetailValue
	copiedAt   time.Time
	loaded     bool
	rev        uint64
}

func (a *Page) openFileActivityDialog(p *chatPane, step items.Step, subagentID string) {
	if p == nil {
		return
	}
	p.prepareModal()
	dlg := p.dialog.openFileActivity(&fileActivityDialogState{
		open:       true,
		step:       step,
		subagentID: subagentID,
	})
	a.loadFileActivityFull(p, dlg)
}

func (a *Page) loadFileActivityFull(p *chatPane, dlg *fileActivityDialogState) {
	if p == nil || dlg == nil {
		return
	}
	step := dlg.step
	locale := i18n.Locale()
	running := step.Status == items.ToolRunning

	var scope string
	if p.src != nil && !running {
		scope = toolDetailScopeFor(p.src.Backend, dlg.subagentID, paneSessionFn(p))()
	}
	key := chatview.ToolDetailKey{
		Scope:          scope,
		StepID:         step.ID,
		Locale:         locale,
		ResultInDetail: step.ResultInDetail,
		WantDiff:       false,
		DetailVer:      step.DetailVer,
		Full:           true,
	}
	if scope != "" && a.toolDetailStore != nil {
		if cached, ok := a.toolDetailStore.Get(key); ok {
			dlg.detail = cached
			dlg.loading = false
			dlg.err = nil
			dlg.loaded = true
			dlg.rev++
			return
		}
	}

	var load func(stepID, loc string, full bool) (chatview.ToolDetailValue, error)
	isFull := true
	if dlg.subagentID == "" && p.list != nil && p.list.LoadToolDetailFull != nil {
		load = p.list.LoadToolDetailFull
	} else if p.src != nil && p.src.Conv != nil {
		load = a.toolDetailFullLoader(p.src.Backend, p.src.Conv, dlg.subagentID)
	} else if dlg.subagentID == "" && p.list != nil && p.list.LoadToolDetail != nil {
		isFull = false
		base := p.list.LoadToolDetail
		load = func(stepID, loc string, _ bool) (chatview.ToolDetailValue, error) {
			text, diff, err := base(stepID, loc)
			return chatview.ToolDetailValue{Text: text, Diff: diff}, err
		}
	}

	if load == nil || step.ID == "" || !step.HasDetail || (running && !step.ResultInDetail) {
		// 离线/无 loader 时不冻结 step.ResultSaid(locale)，渲染与复制按当前界面语言动态读取。
		dlg.detail = chatview.ToolDetailValue{}
		dlg.loading = false
		dlg.err = nil
		dlg.loaded = true
		dlg.rev++
		return
	}

	dlg.loading = true
	dlg.err = nil
	dlg.rev++
	store := a.toolDetailStore
	a.async(func() func() {
		res, err := load(step.ID, locale, isFull)
		if err == nil && scope != "" && !running && store != nil && isFull && !res.Degraded {
			store.PutDetail(key, res)
		}
		return func() {
			if p.dialog.fileActivityState() != dlg {
				return
			}
			dlg.loading = false
			dlg.err = err
			if err == nil {
				dlg.detail = res
				dlg.loaded = true
			}
			dlg.rev++
		}
	})
}

func (a *Page) fileActivityDialog(p *chatPane) {
	dlg := p.dialog.fileActivityState()
	if dlg == nil {
		return
	}
	closeDlg := func() {
		p.dialog.close()
	}

	widget.WideDialog(&dlg.open, fileActivityDialogWidth, func() {
		type dlgKey struct {
			rev  uint64
			wrap bool
		}
		chatBranch(func() dlgKey { return dlgKey{dlg.rev, a.wrapLines()} }, func() {
			a.fileActivityDialogContent(p, dlg, closeDlg)
		})
	}, closeDlg)
}

func (a *Page) fileActivityDialogContent(p *chatPane, dlg *fileActivityDialogState, closeDlg func()) {
	k := widget.Of()
	step := dlg.step
	fa := step.FileActivity
	locale := ui.Current().Locale()
	title := cmp.Or(step.TitleSaid(locale), step.Name)
	badge := chatview.FileActivityBadge(fa, step.Status)
	subtitle := step.Path
	if subtitle == "" && fa != nil {
		subtitle = locales.ChatFileActKindLabel(string(fa.Kind))
	}
	copyText := dlg.detail.Result
	if copyText == "" {
		copyText = step.ResultSaid(locale)
	}
	canOpenRead := fa != nil && fa.Kind == items.FileActivityRead && step.Path != ""
	wrap := a.wrapLines()
	widget.DialogTitleWith(title, subtitle, func() {
		chatview.FileActivityCountBadge(badge)
		if step.Path != "" {
			widget.FlatButton(widget.IconCopy, locales.ChatCopyFilePath(), widget.FlatSM).OnClick(func() {
				chatview.CopyFilePath(step.Path)
			})
		}
		wrapLabel := locales.ChatWrapLines()
		if wrap {
			wrapLabel = locales.ChatUnwrapLines()
		}
		widget.FlatToggleButton(widget.IconWrapText, wrapLabel, widget.FlatSM, wrap).OnClick(viewstate.Action(func() {
			a.setWrapLines(!wrap)
		}))
		widget.FlatButton(widget.IconClose, locales.CommonClose(), widget.FlatPanel).OnClick(viewstate.Action(closeDlg))
	})

	if !dlg.loading && dlg.err == nil && dlg.detail.Truncated {
		notice := locales.ChatFileActFullTruncatedSimple()
		if dlg.detail.TotalLines > 0 && dlg.detail.TotalBytes > 0 {
			notice = locales.ChatFileActFullTruncated(dlg.detail.TotalLines, attach.FormatBytes(int64(dlg.detail.TotalBytes)))
		}
		ui.Box().Style(style.Width(style.Fill), style.Padding(0, widget.DialogPadding, 8, widget.DialogPadding), style.NoShrink(true)).Children(func() {
			widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock, Edge: k.Divider}.Paint(ui.Row()).
				Style(style.Width(style.Fill), style.Padding(6, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(widget.IconInfo).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary), style.NoShrink(true))
				ui.Text(notice).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Grow(1), style.MinWidth(0))
			})
		})
	}

	ui.Divider().Style(style.NoShrink(true))

	widget.ScrollBody().Key("file-activity-body").Style(widget.ScrollHeightLimit(520, 0.65)).Children(func() {
		switch {
		case dlg.loading:
			widget.LoadingCenter(locales.CommonLoading())
		case dlg.err != nil:
			widget.ScrollMessage(locales.ClaudecfgReadFailed(), clientlocales.ErrorText(dlg.err), locales.CommonRetry(), func() {
				a.loadFileActivityFull(p, dlg)
			})
		default:
			ui.Column().Style(style.Width(style.Fill), style.Padding(10, widget.DialogPadding), style.Gap(2)).Children(func() {
				a.renderFileActivityDialogBody(p, dlg, locale, wrap)
			})
		}
	})

	ui.Divider().Style(style.NoShrink(true))

	widget.ButtonBarWith(func() {
		if !dlg.loading && dlg.err == nil && copyText != "" {
			widget.CopyButton(&dlg.copiedAt, locales.CommonCopy(), copyText)
		}
	}, func() {
		closeStyle := widget.Recommend
		if canOpenRead {
			closeStyle = widget.Plain
		}
		widget.DialogButton(locales.CommonClose(), closeStyle).OnClick(viewstate.Action(closeDlg))
		if canOpenRead {
			widget.DialogButton(locales.ChatFileActOpenInWorkspace(), widget.Recommend).OnClick(viewstate.Action(func() {
				startLine, endLine := fa.StartLine, fa.EndLine
				filePath := step.Path
				closeDlg()
				a.openFileAt(p, filePath, startLine, endLine)
			}))
		}
	})
}

func (a *Page) renderFileActivityDialogBody(p *chatPane, dlg *fileActivityDialogState, locale string, wrap bool) {
	k := widget.Of()
	step := dlg.step
	fa := step.FileActivity
	if step.Status == items.ToolFailed {
		errText := dlg.detail.Result
		if errText == "" {
			errText = step.ResultSaid(locale)
		}
		if errText != "" {
			ui.Box().Style(style.Width(style.Fill)).Selectable().Children(func() {
				ui.Text(errText).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.4), style.TextColor(k.Error), style.Width(style.Fill))
			})
			return
		}
	}

	view := dlg.detail.FileActivityView
	if view == nil {
		view = step.FileActivityPreview
	}
	if view == nil || view.Empty {
		ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary), style.Padding(12, 0))
		return
	}

	kind := view.Kind
	if kind == "" && fa != nil {
		kind = fa.Kind
	}
	if kind == "" {
		kind = items.FileActivityStat
	}

	switch kind {
	case items.FileActivityRead:
		lines := view.ReadLines
		if len(lines) == 0 {
			ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary))
			return
		}
		gutterWidth := chatview.ReadGutterWidth(lines, 8)
		drawLines := func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Selectable().Children(func() {
				for i, ln := range lines {
					if view.Omitted > 0 && i == view.HeadCount {
						ui.Text(locales.ChatOmittedLines(view.Omitted)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Padding(3, 0))
					}
					numText := ""
					if ln.Num > 0 {
						numText = strconv.Itoa(ln.Num)
					}
					ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
						ui.Text(numText).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Width(gutterWidth), style.TextAlign(style.End), style.SingleLine(true), style.NoShrink(true))
						t := ui.Text(ln.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.4), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
						if !wrap {
							t.Style(style.NoWrap(true))
						}
					})
				}
			})
		}
		if wrap {
			drawLines()
			return
		}
		widget.ScrollRow().Key("file-activity-read-nowrap").Style(style.Width(style.Fill)).Children(drawLines)

	case items.FileActivityGrep:
		entries := view.GrepEntries
		if len(entries) == 0 {
			ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary))
			return
		}
		for i, e := range entries {
			if view.Omitted > 0 && i == view.HeadCount {
				ui.Text(locales.ChatFileActOmittedEntries(view.Omitted)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Padding(3, 0))
			}
			entry := e
			loc := chatview.GrepLoc(entry)
			b := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(loc).Style(style.Width(style.Fill), style.Padding(3, 6), style.Gap(8), style.Align(style.Center)))
			b.OnClick(viewstate.Action(func() {
				p.dialog.close()
				a.openFileAt(p, entry.Path, entry.Line, entry.Line)
			})).Children(func() {
				ui.Icon(chatview.FileIcon(entry.Path)).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary), style.NoShrink(true))
				ui.Text(loc).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.PrimaryText), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0)).TruncateMiddle()
				if entry.Text != "" {
					t := ui.Text(entry.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Grow(1), style.MinWidth(0))
					if !wrap {
						t.Style(style.SingleLine(true), style.Ellipsis("…"))
					}
				}
			})
		}

	case items.FileActivityGlob:
		paths := view.GlobPaths
		if len(paths) == 0 {
			ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary))
			return
		}
		for i, filePath := range paths {
			if view.Omitted > 0 && i == view.HeadCount {
				ui.Text(locales.ChatFileActOmittedEntries(view.Omitted)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Padding(3, 0))
			}
			target := filePath
			b := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(target).Style(style.Width(style.Fill), style.Padding(3, 6), style.Gap(8), style.Align(style.Center)))
			b.OnClick(viewstate.Action(func() {
				p.dialog.close()
				a.openFileLink(p, target)
			})).Children(func() {
				ui.Icon(chatview.FileIcon(target)).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary), style.NoShrink(true))
				widget.PathLabel(target, widget.SizeBodyXS, k.Text).Style(style.Font(widget.Mono)).Tooltip(target)
			})
		}

	case items.FileActivityListDir:
		entries := view.DirEntries
		if len(entries) == 0 {
			ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary))
			return
		}
		for i, e := range entries {
			if view.Omitted > 0 && i == view.HeadCount {
				ui.Text(locales.ChatFileActOmittedEntries(view.Omitted)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Padding(3, 0))
			}
			entry := e
			ic := chatview.FileIcon(entry.Name)
			label := entry.Name
			if entry.IsDir {
				ic = widget.IconFolder
				label += "/"
			}
			fullPath := ""
			if !entry.IsDir && step.Path != "" && entry.Name != "" {
				fullPath = chatview.JoinPath(step.Path, entry.Name)
			}
			row := ui.Row().Style(style.Width(style.Fill), style.Padding(3, 6), style.Gap(8), style.Align(style.Center))
			if fullPath != "" {
				target := fullPath
				b := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.Padding(3, 6), style.Gap(8), style.Align(style.Center)))
				b.OnClick(viewstate.Action(func() {
					p.dialog.close()
					a.openFileLink(p, target)
				}))
				row = b
			}
			row.Children(func() {
				ui.Icon(ic).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary), style.NoShrink(true))
				ui.Text(label).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			})
		}

	default: // FileActivityStat
		fields := view.StatFields
		if len(fields) == 0 {
			ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary))
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Selectable().Children(func() {
			for i, f := range fields {
				if view.Omitted > 0 && i == view.HeadCount {
					ui.Text(locales.ChatFileActOmittedEntries(view.Omitted)).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Padding(3, 0))
				}
				ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
					if f.Key != "" {
						ui.Text(f.Key).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
					}
					ui.Text(f.Value).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
				})
			}
		})
	}
}
