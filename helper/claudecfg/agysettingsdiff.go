package claudecfg

import (
	"cmp"
	"context"
	"slices"
	"strings"
)

// SaveAgySettingsFrom 保存设置页的整页草稿 draft，只写它相对 base（打开设置页或上次保存后读到的设置）改过的字段：
// 页面打开期间别处（如终端里）对 settings.json 的修改，只要用户没在页面上动同一项，就不会被打开时的旧值盖掉。
// 没有改动时不写文件，直接读回当前设置。
func (s *Store) SaveAgySettingsFrom(ctx context.Context, base AgySettings, draft AgySettingsDraft) (AgySettings, error) {
	patch := AgySettingsDraftPatch(base, draft)
	if patch == (AgySettingsPatch{}) {
		return s.ReadAgySettings(ctx)
	}
	return s.UpdateAgySettings(ctx, patch)
}

// AgySettingsDraftPatch 把整页草稿 draft 相对 base 改过的字段转成按字段更新的 patch，没改的留 nil。
// 规则：文本两边去掉首尾空白再比；编排模型没换时不发模型（核心沿用原来的写法，按 ID 写的不被改写成展示名）；
// 代理密码留空表示不变、ClearPassword 表示清空（原来没有密码时不发）；信任工作区按清理后的列表整体比较。
func AgySettingsDraftPatch(base AgySettings, d AgySettingsDraft) AgySettingsPatch {
	p := AgySettingsPatch{
		EnableTerminalSandbox:   changedValue(d.EnableTerminalSandbox, base.EnableTerminalSandbox),
		AllowNonWorkspaceAccess: changedValue(d.AllowNonWorkspaceAccess, base.AllowNonWorkspaceAccess),
		ArtifactReviewPolicy:    changedText(d.ArtifactReviewPolicy, base.ArtifactReviewPolicy),
		UseG1Credits:            changedValue(d.UseG1Credits, base.UseG1Credits),
		QueuedMessages:          changedText(d.QueuedMessages, base.QueuedMessages),
		Orchestrator:            orchestratorDraftPatch(base.Orchestrator, d.Orchestrator),
		SandboxProxy:            proxyDraftPatch(base.SandboxProxy, d.SandboxProxy),
		CustomModelsConfig:      changedText(d.CustomModelsConfig, base.CustomModelsConfig),
	}
	if d.ToolPermission != nil {
		p.ToolPermission = changedText(*d.ToolPermission, base.ToolPermission)
	}
	if ws := cleanStringList(d.TrustedWorkspaces); !slices.Equal(ws, cleanStringList(base.TrustedWorkspaces)) {
		p.TrustedWorkspaces = &ws
	}
	gcp := AgyGCP{Project: strings.TrimSpace(d.GCP.Project), Location: strings.TrimSpace(d.GCP.Location)}
	if gcp != base.GCP {
		p.GCP = &gcp
	}
	return p
}

// changedValue 在 cur 与 base 不同时返回 cur 的指针，相同时返回 nil（不改）。
func changedValue[T comparable](cur, base T) *T {
	if cur == base {
		return nil
	}
	return &cur
}

// changedText 同 changedValue，两边先去掉首尾空白。
func changedText(cur, base string) *string {
	return changedValue(strings.TrimSpace(cur), strings.TrimSpace(base))
}

func orchestratorDraftPatch(base AgyOrchestrator, d AgyOrchestratorDraft) *AgyOrchestratorPatch {
	pm, pe := orchestratorRoleDraftPatch(cmp.Or(base.PlannerModel, base.Planner), base.PlannerEffort, d.PlannerModel, d.PlannerEffort)
	em, ee := orchestratorRoleDraftPatch(cmp.Or(base.ExecutorModel, base.Executor), base.ExecutorEffort, d.ExecutorModel, d.ExecutorEffort)
	if pm == nil && pe == nil && em == nil && ee == nil {
		return nil
	}
	return &AgyOrchestratorPatch{PlannerModel: pm, PlannerEffort: pe, ExecutorModel: em, ExecutorEffort: ee}
}

// orchestratorRoleDraftPatch 是一个编排角色改过的部分：模型没换只发思考强度（沿用原来的模型和写法）；
// 换成「跟随默认」发空模型（删掉这一项）；换了模型发新模型，思考强度为空时按模型取默认档位。
func orchestratorRoleDraftPatch(baseModel, baseEffort, model, effort string) (*string, *string) {
	model, effort = strings.TrimSpace(model), strings.TrimSpace(effort)
	switch {
	case model == baseModel && effort == baseEffort:
		return nil, nil
	case model == baseModel:
		return nil, &effort
	case model == "" || effort == "":
		return &model, nil
	}
	return &model, &effort
}

func proxyDraftPatch(base AgySandboxProxy, d AgySandboxProxyDraft) *AgySandboxProxyPatch {
	clearPass := d.ClearPassword && base.HasPassword
	var pass *string
	if !clearPass && d.Password != "" {
		pass = &d.Password
	}
	out := AgySandboxProxyPatch{
		HTTP:          changedText(d.HTTP, base.HTTP),
		HTTPS:         changedText(d.HTTPS, base.HTTPS),
		NoProxy:       changedText(d.NoProxy, base.NoProxy),
		Username:      changedText(d.Username, base.Username),
		Password:      pass,
		ClearPassword: clearPass,
	}
	if out == (AgySandboxProxyPatch{}) {
		return nil
	}
	return &out
}
