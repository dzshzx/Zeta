package claudecfg

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// 参数一行按空白拆开，单双引号里的空白不拆、引号本身去掉；空的引号是一个空参数；没收尾的引号到行尾为止。
func TestSplitArgs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"  -y   @acme/mcp\t--verbose ", []string{"-y", "@acme/mcp", "--verbose"}},
		{`--root "/home/me/my docs" --name 'a b'`, []string{"--root", "/home/me/my docs", "--name", "a b"}},
		{`-v "" ''`, []string{"-v", "", ""}},
		{`a"b c"d`, []string{"ab cd"}},
		{`say "it's"`, []string{"say", "it's"}},
		{`"没收尾 的`, []string{"没收尾 的"}},
	} {
		if got := splitArgs(c.in); !slices.Equal(got, c.want) {
			t.Errorf("splitArgs(%q) = %q，要 %q", c.in, got, c.want)
		}
	}
}

// 按命令方式添加 MCP 服务器：没填命令、环境变量有一行不是 KEY=VALUE 时说明哪里不对、不发给核心；填好后命令去掉首尾空白，
// 参数按引号拆开，环境变量每行一项（值里可以有 =，空行和首尾空白不算），加好后出现在列表里。
func TestAddCommandServer(t *testing.T) {
	f := newFixture(t, Options{})
	var sent []map[string]any
	f.script(func(method string, params map[string]any) (any, bool, error) {
		if method == "config.mcp.addStdio" {
			sent = append(sent, params)
		}
		return nil, false, nil // 照常交给 serve
	})
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.click(locales.ClaudecfgMcpAdd())
	f.pick(locales.ClaudecfgMcpType(), locales.ClaudecfgMcpTypeCommand())
	f.typeInto(locales.ClaudecfgName(), "files")
	f.click(locales.CommonAdd())
	f.see(locales.ClaudecfgMcpCommandMissing())

	f.typeInto(locales.ClaudecfgMcpTypeCommand(), "  /opt/mcp/files  ")
	f.typeInto(locales.ClaudecfgMcpArgs(), `--root "/home/me/my docs" -v ''`)
	f.typeInto(locales.ClaudecfgMcpEnv(), "TOKEN=abc=def\nnot valid")
	f.click(locales.CommonAdd())
	f.see(locales.ClaudecfgMcpEnvInvalid())
	if len(sent) != 0 {
		t.Fatalf("表单不对时发给了核心：%v", sent)
	}

	f.press(locales.ClaudecfgMcpEnv())
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("TOKEN=abc=def\n\n  DEBUG=1  ")
	f.click(locales.CommonAdd())
	if len(sent) != 1 {
		t.Fatalf("发给核心的：%v", sent)
	}
	got := sent[0]
	if got["name"] != "files" || got["command"] != "/opt/mcp/files" {
		t.Errorf("名字、命令：%v", got)
	}
	if args, _ := got["args"].([]string); !slices.Equal(args, []string{"--root", "/home/me/my docs", "-v", ""}) {
		t.Errorf("参数：%q", got["args"])
	}
	if env, _ := got["env"].(map[string]string); len(env) != 2 || env["TOKEN"] != "abc=def" || env["DEBUG"] != "1" {
		t.Errorf("环境变量：%v", got["env"])
	}
	f.see("files", "/opt/mcp/files --root /home/me/my docs -v")
}

// 核心读不到时说出来：新对话默认一组的说明里写读取失败和原因，MCP 服务器页初次失败原地显示错误与重试，重试成功后恢复。
func TestLoadFailuresAreShown(t *testing.T) {
	f := newFixture(t, Options{})
	failMcp := true
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		switch method {
		case "config.defaults.read":
			return nil, true, errors.New("设备上的 settings.json 读不出来")
		case "config.mcp.list":
			if failMcp {
				return nil, true, errors.New("claude mcp list 退出码 1")
			}
		}
		return nil, false, nil
	})
	f.page.RefreshDefaults()
	f.tt.Frame()
	if !uiShowsPart(f, locales.ClaudecfgLoadFailed("设备上的 settings.json 读不出来")) {
		t.Errorf("没写读取失败：%q", f.tt.Texts())
	}
	f.press(locales.ClaudecfgOpenEntry(locales.ClaudecfgMcpServers()))
	f.see(locales.ClaudecfgMcpLoadFailed(), "claude mcp list 退出码 1", locales.CommonRetry())
	failMcp = false
	f.click(locales.CommonRetry())
	f.tt.Frame()
	if f.tt.HasText("claude mcp list 退出码 1") {
		t.Errorf("重试成功后还显示错误：%q", f.tt.Texts())
	}
}

// 核心改不成时弹出修改失败和原因，下拉留在原来那一项。
func TestChangeFailureIsShown(t *testing.T) {
	f := newFixture(t, Options{})
	f.script(func(method string, _ map[string]any) (any, bool, error) {
		if method == "config.permissions.setTool" {
			return nil, true, errors.New("settings.json 不是合法的 JSON")
		}
		return nil, false, nil
	})
	f.press("打开工具权限")
	before := f.dropdownValue("Bash")
	f.pick("Bash", "拒绝")
	f.see(locales.ClaudecfgChangeFailed(), "settings.json 不是合法的 JSON")
	f.click(locales.ClaudecfgOK())
	if got := f.dropdownValue("Bash"); got != before {
		t.Errorf("改不成以后 Bash 是 %q，原来是 %q", got, before)
	}
}

// uiShowsPart：界面上有一段字含着 part（说明这类把几句拼在一起的字）。
func uiShowsPart(f *fixture, part string) bool {
	f.tt.Frame()
	return slices.ContainsFunc(f.tt.Texts(), func(s string) bool { return strings.Contains(s, part) })
}
