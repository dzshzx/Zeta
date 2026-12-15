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
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *Page) chatNotices(p *chatPane) {
	if why := clientlocales.ErrorText(p.src.CwdProblem); why != "" {
		widget.Notice(locales.ChatCwdProblem(a.harness(p).Names.Title, why), widget.Failure)
	}
	if why := a.hub.ConvLinkProblem(p.convID); why != "" && p.src.Conv != nil {
		widget.Notice(locales.ChatReconnecting(why), widget.Caution)
	}
	if p.failed != nil {
		widget.Notice(clientlocales.ErrorText(p.failed), widget.Failure)
	}
}

func (a *Page) dockTray(p *chatPane) {
	c := ui.Current()
	hasQueued := len(p.state.Queued) > 0
	hasEdit := !p.blockingPrompt() && !p.state.Blocked && p.acts.editing != nil
	var sections []func()
	if !a.crewDetailsVisible(p) {
		sections = a.crewDock(p)
	}
	if rows, count := p.crews.agents.shortcuts(p.state); count > 0 {
		sections = append(sections, func() {
			ui.Column().Key("dock-agents").Style(style.Width(style.Fill)).Children(func() {
				chatBranch(func() bool { return p.agents.dockOpen }, func() { a.agentDock(p, rows, count) })
			})
		})
	}
	if hasQueued {
		act := p.state.TurnActivity(p.list.Items(), c.Locale())
		sections = append(sections, func() { a.queueStrip(p, act) })
	}
	if hasEdit {
		sections = append(sections, func() { a.editStrip(p) })
	}
	if len(sections) == 0 {
		return
	}
	k := widget.Of()
	widget.DockTray(func() {
		for i, build := range sections {
			if i > 0 {
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(k.Divider))
			}
			build()
		}
	})
}

func (a *Page) streamStatus(p *chatPane, header bool) {
	type summary struct {
		activity chat.TurnActivity
		last     int64
		prompts  int
	}
	ui.DynamicOn(viewstate.Bind(func() summary {
		if !p.state.Busy || header != (p.list.ShownRows() == 0) {
			return summary{}
		}
		act := p.state.TurnActivity(p.list.Items(), ui.Current().Locale())
		if shouldSuppressStreamStatus(p, act) {
			return summary{}
		}
		return summary{act, p.state.LastActivity, len(p.state.Prompts)}
	}), func(s summary) {
		if s.activity.Kind != "" {
			a.turnStreamStatus(p, s.activity)
		}
	})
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

func (a *Page) turnStreamStatus(p *chatPane, act chat.TurnActivity) {
	c := ui.Current()
	locale := c.Locale()
	waiting := act.Kind == chat.TurnPrompt
	now := c.Now()
	if p.waitSince.IsZero() {
		p.waitSince = now
	}
	since := p.waitSince
	clock := ui.NewSignal(now)
	if !waiting {
		var cancel func()
		var schedule func(time.Time)
		schedule = func(at time.Time) {
			idle := at.Sub(since)
			delay := time.Second - idle%time.Second
			if act.StartedAt > 0 {
				delay = time.Second - time.Duration(max(a.now().UnixMilli()-act.StartedAt, int64(0))%1000)*time.Millisecond
			} else if idle < idleHint {
				delay = idleHint - idle
			}
			cancel = c.After(delay, func() { n := c.Now(); clock.Set(n); schedule(n) })
		}
		schedule(now)
		ui.OnCleanup(func() { cancel() })
	}
	status := func() string {
		idle := clock.Get().Sub(since)
		if !waiting && act.StartedAt <= 0 && idle >= idleHint {
			return locales.ChatWaited(act.Text, int(idle/time.Second))
		}
		return act.Text
	}
	k := widget.Of()
	tone := widget.StatusRunning
	if waiting {
		tone = widget.StatusWarning
	}
	textColor := k.Secondary
	if act.Prominent {
		textColor = k.Text
	}
	actionText, onClick := a.turnStatusAction(p, act)
	ui.Row().Key("turn-stream-status").Style(style.Width(style.Fill), style.Padding(10, 4, 4, 4), style.Gap(8), style.Align(style.Center)).Children(func() {
		if waiting {
			widget.StatusDotHollow(widget.StatusWarning, widget.StatusDotMD)
		} else {
			widget.SpinnerColored(widget.StatusColor(k, tone)).Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
		}
		t := ui.Text(status).Style(style.FontSize(widget.SizeBodyS), style.TextColor(textColor), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		if act.Prominent {
			t.Style(style.FontWeight(style.Weight(widget.WeightLabel)))
		}
		if !waiting && act.StartedAt > 0 {
			ui.Text(func() string {
				clock.Get()
				return tasks.FormatElapsedIn(locale, max(a.now().UnixMilli()-act.StartedAt, 0))
			}).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.FontFeatures("tnum"), style.TextColor(k.Secondary), style.SingleLine(true), style.NoShrink(true))
		}
		if actionText != "" && onClick != nil {
			b := ui.ButtonBase().Key("turn-stream-action").Label(actionText).Style(style.Padding(3, 8), style.Radius(widget.RadiusPill), style.Gap(2), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true))
			paintRowState(k, b)
			b.Children(func() {
				ui.Text(actionText).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.StatusTextColor(k, tone)), style.SingleLine(true))
				ui.Icon(widget.IconForward).Style(style.Width(12), style.Height(12), style.TextColor(widget.StatusTextColor(k, tone)))
			})
			b.OnClick(viewstate.Action(onClick))
		}
	})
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

const idleHint = 15 * time.Second

// queueStrip 是附着托盘内的排队消息段：首行显示排队状态与「立即打断并发送」，其下紧凑列出排队消息；不可单条撤回/删除时隐藏删除按钮并禁用点击撤回。
func (a *Page) queueStrip(p *chatPane, act chat.TurnActivity) {
	queued := p.state.Queued
	if len(queued) == 0 {
		return
	}
	k := widget.Of()
	var queueNote string
	if !p.state.Steering && p.state.Busy {
		queueNote = act.QueueNote
	}
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(widget.DockRowHeight), style.Padding(0, stripEdgeX, 0, stripContentX), style.Gap(8), style.Align(style.Center)).Children(func() {
			widget.StatusDot(widget.StatusRunning, widget.StatusDotSM)
			title := locales.ChatQueued()
			switch {
			case p.state.Steering:
				title = locales.ChatSteering()
			case len(queued) > 1:
				title = locales.ChatQueuedCount(len(queued))
			}
			ui.Text(title).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.NoShrink(true))
			if queueNote != "" {
				ui.Text("· "+queueNote).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			}
			ui.Spacer()
			if !p.state.Steering {
				steer := ui.ButtonBase().Label(locales.ChatSteerNow()).Style(style.Padding(4, 10), style.Radius(widget.RadiusPill), style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true))
				steer.Style(style.Hover(style.Background(k.Halftone)))
				steer.Children(func() {
					ui.Icon(widget.IconBolt).Style(style.Width(14), style.Height(14), style.TextColor(k.PrimaryText))
					ui.Text(locales.ChatSteerNow()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.PrimaryText))
				})
				steer.OnClick(viewstate.Action(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Steer(ctx) })
				}))
			}
		})
		for _, m := range queued {
			cancellable := m.Cancellable()
			rightPad := stripContentX
			if cancellable {
				rightPad = stripEdgeX
			}
			ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(0, stripContentX), style.Background(k.Divider))
			ui.Row().Key("queued/"+m.UUID).Style(style.Width(style.Fill), style.MinHeight(widget.DockRowHeight), style.Padding(0, rightPad, 0, stripContentX), style.Gap(8), style.Align(style.Center)).Children(func() {
				preview := ui.Text(queuedPreview(m)).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				if cancellable {
					preview.Style(style.Cursor(style.CursorPointer)).Role(ui.RoleButton).Tooltip(locales.ChatUnqueue())
					preview.OnClick(viewstate.Action(func() {
						a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, true) })
					}))
					widget.FlatButton(widget.IconDelete, locales.CommonDelete(), widget.FlatSM, widget.FlatIconSM).OnClick(viewstate.Action(func() {
						a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, false) })
					}))
				}
			})
		}
	})
}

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
