package chatpage

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MCP 服务器面板（同手机版聊天页「更多」里的 MCP 服务器）：Claude Code 对话顶栏的对话菜单里打开，是一个对话框。列出这个对话的
// Claude Code 进程连着的服务器（核心的 conv.mcp_status，还没起进程时核心起一个，所以先显示读取中），每台一行：状态点、名字、
// 一行小字（核心给的 summary，已按界面语言写好），右边一个操作（核心给的 action：开关、「登录」、「重连」，没有就不画）；
// Zeta 自己挂的（builtin）单独放在最后一组。核心说能退出登录的（can_logout）右键有「退出登录」。怎么显示、给什么操作都由核心定，
// 这里只按 status 定状态点的颜色和开关开没开（connected 为开）。开关、重连、退出登录、登录交回网址
// 成了都回来整份状态，直接替换列表；只对这个进程生效，不改配置文件。核心答的出错（errMcpFailed，文字已按语言写好）显示在面板里：
// 刷新没成的在列表上方，某一行的操作没成的在那一行下面，不另弹框。
//
// 点「登录」：核心给登录页网址时用浏览器打开，面板换成登录视图（不另开对话框）：三步说明、再次打开、复制网址，一个输入框交回
// 浏览器最后跳到的 localhost 网址；交回没成时说原因、留在登录视图能再贴，成了回到列表。不用贴网址的（claude.ai 连接器）
// 只说「登录完成后回来点刷新」。核心说不用登录（网址为空）时直接换上它给的状态。请求最多等 chat.MCPTimeout。

const mcpPanelWidth = 520

type mcpPanel struct {
	open bool
	rev  uint64 // 拉取状态或执行操作时更新列表，打开的右键菜单可一直使用。
	// loading：在读状态（打开、刷新）。servers 读到过一次以后不为 nil（核心给的列表没有服务器时是空切片）。
	loading bool
	servers []coreapi.MCPServer
	// failed 是刷新没成的原因，显示在列表上方。
	failed error
	// busy 是操作进行中的那几行（名字）；rowFailed 是某一行上次操作没成的原因，显示在那一行下面。
	busy      map[string]bool
	rowFailed map[string]error
	// login 不为空时面板是登录视图；browse 是下一帧要用浏览器打开的网址（点「登录」的结果是在后台回来的，那时手上没有 Context）。
	login  *mcpLogin
	browse string
}

// mcpLogin 是登录视图：登录哪台、登录页网址、要不要贴回浏览器最后的网址，输入框里的字，交回中、上次交回没成的原因，上次复制网址的时刻。
type mcpLogin struct {
	name, url string
	callback  bool
	input     string
	working   bool
	failed    error
	copiedAt  time.Time
}

func (a *Page) openMCP(p *chatPane) {
	p.prepareModal()
	p.dialog.openMCP()
	a.refreshMCP(p)
}

// mcpRun 在后台对对话做一件 MCP 的事，最多等 chat.MCPTimeout（核心自己最多等 Claude Code 2 分钟）；done 交回主线程，
// 那时面板已经关上或重新打开过就不跑。对话已不可用、work 没跑或结果交不回来时，把原因交给 abandoned（同样只在面板还是那一次时）。
func (a *Page) mcpRun(p *chatPane, work func(ctx context.Context, conv *chat.Conversation) func(), abandoned func(error)) {
	s := p.dialog.mcpState()
	if s == nil {
		return
	}
	s.rev++
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chat.MCPTimeout)
		defer cancel()
		done := work(ctx, conv)
		return func() {
			if p.dialog.mcpState() == s {
				s.rev++
				done()
			}
		}
	}, func(err error) {
		if p.dialog.mcpState() == s {
			s.rev++
			abandoned(err)
		}
	})
}

func (a *Page) refreshMCP(p *chatPane) {
	s := p.dialog.mcpState()
	if s == nil {
		return
	}
	s.loading, s.failed = true, nil
	done := func(st coreapi.MCPStatus, err error) {
		s.loading = false
		if err != nil {
			s.failed = err
			return
		}
		s.servers, s.rowFailed = st.Servers, nil
	}
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		st, err := conv.MCPStatus(ctx)
		return func() { done(st, err) }
	}, func(err error) { done(coreapi.MCPStatus{}, err) })
}

func (a *Page) mcpAct(p *chatPane, name string, do func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error)) {
	s := p.dialog.mcpState()
	if s == nil {
		return
	}
	s.mark(name, true)
	done := func(st coreapi.MCPStatus, err error) {
		s.mark(name, false)
		s.settle(name, st.Servers, err)
	}
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		st, err := do(ctx, conv)
		return func() { done(st, err) }
	}, func(err error) { done(coreapi.MCPStatus{}, err) })
}

func (a *Page) mcpLoginStart(p *chatPane, name string) {
	s := p.dialog.mcpState()
	if s == nil {
		return
	}
	s.mark(name, true)
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		l, err := conv.MCPLogin(ctx, name)
		return func() {
			s.mark(name, false)
			if err != nil || l.AuthURL == "" {
				s.settle(name, l.Servers, err)
				return
			}
			s.login = &mcpLogin{name: name, url: l.AuthURL, callback: l.CallbackExpected}
			s.browse = l.AuthURL
		}
	}, func(err error) {
		s.mark(name, false)
		s.settle(name, nil, err)
	})
}

func (a *Page) mcpSubmit(p *chatPane) {
	s := p.dialog.mcpState()
	if s == nil {
		return
	}
	l := s.login
	if l == nil || l.working || strings.TrimSpace(l.input) == "" {
		return
	}
	l.working, l.failed = true, nil
	name, url := l.name, strings.TrimSpace(l.input)
	done := func(st coreapi.MCPStatus, err error) {
		l.working = false
		if err != nil {
			l.failed = err
			return
		}
		if s.login == l {
			s.login = nil
		}
		s.settle(name, st.Servers, nil)
	}
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		st, err := conv.MCPLoginCallback(ctx, name, url)
		return func() { done(st, err) }
	}, func(err error) { done(coreapi.MCPStatus{}, err) })
}

func (s *mcpPanel) mark(name string, on bool) {
	if s.busy == nil {
		s.busy = map[string]bool{}
	}
	if on {
		s.busy[name] = true
		delete(s.rowFailed, name)
		return
	}
	delete(s.busy, name)
}

func (s *mcpPanel) settle(name string, servers []coreapi.MCPServer, err error) {
	if err != nil {
		if s.rowFailed == nil {
			s.rowFailed = map[string]error{}
		}
		s.rowFailed[name] = err
		return
	}
	s.servers, s.rowFailed = servers, nil
}

func (a *Page) mcpDialog(p *chatPane) {
	c := ui.Current()
	s := p.dialog.mcpState()
	if s == nil {
		return
	}
	ui.DynamicOn(viewstate.Bind(func() *mcpLogin { return s.login }), func(l *mcpLogin) {
		open := true
		widget.WideDialog(&open, mcpPanelWidth, func() {
			if l == nil {
				chatBranch(func() uint64 { return s.rev }, func() { a.mcpListView(p, s) })
			} else {
				if s.browse != "" {
					c.OpenURL(s.browse)
					s.browse = ""
				}
				a.mcpLoginView(p, s, l)
			}
		}, func() {
			if l == nil {
				p.dialog.close()
			} else {
				s.login = nil
			}
		})
	})
}

func (a *Page) mcpListView(p *chatPane, s *mcpPanel) {
	k := widget.Of()
	widget.DialogTitleWith(locales.McpTitle(), locales.McpSummary(a.hub.Name(p.src.Backend)), func() {
		if s.loading && s.servers != nil {
			widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
		}
		widget.SmallButton(locales.CommonRefresh()).Key("mcp-refresh").Disabled(s.loading).OnClick(viewstate.Action(func() { a.refreshMCP(p) }))
	})
	if s.failed != nil {
		ui.Box().Style(style.Width(style.Fill), style.Padding(0, widget.DialogPadding, 8, widget.DialogPadding), style.NoShrink(true)).Children(func() {
			widget.Notice(clientlocales.ErrorText(s.failed), widget.Failure)
		})
	}
	switch {
	case s.servers == nil && s.loading:
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(16, widget.DialogPadding)).Children(func() {
			widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM))
			ui.Text(locales.McpLoading()).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary))
		})
	case s.servers != nil && len(s.servers) == 0:
		ui.Text(locales.McpEmpty()).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary), style.Padding(16, widget.DialogPadding))
	case s.servers != nil:
		own, zeta := splitMCP(s.servers)
		ui.ScrollView().Key("mcp-list").Style(style.Width(style.Fill), style.MaxHeight(440), style.Shrink(1)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(4, 0), style.Gap(12)).Children(func() {
				a.mcpGroup(p, s, own)
				a.mcpGroup(p, s, zeta)
			})
		})
	}
	widget.ButtonBar(func() {
		widget.DialogButton(locales.CommonClose(), widget.Plain).OnClick(viewstate.Action(p.dialog.close))
	})
}

func splitMCP(all []coreapi.MCPServer) (own, zeta []coreapi.MCPServer) {
	for _, srv := range all {
		if srv.Builtin {
			zeta = append(zeta, srv)
		} else {
			own = append(own, srv)
		}
	}
	return own, zeta
}

func (a *Page) mcpGroup(p *chatPane, s *mcpPanel, list []coreapi.MCPServer) {
	if len(list) == 0 {
		return
	}
	k := widget.Of()
	widget.DialogList(func() {
		for i, srv := range list {
			if i > 0 {
				ui.Box().Style(style.Height(1), style.Margin(0, 16), style.Background(k.Divider))
			}
			a.mcpRow(p, s, srv)
		}
	})
}

func (a *Page) mcpRow(p *chatPane, s *mcpPanel, srv coreapi.MCPServer) {
	k := widget.Of()
	row := ui.Row().Style(style.Width(style.Fill), style.MinHeight(44), style.Padding(8, 16), style.Gap(12), style.Align(style.Center))
	if srv.CanLogout {
		row.ContextMenu(func(m *ui.Menu) {
			m.Item(locales.McpLogout()).OnClick(viewstate.Action(func() {
				a.mcpAct(p, srv.Name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
					return conv.MCPLogout(ctx, srv.Name)
				})
			}))
		})
	}
	row.Children(func() {
		widget.StatusDot(mcpTone(srv.Status), widget.StatusDotMD)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(srv.Name).Style(style.FontSize(widget.SizeBodyM), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"))
			if srv.Status == "failed" && srv.Summary != "" {
				widget.InlineError(srv.Summary).Style(style.MaxLines(3), style.Ellipsis("…"))
			} else if srv.Summary != "" {
				ui.Text(srv.Summary).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.MaxLines(3), style.Ellipsis("…")).Selectable()
			}
			if err := s.rowFailed[srv.Name]; err != nil {
				widget.InlineError(clientlocales.ErrorText(err)).Style(style.MaxLines(4), style.Ellipsis("…"))
			}
		})
		a.mcpAction(p, s, srv)
	})
}

func (a *Page) mcpAction(p *chatPane, s *mcpPanel, srv coreapi.MCPServer) {
	if s.busy[srv.Name] || (srv.Action == "" && (srv.Status == "pending" || srv.Status == "connecting")) {
		widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM), style.NoShrink(true))
		return
	}
	name := srv.Name
	switch srv.Action {
	case coreapi.MCPActionToggle:
		on := srv.Status == "connected"
		widget.Switch(&on).Key("switch").Label(name).OnChange(viewstate.Action(func() {
			enabled := on
			a.mcpAct(p, name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
				return conv.MCPToggle(ctx, name, enabled)
			})
		}))
	case coreapi.MCPActionLogin:
		widget.SmallPrimaryButton(locales.McpLogin()).Key("login").OnClick(viewstate.Action(func() { a.mcpLoginStart(p, name) }))
	case coreapi.MCPActionReconnect:
		widget.SmallButton(locales.McpReconnect()).Key("reconnect").OnClick(viewstate.Action(func() {
			a.mcpAct(p, name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
				return conv.MCPReconnect(ctx, name)
			})
		}))
	}
}

func mcpTone(status string) widget.StatusTone {
	switch status {
	case "connected":
		return widget.StatusSuccess
	case "needs-auth":
		return widget.StatusWarning
	case "failed":
		return widget.StatusError
	case "pending", "connecting":
		return widget.StatusRunning
	}
	return widget.StatusDisabled
}

// mcpLoginView 是登录视图：标题、说明与快捷操作，要贴网址时一个输入框，交回没成的原因用 Notice 提示；
// 底部 ButtonBar 成对放「取消」和主操作（「提交」或「刷新」）。
func (a *Page) mcpLoginView(p *chatPane, s *mcpPanel, l *mcpLogin) {
	c := ui.Current()
	k := widget.Of()
	widget.DialogTitle(locales.McpLoginTitle(l.name), "")
	ui.Column().Style(style.Width(style.Fill), style.Padding(0, widget.DialogPadding, 4, widget.DialogPadding), style.Gap(12)).Children(func() {
		if !l.callback {
			ui.Text(locales.McpLoginNoCallback()).Style(style.FontSize(widget.SizeBodyM), style.LineHeight(1.5), style.TextColor(k.Text))
			ui.Row().Style(style.Gap(8)).Children(func() {
				widget.SmallButton(locales.McpLoginReopen()).OnClick(func() { c.OpenURL(l.url) })
			})
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			for i, step := range []string{locales.McpLoginStepOpened(), locales.McpLoginStepApprove(), locales.McpLoginStepPaste()} {
				ui.Text(strconv.Itoa(i+1)+". "+step).Style(style.FontSize(widget.SizeBodyM), style.LineHeight(1.5), style.TextColor(k.Text))
			}
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			widget.SmallButton(locales.McpLoginReopen()).OnClick(func() { c.OpenURL(l.url) })
			widget.CopyButton(&l.copiedAt, locales.McpLoginCopy(), l.url, true).Key("mcp-copy")
		})
		in := widget.TextArea(&l.input, 1, 3).Placeholder(locales.McpLoginPlaceholder())
		in.Key("mcp-callback").Label(locales.McpLoginPlaceholder()).Style(style.Width(style.Fill)).Disabled(viewstate.Bind(func() bool { return l.working })).AutoFocus()
		in.OnTextKey(func(tk ui.TextKey) bool {
			if tk.Key != ui.KeyEnter || tk.Mods != 0 {
				return false
			}
			a.mcpSubmit(p) // 一行网址：Enter 就是提交，不换行
			viewstate.Refresh()
			return true
		})
		chatBranch(func() string { return clientlocales.ErrorText(l.failed) }, func() {
			if l.failed != nil {
				widget.Notice(clientlocales.ErrorText(l.failed), widget.Failure)
			}
		})
	})
	widget.ButtonBar(func() {
		ui.Show(viewstate.Bind(func() bool { return l.callback && l.working }), func() {
			widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM), style.AlignSelf(style.Center))
		})
		widget.DialogButton(locales.CommonCancel(), widget.Plain).Key("mcp-login-cancel").OnClick(viewstate.Action(func() { s.login = nil }))
		if !l.callback {
			widget.DialogButton(locales.CommonRefresh(), widget.Recommend).OnClick(viewstate.Action(func() {
				s.login = nil
				a.refreshMCP(p)
			}))
			return
		}
		widget.DialogButton(locales.McpLoginSubmit(), widget.Recommend).Disabled(viewstate.Bind(func() bool { return l.working || strings.TrimSpace(l.input) == "" })).OnClick(viewstate.Action(func() { a.mcpSubmit(p) }))
	})
}
