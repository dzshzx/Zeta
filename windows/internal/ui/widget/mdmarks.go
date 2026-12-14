package widget

import (
	"strings"

	"github.com/dzshzx/Zeta/client/mdmarks"
	"github.com/egoist/mygo/ui"
)

// MayContainMarkdown 供草稿与提问气泡跳过不含 Markdown 标记的纯文本。
func MayContainMarkdown(text string) bool {
	return strings.ContainsAny(text, "#*`[>~-_")
}

// MarkdownMarks 是原文 text 里 Markdown 的显示样式（规则在 client/mdmarks，和手机版同一套），区间按码位数（rune）算：
// 标记符号原样留着、调成提示文字的颜色，加粗和标题照回答的加粗（700），代码换颜色，列表记号用主题色，引用用次要色。
// 用户消息气泡保留标记，方便按原文选择和复制。斜体、删除线只把标记调淡。区间可以重叠，后面的压过前面的：标记符号排在最后，压过它所在的加粗、标题。
func MarkdownMarks(k *Colors, text string) []ui.TextRange {
	var ranges, markers []ui.TextRange
	for _, s := range mdmarks.Scan(text) {
		r := ui.TextRange{Start: s.Start, End: s.End}
		switch s.Kind {
		case mdmarks.Marker:
			r.Color, r.Weight = k.Tertiary, WeightBody
			markers = append(markers, r)
			continue
		case mdmarks.Bold, mdmarks.Heading:
			r.Weight = WeightStrong
		case mdmarks.Code, mdmarks.CodeBlock:
			r.Color = k.Purple
		case mdmarks.Quote:
			r.Color = k.Secondary
		case mdmarks.Bullet:
			r.Color = k.PrimaryText
		default:
			continue // 斜体、删除线画不出，只有标记调淡
		}
		ranges = append(ranges, r)
	}
	return append(ranges, markers...)
}

// MarkdownCache 按文字缓存 MarkdownMarks：文字和配色没变时照用上一次算好的区间，不每帧重扫。零值可用（k 不会是 nil，第一次总会算）。
type MarkdownCache struct {
	text   string
	k      *Colors
	ranges []ui.TextRange
}

// Of 返回 text 的样式区间。重算时先交给 adjust（可为 nil）就地改一遍再存，比如换成字节位置；照用时不再调它。
func (m *MarkdownCache) Of(k *Colors, text string, adjust func(text string, ranges []ui.TextRange)) []ui.TextRange {
	if m.text == text && m.k == k {
		return m.ranges
	}
	ranges := MarkdownMarks(k, text)
	if adjust != nil {
		adjust(text, ranges)
	}
	m.text, m.k, m.ranges = text, k, ranges
	return ranges
}
