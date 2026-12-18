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
