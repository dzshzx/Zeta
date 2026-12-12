package accounts

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
	"github.com/dzshzx/Zeta/helper/reading"
)

func storeHome(t *testing.T) (*testHost, QuotaStore) {
	t.Helper()
	home := t.TempDir()
	return &testHost{t: t, home: home}, QuotaStore{Home: home}
}

func TestStoreKeepsQuotaPerAccount(t *testing.T) {
	h, s := storeHome(t)
	if snap, err := s.Get(); err != nil || snap != nil {
		t.Fatalf("没登录：%v %v", snap, err)
	}
	if snap, fresh, err := s.Usage([]byte(usageAnswer), now); err != nil || !fresh || len(snap.Windows) != 2 {
		t.Fatalf("%+v %v %v", snap, fresh, err)
	}
	if _, err := os.Stat(filepath.Join(h.home, quotaDir)); !os.IsNotExist(err) {
		t.Fatal("没登录时不该存")
	}

	h.login("uuid-a", "a@example.com", "max")
	if _, _, err := s.Usage([]byte(usageAnswer), now); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get()
	if err != nil || got == nil || len(got.Windows) != 2 || got.Windows[0].Label != "每周 · 全部模型" {
		t.Fatalf("存了再读：%+v %v", got, err)
	}

	h.login("uuid-b", "b@example.com", "pro")
	if got, _ := s.Get(); got != nil {
		t.Fatalf("新号不该看到旧号的额度：%+v", got)
	}
	h.login("uuid-a", "a@example.com", "max")
	if got, _ := s.Get(); got == nil {
		t.Fatal("换回来应还在")
	}
}

func TestStoreReportsPlanNameOfTheLogin(t *testing.T) {
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	if snap, _, err := s.Usage([]byte(usageAnswer), now); err != nil || snap.Plan != "" || snap.Subscription != "max" {
		t.Fatalf("资料里没有套餐名：%+v %v", snap, err)
	}

	h.setPlan("Ultra")
	snap, fresh, err := s.Usage([]byte(usageAnswer), now.Add(time.Minute))
	if err != nil || !fresh || snap.Plan != "Ultra" || snap.Subscription != "max" {
		t.Fatalf("Usage：%+v %v %v", snap, fresh, err)
	}
	if got, err := s.Get(); err != nil || got == nil || got.Plan != "Ultra" {
		t.Fatalf("Get：%+v %v", got, err)
	}
	if ev, changed, err := s.Event(event(0.5, "allowed", "allowed"), now.Add(2*time.Minute)); err != nil || !changed || ev.Plan != "Ultra" {
		t.Fatalf("Event：%+v %v %v", ev, changed, err)
	}

	old := snap
	old.Plan = ""
	if err := s.save("uuid-a", old); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(); got == nil || got.Plan != "Ultra" {
		t.Fatalf("旧快照没补上：%+v", got)
	}
	if ev, changed, err := s.Event(event(0.6, "allowed", "allowed"), now.Add(3*time.Minute)); err != nil || !changed || ev.Plan != "Ultra" {
		t.Fatalf("事件并进旧快照：%+v %v %v", ev, changed, err)
	}
	if err := s.save("uuid-a", old); err != nil {
		t.Fatal(err)
	}
	h.setPlan("Max")
	if got, _ := s.Get(); got == nil || got.Plan != "Max" {
		t.Fatalf("套餐变了：%+v", got)
	}
	if err := s.save("uuid-a", snap); err != nil {
		t.Fatal(err)
	}
	h.setPlan("")
	if got, _ := s.Get(); got == nil || got.Plan != "Ultra" {
		t.Fatalf("资料里没有时该留着已有的：%+v", got)
	}
}

func TestStoreUsageKeepsWindowsWhenAnswerIsEmpty(t *testing.T) {
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	if _, _, err := s.Usage([]byte(usageAnswer), now); err != nil {
		t.Fatal(err)
	}
	blocked, changed, err := s.Event(event(1.0, "rejected", "rejected"), now.Add(time.Second))
	if err != nil || !changed || !blocked.Blocked || len(blocked.Windows) != 3 {
		t.Fatalf("%+v %v %v", blocked, changed, err)
	}
	snap, fresh, err := s.Usage([]byte(`{"subscription_type":"max","rate_limits_available":true,"rate_limits":null}`), now.Add(time.Minute))
	if err != nil || fresh || len(snap.Windows) != 3 {
		t.Fatalf("这次没取到数时留着已有的：%+v %v %v", snap, fresh, err)
	}
	snap, fresh, err = s.Usage([]byte(usageAnswer), now.Add(2*time.Minute))
	if err != nil || !fresh || !snap.Blocked || len(snap.Windows) != 2 {
		t.Fatalf("取到新数时沿用被拒：%+v %v %v", snap, fresh, err)
	}
	if _, _, err := s.Usage([]byte(`{"models":[]}`), now); err != ErrNotUsage {
		t.Fatalf("别的应答：%v", err)
	}
	h.writeBytes(filepath.Join(quotaDir, filepath.Base(s.path("uuid-a"))), []byte("{"), 0o600)
	if got, err := s.Get(); err != nil || got != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestStoreRecordsWeeklyReadingsForAgentUsage(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	if _, _, err := s.Usage([]byte(usageAnswer), now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Event(event(0.25, "allowed", "allowed"), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Event(event(0.25, "allowed", "allowed"), now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	lines, bad, err := reading.ReadLog(reading.LogPath(reading.Dir(h.home), "claude-a"))
	if err != nil || bad != 0 {
		t.Fatalf("ReadLog err=%v bad=%d", err, bad)
	}
	var weekly []reading.Line
	for _, l := range lines {
		if l.EffectiveLimitID() == reading.Window && l.EffectiveWindowMinutes() == reading.WeeklyMinutes {
			weekly = append(weekly, l)
		}
	}
	if len(weekly) != 2 || weekly[0].Used != 86 || weekly[1].Used != 40 || weekly[0].Account != "claude-a" || weekly[0].AccountID != "uuid-a" || weekly[0].EffectiveStep() != 1 {
		t.Fatalf("seven_day 读数 = %+v，期望 86%% 与 40%%（带 claude-a、uuid-a 与 step=1）", weekly)
	}

	h.writeBytes(account.StateDir+"/current", []byte("claude-b\n"), 0o644)
	if _, _, err := s.Event(event(0.25, "allowed", "allowed"), now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reading.LogPath(reading.Dir(h.home), "claude-b")); err != nil {
		t.Errorf("换到 claude-b 后读数要记在它名下：%v", err)
	}

	h.writeBytes(account.StateDir+"/current", []byte("gw\n"), 0o644)
	h.writeBytes(account.TargetsDir+"/gw.json", []byte("{}"), 0o600)
	if _, _, err := s.Event(event(0.35, "allowed", "allowed"), now.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reading.LogPath(reading.Dir(h.home), "gw")); !os.IsNotExist(err) {
		t.Errorf("非账号目标不该写读数文件：%v", err)
	}
}

const noQuotaAnswer = `{"subscription_type":null,"rate_limits_available":false,"rate_limits":null}`

func (h *testHost) relogin(at time.Time) {
	h.t.Helper()
	h.login(h.liveUUID(), "a@example.com", "max")
	if err := os.Chtimes(filepath.Join(h.home, credentialsFile), at, at); err != nil {
		h.t.Fatal(err)
	}
}

func TestStoreDropsNoQuotaVerdictOnceCredentialsChange(t *testing.T) {
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	h.relogin(now.Add(-time.Hour))
	if snap, fresh, err := s.Usage([]byte(noQuotaAnswer), now); err != nil || !fresh || !snap.Unavailable {
		t.Fatalf("%+v %v %v", snap, fresh, err)
	}
	if got, err := s.Get(); err != nil || got == nil || !got.Unavailable {
		t.Fatalf("凭据没动过，判断该留着：%+v %v", got, err)
	}

	h.relogin(now.Add(time.Minute))
	if got, err := s.Get(); err != nil || got != nil {
		t.Fatalf("重新登录后不该还说没有订阅额度：%+v %v", got, err)
	}
	if ev, changed, err := s.Event(event(0.5, "allowed", "allowed"), now.Add(2*time.Minute)); err != nil || !changed || ev.Unavailable {
		t.Fatalf("%+v %v %v", ev, changed, err)
	}
	h.relogin(now.Add(time.Hour))
	if got, _ := s.Get(); got == nil || len(got.Windows) == 0 {
		t.Fatalf("有数的不该丢：%+v", got)
	}
}
