package hub

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 同一台设备上两个对话共用一条还没连上的连接、同时在打开：前台那个失败、连接被丢掉后，
// 后台那个不能停在「打开中」，要在新连接上重开并把结果交给等它的人。
func TestSharedDeadConnFailureDoesNotStrandOtherOpening(t *testing.T) {
	d := hubtest.NewDevices()
	var (
		mu       sync.Mutex
		first    *hubtest.ChatLink
		enteredA = make(chan struct{})
		enteredB = make(chan struct{})
		releaseA = make(chan struct{})
		releaseB = make(chan struct{})
	)
	// 只有测试 goroutine 关这两个通道；中途失败时收尾放开还卡着的请求
	release := func(ch chan struct{}) {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
	t.Cleanup(func() { release(releaseA); release(releaseB) })
	d.OnChat = func(l *hubtest.ChatLink) {
		mu.Lock()
		if first == nil {
			first = l
		}
		isFirst := first == l
		mu.Unlock()
		// 不报连上：这条连接一次都没连上过
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method != "conv.open" {
				return nil, nil
			}
			switch {
			case c.Str("session") == "s-a":
				close(enteredA)
				<-releaseA
				return nil, errors.New("连不上 box：connection refused")
			case isFirst:
				close(enteredB)
				<-releaseB
				return nil, errors.New("和 zeta-helper serve 的连接已关闭")
			default:
				for _, line := range hubtest.Recorded("open", c.Conv()) {
					l.Push(line)
				}
				return nil, nil
			}
		})
	}
	ah := newAsyncHub(t, testPorts(d))
	var (
		convA, convB string
		doneB        bool
		errB         error
	)
	ah.do(func() {
		x, err := ah.hub.AddHost("box", "", d.Found("box"))
		if err != nil {
			t.Fatal(err)
		}
		convA = ah.hub.OpenSession(hostlink.Session{ID: "s-a", Backend: x.ID, Cwd: "/w"})
		convB = ah.hub.OpenBackground(BackgroundOpenSpec{Backend: x.ID, SessionID: "s-b", Cwd: "/w"}, func(_ string, err error) {
			doneB, errB = true, err
		})
	})
	<-enteredA
	<-enteredB

	// 前台的先失败：没连上过的连接被丢掉
	release(releaseA)
	ah.waitFor(t, 5*time.Second, "前台对话打开失败", func() bool {
		c := ah.hub.Conv(convA)
		return c != nil && !c.Opening && c.Problem != nil
	})
	// 旧连接上后台那个的请求随后也失败（连接已关）
	release(releaseB)
	ah.waitFor(t, 5*time.Second, "后台对话的打开结果", func() bool { return doneB })
	if errB != nil {
		t.Fatalf("后台对话打开失败：%v", errB)
	}
	ah.do(func() {
		c := ah.hub.Conv(convB)
		if c == nil || c.Opening || c.Conv == nil {
			t.Fatalf("后台对话没有就绪：%+v", c)
		}
	})
}
