package chatpage

import (
	"cmp"
	"context"
	"strings"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *Page) modelLists(p *chatPane) [][]chat.ModelOption {
	if p == nil {
		return nil
	}
	if a != nil && a.hub != nil && p.src != nil {
		return a.hub.ModelLists(p.src.Backend, p.tool(), p.state.Models)
	}
	if len(p.state.Models) > 0 {
		return [][]chat.ModelOption{p.state.Models}
	}
	return nil
}

func (a *Page) modelListsForHarness(p *chatPane, targetHarness string) [][]chat.ModelOption {
	if p == nil {
		return nil
	}
	parentTool := p.tool()
	h := sessionproto.NormalizeHarness(cmp.Or(targetHarness, parentTool))
	if h != parentTool {
		if a != nil && a.hub != nil && p.src != nil {
			return a.hub.ModelLists(p.src.Backend, h, nil)
		}
		return nil
	}
	return a.modelLists(p)
}

type agentTooltipCtx struct {
	harness        string
	harnesses      map[string]string
	lists          [][]chat.ModelOption
	listsByHarness map[string][][]chat.ModelOption
	lang           string
}

func (c agentTooltipCtx) listsFor(harness string) [][]chat.ModelOption {
	h := sessionproto.NormalizeHarness(cmp.Or(harness, c.harness))
	if h != sessionproto.NormalizeHarness(c.harness) {
		return c.listsByHarness[h]
	}
	return c.lists
}

func (a *Page) agentTooltipContext(p *chatPane) agentTooltipCtx {
	ctx := agentTooltipCtx{harness: p.tool(), lists: a.modelLists(p), lang: i18n.Locale()}
	if p != nil && p.src != nil && p.src.Conv != nil {
		ctx.harnesses = p.src.Conv.SubagentHarnesses()
		for _, rawH := range ctx.harnesses {
			h := sessionproto.NormalizeHarness(rawH)
			if h != "" && h != ctx.harness {
				if ctx.listsByHarness == nil {
					ctx.listsByHarness = map[string][][]chat.ModelOption{}
				}
				if _, ok := ctx.listsByHarness[h]; !ok {
					ctx.listsByHarness[h] = a.modelListsForHarness(p, h)
				}
			}
		}
	}
	return ctx
}

func (a *Page) subagentModelText(p *chatPane, harness, model, effort, lang string) string {
	if strings.TrimSpace(model) == "" && strings.TrimSpace(effort) == "" {
		return ""
	}
	target := cmp.Or(harness, p.tool())
	return chat.SubagentModelText(target, model, effort, lang, a.modelListsForHarness(p, target)...)
}

type modelFeed struct {
	source                    *hub.ModelSource
	descriptors               *sessionproto.HarnessInfo
	gen                       uint64
	available, pending, probe bool
}

// DeviceModels 是设备页上单个工具的配置页用着的模型来源，零值是还没交过。
type DeviceModels struct {
	models *hub.ModelSource // 配置页显示的模型来源
	probed *hub.ModelSource // 本次打开首页已经向该工具要过清单的来源
	fed    *modelFeed       // 上次交给配置页的模型来源
}

// SyncDeviceModels 把设备 x 上工具 tool 的模型来源（连接是 remote）交给设备页的配置页 cfg，ts 是这个工具交过的。
func (a *Page) SyncDeviceModels(cfg *claudecfg.Page, x sshlink.Host, tool string, remote *hub.Remote, ts *DeviceModels) {
	s := a.hub.ModelSourceFor(x.ID, tool, remote, ts.models == nil)
	if ts.models != nil && ts.models != s {
		cfg.RefreshDefaults()
	}
	ts.models = s
	available := s.Available()
	if available {
		if p := a.pane; p != nil && p.src.Backend == x.ID {
			s.ObserveConversation(&p.harness, p.tool(), p.state.Models)
		}
		if ts.probed != s && s.Probe(x.DefaultCwd) != nil {
			ts.probed = s
		}
	}
	a.feedDeviceModels(cfg, s, available, ts, x.ID)
}

func (a *Page) feedDeviceModels(cfg *claudecfg.Page, s *hub.ModelSource, available bool, ts *DeviceModels, backend string) {
	feed := modelFeed{source: s, available: available}
	// 工具描述和模型清单独立到达。中枢换一份描述时也要重新计算子代理选项。
	if descs := a.hub.Harnesses(backend); len(descs) > 0 {
		feed.descriptors = &descs[0]
	}
	if s != nil {
		feed.gen, feed.pending, feed.probe = s.Gen(), s.Pending(), s.Probing()
	}
	if ts.fed != nil && *ts.fed == feed {
		return
	}
	ts.fed = &feed
	switch {
	case !available:
		cfg.SetModelChoices(nil, claudecfg.ModelSourceUnknown, feed.pending)
	case s.Catalog().Relay != "":
		cfg.SetModelChoices(s.BuildChoices(), claudecfg.ModelSourceRelay, feed.probe)
	default:
		cfg.SetModelChoices(s.BuildChoices(), claudecfg.ModelSourceHarness, feed.probe)
	}
}

type modelMenuCacheKey struct {
	source         *hub.ModelSource
	sourceGen      uint64
	ready          bool
	accountWorking bool
	tool           string
	chosen         string
	chosenSet      bool
	reportedModel  string
	process        bool
	conv           *chat.Conversation
	reported       *chat.ModelOption
	count          int
}

type modelMenuCache struct {
	key  modelMenuCacheKey
	spec chat.ModelMenuSpec
}

// modelChoices 缓存当前设备和工具的模型菜单。对话状态中的模型切片只读，同一份清单复用同一菜单。
func (a *Page) modelChoices(p *chatPane) *modelMenuCache {
	id := p.src.Backend
	tool := p.tool()
	s := a.hub.ModelSourceFor(id, tool, a.hub.Remote(id), p.harness == nil)
	cacheKey := modelMenuCacheKey{
		source:        s,
		tool:          tool,
		reportedModel: p.state.ReportedModel,
		process:       p.state.Process,
		conv:          p.conv,
		count:         len(p.state.Models),
	}
	if len(p.state.Models) > 0 {
		cacheKey.reported = &p.state.Models[0]
	}
	if p.state.Model != nil {
		cacheKey.chosen = *p.state.Model
		cacheKey.chosenSet = true
	}
	if s != nil {
		cacheKey.sourceGen = s.Gen()
		cacheKey.ready = s.Ready()
		cacheKey.accountWorking = s.AccountWorking()
	}
	if p.modelMenu == nil || p.modelMenu.key != cacheKey {
		s.ObserveConversation(&p.harness, tool, p.state.Models)
		cacheKey.sourceGen = s.Gen()
		p.modelMenu = &modelMenuCache{key: cacheKey, spec: s.BuildMenu(tool, p.state)}
	}
	return p.modelMenu
}

// modelMenu 只在可选模型或当前模型改变时重新挂载。用量和队列推送期间打开的菜单仍能选择。
func (a *Page) modelMenu(spec chat.ModelMenuSpec, showName bool) {
	label := locales.ClaudecfgAgentModel()
	if spec.ChosenName != "" {
		label = locales.ComposerModelDescription(spec.ChosenName)
	}
	mark := widget.ModelMarkFor(spec.IconKey, spec.IconSymbol)
	key := ui.KeyM
	if !spec.CanOpen {
		key = ui.KeyUnknown
	}
	widget.MenuButtonShortcut(ui.Alt, key, func(t ui.Element) {
		t.Disabled(!spec.CanOpen)
		value := ""
		if showName {
			value = cmp.Or(spec.ChosenName, locales.ClaudecfgDefaultModel())
		}
		widget.BarChoice(t, label, value, func(ink style.Color) { widget.ModelIcon(mark, ink) })
	}, func(m *widget.Menu) {
		if !spec.Available {
			return
		}

		if len(spec.Orchestrators) > 0 {
			m.Sub("Orchestrator", menuChoiceHint(spec.Orchestrators, spec.Chosen), func(sm *widget.Menu) {
				a.menuChoices(sm, spec.Orchestrators, spec.Chosen)
			})
		}
		a.menuChoices(m, spec.Latest, spec.Chosen)
		if len(spec.Older) > 0 {
			m.Sub(locales.CommonMoreModels(), menuChoiceHint(spec.Older, spec.Chosen), func(sm *widget.Menu) {
				a.menuChoices(sm, spec.Older, spec.Chosen)
			})
		}
	}).Key("model")
}

func menuChoiceHint(items []chat.MenuChoice, chosen string) string {
	if chosen == "" {
		return ""
	}
	for _, item := range items {
		if item.Value == chosen {
			return item.Name
		}
	}
	return ""
}

func (a *Page) menuChoices(m *widget.Menu, items []chat.MenuChoice, chosen string) {
	for _, o := range items {
		m.Choice(o.Name, o.Value == chosen).OnClick(viewstate.Action(func() {
			value := o.Value
			a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, &value) })
		}))
	}
}

func (a *Page) effortMenu(p *chatPane, m chat.ModelMenuSpec) {
	spec := m.EffortMenu(p.state)
	speed := chat.BuildSpeedSpec(p.state, m.Harness, m.FallbackModel, m.LatestOptions, m.OlderOptions)
	if !spec.Visible && len(speed.Choices) == 0 {
		return
	}
	label := locales.ClaudecfgAgentEffort()
	if spec.Active != "" {
		name := claudecfg.EffortLabel(spec.Active)
		if mode := menuChoiceHint(spec.Modes, spec.Active); mode != "" {
			name = mode
		}
		label = locales.ComposerEffortChosen(name)
	}
	ultracodeOn := spec.Ultracode != nil && *spec.Ultracode
	if ultracodeOn {
		label = locales.ComposerEffortUltracode(label)
	}
	if speed.Faster() {
		label = locales.ComposerEffortSpeed(label, speed.ActiveName())
	}
	icon := effortModeIcon(spec.Active)
	if speed.Active == sessionproto.SpeedUltrafast {
		icon = widget.Gauge(spec.ActiveIndex, len(spec.Levels), 2)
	} else if icon == nil {
		bolts := 0
		if ultracodeOn || speed.Faster() {
			bolts = 1
		}
		icon = widget.Gauge(spec.ActiveIndex, len(spec.Levels), bolts)
	}
	widget.MenuButtonShortcut(ui.Ctrl|ui.Shift, ui.KeyM, func(t ui.Element) { widget.BarIcon(t, icon, label) }, func(m *widget.Menu) {
		pick := func(icon *ui.SVG, name, value string) {
			m.Pick(icon, name, value == spec.Active).OnClick(viewstate.Action(func() {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetEffort(ctx, &value) })
			}))
		}
		for i, v := range spec.Levels {
			pick(widget.Gauge(i+1, len(spec.Levels), 0), claudecfg.EffortLabel(v), v)
		}
		if len(spec.Levels) > 0 && len(spec.Modes) > 0 {
			m.Separator()
		}
		for _, mode := range spec.Modes {
			pick(effortModeIcon(mode.Value), mode.Name, mode.Value)
		}
		if (spec.Ultracode != nil || len(speed.Choices) > 0) && len(spec.Levels)+len(spec.Modes) > 0 {
			m.Separator()
		}
		for _, o := range speed.Choices {
			m.Pick(speedIcon(o.Value), o.Name, o.Value == speed.Active).OnClick(viewstate.Action(func() {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetSpeed(ctx, o.Value) })
			}))
		}
		if spec.Ultracode != nil {
			icon := widget.IconUltracodeOff
			if ultracodeOn {
				icon = widget.IconUltracodeOn
			}
			m.Toggle(icon, ultracodeName, ultracodeOn).OnClick(viewstate.Action(func() {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetUltracode(ctx, !ultracodeOn) })
			}))
		}
	}).Key("effort")
}

func speedIcon(value string) *ui.SVG {
	switch value {
	case sessionproto.SpeedStandard:
		return widget.IconUltracodeOff
	case sessionproto.SpeedUltrafast:
		return widget.IconBoltDouble
	}
	return widget.IconUltracodeOn
}

func effortModeIcon(value string) *ui.SVG {
	switch value {
	case sessionproto.CodexUltra:
		return widget.IconUltra
	case sessionproto.CodexPersistent:
		return widget.IconPersistent
	}
	return nil
}

// ultracodeName 是 Claude Code 的产品名，各语言都不翻译。
const ultracodeName = "Ultracode"
