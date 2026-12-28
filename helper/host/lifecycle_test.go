package host

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
)

func TestSpawnWaitsForOwnDaemon(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	const key = "stale"
	sock := mgr.sockPath(key)
	if err := os.MkdirAll(filepath.Dir(sock), 0700); err != nil {
		t.Fatal(err)
	}
	ln, err := ListenUnixSocket(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	mgr.HelperBin, err = exec.LookPath("false")
	if err != nil {
		t.Fatal(err)
	}
	err = mgr.spawnDaemon(StartOptions{Key: key, Cwd: home}, "agy", time.Now().Add(startReadyLimit))
	if said, ok := errors.AsType[*locales.Error](err); !ok || said.Key != "errHostExited" {
		t.Fatalf("把旧套接字当成新进程就绪：%v", err)
	}
}

// 最后一条连接已被内核接收，等监听关闭后才从 Accept 返回。
type pausedListener struct {
	net.Listener
	release chan net.Conn
	closed  chan struct{}
}

func (l pausedListener) Close() error { close(l.closed); return nil }
func (l pausedListener) Accept() (net.Conn, error) {
	if c, ok := <-l.release; ok {
		return c, nil
	}
	return nil, net.ErrClosed
}

func TestShutdownJoinsLastConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := pausedListener{release: make(chan net.Conn), closed: make(chan struct{})}
		d := &daemon{ln: l, exited: true}
		d.startAccepting()
		done := make(chan struct{})
		go func() { d.shutdown(detachGrace); close(done) }()
		<-l.closed
		synctest.Wait()
		if isClosed(done) {
			t.Error("最后一次接入尚未登记就已退出")
		}
		client, server := net.Pipe()
		defer client.Close()
		l.release <- server
		close(l.release)
		synctest.Wait()
		if isClosed(done) {
			t.Error("连接还在等首帧就已退出")
		}
		time.Sleep(detachGrace)
		synctest.Wait()
		if !isClosed(done) {
			t.Fatal("连接读超时后仍未退出")
		}
		if _, err := client.Write([]byte("x")); err == nil {
			t.Fatal("退出后连接仍能写入")
		}
	})
}

type pausedChild struct {
	childProc
	terminating, release chan struct{}
}

func (p pausedChild) Terminate() { close(p.terminating); <-p.release }

func TestShutdownJoinsStopSequence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		child := pausedChild{terminating: make(chan struct{}), release: make(chan struct{})}
		l := pausedListener{release: make(chan net.Conn), closed: make(chan struct{})}
		close(l.release)
		d := &daemon{ln: l, child: child, doneCh: make(chan struct{}), termGrace: time.Minute, stopGrace: time.Minute}
		d.inCond = sync.NewCond(&d.inMu)
		d.startAccepting()
		d.requestStop(false)
		<-child.terminating
		close(d.doneCh)
		done := make(chan struct{})
		go func() { d.shutdown(detachGrace); close(done) }()
		synctest.Wait()
		if isClosed(done) {
			t.Error("停止协程还在执行就返回了")
		}
		close(child.release)
		synctest.Wait()
		if !isClosed(done) {
			t.Fatal("停止协程返回后未退出")
		}
	})
}

func TestRPCSharesDialDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, peer := net.Pipe()
		defer c.Close()
		defer peer.Close()
		deadline := time.Now().Add(rpcTimeout)
		time.Sleep(dialTimeout)
		go func() { _, _ = bufio.NewReader(peer).ReadBytes('\n') }()
		if _, err := exchange(c, sockReq{Type: frameSnapshot}, deadline); !errors.Is(err, os.ErrDeadlineExceeded) || !time.Now().Equal(deadline) {
			t.Fatalf("拨号后重新计算了应答时限，超出 %s，错误 %v", time.Since(deadline), err)
		}
	})
}

func TestAttachDeadlineEndsAtConfirmation(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			c, peer := net.Pipe()
			defer peer.Close()
			go func() {
				_, _ = bufio.NewReader(peer).ReadBytes('\n')
				if confirm {
					_ = writeFrame(peer, sockResp{Type: frameAttached})
				}
			}()
			l, err := (&Manager{}).attachConn(c, "test", 1, false, nil, time.Now().Add(dialTimeout))
			if err != nil {
				t.Fatal(err)
			}
			defer l.Leave()
			if confirm {
				if _, ok := (<-l.Events()).(Attached); !ok {
					t.Fatal("没有收到附着确认")
				}
			}
			time.Sleep(dialTimeout)
			synctest.Wait()
			select {
			case event := <-l.Events():
				if exit, ok := event.(Exit); confirm || !ok || exit.Code != ExitDisconnected {
					t.Fatalf("已确认=%t，意外事件 %v", confirm, event)
				}
			default:
				if !confirm {
					t.Fatal("没有附着确认却一直等下去")
				}
			}
		})
	}
}

func TestReleaseWhileExitPending(t *testing.T) {
	d := &daemon{exited: true}
	d.requestStop(true)
	_, _, _, reason, _ := d.waitForLine(0, nil)
	if reason != ReasonReleased || d.stopStarted {
		t.Fatalf("退出帧原因 %q，重复停止 %t", reason, d.stopStarted)
	}
}

func TestExitedDaemonRejectsSnapshotAndAttach(t *testing.T) {
	d := &daemon{
		key:     "k",
		tracker: NewTracker("sess-1"),
		exited:  true,
	}
	for _, req := range []sockReq{{Type: frameSnapshot}, {Type: frameAttach, From: 1}} {
		c, peer := net.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer peer.Close()
			r := bufio.NewReader(peer)
			if req.Type == frameSnapshot {
				d.handleSnapshot(peer)
			} else {
				d.handleAttach(peer, r, req.From)
			}
		}()
		raw, err := bufio.NewReader(c).ReadBytes('\n')
		_ = c.Close()
		<-done
		if err != nil {
			t.Fatalf("req=%s read err: %v", req.Type, err)
		}
		var resp sockResp
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatalf("req=%s unmarshal: %v", req.Type, err)
		}
		if resp.Type != frameError {
			t.Fatalf("req=%s on exited daemon got %+v, want frameError", req.Type, resp)
		}
	}
}

func TestStartReplaceSkipsOldDaemonStillAnsweringSnapshot(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	cwd := t.TempDir()

	// 模拟未升级的旧版 daemon：收到 frameStop(wait=true) 后立即回 frameOK，但仍短暂保持 host.sock 响应 Snapshot。
	oldDir := HostDir(mgr.home(), mgr.name(), "first")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := ListenUnixSocket(filepath.Join(oldDir, SockFile))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var attachedOld atomic.Bool
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				raw, err := r.ReadBytes('\n')
				if err != nil {
					return
				}
				var req sockReq
				if json.Unmarshal(raw, &req) != nil {
					return
				}
				switch req.Type {
				case frameSnapshot:
					snap := Snapshot{Key: "first", Meta: Meta{Session: "sess-old-replace"}}
					_ = writeFrame(c, sockResp{Type: frameSnapshot, Snapshot: &snap})
				case frameStop:
					_ = writeFrame(c, sockResp{Type: frameOK})
				case frameAttach:
					attachedOld.Store(true)
				}
			}(conn)
		}
	}()

	s, err := mgr.Start(StartOptions{
		Key:     "fresh",
		Cwd:     cwd,
		Harness: bridgeproto.HarnessCodex,
		Args:    []string{"--resume", "sess-old-replace"},
		Replace: func(snap Snapshot) bool { return snap.Key == "first" },
	})
	if err != nil {
		t.Fatalf("Start fresh: %v", err)
	}
	defer s.Leave()
	defer func() { _ = mgr.Stop("fresh", true) }()

	att, ok := waitEvent(t, s.Events()).(Attached)
	if !ok || att.Joined || att.Key != "fresh" {
		t.Fatalf("Replace 应排除已替换旧实例并另起 fresh，实际: %#v", att)
	}
	if attachedOld.Load() {
		t.Fatal("Replace 不应再 attach 到已替换的旧实例 first")
	}
}

func TestStartJoinRetriesWhenCandidateRejectsAttach(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	cwd := t.TempDir()

	// 模拟普通复用路径：FindRunningSession 命中 dying 实例，但解锁后 attach 瞬间对方已退出拒接并删掉监听。
	dyingDir := HostDir(mgr.home(), mgr.name(), "dying")
	if err := os.MkdirAll(dyingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := ListenUnixSocket(filepath.Join(dyingDir, SockFile))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				raw, err := bufio.NewReader(c).ReadBytes('\n')
				if err != nil {
					return
				}
				var req sockReq
				if json.Unmarshal(raw, &req) != nil {
					return
				}
				switch req.Type {
				case frameSnapshot:
					snap := Snapshot{Key: "dying", Meta: Meta{Session: "sess-vanish"}}
					_ = writeFrame(c, sockResp{Type: frameSnapshot, Snapshot: &snap})
				case frameAttach:
					_ = writeFrame(c, sockResp{Type: frameError, Error: "exited"})
					_ = ln.Close()
				}
			}(conn)
		}
	}()

	s, err := mgr.Start(StartOptions{
		Key:     "newborn",
		Cwd:     cwd,
		Harness: bridgeproto.HarnessCodex,
		Args:    []string{"--resume", "sess-vanish"},
	})
	if err != nil {
		t.Fatalf("Start newborn: %v", err)
	}
	defer s.Leave()
	defer func() { _ = mgr.Stop("newborn", true) }()

	att, ok := waitEvent(t, s.Events()).(Attached)
	if !ok || att.Joined || att.Key != "newborn" {
		t.Fatalf("候选退出拒接后应重锁另起 newborn，实际: %#v", att)
	}
}
