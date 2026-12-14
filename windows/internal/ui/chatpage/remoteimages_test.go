package chatpage

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestAutoLoadRemoteImagesSetting(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	asked := make(chan string, 4)
	f.app.pane.list.LoadMarkdownImage = func(url string) ([]byte, error) {
		asked <- url
		return nil, nil
	}
	f.pushItems(`[{"kind":"answer","id":"a","text":"看这张：\n\n![远处](https://img.example.com/a.png)","answer_images":{"text":"看这张：","groups":[[{"kind":"remote","url":"https://img.example.com/a.png"}]]}}]`)
	f.see(t, "加载图片 · img.example.com")

	f.hub.Settings().SetAutoLoadRemoteImages(true)
	tester.Refresh(f.tt)
	select {
	case got := <-asked:
		if got != "https://img.example.com/a.png" {
			t.Errorf("取图：%q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("打开以后没去取：%q", f.tt.Texts())
	}
	f.tt.Frame()
	f.notSee(t, "加载图片 · img.example.com")
}
