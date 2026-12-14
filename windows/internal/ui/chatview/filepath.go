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
	OpenMarkdownLinkWith(c, raw, nil, fallback)
}

// OpenMarkdownLinkWith 处理 Markdown 里的链接点击：file:// 链接在提供 onOpenFile 时交由它处理，
// 未提供时保持直接复制文件路径；conversation: 协议留给会话跳转不走外部浏览器；
// 其余交给 fallback，未给 fallback 时仅对 ui.SafeToOpen 放行的安全网址（http、https、mailto）调用系统打开。
func OpenMarkdownLinkWith(c *ui.Context, raw string, onOpenFile, fallback func(string)) {
	if path, ok := hostlink.FileURLPath(raw); ok {
		if onOpenFile != nil {
			onOpenFile(path)
			return
		}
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
	copyWithToast(c, path, locales.ChatFilePathCopied())
}

// CopyFilePathItem 往右键菜单中加入「复制路径」项；path 为空时不添加。
func CopyFilePathItem(c *ui.Context, m *ui.Menu, path string) {
	copyMenuItem(c, m, locales.ChatCopyFilePath(), path, locales.ChatFilePathCopied())
}

func copyWithToast(c *ui.Context, value, toast string) {
	if value == "" {
		return
	}
	c.Services().WriteClipboard(value)
	c.Toast(toast)
}

func copyMenuItem(c *ui.Context, m *ui.Menu, label, value, toast string) {
	if value == "" {
		return
	}
	if m.Item(label).Chosen() {
		copyWithToast(c, value, toast)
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
		} else if link, ok := copyableLink(url); ok {
			copyMenuItem(c, m, locales.ChatCopyLink(), link, locales.ChatLinkCopied())
			m.Separator()
		}
		m.EditItems()
	}
}

func copyableLink(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if ui.SafeToOpen(trimmed) {
		return trimmed, true
	}
	if _, ok := sessionproto.ParseConversationURL(trimmed); ok {
		return trimmed, true
	}
	return "", false
}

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
				SingleLine().TruncateMiddle().Tooltip(path).Grow(1).MinWidth(0)
			if widget.FlatButton(c, widget.IconCopy, locales.ChatCopyFilePath(), widget.FlatSM, widget.FlatIconSM).Clicked() {
				CopyFilePath(c, path)
			}
		}
	})
	return row
}
