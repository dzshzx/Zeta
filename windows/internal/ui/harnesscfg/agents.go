package harnesscfg

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Subagent：工具的 Subagent 目录（工具描述的 files.agents）下每个子代理定义文件（Antigravity 为 .md、Codex 为 .toml），
// 写名称、什么时候用、模型、思考强度、工具与系统提示词。模型和常用工具两张表照工具描述；思考强度只在描述里有 subagent_effort 时显示。

type agentsState struct {
	list      []coreapi.Subagent
	load      loadState
	editing   *coreapi.Subagent // nil 是新建
	draft     agentDraft
	saving    bool
	problem   error // 保存没成功的原因
	leaving   bool
	delete    bool
	editScope *async.Scope // 当前编辑页的作用域
}

type agentDraft struct {
	name, description, model, effort, prompt string
	allTools                                 bool
	builtins                                 []Option
	checked                                  map[string]bool
	others                                   string
}

var agentName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func (p *Page) agentModelList() []Option {
	var out []Option
	for _, m := range p.harness().SubagentModels {
		out = append(out, Option{m.Value, func() string { return m.In(i18n.Locale()).Label }})
	}
	for _, m := range p.agentModels {
		if !m.Fixed {
			out = append(out, Option{m.Value, fixed(m.Label)})
		}
	}
	return out
}

// agentToolList 是编辑页上逐个勾选的常用工具：工具描述的 tools 里 common 的那些，按表里的先后；别的（比如 MCP 工具
// mcp__服务器__工具）写进“其他工具”。
func (p *Page) agentToolList() []Option {
	var out []Option
	for _, t := range p.harness().Tools {
		if t.Common {
			out = append(out, Option{t.Name, func() string { return t.In(i18n.Locale()).Label }})
		}
	}
	return out
}

func isInToolList(list []Option, name string) bool {
	return slices.ContainsFunc(list, func(t Option) bool { return t.Value == name })
}

func draftOfTools(a *coreapi.Subagent, list []Option) agentDraft {
	d := agentDraft{allTools: true, builtins: list, checked: map[string]bool{}}
	if a == nil {
		return d
	}
	d.name, d.description, d.model, d.effort, d.prompt = a.Name, a.Description, a.Model, a.Effort, a.Prompt
	d.allTools = a.Tools == nil
	var others []string
	for _, t := range a.Tools {
		if isInToolList(list, t) {
			d.checked[t] = true
		} else {
			others = append(others, t)
		}
	}
	d.others = strings.Join(others, ", ")
	return d
}

func (d agentDraft) tools() []string {
	if d.allTools {
		return nil
	}
	out := []string{}
	for _, t := range d.builtins {
		if d.checked[t.Value] {
			out = append(out, t.Value)
		}
	}
	for _, t := range strings.FieldsFunc(d.others, func(r rune) bool { return r == ',' || r == '，' }) {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (d agentDraft) missing() string {
	switch {
	case !agentName.MatchString(strings.TrimSpace(d.name)):
		return locales.HarnesscfgAgentNameInvalid()
	case strings.TrimSpace(d.description) == "":
		return locales.HarnesscfgAgentWhenMissing()
	}
	return ""
}

func (p *Page) openAgents() {
	p.agents = agentsState{}
	p.agents.load.bind(p.topScope())
	p.reloadAgents()
}

func (p *Page) reloadAgents() {
	p.agents.load.goLoad(func(ctx context.Context) func() {
		list, err := p.opts.Core.Agents(ctx)
		return func() {
			if err != nil {
				p.agents.load.fail(p, locales.HarnesscfgAgentsLoadFailed, err)
				return
			}
			p.agents.list = list
			p.agents.load.succeed()
		}
	})
}

func (p *Page) agentsPage() {
	a := &p.agents
	p.toolHeader(locales.HarnesscfgSubagents(), p.back, func() {
		widget.SmallPrimaryButton(locales.CommonNew()).Label(locales.HarnesscfgAgentNew()).OnClick(viewstate.Action(func() { p.openAgent(nil) }))
	})
	widget.Body("agents", func() {
		h := p.harness()
		footer := locales.HarnesscfgAgentsFooter(h.Files.Agents, h.Names.Short)
		widget.Group(locales.HarnesscfgAgentsCount(len(a.list)), footer, func(l *widget.List) {
			if a.load.render(l, locales.HarnesscfgAgentsLoadFailed(), p.reloadAgents) {
				return
			}
			if len(a.list) == 0 {
				emptyRow(l, locales.HarnesscfgAgentsEmpty(), locales.HarnesscfgAgentsEmptyHint())
				return
			}
			for i := range a.list {
				ag := a.list[i]
				name := ag.Name
				if name == "" {
					name = ag.File
				}
				ui.Column().Key(ag.File).Children(func() {
					entry(l, ag.File, name, clipLine(ag.Description, 90), p.agentModel(ag.Model).Label, true, func() { p.openAgent(&ag) })
				})
			}
		})
	})
}

func (p *Page) openAgent(a *coreapi.Subagent) {
	p.agents.editing, p.agents.draft, p.agents.problem, p.agents.saving = a, draftOfTools(a, p.agentToolList()), nil, false
	p.agents.editScope = p.push(viewAgent)
}

func (p *Page) saveAgent() {
	a := &p.agents
	if a.saving {
		return
	}
	d := a.draft
	draft := coreapi.SubagentDraft{Name: strings.TrimSpace(d.name), Description: strings.TrimSpace(d.description), Model: d.model, Effort: strings.TrimSpace(d.effort), Tools: d.tools(), Prompt: d.prompt}
	original := a.editing
	stay := a.editScope
	a.saving, a.problem = true, nil
	p.async(func(ctx context.Context) func() {
		_, err := p.opts.Core.SaveAgent(ctx, original, draft)
		return func() {
			same := stay.Alive()
			if same {
				a.saving = false
			}
			if err != nil {
				if same {
					a.problem = err
				}
				return
			}
			p.backScope(stay)
			p.reloadAgents()
		}
	})
}

func (p *Page) leaveAgent() {
	a := &p.agents
	d := &a.draft
	dirty := a.editing == nil || !agentDraftEqual(*d, draftOfTools(a.editing, d.builtins))
	if dirty && (a.editing != nil || d.name != "" || d.description != "" || d.prompt != "") {
		a.leaving = true
		return
	}
	p.back()
}

func (p *Page) agentPage() {
	a := &p.agents
	d := &a.draft

	title := locales.HarnesscfgAgentNew()
	if a.editing != nil {
		title = locales.HarnesscfgAgentEdit()
	}
	widget.HeaderCrumbWith(locales.HarnesscfgSubagents(), title, p.leaveAgent, func() {
		label := locales.CommonSave()
		if a.saving {
			label = locales.HarnesscfgSaving()
		}
		widget.SmallPrimaryButton(label).Disabled(viewstate.Bind(func() bool { return a.saving || d.missing() != "" })).OnClick(viewstate.Action(p.saveAgent))
	})
	widget.Body("agent", func() {
		widget.Group(locales.HarnesscfgName(), locales.HarnesscfgAgentNameFooter(), func(l *widget.List) {
			l.Block(func() {
				widget.LineInput(&d.name, 1, "code-reviewer").Key("name").Label(locales.HarnesscfgName()).Disabled(a.saving)
			})
		})
		widget.Group(locales.HarnesscfgAgentWhen(), locales.HarnesscfgAgentWhenFooter(), func(l *widget.List) {
			l.Block(func() {
				area(&d.description, 2, 6).Placeholder(locales.HarnesscfgAgentWhenPlaceholder()).Label(locales.HarnesscfgAgentWhen()).
					Disabled(a.saving).Style(s.Width(s.Fill))
			})
		})
		p.agentModelSection()
		if p.harness().Caps.SubagentTools {
			p.agentToolsSection()
		}
		widget.Group(locales.HarnesscfgAgentPrompt(), locales.HarnesscfgAgentPromptFooter(), func(l *widget.List) {
			l.Block(func() {
				area(&d.prompt, 8, 24).Placeholder(locales.HarnesscfgAgentPromptPlaceholder()).Label(locales.HarnesscfgAgentPrompt()).Disabled(a.saving).Style(s.Width(s.Fill))
			})
		})
		if a.problem != nil {
			problemText(a.problem).Style(s.Padding(0, 32))
		} else {
			ui.DynamicOn(viewstate.Bind(func() string {
				if d.name != "" || d.description != "" {
					return d.missing()
				}
				return ""
			}), func(missing string) {
				if missing != "" {
					muted(missing)
				}
			})
		}
		if a.editing != nil && len(a.editing.ExtraKeys) > 0 {
			muted(locales.HarnesscfgAgentExtraKeys(strings.Join(a.editing.ExtraKeys, locales.HarnesscfgListSeparator())))
		}
		if a.editing != nil {
			widget.Group("", "", func(l *widget.List) {
				item(l, locales.HarnesscfgAgentDeleteTitle(), locales.HarnesscfgAgentDeleteMessage(a.editing.Name), func() {
					widget.SmallDangerButton(locales.CommonDelete()).Disabled(a.saving).OnClick(viewstate.Action(func() { a.delete = true }))
				})
			})
		}
	})
	p.agentDialogs()
}

func agentDraftEqual(a, b agentDraft) bool {
	return a.name == b.name && a.description == b.description && a.model == b.model && a.effort == b.effort && a.prompt == b.prompt &&
		a.allTools == b.allTools && slices.Equal(a.tools(), b.tools())
}

// 具体 ID 精确匹配，只有工具的固定别名忽略大小写。
func (p *Page) agentModel(model string) cfg.AgentModel {
	for _, m := range p.agentModels {
		if !m.Fixed && m.Value == model {
			if m.EffortLevels == nil {
				m.EffortLevels = p.harness().EffortMenu
			}
			return m
		}
	}
	h := p.harness()
	result := cfg.AgentModel{Value: model, Label: model, EffortLevels: h.EffortMenu}
	for _, opt := range h.SubagentModels {
		if strings.EqualFold(opt.Value, model) {
			result.Value, result.Label = opt.Value, opt.In(i18n.Locale()).Label
			break
		}
	}
	for _, m := range p.agentModels {
		if m.Fixed && m.Value == result.Value {
			result.EffortLevels = m.EffortLevels
			break
		}
	}
	return result
}

func agentEfforts(levels []string) []Option {
	out := []Option{{"", locales.HarnesscfgAgentEffortFollow}}
	for _, v := range levels {
		out = append(out, Option{v, func() string { return EffortLabel(v) }})
	}
	return out
}

func (p *Page) agentModelSection() {
	d := &p.agents.draft
	saving := p.agents.saving
	widget.Group(locales.HarnesscfgAgentModel(), locales.HarnesscfgAgentModelFooter(), func(l *widget.List) {
		current := p.agentModel(d.model)
		agentChoice(l, "model", locales.HarnesscfgAgentModel(), p.agentModelList(), current.Value, saving, func(model string) {
			next := p.agentModel(model)
			if model != d.model && !slices.Contains(next.EffortLevels, d.effort) {
				d.effort = next.DefaultEffort
			}
			d.model = model
		})
		if p.harness().Caps.SubagentEffort {
			levels := agentEfforts(current.EffortLevels)
			agentChoice(l, "effort", locales.HarnesscfgAgentEffort(), levels, d.effort, saving, func(v string) { d.effort = v })
		}
	})
}

func agentChoice(l *widget.List, key, name string, list []Option, value string, disabled bool, set func(string)) {
	values, labels := make([]string, len(list)), make([]string, len(list))
	for i, m := range list {
		values[i], labels[i] = m.Value, m.Label()
	}
	valueChoice(l, key, name, values, labels, value, disabled, set)
}

func (p *Page) agentToolsSection() {
	d := &p.agents.draft
	saving := p.agents.saving
	footer := locales.HarnesscfgAgentToolsFooter()
	widget.Group(locales.HarnesscfgTools(), footer, func(l *widget.List) {
		l.SwitchRow("all-tools", locales.HarnesscfgAllTools(), locales.HarnesscfgAllToolsSummary(), &d.allTools, saving)
		if d.allTools {
			return
		}
		for _, tool := range d.builtins {
			on := d.checked[tool.Value]
			var onClick func()
			if !saving {
				onClick = func() { d.checked[tool.Value] = !on }
			}
			l.CheckRow("tool-"+tool.Value, tool.Label(), tool.Value, on, onClick).Role(ui.RoleCheckBox).Checked(on)
		}
		item(l, locales.HarnesscfgOtherTools(), "", func() {
			widget.Input(&d.others).Placeholder("mcp__github__create_issue, …").Key("others").Label(locales.HarnesscfgOtherTools()).Disabled(saving).Style(s.Width(320))
		})
	})
}

func (p *Page) agentDialogs() {
	a := &p.agents
	widget.Confirm(&a.leaving, locales.HarnesscfgDiscardTitle(), "",
		widget.Action{Label: locales.HarnesscfgDiscard(), Style: widget.Destructive, Run: func() {
			p.back()
		}})

	if a.editing == nil {
		return
	}
	file, name := a.editing.File, a.editing.Name
	widget.Confirm(&a.delete, locales.HarnesscfgAgentDeleteTitle(), locales.HarnesscfgAgentDeleteMessage(name),
		widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
			stay := a.editScope
			a.saving = true
			p.async(func(ctx context.Context) func() {
				err := p.opts.Core.DeleteAgent(ctx, file)
				return func() {
					if stay.Alive() {
						a.saving = false
					}
					if err != nil {
						p.failed(locales.HarnesscfgDeleteFailed, err)
						return
					}
					p.backScope(stay)
					p.reloadAgents()
				}
			})
		}})
}
