package chatview

import (
	"slices"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// bubbleMarks 是一条用户消息着色的区间（widget.MarkdownMarks 换成字节位置），原文和配色没变时照用。
type bubbleMarks struct {
	text   string
	k      *widget.Colors
	ranges []ui.TextRange
}

// bubbleText 是提问气泡里的字，显示的是原文：用户自己写的照输入框的样子按 Markdown 着色（widget.MarkdownMarks），
// 另一个会话发来的不着色（不是在输入框里写的，着了色也和谁打字时看到的对不上）；查找时命中处再加底色，当前那一处更深。
func (ch *Chat) bubbleText(c *ui.Context, it items.Item) ui.Element {
	k := widget.Of(c)
	var marks []ui.TextRange
	if it.Peer == "" {
		marks = ch.userMarks(k, it)
	}
	ms, cur := ch.find.matchesIn(it.ID)
	if len(ms) == 0 && len(marks) == 0 {
		return ui.Text(c, it.Text)
	}
	soft, strong := findColors(k)
	return ui.RichText(c, styledSpans(it.Text, marks, ms, cur, soft, strong)...)
}

// userMarks 是用户消息 it 着色的区间，Start、End 是原文里的字节位置（查找的命中、切 ui.Span 都按字节算）。
func (ch *Chat) userMarks(k *widget.Colors, it items.Item) []ui.TextRange {
	if m := ch.marks[it.ID]; m != nil && m.text == it.Text && m.k == k {
		return m.ranges
	}
	ranges := widget.MarkdownMarks(k, it.Text)
	if len(ranges) > 0 {
		at := make([]int, 0, len(it.Text)+1) // 第几个码位从第几个字节开始
		for i := range it.Text {
			at = append(at, i)
		}
		at = append(at, len(it.Text))
		for i := range ranges {
			ranges[i].Start, ranges[i].End = at[ranges[i].Start], at[ranges[i].End]
		}
	}
	ch.marks[it.ID] = &bubbleMarks{text: it.Text, k: k, ranges: ranges}
	return ranges
}

// styledSpans 按着色区间 marks 和查找的命中 ms（都是字节位置）把 text 切成一段段：每段的颜色、字重取包住它的区间里
// 最后一个设了的（同输入框的 TextRanges），命中处加底色，第 cur 处用 strong、其余用 soft。
func styledSpans(text string, marks []ui.TextRange, ms []Match, cur int, soft, strong ui.Color) []ui.Span {
	cuts := []int{0, len(text)}
	for _, r := range marks {
		cuts = append(cuts, r.Start, r.End)
	}
	for _, m := range ms {
		cuts = append(cuts, m.Start, m.End)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	spans := make([]ui.Span, 0, len(cuts))
	for i := 1; i < len(cuts); i++ {
		from, to := cuts[i-1], cuts[i]
		s := ui.Span{Text: text[from:to]}
		for _, r := range marks {
			if r.Start <= from && to <= r.End {
				if r.Color.A != 0 {
					s.Color = r.Color
				}
				if r.Weight != 0 {
					s.Weight = r.Weight
				}
			}
		}
		for j, m := range ms {
			if m.Start <= from && to <= m.End {
				s.Background = soft
				if j == cur {
					s.Background = strong
				}
			}
		}
		spans = append(spans, s)
	}
	return spans
}
