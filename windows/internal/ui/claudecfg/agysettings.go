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
	data          *coreapi.AgySettings
	round         uint64 // 最近一次读或改设置的流水号
	working       bool
	proxyHTTP     string
	proxyHTTPS    string
	proxyNo       string
	proxyUser     string
	proxyPass     string
	showProxyPass bool
	customModels  string
	gcpProject    string
	gcpLocation   string
	workspacesRaw string
}

var (
	agyArtifactPols  = []string{"", "asks-for-review", "agent-decides", "always-proceed"}
	agyQueuePolicies = []string{"", "queue", "send-immediately"}
)

func (p *Page) openAgySettings() {
	p.agySet = agySettingsState{}
	p.reloadAgySettings()
}

func (p *Page) reloadAgySettings() {
	current := p.latest(&p.agySet.round)
	p.async(func(ctx context.Context) func() {
		d, err := p.opts.Core.AgySettings(ctx)
		return func() {
			if !current() {
				return
			}
			if err != nil {
				p.failed(locales.ClaudecfgAgySettingsLoadFailed(), err)
				return
			}
			p.applyAgySettingsData(d)
		}
	})
}

func (p *Page) applyAgySettingsData(d coreapi.AgySettings) {
	s := &p.agySet
	s.data = &d
	s.proxyHTTP = d.SandboxProxy.HTTP
	s.proxyHTTPS = d.SandboxProxy.HTTPS
	s.proxyNo = d.SandboxProxy.NoProxy
	s.proxyUser = d.SandboxProxy.Username
	s.proxyPass = ""
	s.showProxyPass = false
	s.customModels = d.CustomModelsConfig
	s.gcpProject = d.GCP.Project
	s.gcpLocation = d.GCP.Location
	s.workspacesRaw = strings.Join(d.TrustedWorkspaces, "\n")
}

func (p *Page) patchAgySettings(patch coreapi.AgySettingsPatch) {
	if p.agySet.working {
		return
	}
	p.agySet.working = true
	current := p.latest(&p.agySet.round)
	p.async(func(ctx context.Context) func() {
		d, err := p.opts.Core.UpdateAgySettings(ctx, patch)
		return func() {
			if !current() {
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
	pageTitle(c, locales.ClaudecfgAgySettings(), p.back, func() {
		widget.SmallPrimaryButton(c, locales.CommonSave()).Disabled(s.data == nil || s.working).OnClick(p.saveAgySettingsFields)
	})
	body(c, "agy-settings", func() {
		if s.data == nil {
			widget.Group(c, "", "", func(l *widget.List) { loadingRow(l, locales.CommonLoading()) })
			return
		}
		p.agyPolicyGroup(c, *s.data)
		p.agyOrchestratorGroup(c, *s.data)
		p.agyModelsAndGCPGroup(c)
		p.agyProxyGroup(c, *s.data)
		p.agyWorkspacesGroup(c)
	})
}

func (p *Page) agyPolicyGroup(c *ui.Context, d coreapi.AgySettings) {
	widget.Group(c, locales.ClaudecfgAgyPolicyGroup(), "", func(l *widget.List) {
		p.agySwitch(c, l, "agy-sandbox", locales.ClaudecfgSandbox(), d.EnableTerminalSandbox,
			func(on bool) coreapi.AgySettingsPatch { return coreapi.AgySettingsPatch{EnableTerminalSandbox: &on} })
		p.agySwitch(c, l, "agy-non-ws", locales.ClaudecfgAgyNonWorkspace(), d.AllowNonWorkspaceAccess,
			func(on bool) coreapi.AgySettingsPatch { return coreapi.AgySettingsPatch{AllowNonWorkspaceAccess: &on} })
		p.agyChoice(c, l, "agy-art-rev", locales.ClaudecfgAgyArtifactReview(), agyArtifactPols, d.ArtifactReviewPolicy,
			func(v string) coreapi.AgySettingsPatch { return coreapi.AgySettingsPatch{ArtifactReviewPolicy: &v} })
		p.agySwitch(c, l, "agy-g1", locales.ClaudecfgAgyUseG1Credits(), d.UseG1Credits,
			func(on bool) coreapi.AgySettingsPatch { return coreapi.AgySettingsPatch{UseG1Credits: &on} })
		p.agyChoice(c, l, "agy-queued", locales.ClaudecfgAgyQueuedMessages(), agyQueuePolicies, d.QueuedMessages,
			func(v string) coreapi.AgySettingsPatch { return coreapi.AgySettingsPatch{QueuedMessages: &v} })
	})
}

// agyChoice 是一行取值为 values 的下拉设置；values[0] 为空串，显示成「默认」，未知值原样显示不静默回退。
func (p *Page) agyChoice(c *ui.Context, l *widget.List, key, title string, values []string, cur string, patch func(string) coreapi.AgySettingsPatch) {
	item(l, title, "", func() {
		labels := append([]string{locales.ComposerDefault()}, values[1:]...)
		idx := slices.Index(values, cur)
		shown := cur
		if idx >= 0 {
			shown = labels[idx]
		}
		widget.SelectMenuWithValue(c, key, title, shown, labels, idx, p.agySet.working, func(i int) {
			p.patchAgySettings(patch(values[i]))
		})
	})
}

// agySwitch 是一行开关设置。
func (p *Page) agySwitch(c *ui.Context, l *widget.List, key, title string, cur bool, patch func(bool) coreapi.AgySettingsPatch) {
	item(l, title, "", func() {
		on := cur
		if widget.Switch(c.Key(key), &on).Disabled(p.agySet.working).Changed() {
			p.patchAgySettings(patch(on))
		}
	})
}

type orchestratorRole struct {
	keyPrefix, modelTitle, effortTitle string
	raw, resolvedModel, resolvedEffort string
	makePatch                          func(model string, effort *string) coreapi.AgyOrchestratorPatch
}

func (p *Page) agyOrchestratorGroup(c *ui.Context, d coreapi.AgySettings) {
	o := d.Orchestrator
	widget.Group(c, locales.ClaudecfgAgyOrchestratorGroup(), locales.ClaudecfgAgyOrchestratorFooter(), func(l *widget.List) {
		p.agyOrchestratorRoleRows(l, orchestratorRole{
			keyPrefix: "agy-orch-planner", modelTitle: locales.ClaudecfgAgyPlanner(), effortTitle: locales.ClaudecfgAgyPlannerEffort(),
			raw: o.Planner, resolvedModel: o.PlannerModel, resolvedEffort: o.PlannerEffort,
			makePatch: func(m string, e *string) coreapi.AgyOrchestratorPatch {
				return coreapi.AgyOrchestratorPatch{PlannerModel: &m, PlannerEffort: e}
			},
		})
		p.agyOrchestratorRoleRows(l, orchestratorRole{
			keyPrefix: "agy-orch-executor", modelTitle: locales.ClaudecfgAgyExecutor(), effortTitle: locales.ClaudecfgAgyExecutorEffort(),
			raw: o.Executor, resolvedModel: o.ExecutorModel, resolvedEffort: o.ExecutorEffort,
			makePatch: func(m string, e *string) coreapi.AgyOrchestratorPatch {
				return coreapi.AgyOrchestratorPatch{ExecutorModel: &m, ExecutorEffort: e}
			},
		})
	})
}

func (p *Page) agyOrchestratorRoleRows(l *widget.List, r orchestratorRole) {
	matched := p.agyOrchestratorModelRow(l, r)
	if matched == nil || len(matched.EffortLevels) == 0 {
		return
	}
	effortChoiceRow(l, r.keyPrefix+"-effort", r.effortTitle, matched.EffortLevels, r.resolvedEffort, p.agySet.working, func(level string) {
		patch := r.makePatch(matched.Value, &level)
		p.patchAgySettings(coreapi.AgySettingsPatch{Orchestrator: &patch})
	})
}

func (p *Page) agyOrchestratorModelRow(l *widget.List, r orchestratorRole) *Model {
	values := []string{""}
	labels := []string{locales.ClaudecfgAgyOrchestratorFollowDefault()}
	var matched *Model
	for i := range p.models {
		m := p.models[i]
		if chat.IsOrchestratorModel(m.Value) {
			continue
		}
		values = append(values, m.Value)
		labels = append(labels, m.Label)
		if m.Value == r.resolvedModel {
			matched = &p.models[i]
		}
	}
	effective := cmp.Or(r.resolvedModel, r.raw)
	selected := 0
	if effective != "" {
		if idx := slices.Index(values, effective); idx >= 0 {
			selected = idx
		} else {
			values = append(values, effective)
			labels = append(labels, effective)
			selected = len(values) - 1
		}
	}
	c := l.Context()
	item(l, r.modelTitle, "", func() {
		choice(c, r.keyPrefix+"-model", r.modelTitle, labels, selected, p.agySet.working, func(i int) {
			patch := r.makePatch(values[i], nil)
			p.patchAgySettings(coreapi.AgySettingsPatch{Orchestrator: &patch})
		})
	})
	return matched
}

func (p *Page) agyModelsAndGCPGroup(c *ui.Context) {
	s := &p.agySet
	widget.Group(c, locales.ClaudecfgAgyModelsGCPGroup(), "", func(l *widget.List) {
		field(l, "agy-custom-models", &s.customModels, locales.ClaudecfgAgyCustomModels(), "/path/to/models.json", s.working)
		field(l, "agy-gcp-project", &s.gcpProject, "GCP Project", "gcp.project", s.working)
		field(l, "agy-gcp-location", &s.gcpLocation, "GCP Location", "us-central1", s.working)
	})
}

func (p *Page) agyProxyGroup(c *ui.Context, d coreapi.AgySettings) {
	s := &p.agySet
	passPlaceholder := locales.ClaudecfgAgyProxyPassUnset()
	if d.SandboxProxy.HasPassword {
		passPlaceholder = locales.ClaudecfgAgyProxyPassSet()
	}
	widget.Group(c, locales.ClaudecfgAgyProxyGroup(), "", func(l *widget.List) {
		field(l, "agy-proxy-http", &s.proxyHTTP, "HTTP Proxy", "http://127.0.0.1:7890", s.working)
		field(l, "agy-proxy-https", &s.proxyHTTPS, "HTTPS Proxy", "https://127.0.0.1:7890", s.working)
		field(l, "agy-proxy-no", &s.proxyNo, "No Proxy", "localhost,127.0.0.1", s.working)
		field(l, "agy-proxy-user", &s.proxyUser, "Username", "username", s.working)
		l.Custom(func() {
			ui.Column(c).Grow(1).MinWidth(0).Padding(4, 0).Children(func() {
				widget.FormField(c, "Password", "", "", func() {
					widget.PasswordInput(c, "agy-proxy-pass", &s.proxyPass, &s.showProxyPass, "Password", passPlaceholder, s.working)
				})
			})
		})
		if d.SandboxProxy.HasPassword {
			item(l, locales.ClaudecfgAgyProxyClearPass(), "", func() {
				widget.SmallDangerButton(c, locales.CommonDelete()).Disabled(s.working).OnClick(func() {
					p.patchAgySettings(coreapi.AgySettingsPatch{
						SandboxProxy: &coreapi.AgySandboxProxyPatch{ClearPassword: true},
					})
				})
			})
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

func (p *Page) saveAgySettingsFields() {
	s := &p.agySet
	ws := envLines(s.workspacesRaw)
	proxy := &coreapi.AgySandboxProxyPatch{
		HTTP:     &s.proxyHTTP,
		HTTPS:    &s.proxyHTTPS,
		NoProxy:  &s.proxyNo,
		Username: &s.proxyUser,
	}
	if s.proxyPass != "" {
		pass := s.proxyPass
		proxy.Password = &pass
	}
	p.patchAgySettings(coreapi.AgySettingsPatch{
		SandboxProxy:       proxy,
		TrustedWorkspaces:  &ws,
		CustomModelsConfig: &s.customModels,
		GCP:                &coreapi.AgyGCP{Project: s.gcpProject, Location: s.gcpLocation},
	})
}
