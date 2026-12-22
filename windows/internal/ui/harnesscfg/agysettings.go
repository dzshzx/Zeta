package harnesscfg

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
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
				p.agySet.load.fail(p, locales.HarnesscfgAgySettingsLoadFailed, err)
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

func envLines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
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
		s.plannerModel != cmp.Or(base.Orchestrator.PlannerModel, base.Orchestrator.Planner) ||
		s.plannerEffort != base.Orchestrator.PlannerEffort ||
		s.executorModel != cmp.Or(base.Orchestrator.ExecutorModel, base.Orchestrator.Executor) ||
		s.executorEffort != base.Orchestrator.ExecutorEffort ||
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
	return !sameEnvLines(s.workspacesRaw, base.TrustedWorkspaces)
}

func (p *Page) agySettingsDraft() coreapi.AgySettingsDraft {
	s := &p.agySet
	return coreapi.AgySettingsDraft{
		EnableTerminalSandbox:   s.enableTerminalSandbox,
		AllowNonWorkspaceAccess: s.allowNonWorkspaceAccess,
		ArtifactReviewPolicy:    s.artifactReviewPolicy,
		UseG1Credits:            s.useG1Credits,
		Orchestrator: coreapi.AgyOrchestratorDraft{
			PlannerModel:   s.plannerModel,
			PlannerEffort:  s.plannerEffort,
			ExecutorModel:  s.executorModel,
			ExecutorEffort: s.executorEffort,
		},
		SandboxProxy: coreapi.AgySandboxProxyDraft{
			HTTP:          s.proxyHTTP,
			HTTPS:         s.proxyHTTPS,
			NoProxy:       s.proxyNo,
			Username:      s.proxyUser,
			Password:      s.proxyPass,
			ClearPassword: s.clearProxyPass,
		},
		TrustedWorkspaces:  envLines(s.workspacesRaw),
		CustomModelsConfig: s.customModels,
		GCP:                coreapi.AgyGCP{Project: s.gcpProject, Location: s.gcpLocation},
	}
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
	if s.data == nil || s.working || !p.agySettingsDirty() {
		return
	}
	base, draft := *s.data, p.agySettingsDraft()
	s.working = true
	inView, reportErr := s.load.replace(p)
	p.async(func(ctx context.Context) func() {
		d, err := p.opts.Core.SaveAgySettings(ctx, base, draft)
		return func() {
			if !inView() {
				if err != nil && reportErr() {
					p.failed(locales.HarnesscfgChangeFailed, err)
				}
				return
			}
			p.agySet.working = false
			if err != nil {
				p.failed(locales.HarnesscfgChangeFailed, err)
				return
			}
			p.applyAgySettingsData(d)
		}
	})
}

func (p *Page) agySettingsPage() {
	s := &p.agySet
	widget.HeaderWith(locales.HarnesscfgAgySettings(), p.leaveAgySettings, func() {
		widget.SmallPrimaryButton(locales.CommonSave()).Disabled(viewstate.Bind(func() bool { return !p.agySettingsDirty() || s.working })).OnClick(viewstate.Action(p.saveAgySettings))
	})
	widget.Body("agy-settings", func() {
		if s.data == nil {
			widget.Group("", "", func(l *widget.List) {
				s.load.render(l, locales.HarnesscfgAgySettingsLoadFailed(), p.reloadAgySettings)
			})
			return
		}
		p.agyPolicyGroup()
		p.agyOrchestratorGroup()
		p.agyModelsAndGCPGroup()
		p.agyProxyGroup(*s.data)
		p.agyWorkspacesGroup()
	})
	widget.Confirm(&s.leaving, locales.HarnesscfgDiscardTitle(), "",
		widget.Action{Label: locales.HarnesscfgDiscard(), Style: widget.Destructive, Run: func() {
			s.working = false
			p.back()
		}})
}

func (p *Page) agyPolicyGroup() {
	s := &p.agySet
	widget.Group(locales.HarnesscfgAgyPolicyGroup(), "", func(l *widget.List) {
		l.SwitchRow("agy-sandbox", locales.HarnesscfgSandbox(), locales.HarnesscfgAgySandboxSummary(), &s.enableTerminalSandbox, s.working)
		l.SwitchRow("agy-non-ws", locales.HarnesscfgAgyNonWorkspace(), "", &s.allowNonWorkspaceAccess, s.working)
		values, labels := optionChoices(p.harness().ArtifactReviewPolicies, locales.ComposerDefault())
		valueChoice(l, "agy-art-rev", locales.HarnesscfgAgyArtifactReview(), values, labels, s.artifactReviewPolicy, s.working, func(v string) {
			s.artifactReviewPolicy = v
		})
		l.SwitchRow("agy-g1", locales.HarnesscfgAgyUseG1Credits(), "", &s.useG1Credits, s.working)
	})
}

type orchestratorRole struct {
	keyPrefix, modelTitle, effortTitle string
	model, effort                      *string
}

func (p *Page) agyOrchestratorGroup() {
	s := &p.agySet
	widget.Group(locales.HarnesscfgAgyOrchestratorGroup(), locales.HarnesscfgAgyOrchestratorFooter(), func(l *widget.List) {
		p.agyOrchestratorRoleRows(l, orchestratorRole{
			keyPrefix: "agy-orch-planner", modelTitle: locales.HarnesscfgAgyPlanner(), effortTitle: locales.HarnesscfgAgyPlannerEffort(),
			model: &s.plannerModel, effort: &s.plannerEffort,
		})
		p.agyOrchestratorRoleRows(l, orchestratorRole{
			keyPrefix: "agy-orch-executor", modelTitle: locales.HarnesscfgAgyExecutor(), effortTitle: locales.HarnesscfgAgyExecutorEffort(),
			model: &s.executorModel, effort: &s.executorEffort,
		})
	})
}

func (p *Page) agyOrchestratorRoleRows(l *widget.List, r orchestratorRole) {
	matched := p.agyOrchestratorModelRow(l, r)
	if matched == nil || len(matched.EffortLevels) == 0 {
		return
	}
	effortChoiceRow(l, r.keyPrefix+"-effort", r.effortTitle, matched.EffortLevels, *r.effort, "", p.agySet.working, func(level string) {
		*r.effort = level
	})
}

func (p *Page) agyOrchestratorModelRow(l *widget.List, r orchestratorRole) *cfg.OrchestratorModel {
	values := make([]string, 0, len(p.orchModels)+1)
	labels := make([]string, 0, len(p.orchModels)+1)
	values = append(values, "")
	labels = append(labels, locales.HarnesscfgAgyOrchestratorFollowDefault())
	for _, m := range p.orchModels {
		values = append(values, m.Value)
		labels = append(labels, m.Label)
	}
	effective := *r.model
	matched := cfg.MatchOrchestratorModel(p.orchModels, effective)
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

	l.SelectRow(r.keyPrefix+"-model", widget.Row{Title: r.modelTitle}, labels, selected, p.agySet.working, func(i int) {
		picked := values[i]
		if picked == shown {
			return
		}
		*r.model = picked
		*r.effort = cfg.ResolveOrchestratorEffort(p.orchModels, picked, *r.effort)
	})
	return matched
}

func (p *Page) agyModelsAndGCPGroup() {
	s := &p.agySet
	widget.Group(locales.HarnesscfgAgyModelsGCPGroup(), "", func(l *widget.List) {
		l.InputRow("agy-custom-models", &s.customModels, locales.HarnesscfgAgyCustomModels(), "/path/to/models.json", "").Disabled(s.working)
		l.InputRow("agy-gcp-project", &s.gcpProject, locales.HarnesscfgAgyGCPProject(), "my-project-id", "").Disabled(s.working)
		l.InputRow("agy-gcp-location", &s.gcpLocation, locales.HarnesscfgAgyGCPLocation(), "us-central1", "").Disabled(s.working)
	})
}

func (p *Page) agyProxyGroup(d coreapi.AgySettings) {
	s := &p.agySet
	passPlaceholder := locales.HarnesscfgAgyProxyPassUnset()
	if s.clearProxyPass && d.SandboxProxy.HasPassword {
		passPlaceholder = locales.HarnesscfgAgyProxyClearPassPending()
	} else if d.SandboxProxy.HasPassword {
		passPlaceholder = locales.HarnesscfgAgyProxyPassSet()
	}
	widget.Group(locales.HarnesscfgAgyProxyGroup(), "", func(l *widget.List) {
		l.InputRow("agy-proxy-http", &s.proxyHTTP, locales.HarnesscfgAgyProxyHTTP(), "http://127.0.0.1:7890", "").Disabled(s.working)
		l.InputRow("agy-proxy-https", &s.proxyHTTPS, locales.HarnesscfgAgyProxyHTTPS(), "https://127.0.0.1:7890", "").Disabled(s.working)
		l.InputRow("agy-proxy-no", &s.proxyNo, locales.HarnesscfgAgyProxyBypass(), "localhost,127.0.0.1", "").Disabled(s.working)
		l.InputRow("agy-proxy-user", &s.proxyUser, locales.HarnesscfgAgyProxyUser(), locales.HarnesscfgAgyProxyOptional(), "").Disabled(s.working)
		l.Block(func() {
			widget.PasswordField("agy-proxy-pass", &s.proxyPass, &s.showProxyPass, locales.HarnesscfgAgyProxyPassword(), passPlaceholder, "", s.working).OnChange(viewstate.Action(func() {
				if s.proxyPass != "" {
					s.clearProxyPass = false
				}
			}))
		})
		if d.SandboxProxy.HasPassword {
			if s.clearProxyPass {
				item(l, locales.HarnesscfgAgyProxyClearPass(), locales.HarnesscfgAgyProxyClearPassPending(), func() {
					widget.SmallButton(locales.CommonCancel()).Disabled(s.working).OnClick(viewstate.Action(func() {
						s.clearProxyPass = false
					}))
				})
			} else {
				item(l, locales.HarnesscfgAgyProxyClearPass(), "", func() {
					widget.SmallDangerButton(locales.CommonDelete()).Disabled(s.working).OnClick(viewstate.Action(func() {
						s.clearProxyPass = true
						s.proxyPass = ""
					}))
				})
			}
		}
	})
}

func (p *Page) agyWorkspacesGroup() {
	s := &p.agySet
	widget.Group(locales.HarnesscfgAgyTrustedWorkspaces(), locales.HarnesscfgAgyTrustedWorkspacesFooter(), func(l *widget.List) {
		l.Block(func() {
			area(&s.workspacesRaw, 3, 8).Disabled(s.working).Style(style.Width(style.Fill))
		})
	})
}
