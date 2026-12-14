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
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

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
	cs, _ := c.hub.CoreSettings(backend)
	return cfg.ProjectLocal(cs, c.hub.AutoCompact(backend), cwd), nil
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
		cwd string
		err error
	)
	c.Do(func() {
		cwd, err = c.deviceCwd(backend)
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
	var finishRead hub.FinishSettingsRead
	c.Do(func() { finishRead = r.Settings.BeginRead() })
	dd, err := cfg.ReadDefaults(ctx, r.CoreFor(h), cwd)
	if err != nil {
		return cfg.DeviceDefaults{}, err
	}
	c.Do(func() {
		var valid bool
		dd.CoreSettings, valid = finishRead(dd.CoreSettings)
		if !valid {
			err = locales.Err(locales.MobileDeviceGone)
			return
		}
		if c.hub.Harness(backend, h).Caps.AutoCompact {
			enabled := dd.Defaults.AutoCompactEnabled == nil || *dd.Defaults.AutoCompactEnabled
			c.hub.RecordAutoCompact(backend, enabled)
		}
		dd.Local = cfg.ProjectLocal(dd.CoreSettings, c.hub.AutoCompact(backend), c.hub.DefaultCwd(backend))
		dd.Effort = c.buildEffortConfig(backend, h, dd.Defaults)
	})
	return dd, err
}

func (c *Core) setClaudeLocal(p setLocalParams) (claudeLocal, error) {
	var (
		cwd                 string
		supportsAutoCompact bool
		fallbackAutoCompact *bool
		err                 error
	)
	h := sessionproto.NormalizeHarness(p.Harness)
	c.Do(func() {
		cwd, err = c.deviceCwd(p.Backend)
		if err != nil {
			return
		}
		fallbackAutoCompact = c.hub.AutoCompact(p.Backend)
		if p.Harness != "" {
			supportsAutoCompact = c.hub.Harness(p.Backend, h).Caps.AutoCompact
		} else {
			supportsAutoCompact = true
		}
	})
	if err != nil {
		return claudeLocal{}, err
	}
	r, err := c.remote(p.Backend)
	if err != nil {
		return claudeLocal{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	var finishRead hub.FinishSettingsRead
	if p.CompactPercent == nil && p.AutoTitle == nil {
		c.Do(func() { finishRead = r.Settings.BeginRead() })
	}
	res, cs, err := cfg.ApplyPatch(ctx, r.CoreFor(h), cwd, supportsAutoCompact, fallbackAutoCompact, cfg.LocalPatch{
		AutoCompact:    p.AutoCompact,
		CompactPercent: p.CompactPercent,
		AutoTitle:      p.AutoTitle,
	})
	if err == nil {
		c.Do(func() {
			if finishRead != nil {
				var valid bool
				cs, valid = finishRead(cs)
				if !valid {
					err = locales.Err(locales.MobileDeviceGone)
					return
				}
				res = cfg.ProjectLocal(cs, &res.AutoCompact, c.hub.DefaultCwd(p.Backend))
			} else if !r.Settings.Written(cs) {
				err = locales.Err(locales.MobileDeviceGone)
				return
			}
			if supportsAutoCompact {
				c.hub.RecordAutoCompact(p.Backend, res.AutoCompact)
			}
		})
	}
	return res, err
}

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
