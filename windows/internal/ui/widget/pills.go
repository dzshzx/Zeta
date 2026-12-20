package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// FilterChip 是筛选胶囊按钮：支持选中态、悬停态与按下态。
func FilterChip(label string, selected bool) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Style(s.Radius(RadiusPill), s.MinHeight(26), s.Padding(3, 10), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
	fill, ink, mixTarget := k.Chip, k.Secondary, k.Text
	if selected {
		fill, ink, mixTarget = k.Primary, k.OnPrimary, k.OnPrimary
	}
	b.Style(ButtonFeedback(fill, fill.Mix(mixTarget, 0.08), fill.Mix(mixTarget, 0.14)), s.TextColor(ink))
	if !selected {
		b.Style(s.Hover(s.TextColor(k.Text)), s.Disabled(s.TextColor(ink)))
	}
	b.Children(func() {
		t := ui.Text(label).Style(s.FontSize(SizeBodyXS), s.SingleLine(true))
		if selected {
			t.Style(s.FontWeight(s.Weight(WeightSelected)))
		}
	})
	return b
}

// Badge 是全圆角（RadiusPill）的状态徽章，语义配色取 StatusTone。
func Badge(text string, tone StatusTone) ui.Element {
	k := Of()
	return ui.Box().Style(s.Radius(RadiusPill), s.Padding(2, 8), s.Background(StatusFill(k, tone)), s.BorderWidth(1), s.BorderColor(StatusEdge(k, tone)), s.NoShrink(true)).Children(func() {
		ui.Text(text).Style(s.FontSize(SizeBodyXS), s.TextColor(StatusTextColor(k, tone)), s.SingleLine(true))
	})
}

// Tag 是小圆角（ShapeMicro）的状态标签，语义配色取 StatusTone。
func Tag(text string, tone StatusTone) ui.Element {
	k := Of()
	return Surface{Shape: ShapeMicro, Fill: StatusFill(k, tone), Edge: StatusEdge(k, tone)}.Paint(ui.Box()).
		Style(s.Padding(2, 6), s.NoShrink(true)).Children(func() {
		ui.Text(text).Style(s.FontSize(SizeBodyXS), s.TextColor(StatusTextColor(k, tone)), s.SingleLine(true))
	})
}

// ActionPillButton 是透明底主色图标文字胶囊按钮（如「立即打断并发送」），统一胶囊圆角与悬停/按下反馈。
func ActionPillButton(icon *ui.SVG, label string) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Style(s.Radius(RadiusPill), s.Padding(4, 10), s.Gap(4), s.Align(s.Center), s.NoShrink(true),
		ButtonFeedback(s.Transparent, k.Halftone, k.Halftone))
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(k.PrimaryText), s.NoShrink(true))
		}
		ui.Text(label).Style(s.FontSize(SizeBodyS), s.TextColor(k.PrimaryText), s.SingleLine(true))
	})
	return b
}

// SubtlePill 是淡灰底细边只读胶囊（如不可点击的上下文压缩提示），支持右键菜单与文本选中。
func SubtlePill(icon *ui.SVG, label string, trailing *ui.SVG) ui.Element {
	k := Of()
	el := ui.Row().Selectable().Style(s.Radius(RadiusPill), s.Padding(5, 12), s.Gap(6), s.Align(s.Center), s.MaxWidth(s.Percent(100)),
		s.Background(k.Tint), s.BorderWidth(1), s.BorderColor(k.Divider))
	el.Children(func() { subtlePillBody(k, icon, label, SizeBodyXS, k.Secondary, trailing) })
	return el
}

// SubtlePillButton 是淡灰底细边可点击胶囊按钮（如可展开摘要的上下文压缩胶囊）。
func SubtlePillButton(icon *ui.SVG, label string, trailing *ui.SVG) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Style(s.Radius(RadiusPill), s.Padding(5, 12), s.Gap(6), s.Align(s.Center), s.MaxWidth(s.Percent(100)),
		ButtonFeedback(k.Tint, k.Hover, k.Press), s.BorderWidth(1), s.BorderColor(k.Divider))
	b.Children(func() { subtlePillBody(k, icon, label, SizeBodyXS, k.Secondary, trailing) })
	return b
}

// TonalPillButton 是淡灰底无边框胶囊按钮（如聊天中按需加载远程图片）。
func TonalPillButton(icon *ui.SVG, label string) ui.Element {
	k := Of()
	b := ui.ButtonBase().Label(label).Style(s.Radius(RadiusPill), s.Padding(7, 11), s.Gap(6), s.Align(s.Center),
		ButtonFeedback(k.Tint, k.Hover, k.Press))
	b.Children(func() { subtlePillBody(k, icon, label, SizeBodyS, k.PrimaryText, nil) })
	return b
}

func subtlePillBody(k *Colors, icon *ui.SVG, label string, fontSize float32, iconInk s.Color, trailing *ui.SVG) {
	if icon != nil {
		sz := float32(13)
		if fontSize >= SizeBodyS {
			sz = 15
		}
		ui.Icon(icon).Style(s.Width(sz), s.Height(sz), s.TextColor(iconInk), s.NoShrink(true))
	}
	ui.Text(label).Style(s.FontSize(fontSize), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	if trailing != nil {
		ui.Icon(trailing).Style(s.Width(12), s.Height(12), s.TextColor(k.Tertiary), s.NoShrink(true))
	}
}

// FloatingButton 是悬浮在滚动区之上的按钮：label 为空时为 32×32 正圆纯图标按钮，
// 非空时为 32px 高胶囊按钮；统一带 PanelShadow 以及悬停/按下态。
func FloatingButton(icon *ui.SVG, label string) ui.Element {
	k := Of()
	b := FloatingShadow(ui.ButtonBase().Style(s.Radius(RadiusPill), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)), k)
	if label == "" {
		b.Style(s.Width(32), s.Height(32))
	} else {
		b.Style(s.Height(32), s.Padding(0, 12), s.Gap(6)).Label(label)
	}
	b.Style(ButtonFeedback(k.Field, k.Field.Mix(k.Text, 0.06), k.Field.Mix(k.Text, 0.12)), s.BorderWidth(1), s.BorderColor(k.Edge))
	b.Children(func() {
		floatingButtonContent(k, icon, label)
	})
	return b
}

func floatingButtonContent(k *Colors, icon *ui.SVG, label string) {
	if icon != nil {
		iconSize := float32(16)
		if label != "" {
			iconSize = 14
		}
		ui.Icon(icon).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(k.Text), s.NoShrink(true))
	}
	if label != "" {
		ui.Text(label).Style(s.FontSize(SizeBodyXS), s.FontWeight(s.Weight(WeightAction)), s.TextColor(k.Text), s.SingleLine(true))
	}
}

// InlineFile 在编辑器中随文字换行。按标签的实际宽度排版，主题切换时沿用当前选区和撤销记录。
func InlineFile(label string) *richtext.Attachment {
	layout := ui.Current().ShapeText(label, s.Of(s.Font(Sans), s.FontSize(SizeBodyS), s.FontWeight(s.Weight(WeightLabel))), 0)
	w, h := layout.Width, layout.Height
	const icon = 15
	return &richtext.Attachment{Name: label, Width: w + icon + 28, Height: max(23, h+4), Draw: func(p *ui.Painter, r ui.Rect) {
		k := For(p.Theme().Dark)
		r.X += 2
		r.W -= 4
		p.Fill(r, k.Chip, 7)
		p.Clip(r, 7, func() {
			p.Icon(IconFile, ui.Rect{X: r.X + 7, Y: r.Y + (r.H-icon)/2, W: icon, H: icon}, k.Secondary)
			p.Text(layout, r.X+icon+12, r.Y+(r.H-h)/2, k.Text)
		})
	}}
}
