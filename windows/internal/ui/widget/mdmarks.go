package widget

import (
	"github.com/dzshzx/Zeta/client/mdmarks"
	"github.com/egoist/mygo/ui"
)

// MarkdownMarks 是原文 text 里 Markdown 的显示样式（规则在 client/mdmarks，和手机版同一套），区间按码位数（rune）算：
// 标记符号原样留着、调成提示文字的颜色，加粗和标题照回答的加粗（700），代码换颜色，列表记号用主题色，引用用次要色。
// mygo 的输入框只能设颜色和字重，斜体、删除线只把标记调淡。输入框和用户自己的消息气泡都用它，发出去以后看到的和打字时一样；
// 文字还是原文。区间可以重叠，后面的压过前面的：标记符号排在最后，压过它所在的加粗、标题。
func MarkdownMarks(k *Colors, text string) []ui.TextRange {
	var ranges, markers []ui.TextRange
	for _, s := range mdmarks.Scan(text) {
		r := ui.TextRange{Start: s.Start, End: s.End}
		switch s.Kind {
		case mdmarks.Marker:
			r.Color, r.Weight = k.Tertiary, 400
			markers = append(markers, r)
			continue
		case mdmarks.Bold, mdmarks.Heading:
			r.Weight = 700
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
