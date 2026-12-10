package claudeswitch

// 用例在临时 HOME 里直接调 Switcher 的 Go 接口测试：凭据与账号字段在在用文件与各号存档之间搬动，共用设置留下；
// 同一配置目录上有 Claude Code 进程（原生安装、Desktop 远程 CLI、被替换的文件或名为 claude 的进程）时拒绝；
// 在用的登录按 accountUuid 认；中途出错的换号之后一律拒绝、不补做；非账号目标只退出登录、不存档。
// 令牌、邮箱、编号都是假数据。

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type obj = map[string]any

var (
	sharedCreds = obj{"mcpOAuth": obj{"server": obj{"accessToken": "mcp"}}}
	mainCreds   = obj{
		"claudeAiOauth": obj{"accessToken": "a-token", "refreshToken": "a-refresh"},
		"designOauth":   obj{"refreshToken": "a-design"},
		"mcpOAuth":      sharedCreds["mcpOAuth"],
	}
	mainConfig = obj{
		"oauthAccount":             obj{"accountUuid": "uuid-a", "emailAddress": "a@example.com"},
		"userID":                   "user-a",
		"cachedGrowthBookFeatures": obj{"flag": "a"},
		"projects":                 obj{"/w": obj{"allowedTools": []any{}}},
		"theme":                    "dark",
	}
	secondCreds  = obj{"claudeAiOauth": obj{"accessToken": "b-token", "refreshToken": "b-refresh"}}
	secondConfig = obj{"oauthAccount": obj{"accountUuid": "uuid-b", "emailAddress": "b@example.com"}, "userID": "user-b"}
	secondSlot   = obj{"credentials": secondCreds, "config": secondConfig}
)

const gatewaySettings = `{"env": {"ANTHROPIC_BASE_URL": "https://llm-gateway.example.com"}, "apiKeyHelper": "cat ~/.config/llm-gateway/key"}`

func merge(parts ...obj) obj {
	out := obj{}
	for _, p := range parts {
		for k, v := range p {
			out[k] = v
		}
	}
	return out
}

type env struct {
	t                          *testing.T
	home, creds, config, state string
	pending, targets           string
	proc                       string
	procs                      []*exec.Cmd
	lockTimeout                time.Duration
	writeJSON                  func(string, any, os.FileMode) error
}

// setup：默认账号 claude-a 在用，second 有存档（还没记进 accounts.json）。
func setup(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	e := &env{t: t, home: home, creds: filepath.Join(home, ".claude/.credentials.json"),
		config: filepath.Join(home, ".claude.json"), state: filepath.Join(home, ".local/state/claude-switch"),
		targets: filepath.Join(home, ".config/claude-switch/targets"), lockTimeout: DefaultLockTimeout}
	e.pending = filepath.Join(e.state, "pending.json")
	for _, dir := range []string{filepath.Join(home, ".claude"), e.state} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.write(e.creds, mainCreds)
	e.write(e.config, mainConfig)
	e.write(e.slot("second"), secondSlot)
	t.Cleanup(e.stopFakes)
	return e
}

func (e *env) write(path string, data any) {
	e.t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) writeText(path, text string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// target 放一份非账号目标的设置文件。
func (e *env) target(name, settings string) string {
	e.t.Helper()
	path := filepath.Join(e.targets, name+".json")
	e.writeText(path, settings)
	return path
}

func (e *env) read(path string) obj {
	e.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	var out obj
	if err := json.Unmarshal(data, &out); err != nil {
		e.t.Fatalf("%s：%v", path, err)
	}
	return out
}

// same 按 JSON 值比较（把期望值也过一遍 JSON）。
func (e *env) same(got any, want any, what string) {
	e.t.Helper()
	norm := func(v any) any {
		raw, _ := json.Marshal(v)
		var out any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	if !reflect.DeepEqual(norm(got), norm(want)) {
		e.t.Errorf("%s = %v，期望 %v", what, got, want)
	}
}

func (e *env) slot(name string) string { return filepath.Join(e.state, name+".json") }

func (e *env) current() string {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(e.state, "current"))
	if err != nil {
		e.t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func (e *env) recordAccounts() {
	e.write(filepath.Join(e.state, "accounts.json"), obj{"claude-a": "uuid-a", "second": "uuid-b"})
}

func (e *env) switcher() *Switcher {
	return &Switcher{
		Home:        e.home,
		LockTimeout: e.lockTimeout,
		WriteJSON:   e.writeJSON,
		Proc:        e.proc,
	}
}

// status 是接口读到的状态。
func (e *env) status() Status {
	e.t.Helper()
	st, err := e.switcher().Status()
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *env) switchTo(name string) Result {
	e.t.Helper()
	r, err := e.switcher().Switch(name)
	if err != nil {
		e.t.Fatalf("Switch(%q) 失败：%v", name, err)
	}
	return r
}

func (e *env) add(name string) Result {
	e.t.Helper()
	r, err := e.switcher().Add(name)
	if err != nil {
		e.t.Fatalf("Add(%q) 失败：%v", name, err)
	}
	return r
}

func (e *env) remove(name string) {
	e.t.Helper()
	if err := e.switcher().Remove(name); err != nil {
		e.t.Fatalf("Remove(%q) 失败：%v", name, err)
	}
}

func (e *env) exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (e *env) snapshot() map[string]string {
	e.t.Helper()
	files := []string{e.creds, e.config}
	entries, _ := os.ReadDir(e.state)
	for _, entry := range entries {
		files = append(files, filepath.Join(e.state, entry.Name()))
	}
	sort.Strings(files[2:])
	out := map[string]string{}
	for _, p := range files {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			data, _ := os.ReadFile(p)
			out[p] = string(data)
		}
	}
	return out
}

// assertRefused：拒绝时报错并包含 text，且凭据、配置与 claude-switch 状态目录一个字节都没变。
func (e *env) assertRefused(text string, fn func() error) error {
	e.t.Helper()
	before := e.snapshot()
	err := fn()
	if err == nil {
		e.t.Fatalf("期望拒绝（包含 %q），实际成功", text)
	}
	if !strings.Contains(err.Error(), text) {
		e.t.Errorf("错误 %q 不包含 %q", err.Error(), text)
	}
	if after := e.snapshot(); !reflect.DeepEqual(after, before) {
		e.t.Errorf("拒绝后文件变了")
	}
	return err
}

func contains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("输出没有 %q：\n%s", want, got)
	}
}

// writeExecutable 写一个可执行文件。写的时候拿着 syscall.ForkLock 的读锁：并行用例这时起不了子进程，
// 不会有子进程继承这个写端，随后执行它不会撞上 ETXTBSY（text file busy）。
func writeExecutable(t *testing.T, path string, data []byte) {
	t.Helper()
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, data, 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
}

// fakeClaude 起一个可执行文件位于 Claude Code 安装位置的进程（复制 bash，不用 sleep：有的 sleep 是多合一程序，
// 改名后不认识自己），返回 pid 与可执行文件路径。
func (e *env) fakeClaude(where, name string, extra ...string) (int, string) {
	e.t.Helper()
	if where == "" {
		where = ".local/share/claude/versions"
	}
	if name == "" {
		name = "9.9.9"
	}
	dir := filepath.Join(e.home, where)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	exe := filepath.Join(dir, name)
	if _, err := os.Stat(exe); err != nil {
		bash, err := exec.LookPath("bash")
		if err != nil {
			e.t.Fatal(err)
		}
		data, err := os.ReadFile(bash)
		if err != nil {
			e.t.Fatal(err)
		}
		writeExecutable(e.t, exe, data)
	}
	cmd := exec.Command(exe, "-c", "read -r -t 30 _ || true")
	cmd.Env = append(append(os.Environ(), "HOME="+e.home), extra...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		e.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	_ = stdin
	e.procs = append(e.procs, cmd)
	procDir := "/proc/" + strconv.Itoa(cmd.Process.Pid)
	link := procDir + "/exe"
	// 等子进程完成 execve（exe 指向假程序且 cmdline、environ 与 HOME 均已可读），
	// 与 claudeProcesses 的读取条件一致，避免进程尚在 exec 途中被当成未启动而跳过。
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		got, err := os.Readlink(link)
		cmdline, cmdErr := os.ReadFile(procDir + "/cmdline")
		environ, envErr := os.ReadFile(procDir + "/environ")
		if got == exe && cmdErr == nil && len(cmdline) > 0 && envErr == nil && len(environ) > 0 && parseEnviron(environ)["HOME"] != "" {
			return cmd.Process.Pid, exe
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("5 秒内 %s 未就绪：exe=%q（%v）cmdline=%dB（%v）environ=%dB（%v）",
				procDir, got, err, len(cmdline), cmdErr, len(environ), envErr)
		}
	}
}

func (e *env) stopFakes() {
	for _, cmd := range e.procs {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	e.procs = nil
}

func TestRoundTripMovesAccountAndKeepsShared(t *testing.T) {
	t.Parallel()
	e := setup(t)
	r := e.switchTo("second")
	if r.Target != "second" || r.Live != "claude-a" || !r.Parked || r.Login == nil || r.Login.Name != "second" {
		t.Errorf("Switch(second) = %+v", r)
	}
	e.same(e.read(e.creds), merge(sharedCreds, secondCreds), "凭据")
	config := e.read(e.config)
	e.same(config["oauthAccount"].(obj)["accountUuid"], "uuid-b", "accountUuid")
	e.same(config["userID"], "user-b", "userID")
	if _, ok := config["cachedGrowthBookFeatures"]; ok {
		t.Error("second 的配置里留着默认账号的账号缓存")
	}
	e.same(config["projects"], mainConfig["projects"], "projects")
	if e.current() != "second" || e.exists(e.slot("second")) {
		t.Errorf("current = %s，second 的存档还在 = %v", e.current(), e.exists(e.slot("second")))
	}
	parked := e.read(e.slot("claude-a"))
	keys := func(v any) []string {
		var out []string
		for k := range v.(obj) {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	e.same(keys(parked["credentials"]), []string{"claudeAiOauth", "designOauth"}, "存档的凭据字段")
	e.same(keys(parked["config"]), []string{"cachedGrowthBookFeatures", "oauthAccount", "userID"}, "存档的配置字段")
	for _, path := range []string{e.creds, e.slot("claude-a")} {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("%s 权限 %v", path, info.Mode())
		}
	}

	// second 用了一阵：续期换了令牌、改了一项共用设置
	creds := e.read(e.creds)
	creds["claudeAiOauth"].(obj)["refreshToken"] = "b-refresh-2"
	e.write(e.creds, creds)
	config["theme"] = "light"
	e.write(e.config, config)

	r = e.switchTo("claude-a")
	if r.Target != "claude-a" || r.Live != "second" || !r.Parked || r.Login == nil || r.Login.Name != "claude-a" {
		t.Errorf("Switch(claude-a) = %+v", r)
	}
	e.same(e.read(e.creds), mainCreds, "换回后的凭据")
	e.same(e.read(e.config), merge(mainConfig, obj{"theme": "light"}), "换回后的配置")
	if e.current() != "claude-a" || e.exists(e.slot("claude-a")) {
		t.Errorf("current = %s，默认账号存档还在 = %v", e.current(), e.exists(e.slot("claude-a")))
	}
	e.same(e.read(e.slot("second"))["credentials"].(obj)["claudeAiOauth"].(obj)["refreshToken"], "b-refresh-2", "second 的续期令牌")
}

func TestTargetParksAccountAndSwitchesBack(t *testing.T) {
	t.Parallel()
	e := setup(t)
	settings := e.target("gateway", gatewaySettings)
	r := e.switchTo("gateway")
	if r.Target != "gateway" || r.Live != "claude-a" || !r.Parked || r.Settings != settings || r.Login != nil {
		t.Errorf("Switch(gateway) = %+v", r)
	}
	e.same(e.read(e.creds), sharedCreds, "目标下的凭据")
	e.same(e.read(e.config), obj{"projects": mainConfig["projects"], "theme": "dark"}, "目标下的配置")
	if e.current() != "gateway" || e.exists(e.slot("gateway")) || !e.exists(e.slot("claude-a")) {
		t.Errorf("current = %s，存档不对", e.current())
	}
	if data, _ := os.ReadFile(settings); string(data) != gatewaySettings {
		t.Errorf("设置文件被改了：%s", data)
	}
	st := e.status()
	if st.Current != "gateway" || st.Live != nil || len(st.Targets) != 1 || st.Targets[0] != (Target{Name: "gateway", Settings: settings}) {
		t.Errorf("status = %+v", st)
	}
	if len(st.Accounts) != 2 || st.Accounts[0].Name != "claude-a" || !st.Accounts[0].Parked || st.Accounts[0].Email != "a@example.com" || st.Accounts[1].Name != "second" || !st.Accounts[1].Parked {
		t.Errorf("accounts = %+v", st.Accounts)
	}
	r = e.switchTo("gateway")
	if r.Target != "gateway" || r.Before != "gateway" || r.Parked || r.Settings != settings {
		t.Errorf("再次 Switch(gateway) = %+v", r)
	}

	// 目标下写进 ~/.claude.json 的账号类缓存不带进默认账号
	e.write(e.config, merge(e.read(e.config), obj{"cachedGrowthBookFeatures": obj{}}))
	r = e.switchTo("claude-a")
	if r.Target != "claude-a" || r.Before != "gateway" || r.Parked || r.Login == nil || r.Login.Email != "a@example.com" {
		t.Errorf("Switch(claude-a) = %+v", r)
	}
	e.same(e.read(e.creds), mainCreds, "换回后的凭据")
	e.same(e.read(e.config), mainConfig, "换回后的配置")
	if e.current() != "claude-a" {
		t.Errorf("current = %s", e.current())
	}
	e.same(e.read(filepath.Join(e.state, "accounts.json")), obj{"claude-a": "uuid-a", "second": "uuid-b"}, "accounts.json")
	st = e.status()
	if len(st.Targets) != 1 || st.Targets[0] != (Target{Name: "gateway", Settings: settings}) {
		t.Errorf("targets = %+v", st.Targets)
	}
}

func TestTargetWithBadSettingsChangesNothing(t *testing.T) {
	t.Parallel()
	e := setup(t)
	s := e.switcher()
	e.assertRefused("没有叫 gateway", func() error { _, err := s.Switch("gateway"); return err })
	e.target("gateway", "[]")
	e.assertRefused("不是 JSON 对象", func() error { _, err := s.Switch("gateway"); return err })
	e.target("gateway", `{"env":`)
	e.assertRefused("读不了", func() error { _, err := s.Switch("gateway"); return err })
	// 不是普通文件、名字不合写法的不算目标
	if err := os.Remove(filepath.Join(e.targets, "gateway.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(e.targets, "gateway.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.target("Upper", "{}")
	e.assertRefused("没有叫 gateway", func() error { _, err := s.Switch("gateway"); return err })
	if st := e.status(); len(st.Targets) != 0 {
		t.Errorf("状态里列了不算数的目标：%+v", st.Targets)
	}
}

func TestTargetNamesAreNotAccountNames(t *testing.T) {
	t.Parallel()
	e := setup(t)
	s := e.switcher()
	e.target("gateway", "{}")
	e.assertRefused("是非账号目标", func() error { _, err := s.Add("gateway"); return err })
	e.assertRefused("是非账号目标", func() error { return s.Remove("gateway") })
	// 同名的账号存档：认不清要换到哪个，拒绝
	e.write(e.slot("gateway"), secondSlot)
	e.assertRefused("既是账号又是非账号目标", func() error { _, err := s.Switch("gateway"); return err })
}

func TestUnknownLoginUnderTargetIsNotRecordedAsTarget(t *testing.T) {
	t.Parallel()
	// 目标下用 /login 登了一个没记过的号：不能把它的令牌当成目标存档或记编号
	e := setup(t)
	e.target("gateway", gatewaySettings)
	e.switchTo("gateway")
	stranger := obj{"oauthAccount": obj{"accountUuid": "uuid-c", "emailAddress": "c@example.com"}}
	e.write(e.creds, merge(sharedCreds, obj{"claudeAiOauth": obj{"refreshToken": "c"}}))
	e.write(e.config, merge(obj{"theme": "dark"}, stranger))
	s := e.switcher()
	e.assertRefused("c@example.com", func() error { _, err := s.Switch("second"); return err })
	e.assertRefused("c@example.com", func() error { _, err := s.Switch("gateway"); return err })
	// add 给它起名，不改登录
	r := e.add("third")
	if r.Target != "third" || r.Live != "third" || r.Parked || r.Login == nil || r.Login.Email != "c@example.com" {
		t.Errorf("Add(third) = %+v", r)
	}
	e.same(e.read(filepath.Join(e.state, "accounts.json"))["third"], "uuid-c", "third 的编号")
}

func TestUnlistedCredentialFollowsAccount(t *testing.T) {
	t.Parallel()
	// 以后新增的令牌默认跟账号走，不留给另一个号用
	e := setup(t)
	e.write(e.creds, merge(mainCreds, obj{"futureOauth": obj{"refreshToken": "f"}}))
	e.switchTo("second")
	if _, ok := e.read(e.creds)["futureOauth"]; ok {
		t.Error("新令牌留在了 second 的凭据里")
	}
	if _, ok := e.read(e.slot("claude-a"))["credentials"].(obj)["futureOauth"]; !ok {
		t.Error("新令牌没有存进默认账号的存档")
	}
}

func TestStatusListsCurrentAndParked(t *testing.T) {
	t.Parallel()
	e := setup(t)
	st := e.status()
	if st.Current != "claude-a" || st.Live == nil || st.Live.Email != "a@example.com" {
		t.Errorf("status = %+v", st)
	}
	if len(st.Accounts) != 2 || st.Accounts[0].Name != "claude-a" || !st.Accounts[0].Current ||
		st.Accounts[1].Name != "second" || !st.Accounts[1].Parked || st.Accounts[1].Email != "b@example.com" {
		t.Errorf("accounts = %+v", st.Accounts)
	}
}

// 登录已结束：Claude Code 把续期令牌清成空字符串（LoginEnded）。在用的、存着档的都报，
// 续期凭证过了到期时刻的（Expired）也失效。没有续期令牌字段的（走密钥）、是 null 的、续期令牌还在的都不算结束。
func TestStatusReportsLoginEnded(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.write(e.creds, merge(mainCreds, obj{"claudeAiOauth": obj{"accessToken": "", "refreshToken": ""}}))
	e.write(e.slot("second"), obj{
		"credentials": obj{"claudeAiOauth": obj{"accessToken": "b-token", "refreshToken": "", "refreshTokenExpiresAt": 1900000000000}},
		"config":      secondConfig,
	})
	got := e.status()
	if got.Live == nil || !got.Live.LoginEnded || !got.Live.Expired(time.Now()) {
		t.Errorf("在用的登录续期令牌是空的，live = %+v", got.Live)
	}
	for _, a := range got.Accounts {
		if !a.LoginEnded || !a.Expired(time.Now()) {
			t.Errorf("%s 应当是登录已结束：%+v", a.Name, a)
		}
	}
	if out, err := e.switcher().LoginEnded(); err != nil || !out {
		t.Errorf("LoginEnded() = %v, %v", out, err)
	}

	// 续期凭证过了期：没结束（令牌还在），但已失效
	e.write(e.slot("second"), obj{
		"credentials": obj{"claudeAiOauth": obj{"accessToken": "b-token", "refreshToken": "b-refresh", "refreshTokenExpiresAt": 1000}},
		"config":      secondConfig,
	})
	for _, a := range e.status().Accounts {
		if a.Name == "second" && (a.LoginEnded || !a.Expired(time.Now())) {
			t.Errorf("过了期的 second：%+v", a)
		}
	}

	for _, creds := range []obj{
		mainCreds, // 续期令牌还在
		merge(mainCreds, obj{"claudeAiOauth": obj{"accessToken": "a-token"}}),                                    // 没有续期令牌字段
		merge(mainCreds, obj{"claudeAiOauth": obj{"refreshToken": nil}}),                                         // null 不是 Claude Code 的标记
		merge(mainCreds, obj{"claudeAiOauth": obj{"refreshToken": "a", "refreshTokenExpiresAt": 1900000000000}}), // 还没到期
	} {
		e.write(e.creds, creds)
		if got := e.status(); got.Live == nil || got.Live.LoginEnded || got.Live.Expired(time.Now()) {
			t.Errorf("凭据 %v 不算结束：live = %+v", creds, got.Live)
		}
		if out, err := e.switcher().LoginEnded(); err != nil || out {
			t.Errorf("凭据 %v：LoginEnded() = %v, %v", creds, out, err)
		}
	}
	// 没登录（~/.claude.json 里没有登录编号）时不算结束
	e.write(e.config, obj{})
	e.write(e.creds, obj{"claudeAiOauth": obj{"refreshToken": ""}})
	if out, err := e.switcher().LoginEnded(); err != nil || out {
		t.Errorf("没登录：LoginEnded() = %v, %v", out, err)
	}
}

func TestSameAccountChangesNothing(t *testing.T) {
	t.Parallel()
	e := setup(t)
	r := e.switchTo("claude-a")
	if r.Target != "claude-a" || r.Live != "claude-a" || r.Parked {
		t.Errorf("Switch(claude-a) = %+v", r)
	}
	e.same(e.read(e.creds), mainCreds, "凭据")
	e.same(e.read(e.config), mainConfig, "配置")
	if !e.exists(e.slot("second")) {
		t.Error("second 的存档没了")
	}
}

func TestRunningClaudeBlocksSwitch(t *testing.T) {
	t.Parallel()
	e := setup(t)
	pid, _ := e.fakeClaude("", "")
	s := e.switcher()
	err := e.assertRefused("还有 Claude Code 进程在跑", func() error {
		_, err := s.Switch("second")
		return err
	})
	contains(t, err.Error(), "  "+strconv.Itoa(pid)+" ")
	// 接口给的是带类型的出错，带着挡着的进程
	var busy *BusyError
	if !errors.As(err, &busy) || len(busy.Processes) != 1 || busy.Processes[0].PID != pid {
		t.Errorf("换号的出错 = %#v", err)
	}
	if got := e.status().Running; len(got) != 1 || got[0].PID != pid {
		t.Errorf("running = %+v", got)
	}
}

// 有 Claude Code 开着时，换到的就是在用的、记过的号照做：只改账号逻辑自己的记录，Claude Code 的文件不重写。
// 重新登录失效的号就是这样：登录前起的新名字留在切换记录里，登回来的还是原来那个号，它登录前的旧存档也还在。
func TestRunningClaudeAllowsRelabel(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.switchTo("second")
	if err := os.WriteFile(filepath.Join(e.state, "current"), []byte("third\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.write(e.slot("second"), secondSlot)
	e.fakeClaude("", "")
	untouched := e.inodes(e.config, e.creds)

	e.switchTo("second")
	untouched()
	if got := e.current(); got != "second" {
		t.Errorf("切换记录 = %q", got)
	}
	if e.exists(e.slot("second")) || e.exists(e.pending) {
		t.Error("登录前的旧存档或 pending.json 还在")
	}
	// 要搬令牌的、把没记过的登录记成新名字的照旧拒绝
	s := e.switcher()
	e.assertRefused("还有 Claude Code 进程在跑", func() error { _, err := s.Switch("claude-a"); return err })
	e.login("uuid-x", "x@example.com", "x-refresh")
	e.assertRefused("还有 Claude Code 进程在跑", func() error { _, err := s.Add("fourth"); return err })
	e.assertRefused("还有 Claude Code 进程在跑", func() error { _, err := s.Switch("fourth"); return err })
}

// inodes 记下几个文件现在是哪一份，返回的函数核对它们没被重写过（原子写会换成新文件）。
func (e *env) inodes(paths ...string) func() {
	e.t.Helper()
	before := make([]os.FileInfo, len(paths))
	for i, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			e.t.Fatal(err)
		}
		before[i] = info
	}
	return func() {
		e.t.Helper()
		for i, path := range paths {
			if info, err := os.Stat(path); err != nil || !os.SameFile(before[i], info) {
				e.t.Errorf("%s 被重写了（%v）", path, err)
			}
		}
	}
}

func TestUnreadableProcBlocksSwitch(t *testing.T) {
	t.Parallel()
	// 读不了 /proc（不是 Linux，或 procfs 没挂上）时确认不了有没有进程，拒绝，不当作没有
	e := setup(t)
	e.proc = filepath.Join(e.home, "no-proc")
	s := e.switcher()
	e.assertRefused("确认不了有没有 Claude Code 在跑", func() error { _, err := s.Switch("second"); return err })
	e.assertRefused("确认不了有没有 Claude Code 在跑", func() error { _, err := s.Add("work"); return err })
	if _, err := s.Status(); err == nil || !strings.Contains(err.Error(), "确认不了有没有 Claude Code 在跑") {
		t.Errorf("Status() = %v", err)
	}
}

func TestClaudeOnOtherConfigDirDoesNotBlock(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.fakeClaude("", "", "CLAUDE_CONFIG_DIR="+filepath.Join(e.home, "batch"))
	e.fakeClaude("", "claude", "HOME="+filepath.Join(e.home, "other-user"))
	e.switchTo("second")
	if e.current() != "second" {
		t.Errorf("current = %s", e.current())
	}
}

func TestDesktopReplacedAndNamedExecutablesBlockSwitch(t *testing.T) {
	t.Parallel()
	e := setup(t)
	cases := []struct{ where, name string }{
		{".claude/remote/ccd-cli", ""},
		{"opt/node/bin", "claude"}, // 其他安装方式按进程名认
	}
	for _, c := range cases {
		t.Run(c.where, func(t *testing.T) {
			pid, _ := e.fakeClaude(c.where, c.name)
			err := e.assertRefused("还有 Claude Code 进程在跑", func() error {
				_, err := e.switcher().Switch("second")
				return err
			})
			contains(t, err.Error(), "  "+strconv.Itoa(pid)+" ")
			e.stopFakes()
		})
	}
	// 升级后旧版本文件被删，长跑进程的 exe 显示为 "<路径> (deleted)"
	pid, exe := e.fakeClaude("", "")
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	err := e.assertRefused("还有 Claude Code 进程在跑", func() error {
		_, err := e.switcher().Switch("second")
		return err
	})
	contains(t, err.Error(), "  "+strconv.Itoa(pid)+" ")
	var busy *BusyError
	if !errors.As(err, &busy) || len(busy.Processes) != 1 || busy.Processes[0].PID != pid {
		t.Errorf("换号的出错 = %#v", err)
	}
}

func TestMissingSlotLogsOutForLogin(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.recordAccounts()
	if err := os.Remove(e.slot("second")); err != nil {
		t.Fatal(err)
	}
	r := e.switchTo("second")
	if r.Target != "second" || !r.Parked || r.Login != nil {
		t.Errorf("Switch(second) = %+v", r)
	}
	e.same(e.read(e.creds), sharedCreds, "凭据")
	e.same(e.read(e.config), obj{"projects": mainConfig["projects"], "theme": "dark"}, "配置")
	if e.current() != "second" || !e.exists(e.slot("claude-a")) {
		t.Errorf("current = %s，默认账号存档在 = %v", e.current(), e.exists(e.slot("claude-a")))
	}
}

func TestDefaultAccountIsAlwaysATarget(t *testing.T) {
	t.Parallel()
	// 从 second 起步、默认账号从没登录过：claude-a 照样能换过去（退出登录后 /login），Status 在它登录过之前不列它
	e := setup(t)
	e.switchTo("second")
	if err := os.Remove(e.slot("claude-a")); err != nil {
		t.Fatal(err)
	}
	e.write(filepath.Join(e.state, "accounts.json"), obj{"second": "uuid-b"})
	if got := e.status(); len(got.Accounts) != 1 || got.Accounts[0].Name != "second" {
		t.Errorf("accounts = %+v", got.Accounts)
	}
	r := e.switchTo("claude-a")
	if r.Target != "claude-a" || !r.Parked || r.Login != nil {
		t.Errorf("Switch(claude-a) = %+v", r)
	}
	if e.current() != "claude-a" || !e.exists(e.slot("second")) {
		t.Errorf("current = %s，second 的存档在 = %v", e.current(), e.exists(e.slot("second")))
	}
}

func TestLoginAlreadyOnTargetOnlyFixesRecord(t *testing.T) {
	t.Parallel()
	// 用 /login 直接登进了 second：在用的是新令牌，second 的存档已作废
	e := setup(t)
	e.write(e.config, merge(mainConfig, secondConfig))
	beforeCreds, beforeConfig := e.read(e.creds), e.read(e.config)
	if st := e.status(); st.Current != "claude-a" || st.Live == nil || st.Live.Name != "second" {
		t.Errorf("status = %+v", st)
	}
	e.switchTo("second")
	if e.current() != "second" {
		t.Errorf("current = %s", e.current())
	}
	e.same(e.read(e.creds), beforeCreds, "凭据")
	e.same(e.read(e.config), beforeConfig, "配置")
	if e.exists(e.slot("second")) || e.exists(e.slot("claude-a")) {
		t.Error("留下了存档")
	}
}

func TestLoginIntoOtherAccountIsParkedUnderItsName(t *testing.T) {
	t.Parallel()
	// 记录是默认账号，实际用 /login 登进了 second 且 second 没有存档：换回默认账号时把 second 的令牌存成 second
	e := setup(t)
	e.recordAccounts()
	if err := os.Remove(e.slot("second")); err != nil {
		t.Fatal(err)
	}
	newCreds := obj{"claudeAiOauth": obj{"refreshToken": "b-new"}}
	e.write(e.creds, merge(sharedCreds, newCreds))
	e.write(e.config, merge(obj{"theme": "dark"}, secondConfig))
	e.switchTo("claude-a")
	e.same(e.read(e.slot("second"))["credentials"], newCreds, "second 的存档")
	if e.exists(e.slot("claude-a")) {
		t.Error("默认账号存档还在")
	}
	e.same(e.read(e.creds), sharedCreds, "凭据")
	if e.current() != "claude-a" {
		t.Errorf("current = %s", e.current())
	}
}

func TestUnknownAccountChangesNothing(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.recordAccounts()
	e.write(e.config, merge(mainConfig, obj{"oauthAccount": obj{"accountUuid": "uuid-c", "emailAddress": "c@example.com"}}))
	e.assertRefused("c@example.com", func() error { _, err := e.switcher().Switch("second"); return err })
}

func TestInterruptedSwitchBlocksUntilHandled(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.writeJSON = func(path string, data any, mode os.FileMode) error {
		if filepath.Base(path) == ".credentials.json" {
			return errors.New("disk full")
		}
		return writeJSON(path, data, mode)
	}
	if _, err := e.switcher().Switch("second"); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("写凭据失败时错误 = %v，期望 disk full", err)
	}
	e.writeJSON = nil
	if !e.exists(e.pending) {
		t.Fatal("没有留下 pending.json")
	}
	if st := e.status(); st.Pending == nil || st.Pending.Target != "second" || !strings.Contains(st.Pending.String(), "中途出错") {
		t.Errorf("Pending = %+v", st.Pending)
	}
	// 之后照常用了 claude-a，令牌续期变新：再跑也不能拿计划里的旧令牌覆盖它
	creds := e.read(e.creds)
	creds["claudeAiOauth"].(obj)["refreshToken"] = "a-refresh-2"
	e.write(e.creds, creds)
	s := e.switcher()
	for _, target := range []string{"second", "claude-a"} {
		e.assertRefused("中途出错", func() error { _, err := s.Switch(target); return err })
	}
	e.assertRefused("中途出错", func() error { return s.Remove("second") })
}

func TestTokensWithoutIdentityChangeNothing(t *testing.T) {
	t.Parallel()
	// 没有身份时，claudeAiOauth 以外残留的账号凭据同样不能丢
	e := setup(t)
	e.write(e.config, obj{"theme": "dark"})
	for _, creds := range []obj{mainCreds, merge(sharedCreds, obj{"designOauth": obj{"refreshToken": "d"}})} {
		t.Run(strconv.Itoa(len(creds)), func(t *testing.T) {
			e.write(e.creds, creds)
			e.assertRefused("认不出", func() error { _, err := e.switcher().Switch("second"); return err })
		})
	}
}

func TestSlotWithoutIdentityIsNotLoaded(t *testing.T) {
	t.Parallel()
	e := setup(t)
	for _, credentials := range []obj{secondCreds, {"designOauth": obj{"refreshToken": "d"}}} {
		t.Run(strconv.Itoa(len(credentials)), func(t *testing.T) {
			e.write(e.slot("second"), obj{"credentials": credentials, "config": obj{}})
			e.assertRefused("没有账号身份", func() error { _, err := e.switcher().Switch("second"); return err })
		})
	}
}

func TestLoggedOutLoadsTargetWithoutParking(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.write(e.creds, sharedCreds)
	e.write(e.config, obj{"theme": "dark"})
	if st := e.status(); st.Current != "claude-a" || st.Live != nil {
		t.Errorf("未登录状态不对：%+v", st)
	}
	r := e.switchTo("second")
	if r.Target != "second" || r.Parked || r.Login == nil || r.Login.Email != "b@example.com" {
		t.Errorf("Switch(second) = %+v", r)
	}
	e.same(e.read(e.creds), merge(sharedCreds, secondCreds), "凭据")
	if e.exists(e.slot("claude-a")) {
		t.Error("未登录时不该存档")
	}
}

func TestBusyLockChangesNothing(t *testing.T) {
	t.Parallel()
	e := setup(t)
	if err := os.Mkdir(filepath.Join(e.home, ".claude.json.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.lockTimeout = 0
	e.assertRefused("一直被占用", func() error { _, err := e.switcher().Switch("second"); return err })
	if e.exists(filepath.Join(e.home, ".claude/.oauth_refresh.lock")) {
		t.Error("先取的锁没放掉")
	}
}

// 拿着锁的进程被强行结束时留下的锁：修改时间早于 Claude Code 判它过期的时限就接管，换号照做，做完放掉；
// 没到时限的照样当作有人拿着，等到时限为止后拒绝。
func TestStaleLocksAreTakenOver(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		lock string
		age  time.Duration
		took bool
	}{
		{"配置锁过了 10 秒", ".claude.json.lock", 11 * time.Second, true},
		{"配置锁刚建", ".claude.json.lock", 0, false},
		{"续期锁过了 60 秒", ".claude/.oauth_refresh.lock", 61 * time.Second, true},
		{"续期锁 30 秒前", ".claude/.oauth_refresh.lock", 30 * time.Second, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			dir := filepath.Join(e.home, c.lock)
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-c.age)
			if err := os.Chtimes(dir, old, old); err != nil {
				t.Fatal(err)
			}
			e.lockTimeout = 0
			if !c.took {
				e.assertRefused("一直被占用", func() error { _, err := e.switcher().Switch("second"); return err })
				if !e.exists(dir) {
					t.Error("没过期的锁不该删")
				}
				return
			}
			e.switchTo("second")
			e.same(e.read(e.creds), merge(sharedCreds, secondCreds), "凭据")
			for _, l := range []string{".claude.json.lock", ".claude/.oauth_refresh.lock"} {
				if e.exists(filepath.Join(e.home, l)) {
					t.Errorf("%s 用完没放掉", l)
				}
			}
		})
	}
}

// login 模拟用 /login 登进了编号为 uuid 的号。
func (e *env) login(uuid, email, refresh string) {
	e.t.Helper()
	e.write(e.creds, merge(sharedCreds, obj{"claudeAiOauth": obj{"refreshToken": refresh, "subscriptionType": "max", "refreshTokenExpiresAt": 1900000000000}}))
	config := e.read(e.config)
	config["oauthAccount"] = obj{"accountUuid": uuid, "emailAddress": email}
	e.write(e.config, config)
}

func TestAddParksLiveAndRecordsTheNewLoginLater(t *testing.T) {
	t.Parallel()
	e := setup(t)
	r := e.add("work")
	if r.Target != "work" || !r.Parked || r.Login != nil {
		t.Errorf("Add(work) = %+v", r)
	}
	if e.current() != "work" || !e.exists(e.slot("claude-a")) {
		t.Fatalf("current = %s，默认账号存档在 = %v", e.current(), e.exists(e.slot("claude-a")))
	}
	e.same(e.read(e.creds), sharedCreds, "凭据")
	e.login("uuid-w", "w@example.com", "w-refresh")
	if st := e.status(); st.Current != "work" || st.Live == nil || st.Live.Email != "w@example.com" {
		t.Errorf("status = %+v", st)
	}
	e.switchTo("second")
	e.same(e.read(filepath.Join(e.state, "accounts.json"))["work"], "uuid-w", "work 的编号")
	e.same(e.read(e.slot("work"))["credentials"].(obj)["claudeAiOauth"].(obj)["refreshToken"], "w-refresh", "work 的存档")
	st := e.status()
	var work Account
	for _, a := range st.Accounts {
		if a.Name == "work" {
			work = a
		}
	}
	if !work.Parked || work.Email != "w@example.com" {
		t.Errorf("work account = %+v", work)
	}
	e.switchTo("work")
	if e.current() != "work" || e.exists(e.slot("work")) {
		t.Errorf("current = %s，work 的存档还在 = %v", e.current(), e.exists(e.slot("work")))
	}
}

func TestAddNamesAnUnknownLoginWithoutTouchingIt(t *testing.T) {
	t.Parallel()
	// 记过两个号，又用 /login 登进了第三个：add 只给它起名，不改登录
	e := setup(t)
	e.recordAccounts()
	e.login("uuid-c", "c@example.com", "c-refresh")
	e.assertRefused("claude-switch add", func() error { _, err := e.switcher().Switch("second"); return err })
	creds, config := e.read(e.creds), e.read(e.config)
	r := e.add("third")
	if r.Target != "third" || r.Live != "third" || r.Parked || r.Login == nil || r.Login.Email != "c@example.com" {
		t.Errorf("Add(third) = %+v", r)
	}
	e.same(e.read(e.creds), creds, "凭据")
	e.same(e.read(e.config), config, "配置")
	e.same(e.read(filepath.Join(e.state, "accounts.json"))["third"], "uuid-c", "third 的编号")
	e.switchTo("second")
	if !e.exists(e.slot("third")) {
		t.Error("third 没有存档")
	}
}

func TestAddAndSwitchCheckTheName(t *testing.T) {
	t.Parallel()
	e := setup(t)
	s := e.switcher()
	e.assertRefused("claude-switch add work", func() error { _, err := s.Switch("work"); return err })
	// 未记过且无存档的默认首号 claude-a 可通过 Add 登记一次，登记后再 Add 则被拒
	if r := e.add("claude-a"); r.Target != "claude-a" || r.Live != "claude-a" || r.Parked {
		t.Errorf("Add(claude-a) = %+v", r)
	}
	for _, name := range []string{"second", "claude-a"} {
		e.assertRefused("已经有叫", func() error { _, err := s.Add(name); return err })
	}
	// 没有的名字、不合写法或保留的名字在 Switch/Remove 时认得出是 ErrNotFound；加号时名字不合写法、保留名或已被占用不是
	for _, name := range []string{"work", "Work", "", "accounts", "pending", "add", "remove", "version", "settings"} {
		err := e.assertRefused("", func() error { _, err := s.Switch(name); return err })
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("Switch(%q) = %v, want ErrNotFound", name, err)
		}
		err = e.assertRefused("", func() error { return s.Remove(name) })
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("Remove(%q) = %v, want ErrNotFound", name, err)
		}
	}
	for _, name := range []string{"second", "claude-a", "Work", "", "accounts", "pending", "add", "remove", "version", "settings"} {
		err := e.assertRefused("", func() error { _, err := s.Add(name); return err })
		if errors.Is(err, ErrNotFound) {
			t.Errorf("Add(%q) 不应为 ErrNotFound：%v", name, err)
		}
	}
}

// settings 是保留名，不能当账号或非账号目标名。
func TestSettingsIsNotAName(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.target("settings", gatewaySettings)
	s := e.switcher()
	e.assertRefused("不能当账号名", func() error { _, err := s.Add("settings"); return err })
	err := e.assertRefused("不是能用的账号名", func() error { _, err := s.Switch("settings"); return err })
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Switch(\"settings\") = %v, want ErrNotFound", err)
	}
}

func TestCurrentAccountID(t *testing.T) {
	t.Parallel()
	e := setup(t)
	if got := CurrentAccountID(e.home); got != "uuid-a" {
		t.Errorf("CurrentAccountID = %q, want uuid-a", got)
	}
	if got := CurrentAccountID(t.TempDir()); got != "" {
		t.Errorf("未登录目录 CurrentAccountID = %q, want empty", got)
	}
}

func TestRemoveDeletesOnlyAParkedAccount(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.recordAccounts()
	s := e.switcher()
	for name, want := range map[string]string{"claude-a": "在用的账号", "work": "没有叫 work"} {
		e.assertRefused(want, func() error { return s.Remove(name) })
	}
	e.remove("second")
	if e.exists(e.slot("second")) {
		t.Error("存档还在")
	}
	if _, ok := e.read(filepath.Join(e.state, "accounts.json"))["second"]; ok {
		t.Error("记录还在")
	}
	e.same(e.read(e.creds), mainCreds, "凭据")
	// 默认账号删掉以后不用 add，直接换回去
	e.add("work")
	e.remove("claude-a")
}

// 状态里有身份没有令牌：序列化 Status 后核对不泄露令牌或目标配置内容。
func TestStatusHasIdentitiesButNoTokens(t *testing.T) {
	t.Parallel()
	e := setup(t)
	settings := e.target("gateway", gatewaySettings)
	e.add("work")
	e.login("uuid-w", "w@example.com", "w-refresh")
	got := e.status()
	raw, err := marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	for _, secret := range []string{"a-token", "a-refresh", "a-design", "b-token", "b-refresh", "w-refresh", "mcp", "llm-gateway"} {
		if strings.Contains(out, secret) {
			t.Errorf("Status JSON 里有令牌或设置的内容 %q", secret)
		}
	}
	if got.Current != "work" || got.Live == nil || got.Live.Name != "work" || got.Live.Subscription != "max" || got.Pending != nil ||
		len(got.Running) != 0 || got.Live.RefreshExpiresAt != 1900000000000 {
		t.Errorf("current/live/pending/running 不对：%+v", got)
	}
	var names []string
	for _, a := range got.Accounts {
		names = append(names, a.Name+"|"+a.Email+"|"+strconv.FormatBool(a.Current)+"|"+strconv.FormatBool(a.Parked))
	}
	e.same(names, []string{"claude-a|a@example.com|false|true", "second|b@example.com|false|true", "work|w@example.com|true|false"}, "账号")
	e.same(got.Targets, []Target{{Name: "gateway", Settings: settings}}, "targets")

	// 登进了没记过的号：live 的 name 为空，不列进 accounts
	e.switchTo("second")
	e.login("uuid-x", "x@example.com", "x-refresh")
	if got := e.status(); got.Live == nil || got.Live.Name != "" || got.Live.Email != "x@example.com" {
		t.Errorf("live = %+v", got.Live)
	}
}

// 套餐名 Plan 取 ~/.claude.json 里 oauthAccount.planDisplayName（Claude Code 照服务器的账号资料写的，Max 20x 现在叫 Ultra），
// 和凭据里粗粒度的 subscriptionType（Ultra 的号仍是 max）分开报；没有时为空。
func TestStatusReportsPlanName(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.recordAccounts()
	e.write(e.slot("second"), obj{
		"credentials": obj{"claudeAiOauth": obj{"accessToken": "b-token", "refreshToken": "b-refresh", "subscriptionType": "max"}},
		"config":      obj{"oauthAccount": obj{"accountUuid": "uuid-b", "emailAddress": "b@example.com", "planDisplayName": "Ultra"}},
	})
	status := func() (live *Account, accounts map[string]Account) {
		got := e.status()
		accounts = map[string]Account{}
		for _, a := range got.Accounts {
			accounts[a.Name] = a
		}
		return got.Live, accounts
	}

	// 在用的号资料里没有套餐名：不报 plan；存档里的号报它资料里的名字，subscription 照凭据
	live, accounts := status()
	if live == nil || live.Plan != "" {
		t.Errorf("没有 planDisplayName 的在用登录：live = %+v", live)
	}
	if got := accounts["second"]; got.Plan != "Ultra" || got.Subscription != "max" {
		t.Errorf("存档里的号：plan = %q，subscription = %q，期望 Ultra、max", got.Plan, got.Subscription)
	}
	if got := accounts["claude-a"]; got.Plan != "" {
		t.Errorf("没有 planDisplayName 的号报了 plan = %q", got.Plan)
	}

	// 在用的号有套餐名：报它
	config := e.read(e.config)
	config["oauthAccount"].(obj)["planDisplayName"] = "Pro"
	e.write(e.config, config)
	if live, _ = status(); live == nil || live.Plan != "Pro" {
		t.Errorf("在用登录的 plan：live = %+v，期望 Pro", live)
	}
}

func TestMarshalKeepsHTMLCharacters(t *testing.T) {
	t.Parallel()
	got, err := marshal(map[string]any{"a": "<b>&", "n": []int{1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"a":"<b>&","n":[1,2]}`; string(got) != want {
		t.Fatalf("marshal = %s, want %s", got, want)
	}
	if _, err := marshal(math.NaN()); err == nil {
		t.Fatal("marshal(NaN) 应报错")
	}
}

// 没装过或没跑过 Claude Code 的主机上没有 ~/.claude：换到非账号目标照样成功，续期锁的上级目录随之建好、锁放掉。
func TestSwitchWithoutClaudeDirectory(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.target("gateway", `{"env":{"ANTHROPIC_BASE_URL":"https://gateway.example"}}`)
	if err := os.RemoveAll(filepath.Join(e.home, ".claude")); err != nil {
		t.Fatal(err)
	}
	if r := e.switchTo("gateway"); r.Target != "gateway" {
		t.Errorf("Switch(gateway) = %+v", r)
	}
	if !e.exists(filepath.Join(e.home, ".claude")) {
		t.Error("没建 ~/.claude")
	}
	if e.exists(filepath.Join(e.home, ".claude/.oauth_refresh.lock")) {
		t.Error("续期锁没放掉")
	}
}

func TestStatusWithoutEmailAddress(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.login("uuid-a", "", "a-refresh")
	st := e.status()
	if st.Current != "claude-a" || st.Live == nil || st.Live.Email != "" {
		t.Errorf("status = %+v", st)
	}
}

// 2.1.337 新增账号/组织级键在切号时随原账号存档、不残留在目标号配置里，切回时原样恢复；共用设置（如 migrationVersion）保持不动。
func TestSwitchDoesNotLeakNewAccountKeys(t *testing.T) {
	t.Parallel()
	e := setup(t)
	extraAccountKeys := obj{
		"penguinModeOrgEnabled":                true,
		"claudeCodeFirstTokenDate":             "2026-01-15T00:00:00Z",
		"opusProMigrationComplete":             true,
		"sonnet1m45MigrationComplete":          true,
		"autoCompactOffer":                     obj{"dismissed": true},
		"hasResetAutoModeOptInForDefaultOffer": true,
		"futureFeatureOrgEnabled":              false,
		"nextModelMigrationComplete":           true,
	}
	sharedKeys := obj{
		"migrationVersion": 11,
		"installMethod":    "native",
	}
	e.write(e.config, merge(mainConfig, extraAccountKeys, sharedKeys))

	e.switchTo("second")
	after := e.read(e.config)
	for k := range extraAccountKeys {
		if _, leaked := after[k]; leaked {
			t.Errorf("切到 second 后残留了原账号的键 %s", k)
		}
	}
	for k, want := range sharedKeys {
		e.same(after[k], want, "共用键 "+k)
	}
	parked := e.read(e.slot("claude-a"))["config"].(obj)
	for k, want := range extraAccountKeys {
		e.same(parked[k], want, "存档里的键 "+k)
	}

	// 切回 claude-a 后所有账号键恢复
	e.switchTo("claude-a")
	restored := e.read(e.config)
	for k, want := range extraAccountKeys {
		e.same(restored[k], want, "切回 claude-a 后的键 "+k)
	}
}

func TestResolveAccountName(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.write(filepath.Join(e.state, "accounts.json"), obj{"claude-a": "uuid-a", "claude-b": "uuid-b"})

	if got := ResolveAccountName(e.home, "claude-a", "uuid-a"); got != "claude-a" {
		t.Errorf("匹配当前槽位 = %q, want claude-a", got)
	}
	if got := ResolveAccountName(e.home, "claude-a", "uuid-b"); got != "claude-b" {
		t.Errorf("按 UUID 纠正过期 current = %q, want claude-b", got)
	}
	if got := ResolveAccountName(e.home, "claude-a", "uuid-new"); got != "" {
		t.Errorf("默认槽位已被占用时未归档新号 = %q, want empty", got)
	}
	if got := ResolveAccountName(e.home, "work", "uuid-new"); got != "work" {
		t.Errorf("未绑定的新槽位 = %q, want work", got)
	}

	// 历史有效名 claude 仍登记在 accounts.json 时按 UUID 与槽位正常解析
	e.write(filepath.Join(e.state, "accounts.json"), obj{"claude": "uuid-legacy", "claude-a": "uuid-a"})
	if got := ResolveAccountName(e.home, "claude", "uuid-legacy"); got != "claude" {
		t.Errorf("历史有效名匹配 = %q, want claude", got)
	}
}
