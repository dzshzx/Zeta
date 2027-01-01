package harnesscfg

import (
	"cmp"
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MCP 服务器：配置里的每个服务器和它的状态（健康检查），新加的放进用户配置（所有项目可用）。
// 密钥只说有没有，不显示；Token 只在改的时候输入。

type mcpState struct {
	cwd       string
	servers   []coreapi.McpServer
	load      loadState
	status    *coreapi.McpStatus
	checking  bool
	statusErr error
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
	toolsErr    error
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
	problem                                   error
	working                                   bool
}

var serverTypes = []Option{{"http", fixed("HTTP")}, {"sse", fixed("SSE")}, {"stdio", locales.HarnesscfgMcpTypeCommand}}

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
		return locales.HarnesscfgMcpScopeUser()
	case "local":
		return locales.HarnesscfgMcpScopeLocal()
	case "project":
		return locales.HarnesscfgMcpScopeProject()
	}
	return scope
}

func stateLabel(st *coreapi.McpState) string {
	if st == nil {
		return locales.HarnesscfgMcpStateChecking()
	}
	switch st.State {
	case "connected":
		return locales.HarnesscfgMcpStateConnected()
	case "partial":
		return locales.HarnesscfgMcpStatePartial()
	case "failed":
		return locales.HarnesscfgMcpStateFailed()
	case "auth":
		return locales.HarnesscfgMcpStateAuth()
	case "pending":
		return locales.HarnesscfgMcpStatePending()
	case "rejected":
		return locales.HarnesscfgMcpStateRejected()
	case "disabled":
		return locales.HarnesscfgMcpStateDisabled()
	case "unconfigured":
		return locales.HarnesscfgNotConfigured()
	case "shadowed":
		return locales.HarnesscfgMcpStateShadowed()
	}
	return locales.HarnesscfgMcpStateUnknown()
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
	if m.statusErr != nil || m.status != nil {
		return &coreapi.McpState{State: "unknown"}
	}
	return nil
}

// OpenMcp 打开 MCP 服务器页，按 cwd 查项目与全局 MCP 服务器。
func (p *Page) OpenMcp(cwd string) {
	p.push(viewMcp)
	p.initMcp(cwd)
}

func (p *Page) openMcp() {
	p.initMcp(p.opts.Cwd)
}

func (p *Page) initMcp(cwd string) {
	sc := p.topScope()
	p.mcp = mcpState{cwd: cwd, checkSlot: sc.Slot(), budgetSlot: sc.Slot()}
	p.mcp.load.bind(sc)
	p.reloadMcp(true)
}

func (p *Page) mcpCwd() string {
	return cmp.Or(p.mcp.cwd, p.opts.Cwd)
}

func (p *Page) reloadMcp(check bool) {
	p.loadBudget(false)
	cwd := p.mcpCwd()
	p.mcp.load.goLoad(func(ctx context.Context) func() {
		list, err := p.opts.Core.McpServers(ctx, cwd)
		return func() {
			if err != nil {
				p.mcp.load.fail(p, locales.HarnesscfgMcpLoadFailed, err)
				return
			}
			p.mcp.servers = list
			p.mcp.load.succeed()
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
	cwd := p.mcpCwd()
	m.budgetLoading = true
	m.budgetSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		b, err := p.opts.Core.McpToolBudget(ctx, cwd, refresh)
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
	cwd := p.mcpCwd()
	m.checking, m.status, m.statusErr = true, nil, nil
	m.checkSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		st, err := p.opts.Core.McpStatus(ctx, cwd)
		return func() {
			m.checking = false
			if err != nil {
				m.statusErr = err
				return
			}
			m.status = &st
		}
	})
}

func (p *Page) mcpPage() {
	m := &p.mcp
	p.toolHeader(locales.HarnesscfgMcpServers(), p.back, func() {
		widget.SmallButton(locales.HarnesscfgMcpRecheck()).Disabled(m.checking).OnClick(viewstate.Action(p.checkMcp))
		widget.SmallPrimaryButton(locales.HarnesscfgMcpAdd()).Disabled(m.form.working).OnClick(viewstate.Action(func() { m.adding, m.form = true, serverForm{typ: "http"} }))
	})
	widget.Body("mcp", func() {
		p.codexBudgetCard()
		footer := locales.HarnesscfgMcpFooter()
		if m.statusErr != nil {
			footer += "\n\n" + locales.HarnesscfgMcpStatusFailed(clientlocales.ErrorText(m.statusErr))
		}
		widget.Group(locales.HarnesscfgMcpServersCount(len(m.servers)), footer, func(l *widget.List) {
			if m.load.render(l, locales.HarnesscfgMcpLoadFailed(), func() { p.reloadMcp(true) }) {
				return
			}
			if len(m.servers) == 0 {
				emptyRow(l, locales.HarnesscfgMcpEmpty(), locales.HarnesscfgMcpEmptyHint())
			}
			for _, s := range m.servers {
				st := m.stateOf(s)
				ui.Column().Key(s.Key()).Children(func() {
					l.Row(widget.Row{
						Key:     s.Name,
						Title:   s.Name,
						Summary: serverSummary(s),
						Arrow:   true,
						End:     func() { mcpStateTag(st) },
						OnClick: func() { p.openMcpServer(s) },
					}).Label(locales.HarnesscfgOpenEntry(s.Name))
				})
			}
		})
	})
	p.addServerDialog()
}

func budgetPresentation(level string, limit int) (label, summary string, tone widget.StatusTone) {
	switch level {
	case "exceeded":
		return locales.HarnesscfgMcpBudgetLevelExceeded(), locales.HarnesscfgMcpBudgetSummaryExceeded(limit), widget.StatusError
	case "warning":
		return locales.HarnesscfgMcpBudgetLevelWarning(), locales.HarnesscfgMcpBudgetSummaryWarning(limit), widget.StatusWarning
	case "caution":
		return locales.HarnesscfgMcpBudgetLevelCaution(), locales.HarnesscfgMcpBudgetSummaryCaution(limit), widget.StatusWarning
	default:
		return locales.HarnesscfgMcpBudgetLevelOk(), locales.HarnesscfgMcpBudgetSummaryOk(limit), widget.StatusSuccess
	}
}

func (p *Page) codexBudgetCard() {
	m := &p.mcp
	b := m.budget
	if b == nil || b.Limit <= 0 {
		return
	}
	label, summary, tone := budgetPresentation(b.Level, b.Limit)
	if b.UnknownServers > 0 {
		summary += "\n" + locales.HarnesscfgMcpBudgetUnknown(b.UnknownServers)
	}
	refreshLabel := locales.HarnesscfgMcpBudgetRefresh()
	if m.budgetLoading {
		refreshLabel = locales.HarnesscfgMcpBudgetRefreshing()
	}
	widget.Group(locales.HarnesscfgMcpBudgetTitle(), "", func(l *widget.List) {
		l.Row(widget.Row{
			Key:     "codex-tool-budget",
			Title:   locales.HarnesscfgMcpBudgetCount(b.TotalTools, b.Limit),
			Summary: summary,
			End: func() {
				widget.Tag(label, tone)
				widget.SmallButton(refreshLabel).Key("budget-refresh").Disabled(m.budgetLoading).OnClick(viewstate.Action(func() {
					p.loadBudget(true)
				}))
			},
		})
		l.Custom(func() {
			widget.ProgressBar(float32(b.TotalTools)/float32(b.Limit), widget.StatusColor(widget.Of(), tone), locales.HarnesscfgMcpBudgetTitle()).Style(style.Grow(1))
		})
	})
}

func mcpStateTag(st *coreapi.McpState) {
	label, tone := stateLabel(st), stateTone(st)
	if st != nil && (st.State == "auth" || st.State == "failed" || st.State == "rejected") {
		widget.TagWithIcon(widget.IconWarning, label, tone)
		return
	}
	widget.Tag(label, tone)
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

func formProblem(f serverForm) error {
	switch {
	case strings.TrimSpace(f.name) == "":
		return clientlocales.Err(locales.HarnesscfgMcpNameMissing)
	case f.typ == "stdio" && strings.TrimSpace(f.command) == "":
		return clientlocales.Err(locales.HarnesscfgMcpCommandMissing)
	}
	return nil
}

func (p *Page) addServerDialog() {
	m := &p.mcp
	f := &m.form
	widget.FormDialog(&m.adding, &f.working, widget.DialogWidth, locales.HarnesscfgMcpAdd(), func() {
		labels := []string{}
		selected := 0
		for i, st := range serverTypes {
			labels = append(labels, st.Label())
			if st.Value == f.typ {
				selected = i
			}
		}
		labeled(locales.HarnesscfgMcpType(), func() {
			widget.SelectMenu("type", locales.HarnesscfgMcpType(), labels, selected, f.working, func(i int) { f.typ = serverTypes[i].Value })
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			widget.InputField("name", &f.name, locales.HarnesscfgName(), locales.HarnesscfgMcpNamePlaceholder(), "", 1).Disabled(f.working)
			if f.typ == "stdio" {
				widget.InputField("command", &f.command, locales.HarnesscfgMcpTypeCommand(), locales.HarnesscfgMcpCommandPlaceholder(), "", 1).Disabled(f.working)
				widget.InputField("args", &f.args, locales.HarnesscfgMcpArgs(), locales.HarnesscfgMcpArgsPlaceholder(), "", 1).Disabled(f.working)
				widget.InputField("env", &f.env, locales.HarnesscfgMcpEnv(), locales.HarnesscfgMcpEnvPlaceholder(), "", 5).Disabled(f.working)
			} else {
				widget.InputField("url", &f.url, locales.HarnesscfgMcpURL(), locales.HarnesscfgMcpURLPlaceholder(), "", 1).Disabled(f.working)
				widget.PasswordField("token", &f.token, &f.showToken, "Bearer Token", locales.HarnesscfgMcpTokenOptional(), "", f.working)
			}
		})
		if f.problem != nil {
			problemText(f.problem)
		}
	}, func() {
		submitButtons(&m.adding, f.working, locales.CommonAdd(), locales.HarnesscfgMcpAdding(), p.addServer)
	})
}

func (p *Page) addServer() {
	m := &p.mcp
	f := m.form
	if !m.adding || f.working {
		return
	}
	if m.form.problem = formProblem(f); m.form.problem != nil {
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
					p.failed(locales.HarnesscfgChangeFailed, err)
				}
				return
			}
			m.form.working = false
			if err != nil {
				m.form.problem = err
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
	m.detail, m.tools, m.toolsErr, m.toolsBusy, m.working = s, nil, nil, false, false
	m.detailScope, m.toolsSlot = sc, sc.Slot()
	if s.Scope != "project" && !s.OAuth {
		p.loadTools()
	}
}

func (p *Page) loadTools() {
	m := &p.mcp
	s := m.detail
	cwd := p.mcpCwd()
	m.toolsBusy, m.toolsErr = true, nil
	m.toolsSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		tools, err := p.opts.Core.McpTools(ctx, cwd, s)
		return func() {
			m.toolsBusy = false
			if err != nil {
				m.toolsErr = err
				return
			}
			m.toolsRead++
			m.tools = tools
			if tools == nil {
				m.tools = []coreapi.McpTool{}
			}
			p.loadBudget(false)
		}
	})
}

func (p *Page) mcpServerPage() {
	m := &p.mcp
	s := m.detail
	widget.HeaderCrumbWith(locales.HarnesscfgMcpServers(), s.Name, p.back, func() {
		widget.SmallButton(locales.HarnesscfgMcpRefreshTools()).Disabled(m.toolsBusy || s.OAuth).OnClick(viewstate.Action(p.loadTools))
	})
	widget.Body("mcp-server", func() {
		widget.Group(locales.HarnesscfgMcpServer(), "", func(l *widget.List) {
			st := m.stateOf(s)
			l.Row(widget.Row{Title: locales.HarnesscfgMcpStatus(), Summary: issueOf(st), Value: stateLabel(st)})
			valueItem(l, locales.HarnesscfgMcpScope(), scopeLabel(s.Scope))
			valueItem(l, locales.HarnesscfgMcpType(), typeName(s.Type))
			if s.Type == "stdio" {
				item(l, locales.HarnesscfgMcpTypeCommand(), target(s), nil)
				if len(s.EnvKeys) > 0 {
					l.Row(widget.Row{Title: locales.HarnesscfgMcpEnv(), Summary: strings.Join(s.EnvKeys, locales.HarnesscfgListSeparator()),
						Value: locales.HarnesscfgMcpValuesHidden()})
				}
				return
			}
			item(l, locales.HarnesscfgMcpAddress(), s.URL, nil)
			if len(s.HeaderKeys) > 0 {
				l.Row(widget.Row{Title: locales.HarnesscfgMcpHeaders(), Summary: strings.Join(s.HeaderKeys, locales.HarnesscfgListSeparator()),
					Value: locales.HarnesscfgMcpValuesHidden()})
			}
			editable := s.Scope == "user" || s.Scope == "local"
			summary := authSummary(s, p.harness().Names.Command)
			if !editable {
				summary = locales.HarnesscfgMcpEditInProject(summary)
			}
			item(l, locales.HarnesscfgMcpAuth(), summary, func() {
				widget.SmallButton(locales.HarnesscfgMcpChange()).Label(locales.HarnesscfgMcpChangeToken()).Disabled(!editable || m.working).OnClick(viewstate.Action(func() { m.tokenOpen, m.token, m.showToken = true, "", false }))
			})
		})
		p.toolsSection()
		if s.Scope != "project" {
			widget.Group("", "", func(l *widget.List) {
				item(l, locales.HarnesscfgMcpDelete(), locales.HarnesscfgMcpDeleteSummary(), func() {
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
		return locales.HarnesscfgMcpAuthHeader()
	case s.OAuth:
		return locales.HarnesscfgMcpAuthOAuth(command)
	}
	return locales.HarnesscfgNotConfigured()
}

func (p *Page) toolsSection() {
	m := &p.mcp
	title := locales.HarnesscfgTools()
	if m.tools != nil {
		title = locales.HarnesscfgToolsCount(len(m.tools))
	}
	widget.Group(title, "", func(l *widget.List) {
		switch {
		case m.toolsBusy:
			widget.LoadingRow(l, locales.CommonConnecting())
		case m.toolsErr != nil:
			item(l, locales.HarnesscfgToolsListFailed(), clientlocales.ErrorText(m.toolsErr), func() { widget.SmallButton(locales.CommonRetry()).OnClick(viewstate.Action(p.loadTools)) })
		case m.tools == nil:
			summary := locales.HarnesscfgToolsConnectHint()
			if m.detail.OAuth {
				summary = locales.HarnesscfgToolsOAuth()
			}
			item(l, locales.HarnesscfgToolsList(), summary, func() {
				widget.SmallButton(locales.HarnesscfgToolsListButton()).Disabled(m.detail.OAuth).OnClick(viewstate.Action(p.loadTools))
			})
		case len(m.tools) == 0:
			emptyRow(l, locales.HarnesscfgToolsNone(), "")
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
	widget.FormDialog(&m.tokenOpen, nil, widget.DialogWidth, locales.HarnesscfgMcpAuth(), func() {
		ui.Text(locales.HarnesscfgMcpTokenHint()).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.45), style.TextColor(widget.Of().Secondary), style.Width(style.Fill))
		widget.PasswordField("token", &m.token, &m.showToken, "Bearer Token", "Bearer Token", "", false).AutoFocus()
	}, func() {
		widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(func() { m.tokenOpen, m.token, m.showToken = false, "", false }))
		widget.DialogButton(locales.CommonSave(), widget.Recommend).OnClick(viewstate.Action(func() {
			token, stay := m.token, m.detailScope
			cwd := p.mcpCwd()
			m.tokenOpen, m.token, m.showToken, m.working = false, "", false, true
			p.async(func(ctx context.Context) func() {
				err := p.opts.Core.SetMcpToken(ctx, cwd, s, token)
				return func() {
					same := stay.Alive()
					if same {
						m.working = false
					}
					if err != nil {
						p.failed(locales.HarnesscfgChangeFailed, err)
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
	widget.Confirm(&m.removing, locales.HarnesscfgMcpDelete(), locales.HarnesscfgMcpDeleteMessage(s.Name),
		widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
			stay := m.detailScope
			cwd := p.mcpCwd()
			m.working = true
			p.async(func(ctx context.Context) func() {
				err := p.opts.Core.RemoveMcp(ctx, cwd, s)
				return func() {
					if stay.Alive() {
						m.working = false
					}
					if err != nil {
						p.failed(locales.HarnesscfgDeleteFailed, err)
						return
					}
					p.backScope(stay)
					p.reloadMcp(true)
				}
			})
		}})
}
