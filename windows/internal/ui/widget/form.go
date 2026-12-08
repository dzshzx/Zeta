package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// FormField 是卡片或对话框里的标准表单字段：标题一律在框上方（13 次要色或 14 正文色），中间由 fn 放输入框，
// 下方可选灰色说明（note）或行内报错（problem，红警示图标加默认字色，不整句染红）。
func FormField(c *ui.Context, label, note, problem string, fn func()) {
	k := Of(c)
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(SizeBodyS).FontWeight(Medium).TextColor(k.Text)
		}
		fn()
		if problem != "" {
			InlineError(c, problem)
		} else if note != "" {
			ui.Text(c, note).FontSize(SizeBodyXS).LineHeight(1.4).TextColor(k.Secondary)
		}
	})
}

// InlineError 是表单下方的一行小号报错：行首红色警示图标，正文保持默认字色、可选中复制，返回文本元素供调用方限制行数。
func InlineError(c *ui.Context, text string) ui.Element {
	k := Of(c)
	var txt ui.Element
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, IconWarning).Size(14, 14).TextColor(k.Error).Margin(2, 0, 0, 0).Shrink(0)
		txt = ui.Text(c, text).FontSize(SizeBodyXS).LineHeight(1.4).TextColor(k.Text).Grow(1).MinWidth(0).Selectable()
	})
	return txt
}

// InputWithEnd 是带右侧插槽的 34px 高单行输入框（路径栏、带清除/提交动作的输入框等）：
// 聚焦时边框变为主色，mono 为真时使用等宽字体。返回内部的文本输入元素。
func InputWithEnd(c *ui.Context, key string, value *string, placeholder, label string, mono bool, end func()) ui.Element {
	k := Of(c)
	var in ui.Element
	edge := k.Divider
	box := ui.Row(c.Key(key)).FillWidth().MinWidth(0).MinHeight(34).Padding(0, 6, 0, 10).Gap(6).AlignItems(ui.Center)
	box.Children(func() {
		in = ui.TextInputBase(c.Key("in"), value).Grow(1).MinWidth(0).FontSize(SizeBodyM).
			Placeholder(placeholder).Label(label).PlaceholderColor(k.Tertiary).TextColor(k.Text).FocusRing(false)
		if mono {
			in.Font(Mono)
		}
		if in.Focused() {
			edge = k.Primary
		}
		if end != nil {
			end()
		}
	})
	Surface{Shape: ShapeControl, Fill: k.Card, Edge: edge}.Paint(box)
	return in
}

// PasswordInput 是带显示/隐藏切换的密码输入框：默认遮罩，右侧按钮切换明文。
func PasswordInput(c *ui.Context, key string, value *string, show *bool, label, placeholder string, disabled bool) ui.Element {
	var in ui.Element
	ui.Row(c.Key(key)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		in = LineInput(c.Key("in"), value, 1).Placeholder(placeholder).Label(label).Disabled(disabled).Grow(1)
		if !*show {
			in.Password()
		}
		toggleLabel := locales.AccountsRelayShowKey()
		if *show {
			toggleLabel = locales.AccountsRelayHideKey()
		}
		SmallButton(c.Key("toggle"), toggleLabel).MinHeight(ControlLG).Disabled(disabled).OnClick(func() { *show = !*show })
	})
	return in
}

// TextButton 是透明底主色文字按钮（用于「重试」「前往」「展开全部」等轻量动作），使用真正的 ButtonBase，
// 支持键盘 Tab 聚焦、统一悬停与按下反馈。
func TextButton(c *ui.Context, label string) ui.Element {
	k := Of(c)
	b := ui.ButtonBase(c).Label(label).MinHeight(ControlSM).Padding(4, 10).Justify(ui.Center).AlignItems(ui.Center).Shrink(0)
	var fill ui.Color
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = k.Press
		case b.Hovered():
			fill = k.Hover
		}
	}
	Surface{Shape: ShapeCompact, Fill: fill}.Paint(b)
	b.Children(func() {
		ui.Text(c, label).FontSize(SizeBodyS).FontWeight(Medium).TextColor(k.PrimaryText).SingleLine()
	})
	return b
}
