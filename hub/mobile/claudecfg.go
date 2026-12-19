package mobile

import (
	"cmp"
	"context"
	"sync"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/locales"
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

type setDefaultsParams struct {
	backendParams
	cfg.DefaultsPatch
}

// deviceDefaults 是读写默认配置的回包。Rev 在中枢内单调递增，按算出投影的先后编号：
// 回包各走各的线程，先算的可能后到，界面端收到比手上小的就不采用。
type deviceDefaults struct {
	cfg.DeviceDefaults
	Rev uint64 `json:"rev"`
}

type assistantEffortParams struct {
	backendParams
	Model string `json:"model"`
}

// assistantEffort 是手机数字助理按所选模型能选的思考强度。Ready 为假时模型清单或默认配置读不到，Levels 不作数，
// 界面端不能拿它判断已存的档位能不能用。
type assistantEffort struct {
	Ready  bool     `json:"ready"`
	Levels []string `json:"levels"`
}

type defaultsKey struct {
	backend string
	harness string
}

// defaultsCache 是一台设备上某个工具最近确认的默认配置，模型清单变了时拿它重算思考强度投影，不必让界面端把默认配置再传回来。
// 除 write 外只在主线程读写。
type defaultsCache struct {
	bound   hub.CoreSettingsBinding // 还是不是读的时候那台主机；同一台断线重连后照旧有效
	next    uint64
	applied uint64 // 0 是还没读到过
	value   coreapi.Defaults

	// write 让同一工具的写入依次进行，回执的先后即落盘的先后
	write sync.Mutex
}

// beginRead 给读取按发起顺序编号；期间有写入或后发的读取先确认时，以已确认的为准。
func (s *defaultsCache) beginRead() func(coreapi.Defaults) coreapi.Defaults {
	s.next++
	version := s.next
	return func(d coreapi.Defaults) coreapi.Defaults {
		if s.applied < version {
			s.applied, s.value = version, d
		}
		return s.value
	}
}

func (s *defaultsCache) wrote(d coreapi.Defaults) { s.beginRead()(d) }

// ModelChoice 是默认模型下拉的一项，复用 hub/chat.ModelChoice 保持跨端口径一致。
type ModelChoice = chat.ModelChoice

type modelChoices struct {
	Source             string                  `json:"source"`
	Models             []ModelChoice           `json:"models"`
	AgentModels        []cfg.AgentModel        `json:"agentModels,omitempty"`
	OrchestratorModels []cfg.OrchestratorModel `json:"orchestratorModels,omitempty"`
	// Speeds 是「默认速度」的选项（chat.DefaultSpeedChoices）；没有时不显示那一行
	Speeds []chat.MenuChoice `json:"speeds,omitempty"`
	// Effort 是按这份清单和已确认的默认配置算的思考强度投影，Rev 同 deviceDefaults.Rev；默认配置还没读到时没有这两项
	Effort *cfg.EffortConfig `json:"effort,omitempty"`
	Rev    uint64            `json:"rev,omitempty"`
}

func (c *Core) deviceCwd(backend string) (string, error) {
	x, found := c.hub.Host(backend)
	if !found {
		return "", locales.Err(locales.MobileDeviceGone)
	}
	return x.DefaultCwd, nil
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
	blocking("claudecfg.assistant_effort", func(c *Core, p assistantEffortParams) (any, error) { return c.assistantEffort(p), nil })
	blocking("claudecfg.defaults", func(c *Core, p backendParams) (any, error) {
		return c.claudeDefaults(p.Backend, p.Harness)
	})
	blocking("claudecfg.setdefaults", func(c *Core, p setDefaultsParams) (any, error) {
		return c.setClaudeDefaults(p)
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
	source, models := modelChoicesOf(c.hub.CachedModelSource(backend, harness))
	return cfg.BuildEffortConfig(c.hub.Harness(backend, harness), source, models, defaults)
}

// defaultsFor 取设备上某个工具的默认配置缓存，r 连的已经不是原来那台主机时重来。仅在主线程调用。
func (c *Core) defaultsFor(backend, harness string, r *hub.Remote) *defaultsCache {
	k := defaultsKey{backend, harness}
	s := c.defaults[k]
	if s == nil || !s.bound.Valid() {
		s = &defaultsCache{bound: r.Settings}
		c.defaults[k] = s
	}
	return s
}

// knownDefaults 返回最近确认的默认配置，没读到过时 ok 为假。仅在主线程调用。
func (c *Core) knownDefaults(backend, harness string) (d coreapi.Defaults, ok bool) {
	s := c.defaults[defaultsKey{backend, harness}]
	if s == nil || s.applied == 0 || !s.bound.Valid() {
		return coreapi.Defaults{}, false
	}
	return s.value, true
}

// assistantEffort 按数字助理选的模型算能选的思考强度；没单独选模型时跟随设备的默认模型。模型清单和默认配置缺哪份先读哪份：
// 界面端手上留着旧的一份时不会再来要，不能等它。
func (c *Core) assistantEffort(p assistantEffortParams) (out assistantEffort) {
	p.Harness = sessionproto.NormalizeHarness(p.Harness)
	var noModels, noDefaults bool
	c.Do(func() {
		source, _ := modelChoicesOf(c.hub.CachedModelSource(p.Backend, p.Harness))
		_, known := c.knownDefaults(p.Backend, p.Harness)
		noModels, noDefaults = source == cfg.ModelSourceUnknown, p.Model == "" && !known
	})
	if noModels {
		if m, err := c.modelChoices(p.Backend, p.Harness); err != nil || m.Source == cfg.ModelSourceUnknown {
			return assistantEffort{Levels: []string{}}
		}
	}
	if noDefaults {
		_, _ = c.claudeDefaults(p.Backend, p.Harness)
	}
	c.Do(func() { out = c.projectAssistantEffort(p.Backend, p.Harness, p.Model) })
	return out
}

// projectAssistantEffort 用手上的模型清单和默认配置算，缺了就是没就绪。仅在主线程调用。
func (c *Core) projectAssistantEffort(backend, h, model string) assistantEffort {
	out := assistantEffort{Levels: []string{}}
	source, models := modelChoicesOf(c.hub.CachedModelSource(backend, h))
	if source == cfg.ModelSourceUnknown {
		return out
	}
	if model == "" {
		d, ok := c.knownDefaults(backend, h)
		if !ok {
			return out
		}
		model = d.Model
	}
	out.Ready = true
	effort := cfg.BuildEffortConfig(c.hub.Harness(backend, h), source, models, coreapi.Defaults{Model: model})
	out.Levels = append(out.Levels, effort.InlineLevels...)
	return out
}

func (c *Core) nextDefaultsRev() uint64 {
	c.defaultsRev++
	return c.defaultsRev
}

// projectDefaults 拼出默认配置 d 的回包。仅在主线程调用。
func (c *Core) projectDefaults(backend, harness string, d coreapi.Defaults, cs sessionproto.CoreSettings) deviceDefaults {
	return deviceDefaults{
		DeviceDefaults: cfg.DeviceDefaults{
			Defaults: d,
			Local:    cfg.ProjectLocal(cs, c.hub.AutoCompact(backend), c.hub.DefaultCwd(backend)),
			Effort:   c.buildEffortConfig(backend, harness, d),
		},
		Rev: c.nextDefaultsRev(),
	}
}

func (c *Core) beginAutoCompactRead(backend, harness string, r *hub.Remote) func(*bool) *bool {
	if !c.hub.Harness(backend, harness).Caps.AutoCompact {
		return func(enabled *bool) *bool { return enabled }
	}
	return r.Settings.BeginAutoCompactRead()
}

func (c *Core) setClaudeDefaults(p setDefaultsParams) (deviceDefaults, error) {
	r, err := c.remote(p.Backend)
	if err != nil {
		return deviceDefaults{}, err
	}
	h := sessionproto.NormalizeHarness(p.Harness)
	var cache *defaultsCache
	c.Do(func() { cache = c.defaultsFor(p.Backend, h, r) })
	if cache == nil {
		return deviceDefaults{}, errClosed
	}
	cache.write.Lock()
	defer cache.write.Unlock()
	var finishAuto func(*bool) *bool
	c.Do(func() { finishAuto = c.beginAutoCompactRead(p.Backend, h, r) })
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	d, err := cfg.ApplyDefaults(ctx, r.CoreFor(h), p.DefaultsPatch)
	if err != nil {
		return deviceDefaults{}, err
	}
	var out deviceDefaults
	c.Do(func() {
		if !r.Settings.Valid() {
			err = locales.Err(locales.MobileDeviceGone)
			return
		}
		d.AutoCompactEnabled = finishAuto(d.AutoCompactEnabled)
		cache.wrote(d)
		c.hub.SetDefaultModel(p.Backend, h, r, d.Model)
		cs, _ := c.hub.CoreSettings(p.Backend)
		out = c.projectDefaults(p.Backend, h, d, cs)
	})
	return out, err
}

func (c *Core) claudeDefaults(backend, harness string) (deviceDefaults, error) {
	r, err := c.remote(backend)
	if err != nil {
		return deviceDefaults{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	h := sessionproto.NormalizeHarness(harness)
	var (
		finishRead     hub.FinishCoreSettings
		finishAuto     func(*bool) *bool
		finishDefaults func(coreapi.Defaults) coreapi.Defaults
	)
	c.Do(func() {
		finishRead = r.Settings.BeginRead()
		finishAuto = c.beginAutoCompactRead(backend, h, r)
		finishDefaults = c.defaultsFor(backend, h, r).beginRead()
	})
	defaults, settings, err := cfg.ReadDefaults(ctx, r.CoreFor(h))
	if err != nil {
		return deviceDefaults{}, err
	}
	var out deviceDefaults
	c.Do(func() {
		cs, valid := finishRead(settings)
		if !valid {
			err = locales.Err(locales.MobileDeviceGone)
			return
		}
		d := finishDefaults(defaults)
		d.AutoCompactEnabled = finishAuto(defaults.AutoCompactEnabled)
		out = c.projectDefaults(backend, h, d, cs)
	})
	return out, err
}

func (c *Core) setClaudeLocal(p setLocalParams) (claudeLocal, error) {
	r, err := c.remote(p.Backend)
	if err != nil {
		return claudeLocal{}, err
	}
	h := sessionproto.NormalizeHarness(p.Harness)
	patch := cfg.LocalPatch{AutoCompact: p.AutoCompact, CompactPercent: p.CompactPercent, AutoTitle: p.AutoTitle}
	var finish hub.FinishCoreSettings
	c.Do(func() {
		if p.Harness != "" && !c.hub.Harness(p.Backend, h).Caps.AutoCompact {
			patch.AutoCompact = nil
		}
		finish = r.Settings.BeginWrite()
	})
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	enabled, cs, err := cfg.ApplyPatch(ctx, r.CoreFor(h), patch)
	var res claudeLocal
	c.Do(func() {
		if !r.Settings.Valid() {
			err = locales.Err(locales.MobileDeviceGone)
			return
		}
		if enabled != nil {
			c.hub.RecordAutoCompact(p.Backend, *enabled)
		}
		if cs != nil {
			finish(*cs)
		}
		if err == nil {
			res, err = c.claudeLocal(p.Backend)
		}
	})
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
		out := modelChoices{
			Source: source, Models: models, OrchestratorModels: cfg.OrchestratorModels(models),
			AgentModels: cfg.AgentModels(c.hub.Harness(backend, h), models), Speeds: chat.DefaultSpeedChoices(models),
		}
		if d, ok := c.knownDefaults(backend, h); ok {
			out.Effort, out.Rev = new(cfg.BuildEffortConfig(c.hub.Harness(backend, h), source, models, d)), c.nextDefaultsRev()
		}
		return out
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
