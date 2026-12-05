package claudecfg

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

type agySettingsState struct {
	data                    *coreapi.AgySettings
	load                    loadState
	working                 bool
	leaving                 bool // 正问着：放弃未保存的更改吗
	enableTerminalSandbox   bool
	allowNonWorkspaceAccess bool
	artifactReviewPolicy    string
	useG1Credits            bool
	queuedMessages          string
	plannerModel            string
	plannerEffort           string
	executorModel           string
	executorEffort          string
	proxyHTTP               string
	proxyHTTPS              string
	proxyNo                 string
	proxyUser               string
	proxyPass               string
	showProxyPass           bool
	clearProxyPass          bool
	customModels            string
	gcpProject              string
	gcpLocation             string
	workspacesRaw           string
}

var (
	agyArtifactPols = []option{
		{"", locales.ComposerDefault},
		{"asks-for-review", locales.ClaudecfgAgyReviewAsk},
		{"agent-decides", locales.ClaudecfgAgyReviewAgent},
		{"always-proceed", locales.ClaudecfgAgyReviewProceed},
	}
	agyQueuePolicies = []option{
		{"", locales.ComposerDefault},
		{"queue", locales.ClaudecfgAgyQueueWait},
		{"send-immediately", locales.ClaudecfgAgyQueueSend},
	}
)

func (p *Page) openAgySettings() {
	p.agySet = agySettingsState{}
	p.agySet.load.bind(p.topScope())
	p.reloadAgySettings()
}

func (p *Page) reloadAgySettings() {
	p.agySet.load.goLoad(func(ctx context.Context) func() {
		d, err := p.opts.Core.AgySettings(ctx)
		return func() {
			if err != nil {
				p.agySet.load.fail(p, locales.ClaudecfgAgySettingsLoadFailed(), err)
				return
			}
			p.applyAgySettingsData(d)
			p.agySet.load.succeed()
		}
	})
}

func (p *Page) applyAgySettingsData(d coreapi.AgySettings) {
	s := &p.agySet
	s.data = &d
	s.enableTerminalSandbox = d.EnableTerminalSandbox
	s.allowNonWorkspaceAccess = d.AllowNonWorkspaceAccess
	s.artifactReviewPolicy = d.ArtifactReviewPolicy
	s.useG1Credits = d.UseG1Credits
	s.queuedMessages = d.QueuedMessages
	s.plannerModel = cmp.Or(d.Orchestrator.PlannerModel, d.Orchestrator.Planner)
	s.plannerEffort = d.Orchestrator.PlannerEffort
	s.executorModel = cmp.Or(d.Orchestrator.ExecutorModel, d.Orchestrator.Executor)
	s.executorEffort = d.Orchestrator.ExecutorEffort
	s.proxyHTTP = d.SandboxProxy.HTTP
	s.proxyHTTPS = d.SandboxProxy.HTTPS
	s.proxyNo = d.SandboxProxy.NoProxy
	s.proxyUser = d.SandboxProxy.Username
	s.proxyPass = ""
	s.showProxyPass = false
	s.clearProxyPass = false
	s.customModels = d.CustomModelsConfig
	s.gcpProject = d.GCP.Project
	s.gcpLocation = d.GCP.Location
	s.workspacesRaw = strings.Join(d.TrustedWorkspaces, "\n")
}

func matchOrchestratorModel(models []Model, target string) *Model {
	if target == "" {
		return nil
	}
	for i := range models {
		m := models[i]
		if chat.IsOrchestratorModel(m.Value) {
			continue
		}
		if m.Value == target || (m.ID != "" && m.ID == target) {
			return &models[i]
		}
	}
	return nil
}

func resolveDraftOrchestratorEffort(models []Model, pickedModel, curEffort string) string {
	if pickedModel == "" {
		return ""
	}
	matched := matchOrchestratorModel(models, pickedModel)
	if matched == nil || len(matched.EffortLevels) == 0 {
		return ""
	}
	if curEffort != "" && slices.Contains(matched.EffortLevels, curEffort) {
		return curEffort
	}
	if slices.Contains(matched.EffortLevels, "high") {
		return "high"
	}
	return matched.EffortLevels[0]
}

func diffOrchestratorRole(models []Model, baseModel, baseEffort, draftModel, draftEffort string) (model, effort *string) {
	if draftModel == baseModel && draftEffort == baseEffort {
		return nil, nil
	}
	if draftModel == "" {
		empty := ""
		return &empty, nil
	}
	m := draftModel
	if matched := matchOrchestratorModel(models, draftModel); matched != nil {
		m = matched.Value
	}
	if draftEffort == "" {
		return &m, nil
	}
	e := draftEffort
	return &m, &e
}

func diffOrchestratorPatch(models []Model, base coreapi.AgyOrchestrator, s *agySettingsState) *coreapi.AgyOrchestratorPatch {
	pm, pe := diffOrchestratorRole(models, cmp.Or(base.PlannerModel, base.Planner), base.PlannerEffort, s.plannerModel, s.plannerEffort)
	em, ee := diffOrchestratorRole(models, cmp.Or(base.ExecutorModel, base.Executor), base.ExecutorEffort, s.executorModel, s.executorEffort)
	if pm == nil && pe == nil && em == nil && ee == nil {
		return nil
	}
	return &coreapi.AgyOrchestratorPatch{
		PlannerModel:   pm,
		PlannerEffort:  pe,
		ExecutorModel:  em,
		ExecutorEffort: ee,
	}
}

func diffPtr[T comparable](cur, base T) *T {
	if cur == base {
		return nil
	}
	return &cur
}

func diffSandboxProxyPatch(base coreapi.AgySandboxProxy, s *agySettingsState) *coreapi.AgySandboxProxyPatch {
	clearPass := s.clearProxyPass && base.HasPassword
	var pass *string
	if !clearPass {
		pass = diffPtr(s.proxyPass, "")
	}
	p := coreapi.AgySandboxProxyPatch{
		HTTP:          diffPtr(s.proxyHTTP, base.HTTP),
		HTTPS:         diffPtr(s.proxyHTTPS, base.HTTPS),
		NoProxy:       diffPtr(s.proxyNo, base.NoProxy),
		Username:      diffPtr(s.proxyUser, base.Username),
		Password:      pass,
		ClearPassword: clearPass,
	}
	if p == (coreapi.AgySandboxProxyPatch{}) {
		return nil
	}
	return &p
}

func agySettingsDiff(base coreapi.AgySettings, s *agySettingsState, models []Model) (coreapi.AgySettingsPatch, bool) {
	patch := coreapi.AgySettingsPatch{
		EnableTerminalSandbox:   diffPtr(s.enableTerminalSandbox, base.EnableTerminalSandbox),
		AllowNonWorkspaceAccess: diffPtr(s.allowNonWorkspaceAccess, base.AllowNonWorkspaceAccess),
		ArtifactReviewPolicy:    diffPtr(s.artifactReviewPolicy, base.ArtifactReviewPolicy),
		UseG1Credits:            diffPtr(s.useG1Credits, base.UseG1Credits),
		QueuedMessages:          diffPtr(s.queuedMessages, base.QueuedMessages),
		Orchestrator:            diffOrchestratorPatch(models, base.Orchestrator, s),
		SandboxProxy:            diffSandboxProxyPatch(base.SandboxProxy, s),
		CustomModelsConfig:      diffPtr(s.customModels, base.CustomModelsConfig),
	}
	if ws := envLines(s.workspacesRaw); !slices.Equal(ws, base.TrustedWorkspaces) {
		patch.TrustedWorkspaces = &ws
	}
	if s.gcpProject != base.GCP.Project || s.gcpLocation != base.GCP.Location {
		patch.GCP = &coreapi.AgyGCP{Project: s.gcpProject, Location: s.gcpLocation}
	}
	return patch, patch != (coreapi.AgySettingsPatch{})
}

func sameEnvLines(raw string, want []string) bool {
	i := 0
	for len(raw) > 0 {
		line, rest, _ := strings.Cut(raw, "\n")
		raw = rest
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i >= len(want) || want[i] != line {
			return false
		}
		i++
	}
	return i == len(want)
}

func (p *Page) agySettingsDirty() bool {
	s := &p.agySet
	if s.data == nil {
		return false
	}
	base := *s.data
	if s.enableTerminalSandbox != base.EnableTerminalSandbox ||
		s.allowNonWorkspaceAccess != base.AllowNonWorkspaceAccess ||
		s.artifactReviewPolicy != base.ArtifactReviewPolicy ||
		s.useG1Credits != base.UseG1Credits ||
		s.queuedMessages != base.QueuedMessages ||
		s.customModels != base.CustomModelsConfig ||
		s.gcpProject != base.GCP.Project ||
		s.gcpLocation != base.GCP.Location ||
		s.proxyHTTP != base.SandboxProxy.HTTP ||
		s.proxyHTTPS != base.SandboxProxy.HTTPS ||
		s.proxyNo != base.SandboxProxy.NoProxy ||
		s.proxyUser != base.SandboxProxy.Username ||
		(s.clearProxyPass && base.SandboxProxy.HasPassword) ||
		(!s.clearProxyPass && s.proxyPass != "") {
		return true
	}
	if !sameEnvLines(s.workspacesRaw, base.TrustedWorkspaces) {
		return true
	}
	return diffOrchestratorPatch(p.models, base.Orchestrator, s) != nil
}

func (p *Page) leaveAgySettings() {
	if p.agySettingsDirty() {
		p.agySet.leaving = true
		return
	}
	p.back()
}

func (p *Page) saveAgySettings() {
	s := &p.agySet
	if s.data == nil || s.working {
		return
	}
	patch, dirty := agySettingsDiff(*s.data, s, p.models)
	if !dirty {
		return
	}
	s.working = true
	inView, reportErr := s.load.replace(p)
	p.async(func(ctx context.Context) func() {
		d, err := p.opts.Core.UpdateAgySettings(ctx, patch)
		return func() {
			if !inView() {
				if err != nil && reportErr() {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				return
			}
			p.agySet.working = false
			if err != nil {
				p.failed(locales.ClaudecfgChangeFailed(), err)
				return
			}
			p.applyAgySettingsData(d)
		}
	})
}

func (p *Page) agySettingsPage(c *ui.Context) {
	s := &p.agySet
	dirty := p.agySettingsDirty()
	pageTitle(c, locales.ClaudecfgAgySettings(), p.leaveAgySettings, func() {
		widget.SmallPrimaryButton(c, locales.CommonSave()).Disabled(!dirty || s.working).OnClick(p.saveAgySettings)
	})
	body(c, "agy-settings", func() {
		if s.data == nil {
			widget.Group(c, "", "", func(l *widget.List) {
				s.load.render(l, locales.ClaudecfgAgySettingsLoadFailed(), p.reloadAgySettings)
			})
			return
		}
		p.agyPolicyGroup(c)
		p.agyOrchestratorGroup(c)
		p.agyModelsAndGCPGroup(c)
		p.agyProxyGroup(c, *s.data)
		p.agyWorkspacesGroup(c)
	})
	if alert(c, &s.leaving, locales.ClaudecfgDiscardTitle(), "", widget.Destructive, locales.CommonCancel(), locales.ClaudecfgDiscard()) == 1 {
		s.working = false
		p.back()
	}
}

func (p *Page) agyPolicyGroup(c *ui.Context) {
	s := &p.agySet
	widget.Group(c, locales.ClaudecfgAgyPolicyGroup(), "", func(l *widget.List) {
		l.SwitchRow("agy-sandbox", locales.ClaudecfgSandbox(), "", &s.enableTerminalSandbox, s.working)
		l.SwitchRow("agy-non-ws", locales.ClaudecfgAgyNonWorkspace(), "", &s.allowNonWorkspaceAccess, s.working)
		p.agyChoice(c, l, "agy-art-rev", locales.ClaudecfgAgyArtifactReview(), agyArtifactPols, &s.artifactReviewPolicy)
		l.SwitchRow("agy-g1", locales.ClaudecfgAgyUseG1Credits(), "", &s.useG1Credits, s.working)
		p.agyChoice(c, l, "agy-queued", locales.ClaudecfgAgyQueuedMessages(), agyQueuePolicies, &s.queuedMessages)
	})
}

// agyChoice 是一行取值为 opts 的下拉设置；opts[0] 为空串，显示成「默认」，未知值原样显示不静默回退。
func (p *Page) agyChoice(c *ui.Context, l *widget.List, key, title string, opts []option, cur *string) {
	item(l, title, "", func() {
		labels := make([]string, len(opts))
		idx := -1
		for i, o := range opts {
			labels[i] = o.label()
			if o.value == *cur {
				idx = i
			}
		}
		shown := *cur
		if idx >= 0 {
			shown = labels[idx]
		}
		widget.SelectMenuWithValue(c, key, title, shown, labels, idx, p.agySet.working, func(i int) {
			*cur = opts[i].value
		})
	})
}

type orchestratorRole struct {
	keyPrefix, modelTitle, effortTitle string
	model, effort                      *string
}

func (p *Page) agyOrchestratorGroup(c *ui.Context) {
	s := &p.agySet
	widget.Group(c, locales.ClaudecfgAgyOrchestratorGroup(), locales.ClaudecfgAgyOrchestratorFooter(), func(l *widget.List) {
		p.agyOrchestratorRoleRows(l, orchestratorRole{
			keyPrefix: "agy-orch-planner", modelTitle: locales.ClaudecfgAgyPlanner(), effortTitle: locales.ClaudecfgAgyPlannerEffort(),
			model: &s.plannerModel, effort: &s.plannerEffort,
		})
		p.agyOrchestratorRoleRows(l, orchestratorRole{
			keyPrefix: "agy-orch-executor", modelTitle: locales.ClaudecfgAgyExecutor(), effortTitle: locales.ClaudecfgAgyExecutorEffort(),
			model: &s.executorModel, effort: &s.executorEffort,
		})
	})
}

func (p *Page) agyOrchestratorRoleRows(l *widget.List, r orchestratorRole) {
	matched := p.agyOrchestratorModelRow(l, r)
	if matched == nil || len(matched.EffortLevels) == 0 {
		return
	}
	effortChoiceRow(l, r.keyPrefix+"-effort", r.effortTitle, matched.EffortLevels, *r.effort, p.agySet.working, func(level string) {
		*r.effort = level
	})
}

func (p *Page) agyOrchestratorModelRow(l *widget.List, r orchestratorRole) *Model {
	values := []string{""}
	labels := []string{locales.ClaudecfgAgyOrchestratorFollowDefault()}
	for i := range p.models {
		m := p.models[i]
		if chat.IsOrchestratorModel(m.Value) {
			continue
		}
		values = append(values, m.Value)
		labels = append(labels, m.Label)
	}
	effective := *r.model
	matched := matchOrchestratorModel(p.models, effective)
	shown := effective
	if matched != nil {
		shown = matched.Value
	}
	selected := 0
	if shown != "" {
		if idx := slices.Index(values, shown); idx >= 0 {
			selected = idx
		} else {
			values = append(values, shown)
			labels = append(labels, shown)
			selected = len(values) - 1
		}
	}
	c := l.Context()
	item(l, r.modelTitle, "", func() {
		choice(c, r.keyPrefix+"-model", r.modelTitle, labels, selected, p.agySet.working, func(i int) {
			picked := values[i]
			if picked == shown {
				return
			}
			*r.model = picked
			*r.effort = resolveDraftOrchestratorEffort(p.models, picked, *r.effort)
		})
	})
	return matched
}

func (p *Page) agyModelsAndGCPGroup(c *ui.Context) {
	s := &p.agySet
	widget.Group(c, locales.ClaudecfgAgyModelsGCPGroup(), "", func(l *widget.List) {
		field(l, "agy-custom-models", &s.customModels, locales.ClaudecfgAgyCustomModels(), "/path/to/models.json", s.working)
		field(l, "agy-gcp-project", &s.gcpProject, locales.ClaudecfgAgyGCPProject(), "my-project-id", s.working)
		field(l, "agy-gcp-location", &s.gcpLocation, locales.ClaudecfgAgyGCPLocation(), "us-central1", s.working)
	})
}

func (p *Page) agyProxyGroup(c *ui.Context, d coreapi.AgySettings) {
	s := &p.agySet
	passPlaceholder := locales.ClaudecfgAgyProxyPassUnset()
	if s.clearProxyPass && d.SandboxProxy.HasPassword {
		passPlaceholder = locales.ClaudecfgAgyProxyClearPassPending()
	} else if d.SandboxProxy.HasPassword {
		passPlaceholder = locales.ClaudecfgAgyProxyPassSet()
	}
	widget.Group(c, locales.ClaudecfgAgyProxyGroup(), "", func(l *widget.List) {
		field(l, "agy-proxy-http", &s.proxyHTTP, locales.ClaudecfgAgyProxyHTTP(), "http://127.0.0.1:7890", s.working)
		field(l, "agy-proxy-https", &s.proxyHTTPS, locales.ClaudecfgAgyProxyHTTPS(), "https://127.0.0.1:7890", s.working)
		field(l, "agy-proxy-no", &s.proxyNo, locales.ClaudecfgAgyProxyBypass(), "localhost,127.0.0.1", s.working)
		field(l, "agy-proxy-user", &s.proxyUser, locales.ClaudecfgAgyProxyUser(), locales.ClaudecfgAgyProxyOptional(), s.working)
		l.Custom(func() {
			ui.Column(c).Grow(1).MinWidth(0).Padding(4, 0).Children(func() {
				widget.FormField(c, locales.ClaudecfgAgyProxyPassword(), "", "", func() {
					widget.PasswordInput(c, "agy-proxy-pass", &s.proxyPass, &s.showProxyPass, locales.ClaudecfgAgyProxyPassword(), passPlaceholder, s.working)
					if s.proxyPass != "" && s.clearProxyPass {
						s.clearProxyPass = false
					}
				})
			})
		})
		if d.SandboxProxy.HasPassword {
			if s.clearProxyPass {
				item(l, locales.ClaudecfgAgyProxyClearPass(), locales.ClaudecfgAgyProxyClearPassPending(), func() {
					widget.SmallButton(c, locales.CommonCancel()).Disabled(s.working).OnClick(func() {
						s.clearProxyPass = false
					})
				})
			} else {
				item(l, locales.ClaudecfgAgyProxyClearPass(), "", func() {
					widget.SmallDangerButton(c, locales.CommonDelete()).Disabled(s.working).OnClick(func() {
						s.clearProxyPass = true
						s.proxyPass = ""
					})
				})
			}
		}
	})
}

func (p *Page) agyWorkspacesGroup(c *ui.Context) {
	s := &p.agySet
	widget.Group(c, locales.ClaudecfgAgyTrustedWorkspaces(), locales.ClaudecfgAgyTrustedWorkspacesFooter(), func(l *widget.List) {
		l.Custom(func() {
			area(c.Key("agy-workspaces"), &s.workspacesRaw, 3, 8).Disabled(s.working).FillWidth()
		})
	})
}
