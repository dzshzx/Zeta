package widget

import (
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// 按钮是胶囊（照 ChatGPT）：主按钮黑底白字（深色里白底黑字），次按钮透明底一圈细边，危险操作红底白字。尺寸是桌面的：大的最少 32 高、字 14 Medium，
// 小的最少 28 高、字 13 Medium；鼠标点，不按手指的触控尺寸放大。不能点时整个变淡。

// ButtonOption 配置按钮的可选尺寸参数，消除各业务页对按钮链式覆写 .MinHeight 的散装写法。
type ButtonOption func(*buttonConfig)

type buttonConfig struct {
	minHeight float32
}

// ButtonHeight 显式指定按钮最小高度（常用 ControlSM / ControlMD / ControlLG）。
func ButtonHeight(h float32) ButtonOption {
	return func(cfg *buttonConfig) { cfg.minHeight = h }
}

// PrimaryButton 是大号主按钮（对话框、确认卡的推荐操作）。
func PrimaryButton(c *ui.Context, label string, opts ...ButtonOption) ui.Element {
	return button(c, label, kindPrimary, true, opts...)
}

// SmallPrimaryButton 是小号主按钮（行里的「添加」「保存」这类）。
func SmallPrimaryButton(c *ui.Context, label string, opts ...ButtonOption) ui.Element {
	return button(c, label, kindPrimary, false, opts...)
}

// SmallButton 是小号次按钮。
func SmallButton(c *ui.Context, label string, opts ...ButtonOption) ui.Element {
	return button(c, label, kindPlain, false, opts...)
}

// SmallDangerButton 是小号的危险操作按钮：红字细边。
func SmallDangerButton(c *ui.Context, label string, opts ...ButtonOption) ui.Element {
	return button(c, label, kindDanger, false, opts...)
}

type buttonKind int

const (
	kindPlain buttonKind = iota
	kindPrimary
	kindDanger
	kindDialogDanger // 对话框里的危险操作
)

// DialogButton 是对话框底下的按钮：Recommend 是主按钮，Destructive 是红底白字，Plain 是细边的次按钮。
func DialogButton(c *ui.Context, label string, style Style) ui.Element {
	switch style {
	case Recommend:
		return button(c, label, kindPrimary, true)
	case Destructive:
		return button(c, label, kindDialogDanger, true)
	}
	return button(c, label, kindPlain, true)
}

func button(c *ui.Context, label string, kind buttonKind, large bool, opts ...ButtonOption) ui.Element {
	k := Of(c)
	var cfg buttonConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	// 不能点时 mygo 在画的时候把整个按钮调到一半不透明（disabled 透明度 0.5）：调用方往往是建好按钮以后才设
	// Disabled，这里建按钮时还看不出来
	b := ui.ButtonBase(c).Label(label).Radius(RadiusPill).Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).Shrink(0)
	size := float32(SizeBodyS)
	if large {
		minH := ControlMD
		if cfg.minHeight > 0 {
			minH = cfg.minHeight
		}
		b.MinWidth(72).MinHeight(minH).Padding(5, 16)
		size = SizeBodyM
	} else {
		minH := ControlSM
		if cfg.minHeight > 0 {
			minH = cfg.minHeight
		}
		b.MinWidth(48).MinHeight(minH).Padding(4, 12)
	}
	// 照 ChatGPT：主按钮实心（浅色黑底、深色白底），危险操作红底白字，别的透明底、一圈细边（危险的小按钮是红字细边）
	fill, text, edge := k.Button, k.Text, k.Divider
	mixTarget := k.Text
	switch {
	case kind == kindPrimary:
		fill, text, edge = k.Primary, k.OnPrimary, ui.Color{}
		mixTarget = k.OnPrimary
	case kind == kindDialogDanger, kind == kindDanger && large:
		fill, text, edge = k.DangerFill, k.OnDanger, ui.Color{}
		mixTarget = k.Mask
	case kind == kindDanger:
		text = k.Error
	}
	if !b.IsDisabled() {
		switch {
		case b.Pressed():
			fill = fill.Mix(mixTarget, 0.14)
		case b.Hovered():
			fill = fill.Mix(mixTarget, 0.08)
		}
	}
	b.Background(fill)
	if edge.A > 0 {
		b.Border(1, edge)
	}
	b.Children(func() { ui.Text(c, label).FontSize(size).FontWeight(Medium).TextColor(text).SingleLine() })
	return b
}

// TextColor 换按钮上字的颜色（比如危险操作用 Error）：对 button 返回的元素调。
// mygo 的文字颜色会传给子元素，这里只是写明用法。
func TextColor(b ui.Element, color ui.Color) ui.Element { return b.TextColor(color) }

// Control* 是常用交互控件的三档标准高度（DIP）：小号按钮、常规按钮/图标键、单行输入框/导航行。
const (
	ControlSM float32 = 28
	ControlMD float32 = 32
	ControlLG float32 = 34
)

// IconButton 是工具栏上的图标按钮（新对话、返回、侧栏开关这类）：32 的方块、8 的圆角，平时没有底色，悬停、按下时
// 淡淡一层；图标 18、正文色。label 是读屏名字和悬停提示（有快捷键时写在提示里）。
func IconButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return iconButtonTinted(c, icon, label, false, ui.Color{}, 0)
}

// IconButtonTip 同 IconButton，额外抬高提示气泡 extraGap DIP，避免位于卡片或底栏顶部内缩区域的提示压住边框线。
func IconButtonTip(c *ui.Context, icon *ui.SVG, label string, extraGap float32) ui.Element {
	return iconButtonTinted(c, icon, label, false, ui.Color{}, extraGap)
}

// IconButtonOf 把 IconButton 的样式套在已有触发器 b（如 MenuButton 的触发器）上。
func IconButtonOf(c *ui.Context, b ui.Element, icon *ui.SVG, label string) ui.Element {
	return tintedIconButton(c, b, icon, label, ControlMD, RadiusControl, 18, Of(c).Text, false, ui.Color{}, 0)
}

// ToggleIconButton 是工具栏上的开关图标按钮（例如自动折行）：active 时图标用主题色并带浅主题色底。
func ToggleIconButton(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	return iconButtonTinted(c, icon, label, active, Of(c).Primary, 0)
}

// CopyButton 是小号胶囊复制按钮：点击复制 text，并在 1.5 秒内显示对勾与「已复制」反馈。
func CopyButton(c *ui.Context, copiedAt *time.Time, label, text string, enabled bool) ui.Element {
	return copyButton(c, copiedAt, label, func() string { return text }, enabled, func(b ui.Element, icon *ui.SVG, shown string, copied bool) ui.Element {
		return smallCopyButton(c, b, icon, shown, copied)
	})
}

func smallCopyButton(c *ui.Context, b ui.Element, icon *ui.SVG, shown string, copied bool) ui.Element {
	k := Of(c)
	b.Label(shown).Radius(RadiusPill).MinWidth(48).MinHeight(ControlSM).Padding(4, 12).Gap(6).
		Justify(ui.Center).AlignItems(ui.Center).Shrink(0)
	fill := k.Button
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = fill.Mix(k.Text, 0.14)
		case b.Hovered():
			fill = fill.Mix(k.Text, 0.08)
		}
	}
	b.Background(fill).Border(1, k.Divider)
	b.Children(func() {
		if copied {
			ui.Icon(c, icon).Size(14, 14).TextColor(k.Primary).Shrink(0)
		}
		ui.Text(c, shown).FontSize(SizeBodyS).FontWeight(Medium).TextColor(k.Text).SingleLine()
	})
	return b
}

// CopyIconButton 是工具栏上的复制图标按钮：点完在 1.5 秒内换成主题色对勾。
func CopyIconButton(c *ui.Context, copiedAt *time.Time, label, text string, enabled bool) ui.Element {
	return copyButton(c, copiedAt, label, func() string { return text }, enabled, func(b ui.Element, icon *ui.SVG, shown string, copied bool) ui.Element {
		return tintedIconButton(c, b, icon, shown, ControlMD, RadiusControl, 18, Of(c).Text, copied, Of(c).Primary, 0)
	})
}

// FlatCopyButton 是平的圆形复制按钮（代码块顶栏）：点完在 1.5 秒内换成主题色对勾；仅在点击时调 getText 取待复制文本。
func FlatCopyButton(c *ui.Context, copiedAt *time.Time, label string, getText func() string, size, iconSize float32, enabled bool) ui.Element {
	return copyButton(c, copiedAt, label, getText, enabled, func(b ui.Element, icon *ui.SVG, shown string, copied bool) ui.Element {
		k := Of(c)
		return tintedIconButton(c, b, icon, shown, size, size/2, iconSize, k.Secondary, copied, k.Primary, 0)
	})
}

const copiedFeedback = 1500 * time.Millisecond

func copyButton(c *ui.Context, copiedAt *time.Time, label string, getText func() string, enabled bool, build func(ui.Element, *ui.SVG, string, bool) ui.Element) ui.Element {
	var rem time.Duration
	if !copiedAt.IsZero() {
		rem = copiedFeedback - c.Now().Sub(*copiedAt)
	}
	copied := rem > 0
	icon, shown := IconCopy, label
	if copied {
		icon, shown = IconOK, locales.CommonCopied()
	}
	b := build(ui.ButtonBase(c).Disabled(!enabled), icon, shown, copied)
	if b.Clicked() {
		c.Services().WriteClipboard(getText())
		*copiedAt = c.Now()
		rem = copiedFeedback
	}
	if rem > 0 {
		c.After(rem)
	}
	return b
}

func iconButtonTinted(c *ui.Context, icon *ui.SVG, label string, active bool, tint ui.Color, tipOffset float32) ui.Element {
	return tintedIconButton(c, ui.ButtonBase(c), icon, label, ControlMD, RadiusControl, 18, Of(c).Text, active, tint, tipOffset)
}

func tintedIconButton(c *ui.Context, b ui.Element, icon *ui.SVG, label string, size, radius, iconSize float32, baseInk ui.Color, active bool, tint ui.Color, tipOffset float32) ui.Element {
	k := Of(c)
	ink := baseInk
	var fill ui.Color
	if active && tint != (ui.Color{}) {
		ink, fill = tint, tint.Alpha(chipTint(k))
	}
	b.Size(size, size).Justify(ui.Center).AlignItems(ui.Center).Label(label).Shrink(0)
	Tooltip(c, b, label, tipOffset)
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = k.Press
		case b.Hovered():
			if active && tint != (ui.Color{}) {
				fill = fill.Mix(k.Text, 0.06)
			} else {
				fill = k.Hover
			}
		}
	}
	if radius >= size/2 {
		b.Radius(size / 2)
		if fill.A > 0 {
			b.Background(fill)
		}
	} else {
		Surface{Shape: Rounded(radius), Fill: fill}.Paint(b)
	}
	b.Children(func() { ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(ink) })
	return b
}

// Chip 给按钮 b（ButtonBase，或菜单的触发器）输入栏小圆钮的样子和图标（28 的圆，图标 16）。
// tint 不是零值时图标用它、底是它的淡色（权限模式的盾牌）。
func Chip(c *ui.Context, b ui.Element, icon *ui.SVG, label string, tint ui.Color) ui.Element {
	k := Of(c)
	fill, ink := k.Chip, k.Secondary
	if tint != (ui.Color{}) {
		fill, ink = tint.Alpha(chipTint(k)), tint
	}
	b.Size(ControlSM, ControlSM).Radius(ControlSM / 2).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label).
		Shrink(0)
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = fill.Mix(k.Text, 0.12)
		case b.Hovered():
			fill = fill.Mix(k.Text, 0.06)
		}
	}
	b.Background(fill)
	b.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(ink) })
	return b
}

func chipTint(k *Colors) float32 {
	if k.Dark {
		return 0.25
	}
	return 0.15
}

// Flat* 是 FlatButton、FlatToggleButton 与 FlatCopyButton 的两档标准尺寸。
const (
	FlatSM     float32 = 24
	FlatIconSM float32 = 14
	FlatMD     float32 = 32
	FlatIconMD float32 = 16
)

// FlatButton 是平的圆形图标按钮（消息下面的复制这类，FlatIconButton）：size 的圆，没有底色，悬停时淡淡一层；
// 图标 icon 大小 iconSize、次要文字色。
func FlatButton(c *ui.Context, icon *ui.SVG, label string, size, iconSize float32) ui.Element {
	return FlatButtonOf(c, ui.ButtonBase(c), icon, label, size, iconSize)
}

// FlatButtonTip 同 FlatButton，额外抬高提示气泡 extraGap DIP，避免位于卡片或浮条顶部时气泡压住上边框。
func FlatButtonTip(c *ui.Context, icon *ui.SVG, label string, size, iconSize, extraGap float32) ui.Element {
	return tintedIconButton(c, ui.ButtonBase(c), icon, label, size, size/2, iconSize, Of(c).Secondary, false, ui.Color{}, extraGap)
}

// FlatToggleButton 是平的圆形开关按钮（代码块顶栏折行开关）：active 时图标用主题色并带浅主题色圆底。
func FlatToggleButton(c *ui.Context, icon *ui.SVG, label string, size, iconSize float32, active bool) ui.Element {
	k := Of(c)
	return tintedIconButton(c, ui.ButtonBase(c), icon, label, size, size/2, iconSize, k.Secondary, active, k.Primary, 0)
}

// FlatButtonOf 给按钮 b（ButtonBase，或菜单的触发器）FlatButton 的样子和图标。
func FlatButtonOf(c *ui.Context, b ui.Element, icon *ui.SVG, label string, size, iconSize float32) ui.Element {
	return tintedIconButton(c, b, icon, label, size, size/2, iconSize, Of(c).Secondary, false, ui.Color{}, 0)
}

// SendButton 是输入栏右下的发送键（照 ChatGPT）：36 的圆，能发时黑底白箭头（深色里白底黑箭头），不能发时浅灰底。
func SendButton(c *ui.Context, label string, ready bool) ui.Element {
	k := Of(c)
	fill, ink := k.Primary, k.OnPrimary
	if !ready {
		fill = k.Quaternary
	}
	b := ui.ButtonBase(c).Size(36, 36).Radius(18).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label).
		Shrink(0).Disabled(!ready).DimDisabled(false)
	if ready {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = fill.Mix(k.OnPrimary, 0.18)
		case b.Hovered():
			fill = fill.Mix(k.OnPrimary, 0.12)
		}
	}
	b.Background(fill)
	b.Children(func() { ui.Icon(c, IconArrowUp).Size(18, 18).TextColor(ink) })
	return b
}

// StopButton 是回答中的停止键：36 的圆，主按钮色底，里面一个小方块（同 ChatGPT）。
func StopButton(c *ui.Context, label string) ui.Element {
	k := Of(c)
	fill := k.Primary
	b := ui.ButtonBase(c).Size(36, 36).Radius(18).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label).
		Shrink(0)
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = fill.Mix(k.OnPrimary, 0.18)
		case b.Hovered():
			fill = fill.Mix(k.OnPrimary, 0.12)
		}
	}
	b.Background(fill)
	b.Children(func() { ui.Icon(c, IconStop).Size(12, 12).TextColor(k.OnPrimary) })
	return b
}

// Pill 是带下拉箭头的轻量触发器（侧栏设备切换、断开页主机切换）：平时透明底、悬停淡灰，8 圆角，左内边距对齐侧栏行。
func Pill(c *ui.Context, trigger ui.Element, icon *ui.SVG, label string) {
	k := Of(c)
	trigger.Label(label).Height(ControlMD).Padding(0, 10).Gap(8).AlignItems(ui.Center)
	Surface{Shape: ShapeControl}.PaintInteractive(c, trigger)
	trigger.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(16, 16).TextColor(k.Secondary).Shrink(0)
		}
		ui.Text(c, label).FontSize(SizeBodyM).FontWeight(Medium).TextColor(k.Text).SingleLine().Ellipsis("…").Shrink(1).
			MaxWidth(180)
		ui.Icon(c, IconChevronDown).Size(14, 14).TextColor(k.Secondary).Shrink(0)
	})
}

// Switch 是开关：40×20 的轨道（Windows 开关的大小），14 的白色滑块离边 3；开着蓝色，关着灰色。
func Switch(c *ui.Context, on *bool) ui.Element {
	k := Of(c)
	s := ui.SwitchBase(c, on).Size(40, 20).Radius(10).Shrink(0)
	track := k.Track
	if *on {
		track = k.Primary
	}
	if !s.IsDisabled() {
		s.Cursor(ui.CursorPointer)
		switch {
		case s.Pressed():
			if *on {
				track = track.Mix(k.OnPrimary, 0.18)
			} else {
				track = track.Mix(k.Text, 0.14)
			}
		case s.Hovered():
			if *on {
				track = track.Mix(k.OnPrimary, 0.1)
			} else {
				track = track.Mix(k.Text, 0.08)
			}
		}
	}
	s.Background(track)
	x := s.AnimateTo("thumb", map[bool]float32{false: 3, true: 23}[*on], ui.Smooth)
	s.Children(func() {
		ControlShadow(ui.Box(c).Absolute().Top(3).Left(x).Size(14, 14).Radius(7).Background(k.OnPrimary), k)
	})
	return s
}

// Input 是一行输入框：白底（深色是卡片底）、8 的圆角、一圈细边，有焦点时边变主题色；字 14，34 高。
// 占位、读屏名字、提交照 mygo 的写法接着调。
func Input(c *ui.Context, value *string) ui.Element {
	return field(c, ui.TextInputBase(c, value))
}

// field 给输入框 in 一行输入框的样子（Input、LineInput 共用）。
func field(c *ui.Context, in ui.Element) ui.Element {
	k := Of(c)
	edge := k.Divider
	if in.Focused() {
		edge = k.Primary
	}
	in.Padding(7, 10).MinHeight(ControlLG).FontSize(SizeBodyM).PlaceholderColor(k.Tertiary).FocusRing(false)
	return Surface{Shape: ShapeControl, Fill: k.Card, Edge: edge}.Paint(in)
}

// Ring 给按钮 b 画成 28 的圆环（输入栏右边的上下文用量，UsageControls.kt）：灰色的圈上，fraction（0 到 1）那么长一段
// 是 color 色，从正上方顺时针走。
func Ring(c *ui.Context, b ui.Element, label string, fraction float32, color ui.Color) ui.Element {
	k := Of(c)
	b.Size(ControlSM, ControlSM).Radius(ControlSM / 2).Label(label).Tooltip(label).Shrink(0).Justify(ui.Center).
		AlignItems(ui.Center)
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			b.Background(k.Press)
		case b.Hovered():
			b.Background(k.Hover)
		}
	}
	b.Children(func() { RingArc(c, 18, fraction, color) })
	return b
}

// RingArc 是直径 size、线宽 2.2 的圆环：灰色的圈上，fraction（0 到 1）那么长一段是 color 色，从正上方顺时针走。
func RingArc(c *ui.Context, size, fraction float32, color ui.Color) ui.Element {
	k := Of(c)
	ring := ui.Box(c).Size(size, size).Radius(size/2).Border(2.2, k.Track)
	if f := max(0, min(1, fraction)); f > 0 {
		ring.BorderConicGradient(ui.ConicGradient{Stops: []ui.GradientStop{
			{Color: color, At: 0}, {Color: color, At: f}, {Color: k.Track, At: f}, {Color: k.Track, At: 1},
		}})
	}
	return ring
}

// Dropdown 给菜单的触发器 trigger 设置成下拉框的样子（Windows 的 ComboBox）：一圈细边、6 的圆角，值 13 正文色，
// 右边一个向下的箭头。
func Dropdown(c *ui.Context, trigger ui.Element, value string) {
	k := Of(c)
	trigger.Label(value).Gap(6).AlignItems(ui.Center).Padding(4, 8, 4, 10).MinHeight(30)
	Surface{Shape: ShapeCompact, Edge: k.Divider}.PaintInteractive(c, trigger)
	trigger.Children(func() {
		ui.Text(c, value).FontSize(SizeBodyS).TextColor(k.Text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		ui.Icon(c, IconChevronDown).Size(14, 14).TextColor(k.Secondary).Shrink(0)
	})
}

// TextArea 是多行的输入框：样子同 Input，最少 minLines 行、最多 maxLines 行，多了在里面滚动。
func TextArea(c *ui.Context, value *string, minLines, maxLines int) ui.Element {
	return field(c, ui.TextAreaBase(c, value).Lines(minLines, maxLines))
}

// LineInput 是对话框、表单里的输入框：样子同 Input，占满一行。lines 大于 1 时是多行，最多 lines 行。
func LineInput(c *ui.Context, value *string, lines int) ui.Element {
	if lines > 1 {
		return TextArea(c, value, 1, lines).FillWidth()
	}
	return field(c, ui.TextInputBase(c, value)).FillWidth()
}

// SearchField 是侧栏顶上的搜索框：34 高、8 的圆角，左内边距 10 DIP 与图标尺寸对齐 NavItem，左边放大镜，有字时右边是清除键。
// label 是占位字和读屏名字。返回输入框。
func SearchField(c *ui.Context, value *string, label string) ui.Element {
	k := Of(c)
	var in ui.Element
	var edge ui.Color
	box := ui.Row(c).Height(ControlLG).Grow(1).MinWidth(0).Padding(0, 5, 0, 10).Gap(10).AlignItems(ui.Center)
	box.Children(func() {
		ui.Icon(c, IconSearch).Size(18, 18).TextColor(k.Secondary).Shrink(0)
		in = ui.TextInputBase(c, value).Grow(1).MinWidth(0).FontSize(SizeBodyM).Placeholder(label).Label(label).
			PlaceholderColor(k.Tertiary).TextColor(k.Text).FocusRing(false)
		if in.Focused() {
			edge = k.Primary
		}
		if *value != "" {
			tintedIconButton(c, ui.ButtonBase(c), IconClose, locales.WidgetClear(), FlatSM, RadiusMicro, 12, k.Secondary, false, ui.Color{}, 6).
				OnClick(func() { *value = "" })
		}
	})
	Surface{Shape: ShapeControl, Fill: k.Chip, Edge: edge}.Paint(box)
	return in
}

// ToolPill 给菜单的触发器 trigger 设置输入栏底下那排文字胶囊的样子（照 ChatGPT、Codex 客户端输入栏下面的
// 权限、模型按钮）：30 高、平时没有底色，悬停时淡淡一层；图标 16（可以没有）、字 13、后面一个小箭头，都是次要文字色，
// tint 不是零值时图标和字用它（完全放行的红色这类）。label 也是读屏名字和悬停提示。
func ToolPill(c *ui.Context, trigger ui.Element, icon *ui.SVG, label string, tint ui.Color) {
	k := Of(c)
	ink := k.Secondary
	if tint != (ui.Color{}) {
		ink = tint
	}
	trigger.Label(label).Tooltip(label).Height(30).Radius(RadiusPill).Padding(0, 8, 0, 10).Gap(5).AlignItems(ui.Center).
		Shrink(0)
	if !trigger.IsDisabled() {
		trigger.Cursor(ui.CursorPointer)
		switch {
		case trigger.Pressed():
			trigger.Background(k.Press)
		case trigger.Hovered():
			trigger.Background(k.Hover)
		}
	}
	trigger.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(16, 16).TextColor(ink).Shrink(0)
		}
		ui.Text(c, label).FontSize(SizeBodyS).TextColor(ink).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).MaxWidth(200)
		ui.Icon(c, IconChevronDown).Size(12, 12).TextColor(ink).Shrink(0)
	})
}

// Segmented 是几段里选一段的切换（预览 / 编辑这类）：淡灰的槽，选中的一段白底（深色里是浅一档的灰）带一点阴影，字 13；
// key 是不随语言变的元素名，name 是读屏名字。
// 返回这一帧换没换。
func Segmented(c *ui.Context, key, name string, selected *int, labels ...string) bool {
	k := Of(c)
	parts := ui.SegmentedBase(c.Key(key), selected, len(labels))
	track := Surface{Shape: ShapeControl, Fill: k.Chip}.Paint(parts.Track).Label(name).Padding(2).Gap(2).AlignItems(ui.Stretch)
	selectedFill := k.Card
	if k.Dark {
		selectedFill = k.Button
	}
	track.Children(func() {
		for i, label := range labels {
			s := parts.Segment(i).Label(label).MinHeight(ControlSM-4).Padding(3, 12).Justify(ui.Center).AlignItems(ui.Center)
			color := k.Secondary
			if !s.IsDisabled() {
				s.Cursor(ui.CursorPointer)
			}
			var fill ui.Color
			if i == *selected {
				fill = selectedFill
				ControlShadow(s, k)
				color = k.Text
			} else if !s.IsDisabled() && s.Hovered() {
				color = k.Text
			}
			Surface{Shape: ShapeCompact, Fill: fill}.Paint(s)
			s.Children(func() { ui.Text(c, label).FontSize(SizeBodyS).FontWeight(Medium).TextColor(color).SingleLine() })
		}
	})
	return track.Changed()
}

// TabItem 是下划线选项卡的一页：标签与可选角标计数（≤0 不显示）。
type TabItem struct {
	Key   string
	Label string
	Count int
}

// TabBar 画统一的下划线选项卡条（看板、多页子视图共用）：底部分隔线 + 激活项 2px 主色下划线。
func TabBar(c *ui.Context, active int, items []TabItem, onSelect func(int)) {
	k := Of(c)
	ui.Row(c).FillWidth().Padding(0, 20).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(k.Divider).Shrink(0).Children(func() {
		for i, item := range items {
			selected := i == active
			key := item.Key
			if key == "" {
				key = item.Label
			}
			ink := k.Secondary
			weight := 0
			if selected {
				ink = k.Text
				weight = Medium
			}
			b := ui.ButtonBase(c.Key("tab/"+key)).Label(item.Label).Padding(10, 12).Gap(6).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Shrink(0)
			if selected {
				b.BorderWidth(0, 0, 2, 0).BorderColor(k.Primary)
			} else if b.Hovered() {
				ink = k.Text
			}
			b.Children(func() {
				ui.Text(c, item.Label).FontSize(SizeBodyS).FontWeight(weight).TextColor(ink).SingleLine()
				if item.Count > 0 {
					ui.Box(c).MinWidth(18).Height(18).Padding(0, 5).Radius(RadiusPill).Background(k.Chip).
						Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(c, itoa(item.Count)).FontSize(SizeBodyXS).FontWeight(Medium).FontFeatures("tnum").
							TextColor(k.Secondary).SingleLine()
					})
				}
			})
			idx := i
			b.OnClick(func() {
				if onSelect != nil {
					onSelect(idx)
				}
			})
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
