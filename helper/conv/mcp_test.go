package conv

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 请求的写法和应答的样子照 Claude Code 2.1.332 实测（临时 HOME，一个本机假的要 OAuth 的 MCP 服务器）：
// mcp_toggle、mcp_reconnect、mcp_oauth_callback_url 成功时应答没有 response；Claude Code 换到令牌后不自己重连。

type asked struct {
	v   any
	err error
}

// ask 在后台发一个 conv.* 请求，结果从返回的通道里来。
func (h *harness) ask(client int, method string, params map[string]any) <-chan asked {
	params["method"] = method
	b, _ := json.Marshal(params)
	out := make(chan asked, 1)
	go func() {
		v, err := h.m.Request(client, method, b)
		out <- asked{v, err}
	}()
	return out
}

// waitLink 等起好第 i 个进程。
func (h *harness) waitLink(i int) *fakeLink {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		n := len(h.links)
		h.mu.Unlock()
		if n > i {
			return h.link(i)
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("没起第 %d 个进程", i+1)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

const statusReply = `{"mcpServers":[` +
	`{"name":"good","status":"connected","serverInfo":{"name":"fake","version":"1.2"},` +
	`"config":{"type":"http","url":"https://x/mcp","headers":{"Authorization":"Bearer secret"}},"transport":"http","scope":"user",` +
	`"tools":[{"name":"ping","annotations":{}},{"name":"pong","annotations":{}}]},` +
	`{"name":"remote","status":"needs-auth","config":{"type":"http","url":"https://y/mcp"},"transport":"http","scope":"project"}]}`

func wantStatus(t *testing.T, got any) {
	t.Helper()
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), "config") {
		t.Fatalf("结果带出了配置：%s", b)
	}
	want := `{"servers":[{"name":"good","status":"connected","action":"toggle","can_logout":true,` +
		`"summary":"已连接 · 2 个工具 · 用户级"},` +
		`{"name":"remote","status":"needs-auth","action":"login","summary":"需要登录 · http"}]}`
	if string(b) != want {
		t.Fatalf("状态\n得到 %s\n想要 %s", b, want)
	}
}

func TestMCPStatusStartsProcess(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	done := h.ask(1, "conv.mcp_status", map[string]any{"conv": "a"})
	l := h.waitLink(0)
	_, id := waitRequest(t, l, "mcp_status", 1)
	h.respond(h.conv(1, "a"), l, id, statusReply, "")
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	wantStatus(t, r.v)
}

func TestMCPToggle(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	done := h.ask(1, "conv.mcp_toggle", map[string]any{"conv": "a", "name": "good", "enabled": false})
	l := h.waitLink(0)
	c := h.conv(1, "a")
	req, id := waitRequest(t, l, "mcp_toggle", 1)
	if req["serverName"] != "good" || req["enabled"] != false {
		t.Fatalf("请求：%v", req)
	}
	h.respond(c, l, id, "", "")
	_, id = waitRequest(t, l, "mcp_status", 1)
	h.respond(c, l, id, statusReply, "")
	if r := <-done; r.err != nil {
		t.Fatal(r.err)
	} else {
		wantStatus(t, r.v)
	}

	// Claude Code 答了出错：带它的原文，不再取状态
	done = h.ask(1, "conv.mcp_reconnect", map[string]any{"conv": "a", "name": "nosuch"})
	req, id = waitRequest(t, l, "mcp_reconnect", 1)
	if req["serverName"] != "nosuch" {
		t.Fatalf("请求：%v", req)
	}
	h.respond(c, l, id, "", "Server not found: nosuch")
	r := <-done
	if coded, ok := errors.AsType[*locales.Error](r.err); !ok || coded.Code() != "errMcpFailed" || !strings.Contains(r.err.Error(), "Server not found: nosuch") {
		t.Fatalf("出错：%v", r.err)
	}
	if n := len(l.lines("control_request/mcp_status")); n != 1 {
		t.Fatalf("出错后又取了状态：%d 次", n)
	}
}

func TestMCPLogin(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	done := h.ask(1, "conv.mcp_login", map[string]any{"conv": "a", "name": "remote"})
	l := h.waitLink(0)
	c := h.conv(1, "a")
	req, id := waitRequest(t, l, "mcp_authenticate", 1)
	if req["serverName"] != "remote" {
		t.Fatalf("请求：%v", req)
	}
	h.respond(c, l, id, `{"authUrl":"https://y/authorize?state=s1","requiresUserAction":true,"callbackExpected":true,`+
		`"redirectScheme":"localhost","state":"s1","callbackPort":59741}`, "")
	r := <-done
	if b, _ := json.Marshal(r.v); r.err != nil || string(b) != `{"auth_url":"https://y/authorize?state=s1","callback_expected":true}` {
		t.Fatalf("登录：%s %v", b, r.err)
	}

	// 交回的网址不对：原样报出错，登录还等着
	cb := "http://localhost:59741/callback?code=abc&state=s1"
	done = h.ask(1, "conv.mcp_login_callback", map[string]any{"conv": "a", "name": "remote", "callback_url": "http://localhost/x"})
	_, id = waitRequest(t, l, "mcp_oauth_callback_url", 1)
	h.respond(c, l, id, "", "Callback URL not accepted")
	if r := <-done; r.err == nil || !strings.Contains(r.err.Error(), "Callback URL not accepted") {
		t.Fatalf("网址不对时：%v", r.err)
	}

	// 交对了：重连这台再取状态
	done = h.ask(1, "conv.mcp_login_callback", map[string]any{"conv": "a", "name": "remote", "callback_url": cb})
	req, id = waitRequest(t, l, "mcp_oauth_callback_url", 2)
	if req["serverName"] != "remote" || req["callbackUrl"] != cb {
		t.Fatalf("请求：%v", req)
	}
	h.respond(c, l, id, "", "")
	req, id = waitRequest(t, l, "mcp_reconnect", 1)
	if req["serverName"] != "remote" {
		t.Fatalf("重连：%v", req)
	}
	h.respond(c, l, id, "", "")
	_, id = waitRequest(t, l, "mcp_status", 1)
	h.respond(c, l, id, statusReply, "")
	if r := <-done; r.err != nil {
		t.Fatal(r.err)
	} else {
		wantStatus(t, r.v)
	}
}

// 不用用户去登录（已经有令牌）：直接重连，结果里是状态。重连失败也照样取状态。
func TestMCPLoginWithoutUser(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	done := h.ask(1, "conv.mcp_login", map[string]any{"conv": "a", "name": "remote"})
	l := h.waitLink(0)
	c := h.conv(1, "a")
	_, id := waitRequest(t, l, "mcp_authenticate", 1)
	h.respond(c, l, id, `{"requiresUserAction":false,"callbackExpected":false}`, "")
	_, id = waitRequest(t, l, "mcp_reconnect", 1)
	h.respond(c, l, id, "", "ECONNREFUSED")
	_, id = waitRequest(t, l, "mcp_status", 1)
	h.respond(c, l, id, `{"mcpServers":[{"name":"remote","status":"failed","error":"ECONNREFUSED"}]}`, "")
	r := <-done
	if b, _ := json.Marshal(r.v); r.err != nil ||
		string(b) != `{"auth_url":"","callback_expected":false,"servers":[{"name":"remote","status":"failed","action":"reconnect","summary":"ECONNREFUSED"}]}` {
		t.Fatalf("%s %v", b, r.err)
	}
}

func TestMCPAgyRefused(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	r := <-h.ask(1, "conv.mcp_status", map[string]any{"conv": "a"})
	if r.err != errMCPClaudeOnly {
		t.Fatalf("Antigravity 对话：%v", r.err)
	}
	if len(h.links) != 0 {
		t.Fatal("为它起了进程")
	}
}

// plugin_errors 每一轮的 init 里都有：同一个进程每条只提示一次，换了进程再提示。
func TestPluginErrorsNotice(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	init := func(errs string) string {
		return `{"type":"system","subtype":"init","session_id":"s1","model":"claude-fake","permissionMode":"default",` +
			`"plugin_errors":` + errs + `}`
	}
	bad := `[{"plugin":"inline[0]","type":"path-not-found","message":"Path not found: /p","path":"/p"}]`
	h.feed(c, l, init(bad), init(bad), init(`[]`))
	notices := func() []map[string]any {
		h.mu.Lock()
		defer h.mu.Unlock()
		var out []map[string]any
		for _, it := range h.client(1).items {
			m := it.(map[string]any)
			if m["kind"] == "notice" && m["code"] == "noticePluginError" {
				out = append(out, m)
			}
		}
		return out
	}
	n := notices()
	if len(n) != 1 || n[0]["error"] != true {
		t.Fatalf("提示：%v", n)
	}
	if args := n[0]["args"].(map[string]any); args["plugin"] != "inline[0]" || args["message"] != "Path not found: /p" {
		t.Fatalf("参数：%v", args)
	}
	_, _ = c.Call(func() (any, error) { c.closeProcess(true); return nil, nil })
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, h.link(1), init(bad))
	if n := notices(); len(n) != 2 {
		t.Fatalf("换了进程后：%d 条", len(n))
	}
}

// Claude Code 新对话也能设 --agent、--add-dir；--sandbox 只给 Antigravity。改的时候收掉预先起好的进程。
func TestClaudeLaunchOptions(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	prepared := h.link(0)
	h.call(1, "conv.set_agent", map[string]any{"conv": "a", "value": " reviewer "})
	h.call(1, "conv.set_extra_dirs", map[string]any{"conv": "a", "extra_dirs": []string{"/d1", " ", "/d2", "/d1"}})
	prepared.mu.Lock()
	stopped := prepared.stopped
	prepared.mu.Unlock()
	if !stopped {
		t.Fatal("预先起好的进程没收掉")
	}
	if h.state(1, "agent") != "reviewer" || stringify(h.state(1, "extra_dirs")) != `["/d1","/d2"]` {
		t.Fatalf("状态：%v %v", h.state(1, "agent"), h.state(1, "extra_dirs"))
	}
	if _, err := h.m.Request(1, "conv.set_sandbox", []byte(`{"conv":"a","sandbox":true}`)); err != errSandboxAgyOnly {
		t.Fatalf("Claude Code 对话设沙箱：%v", err)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	args := h.starts[len(h.starts)-1].Args
	if i := slices.Index(args, "--agent"); i < 0 || args[i+1] != "reviewer" {
		t.Fatalf("参数里没有 --agent：%v", args)
	}
	var dirs []string
	for i, a := range args {
		if a == "--add-dir" {
			dirs = append(dirs, args[i+1])
		}
	}
	if !slices.Equal(dirs, []string{"/d1", "/d2"}) || slices.Contains(args, "--sandbox") {
		t.Fatalf("参数：%v", args)
	}
	h.feed(h.conv(1, "a"), h.link(1), initLine("s1"))
	if _, err := h.m.Request(1, "conv.set_agent", []byte(`{"conv":"a","value":"other"}`)); err != errLaunchLocked {
		t.Fatalf("开始后再改：%v", err)
	}
	// 值没变不算改，开始以后也不报错
	h.call(1, "conv.set_agent", map[string]any{"conv": "a", "value": "reviewer"})
}

// 每台怎么显示由核心定：操作、能不能退出登录、是不是 Zeta 自己挂的、那一行的小字。
func TestMCPRows(t *testing.T) {
	s := parseMCPStatus(json.RawMessage(`{"mcpServers":[`+
		`{"name":"local","status":"connected","transport":"stdio","scope":"claudeai","tools":[{"name":"a"}]},`+
		`{"name":"off","status":"disabled","transport":"stdio","scope":"dynamic"},`+
		`{"name":"bad","status":"failed","transport":"sse","scope":"local"},`+
		`{"name":"wait","status":"pending","transport":"http","scope":"project"},`+
		`{"name":"odd","status":"rebooting"},`+
		`{"name":"phone","status":"connected","transport":"sdk","scope":"dynamic"},`+
		`{"name":"other-sdk","status":"connected","transport":"sdk"}]}`), "")
	type row struct {
		action, summary string
		logout, builtin bool
	}
	want := []row{
		{"toggle", "已连接 · 1 个工具 · claude.ai 连接器", false, false},
		{"toggle", "已关闭 · dynamic", false, false},
		{"reconnect", "连接失败", false, false},
		{"", "连接中", false, false},
		{"", "rebooting", false, false},
		{"", "已连接 · 手机工具 · Zeta 提供", false, true},
		{"", "已连接 · Zeta 提供", false, true},
	}
	for i, srv := range s.Servers {
		if got := (row{srv.Action, srv.Summary, srv.CanLogout, srv.Builtin}); got != want[i] {
			t.Errorf("%s：%+v，想要 %+v", srv.Name, got, want[i])
		}
	}
	en := parseMCPStatus(json.RawMessage(`{"mcpServers":[{"name":"x","status":"connected","transport":"stdio","scope":"claudeai","tools":[{"name":"a"}]}]}`), "en")
	if got := en.Servers[0].Summary; got != "Connected · 1 tool · claude.ai connector" {
		t.Errorf("英文：%q", got)
	}
}

func TestPendingMCPFailsWhenPhoneDisconnects(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "options": map[string]any{"phone": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	l := h.waitLink(0)
	c := h.conv(1, "a")

	// 进程发出手机工具 MCP 请求，但手机端还没来得及回复就断开了。
	h.feed(c, l, `{"type":"control_request","request_id":"agy-mcp-1","request":{"subtype":"mcp_message","message":{"jsonrpc":"2.0","id":2,"method":"initialize"}}}`)
	h.m.Gone(1)

	for _, resp := range l.lines("control_response") {
		b, _ := json.Marshal(resp)
		if strings.Contains(string(b), `"request_id":"agy-mcp-1"`) && strings.Contains(string(b), `-32000`) {
			return
		}
	}
	t.Fatalf("手机断开后未给挂起的 mcp_message 补回不可用应答：%v", l.lines("control_response"))
}

func TestFirstMessageRecalledWhenSessionOpenFails(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "帮我查一下"})
	l := h.waitLink(0)
	c := h.conv(1, "a")

	// 未拿到 session_id 就收到错误结果：首条消息应移出列表并放回 recalled，不留重复气泡也不丢失。
	h.feed(c, l, `{"type":"result","subtype":"error_during_execution","is_error":true,"result":"agy acp session/new timed out after 30s"}`)
	recalled := h.call(1, "conv.take_recalled", map[string]any{"conv": "a"})
	b, _ := json.Marshal(recalled)
	if !strings.Contains(string(b), "帮我查一下") {
		t.Fatalf("建会话失败后首条消息应放回 recalled，实际：%s", b)
	}
	for _, txt := range h.texts(1) {
		if txt == "帮我查一下" {
			t.Fatalf("放回 recalled 后原用户气泡应已移出列表，实际：%v", h.texts(1))
		}
	}

	// 一旦拿到 session_id 再报错：会话已落盘，不再把首条消息放回 recalled。
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二次尝试"})
	h.feed(c, l,
		`{"type":"system","subtype":"init","session_id":"s-ok"}`,
		`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"rate limited"}`,
	)
	recalled2 := h.call(1, "conv.take_recalled", map[string]any{"conv": "a"})
	if b2, _ := json.Marshal(recalled2); string(b2) != "null" {
		t.Fatalf("已有 session_id 后报错不应放回 recalled，实际：%s", b2)
	}
}
