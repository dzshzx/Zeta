package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
)

// 家目录为根目录（"/"）时，newEnvAt 拼出的所有路径（包括 agy 数据目录）都必须是绝对路径，
// 传给账号与额度后端的家目录也应保持为 "/" 而非空串。
func TestNewEnvAtRootHome(t *testing.T) {
	e := newEnvAt("/", "zeta")
	for _, tc := range []struct{ name, got, want string }{
		{"tilde", e.tilde(), "/"},
		{"claude", e.claude, "/.claude"},
		{"agy", e.agy, "/.gemini/antigravity-cli"},
		{"root", e.root, "/.claude/projects"},
		{"sessions", e.sessions, "/.claude/sessions"},
		{"hosts", e.hosts, "/.cache/zeta/hosts"},
		{"uploads", e.uploads, "/.cache/zeta/files"},
		{"archive", e.archive, "/.config/zeta/archived"},
		{"pinned", e.pinned, "/.config/zeta/pinned"},
		{"order", e.order, "/.config/zeta/order"},
		{"idle", e.idle, "/.config/zeta/idle-minutes"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %q，want %q", tc.name, tc.got, tc.want)
		}
	}

	// 各工具的账号和额度后端拿到的家目录应为 "/"，且三家都接入核心 accountGate。
	if a := harnessFor("claude").accounts(e, "").(claudeAccounts); a.Home != "/" || a.Gate != e.accountGate {
		t.Errorf("claude accounts.Host = {Home:%q Gate:%p}，want / and e.accountGate", a.Home, a.Gate)
	}
	if s := harnessFor("claude").quota(e).store.(accounts.QuotaStore); s.Home != "/" {
		t.Errorf("claude accounts.QuotaStore.Home = %q，want /", s.Home)
	}
	if a := harnessFor("agy").accounts(e, "").(*agy.Host); a.Home != "/" || a.Gate != e.accountGate {
		t.Errorf("agy Host = {Home:%q Gate:%p}，want / and e.accountGate", a.Home, a.Gate)
	}
	if s := harnessFor("agy").quota(e).store.(slotstore.QuotaStore); s.Home != "/" {
		t.Errorf("agy QuotaStore.Home = %q，want /", s.Home)
	}
	if a := harnessFor("codex").accounts(e, "").(*codex.Host); a.Home != "/" || a.Gate != e.accountGate {
		t.Errorf("codex Host = {Home:%q Gate:%p}，want / and e.accountGate", a.Home, a.Gate)
	}
	if s := harnessFor("codex").quota(e).store.(slotstore.QuotaStore); s.Home != "/" {
		t.Errorf("codex QuotaStore.Home = %q，want /", s.Home)
	}

	// 普通家目录（带或不带末尾斜杠）保持一致。
	for _, home := range []string{"/home/u", "/home/u/"} {
		u := newEnvAt(home, "zeta-dev")
		if u.agy != "/home/u/.gemini/antigravity-cli" {
			t.Errorf("newEnvAt(%q).agy = %q", home, u.agy)
		}
		if u.tilde() != "/home/u" {
			t.Errorf("newEnvAt(%q).tilde() = %q", home, u.tilde())
		}
	}
}
