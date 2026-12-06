package claudecfg

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// draftOf 是照 base 原样填的整页草稿，同各端设置页打开时的初值。
func draftOf(base AgySettings) AgySettingsDraft {
	o := base.Orchestrator
	return AgySettingsDraft{
		EnableTerminalSandbox:   base.EnableTerminalSandbox,
		AllowNonWorkspaceAccess: base.AllowNonWorkspaceAccess,
		ArtifactReviewPolicy:    base.ArtifactReviewPolicy,
		UseG1Credits:            base.UseG1Credits,
		QueuedMessages:          base.QueuedMessages,
		Orchestrator: AgyOrchestratorDraft{
			PlannerModel: cmp.Or(o.PlannerModel, o.Planner), PlannerEffort: o.PlannerEffort,
			ExecutorModel: cmp.Or(o.ExecutorModel, o.Executor), ExecutorEffort: o.ExecutorEffort,
		},
		SandboxProxy: AgySandboxProxyDraft{
			HTTP: base.SandboxProxy.HTTP, HTTPS: base.SandboxProxy.HTTPS,
			NoProxy: base.SandboxProxy.NoProxy, Username: base.SandboxProxy.Username,
		},
		TrustedWorkspaces:  base.TrustedWorkspaces,
		CustomModelsConfig: base.CustomModelsConfig,
		GCP:                base.GCP,
	}
}

func patchJSON(t *testing.T, p AgySettingsPatch) string {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAgySettingsDraftPatchRules(t *testing.T) {
	base := AgySettings{
		ArtifactReviewPolicy: "agent-decides",
		Orchestrator: AgyOrchestrator{
			Planner:  "custom-unknown-raw",
			Executor: "gemini-4-neon-medium", ExecutorModel: "gemini-4-neon", ExecutorEffort: "medium",
		},
		SandboxProxy:      AgySandboxProxy{HTTP: "http://127.0.0.1:7890", HasPassword: true},
		TrustedWorkspaces: []string{"/w/a"},
		GCP:               AgyGCP{Project: "p1", Location: "us-central1"},
	}
	cases := []struct {
		name string
		edit func(*AgySettingsDraft)
		want string
	}{
		{"没改", func(*AgySettingsDraft) {}, `{}`},
		{"只改空白与工作区里的空行", func(d *AgySettingsDraft) {
			d.ArtifactReviewPolicy = " agent-decides "
			d.TrustedWorkspaces = []string{"", " /w/a ", "/w/a"}
		}, `{}`},
		{"只改执行思考强度：不发模型", func(d *AgySettingsDraft) {
			d.EnableTerminalSandbox = true
			d.Orchestrator.ExecutorEffort = "high"
		}, `{"enableTerminalSandbox":true,"orchestrator":{"executorEffort":"high"}}`},
		{"换模型带档位，规划换成跟随默认", func(d *AgySettingsDraft) {
			d.Orchestrator.ExecutorModel, d.Orchestrator.ExecutorEffort = "gemini-4-carbon", "low"
			d.Orchestrator.PlannerModel = ""
		}, `{"orchestrator":{"plannerModel":"","executorModel":"gemini-4-carbon","executorEffort":"low"}}`},
		{"换模型没选档位：只发模型", func(d *AgySettingsDraft) {
			d.Orchestrator.ExecutorModel, d.Orchestrator.ExecutorEffort = "gemini-4-carbon", ""
		}, `{"orchestrator":{"executorModel":"gemini-4-carbon"}}`},
		{"清除密码", func(d *AgySettingsDraft) {
			d.SandboxProxy.ClearPassword = true
		}, `{"sandboxProxy":{"clearPassword":true}}`},
		{"填了新密码、改了代理地址", func(d *AgySettingsDraft) {
			d.SandboxProxy.Password = "pw"
			d.SandboxProxy.HTTP = "http://h:1"
		}, `{"sandboxProxy":{"http":"http://h:1","password":"pw"}}`},
		{"改工作区与 GCP 区域", func(d *AgySettingsDraft) {
			d.TrustedWorkspaces = []string{"/w/a", "/w/c"}
			d.GCP.Location = "asia-east1"
		}, `{"trustedWorkspaces":["/w/a","/w/c"],"gcp":{"project":"p1","location":"asia-east1"}}`},
		{"清空工作区", func(d *AgySettingsDraft) {
			d.TrustedWorkspaces = nil
		}, `{"trustedWorkspaces":[]}`},
		{"带了工具放行且改了", func(d *AgySettingsDraft) {
			v := "strict"
			d.ToolPermission = &v
		}, `{"toolPermission":"strict"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := draftOf(base)
			c.edit(&d)
			if got := patchJSON(t, AgySettingsDraftPatch(base, d)); got != c.want {
				t.Fatalf("patch = %s，应为 %s", got, c.want)
			}
		})
	}

	// 原来没有密码时，ClearPassword 不发。
	noPass := base
	noPass.SandboxProxy.HasPassword = false
	d := draftOf(noPass)
	d.SandboxProxy.ClearPassword = true
	if got := patchJSON(t, AgySettingsDraftPatch(noPass, d)); got != `{}` {
		t.Fatalf("没有密码时清除不该发：%s", got)
	}
}

// 没有改动时不写 settings.json（不改格式、不碰修改时间）。
func TestSaveAgySettingsFromWithoutChangesLeavesFile(t *testing.T) {
	home := t.TempDir()
	path := agySettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const content = `{"trustedWorkspaces":["/w/a"],  "x":1}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	s := New(home).ForHarness("agy")
	ctx := context.Background()
	base, err := s.ReadAgySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.SaveAgySettingsFrom(ctx, base, draftOf(base))
	if err != nil || len(got.TrustedWorkspaces) != 1 {
		t.Fatalf("got %+v err %v", got, err)
	}
	raw, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if string(raw) != content || !st.ModTime().Equal(old) {
		t.Fatalf("没有改动却写了文件：%s", raw)
	}
}
