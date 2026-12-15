package widget

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// NavCount 是侧栏顶上带个数的一项（样子同 NavItem）：行尾是 count（0 时不写），tip 是悬停提示和读屏的说明（空时没有）。
// 个数用次要文字色，比 NavItem 行尾的快捷键提示显眼一档。
func NavCount(icon *ui.SVG, label string, count int, tip string, selected bool) ui.Element {
	k := Of()
	row := SidebarAction(ui.ButtonBase(), icon, label)
	if selected {
		Surface{Shape: ShapeRow, Fill: k.Selected}.PaintSidebarInteractive(row)
	}
	row.Children(func() {
		if count > 0 {
			ui.Box().Style(s.MinWidth(20), s.Height(20), s.Padding(0, 6), s.Radius(RadiusPill), s.Background(k.Chip), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Text(strconv.Itoa(count)).Style(s.FontSize(SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true))
				})
		}
	})
	if tip != "" {
		row.Tooltip(tip)
	} else if count > 0 {
		row.Description(strconv.Itoa(count))
	}
	return row
}
