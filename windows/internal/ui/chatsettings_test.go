package ui

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
)

func TestChatOpensDeviceSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command string
	}{
		{name: "config", command: chat.ConfigCommand},
		{name: "mcp", command: chat.McpCommand},
		{name: "permissions", command: chat.PermissionsCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.app.device = f.withHosts(t, "other")[0].ID
			f.answers["config.permissions.read"] = `{"servers":[{"name":"test-mcp","scope":"local"}]}`
			f.answers["config.mcp.list"] = `[{"name":"test-mcp","scope":"local","type":"http","url":"https://mcp.invalid"}]`
			f.answers["config.mcp.status"] = `{"servers":{"local/test-mcp":{"state":"connected"}}}`
			f.answers["config.mcp.tool_budget"] = `{"harness":"agy","limit":0,"level":"ok"}`
			f.answers["config.mcp.tools"] = `[]`
			f.click(t, "修登录页")
			f.link().Took()
			if !f.app.openChatDeviceSettings(f.id, sessionproto.HarnessAgy, tc.command, "/home/box/this-chat") {
				t.Fatal("没打开设置")
			}
			tester.Refresh(f.tt)
			subpage := tc.command != chat.ConfigCommand
			if f.app.page != pageDevice || f.app.device != f.id || f.app.cfg == nil || f.app.cfg.Open() != subpage {
				t.Fatalf("应打开当前对话设备的设置，实际为 %q %q open=%v", f.app.page, f.app.device, f.app.cfg != nil && f.app.cfg.Open())
			}
			var requests []string
			switch tc.command {
			case chat.McpCommand:
				f.see(t, locales.HarnesscfgMcpAdd(), "test-mcp")
				f.click(t, "test-mcp")
				requests = []string{"config.mcp.tool_budget", "config.mcp.list", "config.mcp.status", "config.mcp.tools", "config.mcp.tool_budget"}
			case chat.PermissionsCommand:
				f.see(t, locales.HarnesscfgPermReload())
				f.click(t, "test-mcp")
				requests = []string{"config.permissions.read", "config.mcp.tools", "config.permissions.read"}
			}
			f.checkSlashSettingsCalls(t, requests)
			if subpage {
				f.checkDeviceHomeOnBack(t)
			}
			f.click(t, locales.SettingsBackToApp())
			if _, src := f.app.chat.State(); src == nil || src.ConvID != f.hub.ForegroundID() || src.Session.ID != "s1" {
				t.Fatal("回到应用时应还开着原来的对话")
			}
		})
	}
}

func (f *chatFixture) checkDeviceHomeOnBack(t *testing.T) {
	t.Helper()
	f.click(t, locales.WidgetBack())
	f.click(t, locales.WidgetBack()) // 详情页返回子页，再返回工具页
	f.tt.Frame()
	count := 0
	for _, c := range f.link().Took() {
		if c.Method == "config.defaults.read" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("工具页应只加载一次，读取默认值 %d 次", count)
	}
}

func (f *chatFixture) checkSlashSettingsCalls(t *testing.T, want []string) {
	t.Helper()
	var got []string
	for _, c := range f.link().Took() {
		switch c.Method {
		case "config.defaults.read", "system.settings", "system.cli":
			if len(want) != 0 {
				t.Fatalf("直达子页不应读取设备首页：%s", c.Method)
			}
		case "conv.send":
			t.Fatal("裸命令不应发给对话进程")
		case "config.permissions.read", "config.mcp.list", "config.mcp.status", "config.mcp.tool_budget", "config.mcp.tools":
			got = append(got, c.Method)
			if cwd := c.Str("cwd"); cwd != "/home/box/this-chat" {
				t.Errorf("%s 用了工作目录 %q", c.Method, cwd)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("子页请求 %v，预期 %v", got, want)
	}
}
