package widget

import "unicode/utf16"

// FoldTextAt 是输入框和历史消息共用的折叠门槛，按 UTF-16 单元计数。
const FoldTextAt = 5000

// LongText 只读到阈值，避免每帧扫描整份日志。
func LongText(s string) bool {
	if len(s) < FoldTextAt {
		return false
	}
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
		if n >= FoldTextAt {
			return true
		}
	}
	return false
}
