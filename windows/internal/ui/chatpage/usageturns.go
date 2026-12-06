package chatpage

import (
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// totalsNote 是用量弹出框里累计下面的说明（同手机版的 TotalsSection）：费用是估的、有的轮次算不出费用、更早的记录没载入；
// 都没有时为空。earlier 是还没载入的更早记录条数。
func totalsNote(u usage.Usage, earlier int) string {
	var notes []string
	if u.CostEstimated {
		notes = append(notes, locales.UsageCostEstimated())
	}
	if u.CostPartial {
		notes = append(notes, locales.UsageCostPartial())
	}
	if earlier > 0 {
		notes = append(notes, locales.UsageEarlierNotCounted())
	}
	return strings.Join(notes, locales.UsageNoteSeparator())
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
	cost = "—"
	if turn.CostUSD != nil {
		cost = usage.FormatCost(*turn.CostUSD)
		if turn.CostEstimated {
			cost = "≈" + cost
		}
	}
	detail = comp.FormatTurnDetail(i18n.Locale(), turn.Tokens, showCacheRead, showCacheWrite)
	return head, cost, detail
}
