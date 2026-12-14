package harness

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSessionFilesByID(t *testing.T) {
	e := NewEnvAt(t.TempDir(), "zeta")
	const id = "019b1234-5678-7abc-def0-000000000099"
	upper := strings.ToUpper(id)
	const missing = "11111111-2222-3333-4444-555555555555"
	claude := filepath.Join(e.Root, "-project", id+".jsonl")
	agy := agystore.TranscriptPath(e.Agy, id)
	rollout := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T08-00-00-"+upper+".jsonl.zst")
	archive := filepath.Join(e.Home, ".codex", "archived_sessions", "rollout-2026-12-01T08-00-00-"+id+".jsonl")
	for _, path := range []string{claude, agy, rollout, archive} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("missing", path); err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{id, upper, missing, id}
	got := e.SessionFilesByID(t.Context(), ids)
	for key, want := range map[string][]string{id: {claude, agy, rollout, archive}, upper: {rollout, archive}, missing: nil} {
		if !slices.Equal(got[key], want) || !slices.Equal(e.SessionFilesNamed(key), want) {
			t.Fatalf("%q 查到 %v，期望 %v", key, got[key], want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if len(e.SessionFilesByID(ctx, ids)) != 0 {
		t.Fatal("取消后仍返回了结果")
	}
}

func TestNewEnvAtRootHome(t *testing.T) {
	e := NewEnvAt("/", "zeta")
	for _, tc := range []struct{ name, got, want string }{
		{"tilde", e.Tilde(), "/"},
		{"claude", e.Claude, "/.claude"},
		{"agy", e.Agy, "/.gemini/antigravity-cli"},
		{"root", e.Root, "/.claude/projects"},
		{"sessions", e.Sessions, "/.claude/sessions"},
		{"hosts", e.Hosts, "/.cache/zeta/hosts"},
		{"uploads", e.Uploads, "/.cache/zeta/files"},
		{"archive", e.Archive, "/.config/zeta/archived"},
		{"pinned", e.Pinned, "/.config/zeta/pinned"},
		{"order", e.Order, "/.config/zeta/order"},
		{"settings", e.Settings, "/.config/zeta/settings.json"},
		{"idle", e.Idle, "/.config/zeta/idle-minutes"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %q，want %q", tc.name, tc.got, tc.want)
		}
	}

	if a := For("claude").Accounts(e, "").(claudeAccounts); a.Home != "/" || a.Gate != e.AccountGate {
		t.Errorf("claude accounts.Host = {Home:%q Gate:%p}，want / and e.AccountGate", a.Home, a.Gate)
	}
	if s := For("claude").Quota(e).Store.(accounts.QuotaStore); s.Home != "/" {
		t.Errorf("claude accounts.QuotaStore.Home = %q，want /", s.Home)
	}
	if a := For("agy").Accounts(e, "").(*agy.Host); a.Home != "/" || a.Gate != e.AccountGate {
		t.Errorf("agy Host = {Home:%q Gate:%p}，want / and e.AccountGate", a.Home, a.Gate)
	}
	if s := For("agy").Quota(e).Store.(slotstore.QuotaStore); s.Home != "/" {
		t.Errorf("agy QuotaStore.Home = %q，want /", s.Home)
	}
	if a := For("codex").Accounts(e, "").(*codex.Host); a.Home != "/" || a.Gate != e.AccountGate {
		t.Errorf("codex Host = {Home:%q Gate:%p}，want / and e.AccountGate", a.Home, a.Gate)
	}
	if s := For("codex").Quota(e).Store.(slotstore.QuotaStore); s.Home != "/" {
		t.Errorf("codex QuotaStore.Home = %q，want /", s.Home)
	}

	for _, home := range []string{"/home/u", "/home/u/"} {
		u := NewEnvAt(home, "zeta-dev")
		if u.Agy != "/home/u/.gemini/antigravity-cli" {
			t.Errorf("NewEnvAt(%q).Agy = %q", home, u.Agy)
		}
		if u.Tilde() != "/home/u" {
			t.Errorf("NewEnvAt(%q).Tilde() = %q", home, u.Tilde())
		}
	}
}

func TestDetectDefaultHarnessPriority(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("ZETA_CLAUDE_BIN", "")
	t.Setenv("ZETA_AGY_BIN", "")
	t.Setenv("ZETA_CODEX_BIN", "")

	makeBin := func(home, name string) {
		t.Helper()
		dir := filepath.Join(home, ".local", "bin")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	bothHome := t.TempDir()
	makeBin(bothHome, "agy")
	makeBin(bothHome, "codex")
	makeBin(bothHome, "claude")
	if got := NewEnvAt(bothHome, "zeta").DetectDefaultHarness(); got != sessionproto.HarnessClaude {
		t.Fatalf("同时装有 claude/agy/codex 时应优先选 claude，实际 %q", got)
	}

	agyOnly := t.TempDir()
	makeBin(agyOnly, "agy")
	if got := NewEnvAt(agyOnly, "zeta").DetectDefaultHarness(); got != sessionproto.HarnessAgy {
		t.Fatalf("只装有 agy 时应选 agy，实际 %q", got)
	}

	emptyHome := t.TempDir()
	if got := NewEnvAt(emptyHome, "zeta").DetectDefaultHarness(); got != sessionproto.HarnessClaude {
		t.Fatalf("都未装时应回退 claude，实际 %q", got)
	}
}
