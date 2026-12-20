package chatpage

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func hasMenuItem(items []ui.AccessInfo, name string) bool {
	for _, a := range items {
		if a.Role == ui.RoleMenuItem && a.Name == name {
			return true
		}
	}
	return false
}

func TestCopySessionLink(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.click(t, "对话操作")
	if hasMenuItem(f.tt.AccessAll(), "复制对话链接") {
		t.Fatalf("空白新对话的菜单里有复制对话链接")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.push(`"session":"s9","cwd":"/home/box/web","harness":"agy"`)
	f.click(t, "对话操作")
	f.click(t, "复制对话链接")
	if got, want := f.tt.Clipboard(), "Antigravity conversation s9 | cwd: /home/box/web | host: box"; got != want {
		t.Errorf("剪贴板 %q，要的是 %q", got, want)
	}
}

func TestChatCopyShortcuts(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboard("原文")
	f.tt.Key(ui.Ctrl|ui.Alt, ui.KeyL)
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != "原文" {
		t.Fatalf("新对话没有可复制的链接，却写入了 %q", got)
	}
	f.push(`"cwd":"/srv/project"`)
	f.tt.Type("选中的消息")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Key(ui.Cmd, ui.KeyC)
	if got := f.tt.Clipboard(); got != "选中的消息" {
		t.Fatalf("普通复制被目录快捷键覆盖，剪贴板 %q", got)
	}
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != "/srv/project" {
		t.Fatalf("工作目录 %q", got)
	}
	f.push(`"session":"s9","cwd":"/home/box/web","harness":"agy"`)
	f.tt.Key(ui.Ctrl|ui.Alt, ui.KeyL)
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != "Antigravity conversation s9 | cwd: /home/box/web | host: box" {
		t.Fatalf("对话链接 %q", got)
	}
}

func TestCopyLastCodeCommand(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboard("保留我")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeySemicolon)
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != "保留我" {
		t.Fatalf("没有可用代码时剪贴板被写成 %q", got)
	}
	f.pushItems(`[{"id":"a","kind":"answer","text":"示例\n\n~~~go\nvalue := 42\n~~~\n"}]`)
	f.click(t, "消息")
	f.tt.Type("请补全")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeySemicolon)
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != "value := 42\n" || f.app.pane.draft != "请补全" {
		t.Fatalf("快捷键复制 %q，草稿 %q", got, f.app.pane.draft)
	}
	f.tt.SetClipboard("")
	f.click(t, "对话操作")
	f.click(t, "复制最后一个代码块")
	if got := f.tt.Clipboard(); got != "value := 42\n" {
		t.Fatalf("菜单复制 %q", got)
	}
}
