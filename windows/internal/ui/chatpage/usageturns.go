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
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// usageButton 是用量：按钮上是上下文用了多少的单色圆环（同手机版 UsageButton，百分比在悬停提示和读屏名字里，还不知道时是空环），
// 点开是这台的订阅额度（同手机版的用量弹框，打开时数不够新就问一次）、
// 上下文、本对话累计、各轮明细（usageTurns）和压缩上下文；弹出框限高，内容多了在里面滚动，右边给滚动条留出位置。
func (a *Page) usageButton(p *chatPane, spec func() chat.ModelMenuSpec) {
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
		panel.Key("usage-panel").Style(s.Width(330), s.Padding(8, 0, 12, 0), s.Gap(10))
		ui.ScrollView().Key("usage-body").ScrollbarStyle(widget.PopupScrollbar()).
			Style(s.Width(s.Fill), s.Shrink(1), s.MaxHeight(func() s.Length { return s.Px(usagePanelHeight(c.Size().Get().Height)) })).
			Label(locales.ComposerUsage()).Children(func() {
			// 上下留 3 DIP 保护刷新按钮的焦点环。
			ui.Column().Style(s.Width(s.Fill), s.Padding(3, inset), s.Gap(10)).Children(func() {
				ui.DynamicOn(viewstate.Changes(), func(uint64) { a.usageDetails(p, spec()) })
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
	ui.DynamicOn(c.TitleBar().Get, func(bar ui.TitleBar) {
		// 系统按钮覆盖在应用之上，除去它们占用的高度后再留出浮层的边距。
		ui.Popover(button, open, draw, ui.Placement{EdgeMargin: bar.Bottom + 4})
	})
}

func usagePanelHeight(winH float32) float32 {
	if winH <= 0 {
		return 520
	}
	return min(520, winH*0.6)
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
	if notes := contextNotes(u, a.harness(p).Caps.AutoCompact, p.state.Models, spec.LatestOptions, spec.OlderOptions); len(notes) > 0 {
		ui.Text(strings.Join(notes, "\n")).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
	}
	showCacheRead := u.Total.CacheRead > 0
	showCacheWrite := u.Total.CacheWrite > 0
	if comp.ShowUsageTotals(u, p.state.Earlier) {
		ui.Divider()
		totalsTitle := locales.ComposerTotalsNoTurns()
		if len(u.Turns) > 0 {
			totalsTitle = locales.ComposerTotals(len(u.Turns))
		}
		ui.Text(totalsTitle).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightSectionTitle)))
		widget.StatLine(locales.ComposerInput(), usage.FormatTokens(u.Total.Input))
		if showCacheRead {
			widget.StatLine(locales.ComposerCacheRead(), usage.FormatTokens(u.Total.CacheRead))
			widget.StatLine(locales.ComposerCacheRate(), usage.FormatCacheHitRate(u.Total))
		}
		if showCacheWrite {
			widget.StatLine(locales.ComposerCacheWrite(), usage.FormatTokens(u.Total.CacheWrite))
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
		if note := totalsNote(u, p.state.Earlier); note != "" {
			ui.Text(note).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
		}
	}
	if len(u.Turns) > 0 {
		ui.Divider()
		usageTurns(u.Turns, showCacheRead, showCacheWrite)
	}
}

// contextNotes 是用量弹出框里上下文一节的说明（同手机版 UsageControls.kt 的 ContextSection）：非默认或告警状态、
// 「模型 · 思考强度」、「自动压缩点 · 压缩次数」（自动压缩仅 supportsAutoCompact 为真时提示）；常态实测不输出多余说明。
func contextNotes(u usage.Usage, supportsAutoCompact bool, modelLists ...[]chat.ModelOption) []string {
	off := supportsAutoCompact && u.AutoCompact != nil && !*u.AutoCompact
	var notes []string
	switch {
	case u.ContextTokens == nil:
		notes = append(notes, locales.ComposerContextNotYet())
	case off && u.Level == usage.LevelCritical:
		notes = append(notes, locales.ComposerContextFullOff())
	case off:
		notes = append(notes, locales.ComposerContextOff())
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
		meta = append(meta, locales.ComposerEffortMeta(claudecfg.EffortLabel(u.AppliedEffort)))
	}
	if len(meta) > 0 {
		notes = append(notes, strings.Join(meta, " · "))
	}
	var compact []string
	if supportsAutoCompact && u.CompactAt != nil && !off {
		at := locales.ComposerCompactAt(usage.FormatTokens(*u.CompactAt))
		if u.CompactFraction != nil {
			at = locales.ComposerCompactAtPercent(usage.FormatTokens(*u.CompactAt), int(*u.CompactFraction*100))
		}
		compact = append(compact, at)
	}
	if u.Compactions > 0 {
		compact = append(compact, locales.ComposerCompactions(u.Compactions))
	}
	if len(compact) > 0 {
		notes = append(notes, strings.Join(compact, " · "))
	}
	return notes
}

func totalsNote(u usage.Usage, earlier int) string {
	var notes []string
	if u.CostPartial {
		notes = append(notes, locales.UsageCostPartial())
	}
	if earlier > 0 {
		notes = append(notes, locales.UsageEarlierNotCounted())
	}
	return strings.Join(notes, " · ")
}

const usageTurnsShown = 50

// usageTurns 是用量弹出框里的各轮明细（同手机版用量弹框的「各轮」）：新的在上，每轮一行「第 N 轮 · 用时」和费用，
// 下面一行按本对话是否产生缓存动态展示的 token 明细（全 0 轮次省略明细行）。不单独滚动：整个弹出框的内容一起滚（usagePanelHeight）。
func usageTurns(turns []usage.Turn, showCacheRead, showCacheWrite bool) {
	k := widget.Of()
	ui.Text(locales.UsageTurns()).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightSectionTitle)))
	ui.Column().Key("usage-turns").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for i := len(turns) - 1; i >= max(0, len(turns)-usageTurnsShown); i-- {
			head, cost, detail := turnLines(i+1, turns[i], showCacheRead, showCacheWrite)
			ui.Column().Key(fmt.Sprint("turn", i)).Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				widget.StatLine(head, cost)
				if detail != "" {
					ui.Text(detail).Style(s.FontSize(widget.SizeBodyXS), s.FontFeatures("tnum"), s.TextColor(k.Secondary))
				}
			})
		}
	})
}

func turnLines(n int, turn usage.Turn, showCacheRead, showCacheWrite bool) (head, cost, detail string) {
	head = locales.UsageTurn(n)
	if turn.DurationMs != nil {
		head += " · " + tasks.FormatElapsedIn(i18n.Locale(), *turn.DurationMs)
	}
	cost = comp.FormatCost(turn.CostUSD, turn.CostEstimated)
	detail = comp.FormatTurnDetail(i18n.Locale(), turn, showCacheRead, showCacheWrite)
	return head, cost, detail
}
