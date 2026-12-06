package mobile

import (
	"cmp"
	"context"
	"fmt"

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
type claudeLocal struct {
	AutoCompact     bool   `json:"autoCompact"`
	CompactPercent  int    `json:"compactPercent"` // 0 是 Claude Code 自己的（快满时）
	CompactPercents []int  `json:"compactPercents"`
	AutoTitle       bool   `json:"autoTitle"`
	Cwd             string `json:"cwd"` // 这台的默认工作目录：记忆、MCP、权限页按它找
}

type backendParams struct {
	Backend string `json:"backend"`
	Harness string `json:"harness"`
}

type setLocalParams struct {
	Backend        string `json:"backend"`
	AutoCompact    *bool  `json:"autoCompact"`
	CompactPercent *int   `json:"compactPercent"`
	AutoTitle      *bool  `json:"autoTitle"`
}

// ModelChoice 是默认模型下拉的一项，复用 hub/chat.ModelChoice 保持跨端口径一致。
type ModelChoice = chat.ModelChoice

// modelChoices 是 claudecfg.models 的结果。Source：harness（工具自报或后备清单）、relay（中转报的具体 ID）、
// unknown（读不到、账号正在切换：默认模型不能改）。
type modelChoices struct {
	Source string        `json:"source"`
	Models []ModelChoice `json:"models"`
}

func (c *Core) claudeLocal(backend string) (claudeLocal, error) {
	x, found := c.hub.Host(backend)
	if !found && backend != settings.Local {
		return claudeLocal{}, fmt.Errorf("no such device: %s", backend)
	}
	d := cfg.DeviceSettings(c.hub.Settings().Store(), backend)
	return claudeLocal{AutoCompact: d.AutoCompact(), CompactPercent: d.CompactPercent(), CompactPercents: cfg.CompactPercents,
		AutoTitle: d.AutoTitle(), Cwd: cmp.Or(x.DefaultCwd, x.Home)}, nil
}

func init() {
	reading("claudecfg.local", func(c *Core, p backendParams) (any, error) { return c.claudeLocal(p.Backend) })
	onLoop("claudecfg.setlocal", func(c *Core, p setLocalParams) (any, error) {
		if _, err := c.claudeLocal(p.Backend); err != nil {
			return nil, err
		}
		d := cfg.DeviceSettings(c.hub.Settings().Store(), p.Backend)
		var err error
		if p.AutoCompact != nil {
			err = d.SetAutoCompact(*p.AutoCompact)
		}
		if p.CompactPercent != nil && err == nil {
			err = d.SetCompactPercent(*p.CompactPercent)
		}
		if p.AutoTitle != nil && err == nil {
			err = d.SetAutoTitle(*p.AutoTitle)
		}
		if err != nil {
			return nil, err
		}
		return c.claudeLocal(p.Backend)
	})
	blocking("claudecfg.models", func(c *Core, p backendParams) (any, error) { return c.modelChoices(p.Backend, p.Harness) })
}

// modelChoices 复用 hub 模型来源缓存：有生效中转时是中转报的具体 ID；没有时是对应工具报的清单分好的两层
// （聊天页开着这台的同工具对话、报过清单就用它，不然经 hub 发起临时对话探测），要不到时是后备清单。
func (c *Core) modelChoices(backend, harness string) (modelChoices, error) {
	h := sessionproto.NormalizeHarness(harness)
	r, err := c.remote(backend)
	if err != nil {
		return modelChoices{}, err
	}
	unknown := modelChoices{Source: "unknown", Models: []ModelChoice{}}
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
	c.Do(func() {
		if !s.Available() {
			out, done = unknown, true
			return
		}
		if s.Catalog().Relay != "" {
			out, done = modelChoices{Source: "relay", Models: s.BuildChoices()}, true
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
			out, done = modelChoices{Source: "harness", Models: s.BuildChoices()}, true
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
		out = modelChoices{Source: "harness", Models: s.BuildChoices()}
	})
	if out.Source == "" {
		return unknown, nil
	}
	return out, nil
}
