package mobile

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 面板的几个请求转给聊天页对话的 conv.mcp_*，参数照传、结果原样交回；核心答的出错原样成了 error。
func TestMCPPanelRoutes(t *testing.T) {
	x := openComposer(t, t.TempDir())
	const servers = `{"servers":[{"name":"github","status":"connected","action":"toggle","can_logout":true,"summary":"已连接 · 2 个工具"}]}`
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		x.mu.Lock()
		x.calls = append(x.calls, req)
		x.mu.Unlock()
		switch req.Method {
		case "conv.mcp_status", "conv.mcp_toggle", "conv.mcp_reconnect", "conv.mcp_logout":
			return json.RawMessage(servers), nil
		case "conv.mcp_login":
			return json.RawMessage(`{"auth_url":"https://example.com/auth","callback_expected":true}`), nil
		case "conv.mcp_login_callback":
			return nil, hubtest.Refuse("登录没成：invalid_grant", "errMcpFailed")
		case "config.models.read":
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		}
		return nil, nil
	})

	st := call[coreapi.MCPStatus](t, x.c, "chat.mcp_status", nil)
	if len(st.Servers) != 1 || st.Servers[0].Name != "github" || st.Servers[0].Action != coreapi.MCPActionToggle ||
		!st.Servers[0].CanLogout || st.Servers[0].Summary != "已连接 · 2 个工具" {
		t.Fatalf("chat.mcp_status: %+v", st)
	}
	call[coreapi.MCPStatus](t, x.c, "chat.mcp_toggle", map[string]any{"name": "github", "enabled": false})
	if got := x.waitCall(t, "conv.mcp_toggle"); got.Str("name") != "github" || got.Params["enabled"] != false {
		t.Fatalf("conv.mcp_toggle: %s", got.JSON())
	}
	call[coreapi.MCPStatus](t, x.c, "chat.mcp_reconnect", map[string]any{"name": "local-db"})
	if got := x.waitCall(t, "conv.mcp_reconnect"); got.Str("name") != "local-db" {
		t.Fatalf("conv.mcp_reconnect: %s", got.JSON())
	}
	call[coreapi.MCPStatus](t, x.c, "chat.mcp_logout", map[string]any{"name": "github"})
	if got := x.waitCall(t, "conv.mcp_logout"); got.Str("name") != "github" {
		t.Fatalf("conv.mcp_logout: %s", got.JSON())
	}
	login := call[coreapi.MCPLogin](t, x.c, "chat.mcp_login", map[string]any{"name": "notion"})
	if login.AuthURL != "https://example.com/auth" || !login.CallbackExpected {
		t.Fatalf("chat.mcp_login: %+v", login)
	}
	params := `{"name":"notion","callback_url":"http://localhost:59741/callback?code=x"}`
	if got := failure(x.c, "chat.mcp_login_callback", params); got != "登录没成：invalid_grant" {
		t.Fatalf("chat.mcp_login_callback 出错 = %q", got)
	}
	if got := x.waitCall(t, "conv.mcp_login_callback"); got.Str("callback_url") != "http://localhost:59741/callback?code=x" {
		t.Fatalf("conv.mcp_login_callback: %s", got.JSON())
	}
}

// 聊天页没开对话时答出错，不去连设备。
func TestMCPPanelWithoutChat(t *testing.T) {
	c, _ := newCore(t)
	if got := failure(c, "chat.mcp_status", `{}`); got == "" {
		t.Fatal("没开对话时 chat.mcp_status 应出错")
	}
}

// 新的 Claude Code 对话也能设启动项（can_edit_launch），set_agent、set_extra_dirs 转给核心。
func TestComposerLaunchOptionsForClaude(t *testing.T) {
	x := openComposer(t, t.TempDir())
	if comp := composerOf(t, x.c); !comp.CanEditLaunch {
		t.Fatalf("Claude 新对话应能设启动项：%+v", comp)
	}
	call[map[string]bool](t, x.c, "composer.set_agent", map[string]string{"value": "code-reviewer"})
	if got := x.waitCall(t, "conv.set_agent"); got.Str("value") != "code-reviewer" {
		t.Fatalf("conv.set_agent: %s", got.JSON())
	}
	call[map[string]bool](t, x.c, "composer.set_extra_dirs", map[string]any{"dirs": []string{"/srv/data"}})
	if got := x.waitCall(t, "conv.set_extra_dirs"); len(got.Strs("extra_dirs")) != 1 {
		t.Fatalf("conv.set_extra_dirs: %s", got.JSON())
	}
	x.push(t, `"session":"s1"`)
	if comp := composerOf(t, x.c); comp.CanEditLaunch {
		t.Fatal("对话开始后不能再设启动项")
	}
}
