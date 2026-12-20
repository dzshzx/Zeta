package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FormField 是卡片或对话框里的标准表单字段。标题位于输入框上方，使用 SizeBodyS 和 WeightLabel，
// 下方可选灰色说明（note）或行内报错（problem，红警示图标加默认字色，不整句染红）。
func FormField(label, note, problem string, fn func()) {
	k := Of()
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(SizeBodyS), s.FontWeight(s.Weight(WeightLabel)), s.TextColor(k.Text))
		}
		fn()
		if problem != "" {
			InlineError(problem)
		} else if note != "" {
			Footnote(note)
		}
	})
}

// InputField 是带标题的整行输入框。标题同时用作读屏名，返回输入框以便设置焦点和禁用状态。
func InputField(key string, value *string, label, placeholder, note string, lines int) ui.Element {
	var in ui.Element
	FormField(label, note, "", func() {
		in = LineInput(value, lines, placeholder).Key(key).Label(label)
	})
	return in
}

// InputRow 将单行输入字段放入设置卡片，沿用列表的分隔线和留白。
func (l *List) InputRow(key string, value *string, label, placeholder, note string) ui.Element {
	var in ui.Element
	l.Block(func() {
		in = InputField(key, value, label, placeholder, note, 1)
	})
	return in
}

// PasswordField 为密码框和显示开关加上与普通输入框相同的标题及说明。
func PasswordField(key string, value *string, show *bool, label, placeholder, note string, disabled bool) *ui.TextInputElement {
	var in *ui.TextInputElement
	FormField(label, note, "", func() {
		in = PasswordInput(key, value, show, label, placeholder, disabled)
	})
	return in
}

// InlineError 是表单下方的一行小号报错：行首红色警示图标，正文保持默认字色、可选中复制，返回文本元素供调用方限制行数。
func InlineError(text string) ui.Element {
	k := Of()
	var txt ui.Element
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Start)).Children(func() {
		ui.Icon(IconWarning).Style(s.Width(14), s.Height(14), s.TextColor(k.Error), s.Margin(2, 0, 0, 0), s.NoShrink(true))
		txt = ui.Text(text).Style(s.FontSize(SizeBodyXS), s.LineHeight(1.4), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0)).Selectable()
	})
	return txt
}

// InputWithEnd 是带右侧插槽的 34px 高单行输入框（路径栏、带清除/提交动作的输入框等）：
// 聚焦时边框变为主色，mono 为真时使用等宽字体。返回内部的文本输入元素。
func InputWithEnd(key string, value *string, placeholder, label string, mono bool, end func()) *ui.TextInputElement {
	k := Of()
	var in *ui.TextInputElement
	box := ui.Row().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.MinHeight(ControlLG), s.Padding(0, 6, 0, 10), s.Gap(6), s.Align(s.Center))
	box.Children(func() {
		in = textInput(value).Placeholder(placeholder)
		in.Key("in").Style(s.Grow(1), s.MinWidth(0), s.FontSize(SizeBodyM), s.PlaceholderColor(k.Tertiary), s.TextColor(k.Text), TextCursor()).Label(label).FocusRing(false)
		if mono {
			in.Style(s.Font(Mono))
		}
		if end != nil {
			end()
		}
	})
	Surface{Shape: ShapeControl, Fill: k.Card, Edge: k.Divider}.PaintFocused(box, in.Focused, k.Primary)
	return in
}

// PasswordInput 是带显示/隐藏切换的密码输入框：默认遮罩，右侧按钮切换明文。
func PasswordInput(key string, value *string, show *bool, label, placeholder string, disabled bool) *ui.TextInputElement {
	var in *ui.TextInputElement
	visible := modelSignal(show)
	store := storeValue(visible, show)
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		in = Input(value).Placeholder(placeholder).Password(func() bool { return !visible.Get() })
		in.Label(label).Disabled(disabled).Style(s.Grow(1), s.MinWidth(0))
		ui.DynamicOn(visible.Get, func(shown bool) {
			toggleLabel := locales.AccountsRelayShowKey()
			if shown {
				toggleLabel = locales.AccountsRelayHideKey()
			}
			SmallButton(toggleLabel, ButtonHeight(ControlLG)).Disabled(disabled).OnClick(func() {
				visible.Set(!shown)
				store()
			})
		})
	})
	return in
}

// TextButton 是透明底主色文字按钮（用于「重试」「前往」「查看对话」等导航/提交动作），使用真正的 ButtonBase，
// 支持键盘 Tab 聚焦、统一悬停与按下反馈。
func TextButton(label string) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Style(s.MinHeight(ControlSM), s.Padding(4, 10), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
	Surface{Shape: ShapeCompact}.PaintInteractive(b)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(SizeBodyS), s.FontWeight(s.Weight(WeightAction)), s.TextColor(k.PrimaryText), s.SingleLine(true))
	})
	return b
}

// MutedTextButton 是透明底中性灰文字按钮（用于「展开更多」「加载更早」「收起」等原地展开/折叠动作），
// 与蓝字 TextButton 区分导航/提交语义；使用真正的 ButtonBase，支持键盘 Tab 聚焦、统一悬停与按下反馈。
func MutedTextButton(label string) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Style(s.MinHeight(ControlSM), s.Padding(4, 10), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
		s.TextColor(k.Secondary), s.Hover(s.TextColor(k.Text)), s.Disabled(s.TextColor(k.Tertiary)))
	Surface{Shape: ShapeCompact}.PaintInteractive(b)
	b.Children(func() {
		ui.Text(label).Style(s.FontSize(SizeBodyS), s.FontWeight(s.Weight(WeightAction)), s.SingleLine(true))
	})
	return b
}
