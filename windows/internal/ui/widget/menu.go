package widget

import "github.com/egoist/mygo/ui"

// 弹出菜单是桌面的尺寸：12 圆角的面板，上下留 4；一行 30 高、字 14、图标 16；选中的那项右边一个对勾；
// 悬停、键盘移到时一层淡灰，左右缩进 4。

// Menu 是正在建的菜单：一项项加。
type Menu struct {
	c     *ui.Context
	parts ui.MenuParts
}

// MenuButton 是点开一个菜单的按钮：trigger 给按钮样子和内容（比如 Pill、Chip 那样的），build 加菜单项。
// 菜单开着没有，由它自己记。
func MenuButton(c *ui.Context, trigger func(t ui.Element), build func(m *Menu)) ui.Element {
	holder := ui.Box(c).Shrink(0)
	return menuIn(c, holder, ui.Local(holder, "open", func() bool { return false }), trigger, build)
}

// MenuButtonOpen 同 MenuButton，菜单开着没有记在 open 里（调用方要知道它开着，比如只在悬停时显示的按钮，菜单开着时照建）。
func MenuButtonOpen(c *ui.Context, open *bool, trigger func(t ui.Element), build func(m *Menu)) ui.Element {
	return menuIn(c, ui.Box(c).Shrink(0), open, trigger, build)
}

func menuIn(c *ui.Context, holder ui.Element, open *bool, trigger func(t ui.Element), build func(m *Menu)) ui.Element {
	holder.Children(func() {
		parts := ui.MenuBase(c, open)
		trigger(parts.Trigger)
		parts.Popup(func(panel ui.Element) {
			menuPanel(c, panel).MarginTop(6)
			build(&Menu{c: c, parts: parts})
		})
	})
	return holder
}

// Item 加一项，返回这一次是不是选了它（选了菜单就关上）。
func (m *Menu) Item(label string) bool { return m.item(label, m.parts.Item(), false) }

// Choice 加单选的一项：on 时右边打勾。返回这一次是不是选了它。
func (m *Menu) Choice(label string, on bool) bool { return m.item(label, m.parts.RadioItem(on), on) }

// Separator 加一条分隔线。
func (m *Menu) Separator() {
	ui.Box(m.c).Height(1).Margin(4, 10).Background(Of(m.c).Divider)
}

// Heading 加一组的小标题（「模式」「工具放行」这种）：小号灰字，和菜单项的字左对齐，点不了，键盘也不停在它上面。
func (m *Menu) Heading(text string) {
	ui.Text(m.c, text).FontSize(SizeBodyXS).FontWeight(Medium).TextColor(Of(m.c).Secondary).Padding(6, 14, 2, 14).SingleLine()
}

// CheckEntry 是可勾选的一项：名字下面一行副文字（可以没有），On 时右边打勾，Disabled 时灰着点不了。
type CheckEntry struct {
	Label    string
	Hint     string
	On       bool
	Disabled bool
}

// Check 加可勾选的一项，返回这一次是不是点了它（点了菜单就关上，调用方把开关翻过来）。
// 样子同 Choice，名字下面多一行副文字；读屏看到的是勾选框菜单项。
func (m *Menu) Check(e CheckEntry) bool {
	c := m.c
	k := Of(c)
	it := m.parts.CheckItem(e.On).Disabled(e.Disabled).Label(e.Label).
		MinHeight(30).Margin(0, 4).Padding(5, 10).Gap(10).AlignItems(ui.Center)
	var fill ui.Color
	if !e.Disabled {
		it.Cursor(ui.CursorPointer)
		if it.Highlighted() {
			fill = k.Hover
		}
	}
	Surface{Shape: ShapePopup.Inner(4), Fill: fill}.Paint(it)
	it.Children(func() {
		ui.Column(c).Grow(1).Gap(2).MinWidth(0).Children(func() {
			ui.Text(c, e.Label).FontSize(SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").MinWidth(0)
			if e.Hint != "" {
				ui.Text(c, e.Hint).FontSize(SizeBodyXS).TextColor(k.Secondary).SingleLine().Ellipsis("…").MinWidth(0)
			}
		})
		if e.On {
			ui.Icon(c, IconOK).Size(16, 16).TextColor(k.Primary).Shrink(0)
		}
	})
	return it.Clicked()
}

// Entry 是菜单的一项：前面的图标（可以没有）、名字和右侧快捷键提示（可以没有）；Disabled 时灰着点不了，Danger 时红字（删除这类）。
type Entry struct {
	Icon     *ui.SVG
	Label    string
	Shortcut string
	Disabled bool
	Danger   bool
}

// Add 加一项，返回这一次是不是选了它。
func (m *Menu) Add(e Entry) bool {
	it := m.parts.Item().Disabled(e.Disabled)
	return m.entry(e, it, false)
}

func (m *Menu) item(label string, it ui.Element, on bool) bool {
	return m.entry(Entry{Label: label}, it, on)
}

func (m *Menu) entry(e Entry, it ui.Element, on bool) bool {
	c := m.c
	k := Of(c)
	it.Label(e.Label).MinHeight(30).Margin(0, 4).Padding(5, 10).Gap(10).AlignItems(ui.Center)
	var fill ui.Color
	if !e.Disabled {
		it.Cursor(ui.CursorPointer)
		if it.Highlighted() {
			fill = k.Hover
		}
	}
	Surface{Shape: ShapePopup.Inner(4), Fill: fill}.Paint(it)
	color := k.Text
	if e.Danger {
		color = k.Error
	}
	it.Children(func() {
		if e.Icon != nil {
			ui.Icon(c, e.Icon).Size(16, 16).TextColor(color).Shrink(0)
		}
		ui.Text(c, e.Label).FontSize(SizeBodyM).TextColor(color).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		if e.Shortcut != "" {
			ui.Text(c, e.Shortcut).FontSize(SizeBodyXS).TextColor(k.Tertiary).SingleLine().Shrink(0)
		}
		if on {
			ui.Icon(c, IconOK).Size(16, 16).TextColor(k.Primary).Shrink(0)
		}
	})
	return it.Clicked()
}

// popupShadow 是菜单的阴影色。
func popupShadow(k *Colors) ui.Color {
	if k.Dark {
		return ui.RGBA(0, 0, 0, 0.35)
	}
	return ui.RGBA(0, 0, 0, 0.08)
}

// menuPanel 是弹出菜单（和二级菜单）的面板：宽度按菜单项内容自适应，最宽 280，上下留 4 与菜单项 8px 圆角同心。
func menuPanel(c *ui.Context, panel ui.Element) ui.Element {
	k := Of(c)
	return Surface{Shape: ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(panel).MaxWidth(280).Clip().Padding(4, 0).
		Shadow(0, 4, 16, 0, popupShadow(k))
}

// Sub 加一项点开二级菜单的（「更多模型」这类，同手机版的 DropdownItem 带 children）：鼠标移上去、点它或按右键打开，右边一个箭头；
// hint 不空时写在名字右边（比如二级菜单里选中的那项）。build 加二级菜单的项，用的是同一个 Menu。
func (m *Menu) Sub(label, hint string, build func(m *Menu)) {
	c := m.c
	k := Of(c)
	it := m.parts.SubmenuItem().Label(label).MinHeight(30).Margin(0, 4).Padding(5, 6, 5, 10).Gap(10).
		AlignItems(ui.Center).Cursor(ui.CursorPointer)
	var fill ui.Color
	if it.Highlighted() {
		fill = k.Hover
	}
	Surface{Shape: ShapePopup.Inner(4), Fill: fill}.Paint(it)
	it.Children(func() {
		ui.Text(c, label).FontSize(SizeBodyM).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		if hint != "" {
			ui.Text(c, hint).FontSize(SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		}
		ui.Icon(c, IconForward).Size(14, 14).TextColor(k.Secondary).Shrink(0)
	})
	m.parts.Submenu(it, func(panel ui.Element) {
		menuPanel(c, panel).Margin(-4, 0, 0, 4)
		build(m)
	})
}
