package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PageColumn 与 Body 的内容列同宽并居中，供自带滚动、分页或固定顶栏的页面使用。
func PageColumn() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(PageWidth), s.AlignSelf(s.Center))
}

// CompactTitle 在紧凑行中占满可用宽度，给行尾的计数或状态留出空间。
// 分组用 WeightSectionTitle，条目用 WeightItemTitle。
func CompactTitle(text string, weight s.Weight) ui.Element {
	return ui.Text(text).Style(s.FontSize(SizeBodyS), s.FontWeight(weight), s.TextColor(Of().Text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
}

// NumericMeta 在行尾完整显示计数、时间或进度，数字等宽，更新时不挤动相邻文字。
func NumericMeta[V ui.StringValue](text V, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
}

// OutputSurface 给日志、任务输出和 Markdown 代码块提供相同的底色、描边与连续圆角。
func OutputSurface(k *Colors) Surface {
	return Surface{Shape: ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}
}

// OutputText 显示日志或任务的原始输出。由外层视口决定是否折行和滚动。
func OutputText(text string) ui.Element {
	return ui.Text(text).Style(s.Font(Mono), s.FontSize(SizeBodyXS), s.LineHeight(1.35), s.TextColor(Of().Text))
}
