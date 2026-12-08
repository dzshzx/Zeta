package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

// CopyLink 把超链接地址写入剪贴板，并弹出简短提示。
func CopyLink(c *ui.Context, url string) {
	if url == "" {
		return
	}
	c.Services().WriteClipboard(url)
	c.Toast(locales.ChatLinkCopied())
}

// CopyLinkItem 往右键菜单中加入「复制链接」项；url 为空时不添加。
func CopyLinkItem(c *ui.Context, m *ui.Menu, url string) {
	if url == "" {
		return
	}
	if m.Item(locales.ChatCopyLink()).Chosen() {
		CopyLink(c, url)
	}
}

// MarkdownLinkMenu 返回 Markdown 超链接右键菜单回调：file:// 链接提供「复制路径」，
// 安全网址（http、https、mailto）与合法 conversation:// 链接提供「复制链接」，末尾保留文本的「复制」与「全选」。
func MarkdownLinkMenu(ctx **ui.Context) func(m *ui.Menu, url string) {
	return func(m *ui.Menu, url string) {
		if ctx == nil || *ctx == nil {
			return
		}
		c := *ctx
		if path, ok := hostlink.FileURLPath(url); ok {
			CopyFilePathItem(c, m, path)
			m.Separator()
		} else if isCopyableLink(url) {
			CopyLinkItem(c, m, strings.TrimSpace(url))
			m.Separator()
		}
		m.EditItems()
	}
}

func isCopyableLink(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if ui.SafeToOpen(trimmed) {
		return true
	}
	_, ok := sessionproto.ParseConversationURL(trimmed)
	return ok
}

// filePathBar 是一行紧凑的文件路径条：可选的前置说明（新文件、已重写等）、单行等宽完整路径与右侧复制按钮。
// 返回行元素供调用方按需附加内边距（如灰底改动卡片内）。
func filePathBar(c *ui.Context, path, label string) ui.Element {
	if path == "" && label == "" {
		return ui.Element{}
	}
	k := widget.Of(c)
	row := ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center)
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
	return row
}
