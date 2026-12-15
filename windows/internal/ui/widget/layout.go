package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PageColumn 与 Body 的内容列同宽并居中，供自带滚动、分页或固定顶栏的页面使用。
func PageColumn() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MaxWidth(PageWidth), s.AlignSelf(s.Center))
}

// RowLabel 占满行内剩余宽度，长文字只显示一行并在末尾省略，给右侧的值和操作留出空间。
// 标准行用 SizeBodyM，紧凑行用 SizeBodyS。路径可在返回的元素上设置 TruncateMiddle。
func RowLabel[V ui.StringValue](text V, size float32, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(size), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
}

// PathLabel 只在文件名中间省略，保留首尾与扩展名。MaxLines(1) 沿用路径原有的单词宽度约束。
func PathLabel(text string, size float32, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(size), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0)).TruncateMiddle()
}

// CompactTitle 是紧凑行的主标题，分组用 WeightSectionTitle，条目用 WeightItemTitle。
func CompactTitle(text string, weight s.Weight) ui.Element {
	return RowLabel(text, SizeBodyS, Of().Text).Style(s.FontWeight(weight))
}

// NumericMeta 在行尾显示小号计数、时间或进度。
func NumericMeta[V ui.StringValue](text V, ink s.Color) ui.Element {
	return numericLabel(text, SizeBodyXS, ink)
}

// NumericValue 是统计行、进度行使用的常规字号读数。
func NumericValue[V ui.StringValue](text V, ink s.Color) ui.Element {
	return numericLabel(text, SizeBodyS, ink)
}

func numericLabel[V ui.StringValue](text V, size float32, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(size), s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true), s.NoShrink(true))
}

// OutputSurface 给日志、任务输出和 Markdown 代码块提供相同的底色、描边与连续圆角。
func OutputSurface(k *Colors) Surface {
	return Surface{Shape: ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}
}

// OutputText 显示日志或任务的原始输出。由外层视口决定是否折行和滚动。
func OutputText(text string) ui.Element {
	return ui.Text(text).Style(s.Font(Mono), s.FontSize(SizeBodyXS), s.LineHeight(1.35), s.TextColor(Of().Text))
}
