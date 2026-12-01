package agybridge

import (
	"github.com/dzshzx/Zeta/helper/agystore"
)

// agy 的 ACP 不带工具读到的图片数据：1.5.20 实测 read_file 读一张图片，完成时只推一句
// 「Showing binary file of type image/png」，图存在会话的 logs/media 目录里，由会话记录那一步的 media 字段指过去。
// 所以工具完成时到那个目录看有没有新落盘的文件，有才去记录里按调用配对，把图补进这一步的结果。

// mediaLookupTries：一个新落盘的文件最多为它查这么多次记录还没配上调用，就不再为它查。
const mediaLookupTries = 3

// toolMedia 记着会话 logs/media 目录里哪些文件已经看过、哪些还没配上调用。只在事件循环上用。
type toolMedia struct {
	seen    map[string]bool
	pending map[string]int // 新落盘、还没配上调用的文件 -> 已经为它查过几次
}

// baseline 把目录里现有的文件都算作看过：会话建好或接上、还没发出任何一轮时调用，接着用的旧会话里以前的图不算新落盘的。
// 不能等到第一个工具开始时再记：读文件这类工具从开始到落盘只隔几毫秒，轮到处理「开始」的通知时图可能已经在盘上了。
func (m *toolMedia) baseline(names []string) {
	m.seen, m.pending = make(map[string]bool, len(names)), map[string]int{}
	for _, n := range names {
		m.seen[n] = true
	}
}

// arrived 记下 names 里新出现的文件，报告现在有没有还没配上调用的。
func (m *toolMedia) arrived(names []string) bool {
	if m.seen == nil {
		m.baseline(nil)
	}
	for _, n := range names {
		if !m.seen[n] {
			m.seen[n], m.pending[n] = true, 0
		}
	}
	return len(m.pending) > 0
}

// looked 记一次查找的结果：claimed 配上了，其余的各记一次，查够 mediaLookupTries 次的不再等。
func (m *toolMedia) looked(claimed []agystore.ToolImage) {
	for _, img := range claimed {
		delete(m.pending, img.Name)
	}
	for n, tries := range m.pending {
		if tries+1 >= mediaLookupTries {
			delete(m.pending, n)
		} else {
			m.pending[n] = tries + 1
		}
	}
}

// fillToolImagesFromDisk 在工具完成、ACP 没带图时，把这次调用落盘的图的位置补进 tr.images。图不在这里读：
// 结果里只带位置（同会话记录里读出来的工具结果），界面画到时经 sessions.image 取。
func (b *bridge) fillToolImagesFromDisk(callID string, tr *trackedTool) {
	if len(tr.images) > 0 || !b.media.arrived(agystore.MediaFiles(b.agyDir, b.sessionID)) {
		return
	}
	found := agystore.FindToolImages(b.agyDir, b.sessionID, tr.name, callID, tr.rawInput)
	b.media.looked(found)
	for _, img := range found {
		tr.images = append(tr.images, toolImage{ref: img.Ref})
	}
}
