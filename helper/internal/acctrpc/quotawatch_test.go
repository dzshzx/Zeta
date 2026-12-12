package acctrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/core"
)

type stubQuotaStore struct {
	mu       sync.Mutex
	snap     *accounts.Snapshot
	getCalls int
}

func (s *stubQuotaStore) Get() (*accounts.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getCalls++
	return s.snap, nil
}
func (s *stubQuotaStore) Usage([]byte, time.Time) (accounts.Snapshot, bool, error) {
	return accounts.Snapshot{}, false, nil
}
func (s *stubQuotaStore) Event([]byte, time.Time) (accounts.Snapshot, bool, error) {
	return accounts.Snapshot{}, false, nil
}

func TestQuotaWatchDeliversLoginSavedWithoutQuotaSubscription(t *testing.T) {
	store := &stubQuotaStore{}
	var loginMu sync.Mutex
	var lastLogin clilogin.Saved

	qw := NewQuotaWatch([]QuotaBackend{{
		Harness:      "claude",
		Store:        store,
		CurrentRelay: func() string { return "" },
		LastLogin: func() clilogin.Saved {
			loginMu.Lock()
			defer loginMu.Unlock()
			return lastLogin
		},
	}}, func(name string) string {
		if name == "" {
			return "claude"
		}
		return name
	})

	h := Handler{
		Quota: qw,
		HandleFn: func(_ context.Context, method, _ string, _ json.RawMessage) (any, error) {
			if method == "accounts.login_start" {
				return map[string]string{"url": "https://example.test/oauth", "id": "login-42"}, nil
			}
			return map[string]any{}, nil
		},
	}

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

	conn, _, err := core.DialExisting(paths)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	br := bufio.NewReader(conn)
	send := func(v any) {
		b, _ := json.Marshal(v)
		if _, err := conn.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	readMap := func() map[string]any {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read failed: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("unmarshal %q: %v", line, err)
		}
		return m
	}

	loginMu.Lock()
	lastLogin = clilogin.Saved{ID: "login-old", Name: "acct-old"}
	loginMu.Unlock()

	send(map[string]any{"id": "1", "method": "accounts.login_start", "harness": "claude"})
	readMap()
	send(map[string]any{"id": "2", "method": "quota.watch", "harness": "claude", "watch": false})
	readMap()

	store.mu.Lock()
	store.snap = &accounts.Snapshot{UpdatedAt: time.Now()}
	store.mu.Unlock()
	qw.ChangedFor("claude")
	store.mu.Lock()
	if store.getCalls != 0 {
		store.mu.Unlock()
		t.Fatalf("仅剩 loginClients 时 ChangedFor 不应调用 store.Get()，实际调用 %d 次", store.getCalls)
	}
	store.mu.Unlock()

	loginMu.Lock()
	lastLogin = clilogin.Saved{ID: "login-42", Name: "acct-new"}
	loginMu.Unlock()
	qw.ChangedFor("claude")

	msg := readMap()
	if msg["type"] != "quota.snapshot" || msg["harness"] != "claude" || msg["login_only"] != true {
		t.Fatalf("expected quota.snapshot login_only push, got %v", msg)
	}
	loginObj, _ := msg["login"].(map[string]any)
	if loginObj == nil || loginObj["id"] != "login-42" || loginObj["name"] != "acct-new" {
		t.Fatalf("expected login-42/acct-new in push, got %v", msg)
	}

	send(map[string]any{"id": "3", "method": "accounts.login_start", "harness": "claude"})
	readMap()
	qw.AbortedFor("claude")
	loginMu.Lock()
	lastLogin = clilogin.Saved{ID: "login-99", Name: "acct-other"}
	loginMu.Unlock()
	qw.ChangedFor("claude")

	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
	store.mu.Lock()
	store.snap = &accounts.Snapshot{UpdatedAt: time.Now().Add(time.Minute)}
	store.mu.Unlock()
	qw.ChangedFor("claude")
	if line, err := br.ReadBytes('\n'); err == nil {
		t.Fatalf("expected no further quota push after login completed/aborted, got %s", line)
	} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatalf("unexpected read error: %v", err)
	}
}
