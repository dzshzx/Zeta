package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 弹出菜单是桌面的尺寸：12 圆角的面板，上下留 4；一行 30 高、字 14、图标 16；选中的那项右边一个对勾；
// 悬停、键盘移到时一层淡灰，左右缩进 4。

// Menu 是正在建的菜单：一项项加。
type Menu struct {
	parts *ui.MenuParts
}

// MenuButton 是点开一个菜单的按钮：trigger 给按钮样子和内容（比如 Pill、Chip 那样的），build 加菜单项。
// 菜单开着没有，由它自己记。
func MenuButton(trigger func(t ui.Element), build func(m *Menu)) ui.Element {
	return MenuButtonOpen(ui.NewSignal(false), trigger, build)
}

// MenuButtonShortcut 让快捷键和点击打开同一个菜单。
func MenuButtonShortcut(mods ui.Modifiers, key ui.Key, trigger func(ui.Element), build func(*Menu)) ui.Element {
	open := ui.NewSignal(false)
	return MenuButtonOpen(open, func(button ui.Element) {
		trigger(button)
		if key != ui.KeyUnknown {
			button.KeyShortcuts(mods, key)
			ui.Shortcut(mods, key, func() { open.Set(true) })
		}
	}, build)
}

// MenuButtonOpen 允许外部打开菜单，例如同一个快捷键先显示所在面板，再打开其中的菜单。
func MenuButtonOpen(open *ui.Signal[bool], trigger func(ui.Element), build func(*Menu)) ui.Element {
	holder := ui.Box().Style(s.NoShrink(true))
	holder.Children(func() {
		parts := ui.MenuBase(open)
		trigger(parts.Trigger)
		parts.Popup(func(panel ui.Element) {
			menuPanel(panel)
			build(&Menu{parts: parts})
		}, ui.Placement{Offset: 6})
	})
	return holder
}

// Item 加一项，选择后菜单关闭并执行该元素的 OnClick。
func (m *Menu) Item(label string) ui.Element {
	return m.entry(Entry{Label: label}, m.parts.Item())
}

// Choice 加单选的一项：on 时右边打勾。选择时执行该元素的 OnClick。
func (m *Menu) Choice(label string, on bool) ui.Element {
	return m.entry(Entry{Label: label, On: on}, m.parts.RadioItem(ui.NewSignal(on), true))
}

// Pick 加单选的一项，前面是这一档的图标：on 时不打勾，图标和名字用主题蓝（每项都有图标的菜单用它，同手机版 MenuItem.check 为假）。
// 选择时执行该元素的 OnClick。
func (m *Menu) Pick(icon *ui.SVG, label string, on bool) ui.Element {
	return m.entry(Entry{Icon: icon, Label: label, tinted: on}, m.parts.RadioItem(ui.NewSignal(on), true))
}

// Separator 加一条分隔线。
func (m *Menu) Separator() {
	ui.Divider().Style(s.Margin(4, 10))
}

// Heading 加一组的小标题（「模式」「工具放行」这种）：小号灰字，和菜单项的字左对齐，点不了，键盘也不停在它上面。
func (m *Menu) Heading(text string) {
	ui.Text(text).Style(s.FontSize(SizeBodyXS), s.TextColor(Of().Secondary), s.Padding(6, 14, 2, 14), s.SingleLine(true))
}

// CheckEntry 是可勾选的一项：名字下面一行副文字（可以没有），On 时右边打勾，Disabled 时灰着点不了。
type CheckEntry struct {
	Label    string
	Hint     string
	On       bool
	Disabled bool
}

// Check 加可勾选的一项，选择时关闭菜单，并由 OnClick 更新设置。
// 样子同 Choice，名字下面多一行副文字；读屏看到的是勾选框菜单项。
func (m *Menu) Check(e CheckEntry) ui.Element {
	k := Of()
	it := m.styleItem(m.parts.CheckItem(ui.NewSignal(e.On)).Disabled(e.Disabled).Label(e.Label).Style(s.Padding(5, 10)))
	it.Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2), s.MinWidth(0)).Children(func() {
			ui.Text(e.Label).Style(s.FontSize(SizeBodyM), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			if e.Hint != "" {
				ui.Text(e.Hint).Style(s.FontSize(SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			}
		})
		if e.On {
			ui.Icon(IconOK).Style(s.Width(16), s.Height(16), s.TextColor(k.Primary), s.NoShrink(true))
		}
	})
	return it
}

// Toggle 加一项开关（思考强度菜单里的 Ultracode 这种）：样子同 Add 带图标的一项，开没开只看调用方给的图标，名字后面不打勾，
// 免得和同一个菜单里单选的勾混在一起；读屏看到的是勾选框菜单项，on 是勾着。选择时关闭菜单，并由 OnClick 更新设置。
func (m *Menu) Toggle(icon *ui.SVG, label string, on bool) ui.Element {
	return m.entry(Entry{Icon: icon, Label: label}, m.parts.CheckItem(ui.NewSignal(on)))
}

// Entry 是菜单的一项：前面的图标（可以没有）、名字和右侧快捷键提示（可以没有）；On 时右侧打勾（用于表示已配置/已启用项），Disabled 时灰着点不了，Danger 时红字（删除这类）。
type Entry struct {
	Icon     *ui.SVG
	Label    string
	Shortcut string
	On       bool
	Disabled bool
	Danger   bool
	tinted   bool // 图标和名字用主题蓝，见 Pick
}

// Add 加一项，选择时执行该元素的 OnClick。
func (m *Menu) Add(e Entry) ui.Element {
	it := m.parts.Item().Disabled(e.Disabled)
	if e.On {
		it.Checked(true)
	}
	return m.entry(e, it)
}

type disabledGuardedSurface struct {
	surface Surface
}

func (g disabledGuardedSurface) PaintMaterial(p *ui.Painter, box ui.Rect, r [4]float32) {
	if !p.Disabled() {
		g.surface.PaintMaterial(p, box, r)
	}
}

func (g disabledGuardedSurface) AttachMaterial(el ui.Element) ui.Material {
	if attached, ok := g.surface.AttachMaterial(el).(Surface); ok {
		g.surface = attached
	}
	return g
}

func (m *Menu) styleItem(it ui.Element) ui.Element {
	it.Style(s.MinHeight(30), s.Margin(0, 4), s.Gap(10), s.Align(s.Center), PointerCursor())
	// 指针和键盘都会把焦点移到当前菜单项；禁用态在绘制材质时拦截悬停/焦点底色，保证构造传参和链式 .Disabled(...) 一致。
	fill := disabledGuardedSurface{surface: Surface{Shape: ShapePopup.Inner(4), Fill: Of().Hover}}
	ui.Watch(it.Focused, func(on, _ bool) {
		if on {
			it.Material(fill)
		} else {
			it.Material(nil)
		}
	})
	return it
}

func (m *Menu) entry(e Entry, it ui.Element) ui.Element {
	k := Of()
	m.styleItem(it.Label(e.Label).Style(s.Padding(5, 10)))
	color := k.Text
	switch {
	case e.Danger:
		color = k.Error
	case e.tinted:
		color = k.PrimaryText
	}
	it.Children(func() {
		if e.Icon != nil {
			ui.Icon(e.Icon).Style(s.Width(16), s.Height(16), s.TextColor(color), s.NoShrink(true))
		}
		RowLabel(e.Label, SizeBodyM, color)
		if e.Shortcut != "" {
			ui.Text(e.Shortcut).Style(s.FontSize(SizeBodyXS), s.TextColor(k.Tertiary), s.SingleLine(true), s.NoShrink(true))
		}
		if e.On {
			ui.Icon(IconOK).Style(s.Width(16), s.Height(16), s.TextColor(k.Primary), s.NoShrink(true))
		}
	})
	return it
}

func menuPanel(panel ui.Element) ui.Element {
	k := Of()
	return Shadow(Surface{Shape: ShapePopup, Fill: k.PopupGlass, Edge: k.PopupEdge}.Paint(panel).Style(s.MaxWidth(280), s.Overflow(s.Clip), s.Padding(4, 0)), k)
}

// Sub 加一项点开二级菜单的（「更多模型」这类，同手机版的 DropdownItem 带 children）：鼠标移上去、点它或按右键打开，右边一个箭头；
// hint 不空时写在名字右边（比如二级菜单里选中的那项）。build 加二级菜单的项，用的是同一个 Menu。
func (m *Menu) Sub(label, hint string, build func(m *Menu)) {
	k := Of()
	sub := m.parts.Submenu()
	it := m.styleItem(sub.Trigger.Label(label).Style(s.Padding(5, 6, 5, 10)))
	it.Children(func() {
		RowLabel(label, SizeBodyM, k.Text)
		if hint != "" {
			ui.Text(hint).Style(s.FontSize(SizeBodyS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
		}
		ui.Icon(IconForward).Style(s.Width(14), s.Height(14), s.TextColor(k.Secondary), s.NoShrink(true))
	})
	sub.Popup(func(panel ui.Element) {
		menuPanel(panel)
		build(&Menu{parts: sub})
	}, ui.Placement{Side: ui.SideRight, Offset: 4})
}
