package widget

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

// NavCount 是侧栏顶上带个数的一项（样子同 NavItem）：行尾是 count（0 时不写），tip 是悬停提示和读屏的说明（空时没有）。
// 个数用次要文字色，比 NavItem 行尾的快捷键提示显眼一档。
func NavCount(c *ui.Context, icon *ui.SVG, label string, count int, tip string, selected bool) ui.Element {
	k := Of(c)
	row := navRow(c, icon, label, selected, func() {
		if count > 0 {
			ui.Box(c).MinWidth(20).Height(20).Padding(0, 6).Radius(RadiusPill).Background(k.Chip).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
				Children(func() {
					ui.Text(c, strconv.Itoa(count)).FontSize(SizeBodyXS).FontWeight(Medium).TextColor(k.Secondary).SingleLine()
				})
		}
	})
	if tip != "" {
		row.Description(tip).Tooltip(tip)
	} else if count > 0 {
		row.Description(strconv.Itoa(count))
	}
	return row
}
