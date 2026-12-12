package mobile

import (
	"cmp"
	"context"
	"fmt"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 设置里一台设备的「Claude Code 配置」（同桌面版 windows/internal/ui/claudecfg）。那台主机上的配置（config.*、system.*）
// 界面经 core 直接转给核心；这里只有中枢自己管的：客户端本地存的自动压缩、压缩时机、自动标题（hub/claudecfg），
// 默认模型下拉的清单（复用 hub 模型来源缓存），和要等得比 core 的 60 秒久的几个慢方法。

// claudeLocal 是方法 claudecfg.local 的结果。
type claudeLocal = cfg.LocalSettings

type backendParams struct {
	Backend string `json:"backend"`
	Harness string `json:"harness"`
}

type setLocalParams struct {
	Backend        string `json:"backend"`
	Harness        string `json:"harness"`
	AutoCompact    *bool  `json:"autoCompact"`
	CompactPercent *int   `json:"compactPercent"`
	AutoTitle      *bool  `json:"autoTitle"`
}

type effortConfigParams struct {
	Backend  string           `json:"backend"`
	Harness  string           `json:"harness"`
	Defaults coreapi.Defaults `json:"defaults"`
}

// ModelChoice 是默认模型下拉的一项，复用 hub/chat.ModelChoice 保持跨端口径一致。
type ModelChoice = chat.ModelChoice

// modelChoices 是 claudecfg.models 的结果。Source：harness（工具自报或后备清单）、relay（中转报的具体 ID）、
// unknown（读不到、账号正在切换：默认模型不能改）。OrchestratorModels 为过滤预设并规范好思考强度档位后的编排可选模型。
type modelChoices struct {
	Source             string                  `json:"source"`
	Models             []ModelChoice           `json:"models"`
	AgentModels        []cfg.AgentModel        `json:"agentModels,omitempty"`
	OrchestratorModels []cfg.OrchestratorModel `json:"orchestratorModels,omitempty"`
	// Speeds 是「默认速度」的选项（chat.DefaultSpeedChoices）；没有时不显示那一行
	Speeds []chat.MenuChoice `json:"speeds,omitempty"`
}

func (c *Core) deviceCwd(backend string) (string, error) {
	x, found := c.hub.Host(backend)
	if !found && backend != settings.Local {
		return "", fmt.Errorf("no such device: %s", backend)
	}
	return cmp.Or(x.DefaultCwd, x.Home), nil
}

func (c *Core) claudeLocal(backend string) (claudeLocal, error) {
	cwd, err := c.deviceCwd(backend)
	if err != nil {
		return claudeLocal{}, err
	}
	d := cfg.DeviceSettings(c.hub.Settings().Store(), backend)
	return cfg.ReadLocal(d, cwd), nil
}

func init() {
	reading("claudecfg.local", func(c *Core, p backendParams) (any, error) { return c.claudeLocal(p.Backend) })
	reading("claudecfg.effort", func(c *Core, p effortConfigParams) (any, error) { return c.effortConfig(p), nil })
	blocking("claudecfg.defaults", func(c *Core, p backendParams) (any, error) {
		return c.claudeDefaults(p.Backend, p.Harness)
	})
	blocking("claudecfg.setlocal", func(c *Core, p setLocalParams) (any, error) {
		return c.setClaudeLocal(p)
	})
	blocking("claudecfg.models", func(c *Core, p backendParams) (any, error) { return c.modelChoices(p.Backend, p.Harness) })
}

func modelChoicesOf(s *hub.ModelSource) (string, []ModelChoice) {
	if s == nil || !s.Available() {
		return cfg.ModelSourceUnknown, nil
	}
	if s.Catalog().Relay != "" {
		return cfg.ModelSourceRelay, s.BuildChoices()
	}
	return cfg.ModelSourceHarness, s.BuildChoices()
}

func (c *Core) buildEffortConfig(backend, harness string, defaults coreapi.Defaults) cfg.EffortConfig {
	h := sessionproto.NormalizeHarness(harness)
	info := c.hub.Harness(backend, h)
	source, models := modelChoicesOf(c.hub.CachedModelSource(backend, h))
	return cfg.BuildEffortConfig(info, source, models, defaults)
}

func (c *Core) effortConfig(p effortConfigParams) cfg.EffortConfig {
	return c.buildEffortConfig(p.Backend, p.Harness, p.Defaults)
}

func (c *Core) claudeDefaults(backend, harness string) (cfg.DeviceDefaults, error) {
	var (
		cwd   string
		store *settings.Store
		err   error
	)
	c.Do(func() {
		cwd, err = c.deviceCwd(backend)
		store = c.hub.Settings().Store()
	})
	if err != nil {
		return cfg.DeviceDefaults{}, err
	}
	r, err := c.remote(backend)
	if err != nil {
		return cfg.DeviceDefaults{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	h := sessionproto.NormalizeHarness(harness)
	dd, err := cfg.ReadDefaults(ctx, r.CoreFor(h), cfg.DeviceSettings(store, backend), cwd)
	if err != nil {
		return cfg.DeviceDefaults{}, err
	}
	c.Do(func() {
		dd.Effort = c.buildEffortConfig(backend, h, dd.Defaults)
	})
	return dd, nil
}

func (c *Core) setClaudeLocal(p setLocalParams) (claudeLocal, error) {
	var (
		cwd                 string
		store               *settings.Store
		supportsAutoCompact bool
		r                   *hub.Remote
		err                 error
	)
	hasHarness := p.Harness != ""
	h := sessionproto.NormalizeHarness(p.Harness)
	c.Do(func() {
		cwd, err = c.deviceCwd(p.Backend)
		if err != nil {
			return
		}
		store = c.hub.Settings().Store()
		if hasHarness {
			supportsAutoCompact = c.hub.Harness(p.Backend, h).Caps.AutoCompact
			if supportsAutoCompact {
				r = c.hub.Remote(p.Backend)
			}
		}
	})
	if err != nil {
		return claudeLocal{}, err
	}
	var coreClient *coreapi.Client
	if r != nil {
		coreClient = r.CoreFor(h)
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	return cfg.SetLocal(ctx, coreClient, cfg.DeviceSettings(store, p.Backend), cwd, supportsAutoCompact, cfg.LocalPatch{
		AutoCompact:    p.AutoCompact,
		CompactPercent: p.CompactPercent,
		AutoTitle:      p.AutoTitle,
	})
}

// modelChoices 复用 hub 模型来源缓存：有生效中转时是中转报的具体 ID；没有时是对应工具报的清单分好的两层
// （聊天页开着这台的同工具对话、报过清单就用它，不然经 hub 发起临时对话探测），要不到时是后备清单。
func (c *Core) modelChoices(backend, harness string) (modelChoices, error) {
	h := sessionproto.NormalizeHarness(harness)
	r, err := c.remote(backend)
	if err != nil {
		return modelChoices{}, err
	}
	unknown := modelChoices{Source: cfg.ModelSourceUnknown, Models: []ModelChoice{}}
	ctx, cancel := context.WithTimeout(context.Background(), hub.ModelsTimeout)
	defer cancel()

	var (
		s       *hub.ModelSource
		waitCat <-chan struct{}
	)
	c.Do(func() {
		s = c.hub.ModelSourceFor(backend, h, r, true)
		waitCat = s.CatalogDone()
	})
	if s == nil {
		return unknown, nil
	}
	if waitCat != nil {
		select {
		case <-waitCat:
		case <-ctx.Done():
			return unknown, nil
		}
	}

	var (
		out       modelChoices
		done      bool
		waitProbe <-chan struct{}
	)
	build := func() modelChoices {
		source, models := modelChoicesOf(s)
		if source == cfg.ModelSourceUnknown {
			return unknown
		}
		return modelChoices{
			Source: source, Models: models, OrchestratorModels: cfg.OrchestratorModels(models),
			AgentModels: cfg.AgentModels(c.hub.Harness(backend, h), models), Speeds: chat.DefaultSpeedChoices(models),
		}
	}
	c.Do(func() {
		if !s.Available() {
			out, done = unknown, true
			return
		}
		if s.Catalog().Relay != "" {
			out, done = build(), true
			return
		}
		if ch := c.hub.Conv(c.hub.ForegroundID()); ch != nil && ch.Backend == backend && ch.Conv != nil {
			st := ch.Conv.State()
			s.ObserveConversation(nil, st.Harness, st.Models)
		}
		if len(s.HarnessModels()) == 0 {
			var cwd string
			if x, ok := c.hub.Host(backend); ok {
				cwd = cmp.Or(x.DefaultCwd, x.Home)
			}
			waitProbe = s.Probe(cwd)
		}
		if waitProbe == nil {
			out, done = build(), true
		}
	})
	if done {
		return out, nil
	}
	select {
	case <-waitProbe:
	case <-ctx.Done():
	}
	c.Do(func() {
		out = build()
	})
	if out.Source == "" {
		return unknown, nil
	}
	return out, nil
}
