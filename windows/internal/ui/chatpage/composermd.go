package chatpage

import (
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// draftMarks 是输入框里 Markdown 的显示样式（widget.MarkdownMarks），按草稿缓存。只改显示，发出去的还是原文。
type draftMarks struct {
	text   string
	k      *widget.Colors
	ranges []ui.TextRange
}

// of 返回 text 的样式区间；文字和配色没变时用上一帧算好的，不每帧重扫（k 不会是 nil，零值第一次总会算）。
func (d *draftMarks) of(k *widget.Colors, text string) []ui.TextRange {
	if d.text == text && d.k == k {
		return d.ranges
	}
	d.text, d.k, d.ranges = text, k, widget.MarkdownMarks(k, text)
	return d.ranges
}
