package acctrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/core"
)

type stubQuotaStore struct{ gets atomic.Int32 }

func (s *stubQuotaStore) Get() (*accounts.Snapshot, error) {
	s.gets.Add(1)
	return nil, nil
}
func (s *stubQuotaStore) Usage(accounts.Snapshot, time.Time) (accounts.Snapshot, bool, error) {
	return accounts.Snapshot{}, false, nil
}
func (s *stubQuotaStore) Event(accounts.RateLimitUpdate, time.Time) (accounts.Snapshot, bool, error) {
	return accounts.Snapshot{}, false, nil
}

// 登录完成经 accounts.watch 推，和额度订阅互不相干：没订阅额度照样收到，订阅了额度的推送里不带登录；
// 登录在客户端断线期间完成时，重新订阅就补推。
func TestLoginWatchIsIndependentOfQuota(t *testing.T) {
	store := &stubQuotaStore{}
	var last atomic.Pointer[clilogin.Saved]
	last.Store(&clilogin.Saved{})
	quota := NewQuotaWatch([]QuotaBackend{{Harness: "agy", Store: store, CurrentRelay: func() string { return "" }}}, nil)
	logins := NewLoginWatch([]LoginSource{
		{Harness: "codex", Last: func() clilogin.Saved { return clilogin.Saved{} }},
		{Harness: "agy", Last: func() clilogin.Saved { return *last.Load() }},
	})
	h := Handler{Quota: quota, Logins: logins}

	var mux core.Mux
	mux.Handle("quota.watch", h)
	mux.Handle("accounts.", h)
	dir := t.TempDir()
	paths := core.Paths{Socket: filepath.Join(dir, "core.sock"), Lock: filepath.Join(dir, "core.lock")}
	srv, err := core.Listen(paths, core.Info{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Serve(ctx, &mux, time.Minute) }()
	t.Cleanup(cancel)

	type client struct {
		conn net.Conn
		br   *bufio.Reader
	}
	dial := func() client {
		conn, _, err := core.DialAndHandshakeBefore(paths, time.Now().Add(core.StartWait))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return client{conn, bufio.NewReader(conn)}
	}
	read := func(c client) map[string]any {
		t.Helper()
		_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := c.br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("读推送：%v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("解 %q：%v", line, err)
		}
		return m
	}
	// send 发一个请求，返回应答之前收到的推送
	send := func(c client, req map[string]any) (pushes []map[string]any) {
		t.Helper()
		b, _ := json.Marshal(req)
		if _, err := c.conn.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		for {
			m := read(c)
			if m["id"] != nil {
				return pushes
			}
			pushes = append(pushes, m)
		}
	}
	call := func(c client, method string, watch bool) []map[string]any {
		t.Helper()
		return send(c, map[string]any{"id": "1", "method": method, "harness": "agy", "watch": watch})
	}
	wantLogin := func(m map[string]any, id, name string) {
		t.Helper()
		login, _ := m["login"].(map[string]any)
		if m["type"] != "accounts.login_saved" || m["harness"] != "agy" || login["id"] != id || login["name"] != name {
			t.Fatalf("推送 = %v，want %s %s", m, id, name)
		}
	}

	c := dial()
	if got := call(c, "accounts.watch", true); len(got) != 0 {
		t.Fatalf("还没有登录完成过，不该补推：%v", got)
	}
	last.Store(&clilogin.Saved{ID: "login-1", Name: "acct-a"})
	logins.Saved("agy")
	wantLogin(read(c), "login-1", "acct-a")
	if n := store.gets.Load(); n != 0 {
		t.Fatalf("推登录不该读额度，读了 %d 次", n)
	}

	quotaPushes := call(c, "quota.watch", true)
	if len(quotaPushes) != 1 || quotaPushes[0]["type"] != "quota.snapshot" || quotaPushes[0]["login"] != nil {
		t.Fatalf("额度推送不该带登录：%v", quotaPushes)
	}

	later := dial()
	got := send(later, map[string]any{"id": "1", "method": "accounts.watch"}) // 客户端连上时发的订阅不带参数
	if len(got) != 1 {
		t.Fatalf("订阅时该补推最近一次登录：%v", got)
	}
	wantLogin(got[0], "login-1", "acct-a")

	call(c, "accounts.watch", false)
	last.Store(&clilogin.Saved{ID: "login-2", Name: "acct-b"})
	logins.Saved("agy")
	wantLogin(read(later), "login-2", "acct-b")
	if got := call(c, "accounts.watch", false); len(got) != 0 {
		t.Fatalf("退订了还推：%v", got)
	}
}
