// Package ultracode 锁定 Zeta 开关 Ultracode 所依赖的 Claude Code 行为（隔离 HOME、假 Messages API，2.1.345 实测）：
// get_settings 的 applied 报 ultracode 与 ultracodeAvailable；apply_flag_settings 开关它，用不了时照样回 success；
// 输入框里的 /effort ultracode on 是本地命令（result 带 local_command），不另发事件；它只管本次进程，--resume 接上是关着的。
package ultracode

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

type fixture struct {
	t      *testing.T
	home   string
	server *httptest.Server
	// settings 是起进程时写进隔离 HOME 的设置文件
	settings string

	mu       sync.Mutex
	requests []string // 收到的各次 /v1/messages 请求体
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	harness.RequireClaude(t)
	f := &fixture{t: t, home: harness.NewHome(t), settings: "{}"}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !harness.IsMessagesRequest(r) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		b, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		f.mu.Lock()
		f.requests = append(f.requests, string(b))
		f.mu.Unlock()
		body, _ := harness.ParseObj(string(b))
		harness.WriteMessagesResponse(w, body["stream"] == true, "msg_fake", harness.Str(body, "model"), 10,
			[]map[string]any{harness.TextBlock("OK")}, "end_turn")
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fixture) start(env map[string]string, args ...string) *harness.Claude {
	f.t.Helper()
	c := harness.StartClaude(f.t, harness.ClaudeOptions{Home: f.home, BaseURL: f.server.URL, Settings: f.settings, Env: env, Args: args})
	if r := c.Control(map[string]any{"subtype": "initialize"}); harness.Str(r, "subtype") != "success" {
		f.t.Fatalf("initialize 失败：%v", r)
	}
	return c
}

// applied 问一次 get_settings，返回 applied 里的 ultracode 与 ultracodeAvailable（没有这一项时 present 为假）。
func applied(t *testing.T, c *harness.Claude) (on, available, present bool) {
	t.Helper()
	r := c.Control(map[string]any{"subtype": "get_settings"})
	a := harness.Obj(harness.Obj(r, "response"), "applied")
	if a == nil {
		t.Fatalf("get_settings 没有 applied：%v", r)
	}
	on, _ = a["ultracode"].(bool)
	available, present = a["ultracodeAvailable"].(bool)
	return on, available, present
}

func applyUltracode(t *testing.T, c *harness.Claude, on bool) {
	t.Helper()
	r := c.Control(map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"ultracode": on}})
	if harness.Str(r, "subtype") != "success" {
		t.Fatalf("apply_flag_settings ultracode=%v 没回 success：%v", on, r)
	}
}

// 开上后才有的系统提醒（Workflow 工具说明里另有 "Ultracode is on for the session"，不能拿它判断）。
const onReminder = "Ultracode is on: optimize"

// ask 发一条消息、等这一轮结束，看这一轮发给模型的各次请求里有没有 Ultracode 的提醒（同一轮可能另有起标题之类的辅助请求，
// 先后不定，所以不只看最后一次）。
func (f *fixture) ask(c *harness.Claude) (reminded bool) {
	f.t.Helper()
	f.mu.Lock()
	from := len(f.requests)
	f.mu.Unlock()
	c.User("hi", "", nil)
	c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == from {
		f.t.Fatal("这一轮没有收到模型请求")
	}
	for _, body := range f.requests[from:] {
		if strings.Contains(body, onReminder) {
			return true
		}
	}
	return false
}

// 默认关着、用得了；开上后发给模型的请求里才有 Ultracode 的系统提醒。
func TestApplyFlagSettingsTogglesUltracode(t *testing.T) {
	f := newFixture(t)
	c := f.start(nil)
	if on, available, present := applied(t, c); on || !available || !present {
		t.Fatalf("起来时应关着且可用：on=%v available=%v present=%v", on, available, present)
	}
	if f.ask(c) {
		t.Fatal("关着时发给模型的请求里不该有 Ultracode 的提醒")
	}
	applyUltracode(t, c, true)
	if on, _, _ := applied(t, c); !on {
		t.Fatal("apply_flag_settings 开了之后 applied.ultracode 应为 true")
	}
	if !f.ask(c) {
		t.Fatal("开着时发给模型的请求里应有 Ultracode 的提醒")
	}
	applyUltracode(t, c, false)
	if on, _, _ := applied(t, c); on {
		t.Fatal("apply_flag_settings 关了之后 applied.ultracode 应为 false")
	}
}

// 关了 Workflow 时用不了：apply 照样回 success，applied.ultracode 仍为 false。
func TestUltracodeUnavailableWithoutWorkflows(t *testing.T) {
	f := newFixture(t)
	c := f.start(map[string]string{"CLAUDE_CODE_DISABLE_WORKFLOWS": "1"})
	applyUltracode(t, c, true)
	on, available, present := applied(t, c)
	if on || available || !present {
		t.Fatalf("关了 Workflow 时应报用不了且没开上：on=%v available=%v present=%v", on, available, present)
	}
}

// /effort ultracode on 是本地命令：result 带 local_command "effort"，这一轮里没有 apply_flag_settings 事件，设置里已开上。
func TestSlashEffortUltracodeIsLocalCommand(t *testing.T) {
	f := newFixture(t)
	c := f.start(nil)
	c.User("/effort ultracode on", "", nil)
	events := c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "type") == "result" })
	if got := harness.Str(events[len(events)-1], "local_command"); got != "effort" {
		t.Fatalf("result 的 local_command 应为 effort：%q", got)
	}
	for _, e := range events {
		if harness.Str(e, "type") == "apply_flag_settings" {
			t.Fatalf("/effort 不该另发 apply_flag_settings（Zeta 靠 local_command 去问设置）：%v", e)
		}
	}
	if on, _, _ := applied(t, c); !on {
		t.Fatal("/effort ultracode on 之后 applied.ultracode 应为 true")
	}
}

// Ultracode 随会话进程结束：开着结束进程，--resume 接上同一会话是关着的。
// 这是 Claude Code 的设计（设置项说明：interactive toggles never persist it），Zeta 照这个语义显示，不替用户补开。
func TestUltracodeEndsWithProcess(t *testing.T) {
	f := newFixture(t)
	const session = "5f0c3c1e-9a44-4a55-8c1b-0d3f5a7e9b21"
	c := f.start(nil, "--session-id", session)
	applyUltracode(t, c, true)
	if !f.ask(c) {
		t.Fatal("开着时发给模型的请求里应有 Ultracode 的提醒")
	}
	c.Close()
	c = f.start(nil, "--resume", session)
	if on, available, _ := applied(t, c); on || !available {
		t.Fatalf("接上会话后应关着且可用：on=%v available=%v", on, available)
	}
}

// 用户的设置文件里可以默认开着（所以 Zeta 在用户选了关时也下发）；apply_flag_settings 关得掉。
func TestUltracodeDefaultOnFromSettingsFile(t *testing.T) {
	f := newFixture(t)
	f.settings = `{"ultracode":true}`
	c := f.start(nil)
	if on, available, _ := applied(t, c); !on || !available {
		t.Fatalf("设置文件里开着时起来应开着：on=%v available=%v", on, available)
	}
	applyUltracode(t, c, false)
	if on, _, _ := applied(t, c); on {
		t.Fatal("apply_flag_settings 应关得掉设置文件里默认的开")
	}
}
