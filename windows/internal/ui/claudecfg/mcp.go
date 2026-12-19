package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MCP 服务器：配置里的每个服务器和它的状态（claude mcp list 的健康检查），新加的放进用户配置（所有项目可用）。
// 密钥只说有没有，不显示；Token 只在改的时候输入。

type mcpState struct {
	servers   []coreapi.McpServer
	load      loadState
	status    *coreapi.McpStatus
	checking  bool
	statusErr string
	checkSlot *async.Slot

	budget        *coreapi.McpToolBudget
	budgetLoading bool
	budgetSlot    *async.Slot

	adding bool
	form   serverForm

	detail      coreapi.McpServer // 详情页的那个
	detailScope *async.Scope      // 详情页这一轮打开的作用域
	tools       []coreapi.McpTool
	toolsRead   uint64
	toolsBusy   bool
	toolsErr    string
	toolsSlot   *async.Slot
	tokenOpen   bool
	token       string
	showToken   bool
	removing    bool
	working     bool
}

type serverForm struct {
	typ, name, url, token, command, args, env string
	showToken                                 bool
	problem                                   string
	working                                   bool
}

var serverTypes = []Option{{"http", fixed("HTTP")}, {"sse", fixed("SSE")}, {"stdio", locales.ClaudecfgMcpTypeCommand}}

func typeName(t string) string {
	for _, st := range serverTypes {
		if st.Value == t {
			return st.Label()
		}
	}
	if t == "ws" {
		return "WebSocket"
	}
	return t
}

func scopeLabel(scope string) string {
	switch scope {
	case "user":
		return locales.ClaudecfgMcpScopeUser()
	case "local":
		return locales.ClaudecfgMcpScopeLocal()
	case "project":
		return locales.ClaudecfgMcpScopeProject()
	}
	return scope
}

func stateLabel(st *coreapi.McpState) string {
	if st == nil {
		return locales.ClaudecfgMcpStateChecking()
	}
	switch st.State {
	case "connected":
		return locales.ClaudecfgMcpStateConnected()
	case "partial":
		return locales.ClaudecfgMcpStatePartial()
	case "failed":
		return locales.ClaudecfgMcpStateFailed()
	case "auth":
		return locales.ClaudecfgMcpStateAuth()
	case "pending":
		return locales.ClaudecfgMcpStatePending()
	case "rejected":
		return locales.ClaudecfgMcpStateRejected()
	case "disabled":
		return locales.ClaudecfgMcpStateDisabled()
	case "unconfigured":
		return locales.ClaudecfgNotConfigured()
	case "shadowed":
		return locales.ClaudecfgMcpStateShadowed()
	}
	return locales.ClaudecfgMcpStateUnknown()
}

func stateTone(st *coreapi.McpState) widget.StatusTone {
	if st == nil {
		return widget.StatusRunning
	}
	switch st.State {
	case "connected":
		return widget.StatusSuccess
	case "partial", "auth":
		return widget.StatusWarning
	case "failed", "rejected":
		return widget.StatusError
	case "pending":
		return widget.StatusRunning
	case "disabled":
		return widget.StatusDisabled
	}
	return widget.StatusNeutral
}

// stateOf 是列表和详情里显示的状态：核心已在配置层确定终态（如 shadowed）时直接采用，否则看健康检查的结果。
func (m *mcpState) stateOf(s coreapi.McpServer) *coreapi.McpState {
	if s.State != nil {
		st := *s.State
		return &st
	}
	if m.status != nil {
		if st, ok := m.status.Servers[s.Key()]; ok {
			return &st
		}
	}
	if m.statusErr != "" || m.status != nil {
		return &coreapi.McpState{State: "unknown"}
	}
	return nil
}

func (p *Page) openMcp() {
	sc := p.topScope()
	p.mcp = mcpState{checkSlot: sc.Slot(), budgetSlot: sc.Slot()}
	p.mcp.load.bind(sc)
	p.reloadMcp(true)
}

func (p *Page) reloadMcp(check bool) {
	p.mcp.load.goLoad(func(ctx context.Context) func() {
		list, err := p.opts.Core.McpServers(ctx, p.opts.Cwd)
		return func() {
			if err != nil {
				p.mcp.load.fail(p, locales.ClaudecfgMcpLoadFailed(), err)
				return
			}
			p.mcp.servers = list
			p.mcp.load.succeed()
			p.loadBudget(false)
			if check {
				p.checkMcp()
			}
		}
	})
}

func (p *Page) loadBudget(refresh bool) {
	if p.opts.Core == nil {
		return
	}
	m := &p.mcp
	m.budgetLoading = true
	m.budgetSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		b, err := p.opts.Core.McpToolBudget(ctx, p.opts.Cwd, refresh)
		return func() {
			m.budgetLoading = false
			if err != nil {
				return
			}
			m.budget = &b
		}
	})
}

func (p *Page) checkMcp() {
	m := &p.mcp
	m.checking, m.status, m.statusErr = true, nil, ""
	m.checkSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		st, err := p.opts.Core.McpStatus(ctx, p.opts.Cwd)
		return func() {
			m.checking = false
			if err != nil {
				m.statusErr = err.Error()
				return
			}
			m.status = &st
		}
	})
}

func (p *Page) mcpPage() {
	m := &p.mcp
	widget.HeaderWith(locales.ClaudecfgMcpServers(), p.back, func() {
		widget.SmallButton(locales.ClaudecfgMcpRecheck()).Disabled(m.checking).OnClick(viewstate.Action(p.checkMcp))
		widget.SmallPrimaryButton(locales.ClaudecfgMcpAdd()).Disabled(m.form.working).OnClick(viewstate.Action(func() { m.adding, m.form = true, serverForm{typ: "http"} }))
	})
	widget.Body("mcp", func() {
		p.codexBudgetCard()
		footer := locales.ClaudecfgMcpFooter()
		if m.statusErr != "" {
			footer += "\n\n" + locales.ClaudecfgMcpStatusFailed(m.statusErr)
		}
		widget.Group(locales.ClaudecfgMcpServersCount(len(m.servers)), footer, func(l *widget.List) {
			if m.load.render(l, locales.ClaudecfgMcpLoadFailed(), func() { p.reloadMcp(true) }) {
				return
			}
			if len(m.servers) == 0 {
				emptyRow(l, locales.ClaudecfgMcpEmpty(), locales.ClaudecfgMcpEmptyHint())
			}
			for _, s := range m.servers {
				st := m.stateOf(s)
				ui.Column().Key(s.Key()).Children(func() {
					l.Row(widget.Row{
						Key:     s.Name,
						Title:   s.Name,
						Summary: serverSummary(s),
						Arrow:   true,
						End:     func() { widget.Tag(stateLabel(st), stateTone(st)) },
						OnClick: func() { p.openMcpServer(s) },
					}).Label(locales.ClaudecfgOpenEntry(s.Name))
				})
			}
		})
		if m.status != nil && len(m.status.Connectors) > 0 {
			names := p.harness().Names
			widget.Group(locales.ClaudecfgMcpConnectors(names.Short), managedOn(names.Site), func(l *widget.List) {
				for _, cn := range m.status.Connectors {
					st := cn.State
					l.Row(widget.Row{
						Title: cn.Label,
						End:   func() { widget.Tag(stateLabel(&st), stateTone(&st)) },
					})
				}
			})
		}
	})
	p.addServerDialog()
}

func budgetLevelLabel(level string) string {
	switch level {
	case "exceeded":
		return locales.ClaudecfgMcpBudgetLevelExceeded()
	case "warning":
		return locales.ClaudecfgMcpBudgetLevelWarning()
	case "caution":
		return locales.ClaudecfgMcpBudgetLevelCaution()
	default:
		return locales.ClaudecfgMcpBudgetLevelOk()
	}
}

func budgetLevelTone(level string) widget.StatusTone {
	switch level {
	case "exceeded":
		return widget.StatusError
	case "warning", "caution":
		return widget.StatusWarning
	default:
		return widget.StatusSuccess
	}
}

func budgetLevelSummary(level string, limit int) string {
	switch level {
	case "exceeded":
		return locales.ClaudecfgMcpBudgetSummaryExceeded(limit)
	case "warning":
		return locales.ClaudecfgMcpBudgetSummaryWarning(limit)
	case "caution":
		return locales.ClaudecfgMcpBudgetSummaryCaution(limit)
	default:
		return locales.ClaudecfgMcpBudgetSummaryOk(limit)
	}
}

func (p *Page) codexBudgetCard() {
	m := &p.mcp
	b := m.budget
	if b == nil || b.Limit <= 0 {
		return
	}
	summary := budgetLevelSummary(b.Level, b.Limit)
	if b.UnknownServers > 0 {
		summary += "\n" + locales.ClaudecfgMcpBudgetUnknown(b.UnknownServers)
	}
	refreshLabel := locales.ClaudecfgMcpBudgetRefresh()
	if m.budgetLoading {
		refreshLabel = locales.ClaudecfgMcpBudgetRefreshing()
	}
	widget.Group(locales.ClaudecfgMcpBudgetTitle(), "", func(l *widget.List) {
		l.Row(widget.Row{
			Key:     "codex-tool-budget",
			Title:   locales.ClaudecfgMcpBudgetCount(b.TotalTools, b.Limit),
			Summary: summary,
			End: func() {
				widget.Tag(budgetLevelLabel(b.Level), budgetLevelTone(b.Level))
				widget.SmallButton(refreshLabel).Key("budget-refresh").Disabled(m.budgetLoading).OnClick(viewstate.Action(func() {
					p.loadBudget(true)
				}))
			},
		})
	})
}

func serverSummary(s coreapi.McpServer) string {
	prefix := ""
	if s.Scope != "user" {
		prefix = scopeLabel(s.Scope) + " · "
	}
	return prefix + clipLine(target(s), 80)
}

func target(s coreapi.McpServer) string {
	if s.Type == "stdio" {
		return strings.Join(append([]string{s.Command}, s.Args...), " ")
	}
	return s.URL
}

func formProblem(f serverForm) string {
	switch {
	case strings.TrimSpace(f.name) == "":
		return locales.ClaudecfgMcpNameMissing()
	case f.typ == "stdio" && strings.TrimSpace(f.command) == "":
		return locales.ClaudecfgMcpCommandMissing()
	}
	return ""
}

func (p *Page) addServerDialog() {
	m := &p.mcp
	f := &m.form
	widget.FormDialog(&m.adding, &f.working, widget.DialogWidth, locales.ClaudecfgMcpAdd(), func() {
		labels := []string{}
		selected := 0
		for i, st := range serverTypes {
			labels = append(labels, st.Label())
			if st.Value == f.typ {
				selected = i
			}
		}
		labeled(locales.ClaudecfgMcpType(), func() {
			widget.SelectMenu("type", locales.ClaudecfgMcpType(), labels, selected, f.working, func(i int) { f.typ = serverTypes[i].Value })
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			widget.InputField("name", &f.name, locales.ClaudecfgName(), locales.ClaudecfgMcpNamePlaceholder(), "", 1).Disabled(f.working)
			if f.typ == "stdio" {
				widget.InputField("command", &f.command, locales.ClaudecfgMcpTypeCommand(), locales.ClaudecfgMcpCommandPlaceholder(), "", 1).Disabled(f.working)
				widget.InputField("args", &f.args, locales.ClaudecfgMcpArgs(), locales.ClaudecfgMcpArgsPlaceholder(), "", 1).Disabled(f.working)
				widget.InputField("env", &f.env, locales.ClaudecfgMcpEnv(), locales.ClaudecfgMcpEnvPlaceholder(), "", 5).Disabled(f.working)
			} else {
				widget.InputField("url", &f.url, locales.ClaudecfgMcpURL(), locales.ClaudecfgMcpURLPlaceholder(), "", 1).Disabled(f.working)
				widget.PasswordField("token", &f.token, &f.showToken, "Bearer Token", locales.ClaudecfgMcpTokenOptional(), "", f.working)
			}
		})
		if f.problem != "" {
			problemText(f.problem)
		}
	}, func() {
		submitButtons(&m.adding, f.working, locales.CommonAdd(), locales.ClaudecfgMcpAdding(), p.addServer)
	})
}

func (p *Page) addServer() {
	m := &p.mcp
	f := m.form
	if !m.adding || f.working {
		return
	}
	if m.form.problem = formProblem(f); m.form.problem != "" {
		return
	}
	m.form.working = true
	stay := p.topScope()
	p.async(func(ctx context.Context) func() {
		name := strings.TrimSpace(f.name)
		var err error
		if f.typ == "stdio" {
			err = p.opts.Core.AddStdioMcp(ctx, coreapi.StdioMcp{
				Name:     name,
				Command:  strings.TrimSpace(f.command),
				ArgsText: f.args,
				EnvText:  f.env,
			})
		} else {
			err = p.opts.Core.AddHTTPMcp(ctx, coreapi.HTTPMcp{Name: name, Type: f.typ, URL: strings.TrimSpace(f.url), Token: strings.TrimSpace(f.token)})
		}
		return func() {
			if !stay.Alive() {
				if err != nil {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				return
			}
			m.form.working = false
			if err != nil {
				m.form.problem = err.Error()
				return
			}
			m.adding, m.form = false, serverForm{}
			p.reloadMcp(true)
		}
	})
}

func (p *Page) openMcpServer(s coreapi.McpServer) {
	m := &p.mcp
	sc := p.push(viewMcpServer)
	m.detail, m.tools, m.toolsErr, m.toolsBusy, m.working = s, nil, "", false, false
	m.detailScope, m.toolsSlot = sc, sc.Slot()
	if s.Scope != "project" && !s.OAuth {
		p.loadTools()
	}
}

func (p *Page) loadTools() {
	m := &p.mcp
	s := m.detail
	m.toolsBusy, m.toolsErr = true, ""
	m.toolsSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		tools, err := p.opts.Core.McpTools(ctx, p.opts.Cwd, s)
		return func() {
			m.toolsBusy = false
			if err != nil {
				m.toolsErr = err.Error()
				return
			}
			m.toolsRead++
			m.tools = tools
			if tools == nil {
				m.tools = []coreapi.McpTool{}
			}
		}
	})
}

func (p *Page) mcpServerPage() {
	m := &p.mcp
	s := m.detail
	widget.HeaderWith(s.Name, p.back, func() {
		widget.SmallButton(locales.ClaudecfgMcpRefreshTools()).Disabled(m.toolsBusy || s.OAuth).OnClick(viewstate.Action(p.loadTools))
	})
	widget.Body("mcp-server", func() {
		widget.Group(locales.ClaudecfgMcpServer(), "", func(l *widget.List) {
			st := m.stateOf(s)
			l.Row(widget.Row{Title: locales.ClaudecfgMcpStatus(), Summary: issueOf(st), Value: stateLabel(st)})
			valueItem(l, locales.ClaudecfgMcpScope(), scopeLabel(s.Scope))
			valueItem(l, locales.ClaudecfgMcpType(), typeName(s.Type))
			if s.Type == "stdio" {
				item(l, locales.ClaudecfgMcpTypeCommand(), target(s), nil)
				if len(s.EnvKeys) > 0 {
					l.Row(widget.Row{Title: locales.ClaudecfgMcpEnv(), Summary: strings.Join(s.EnvKeys, locales.ClaudecfgListSeparator()),
						Value: locales.ClaudecfgMcpValuesHidden()})
				}
				return
			}
			item(l, locales.ClaudecfgMcpAddress(), s.URL, nil)
			if len(s.HeaderKeys) > 0 {
				l.Row(widget.Row{Title: locales.ClaudecfgMcpHeaders(), Summary: strings.Join(s.HeaderKeys, locales.ClaudecfgListSeparator()),
					Value: locales.ClaudecfgMcpValuesHidden()})
			}
			editable := s.Scope == "user" || s.Scope == "local"
			summary := authSummary(s, p.harness().Names.Command)
			if !editable {
				summary = locales.ClaudecfgMcpEditInProject(summary)
			}
			item(l, locales.ClaudecfgMcpAuth(), summary, func() {
				widget.SmallButton(locales.ClaudecfgMcpChange()).Label(locales.ClaudecfgMcpChangeToken()).Disabled(!editable || m.working).OnClick(viewstate.Action(func() { m.tokenOpen, m.token, m.showToken = true, "", false }))
			})
		})
		p.toolsSection()
		if s.Scope != "project" {
			widget.Group("", "", func(l *widget.List) {
				item(l, locales.ClaudecfgMcpDelete(), locales.ClaudecfgMcpDeleteSummary(), func() {
					widget.SmallDangerButton(locales.CommonDelete()).Disabled(m.working).OnClick(viewstate.Action(func() { m.removing = true }))
				})
			})
		}
	})
	p.mcpServerDialogs()
}

func issueOf(st *coreapi.McpState) string {
	if st == nil {
		return ""
	}
	return st.Issue
}

func authSummary(s coreapi.McpServer, command string) string {
	switch {
	case s.Bearer:
		return "Bearer Token"
	case s.AuthHeader:
		return locales.ClaudecfgMcpAuthHeader()
	case s.OAuth:
		return locales.ClaudecfgMcpAuthOAuth(command)
	}
	return locales.ClaudecfgNotConfigured()
}

func (p *Page) toolsSection() {
	m := &p.mcp
	title := locales.ClaudecfgTools()
	if m.tools != nil {
		title = locales.ClaudecfgToolsCount(len(m.tools))
	}
	widget.Group(title, "", func(l *widget.List) {
		switch {
		case m.toolsBusy:
			widget.LoadingRow(l, locales.CommonConnecting())
		case m.toolsErr != "":
			item(l, locales.ClaudecfgToolsListFailed(), m.toolsErr, func() { widget.SmallButton(locales.CommonRetry()).OnClick(viewstate.Action(p.loadTools)) })
		case m.tools == nil:
			summary := locales.ClaudecfgToolsConnectHint()
			if m.detail.OAuth {
				summary = locales.ClaudecfgToolsOAuth()
			}
			item(l, locales.ClaudecfgToolsList(), summary, func() {
				widget.SmallButton(locales.ClaudecfgToolsListButton()).Disabled(m.detail.OAuth).OnClick(viewstate.Action(p.loadTools))
			})
		case len(m.tools) == 0:
			emptyRow(l, locales.ClaudecfgToolsNone(), "")
		default:
			for _, tool := range m.tools {
				item(l, tool.Name, tool.Description, nil)
			}
		}
	})
}

func (p *Page) mcpServerDialogs() {
	m := &p.mcp
	s := m.detail
	widget.FormDialog(&m.tokenOpen, nil, widget.DialogWidth, locales.ClaudecfgMcpAuth(), func() {
		ui.Text(locales.ClaudecfgMcpTokenHint()).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.45), style.TextColor(widget.Of().Secondary), style.Width(style.Fill))
		widget.PasswordField("token", &m.token, &m.showToken, "Bearer Token", "Bearer Token", "", false).AutoFocus()
	}, func() {
		widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(func() { m.tokenOpen, m.token, m.showToken = false, "", false }))
		widget.DialogButton(locales.CommonSave(), widget.Recommend).OnClick(viewstate.Action(func() {
			token, stay := m.token, m.detailScope
			m.tokenOpen, m.token, m.showToken, m.working = false, "", false, true
			p.async(func(ctx context.Context) func() {
				err := p.opts.Core.SetMcpToken(ctx, p.opts.Cwd, s, token)
				return func() {
					same := stay.Alive()
					if same {
						m.working = false
					}
					if err != nil {
						p.failed(locales.ClaudecfgChangeFailed(), err)
						return
					}
					p.reloadMcp(true)
					if same && p.top() == viewMcpServer {
						p.loadTools()
					}
				}
			})
		}))
	})
	if !m.tokenOpen {
		m.token, m.showToken = "", false
	}
	widget.Confirm(&m.removing, locales.ClaudecfgMcpDelete(), locales.ClaudecfgMcpDeleteMessage(s.Name),
		widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
			stay := m.detailScope
			m.working = true
			p.async(func(ctx context.Context) func() {
				err := p.opts.Core.RemoveMcp(ctx, p.opts.Cwd, s)
				return func() {
					if stay.Alive() {
						m.working = false
					}
					if err != nil {
						p.failed(locales.ClaudecfgDeleteFailed(), err)
						return
					}
					p.backScope(stay)
					p.reloadMcp(true)
				}
			})
		}})
}
