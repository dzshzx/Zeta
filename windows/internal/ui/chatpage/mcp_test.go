package chatpage

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/ui"
)

// mcpSample 是一个 Claude 对话连着的几台 MCP 服务器，照核心（helper/conv 的 parseMCPStatus）给的样子、用语言 lang 出小字：
// 五种状态各一台、用户级 stdio 手机工具（zeta-phone-use），加上一台 Zeta 内置服务器（builtin）。
func mcpSample(lang string) []coreapi.MCPServer {
	say := func(key string, args ...any) string { return corelocales.M(key, args...).In(lang) }
	return []coreapi.MCPServer{
		{Name: "github", Status: "connected", Action: coreapi.MCPActionToggle, CanLogout: true,
			Summary: say("mcpRowConnected", "tools", 3, "scope", corelocales.M("mcpScopeUser"))},
		{Name: "playwright", Status: "disabled", Action: coreapi.MCPActionToggle, Summary: say("mcpRowDisabled", "scope", corelocales.M("mcpScopeProject"))},
		{Name: "zeta-phone-use", Status: "connected", Action: coreapi.MCPActionToggle,
			Summary: say("mcpRowConnected", "tools", 28, "scope", corelocales.M("mcpScopeUser"))},
		{Name: "notion", Status: "needs-auth", Action: coreapi.MCPActionLogin, Summary: say("mcpRowNeedsAuth", "transport", "http")},
		{Name: "local-db", Status: "failed", Action: coreapi.MCPActionReconnect, Summary: "ECONNREFUSED: Unable to connect"},
		{Name: "ctx7", Status: "pending", Summary: say("mcpRowPending")},
		{Name: "zeta-builtin", Status: "connected", Builtin: true, Summary: say("mcpRowPhone")},
	}
}

// mcpJSON 是 servers 编成的 conv.mcp_status 等的 result。
func mcpJSON(servers []coreapi.MCPServer) string {
	b, err := json.Marshal(coreapi.MCPStatus{Servers: servers})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// mcpWith 是 mcpSample 把名叫 name 的那台换成 srv 以后的 result。
func mcpWith(name string, srv coreapi.MCPServer) string {
	all := mcpSample("")
	for i := range all {
		if all[i].Name == name {
			all[i] = srv
		}
	}
	return mcpJSON(all)
}

// mcpCore 是假核心对 MCP 请求的应答：answers 照方法名答，fail 里有的答出错；别的照 chatFixture.answers。
type mcpCore struct {
	answers map[string]string
	fail    map[string]error
}

// fakeMCP 换上答 MCP 请求的假核心（对话已经打开以后）。
func (f *chatFixture) fakeMCP() *mcpCore {
	m := &mcpCore{answers: map[string]string{"conv.mcp_status": mcpJSON(mcpSample(previewCoreLang))}, fail: map[string]error{}}
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if err := m.fail[c.Method]; err != nil {
			return nil, err
		}
		if r := m.answers[c.Method]; r != "" {
			return json.RawMessage(r), nil
		}
		if r := f.answers[c.Method]; r != "" {
			return json.RawMessage(r), nil
		}
		return nil, nil
	})
	return m
}

// openMCPPanel 在顶栏的对话菜单里点「MCP 服务器」。
func (f *chatFixture) openMCPPanel(t *testing.T) {
	t.Helper()
	f.click(t, "对话操作")
	f.clickMenuItem(t, "MCP 服务器")
}

// 面板列出各台服务器：小字照核心给的 summary，操作照 action，Zeta 挂的（builtin）在最后、没有操作；开关、重连换上整份结果，
// 没成的原因写在那一行下面，面板不关。
func TestMCPPanelListsAndActs(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	m := f.fakeMCP()
	f.openMCPPanel(t)
	if got := f.sent("conv.mcp_status"); len(got) != 1 {
		t.Fatalf("conv.mcp_status：%v", got)
	}
	f.see(t, "仅对此对话生效；如需长期添加或删除服务器，请前往「设置 → box → MCP 服务器」。",
		"github", "已连接 · 3 个工具 · 用户级", "已关闭 · 项目级",
		"zeta-phone-use", "已连接 · 28 个工具 · 用户级",
		"需要登录 · http", "ECONNREFUSED: Unable to connect", "连接中",
		"zeta-builtin", "已连接 · 手机工具 · Zeta 提供", "登录", "重连")
	// 用户级 stdio 的 zeta-phone-use 归入普通可操作组带开关；builtin 服务器没有开关
	var switches []string
	for _, a := range f.tt.AccessAll() {
		if a.Role == ui.RoleSwitch {
			switches = append(switches, a.Name)
		}
	}
	if !slices.Equal(switches, []string{"github", "playwright", "zeta-phone-use"}) {
		t.Errorf("开关：%v", switches)
	}
	// builtin 服务器排在最后一组
	if g, b := f.tt.Texts(), "zeta-builtin"; slices.Index(g, b) < slices.Index(g, "ctx7") {
		t.Errorf("builtin 服务器不在最后：%q", g)
	}

	m.answers["conv.mcp_toggle"] = mcpWith("github", coreapi.MCPServer{Name: "github", Status: "disabled", Action: coreapi.MCPActionToggle, Summary: "已关闭 · 用户级"})
	f.clickRole(t, ui.RoleSwitch, "github")
	if got := f.sent("conv.mcp_toggle"); len(got) != 1 || !strings.Contains(got[0], `"name":"github"`) || !strings.Contains(got[0], `"enabled":false`) {
		t.Fatalf("conv.mcp_toggle：%v", got)
	}
	f.see(t, "已关闭 · 用户级")

	m.fail["conv.mcp_reconnect"] = hubtest.Refuse("重连没成：connection refused", "errMcpFailed")
	f.click(t, "重连")
	if got := f.sent("conv.mcp_reconnect"); len(got) != 1 || !strings.Contains(got[0], `"name":"local-db"`) {
		t.Fatalf("conv.mcp_reconnect：%v", got)
	}
	f.see(t, "重连没成：connection refused", "MCP 服务器")

	// 刷新没成：原因在列表上方，列表照旧
	m.fail["conv.mcp_status"] = hubtest.Refuse("Claude Code 没答", "errMcpFailed")
	f.click(t, "刷新")
	f.see(t, "Claude Code 没答", "github")
	// 关上
	f.click(t, "关闭")
	f.notSee(t, "github")
}

// 任一服务器操作成功并整份替换 servers 后，应清理其他行残留的旧报错。
func TestMCPSettleClearsOtherRowErrors(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	m := f.fakeMCP()
	f.openMCPPanel(t)

	// 先让 local-db 重连失败，界面出现它的行级报错
	m.fail["conv.mcp_reconnect"] = hubtest.Refuse("重连没成：connection refused", "errMcpFailed")
	f.click(t, "重连")
	f.see(t, "重连没成：connection refused")

	// 接着操作 github 成功，返回整份最新状态：local-db 的旧报错应一并清除
	m.answers["conv.mcp_toggle"] = mcpWith("github", coreapi.MCPServer{Name: "github", Status: "disabled", Action: coreapi.MCPActionToggle, Summary: "已关闭 · 用户级"})
	f.clickRole(t, ui.RoleSwitch, "github")
	f.see(t, "已关闭 · 用户级")
	f.notSee(t, "重连没成：connection refused")
	if s := f.app.pane.dialog.mcpState(); s == nil || len(s.rowFailed) != 0 {
		t.Fatalf("操作成功后 rowFailed 未清空：%v", s)
	}
}

// 列表为空时说一句。
func TestMCPPanelEmpty(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	m := f.fakeMCP()
	m.answers["conv.mcp_status"] = `{"servers":[]}`
	f.openMCPPanel(t)
	f.see(t, "此对话未连接 MCP 服务器")
}

// 核心说能退出登录的（can_logout）右键有「退出登录」；别的没有这个菜单。
func TestMCPLogout(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.fakeMCP()
	f.openMCPPanel(t)
	f.menu(t, "github", "退出登录")
	if got := f.sent("conv.mcp_logout"); len(got) != 1 || !strings.Contains(got[0], `"name":"github"`) {
		t.Fatalf("conv.mcp_logout：%v", got)
	}
	if err := f.tt.RightClick("playwright"); err != nil {
		t.Fatal(err)
	}
	if got := f.tt.Menu(); slices.Contains(got, "退出登录") {
		t.Errorf("can_logout 为假的也能退出登录：%q", got)
	}
}

// 登录：打开浏览器、换成登录视图；复制网址；交回的网址不对时说原因、留在登录视图，对了回到列表并换上新状态。
func TestMCPLoginWithCallback(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	m := f.fakeMCP()
	f.openMCPPanel(t)
	m.answers["conv.mcp_login"] = `{"auth_url":"https://auth.example/notion","callback_expected":true}`
	f.click(t, "登录")
	f.tt.Frame()
	if got := f.tt.OpenedURLs(); !slices.Equal(got, []string{"https://auth.example/notion"}) {
		t.Fatalf("打开的网址：%v", got)
	}
	f.see(t, "登录 notion", "1. 已在浏览器中打开登录页（如未打开，请点击下方按钮）", "2. 登录并同意授权", "再次打开登录页")
	f.notSee(t, "github")
	f.click(t, "复制登录网址")
	if got := f.tt.Clipboard(); got != "https://auth.example/notion" {
		t.Errorf("剪贴板：%q", got)
	}
	// 没填时提交不了
	f.click(t, "提交")
	if got := f.sent("conv.mcp_login_callback"); got != nil {
		t.Fatalf("空着也交了：%v", got)
	}
	f.click(t, "粘贴浏览器地址栏里的网址")
	f.tt.Type("http://localhost:5974/callback?code=bad")
	m.fail["conv.mcp_login_callback"] = hubtest.Refuse("这个网址不是这次登录的", "errMcpFailed")
	f.click(t, "提交")
	f.see(t, "这个网址不是这次登录的", "登录 notion")

	delete(m.fail, "conv.mcp_login_callback")
	m.answers["conv.mcp_login_callback"] = mcpWith("notion", coreapi.MCPServer{Name: "notion", Status: "connected", Action: coreapi.MCPActionToggle, CanLogout: true, Summary: "已连接 · 1 个工具 · 用户级"})
	f.link().Took()
	f.click(t, "粘贴浏览器地址栏里的网址")
	f.tt.Key(ui.Shift, ui.KeyEnter) // Shift+Enter 不误提交
	if got := f.sent("conv.mcp_login_callback"); got != nil {
		t.Fatalf("Shift+Enter 也交了：%v", got)
	}
	f.tt.Key(0, ui.KeyEscape) // 登录视图按 Esc 退回列表，不关弹窗
	f.tt.Frame()
	f.notSee(t, "登录 notion")
	f.see(t, "github")

	f.click(t, "登录")
	f.tt.Frame()
	f.click(t, "粘贴浏览器地址栏里的网址")
	f.tt.Type("http://localhost:5974/callback?code=bad")
	f.tt.Key(0, ui.KeyEnter) // 输入框里 Enter 就是提交
	got := f.sent("conv.mcp_login_callback")
	if len(got) != 1 || !strings.Contains(got[0], `"name":"notion"`) || !strings.Contains(got[0], `"callback_url":"http://localhost:5974/callback?code=bad"`) {
		t.Fatalf("conv.mcp_login_callback：%v", got)
	}
	f.notSee(t, "登录 notion")
	f.see(t, "已连接 · 1 个工具 · 用户级", "github")
}

// claude.ai 连接器：不用贴网址，只说登录完回来点刷新；刷新读一次状态、回到列表。不用登录时（网址为空）直接换上给的状态。
func TestMCPLoginWithoutCallback(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	m := f.fakeMCP()
	f.openMCPPanel(t)
	m.answers["conv.mcp_login"] = `{"auth_url":"https://claude.ai/connect","callback_expected":false}`
	f.click(t, "登录")
	f.see(t, "登录 notion", "在浏览器中完成登录后，返回此处点击「刷新」", "再次打开登录页")
	f.notSee(t, "粘贴浏览器地址栏里的网址", "复制登录网址")
	f.link().Took()
	f.click(t, "刷新")
	if got := f.sent("conv.mcp_status"); len(got) != 1 {
		t.Fatalf("conv.mcp_status：%v", got)
	}
	f.see(t, "github")

	m.answers["conv.mcp_login"] = `{"auth_url":"","callback_expected":false,"servers":[{"name":"notion","status":"connected","action":"toggle","summary":"已连接 · 0 个工具 · 用户级"}]}`
	f.click(t, "登录")
	f.notSee(t, "github", "登录 notion")
	f.see(t, "已连接 · 0 个工具 · 用户级")
	if got := f.tt.OpenedURLs(); len(got) != 1 {
		t.Errorf("不用登录也开了浏览器：%v", got)
	}
}

// MCP 服务器只在 Claude Code 对话的菜单里有。
func TestMCPOnlyInClaudeChats(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.click(t, "对话操作")
	if got := f.tt.AccessAll(); !hasMenuItem(got, "MCP 服务器") || !hasMenuItem(got, "在对话中查找") {
		t.Fatalf("Claude 对话的菜单：%q", f.tt.Texts())
	}
	f.tt.Key(0, ui.KeyEscape)
	f.push(`"harness":"agy"`)
	f.click(t, "对话操作")
	if hasMenuItem(f.tt.AccessAll(), "MCP 服务器") {
		t.Errorf("Antigravity 对话的菜单里有 MCP 服务器")
	}
}

func hasMenuItem(all []ui.AccessInfo, name string) bool {
	return slices.ContainsFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleMenuItem && a.Name == name })
}

func findMenuItem(all []ui.AccessInfo, name string) (ui.AccessInfo, bool) {
	for _, a := range all {
		if a.Role == ui.RoleMenuItem && a.Name == name {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

func (f *chatFixture) openLaunchDialog(t *testing.T) {
	t.Helper()
	f.click(t, "对话操作")
	f.clickMenuItem(t, "启动项")
}

// Claude 新对话也有启动项（位于右上角对话操作菜单）：标题是 Claude Code 的，没有终端沙箱，保存只发子代理和附加目录；Claude 不看沙箱。
func TestLaunchOptionsForClaude(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"sandbox":true`) // Claude 对话不看它
	// 输入栏不再放启动项胶囊
	f.notSee(t, "启动项")
	f.click(t, "对话操作")
	if it, ok := findMenuItem(f.tt.AccessAll(), "启动项"); !ok || it.Checked {
		t.Fatalf("Claude 仅设 sandbox 时启动项不应打勾：ok=%v item=%+v", ok, it)
	}
	f.clickMenuItem(t, "启动项")
	f.see(t, "Claude Code 启动选项", "--agent", "--add-dir")
	f.notSee(t, "终端沙箱", "Antigravity 启动选项")
	f.tt.Type("code-reviewer") // 打开即聚焦 --agent，直接输入并 Enter 保存
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if !f.tt.Focused("对话操作") {
		t.Fatal("关闭启动项弹窗后焦点未恢复到「对话操作」按钮")
	}
	if got := f.sent("conv.set_agent"); len(got) != 1 || !strings.Contains(got[0], `"value":"code-reviewer"`) {
		t.Fatalf("conv.set_agent：%v", got)
	}
	if got := f.sent("conv.set_sandbox"); got != nil {
		t.Fatalf("Claude 对话发了 conv.set_sandbox：%v", got)
	}
	f.push(`"agent":"code-reviewer"`)
	f.click(t, "对话操作")
	if it, ok := findMenuItem(f.tt.AccessAll(), "启动项"); !ok || !it.Checked {
		t.Fatalf("设了 agent 后菜单中启动项应打勾：ok=%v item=%+v", ok, it)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	// 对话开始后右上角菜单不再显示启动项
	f.push(`"session":"s9","process":true`)
	f.click(t, "对话操作")
	if hasMenuItem(f.tt.AccessAll(), "启动项") {
		t.Fatalf("对话开始后右上角菜单仍显示启动项：%q", f.tt.Texts())
	}
}

// Antigravity 新对话的启动项照旧（位于右上角对话操作菜单）：有终端沙箱，保存时也发 conv.set_sandbox；只开了沙箱也算已设置。
func TestLaunchOptionsForAntigravity(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"agy"`)
	f.notSee(t, "启动项")
	f.openLaunchDialog(t)
	f.see(t, "Antigravity 启动选项", "终端沙箱")
	f.clickRole(t, ui.RoleSwitch, "终端沙箱")
	f.click(t, "保存")
	if got := f.sent("conv.set_sandbox"); len(got) != 1 || !strings.Contains(got[0], `"sandbox":true`) {
		t.Fatalf("conv.set_sandbox：%v", got)
	}
	f.push(`"sandbox":true`)
	f.click(t, "对话操作")
	if it, ok := findMenuItem(f.tt.AccessAll(), "启动项"); !ok || !it.Checked {
		t.Fatalf("Antigravity 开了 sandbox 后菜单中启动项应打勾：ok=%v item=%+v", ok, it)
	}
}

// 预览（TestPreviews）：对话菜单、MCP 面板的列表（一行重连没成）、登录视图（交回的网址不对）、Claude 新对话的启动项弹框。
func init() {
	chatScenes["chat-menu"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		f.click(t, "对话操作")
	}
	chatScenes["mcp-panel"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		m := f.fakeMCP()
		f.openMCPPanel(t)
		m.fail["conv.mcp_reconnect"] = mcpRefusal("connect ECONNREFUSED 127.0.0.1:5432")
		f.click(t, "重连")
	}
	chatScenes["mcp-login"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		m := f.fakeMCP()
		f.openMCPPanel(t)
		m.answers["conv.mcp_login"] = `{"auth_url":"https://mcp.notion.com/authorize?client_id=zeta","callback_expected":true}`
		f.click(t, "登录")
		f.click(t, "粘贴浏览器地址栏里的网址")
		f.tt.Type("http://localhost:59741/callback?code=Rk2f8a0c3e1b4d7f9a2c6e8b0d3f5a7c9e1b&state=Jxw")
		m.fail["conv.mcp_login_callback"] = mcpRefusal("OAuth state mismatch")
		f.click(t, "提交")
	}
	chatScenes["launch-claude"] = func(t *testing.T, f *chatFixture) {
		f.newChat(t)
		f.push(`"agent":"code-reviewer","extra_dirs":["~/workspace/shared-lib","/srv/data"]`)
		f.openLaunchDialog(t)
	}
}

// mcpRefusal 是核心转述 Claude Code 出错的应答（errMcpFailed，detail 是 Claude Code 的原文），照 previewCoreLang 出字。
func mcpRefusal(detail string) error {
	return hubtest.Refuse(corelocales.M("errMcpFailed", "detail", detail).In(previewCoreLang), "errMcpFailed")
}
