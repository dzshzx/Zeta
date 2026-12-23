package chatpage

import (
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 摘要压成一行，点开后才铺开分组与计时。树外的后台代理有自己的任务入口。
func (a *Page) workspaceAgentSummary(p *chatPane) {
	m := p.crews.agents
	if !m.any() {
		return
	}
	k := widget.Of()
	open := viewstate.Action(func() { a.openWorkspace(p, wsAgents) })
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		var avatars, extras []agentPanelRow
		var active, done, waiting int
		for _, rows := range [][]agentPanelRow{m.active, m.done} {
			for _, r := range rows {
				if !r.root {
					extras = append(extras, r)
					continue
				}
				if r.active {
					active++
					if r.waiting {
						waiting++
					}
				} else {
					done++
				}
				if (r.active || active == 0) && len(avatars) < 4 {
					avatars = append(avatars, r)
				}
			}
		}
		title := ui.ButtonBase().Label(locales.WsAgentList()).Style(style.Width(style.Fill), style.Padding(3, 6), style.Align(style.Center), style.Gap(6))
		widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(title)
		title.OnClick(open).Children(func() {
			ui.Text(locales.SubagentTitle()).Style(style.Grow(1), style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
			if waiting > 0 && active > waiting && done > 0 {
				widget.Footnote(locales.SubagentsWaitingCount(waiting))
			}
			if tree := p.state.AgentTree; tree != nil && tree.AlertCount > 0 {
				widget.Badge(locales.SwarmAlertCount(tree.AlertCount), widget.StatusWarning)
			}
			ui.Icon(widget.IconForward).Style(style.Width(14), style.Height(14), style.TextColor(k.Secondary))
		})
		if len(avatars) > 0 {
			var parts []string
			if active > waiting {
				parts = append(parts, locales.WsAgentWorking(active-waiting))
			}
			if waiting > 0 && (active == waiting || done == 0) {
				parts = append(parts, locales.SubagentsWaitingCount(waiting))
			}
			if done > 0 {
				parts = append(parts, locales.WsAgentDone(done))
			}
			label := strings.Join(parts, " · ")
			b := ui.ButtonBase().Label(label).Style(style.Width(style.Fill), style.Padding(4, 6), style.Align(style.Center), style.Justify(style.Start), style.Gap(8))
			widget.Surface{Shape: widget.ShapeCompact}.PaintInteractive(b)
			b.OnClick(open).Children(func() {
				ui.Row().Style(style.Gap(3), style.NoShrink(true)).Children(func() {
					for _, r := range avatars {
						agentAvatar(r.id, 16)
					}
				})
				ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.MinWidth(0), style.Shrink(1), style.MaxLines(2), style.Ellipsis("…"))
			})
		}
		if len(extras) > 0 {
			tipCtx := a.agentTooltipContext(p)
			for _, r := range extras {
				a.agentShortcut(p, r, "summary", tipCtx)
			}
		}
	})
}

func (a *Page) workspaceAgentsBody(p *chatPane, _ *workspaceTab) {
	if p.agents.scroll == nil {
		p.agents.scroll = ui.NewScrollState()
	}
	widget.ScrollPage().TrackScroll(p.agents.scroll).Children(func() {
		widget.PageColumn().Style(style.Padding(20, 12)).Children(func() {
			type state struct {
				key    crewsKey
				active bool
				done   int
			}
			chatBranch(func() state { return state{p.crews.key, p.agents.showActive, p.agents.extraDone} }, func() { a.agentPanelList(p, p.crews.agents, true) })
		})
	})
}

func (a *Page) workspacePlanBody(p *chatPane) {
	if p.agents.planScroll == nil {
		p.agents.planScroll = ui.NewScrollState()
	}
	widget.ScrollPage().TrackScroll(p.agents.planScroll).Children(func() {
		widget.PageColumn().Style(style.Padding(20), style.Gap(16)).Children(func() {
			chatBranch(func() summaryKey { return p.summaryKey(p.revs.Todos) }, func() {
				todos := p.state.Todos
				if len(todos) == 0 {
					widget.Footnote(locales.WsAgentEmptyPlan())
					return
				}
				k := widget.Of()
				barTone := todoProgressTone(todos)
				ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
						inspectorTodoRing(todos)
						widget.RowLabel(locales.InspectorTodoTitle(), widget.SizeBodyM, k.Text).Style(style.FontWeight(style.Weight(widget.WeightSectionTitle)))
						widget.NumericValue(todoPosition(todos), k.Secondary)
					})
					widget.ProgressBar(todoRingFraction(todos), widget.StatusColor(k, barTone), locales.InspectorTodoTitle())
				})
				for _, todo := range todos {
					inspectorTodoRow(todo)
				}
			})
		})
	})
}
