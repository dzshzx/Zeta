package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

// closing 等到 g 已经关上（Close 开始了）：新的 Enter 拿到 ErrClosing。
func closing(g *Gate) {
	for {
		_, leave, err := g.Enter(context.Background())
		if err != nil {
			return
		}
		leave()
		runtime.Gosched()
	}
}

// 换号做到一半（pending.json 已写、凭据还没写）时核心要退出：Close 等它做完才返回，pending.json 不会留下；之后到的换号拒绝。
func TestGateCloseWaitsForSwitchInProgress(t *testing.T) {
	h := newHost(t)
	host := h.host()
	twoAccounts(t, h, host)

	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	host.writeJSON = func(path string, data any, mode os.FileMode) error {
		if filepath.Base(path) == ".credentials.json" {
			once.Do(func() { close(entered) })
			<-release
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		return os.WriteFile(path, raw, mode)
	}
	switched := make(chan error, 1)
	go func() { switched <- host.Switch(context.Background(), "claude-b") }()
	<-entered
	pending := filepath.Join(h.home, ".local/state/claude-switch/pending.json")
	if _, err := os.Stat(pending); err != nil {
		t.Fatalf("换号中途应有 pending.json：%v", err)
	}

	closed := make(chan struct{})
	go func() {
		host.Gate.Close()
		close(closed)
	}()
	closing(host.Gate)
	select {
	case <-closed:
		t.Fatal("换号还没做完 Close 就返回了")
	default:
	}
	close(release)
	<-closed
	if err := <-switched; err != nil {
		t.Fatalf("做到一半的换号：%v", err)
	}
	if _, err := os.Stat(pending); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("换号做完后 pending.json 还在：%v", err)
	}
	if h.liveUUID() != "uuid-b" {
		t.Fatal("没换成")
	}
	host.writeJSON = nil
	if err := host.Switch(context.Background(), "claude"); !errors.Is(err, ErrClosing) {
		t.Fatalf("关上以后换号：%v", err)
	}
	if _, err := host.PrepareLogin(context.Background()); !errors.Is(err, ErrClosing) {
		t.Fatalf("关上以后准备登录：%v", err)
	}
}

// 还在等本包的进程退出时核心要退出：不再等，没动登录就返回，Close 也跟着返回。
func TestGateCloseStopsWaitingForProcesses(t *testing.T) {
	h := newHost(t)
	host := h.host()
	host.Wait = time.Hour
	twoAccounts(t, h, host)
	mine := h.spawn("claude", "ZETA_HOST=zeta/host-1")
	h.register(mine, "idle")
	waiting := make(chan struct{})
	host.EndIdle = func() { close(waiting) } // 不结束它：换号会一直等下去
	switched := make(chan error, 1)
	go func() { switched <- host.Switch(context.Background(), "claude-b") }()
	<-waiting
	host.Gate.Close()
	if err := <-switched; !errors.Is(err, context.Canceled) {
		t.Fatalf("等进程时关上：%v", err)
	}
	if h.liveUUID() != "uuid-a" {
		t.Fatal("没换成的不该动登录")
	}
}

// nil 的 Gate 不拦也不等。
func TestNilGate(t *testing.T) {
	var g *Gate
	ctx, leave, err := g.Enter(context.Background())
	if err != nil || ctx == nil {
		t.Fatal(err)
	}
	leave()
	g.Close()
}
