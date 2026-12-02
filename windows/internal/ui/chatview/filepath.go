package chatview

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// CopyFilePath 把主机上的文件路径写入剪贴板，并弹出简短提示。
func CopyFilePath(c *ui.Context, path string) {
	if path == "" {
		return
	}
	c.Services().WriteClipboard(path)
	c.Toast(locales.ChatFilePathCopied())
}

// CopyFilePathItem 往右键菜单中加入「复制路径」项；path 为空时不添加。
func CopyFilePathItem(c *ui.Context, m *ui.Menu, path string) {
	if path == "" {
		return
	}
	if m.Item(locales.ChatCopyFilePath()).Chosen() {
		CopyFilePath(c, path)
	}
}

// filePathBar 是一行紧凑的文件路径条：可选的前置说明（新文件、已重写等）、单行等宽完整路径与右侧复制按钮。
func filePathBar(c *ui.Context, path, label string) {
	if path == "" && label == "" {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Padding(4, 6, 2, 10).Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(0)
		}
		if path != "" {
			ui.Text(c, path).Font(widget.Mono).FontSize(11).TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").Tooltip(path).Grow(1).MinWidth(0)
			if widget.FlatButton(c, widget.IconCopy, locales.ChatCopyFilePath(), 24, 13).Clicked() {
				CopyFilePath(c, path)
			}
		}
	})
}
