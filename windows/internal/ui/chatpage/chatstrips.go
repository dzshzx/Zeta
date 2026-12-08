package chatpage

import (
	"context"
	"strconv"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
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

// chatStatus 是等待指示一行：在回答时转圈和核心给的一句（后台任务在输入栏上方的 taskStrip 里）；一轮里 idleHint 没有新动静时
// 后面写「已等待 N 秒」（同手机版的 IdleHintSeconds），每秒走一次。等你回应的卡片开着时不算：那是在等你。
func (a *Page) chatStatus(c *ui.Context, p *chatPane) {
	s := p.state
	now := c.Now()
	idle := p.wait.idle(s, now)
	if !s.Busy {
		return
	}
	k := widget.Of(c)
	waiting := len(s.Prompts) > 0
	status := s.StatusIn(c.Locale())
	if status == "" {
		if waiting {
			status = locales.TasksChatWaiting()
		} else {
			status = locales.ChatAnswering()
		}
	}
	if !waiting {
		if idle >= idleHint {
			status = locales.ChatWaited(status, int(idle/time.Second))
			c.After(time.Second - idle%time.Second)
		} else {
			c.After(idleHint - idle)
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(0, 8).Children(func() {
		if waiting {
			widget.StatusDotHollow(c, widget.StatusWarning, widget.StatusDotMD)
		} else {
			widget.Spinner(c).Size(widget.SpinnerXS, widget.SpinnerXS)
		}
		ui.Text(c, status).FontSize(widget.SizeBodyS).TextColor(k.Secondary).SingleLine()
	})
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
func (a *Page) queueStrip(c *ui.Context, p *chatPane) {
	queued := p.state.Queued
	if len(queued) == 0 {
		return
	}
	k := widget.Of(c)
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
			ui.Text(c, title).FontSize(widget.SizeBodyS).TextColor(k.Text)
			ui.Spacer(c)
			if !p.state.Steering {
				steer := ui.ButtonBase(c).Label(locales.ChatSteerNow()).Padding(5, 10).Radius(widget.RadiusPill).Gap(4).AlignItems(ui.Center).
					Cursor(ui.CursorPointer)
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
