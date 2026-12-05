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

type idleReply struct {
	Minutes int `json:"minutes"`
}

// IdleMinutes 读这台主机设的闲置超时（分钟，0 是不自动结束；没设时是 10；system.idle）。
func (cl *Client) IdleMinutes(ctx context.Context) (int, error) {
	r, err := get[idleReply](ctx, cl.c, "system.idle", nil)
	return r.Minutes, err
}

// SetIdleMinutes 改这台主机的闲置超时（0～1440），给出改后的值；不合要求时出错、不写（system.set_idle）。
func (cl *Client) SetIdleMinutes(ctx context.Context, minutes int) (int, error) {
	r, err := get[idleReply](ctx, cl.c, "system.set_idle", params{"minutes": minutes})
	return r.Minutes, err
}

// ClaudeUpdate 是在主机上跑一次 CLI 安装或更新的结果。
type ClaudeUpdate struct {
	OK      bool   `json:"ok"`      // 命令退出码为 0
	Before  string `json:"before"`  // 更新前的版本，没装时为空串
	Version string `json:"version"` // 更新后的版本，没装时为空串
	Output  string `json:"output"`  // 输出的最后 8 行
}

// CLIVersion 按当前 Client 绑定的 harness 查询对应 CLI 版本（system.claude、system.agy 或 system.codex），没装或跑不起来时为空串。
func (cl *Client) CLIVersion(ctx context.Context) (string, error) {
	type versionReply struct {
		Version string `json:"version"` // null 解成空串
	}
	if hc, ok := cl.c.(harnessCaller); ok {
		switch hc.harness {
		case sessionproto.HarnessAgy:
			r, err := get[versionReply](ctx, cl.c, "system.agy", nil)
			return r.Version, err
		case sessionproto.HarnessCodex:
			r, err := get[versionReply](ctx, cl.c, "system.codex", nil)
			return r.Version, err
		}
	}
	r, err := get[versionReply](ctx, cl.c, "system.claude", nil)
	return r.Version, err
}

// UpdateCLI 按当前 Client 绑定的 harness 更新对应 CLI（system.claude_update、system.agy_update 或 system.codex_update，最多 5 分钟）；
// 同一工具已有安装或更新在跑时出错。
func (cl *Client) UpdateCLI(ctx context.Context) (ClaudeUpdate, error) {
	if hc, ok := cl.c.(harnessCaller); ok {
		switch hc.harness {
		case sessionproto.HarnessAgy:
			return get[ClaudeUpdate](ctx, cl.c, "system.agy_update", nil)
		case sessionproto.HarnessCodex:
			return get[ClaudeUpdate](ctx, cl.c, "system.codex_update", nil)
		}
	}
	return get[ClaudeUpdate](ctx, cl.c, "system.claude_update", nil)
}

// InstallCLI 按当前 Client 绑定的 harness 安装对应 CLI（system.claude_install、system.agy_install 或 system.codex_install，最多 5 分钟）；
// 同一工具已有安装或更新在跑时出错。
func (cl *Client) InstallCLI(ctx context.Context) (ClaudeUpdate, error) {
	if hc, ok := cl.c.(harnessCaller); ok {
		switch hc.harness {
		case sessionproto.HarnessAgy:
			return get[ClaudeUpdate](ctx, cl.c, "system.agy_install", nil)
		case sessionproto.HarnessCodex:
			return get[ClaudeUpdate](ctx, cl.c, "system.codex_install", nil)
		}
	}
	return get[ClaudeUpdate](ctx, cl.c, "system.claude_install", nil)
}

// Harnesses 是这台主机的核心认得的每种工具的描述，默认工具在最前（system.harnesses）。叫法是源语言，
// 按界面语言说用 sessionproto.HarnessInfo.In。
func (cl *Client) Harnesses(ctx context.Context) ([]sessionproto.HarnessInfo, error) {
	r, err := get[sessionproto.HarnessesReply](ctx, cl.c, "system.harnesses", nil)
	return r.Harnesses, err
}
