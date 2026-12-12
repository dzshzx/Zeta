package chatpage

import (
	"context"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// modelLists 返回用于解析当前对话模型显示名的候选清单切片；批量渲染行时在循环外调用一次即可。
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

// modelDisplayName 用中枢 chat.ModelName 解析模型显示名（先查对话与设备的模型清单，查不到回退可读名或原 ID）。
func (a *Page) modelDisplayName(p *chatPane, id string) string {
	return chat.ModelName(id, a.modelLists(p)...)
}

// modelFeed 是设备页上次交给配置页的模型来源；没变就不再交。
type modelFeed struct {
	source                    *hub.ModelSource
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
	a.feedDeviceModels(cfg, s, available, ts)
}

// feedDeviceModels 把 s 的模型交给配置页，和上次交的一样时不交。
func (a *Page) feedDeviceModels(cfg *claudecfg.Page, s *hub.ModelSource, available bool, ts *DeviceModels) {
	feed := modelFeed{source: s, available: available}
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
	// models 是对话报来的模型清单（BuildModelMenu 用它解析显示名）的哈希：中转时它不进模型来源、来源代数不变。
	models uint64
}

// modelsHash 是模型清单里解析名字要用的各项的 FNV-1a 哈希（每帧都算，不分配内存）。
func modelsHash(list []chat.ModelOption) uint64 {
	h := uint64(14695981039346656037)
	add := func(s string) {
		for i := 0; i < len(s); i++ {
			h = (h ^ uint64(s[i])) * 1099511628211
		}
		h = (h ^ 0xff) * 1099511628211 // 各项之间的分隔，"ab"+"c" 与 "a"+"bc" 不同
	}
	for _, m := range list {
		add(m.Value)
		add(m.DisplayName)
		add(m.ResolvedModel)
		add(m.DefaultEffort)
		for _, level := range m.SupportedEffortLevels {
			add(level)
		}
		for _, tier := range m.SpeedTiers {
			add(tier)
		}
	}
	return h
}

type modelMenuCache struct {
	valid bool
	key   modelMenuCacheKey
	spec  chat.ModelMenuSpec
}

// modelMenu 按对话所在设备与工具用中枢 chat.BuildModelMenu 算出模型菜单与按钮状态（输入未变时复用窗格缓存）。
// 按钮上按中枢给的图标键画模型图标（同手机版 ModelButton），模型名写在悬停提示和读屏名字里；不能切换时变灰、不隐藏。
func (a *Page) modelMenu(c *ui.Context, p *chatPane) chat.ModelMenuSpec {
	id := p.src.Backend
	tool := p.tool()
	s := a.hub.ModelSourceFor(id, tool, a.hub.Remote(id), p.harness == nil)
	s.ObserveConversation(&p.harness, tool, p.state.Models)
	key := "model/" + id
	cacheKey := modelMenuCacheKey{
		source:        s,
		tool:          tool,
		reportedModel: p.state.ReportedModel,
		process:       p.state.Process,
		models:        modelsHash(p.state.Models),
	}
	if p.state.Model != nil {
		cacheKey.chosen = *p.state.Model
		cacheKey.chosenSet = true
	}
	if s != nil {
		key = s.Key()
		cacheKey.sourceGen = s.Gen()
		cacheKey.ready = s.Ready()
		cacheKey.accountWorking = s.AccountWorking()
	}
	var spec chat.ModelMenuSpec
	if p.modelMenu.valid && p.modelMenu.key == cacheKey {
		spec = p.modelMenu.spec
	} else {
		spec = s.BuildMenu(tool, p.state)
		p.modelMenu = modelMenuCache{valid: true, key: cacheKey, spec: spec}
	}
	label := locales.ClaudecfgAgentModel()
	if spec.ChosenName != "" {
		label = locales.ComposerModelDescription(spec.ChosenName)
	}
	mark := widget.ModelMarkFor(spec.IconKey)
	widget.MenuButton(c.Key(key), func(t ui.Element) {
		t.Disabled(!spec.CanOpen)
		widget.BarButton(c, t, label, func(ink ui.Color) { widget.ModelIcon(c, mark, ink) })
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
	})
	return spec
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

// menuChoices 把 items 列成模型菜单里的选项，选了就换。
func (a *Page) menuChoices(m *widget.Menu, items []chat.MenuChoice, chosen string) {
	for _, o := range items {
		if m.Choice(o.Name, o.Value == chosen) {
			value := o.Value
			a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, &value) })
		}
	}
}

// effortMenu 普通档位与特殊模式共同单选，速度和 Ultracode 独立。
func (a *Page) effortMenu(c *ui.Context, p *chatPane, m chat.ModelMenuSpec) {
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
	if icon == nil {
		icon = widget.Gauge(spec.ActiveIndex, len(spec.Levels), ultracodeOn || speed.Faster())
	}
	widget.MenuButton(c.Key("effort"), func(t ui.Element) { widget.BarIcon(c, t, icon, label) }, func(m *widget.Menu) {
		pick := func(icon *ui.SVG, name, value string) {
			if m.Pick(icon, name, value == spec.Active) {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetEffort(ctx, &value) })
			}
		}
		for i, v := range spec.Levels {
			pick(widget.Gauge(i+1, len(spec.Levels), false), claudecfg.EffortLabel(v), v)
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
			if m.Pick(speedIcon(o.Value), o.Name, o.Value == speed.Active) {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetSpeed(ctx, o.Value) })
			}
		}
		if spec.Ultracode != nil {
			icon := widget.IconUltracodeOff
			if ultracodeOn {
				icon = widget.IconUltracodeOn
			}
			if m.Toggle(icon, ultracodeName, ultracodeOn) {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetUltracode(ctx, !ultracodeOn) })
			}
		}
	})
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
