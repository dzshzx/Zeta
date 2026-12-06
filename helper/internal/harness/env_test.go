package harness

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
)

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
