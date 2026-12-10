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
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// usageButton 是用量：按钮上是上下文用了多少的单色圆环（同手机版 UsageButton，百分比在悬停提示和读屏名字里，还不知道时是空环），
// 点开是这台的订阅额度（同手机版的用量弹框，打开时数不够新就问一次）、
// 上下文、本对话累计、各轮明细（usageTurns）和压缩上下文；弹出框限高，内容多了在里面滚动，右边给滚动条留出位置。
func (a *Page) usageButton(c *ui.Context, p *chatPane, spec chat.ModelMenuSpec) {
	u := p.state.Usage
	label := locales.ComposerContextUsage()
	var fraction float32
	if u.Fraction != nil {
		label = locales.ComposerContextPercent(int(*u.Fraction * 100))
		fraction = float32(*u.Fraction)
	}
	button := widget.BarButton(c, ui.ButtonBase(c.Key("usage")), label, func(ink ui.Color) { widget.BarRing(c, fraction, ink) }).OnClick(func() {
		p.usage = !p.usage
		if r := a.hub.Remote(p.src.Backend); p.usage && r != nil {
			r.QuotaFor(p.tool()).Refresh(false)
		}
	})
	ui.Popover(c.Key("usage-panel"), button, &p.usage, func() {
		_, winH := c.Size()
		ui.Column(c).Width(320).Padding(4, 8, 8, 8).Gap(10).Children(func() {
			ui.Scroll(c.Key("usage-body")).FillWidth().MaxHeight(usagePanelHeight(winH)).Label(locales.ComposerUsage()).Children(func() {
				// 滚动区内层四周留白：上下左 3 DIP 保护刷新按钮焦点环不被裁切，右留滚动条轨宽避免遮挡数字。
				ui.Column(c).FillWidth().Padding(3, widget.ScrollbarTrack, 3, 3).Gap(10).Children(func() { a.usageDetails(c, p, spec) })
			})
			// 与上方滚动区内容左对齐，右侧不额外扣出滚动条宽，避免分隔线右侧悬空。
			ui.Column(c).FillWidth().Padding(0, 3, 0, 3).Gap(10).Children(func() {
				ui.Divider(c)
				widget.SmallButton(c, locales.ComposerCompact()).Disabled(!p.connected || p.state.Busy).OnClick(func() {
					p.usage = false
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Compact(ctx) })
				})
			})
		})
	})
}

// usagePanelHeight 是用量弹出框里能滚动的那一段最高多高：不超过 520，窗口矮时不超过窗口的 60%，
// 额度、上下文、累计、各轮多了在里面滚动，「压缩上下文」留在底下不跟着滚走。
func usagePanelHeight(winH float32) float32 {
	if winH <= 0 {
		return 520
	}
	return min(520, winH*0.6)
}

// contextColor 是上下文用量按程度的颜色：快满了红、该注意了黄、平时是主色。用量弹出框里的进度条用它（输入栏的圆环同底栏一样单色）。
func contextColor(k *widget.Colors, l usage.Level) ui.Color {
	switch l {
	case usage.LevelCritical:
		return k.Error
	case usage.LevelWarning:
		return k.Warning
	}
	return k.Primary
}

// usageDetails 是用量弹出框的内容。
func (a *Page) usageDetails(c *ui.Context, p *chatPane, spec chat.ModelMenuSpec) {
	if r := a.hub.Remote(p.src.Backend); r != nil {
		if q := r.QuotaFor(p.tool()); q.Shown() { // 在用中转、还不知道时没有这一节
			uiacct.QuotaDetails(c, q)
			ui.Divider(c)
		}
	}
	u := p.state.Usage
	k := widget.Of(c)
	contextText := cmp.Or(comp.FormatContextSummary(u), "—")
	widget.StatLine(c, locales.ComposerContext(), contextText)
	if u.Fraction != nil {
		widget.ProgressBar(c, float32(*u.Fraction), contextColor(k, u.Level), locales.ComposerContextUsage())
	}
	if notes := contextNotes(u, a.harness(p).Caps.AutoCompact, p.state.Models, spec.LatestOptions, spec.OlderOptions); len(notes) > 0 {
		ui.Text(c, strings.Join(notes, "\n")).FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
	}
	showCacheRead := u.Total.CacheRead > 0
	showCacheWrite := u.Total.CacheWrite > 0
	if comp.ShowUsageTotals(u, p.state.Earlier) {
		ui.Divider(c)
		totalsTitle := locales.ComposerTotalsNoTurns()
		if len(u.Turns) > 0 {
			totalsTitle = locales.ComposerTotals(len(u.Turns))
		}
		ui.Text(c, totalsTitle).FontSize(widget.SizeBodyS).Bold()
		widget.StatLine(c, locales.ComposerInput(), usage.FormatTokens(u.Total.Input))
		if showCacheRead {
			widget.StatLine(c, locales.ComposerCacheRead(), usage.FormatTokens(u.Total.CacheRead))
			widget.StatLine(c, locales.ComposerCacheRate(), usage.FormatCacheHitRate(u.Total))
		}
		if showCacheWrite {
			widget.StatLine(c, locales.ComposerCacheWrite(), usage.FormatTokens(u.Total.CacheWrite))
		}
		widget.StatLine(c, locales.ComposerOutput(), usage.FormatTokens(u.Total.Output))
		widget.StatLine(c, locales.ComposerCost(), comp.FormatCost(u.TotalCost, u.CostEstimated))
		if note := totalsNote(u, p.state.Earlier); note != "" {
			ui.Text(c, note).FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
		}
	}
	if len(u.Turns) > 0 {
		ui.Divider(c)
		usageTurns(c, u.Turns, showCacheRead, showCacheWrite)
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

// totalsNote 是用量弹出框里累计下面的说明（同手机版的 TotalsSection）：有的轮次未计费、未含更早历史；
// 都没有时为空。earlier 是还没载入的更早记录条数。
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

// usageTurnsShown 是各轮明细最多列几轮（同手机版）：太长的对话只列最近的。
const usageTurnsShown = 50

// usageTurns 是用量弹出框里的各轮明细（同手机版用量弹框的「各轮」）：新的在上，每轮一行「第 N 轮 · 用时」和费用，
// 下面一行按本对话是否产生缓存动态展示的 token 明细（全 0 轮次省略明细行）。不单独滚动：整个弹出框的内容一起滚（usagePanelHeight）。
func usageTurns(c *ui.Context, turns []usage.Turn, showCacheRead, showCacheWrite bool) {
	k := widget.Of(c)
	ui.Text(c, locales.UsageTurns()).FontSize(widget.SizeBodyS).Bold()
	ui.Column(c.Key("usage-turns")).FillWidth().Gap(8).Children(func() {
		for i := len(turns) - 1; i >= max(0, len(turns)-usageTurnsShown); i-- {
			head, cost, detail := turnLines(i+1, turns[i], showCacheRead, showCacheWrite)
			ui.Column(c.Key(fmt.Sprint("turn", i))).FillWidth().Gap(2).Children(func() {
				widget.StatLine(c, head, cost)
				if detail != "" {
					ui.Text(c, detail).FontSize(widget.SizeBodyXS).FontFeatures("tnum").TextColor(k.Secondary)
				}
			})
		}
	})
}

// turnLines 是第 n 轮的三段字：「第 n 轮 · 用时」、费用（估的带 ≈，算不出是 —）、token 明细（全 0 时为空）。
func turnLines(n int, turn usage.Turn, showCacheRead, showCacheWrite bool) (head, cost, detail string) {
	head = locales.UsageTurn(n)
	if turn.DurationMs != nil {
		head += " · " + tasks.FormatElapsedIn(i18n.Locale(), *turn.DurationMs)
	}
	cost = comp.FormatCost(turn.CostUSD, turn.CostEstimated)
	detail = comp.FormatTurnDetail(i18n.Locale(), turn.Tokens, showCacheRead, showCacheWrite)
	return head, cost, detail
}
