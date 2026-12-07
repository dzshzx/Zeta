package chatview

import (
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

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
	tt := newTester(ch, 700, 500, false)
	tt.SetClipboard("")

	mustClick(t, tt, "main.go")
	if got := tt.Clipboard(); got != "/home/u/proj/main.go" {
		t.Fatalf("点击 file:// 链接后剪贴板 = %q, want %q", got, "/home/u/proj/main.go")
	}
	if len(opened) != 0 {
		t.Fatalf("file:// 链接不该走 OpenLink：%v", opened)
	}

	mustClick(t, tt, "官网")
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
	tt := newTester(ch, 700, 500, false)
	tt.SetClipboard("")

	mustClick(t, tt, "脚本")
	mustClick(t, tt, "本页")
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("非 file:// 链接不该写剪贴板：%q", got)
	}
	mustClick(t, tt, "本地")
	if got := tt.Clipboard(); got != "/tmp/demo.txt" {
		t.Fatalf("file:// 链接剪贴板 = %q, want /tmp/demo.txt", got)
	}
}

// 展开文件改动卡片与读写文件步骤后，点路径栏里的「复制路径」把完整路径写入剪贴板。
func TestStepAndDiffCopyFilePath(t *testing.T) {
	ch := New()
	ch.ExpandWork = true
	ch.SetItems([]items.Item{{
		Kind: items.Work,
		ID:   "w1",
		Steps: []items.Step{
			{
				Kind:   items.Tool,
				ID:     "s-read",
				Name:   "Read",
				Input:  map[string]any{"file_path": "/workspace/src/app.go"},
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
	tt := newTester(ch, 700, 600, false)
	tt.SetClipboard("")

	mustClick(t, tt, "读取 app.go")
	mustClick(t, tt, "复制路径")
	if got := tt.Clipboard(); got != "/workspace/src/app.go" {
		t.Fatalf("Read 步骤复制路径 = %q, want %q", got, "/workspace/src/app.go")
	}

	// 收起 Read 再展开 Edit，验证文件改动卡片的路径栏复制按钮。
	mustClick(t, tt, "读取 app.go")
	mustClick(t, tt, "编辑 main.go")
	mustClick(t, tt, "复制路径")
	if got := tt.Clipboard(); got != "/workspace/src/main.go" {
		t.Fatalf("Edit 步骤复制路径 = %q, want %q", got, "/workspace/src/main.go")
	}
}

// 思考条目与回答一样优先渲染 RenderedText，点击合法的 conversation:// 链接只走 OpenConversation，不交给 OpenLink。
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
	tt := newTester(ch, 700, 500, false)

	mustClick(t, tt, "原会话")
	mustClick(t, tt, "目标对话")
	if len(openedLinks) != 0 {
		t.Fatalf("conversation:// 不应走 OpenLink：%v", openedLinks)
	}
	if len(openedConvs) != 2 || openedConvs[0] != targetID || openedConvs[1] != targetID {
		t.Fatalf("OpenConversation = %v, want [%s %s]", openedConvs, targetID, targetID)
	}
}
