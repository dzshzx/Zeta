package claudecfg

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
)

func TestMcpFormParsingAndValidation(t *testing.T) {
	if got := SplitMcpArgs(`-y "@scope/pkg" 'with space' plain`); !slices.Equal(got, []string{"-y", "@scope/pkg", "with space", "plain"}) {
		t.Fatalf("SplitMcpArgs = %#v", got)
	}
	env, err := ParseMcpEnvText("\n  API_KEY=abc=123 \n\nEMPTY=\n")
	if err != nil {
		t.Fatalf("ParseMcpEnvText: %v", err)
	}
	if env["API_KEY"] != "abc=123" || env["EMPTY"] != "" || len(env) != 2 {
		t.Fatalf("env = %#v", env)
	}
	if _, err := ParseMcpEnvText("BAD LINE"); err == nil {
		t.Fatal("expected env validation error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpEnvInvalid" {
		t.Fatalf("want cfgMcpEnvInvalid, got %v", err)
	}

	s := New(t.TempDir())
	ctx := context.Background()
	if err := s.AddHTTPServer(ctx, "bad name!", "http", "https://example.com", ""); err == nil {
		t.Fatal("expected bad name error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpBadName" {
		t.Fatalf("want cfgMcpBadName, got %v", err)
	}
	if err := s.AddHTTPServer(ctx, "ok_name", "http", "ftp://example.com", ""); err == nil {
		t.Fatal("expected bad url error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpURLInvalid" {
		t.Fatalf("want cfgMcpURLInvalid, got %v", err)
	}
	addStdioForm := func(name, command, argsText, envText string) error {
		parsedEnv, err := ParseMcpEnvText(envText)
		if err != nil {
			return err
		}
		return s.AddStdioServer(ctx, name, command, SplitMcpArgs(argsText), parsedEnv)
	}
	if err := addStdioForm("ok_name", "   ", "", ""); err == nil {
		t.Fatal("expected missing command error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpCommandMissing" {
		t.Fatalf("want cfgMcpCommandMissing, got %v", err)
	}
	if err := addStdioForm("ok_name", "npx", "-y pkg", "INVALID"); err == nil {
		t.Fatal("expected invalid env error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpEnvInvalid" {
		t.Fatalf("want cfgMcpEnvInvalid, got %v", err)
	}
	if err := s.AddStdioServer(ctx, "ok_name", "npx", SplitMcpArgs("-y pkg"), map[string]string{"BAD KEY": "1"}); err == nil {
		t.Fatal("expected invalid env key error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgMcpEnvInvalid" {
		t.Fatalf("want cfgMcpEnvInvalid, got %v", err)
	}
}

func TestMcpShadowedFinalState(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeJSON := `{
  "mcpServers": {
    "dup": {"type": "http", "url": "https://user.example.com"}
  },
  "projects": {
    "` + proj + `": {
      "mcpServers": {
        "dup": {"type": "http", "url": "https://local.example.com"}
      }
    }
  }
}`
	write(t, filepath.Join(home, ".claude.json"), claudeJSON)

	zhList, err := New(home).In("zh-Hans").McpServers(proj)
	if err != nil {
		t.Fatal(err)
	}
	enList, err := New(home).In("en").McpServers(proj)
	if err != nil {
		t.Fatal(err)
	}
	findUser := func(list []McpServer) McpServer {
		for _, item := range list {
			if item.Name == "dup" && item.Scope == "user" {
				return item
			}
		}
		t.Fatalf("missing user dup in %+v", list)
		return McpServer{}
	}
	zhUser := findUser(zhList)
	if zhUser.ShadowedBy != "local" || zhUser.State == nil || zhUser.State.State != "shadowed" || !strings.Contains(zhUser.State.Issue, "本地配置") {
		t.Fatalf("zh shadowed state = %+v", zhUser)
	}
	enUser := findUser(enList)
	if enUser.State == nil || enUser.State.State != "shadowed" || !strings.Contains(enUser.State.Issue, "Local") {
		t.Fatalf("en shadowed state = %+v", enUser)
	}
}

func TestPermissionsSerializationVersionAndBulkSummary(t *testing.T) {
	home := t.TempDir()
	base := New(home)
	q := PermissionsQuery{Cwd: home}

	// 1. 持久化版本跨 Store 实例（模拟 core 重启/交班）稳定一致，修改非权限字段不触发冲突。
	v1, err := base.In("zh-Hans").ReadPermissionsView(q)
	if err != nil {
		t.Fatal(err)
	}
	if v1.Version == "" {
		t.Fatal("expected non-empty persisted permissions version")
	}
	if v1.BuiltinBulk.Enable.Summary == "" || !strings.Contains(v1.BuiltinBulk.Enable.Summary, "添加到「允许」") {
		t.Fatalf("unexpected zh enable summary: %q", v1.BuiltinBulk.Enable.Summary)
	}
	if !strings.Contains(v1.BuiltinBulk.Disable.Summary, "Claude Code 将无法读写文件或执行命令") {
		t.Fatalf("unexpected zh disable warning summary: %q", v1.BuiltinBulk.Disable.Summary)
	}
	enView, err := New(home).In("en").ReadPermissionsView(q)
	if err != nil {
		t.Fatal(err)
	}
	if enView.Version != v1.Version {
		t.Fatalf("persisted version should survive new Store: %s != %s", enView.Version, v1.Version)
	}
	if !strings.Contains(enView.BuiltinBulk.Disable.Summary, "cannot read or edit files") {
		t.Fatalf("unexpected en disable warning summary: %q", enView.BuiltinBulk.Disable.Summary)
	}

	// 修改非权限配置项（默认模型）不影响权限内容版本。
	if _, err := base.SetDefaultModel(context.Background(), "opus"); err != nil {
		t.Fatal(err)
	}
	v2, err := base.SetToolPermissionView(PermissionsQuery{Cwd: home, ExpectedVersion: v1.Version}, "Bash", Allow)
	if err != nil {
		t.Fatalf("non-permission change should not conflict: %v", err)
	}
	if v2.Version == v1.Version {
		t.Fatal("permission change must advance persisted version")
	}

	// 用旧版本写入必须报 cfgPermissionsConflict 且不改文件。
	if _, err := base.SetToolPermissionView(PermissionsQuery{Cwd: home, ExpectedVersion: v1.Version}, "Read", Deny); err == nil {
		t.Fatal("expected version conflict error")
	} else if le, ok := errors.AsType[*locales.Error](err); !ok || le.Code() != "cfgPermissionsConflict" {
		t.Fatalf("want cfgPermissionsConflict, got %v", err)
	}
	afterConflict, err := base.ReadPermissionsView(q)
	if err != nil {
		t.Fatal(err)
	}
	if afterConflict.Version != v2.Version {
		t.Fatalf("conflict should not modify file: %s != %s", afterConflict.Version, v2.Version)
	}

	// 2. 跨 Store.In / ForHarness 派生副本共享互斥锁，并发添加多条规则不丢失。
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			derived := base.In("en").ForHarness("claude")
			rule := Rule{Behavior: Allow, Text: "Bash(echo " + string(rune('a'+idx)) + ")"}
			if _, err := derived.AddPermissionRuleView(q, rule); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent add failed: %v", err)
	}
	finalView, err := base.ReadPermissionsView(q)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		want := "Bash(echo " + string(rune('a'+i)) + ")"
		if !slices.ContainsFunc(finalView.Rules, func(r RuleView) bool { return r.Behavior == Allow && r.Text == want }) {
			t.Fatalf("missing concurrent rule %q in %+v", want, finalView.Rules)
		}
	}
}

func TestSaveAgySettingsDraft(t *testing.T) {
	home := t.TempDir()
	write(t, agySettingsPath(home), `{
  "toolPermission": "proceed-in-sandbox",
  "unknownKey": "keep-me",
  "sandboxProxy": {"http": "http://old:8080", "password": "secret"}
}`)
	catalog := agystore.ModelCatalog{
		Models: []agystore.BaseModel{
			{
				ID:                    "gemini-3-pro",
				DisplayName:           "Gemini 3 Pro",
				DefaultEffort:         "high",
				SupportedEffortLevels: []string{"low", "high"},
				Variants: []agystore.ModelVariant{
					{ID: "gemini-3-pro-low", DisplayName: "Gemini 3 Pro (Low)"},
					{ID: "gemini-3-pro-high", DisplayName: "Gemini 3 Pro (High)"},
				},
			},
			{
				ID:          "gemini-3-flash",
				DisplayName: "Gemini 3 Flash",
				Variants:    []agystore.ModelVariant{{ID: "gemini-3-flash", DisplayName: "Gemini 3 Flash"}},
			},
			{
				ID:          "gemini-pro-orchestrator",
				DisplayName: "Neon",
				Variants:    []agystore.ModelVariant{{ID: "gemini-pro-orchestrator", DisplayName: "Neon"}},
			},
		},
	}
	s := NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agystore.ModelCatalog, error) {
			return catalog, nil
		},
	}).ForHarness("agy")
	ctx := context.Background()

	// 1. 完整草稿提交：留空密码保持原密码、toolPermission 为 nil 保留原值、TrustedWorkspaces 归一化为空切片 []。
	base, err := s.ReadAgySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.SaveAgySettingsFrom(ctx, base, AgySettingsDraft{
		EnableTerminalSandbox:   true,
		AllowNonWorkspaceAccess: true,
		ArtifactReviewPolicy:    "agent-decides",
		UseG1Credits:            true,
		Orchestrator: AgyOrchestratorDraft{
			PlannerModel:  "gemini-3-pro",
			PlannerEffort: "low",
			ExecutorModel: "gemini-3-flash",
		},
		SandboxProxy: AgySandboxProxyDraft{
			HTTP:     "http://127.0.0.1:7890",
			Username: "alice",
		},
		TrustedWorkspaces:  []string{"  ", ""},
		CustomModelsConfig: "/tmp/models.json",
		GCP:                AgyGCP{Project: "p1", Location: "us-central1"},
	})
	if err != nil {
		t.Fatalf("SaveAgySettings: %v", err)
	}
	if got.ToolPermission != "proceed-in-sandbox" {
		t.Fatalf("ToolPermission should be preserved: %q", got.ToolPermission)
	}
	if !got.SandboxProxy.HasPassword || got.SandboxProxy.HTTP != "http://127.0.0.1:7890" {
		t.Fatalf("proxy = %+v", got.SandboxProxy)
	}
	if got.Orchestrator.PlannerModel != "gemini-3-pro" || got.Orchestrator.PlannerEffort != "low" || got.Orchestrator.ExecutorModel != "gemini-3-flash" {
		t.Fatalf("orchestrator = %+v", got.Orchestrator)
	}
	rawJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawJSON), `"trustedWorkspaces":[]`) {
		t.Fatalf("TrustedWorkspaces must marshal as []: %s", rawJSON)
	}

	// 2. 显式清空密码 + 归一化可信工作区。
	got2, err := s.SaveAgySettingsFrom(ctx, got, AgySettingsDraft{
		SandboxProxy:      AgySandboxProxyDraft{HTTP: "http://127.0.0.1:7890", ClearPassword: true},
		TrustedWorkspaces: []string{" /a ", "/b", "/a", ""},
	})
	if err != nil {
		t.Fatalf("SaveAgySettings clear password: %v", err)
	}
	if got2.SandboxProxy.HasPassword {
		t.Fatal("password should be cleared")
	}
	if !slices.Equal(got2.TrustedWorkspaces, []string{"/a", "/b"}) {
		t.Fatalf("TrustedWorkspaces = %#v", got2.TrustedWorkspaces)
	}

	// 3. 拒绝把 Orchestrator 预设设为角色或提交不支持的思考强度。
	if _, err := s.SaveAgySettingsFrom(ctx, got2, AgySettingsDraft{
		Orchestrator: AgyOrchestratorDraft{PlannerModel: "gemini-pro-orchestrator"},
	}); err == nil {
		t.Fatal("expected error when picking orchestrator preset as role")
	}
	if _, err := s.SaveAgySettingsFrom(ctx, got2, AgySettingsDraft{
		Orchestrator: AgyOrchestratorDraft{PlannerModel: "gemini-3-pro", PlannerEffort: "max"},
	}); err == nil {
		t.Fatal("expected error for unsupported effort level")
	}
}
