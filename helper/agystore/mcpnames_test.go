package agystore

import (
	"os"
	"path/filepath"
	"testing"
)

// writeAgyMCPConfig 在临时家目录里写 Antigravity 的用户级 MCP 配置，只带服务器名。
func writeAgyMCPConfig(t *testing.T, body string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if body == "" {
		return
	}
	path := MCPConfigPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 服务器名以 phone_ 开头的 MCP 服务器不是 Zeta 的手机工具：按配的服务器名取最长的对上，不按 mcp_phone_ 前缀认。
func TestNormalizeMCPToolNamePhonePrefixedServer(t *testing.T) {
	writeAgyMCPConfig(t, `{"mcpServers":{"phone_notes":{"command":"x"}}}`)
	if got := NormalizeMCPToolName("mcp_phone_notes_search"); got != "mcp__phone_notes__search" {
		t.Errorf("服务器 phone_notes 的工具 search 规范成 %q", got)
	}
	// Zeta 的手机工具照旧，工具名里的下划线留在工具名里
	if got := NormalizeMCPToolName("mcp_phone_long_press"); got != "mcp__phone__long_press" {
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
		"mcp_phone_tap":                                        "mcp__phone__tap",
		// 没配的服务器：恰好一个下划线时只有一种分法，多了分不出，原样留着
		"mcp_linear_search":      "mcp__linear__search",
		"mcp_linear_list_issues": "mcp_linear_list_issues",
		"mcp_linear_":            "mcp_linear_",
		"mcp__phone__tap":        "mcp__phone__tap",
		"phone:tap":              "mcp__phone__tap",
		"run_command":            "run_command",
	}
	for in, want := range cases {
		if got := NormalizeMCPToolName(in); got != want {
			t.Errorf("NormalizeMCPToolName(%q) = %q，want %q", in, got, want)
		}
	}
}

// 没有配置文件时只认 Zeta 的 phone；配置改了（修改时间或大小变了）重新读。
func TestNormalizeMCPToolNameRereadsConfig(t *testing.T) {
	writeAgyMCPConfig(t, "")
	if got := NormalizeMCPToolName("mcp_github_create_issue"); got != "mcp_github_create_issue" {
		t.Errorf("没有配置时 = %q", got)
	}
	if got := NormalizeMCPToolName("mcp_phone_tap"); got != "mcp__phone__tap" {
		t.Errorf("没有配置时手机工具 = %q", got)
	}
	path := MCPConfigPath(os.Getenv("HOME"))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"github":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := NormalizeMCPToolName("mcp_github_create_issue"); got != "mcp__github__create_issue" {
		t.Errorf("加了配置以后 = %q", got)
	}
	// 已经读过的文件改了内容（大小变了）：换成新的服务器名，原来那个不再认
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"gitlab-ee":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := NormalizeMCPToolName("mcp_gitlab-ee_create_issue"); got != "mcp__gitlab-ee__create_issue" {
		t.Errorf("改了配置以后 = %q", got)
	}
	if got := NormalizeMCPToolName("mcp_github_create_issue"); got != "mcp_github_create_issue" {
		t.Errorf("改了配置以后原来的服务器 = %q", got)
	}
	// 文件删了：读过的那份不再用
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := NormalizeMCPToolName("mcp_gitlab-ee_create_issue"); got != "mcp_gitlab-ee_create_issue" {
		t.Errorf("删了配置以后 = %q", got)
	}
}
