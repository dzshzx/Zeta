// Package dirpicker 是桌面版的远程主机目录选择器对话框（widget.WideDialog，宽 544），
// 供设备页的「默认工作目录」与聊天页新对话的「切换工作目录」共用，直接复用 hub/dirpicker 的状态与规则。
package dirpicker

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/hub"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	dialogWidth   = 544
	listBoxHeight = 316
	listTimeout   = 20 * time.Second
)

// Options 是打开目录选择器时调用方传入的参数与回调。
type Options struct {
	Hub     *hub.Hub
	HostID  string
	Title   func() string
	Summary func() string
	Mode    hubpicker.Mode
	Current string
	// SkipCheckPath 非空且选定路径与其相等时，直接关闭对话框不再核对或保存（用于默认工作目录未改动时）。
	SkipCheckPath string
	// Async 在后台 goroutine 执行 work，并把其返回的函数交回主线程执行。
	Async func(work func() func())
	// OnAccept 在选定目录通过核对（或新对话连不上时放行）后于主线程调用。
	OnAccept func(path string)
	// OnAskSave 仅在 ModeDefaultCwd 查不成或设备断开时于主线程调用，由外层弹「仍然保存」确认框。
	OnAskSave func(path, reason string)
}

// Dialog 是远程主机目录选择器对话框的状态与视图。每次 Open 重建一份全新状态，「显示隐藏文件夹」始终从关开始。
type Dialog struct {
	open         bool
	scope        *async.Scope
	loadSlot     *async.Slot
	checkSlot    *async.Slot
	opt          Options
	host         string
	checkingPath string
	listSeq      uint64
	state        *hubpicker.State
}

// Open 打开目录选择器并开始加载初始目录。
func (d *Dialog) Open(opt Options) {
	d.scope.Close()
	d.scope = async.NewScope(opt.Async)
	d.loadSlot = d.scope.Slot()
	d.checkSlot = d.scope.Slot()
	d.opt = opt
	x, _ := opt.Hub.Host(opt.HostID)
	d.host = opt.Hub.Name(opt.HostID)
	d.checkingPath = ""
	d.state = hubpicker.New(hubpicker.Config{
		Mode:       opt.Mode,
		Current:    opt.Current,
		DefaultCwd: x.DefaultCwd,
		Home:       x.Home,
		Recent:     opt.Hub.RecentDirs(opt.HostID),
	})
	d.open = true
	d.startLoad(d.state.BeginLoad(d.state.Path))
}

// IsOpen 报告选择器对话框当前是否开着。
func (d *Dialog) IsOpen() bool { return d.open }

// Close 关上选择器并使所有在途后台请求失效。
func (d *Dialog) Close() {
	d.open = false
	d.checkingPath = ""
	d.scope.Close()
	d.scope, d.loadSlot, d.checkSlot = nil, nil, nil
}

// State 返回当前底层状态（未打开时为 nil），供测试核对。
func (d *Dialog) State() *hubpicker.State { return d.state }

func textOf(fn func() string) string {
	if fn == nil {
		return ""
	}
	return fn()
}

// View 在对话框开着时画出目录选择器。
func (d *Dialog) View() {
	ui.DynamicOn(viewstate.Bind(func() *hubpicker.State {
		if d.open {
			return d.state
		}
		return nil
	}), func(state *hubpicker.State) {
		if state == nil {
			return
		}
		widget.WideDialog(&d.open, dialogWidth, func() {
			title, summary := textOf(d.opt.Title), textOf(d.opt.Summary)
			ui.Show(widget.CompactDialog(), func() {
				// 路径和操作栏常驻，矮窗将主机说明移至标题右侧，给目录行留出空间。
				widget.DialogTitleWith(title, "", func() {
					widget.Footnote(summary).Style(s.MaxWidth(160), s.SingleLine(true), s.Ellipsis("…")).Tooltip(summary)
				})
			}, func() { widget.DialogTitle(title, summary) })
			d.pathBar()
			ui.DynamicOn(viewstate.Bind(func() shortcutState {
				return shortcutState{state.Path, len(state.Shortcuts), state.DimList()}
			}), func(shortcutState) { d.shortcutBar() })
			d.listArea()
			ui.DynamicOn(viewstate.Bind(func() string { return d.checkingPath }), func(string) { d.checkingStrip() })
			d.footerBar()
		}, d.Close)
	})
}

type shortcutState struct {
	path  string
	count int
	dim   bool
}

func (d *Dialog) pathBar() {
	ui.Row().Key("path-bar").Style(s.Width(s.Fill), s.Padding(0, widget.DialogPadding), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Show(viewstate.Bind(d.state.CanGoUp), d.upButton)
		ui.Box().Key("path-box").Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			type location struct {
				path string
				seq  uint64
			}
			ui.DynamicOn(viewstate.Bind(func() location { return location{d.state.Path, d.listSeq} }), func(location) {
				input := d.state.Input
				in := widget.InputWithEnd("path-input", &input, locales.DirPickerPathLabel(), locales.DirPickerPathLabel(), true, func() {
					ui.Show(viewstate.Bind(d.state.HasUncommittedInput), d.goButton)
				})
				in.OnChange(viewstate.Action(func() { d.state.SetInput(input) }))
				in.OnSubmit(viewstate.Action(func() {
					if d.state.HasUncommittedInput() {
						d.startLoad(d.state.SubmitInput())
					} else if d.state.CanConfirm() {
						d.confirm()
					}
				}))
				in.Disabled(viewstate.Bind(func() bool { return d.state.Checking })).AutoFocus()
			})
		})
	})
}

func (d *Dialog) upButton() {
	k := widget.Of()
	b := ui.ButtonBase().Key("up").Style(s.Width(widget.ControlLG), s.Height(widget.ControlLG), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Label(locales.DirPickerParent()).Tooltip(locales.DirPickerParent()).
		Disabled(viewstate.Bind(func() bool { return d.state.Checking }))
	widget.Surface{Shape: widget.ShapeControl, Fill: k.Card, Edge: k.Divider}.PaintInteractive(b)
	b.Children(func() {
		ui.Icon(widget.IconArrowUp).Style(s.Width(16), s.Height(16), s.TextColor(k.Text))
	})
	b.OnClick(viewstate.Action(func() { d.startLoad(d.state.GoUp()) }))
}

func (d *Dialog) goButton() {
	widget.TextButton(locales.DirPickerGo()).Key("go").Disabled(viewstate.Bind(func() bool { return d.state.Checking })).
		OnClick(viewstate.Action(func() { d.startLoad(d.state.SubmitInput()) }))
}

func (d *Dialog) shortcutBar() {
	if len(d.state.Shortcuts) == 0 {
		ui.Box().Key("shortcuts-gap").Style(s.Height(10), s.NoShrink(true))
		return
	}
	// 行内留 3 DIP 保护焦点环，按钮与路径栏对齐。
	ui.Box().Key("shortcuts-wrap").Style(s.Width(s.Fill), s.Padding(7, widget.DialogPadding-3, 7, widget.DialogPadding-3), s.When(widget.CompactDialog(), s.PaddingY(0)), s.NoShrink(true)).Children(func() {
		widget.ScrollStrip().Key("shortcuts").Children(func() {
			d.shortcutRow()
		})
	})
}

func (d *Dialog) shortcutRow() {
	k := widget.Of()
	ui.Row().Style(s.Padding(3, 3), s.Gap(6), s.Align(s.Center)).Children(func() {
		hadFixed, divided := false, false
		for _, sc := range d.state.Shortcuts {
			if sc.Kind == hubpicker.ShortcutRecent && hadFixed && !divided {
				divided = true
				ui.Box().Key("sc-sep").Style(s.Width(1), s.Height(16), s.Margin(0, 4), s.AlignSelf(s.Center), s.Background(k.Edge), s.NoShrink(true))
			}
			hadFixed = hadFixed || sc.Kind != hubpicker.ShortcutRecent
			d.shortcutChip(sc)
		}
	})
}

func (d *Dialog) shortcutChip(sc hubpicker.Shortcut) {
	label := shortcutLabel(sc)
	path := sc.Path
	selected := !d.state.DimList() && d.state.Path == path
	widget.FilterChip(label, selected).Key("sc/" + string(sc.Kind) + "/" + path).
		Tooltip(path).Disabled(viewstate.Bind(func() bool { return d.state.Checking })).
		OnClick(viewstate.Action(func() { d.startLoad(d.state.BeginLoad(path)) }))
}

func shortcutLabel(sc hubpicker.Shortcut) string {
	switch sc.Kind {
	case hubpicker.ShortcutDefault:
		return locales.DirPickerShortcutDefault()
	case hubpicker.ShortcutHome:
		return locales.DirPickerShortcutHome()
	case hubpicker.ShortcutRoot:
		return locales.DirPickerShortcutRoot()
	default:
		return sc.Label
	}
}

func (d *Dialog) listArea() {
	k := widget.Of()
	ui.Box().Key("list-wrap").Style(widget.ScrollBounds(), s.Padding(0, widget.DialogPadding)).Children(func() {
		widget.CardSurface(k).Paint(ui.Column().Key("list-box")).Style(widget.ScrollBounds(), s.Height(listBoxHeight), s.Overflow(s.Clip), s.Justify(s.Center)).Children(func() {
			ui.DynamicOn(viewstate.Bind(d.listKey), d.listContent)
		})
	})
}

// listing 标识列表的本次内容。路径编辑、后台通知都可保留同一份列表及其滚动位置。
type listing struct {
	problem, unreachable       string
	seq                        uint64
	loading, empty, onlyHidden bool
}

func (d *Dialog) listKey() listing {
	st := d.state
	empty := len(st.VisibleEntries()) == 0
	return listing{
		seq: d.listSeq, problem: st.Problem, unreachable: st.Unreachable,
		loading: st.Loading, empty: empty, onlyHidden: empty && len(st.Entries) > 0 && !st.ShowHidden,
	}
}

func (d *Dialog) listContent(key listing) {
	if !key.loading && key.problem == "" && key.unreachable == "" && !key.empty {
		d.entriesBody()
		return
	}
	// 正常目录有自己的虚拟列表；空目录和错误页也要能在矮窗口里滚到最后。
	widget.ScrollBody().Label(textOf(d.opt.Title)).Children(func() {
		switch {
		case key.loading:
			widget.LoadingCenter(locales.DirPickerLoading())
		case key.unreachable != "":
			d.unreachableBody()
		case key.problem != "":
			d.problemBody()
		default:
			msg := locales.DirPickerEmpty()
			if key.onlyHidden {
				msg = locales.DirPickerEmptyHidden()
			}
			ui.Box().Key("empty").Style(s.Width(s.Fill), s.Opacity(viewstate.Bind(d.listOpacity))).Children(func() {
				widget.ScrollMessage("", msg, "", nil)
			})
		}
	})
}

func (d *Dialog) unreachableBody() {
	widget.ScrollMessage(d.state.Unreachable, locales.DirPickerOfflineHint(), locales.CommonRetry(), func() {
		if !d.state.Checking {
			d.startLoad(d.state.Reload())
		}
	}).Key("unreachable").Disabled(viewstate.Bind(func() bool { return d.state.Checking }))
}

func (d *Dialog) problemBody() {
	col := ui.Column().Key("problem").Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(3, 24))
	col.Style(s.Opacity(viewstate.Bind(func() float32 {
		if d.state.Status() == hubpicker.StatusEditing {
			return 0.45
		}
		return 1
	})))
	col.Children(func() {
		widget.Notice(d.state.Problem, widget.Failure).Style(s.MaxWidth(420))
	})
}

func (d *Dialog) listOpacity() float32 {
	if d.state.DimList() {
		return 0.45
	}
	return 1
}

func (d *Dialog) entriesBody() {
	k := widget.Of()
	// 换目录时外层按 listKey 重建。输入路径等无关刷新不必重新复制截断列表。
	showHidden := ui.NewMemo(viewstate.Bind(func() bool { return d.state.ShowHidden }))
	items := func() []hubpicker.Entry {
		showHidden.Get()
		entries := d.state.VisibleEntries()
		if d.state.Truncated {
			// 文件名不会为空。虚拟列表的最后一行显示截断提示。
			return append(entries[:len(entries):len(entries)], hubpicker.Entry{})
		}
		return entries
	}
	scroll := ui.NewScrollState()
	list := ui.List(items, func(e hubpicker.Entry) string { return e.Name }, func(e hubpicker.Entry, _ ui.ListRow) {
		if e.Name != "" {
			d.dirRow(e)
			return
		}
		ui.Row().Key("truncated").Style(s.Width(s.Fill), s.Padding(8, 10), s.Justify(s.Center)).Children(func() {
			ui.Text(locales.DirPickerTruncated()).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Tertiary), s.TextAlign(s.Center))
		})
	}).KeepOffset(func() bool { return scroll.Y() == 0 }).
		Key("entries").
		Style(s.Grow(1), s.Width(s.Fill), s.Padding(6, widget.ScrollbarGutter, 6, 6), s.Gap(2)).
		TrackScroll(scroll)
	list.Style(s.Opacity(viewstate.Bind(d.listOpacity))).IgnoreInput(viewstate.Bind(d.state.DimList))
}

func (d *Dialog) dirRow(e hubpicker.Entry) {
	k := widget.Of()
	row := widget.Surface{Shape: widget.ShapeCard.Inner(6)}.PaintInteractive(
		ui.ButtonBase().Key("dir/"+e.Name).Style(s.Width(s.Fill), s.MinHeight(36), s.Padding(6, 10), s.Gap(10), s.Align(s.Center)).Label(e.Name).
			Disabled(viewstate.Bind(func() bool { return d.state.Checking || d.state.DimList() })).DimDisabled(false),
	)
	row.Children(func() {
		if e.Target != "" {
			ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true)).Children(func() {
				ui.Icon(widget.IconFolder).Style(s.Width(16), s.Height(16), s.TextColor(k.Secondary))
				ui.Box().Style(s.Position(s.Absolute), s.Right(-2), s.Bottom(-2), s.Width(10), s.Height(10), s.Radius(widget.RadiusPill), s.Background(k.Dialog), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(widget.IconLink).Style(s.Width(8), s.Height(8), s.TextColor(k.PrimaryText))
				})
			})
		} else {
			ui.Icon(widget.IconFolder).Style(s.Width(16), s.Height(16), s.TextColor(k.Secondary), s.NoShrink(true))
		}
		widget.PathLabel(e.Name, widget.SizeBodyM, k.Text).Tooltip(e.Name)
		if e.Target != "" {
			ui.Text("→ "+e.Target).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Tertiary), s.MaxLines(1), s.Ellipsis("…"), s.MaxWidth(180), s.NoShrink(true)).TruncateMiddle().Tooltip(e.Target)
		}
	})
	name := e.Name
	row.OnClick(viewstate.Action(func() { d.startLoad(d.state.Enter(name)) }))
}

func (d *Dialog) checkingStrip() {
	if !d.state.Checking || d.checkingPath == "" {
		return
	}
	k := widget.Of()
	ui.Row().Key("checking").Style(s.Width(s.Fill), s.Padding(10, widget.DialogPadding, 0, widget.DialogPadding), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		widget.Spinner().Style(s.Width(widget.SpinnerXS), s.Height(widget.SpinnerXS))
		widget.RowLabel(locales.DeviceCwdVerifying(d.host, d.checkingPath), widget.SizeBodyS, k.Secondary)
	})
}

func (d *Dialog) footerBar() {
	k := widget.Of()
	widget.ButtonBarWith(func() {
		state := d.state
		label := locales.DirPickerShowHidden()
		widget.SettingSwitch(func() bool { return state.ShowHidden }, state.SetShowHidden).
			Key("show-hidden").Label(label).Tooltip(label).Disabled(viewstate.Bind(func() bool { return state.Checking }))
		ui.Text(label).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
	}, func() {
		widget.DialogButton(locales.CommonCancel(), widget.Plain).Key("cancel").OnClick(viewstate.Action(func() {
			d.Close()
		}))
		widget.DialogButton(locales.DirPickerUseDir(), widget.Recommend).Key("confirm").
			Disabled(viewstate.Bind(func() bool { return !d.state.CanConfirm() })).OnClick(viewstate.Action(func() {
			d.confirm()
		}))
	})
}

func (d *Dialog) startLoad(norm string, seq uint64, ok bool) {
	if !ok {
		return
	}
	d.listSeq = seq
	sc := d.scope
	lister := d.opt.Hub.DirLister(d.opt.HostID)
	d.loadSlot.GoTimeout(listTimeout, func(ctx context.Context) func() {
		res := lister(ctx, norm)
		return func() {
			if d.scope != sc {
				return
			}
			d.state.ApplyList(seq, res)
		}
	})
}

func (d *Dialog) confirm() {
	if d.state == nil {
		return
	}
	target, ok := d.state.ConfirmPath()
	if !ok {
		return
	}
	if d.opt.SkipCheckPath != "" && target == d.opt.SkipCheckPath {
		d.Close()
		return
	}
	target, seq, ok := d.state.BeginCheck()
	if !ok {
		return
	}
	d.checkingPath = target
	sc := d.scope
	check := d.opt.Hub.DirCheck(d.opt.HostID)
	d.checkSlot.Go(func(context.Context) func() {
		res := check(target)
		return func() {
			if d.scope != sc {
				return
			}
			d.finishCheck(seq, target, res)
		}
	})
}

func (d *Dialog) finishCheck(seq uint64, target string, res hubpicker.CheckResult) {
	d.checkingPath = ""
	action, applied := d.state.ApplyCheck(seq, res)
	if !applied {
		return
	}
	switch action {
	case hubpicker.ConfirmAccept:
		d.Close()
		if d.opt.OnAccept != nil {
			d.opt.OnAccept(target)
		}
	case hubpicker.ConfirmAskSave:
		d.Close()
		if d.opt.OnAskSave != nil {
			d.opt.OnAskSave(target, res.Unchecked)
		}
	case hubpicker.ConfirmBlocked:
		// 原因已写入状态，保持对话框打开并显示在列表位置
	}
}
