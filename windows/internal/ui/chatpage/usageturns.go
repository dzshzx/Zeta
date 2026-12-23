package chatpage

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	uiacct "github.com/dzshzx/Zeta/windows/internal/ui/accounts"
	"github.com/dzshzx/Zeta/windows/internal/ui/harnesscfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// usageButton 是用量：按钮上是上下文用了多少的单色圆环（同手机版 UsageButton，百分比在悬停提示和读屏名字里，还不知道时是空环），
// 点开是这台的订阅额度（同手机版的用量弹框，打开时数不够新就问一次）、
// 上下文、本对话累计、各轮明细（usageTurns）和压缩上下文；弹出框限高，内容多了在里面滚动，右边给滚动条留出位置。
func (a *Page) usageButton(p *chatPane, anchor ui.Element, modelKey func() *modelMenuCache, spec func() chat.ModelMenuSpec) {
	c := ui.Current()
	fraction := func() float32 {
		if f := p.state.Usage.Fraction; f != nil {
			return float32(*f)
		}
		return 0
	}
	label := viewstate.Bind(func() string {
		if f := p.state.Usage.Fraction; f != nil {
			return locales.ComposerContextPercent(int(*f * 100))
		}
		return locales.ComposerContextUsage()
	})
	open := ui.NewSignal(p.usage)
	ui.Watch(viewstate.Bind(func() bool { return p.usage }), func(v, _ bool) { open.Set(v) })
	ui.Watch(open.Get, func(v, _ bool) { p.usage = v })
	button := widget.BarButton(ui.ButtonBase().Key("usage"), locales.ComposerContextUsage(), func(ink s.Color) {
		ui.DynamicOn(viewstate.Bind(fraction), func(f float32) { widget.BarRing(f, ink) })
	}).Label(label).Tooltip(label).OnClick(viewstate.Action(func() {
		p.usage = !open.Peek()
		open.Set(p.usage)
		if r := a.hub.Remote(p.src.Backend); p.usage && r != nil {
			r.QuotaFor(p.tool()).Refresh(false)
		}
	}))
	// 让滚动区直接参与浮层的高度分配。输入框居中时，锚点一侧的空间
	// 可能小于按窗口计算的上限，只有明细收缩，压缩按钮留在浮层内。
	draw := func(panel ui.Element) {
		// 滚动区贴浮层内沿。横向留白给内容和底部操作共用，给滑块留出空间。
		const inset = 15
		k := widget.Of()
		panel.Key("usage-panel").Style(s.Width(330), s.Padding(8, 0, 12, 0), s.Gap(10))
		scroll := ui.NewScrollState()
		ui.Box().Style(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1)).Children(func() {
			widget.ScrollBody().Key("usage-body").TrackScroll(scroll).
				Style(widget.ScrollHeightLimit(520, 0.6)).
				Label(locales.ComposerUsage()).Children(func() {
				// 上留 3 DIP 保护刷新按钮焦点环，下留 12 DIP 避免末行贴边。
				ui.Column().Style(s.Width(s.Fill), s.Padding(3, inset, 12, inset), s.Gap(10)).Children(func() {
					ui.DynamicOn(viewstate.Changes(), func(uint64) { a.usageDetails(p, spec()) })
					type usageTurnsKey struct {
						summary summaryKey
						model   *modelMenuCache
					}
					chatBranch(func() usageTurnsKey { return usageTurnsKey{p.summaryKey(p.revs.Usage), modelKey()} }, func() {
						if u := p.state.Usage; len(u.Turns) > 0 || u.Background != nil {
							sp := spec()
							ui.Divider()
							usageTurns(u.Turns, u.Background, u.Total.CacheRead > 0, u.Total.CacheWrite > 0, p.state.Models, sp.LatestOptions, sp.OlderOptions)
						}
					})
				})
			})
			// 内容发生纵向溢出且尚未滚到底时，在列表底沿叠加短渐变提示仍可继续滚动，避免末行被生硬拦腰截断；
			// 右侧让出 ScrollbarGutter，不遮挡或拦截滚动条拖拽。
			ui.Show(func() bool { return scroll.MaxY() > 1 && scroll.Y() < scroll.MaxY()-1 }, func() {
				widget.Surface{
					Gradient: ui.LinearGradient{From: s.Transparent, To: k.Dialog, Angle: 180},
				}.Paint(ui.Box()).Style(s.Position(s.Absolute), s.Left(0), s.Right(widget.ScrollbarGutter), s.Bottom(0), s.Height(22))
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, inset), s.Gap(10)).Children(func() {
			ui.Divider()
			widget.SmallButton(locales.ComposerCompact()).Disabled(viewstate.Bind(func() bool { return !p.connected || p.state.Busy })).OnClick(viewstate.Action(func() {
				p.usage = false
				open.Set(false)
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Compact(ctx) })
			}))
		})
	}
	popAnchor := anchor
	if popAnchor == (ui.Element{}) {
		popAnchor = button
	}
	ui.DynamicOn(c.TitleBar().Get, func(bar ui.TitleBar) {
		// 锚定在输入栏整体外框之上并右对齐，始终向上展开，不遮挡输入框和停止/发送按钮；
		// 系统按钮覆盖在应用之上，除去它们占用的高度后再留出浮层的边距。
		ui.Popover(popAnchor, open, draw, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8, EdgeMargin: bar.Bottom + 4})
	})
}

func contextColor(k *widget.Colors, l usage.Level) s.Color {
	switch l {
	case usage.LevelCritical:
		return k.Error
	case usage.LevelWarning:
		return k.Warning
	}
	return k.Primary
}

func (a *Page) usageDetails(p *chatPane, spec chat.ModelMenuSpec) {
	if r := a.hub.Remote(p.src.Backend); r != nil {
		if q := r.QuotaFor(p.tool()); q.Shown() { // 在用中转、还不知道时没有这一节
			uiacct.QuotaDetails(q)
			ui.Divider()
		}
	}
	u := p.state.Usage
	k := widget.Of()
	contextText := cmp.Or(comp.FormatContextSummary(u), "—")
	widget.StatLine(locales.ComposerContext(), contextText)
	if u.Fraction != nil {
		widget.ProgressBar(float32(*u.Fraction), contextColor(k, u.Level), locales.ComposerContextUsage())
	}
	if notes := contextNotes(u, p.state.Models, spec.LatestOptions, spec.OlderOptions); len(notes) > 0 {
		ui.Text(strings.Join(notes, "\n")).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
	}
	if reason := strings.TrimSpace(p.state.StopReason); reason != "" {
		widget.StatLine(locales.UsageStopReason(), stopReasonLabel(reason))
	}
	if comp.ShowUsageTotals(u, p.state.Earlier) {
		ui.Divider()
		totalsTitle := locales.ComposerTotalsNoTurns()
		if len(u.Turns) > 0 {
			totalsTitle = locales.ComposerTotals(len(u.Turns))
		}
		ui.Text(totalsTitle).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightSectionTitle)))
		widget.StatLine(locales.ComposerInput(), usage.FormatTokens(u.Total.Input))
		if u.Total.CacheRead > 0 {
			widget.StatLine(locales.ComposerCacheRead(), usage.FormatTokens(u.Total.CacheRead))
			widget.StatLine(locales.ComposerCacheRate(), usage.FormatCacheHitRate(u.Total))
		}
		if u.Total.CacheWrite > 0 {
			widget.StatLine(locales.ComposerCacheWrite(), usage.FormatTokens(u.Total.CacheWrite))
		}
		if u.TotalThoughtTokens > 0 {
			widget.StatLine(locales.ComposerThoughtTokens(), usage.FormatTokens(u.TotalThoughtTokens))
		}
		widget.StatLine(locales.ComposerOutput(), usage.FormatTokens(u.Total.Output))
		widget.StatLine(locales.ComposerCost(), comp.FormatCost(u.TotalCost, u.CostEstimated))
		if u.AvgTTFTMs != nil {
			if ttft := usage.FormatTTFT(i18n.Locale(), *u.AvgTTFTMs); ttft != "" {
				widget.StatLine(locales.ComposerTTFT(), ttft)
			}
		}
		if u.TokensPerSecond != nil {
			if speed := usage.FormatSpeed(*u.TokensPerSecond); speed != "" {
				widget.StatLine(locales.ComposerOutputSpeed(), speed)
			}
		}
		if note := totalsNote(u); note != "" {
			ui.Text(note).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
		}
	}
}

// contextNotes 是用量弹出框里上下文一节的说明（同手机版 UsageControls.kt 的 ContextSection）：非默认或告警状态、
// 「模型 · 思考强度」与压缩次数；常态实测不输出多余说明。
func contextNotes(u usage.Usage, modelLists ...[]chat.ModelOption) []string {
	var notes []string
	switch {
	case u.ContextTokens == nil:
		notes = append(notes, locales.ComposerContextNotYet())
	case u.Level == usage.LevelCritical:
		notes = append(notes, locales.ComposerContextFull())
	case u.ContextEstimated:
		notes = append(notes, locales.ComposerContextEstimated())
	}
	var meta []string
	if u.Model != "" {
		meta = append(meta, chat.ModelName(u.Model, modelLists...))
	}
	if u.AppliedEffort != "" {
		meta = append(meta, locales.ComposerEffortMeta(harnesscfg.EffortLabel(u.AppliedEffort)))
	}
	if len(meta) > 0 {
		notes = append(notes, strings.Join(meta, " · "))
	}
	if u.Compactions > 0 {
		notes = append(notes, locales.ComposerCompactions(u.Compactions))
	}
	return notes
}

func stopReasonLabel(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "end_turn":
		return locales.UsageStopReasonEndTurn()
	case "max_tokens":
		return locales.UsageStopReasonMaxTokens()
	case "max_turn_requests":
		return locales.UsageStopReasonMaxTurnRequests()
	case "refusal":
		return locales.UsageStopReasonRefusal()
	case "cancelled", "canceled":
		return locales.UsageStopReasonCancelled()
	default:
		return strings.TrimSpace(reason)
	}
}

func totalsNote(u usage.Usage) string {
	var notes []string
	if u.CostPartial {
		notes = append(notes, locales.UsageCostPartial())
	}
	if u.Incomplete {
		notes = append(notes, locales.UsageEarlierNotCounted())
	}
	return strings.Join(notes, " · ")
}

const usageTurnsShown = 50

// usageTurns 是用量弹出框里的各轮明细（同手机版用量弹框的「各轮」）：新的在上，每轮一行「第 N 轮 · 用时」和费用，
// 下面一行按本对话是否产生缓存动态展示的 token 明细（全 0 轮次省略明细行）；发生缓存掉底时再附一行归因说明。不单独滚动：整个弹出框的内容一起滚。
func usageTurns(turns []usage.Turn, bg *usage.BackgroundUsage, showCacheRead, showCacheWrite bool, modelLists ...[]chat.ModelOption) {
	k := widget.Of()
	ui.Text(locales.UsageTurns()).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightSectionTitle)))
	ui.Column().Key("usage-turns").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if bg != nil {
			bgCost := comp.FormatCost(bg.CostUSD, bg.CostEstimated)
			bgDetail := comp.FormatTokensDetail(i18n.Locale(), bg.Tokens, showCacheRead, showCacheWrite)
			if bg.ThoughtTokens > 0 {
				thought := locales.UsageTurnThought(usage.FormatTokens(bg.ThoughtTokens))
				if bgDetail != "" {
					bgDetail += " · " + thought
				} else {
					bgDetail = thought
				}
			}
			ui.Column().Key("turn-background").Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				widget.StatLine(locales.UsageBackground(), bgCost)
				if bgDetail != "" {
					ui.Text(bgDetail).Style(s.FontSize(widget.SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(k.Secondary))
				}
			})
		}
		for i := len(turns) - 1; i >= max(0, len(turns)-usageTurnsShown); i-- {
			n := cmp.Or(turns[i].Number, i+1)
			head, cost, detail, cacheDrop := turnLines(n, turns[i], showCacheRead, showCacheWrite, modelLists...)
			ui.Column().Key(fmt.Sprint("turn", i)).Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				widget.StatLine(head, cost)
				if detail != "" {
					ui.Text(detail).Style(s.FontSize(widget.SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(k.Secondary))
				}
				if cacheDrop != "" {
					if prefix, rest, ok := strings.Cut(cacheDrop, " · "); ok && prefix != "" {
						ui.Spans([]ui.Span{
							{Text: prefix, Style: s.Of(s.TextColor(k.Warning))},
							{Text: " · " + rest, Style: s.Of(s.TextColor(k.Secondary))},
						}).Style(s.FontSize(widget.SizeBodyXS))
					} else {
						ui.Text(cacheDrop).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
					}
				}
			})
		}
		if len(turns) > usageTurnsShown {
			ui.Text(locales.UsageTurnsTruncated(usageTurnsShown, len(turns))).
				Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
		}
	})
}

func turnLines(n int, turn usage.Turn, showCacheRead, showCacheWrite bool, modelLists ...[]chat.ModelOption) (head, cost, detail, cacheDrop string) {
	head = locales.UsageTurn(n)
	if turn.InFlight {
		head += " · " + locales.UsageTurnInProgress()
	}
	if turn.DurationMs != nil {
		head += " · " + tasks.FormatElapsedIn(i18n.Locale(), *turn.DurationMs)
	}
	cost = comp.FormatCost(turn.CostUSD, turn.CostEstimated)
	detail = comp.FormatTurnDetail(i18n.Locale(), turn, showCacheRead, showCacheWrite)
	if turn.ThoughtTokens > 0 {
		thought := locales.UsageTurnThought(usage.FormatTokens(turn.ThoughtTokens))
		if detail != "" {
			detail += " · " + thought
		} else {
			detail = thought
		}
	}
	cacheDrop = comp.FormatTurnCacheDrop(i18n.Locale(), turn.CacheDrop, modelLists...)
	return head, cost, detail, cacheDrop
}
