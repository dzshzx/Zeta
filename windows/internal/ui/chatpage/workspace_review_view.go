package chatpage

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func reviewScopeTitle(scope string) string {
	switch scope {
	case turnScope:
		return locales.WsReviewLastTurn()
	case "staged":
		return locales.WsReviewStaged()
	case "unstaged":
		return locales.WsReviewUnstaged()
	case "branch":
		return locales.WsReviewBranch()
	case "commit":
		return locales.WsReviewCommit()
	}
	return locales.WsReviewWorking()
}

func reviewStatus(status string) string {
	switch status {
	case "?":
		return locales.WsReviewUntracked()
	case "D":
		return locales.WsReviewDeleted()
	case "A":
		return locales.WsReviewAdded()
	case "U":
		return locales.WsReviewConflict()
	}
	return locales.WsReviewModified()
}

func (a *Page) drawReview(p *chatPane, t *workspaceTab, wide bool) {
	r, k := t.review, widget.Of()
	content := func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Width(s.Fill)).Children(func() {
			a.reviewToolbar(p, t, wide)
			if r.scope == "commit" || r.scope == "branch" {
				a.reviewRefs(p, t)
			}
			if !wide && !r.hidden {
				a.reviewTree(p, t, false)
			}
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				switch {
				case r.loading:
					widget.LoadingCenter("")
				case r.problem != "":
					widget.PageMessage(r.problem, "", locales.CommonRetry(), func() { a.refreshReview(p, t) })
				case len(r.overview.Files) == 0:
					widget.PageMessage(locales.WsReviewEmpty(), "", "", nil)
				default:
					a.reviewPatch(p, t)
				}
			})
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Background(k.Window)).Children(func() {
		if wide && !r.hidden {
			a.reviewTree(p, t, true)
		}
		content()
	})
}

func (a *Page) reviewToolbar(p *chatPane, t *workspaceTab, wide bool) {
	r := t.review
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(4), s.Padding(6, 10)).Children(func() {
		if !wide || r.hidden {
			a.reviewNavButton(p, t)
		}
		reviewMenu(reviewScopeTitle(r.scope), locales.WsReviewScope(), func(m *widget.Menu) {
			for _, scope := range []string{turnScope, "uncommitted", "staged", "unstaged", "branch", "commit"} {
				m.Choice(reviewScopeTitle(scope), r.scope == scope).OnClick(viewstate.Action(func() {
					if r.scope != scope {
						ref := ""
						if scope == "branch" {
							ref = r.base
						} else if scope == "commit" {
							ref = r.commit
						}
						a.changeReviewScope(p, t, scope, ref)
					}
				}))
			}
		})
		ui.Spacer()
		if wide {
			label := locales.WsReviewSplit()
			if r.split {
				label = locales.WsReviewUnified()
			}
			widget.SmallButton(label).OnClick(viewstate.Action(func() { r.split = !r.split; r.revision++ }))
		}
		widget.FlatButton(widget.IconRefresh, locales.CommonRefresh(), widget.FlatPanel.WithIcon(15)).OnClick(viewstate.Action(func() { a.refreshReview(p, t) }))
		widget.MenuButton(func(b ui.Element) {
			widget.FlatButtonOf(b, widget.IconMore, locales.WsReviewOptions(), widget.FlatPanel)
		}, func(m *widget.Menu) {
			for _, split := range []bool{false, true} {
				text := locales.WsReviewUnified()
				if split {
					text = locales.WsReviewSplit()
				}
				m.Choice(text, r.split == split).OnClick(viewstate.Action(func() { r.split = split; r.revision++ }))
			}
			m.Separator()
			m.Check(widget.CheckEntry{Label: locales.ChatWrapLines(), On: !r.nowrap}).OnClick(viewstate.Action(func() { r.nowrap = !r.nowrap; r.revision++ }))
			if v := r.diff.view; v != nil && !v.NoLineNumbers && reviewCanComment(p) {
				line := editor.DiffLineRange{Side: v.ActiveSide(), Start: v.CursorPos().Line}
				if num := r.diff.fileLine(line.Side, line.Start); num > 0 {
					m.Item(locales.WsReviewCommentAt(reviewSide(line.Side), num)).OnClick(viewstate.Action(func() { a.reviewComment(p, t, line) }))
				}
			}
			if r.diff.raw != "" {
				m.Item(locales.WsReviewCopyPatch()).OnClick(func() { ui.Current().WriteClipboard(r.diff.raw); ui.Current().Toast(locales.CommonCopied()) })
			}
			if r.scope != turnScope {
				m.Separator()
				for _, lines := range []int{3, 20, 100} {
					m.Choice(locales.WsReviewContext(lines), r.contextLines == lines || lines == 3 && r.contextLines == 0).OnClick(viewstate.Action(func() {
						r.contextLines = lines
						if f, ok := r.file(r.selected); ok {
							a.selectReviewFile(p, t, f, -1)
						}
					}))
				}
			}
		})
	})
}

func (a *Page) reviewNavButton(p *chatPane, t *workspaceTab) {
	label := locales.WsReviewHideFiles()
	if t.review.hidden {
		label = locales.WsReviewShowFiles()
	}
	widget.FlatButton(widget.IconSidebar, label, widget.FlatPanel).OnClick(viewstate.Action(func() { a.workspaceReviewNavigation(p, t) }))
}

func reviewMenu(title, hint string, build func(*widget.Menu)) {
	k := widget.Of()
	widget.MenuButton(func(b ui.Element) {
		b.Style(s.MaxWidth(180), s.MinHeight(28), s.Padding(0, 6), s.Gap(4), s.Align(s.Center)).Label(title).Tooltip(hint)
		widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
		b.Children(func() {
			ui.Text(title).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(widget.SizeBodyS), s.TextColor(k.Text), s.FontWeight(s.Weight(widget.WeightItemTitle))).TruncateMiddle()
			ui.Icon(widget.IconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(k.Secondary), s.NoShrink(true))
		})
	}, build)
}

func (a *Page) reviewRefs(p *chatPane, t *workspaceTab) {
	r := t.review
	commit := r.scope == "commit"
	title, hint := cmp.Or(r.base, r.overview.Base, locales.WsReviewDefaultRef()), locales.WsReviewCompare()
	if commit {
		title = cmp.Or(r.commit, r.overview.Commit)
		title = cmp.Or(title[:min(10, len(title))], locales.WsReviewDefaultRef())
		hint = locales.WsReviewSelectCommit()
	}
	selectRef := func(ref string) { a.changeReviewScope(p, t, r.scope, ref) }
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(0, 14, 6, 10), s.Align(s.Center), s.Gap(6)).Children(func() {
		reviewMenu(title, hint, func(m *widget.Menu) {
			m.Heading(hint)
			m.Item(locales.WsReviewDefaultRef()).OnClick(viewstate.Action(func() { selectRef("") }))
			if commit {
				for _, c := range r.overview.Commits {
					m.Choice(c.SHA[:min(len(c.SHA), 10)]+"  "+c.Subject, c.SHA == r.overview.Commit).OnClick(viewstate.Action(func() { selectRef(c.SHA) }))
				}
			} else {
				for _, b := range r.overview.Branches {
					m.Choice(b, b == r.overview.Base).OnClick(viewstate.Action(func() { selectRef(b) }))
				}
			}
		})
		if commit {
			widget.Input(&r.hashInput).Placeholder(locales.WsReviewSHA()).OnSubmit(viewstate.Action(func() { selectRef(strings.TrimSpace(r.hashInput)) })).Label(locales.WsReviewSHA()).Style(s.Grow(1), s.MinWidth(0))
		} else if current := r.overview.Branch; current != "" {
			ui.Text("← "+current).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(widget.SizeBodyXS), s.TextColor(widget.Of().Secondary)).Tooltip(current)
		}
	})
}

const (
	reviewSectionHeight = 29
	reviewTreeInset     = 6
)

func reviewSection(label string, expanded bool, onClick func()) {
	k := widget.Of()
	b := ui.ButtonBase().Label(label).Expanded(expanded).Style(s.Width(s.Fill), s.MinHeight(reviewSectionHeight), s.Padding(0, 6), s.Gap(5), s.Align(s.Center), s.Justify(s.Start), s.NoShrink(true))
	widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
	b.OnClick(viewstate.Action(onClick)).Children(func() {
		widget.FoldChevron(func() bool { return expanded }, 13)
		ui.Text(label).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.FontWeight(s.Weight(widget.WeightSectionTitle)), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
	})
}

func (a *Page) reviewTree(p *chatPane, t *workspaceTab, wide bool) {
	r, k := t.review, widget.Of()
	box := ui.Column().Style(s.NoShrink(true), s.Padding(0, reviewTreeInset, reviewTreeInset, reviewTreeInset), s.BorderColor(k.Divider))
	if wide {
		box.Style(s.Width(176), s.BorderWidth(0, 1, 0, 0))
	} else {
		h := float32(165)
		if !r.allFiles && len(r.overview.Files) < 4 {
			h = 2*reviewSectionHeight + reviewTreeInset + workspaceFileRowHeight*float32(len(r.overview.Files))
		}
		box.Style(s.Width(s.Fill), s.Height(h), s.BorderWidth(0, 0, 1, 0))
	}
	box.Children(func() {
		if wide {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(5, 2, 5, 10), s.NoShrink(true)).Children(func() {
				ui.Text(locales.WsReviewFileHeading()).Style(s.Grow(1), s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightSectionTitle)), s.TextColor(k.Text))
				a.reviewNavButton(p, t)
			})
		}
		reviewSection(locales.WsReviewChangedCount(len(r.overview.Files)), !r.allFiles, func() { r.allFiles = !r.allFiles; r.revision++ })
		if !r.allFiles {
			if len(r.overview.Files) > reviewSearchThreshold {
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(4)).Children(func() { widget.SearchField(&r.search, locales.WsReviewSearch(), func() { r.scroll = nil }) })
			}
			chatBranch(func() string { return r.search }, func() {
				files := r.overview.Files
				if q := strings.ToLower(strings.TrimSpace(r.search)); q != "" {
					files = slices.DeleteFunc(slices.Clone(files), func(f coreapi.ReviewFile) bool { return !strings.Contains(strings.ToLower(f.Path), q) })
				}
				if r.scroll == nil {
					r.scroll = ui.NewScrollState()
				}
				list := ui.List(files, func(f coreapi.ReviewFile) string { return f.Path }, func(f coreapi.ReviewFile, _ ui.ListRow) {
					b := ui.ButtonBase().Label(f.Path).Tooltip(f.Path+" · "+reviewStatus(f.Status)).Style(s.Width(s.Fill), s.Height(workspaceFileRowHeight), s.Padding(0, 10), s.Gap(6), s.Align(s.Center))
					shape := widget.Surface{Shape: widget.ShapeCompact}
					if r.selected == f.Path {
						shape.Fill = k.Chip
					}
					shape.PaintInteractive(b)
					b.OnClick(viewstate.Action(func() {
						if r.selected != f.Path {
							a.selectReviewFile(p, t, f, -1)
						}
					})).Children(func() {
						workspacePathLabel(f.Path, k.Text)
						if !wide && !f.Binary && (f.Added > 0 || f.Deleted > 0) {
							ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								if f.Added > 0 {
									ui.Text("+"+strconv.Itoa(f.Added)).Style(s.FontSize(widget.SizeBodyXS), s.Font(widget.Mono), s.FontFeatures("tnum"), s.TextColor(k.Success), s.SingleLine(true))
								}
								if f.Deleted > 0 {
									ui.Text("−"+strconv.Itoa(f.Deleted)).Style(s.FontSize(widget.SizeBodyXS), s.Font(widget.Mono), s.FontFeatures("tnum"), s.TextColor(k.Error), s.SingleLine(true))
								}
							})
						}
						if st := strings.TrimSpace(f.Status); st != "" {
							ui.Text(st).Style(s.NoShrink(true), s.FontSize(widget.SizeBodyXS), s.Font(widget.Mono), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(reviewStatusColor(k, st)))
						}
					})
				}).RowHeight(workspaceFileRowHeight).RowLabel(func(f coreapi.ReviewFile) string { return f.Path })
				list.Style(widget.ScrollBounds(), s.Grow(1), s.MaxHeight(float32(len(files))*workspaceFileRowHeight)).TrackScroll(r.scroll)
			})
			if r.overview.Truncated {
				widget.Footnote(locales.WsReviewTruncated())
			}
		}
		reviewSection(locales.WsReviewAllFiles(), r.allFiles, func() { r.allFiles = !r.allFiles; r.revision++ })
		if r.allFiles {
			a.workspaceFilesBody(p, t)
		}
	})
}

func (a *Page) reviewPatch(p *chatPane, t *workspaceTab) {
	r, k := t.review, widget.Of()
	file, ok := r.file(r.selected)
	if !ok {
		return
	}
	edits := r.selectedEdits()
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.BorderColor(k.Divider), s.BorderWidth(1, 0)).Children(func() {
		fullPath := r.absolute(file.Path)
		title := workspacePathLabel(file.Path, k.Text).Tooltip(fullPath)
		title.ContextMenu(func(m *ui.Menu) { chatview.CopyFilePathAndNameItems(m, fullPath) })
		if !file.Binary {
			ui.Text("+"+strconv.Itoa(file.Added)).Style(s.TextColor(k.Success), s.FontSize(widget.SizeBodyXS), s.Font(widget.Mono), s.NoShrink(true)).Tooltip(locales.WsReviewAdded())
			ui.Text("−"+strconv.Itoa(file.Deleted)).Style(s.TextColor(k.Error), s.FontSize(widget.SizeBodyXS), s.Font(widget.Mono), s.NoShrink(true)).Tooltip(locales.WsReviewDeleted())
		}
		if file.Status != "D" {
			label := locales.WsReviewOpen()
			if len(r.diff.ranges) == 1 && r.diff.line > 0 {
				label = locales.WsReviewOpenLocation(r.diff.line)
			}
			widget.FlatButton(widget.IconExternal, label, widget.FlatSM.WithIcon(15)).Tooltip(locales.WsReviewSourceHint()).OnClick(viewstate.Action(func() { a.workspaceFile(p, fullPath, r.diff.sourceLine(), false) }))
		}
	})
	if len(edits) > 1 {
		ui.Row().Style(s.Width(s.Fill), s.Padding(3, 8), s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			reviewMenu(locales.WsReviewStep(r.edit+1), locales.WsReviewTurnHint(), func(m *widget.Menu) {
				for i := range edits {
					m.Choice(locales.WsReviewStep(i+1), r.edit == i).OnClick(viewstate.Action(func() { a.selectReviewFile(p, t, file, i) }))
				}
			})
			ui.Text(locales.WsReviewTurnHint()).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…")).Tooltip(locales.WsReviewTurnHint())
		})
	}
	d := &r.diff
	if d.partial || file.Truncated {
		widget.Notice(locales.WsReviewPartial(), widget.Caution)
	}
	switch {
	case d.loading:
		widget.LoadingCenter("")
	case d.problem != "":
		widget.PageMessage(d.problem, "", locales.CommonRetry(), func() { a.selectReviewFile(p, t, file, r.edit) })
	case d.binary:
		widget.PageMessage(locales.WsReviewBinary(), "", "", nil)
	case d.fallback != nil:
		d.fallback.Theme = widget.EditorTheme(k.Window)
		d.fallback.SoftWrap = !r.nowrap
		editor.View(d.fallback).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	case d.view == nil:
		widget.PageMessage(locales.WsReviewNoPatch(), "", "", nil)
	default:
		v := d.view
		v.Theme = widget.EditorTheme(k.Window)
		v.Wrap = !r.nowrap
		v.Layout = editor.DiffUnified
		if r.split {
			v.Layout = editor.DiffSplit
		}
		v.OnGutterButton = nil
		if !v.NoLineNumbers && reviewCanComment(p) {
			v.OnGutterButton = func(line editor.DiffLineRange) {
				a.reviewComment(p, t, line)
				viewstate.Refresh()
			}
			v.RenderGutterButton = func(b ui.Element, line editor.DiffLineRange) {
				editor.DefaultGutterButton(b, line)
				num := d.fileLine(line.Side, line.Start)
				b.Label(locales.WsReviewCommentAt(reviewSide(line.Side), num)).Tooltip(locales.WsReviewComment()).Disabled(num == 0)
			}
		}
		editor.DiffView(v).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		if n := len(v.Hunks()); n > 1 {
			ui.Row().Style(s.Gap(4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End), s.Width(s.Fill), s.Padding(2, 10)).Children(func() {
				jump := func(step int) func() {
					return func() {
						i, in := v.CurrentHunk()
						if step < 0 && !in {
							i++
						}
						v.GoToHunk((i + step + n) % n)
						v.Focus()
					}
				}
				widget.FlatButton(widget.IconChevronUp, locales.WsReviewPrevHunk(), widget.FlatSM).OnClick(jump(-1))
				widget.FlatButton(widget.IconChevronDown, locales.WsReviewNextHunk(), widget.FlatSM).OnClick(jump(1))
			})
		}
	}
}

func reviewStatusColor(k *widget.Colors, status string) s.Color {
	switch status {
	case "A", "?":
		return k.Success
	case "D", "U":
		return k.Error
	case "M":
		return widget.StatusTextColor(k, widget.StatusWarning)
	default:
		return k.Secondary
	}
}
