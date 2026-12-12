package claudecfg

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// Subagent：工具的 Subagent 目录（工具描述的 files.agents）下每个 .md 是一个，前言写名称、什么时候用、模型、思考强度、工具，
// 正文是系统提示词。模型和常用工具两张表照工具描述；思考强度只在描述里有 subagent_effort 时显示。

type agentsState struct {
	list      []coreapi.Subagent
	load      loadState
	editing   *coreapi.Subagent // nil 是新建
	draft     agentDraft
	saving    bool
	problem   string // 保存没成功的原因
	leaving   bool
	delete    bool
	editScope *async.Scope // 当前编辑页的作用域
}

// agentDraft 是编辑页上的内容；tools 只在 allTools 为假时用。
type agentDraft struct {
	name, description, model, effort, prompt string
	allTools                                 bool
	builtins                                 []Option
	checked                                  map[string]bool
	others                                   string
}

var agentName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// agentModelList 在工具的固定选项后列出设备可用的具体模型。
func (p *Page) agentModelList() []Option {
	var out []Option
	for _, m := range p.harness().SubagentModels {
		out = append(out, Option{m.Value, func() string { return m.In(i18n.Locale()).Label }})
	}
	for _, m := range p.agentModels {
		out = append(out, Option{m.Value, fixed(m.Label)})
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

func (p *Page) agentModelLabel(model string) string {
	for _, m := range p.agentModelList() {
		if strings.EqualFold(m.Value, model) {
			return m.Label()
		}
	}
	return model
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

// tools 是要写进文件的工具：勾选的常用工具按固定顺序，再加“其他工具”里用逗号分开的；nil 是全部工具。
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

// missing 是保存前还差什么；不差时为空。
func (d agentDraft) missing() string {
	switch {
	case !agentName.MatchString(strings.TrimSpace(d.name)):
		return locales.ClaudecfgAgentNameInvalid()
	case strings.TrimSpace(d.description) == "":
		return locales.ClaudecfgAgentWhenMissing()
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
				p.agents.load.fail(p, locales.ClaudecfgAgentsLoadFailed(), err)
				return
			}
			p.agents.list = list
			p.agents.load.succeed()
		}
	})
}

func (p *Page) agentsPage(c *ui.Context) {
	a := &p.agents
	pageTitle(c, locales.ClaudecfgSubagents(), p.back, func() {
		widget.SmallPrimaryButton(c, locales.CommonNew()).Label(locales.ClaudecfgAgentNew()).OnClick(func() { p.openAgent(nil) })
	})
	body(c, "agents", func() {
		h := p.harness()
		footer := locales.ClaudecfgAgentsFooter(h.Files.Agents, h.Names.Short)
		widget.Group(c, locales.ClaudecfgAgentsCount(len(a.list)), footer, func(l *widget.List) {
			if a.load.render(l, locales.ClaudecfgAgentsLoadFailed(), p.reloadAgents) {
				return
			}
			if len(a.list) == 0 {
				emptyRow(l, locales.ClaudecfgAgentsEmpty(), locales.ClaudecfgAgentsEmptyHint())
			}
			for i := range a.list {
				ag := a.list[i]
				name := ag.Name
				if name == "" {
					name = ag.File
				}
				ui.Column(c.Key(ag.File)).Children(func() {
					entry(l, ag.File, name, clipLine(ag.Description, 90), p.agentModelLabel(ag.Model), true, func() { p.openAgent(&ag) })
				})
			}
		})
	})
}

func (p *Page) openAgent(a *coreapi.Subagent) {
	p.agents.editing, p.agents.draft, p.agents.problem, p.agents.saving = a, draftOfTools(a, p.agentToolList()), "", false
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
	a.saving, a.problem = true, ""
	p.async(func(ctx context.Context) func() {
		_, err := p.opts.Core.SaveAgent(ctx, original, draft)
		return func() {
			same := stay.Alive()
			if same {
				a.saving = false
			}
			if err != nil {
				if same {
					a.problem = err.Error()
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

func (p *Page) agentPage(c *ui.Context) {
	a := &p.agents
	d := &a.draft
	missing := d.missing()
	title := locales.ClaudecfgAgentNew()
	if a.editing != nil {
		title = locales.ClaudecfgAgentEdit()
	}
	pageTitle(c, title, p.leaveAgent, func() {
		if a.editing != nil {
			widget.SmallDangerButton(c, locales.CommonDelete()).Disabled(a.saving).OnClick(func() { a.delete = true })
		}
		label := locales.CommonSave()
		if a.saving {
			label = locales.ClaudecfgSaving()
		}
		widget.SmallPrimaryButton(c, label).Disabled(a.saving || missing != "").OnClick(p.saveAgent)
	})
	body(c, "agent", func() {
		widget.Group(c, locales.ClaudecfgName(), locales.ClaudecfgAgentNameFooter(), func(l *widget.List) {
			l.Block(func() {
				widget.LineInput(c.Key("name"), &d.name, 1).Placeholder("code-reviewer").Label(locales.ClaudecfgName()).Disabled(a.saving)
			})
		})
		widget.Group(c, locales.ClaudecfgAgentWhen(), locales.ClaudecfgAgentWhenFooter(), func(l *widget.List) {
			l.Block(func() {
				area(c.Key("description"), &d.description, 2, 6).Placeholder(locales.ClaudecfgAgentWhenPlaceholder()).Label(locales.ClaudecfgAgentWhen()).
					Disabled(a.saving).FillWidth()
			})
		})
		p.agentModelSection(c)
		if p.harness().Caps.SubagentTools {
			p.agentToolsSection(c)
		}
		widget.Group(c, locales.ClaudecfgAgentPrompt(), locales.ClaudecfgAgentPromptFooter(), func(l *widget.List) {
			l.Block(func() {
				area(c.Key("prompt"), &d.prompt, 8, 24).Placeholder(locales.ClaudecfgAgentPromptPlaceholder()).Label(locales.ClaudecfgAgentPrompt()).Disabled(a.saving).FillWidth()
			})
		})
		if a.problem != "" {
			problemText(c, a.problem).Padding(0, 32)
		} else if missing != "" && (d.name != "" || d.description != "") {
			muted(c, missing)
		}
		if a.editing != nil && len(a.editing.ExtraKeys) > 0 {
			muted(c, locales.ClaudecfgAgentExtraKeys(strings.Join(a.editing.ExtraKeys, locales.ClaudecfgListSeparator())))
		}
	})
	p.agentDialogs(c)
}

func agentDraftEqual(a, b agentDraft) bool {
	return a.name == b.name && a.description == b.description && a.model == b.model && a.effort == b.effort && a.prompt == b.prompt &&
		a.allTools == b.allTools && slices.Equal(a.tools(), b.tools())
}

func (p *Page) agentLevels(model string) []string {
	for _, m := range p.agentModels {
		if strings.EqualFold(m.Value, model) && m.EffortLevels != nil {
			return m.EffortLevels
		}
	}
	return p.harness().EffortMenu
}

// agentEfforts 在可选档位前加上“跟随会话”（省略 effort）。
func agentEfforts(levels []string) []Option {
	out := []Option{{"", locales.ClaudecfgAgentEffortFollow}}
	for _, v := range levels {
		out = append(out, Option{v, func() string { return EffortLabel(v) }})
	}
	return out
}

// agentModelSection 选模型和思考强度（工具描述里没有 subagent_effort 时只有模型）；文件里写的不在选项里时加在最后，原样保留。
func (p *Page) agentModelSection(c *ui.Context) {
	d := &p.agents.draft
	saving := p.agents.saving
	widget.Group(c, locales.ClaudecfgAgentModel(), locales.ClaudecfgAgentModelFooter(), func(l *widget.List) {
		item(l, locales.ClaudecfgAgentModel(), "", func() {
			// 模型别名不分大小写
			agentChoice(c, "model", locales.ClaudecfgAgentModel(), p.agentModelList(), d.model, strings.EqualFold, saving, func(model string) {
				if model != d.model && !slices.Contains(p.agentLevels(model), d.effort) {
					d.effort = ""
				}
				d.model = model
			})
		})
		if h := p.harness(); h.Caps.SubagentEffort {
			item(l, locales.ClaudecfgAgentEffort(), "", func() {
				agentChoice(c, "effort", locales.ClaudecfgAgentEffort(), agentEfforts(p.agentLevels(d.model)), d.effort, func(a, b string) bool { return a == b }, saving, func(v string) { d.effort = v })
			})
		}
	})
}

// agentChoice 是编辑页的一个下拉；value 不在 list 里时加在最后，显示原值。
func agentChoice(c *ui.Context, key, name string, list []Option, value string, same func(a, b string) bool, disabled bool, set func(string)) {
	values := []string{}
	labels := []string{}
	for _, m := range list {
		values, labels = append(values, m.Value), append(labels, m.Label())
	}
	selected := slices.IndexFunc(values, func(v string) bool { return same(v, value) })
	if selected < 0 {
		values, labels = append(values, value), append(labels, value)
		selected = len(values) - 1
	}
	choice(c, key, name, labels, selected, disabled, func(i int) { set(values[i]) })
}

func (p *Page) agentToolsSection(c *ui.Context) {
	d := &p.agents.draft
	saving := p.agents.saving
	footer := locales.ClaudecfgAgentToolsFooter()
	widget.Group(c, locales.ClaudecfgTools(), footer, func(l *widget.List) {
		l.SwitchRow("all-tools", locales.ClaudecfgAllTools(), locales.ClaudecfgAllToolsSummary(), &d.allTools, saving)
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
		item(l, locales.ClaudecfgOtherTools(), "", func() {
			widget.Input(c.Key("others"), &d.others).Placeholder("mcp__github__create_issue, …").Label(locales.ClaudecfgOtherTools()).Disabled(saving).Width(320)
		})
	})
}

func (p *Page) agentDialogs(c *ui.Context) {
	a := &p.agents
	if alert(c, &a.leaving, locales.ClaudecfgDiscardTitle(), "", widget.Destructive, locales.CommonCancel(), locales.ClaudecfgDiscard()) == 1 {
		p.back()
	}
	if a.editing == nil {
		return
	}
	file, name := a.editing.File, a.editing.Name
	if alert(c, &a.delete, locales.ClaudecfgAgentDeleteTitle(), locales.ClaudecfgAgentDeleteMessage(name), widget.Destructive,
		locales.CommonCancel(), locales.CommonDelete()) == 1 {
		stay := a.editScope
		a.saving = true
		p.async(func(ctx context.Context) func() {
			err := p.opts.Core.DeleteAgent(ctx, file)
			return func() {
				if stay.Alive() {
					a.saving = false
				}
				if err != nil {
					p.failed(locales.ClaudecfgDeleteFailed(), err)
					return
				}
				p.backScope(stay)
				p.reloadAgents()
			}
		})
	}
}
