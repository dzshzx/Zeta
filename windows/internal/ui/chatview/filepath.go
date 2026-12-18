package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// OpenMarkdownLink 处理 Markdown 里的链接点击：file:// 链接直接复制文件路径，conversation: 协议留给会话跳转不走外部浏览器，
// 其余交给 fallback；未给 fallback 时仅对 ui.SafeToOpen 放行的安全网址（http、https、mailto）调用系统打开。
func OpenMarkdownLink(raw string, fallback func(string)) {
	OpenMarkdownLinkWith(raw, nil, fallback)
}

// OpenMarkdownLinkWith 处理 Markdown 里的链接点击：file:// 链接在提供 onOpenFile 时交由它处理，
// 未提供时保持直接复制文件路径；conversation: 协议留给会话跳转不走外部浏览器；
// 其余交给 fallback，未给 fallback 时仅对 ui.SafeToOpen 放行的安全网址（http、https、mailto）调用系统打开。
func OpenMarkdownLinkWith(raw string, onOpenFile, fallback func(string)) {
	openMarkdownLinkAt(raw, onOpenFile, nil, nil, fallback)
}

func openMarkdownLinkAt(raw string, onOpenFile func(string), openAt func(string, int, int), openConversation, fallback func(string)) {
	if ft, ok := sessionproto.ParseFileURL(raw); ok {
		if ft.StartLine > 0 && openAt != nil {
			openAt(ft.Path, ft.StartLine, ft.EndLine)
			return
		}
		if onOpenFile != nil {
			onOpenFile(ft.Path)
			return
		}
		CopyFilePath(ft.Path)
		return
	}
	if path, ok := hostlink.FileURLPath(raw); ok {
		if onOpenFile != nil {
			onOpenFile(path)
			return
		}
		CopyFilePath(path)
		return
	}
	if id, ok := sessionproto.ParseConversationURL(raw); ok {
		if openConversation != nil {
			openConversation(id)
		}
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
		ui.Current().OpenURL(raw)
	}
}

// CopyFilePath 把主机上的文件路径写入剪贴板，并弹出简短提示。
func CopyFilePath(path string) {
	copyWithToast(path, locales.ChatFilePathCopied())
}

// CopyFilePathItem 往右键菜单中加入「复制路径」项；path 为空时不添加。
func CopyFilePathItem(m *ui.Menu, path string) {
	copyMenuItem(m, locales.ChatCopyFilePath(), path, locales.ChatFilePathCopied())
}

func copyWithToast(value, toast string) {
	c := ui.Current()
	if value == "" {
		return
	}
	c.WriteClipboard(value)
	c.Toast(toast)
}

func copyMenuItem(m *ui.Menu, label, value, toast string) {
	if value == "" {
		return
	}
	m.Item(label).OnClick(func() {
		copyWithToast(value, toast)
	})
}

// MarkdownLinkMenu 构建 Markdown 超链接的右键菜单：file:// 链接提供「复制路径」，
// 安全网址（http、https、mailto）与合法 conversation:// 链接提供「复制链接」，末尾保留文本的「复制」与「全选」。
func MarkdownLinkMenu(m *ui.Menu, url string) {
	if ft, ok := sessionproto.ParseFileURL(url); ok {
		CopyFilePathItem(m, ft.Path)
		m.Separator()
	} else if path, ok := hostlink.FileURLPath(url); ok {
		CopyFilePathItem(m, path)
		m.Separator()
	} else if link, ok := copyableLink(url); ok {
		copyMenuItem(m, locales.ChatCopyLink(), link, locales.ChatLinkCopied())
		m.Separator()
	}
	m.EditItems()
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

func filePathBar(path, label string) ui.Element {
	if path == "" && label == "" {
		return ui.Element{}
	}
	k := widget.Of()
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))
	row.Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.NoShrink(true))
		}
		if path != "" {
			widget.PathLabel(path, widget.SizeBodyXS, k.Secondary).Style(s.Font(widget.Mono)).Tooltip(path)
			widget.FlatButton(widget.IconCopy, locales.ChatCopyFilePath(), widget.FlatSM).OnClick(func() {
				CopyFilePath(path)
			})
		}
	})
	return row
}
