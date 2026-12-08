package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// OpenMarkdownLink 处理 Markdown 里的链接点击：file:// 链接直接复制文件路径，conversation: 协议留给会话跳转不走外部浏览器，
// 其余交给 fallback；未给 fallback 时仅对 ui.SafeToOpen 放行的安全网址（http、https、mailto）调用系统打开。
func OpenMarkdownLink(c *ui.Context, raw string, fallback func(string)) {
	if path, ok := hostlink.FileURLPath(raw); ok {
		CopyFilePath(c, path)
		return
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "conversation:") {
		return
	}
	if fallback != nil {
		fallback(raw)
		return
	}
	if ui.SafeToOpen(raw) {
		c.OpenURL(raw)
	}
}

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
// inCard 为真时用于灰底改动卡片内（保留卡片内边距）；为假时用于步骤详情内（左缘直接对齐步骤标题和下方详情块）。
func filePathBar(c *ui.Context, path, label string, inCard bool) {
	if path == "" && label == "" {
		return
	}
	k := widget.Of(c)
	row := ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center)
	if inCard {
		row.Padding(4, 6, 2, 10)
	}
	row.Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Shrink(0)
		}
		if path != "" {
			ui.Text(c, path).Font(widget.Mono).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).
				SingleLine().Ellipsis("…").Tooltip(path).Grow(1).MinWidth(0)
			if widget.FlatButton(c, widget.IconCopy, locales.ChatCopyFilePath(), widget.FlatSM, widget.FlatIconSM).Clicked() {
				CopyFilePath(c, path)
			}
		}
	})
}
