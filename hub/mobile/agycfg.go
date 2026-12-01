package mobile

import (
	"context"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Antigravity 高级设置（~/.gemini/antigravity-cli/settings.json）的类型化核心桥入口，
// 客户端按结构化补丁提交改动，不再在界面层手拼底层配置键名或 harness 参数。

type agySettingsUpdateParams struct {
	Backend string                   `json:"backend"`
	Patch   coreapi.AgySettingsPatch `json:"patch"`
}

func init() {
	blocking("claudecfg.agy.read", func(c *Core, p backendParams) (any, error) {
		return c.agySettings(p.Backend)
	})
	blocking("claudecfg.agy.update", func(c *Core, p agySettingsUpdateParams) (any, error) {
		return c.updateAgySettings(p.Backend, p.Patch)
	})
}

func (c *Core) callAgySettings(backend string, fn func(context.Context, *coreapi.Client) (coreapi.AgySettings, error)) (coreapi.AgySettings, error) {
	r, err := c.remote(backend)
	if err != nil {
		return coreapi.AgySettings{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreTimeout)
	defer cancel()
	got, err := fn(ctx, r.CoreFor(sessionproto.HarnessAgy))
	if err != nil {
		return coreapi.AgySettings{}, err
	}
	return normalizeAgySettings(got), nil
}

func (c *Core) agySettings(backend string) (coreapi.AgySettings, error) {
	return c.callAgySettings(backend, func(ctx context.Context, client *coreapi.Client) (coreapi.AgySettings, error) {
		return client.AgySettings(ctx)
	})
}

func (c *Core) updateAgySettings(backend string, patch coreapi.AgySettingsPatch) (coreapi.AgySettings, error) {
	return c.callAgySettings(backend, func(ctx context.Context, client *coreapi.Client) (coreapi.AgySettings, error) {
		return client.UpdateAgySettings(ctx, patch)
	})
}

func normalizeAgySettings(s coreapi.AgySettings) coreapi.AgySettings {
	if s.TrustedWorkspaces == nil {
		s.TrustedWorkspaces = []string{}
	}
	return s
}
