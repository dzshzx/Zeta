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
	// 没登录时照样读出来，只是不存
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

	// 换了号：读不到上一个号的；换回来还在
	h.login("uuid-b", "b@example.com", "pro")
	if got, _ := s.Get(); got != nil {
		t.Fatalf("新号不该看到旧号的额度：%+v", got)
	}
	h.login("uuid-a", "a@example.com", "max")
	if got, _ := s.Get(); got == nil {
		t.Fatal("换回来应还在")
	}
}

// 额度的套餐名取在用登录的 planDisplayName：get_usage 只报订阅类型 max，分不出 Max 与 Ultra。读和事件并进的结果也带着它，
// 没有套餐名的旧快照读出来时补上；登录资料里没有时，留着快照里已有的。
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

	// 存着的快照没有套餐名（旧版本存的）：读出来补上，不用等下一次 get_usage
	old := snap
	old.Plan = ""
	if err := s.save("uuid-a", old); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(); got == nil || got.Plan != "Ultra" {
		t.Fatalf("旧快照没补上：%+v", got)
	}
	// 事件并进没有套餐名的旧快照：推给客户端的那份也带着，不先露出订阅类型再变
	if ev, changed, err := s.Event(event(0.6, "allowed", "allowed"), now.Add(3*time.Minute)); err != nil || !changed || ev.Plan != "Ultra" {
		t.Fatalf("事件并进旧快照：%+v %v %v", ev, changed, err)
	}
	if err := s.save("uuid-a", old); err != nil {
		t.Fatal(err)
	}
	// 套餐变了（升级、降级）：以登录资料的为准
	h.setPlan("Max")
	if got, _ := s.Get(); got == nil || got.Plan != "Max" {
		t.Fatalf("套餐变了：%+v", got)
	}
	// 登录资料里没有套餐名：快照里已有的留着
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
	// 被拒的状态只有事件里有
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
	// 坏了的文件当作没有
	h.writeBytes(filepath.Join(quotaDir, filepath.Base(s.path("uuid-a"))), []byte("{"), 0o600)
	if got, err := s.Get(); err != nil || got != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

// 收到的额度快照同步写入结构化读数日志：按 claude-switch 切换记录分账号，非账号目标不写，同窗口重复值不重记。
func TestStoreRecordsWeeklyReadingsForAgentUsage(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	h, s := storeHome(t)
	h.login("uuid-a", "a@example.com", "max")
	if _, _, err := s.Usage([]byte(usageAnswer), now); err != nil {
		t.Fatal(err)
	}
	// 事件的每周窗口（0.4，即 40%）重置得比 get_usage 那份晚：算新的周期，记一行；重复事件去重不记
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

	// 非账号目标（中转）不记读数
	h.writeBytes(account.StateDir+"/current", []byte("gw\n"), 0o644)
	h.writeBytes(account.TargetsDir+"/gw.json", []byte("{}"), 0o600)
	if _, _, err := s.Event(event(0.35, "allowed", "allowed"), now.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reading.LogPath(reading.Dir(h.home), "gw")); !os.IsNotExist(err) {
		t.Errorf("非账号目标不该写读数文件：%v", err)
	}
}

// noQuotaAnswer 是没有订阅登录的进程（没登录、令牌已失效被清掉、走密钥）答的 get_usage。
const noQuotaAnswer = `{"subscription_type":null,"rate_limits_available":false,"rate_limits":null}`

// relogin 重写凭据文件，修改时刻定在 at：重新登录、换号、令牌续期都会这样。
func (h *testHost) relogin(at time.Time) {
	h.t.Helper()
	h.login(h.liveUUID(), "a@example.com", "max")
	if err := os.Chtimes(filepath.Join(h.home, credentialsFile), at, at); err != nil {
		h.t.Fatal(err)
	}
}

// 进程答「这种登录没有订阅额度」是照它自己起来时的登录状态说的：凭据在那以后重写过（重新登录），这句判断就不算数，
// 读出来是还没有数，不再说这个号没有订阅额度；凭据没动过时照旧算数。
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
	// 对话里来了事件：从头并起，不带着那句过时的判断
	if ev, changed, err := s.Event(event(0.5, "allowed", "allowed"), now.Add(2*time.Minute)); err != nil || !changed || ev.Unavailable {
		t.Fatalf("%+v %v %v", ev, changed, err)
	}
	// 有窗口的数不看凭据：续期令牌不会让它们作废
	h.relogin(now.Add(time.Hour))
	if got, _ := s.Get(); got == nil || len(got.Windows) == 0 {
		t.Fatalf("有数的不该丢：%+v", got)
	}
}
