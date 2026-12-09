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

// chatStatus 是输入栏上方的运行状态条：由中枢的 TurnActivity 统一给出当前轮次被什么占用（执行工具、思考、等子代理/后台命令、
// 系统操作或流式回复）。当下方已有确认卡、消息流中对应工作组可见或上方 taskStrip 已展示同一来源时，展示层抑制重复播报；
// 高关注阻塞态用浅状态底色条带突出显示当前步骤、等宽弱字秒表与定位/查看入口；普通流式出字或短暂等首字保持轻量单行。
func (a *Page) chatStatus(c *ui.Context, p *chatPane, act chat.TurnActivity, taskShown bool, taskInfo taskStripInfo) {
	s := p.state
	now := c.Now()
	idle := p.wait.idle(s, now)
	if !s.Busy {
		return
	}
	if shouldSuppressChatStatus(p, act, taskShown, taskInfo) {
		return
	}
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
	if !act.Prominent {
		a.chatStatusCompact(c, status)
		return
	}
	a.chatStatusBar(c, p, act, status, elapsedText, waiting)
}

// shouldSuppressChatStatus 判断当前运行状态条是否与界面已有承载物重复，避免多处重复播报。
func shouldSuppressChatStatus(p *chatPane, act chat.TurnActivity, taskShown bool, taskInfo taskStripInfo) bool {
	if act.Kind == chat.TurnPrompt && len(p.state.Prompts) > 0 {
		return true
	}
	if act.Target == chat.TurnTargetWork && p.list.WorkRunningVisible(act.WorkRow) {
		return true
	}
	if taskShown && taskStripMatchesTurn(p.state, taskInfo, act.Target) {
		return true
	}
	return false
}

// taskStripMatchesTurn 报告当前已渲染的 taskStrip 是否覆盖了 act.Target 对应的后台运行来源。
func taskStripMatchesTurn(s chat.State, info taskStripInfo, target chat.TurnActivityTarget) bool {
	switch target {
	case chat.TurnTargetAgentTree:
		return info.direct == stripDirectAgentTree || (info.direct == stripDirectTasks && hasAgentTreeEntry(s))
	case chat.TurnTargetSwarm:
		return info.direct == stripDirectSwarm || (info.direct == stripDirectTasks && hasSwarmEntry(s.Swarm))
	case chat.TurnTargetTasks:
		return info.direct == stripDirectTasks && s.ActiveBackgroundCount() > 0
	}
	return false
}

func (a *Page) turnElapsedText(c *ui.Context, act chat.TurnActivity, waiting bool, locale string) string {
	if waiting || act.StartedAt <= 0 {
		return ""
	}
	ms := max(a.now().UnixMilli()-act.StartedAt, 0)
	c.After(time.Second - time.Duration(ms%1000)*time.Millisecond)
	return tasks.FormatElapsedIn(locale, ms)
}

func (a *Page) chatStatusCompact(c *ui.Context, status string) {
	k := widget.Of(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 8).Children(func() {
		widget.SpinnerColored(c, widget.StatusColor(k, widget.StatusRunning)).Size(widget.SpinnerXS, widget.SpinnerXS)
		ui.Text(c, status).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
	})
}

func (a *Page) chatStatusBar(c *ui.Context, p *chatPane, act chat.TurnActivity, status, elapsed string, waiting bool) {
	k := widget.Of(c)
	tone := widget.StatusRunning
	if waiting {
		tone = widget.StatusWarning
	}
	actionText, onClick := a.turnStatusAction(p, act)
	surf := widget.Surface{Shape: widget.ShapeRow, Fill: widget.StatusFill(k, tone), Edge: widget.StatusEdge(k, tone)}
	drawContent := func() {
		if waiting {
			widget.StatusDotHollow(c, widget.StatusWarning, widget.StatusDotMD)
		} else {
			widget.SpinnerColored(c, widget.StatusColor(k, tone)).Size(widget.SpinnerSM, widget.SpinnerSM)
		}
		ui.Text(c, status).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).
			SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if elapsed != "" {
			ui.Text(c, elapsed).Font(widget.Mono).FontSize(widget.SizeBodyXS).FontFeatures("tnum").
				TextColor(k.Secondary).SingleLine().Shrink(0)
		}
		if actionText != "" {
			ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, actionText).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).
					TextColor(widget.StatusTextColor(k, tone)).SingleLine()
				ui.Icon(c, widget.IconForward).Size(14, 14).TextColor(widget.StatusTextColor(k, tone))
			})
		}
	}
	if onClick != nil {
		b := surf.PaintInteractive(c, ui.ButtonBase(c).Label(status).FillWidth().MinHeight(38).
			Padding(6, 12).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).FocusRingOffset(-2))
		b.Children(drawContent)
		b.OnClick(onClick)
		return
	}
	surf.Paint(ui.Row(c)).FillWidth().MinHeight(38).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(drawContent)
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

// queueStrip 是输入栏上方的排队条（同手机版 QueueStrip.kt）：回答中发的消息排在这里。点正文撤回到输入框接着改，
// 「立即插话」把排队的马上送进这一轮，「删除」撤回不要。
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
	panel(c, func() {
		ui.Row(c).Padding(3, stripEdgeX, 3, stripContentX).Gap(8).AlignItems(ui.Center).Children(func() {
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
				steer := ui.ButtonBase(c).Label(locales.ChatSteerNow()).Padding(5, 10).Radius(widget.RadiusPill).Gap(4).AlignItems(ui.Center).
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
		for i, m := range queued {
			if i > 0 {
				ui.Box(c).Height(1).Margin(0, stripContentX).Background(k.Divider)
			}
			ui.Row(c.Key("queued/"+m.UUID)).Padding(2, stripEdgeX, 2, stripContentX).Gap(8).AlignItems(ui.Center).Children(func() {
				preview := ui.Text(c, queuedPreview(m)).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").
					Grow(1).MinWidth(0).Cursor(ui.CursorPointer).Role(ui.RoleButton).Tooltip(locales.ChatUnqueue())
				preview.OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, true) })
				})
				widget.FlatButton(c, widget.IconDelete, locales.CommonDelete(), widget.FlatMD, widget.FlatIconMD).OnClick(func() {
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, m.UUID, false) })
				})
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
	// stripPadY 是面板上下留白，单行 32 DIP 控件配上左右同距时与 ShapeComposer 外框同心。
	stripPadY float32 = 6
	// stripEdgeX 是面板里悬停区与行尾圆钮到左右外框的留白，与 stripPadY 一致。
	stripEdgeX float32 = 6
	// stripContentX 是面板内图标、正文与分隔线的统一左右对齐边距。
	stripContentX float32 = 14
)

// panel 是输入栏一带的一块面板，和输入栏一样（Composer.kt）：淡灰底、细边、大平滑圆角、淡淡的阴影；
// 启用 Clip 保证悬停底色与列表内容不越出圆角外框。
func panel(c *ui.Context, fn func()) {
	k := widget.Of(c)
	widget.Surface{Shape: widget.ShapeComposer, Fill: k.Field, Edge: k.Edge}.Paint(ui.Column(c)).FillWidth().Clip().Padding(stripPadY, 0).Gap(2).
		Shadow(0, 2, 16, 0, k.PanelShadow).Children(fn)
}
