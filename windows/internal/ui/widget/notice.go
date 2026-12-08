package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// Tone 是提示条的语气。
type Tone int

const (
	// Info 是一般的说明：淡灰底、细边、次要文字色。
	Info Tone = iota
	// Caution 是要留意的（正在重连、等待处理这类）：橙色图标与淡底细边、正文默认字色。
	Caution
	// Failure 是出错了：红色图标与淡底细边、正文默认字色。
	Failure
	// Success 是显式成功：绿色图标与淡底细边、正文默认字色。
	Success
)

// Notice 是一条提示条：8 的圆角、内边距 14/10，字 13，最多三行。状态色只放在行首图标、淡底和细边上，
// 正文保持默认字色以保证浅深色下可读。文字能选中，右键「复制」复制全文。
func Notice(c *ui.Context, text string, tone Tone) ui.Element {
	k := Of(c)
	var st StatusTone
	var icon *ui.SVG
	ink := k.Text
	switch tone {
	case Caution:
		st, icon = StatusWarning, IconWarning
	case Failure:
		st, icon = StatusError, IconWarning
	case Success:
		st, icon = StatusSuccess, IconOK
	default:
		st, ink = StatusNeutral, k.Secondary
	}
	fill, edge := StatusFill(k, st), StatusEdge(k, st)
	row := ui.Row(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Start).
		ContextMenu(func(m *ui.Menu) { CopyItem(c, m, text) })
	row.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(16, 16).TextColor(StatusColor(k, st)).Margin(1, 0, 0, 0).Shrink(0)
		}
		ui.Text(c, text).FontSize(SizeBodyS).LineHeight(1.45).TextColor(ink).MaxLines(3).Ellipsis("…").Grow(1).MinWidth(0).Selectable().
			ContextMenu(func(m *ui.Menu) { CopyItem(c, m, text) })
	})
	return Surface{Shape: Rounded(8, 2.5), Fill: fill, Edge: edge}.Paint(row).Clip()
}

// CopyItem 往右键菜单里加「复制」，选了把 text 写进剪贴板。它取代可选中文字自带的「复制」「全选」，复制的是整段。
func CopyItem(c *ui.Context, m *ui.Menu, text string) {
	if m.Item(locales.CommonCopy()).Chosen() {
		c.Services().WriteClipboard(text)
	}
}
