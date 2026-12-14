package widget

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// FilterChip 是筛选胶囊按钮：支持选中态、悬停态与按下态。
func FilterChip(c *ui.Context, label string, selected bool) ui.Element {
	k := Of(c)
	b := ui.ButtonBase(c).Label(label).Radius(RadiusPill).MinHeight(26).Padding(3, 10).
		Justify(ui.Center).AlignItems(ui.Center).Shrink(0)
	fill, ink, mixTarget := k.Chip, k.Secondary, k.Text
	if selected {
		fill, ink, mixTarget = k.Primary, k.OnPrimary, k.OnPrimary
	}
	if !b.IsDisabled() {
		b.Cursor(ui.CursorPointer)
		switch {
		case b.Pressed():
			fill = fill.Mix(mixTarget, 0.14)
		case b.Hovered():
			fill = fill.Mix(mixTarget, 0.08)
			if !selected {
				ink = k.Text
			}
		}
	}
	b.Background(fill)
	b.Children(func() {
		t := ui.Text(c, label).FontSize(SizeBodyXS).TextColor(ink).SingleLine()
		if selected {
			t.FontWeight(WeightSelected)
		}
	})
	return b
}

// Badge 是全圆角（RadiusPill）的状态徽章，语义配色取 StatusTone。
func Badge(c *ui.Context, text string, tone StatusTone) ui.Element {
	k := Of(c)
	return ui.Box(c).Radius(RadiusPill).Padding(2, 8).Background(StatusFill(k, tone)).Border(1, StatusEdge(k, tone)).
		Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(SizeBodyXS).TextColor(StatusTextColor(k, tone)).SingleLine()
	})
}

// Tag 是小圆角（ShapeMicro）的状态标签，语义配色取 StatusTone。
func Tag(c *ui.Context, text string, tone StatusTone) ui.Element {
	k := Of(c)
	return Surface{Shape: ShapeMicro, Fill: StatusFill(k, tone), Edge: StatusEdge(k, tone)}.Paint(ui.Box(c)).
		Padding(2, 6).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(SizeBodyXS).TextColor(StatusTextColor(k, tone)).SingleLine()
	})
}

// FloatingButton 是悬浮在滚动区之上的按钮：label 为空时为 32×32 正圆纯图标按钮，
// 非空时为 32px 高胶囊按钮；统一带 PanelShadow 以及悬停/按下态。
func FloatingButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	k := Of(c)
	b := FloatingShadow(ui.ButtonBase(c).Radius(RadiusPill).AlignItems(ui.Center).Justify(ui.Center).
		Cursor(ui.CursorPointer).Shrink(0), k)
	if label == "" {
		b.Size(32, 32)
	} else {
		b.Height(32).Padding(0, 12).Gap(6).Label(label)
	}
	fill := k.Field
	if !b.IsDisabled() {
		switch {
		case b.Pressed():
			fill = fill.Mix(k.Text, 0.12)
		case b.Hovered():
			fill = fill.Mix(k.Text, 0.06)
		}
	}
	b.Background(fill).Border(1, k.Edge)
	b.Children(func() {
		floatingButtonContent(c, k, icon, label)
	})
	return b
}

func floatingButtonContent(c *ui.Context, k *Colors, icon *ui.SVG, label string) {
	if icon != nil {
		iconSize := float32(16)
		if label != "" {
			iconSize = 14
		}
		ui.Icon(c, icon).Size(iconSize, iconSize).TextColor(k.Text).Shrink(0)
	}
	if label != "" {
		ui.Text(c, label).FontSize(SizeBodyXS).FontWeight(WeightAction).TextColor(k.Text).SingleLine()
	}
}

// InlineFile 在编辑器中随文字换行。按标签的实际宽度排版，主题切换时沿用当前选区和撤销记录。
func InlineFile(label string) *richtext.Attachment {
	layout := ui.ShapeText(label, ui.Font{Family: Sans, Size: SizeBodyS, Weight: WeightLabel}, 0)
	w, h := layout.Size()
	const icon = 15
	return &richtext.Attachment{Name: label, Width: w + icon + 28, Height: max(23, h+4), Draw: func(p *ui.Painter, r ui.Rect) {
		k := For(p.Theme().Dark)
		r.X += 2
		r.W -= 4
		p.Fill(r, k.Chip, 7)
		p.Clip(r, 7, func() {
			p.Icon(IconFile, ui.Rect{X: r.X + 7, Y: r.Y + (r.H-icon)/2, W: icon, H: icon}, k.Secondary)
			p.TextLayout(layout, r.X+icon+12, r.Y+(r.H-h)/2, k.Text)
		})
	}}
}
