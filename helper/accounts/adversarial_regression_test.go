package accounts

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
)

// TestAdversarial_SavePersistsAccountsJSON 验证首次登录在 accounts.json 缺失时，Host.Save 会将首号落盘。
func TestAdversarial_SavePersistsAccountsJSON(t *testing.T) {
	th := newHost(t)
	th.login("uuid-first-login", "first@example.com", "max")

	name, err := th.host().Save(context.Background())
	if err != nil {
		t.Fatalf("Host.Save: %v", err)
	}
	if name != account.Default {
		t.Fatalf("期望首号为 %q，实际 %q", account.Default, name)
	}
	data, err := os.ReadFile(filepath.Join(th.home, ".local/state/claude-switch/accounts.json"))
	if err != nil {
		t.Fatalf("Host.Save 后应落盘 accounts.json: %v", err)
	}
	var accts map[string]string
	if err := json.Unmarshal(data, &accts); err != nil {
		t.Fatalf("解析 accounts.json 失败: %v", err)
	}
	if accts[account.Default] != "uuid-first-login" {
		t.Fatalf("accounts.json 未记录 %s -> uuid-first-login，实际=%+v", account.Default, accts)
	}
}

// TestAdversarial_RelayReservesFirstSlot 验证中转名保留 <prefix>-a（claude-a）。
func TestAdversarial_RelayReservesFirstSlot(t *testing.T) {
	if err := validRelay(RelayInput{
		Name:    account.Default,
		BaseURL: "https://relay.example.com",
		Key:     "sk-test",
	}); err == nil {
		t.Fatalf("validRelay 应拒绝保留的首号默认名 %q", account.Default)
	}
}
