// Package dirpicker 是桌面版的远程主机目录选择器对话框（widget.WideDialog，宽 544），
// 供设备页的「默认工作目录」与聊天页新对话的「切换工作目录」共用，直接复用 hub/dirpicker 的状态与规则。
package dirpicker

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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
	gen          uint64
	opt          Options
	host         string
	checkingPath string
	state        *hubpicker.State
}

// Open 打开目录选择器并开始加载初始目录。
func (d *Dialog) Open(opt Options) {
	d.gen++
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
	d.load(d.state.Path)
}

// IsOpen 报告选择器对话框当前是否开着。
func (d *Dialog) IsOpen() bool { return d.open }

// Close 关上选择器并使所有在途后台请求失效。
func (d *Dialog) Close() {
	d.open = false
	d.checkingPath = ""
	d.gen++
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
func (d *Dialog) View(c *ui.Context) {
	if !d.open || d.state == nil {
		return
	}
	wasOpen := d.open
	widget.WideDialog(c, &d.open, dialogWidth, func() {
		widget.DialogTitle(c, textOf(d.opt.Title), textOf(d.opt.Summary))
		d.pathBar(c)
		d.shortcutBar(c)
		d.listArea(c)
		d.checkingStrip(c)
		d.footerBar(c)
	})
	if wasOpen && !d.open {
		// 点遮罩或按 Esc 关掉了：递增代数，丢弃在途后台回调
		d.checkingPath = ""
		d.gen++
	}
}

func (d *Dialog) pathBar(c *ui.Context) {
	k := widget.Of(c)
	ui.Row(c.Key("path-bar")).FillWidth().Padding(0, widget.DialogPadding).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		if d.state.CanGoUp() {
			d.upButton(c)
		}
		input := d.state.Input
		submitted := false
		box := ui.Row(c.Key("path-box")).Grow(1).MinWidth(0).MinHeight(36).Padding(0, 6, 0, 12).Gap(6).
			AlignItems(ui.Center).Radius(8).Background(k.Card).Border(1, k.Divider)
		box.Children(func() {
			in := ui.TextInputBase(c.Key("path-input"), &input).Grow(1).MinWidth(0).
				Font(widget.Mono).FontSize(widget.SizeBodyM).TextColor(k.Text).
				Placeholder(locales.DirPickerPathLabel()).PlaceholderColor(k.Tertiary).
				Label(locales.DirPickerPathLabel()).FocusRing(false).Disabled(d.state.Checking).
				OnSubmit(func() { submitted = true })
			if in.Focused() {
				box.Border(1, k.Primary)
			}
			if input != d.state.Input {
				d.state.SetInput(input)
			}
			if d.state.HasUncommittedInput() {
				d.goButton(c)
			}
		})
		if submitted {
			d.submitInput()
		}
	})
}

func (d *Dialog) upButton(c *ui.Context) {
	k := widget.Of(c)
	b := ui.ButtonBase(c.Key("up")).Size(36, 36).Radius(8).Justify(ui.Center).AlignItems(ui.Center).
		Label(locales.DirPickerParent()).Tooltip(locales.DirPickerParent()).
		Cursor(ui.CursorPointer).Shrink(0).Border(1, k.Divider).Disabled(d.state.Checking)
	fill := k.Card
	switch {
	case b.Pressed():
		fill = fill.Mix(k.Text, 0.12)
	case b.Hovered():
		fill = fill.Mix(k.Text, 0.06)
	}
	b.Background(fill)
	b.Children(func() { ui.Icon(c, widget.IconArrowUp).Size(16, 16).TextColor(k.Text) })
	b.OnClick(d.goUp)
}

func (d *Dialog) goButton(c *ui.Context) {
	k := widget.Of(c)
	b := ui.ButtonBase(c.Key("go")).Label(locales.DirPickerGo()).Padding(4, 10).Radius(6).
		Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).Shrink(0).Disabled(d.state.Checking)
	switch {
	case b.Pressed():
		b.Background(k.Press)
	case b.Hovered():
		b.Background(k.Hover)
	}
	b.Children(func() {
		ui.Text(c, locales.DirPickerGo()).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).
			TextColor(k.PrimaryText).SingleLine()
	})
	b.OnClick(d.submitInput)
}

func (d *Dialog) shortcutBar(c *ui.Context) {
	if len(d.state.Shortcuts) == 0 {
		return
	}
	ui.Box(c.Key("shortcuts-wrap")).FillWidth().Padding(10, widget.DialogPadding, 10, widget.DialogPadding).Shrink(0).Children(func() {
		ui.ScrollHorizontal(c.Key("shortcuts")).FillWidth().Children(func() {
			d.shortcutRow(c)
		})
	})
}

func (d *Dialog) shortcutRow(c *ui.Context) {
	k := widget.Of(c)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		hadFixed, divided := false, false
		for _, sc := range d.state.Shortcuts {
			if sc.Kind == hubpicker.ShortcutRecent && hadFixed && !divided {
				divided = true
				ui.Box(c.Key("sc-sep")).Width(1).Height(16).Margin(0, 2).Background(k.Divider).Shrink(0)
			}
			hadFixed = hadFixed || sc.Kind != hubpicker.ShortcutRecent
			d.shortcutChip(c, sc)
		}
	})
}

func (d *Dialog) shortcutChip(c *ui.Context, sc hubpicker.Shortcut) {
	k := widget.Of(c)
	label := shortcutLabel(sc)
	b := ui.ButtonBase(c.Key("sc/"+string(sc.Kind)+"/"+sc.Path)).Height(28).Padding(0, 11).Radius(999).
		Gap(5).AlignItems(ui.Center).Cursor(ui.CursorPointer).Shrink(0).Border(1, k.Divider).
		Label(label).Tooltip(sc.Path).Disabled(d.state.Checking)
	fill := k.Card
	switch {
	case b.Pressed():
		fill = fill.Mix(k.Text, 0.12)
	case b.Hovered():
		fill = fill.Mix(k.Text, 0.06)
	}
	b.Background(fill)
	b.Children(func() {
		if sc.Kind == hubpicker.ShortcutRecent {
			ui.Icon(c, widget.IconClock).Size(13, 13).TextColor(k.Tertiary).Shrink(0)
		}
		ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Text).SingleLine()
	})
	path := sc.Path
	b.OnClick(func() { d.load(path) })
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

func (d *Dialog) listArea(c *ui.Context) {
	k := widget.Of(c)
	ui.Box(c.Key("list-wrap")).FillWidth().Padding(0, widget.DialogPadding).Shrink(0).Children(func() {
		ui.Column(c.Key("list-box")).FillWidth().Height(listBoxHeight).Radius(12).
			Background(k.Card).Border(1, k.Divider).Clip().Children(func() {
			d.listContent(c)
		})
	})
}

func (d *Dialog) listContent(c *ui.Context) {
	k := widget.Of(c)
	if d.state.Loading {
		ui.Row(c.Key("loading")).Grow(1).FillWidth().Center().Gap(8).Children(func() {
			ui.Spinner(c).Size(16, 16)
			ui.Text(c, locales.DirPickerLoading()).FontSize(widget.SizeBodyS).TextColor(k.Secondary)
		})
		return
	}
	status := d.state.Status()
	switch {
	case status == hubpicker.StatusUnreachable:
		d.unreachableBody(c)
	case status == hubpicker.StatusProblem, status == hubpicker.StatusEditing && d.state.Problem != "":
		d.problemBody(c, status == hubpicker.StatusEditing)
	default:
		d.entriesBody(c, d.state.DimList())
	}
}

func (d *Dialog) unreachableBody(c *ui.Context) {
	k := widget.Of(c)
	ui.Column(c.Key("unreachable")).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
		ui.Text(c, d.state.Unreachable).FontSize(widget.SizeBodyM).TextColor(k.Text).TextAlign(ui.Center).MaxWidth(420)
		retry := ui.ButtonBase(c.Key("retry")).Label(locales.CommonRetry()).Padding(4, 12).Radius(6).
			Cursor(ui.CursorPointer).Disabled(d.state.Checking)
		switch {
		case retry.Pressed():
			retry.Background(k.Press)
		case retry.Hovered():
			retry.Background(k.Hover)
		}
		retry.Children(func() {
			ui.Text(c, locales.CommonRetry()).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).
				TextColor(k.PrimaryText).SingleLine()
		})
		retry.OnClick(d.reload)
		ui.Text(c, locales.DirPickerOfflineHint()).FontSize(widget.SizeBodyS).TextColor(k.Tertiary).
			TextAlign(ui.Center).MaxWidth(420)
	})
}

func (d *Dialog) problemBody(c *ui.Context, dim bool) {
	k := widget.Of(c)
	col := ui.Column(c.Key("problem")).Grow(1).FillWidth().Center().Padding(24)
	if dim {
		col.Opacity(0.45)
	}
	col.Children(func() {
		ui.Text(c, d.state.Problem).FontSize(widget.SizeBodyM).TextColor(k.Error).
			TextAlign(ui.Center).MaxWidth(420)
	})
}

func (d *Dialog) entriesBody(c *ui.Context, dim bool) {
	k := widget.Of(c)
	entries := d.state.VisibleEntries()
	if len(entries) == 0 {
		msg := locales.DirPickerEmpty()
		if len(d.state.Entries) > 0 && !d.state.ShowHidden {
			msg = locales.DirPickerEmptyHidden()
		}
		box := ui.Column(c.Key("empty")).Grow(1).FillWidth().Center().Padding(24)
		if dim {
			box.Opacity(0.45)
		}
		box.Children(func() {
			ui.Text(c, msg).FontSize(widget.SizeBodyS).TextColor(k.Tertiary).TextAlign(ui.Center)
		})
		return
	}
	scroll := ui.Scroll(c.Key("entries")).Grow(1).FillWidth()
	if dim {
		scroll.Opacity(0.45).IgnoreInput(true)
	}
	scroll.Children(func() {
		ui.Column(c).FillWidth().Padding(6, widget.ScrollbarTrack, 6, 6).Gap(2).Children(func() {
			disabled := dim || d.state.Checking
			for _, e := range entries {
				d.dirRow(c, e, disabled)
			}
			if d.state.Truncated {
				ui.Row(c.Key("truncated")).FillWidth().Padding(8, 10).Justify(ui.Center).Children(func() {
					ui.Text(c, locales.DirPickerTruncated()).FontSize(widget.SizeBodyXS).
						TextColor(k.Tertiary).TextAlign(ui.Center)
				})
			}
		})
	})
}

func (d *Dialog) dirRow(c *ui.Context, e hubpicker.Entry, disabled bool) {
	k := widget.Of(c)
	row := ui.ButtonBase(c.Key("dir/"+e.Name)).FillWidth().MinHeight(36).Padding(6, 10).Radius(8).
		Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(e.Name).
		Disabled(disabled).DimDisabled(false)
	switch {
	case disabled:
	case row.Pressed():
		row.Background(k.Press)
	case row.Hovered():
		row.Background(k.Hover)
	}
	row.Children(func() {
		ui.Icon(c, widget.IconFolder).Size(17, 17).TextColor(k.Secondary).Shrink(0)
		ui.Text(c, e.Name).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if e.Target != "" {
			ui.Text(c, "→ "+e.Target).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).
				SingleLine().Ellipsis("…").MaxWidth(210).Shrink(0)
		}
	})
	name := e.Name
	row.OnClick(func() { d.enter(name) })
}

func (d *Dialog) checkingStrip(c *ui.Context) {
	if !d.state.Checking || d.checkingPath == "" {
		return
	}
	k := widget.Of(c)
	ui.Row(c.Key("checking")).FillWidth().Padding(10, widget.DialogPadding, 0, widget.DialogPadding).
		Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Spinner(c).Size(14, 14)
		ui.Text(c, locales.DeviceCwdVerifying(d.host, d.checkingPath)).
			FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
	})
}

func (d *Dialog) footerBar(c *ui.Context) {
	k := widget.Of(c)
	ui.Row(c.Key("footer")).FillWidth().Padding(14, widget.DialogPadding, 20, widget.DialogPadding).
		Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c.Key("hidden-toggle")).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			show := d.state.ShowHidden
			if widget.Switch(c.Key("show-hidden"), &show).Label(locales.DirPickerShowHidden()).
				Disabled(d.state.Checking).Changed() {
				d.state.SetShowHidden(show)
			}
			ui.Text(c, locales.DirPickerShowHidden()).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine()
		})
		ui.Row(c.Key("actions")).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			if widget.DialogButton(c.Key("cancel"), locales.CommonCancel(), widget.Plain).Clicked() {
				d.Close()
			}
			if widget.DialogButton(c.Key("confirm"), locales.DirPickerUseDir(), widget.Recommend).
				Disabled(!d.state.CanConfirm()).Clicked() {
				d.confirm()
			}
		})
	})
}

func (d *Dialog) load(rawPath string) {
	norm, seq, ok := d.state.BeginLoad(rawPath)
	if !ok {
		return
	}
	d.startLoad(norm, seq)
}

func (d *Dialog) submitInput() {
	norm, seq, ok := d.state.SubmitInput()
	if !ok {
		return
	}
	d.startLoad(norm, seq)
}

func (d *Dialog) enter(name string) {
	norm, seq, ok := d.state.Enter(name)
	if !ok {
		return
	}
	d.startLoad(norm, seq)
}

func (d *Dialog) goUp() {
	norm, seq, ok := d.state.GoUp()
	if !ok {
		return
	}
	d.startLoad(norm, seq)
}

func (d *Dialog) reload() {
	norm, seq, ok := d.state.Reload()
	if !ok {
		return
	}
	d.startLoad(norm, seq)
}

func (d *Dialog) startLoad(norm string, seq uint64) {
	gen := d.gen
	lister := d.opt.Hub.DirLister(d.opt.HostID)
	d.opt.Async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		res := lister(ctx, norm)
		return func() {
			if !d.open || d.gen != gen {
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
	gen := d.gen
	check := d.opt.Hub.DirChecker(d.opt.HostID)
	off := d.opt.Hub.Off(d.opt.HostID)
	d.opt.Async(func() func() {
		problem, err := check(target)
		return func() { d.finishCheck(gen, seq, target, off, problem, err) }
	})
}

func (d *Dialog) finishCheck(gen, seq uint64, target string, off bool, problem string, err error) {
	if !d.open || d.gen != gen {
		return
	}
	d.checkingPath = ""
	res := hubpicker.CheckResult{Path: target, Problem: problem, Off: off}
	if err != nil {
		res.Unchecked = sshlink.Describe(err)
	} else if off {
		res.Unchecked = clientlocales.HubOffline(d.host)
	}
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
