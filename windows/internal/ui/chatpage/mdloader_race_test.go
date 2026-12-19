package chatpage

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
)

func TestChatPaneAndSubagentLoaderAtomicRace(t *testing.T) {
	p := newChatPane(&hub.Chat{ConvID: "c1"}, nil)
	sessionFn := paneSessionFn(p)

	// 初始未绑定 mdLoader 时应安全返回 errMarkdownImageUnbound。
	if _, err := p.list.LoadMarkdownImage("/a.png"); !errors.Is(err, errMarkdownImageUnbound) {
		t.Fatalf("未绑定 mdLoader 时应返回 errMarkdownImageUnbound，实际 %v", err)
	}

	v := &subagentView{list: chatview.New()}
	v.list.LoadMarkdownImage = func(target string) ([]byte, error) {
		if fn := v.mdLoader.Load(); fn != nil && *fn != nil {
			return (*fn)(target)
		}
		return nil, errMarkdownImageUnbound
	}

	const workers = 4
	const iters = 300
	var wg sync.WaitGroup
	stop := make(chan struct{})

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = sessionFn()
					_, _ = p.list.LoadMarkdownImage("/img.png")
					_, _ = v.list.LoadMarkdownImage("/sub.png")
				}
			}
		}()
	}

	for i := range iters {
		sid := fmt.Sprintf("session-%d", i)
		p.src = &hub.Chat{ConvID: "c1", Session: hostlink.Session{ID: sid}}
		p.syncSessionID()
		var fn func(string) ([]byte, error)
		if i%3 != 0 {
			tag := sid
			fn = func(target string) ([]byte, error) { return []byte(tag + ":" + target), nil }
		}
		p.mdLoader.Store(&fn)
		v.mdLoader.Store(&fn)
	}
	close(stop)
	wg.Wait()

	if got := sessionFn(); got != fmt.Sprintf("session-%d", iters-1) {
		t.Fatalf("sessionID 最终值不符：got=%q", got)
	}
}
