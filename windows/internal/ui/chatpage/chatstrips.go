package chatpage

import (
	"context"
	"strconv"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// chatNotices 是输入栏上方的几句说明：工作目录进不去、连接断了、上次操作没成。会话在别处运行时输入栏换成卡片（handoffCard）。
func (a *Page) chatNotices(c *ui.Context, p *chatPane) {
	if why := clientlocales.ErrorText(p.src.CwdProblem); why != "" {
		widget.Notice(c, locales.ChatCwdProblem(a.harness(p).Names.Title, why), widget.Failure)
	}
	if why := a.hub.ConvLinkProblem(p.convID); why != "" && p.src.Conv != nil {
		widget.Notice(c, locales.ChatReconnecting(why), widget.Caution)
	}
	if p.failed != nil {
		widget.Notice(c, clientlocales.ErrorText(p.failed), widget.Failure)
	}
}

// dockTray 仅在存在排队消息或正在编辑消息时在输入栏上方渲染精简输入控制条，无输入态堆叠时保持输入框上方完全清空。
func (a *Page) dockTray(c *ui.Context, p *chatPane) {
	hasQueued := len(p.state.Queued) > 0
	hasEdit := len(p.state.Prompts) == 0 && !p.state.Blocked && p.acts.editing != nil
	if !hasQueued && !hasEdit {
		return
	}
	var sections []func()
	if hasQueued {
		act := p.state.TurnActivity(p.list.Items(), c.Locale())
		sections = append(sections, func() { a.queueStrip(c, p, act) })
	}
	if hasEdit {
		sections = append(sections, func() { a.editStrip(c, p) })
	}
	k := widget.Of(c)
	widget.DockTray(c, func() {
		for i, build := range sections {
			if i > 0 {
				ui.Box(c).FillWidth().Height(1).Background(k.Divider)
			}
			build()
		}
	})
}

func clearStreamStatus(c *ui.Context, p *chatPane) {
	p.wait.idle(p.state, c.Now())
	p.list.Header, p.list.Footer = nil, nil
}

// syncStreamStatus 在对话忙碌时将当前轮次运行状态与秒表挂到对话流列表尾（列表为空时挂在列表头），空闲或已由屏内元素覆盖时清理。
func (a *Page) syncStreamStatus(c *ui.Context, p *chatPane) {
	if !p.state.Busy {
		clearStreamStatus(c, p)
		return
	}
	act := p.state.TurnActivity(p.list.Items(), c.Locale())
	if shouldSuppressStreamStatus(p, act) {
		clearStreamStatus(c, p)
		return
	}
	if p.list.ShownRows() > 0 {
		p.list.Header = nil
		p.list.Footer = func(c *ui.Context) { a.turnStreamStatus(c, p, act) }
		return
	}
	p.list.Footer = nil
	p.list.Header = func(c *ui.Context) { a.turnStreamStatus(c, p, act) }
}

// shouldSuppressStreamStatus 避免在对话流末尾重复播报：底部已弹出确认卡片或列表末尾运行中的工作组卡片已在可视区内时不重复展示。
func shouldSuppressStreamStatus(p *chatPane, act chat.TurnActivity) bool {
	if act.Kind == chat.TurnPrompt && len(p.state.Prompts) > 0 {
		return true
	}
	if act.Target == chat.TurnTargetWork && p.list.WorkRunningVisible(act.WorkRow) {
		return true
	}
	return false
}

// turnStreamStatus 在对话流末尾渲染轻量的当前轮次运行状态、秒表与快速跳转入口。
func (a *Page) turnStreamStatus(c *ui.Context, p *chatPane, act chat.TurnActivity) {
	s := p.state
	if !s.Busy {
		return
	}
	now := c.Now()
	idle := p.wait.idle(s, now)
	locale := c.Locale()
	waiting := act.Kind == chat.TurnPrompt
	status := act.Text
	elapsedText := a.turnElapsedText(c, act, waiting, locale)
	if !waiting && elapsedText == "" {
		if idle >= idleHint {
			status = locales.ChatWaited(status, int(idle/time.Second))
			c.After(time.Second - idle%time.Second)
		} else {
			c.After(idleHint - idle)
		}
	}
	k := widget.Of(c)
	tone := widget.StatusRunning
	if waiting {
		tone = widget.StatusWarning
	}
	textColor := k.Secondary
	weight := 0
	if act.Prominent {
		textColor = k.Text
		weight = widget.Medium
	}
	actionText, onClick := a.turnStatusAction(p, act)
	ui.Row(c.Key("turn-stream-status")).FillWidth().Padding(10, 4, 4, 4).Gap(8).AlignItems(ui.Center).Children(func() {
		if waiting {
			widget.StatusDotHollow(c, widget.StatusWarning, widget.StatusDotMD)
		} else {
			widget.SpinnerColored(c, widget.StatusColor(k, tone)).Size(widget.SpinnerXS, widget.SpinnerXS)
		}
		ui.Text(c, status).FontSize(widget.SizeBodyS).FontWeight(weight).TextColor(textColor).
			SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if elapsedText != "" {
			ui.Text(c, elapsedText).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontFeatures("tnum").
				TextColor(k.Secondary).SingleLine().Shrink(0)
		}
		if actionText != "" && onClick != nil {
			b := ui.ButtonBase(c.Key("turn-stream-action")).Label(actionText).Padding(3, 8).
				Radius(widget.RadiusPill).Gap(2).AlignItems(ui.Center).Cursor(ui.CursorPointer).Shrink(0)
			switch {
			case b.Pressed():
				b.Background(k.Press)
			case b.Hovered():
				b.Background(k.Hover)
			}
			b.Children(func() {
				ui.Text(c, actionText).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).
					TextColor(widget.StatusTextColor(k, tone)).SingleLine()
				ui.Icon(c, widget.IconForward).Size(12, 12).TextColor(widget.StatusTextColor(k, tone))
			})
			b.OnClick(onClick)
		}
	})
}

func (a *Page) turnElapsedText(c *ui.Context, act chat.TurnActivity, waiting bool, locale string) string {
	if waiting || act.StartedAt <= 0 {
		return ""
	}
	ms := max(a.now().UnixMilli()-act.StartedAt, 0)
	c.After(time.Second - time.Duration(ms%1000)*time.Millisecond)
	return tasks.FormatElapsedIn(locale, ms)
}

func (a *Page) turnStatusAction(p *chatPane, act chat.TurnActivity) (string, func()) {
	switch act.Target {
	case chat.TurnTargetWork:
		if act.WorkRow >= 0 && act.WorkRow < p.list.ShownRows() {
			row := act.WorkRow
			return locales.ChatStatusLocate(), func() { p.list.ScrollToRow(row) }
		}
	case chat.TurnTargetAgentTree:
		return locales.ChatStatusView(), func() { a.openAgentTree(p) }
	case chat.TurnTargetSwarm:
		return locales.ChatStatusView(), func() { a.openSwarm(p) }
	case chat.TurnTargetTasks:
		return locales.ChatStatusView(), p.openTasks
	}
	return "", nil
}

// idleHint 是一轮里多久没有新动静就在等待行上写「已等待 N 秒」。
const idleHint = 15 * time.Second

// waitMark 记着「已等待」从界面时钟的哪一刻算起：开始回答、核心推来的最近活动时刻（last_activity）变了、等回应的请求来了或答完了时
// 重新记。不拿 last_activity 和这台电脑的钟相减：主机的钟可能差着几秒到几分钟，只看它变没变。
type waitMark struct {
	activity int64
	prompts  int
	since    time.Time
}

// idle 是到 now 为止多久没有动静；不在回答时清掉，返回 0。
func (w *waitMark) idle(s chat.State, now time.Time) time.Duration {
	if !s.Busy {
		w.since = time.Time{}
		return 0
	}
	if w.since.IsZero() || s.LastActivity != w.activity || len(s.Prompts) != w.prompts {
		w.activity, w.prompts, w.since = s.LastActivity, len(s.Prompts), now
	}
	return now.Sub(w.since)
}

// queueStrip 是附着托盘内的排队消息段：首行显示排队状态与「立即打断并发送」，其下紧凑列出排队消息；不可单条撤回/删除时隐藏删除按钮并禁用点击撤回。
func (a *Page) queueStrip(c *ui.Context, p *chatPane, act chat.TurnActivity) {
	queued := p.state.Queued
	if len(queued) == 0 {
		return
	}
	k := widget.Of(c)
	var queueNote string
	if !p.state.Steering && p.state.Busy {
		queueNote = act.QueueNote
	}
	ui.Column(c).FillWidth().Children(func() {
		ui.Row(c).FillWidth().MinHeight(widget.DockRowHeight).Padding(0, stripEdgeX, 0, stripContentX).Gap(8).AlignItems(ui.Center).Children(func() {
			widget.StatusDot(c, widget.StatusRunning, widget.StatusDotSM)
			title := locales.ChatQueued()
			switch {
			case p.state.Steering:
				title = locales.ChatSteering()
			case len(queued) > 1:
				title = locales.ChatQueuedCount(len(queued))
			}
			ui.Text(c, title).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).Shrink(0)
			if queueNote != "" {
				ui.Text(c, "· "+queueNote).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			}
			ui.Spacer(c)
			if !p.state.Steering {
				steer := ui.ButtonBase(c).Label(locales.ChatSteerNow()).Padding(4, 10).Radius(widget.RadiusPill).Gap(4).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Shrink(0)
				if steer.Hovered() {
					steer.Background(k.Halftone)
				}
				steer.Children(func() {
					ui.Icon(c, widget.IconBolt).Size(14, 14).TextColor(k.PrimaryText)
					ui.Text(c, locales.ChatSteerNow()).FontSize(widget.SizeBodyS).TextColor(k.PrimaryText)
				})
				steer.OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Steer(ctx) })
				})
			}
		})
		for _, m := range queued {
			cancellable := m.Cancellable()
			rightPad := stripContentX
			if cancellable {
				rightPad = stripEdgeX
			}
			ui.Box(c).FillWidth().Height(1).Margin(0, stripContentX).Background(k.Divider)
			ui.Row(c.Key("queued/"+m.UUID)).FillWidth().MinHeight(widget.DockRowHeight).Padding(0, rightPad, 0, stripContentX).Gap(8).AlignItems(ui.Center).Children(func() {
				preview := ui.Text(c, queuedPreview(m)).FontSize(widget.SizeBodyS).TextColor(k.Text).SingleLine().Ellipsis("…").
					Grow(1).MinWidth(0)
				if cancellable {
					preview.Cursor(ui.CursorPointer).Role(ui.RoleButton).Tooltip(locales.ChatUnqueue())
					preview.OnClick(func() {
						a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, true) })
					})
					widget.FlatButton(c, widget.IconDelete, locales.CommonDelete(), widget.FlatSM, widget.FlatIconSM).OnClick(func() {
						a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, false) })
					})
				}
			})
		}
	})
}

// queuedPreview 是一条排队消息的一行：复用 hub/composer.SummarizeQueued。
func queuedPreview(m coreapi.Message) string {
	item := comp.SummarizeQueued(m)
	switch {
	case item.Preview != "" && item.Extra > 0:
		return item.Preview + " +" + strconv.Itoa(item.Extra)
	case item.Preview != "":
		return item.Preview
	case item.Images > 0:
		return locales.ChatQueuedImages(item.Images)
	}
	return locales.ChatQueuedFiles(item.Files)
}

const (
	// stripEdgeX 是托盘行尾小图标按钮到右边界的留白。
	stripEdgeX float32 = 6
	// stripContentX 是托盘内图标、正文与分隔线的统一左右对齐边距。
	stripContentX float32 = 14
)
