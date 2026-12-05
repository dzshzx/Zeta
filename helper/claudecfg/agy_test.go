package claudecfg

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestAgyDefaultsAndNoClaudeKeys(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")
	settingsFile := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")

	ctx := context.Background()
	// 省略 agentMode 时是 agy 的默认 auto
	write(t, settingsFile, `{"model":"gemini-4-neon-high","effortLevel":"high","autoCompactWindow":400000}`)
	d, err := s.Defaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d.Model != "gemini-4-neon-high" || d.PermissionMode != "auto" || d.Effort != "" || d.CompactWindow != 0 {
		t.Fatalf("unexpected agy defaults: %+v", d)
	}

	// 显式设置 default 写 agentMode=""，toolPermission 不动
	write(t, settingsFile, `{"toolPermission":"proceed-in-sandbox"}`)
	if d, err = s.SetDefaultPermissionMode(ctx, "default"); err != nil || d.PermissionMode != "default" {
		t.Fatalf("set default mode: %+v %v", d, err)
	}
	got := read(t, settingsFile)
	if !strings.Contains(got, `"agentMode": ""`) || !strings.Contains(got, `"toolPermission": "proceed-in-sandbox"`) {
		t.Fatalf("settings after default mode:\n%s", got)
	}
	if mode := AgyDefaultModeFromSettings([]byte(got)); mode != "default" {
		t.Fatalf("AgyDefaultModeFromSettings = %q, want default", mode)
	}

	// Claude 专有配置方法对 agy 必须拒绝且不写脏 settings.json
	if _, err := s.SetDefaultEffort(ctx, "", "high"); err == nil {
		t.Error("SetDefaultEffort should fail for agy")
	}
	if _, err := s.SetCompactWindow(ctx, 300_000); err == nil {
		t.Error("SetCompactWindow should fail for agy")
	}
	if err := s.SetAutoMemory(false); err == nil {
		t.Error("SetAutoMemory should fail for agy")
	}
	if err := s.SetSkillEnabled(Skill{Name: "demo"}, false); err == nil {
		t.Error("SetSkillEnabled should fail for agy")
	}
	after := read(t, settingsFile)
	for _, forbidden := range []string{"effortLevel", "autoCompactWindow", "autoMemoryEnabled", "skillOverrides"} {
		if strings.Contains(after, forbidden) {
			t.Errorf("agy settings polluted with %s:\n%s", forbidden, after)
		}
	}
}

func sampleAgyCatalog() agystore.ModelCatalog {
	return agystore.BuildModelCatalog(
		[]agystore.BaseModelInput{
			{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
			{ID: "claude-opus-5-5", DisplayName: "Claude Opus 5.5"},
			{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			{ID: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)"},
		},
		[]agystore.ModelVariant{
			{ID: "gemini-4-neon-low", DisplayName: "Gemini 4 Neon (Low)"},
			{ID: "gemini-4-neon-medium", DisplayName: "Gemini 4 Neon (Medium)"},
			{ID: "gemini-4-neon-high", DisplayName: "Gemini 4 Neon (High)"},
			{ID: "gemini-4-neon-xhigh", DisplayName: "Gemini 4 Neon (XHigh)"},
			{ID: "claude-opus-5-5-low", DisplayName: "Claude Opus 5.5 (Low)"},
			{ID: "claude-opus-5-5-medium", DisplayName: "Claude Opus 5.5 (Medium)"},
			{ID: "claude-opus-5-5-high", DisplayName: "Claude Opus 5.5 (High)"},
			{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			{ID: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)"},
		},
		"gemini-4-neon", "high",
	)
}

func TestAgyNativeModelAndEffortRoundTrip(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	cat := sampleAgyCatalog()
	s := NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) { return cat, nil },
	}).ForHarness("agy")
	settingsFile := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")

	// 兼容旧版变体 ID，并在下次保存时改写成原生展示名。
	write(t, settingsFile, `{"model":"gemini-4-neon-xhigh"}`)
	d, err := s.Defaults(ctx)
	if err != nil || d.Model != "gemini-4-neon" || d.Effort != "xhigh" {
		t.Fatalf("legacy ID resolve = %+v, err=%v", d, err)
	}

	// 改档位：只改 model 键为原生展示名，不写 effortLevel / modelSettings。
	d, err = s.SetDefaultEffort(ctx, "", "low")
	if err != nil || d.Model != "gemini-4-neon" || d.Effort != "low" {
		t.Fatalf("SetDefaultEffort(low) = %+v, err=%v", d, err)
	}
	raw := read(t, settingsFile)
	if !strings.Contains(raw, `"model": "Gemini 4 Neon (Low)"`) {
		t.Fatalf("settings.json 应写入原生展示名：\n%s", raw)
	}
	for _, forbidden := range []string{"effortLevel", "modelSettings", "autoCompactWindow"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("settings.json 不应写入 %s：\n%s", forbidden, raw)
		}
	}

	// 切到 Claude Opus 5.5：沿用当前 low 档位。
	d, err = s.SetDefaultModel(ctx, "claude-opus-5-5")
	if err != nil || d.Model != "claude-opus-5-5" || d.Effort != "low" {
		t.Fatalf("SetDefaultModel(claude) = %+v, err=%v", d, err)
	}
	if raw = read(t, settingsFile); !strings.Contains(raw, `"model": "Claude Opus 5.5 (Low)"`) {
		t.Fatalf("Claude 展示名不对：\n%s", raw)
	}

	// Claude 不支持 xhigh，必须拒绝。
	if _, err := s.SetDefaultEffort(ctx, "", "xhigh"); err == nil {
		t.Fatal("Claude Opus 5.5 不应接受 xhigh")
	}

	// 切到不可调模型 Orchestrator：effort 置空，写入原生展示名；调档位拒绝。
	d, err = s.SetDefaultModel(ctx, "gemini-pro-orchestrator-neon")
	if err != nil || d.Model != "gemini-pro-orchestrator-neon" || d.Effort != "" {
		t.Fatalf("SetDefaultModel(orchestrator) = %+v, err=%v", d, err)
	}
	if raw = read(t, settingsFile); !strings.Contains(raw, `"model": "Orchestrator (Neon)"`) {
		t.Fatalf("Orchestrator 展示名不对：\n%s", raw)
	}
	if _, err := s.SetDefaultEffort(ctx, "", "high"); err == nil {
		t.Fatal("不可调模型不应允许设置思考强度")
	}

	// 切回内置默认：删掉 model 键。
	d, err = s.SetDefaultModel(ctx, "")
	if err != nil || d.Model != "" || d.Effort != "" {
		t.Fatalf("SetDefaultModel(empty) = %+v, err=%v", d, err)
	}
	if raw = read(t, settingsFile); strings.Contains(raw, `"model"`) {
		t.Fatalf("清空默认模型后不应保留 model 键：\n%s", raw)
	}
}

func TestAgyPermissionsSyntaxAndView(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")
	write(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"),
		`{"mcpServers":{"gh":{"url":"https://mcp.example.com/mcp"}}}`)

	// 拒绝 Claude 风格工具名与非法写法
	for _, bad := range []string{"Bash", "run_command(git push:*)", "edit_file(src/**)", "command()", "command(  )", "mcp__gh__list"} {
		if _, err := s.AddPermissionRule(Rule{Allow, bad}); err == nil {
			t.Errorf("expected error for invalid agy rule %q", bad)
		}
	}

	// 合法 Antigravity action(target) 规则
	if _, err := s.AddPermissionRule(Rule{Allow, "command(git status)"}); err != nil {
		t.Fatal(err)
	}
	rs, err := s.SetToolPermission("write_file", Allow)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rs.Of(Allow), "write_file(*)") {
		t.Fatalf("expected write_file(*) in allow: %+v", rs)
	}
	if _, err = s.SetToolPermission("mcp(gh/*)", Allow); err != nil {
		t.Fatal(err)
	}
	rs, err = s.AddPermissionRule(Rule{Deny, "mcp(gh/delete)"})
	if err != nil {
		t.Fatal(err)
	}

	view := s.PermissionsView(rs, home, "gh", []string{"list", "delete"})
	if len(view.Builtin) != len(AgyCommonTools)+len(AgyOtherTools) {
		t.Fatalf("builtin len = %d", len(view.Builtin))
	}
	if view.Builtin[0].Name != "command" || view.Builtin[0].Rule != "command(*)" || len(view.Builtin[0].State.Specific) != 1 {
		t.Fatalf("command view: %+v", view.Builtin[0])
	}
	if view.Focus == nil || view.Focus.Rule != "mcp(gh/*)" || view.Focus.State.Behavior != Allow {
		t.Fatalf("focus: %+v", view.Focus)
	}
	if len(view.ServerTools) != 2 ||
		view.ServerTools[0].Rule != "mcp(gh/list)" || !view.ServerTools[0].State.Inherited || view.ServerTools[0].State.Behavior != Allow ||
		view.ServerTools[1].Rule != "mcp(gh/delete)" || view.ServerTools[1].State.Inherited || view.ServerTools[1].State.Behavior != Deny {
		t.Fatalf("server tools: %+v", view.ServerTools)
	}

	// 一键关闭内置动作不应影响 mcp 规则
	rs, err = s.SetGroupPermission(AgyBuiltinGroup(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rs.Of(Deny), "command(*)") || !slices.Contains(rs.Of(Allow), "mcp(gh/*)") {
		t.Fatalf("after bulk disable: %+v", rs)
	}
}

func TestAgyMcpListExactMatchAndServerUrl(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")
	mcpFile := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	write(t, mcpFile, `{"mcpServers":{"foo":{"serverUrl":"https://foo.example/mcp"},"foobar":{"url":"https://foobar.example/mcp"}}}`)

	out := "NAME    TYPE  STATUS    COMMAND/URL\nfoobar  http  enabled   https://foobar.example/mcp\nfoo     http  disabled  https://foo.example/mcp\n"
	entries, err := s.scanAgyMcp(home)
	if err != nil {
		t.Fatal(err)
	}
	st := parseAgyMcpList(out, entries)
	if st.Servers["user/foo"].State != "disabled" || st.Servers["user/foobar"].State != "connected" {
		t.Fatalf("mcp status: %+v", st.Servers)
	}

	// 更新 token 保留 serverUrl，不写多余 url 或 type
	if err := s.setAgyMcpToken("user", "foo", home, "tok-123"); err != nil {
		t.Fatal(err)
	}
	raw := read(t, mcpFile)
	if !strings.Contains(raw, `"serverUrl"`) || strings.Contains(raw, `"foo": {\n      "serverUrl": "https://foo.example/mcp",\n      "url"`) {
		t.Fatalf("unexpected mcp_config.json:\n%s", raw)
	}
}

func TestAgyDefaultModeFromSettings(t *testing.T) {
	for _, c := range []struct{ name, settings, want string }{
		{"没写 agentMode 时是 agy 的默认 auto", `{"model":"x"}`, "auto"},
		{"没写 agentMode、toolPermission 是默认值", `{"toolPermission":"request-review"}`, "auto"},
		{"模式不看 toolPermission", `{"toolPermission":"always-proceed"}`, "auto"},
		{"auto 加 always-proceed 仍是 auto", `{"agentMode":"auto","toolPermission":"always-proceed"}`, "auto"},
		{"空串是逐项确认", `{"agentMode":""}`, "default"},
		{"auto", `{"agentMode":"auto"}`, "auto"},
		{"plan", `{"agentMode":"plan"}`, "plan"},
		{"accept-edits", `{"agentMode":"accept-edits"}`, "acceptEdits"},
		{"不认识的", `{"agentMode":"yolo"}`, ""},
		{"文件不是 JSON", `not json`, ""},
	} {
		if got := AgyDefaultModeFromSettings([]byte(c.settings)); got != c.want {
			t.Errorf("%s：得到 %q，应为 %q", c.name, got, c.want)
		}
	}
}

func TestAgyToolPermissionFromSettings(t *testing.T) {
	for _, c := range []struct{ name, settings, want string }{
		{"没写时是 agy 的默认 request-review", `{"agentMode":"auto"}`, "request-review"},
		{"always-proceed", `{"toolPermission":"always-proceed"}`, "always-proceed"},
		{"strict", `{"toolPermission":" strict "}`, "strict"},
		{"文件不是 JSON", `not json`, ""},
	} {
		if got := AgyToolPermissionFromSettings([]byte(c.settings)); got != c.want {
			t.Errorf("%s：得到 %q，应为 %q", c.name, got, c.want)
		}
	}
}

// 默认模式只写 agentMode、默认工具放行只写 toolPermission，互不影响，别的键原样留着。
func TestAgyDefaultModeAndToolPermissionIndependent(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")
	settingsFile := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	write(t, settingsFile, `{"agentMode":"auto","toolPermission":"always-proceed","model":"m"}`)

	ctx := context.Background()
	d, err := s.Defaults(ctx)
	if err != nil || d.PermissionMode != "auto" || d.ToolPermission != "always-proceed" {
		t.Fatalf("读到 %+v %v，应为 auto、always-proceed", d, err)
	}
	for _, mode := range []string{"default", "acceptEdits", "plan", "auto"} {
		if d, err = s.SetDefaultPermissionMode(ctx, mode); err != nil || d.PermissionMode != mode || d.ToolPermission != "always-proceed" {
			t.Fatalf("改默认模式为 %s：%+v %v", mode, d, err)
		}
		if got := AgyToolPermissionFromSettings([]byte(read(t, settingsFile))); got != "always-proceed" {
			t.Fatalf("改默认模式为 %s 动了 toolPermission：%s", mode, read(t, settingsFile))
		}
	}
	if _, err := s.SetDefaultPermissionMode(ctx, "bypassPermissions"); err == nil {
		t.Fatal("agy 的默认模式不该收 bypassPermissions")
	}

	for _, perm := range harnessdef.Agy.Info().ToolPermissions {
		if d, err = s.SetDefaultToolPermission(ctx, perm); err != nil || d.ToolPermission != perm || d.PermissionMode != "auto" {
			t.Fatalf("改默认工具放行为 %s：%+v %v", perm, d, err)
		}
	}
	if _, err := s.SetDefaultToolPermission(ctx, "yolo"); err == nil {
		t.Fatal("不认识的工具放行取值应出错")
	}
	got := read(t, settingsFile)
	if !strings.Contains(got, `"agentMode": "auto"`) || !strings.Contains(got, `"toolPermission": "strict"`) || !strings.Contains(got, `"model": "m"`) {
		t.Fatalf("最后的设置：\n%s", got)
	}

	// 没写 toolPermission 时读作 request-review；Claude Code 没有这一项
	write(t, settingsFile, `{}`)
	if d, err = s.Defaults(ctx); err != nil || d.ToolPermission != "request-review" {
		t.Fatalf("没写时读到 %+v %v", d, err)
	}
	if _, err := New(home).SetDefaultToolPermission(ctx, "strict"); err == nil {
		t.Fatal("Claude Code 设默认工具放行应出错")
	}
}

// 家目录是根目录时 New 去掉末尾的 /，s.home 是空串：agy 的配置路径仍要是绝对路径，不能拼成相对路径落到当前工作目录下。
func TestAgyPathsUnderRootHome(t *testing.T) {
	s := New("/")
	for _, c := range []struct{ name, got, want string }{
		{"agySettingsPath", agySettingsPath(s.home), "/.gemini/antigravity-cli/settings.json"},
		{"agyConfigDir", agyConfigDir(s.home), "/.gemini/config"},
		{"agyMcpConfigPath", agyMcpConfigPath(s.home), "/.gemini/config/mcp_config.json"},
		{"agyUserHooksPath", agyUserHooksPath(s.home), "/.gemini/config/hooks.json"},
		{"agyGlobalConfigPath", agyGlobalConfigPath(s.home), "/.gemini/config/config.json"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q，want %q", c.name, c.got, c.want)
		}
	}
	// 平常的家目录照旧
	if got := agyConfigDir("/home/u"); got != "/home/u/.gemini/config" {
		t.Errorf("agyConfigDir(/home/u) = %q", got)
	}
}

func TestAgySkillsWorkspacePluginsAndSkillsJSON(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	subDir := filepath.Join(repo, "nested", "dir")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/master\n")
	write(t, filepath.Join(subDir, "keep"), "")
	write(t, filepath.Join(repo, ".agents", "skills", "ws-direct", "SKILL.md"), "---\nname: ws-direct\ndescription: direct\n---\n")
	write(t, filepath.Join(repo, ".agents", "plugins", "ws-plug", "skills", "ws-plug-skill", "SKILL.md"), "---\nname: ws-plug-skill\ndescription: plug\n---\n")
	write(t, filepath.Join(repo, "shared", "skills", "rel-skill", "SKILL.md"), "---\nname: rel-skill\ndescription: rel\n---\n")
	write(t, filepath.Join(home, "extra-skills", "home-skill", "SKILL.md"), "---\nname: home-skill\ndescription: home\n---\n")
	write(t, filepath.Join(repo, ".agents", "skills.json"), `{"entries":[{"path":"shared/skills"},{"path":"~/extra-skills"}]}`)

	s := New(home).ForHarness("agy")
	got := s.SkillsIn(subDir)
	var synced []string
	for _, sk := range got.Synced {
		synced = append(synced, sk.Name)
	}
	for _, want := range []string{"ws-direct", "ws-plug-skill", "rel-skill", "home-skill"} {
		if !slices.Contains(synced, want) {
			t.Errorf("缺少工作区 skill %q，实际 synced=%v", want, synced)
		}
	}
}

func TestAgyMemoryWorkspaceRuleDirFallbackAndPriority(t *testing.T) {
	home := t.TempDir()
	s := New(home).ForHarness("agy")

	// 依次验证三种兼容目录在单独存在时都能发现且可编辑。
	for _, dirName := range []string{".agent", "_agents", "_agent"} {
		repo := t.TempDir()
		write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/master\n")
		rulePath := filepath.Join(repo, dirName, "rules", "style.md")
		write(t, rulePath, "# style\n")

		m := s.Memory(repo, "")
		wantDir := filepath.Join(repo, dirName, "rules")
		if m.Dir != wantDir {
			t.Fatalf("%s: m.Dir = %q, want %q", dirName, m.Dir, wantDir)
		}
		if len(m.Projects) == 0 || m.Projects[0].Count != 1 {
			t.Fatalf("%s: projects = %+v", dirName, m.Projects)
		}
		if len(m.Files) != 1 || m.Files[0].FileName != "style.md" {
			t.Fatalf("%s: files = %+v", dirName, m.Files)
		}
		if err := s.checkAgyEditable(rulePath); err != nil {
			t.Fatalf("%s: checkAgyEditable 应放行 %q：%v", dirName, rulePath, err)
		}
	}

	// 验证官方优先级：.agents > .agent > _agents > _agent。
	repo := t.TempDir()
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/master\n")
	write(t, filepath.Join(repo, "_agent", "rules", "a.md"), "a")
	if got := s.Memory(repo, "").Dir; got != filepath.Join(repo, "_agent", "rules") {
		t.Fatalf("仅 _agent 时 Dir = %q", got)
	}
	write(t, filepath.Join(repo, "_agents", "rules", "b.md"), "b")
	if got := s.Memory(repo, "").Dir; got != filepath.Join(repo, "_agents", "rules") {
		t.Fatalf("_agents 应优先于 _agent，Dir = %q", got)
	}
	write(t, filepath.Join(repo, ".agent", "rules", "c.md"), "c")
	if got := s.Memory(repo, "").Dir; got != filepath.Join(repo, ".agent", "rules") {
		t.Fatalf(".agent 应优先于 _agents，Dir = %q", got)
	}
	write(t, filepath.Join(repo, ".agents", "rules", "d.md"), "d")
	if got := s.Memory(repo, "").Dir; got != filepath.Join(repo, ".agents", "rules") {
		t.Fatalf(".agents 应优先于 .agent，Dir = %q", got)
	}
}
