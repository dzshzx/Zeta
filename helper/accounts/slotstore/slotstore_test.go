package slotstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/internal/proctest"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/reading"
)

const fakeProcEnv = "ZETA_SLOTSTORE_TEST_FAKE_PROC"

func TestMain(m *testing.M) {
	if os.Getenv(fakeProcEnv) == "1" {
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeProc struct {
	pid   int
	stdin io.Closer
	cmd   *exec.Cmd
}

func spawnFakeProc(t *testing.T) fakeProc {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), fakeProcEnv+"=1")
	pid, stdin := proctest.Start(t, cmd)
	return fakeProc{pid: pid, stdin: stdin, cmd: cmd}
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
		ScanProcs: func(context.Context, string) []accounts.Proc {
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

	rig.writeCred(t, "cred-alpha")
	st, err := rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != "" || !st.Current.Current {
		t.Fatalf("List before Save = %+v (%v)", st.Current, err)
	}
	nameA, err := rig.host.Save(ctx)
	if err != nil || nameA != "eng-a" {
		t.Fatalf("Save = (%q, %v), want eng-a", nameA, err)
	}
	if fi, err := os.Stat(rig.store.SlotPath(rig.home, "eng-a")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("slot perm = %v (%v)", fi, err)
	}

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

	pending, err = rig.host.PrepareLogin(ctx)
	if err != nil || pending != "eng-b" {
		t.Fatalf("PrepareLogin 2 = (%q, %v)", pending, err)
	}
	rig.writeCred(t, "cred-beta")
	nameB, err := rig.host.FinishLogin(ctx, pending)
	if err != nil || nameB != "eng-b" {
		t.Fatalf("FinishLogin = (%q, %v)", nameB, err)
	}

	wantLocaleKey(t, rig.host.Remove(ctx, nameB), "errAgyAccountInUse")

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

	resetsAt := time.Now().Add(time.Hour).UTC()
	w := accounts.NewPercentWindow("session", "session", "", "", 300, 1, 35, resetsAt)
	w.Active = true
	payload := accounts.Snapshot{Subscription: "testsub", Windows: []accounts.Window{w}}
	if _, fresh, err := rig.quota.Usage(payload, time.Now()); err != nil || !fresh {
		t.Fatalf("Usage: fresh=%v err=%v", fresh, err)
	}

	rig.writeCred(t, "cred-v2-refreshed")
	st, err := rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != name || st.Current.Plan != "Pro Plan" || st.Current.Email != "u@example.com" {
		t.Fatalf("刷新后身份或元数据丢失：%+v (%v)", st.Current, err)
	}
	if len(st.Accounts) != 1 {
		t.Fatalf("刷新后不应多出重复账号：%d", len(st.Accounts))
	}
	snap, err := rig.quota.Get()
	if err != nil || snap == nil || len(snap.Windows) != 1 || coreapi.FormatPercent(snap.Windows[0].Used*100, snap.Windows[0].Step) != "35" {
		t.Fatalf("刷新后额度缓存未迁移：%+v (%v)", snap, err)
	}
}

func TestRelayValidationHasKeyRestoreAndCatalog(t *testing.T) {
	rig := newTestRig(t, nil)
	ctx := context.Background()

	for _, badName := range []string{"eng", "Bad", "-x", strings.Repeat("a", 33)} {
		err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: badName, Key: "secret-1", Create: true})
		wantLocaleKey(t, err, "errCodexRelayName")
	}
	wantLocaleKey(t, rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "bad key", Create: true}), "errRelayKey")

	if err := os.MkdirAll(rig.store.RelaysDir(rig.home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.store.RelayConfigPath(rig.home, "eng"), []byte(`{"name":"eng"}`), 0o600); err != nil {
		t.Fatal(err)
	}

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
	resetsAt := time.Now().Add(time.Hour).UTC()
	w := accounts.NewPercentWindow("session", "session", "", "", 300, 1, 15, resetsAt)
	w.Active = true
	usageA := accounts.Snapshot{Subscription: "testsub", Windows: []accounts.Window{w}}
	if _, _, err := rig.quota.Usage(usageA, time.Now()); err != nil {
		t.Fatal(err)
	}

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

	if err := rig.host.Switch(ctx, "eng-a"); err != nil {
		t.Fatal(err)
	}
	if got, err := rig.quota.Get(); err != nil || got == nil || coreapi.FormatPercent(got.Windows[0].Used*100, got.Windows[0].Step) != "15" {
		t.Fatalf("切回 A 后额度未恢复：%+v (%v)", got, err)
	}

	eligible = false
	if stamp := rig.quota.LoginStamp(); stamp != "" {
		t.Fatalf("非订阅认证 LoginStamp = %q, want empty", stamp)
	}
	if got, err := rig.quota.Get(); err != nil || got != nil {
		t.Fatalf("非订阅认证 Get = %+v (%v), want nil", got, err)
	}
}

func TestGateWaitsForSwitchAndRejectsAfterClose(t *testing.T) {
	synctest.Test(t, testGateWaitsForSwitchAndRejectsAfterClose)
}

func testGateWaitsForSwitchAndRejectsAfterClose(t *testing.T) {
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

	synctest.Wait()
	if _, leave, err := rig.host.Gate.Enter(ctx); !errors.Is(err, accounts.ErrClosing) {
		if leave != nil {
			leave()
		}
		t.Error("换号未完成时仍应拒绝新请求")
	}
	select {
	case <-closeDone:
		t.Error("Gate.Close 不应在换号落盘结束前返回")
	default:
	}

	close(release)
	if err := <-switchDone; err != nil {
		t.Fatalf("进行中的 Switch 应完成：%v", err)
	}
	<-closeDone

	if err := rig.host.Switch(ctx, "eng-a"); !errors.Is(err, accounts.ErrClosing) {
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
	if err := rig.host.Remove(ctx, "eng-a"); !errors.Is(err, accounts.ErrClosing) {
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
	synctest.Test(t, testBlockerAndWaitForOwnProcesses)
}

func testBlockerAndWaitForOwnProcesses(t *testing.T) {
	rig := newTestRig(t, nil)
	ctx := context.Background()

	rig.writeCred(t, "a1")
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}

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
		rig.mu.Lock()
		rig.procs = nil
		rig.mu.Unlock()
	}
	done := make(chan error, 1)
	go func() { done <- rig.host.Switch(t.Context(), "r1") }()
	synctest.Wait()
	select {
	case err := <-done:
		t.Fatalf("进程还在就结束了换号：%v", err)
	default:
	}
	_ = p.stdin.Close()
	if e := p.cmd.Wait(); e != nil {
		t.Fatal(e)
	}
	if err := <-done; err != nil {
		t.Fatalf("进程退出后换号：%v", err)
	}
	if accounts.ProcAlive(p.pid, start) {
		t.Fatal("本包进程尚未退出就完成了换号")
	}

	p2 := spawnFakeProc(t)
	rig.mu.Lock()
	rig.procs = []accounts.Proc{{PID: p2.pid, Owner: "zeta-test", Status: "idle"}}
	rig.mu.Unlock()
	rig.host.Wait = time.Hour
	rig.host.EndIdle = func() { go rig.host.Gate.Close() }
	if err := rig.host.Switch(ctx, "eng-a"); !errors.Is(err, accounts.ErrClosing) {
		t.Fatalf("等待期间 Gate 关闭应返回 ErrClosing，got %v", err)
	}
}

type jsonTestCred struct {
	AccountID string `json:"account_id"`
	Token     string `json:"access_token"`
}

func newAccountIDTestRig(t *testing.T) *testRig {
	t.Helper()
	return newTestRig(t, func(s *Spec) {
		s.ParseCred = func(data []byte) CredInfo {
			var c jsonTestCred
			if json.Unmarshal(data, &c) != nil || c.Token == "" {
				return CredInfo{}
			}
			return CredInfo{
				Valid:         true,
				QuotaEligible: true,
				AccountID:     c.AccountID,
				DisplayName:   "Test OAuth",
				DefaultPlan:   "TestPlan",
			}
		}
	})
}

func quotaCacheFileNames(t *testing.T, home string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, quotaRelDir))
	if err != nil {
		t.Fatalf("ReadDir quota cache: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names
}

func readCachedQuotaFile(t *testing.T, path string) cachedQuota {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var c cachedQuota
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	return c
}

func assertSlotContent(t *testing.T, rig *testRig, name, want string) {
	t.Helper()
	got, err := os.ReadFile(rig.store.SlotPath(rig.home, name))
	if err != nil || string(got) != want {
		t.Fatalf("槽位 %s 内容 = %q (%v), want %q", name, string(got), err, want)
	}
}

func writeCachedQuotaFile(t *testing.T, cacheDir, name, acct string, used float64, ts time.Time) {
	t.Helper()
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(cachedQuota{
		Account: acct,
		Snapshot: accounts.Snapshot{
			Subscription: "testsub",
			Windows:      []accounts.Window{{Kind: "session", Group: "session", Used: used}},
			UpdatedAt:    ts,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStableAccountIDRefreshWritebackAndNoOrphans(t *testing.T) {
	rig := newAccountIDTestRig(t)
	ctx := context.Background()

	const (
		credA1 = `{"account_id":"acct-alpha","access_token":"tok-a-v1"}`
		credA2 = `{"account_id":"acct-alpha","access_token":"tok-a-v2"}`
		credA3 = `{"account_id":"acct-alpha","access_token":"tok-a-v3"}`
		credB1 = `{"account_id":"acct-beta","access_token":"tok-b-v1"}`
		credC1 = `{"account_id":"acct-gamma","access_token":"tok-c-v1"}`
	)
	keyA := AccountKey("acct-alpha", "")

	rig.writeCred(t, credA1)
	nameA, err := rig.host.Save(ctx)
	if err != nil || nameA != "eng-a" {
		t.Fatalf("Save A = (%q, %v), want eng-a", nameA, err)
	}
	rig.store.SaveCurrentMeta(rig.home, "alpha@example.com", "Pro Plan")

	resetsAt := time.Now().Add(time.Hour).UTC()
	w := accounts.NewPercentWindow("session", "session", "", "", 300, 1, 35, resetsAt)
	w.Active = true
	usageA := accounts.Snapshot{Subscription: "testsub", Windows: []accounts.Window{w}}
	if _, fresh, err := rig.quota.Usage(usageA, time.Now()); err != nil || !fresh {
		t.Fatalf("Usage A: fresh=%v err=%v", fresh, err)
	}
	if rig.quota.LoginStamp() != keyA || rig.store.ActiveAccountID(rig.home) != keyA || rig.store.SlotAccountID(rig.home, nameA) != keyA {
		t.Fatalf("初始身份键异常：stamp=%q active=%q slot=%q want=%q",
			rig.quota.LoginStamp(), rig.store.ActiveAccountID(rig.home), rig.store.SlotAccountID(rig.home, nameA), keyA)
	}

	rig.writeCred(t, credA2)
	st, err := rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != nameA || st.Current.Plan != "Pro Plan" || st.Current.Email != "alpha@example.com" {
		t.Fatalf("List after refresh = %+v (%v)", st.Current, err)
	}
	assertSlotContent(t, rig, nameA, credA2)
	wantCacheFiles := []string{"eng-" + keyA + ".json", "eng.json"}
	if got := quotaCacheFileNames(t, rig.home); !slices.Equal(got, wantCacheFiles) || rig.quota.LoginStamp() != keyA {
		t.Fatalf("刷新后缓存或 stamp 异常：files=%v stamp=%q", got, rig.quota.LoginStamp())
	}
	if c := readCachedQuotaFile(t, rig.quota.slotPathByKey(keyA)); c.Account != keyA {
		t.Fatalf("cachedQuota.Account = %q, want %q", c.Account, keyA)
	}

	pending, err := rig.host.PrepareLogin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rig.writeCred(t, credB1)
	if nameB, err := rig.host.FinishLogin(ctx, pending); err != nil || nameB != "eng-b" {
		t.Fatalf("FinishLogin B = (%q, %v)", nameB, err)
	}
	if err := rig.host.Switch(ctx, nameA); err != nil {
		t.Fatal(err)
	}
	if got := rig.readCred(t); got != credA2 {
		t.Fatalf("切回 A 后未恢复刷新令牌：%q", got)
	}
	if snap, err := rig.quota.Get(); err != nil || snap == nil || coreapi.FormatPercent(snap.Windows[0].Used*100, snap.Windows[0].Step) != "35" {
		t.Fatalf("切回 A 后额度丢失：%+v (%v)", snap, err)
	}

	verifyReloginAndExternalSwitch(t, rig, nameA, credA3, credC1)
}

func verifyReloginAndExternalSwitch(t *testing.T, rig *testRig, nameA, credA3, credC1 string) {
	t.Helper()
	ctx := context.Background()

	if _, err := rig.host.PrepareLogin(ctx); err != nil {
		t.Fatal(err)
	}
	rig.writeCred(t, credA3)
	if relogged, err := rig.host.FinishLogin(ctx, ""); err != nil || relogged != nameA {
		t.Fatalf("FinishLogin relogin A = (%q, %v), want %q", relogged, err, nameA)
	}
	assertSlotContent(t, rig, nameA, credA3)
	if st, err := rig.host.List(ctx); err != nil || len(st.Accounts) != 2 {
		t.Fatalf("重登同一账号不应新增重复槽位：%+v (%v)", st.Accounts, err)
	}

	rig.writeCred(t, credC1)
	if st, err := rig.host.List(ctx); err != nil || st.Current == nil || st.Current.Name != "" {
		t.Fatalf("不同 AccountID 应识别为未归档活跃账号：%+v (%v)", st.Current, err)
	}
	assertSlotContent(t, rig, nameA, credA3)
}

func TestUpgradeMigrationMigratesPlansQuotaAndCleansOrphans(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	rig := newAccountIDTestRig(t)
	credA1 := `{"account_id":"acct-alpha","access_token":"tok-a-legacy"}`
	credA2 := `{"account_id":"acct-alpha","access_token":"tok-a-refreshed"}`
	credB1 := `{"account_id":"acct-beta","access_token":"tok-b-legacy"}`

	if err := os.MkdirAll(rig.store.SlotsDirPath(rig.home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.store.SlotPath(rig.home, "eng"), []byte(credA1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.store.SlotPath(rig.home, "eng-b"), []byte(credB1), 0o600); err != nil {
		t.Fatal(err)
	}
	rig.writeCred(t, credA2)

	fpA1, okA := rig.store.FileFingerprint(rig.store.SlotPath(rig.home, "eng"))
	fpB1, okB := rig.store.FileFingerprint(rig.store.SlotPath(rig.home, "eng-b"))
	if !okA || !okB {
		t.Fatalf("missing fps: okA=%v okB=%v", okA, okB)
	}
	oldKeyA, oldKeyB := PlanKey(fpA1), PlanKey(fpB1)
	newKeyA, newKeyB := AccountKey("acct-alpha", fpA1), AccountKey("acct-beta", fpB1)

	ds := DiskState{
		Current: "eng",
		Accounts: map[string]SavedMeta{
			"eng":   {DisplayName: "Test OAuth", Email: "a@example.com"},
			"eng-b": {DisplayName: "Test OAuth", Email: "b@example.com"},
		},
		Plans: map[string]string{oldKeyA: "Alpha Pro", oldKeyB: "Beta Ultra"},
	}
	if err := rig.store.saveDiskState(rig.home, ds); err != nil {
		t.Fatal(err)
	}

	cacheDir := filepath.Join(rig.home, quotaRelDir)
	writeCachedQuotaFile(t, cacheDir, "eng-"+oldKeyA+".json", oldKeyA, 0.42, now)
	writeCachedQuotaFile(t, cacheDir, "eng.json", oldKeyA, 0.42, now)
	writeCachedQuotaFile(t, cacheDir, "eng-"+oldKeyB+".json", oldKeyB, 0.77, now)
	writeCachedQuotaFile(t, cacheDir, "eng-0000111122223333.json", "0000111122223333", 0.10, now.Add(-time.Hour))
	writeCachedQuotaFile(t, cacheDir, "eng-deadbeefcafebabe.json", "deadbeefcafebabe", 0.20, now.Add(-2*time.Hour))
	for _, keep := range []string{
		"other-0000111122223333.json",
		"abcdef0123456789.json",
		"eng-custom.json",
		"eng-sub-0000111122223333.json",
	} {
		if err := os.WriteFile(filepath.Join(cacheDir, keep), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	snap, err := rig.quota.Get()
	if err != nil || snap == nil || snap.Plan != "Alpha Pro" || len(snap.Windows) != 1 || coreapi.FormatPercent(snap.Windows[0].Used*100, snap.Windows[0].Step) != "42" {
		t.Fatalf("首次 Get 迁移失败：%+v (%v)", snap, err)
	}

	verifyMigratedState(t, rig, oldKeyA, oldKeyB, newKeyA, newKeyB)
}

func verifyMigratedState(t *testing.T, rig *testRig, oldKeyA, oldKeyB, newKeyA, newKeyB string) {
	t.Helper()
	gotDS := rig.store.LoadDiskState(rig.home)
	if gotDS.Plans[newKeyA] != "Alpha Pro" || gotDS.Plans[newKeyB] != "Beta Ultra" ||
		gotDS.Plans[oldKeyA] != "" || gotDS.Plans[oldKeyB] != "" {
		t.Fatalf("迁移后 plans = %+v", gotDS.Plans)
	}
	if c := readCachedQuotaFile(t, rig.quota.slotPathByKey(newKeyA)); c.Account != newKeyA || coreapi.FormatPercent(c.Windows[0].Used*100, c.Windows[0].Step) != "42" {
		t.Fatalf("新键 A 缓存异常：%+v", c)
	}
	if c := readCachedQuotaFile(t, rig.quota.activePath()); c.Account != newKeyA || coreapi.FormatPercent(c.Windows[0].Used*100, c.Windows[0].Step) != "42" {
		t.Fatalf("活跃镜像缓存未更新 Account：%+v", c)
	}
	if c := readCachedQuotaFile(t, rig.quota.slotPathByKey(newKeyB)); c.Account != newKeyB || coreapi.FormatPercent(c.Windows[0].Used*100, c.Windows[0].Step) != "77" {
		t.Fatalf("新键 B 缓存异常：%+v", c)
	}
	wantFiles := []string{
		"abcdef0123456789.json",
		"eng-" + newKeyA + ".json",
		"eng-" + newKeyB + ".json",
		"eng-custom.json",
		"eng-sub-0000111122223333.json",
		"eng.json",
		"other-0000111122223333.json",
	}
	slices.Sort(wantFiles)
	if got := quotaCacheFileNames(t, rig.home); !slices.Equal(got, wantFiles) {
		t.Fatalf("迁移清理后缓存目录 = %v, want %v", got, wantFiles)
	}
	if err := rig.host.Switch(context.Background(), "eng-b"); err != nil {
		t.Fatal(err)
	}
	if snapB, err := rig.quota.Get(); err != nil || snapB == nil || snapB.Plan != "Beta Ultra" || coreapi.FormatPercent(snapB.Windows[0].Used*100, snapB.Windows[0].Step) != "77" {
		t.Fatalf("切到 B 后额度异常：%+v (%v)", snapB, err)
	}
}

func TestUpgradeMigrationExistingNewKey(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		oldTime     time.Time
		newTime     time.Time
		wantPercent int
	}{
		{"keep_newer_new_key", now.Add(-time.Minute), now, 60},
		{"prefer_newer_old_key", now.Add(time.Minute), now, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verifyExistingNewKeyMigration(t, tc.oldTime, tc.newTime, tc.wantPercent)
		})
	}
}

func verifyExistingNewKeyMigration(t *testing.T, oldTime, newTime time.Time, wantPercent int) {
	t.Helper()
	rig := newAccountIDTestRig(t)
	rig.writeCred(t, `{"account_id":"acct-conflict","access_token":"tok-1"}`)
	if _, err := rig.host.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	fp, ok := rig.store.FileFingerprint(rig.store.SlotPath(rig.home, "eng-a"))
	if !ok {
		t.Fatal("missing fp")
	}
	oldKey := PlanKey(fp)
	newKey := AccountKey("acct-conflict", fp)

	ds := rig.store.LoadDiskState(rig.home)
	ds.Plans = map[string]string{oldKey: "Old Plan", newKey: "Existing Plan"}
	if err := rig.store.saveDiskState(rig.home, ds); err != nil {
		t.Fatal(err)
	}

	cacheDir := filepath.Join(rig.home, quotaRelDir)
	writeCachedQuotaFile(t, cacheDir, "eng-"+oldKey+".json", oldKey, 0.25, oldTime)
	writeCachedQuotaFile(t, cacheDir, "eng-"+newKey+".json", newKey, 0.60, newTime)

	if _, err := rig.host.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	gotDS := rig.store.LoadDiskState(rig.home)
	if gotDS.Plans[newKey] != "Existing Plan" || gotDS.Plans[oldKey] != "" {
		t.Fatalf("plans 合并结果异常：%v", gotDS.Plans)
	}
	if _, err := os.Stat(rig.quota.slotPathByKey(oldKey)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("旧缓存文件未删除：%v", err)
	}
	gotC := readCachedQuotaFile(t, rig.quota.slotPathByKey(newKey))
	if gotC.Account != newKey || coreapi.FormatPercent(gotC.Windows[0].Used*100, gotC.Windows[0].Step) != strconv.Itoa(wantPercent) {
		t.Fatalf("合并后新键缓存 = %+v, want account=%s percent=%d", gotC, newKey, wantPercent)
	}
}

func TestCrossMachineStableAccountID(t *testing.T) {
	rig1 := newAccountIDTestRig(t)
	rig2 := newAccountIDTestRig(t)
	ctx := context.Background()

	rig1.writeCred(t, `{"account_id":"shared-user-01","access_token":"machine-1-token"}`)
	name1, err := rig1.host.Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	rig2.writeCred(t, `{"account_id":"other-user","access_token":"other-token"}`)
	if _, err := rig2.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := rig2.host.PrepareLogin(ctx); err != nil {
		t.Fatal(err)
	}
	rig2.writeCred(t, `{"account_id":"shared-user-01","access_token":"machine-2-refreshed-token"}`)
	name2, err := rig2.host.FinishLogin(ctx, "")
	if err != nil || name2 == name1 {
		t.Fatalf("FinishLogin machine2 = (%q, %v)", name2, err)
	}

	id1 := rig1.store.ActiveAccountID(rig1.home)
	id2 := rig2.store.ActiveAccountID(rig2.home)
	if id1 == "" || id1 != id2 {
		t.Fatalf("跨机 ActiveAccountID 不一致：%q vs %q", id1, id2)
	}
	if got := rig1.store.SlotAccountID(rig1.home, name1); got != id1 {
		t.Fatalf("machine1 SlotAccountID = %q, want %q", got, id1)
	}
	if got := rig2.store.SlotAccountID(rig2.home, name2); got != id2 {
		t.Fatalf("machine2 SlotAccountID = %q, want %q", got, id2)
	}
	if rig1.quota.LoginStamp() != id1 || rig2.quota.LoginStamp() != id2 {
		t.Fatalf("LoginStamp 不一致：%q / %q vs %q", rig1.quota.LoginStamp(), rig2.quota.LoginStamp(), id1)
	}
}

func TestQuotaStoreMultiBucketEventAndDedup(t *testing.T) {
	rig := newAccountIDTestRig(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	rig.writeCred(t, `{"account_id":"acct-multi","access_token":"tok-1"}`)
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	rig.store.SaveCurrentMeta(rig.home, "multi@example.com", "Saved Plan")

	resetsAt := now.Add(2 * time.Hour).UTC()
	wWeekly := accounts.NewPercentWindow("weekly_all", "weekly", "", "", 10080, 1, 25, resetsAt)
	wWeekly.Active = true
	initUsage := accounts.Snapshot{
		Subscription: "testsub",
		Windows: []accounts.Window{
			accounts.NewPercentWindow("session", "session", "", "", 300, 1, 10, resetsAt),
			wWeekly,
		},
	}
	if _, fresh, err := rig.quota.Usage(initUsage, now); err != nil || !fresh {
		t.Fatalf("Usage: fresh=%v err=%v", fresh, err)
	}

	scopedEvent := accounts.RateLimitUpdate{
		Plan:    "Event Plan",
		Windows: []accounts.Window{accounts.NewPercentWindow("session_scoped", "session", "Spark", "", 300, 1, 55.25, resetsAt)},
	}
	snap, changed, err := rig.quota.Event(scopedEvent, now.Add(time.Minute))
	if err != nil || !changed || len(snap.Windows) != 3 {
		t.Fatalf("Event(scoped): changed=%v err=%v wins=%+v", changed, err, snap.Windows)
	}
	if snap.Plan != "Saved Plan" || snap.Windows[1].Kind != "weekly_all" || !snap.Windows[1].Active ||
		snap.Windows[2].Kind != "session_scoped" || snap.Windows[2].Scope != "Spark" {
		t.Fatalf("合并后窗口或套餐不符：%+v", snap)
	}

	if _, changed, err := rig.quota.Event(scopedEvent, now.Add(2*time.Minute)); err != nil || changed {
		t.Fatalf("重复多桶事件不应误报变化：changed=%v err=%v", changed, err)
	}
}

func TestQuotaStoreRecordsStructuredReadings(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	rig := newAccountIDTestRig(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	rig.writeCred(t, `{"account_id":"acct-read-1","access_token":"tok-1"}`)
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}

	resets5h := now.Add(2 * time.Hour).UTC()
	resets7d := now.Add(72 * time.Hour).UTC()
	stepZero := 0.0
	initSnap := accounts.Snapshot{
		Subscription: "testsub",
		Plan:         "Pro",
		Windows: []accounts.Window{
			accounts.NewPercentWindow("session_scoped", "session", "PoolA", "pool_a", 300, stepZero, 12.5, resets5h),
			accounts.NewPercentWindow("weekly_scoped", "weekly", "PoolA", "pool_a", 10080, stepZero, 40, resets7d),
		},
	}
	if _, fresh, err := rig.quota.Usage(initSnap, now); err != nil || !fresh {
		t.Fatalf("Usage: fresh=%v err=%v", fresh, err)
	}

	ev := accounts.RateLimitUpdate{
		Windows: []accounts.Window{accounts.NewPercentWindow("weekly_scoped", "weekly", "PoolB", "pool_b", 10080, 1, 55, resets7d)},
	}
	if _, changed, err := rig.quota.Event(ev, now.Add(time.Minute)); err != nil || !changed {
		t.Fatalf("Event: changed=%v err=%v", changed, err)
	}

	lines, bad, err := reading.ReadLog(reading.LogPathFor(reading.Dir(rig.home), "eng", "eng-a"))
	if err != nil || bad != 0 || len(lines) != 3 {
		t.Fatalf("ReadLog = %d 条 (bad=%d err=%v): %+v", len(lines), bad, err, lines)
	}
	wantKey := AccountKey("acct-read-1", "")
	if lines[0].Tool != "eng" || lines[0].Account != "eng-a" || lines[0].AccountID != wantKey ||
		lines[0].EffectiveLimitID() != "pool_a" || lines[0].EffectiveWindowMinutes() != 300 || lines[0].EffectiveStep() != 0 {
		t.Fatalf("line[0] 不符：%+v", lines[0])
	}
	if lines[1].EffectiveLimitID() != "pool_a" || lines[1].EffectiveWindowMinutes() != 10080 || lines[1].EffectiveStep() != 0 {
		t.Fatalf("line[1]（显式 step=0 整数 40%%）不符：%+v", lines[1])
	}
	if lines[2].EffectiveLimitID() != "pool_b" || lines[2].EffectiveWindowMinutes() != 10080 || lines[2].EffectiveStep() != 1 {
		t.Fatalf("line[2] 不符：%+v", lines[2])
	}
}

func TestQuotaStoreEventUpgradesLegacyCacheStep(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	rig := newAccountIDTestRig(t)
	ctx := context.Background()
	rig.writeCred(t, `{"account_id":"acct-legacy-1","access_token":"tok-1"}`)
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	resets := now.Add(3 * time.Hour).UTC()
	key := AccountKey("acct-legacy-1", "")
	legacySnap := accounts.Snapshot{
		Subscription: "eng",
		Plan:         "Pro",
		UpdatedAt:    now.Add(-time.Minute),
		Windows: []accounts.Window{{
			Kind: "session", Group: "session", Used: 0.25, ResetsAt: resets,
			Severity: accounts.Normal, Label: "5 小时", LabelCode: "quotaSession",
		}},
	}
	if err := rig.quota.save(key, legacySnap); err != nil {
		t.Fatal(err)
	}

	ev := accounts.RateLimitUpdate{
		Windows: []accounts.Window{accounts.NewPercentWindow("session", "session", "", "eng", 300, 1, 25, resets)},
	}
	snap, changed, err := rig.quota.Event(ev, now)
	if err != nil || !changed {
		t.Fatalf("旧缓存补全步长应视为变更：changed=%v err=%v snap=%+v", changed, err, snap)
	}
	if len(snap.Windows) != 1 || snap.Windows[0].Step != 1 || snap.Windows[0].LimitID != "eng" || snap.Windows[0].WindowMinutes != 300 {
		t.Fatalf("升级后的快照元数据不对：%+v", snap.Windows)
	}

	lines, bad, err := reading.ReadLog(reading.LogPathFor(reading.Dir(rig.home), "eng", "eng-a"))
	if err != nil || bad != 0 || len(lines) != 1 {
		t.Fatalf("ReadLog = %d 条 (bad=%d err=%v): %+v", len(lines), bad, err, lines)
	}
	if lines[0].Step == nil || *lines[0].Step != 1 || lines[0].EffectiveLimitID() != "eng" {
		t.Fatalf("升级后写入读数日志的步长不对：%+v", lines[0])
	}
}

func TestEmailResolutionSingleAndMultiSlot(t *testing.T) {
	ctx := context.Background()
	rig := newTestRig(t, func(s *Spec) {
		s.ParseCred = func(data []byte) CredInfo {
			var raw struct {
				AccountID string `json:"account_id"`
				Email     string `json:"email"`
			}
			if json.Unmarshal(data, &raw) != nil || raw.AccountID == "" {
				return CredInfo{}
			}
			return CredInfo{
				Valid:         true,
				QuotaEligible: true,
				AccountID:     raw.AccountID,
				Email:         raw.Email,
				DisplayName:   "Test OAuth",
				DefaultPlan:   "TestPlan",
			}
		}
	})

	rig.writeCred(t, `{"account_id":"acct-a","email":"alpha@example.com"}`)
	st, err := rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != "" || st.Current.Email != "alpha@example.com" {
		t.Fatalf("无槽位凭据邮箱未显示：%+v (%v)", st.Current, err)
	}

	rig.writeCred(t, `{"account_id":"acct-b"}`)
	rig.store.SaveCurrentMeta(rig.home, "beta@example.com", "Pro")
	st, err = rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Email != "beta@example.com" || st.Current.Plan != "Pro" {
		t.Fatalf("无槽位 SaveCurrentMeta 邮箱未回填：%+v (%v)", st.Current, err)
	}

	nameB, err := rig.host.Save(ctx)
	if err != nil || nameB == "" {
		t.Fatalf("Save beta: %q %v", nameB, err)
	}
	if _, err := rig.host.PrepareLogin(ctx); err != nil {
		t.Fatalf("PrepareLogin: %v", err)
	}
	rig.writeCred(t, `{"account_id":"acct-a","email":"alpha@example.com"}`)
	nameA, err := rig.host.FinishLogin(ctx, "")
	if err != nil || nameA == "" {
		t.Fatalf("FinishLogin alpha: %q %v", nameA, err)
	}

	st, err = rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Email != "alpha@example.com" {
		t.Fatalf("切换后当前账号邮箱错误：%+v (%v)", st.Current, err)
	}
	if len(st.Accounts) != 2 {
		t.Fatalf("账号数 = %d, want 2: %+v", len(st.Accounts), st.Accounts)
	}
	emails := map[string]string{}
	for _, a := range st.Accounts {
		emails[a.Name] = a.Email
	}
	if emails[nameA] != "alpha@example.com" || emails[nameB] != "beta@example.com" {
		t.Fatalf("多账号列表邮箱不匹配：%v", emails)
	}

	if err := rig.host.Switch(ctx, nameB); err != nil {
		t.Fatalf("Switch beta: %v", err)
	}
	st, err = rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != nameB || st.Current.Email != "beta@example.com" {
		t.Fatalf("切回 beta 后邮箱丢失：%+v (%v)", st.Current, err)
	}

	rig.writeCred(t, `{"account_id":"acct-c"}`)
	rig.store.SaveCurrentMeta(rig.home, "gamma@example.com", "Plus")
	ds := rig.store.LoadDiskState(rig.home)
	if ds.Accounts[nameB].Email != "beta@example.com" {
		t.Fatalf("外部换号后原槽位 %s 邮箱被串改：%q", nameB, ds.Accounts[nameB].Email)
	}
	st, err = rig.host.List(ctx)
	if err != nil || st.Current == nil || st.Current.Name != "" || st.Current.Email != "gamma@example.com" {
		t.Fatalf("外部换号后的未归档账号邮箱错误：%+v (%v)", st.Current, err)
	}

	rig.writeCred(t, `{"account_id":"acct-a"}`)
	rig.store.SaveCurrentMeta(rig.home, "alpha-new@example.com", "Team")
	ds = rig.store.LoadDiskState(rig.home)
	if ds.Accounts[nameB].Email != "beta@example.com" {
		t.Fatalf("外部切至另一槽位后 %s 邮箱被串改：%q", nameB, ds.Accounts[nameB].Email)
	}
	if ds.Accounts[nameA].Email != "alpha-new@example.com" {
		t.Fatalf("匹配槽位 %s 邮箱未更新：%q", nameA, ds.Accounts[nameA].Email)
	}
}

func TestQuotaStoreMigratesLegacyCreditsLimitMinor(t *testing.T) {
	rig := newAccountIDTestRig(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	rig.writeCred(t, `{"account_id":"acct-legacy-credits","access_token":"tok-1"}`)
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	key := AccountKey("acct-legacy-credits", "")
	cacheDir := filepath.Join(rig.home, quotaRelDir)
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := cachedQuota{
		Account: key,
		Snapshot: accounts.Snapshot{
			Subscription: "antigravity",
			UpdatedAt:    now,
			Extra: &accounts.Extra{
				Enabled:  true,
				LimitMin: new(233100.0),
				Currency: "credits",
			},
		},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.quota.slotPathByKey(key), data, 0o600); err != nil {
		t.Fatal(err)
	}

	snap, err := rig.quota.Get()
	if err != nil || snap == nil || snap.Extra == nil {
		t.Fatalf("Get legacy credits = %+v (%v)", snap, err)
	}
	if snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 233100 || snap.Extra.LimitMin != nil || snap.Extra.DecimalPlaces != nil {
		t.Fatalf("旧积分缓存应归一到 BalanceMin 且保留默认小数位语义：%+v", snap.Extra)
	}
}

func TestReadPersistedLegacyQuotaJSONMultiBucketAndLimitMinor(t *testing.T) {
	rig := newAccountIDTestRig(t)
	ctx := context.Background()

	rig.writeCred(t, `{"account_id":"acct-persisted-v08","access_token":"tok-1"}`)
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	key := AccountKey("acct-persisted-v08", "")
	cacheDir := filepath.Join(rig.home, quotaRelDir)
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// 直接写入模拟 v0.8.1 之前落盘的原始 quota.json（含旧 limitMinor 积分字段与多桶窗口）。
	rawJSON := `{
		"account": "` + key + `",
		"subscription": "codex",
		"plan": "ChatGPT Pro 200",
		"updatedAt": "2026-12-09T10:00:00Z",
		"windows": [
			{"kind":"session","group":"session","limitId":"codex","windowMinutes":300,"step":1,"used":0.18,"resetsAt":"2026-12-09T15:00:00Z","severity":"normal","label":"5 小时","labelCode":"quotaSession"},
			{"kind":"weekly_all","group":"weekly","limitId":"codex","windowMinutes":10080,"step":1,"used":0.42,"resetsAt":"2026-12-16T00:00:00Z","severity":"normal","active":true,"label":"每周 · 全部模型","labelCode":"quotaWeeklyAll"},
			{"kind":"weekly_scoped","group":"weekly","scope":"GPT-5.3-Codex-Spark","limitId":"codex_bengalfox","windowMinutes":10080,"step":1,"used":0.91,"resetsAt":"2026-12-16T00:00:00Z","severity":"warning","label":"每周 · GPT-5.3-Codex-Spark","labelCode":"quotaWeeklyScoped"}
		],
		"extra": {
			"enabled": true,
			"limitMinor": 48212,
			"currency": "credits",
			"decimalPlaces": 0
		}
	}`
	if err := os.WriteFile(rig.quota.activePath(), []byte(rawJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	snap, err := rig.quota.Get()
	if err != nil || snap == nil {
		t.Fatalf("读取历史落盘 quota.json 失败：snap=%+v err=%v", snap, err)
	}
	if snap.AccountKey != key || snap.Plan != "ChatGPT Pro 200" || len(snap.Windows) != 3 {
		t.Fatalf("历史落盘快照基础字段或窗口数异常：%+v", snap)
	}
	if snap.Windows[1].Kind != "weekly_all" || !snap.Windows[1].Active ||
		snap.Windows[2].Scope != "GPT-5.3-Codex-Spark" || snap.Windows[2].Severity != accounts.Warning {
		t.Fatalf("历史落盘多桶窗口还原异常：%+v", snap.Windows)
	}
	if snap.Extra == nil || !snap.Extra.Enabled || snap.Extra.LimitMin != nil ||
		snap.Extra.BalanceMin == nil || *snap.Extra.BalanceMin != 48212 ||
		snap.Extra.DecimalPlaces == nil || *snap.Extra.DecimalPlaces != 0 {
		t.Fatalf("历史落盘 limitMinor 迁移异常：%+v", snap.Extra)
	}
}

func TestCurrentAccountAndReadingsIgnoreUnsavedAccountWhenBuiltinTaken(t *testing.T) {
	rig := newAccountIDTestRig(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 17, 50, 0, 0, time.UTC)

	rig.writeCred(t, `{"account_id":"acct-a","access_token":"tok-a"}`)
	savedA, err := rig.host.Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if savedA != "eng-a" {
		t.Fatalf("首次归档槽位 = %q, want eng-a", savedA)
	}

	rig.writeCred(t, `{"account_id":"acct-b","access_token":"tok-b"}`)
	name, acctID, isRelay := rig.store.CurrentAccount(rig.home)
	if name != "" || acctID != AccountKey("acct-b", "") || isRelay {
		t.Fatalf("未归档新号 CurrentAccount = (%q, %q, %v), want (\"\", %q, false)", name, acctID, isRelay, AccountKey("acct-b", ""))
	}

	resetsAt := now.Add(7 * 24 * time.Hour)
	wB := accounts.NewPercentWindow("weekly", "eng", "", "", 10080, 1, 0, resetsAt)
	wB.Active = true
	usageB := accounts.Snapshot{Subscription: "testsub", Windows: []accounts.Window{wB}}
	if _, _, err := rig.quota.Usage(usageB, now); err != nil {
		t.Fatal(err)
	}
	builtinLog := reading.LogPathFor(reading.Dir(rig.home), "eng", "eng-a")
	if data, err := os.ReadFile(builtinLog); err == nil && len(data) > 0 {
		t.Fatalf("未归档新号的读数污染了默认槽位日志：%s", string(data))
	}

	savedB, err := rig.host.Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if savedB != "eng-b" {
		t.Fatalf("新号归档槽位 = %q, want eng-b", savedB)
	}
	wB2 := accounts.NewPercentWindow("weekly", "eng", "", "", 10080, 1, 8, resetsAt)
	wB2.Active = true
	usageB2 := accounts.Snapshot{Subscription: "testsub", Windows: []accounts.Window{wB2}}
	if _, _, err := rig.quota.Usage(usageB2, now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	slotBLog := reading.LogPathFor(reading.Dir(rig.home), "eng", "eng-b")
	data, err := os.ReadFile(slotBLog)
	if err != nil || !strings.Contains(string(data), AccountKey("acct-b", "")) {
		t.Fatalf("归档后未写入 eng-b 日志：err=%v data=%q", err, string(data))
	}
}

func TestDemoAgentSlotNamingContract(t *testing.T) {
	t.Setenv("AGENT_USAGE_DATA_DIR", "")
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

	newDemoRig := func() *testRig {
		return newTestRig(t, func(s *Spec) {
			s.StateRelDir = ".local/state/zeta-demo-accounts"
			s.Builtin = "demo"
			s.QuotaPrefix = ""
			s.ActiveCredPath = func(h string) string { return filepath.Join(h, ".demo", "cred") }
			s.ParseCred = func(data []byte) CredInfo {
				var c jsonTestCred
				if json.Unmarshal(data, &c) != nil || c.Token == "" {
					return CredInfo{}
				}
				return CredInfo{
					Valid:         true,
					QuotaEligible: true,
					AccountID:     c.AccountID,
					DisplayName:   "Demo OAuth",
					DefaultPlan:   "DemoPlan",
				}
			}
		})
	}
	wantSlot := func(idx int) string {
		if idx < 26 {
			return "demo-" + string(rune('a'+idx))
		}
		return "demo-" + strconv.Itoa(idx+1)
	}
	demoCred := func(idx int) string {
		return fmt.Sprintf(`{"account_id":"demo-acct-%d","access_token":"tok-%d"}`, idx, idx)
	}

	rig := newDemoRig()
	wantLocaleKey(t, rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "demo", Key: "secret-1", Create: true}), "errCodexRelayName")
	if err := os.MkdirAll(rig.store.RelaysDir(rig.home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.store.RelayConfigPath(rig.home, "demo"), []byte(`{"name":"demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err := rig.host.List(ctx); err != nil || len(st.Relays) != 0 {
		t.Fatalf("List relays = %+v (%v), want bare demo filtered", st.Relays, err)
	}
	if got := rig.store.CurrentRelay(rig.home); got != "" {
		t.Fatalf("CurrentRelay = %q, want empty", got)
	}

	pending0, err := rig.host.PrepareLogin(ctx)
	if err != nil || pending0 != "demo-a" {
		t.Fatalf("first PrepareLogin = (%q, %v), want demo-a", pending0, err)
	}
	rig.host.RestorePendingLogin()

	rig.writeCred(t, demoCred(0))
	ref0, info0 := rig.store.inspectActiveCred(rig.home)
	if !info0.Valid {
		t.Fatal("demo-0 cred invalid")
	}
	if got := rig.store.resolveAccountName(rig.home, rig.store.LoadDiskState(rig.home), ref0); got != "demo-a" {
		t.Fatalf("resolveAccountName(first) = %q, want demo-a", got)
	}
	if name, _, isRelay := rig.store.CurrentAccount(rig.home); name != "demo-a" || isRelay {
		t.Fatalf("CurrentAccount(first) = (%q, %v), want (demo-a, false)", name, isRelay)
	}
	resetsAt := now.Add(2 * time.Hour).UTC()
	w0 := accounts.NewPercentWindow("session", "session", "", "", 300, 1, 12, resetsAt)
	w0.Active = true
	usage0 := accounts.Snapshot{Subscription: "testsub", Windows: []accounts.Window{w0}}
	if _, fresh, err := rig.quota.Usage(usage0, now); err != nil || !fresh {
		t.Fatalf("Usage(demo-0): fresh=%v err=%v", fresh, err)
	}
	lines, bad, err := reading.ReadLog(reading.LogPathFor(reading.Dir(rig.home), "demo", "demo-a"))
	if err != nil || bad != 0 || len(lines) != 1 || lines[0].Tool != "demo" || lines[0].Account != "demo-a" {
		t.Fatalf("demo-a ReadLog = %+v (bad=%d err=%v)", lines, bad, err)
	}
	saved0, err := rig.host.Save(ctx)
	if err != nil || saved0 != "demo-a" {
		t.Fatalf("first Save = (%q, %v), want demo-a", saved0, err)
	}

	for i := 1; i < 26; i++ {
		want := wantSlot(i)
		pending, err := rig.host.PrepareLogin(ctx)
		if err != nil || pending != want {
			t.Fatalf("PrepareLogin[%d] = (%q, %v), want %q", i, pending, err, want)
		}
		rig.writeCred(t, demoCred(i))
		finished, err := rig.host.FinishLogin(ctx, "")
		if err != nil || finished != want {
			t.Fatalf("FinishLogin[%d] = (%q, %v), want %q", i, finished, err, want)
		}
		ref, _ := rig.store.inspectActiveCred(rig.home)
		if got := rig.store.resolveAccountName(rig.home, rig.store.LoadDiskState(rig.home), ref); got != want {
			t.Fatalf("resolveAccountName[%d] = %q, want %q", i, got, want)
		}
	}

	pending27, err := rig.host.PrepareLogin(ctx)
	if err != nil || pending27 != "demo-27" {
		t.Fatalf("PrepareLogin[26] = (%q, %v), want demo-27", pending27, err)
	}
	rig.host.RestorePendingLogin()

	rig.writeCred(t, demoCred(26))
	ref27, _ := rig.store.inspectActiveCred(rig.home)
	if got := rig.store.resolveAccountName(rig.home, rig.store.LoadDiskState(rig.home), ref27); got != "" {
		t.Fatalf("resolveAccountName(unsaved when demo-a taken) = %q, want empty", got)
	}
	saved27, err := rig.host.Save(ctx)
	if err != nil || saved27 != "demo-27" {
		t.Fatalf("Save[26] = (%q, %v), want demo-27", saved27, err)
	}
	if name, _, _ := rig.store.CurrentAccount(rig.home); name != "demo-27" {
		t.Fatalf("CurrentAccount[26] = %q, want demo-27", name)
	}

	rig2 := newDemoRig()
	rig2.writeCred(t, demoCred(0))
	next, err := rig2.host.PrepareLogin(ctx)
	if err != nil || next != "demo-b" {
		t.Fatalf("PrepareLogin from unsaved first cred = (%q, %v), want demo-b", next, err)
	}
	if _, err := os.Stat(rig2.store.SlotPath(rig2.home, "demo-a")); err != nil {
		t.Fatalf("first cred should be archived as demo-a: %v", err)
	}
}

// 耗时的收尾（重启常驻服务）在放开账号锁之后、操作返回之前做，每次登录变动只做一次；没有变动时不做。
func TestAfterAuthChangedRunsOutsideLock(t *testing.T) {
	var calls []string
	var rig *testRig
	rig = newTestRig(t, func(s *Spec) {
		s.OnAuthChanged = func(string) { calls = append(calls, "in-lock") }
		s.AfterAuthChanged = func(_ context.Context, home string) {
			if !rig.store.changing.TryLock() {
				t.Error("AfterAuthChanged 时换号锁还没放开")
			} else {
				rig.store.changing.Unlock()
			}
			f, err := os.OpenFile(filepath.Join(rig.store.StateDir(home), rig.store.spec.LockFile), os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
				t.Errorf("AfterAuthChanged 时状态文件锁还没放开：%v", err)
			}
			r, err := os.OpenFile(filepath.Join(rig.store.StateDir(home), rig.store.spec.LockFile+".restart"), os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if err := syscall.Flock(int(r.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
				t.Error("AfterAuthChanged 时别的进程不该拿得到重启锁")
			}
			calls = append(calls, "after")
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
	calls = nil

	if err := rig.host.Switch(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"in-lock", "after"}; !slices.Equal(calls, want) {
		t.Fatalf("Switch 的回调 = %v，应为 %v", calls, want)
	}
	calls = nil
	if err := rig.host.Switch(ctx, "nope"); !errors.Is(err, accounts.ErrMissing) {
		t.Fatalf("Switch(nope) = %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("登录没变时不应有回调：%v", calls)
	}

	// 登录准备移走登录文件，取消后恢复原来的中转：两次变动各收尾一次
	if _, err := rig.host.PrepareLogin(ctx); err != nil {
		t.Fatal(err)
	}
	rig.host.RestorePendingLogin()
	if want := []string{"in-lock", "after", "in-lock", "after"}; !slices.Equal(calls, want) {
		t.Fatalf("登录准备与恢复的回调 = %v，应为 %v", calls, want)
	}
}

// 前一次收尾（重启常驻服务）还在跑时，不改登录的操作照常进行；下一次换号等它做完才动登录文件，不会把重启要用的登录换走。
func TestAfterAuthChangedOrdersLoginChanges(t *testing.T) {
	inLock := make(chan struct{}, 4)
	after := make(chan struct{}, 4)
	release := make(chan struct{})
	rig := newTestRig(t, func(s *Spec) {
		s.OnAuthChanged = func(string) { inLock <- struct{}{} }
		s.AfterAuthChanged = func(context.Context, string) {
			after <- struct{}{}
			<-release
		}
	})
	var released bool
	unblock := func() {
		if !released {
			released = true
			close(release)
		}
	}
	t.Cleanup(unblock)
	recv := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			unblock()
			t.Fatalf("等%s超时", what)
		}
	}
	ctx := context.Background()
	rig.writeCred(t, "a1")
	name, err := rig.host.Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}
	if len(inLock) != 0 || len(after) != 0 {
		t.Fatalf("保存账号与中转不应有回调")
	}

	errs := make(chan error, 2)
	go func() { errs <- rig.host.Switch(ctx, "r1") }()
	recv(inLock, "第一次换号改登录")
	recv(after, "第一次换号的收尾") // 第一次换号卡在收尾里

	modelDone := make(chan struct{})
	go func() {
		_ = rig.store.WithModelLock(rig.home, func() error { return nil })
		close(modelDone)
	}()
	recv(modelDone, "收尾期间改模型设置")

	go func() { errs <- rig.host.Switch(ctx, name) }()
	select {
	case <-inLock:
		unblock()
		t.Fatal("前一次收尾还在跑时，下一次换号不该改登录")
	case <-time.After(100 * time.Millisecond):
	}
	unblock()
	recv(inLock, "第二次换号改登录")
	recv(after, "第二次换号的收尾")
	for range 2 {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("等换号返回超时")
		}
	}
}

func TestAfterAuthChangedCancelsOnGateClose(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	rig := newTestRig(t, func(s *Spec) {
		s.AfterAuthChanged = func(ctx context.Context, _ string) {
			close(started)
			<-ctx.Done()
			close(canceled)
		}
	})
	rig.host.Gate = accounts.NewGate()
	ctx := context.Background()
	rig.writeCred(t, "a1")
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rig.host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- rig.host.Switch(ctx, "r1") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("AfterAuthChanged 未启动")
	}
	gateClosed := make(chan struct{})
	go func() {
		rig.host.Gate.Close()
		close(gateClosed)
	}()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("Gate.Close 未取消正在执行的 AfterAuthChanged")
	}
	select {
	case <-gateClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("AfterAuthChanged 取消后 Gate.Close 未及时返回")
	}
	if err := <-done; err != nil {
		t.Fatalf("Switch 返回错误：%v", err)
	}
}

func TestRestorePendingLoginCancelsAfterAuthChangedOnGateClose(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	armed := false
	rig := newTestRig(t, func(s *Spec) {
		s.AfterAuthChanged = func(ctx context.Context, _ string) {
			if !armed {
				return
			}
			close(started)
			<-ctx.Done()
			close(canceled)
		}
	})
	rig.host.Gate = accounts.NewGate()
	ctx := context.Background()
	rig.writeCred(t, "a1")
	if _, err := rig.host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.host.PrepareLogin(ctx); err != nil {
		t.Fatal(err)
	}
	armed = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		rig.host.RestorePendingLogin()
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("RestorePendingLogin 未触发 AfterAuthChanged")
	}
	rig.host.Gate.Close()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("Gate.Close 未取消 RestorePendingLogin 中的 AfterAuthChanged")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RestorePendingLogin 未及时退出")
	}
}
