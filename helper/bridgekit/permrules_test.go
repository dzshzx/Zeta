package bridgekit

import (
	"slices"
	"testing"
)

func TestParseAndMatchToolRules(t *testing.T) {
	cases := []struct {
		name  string
		rules []string
		tool  string
		input map[string]any
		want  bool
	}{
		{
			name:  "精确工具名匹配",
			rules: []string{"file_change"},
			tool:  "file_change",
			want:  true,
		},
		{
			name:  "精确工具名不误伤前缀相似工具",
			rules: []string{"exec_command"},
			tool:  "exec_command_extra",
			want:  false,
		},
		{
			name:  "带参数模式不再误匹配整类工具（无参数）",
			rules: []string{"exec_command(rm *)"},
			tool:  "exec_command",
			want:  false,
		},
		{
			name:  "带参数模式匹配命令",
			rules: []string{"exec_command(rm *)"},
			tool:  "exec_command",
			input: map[string]any{"command": "rm -rf /tmp/x"},
			want:  true,
		},
		{
			name:  "带参数模式不误伤其他命令",
			rules: []string{"exec_command(rm *)"},
			tool:  "exec_command",
			input: map[string]any{"command": "ls -la"},
			want:  false,
		},
		{
			name:  "未知工具带参数模式不误匹配为整类工具",
			rules: []string{"custom_tool(foo)"},
			tool:  "custom_tool",
			input: map[string]any{"arg": "foo"},
			want:  false,
		},
		{
			name:  "未知工具空括号不匹配",
			rules: []string{"custom_tool()"},
			tool:  "custom_tool",
			want:  false,
		},
		{
			name:  "通配参数星号匹配整类工具",
			rules: []string{"custom_tool(*)"},
			tool:  "custom_tool",
			want:  true,
		},
		{
			name:  "file_change 路径模式匹配",
			rules: []string{"file_change(/foo/*)"},
			tool:  "file_change",
			input: map[string]any{"path": "/foo/bar.go"},
			want:  true,
		},
		{
			name:  "file_change 路径模式不误伤其他路径",
			rules: []string{"file_change(/foo/*)"},
			tool:  "file_change",
			input: map[string]any{"path": "/bar/baz.go"},
			want:  false,
		},
		{
			name:  "file_change 支持 grantRoot 字段匹配",
			rules: []string{"file_change(/repo/secret/*)"},
			tool:  "file_change",
			input: map[string]any{"grantRoot": "/repo/secret/key.txt"},
			want:  true,
		},
		{
			name:  "write_file 动作规则覆盖 edit_file 与 file_change",
			rules: []string{"write_file(/etc/*)"},
			tool:  "file_change",
			input: map[string]any{"path": "/etc/hosts"},
			want:  true,
		},
		{
			name:  "command 动作规则覆盖 exec_command",
			rules: []string{"command(rm *)"},
			tool:  "exec_command",
			input: map[string]any{"command": "rm -rf build"},
			want:  true,
		},
		{
			name:  "command 冒号通配前缀不误伤相邻命令",
			rules: []string{"command(git:*)"},
			tool:  "run_command",
			input: map[string]any{"CommandLine": "gitk"},
			want:  false,
		},
		{
			name:  "通配前缀规则匹配",
			rules: []string{"mcp__zeta-peers__*"},
			tool:  "mcp__zeta-peers__delegate_task",
			want:  true,
		},
		{
			name:  "mcp__server 匹配该 server 下全部工具",
			rules: []string{"mcp__zeta-peers"},
			tool:  "mcp__zeta-peers__delegate_task",
			want:  true,
		},
		{
			name:  "mcp__server__tool 精确匹配",
			rules: []string{"mcp__github__delete_repo"},
			tool:  "mcp__github__delete_repo",
			want:  true,
		},
		{
			name:  "mcp(server) 匹配该 server 下工具",
			rules: []string{"mcp(zeta-peers)"},
			tool:  "mcp__zeta-peers__delegate_task",
			want:  true,
		},
		{
			name:  "mcp(server/*) 匹配该 server 下工具",
			rules: []string{"mcp(zeta-peers/*)"},
			tool:  "mcp__zeta-peers__delegate_task",
			want:  true,
		},
		{
			name:  "mcp(server:tool) 精确匹配",
			rules: []string{"mcp(zeta-peers:delegate_task)"},
			tool:  "mcp__zeta-peers__delegate_task",
			want:  true,
		},
		{
			name:  "mcp(server:tool) 不误伤同 server 其他工具",
			rules: []string{"mcp(zeta-peers:delegate_task)"},
			tool:  "mcp__zeta-peers__list_tasks",
			want:  false,
		},
		{
			name:  "mcp(server__tool) 精确匹配",
			rules: []string{"mcp(zeta-peers__delegate_task)"},
			tool:  "mcp__zeta-peers__delegate_task",
			want:  true,
		},
		{
			name:  "mcp(server/tool) 精确匹配",
			rules: []string{"mcp(github/create_issue)"},
			tool:  "mcp__github__create_issue",
			want:  true,
		},
		{
			name:  "mcp(*) 匹配全部 MCP 工具但不匹配普通工具",
			rules: []string{"mcp(*)"},
			tool:  "exec_command",
			input: map[string]any{"command": "ls"},
			want:  false,
		},
		{
			name:  "mcp(*) 匹配 MCP 工具",
			rules: []string{"mcp(*)"},
			tool:  "mcp__linear__get_issue",
			want:  true,
		},
		{
			name:  "畸形规则被忽略",
			rules: []string{"exec_command(rm", "   ", ""},
			tool:  "exec_command",
			input: map[string]any{"command": "rm"},
			want:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed := ParsePermRules(tc.rules)
			if got := MatchToolRule(tc.tool, tc.input, parsed); got != tc.want {
				t.Fatalf("MatchToolRule(%q, %v, %v) = %v, want %v", tc.tool, tc.input, tc.rules, got, tc.want)
			}
		})
	}
}

func TestMatchElicitationRule(t *testing.T) {
	cases := []struct {
		name   string
		rules  []string
		server string
		tool   string
		mode   string
		url    string
		want   bool
	}{
		{
			name:   "裸 elicitation 命中全部表单",
			rules:  []string{"elicitation"},
			server: "github",
			tool:   "login",
			want:   true,
		},
		{
			name:   "elicitation url 模式命中",
			rules:  []string{"elicitation(https://evil.example/*)"},
			server: "srv",
			mode:   "url",
			url:    "https://evil.example/auth",
			want:   true,
		},
		{
			name:   "elicitation url 模式不误伤其他 URL",
			rules:  []string{"elicitation(https://evil.example/*)"},
			server: "srv",
			mode:   "url",
			url:    "https://good.example/auth",
			want:   false,
		},
		{
			name:   "mcp(server) 命中服务级与工具级 elicitation",
			rules:  []string{"mcp(zeta-peers)"},
			server: "zeta-peers",
			tool:   "delegate_task",
			want:   true,
		},
		{
			name:   "mcp(server/*) 命中",
			rules:  []string{"mcp(zeta-peers/*)"},
			server: "zeta-peers",
			want:   true,
		},
		{
			name:   "mcp(server:tool) 命中指定工具",
			rules:  []string{"mcp(zeta-peers:delegate_task)"},
			server: "zeta-peers",
			tool:   "delegate_task",
			want:   true,
		},
		{
			name:   "mcp(server:tool) 不拦截服务级无工具名 elicitation",
			rules:  []string{"mcp(zeta-peers:delegate_task)"},
			server: "zeta-peers",
			want:   false,
		},
		{
			name:   "mcp(server__tool) 命中指定工具",
			rules:  []string{"mcp(zeta-peers__delegate_task)"},
			server: "zeta-peers",
			tool:   "delegate_task",
			want:   true,
		},
		{
			name:   "mcp__server 前缀匹配",
			rules:  []string{"mcp__zeta-peers"},
			server: "zeta-peers",
			tool:   "delegate_task",
			want:   true,
		},
		{
			name:   "mcp__server__* 通配匹配",
			rules:  []string{"mcp__zeta-peers__*"},
			server: "zeta-peers",
			tool:   "delegate_task",
			want:   true,
		},
		{
			name:   "mcp(*) 命中所有 MCP elicitation",
			rules:  []string{"mcp(*)"},
			server: "linear",
			want:   true,
		},
		{
			name:   "其他 server 不误伤",
			rules:  []string{"mcp(linear)"},
			server: "github",
			tool:   "create_issue",
			want:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed := ParsePermRules(tc.rules)
			if got := MatchElicitationRule(tc.server, tc.tool, tc.mode, tc.url, parsed); got != tc.want {
				t.Fatalf("MatchElicitationRule(%q, %q, %q, %q, %v) = %v, want %v",
					tc.server, tc.tool, tc.mode, tc.url, tc.rules, got, tc.want)
			}
		})
	}
}

func TestMergePermRulesDedupsInOrder(t *testing.T) {
	a := ParsePermRules([]string{"command(rm -rf *)", "mcp(linear)"})
	b := ParsePermRules([]string{"mcp(linear)", "mcp__zeta-peers__*"})
	merged := MergePermRules(a, b)
	got := make([]string, len(merged))
	for i, r := range merged {
		got[i] = r.Raw
	}
	want := []string{"command(rm -rf *)", "mcp(linear)", "mcp__zeta-peers__*"}
	if !slices.Equal(got, want) {
		t.Fatalf("MergePermRules = %v, want %v", got, want)
	}
}
