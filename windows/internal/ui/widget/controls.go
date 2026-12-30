package widget

import (
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 按钮是胶囊（照 ChatGPT）：主按钮黑底白字（深色里白底黑字），次按钮透明底一圈细边，危险操作红底白字。尺寸是桌面的：大的最少 32 高、字 14，
// 小的最少 28 高、字 13；鼠标点，不按手指的触控尺寸放大。不能点时整个变淡。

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
func PrimaryButton(label string, opts ...ButtonOption) ui.Element {
	return button(label, kindPrimary, true, opts...)
}

// SmallPrimaryButton 是小号主按钮（行里的「添加」「保存」这类）。
func SmallPrimaryButton(label string, opts ...ButtonOption) ui.Element {
	return button(label, kindPrimary, false, opts...)
}

// SmallButton 是小号次按钮。
func SmallButton(label string, opts ...ButtonOption) ui.Element {
	return button(label, kindPlain, false, opts...)
}

// SmallDangerButton 是小号的危险操作按钮：红字细边。
func SmallDangerButton(label string, opts ...ButtonOption) ui.Element {
	return button(label, kindDanger, false, opts...)
}

type buttonKind int

const (
	kindPlain buttonKind = iota
	kindPrimary
	kindDanger
	kindDialogDanger  // 对话框里的危险操作（实心红底白字）
	kindDialogCaution // 对话框里的轻量否定操作（红字淡红边）
)

// DialogButton 是对话框底下的按钮：Recommend 是主按钮，Destructive 是红底白字，DangerOutline 是红字淡红边，Plain 是细边的次按钮。
func DialogButton(label string, style Style) ui.Element {
	kind := kindPlain
	switch style {
	case Recommend:
		kind = kindPrimary
	case Destructive:
		kind = kindDialogDanger
	case DangerOutline:
		kind = kindDialogCaution
	}
	c := ui.Current()
	return button(label, kind, true).Style(s.When(func() bool { return c.Size().Get().Width < DialogWidth }, s.MinWidth(48), s.PaddingX(8)))
}

func button(label string, kind buttonKind, large bool, opts ...ButtonOption) ui.Element {
	k := Of()
	var cfg buttonConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	// 禁用态关闭 mygo 默认的 0.5 扁平透明叠底（避免实心黑/白主按钮混成浊中灰配低对比度浅字），
	// 统一使用显式 DisabledFill + DisabledText 色阶，兼顾柔和禁用感与清晰可读性。
	b := ui.ButtonBase().Label(label).DimDisabled(false).Style(s.Radius(RadiusPill), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
	size := float32(SizeBodyS)
	if large {
		minH := ControlMD
		if cfg.minHeight > 0 {
			minH = cfg.minHeight
		}
		b.Style(s.MinWidth(72), s.MinHeight(minH), s.Padding(0, 16))
		size = SizeBodyM
	} else {
		minH := ControlSM
		if cfg.minHeight > 0 {
			minH = cfg.minHeight
		}
		b.Style(s.MinWidth(48), s.MinHeight(minH), s.Padding(0, 12))
	}
	// 照 ChatGPT：主按钮实心（浅色黑底、深色白底），危险操作红底白字，别的透明底、一圈细边（危险的小按钮是红字淡红边）
	fill, text, edge := k.Button, k.Text, k.Divider
	mixTarget := k.Text
	switch {
	case kind == kindPrimary:
		fill, text, edge = k.Primary, k.OnPrimary, s.Color{}
		mixTarget = k.OnPrimary
	case kind == kindDialogDanger, kind == kindDanger && large:
		fill, text, edge = k.DangerFill, k.OnDanger, s.Color{}
		mixTarget = k.Mask
	case kind == kindDanger, kind == kindDialogCaution:
		text = k.Error
		edge = k.Error.Alpha(0.36)
	}
	b.Style(buttonFeedback(fill, fill.Mix(mixTarget, 0.08), fill.Mix(mixTarget, 0.14)), s.TextColor(text),
		s.Disabled(s.Background(k.DisabledFill), s.TextColor(k.DisabledText)))
	if edge.A > 0 {
		b.Style(s.BorderWidth(1), s.BorderColor(edge), s.Disabled(s.BorderColor(k.Divider)))
	}
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(size), s.FontWeight(s.Weight(WeightAction)), s.SingleLine(true))
	})
	return b
}

// TextColor 换按钮上字的颜色（比如危险操作用 Error）：对 button 返回的元素调。
// mygo 的文字颜色会传给子元素，这里只是写明用法。
func TextColor(b ui.Element, color s.Color) ui.Element {
	return b.Style(s.TextColor(color))
}

// Control* 是常用交互控件的三档标准高度（DIP）：小号按钮、常规按钮/图标键、单行输入框/导航行。
const (
	ControlSM float32 = 28
	ControlMD float32 = 32
	ControlLG float32 = 34
)

// IconButton 是工具栏上的图标按钮（新对话、返回、侧栏开关这类）：32 的方块、8 的圆角，平时没有底色，悬停、按下时
// 淡淡一层；图标 18、正文色。label 是读屏名字和悬停提示（有快捷键时写在提示里）。
func IconButton(icon *ui.SVG, label string) ui.Element {
	return iconButtonTinted(icon, label, false, s.Color{}, 0)
}

// IconButtonTip 同 IconButton，额外抬高提示气泡 extraGap DIP，避免位于卡片或底栏顶部内缩区域的提示压住边框线。
func IconButtonTip(icon *ui.SVG, label string, extraGap float32) ui.Element {
	return iconButtonTinted(icon, label, false, s.Color{}, extraGap)
}

// IconButtonOf 把 IconButton 的样式套在已有触发器 b（如 MenuButton 的触发器）上。
func IconButtonOf(b ui.Element, icon *ui.SVG, label string) ui.Element {
	return tintedIconButton(b, icon, label, ControlMD, RadiusControl, 18, Of().Text, false, s.Color{}, 0)
}

// ToggleIconButton 是工具栏上的开关图标按钮（例如自动折行）：active 时图标用主题色并带浅主题色底。
func ToggleIconButton(icon *ui.SVG, label string, active bool) ui.Element {
	return iconButtonTinted(icon, label, active, Of().Primary, 0)
}

// CopyButton 是小号胶囊复制按钮，复制后短暂显示对勾与「已复制」；禁用态由调用方通过 .Disabled(...) 传入。
func CopyButton(copiedAt *time.Time, label, text string) ui.Element {
	k := Of()
	b, copied := copyFeedback(copiedAt, func() { ui.Current().WriteClipboard(text) })
	shown := copyLabel(label, copied)
	b.Label(shown).DimDisabled(false).Style(s.Radius(RadiusPill), s.MinWidth(48), s.MinHeight(ControlSM), s.Padding(0, 12),
		s.Gap(6), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(k.Divider),
		buttonFeedback(k.Button, k.Button.Mix(k.Text, 0.08), k.Button.Mix(k.Text, 0.14)), s.TextColor(k.Text),
		s.Disabled(s.Background(k.DisabledFill), s.BorderColor(k.Divider), s.TextColor(k.DisabledText)))
	b.Children(func() {
		ui.Show(copied, func() {
			ui.Icon(IconOK).Style(s.Width(14), s.Height(14), s.TextColor(k.Primary), s.NoShrink(true))
		})
		ui.Text(shown).Style(s.FontSize(SizeBodyS), s.FontWeight(s.Weight(WeightAction)), s.SingleLine(true))
	})
	return b
}

// CopyIconButton 是工具栏上的复制图标按钮，复制后短暂换成对勾；禁用态由调用方通过 .Disabled(...) 传入。
func CopyIconButton(copiedAt *time.Time, label string, getText func() string) ui.Element {
	return copyIconButton(copiedAt, label, func() { ui.Current().WriteClipboard(getText()) }, ControlMD, RadiusControl, 18, Of().Text)
}

// FlatCopyButton 是圆形复制按钮，只在点击时读取要复制的文字；禁用态由调用方通过 .Disabled(...) 传入。
func FlatCopyButton(copiedAt *time.Time, label string, getText func() string, size FlatSize) ui.Element {
	return FlatCopyAction(copiedAt, label, func() { ui.Current().WriteClipboard(getText()) }, size)
}

// FlatCopyAction 支持一次写入多种剪贴板格式，反馈与文字复制一致；禁用态由调用方通过 .Disabled(...) 传入。
func FlatCopyAction(copiedAt *time.Time, label string, write func(), size FlatSize) ui.Element {
	return copyIconButton(copiedAt, label, write, size.Box, size.Box/2, size.Icon, Of().Secondary)
}

func copyIconButton(copiedAt *time.Time, label string, write func(), size, radius, iconSize float32, ink s.Color) ui.Element {
	k := Of()
	b, copied := copyFeedback(copiedAt, write)
	shown := copyLabel(label, copied)
	b.Label(shown).Tooltip(shown).Style(iconBox(size))
	fill := k.Primary.Alpha(chipTint(k))
	ui.Watch(copied.Get, func(active, _ bool) {
		base := s.Transparent
		if active {
			base = fill
		}
		iconSurface(b, size, radius, base)
	})
	b.Children(func() {
		ui.Icon(func() *ui.SVG {
			if copied.Get() {
				return IconOK
			}
			return IconCopy
		}).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(ink), s.When(copied, s.TextColor(k.Primary)))
	})
	return b
}

const copiedFeedback = 1500 * time.Millisecond

func copyLabel(label string, copied *ui.Signal[bool]) func() string {
	return func() string {
		if copied.Get() {
			return locales.CommonCopied()
		}
		return label
	}
}

func copyFeedback(copiedAt *time.Time, write func()) (ui.Element, *ui.Signal[bool]) {
	c := ui.Current()
	remaining := copiedFeedback - c.Now().Sub(*copiedAt)
	copied := ui.NewSignal(remaining > 0)
	var cancel func()
	resetAfter := func(d time.Duration) {
		if cancel != nil {
			cancel()
		}
		cancel = c.After(d, func() { copied.Set(false) })
	}
	if remaining > 0 {
		resetAfter(remaining)
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	b := ui.ButtonBase().OnClick(func() {
		write()
		*copiedAt = c.Now()
		copied.Set(true)
		resetAfter(copiedFeedback)
	})
	return b, copied
}

func iconButtonTinted(icon *ui.SVG, label string, active bool, tint s.Color, tipOffset float32) ui.Element {
	return tintedIconButton(ui.ButtonBase(), icon, label, ControlMD, RadiusControl, 18, Of().Text, active, tint, tipOffset)
}

func tintedIconButton(b ui.Element, icon *ui.SVG, label string, size, radius, iconSize float32, baseInk s.Color, active bool, tint s.Color, tipOffset float32) ui.Element {
	ink, fill := baseInk, s.Transparent
	if active && tint.IsSet() {
		ink, fill = tint, tint.Alpha(chipTint(Of()))
	}
	b.Style(iconBox(size)).Label(label)
	Tooltip(b, label, tipOffset)
	iconSurface(b, size, radius, fill)
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(ink))
	})
	return b
}

// buttonFeedback 返回带手型光标及悬停/按下/禁用反馈底色的样式；禁用时退回默认光标并固定底色 fill。
func buttonFeedback(fill, hover, press s.Color) s.Attr {
	return s.Of(s.Cursor(s.CursorPointer), s.Background(fill), s.Hover(s.Background(hover)), s.Pressed(s.Background(press)),
		s.Disabled(s.Cursor(s.CursorDefault), s.Background(fill)))
}

// RowFeedback 返回透明底列表行的悬停/按下/禁用反馈样式。
func RowFeedback(k *Colors) s.Attr {
	return buttonFeedback(s.Transparent, k.Hover, k.Press)
}

func iconBox(size float32) s.Attr {
	return s.Of(s.Width(size), s.Height(size), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
}

func iconSurface(b ui.Element, size, radius float32, fill s.Color) {
	k := Of()
	hover := k.Hover
	if fill.A != 0 {
		hover = fill.Mix(k.Text, 0.06)
	}
	if radius < size/2 {
		Surface{Shape: Rounded(radius), Fill: fill}.paintInteractive(b, hover)
		return
	}
	b.Style(s.Radius(size/2), buttonFeedback(fill, hover, k.Press))
}

func chipTint(k *Colors) float32 {
	if k.Dark {
		return 0.25
	}
	return 0.15
}

// FlatSize 把圆钮直径与图标边长配成一档，单位为 DIP。菜单触发器、开关和复制键使用同一套尺寸。
type FlatSize struct {
	Box, Icon float32
}

var (
	FlatSM      = FlatSize{24, 14}        // 行内操作
	FlatPanel   = FlatSize{26, 16}        // 工作区面板
	FlatToolbar = FlatSize{ControlSM, 16} // 工具栏
	FlatMD      = FlatSize{ControlMD, 16} // 消息操作与查找
)

// WithIcon 只补偿图形的视觉大小，不改变同排按钮的点击区域。
func (size FlatSize) WithIcon(icon float32) FlatSize {
	size.Icon = icon
	return size
}

// FlatButton 是平的圆形图标按钮，平时没有底色，悬停时淡淡一层。
func FlatButton(icon *ui.SVG, label string, size FlatSize) ui.Element {
	return FlatButtonOf(ui.ButtonBase(), icon, label, size)
}

// FlatButtonTip 额外抬高提示气泡，避免气泡压住浮条边框。
func FlatButtonTip(icon *ui.SVG, label string, size FlatSize, extraGap float32) ui.Element {
	return size.button(ui.ButtonBase(), icon, label, false, extraGap)
}

// FlatToggleButton 选中时使用主题色图标与浅色圆底。
func FlatToggleButton(icon *ui.SVG, label string, size FlatSize, active bool) ui.Element {
	return size.button(ui.ButtonBase(), icon, label, active, 0)
}

// FlatButtonOf 给已有按钮（如菜单触发器）套用圆形图标按钮样式。
func FlatButtonOf(b ui.Element, icon *ui.SVG, label string, size FlatSize) ui.Element {
	return size.button(b, icon, label, false, 0)
}

func (size FlatSize) button(b ui.Element, icon *ui.SVG, label string, active bool, tipOffset float32) ui.Element {
	k := Of()
	return tintedIconButton(b, icon, label, size.Box, size.Box/2, size.Icon, k.Secondary, active, k.Primary, tipOffset)
}

// SendButton 是输入栏右下的发送键（照 ChatGPT）：28 的圆，能发时黑底白箭头（深色里白底黑箭头），不能发时浅灰底；禁用态由调用方通过 .Disabled(...) 传入。
func SendButton(label string) ui.Element {
	return composerButton(IconArrowUp, 16, label, Of().Quaternary).DimDisabled(false)
}

// StopButton 是回答中的停止键，圆形底色与发送键相同。
func StopButton(label string) ui.Element {
	return composerButton(IconStop, 12, label, Of().Primary)
}

func composerButton(icon *ui.SVG, iconSize float32, label string, disabledFill s.Color) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Tooltip(label)
	b.Style(iconBox(BarButtonSize), s.Radius(RadiusPill),
		buttonFeedback(k.Primary, k.Primary.Mix(k.OnPrimary, 0.12), k.Primary.Mix(k.OnPrimary, 0.18)),
		s.Disabled(s.Background(disabledFill)))
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(k.OnPrimary))
	})
	return b
}

// Pill 是带下拉箭头的轻量触发器（侧栏设备切换、断开页主机切换）：平时透明底、悬停淡灰，8 圆角，左内边距对齐侧栏行。
func Pill(trigger ui.Element, icon *ui.SVG, label string) {
	k := Of()
	trigger.Label(label).Style(s.Height(ControlMD), s.Padding(0, 10), s.Gap(8), s.Align(s.Center))
	Surface{Shape: ShapeControl}.PaintInteractive(trigger)
	trigger.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(k.Secondary), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(SizeBodyM), s.FontWeight(s.Weight(WeightAction)), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MaxWidth(180))
		ui.Icon(IconChevronDown).Style(s.Width(14), s.Height(14), s.TextColor(k.Secondary), s.NoShrink(true))
	})
}

// Switch 是开关：40×20 的轨道（Windows 开关的大小），14 的白色滑块离边 3；开着蓝色，关着灰色。
func Switch(on *bool) ui.Element {
	value := modelSignal(on)
	return switchControl(value).OnChange(storeValue(value, on))
}

// SettingSwitch 提交切换请求，遇到等待确认或保存失败时仍显示实际值。
func SettingSwitch(read func() bool, set func(bool)) ui.Element {
	value := watchedSignal(read)
	return switchControl(value).OnChange(viewstate.Action(func() {
		set(value.Peek())
		value.Set(read())
	}))
}

func switchControl(value *ui.Signal[bool]) ui.Element {
	k := Of()
	sw := ui.SwitchBase(value)
	sw.Style(s.Width(40), s.Height(20), s.Radius(10), s.NoShrink(true), s.Dynamic(func() s.Attr {
		if value.Get() {
			return s.Of(buttonFeedback(k.Primary, k.Primary.Mix(k.OnPrimary, 0.10), k.Primary.Mix(k.OnPrimary, 0.18)), s.BorderWidth(0))
		}
		if k.Dark {
			return s.Of(buttonFeedback(k.Track, k.Track.Mix(k.Text, 0.08), k.Track.Mix(k.Text, 0.14)), s.BorderWidth(1), s.BorderColor(k.Edge))
		}
		return s.Of(buttonFeedback(k.Track, k.Track.Mix(k.Text, 0.08), k.Track.Mix(k.Text, 0.14)), s.BorderWidth(0))
	}))
	sw.Children(func() {
		x := ui.NewAnimated(0, ui.Smooth)
		if value.Peek() {
			x.Jump(20)
		}
		ui.Watch(value.Get, func(on, _ bool) {
			if on {
				x.Set(20)
			} else {
				x.Set(0)
			}
		})
		ControlShadow(ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Left(3), ui.LivePose(ui.AnimatedPose{X: x}),
			s.Width(14), s.Height(14), s.Radius(7), s.Dynamic(func() s.Attr {
				if value.Get() {
					return s.Background(k.OnPrimary)
				}
				return s.Background(k.ThumbOff)
			})), k)
	})
	return sw
}

// modelSignal 让原生控件读取表单字段，并跟随业务代码对该字段的修改。
func modelSignal[T comparable](field *T) *ui.Signal[T] {
	return watchedSignal(func() T { return *field })
}

func watchedSignal[T comparable](read func() T) *ui.Signal[T] {
	value := ui.NewSignal(read())
	ui.Watch(viewstate.Bind(read), func(next, _ T) { value.Set(next) })
	return value
}

// storeValue 在用户完成编辑时先写回字段，再通知依赖它的视图。
func storeValue[T comparable](value *ui.Signal[T], field *T) func() {
	return func() {
		*field = value.Peek()
		viewstate.Refresh()
	}
}

// Input 是一行输入框：白底（深色是卡片底）、8 的圆角、一圈细边，有焦点时边变主题色；字 14，34 高。
// 占位、读屏名字、提交照 mygo 的写法接着调。
func Input(value *string) *ui.TextInputElement {
	in := textInput(value)
	field(in.Element, 0)
	return in
}

func textInput(value *string) *ui.TextInputElement {
	sig := modelSignal(value)
	return ui.TextInputBase(sig).OnChange(storeValue(sig, value))
}

// field 给输入框 in 输入框的样子（Input、LineInput、TextArea 共用）。padY 是上下内边距：单行的传 0，
// 由 mygo 把那一行在 ControlLG 里竖直居中，高度不随字体行高变，与同一行里 ControlLG 高的按钮对齐
// （内边距加行高时，行距大的字体会把输入框撑高，旁边的按钮不跟着变）；多行的留出上下边距。
func field(in ui.Element, padY float32) {
	k := Of()
	in.Style(s.Padding(padY, 10), s.MinHeight(ControlLG), s.FontSize(SizeBodyM), s.PlaceholderColor(k.Tertiary), TextCursor()).FocusRing(false)
	Surface{Shape: ShapeControl, Fill: k.Card, Edge: k.Divider}.PaintFocused(in, in.Focused, k.Primary)
}

// RingArc 是直径 size、线宽 2.2 的圆环：灰色的圈上，fraction（0 到 1）那么长一段是 color 色，从正上方顺时针走。
func RingArc(size, fraction float32, color s.Color) ui.Element {
	k := Of()
	ring := ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.BorderWidth(2.2), s.BorderColor(k.Track))
	if f := max(0, min(1, fraction)); f > 0 {
		ring.Style(ui.BorderGradient(ui.ConicGradient{Stops: []ui.GradientStop{
			{Color: color, At: 0}, {Color: color, At: f}, {Color: k.Track, At: f}, {Color: k.Track, At: 1},
		}}))
	}
	return ring
}

// Dropdown 给菜单的触发器 trigger 设置成下拉框的样子（Windows 的 ComboBox）：浅/深色统一带按钮底色与清晰细边、6 的圆角，值 13 正文色，
// 右边一个向下的箭头。
func Dropdown(trigger ui.Element, value string) {
	k := Of()
	trigger.Label(value).Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 8, 0, 10), s.MinHeight(30))
	Surface{Shape: ShapeCompact, Fill: k.Button, Edge: k.Edge}.PaintInteractive(trigger)
	trigger.Children(func() {
		ui.Text(value).Style(s.FontSize(SizeBodyS), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
		ui.Icon(IconChevronDown).Style(s.Width(14), s.Height(14), s.TextColor(k.Secondary), s.NoShrink(true))
	})
}

// TextArea 是多行的输入框：样子同 Input，最少 minLines 行、最多 maxLines 行，多了在里面滚动。
func TextArea(value *string, minLines, maxLines int) *ui.TextAreaElement {
	sig := modelSignal(value)
	in := ui.TextAreaBase(sig).Lines(minLines, maxLines).OnChange(storeValue(sig, value))
	field(in.Element, 7)
	return in
}

// LineInput 是对话框、表单里的输入框：样子同 Input，占满一行。lines 大于 1 时是多行，最多 lines 行。
func LineInput(value *string, lines int, placeholder string) ui.Element {
	if lines > 1 {
		return TextArea(value, 1, lines).Placeholder(placeholder).Style(s.Width(s.Fill))
	}
	return Input(value).Placeholder(placeholder).Style(s.Width(s.Fill))
}

// SearchField 是侧栏顶上的搜索框：34 高、8 的圆角，左内边距 10 DIP 与图标尺寸对齐 NavItem，左边放大镜，有字时右边是清除键。
// label 是占位字和读屏名字。返回输入框。
func SearchField(value *string, label string, search func()) *ui.TextInputElement {
	k := Of()
	sig := modelSignal(value)
	var in *ui.TextInputElement
	box := ui.Row().Style(s.Height(ControlLG), s.Grow(1), s.MinWidth(0), s.Padding(0, 5, 0, 10), s.Gap(10), s.Align(s.Center))
	box.Children(func() {
		ui.Icon(IconSearch).Style(s.Width(18), s.Height(18), s.TextColor(k.Secondary), s.NoShrink(true))
		in = ui.TextInputBase(sig).Placeholder(label).OnChange(viewstate.Action(func() {
			*value = sig.Peek()
			search()
		}))
		in.Style(s.Grow(1), s.MinWidth(0), s.FontSize(SizeBodyM), s.PlaceholderColor(k.Tertiary), s.TextColor(k.Text), TextCursor()).
			Label(label).FocusRing(false)
		ui.Show(func() bool { return sig.Get() != "" }, func() {
			tintedIconButton(ui.ButtonBase(), IconClose, locales.WidgetClear(), FlatSM.Box, RadiusMicro, 12, k.Secondary, false, s.Color{}, 6).
				OnClick(func() {
					sig.Set("")
					in.SetChanged()
				})
		})
	})
	Surface{Shape: ShapeControl, Fill: k.Chip}.PaintFocused(box, in.Focused, k.Primary)
	return in
}

// Segmented 是几段里选一段的切换（预览 / 编辑这类）：淡灰的槽，选中的一段白底（深色里是浅一档的灰）带一点阴影，字 13；
// key 是不随语言变的元素名，name 是读屏名字。
// 返回分段组，调用方在 OnChange 里读取所选索引。
func Segmented(key, name string, selected *int, labels ...string) ui.Element {
	k := Of()
	value := modelSignal(selected)
	parts := ui.SegmentedBase(value)
	track := Surface{Shape: ShapeControl, Fill: k.Chip}.Paint(parts.Group.Key(key)).Label(name).
		Style(s.Padding(2), s.Gap(2), s.Align(s.Stretch))
	selectedFill := k.Card
	if k.Dark {
		selectedFill = k.Button
	}
	activeSurface := &Surface{Shape: ShapeCompact, Fill: selectedFill}
	track.Children(func() {
		for i, label := range labels {
			segment := parts.Segment().Label(label).Style(s.MinHeight(ControlSM-4), s.Padding(0, 12),
				s.Justify(s.Center), s.Align(s.Center), PointerCursor(),
				s.TextColor(k.Secondary), s.Hover(s.TextColor(k.Text)), s.Checked(s.TextColor(k.Text), s.FontWeight(s.Weight(WeightSelected)), controlShadow(k)))
			segment.Children(func() { ui.Text(label).Style(s.FontSize(SizeBodyS), s.SingleLine(true)) })
			Surface{Shape: ShapeCompact}.Paint(segment)
			segment.MaterialFunc(func() ui.Material {
				if value.Get() == i {
					return activeSurface
				}
				return nil
			})
		}
	})
	return track.OnChange(storeValue(value, selected))
}

// TabItem 是下划线选项卡的一页：标签与可选角标计数（≤0 不显示）。
type TabItem struct {
	Key   string
	Label string
	Count int
}

// TabBar 画统一的下划线选项卡条（看板、多页子视图共用）：底部分隔线 + 激活项 2px 主色下划线。
func TabBar(active int, items []TabItem, onSelect func(int)) {
	k := Of()
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 20), s.Gap(4), s.BorderColor(k.Divider), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		for i, item := range items {
			selected := i == active
			key := item.Key
			if key == "" {
				key = item.Label
			}
			ink := k.Secondary
			b := ui.ButtonBase().Key("tab/"+key).Label(item.Label).Style(s.Padding(10, 12), s.Gap(6), s.Align(s.Center), PointerCursor(), s.NoShrink(true))
			if selected {
				ink = k.Text
				b.Style(s.BorderColor(k.Primary), s.BorderWidth(0, 0, 2, 0))
			}
			b.Style(s.TextColor(ink), s.Hover(s.TextColor(k.Text)), s.Disabled(s.TextColor(ink)))
			b.Children(func() {
				t := ui.Text(item.Label).Style(s.FontSize(SizeBodyS), s.SingleLine(true))
				if selected {
					t.Style(s.FontWeight(s.Weight(WeightSelected)))
				}
				if item.Count > 0 {
					ui.Box().Style(s.MinWidth(18), s.Height(18), s.Padding(0, 5), s.Radius(RadiusPill), s.Background(k.Chip), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
						ui.Text(itoa(item.Count)).Style(s.FontSize(SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(k.Secondary), s.SingleLine(true))
					})
				}
			})
			if onSelect != nil {
				b.OnClick(viewstate.Action(func() { onSelect(i) }))
			}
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

// WrapLinesButton 是工具栏上的自动折行开关，点击后以新状态调 set。
func WrapLinesButton(wrapped bool, set func(bool)) ui.Element {
	label := locales.ChatWrapLines()
	if wrapped {
		label = locales.ChatUnwrapLines()
	}
	return ToggleIconButton(IconWrapText, label, wrapped).OnClick(viewstate.Action(func() { set(!wrapped) }))
}
