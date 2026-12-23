package harnesscfg

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestAgyDefaultsAndNoForeignKeys(t *testing.T) {
	home := t.TempDir()
	s := mustHarness(New(home), "agy")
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

	// 不适用于 agy 的配置方法必须拒绝且不写脏 settings.json
	if _, err := s.SetDefaultEffort(ctx, "", "high"); err == nil {
		t.Error("SetDefaultEffort should fail for agy")
	}
	if _, err := s.SetCompactWindow(ctx, 300_000); err == nil {
		t.Error("SetCompactWindow should fail for agy")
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

func sampleAgyCatalog() agyparse.ModelCatalog {
	return agyparse.BuildModelCatalog(
		[]agyparse.BaseModelInput{
			{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
			{ID: "claude-opus-5-5", DisplayName: "Claude Opus 5.5"},
			{ID: "gemini-pro-orchestrator-neon", DisplayName: "Orchestrator (Neon)"},
			{ID: "gpt-oss-120b-medium", DisplayName: "GPT-OSS 120B (Medium)"},
		},
		[]agyparse.ModelVariant{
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
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) { return cat, nil },
	}), "agy")
	settingsFile := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")

	// 兼容旧版变体 ID，并在下次保存时改写成原生展示名。
	write(t, settingsFile, `{"model":"gemini-4-neon-xhigh"}`)
	d, err := s.Defaults(ctx)
	if err != nil || d.Model != "gemini-4-neon" || d.Effort != "xhigh" {
		t.Fatalf("legacy ID resolve = %+v, err=%v", d, err)
	}

	if got := s.agyModelCatalog(ctx); got.Effort != "xhigh" || got.ModelEfforts[d.Model] != "xhigh" {
		t.Fatalf("默认思考强度应作为全局默认下发并保留当前模型映射，得到 Effort=%q ModelEfforts=%v", got.Effort, got.ModelEfforts)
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
	if got := s.agyModelCatalog(ctx); got.Effort != "" || len(got.ModelEfforts) != 0 {
		t.Fatalf("不可调默认模型不应带出默认思考强度，得到 Effort=%q ModelEfforts=%v", got.Effort, got.ModelEfforts)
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

func TestAgyMcpListExactMatchAndServerUrl(t *testing.T) {
	home := t.TempDir()
	s := mustHarness(New(home), "agy")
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

func TestAgyDefaultModeAndToolPermissionIndependent(t *testing.T) {
	home := t.TempDir()
	s := mustHarness(New(home), "agy")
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

	for _, opt := range harnessdef.Agy.Info().ToolPermissionOptions {
		perm := opt.Value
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

	// 没写 toolPermission 时读作 request-review；Codex 没有这一项
	write(t, settingsFile, `{}`)
	if d, err = s.Defaults(ctx); err != nil || d.ToolPermission != "request-review" {
		t.Fatalf("没写时读到 %+v %v", d, err)
	}
	if _, err := mustHarness(New(home), "codex").SetDefaultToolPermission(ctx, "strict"); err == nil {
		t.Fatal("Codex 设默认工具放行应出错")
	}
}

func TestAgyPathsUnderRootHome(t *testing.T) {
	s := New("/")
	for _, c := range []struct{ name, got, want string }{
		{"agyparse.SettingsPath", agyparse.SettingsPath(s.home), "/.gemini/antigravity-cli/settings.json"},
		{"agyConfigDir", agyConfigDir(s.home), "/.gemini/config"},
		{"agyMcpConfigPath", agyMcpConfigPath(s.home), "/.gemini/config/mcp_config.json"},
		{"agyUserHooksPath", agyUserHooksPath(s.home), "/.gemini/config/hooks.json"},
		{"agyGlobalConfigPath", agyGlobalConfigPath(s.home), "/.gemini/config/config.json"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q，want %q", c.name, c.got, c.want)
		}
	}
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

	s := mustHarness(New(home), "agy")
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
	s := mustHarness(New(home), "agy")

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

func TestPrivateConfigReplacement(t *testing.T) {
	home := t.TempDir()
	s := mustHarness(New(home), "agy")
	path := agyMcpConfigPath(home)
	for i, mode := range []os.FileMode{0, 0o644, 0o600, 0o644} {
		if i > 0 {
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.updateAgyMcpFile(func(o *object) error { o.set("probe", strings.Repeat("a", min(3, i+1))); return nil }); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("MCP %v %v", info, err)
		}
	}
	ordinary := filepath.Join(home, "note.md")
	write(t, ordinary, "old")
	if err := os.Chmod(ordinary, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := s.storeFile(ordinary, []byte("new"), writeOptions{force: true}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(ordinary); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("普通文件 %v %v", info, err)
	}
}

func TestAgyMcpJSONCScanEditAndWriteBack(t *testing.T) {
	home := t.TempDir()
	s := mustHarness(New(home), "agy")
	mcpFile := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	jsonc := "\xEF\xBB\xBF{\n" +
		"  // 顶部注释\n" +
		"  \"mcpServers\": {\n" +
		"    \"foo\": {\n" +
		"      \"serverUrl\": \"https://foo.example/mcp//v1/*keep*/,}\", // 行尾注释\n" +
		"    },\n" +
		"    /* 块注释 */\n" +
		"    \"bar\": {\n" +
		"      \"command\": \"echo\",\n" +
		"      \"args\": [\"hello\",],\n" +
		"    },\n" +
		"  },\n" +
		"}\n"
	write(t, mcpFile, jsonc)

	entries, err := s.scanAgyMcp(home)
	if err != nil {
		t.Fatalf("scanAgyMcp(JSONC): %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("scanAgyMcp len = %d (%+v), want 2", len(entries), entries)
	}
	if u, _ := entries[0].config.str("url"); u != "https://foo.example/mcp//v1/*keep*/,}" {
		t.Fatalf("foo url 被误改：%q", u)
	}

	// 无实质改动时保留原 JSONC 文本与注释不落盘重写。
	if err := s.updateAgyMcpFile(func(*object) error { return nil }); err != nil {
		t.Fatalf("no-op updateAgyMcpFile: %v", err)
	}
	if got := read(t, mcpFile); got != jsonc {
		t.Fatalf("无改动时不应重写原 JSONC：\ngot=%q\nwant=%q", got, jsonc)
	}

	// 编辑 token 后应成功并以标准 JSON 写回，不丢其他服务器与原始 URL。
	if err := s.setAgyMcpToken("user", "foo", home, "tok-jsonc"); err != nil {
		t.Fatalf("setAgyMcpToken(JSONC): %v", err)
	}
	afterToken := read(t, mcpFile)
	if strings.HasPrefix(afterToken, "\xEF\xBB\xBF") || strings.Contains(afterToken, "顶部注释") {
		t.Fatalf("改动写回后应为标准 JSON：%q", afterToken)
	}
	if !strings.Contains(afterToken, `"https://foo.example/mcp//v1/*keep*/,}"`) || !strings.Contains(afterToken, `"bar"`) {
		t.Fatalf("编辑 token 后原内容丢失：\n%s", afterToken)
	}

	// 写入后继续支持新增与删除。
	if err := s.removeAgyMcp("user", "bar"); err != nil {
		t.Fatalf("removeAgyMcp: %v", err)
	}
	entriesAfter, err := s.scanAgyMcp(home)
	if err != nil || len(entriesAfter) != 1 || entriesAfter[0].name != "foo" {
		t.Fatalf("删除 bar 后服务器异常：%+v err=%v", entriesAfter, err)
	}

	// 真正损坏的 JSON 仍报错且不覆盖原文件。
	broken := "{not-json"
	write(t, mcpFile, broken)
	if err := s.removeAgyMcp("user", "foo"); err == nil {
		t.Fatal("损坏的 mcp_config.json 应报错")
	}
	if got := read(t, mcpFile); got != broken {
		t.Fatalf("解析失败时不得覆写原文件：%q", got)
	}
}

func TestAgyDefaultEffortNoProbeWhenModelUnsetAndPreserveOnClear(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	probed := 0
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) {
			probed++
			return sampleAgyCatalog(), nil
		},
	}), "agy")
	settingsFile := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	write(t, settingsFile, `{}`)

	if _, err := s.SetDefaultEffort(ctx, "", "high"); err == nil {
		t.Fatal("未设置默认模型时设默认思考强度应报错")
	}
	if probed != 0 {
		t.Fatalf("未设置默认模型时不应持锁探测模型目录，probed=%d", probed)
	}

	// 模型目录里 DefaultEffort 为空时，SettingLabel 应回退首个支持档位，setAgyDefaultEffort("") 不得误删 model。
	catNoDefault := sampleAgyCatalog()
	catNoDefault.Models[0].DefaultEffort = ""
	s2 := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) { return catNoDefault, nil },
	}), "agy")
	write(t, settingsFile, `{"model":"Gemini 4 Neon (XHigh)"}`)
	d, err := s2.SetDefaultEffort(ctx, "", "")
	if err != nil || d.Model != "gemini-4-neon" || d.Effort != "low" {
		t.Fatalf("空 DefaultEffort 重置应回退首个支持档位而不删 model：d=%+v err=%v", d, err)
	}
	if raw := read(t, settingsFile); !strings.Contains(raw, `"model": "Gemini 4 Neon (Low)"`) {
		t.Fatalf("settings.json 异常：\n%s", raw)
	}

	// 中转模式下未设默认模型，不得把 settings.json 里的原生展示名当作 relay 模型 ID 下发。
	sRelay := mustHarness(NewWithOptions(home, Options{
		Relay: func(harnessdef.Harness, string) RelayOps {
			return RelayOps{
				Active: func() bool { return true },
				ReadCatalog: func(context.Context) (ModelCatalog, error) {
					return ModelCatalog{Relay: "gw", Models: []RelayModel{{ID: "gemini-2.5-pro"}}}, nil
				},
			}
		},
	}), "agy")
	gotCat, err := sRelay.ModelCatalog(ctx)
	if err != nil || gotCat.Model != "" {
		t.Fatalf("中转模式未设默认模型时不应泄露 settings.json 原生展示名：%+v err=%v", gotCat, err)
	}
}
