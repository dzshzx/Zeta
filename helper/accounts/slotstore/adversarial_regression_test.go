package slotstore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/acctlog"
)

func TestAdversarial_ResolveAccountNameProtectsUnmigratedBareSlot(t *testing.T) {
	rig := newTestRig(t, nil)
	barePath := rig.store.SlotPath(rig.home, rig.store.spec.Builtin)
	if err := os.MkdirAll(filepath.Dir(barePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(barePath, []byte("cred-account-A"), 0o600); err != nil {
		t.Fatal(err)
	}
	rig.writeCred(t, "cred-account-B")

	name, _, isRelay := rig.store.CurrentAccount(rig.home)
	if isRelay {
		t.Fatalf("不应识别为中转")
	}
	if name != "" {
		t.Fatalf("存在未迁裸槽位 %q 时，新账号不应被归入 %q（应返回空串防混账）", rig.store.spec.Builtin, name)
	}
}

func TestAdversarial_SlotstoreRelayReservesFirstSlot(t *testing.T) {
	rig := newTestRig(t, nil)
	first := acctlog.FirstSlot(rig.store.spec.Builtin)
	if err := rig.store.validRelay(accounts.RelayInput{
		Name:    first,
		BaseURL: "https://relay.example.com",
		Key:     "sk-test",
	}); err == nil {
		t.Fatalf("slotstore validRelay 应拒绝保留的首号默认名 %q", first)
	}
}
