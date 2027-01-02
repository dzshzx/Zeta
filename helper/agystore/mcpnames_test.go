package agystore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func normalizeMCPToolNameForTest(name, home, cwd string) string {
	return (&mcpNameResolver{home: home, cwd: cwd}).normalizeMCP(name)
}

// writeAgyMCPConfig 在临时家目录里写 Antigravity 的用户级 MCP 配置，只带服务器名。
func writeAgyMCPConfig(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if body == "" {
		return
	}
	path := agyparse.MCPConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeMCPToolNamePhonePrefixedServer(t *testing.T) {
	writeAgyMCPConfig(t, `{"mcpServers":{"phone_notes":{"command":"x"}}}`)
	if got := normalizeMCPToolNameForTest("mcp_phone_notes_search", "", ""); got != "mcp__phone_notes__search" {
		t.Errorf("服务器 phone_notes 的工具 search 规范成 %q", got)
	}
	if got := normalizeMCPToolNameForTest("mcp_phone_long_press", "", ""); got != "mcp__phone__long_press" {
		t.Errorf("手机工具 long_press 规范成 %q", got)
	}
}

// 配了的服务器名带下划线时按它切：Antigravity 从 Claude Code 迁来的服务器叫 migrated-claude_<名字>。
func TestNormalizeMCPToolNameByConfiguredServers(t *testing.T) {
	writeAgyMCPConfig(t, `{"mcpServers":{"migrated-claude_codebase-memory-mcp":{},"github":{},"windows-mcp":{}}}`)
	cases := map[string]string{
		"mcp_migrated-claude_codebase-memory-mcp_search_graph": "mcp__migrated-claude_codebase-memory-mcp__search_graph",
		"mcp_github_create_issue":                              "mcp__github__create_issue",
		"mcp_windows-mcp_Click":                                "mcp__windows-mcp__Click",
		"mcp_zeta-phone-use_tap":                               "mcp__zeta-phone-use__tap",
		"mcp_zeta-phone-use_long_press":                        "mcp__zeta-phone-use__long_press",
		"mcp__zeta-phone-use__tap":                             "mcp__zeta-phone-use__tap",
		"zeta-phone-use:tap":                                   "mcp__zeta-phone-use__tap",
		"mcp_phone_tap":                                        "mcp__phone__tap",
		"mcp_linear_search":                                    "mcp__linear__search",
		"mcp_linear_list_issues":                               "mcp_linear_list_issues",
		"mcp_linear_":                                          "mcp_linear_",
		"mcp__phone__tap":                                      "mcp__phone__tap",
		"phone:tap":                                            "mcp__phone__tap",
		"run_command":                                          "run_command",
	}
	for in, want := range cases {
		if got := normalizeMCPToolNameForTest(in, "", ""); got != want {
			t.Errorf("normalizeMCPToolNameForTest(%q) = %q，want %q", in, got, want)
		}
	}
}

func TestNormalizeMCPToolNameRereadsConfig(t *testing.T) {
	writeAgyMCPConfig(t, "")
	if got := normalizeMCPToolNameForTest("mcp_github_create_issue", "", ""); got != "mcp_github_create_issue" {
		t.Errorf("没有配置时 = %q", got)
	}
	if got := normalizeMCPToolNameForTest("mcp_zeta-phone-use_long_press", "", ""); got != "mcp__zeta-phone-use__long_press" {
		t.Errorf("没有配置时新手机工具 = %q", got)
	}
	if got := normalizeMCPToolNameForTest("mcp_zeta-peers_send_to_conversation", "", ""); got != "mcp__zeta-peers__send_to_conversation" {
		t.Errorf("没有配置时跨对话工具 = %q", got)
	}
	if got := normalizeMCPToolNameForTest("mcp_phone_tap", "", ""); got != "mcp__phone__tap" {
		t.Errorf("没有配置时手机工具 = %q", got)
	}
	path := agyparse.MCPConfigPath(os.Getenv("HOME"))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"github":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := normalizeMCPToolNameForTest("mcp_github_create_issue", "", ""); got != "mcp__github__create_issue" {
		t.Errorf("加了配置以后 = %q", got)
	}
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"gitlab-ee":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := normalizeMCPToolNameForTest("mcp_gitlab-ee_create_issue", "", ""); got != "mcp__gitlab-ee__create_issue" {
		t.Errorf("改了配置以后 = %q", got)
	}
	if got := normalizeMCPToolNameForTest("mcp_github_create_issue", "", ""); got != "mcp_github_create_issue" {
		t.Errorf("改了配置以后原来的服务器 = %q", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := normalizeMCPToolNameForTest("mcp_gitlab-ee_create_issue", "", ""); got != "mcp_gitlab-ee_create_issue" {
		t.Errorf("删了配置以后 = %q", got)
	}
}

func TestNormalizeMCPToolNamePluginsAndWorkspace(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "ws")
	sub := filepath.Join(ws, "a", "b")
	testfs.PinProjectRoot(t, ws)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(agyparse.MCPConfigPath(home), `{"mcpServers":{"user_one":{}}}`)
	write(filepath.Join(agyparse.ConfigDir(home), "config.json"), `{"plugins":{"off_plug":{"enabled":false},"on_plug":{"enabled":true}}}`)
	write(filepath.Join(agyparse.ConfigDir(home), "plugins", "on_plug", "mcp_config.json"),
		`{"mcpServers":{"plug_srv":{},"phone_plug":{}}}`)
	write(filepath.Join(agyparse.ConfigDir(home), "plugins", "off_plug", "mcp_config.json"),
		`{"mcpServers":{"off_srv":{}}}`)
	// 工作区插件不受用户级 disabled list 屏蔽，并从子目录向上找 git 根。
	write(filepath.Join(ws, ".agents", "plugins", "off_plug", "mcp_config.json"),
		`{"mcpServers":{"ws_srv":{},"phone_work":{}}}`)

	cases := []struct {
		in   string
		want string
	}{
		{"mcp_user_one_ping", "mcp__user_one__ping"},
		{"mcp_plug_srv_run_job", "mcp__plug_srv__run_job"},
		{"mcp_phone_plug_tap_item", "mcp__phone_plug__tap_item"},
		{"mcp_ws_srv_build_all", "mcp__ws_srv__build_all"},
		{"mcp_phone_work_list_notes", "mcp__phone_work__list_notes"},
		{"mcp_off_srv_do_thing", "mcp_off_srv_do_thing"},
		{"mcp_phone_long_press", "mcp__phone__long_press"},
	}
	for _, tc := range cases {
		if got := normalizeMCPToolNameForTest(tc.in, home, sub); got != tc.want {
			t.Errorf("normalizeMCPToolNameForTest(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := normalizeMCPToolNameForTest("mcp_phone_plug_tap", home, sub); got != "mcp__phone_plug__tap" {
		t.Fatalf("expected plugin phone_plug server not treated as phone tool, got %q", got)
	}
	if _, ok := transcript.PhoneToolSuffix(normalizeMCPToolNameForTest("mcp_phone_plug_tap", home, sub)); ok {
		t.Fatal("phone_plug tool must not satisfy PhoneToolSuffix")
	}
}

func TestReadTimelineUnpacksCallMCPPhoneArguments(t *testing.T) {
	agyDir := t.TempDir()
	sid := "11111111-2222-3333-4444-555555555555"
	line := `{"type":"PLANNER_RESPONSE","step_index":0,"content":"","tool_calls":[` +
		`{"id":"c1","name":"call_mcp_tool","args":{"ServerName":"\"phone\"","ToolName":"\"open_app\"","Arguments":"\"{\\\"uri\\\":\\\"tel:10086\\\"}\""}},` +
		`{"id":"c2","name":"call_mcp_tool","args":{"ServerName":"\"phone\"","ToolName":"\"shell\"","Arguments":"\"{\\\"command\\\":\\\"id\\\"}\""}}` +
		`]}`
	path := writeTestTranscript(t, agyDir, sid, line)

	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatalf("ReadTimeline failed: %v", err)
	}
	if len(tl.Events) != 1 || tl.Events[0].Message == nil || len(tl.Events[0].Message.Content.Blocks) != 2 {
		t.Fatalf("unexpected events: %+v", tl.Events)
	}
	blocks := tl.Events[0].Message.Content.Blocks
	if blocks[0].Name != "mcp__phone__open_app" || blocks[1].Name != "mcp__phone__shell" {
		t.Fatalf("normalized names = [%q %q]", blocks[0].Name, blocks[1].Name)
	}

	var rawOpen map[string]any
	if err := json.Unmarshal(blocks[0].Input, &rawOpen); err != nil {
		t.Fatalf("unmarshal open_app input: %v", err)
	}
	argsMap, ok := rawOpen["Arguments"].(map[string]any)
	if !ok || argsMap["uri"] != "tel:10086" {
		t.Fatalf("open_app Arguments not unpacked: %#v", rawOpen["Arguments"])
	}

	openLook := transcript.PresentLook(blocks[0].Name, blocks[0].Input, "")
	if openLook.PhoneTool != "open_app" || openLook.Icon != transcript.IconLink || openLook.PhoneArgs["uri"] != "tel:10086" || !openLook.HasDetail {
		t.Fatalf("open_app look = %+v", openLook)
	}
	leanOpen := transcript.LeanStepWith(&transcript.Step{Kind: transcript.StepTool, Name: blocks[0].Name, Input: blocks[0].Input, Look: openLook}, false, true)
	if leanOpen.Input != nil || leanOpen.Look.PhoneArgs["uri"] != "tel:10086" {
		t.Fatalf("lean open_app = %+v", leanOpen)
	}

	shellLook := transcript.PresentLook(blocks[1].Name, blocks[1].Input, "")
	shellFull := transcript.PresentTool(blocks[1].Name, blocks[1].Input, "")
	if shellLook.PhoneTool != "shell" || shellLook.PhoneArgs["command"] != "id" || !shellLook.HasDetail || shellFull.Detail != "id" {
		t.Fatalf("shell look=%+v full=%+v", shellLook, shellFull)
	}
}
