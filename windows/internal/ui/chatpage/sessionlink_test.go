package chatpage

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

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
