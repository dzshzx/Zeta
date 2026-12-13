package coreapi

import (
	"context"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 这一组是 docs/core.md「主机」的 system.* 方法：这台主机的负载、闲置超时和 Claude Code 版本。

// CPU 是这台主机整机的 CPU 负载（helper/cpu.go）。
type CPU struct {
	Percent *int `json:"percent"` // 忙碌百分比（0～100），读不了 /proc/stat 时为 nil
	Cores   int  `json:"cores"`   // 逻辑核数
}

// CPU 读这台主机的 CPU 负载，最多等 0.1 秒（system.cpu）。
func (cl *Client) CPU(ctx context.Context) (CPU, error) {
	return get[CPU](ctx, cl.c, "system.cpu", nil)
}

// Settings 读这台主机核心持有的主机级设置（system.settings）。
func (cl *Client) Settings(ctx context.Context) (sessionproto.CoreSettings, error) {
	return get[sessionproto.CoreSettings](ctx, cl.c, "system.settings", nil)
}

// SetSettings 按补丁改这台主机核心持有的主机级设置，返回改后的快照并推送给订阅客户端（system.set_settings）。
func (cl *Client) SetSettings(ctx context.Context, patch sessionproto.CoreSettingsPatch) (sessionproto.CoreSettings, error) {
	p := params{}
	if patch.DefaultHarness != nil {
		p["default_harness"] = *patch.DefaultHarness
	}
	if patch.AutoTitle != nil {
		p["auto_title"] = *patch.AutoTitle
	}
	if patch.AutoCompactPercent != nil {
		p["auto_compact_percent"] = *patch.AutoCompactPercent
	}
	if patch.DefaultCwd != nil {
		p["default_cwd"] = *patch.DefaultCwd
	}
	if patch.IdleMinutes != nil {
		p["idle_minutes"] = *patch.IdleMinutes
	}
	if patch.IfUnset {
		p["if_unset"] = true
	}
	return get[sessionproto.CoreSettings](ctx, cl.c, "system.set_settings", p)
}

// WatchSettings 订阅（watch 为真）或退订这台主机核心设置的变更推送（system.settings_watch）。
func (cl *Client) WatchSettings(ctx context.Context, watch bool) error {
	return call(ctx, cl.c, "system.settings_watch", params{"watch": watch})
}

// ClaudeUpdate 是在主机上跑一次 CLI 安装或更新的结果。
type ClaudeUpdate struct {
	OK      bool   `json:"ok"`             // 命令退出码为 0
	Before  string `json:"before"`         // 更新前的版本，没装时为空串
	Version string `json:"version"`        // 更新后的版本，没装时为空串
	Output  string `json:"output"`         // 输出的最后 8 行
	Note    string `json:"note,omitempty"` // 核心按客户端语言生成的结果说明文案
}

// CLIVersion 按当前 Client 绑定的 harness 查询对应 CLI 版本（system.cli），没装或跑不起来时为空串。
func (cl *Client) CLIVersion(ctx context.Context) (string, error) {
	type versionReply struct {
		Version string `json:"version"` // null 解成空串
	}
	r, err := get[versionReply](ctx, cl.c, "system.cli", nil)
	return r.Version, err
}

// UpdateCLI 按当前 Client 绑定的 harness 更新对应 CLI（system.cli_update，最多 5 分钟）；
// 同一工具已有安装或更新在跑时出错。
func (cl *Client) UpdateCLI(ctx context.Context) (ClaudeUpdate, error) {
	return get[ClaudeUpdate](ctx, cl.c, "system.cli_update", nil)
}

// InstallCLI 按当前 Client 绑定的 harness 安装对应 CLI（system.cli_install，最多 5 分钟）；
// 同一工具已有安装或更新在跑时出错。
func (cl *Client) InstallCLI(ctx context.Context) (ClaudeUpdate, error) {
	return get[ClaudeUpdate](ctx, cl.c, "system.cli_install", nil)
}

// Harnesses 是这台主机的核心认得的每种工具的描述，按界面名字母序（system.harnesses，先后见 harnessdef.Infos）。叫法是源语言，
// 按界面语言说用 sessionproto.HarnessInfo.In。
func (cl *Client) Harnesses(ctx context.Context) ([]sessionproto.HarnessInfo, error) {
	r, err := get[sessionproto.HarnessesReply](ctx, cl.c, "system.harnesses", nil)
	return r.Harnesses, err
}
