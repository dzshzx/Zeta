package codex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	fakeCodexEnv        = "ZETA_CODEX_TEST_FAKE_CODEX"
	daemonRestartedMark = "daemon-restarted"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeCodexEnv) == "1" {
		if slices.Equal(os.Args[1:], []string{"app-server", "daemon", "restart"}) {
			_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), daemonRestartedMark), nil, 0o600)
			os.Exit(0)
		}
		fmt.Println("ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// 编译期验证 *Host 与 QuotaStore 满足 helper/harness.go 的接口契约。
var (
	_ interface {
		List(context.Context) (accounts.State, error)
		Switch(context.Context, string) error
		Save(context.Context) (string, error)
		PrepareLogin(context.Context) (string, error)
		Remove(context.Context, string) error
		SaveRelay(context.Context, accounts.RelayInput) error
		RemoveRelay(context.Context, string) error
		RelayModels(context.Context, accounts.ModelsQuery) ([]accounts.RelayModel, error)
		LoginStart(context.Context) (any, error)
		LoginSubmit(context.Context, string) (any, error)
		LoginCancel()
		LoginActive() bool
		Logout(context.Context) error
	} = (*Host)(nil)

	_ interface {
		Get() (*accounts.Snapshot, error)
		Usage([]byte, time.Time) (accounts.Snapshot, bool, error)
		Event([]byte, time.Time) (accounts.Snapshot, bool, error)
		LoginStamp() string
	} = slotstore.QuotaStore{}
)

func writeAuthFile(t *testing.T, home, content string) {
	t.Helper()
	p := authFilePath(home)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadAuthStatusAndNoSecretLeak(t *testing.T) {
	home := t.TempDir()
	if st := ReadAuthStatus(home); st.LoggedIn || st.Mode != AuthNone {
		t.Fatalf("expected logged out on empty home, got %+v", st)
	}

	const fakeToken = "dummy-oauth-token-sentinel-987654"
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"`+fakeToken+`"},"OPENAI_API_KEY":null,"last_refresh":"2026-12-05T10:00:00Z"}`)
	st := ReadAuthStatus(home)
	if !st.LoggedIn || st.Mode != AuthChatGPT || !st.HasTokens || st.HasAPIKey {
		t.Fatalf("unexpected ChatGPT auth status: %+v", st)
	}

	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	ctx := context.Background()
	listed, err := host.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	rawList, _ := json.Marshal(listed)
	if bytes.Contains(rawList, []byte(fakeToken)) {
		t.Fatalf("List output leaked token")
	}

	if _, err := host.Save(ctx); err != nil {
		t.Fatalf("Save: %v", err)
	}
	stateRaw, err := os.ReadFile(store.StateFilePath(home))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stateRaw, []byte(fakeToken)) {
		t.Fatalf("state.json leaked token")
	}

	const fakeKey = "sk-dummy-key-sentinel-123456"
	writeAuthFile(t, home, `{"auth_mode":"api_key","OPENAI_API_KEY":"`+fakeKey+`","tokens":null}`)
	st = ReadAuthStatus(home)
	if !st.LoggedIn || st.Mode != AuthAPIKey || !st.HasAPIKey || st.HasTokens {
		t.Fatalf("unexpected API key auth status: %+v", st)
	}

	writeAuthFile(t, home, `{"auth_mode":"","OPENAI_API_KEY":"","tokens":{}}`)
	if st := ReadAuthStatus(home); st.LoggedIn {
		t.Fatalf("expected logged out for empty fields, got %+v", st)
	}
}

// 回归验证 Codex 侧修复的中转缺陷：保留名 codex 过滤、errCodexRelayName 报错文案、HasKey/KeyEditable 填充与反射密钥过滤。
func TestCodexRelayFixesAndOpenAIModels(t *testing.T) {
	home := t.TempDir()
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	ctx := context.Background()

	const relayKey = "sk-relay-dummy-999888777"
	for _, bad := range []string{"codex", "BadName"} {
		err := host.SaveRelay(ctx, accounts.RelayInput{Name: bad, Key: relayKey, Create: true})
		var said *locales.Error
		if !errors.As(err, &said) || said.Key != "errCodexRelayName" {
			t.Fatalf("SaveRelay(%q) = %v, want errCodexRelayName", bad, err)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+relayKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4"},{"id":"gpt-5.3-codex"},{"id":"` + relayKey + `"}]}`))
	}))
	defer srv.Close()

	if err := host.SaveRelay(ctx, accounts.RelayInput{
		Name:    "my-openai",
		BaseURL: srv.URL,
		Key:     relayKey,
		Model:   "gpt-5.4",
		Create:  true,
	}); err != nil {
		t.Fatalf("SaveRelay: %v", err)
	}

	st, err := host.List(ctx)
	if err != nil || len(st.Relays) != 1 || !st.Relays[0].HasKey || !st.Relays[0].KeyEditable {
		t.Fatalf("List relays = %+v (%v), want HasKey=true KeyEditable=true", st.Relays, err)
	}

	models, err := host.RelayModels(ctx, accounts.ModelsQuery{Name: "my-openai"})
	if err != nil || len(models) != 2 || models[0].ID != "gpt-5.3-codex" {
		t.Fatalf("RelayModels = %+v (%v)", models, err)
	}
	if err := host.Switch(ctx, "my-openai"); err != nil {
		t.Fatalf("Switch relay: %v", err)
	}
	env := ActiveRelayEnv(home)
	if env["OPENAI_API_KEY"] != relayKey || env["OPENAI_BASE_URL"] != srv.URL {
		t.Fatalf("ActiveRelayEnv mismatch: base=%q", env["OPENAI_BASE_URL"])
	}
}

func TestAppServerQueryQuotaAndAPIKeyLogin(t *testing.T) {
	var reqBuf bytes.Buffer
	respStream := strings.Join([]string{
		`{"id":1,"result":{"userAgent":"codex/0.174.0","codexHome":"/tmp/c"}}`,
		`{"method":"some/notification","params":{}}`,
		`{"id":2,"result":{"account":{"type":"chatgpt","email":"dev@example.com","planType":"pro"}}}`,
		`{"id":3,"result":{"rateLimits":{"primary":{"usedPercent":25.5,"resetsAt":1893456000,"windowDurationMins":300},"secondary":{"usedPercent":40,"resetsAt":"2026-12-12T00:00:00Z","windowDurationMins":10080},"planType":"pro"}}}`,
	}, "\n") + "\n"

	snap, err := runAppServerQuery(context.Background(), &reqBuf, strings.NewReader(respStream))
	if err != nil || snap.Email != "dev@example.com" || snap.PlanType != "pro" || snap.Primary == nil || snap.Secondary == nil {
		t.Fatalf("runAppServerQuery = %+v (%v)", snap, err)
	}

	home := t.TempDir()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-q"}}`)
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	if _, err := host.Save(context.Background()); err != nil {
		t.Fatal(err)
	}

	orig := AppServerQueryFunc
	t.Cleanup(func() { AppServerQueryFunc = orig })
	AppServerQueryFunc = func(context.Context, string) (AppServerSnapshot, error) { return snap, nil }

	raw, err := QueryUsageJSON(context.Background(), home)
	if err != nil {
		t.Fatalf("QueryUsageJSON: %v", err)
	}
	qs := NewQuotaStore(home)
	saved, fresh, err := qs.Usage(raw, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	if err != nil || !fresh || saved.Plan != "ChatGPT Pro 200" {
		t.Fatalf("Usage = %+v fresh=%v err=%v", saved, fresh, err)
	}
	listed, err := host.List(context.Background())
	if err != nil || listed.Current == nil || listed.Current.Email != "dev@example.com" || listed.Current.Plan != "ChatGPT Pro 200" {
		t.Fatalf("List meta = %+v (%v)", listed.Current, err)
	}

	// API Key 模式优雅降级
	writeAuthFile(t, home, `{"auth_mode":"api_key","OPENAI_API_KEY":"sk-dummy-only"}`)
	if _, err := QueryUsageJSON(context.Background(), home); err == nil {
		t.Fatal("API Key 模式 QueryUsageJSON 应返回错误")
	}

	// FormatUsageAndMetaFromRaw + sk- API Key 登录
	out, email, plan, err := FormatUsageAndMetaFromRaw(
		json.RawMessage(`{"account":{"type":"chatgpt","email":"a@b.com","planType":"plus"}}`),
		json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":12.5,"windowDurationMins":300},"planType":"plus"}}`),
	)
	if err != nil || !strings.Contains(string(out), `"ChatGPT Plus"`) || email != "a@b.com" || plan != "ChatGPT Plus" {
		t.Fatalf("FormatUsageAndMetaFromRaw = %s email=%q plan=%q (%v)", out, email, plan, err)
	}

	home2 := t.TempDir()
	host2 := NewHost(home2, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	origKeyCmd := APIKeyLoginCommandFunc
	t.Cleanup(func() { APIKeyLoginCommandFunc = origKeyCmd })
	APIKeyLoginCommandFunc = func(ctx context.Context, h string) *exec.Cmd {
		script := `mkdir -p "$HOME/.codex" && printf '{"auth_mode":"api_key","OPENAI_API_KEY":"sk-test-dummy"}' > "$HOME/.codex/auth.json"`
		cmd := exec.CommandContext(ctx, "bash", "-c", script)
		cmd.Env = append(os.Environ(), "HOME="+h)
		return cmd
	}
	res, err := host2.LoginSubmit(context.Background(), "sk-test-dummy")
	if err != nil {
		t.Fatalf("LoginSubmit api key: %v", err)
	}
	if m, _ := res.(map[string]string); m["name"] != "codex-a" {
		t.Fatalf("expected codex-a, got %v", res)
	}
	// API Key 登录不经 Start，同样从登录状态机的出口记下（切换日志、额度推送都从这里走）
	if saved := host2.loginFlow().Flow().LastSaved(); saved.Name != "codex-a" || saved.ID == "" {
		t.Fatalf("LastSaved after api key login = %+v", saved)
	}
}

func spawnFakeCodex(t *testing.T, home string, args []string, env ...string) (int, io.Closer) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "codex")
	if err := fsutil.LinkExecutable(bin); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), fakeCodexEnv + "=1"}, env...)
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
		t.Fatalf("假 codex 未就绪：%q %v", buf, err)
	}
	return cmd.Process.Pid, stdin
}

// 回归验证 Codex 活跃进程冲突检测与 Blocker 阻断（终端、其他 Zeta、本包退出等待、短命令/探针排除）。
func TestScanCodexProcsBlocksAndWaits(t *testing.T) {
	home := t.TempDir()
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	host.Wait = time.Hour
	ctx := context.Background()

	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-a"}}`)
	if _, err := host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}

	// 其他家目录、短命令 --version、只读额度探针都不算阻碍
	spawnFakeCodex(t, t.TempDir(), nil)
	spawnFakeCodex(t, home, []string{"--version"})
	spawnFakeCodex(t, home, []string{"app-server", "--listen", "stdio://"}, codexQuotaProbeEnv+"=1")
	if procs := host.Procs(); len(procs) != 0 {
		t.Fatalf("无关进程不应算作阻碍：%+v", procs)
	}

	// 1. 终端里运行的 codex -> errCodexBlockedElsewhere，List 报告 Blocker
	otherPID, otherStdin := spawnFakeCodex(t, home, nil)
	var busy *accounts.BusyError
	if err := host.Switch(ctx, "r1"); !errors.As(err, &busy) || busy.Own || busy.Blocker.Key != "errCodexBlockedElsewhere" {
		t.Fatalf("want errCodexBlockedElsewhere, got %+v (%v)", busy, err)
	}
	st, err := host.List(ctx)
	if err != nil || len(st.Procs) != 1 || st.Procs[0].PID != otherPID || st.Blocker == "" {
		t.Fatalf("List procs=%+v blocker=%q err=%v", st.Procs, st.Blocker, err)
	}

	// 2. 同时存在其他 Zeta 包与终端 codex -> errCodexBlockedBoth
	otherZetaPID, otherZetaStdin := spawnFakeCodex(t, home, []string{"app-server"}, "ZETA_HOST=zeta-other/k1")
	busy = nil
	if err := host.Switch(ctx, "r1"); !errors.As(err, &busy) || busy.Own || busy.Blocker.Key != "errCodexBlockedBoth" {
		t.Fatalf("want errCodexBlockedBoth, got %+v (%v)", busy, err)
	}
	_ = otherStdin.Close()
	_ = otherZetaStdin.Close()
	for _, pid := range []int{otherPID, otherZetaPID} {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, state, ok := accounts.ReadProcStat(pid); !ok || state == 'Z' {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	// 3. 只有本包进程 -> EndIdle 后等待其退出再完成切换
	_, mineStdin := spawnFakeCodex(t, home, []string{"app-server"}, "ZETA_HOST=zeta-test/k1")
	host.EndIdle = func() { _ = mineStdin.Close() }
	if err := host.Switch(ctx, "r1"); err != nil {
		t.Fatalf("本包进程退出后应切换成功：%v", err)
	}
	if CurrentRelay(home) != "r1" {
		t.Fatalf("CurrentRelay = %q, want r1", CurrentRelay(home))
	}
}

func TestCodexStableAccountIDAndRefreshWriteback(t *testing.T) {
	ctx := context.Background()
	const fakeKey = "sk-dummy-stable-key-123456"

	// 1. ParseAuthStatus：OAuth 取 tokens.account_id；API Key 取哈希且不泄漏原文；缺少 account_id 时为空。
	stOAuth := ParseAuthStatus([]byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-01","access_token":"tok-1"}}`))
	if !stOAuth.LoggedIn || stOAuth.Mode != AuthChatGPT || stOAuth.AccountID != "acct-codex-01" {
		t.Fatalf("OAuth ParseAuthStatus = %+v", stOAuth)
	}
	stKey := ParseAuthStatus([]byte(`{"auth_mode":"api_key","OPENAI_API_KEY":"` + fakeKey + `","tokens":null}`))
	if !stKey.LoggedIn || stKey.Mode != AuthAPIKey || !strings.HasPrefix(stKey.AccountID, "apikey:") || strings.Contains(stKey.AccountID, fakeKey) {
		t.Fatalf("APIKey ParseAuthStatus = %+v", stKey)
	}
	stLegacy := ParseAuthStatus([]byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"tok-no-id"}}`))
	if !stLegacy.LoggedIn || stLegacy.AccountID != "" {
		t.Fatalf("legacy ParseAuthStatus = %+v", stLegacy)
	}

	// 2. OAuth access_token 刷新后写回槽位、保留套餐且跨机账号 ID 一致。
	home1 := t.TempDir()
	host1 := NewHost(home1, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	v1 := `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-01","access_token":"tok-v1"}}`
	v2 := `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-01","access_token":"tok-v2-refreshed"}}`
	writeAuthFile(t, home1, v1)
	name1, err := host1.Save(ctx)
	if err != nil || name1 != "codex-a" {
		t.Fatalf("Save = (%q, %v)", name1, err)
	}
	SaveCurrentMeta(home1, "dev@example.com", "ChatGPT Pro")
	idBefore := store.ActiveAccountID(home1)
	wantID := slotstore.AccountKey("acct-codex-01", "")
	if idBefore != wantID || NewQuotaStore(home1).LoginStamp() != wantID {
		t.Fatalf("AccountID=%q stamp=%q, want %q", idBefore, NewQuotaStore(home1).LoginStamp(), wantID)
	}

	writeAuthFile(t, home1, v2)
	listed, err := host1.List(ctx)
	if err != nil || listed.Current == nil || listed.Current.Name != name1 || listed.Current.Plan != "ChatGPT Pro" {
		t.Fatalf("刷新后 List = %+v (%v)", listed.Current, err)
	}
	if slotRaw, err := os.ReadFile(store.SlotPath(home1, name1)); err != nil || string(slotRaw) != v2 {
		t.Fatalf("刷新后的 Codex 凭据未写回槽位：%q (%v)", string(slotRaw), err)
	}

	// 第二台主机以不同令牌、不同格式登录同一账号与同一 API Key，账号 ID 保持稳定。
	home2 := t.TempDir()
	writeAuthFile(t, home2, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-01","access_token":"tok-other-host","refresh_token":"rt-2"}}`)
	if got := store.ActiveAccountID(home2); got != wantID {
		t.Fatalf("跨机 OAuth ActiveAccountID = %q, want %q", got, wantID)
	}

	homeKey1, homeKey2 := t.TempDir(), t.TempDir()
	writeAuthFile(t, homeKey1, `{"auth_mode":"api_key","OPENAI_API_KEY":"`+fakeKey+`","last_refresh":"2026-12-01T00:00:00Z"}`)
	writeAuthFile(t, homeKey2, `{"OPENAI_API_KEY":"`+fakeKey+`","auth_mode":"apikey"}`)
	keyID1, keyID2 := store.ActiveAccountID(homeKey1), store.ActiveAccountID(homeKey2)
	if keyID1 == "" || keyID1 != keyID2 || strings.Contains(keyID1, fakeKey) {
		t.Fatalf("跨机 API Key AccountID 异常：%q vs %q", keyID1, keyID2)
	}
}

func fakeJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	body, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return hdr + "." + base64.RawURLEncoding.EncodeToString(body) + ".dummy-sig-sentinel"
}

func TestCodexEmailFromJWTPayloadAndSingleSlotMeta(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)

	jwt := fakeJWT(t, map[string]any{"sub": "u1", "email": "codex.user@example.com"})
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-jwt-1","id_token":"`+jwt+`","access_token":"tok-secret"}}`)

	st := ReadAuthStatus(home)
	if st.Email != "codex.user@example.com" {
		t.Fatalf("JWT email = %q, want codex.user@example.com", st.Email)
	}
	listed, err := host.List(ctx)
	if err != nil || listed.Current == nil || listed.Current.Email != "codex.user@example.com" {
		t.Fatalf("单账号 Codex 列表未显示 JWT 邮箱：%+v (%v)", listed.Current, err)
	}
	rawList, _ := json.Marshal(listed)
	if bytes.Contains(rawList, []byte("dummy-sig-sentinel")) || bytes.Contains(rawList, []byte("tok-secret")) {
		t.Fatalf("List 输出泄露令牌原文")
	}

	// 无 id_token 时，单账号无槽位经 SaveCurrentMeta 写入邮箱并在 List 回填。
	home2 := t.TempDir()
	host2 := NewHost(home2, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	writeAuthFile(t, home2, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-meta-1","access_token":"tok-2"}}`)
	SaveCurrentMeta(home2, "meta@example.com", "ChatGPT Plus")
	listed2, err := host2.List(ctx)
	if err != nil || listed2.Current == nil || listed2.Current.Email != "meta@example.com" || listed2.Current.Plan != "ChatGPT Plus" {
		t.Fatalf("无槽位 SaveCurrentMeta 回填失败：%+v (%v)", listed2.Current, err)
	}

	// FormatUsageAndMetaFromRaw 正确规范化套餐名并兼容仅 rateLimits 携带 planType。
	_, email, plan, err := FormatUsageAndMetaFromRaw(
		json.RawMessage(`{"account":{"type":"chatgpt","email":"from-rpc@example.com","planType":"plus"}}`),
		json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":10,"windowDurationMins":300},"planType":"pro"}}`),
	)
	if err != nil || email != "from-rpc@example.com" || plan != "ChatGPT Plus" {
		t.Fatalf("FormatUsageAndMetaFromRaw = (%q, %q, %v)", email, plan, err)
	}
	if _, email2, plan2, err := FormatUsageAndMetaFromRaw(
		nil,
		json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":10,"windowDurationMins":300},"planType":"pro"}}`),
	); err != nil || email2 != "" || plan2 != "ChatGPT Pro 200" {
		t.Fatalf("FormatUsageAndMetaFromRaw(rateLimits-only) = (%q, %q, %v)", email2, plan2, err)
	}
	// 账号接口认不出套餐时，用额度接口报的。
	if _, _, plan3, err := FormatUsageAndMetaFromRaw(
		json.RawMessage(`{"account":{"type":"chatgpt","email":"a@example.com","planType":"unknown"}}`),
		json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":10,"windowDurationMins":300},"planType":"prolite"}}`),
	); err != nil || plan3 != "ChatGPT Pro 100" {
		t.Fatalf("账号报 unknown、额度报 prolite 时套餐 = %q (%v)", plan3, err)
	}
}

// Codex 自管的远程控制后台服务与看门进程不拦切换；切换后重启本账号目录下的后台服务，别的家目录下的不动。
func TestManagedDaemonRestartedOnSwitch(t *testing.T) {
	home := t.TempDir()
	otherHome := t.TempDir()
	host := NewHost(home, "zh-Hans", "zeta-test", accounts.NewGate(), nil, nil)
	ctx := context.Background()
	writeAuthFile(t, home, `{"auth_mode":"chatgpt","tokens":{"access_token":"dummy-a"}}`)
	if _, err := host.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if err := host.SaveRelay(ctx, accounts.RelayInput{Name: "r1", Key: "k1", Create: true}); err != nil {
		t.Fatal(err)
	}

	daemonArgs := []string{"app-server", "--remote-control", "--listen", "unix://", "--managed-daemon"}
	spawnFakeCodex(t, home, daemonArgs)
	spawnFakeCodex(t, home, []string{"app-server", "daemon", "pid-update-loop"})
	spawnFakeCodex(t, otherHome, daemonArgs)
	if procs := host.Procs(); len(procs) != 0 {
		t.Fatalf("后台服务与看门进程不应算作阻碍：%+v", procs)
	}

	t.Setenv(fakeCodexEnv, "1") // 让被调起的 restart 命令走假 codex 分支
	if err := host.Switch(ctx, "r1"); err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, daemonRestartedMark)); err != nil {
		t.Fatalf("切换后应重启本账号目录的后台服务：%v", err)
	}
	if _, err := os.Stat(filepath.Join(otherHome, daemonRestartedMark)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("不应重启别的家目录下的后台服务：%v", err)
	}
}
