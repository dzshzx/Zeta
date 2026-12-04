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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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

// mcpPanelWidth 是面板的宽，比一般的对话框宽一些，放得下名字、小字和右边的操作。
const mcpPanelWidth = 520

// mcpPanel 是 MCP 面板的状态。
type mcpPanel struct {
	open bool
	// seq 每次打开加一：关上又打开以后，上次打开时发出、晚到的结果不落到这次上。
	seq int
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

// openMCP 打开 MCP 面板并读一次状态。
func (a *Page) openMCP(p *chatPane) {
	p.mcp = mcpPanel{open: true, seq: p.mcp.seq + 1}
	a.refreshMCP(p)
}

// mcpRun 在后台对对话做一件 MCP 的事，最多等 chat.MCPTimeout（核心自己最多等 Claude Code 2 分钟）；done 交回主线程，
// 那时面板已经关上或重新打开过就不跑。
func (a *Page) mcpRun(p *chatPane, work func(ctx context.Context, conv *chat.Conversation) func()) {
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
func (a *Page) refreshMCP(p *chatPane) {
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
			s.servers, s.rowFailed = st.Servers, nil
		}
	})
}

// mcpAct 对服务器 name 做一件回来整份状态的事（开关、重连、退出登录）：那一行显示进度，成了换上新状态，没成时原因写在那一行下面。
func (a *Page) mcpAct(p *chatPane, name string, do func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error)) {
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
func (a *Page) mcpLoginStart(p *chatPane, name string) {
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
func (a *Page) mcpSubmit(p *chatPane) {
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
	s.servers = servers
}

// mcpDialog 画开着的 MCP 面板：列表或登录视图。
func (a *Page) mcpDialog(c *ui.Context, p *chatPane) {
	s := &p.mcp
	if !s.open {
		return
	}
	if s.browse != "" {
		c.OpenURL(s.browse)
		s.browse = ""
	}
	open := s.open
	inLogin := s.login != nil
	widget.WideDialog(c, &open, mcpPanelWidth, func() {
		if inLogin {
			a.mcpLoginView(c, p, s.login)
			return
		}
		a.mcpListView(c, p)
	})
	if !open {
		if inLogin {
			s.login = nil
		} else {
			s.open = false
		}
	}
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
func (a *Page) mcpListView(c *ui.Context, p *chatPane) {
	s := &p.mcp
	k := widget.Of(c)
	ui.Column(c).FillWidth().Padding(widget.DialogPadding, widget.DialogPadding, 12, widget.DialogPadding).Gap(6).Shrink(0).Children(func() {
		mcpHeader(c, locales.McpTitle(), func() {
			if s.loading && s.servers != nil {
				widget.Spinner(c).Size(14, 14)
			}
			widget.SmallButton(c.Key("mcp-refresh"), locales.CommonRefresh()).Disabled(s.loading).OnClick(func() { a.refreshMCP(p) })
		})
		ui.Text(c, locales.McpSummary(a.hub.Name(p.src.Backend))).FontSize(widget.SizeBodyS).LineHeight(1.45).TextColor(k.Secondary)
		if s.failed != nil {
			widget.Notice(c, clientlocales.ErrorText(s.failed), widget.Failure).Margin(6, 0, 0, 0)
		}
	})
	switch {
	case s.servers == nil && s.loading:
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(16, widget.DialogPadding).Children(func() {
			widget.Spinner(c).Size(16, 16)
			ui.Text(c, locales.McpLoading()).FontSize(widget.SizeBodyM).TextColor(k.Secondary)
		})
	case s.servers != nil && len(s.servers) == 0:
		ui.Text(c, locales.McpEmpty()).FontSize(widget.SizeBodyM).TextColor(k.Secondary).Padding(16, widget.DialogPadding)
	case s.servers != nil:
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

// splitMCP 把 Zeta 自己挂的（builtin，比如手机工具 phone）分出来放在最后一组，别的照核心给的先后。服务器只有几台，每帧分一次就够。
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

// mcpGroup 是一组服务器（一张卡片），空的不画。
func (a *Page) mcpGroup(c *ui.Context, p *chatPane, list []coreapi.MCPServer) {
	if len(list) == 0 {
		return
	}
	widget.Group(c, "", "", func(l *widget.List) {
		for _, srv := range list {
			a.mcpRow(c.Key("mcp/"+srv.Name), l, p, srv)
		}
	})
}

// mcpRow 是一台服务器一行：状态点、名字和核心给的小字（出错时用 InlineError），右边核心给的操作；那一行上次操作没成的原因在小字下面。
func (a *Page) mcpRow(c *ui.Context, l *widget.List, p *chatPane, srv coreapi.MCPServer) {
	s := &p.mcp
	k := widget.Of(c)
	l.Custom(func() {
		row := ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center)
		if srv.CanLogout {
			row.ContextMenu(func(m *ui.Menu) {
				if m.Item(locales.McpLogout()).Chosen() {
					a.mcpAct(p, srv.Name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
						return conv.MCPLogout(ctx, srv.Name)
					})
				}
			})
		}
		row.Children(func() {
			widget.StatusDot(c, mcpTone(srv.Status), widget.StatusDotMD)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, srv.Name).FontSize(widget.SizeBodyM).FontWeight(widget.Medium).TextColor(k.Text).SingleLine().Ellipsis("…")
				if srv.Status == "failed" && srv.Summary != "" {
					widget.InlineError(c, srv.Summary)
				} else if srv.Summary != "" {
					ui.Text(c, srv.Summary).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).MaxLines(3).Ellipsis("…").Selectable()
				}
				if err := s.rowFailed[srv.Name]; err != nil {
					widget.InlineError(c, clientlocales.ErrorText(err))
				}
			})
			a.mcpAction(c, p, srv)
		})
	})
}

// mcpAction 是一行右边的操作：进行中或连接中转圈，不然照核心给的 action：开关（status 为 connected 时开着）、「登录」、「重连」，没有就不画。
func (a *Page) mcpAction(c *ui.Context, p *chatPane, srv coreapi.MCPServer) {
	if p.mcp.busy[srv.Name] || (srv.Action == "" && (srv.Status == "pending" || srv.Status == "connecting")) {
		widget.Spinner(c).Size(16, 16).Shrink(0)
		return
	}
	name := srv.Name
	switch srv.Action {
	case coreapi.MCPActionToggle:
		on := srv.Status == "connected"
		if widget.Switch(c.Key("switch"), &on).Label(name).Changed() {
			a.mcpAct(p, name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
				return conv.MCPToggle(ctx, name, on)
			})
		}
	case coreapi.MCPActionLogin:
		widget.SmallPrimaryButton(c.Key("login"), locales.McpLogin()).OnClick(func() { a.mcpLoginStart(p, name) })
	case coreapi.MCPActionReconnect:
		widget.SmallButton(c.Key("reconnect"), locales.McpReconnect()).OnClick(func() {
			a.mcpAct(p, name, func(ctx context.Context, conv *chat.Conversation) (coreapi.MCPStatus, error) {
				return conv.MCPReconnect(ctx, name)
			})
		})
	}
}

// mcpTone 是状态点的语义色：已连接绿，需要登录橙，出错红，连接中蓝，已关闭等其余弱灰。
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

// mcpCopiedFeedback 是复制登录网址后按钮显示对勾与「已复制」的时长。
const mcpCopiedFeedback = 1500 * time.Millisecond

// mcpCopyButton 是带 1.5 秒对勾/已复制反馈的「复制登录网址」按钮。
func mcpCopyButton(c *ui.Context, l *mcpLogin) {
	var rem time.Duration
	if !l.copiedAt.IsZero() {
		rem = mcpCopiedFeedback - c.Now().Sub(l.copiedAt)
	}
	copied := rem > 0
	label := locales.McpLoginCopy()
	if copied {
		label = locales.CommonCopied()
	}
	k := widget.Of(c)
	b := ui.ButtonBase(c.Key("mcp-copy")).Label(label).Radius(8).Padding(5, 12).Gap(6).
		Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorPointer).Shrink(0)
	fill := k.Card
	switch {
	case b.Pressed():
		fill = k.Press
	case b.Hovered():
		fill = k.Hover
	}
	widget.Surface{Shape: widget.Rounded(8, 2.5), Fill: fill, Edge: k.Edge}.Paint(b)
	b.Children(func() {
		if copied {
			ui.Icon(c, widget.IconOK).Size(14, 14).TextColor(k.PrimaryText).Shrink(0)
		}
		ui.Text(c, label).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).SingleLine()
	})
	if b.Clicked() {
		c.Services().WriteClipboard(l.url)
		l.copiedAt = c.Now()
		rem = mcpCopiedFeedback
	}
	if rem > 0 {
		c.After(rem)
	}
}

// mcpLoginView 是登录视图：标题、说明与快捷操作，要贴网址时一个输入框，交回没成的原因用 Notice 提示；
// 底部 ButtonBar 成对放「取消」和主操作（「提交」或「刷新」）。
func (a *Page) mcpLoginView(c *ui.Context, p *chatPane, l *mcpLogin) {
	s := &p.mcp
	k := widget.Of(c)
	widget.DialogTitle(c, locales.McpLoginTitle(l.name), "")
	if !l.callback {
		ui.Column(c).FillWidth().Padding(0, widget.DialogPadding, 4, widget.DialogPadding).Gap(12).Children(func() {
			ui.Text(c, locales.McpLoginNoCallback()).FontSize(widget.SizeBodyM).LineHeight(1.5).TextColor(k.Text)
			ui.Row(c).Gap(8).Children(func() {
				widget.SmallButton(c, locales.McpLoginReopen()).OnClick(func() { c.OpenURL(l.url) })
			})
		})
		widget.ButtonBar(c, func() {
			widget.DialogButton(c.Key("mcp-login-cancel"), locales.CommonCancel(), widget.Plain).OnClick(func() { s.login = nil })
			widget.DialogButton(c, locales.CommonRefresh(), widget.Recommend).OnClick(func() {
				s.login = nil
				a.refreshMCP(p)
			})
		})
		return
	}
	ui.Column(c).FillWidth().Padding(0, widget.DialogPadding, 4, widget.DialogPadding).Gap(12).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for i, step := range []string{locales.McpLoginStepOpened(), locales.McpLoginStepApprove(), locales.McpLoginStepPaste()} {
				ui.Text(c, strconv.Itoa(i+1)+". "+step).FontSize(widget.SizeBodyM).LineHeight(1.5).TextColor(k.Text)
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			widget.SmallButton(c, locales.McpLoginReopen()).OnClick(func() { c.OpenURL(l.url) })
			mcpCopyButton(c, l)
		})
		in := widget.LineInput(c.Key("mcp-callback"), &l.input, 3).Placeholder(locales.McpLoginPlaceholder()).Label(locales.McpLoginPlaceholder()).
			Disabled(l.working).AutoFocus()
		in.OnTextKey(func(tk ui.TextKey) bool {
			if tk.Key != ui.KeyEnter || tk.Mods != 0 {
				return false
			}
			a.mcpSubmit(p) // 一行网址：Enter 就是提交，不换行
			return true
		})
		if l.failed != nil {
			widget.Notice(c, clientlocales.ErrorText(l.failed), widget.Failure)
		}
	})
	widget.ButtonBar(c, func() {
		if l.working {
			widget.Spinner(c).Size(16, 16).AlignSelf(ui.Center)
		}
		widget.DialogButton(c.Key("mcp-login-cancel"), locales.CommonCancel(), widget.Plain).OnClick(func() { s.login = nil })
		widget.DialogButton(c, locales.McpLoginSubmit(), widget.Recommend).Disabled(l.working || strings.TrimSpace(l.input) == "").OnClick(func() { a.mcpSubmit(p) })
	})
}
