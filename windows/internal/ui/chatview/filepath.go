package chatview

import (
	"net/url"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// fileLinkTarget 认 file:// 链接；带行号的规范写法认不出时，再认 Windows 盘符与 UNC 路径。
func fileLinkTarget(raw string) (sessionproto.FileTarget, bool) {
	if ft, ok := sessionproto.ParseFileURL(raw); ok {
		// file:///C:/a.txt 的盘符前多出一个斜杠
		if local, ok := hostlink.FileURLPath((&url.URL{Scheme: "file", Path: ft.Path}).String()); ok {
			ft.Path = local
		}
		return ft, true
	}
	path, ok := hostlink.FileURLPath(raw)
	return sessionproto.FileTarget{Path: path}, ok
}

// openMarkdownLinkAt 处理 Markdown 里的链接点击：file:// 链接交给 openAt（带行号时）或 onOpenFile，都没有就复制文件路径；
// conversation: 协议留给会话跳转，不走外部浏览器；其余交给 fallback，未给 fallback 时仅对 ui.SafeToOpen 放行的
// 安全网址（http、https、mailto）调用系统打开。
func openMarkdownLinkAt(raw string, onOpenFile func(string), openAt func(string, int, int), openConversation, fallback func(string)) {
	if ft, ok := fileLinkTarget(raw); ok {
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

// CopyFilePathItem 往右键菜单中加入「复制路径」项（供工作区目录等已知目录场景）；path 为空时不添加。
func CopyFilePathItem(m *ui.Menu, path string) {
	copyMenuItem(m, locales.ChatCopyFilePath(), path, locales.ChatFilePathCopied())
}

// CopyFilePathAndNameItems 往右键菜单中加入「复制路径」，路径含可复制文件名时紧跟「复制文件名」；path 为空时不添加。
func CopyFilePathAndNameItems(m *ui.Menu, path string) {
	CopyFilePathItem(m, path)
	if name := hostlink.CopyableFileName(path); name != "" {
		copyMenuItem(m, locales.ChatCopyFileName(), name, locales.ChatFileNameCopied())
	}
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

// MarkdownLinkMenu 构建 Markdown 超链接的右键菜单：file:// 链接提供「复制路径」与「复制文件名」，
// 安全网址（http、https、mailto）与合法 conversation:// 链接提供「复制链接」，末尾保留文本的「复制」与「全选」。
func MarkdownLinkMenu(m *ui.Menu, url string) {
	if ft, ok := fileLinkTarget(url); ok {
		if rawPath, ok := hostlink.FileURLPath(url); ok && hostlink.CopyableFileName(rawPath) == "" {
			CopyFilePathItem(m, ft.Path)
		} else {
			CopyFilePathAndNameItems(m, ft.Path)
		}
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

func pathBar(path, label string, onOpen func(string), pathCopyIcon *ui.SVG, copyContent func() string, copiedAt *time.Time) ui.Element {
	if path == "" && label == "" && copyContent == nil {
		return ui.Element{}
	}
	k := widget.Of()
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))
	row.Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.NoShrink(true))
		}
		if path != "" {
			pl := widget.PathLabel(path, widget.SizeBodyXS, k.Secondary).Style(s.Font(widget.Mono)).Tooltip(path)
			if onOpen != nil {
				p := path
				pl.Style(widget.PointerCursor()).OnClick(func() { onOpen(p) })
			}
		} else if copyContent != nil {
			ui.Spacer()
		}
		if path != "" || copyContent != nil {
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if path != "" {
					widget.FlatButton(pathCopyIcon, locales.ChatCopyFilePath(), widget.FlatSM).OnClick(func() {
						CopyFilePath(path)
					})
				}
				if copyContent != nil {
					if copiedAt == nil {
						copiedAt = new(time.Time)
					}
					widget.FlatCopyButton(copiedAt, locales.ChatCopyDiffContent(), copyContent, widget.FlatSM)
				}
			})
		}
	})
	return row
}

func filePathBar(path, label string, onOpen func(string)) ui.Element {
	return pathBar(path, label, onOpen, widget.IconCopy, nil, nil)
}

// fileChangePathBar 是文件改动卡片的顶栏：左侧标签与路径，右侧并列两个不同纯图标按钮
// （复制路径用 IconLink，复制改动内容用 IconCopy/FlatCopyButton）。
func fileChangePathBar(path, label string, onOpen func(string), copyContent func() string, copiedAt *time.Time) ui.Element {
	return pathBar(path, label, onOpen, widget.IconLink, copyContent, copiedAt)
}
