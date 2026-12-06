package ui

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// 聊天里的 /config、/permissions（chatpage 的 TestSlashSettingsOpenForCurrentChat）打开对话所在那台的设置，不用侧栏所选的设备：
// /permissions 直达权限页、按对话的工作目录读，返回时设备首页只读一次；回到应用时那个对话还开着。
func TestChatOpensDeviceSettings(t *testing.T) {
	for _, tc := range []struct {
		name        string
		permissions bool
	}{
		{name: "config"},
		{name: "permissions", permissions: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t)
			f.app.device = f.withHosts(t, "other")[0].ID
			f.answers["config.permissions.read"] = `{"servers":[{"name":"test-mcp","scope":"local"}]}`
			f.answers["config.mcp.tools"] = `[]`
			f.click(t, "修登录页")
			f.link().Took()
			if !f.app.openChatDeviceSettings(f.id, sessionproto.HarnessClaude, tc.permissions, "/home/box/this-chat") {
				t.Fatal("没打开设置")
			}
			f.tt.Frame()
			if f.app.page != pageDevice || f.app.device != f.id || f.app.cfg == nil || f.app.cfg.Open() != tc.permissions {
				t.Fatalf("应打开当前对话设备的设置，实际为 %q %q", f.app.page, f.app.device)
			}
			var requests []string
			if tc.permissions {
				f.see(t, locales.ClaudecfgPermReload())
				f.click(t, "test-mcp")
				requests = []string{"config.permissions.read", "config.mcp.tools", "config.permissions.read"}
			}
			f.checkSlashSettingsCalls(t, requests)
			if tc.permissions {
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
	f.click(t, locales.WidgetBack()) // 工具清单返回权限页
	f.click(t, locales.WidgetBack()) // 权限页返回设备首页
	f.tt.Frame()
	count := 0
	for _, c := range f.link().Took() {
		if c.Method == "config.defaults.read" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("设备首页应只加载一次，读取默认值 %d 次", count)
	}
}

func (f *chatFixture) checkSlashSettingsCalls(t *testing.T, want []string) {
	t.Helper()
	var got []string
	for _, c := range f.link().Took() {
		switch c.Method {
		case "config.defaults.read", "system.idle", "system.claude":
			if len(want) != 0 {
				t.Fatalf("直达权限页不应读取设备首页：%s", c.Method)
			}
		case "conv.send":
			t.Fatal("裸命令不应发给 Claude Code")
		case "config.permissions.read", "config.mcp.tools":
			got = append(got, c.Method)
			if cwd := c.Str("cwd"); cwd != "/home/box/this-chat" {
				t.Errorf("%s 用了工作目录 %q", c.Method, cwd)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("权限页请求 %v，预期 %v", got, want)
	}
}
