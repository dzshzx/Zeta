package ui

import (
	"context"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// MCP 服务器面板（同手机版聊天页「更多」里的 MCP 服务器）：Claude Code 对话顶栏的对话菜单里打开，是一个对话框。列出这个对话的
// Claude Code 进程连着的服务器（核心的 conv.mcp_status，还没起进程时核心起一个，所以先显示读取中），每台一行：状态点、名字、
// 一行小字，右边按状态一个操作（已连接、已关闭是开关，需要登录是「登录」，出错是「重连」，连接中没有）；Zeta 自己挂的（transport
// 为 sdk）单独放在最后一组，不给操作。已连接的远程服务器（http、sse）右键有「退出登录」。开关、重连、退出登录、登录交回网址
// 成了都回来整份状态，直接替换列表；只对这个进程生效，不改配置文件。核心答的出错（errMcpFailed，文字已按语言写好）显示在面板里：
// 刷新没成的在列表上方，某一行的操作没成的在那一行下面，不另弹框。
//
// 点「登录」：核心给登录页网址时用浏览器打开，面板换成登录视图（不另开对话框）：三步说明、再次打开、复制网址，一个输入框交回
// 浏览器最后跳到的 localhost 网址；交回没成时说原因、留在登录视图能再贴，成了回到列表。不用贴网址的（claude.ai 连接器）
// 只说「登录完成后回来点刷新」。核心说不用登录（网址为空）时直接换上它给的状态。请求最多等 chat.MCPTimeout。

// mcpPanelWidth 是面板的宽，比一般的对话框宽一些，放得下名字、小字和右边的操作。
const mcpPanelWidth = 520

// mcpPanel 是 MCP 面板的状态。
type mcpPanel struct {
	open bool
	// seq 每次打开加一：关上又打开以后，上次打开时发出、晚到的结果不落到这次上。
	seq int
	// loading：在读状态（打开、刷新）；loaded：读到过一次。
	loading, loaded bool
	servers         []coreapi.MCPServer
	// failed 是刷新没成的原因，显示在列表上方。
	failed error
	// busy 是操作进行中的那几行（名字）；rowFailed 是某一行上次操作没成的原因，显示在那一行下面。
	busy      map[string]bool
	rowFailed map[string]error
	// login 不为空时面板是登录视图；browse 是下一帧要用浏览器打开的网址（点「登录」的结果是在后台回来的，那时手上没有 Context）。
	login  *mcpLogin
	browse string
}

// mcpLogin 是登录视图：登录哪台、登录页网址、要不要贴回浏览器最后的网址，输入框里的字，交回中、上次交回没成的原因。
type mcpLogin struct {
	name, url string
	callback  bool
	input     string
	working   bool
	failed    error
}

// openMCP 打开 MCP 面板并读一次状态。
func (a *App) openMCP(p *chatPane) {
	p.mcp = mcpPanel{open: true, seq: p.mcp.seq + 1}
	a.refreshMCP(p)
}

// mcpRun 在后台对对话做一件 MCP 的事，最多等 chat.MCPTimeout（核心自己最多等 Claude Code 2 分钟）；done 交回主线程，
// 那时面板已经关上或重新打开过就不跑。
func (a *App) mcpRun(p *chatPane, work func(ctx context.Context, conv *chat.Conversation) func()) {
	seq := p.mcp.seq
	a.hub.RunChatThen(func(ctx context.Context, conv *chat.Conversation) func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chat.MCPTimeout)
		defer cancel()
		done := work(ctx, conv)
		return func() {
			if p.mcp.open && p.mcp.seq == seq {
				done()
			}
		}
	})
}

// refreshMCP 重新读状态，整份换上。
func (a *App) refreshMCP(p *chatPane) {
	s := &p.mcp
	s.loading, s.failed = true, nil
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		st, err := conv.MCPStatus(ctx)
		return func() {
			s.loading = false
			if err != nil {
				s.failed = err
				return
			}
			s.servers, s.loaded, s.rowFailed = st.Servers, true, nil
		}
	})
}

// mcpAct 对服务器 name 做一件回来整份状态的事（开关、重连、退出登录）：那一行显示进度，成了换上新状态，没成时原因写在那一行下面。
func (a *App) mcpAct(p *chatPane, name string, do func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error)) {
	s := &p.mcp
	s.mark(name, true)
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		st, err := do(ctx, conv)
		return func() {
			s.mark(name, false)
			s.settle(name, st.Servers, err)
		}
	})
}

// mcpLoginStart 是点了「登录」：核心给了登录页就打开浏览器、换成登录视图；不用登录时换上它给的状态。
func (a *App) mcpLoginStart(p *chatPane, name string) {
	s := &p.mcp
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
	})
}

// mcpSubmit 交回登录后浏览器最后的网址：成了回到列表、换上新状态；没成时原因写在输入框下面，留在登录视图。
func (a *App) mcpSubmit(p *chatPane) {
	s := &p.mcp
	l := s.login
	if l == nil || l.working || strings.TrimSpace(l.input) == "" {
		return
	}
	l.working, l.failed = true, nil
	name, url := l.name, strings.TrimSpace(l.input)
	a.mcpRun(p, func(ctx context.Context, conv *chat.Conversation) func() {
		st, err := conv.MCPLoginCallback(ctx, name, url)
		return func() {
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
	})
}

// mark 记下服务器 name 的操作开始（on）或结束了。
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

// settle 套上对服务器 name 的一次操作的结果：成了整份换上 servers，没成时记下原因。
func (s *mcpPanel) settle(name string, servers []coreapi.MCPServer, err error) {
	if err != nil {
		if s.rowFailed == nil {
			s.rowFailed = map[string]error{}
		}
		s.rowFailed[name] = err
		return
	}
	s.servers, s.loaded = servers, true
}

// mcpDialog 画开着的 MCP 面板：列表或登录视图。
func (a *App) mcpDialog(c *ui.Context, p *chatPane) {
	s := &p.mcp
	if !s.open {
		return
	}
	if s.browse != "" {
		c.OpenURL(s.browse)
		s.browse = ""
	}
	widget.WideDialog(c, &s.open, mcpPanelWidth, func() {
		if s.login != nil {
			a.mcpLoginView(c, p, s.login)
			return
		}
		a.mcpListView(c, p)
	})
}

// mcpHeader 是面板顶上一行：左边标题，右边一个小按钮（刷新或取消）。
func mcpHeader(c *ui.Context, title string, end func()) {
	k := widget.Of(c)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, title).FontSize(widget.SizeHeadlineXS).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		end()
	})
}

// mcpListView 是面板的列表：标题和刷新、说明，读取中、出错或空着时的一句，服务器一行行，Zeta 挂的一组在最后。
func (a *App) mcpListView(c *ui.Context, p *chatPane) {
	s := &p.mcp
	k := widget.Of(c)
	ui.Column(c).FillWidth().Padding(widget.DialogPadding, widget.DialogPadding, 12, widget.DialogPadding).Gap(6).Shrink(0).Children(func() {
		mcpHeader(c, locales.McpTitle(), func() {
			if s.loading && s.loaded {
				ui.Spinner(c).Size(14, 14)
			}
			widget.SmallButton(c.Key("mcp-refresh"), locales.CommonRefresh()).Disabled(s.loading).OnClick(func() { a.refreshMCP(p) })
		})
		ui.Text(c, locales.McpSummary(a.hub.Name(p.src.Backend))).FontSize(widget.SizeBodyS).LineHeight(1.45).TextColor(k.Secondary)
		if s.failed != nil {
			widget.Notice(c, clientlocales.ErrorText(s.failed), widget.Failure).Margin(6, 0, 0, 0)
		}
	})
	switch {
	case !s.loaded && s.loading:
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(16, widget.DialogPadding).Children(func() {
			ui.Spinner(c).Size(16, 16)
			ui.Text(c, locales.McpLoading()).FontSize(widget.SizeBodyM).TextColor(k.Secondary)
		})
	case s.loaded && len(s.servers) == 0:
		ui.Text(c, locales.McpEmpty()).FontSize(widget.SizeBodyM).TextColor(k.Secondary).Padding(16, widget.DialogPadding)
	case s.loaded:
		own, zeta := splitMCP(s.servers)
		ui.Scroll(c.Key("mcp-list")).FillWidth().MaxHeight(440).Shrink(1).Children(func() {
			ui.Column(c).FillWidth().Padding(4, 8, 0, 8).Children(func() {
				a.mcpGroup(c, p, own)
				a.mcpGroup(c, p, zeta)
			})
		})
	}
	widget.ButtonBar(c, func() {
		widget.DialogButton(c, locales.CommonClose(), widget.Plain).OnClick(func() { s.open = false })
	})
}

// splitMCP 把 Zeta 自己挂的（transport 为 sdk，比如手机工具 phone）分出来放在最后一组，别的照核心给的先后。
func splitMCP(all []coreapi.MCPServer) (own, zeta []coreapi.MCPServer) {
	for _, srv := range all {
		if srv.Transport == "sdk" {
			zeta = append(zeta, srv)
		} else {
			own = append(own, srv)
		}
	}
	return own, zeta
}

// mcpGroup 是一组服务器（一张卡片），空的不画。
func (a *App) mcpGroup(c *ui.Context, p *chatPane, list []coreapi.MCPServer) {
	if len(list) == 0 {
		return
	}
	widget.Group(c, "", "", func(l *widget.List) {
		for _, srv := range list {
			a.mcpRow(c.Key("mcp/"+srv.Name), l, p, srv)
		}
	})
}

// mcpRow 是一台服务器一行：状态点、名字和小字（出错时是原文，红色），右边按状态一个操作；那一行上次操作没成的原因在小字下面。
func (a *App) mcpRow(c *ui.Context, l *widget.List, p *chatPane, srv coreapi.MCPServer) {
	s := &p.mcp
	k := widget.Of(c)
	l.Custom(func() {
		row := ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center)
		if mcpCanLogout(srv) {
			row.ContextMenu(func(m *ui.Menu) {
				if m.Item(locales.McpLogout()).Chosen() {
					a.mcpAct(p, srv.Name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
						return conv.MCPLogout(ctx, srv.Name)
					})
				}
			})
		}
		row.Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(mcpDot(k, srv.Status)).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, srv.Name).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().Ellipsis("…")
				sub, failed := mcpLine(srv)
				ink := k.Secondary
				if failed {
					ink = k.Error
				}
				ui.Text(c, sub).FontSize(widget.SizeBodyXS).TextColor(ink).MaxLines(3).Ellipsis("…").Selectable()
				if err := s.rowFailed[srv.Name]; err != nil {
					ui.Text(c, clientlocales.ErrorText(err)).FontSize(widget.SizeBodyXS).TextColor(k.Error).MaxLines(4).Ellipsis("…").Selectable()
				}
			})
			a.mcpAction(c, p, srv)
		})
	})
}

// mcpAction 是一行右边的操作：进行中转圈；已连接、已关闭是开关，需要登录是「登录」，出错是「重连」；连接中和 Zeta 挂的没有。
func (a *App) mcpAction(c *ui.Context, p *chatPane, srv coreapi.MCPServer) {
	if p.mcp.busy[srv.Name] {
		ui.Spinner(c).Size(16, 16).Shrink(0)
		return
	}
	if srv.Transport == "sdk" {
		return
	}
	name := srv.Name
	switch srv.Status {
	case "connected", "disabled":
		on := srv.Status == "connected"
		if widget.Switch(c.Key("switch"), &on).Label(name).Changed() {
			a.mcpAct(p, name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
				return conv.MCPToggle(ctx, name, on)
			})
		}
	case "needs-auth":
		widget.SmallPrimaryButton(c.Key("login"), locales.McpLogin()).OnClick(func() { a.mcpLoginStart(p, name) })
	case "failed":
		widget.SmallButton(c.Key("reconnect"), locales.McpReconnect()).OnClick(func() {
			a.mcpAct(p, name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
				return conv.MCPReconnect(ctx, name)
			})
		})
	}
}

// mcpCanLogout：已连接的远程服务器（http、sse）能退出登录。
func mcpCanLogout(srv coreapi.MCPServer) bool {
	return srv.Status == "connected" && (srv.Transport == "http" || srv.Transport == "sse")
}

// mcpDot 是状态点的颜色：已连接绿，需要登录橙，出错红，已关闭、连接中灰。
func mcpDot(k *widget.Colors, status string) ui.Color {
	switch status {
	case "connected":
		return k.Success
	case "needs-auth":
		return k.Orange
	case "failed":
		return k.Error
	}
	return k.Quaternary
}

// mcpLine 是一行的小字，failed 时是出错原文（红色）。已连接「已连接 · N 个工具 · 范围」，已关闭「已关闭 · 范围」，
// 需要登录「需要登录 · transport」，连接中「连接中」；Zeta 挂的「已连接 · 手机工具 · Zeta 提供」。
func mcpLine(srv coreapi.MCPServer) (line string, failed bool) {
	if srv.Status == "failed" {
		if strings.TrimSpace(srv.Error) != "" {
			return srv.Error, true
		}
		return locales.McpFailed(), true
	}
	parts := []string{mcpStatusText(srv.Status)}
	switch {
	case srv.Transport == "sdk":
		if srv.Name == "phone" {
			parts = append(parts, locales.McpPhoneTools())
		} else if srv.Status == "connected" {
			parts = append(parts, locales.McpTools(len(srv.Tools)))
		}
		parts = append(parts, locales.McpByZeta())
	case srv.Status == "connected":
		parts = append(parts, locales.McpTools(len(srv.Tools)), mcpScope(srv.Scope))
	case srv.Status == "disabled":
		parts = append(parts, mcpScope(srv.Scope))
	case srv.Status == "needs-auth":
		parts = append(parts, srv.Transport)
	}
	return joinNonEmpty(parts, " · "), false
}

// mcpStatusText 是状态的说法；认不得的照 Claude Code 的原值。
func mcpStatusText(status string) string {
	switch status {
	case "connected":
		return locales.McpConnected()
	case "disabled":
		return locales.McpDisabled()
	case "needs-auth":
		return locales.McpNeedsAuth()
	case "pending":
		return locales.McpPending()
	}
	return status
}

// mcpScope 是配置在哪一级的说法；认不得的（启动参数给的这类）照 Claude Code 的原值。
func mcpScope(scope string) string {
	switch scope {
	case "user":
		return locales.McpScopeUser()
	case "project":
		return locales.McpScopeProject()
	case "local":
		return locales.McpScopeLocal()
	case "claudeai":
		return locales.McpScopeClaudeAi()
	}
	return scope
}

func joinNonEmpty(parts []string, sep string) string {
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, sep)
}

// mcpLoginView 是登录视图：标题和「取消」（回到列表），说明与两个次按钮，要贴网址时一个输入框和「提交」，交回没成的原因在输入框下面；
// 不用贴网址的只说登录完回来点刷新，「刷新」读一次状态并回到列表。
func (a *App) mcpLoginView(c *ui.Context, p *chatPane, l *mcpLogin) {
	s := &p.mcp
	k := widget.Of(c)
	ui.Column(c).FillWidth().Padding(widget.DialogPadding, widget.DialogPadding, 20, widget.DialogPadding).Gap(12).Children(func() {
		mcpHeader(c, locales.McpLoginTitle(l.name), func() {
			widget.SmallButton(c.Key("mcp-login-cancel"), locales.CommonCancel()).OnClick(func() { s.login = nil })
		})
		if !l.callback {
			ui.Text(c, locales.McpLoginNoCallback()).FontSize(widget.SizeBodyM).LineHeight(1.5).TextColor(k.Text)
			ui.Row(c).Gap(8).Children(func() {
				widget.SmallButton(c, locales.McpLoginReopen()).OnClick(func() { c.OpenURL(l.url) })
				widget.SmallPrimaryButton(c, locales.CommonRefresh()).OnClick(func() {
					s.login = nil
					a.refreshMCP(p)
				})
			})
			return
		}
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for i, step := range []string{locales.McpLoginStepOpened(), locales.McpLoginStepApprove(), locales.McpLoginStepPaste()} {
				ui.Text(c, strconv.Itoa(i+1)+". "+step).FontSize(widget.SizeBodyM).LineHeight(1.5).TextColor(k.Text)
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			widget.SmallButton(c, locales.McpLoginReopen()).OnClick(func() { c.OpenURL(l.url) })
			widget.SmallButton(c, locales.McpLoginCopy()).OnClick(func() { c.Services().WriteClipboard(l.url) })
		})
		in := widget.LineInput(c.Key("mcp-callback"), &l.input, 3).Placeholder(locales.McpLoginPlaceholder()).Label(locales.McpLoginPlaceholder()).
			Disabled(l.working).AutoFocus()
		in.OnTextKey(func(tk ui.TextKey) bool {
			if tk.Key != ui.KeyEnter {
				return false
			}
			a.mcpSubmit(p) // 一行网址：Enter 就是提交，不换行
			return true
		})
		if l.failed != nil {
			ui.Text(c, clientlocales.ErrorText(l.failed)).FontSize(widget.SizeBodyS).LineHeight(1.45).TextColor(k.Error).Selectable()
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).AlignItems(ui.Center).Children(func() {
			if l.working {
				ui.Spinner(c).Size(16, 16)
			}
			widget.PrimaryButton(c, locales.McpLoginSubmit()).Disabled(l.working || strings.TrimSpace(l.input) == "").OnClick(func() { a.mcpSubmit(p) })
		})
	})
}
