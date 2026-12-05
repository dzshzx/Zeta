// Package quota 固定额度显示和账号切换依赖的 Claude Code 行为（2.1.328 实测）。
package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server

	mu       sync.Mutex
	bearers  []string
	fiveHour float64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{
		t:        t,
		home:     harness.NewHome(t),
		fiveHour: 0.25,
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) setFiveHour(v float64) {
	f.mu.Lock()
	f.fiveHour = v
	f.mu.Unlock()
}

func (f *fixture) getBearers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.bearers))
	copy(out, f.bearers)
	return out
}

func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body, ok := harness.ParseObj(string(raw))
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	f.mu.Lock()
	f.bearers = append(f.bearers, r.Header.Get("Authorization"))
	fiveHour := f.fiveHour
	f.mu.Unlock()

	now := time.Now().Unix()
	h := w.Header()
	h.Set("anthropic-ratelimit-unified-status", "allowed")
	h.Set("anthropic-ratelimit-unified-representative-claim", "five_hour")
	h.Set("anthropic-ratelimit-unified-reset", strconv.FormatInt(now+3600, 10))
	h.Set("anthropic-ratelimit-unified-5h-utilization", strconv.FormatFloat(fiveHour, 'f', -1, 64))
	h.Set("anthropic-ratelimit-unified-5h-reset", strconv.FormatInt(now+3600, 10))
	h.Set("anthropic-ratelimit-unified-5h-status", "allowed")
	h.Set("anthropic-ratelimit-unified-7d-utilization", "0.4")
	h.Set("anthropic-ratelimit-unified-7d-reset", strconv.FormatInt(now+3*86400, 10))
	h.Set("anthropic-ratelimit-unified-7d-status", "allowed")

	stream, _ := harness.Bool(body, "stream")
	harness.WriteMessagesResponse(w, stream, "msg_fake", "claude-fake", 10, []map[string]any{harness.TextBlock("ok")}, "end_turn")
}

func (f *fixture) credentialsJSON(name string) string {
	expires := time.Now().Add(30 * 24 * time.Hour).UnixMilli()
	return fmt.Sprintf(
		`{"claudeAiOauth":{"accessToken":"fake-token-%s","refreshToken":"fake-refresh-%s","expiresAt":%d,"scopes":["user:inference","user:profile","user:sessions:claude_code"],"subscriptionType":"max","rateLimitTier":"default_claude_max_20x"}}`,
		name, name, expires,
	)
}

func (f *fixture) oauthAccountObj(name string) map[string]any {
	return map[string]any{
		"accountUuid":      "acc-" + name,
		"emailAddress":     name + "@example.com",
		"organizationUuid": "org-" + name,
		"organizationName": "Org " + name,
		"displayName":      name,
	}
}

// login 写入假的 claude.ai 登录，与 claude auth login 写下的两个文件保持同样的键。
func (f *fixture) login(name string) {
	f.t.Helper()
	harness.WriteFile(f.t, filepath.Join(f.home, ".claude", ".credentials.json"), f.credentialsJSON(name), 0o600)
	cfg := map[string]any{
		"hasCompletedOnboarding": true,
		"oauthAccount":           f.oauthAccountObj(name),
	}
	harness.WriteFile(f.t, filepath.Join(f.home, ".claude.json"), harness.MustJSON(cfg), 0o600)
}

func (f *fixture) configAccount() string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.home, ".claude.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	obj, ok := harness.ParseObj(string(data))
	if !ok {
		f.t.Fatalf("解析 .claude.json 失败：%s", string(data))
	}
	return harness.Str(harness.Obj(obj, "oauthAccount"), "accountUuid")
}

func (f *fixture) accountHost() *accounts.Host {
	return &accounts.Host{
		Home:    f.home,
		Package: "zeta",
		Gate:    accounts.NewGate(),
		Wait:    500 * time.Millisecond,
	}
}

func (f *fixture) startClaude(noPersist bool) *harness.Claude {
	f.t.Helper()
	args := []string{"--permission-prompt-tool", "stdio"}
	if noPersist {
		args = append(args, "--no-session-persistence")
	}
	c := harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:    f.home,
		BaseURL: f.server.URL,
		Args:    args,
		Env: map[string]string{
			"ANTHROPIC_API_KEY": "",
			"HTTPS_PROXY":       "http://127.0.0.1:9",
			"HTTP_PROXY":        "http://127.0.0.1:9",
		},
	})
	c.Control(map[string]any{"subtype": "initialize"})
	return c
}

func turn(c *harness.Claude, prompt string) {
	c.User(prompt, "", nil)
	c.Until(60*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "result"
	})
}

func statusValue(c *harness.Claude, label string) string {
	resp := c.Control(map[string]any{"subtype": "get_status"})
	sections := harness.Arr(harness.Obj(resp, "response"), "sections")
	for _, sec := range sections {
		secObj, _ := sec.(map[string]any)
		for _, row := range harness.Arr(secObj, "rows") {
			rowObj, _ := row.(map[string]any)
			if harness.Str(rowObj, "label") == label {
				return harness.Str(rowObj, "value")
			}
		}
	}
	return ""
}

func floatField(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	if m == nil {
		t.Fatalf("缺少对象，无法读取字段 %q", key)
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			t.Fatalf("字段 %q 不是数值：%v", key, v)
		}
		return f
	default:
		t.Fatalf("字段 %q 不是数值：%T (%v)", key, m[key], m[key])
		return 0
	}
}

func assertNear(t *testing.T, name string, want, got, tol float64) {
	t.Helper()
	if math.Abs(want-got) > tol {
		t.Fatalf("%s = %v, want %v (±%v)", name, got, want, tol)
	}
}

// switchLogin 绕过进程检查换成 name，拿着 ~/.claude.json.lock 先改 ~/.claude.json 再改凭据，各自原子替换。
func (f *fixture) switchLogin(name string) {
	f.t.Helper()
	lockDir := filepath.Join(f.home, ".claude.json.lock")
	if !harness.WaitUntil(10*time.Second, func() bool {
		return os.Mkdir(lockDir, 0o700) == nil
	}) {
		f.t.Fatal("~/.claude.json.lock 一直被占着")
	}
	defer func() { _ = os.Remove(lockDir) }()

	cfgPath := filepath.Join(f.home, ".claude.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		f.t.Fatal(err)
	}
	cfg, ok := harness.ParseObj(string(data))
	if !ok {
		f.t.Fatalf("解析 .claude.json 失败：%s", string(data))
	}
	cfg["oauthAccount"] = f.oauthAccountObj(name)

	cfgTmp := cfgPath + ".tmp"
	harness.WriteFile(f.t, cfgTmp, harness.MustJSON(cfg), 0o600)
	if err := os.Rename(cfgTmp, cfgPath); err != nil {
		f.t.Fatal(err)
	}

	credPath := filepath.Join(f.home, ".claude", ".credentials.json")
	credTmp := credPath + ".tmp"
	harness.WriteFile(f.t, credTmp, f.credentialsJSON(name), 0o600)
	if err := os.Rename(credTmp, credPath); err != nil {
		f.t.Fatal(err)
	}
}

func countRateLimitEvents(events []map[string]any) (int, map[string]any) {
	count := 0
	var last map[string]any
	for _, e := range events {
		if harness.Str(e, "type") == "rate_limit_event" {
			count++
			last = e
		}
	}
	return count, last
}

func TestRateLimitEventsAndGetUsageCarryTheWindows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.login("a")
	claude := f.startClaude(false)
	defer claude.Close()

	turn(claude, "hello")
	_, lastEvent := countRateLimitEvents(claude.Events())
	if lastEvent == nil {
		t.Fatal("未收到 rate_limit_event")
	}
	unified := harness.Obj(harness.Obj(lastEvent, "rate_limit_info"), "unifiedWindows")
	fiveWin := harness.Obj(unified, "five_hour")
	sevenWin := harness.Obj(unified, "seven_day")
	assertNear(t, "five_hour.utilization", 0.25, floatField(t, fiveWin, "utilization"), 1e-9)
	assertNear(t, "seven_day.utilization", 0.4, floatField(t, sevenWin, "utilization"), 1e-9)
	nowMs := float64(time.Now().UnixMilli())
	if floatField(t, fiveWin, "resetsAt")*1000 <= nowMs || floatField(t, sevenWin, "resetsAt")*1000 <= nowMs {
		t.Fatalf("resetsAt 未晚于当前时刻：five=%v seven=%v", fiveWin, sevenWin)
	}

	// 数值变化后才再发一条 rate_limit_event
	f.setFiveHour(0.35)
	turn(claude, "again")
	if count, _ := countRateLimitEvents(claude.Events()); count != 2 {
		t.Fatalf("rate_limit_event 数量 = %d, want 2", count)
	}

	// get_usage：claude.ai 用量接口连不上时，退回响应头里的数值（百分数、ISO 时刻）
	usage := claude.Control(map[string]any{"subtype": "get_usage", "skip_behaviors": true})
	if got := harness.Str(usage, "subtype"); got != "success" {
		t.Fatalf("get_usage subtype = %q, want success", got)
	}
	answer := harness.Obj(usage, "response")
	if got := harness.Str(answer, "subscription_type"); got != "max" {
		t.Fatalf("subscription_type = %q, want max", got)
	}
	limits := harness.Obj(answer, "rate_limits")
	if harness.Arr(limits, "limits") != nil {
		t.Fatalf("离线退回时不应有服务器 limits 数组：%v", limits["limits"])
	}
	assertNear(t, "rate_limits.five_hour", 35.0, floatField(t, harness.Obj(limits, "five_hour"), "utilization"), 1e-6)
	assertNear(t, "rate_limits.seven_day", 40.0, floatField(t, harness.Obj(limits, "seven_day"), "utilization"), 1e-6)

	// 开着的进程在 ~/.claude/sessions 里登记着，账号逻辑据此阻止换号
	host := f.accountHost()
	ctx := context.Background()
	st, err := host.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantBlocker := "其他位置还运行着 1 个 Claude Code（如终端中的 claude），请先退出。"
	if st.Blocker != wantBlocker {
		t.Fatalf("Blocker = %q, want %q", st.Blocker, wantBlocker)
	}
	savedName, err := host.Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if savedName != "claude" {
		t.Fatalf("Save = %q, want claude", savedName)
	}
	err = host.Switch(ctx, "claude-b")
	var busy *accounts.BusyError
	if !errors.As(err, &busy) {
		t.Fatalf("Switch err = %v, want *accounts.BusyError", err)
	}
}

func TestProbeAnswersWithoutLeavingASession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.login("a")

	claude := f.startClaude(true)
	usage := claude.Control(map[string]any{"subtype": "get_usage", "skip_behaviors": true})
	claude.Close()

	if got := harness.Str(usage, "subtype"); got != "success" {
		t.Fatalf("get_usage subtype = %q, want success", got)
	}
	answer := harness.Obj(usage, "response")
	if avail, ok := harness.Bool(answer, "rate_limits_available"); !ok || !avail {
		t.Fatalf("rate_limits_available = %v, want true", answer["rate_limits_available"])
	}
	if got := harness.Str(answer, "subscription_type"); got != "max" {
		t.Fatalf("subscription_type = %q, want max", got)
	}

	var projectFiles []string
	_ = filepath.WalkDir(filepath.Join(f.home, ".claude", "projects"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			projectFiles = append(projectFiles, d.Name())
		}
		return nil
	})
	if len(projectFiles) != 0 {
		t.Fatalf("不应留下会话记录文件：%v", projectFiles)
	}
	entries, _ := os.ReadDir(filepath.Join(f.home, ".claude", "sessions"))
	if len(entries) != 0 {
		t.Fatalf("退出后 ~/.claude/sessions 应为空，实际有 %d 项", len(entries))
	}
	if bearers := f.getBearers(); len(bearers) != 0 {
		t.Fatalf("探测不应发模型请求：%v", bearers)
	}
}

func mustSave(t *testing.T, host *accounts.Host, want string) {
	t.Helper()
	name, err := host.Save(context.Background())
	if err != nil || name != want {
		t.Fatalf("Save = (%q, %v), want (%q, nil)", name, err, want)
	}
}

func accountNames(list []accounts.Account) []string {
	names := make([]string, len(list))
	for i, a := range list {
		names[i] = a.Name
	}
	return names
}

func TestSwitchedLoginIsWhatTheNextProcessUses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.login("a")
	host := f.accountHost()
	ctx := context.Background()

	mustSave(t, host, "claude")
	if prepared, err := host.PrepareLogin(ctx); err != nil || prepared != "claude-b" {
		t.Fatalf("PrepareLogin = (%q, %v), want (claude-b, nil)", prepared, err)
	}
	if st, err := host.List(ctx); err != nil || st.Current != nil {
		t.Fatalf("PrepareLogin 后 Current = %v (err=%v), want nil", st.Current, err)
	}
	f.login("b")
	mustSave(t, host, "claude-b")
	st, err := host.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if names := accountNames(st.Accounts); !slices.Equal(names, []string{"claude-b", "claude"}) {
		t.Fatalf("Accounts = %v, want [claude-b claude]", names)
	}
	if err := host.Switch(ctx, "claude"); err != nil {
		t.Fatal(err)
	}

	claude := f.startClaude(false)
	turn(claude, "hello")
	if got := statusValue(claude, "Email"); got != "a@example.com" {
		t.Fatalf("Email = %q, want a@example.com", got)
	}
	if got := statusValue(claude, "Organization"); got != "Org a" {
		t.Fatalf("Organization = %q, want Org a", got)
	}
	claude.Close()

	if bearers := f.getBearers(); !slices.Equal(bearers, []string{"Bearer fake-token-a"}) {
		t.Fatalf("bearers = %v, want [Bearer fake-token-a]", bearers)
	}
	if got := f.configAccount(); got != "acc-a" {
		t.Fatalf("configAccount = %q, want acc-a", got)
	}
}

func TestAnOpenProcessFollowsASwitchedLogin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.login("a")
	claude := f.startClaude(false)

	turn(claude, "hello")
	f.switchLogin("b")
	turn(claude, "again")

	wantBearers := []string{"Bearer fake-token-a", "Bearer fake-token-b"}
	if bearers := f.getBearers(); !slices.Equal(bearers, wantBearers) {
		t.Fatalf("bearers = %v, want %v", bearers, wantBearers)
	}
	if !harness.WaitUntil(10*time.Second, func() bool {
		return statusValue(claude, "Email") == "b@example.com"
	}) {
		t.Fatal("开着的进程一直报旧账号")
	}
	if got := statusValue(claude, "Organization"); got != "Org b" {
		t.Fatalf("Organization = %q, want Org b", got)
	}
	if got := f.configAccount(); got != "acc-b" {
		t.Fatalf("configAccount = %q, want acc-b", got)
	}
	claude.Close()

	if got := f.configAccount(); got != "acc-b" {
		t.Fatalf("关闭后 configAccount = %q, want acc-b", got)
	}
}
