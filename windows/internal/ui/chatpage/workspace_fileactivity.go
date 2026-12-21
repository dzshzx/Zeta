package chatpage

import (
	"cmp"
	"strconv"
	"strings"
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

type fileActivityView struct {
	step       items.Step
	subagentID string
	loading    bool
	err        error
	detail     chatview.ToolDetailValue
	copiedAt   time.Time
	rev        uint64
}

func (a *Page) openFileActivity(p *chatPane, step items.Step, subagentID string) {
	if p == nil {
		return
	}
	v := &fileActivityView{
		step:       step,
		subagentID: subagentID,
	}
	if a.usesPageStack(p) {
		p.pages.stack = append(p.pages.stack, subpage{fileActivity: v})
		a.loadFileActivityFull(p, v)
		return
	}
	tabID := wsFileActivity + ":" + cmp.Or(step.ID, step.Path, step.Name)
	if existing := p.ws.byID(tabID); existing != nil {
		existing.stack = []subpage{{fileActivity: v}}
		a.workspaceSelect(p, existing.id)
		a.loadFileActivityFull(p, v)
		return
	}
	kind := ""
	if step.FileActivity != nil {
		kind = string(step.FileActivity.Kind)
	}
	var title string
	if step.FileActivity != nil && step.FileActivity.Kind == items.FileActivityRead {
		title = cmp.Or(items.BaseName(step.Path), step.TitleSaid(i18n.Locale()), locales.ChatFileActKindLabel(kind))
	} else {
		title = cmp.Or(step.TitleSaid(i18n.Locale()), locales.ChatFileActKindLabel(kind), items.BaseName(step.Path))
	}
	t := &workspaceTab{
		kind:    wsFileActivity,
		id:      tabID,
		title:   title,
		path:    step.Path,
		preview: true,
		stack:   []subpage{{fileActivity: v}},
	}
	a.workspaceShow(p, t)
	a.loadFileActivityFull(p, v)
}

func (a *Page) loadFileActivityFull(p *chatPane, v *fileActivityView) {
	if p == nil || v == nil {
		return
	}
	step := v.step
	locale := i18n.Locale()
	running := step.Running()

	var scope string
	if p.src != nil && !running {
		scope = toolDetailScopeFor(p.src.Backend, v.subagentID, paneSessionFn(p))()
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
			v.detail = cached
			v.loading = false
			v.err = nil
			v.rev++
			return
		}
	}

	var load func(stepID, loc string, full bool) (chatview.ToolDetailValue, error)
	isFull := true
	if v.subagentID == "" && p.list != nil && p.list.LoadToolDetailFull != nil {
		load = p.list.LoadToolDetailFull
	} else if p.src != nil && p.src.Conv != nil {
		load = a.toolDetailFullLoader(p.src.Backend, p.src.Conv, v.subagentID)
	} else if v.subagentID == "" && p.list != nil && p.list.LoadToolDetail != nil {
		isFull = false
		base := p.list.LoadToolDetail
		load = func(stepID, loc string, _ bool) (chatview.ToolDetailValue, error) {
			text, diff, err := base(stepID, loc)
			return chatview.ToolDetailValue{Text: text, Diff: diff, Degraded: true}, err
		}
	}

	if load == nil || step.ID == "" || !step.HasDetail || (running && !step.ResultInDetail) {
		v.detail = chatview.ToolDetailValue{}
		v.loading = false
		v.err = nil
		v.rev++
		return
	}

	v.loading = true
	v.err = nil
	v.rev++
	store := a.toolDetailStore
	a.async(func() func() {
		res, err := load(step.ID, locale, isFull)
		if err == nil && scope != "" && !running && store != nil && isFull && !res.Degraded {
			store.PutDetail(key, res)
		}
		return func() {
			if !paneHasSubpage(p, subpage{fileActivity: v}) {
				return
			}
			v.loading = false
			v.err = err
			if err == nil {
				v.detail = res
			}
			v.rev++
		}
	})
}

func (a *Page) fileActivityPage(p *chatPane, v *fileActivityView, inWorkspace bool) {
	if v == nil {
		widget.PageMessage(locales.WsMissing(), "", "", nil)
		return
	}
	t := p.subpageTab(subpage{fileActivity: v})
	type viewKey struct {
		rev    uint64
		wrap   bool
		locale string
	}
	chatBranch(func() viewKey {
		return viewKey{
			rev:    v.rev,
			wrap:   a.wrapLines(),
			locale: ui.Current().Locale(),
		}
	}, func() {
		a.fileActivityPageContent(p, t, v, inWorkspace)
	})
}

func (a *Page) fileActivityPageContent(p *chatPane, t *workspaceTab, v *fileActivityView, inWorkspace bool) {
	k := widget.Of()
	step := v.step
	fa := step.FileActivity
	locale := ui.Current().Locale()
	badge := chatview.FileActivityBadge(fa, step.Status)
	copyText := chatview.FileActivityPlainText(step, v.detail, locale)
	canOpenRead := fa != nil && fa.Kind == items.FileActivityRead && step.Path != "" && p.src != nil && !a.hub.Off(p.src.Backend)
	wrap := a.wrapLines()

	openHit := func(filePath string, startLine, endLine int) {
		if t != nil && t.preview {
			// 点击搜索/目录命中前先把当前结果标签钉住，打开的文件落到旁边的预览标签里，避免覆盖结果列表。
			a.workspaceKeep(p, t.id)
		}
		if a.usesPageStack(p) {
			a.openFileAt(p, filePath, startLine, endLine)
			return
		}
		a.workspaceFileRange(p, filePath, startLine, endLine, true)
	}

	ui.Column().Key("file-activity-page").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		// 顶栏工具条：对齐 fileToolbar，无遮罩模态框、无笨重底栏；工作区标签栏已显示标题，仅子页模式在工具条展示标题。
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(6, 10), style.Gap(6), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider), style.NoShrink(true)).Children(func() {
			if !inWorkspace {
				ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
				widget.FlatButton(widget.IconBack, locales.WidgetBack(), widget.FlatToolbar).OnClick(viewstate.Action(func() { a.back(p) }))
				title := cmp.Or(items.BaseName(step.Path), step.TitleSaid(locale), step.Name)
				if fa != nil && fa.Kind != items.FileActivityRead {
					title = cmp.Or(step.TitleSaid(locale), locales.ChatFileActKindLabel(string(fa.Kind)), title)
				}
				ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			}
			chatview.FileActivityCountBadge(badge)
			ui.Spacer()
			wrapLabel := locales.ChatWrapLines()
			if wrap {
				wrapLabel = locales.ChatUnwrapLines()
			}
			widget.FlatToggleButton(widget.IconWrapText, wrapLabel, widget.FlatToolbar, wrap).OnClick(viewstate.Action(func() {
				a.setWrapLines(!wrap)
			}))
			if step.Path != "" {
				widget.FlatButton(widget.IconLink, locales.ChatCopyFilePath(), widget.FlatToolbar).OnClick(func() {
					chatview.CopyFilePath(step.Path)
				})
			}
			if !v.loading && v.err == nil && copyText != "" {
				widget.FlatCopyButton(&v.copiedAt, locales.ChatCopyDiffContent(), func() string { return copyText }, widget.FlatToolbar)
			}
			if canOpenRead {
				widget.FlatButton(widget.IconExternal, locales.ChatFileActOpenInWorkspace(), widget.FlatToolbar).OnClick(viewstate.Action(func() {
					a.openFileAt(p, step.Path, fa.StartLine, fa.EndLine)
				}))
			}
		})

		// 极细路径条（仅在有完整路径时展示）
		if step.Path != "" {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(4, 12), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider), style.NoShrink(true)).Children(func() {
				widget.PathLabel(step.Path, widget.SizeBodyXS, k.Tertiary).Style(style.Font(widget.Mono)).Tooltip(step.Path)
			})
		}

		// 截断提示（仅在确实超过上限截断时展示）
		if !v.loading && v.err == nil && v.detail.Truncated {
			notice := locales.ChatFileActFullTruncatedSimple()
			if v.detail.TotalLines > 0 && v.detail.TotalBytes > 0 {
				notice = locales.ChatFileActFullTruncated(v.detail.TotalLines, attach.FormatBytes(int64(v.detail.TotalBytes)))
			}
			ui.Box().Style(style.Width(style.Fill), style.Padding(8, 12, 0, 12), style.NoShrink(true)).Children(func() {
				widget.Notice(notice, widget.Info)
			})
		}

		// 正文区：占满剩余高度
		a.fileContent(p, t, func() {
			widget.ScrollBody().Key("file-activity-body").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				switch {
				case v.loading:
					widget.LoadingCenter(locales.CommonLoading())
				case v.err != nil:
					widget.ScrollMessage(locales.HarnesscfgReadFailed(), clientlocales.ErrorText(v.err), locales.CommonRetry(), viewstate.Action(func() {
						a.loadFileActivityFull(p, v)
					}))
				default:
					ui.Column().Style(style.Width(style.Fill), style.Padding(8, 12, 16, 12), style.Gap(2)).Children(func() {
						a.renderFileActivityPageBody(p, v, copyText, wrap, openHit)
					})
				}
			})
		})
	})
}

func (a *Page) renderFileActivityPageBody(p *chatPane, v *fileActivityView, copyText string, wrap bool, openHit func(string, int, int)) {
	k := widget.Of()
	step := v.step
	fa := step.FileActivity
	if step.Status == items.ToolFailed && copyText != "" {
		ui.Box().Style(style.Width(style.Fill)).Selectable().Children(func() {
			ui.Text(copyText).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.4), style.TextColor(k.Error), style.Width(style.Fill))
		})
		return
	}

	if len(step.Locations) > 0 {
		locs := make([]locationEntry, len(step.Locations))
		for i, loc := range step.Locations {
			locs[i] = locationEntry{path: loc.Path, line: loc.Line}
		}
		a.locationList(p, "file-activity-locations", "step-loc/", locs, [4]float32{0, 0, 8, 0}, 8, nil)
	}
	if len(step.Terminals) > 0 {
		ui.Column().Key("file-activity-terminals").Style(style.Width(style.Fill), style.Gap(6), style.Padding(0, 0, 8, 0)).Children(func() {
			for i, term := range step.Terminals {
				title, meta, failed, output := chatview.TerminalBlockText(term)
				head := cmp.Or(title, term.TerminalID)
				widget.Surface{Shape: widget.ShapeBlock, Fill: k.DialogBlock, Edge: k.Divider}.Paint(ui.Column().Key("step-term/"+strconv.Itoa(i))).
					Style(style.Width(style.Fill), style.Padding(8, 10), style.Gap(4)).Selectable().Children(func() {
					if head != "" || len(meta) > 0 {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							if head != "" {
								ui.Text(head).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
							}
							if len(meta) > 0 {
								metaColor := k.Tertiary
								if failed {
									metaColor = k.Error
								}
								ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(metaColor), style.SingleLine(true), style.NoShrink(true))
							}
						})
					}
					if output != "" {
						out := ui.Text(output).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Secondary), style.Width(style.Fill))
						if !wrap {
							out.Style(style.NoWrap(true))
						}
					}
				})
			}
		})
	}

	view := v.detail.FileActivityView
	if view == nil {
		view = step.FileActivityPreview
	}
	if view == nil {
		lines := chatview.FileActivityPlainLines(copyText)
		if len(lines) == 0 {
			ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary), style.Padding(12, 0))
			return
		}
		drawLines := func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Selectable().Children(func() {
				for _, ln := range lines {
					t := ui.Text(ln).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.4), style.TextColor(k.Text), style.Width(style.Fill))
					if !wrap {
						t.Style(style.NoWrap(true))
					}
				}
			})
		}
		if wrap {
			drawLines()
			return
		}
		widget.ScrollRow().Key("file-activity-plain-nowrap").Style(style.Width(style.Fill)).Children(drawLines)
		return
	}
	if view.Empty {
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

	emptyNotice := func() {
		ui.Text(locales.ChatFileActEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Tertiary))
	}
	drawOmitted := func(omitted int) {
		label := locales.ChatFileActOmittedEntries(omitted)
		if kind == items.FileActivityRead {
			label = locales.ChatOmittedLines(omitted)
		}
		ui.Text(label).Style(style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Padding(3, 0))
	}

	switch kind {
	case items.FileActivityRead:
		lines := view.ReadLines
		if len(lines) == 0 {
			emptyNotice()
			return
		}
		gutterWidth := chatview.ReadGutterWidth(lines, 10)
		drawLines := func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(1)).Selectable().Children(func() {
				chatview.RenderViewWindow(lines, view.HeadCount, view.Omitted, func(ln items.FileActivityReadLine) {
					numText := ""
					if ln.Num > 0 {
						numText = strconv.Itoa(ln.Num)
					}
					ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
						ui.Text(numText).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Tertiary), style.Width(gutterWidth), style.TextAlign(style.End), style.SingleLine(true), style.NoShrink(true), style.Padding(0, 8, 0, 0), style.BorderWidth(0, 1, 0, 0), style.BorderColor(k.Divider))
						t := ui.Text(ln.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.45), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
						if !wrap {
							t.Style(style.NoWrap(true))
						}
					})
				}, drawOmitted)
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
			emptyNotice()
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			chatview.RenderViewWindow(entries, view.HeadCount, view.Omitted, func(entry items.FileActivityGrepEntry) {
				loc := chatview.GrepLoc(entry)
				b := widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(ui.ButtonBase().Label(loc).Style(style.Width(style.Fill), style.Padding(6, 8)))
				b.OnClick(viewstate.Action(func() {
					openHit(entry.Path, entry.Line, entry.Line)
				})).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Icon(chatview.FileIcon(entry.Path)).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary), style.NoShrink(true))
							ui.Text(loc).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.PrimaryText), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0)).TruncateMiddle()
						})
						if entry.Text != "" {
							t := ui.Text(entry.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Secondary), style.Width(style.Fill), style.Padding(0, 0, 0, 20))
							if !wrap {
								t.Style(style.SingleLine(true), style.Ellipsis("…"))
							}
						}
					})
				})
			}, drawOmitted)
		})

	case items.FileActivityGlob:
		paths := view.GlobPaths
		if len(paths) == 0 {
			emptyNotice()
			return
		}
		chatview.RenderViewWindow(paths, view.HeadCount, view.Omitted, func(target string) {
			b := widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(target).Style(style.Width(style.Fill), style.Padding(4, 6), style.Gap(8), style.Align(style.Center)))
			b.OnClick(viewstate.Action(func() {
				openHit(target, 0, 0)
			})).Children(func() {
				ui.Icon(chatview.FileIcon(target)).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary), style.NoShrink(true))
				widget.PathLabel(target, widget.SizeBodyXS, k.Text).Style(style.Font(widget.Mono)).Tooltip(target)
			})
		}, drawOmitted)

	case items.FileActivityListDir:
		entries := view.DirEntries
		if len(entries) == 0 {
			emptyNotice()
			return
		}
		chatview.RenderViewWindow(entries, view.HeadCount, view.Omitted, func(entry items.FileActivityDirEntry) {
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
			draw := func() {
				ui.Icon(ic).Style(style.Width(14), style.Height(14), style.TextColor(k.Tertiary), style.NoShrink(true))
				ui.Text(label).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			}
			if fullPath != "" {
				target := fullPath
				widget.Surface{Shape: widget.ShapeMicro}.PaintInteractive(ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.Padding(4, 6), style.Gap(8), style.Align(style.Center))).
					OnClick(viewstate.Action(func() {
						openHit(target, 0, 0)
					})).Children(draw)
				return
			}
			ui.Row().Style(style.Width(style.Fill), style.Padding(4, 6), style.Gap(8), style.Align(style.Center)).Children(draw)
		}, drawOmitted)

	default:
		fields := view.StatFields
		if len(fields) == 0 {
			emptyNotice()
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Selectable().Children(func() {
			chatview.RenderViewWindow(fields, view.HeadCount, view.Omitted, func(f items.FileActivityStatField) {
				ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Start)).Children(func() {
					if f.Key != "" {
						ui.Text(f.Key).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true), style.NoShrink(true))
					}
					ui.Text(f.Value).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0))
				})
			}, drawOmitted)
		})
	}
}
