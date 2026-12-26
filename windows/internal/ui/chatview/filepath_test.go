package chatview

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func linkCenter(t testing.TB, tt *ui.Tester, label string) ui.Point {
	t.Helper()
	link, ok := tt.AccessByRole(ui.RoleLink, label)
	if !ok {
		t.Fatalf("未找到链接 %q：%v", label, tt.AccessAll())
	}
	return link.Bounds.Center()
}

// 点击回答里的 file:// 链接直接复制去掉锚点的文件路径到剪贴板，不交给外部浏览器；普通网址照常走 OpenLink。
func TestFileLinkCopiesPath(t *testing.T) {
	var opened []string
	ch := New()
	ch.OpenLink = func(url string) { opened = append(opened, url) }
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a1",
		Text: "查看 [main.go](file:///home/u/proj/main.go#L10-L20) 与 [官网](https://example.com/doc)。",
	}})
	tt := newTester(t, ch, 700, 500, false)
	tt.SetClipboard("")

	tt.ClickAt(linkCenter(t, tt, "main.go"))
	if got := tt.Clipboard(); got != "/home/u/proj/main.go" {
		t.Fatalf("点击 file:// 链接后剪贴板 = %q, want %q", got, "/home/u/proj/main.go")
	}
	if len(opened) != 0 {
		t.Fatalf("file:// 链接不该走 OpenLink：%v", opened)
	}

	tt.ClickAt(linkCenter(t, tt, "官网"))
	if len(opened) != 1 || opened[0] != "https://example.com/doc" {
		t.Fatalf("普通链接 OpenLink = %v", opened)
	}
}

// 未设置 OpenLink 时，非安全协议（如 javascript:）与 # 锚点不会交给系统 OpenURL，且不写入剪贴板。
func TestUnsafeLinksBlockedWithoutOpenLink(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a2",
		Text: "危险 [脚本](javascript:alert(1)) 与 [本页](#sec) 与 [本地](file:///tmp/demo.txt)。",
	}})
	tt := newTester(t, ch, 700, 500, false)
	tt.SetClipboard("")

	tt.ClickAt(linkCenter(t, tt, "脚本"))
	tt.ClickAt(linkCenter(t, tt, "本页"))
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("非 file:// 链接不该写剪贴板：%q", got)
	}
	tt.ClickAt(linkCenter(t, tt, "本地"))
	if got := tt.Clipboard(); got != "/tmp/demo.txt" {
		t.Fatalf("file:// 链接剪贴板 = %q, want /tmp/demo.txt", got)
	}
}

func TestStepAndDiffCopyFilePath(t *testing.T) {
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w1",
		Steps: []items.Step{
			{
				Kind:   items.Tool,
				ID:     "s-read",
				Name:   "Read",
				Input:  json.RawMessage(`{"file_path":"/workspace/src/app.go"}`),
				Status: items.ToolSuccess,
				Result: "package main",
				Icon:   "file",
				Title:  "读取 app.go",
				Path:   "/workspace/src/app.go",
			},
			{
				Kind:   items.Tool,
				ID:     "s-edit",
				Name:   "Edit",
				Status: items.ToolSuccess,
				Icon:   "edit",
				Title:  "编辑 main.go",
				Path:   "/workspace/src/main.go",
				Diff: &items.Diff{
					Path:     "/workspace/src/main.go",
					Numbered: true,
					Hunks: []items.Hunk{{Lines: []items.Line{
						{Kind: items.Removed, Text: "old", Old: 1},
						{Kind: items.Added, Text: "new", New: 1},
					}}},
				},
			},
		},
	}})
	tt := newTester(t, ch, 700, 600, false)
	tt.SetClipboard("")
	uitest.Click(t, tt, "调用 2 个工具")

	uitest.Click(t, tt, "读取 app.go")
	uitest.Click(t, tt, "复制路径")
	if got := tt.Clipboard(); got != "/workspace/src/app.go" {
		t.Fatalf("Read 步骤复制路径 = %q, want %q", got, "/workspace/src/app.go")
	}

	// 收起 Read 再展开 Edit，验证文件改动卡片的路径栏复制按钮。
	uitest.Click(t, tt, "读取 app.go")
	uitest.Click(t, tt, "编辑 main.go")
	uitest.Click(t, tt, "复制路径")
	if got := tt.Clipboard(); got != "/workspace/src/main.go" {
		t.Fatalf("Edit 步骤复制路径 = %q, want %q", got, "/workspace/src/main.go")
	}
}

func TestConversationLinkAndThoughtRenderedText(t *testing.T) {
	const targetID = "11112222-aaaa-bbbb-cccc-1234567890ab"
	var openedLinks, openedConvs []string
	ch := New()
	ch.OpenLink = func(url string) { openedLinks = append(openedLinks, url) }
	ch.OpenConversation = func(id string) { openedConvs = append(openedConvs, id) }
	ch.SetItems([]items.Item{
		{
			Kind:         items.Thought,
			ID:           "t1",
			Text:         "先参考 [原会话](conversation://" + targetID + ")",
			RenderedText: "先参考 [原会话](conversation://" + targetID + ") 与 deadbeef",
		},
		{
			Kind:         items.Answer,
			ID:           "a1",
			Text:         "详情见 [目标对话](conversation://" + targetID + ")",
			RenderedText: "详情见 [目标对话](conversation://" + targetID + ")",
		},
	})
	tt := newTester(t, ch, 700, 500, false)

	tt.ClickAt(linkCenter(t, tt, "原会话"))
	tt.ClickAt(linkCenter(t, tt, "目标对话"))
	if len(openedLinks) != 0 {
		t.Fatalf("conversation:// 不应走 OpenLink：%v", openedLinks)
	}
	if len(openedConvs) != 2 || openedConvs[0] != targetID || openedConvs[1] != targetID {
		t.Fatalf("OpenConversation = %v, want [%s %s]", openedConvs, targetID, targetID)
	}
}

// 右键点击回答里的超链接时，https/mailto/conversation 链接提供「复制链接」，file:// 链接提供「复制路径」与「复制文件名」，
// 目录或根路径隐藏「复制文件名」，危险协议链接不提供复制项；菜单均保留文本的复制与全选。
func TestMarkdownLinkContextMenu(t *testing.T) {
	const targetID = "11112222-aaaa-bbbb-cccc-1234567890ab"
	const docURL = "https://example.com/docs/monthly-report"
	const mailURL = "mailto:team@example.com"
	ch := New()
	ch.SetItems([]items.Item{{
		Kind: items.Answer,
		ID:   "a-menu",
		Text: "查看 [月报文档](" + docURL + ")、[邮件](" + mailURL + ")、[会话](conversation://" + targetID + ")、[源码](file:///home/u/proj/main.go#L10)、[目录](file:///home/u/proj/) 与 [脚本](javascript:alert(1))。",
	}})
	tt := newTester(t, ch, 800, 500, false)
	tt.Frame()

	for _, tc := range []struct {
		label    string
		menuItem string
		want     string
	}{
		{"月报文档", locales.ChatCopyLink(), docURL},
		{"邮件", locales.ChatCopyLink(), mailURL},
		{"会话", locales.ChatCopyLink(), "conversation://" + targetID},
		{"源码", locales.ChatCopyFilePath(), "/home/u/proj/main.go"},
		{"源码", locales.ChatCopyFileName(), "main.go"},
	} {
		tt.SetClipboard("")
		tt.RightClickAt(linkCenter(t, tt, tc.label))
		gotItems := uitest.MenuItems(tt)
		if !slices.Contains(gotItems, tc.menuItem) {
			t.Fatalf("右键 %s 菜单 = %q，缺少 %q", tc.label, gotItems, tc.menuItem)
		}
		if tc.label == "源码" {
			pathIdx := slices.Index(gotItems, locales.ChatCopyFilePath())
			nameIdx := slices.Index(gotItems, locales.ChatCopyFileName())
			if pathIdx < 0 || nameIdx != pathIdx+1 {
				t.Fatalf("file:// 链接菜单顺序错误（期望复制路径后紧跟复制文件名）：%q", gotItems)
			}
		}
		if err := uitest.ChooseMenuItem(tt, tc.menuItem); err != nil {
			t.Fatalf("选择 %s 的 %q 失败：%v", tc.label, tc.menuItem, err)
		}
		if got := tt.Clipboard(); got != tc.want {
			t.Fatalf("复制 %s 后剪贴板 = %q, want %q", tc.label, got, tc.want)
		}
	}

	tt.RightClickAt(linkCenter(t, tt, "目录"))
	if got := uitest.MenuItems(tt); !slices.Contains(got, locales.ChatCopyFilePath()) || slices.Contains(got, locales.ChatCopyFileName()) {
		t.Fatalf("尾随斜杠目录链接应仅提供复制路径：%q", got)
	}
	tt.CloseMenu()

	tt.RightClickAt(linkCenter(t, tt, "脚本"))
	if got := uitest.MenuItems(tt); slices.Contains(got, locales.ChatCopyLink()) || slices.Contains(got, locales.ChatCopyFilePath()) || slices.Contains(got, locales.ChatCopyFileName()) {
		t.Fatalf("危险协议链接不应提供复制项：%q", got)
	}
	tt.CloseMenu()
}

func TestDocumentLinkContextMenu(t *testing.T) {
	const url = "https://example.com/report"
	doc := NewDocument()
	tt := tester.New(t, func() {
		c := ui.Current()
		c.SetTheme(widget.Theme(c.Theme().Dark))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			doc.View("文档链接：[工作月报](" + url + ")")
		})
	}, 600, 300)
	tt.Frame()
	tt.SetClipboard("")

	tt.RightClickAt(linkCenter(t, tt, "工作月报"))
	if err := uitest.ChooseMenuItem(tt, locales.ChatCopyLink()); err != nil {
		t.Fatalf("选择复制链接失败：%v", err)
	}
	if got := tt.Clipboard(); got != url {
		t.Fatalf("文档链接剪贴板 = %q, want %q", got, url)
	}
}

func TestSentAttachmentCopiesOriginalPath(t *testing.T) {
	const name = "2026年度预算与各项费用核对记录-内部评审-20260514.xlsx"
	const path = "/workspace/reports/" + name
	ch := New()
	ch.SetItems([]items.Item{{Kind: items.User, ID: "user", Files: []string{"@" + path, "@/workspace/docs/"}}})
	tt := newTester(t, ch, 760, 580, false)
	tt.Frame()
	uitest.Menu(t, tt, name, "复制路径")
	if got := tt.Clipboard(); got != path {
		t.Fatalf("复制结果为 %q", got)
	}
	uitest.Menu(t, tt, name, locales.ChatCopyFileName())
	if got := tt.Clipboard(); got != name {
		t.Fatalf("附件芯片复制文件名 = %q, want %q", got, name)
	}
	if err := tt.RightClick("docs"); err != nil {
		t.Fatalf("右键 docs：%v", err)
	}
	if got := uitest.MenuItems(tt); !slices.Contains(got, locales.ChatCopyFilePath()) || slices.Contains(got, locales.ChatCopyFileName()) {
		t.Fatalf("文件夹附件芯片不应提供复制文件名：%q", got)
	}
	if err := uitest.ChooseMenuItem(tt, locales.ChatCopyFilePath()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "/workspace/docs/" {
		t.Fatalf("文件夹路径 %q", got)
	}
}

// 只改变版本号，比较实际像素。读屏标签保留完整文件名，不能用来判断屏幕上是否看得出区别。
func TestSentFileNameKeepsSuffix(t *testing.T) {
	render := func(version string) []byte {
		name := "交付记录与各环境构建产物核对清单-候选发布版本-" + version + ".xlsx"
		ch := New()
		ch.SetItems([]items.Item{{Kind: items.User, ID: "user", Files: []string{"/tmp/" + name}}})
		tt := newTester(t, ch, 320, 180, false)
		tt.Frame()
		return tt.Image().Pix
	}
	if slices.Equal(render("20260514"), render("20260515")) {
		t.Fatal("聊天区仅剩 320 宽时，两个文件的版本号都被裁掉了")
	}
}
