package autocompact

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

type fixture struct {
	t          *testing.T
	home       string
	server     *httptest.Server
	baseTokens atomic.Int64
	// fixedTokens 非零时，普通回复不按消息长度估算，固定报这么多输入 token（量压缩点用）。
	fixedTokens atomic.Int64
	requests    atomic.Int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{
		t:    t,
		home: harness.NewHome(t),
	}
	f.baseTokens.Store(15_000)
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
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
	messages := harness.Arr(body, "messages")
	var lastText string
	if len(messages) > 0 {
		if lastObj, ok := messages[len(messages)-1].(map[string]any); ok {
			lastText = harness.TextOf(lastObj["content"])
		}
	}
	summary := strings.Contains(strings.ToLower(lastText), "summary")
	text := "ok"
	var input int64
	if summary {
		text = "<summary>fake summary</summary>"
		input = 100
	} else {
		input = f.baseTokens.Load() + int64(len(harness.MustJSON(messages)))/4
		if n := f.fixedTokens.Load(); n > 0 {
			input = n
		}
	}
	id := fmt.Sprintf("msg_fake_%d", f.requests.Add(1))
	stream, _ := harness.Bool(body, "stream")
	harness.WriteMessagesResponse(w, stream, id, "claude-fake", input, []map[string]any{harness.TextBlock(text)}, "end_turn")
}

func autoCompactEnv(enabled bool, percent int) map[string]string {
	if !enabled {
		return map[string]string{"DISABLE_AUTO_COMPACT": "1"}
	}
	if percent >= 1 && percent <= 100 {
		return map[string]string{"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE": strconv.Itoa(percent)}
	}
	return nil
}

func (f *fixture) startClaude(settings string, env map[string]string) *harness.Claude {
	f.t.Helper()
	args := []string{"--permission-mode", "default"}
	c := harness.StartClaude(f.t, harness.ClaudeOptions{
		Home:     f.home,
		BaseURL:  f.server.URL,
		Settings: settings,
		Args:     args,
		Env:      env,
	})
	c.Control(map[string]any{"subtype": "initialize"})
	return c
}

func turn(c *harness.Claude, prompt string) []map[string]any {
	c.User(prompt, "", nil)
	return c.Until(90*time.Second, func(o map[string]any) bool {
		return harness.Str(o, "type") == "result"
	})
}

func contextUsage(c *harness.Claude) map[string]any {
	resp := c.Control(map[string]any{"subtype": "get_context_usage"})
	if inner := harness.Obj(resp, "response"); inner != nil {
		return inner
	}
	return map[string]any{}
}

func bigPrompt(n int) string {
	return fmt.Sprintf("hello %d %s", n, strings.Repeat("lorem ipsum dolor sit amet ", 3000))
}

func isCompacting(events []map[string]any) bool {
	for _, e := range events {
		if harness.Str(e, "type") == "system" &&
			harness.Str(e, "subtype") == "status" &&
			harness.Str(e, "status") == "compacting" {
			return true
		}
	}
	return false
}

func compactBoundary(events []map[string]any) map[string]any {
	for _, e := range events {
		if harness.Str(e, "type") == "system" && harness.Str(e, "subtype") == "compact_boundary" {
			return harness.Obj(e, "compact_metadata")
		}
	}
	return nil
}

func phoneSettings(window int64) string {
	return fmt.Sprintf(`{"autoCompactEnabled":true,"autoCompactWindow":%d}`, window)
}

func TestDefaultCompactsAtWindowMinusBuffers(t *testing.T) {
	f := newFixture(t)
	c := f.startClaude(phoneSettings(100_000), autoCompactEnv(true, 0))
	defer c.Close()

	usage := contextUsage(c)
	if v, _ := harness.Int64(usage, "maxTokens"); v != 100_000 {
		t.Fatalf("maxTokens=%d，应为 100000", v)
	}
	if v, _ := harness.Int64(usage, "autoCompactThreshold"); v != 67_000 {
		t.Fatalf("autoCompactThreshold=%d，应为 67000", v)
	}
	if v, ok := harness.Bool(usage, "isAutoCompactEnabled"); !ok || !v {
		t.Fatalf("isAutoCompactEnabled=%v", usage["isAutoCompactEnabled"])
	}
	if got := harness.Str(usage, "autocompactSource"); got != "settings" {
		t.Fatalf("autocompactSource=%q，应为 settings", got)
	}
	if isCompacting(turn(c, bigPrompt(0))) {
		t.Fatal("第 1 轮不应压缩")
	}
	if isCompacting(turn(c, bigPrompt(1))) {
		t.Fatal("第 2 轮不应压缩")
	}
	boundary := compactBoundary(turn(c, bigPrompt(2)))
	if got := harness.Str(boundary, "trigger"); got != "auto" {
		t.Fatalf("trigger=%q，应为 auto", got)
	}
}

func TestPercentOverrideCompactsEarlierButIsNotReported(t *testing.T) {
	f := newFixture(t)
	c := f.startClaude(phoneSettings(100_000), autoCompactEnv(true, 60))
	defer c.Close()

	usage := contextUsage(c)
	if v, _ := harness.Int64(usage, "autoCompactThreshold"); v != 67_000 {
		t.Fatalf("autoCompactThreshold=%d，应为 67000", v)
	}
	if isCompacting(turn(c, bigPrompt(0))) {
		t.Fatal("第 1 轮不应压缩")
	}
	if !isCompacting(turn(c, bigPrompt(1))) {
		t.Fatal("第 2 轮应开始压缩")
	}
}

func TestDisableSwitchWinsOverSettingsAndKeepsManualCompact(t *testing.T) {
	f := newFixture(t)
	settings := phoneSettings(100_000)
	c := f.startClaude(settings, autoCompactEnv(false, 60))

	usage := contextUsage(c)
	if v, ok := harness.Bool(usage, "isAutoCompactEnabled"); !ok || v {
		t.Fatalf("isAutoCompactEnabled=%v，应为 false", usage["isAutoCompactEnabled"])
	}
	if _, exists := usage["autoCompactThreshold"]; exists && usage["autoCompactThreshold"] != nil {
		t.Fatalf("autoCompactThreshold 应为空：%v", usage["autoCompactThreshold"])
	}
	if v, _ := harness.Int64(usage, "maxTokens"); v <= 100_000 {
		t.Fatalf("关着时窗口应回到模型本身：%v", usage)
	}
	for n := range 3 {
		if isCompacting(turn(c, bigPrompt(n))) {
			t.Fatalf("第 %d 轮不应自动压缩", n)
		}
	}
	if got := harness.Str(compactBoundary(turn(c, "/compact")), "trigger"); got != "manual" {
		t.Fatalf("手动压缩 trigger=%q，应为 manual", got)
	}
	c.Close()

	gotSettings, err := os.ReadFile(filepath.Join(f.home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotSettings) != settings {
		t.Fatalf("settings.json 被改动：%s", gotSettings)
	}
	if raw, err := os.ReadFile(filepath.Join(f.home, ".claude.json")); err == nil && strings.Contains(string(raw), "autoCompactEnabled") {
		t.Fatalf(".claude.json 不应包含 autoCompactEnabled：%s", raw)
	}
}

func TestClaudeCodeOwnSwitchStillApplies(t *testing.T) {
	f := newFixture(t)
	c := f.startClaude(`{"autoCompactEnabled":false}`, autoCompactEnv(true, 0))
	defer c.Close()

	usage := contextUsage(c)
	if v, ok := harness.Bool(usage, "isAutoCompactEnabled"); !ok || v {
		t.Fatalf("isAutoCompactEnabled=%v，应为 false", usage["isAutoCompactEnabled"])
	}
}

// compactProbe 在 window 窗口、percent 百分比下开一个进程：第 1 轮回复报 15000 输入 token（正常的固定前缀，
// 不触发「固定前缀超过压缩点」的特殊路径），第 2 轮回复报 reported，返回第 3 轮的压缩分界元数据（没压缩为 nil）。
// Claude Code 在第 3 轮发请求前用「上一条回复的用量 + 新消息估算」比压缩点，到了就自动压缩，pre_tokens 就是它比的数。
func (f *fixture) compactProbe(window int64, percent int, reported int64) map[string]any {
	f.t.Helper()
	c := f.startClaude(phoneSettings(window), autoCompactEnv(true, percent))
	defer c.Close()
	f.fixedTokens.Store(15_000)
	turn(c, "hello 0")
	f.fixedTokens.Store(reported)
	turn(c, "hello 1")
	return compactBoundary(turn(c, "hello 2"))
}

// actualThresholdIs 用两次探测核对 Claude Code 真正的压缩点恰好是 want：
// 先让第 2 轮报 want，必须自动压缩，从 pre_tokens 得出第 3 轮在报数之外多算的 extra（新消息估算等，固定输入下是定值）；
// 再报 want-extra-1，让它比的数正好差 1 到压缩点，必须不压缩。
// 不再从调试日志抓压缩点：Claude Code 2.1.341 删掉了 2.1.340 还在打的
// 「autocompact: fixed prefix ~N > threshold T」那一行，调试日志里的 tokens 也已脱敏成 [REDACTED]。
func (f *fixture) actualThresholdIs(window int64, percent int, want int64) {
	f.t.Helper()
	at := f.compactProbe(window, percent, want)
	if got := harness.Str(at, "trigger"); got != "auto" {
		f.t.Fatalf("报 %d 时应自动压缩，压缩分界=%v", want, at)
	}
	pre, _ := harness.Int64(at, "pre_tokens")
	extra := pre - want
	if extra < 0 || extra >= 1_000 {
		f.t.Fatalf("pre_tokens=%d，与报的 %d 差得不对", pre, want)
	}
	if below := f.compactProbe(window, percent, want-extra-1); below != nil {
		f.t.Fatalf("比的数为 %d（差 1 到 %d）时不应压缩，压缩分界=%v", want-1, want, below)
	}
}

// 带百分比时 Claude Code 实际用的压缩点：40 万窗口、70% 是 266000（2.1.340 与 2.1.341 实测一致）。
// get_context_usage 报的压缩点不含百分比，Zeta 自己算（helper/usage 的 compactThreshold）；
// usage 的 TestCompactPointAndFractions 用同一组数核对它，Claude Code 改了算法时两边一起改。
func TestPercentOverrideThresholdForA400kWindowAt70(t *testing.T) {
	newFixture(t).actualThresholdIs(400_000, 70, 266_000)
}

// 不带百分比时实际压缩点就是 get_context_usage 报的那个：10 万窗口是 67000。
func TestDefaultThresholdMatchesReported(t *testing.T) {
	f := newFixture(t)
	c := f.startClaude(phoneSettings(100_000), autoCompactEnv(true, 0))
	reported, _ := harness.Int64(contextUsage(c), "autoCompactThreshold")
	c.Close()
	if reported != 67_000 {
		t.Fatalf("报的 autoCompactThreshold=%d，应为 67000", reported)
	}
	f.actualThresholdIs(100_000, 0, reported)
}
