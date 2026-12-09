package claudecfg

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
)

func TestParseRule(t *testing.T) {
	cases := map[string]parsedRule{
		"Bash":                 {tool: "Bash"},
		"Task":                 {tool: "Agent"},
		"Bash(git push:*)":     {tool: "Bash", content: "git push:*", hasContent: true},
		`Bash(echo \(x\))`:     {tool: "Bash", content: "echo (x)", hasContent: true},
		"Bash(x":               {tool: "Bash(x", malformed: true},
		"(x)":                  {tool: "(x)", malformed: true},
		"Bash(x) y":            {tool: "Bash(x) y", malformed: true},
		"mcp__github__get(x)":  {tool: "mcp__github__get", content: "x", hasContent: true},
		"WebFetch(domain:a.b)": {tool: "WebFetch", content: "domain:a.b", hasContent: true},
	}
	for rule, want := range cases {
		if got := parseRule(rule); got != want {
			t.Errorf("%s: %+v, want %+v", rule, got, want)
		}
	}
	if RuleProblem(" Bash") == nil || RuleProblem("Bash(") == nil || RuleProblem("") == nil || RuleProblem("Read(./.env)") != nil {
		t.Error("rule problems")
	}
}

func TestToolStates(t *testing.T) {
	rs := Rules{{Deny, "WebFetch"}, {Ask, "Bash"}, {Allow, "Bash(git push:*)"}, {Allow, "Read(*)"}, {Allow, "mcp__gh"}, {Deny, "mcp__gh__delete"}}
	if st := rs.Tool("Bash"); st.Behavior != Ask || len(st.Specific) != 1 {
		t.Errorf("Bash %+v", st)
	}
	// 允许表里的 Read(*) 只放行工作目录，不算整个工具
	if st := rs.Tool("Read"); st.Behavior != "" || len(st.Specific) != 1 {
		t.Errorf("Read %+v", st)
	}
	if st := rs.McpTool("gh", "list"); st.Behavior != Allow || !st.Inherited {
		t.Errorf("inherited %+v", st)
	}
	if st := rs.McpTool("gh", "delete"); st.Behavior != Deny || st.Inherited {
		t.Errorf("own deny %+v", st)
	}
	if McpServerName("claude.ai Google Drive") != "mcp__claude_ai_Google_Drive" {
		t.Error(McpServerName("claude.ai Google Drive"))
	}
	ch := claudePermissions.bulk(rs, PermissionGroup{Tools: []string{"Bash", "WebFetch", "Read"}}, true)
	if !slices.Equal(ch.Remove, []Rule{{Deny, "WebFetch"}, {Ask, "Bash"}}) ||
		!slices.Equal(ch.Add, []Rule{{Allow, "Bash"}, {Allow, "WebFetch"}, {Allow, "Read"}}) {
		t.Errorf("bulk %+v", ch)
	}
	if ch := claudePermissions.bulk(rs, PermissionGroup{Server: "gh"}, false); !slices.Equal(ch.Remove, []Rule{{Allow, "mcp__gh"}}) || len(ch.Add) != 1 {
		t.Errorf("server bulk %+v", ch)
	}
}

func rulesOfView(v PermissionsView) Rules {
	out := make(Rules, len(v.Rules))
	for i, r := range v.Rules {
		out[i] = r.Rule
	}
	return out
}

func TestPermissionEditsKeepOtherSettings(t *testing.T) {
	home, c := newHost(t)
	path := filepath.Join(home, ".claude", "settings.json")
	write(t, path, "{\n  \"permissions\": {\n    \"defaultMode\": \"plan\",\n    \"allow\": [\"Bash(ls:*)\", 7]\n  },\n  \"model\": \"opus\"\n}\n")
	v, err := c.SetToolPermissionView(PermissionsQuery{}, "Task", Deny)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rulesOfView(v).Of(Deny), []string{"Agent"}) {
		t.Errorf("deny %v", v.Rules)
	}
	if v, err = c.AddPermissionRuleView(PermissionsQuery{ExpectedVersion: v.Version}, Rule{Ask, "Bash(ls:*)"}); err != nil || len(rulesOfView(v).Of(Allow)) != 0 || len(rulesOfView(v).Of(Ask)) != 1 {
		t.Errorf("move rule %v %v", v.Rules, err)
	}
	staleVer := v.Version
	if v, err = c.ReplacePermissionRuleView(PermissionsQuery{ExpectedVersion: v.Version}, Rule{Ask, "Bash(ls:*)"}, Rule{Ask, "Bash(ls -la:*)"}); err != nil || rulesOfView(v).Of(Ask)[0] != "Bash(ls -la:*)" {
		t.Errorf("replace %v %v", v.Rules, err)
	}
	if _, err = c.ReplacePermissionRuleView(PermissionsQuery{ExpectedVersion: staleVer}, Rule{Ask, "Bash(ls -la:*)"}, Rule{Ask, "Bash(ls:*)"}); err == nil {
		t.Error("stale ExpectedVersion should fail")
	}
	if _, err = c.ReplacePermissionRuleView(PermissionsQuery{}, Rule{Ask, "gone"}, Rule{Ask, "x"}); err == nil {
		t.Error("replacing a missing rule")
	}
	if _, err = c.AddPermissionRuleView(PermissionsQuery{}, Rule{Allow, "Bash("}); err == nil {
		t.Error("malformed rule accepted")
	}
	if v, err = c.SetGroupPermissionView(PermissionsQuery{ExpectedVersion: v.Version}, BuiltinGroup(), false); err != nil || !slices.Contains(rulesOfView(v).Of(Deny), "Bash") || len(rulesOfView(v).Of(Ask)) != 0 {
		t.Errorf("bulk %v %v", v.Rules, err)
	}
	got := read(t, path)
	// 不认识的值（7）、defaultMode、别的键和顺序原样；原来有的表删空了留着 []
	if !strings.HasPrefix(got, "{\n  \"permissions\": {\n    \"defaultMode\": \"plan\",\n    \"allow\": [\n      7\n    ],\n    \"deny\": [\n      \"Agent\",") ||
		!strings.Contains(got, "\"ask\": []") || !strings.HasSuffix(got, "\n  },\n  \"model\": \"opus\"\n}\n") {
		t.Errorf("settings:\n%s", got)
	}
	if v, err = c.RemovePermissionRuleView(PermissionsQuery{ExpectedVersion: v.Version}, Rule{Deny, "Agent"}); err != nil || slices.Contains(rulesOfView(v).Of(Deny), "Agent") {
		t.Errorf("remove rule %v %v", v.Rules, err)
	}
	write(t, path, `{"permissions":"bad"}`)
	if _, err := c.SetToolPermissionView(PermissionsQuery{}, "Bash", Allow); err == nil || !strings.Contains(err.Error(), "permissions 不是对象") {
		t.Errorf("bad permissions: %v", err)
	}
}

type permissionContractCase struct {
	name           string
	harness        string
	seedMCP        func(t *testing.T, home string)
	badRules       []string
	specificRule   string
	firstToolName  string
	firstToolRule  string
	wholeToolArg   string
	wholeToolRule  string
	serverRule     string
	serverToolList string
	serverToolDel  string
	phoneRule      string
	phoneToolDel   string
	builtinCount   int
	builtinGroup   PermissionGroup
	expectedDeny   string
}

// Claude 与 Antigravity 共用的工具权限契约测试：两家原生支持工具权限表的引擎通过同一接口走完规则校验、
// 单工具/MCP 继承视图、未配置服务器 Focus 与整组批量切换。
func TestPermissionContractClaudeAndAgy(t *testing.T) {
	cases := []permissionContractCase{
		{
			name:    "claude",
			harness: "claude",
			seedMCP: func(t *testing.T, home string) {
				write(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"gh":{"type":"http","url":"https://x.invalid"}}}`)
			},
			badRules:       []string{"", " Bash", "Bash("},
			specificRule:   "Bash(git status:*)",
			firstToolName:  "Bash",
			firstToolRule:  "Bash",
			wholeToolArg:   "Write",
			wholeToolRule:  "Write",
			serverRule:     "mcp__gh",
			serverToolList: "mcp__gh__list",
			serverToolDel:  "mcp__gh__delete",
			phoneRule:      "mcp__phone",
			phoneToolDel:   "mcp__phone__screen",
			builtinCount:   len(CommonTools) + len(OtherTools),
			builtinGroup:   BuiltinGroup(),
			expectedDeny:   "Bash",
		},
		{
			name:    "agy",
			harness: "agy",
			seedMCP: func(t *testing.T, home string) {
				write(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"),
					`{"mcpServers":{"gh":{"url":"https://mcp.example.com/mcp"}}}`)
			},
			badRules:       []string{"", " command(ls)", "Bash", "run_command(git push:*)", "edit_file(src/**)", "command()", "command(  )", "mcp__gh__list"},
			specificRule:   "command(git status)",
			firstToolName:  "command",
			firstToolRule:  "command(*)",
			wholeToolArg:   "write_file",
			wholeToolRule:  "write_file(*)",
			serverRule:     "mcp(gh/*)",
			serverToolList: "mcp(gh/list)",
			serverToolDel:  "mcp(gh/delete)",
			phoneRule:      "mcp(phone/*)",
			phoneToolDel:   "mcp(phone/screen)",
			builtinCount:   len(AgyCommonTools) + len(AgyOtherTools),
			builtinGroup:   AgyBuiltinGroup(),
			expectedDeny:   "command(*)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { runPermissionContract(t, tc) })
	}
}

func runPermissionContract(t *testing.T, tc permissionContractCase) {
	t.Helper()
	home := t.TempDir()
	tc.seedMCP(t, home)
	s := New(home).ForHarness(tc.harness)

	for _, bad := range tc.badRules {
		if _, err := s.AddPermissionRuleView(PermissionsQuery{}, Rule{Allow, bad}); err == nil {
			t.Errorf("非法规则 %q 被接受", bad)
		}
	}

	applyPermissionContractMutations(t, s, tc)
	assertPermissionContractView(t, s, home, tc)

	// 整组关闭内置工具不影响 MCP 规则
	v, err := s.SetGroupPermissionView(PermissionsQuery{}, tc.builtinGroup, false)
	if err != nil {
		t.Fatalf("SetGroupPermissionView(disable): %v", err)
	}
	rs := rulesOfView(v)
	if !slices.Contains(rs.Of(Deny), tc.expectedDeny) || !slices.Contains(rs.Of(Allow), tc.serverRule) {
		t.Fatalf("bulk disable 后规则异常: %+v", rs)
	}
}

func applyPermissionContractMutations(t *testing.T, s *Store, tc permissionContractCase) {
	t.Helper()
	if _, err := s.AddPermissionRuleView(PermissionsQuery{}, Rule{Allow, tc.specificRule}); err != nil {
		t.Fatalf("AddPermissionRuleView(%q): %v", tc.specificRule, err)
	}
	v, err := s.SetToolPermissionView(PermissionsQuery{}, tc.wholeToolArg, Allow)
	if err != nil {
		t.Fatalf("SetToolPermissionView(%q): %v", tc.wholeToolArg, err)
	}
	if !slices.Contains(rulesOfView(v).Of(Allow), tc.wholeToolRule) {
		t.Fatalf("allow 缺少 %q: %+v", tc.wholeToolRule, v.Rules)
	}
	if _, err = s.SetToolPermissionView(PermissionsQuery{}, tc.serverRule, Allow); err != nil {
		t.Fatalf("SetToolPermissionView(%q): %v", tc.serverRule, err)
	}
	if _, err = s.AddPermissionRuleView(PermissionsQuery{}, Rule{Deny, tc.serverToolDel}); err != nil {
		t.Fatalf("AddPermissionRuleView(%q): %v", tc.serverToolDel, err)
	}
}

func assertPermissionContractView(t *testing.T, s *Store, home string, tc permissionContractCase) {
	t.Helper()
	v, err := s.ReadPermissionsView(PermissionsQuery{Cwd: home, Server: "gh", Tools: []string{"list", "delete"}})
	if err != nil {
		t.Fatalf("ReadPermissionsView(gh): %v", err)
	}
	if len(v.Builtin) != tc.builtinCount || !v.Builtin[len(v.Builtin)-1].More {
		t.Fatalf("builtin len=%d, last=%+v", len(v.Builtin), v.Builtin[len(v.Builtin)-1])
	}
	if v.Builtin[0].Name != tc.firstToolName || v.Builtin[0].Rule != tc.firstToolRule || len(v.Builtin[0].State.Specific) != 1 {
		t.Fatalf("first builtin = %+v", v.Builtin[0])
	}
	if len(v.Servers) != 1 || v.Servers[0].State.Behavior != Allow || len(v.Servers[0].Bulk.Enable.Add) != 0 {
		t.Fatalf("servers = %+v", v.Servers)
	}
	if v.Focus == nil || v.Focus.Scope != "user" || v.Focus.Rule != tc.serverRule || v.Focus.State.Behavior != Allow {
		t.Fatalf("focus = %+v", v.Focus)
	}
	if len(v.ServerTools) != 2 ||
		v.ServerTools[0].Rule != tc.serverToolList || !v.ServerTools[0].State.Inherited || v.ServerTools[0].Own != "" || v.ServerTools[0].State.Behavior != Allow ||
		v.ServerTools[1].Rule != tc.serverToolDel || v.ServerTools[1].State.Inherited || v.ServerTools[1].Own != Deny || v.ServerTools[1].State.Behavior != Deny {
		t.Fatalf("server tools = %+v", v.ServerTools)
	}

	// 不在配置里的服务器（例如手机端 phone）也能计算 Focus 与批量切换
	phone, err := s.AddPermissionRuleView(PermissionsQuery{Cwd: home, Server: "phone", Tools: []string{"screen"}}, Rule{Deny, tc.phoneToolDel})
	if err != nil {
		t.Fatalf("AddPermissionRuleView(phone): %v", err)
	}
	if f := phone.Focus; f == nil || f.Rule != tc.phoneRule || f.Scope != "" || f.State.Behavior != "" || len(f.Bulk.Enable.Remove) != 1 {
		t.Fatalf("phone focus = %+v", phone.Focus)
	}
	if _, err := s.RemovePermissionRuleView(PermissionsQuery{ExpectedVersion: phone.Version}, Rule{Deny, tc.phoneToolDel}); err != nil {
		t.Fatalf("RemovePermissionRuleView(phone): %v", err)
	}
	if empty, err := s.ReadPermissionsView(PermissionsQuery{Cwd: home}); err != nil || empty.Focus != nil {
		t.Errorf("未指定 server 时 Focus 应为 nil：focus=%+v err=%v", empty.Focus, err)
	}
}

// 验证 action(target) 权限引擎完全按参数化的工具表与允许动作表运行，不硬编码 Agy 全局常量。
func TestActionPermissionSpecParameterized(t *testing.T) {
	customCommon := []ToolInfo{tool("deploy", locales.M("toolBash"), "deploy(prod)")}
	customOther := []ToolInfo{tool("audit", locales.M("toolRead"), "audit(logs)")}
	group := func() PermissionGroup { return PermissionGroup{Tools: []string{"deploy", "audit"}} }
	spec := newActionPermissionSpec(customCommon, customOther, group, []string{"deploy", "audit", "mcp"})

	if err := spec.ruleProblem("command(ls)"); err == nil {
		t.Fatal("未在允许动作表中的 command 不应通过校验")
	}
	if err := spec.ruleProblem("deploy(prod)"); err != nil {
		t.Fatalf("自定义动作 deploy(prod) 应通过校验: %v", err)
	}
	rs := Rules{{Allow, "deploy(prod)"}, {Deny, "audit(*)"}}
	s := New(t.TempDir()).ForHarness("agy")
	v := spec.view(s, nil, rs, "", "", nil)
	if len(v.Builtin) != 2 || v.Builtin[0].Name != "deploy" || v.Builtin[0].Rule != "deploy(*)" || len(v.Builtin[0].State.Specific) != 1 ||
		v.Builtin[1].Name != "audit" || !v.Builtin[1].More || v.Builtin[1].Own != Deny {
		t.Fatalf("参数化视图不符: %+v", v.Builtin)
	}
	ch := spec.bulk(rs, group(), true)
	if !slices.Contains(ch.Remove, Rule{Deny, "audit(*)"}) || !slices.Contains(ch.Add, Rule{Allow, "deploy(*)"}) || !slices.Contains(ch.Add, Rule{Allow, "audit(*)"}) {
		t.Fatalf("参数化批量变更不符: %+v", ch)
	}
}

func TestDefaults(t *testing.T) {
	home, c := newHost(t)
	path := filepath.Join(home, ".claude", "settings.json")
	write(t, path, `{"modelSettings":{"claude-opus-5-5":{"maxEffortLevel":"max"}},"autoCompactWindow":50000}`)
	ctx := context.Background()
	d, err := c.Defaults(ctx)
	if err != nil || d.CompactWindow != 0 || len(d.Efforts) != 0 {
		t.Fatalf("%+v %v", d, err)
	}
	if d, err = c.SetDefaultEffort(ctx, "claude-opus-5-5", "xhigh"); err != nil || d.Efforts[0] != (ModelEffort{"claude-opus-5-5", "xhigh"}) {
		t.Fatalf("effort %+v %v", d, err)
	}
	if d, err = c.SetDefaultEffort(ctx, "claude-opus-5-5", ""); err != nil || len(d.Efforts) != 0 {
		t.Fatalf("effort removed %+v %v", d, err)
	}
	if !strings.Contains(read(t, path), "maxEffortLevel") {
		t.Error("other keys of the model dropped")
	}
	if _, err = c.SetDefaultEffort(ctx, "claude-haiku-4-5", ""); err != nil || strings.Contains(read(t, path), "haiku") {
		t.Errorf("deleting unset effort created keys: %v", err)
	}
	if d, err = c.SetDefaultEffort(ctx, "", "high"); err != nil || d.Effort != "high" {
		t.Errorf("top effort %+v", d)
	}
	if d, err = c.SetDefaultModel(ctx, "opus"); err != nil || d.Model != "opus" {
		t.Errorf("model %+v", d)
	}
	if d, err = c.SetCompactWindow(ctx, 400_000); err != nil || d.CompactWindow != 400_000 {
		t.Errorf("window %+v", d)
	}
	if _, err = c.SetCompactWindow(ctx, 50_000); err == nil {
		t.Error("tiny window accepted")
	}
	for _, mode := range []string{"acceptEdits", "bypassPermissions"} {
		if d, err = c.SetDefaultPermissionMode(ctx, mode); err != nil || d.PermissionMode != mode {
			t.Errorf("set mode %q: %+v, %v", mode, d, err)
		}
	}
	if d, err = c.SetDefaultModel(ctx, ""); err != nil || d.Model != "" || strings.Contains(read(t, path), `"model"`) {
		t.Errorf("model removed %+v", d)
	}
}

// 工具权限页的说明是 Zeta 自己写的，按发请求的客户端的语言写；出错是 *locales.Error，由核心按连接的语言出字。
func TestPermissionsViewInClientLanguage(t *testing.T) {
	home := t.TempDir()
	en, err := New(home).In("en").ReadPermissionsView(PermissionsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	zh, err := New(home).ReadPermissionsView(PermissionsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if en.Builtin[0].Name != "Bash" || en.Builtin[0].Label != "Run commands" || zh.Builtin[0].Label != "运行命令" {
		t.Fatalf("英文 %+v，中文 %+v", en.Builtin[0], zh.Builtin[0])
	}
	if got := locales.Said(RuleProblem("Bash("), "en"); got != "Unbalanced parentheses. Write Tool or Tool(argument)." {
		t.Errorf("英文的出错：%q", got)
	}
	if got := locales.Said(RuleProblem("Bash("), ""); got != "括号不匹配，格式应为「工具名」或「工具名(参数)」" {
		t.Errorf("中文的出错：%q", got)
	}
}

func TestAgyBuiltinToolLabelsHaveNoClaudeWording(t *testing.T) {
	home := t.TempDir()
	view, err := New(home).ForHarness("agy").ReadPermissionsView(PermissionsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range view.Builtin {
		for _, forbidden := range []string{"Bash", "Write", "旧名 Task"} {
			if strings.Contains(tool.Label, forbidden) {
				t.Errorf("Antigravity 工具 %s 说明不应含 %q：%q", tool.Name, forbidden, tool.Label)
			}
		}
	}
}
