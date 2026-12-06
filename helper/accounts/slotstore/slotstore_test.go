package slotstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/locales"
)

const fakeProcEnv = "ZETA_SLOTSTORE_TEST_FAKE_PROC"

func TestMain(m *testing.M) {
	if os.Getenv(fakeProcEnv) == "1" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		time.Sleep(150 * time.Millisecond)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeProc struct {
	pid   int
	stdin io.Closer
}

func spawnFakeProc(t *testing.T) fakeProc {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), fakeProcEnv+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	buf := make([]byte, len("ready\n"))
	if _, err := io.ReadFull(stdout, buf); err != nil || string(buf) != "ready\n" {
		t.Fatalf("假进程未就绪：%q %v", buf, err)
	}
	return fakeProc{pid: cmd.Process.Pid, stdin: stdin}
}

type testRig struct {
	home  string
	store *Store
	host  *Host
	quota QuotaStore

	mu    sync.Mutex
	procs []accounts.Proc
}

func newTestRig(t *testing.T, mutate func(*Spec)) *testRig {
	t.Helper()
	home := t.TempDir()
	rig := &testRig{home: home}
	spec := Spec{
		StateRelDir:     ".local/state/zeta-test-accounts",
		LockFile:        "state.lock",
		SlotsDir:        "tokens",
		SlotExt:         ".token",
		Builtin:         "eng",
		QuotaPrefix:     "eng",
		Subscription:    "testsub",
		DefaultPlan:     "TestPlan",
		DefaultDisplay:  "Test OAuth",
		RelayNameErr:    locales.Err("errCodexRelayName"),
		AccountInUseErr: locales.Err("errAgyAccountInUse"),
		LoginMissingErr: locales.Err("errLoginFailed"),
		BlockedElsewhere: func(others, othersBusy int) locales.Msg {
			return locales.M("errCodexBlockedElsewhere", "others", others, "othersBusy", othersBusy)
		},
		BlockedBoth: func(apps []locales.Msg, count, busy, others, othersBusy int) locales.Msg {
			return locales.M("errCodexBlockedBoth", "apps", apps, "count", count, "busy", busy, "others", others, "othersBusy", othersBusy)
		},
		DefaultRelayBaseURL: "https://api.example.com",
		RelayKeyEnv:         "TEST_API_KEY",
		RelayBaseURLEnv:     "TEST_BASE_URL",
		FetchModels: func(_ context.Context, baseURL, key string) ([]accounts.RelayModel, error) {
			return []accounts.RelayModel{{ID: "m1", DisplayName: baseURL + ":" + key[:2]}}, nil
		},
		ActiveCredPath: func(h string) string { return filepath.Join(h, ".eng", "cred") },
		ScanProcs: func(string) []accounts.Proc {
			rig.mu.Lock()
			defer rig.mu.Unlock()
			return slices.Clone(rig.procs)
		},
	}
	if mutate != nil {
		mutate(&spec)
	}
	rig.store = New(spec)
	rig.host = &Host{
		Store:   rig.store,
		Home:    home,
		Lang:    "zh-Hans",
		Package: "zeta-test",
		Gate:    accounts.NewGate(),
		Wait:    200 * time.Millisecond,
	}
	rig.quota = QuotaStore{Store: rig.store, Home: home}
	return rig
}

func (r *testRig) writeCred(t *testing.T, content string) {
	t.Helper()
	p := r.store.spec.ActiveCredPath(r.home)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *testRig) readCred(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(r.store.spec.ActiveCredPath(r.home))
	if err != nil {
		t.Fatalf("read cred: %v", err)
	}
	return string(data)
}

func wantLocaleKey(t *testing.T, err error, want string) {
	t.Helper()
	var said *locales.Error
	if !errors.As(err, &said) || said.Key != want {
		t.Fatalf("err = %v, want locale key %q", err, want)
	}
}

func TestAccountLifecycleSwitchRestoreAndLogout(t *testing.T) {
	rig := newTestRig(t, nil)
	ctx := context.Background()

	// 未命名活跃登录 -> Save -> 0600 槽位
	rig.writeCred(t, "cred-alpha")
	st, err := rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != "" || !st.Current.Current {
		t.Fatalf("List before Save = %+v (%v)", st.Current, err)
	}
	nameA, err := rig.host.Save(ctx)
	if err != nil || nameA != "eng" {
		t.Fatalf("Save = (%q, %v), want eng", nameA, err)
	}
	if fi, err := os.Stat(rig.store.SlotPath(rig.home, "eng")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("slot perm = %v (%v)", fi, err)
	}

	// PrepareLogin 移走活跃凭据；RestorePendingLogin 恢复前账号
	pending, err := rig.host.PrepareLogin(ctx)
	if err != nil || pending != "eng-b" {
		t.Fatalf("PrepareLogin = (%q, %v), want eng-b", pending, err)
	}
	if _, err := os.Stat(rig.store.spec.ActiveCredPath(rig.home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("PrepareLogin 应移除活跃凭据：%v", err)
	}
	rig.host.RestorePendingLogin()
	if got := rig.readCred(t); got != "cred-alpha" {
		t.Fatalf("RestorePendingLogin 后凭据 = %q", got)
	}

	// 完成第二个账号登录
	pending, err = rig.host.PrepareLogin(ctx)
	if err != nil || pending != "eng-b" {
		t.Fatalf("PrepareLogin 2 = (%q, %v)", pending, err)
	}
	rig.writeCred(t, "cred-beta")
	nameB, err := rig.host.FinishLogin(ctx, pending)
	if err != nil || nameB != "eng-b" {
		t.Fatalf("FinishLogin = (%q, %v)", nameB, err)
	}

	// 在用账号不可删除
	wantLocaleKey(t, rig.host.Remove(ctx, nameB), "errAgyAccountInUse")

	// 切回 A，再删 B，再 Logout
	if err := rig.host.Switch(ctx, nameA); err != nil {
		t.Fatalf("Switch A: %v", err)
	}
	if got := rig.readCred(t); got != "cred-alpha" {
		t.Fatalf("Switch A 后凭据 = %q", got)
	}
	if err := rig.host.Remove(ctx, nameB); err != nil {
		t.Fatalf("Remove B: %v", err)
	}
	if err := rig.host.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	st, err = rig.host.List(ctx)
	if err != nil || st.Current != nil {
		t.Fatalf("Logout 后应无活跃账号：%+v (%v)", st.Current, err)
	}
}

func TestRefreshSyncMigratesPlanAndQuotaSlot(t *testing.T) {
	rig := newTestRig(t, nil)
	ctx := context.Background()

	rig.writeCred(t, "cred-v1")
	name, err := rig.host.Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rig.store.SaveCurrentMeta(rig.home, "u@example.com", "Pro Plan")

	resetsAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	payload := []byte(`{"rate_limits_available":true,"subscription_type":"testsub","rate_limits":{"limits":[{"kind":"session","group":"session","percent":35,"resets_at":"` + resetsAt + `","is_active":true}]}}`)
	if _, fresh, err := rig.quota.Usage(payload, time.Now()); err != nil || !fresh {
		t.Fatalf("Usage: fresh=%v err=%v", fresh, err)
	}

	// 模拟引擎自动刷新凭据内容
	rig.writeCred(t, "cred-v2-refreshed")
	st, err := rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != name || st.Current.Plan != "Pro Plan" || st.Current.Email != "u@example.com" {
		t.Fatalf("刷新后身份或元数据丢失：%+v (%v)", st.Current, err)
	}
	if len(st.Accounts) != 1 {
		t.Fatalf("刷新后不应多出重复账号：%d", len(st.Accounts))
	}
	snap, err := rig.quota.Get()
	if err != nil || snap == nil || len(snap.Windows) != 1 || snap.Windows[0].Percent() != 35 {
		t.Fatalf("刷新后额度缓存未迁移：%+v (%v)", snap, err)
	}
}

func TestRelayValidationHasKeyRestoreAndCatalog(t *testing.T) {
	rig := newTestRig(t, nil)
	ctx := context.Background()

	// 保留名（与 Spec.Builtin 同名）及非法字符均使用 Spec.RelayNameErrKey 拒绝
	for _, badName := range []string{"eng", "Bad", "-x", strings.Repeat("a", 33)} {
		err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: badName, Key: "secret-1", Create: true})
		wantLocaleKey(t, err, "errCodexRelayName")
	}
	// 密钥含空白被拒绝
	wantLocaleKey(t, rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "bad key", Create: true}), "errRelayKey")

	// 手工在 relays/ 下放入保留名文件也必须被 listRelayNames 过滤
	if err := os.MkdirAll(rig.store.RelaysDir(rig.home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.store.RelayConfigPath(rig.home, "eng"), []byte(`{"name":"eng"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 保存中转并核对 List 返回 HasKey + KeyEditable
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{
		Name:    "gw",
		BaseURL: "https://relay.example.com",
		Key:     "key-xyz",
		Model:   "model-a",
		Create:  true,
	}); err != nil {
		t.Fatalf("SaveRelay: %v", err)
	}
	st, err := rig.host.List(ctx)
	if err != nil || len(st.Relays) != 1 {
		t.Fatalf("List relays = %+v (%v)", st.Relays, err)
	}
	if !st.Relays[0].HasKey || !st.Relays[0].KeyEditable || st.Relays[0].Current {
		t.Fatalf("Relay flags = %+v, want HasKey=true KeyEditable=true Current=false", st.Relays[0])
	}

	// 切换至中转、验证环境变量与目录，以及 PrepareLogin 取消后恢复回中转
	if err := rig.host.Switch(ctx, "gw"); err != nil {
		t.Fatalf("Switch gw: %v", err)
	}
	env := rig.store.ActiveRelayEnv(rig.home)
	if env["TEST_API_KEY"] != "key-xyz" || env["TEST_BASE_URL"] != "https://relay.example.com" {
		t.Fatalf("ActiveRelayEnv = %+v", env)
	}
	cat, err := rig.store.ReadModelCatalog(ctx, rig.home)
	if err != nil || cat.Relay != "gw" || cat.Model != "model-a" || len(cat.Models) != 1 {
		t.Fatalf("ReadModelCatalog = %+v (%v)", cat, err)
	}
	if _, err := rig.host.PrepareLogin(ctx); err != nil {
		t.Fatalf("PrepareLogin from relay: %v", err)
	}
	if rig.store.CurrentRelay(rig.home) != "" {
		t.Fatal("PrepareLogin 应先清除活跃中转")
	}
	rig.host.RestorePendingLogin()
	if got := rig.store.CurrentRelay(rig.home); got != "gw" {
		t.Fatalf("RestorePendingLogin 后中转 = %q, want gw", got)
	}

	// 在用中转不可删除；登出后可删除
	if err := rig.host.RemoveRelay(ctx, "gw"); !errors.Is(err, accounts.ErrRelayInUse) {
		t.Fatalf("RemoveRelay active = %v, want ErrRelayInUse", err)
	}
	if err := rig.host.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.host.RemoveRelay(ctx, "gw"); err != nil {
		t.Fatalf("RemoveRelay after logout: %v", err)
	}
}

func TestQuotaStoreIsolationAndEligibility(t *testing.T) {
	eligible := true
	rig := newTestRig(t, func(s *Spec) {
		s.InspectCred = func(home string) CredInfo {
			if _, ok := os.Stat(s.ActiveCredPath(home)); ok != nil {
				return CredInfo{}
			}
			return CredInfo{Valid: true, QuotaEligible: eligible, DisplayName: "Test", DefaultPlan: "TestPlan"}
		}
	})
	ctx := context.Background()

	rig.writeCred(t, "acct-1")
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	resetsAt := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	usageA := []byte(`{"rate_limits_available":true,"subscription_type":"testsub","rate_limits":{"limits":[{"kind":"session","group":"session","percent":15,"resets_at":"` + resetsAt + `","is_active":true}]}}`)
	if _, _, err := rig.quota.Usage(usageA, time.Now()); err != nil {
		t.Fatal(err)
	}

	// 切到新号 B 后，A 的额度不得串到 B
	pending, err := rig.host.PrepareLogin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rig.writeCred(t, "acct-2")
	if _, err := rig.host.FinishLogin(ctx, pending); err != nil {
		t.Fatal(err)
	}
	if got, err := rig.quota.Get(); err != nil || got != nil {
		t.Fatalf("新号 B 不应读到 A 的额度：%+v (%v)", got, err)
	}

	// 切回 A，应恢复 A 的额度缓存
	if err := rig.host.Switch(ctx, "eng"); err != nil {
		t.Fatal(err)
	}
	if got, err := rig.quota.Get(); err != nil || got == nil || got.Windows[0].Percent() != 15 {
		t.Fatalf("切回 A 后额度未恢复：%+v (%v)", got, err)
	}

	// 非订阅认证（如 API Key）不暴露 LoginStamp 与缓存额度
	eligible = false
	if stamp := rig.quota.LoginStamp(); stamp != "" {
		t.Fatalf("非订阅认证 LoginStamp = %q, want empty", stamp)
	}
	if got, err := rig.quota.Get(); err != nil || got != nil {
		t.Fatalf("非订阅认证 Get = %+v (%v), want nil", got, err)
	}
}

func TestGateWaitsForSwitchAndRejectsAfterClose(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	rig := newTestRig(t, func(s *Spec) {
		s.OnAuthChanged = func(string) {
			close(entered)
			<-release
		}
	})
	ctx := context.Background()

	rig.writeCred(t, "a1")
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}

	switchDone := make(chan error, 1)
	go func() { switchDone <- rig.host.Switch(ctx, "r1") }()
	<-entered

	closeDone := make(chan struct{})
	go func() {
		rig.host.Gate.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
		t.Fatal("Gate.Close 不应在换号落盘结束前返回")
	case <-time.After(30 * time.Millisecond):
	}

	close(release)
	if err := <-switchDone; err != nil {
		t.Fatalf("进行中的 Switch 应完成：%v", err)
	}
	<-closeDone

	// Gate 关闭后所有写操作立即返回 ErrClosing
	if err := rig.host.Switch(ctx, "eng"); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 Switch = %v, want ErrClosing", err)
	}
	if _, err := rig.host.Save(ctx); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 Save = %v, want ErrClosing", err)
	}
	if _, err := rig.host.PrepareLogin(ctx); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 PrepareLogin = %v, want ErrClosing", err)
	}
	if err := rig.host.Logout(ctx); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 Logout = %v, want ErrClosing", err)
	}
	if err := rig.host.Remove(ctx, "eng"); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 Remove = %v, want ErrClosing", err)
	}
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r2", Key: "k2", Create: true}); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 SaveRelay = %v, want ErrClosing", err)
	}
	if err := rig.host.RemoveRelay(ctx, "r1"); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("关闭后 RemoveRelay = %v, want ErrClosing", err)
	}
}

func TestBlockerAndWaitForOwnProcesses(t *testing.T) {
	rig := newTestRig(t, nil)
	ctx := context.Background()

	rig.writeCred(t, "a1")
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}

	// 1. 别处进程 -> 立即拒绝（errCodexBlockedElsewhere），List 带 Blocker
	rig.mu.Lock()
	rig.procs = []accounts.Proc{{PID: 1001, Owner: "", Status: "busy", Kind: "codex"}}
	rig.mu.Unlock()
	rig.host.Wait = time.Hour

	var busy *accounts.BusyError
	if err := rig.host.Switch(ctx, "r1"); !errors.As(err, &busy) || busy.Own || busy.Blocker.Key != "errCodexBlockedElsewhere" {
		t.Fatalf("elsewhere busy = %+v (%v)", busy, err)
	}
	if st, err := rig.host.List(ctx); err != nil || st.Blocker == "" || len(st.Procs) != 1 {
		t.Fatalf("List with blocker = %+v (%v)", st, err)
	}

	// 2. 另一个 Zeta 包 + 别处进程 -> errCodexBlockedBoth
	rig.mu.Lock()
	rig.procs = []accounts.Proc{
		{PID: 1001, Owner: "", Status: "idle"},
		{PID: 1002, Owner: "zeta-dev", Status: "busy"},
	}
	rig.mu.Unlock()
	busy = nil
	if err := rig.host.Switch(ctx, "r1"); !errors.As(err, &busy) || busy.Own || busy.Blocker.Key != "errCodexBlockedBoth" {
		t.Fatalf("both busy = %+v (%v)", busy, err)
	}

	// 3. 只有本包进程：EndIdle 触发退出，等真实子进程彻底退出后换号成功
	p := spawnFakeProc(t)
	start, _, ok := accounts.ReadProcStat(p.pid)
	if !ok {
		t.Fatal("fake proc missing")
	}
	rig.mu.Lock()
	rig.procs = []accounts.Proc{{PID: p.pid, Owner: "zeta-test", Status: "idle"}}
	rig.mu.Unlock()
	rig.host.Wait = 5 * time.Second
	rig.host.EndIdle = func() {
		_ = p.stdin.Close()
		rig.mu.Lock()
		rig.procs = nil // 模拟会话登记先消失、但真实进程晚 150ms 退出
		rig.mu.Unlock()
	}
	if err := rig.host.Switch(ctx, "r1"); err != nil {
		t.Fatalf("本包进程退出后应换号成功：%v", err)
	}
	if accounts.ProcAlive(p.pid, start) {
		t.Fatal("本包进程尚未退出就完成了换号")
	}

	// 4. 等本包进程退出期间 Gate 关闭 -> 立即返回 ErrClosing
	p2 := spawnFakeProc(t)
	rig.mu.Lock()
	rig.procs = []accounts.Proc{{PID: p2.pid, Owner: "zeta-test", Status: "idle"}}
	rig.mu.Unlock()
	rig.host.Wait = time.Hour
	rig.host.EndIdle = func() { go rig.host.Gate.Close() }
	if err := rig.host.Switch(ctx, "eng"); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("等待期间 Gate 关闭应返回 ErrClosing，got %v", err)
	}
}
