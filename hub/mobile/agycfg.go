package mobile

import (
	"context"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Antigravity 高级设置（~/.gemini/antigravity-cli/settings.json）的类型化核心桥入口，
// 客户端按结构化补丁提交改动，不再在界面层手拼底层配置键名或 harness 参数。

type agySettingsReadParams struct {
	Backend string `json:"backend"`
}

type agySettingsUpdateParams struct {
	Backend string                   `json:"backend"`
	Patch   coreapi.AgySettingsPatch `json:"patch"`
}

func init() {
	blocking("claudecfg.agy.read", func(c *Core, p agySettingsReadParams) (any, error) {
		return c.agySettings(p.Backend)
	})
	blocking("claudecfg.agy.update", func(c *Core, p agySettingsUpdateParams) (any, error) {
		return c.updateAgySettings(p.Backend, p.Patch)
	})
}

func (c *Core) agySettings(backend string) (coreapi.AgySettings, error) {
	r, err := c.remote(backend)
	if err != nil {
		return coreapi.AgySettings{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	got, err := r.CoreFor(sessionproto.HarnessAgy).AgySettings(ctx)
	if err != nil {
		return coreapi.AgySettings{}, err
	}
	return normalizeAgySettings(got), nil
}

func (c *Core) updateAgySettings(backend string, patch coreapi.AgySettingsPatch) (coreapi.AgySettings, error) {
	r, err := c.remote(backend)
	if err != nil {
		return coreapi.AgySettings{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	got, err := r.CoreFor(sessionproto.HarnessAgy).UpdateAgySettings(ctx, patch)
	if err != nil {
		return coreapi.AgySettings{}, err
	}
	return normalizeAgySettings(got), nil
}

func normalizeAgySettings(s coreapi.AgySettings) coreapi.AgySettings {
	if s.TrustedWorkspaces == nil {
		s.TrustedWorkspaces = []string{}
	}
	return s
}
