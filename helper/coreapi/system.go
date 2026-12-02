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

// ClaudeVersion 是这台主机上 Claude Code 的版本（claude --version 的版本号），没装或跑不起来时为空串（system.claude）。
func (cl *Client) ClaudeVersion(ctx context.Context) (string, error) {
	r, err := get[struct {
		Version string `json:"version"` // null 解成空串
	}](ctx, cl.c, "system.claude", nil)
	return r.Version, err
}

// ClaudeUpdate 是在主机上跑一次 claude update 的结果。
type ClaudeUpdate struct {
	OK      bool   `json:"ok"`      // claude update 退出码为 0
	Before  string `json:"before"`  // 更新前的版本，没装时为空串
	Version string `json:"version"` // 更新后的版本，没装时为空串
	Output  string `json:"output"`  // 输出的最后 8 行
}

// UpdateClaude 在这台主机上跑 claude update（最多 5 分钟）；同一个核心里已经在跑时出错（system.claude_update）。
func (cl *Client) UpdateClaude(ctx context.Context) (ClaudeUpdate, error) {
	return get[ClaudeUpdate](ctx, cl.c, "system.claude_update", nil)
}

// InstallClaude 在这台主机上通过官方安装脚本安装 Claude Code（最多 5 分钟）；同一工具已有安装或更新在跑时出错（system.claude_install）。
func (cl *Client) InstallClaude(ctx context.Context) (ClaudeUpdate, error) {
	return get[ClaudeUpdate](ctx, cl.c, "system.claude_install", nil)
}

// AgyVersion 是这台主机上 Antigravity CLI 的版本（agy --version 的版本号），没装或跑不起来时为空串（system.agy）。
func (cl *Client) AgyVersion(ctx context.Context) (string, error) {
	r, err := get[struct {
		Version string `json:"version"`
	}](ctx, cl.c, "system.agy", nil)
	return r.Version, err
}

// UpdateAgy 在这台主机上跑 agy update（最多 5 分钟）；同一个核心里已经在跑时出错（system.agy_update）。
func (cl *Client) UpdateAgy(ctx context.Context) (ClaudeUpdate, error) {
	return get[ClaudeUpdate](ctx, cl.c, "system.agy_update", nil)
}

// InstallAgy 在这台主机上通过官方安装脚本安装 Antigravity CLI（最多 5 分钟）；同一工具已有安装或更新在跑时出错（system.agy_install）。
func (cl *Client) InstallAgy(ctx context.Context) (ClaudeUpdate, error) {
	return get[ClaudeUpdate](ctx, cl.c, "system.agy_install", nil)
}

// CLIVersion 按当前 Client 绑定的 harness 查询对应 CLI 版本（AgyVersion 或 ClaudeVersion）。
func (cl *Client) CLIVersion(ctx context.Context) (string, error) {
	if hc, ok := cl.c.(harnessCaller); ok && hc.harness == sessionproto.HarnessAgy {
		return cl.AgyVersion(ctx)
	}
	return cl.ClaudeVersion(ctx)
}

// UpdateCLI 按当前 Client 绑定的 harness 更新对应 CLI（UpdateAgy 或 UpdateClaude）。
func (cl *Client) UpdateCLI(ctx context.Context) (ClaudeUpdate, error) {
	if hc, ok := cl.c.(harnessCaller); ok && hc.harness == sessionproto.HarnessAgy {
		return cl.UpdateAgy(ctx)
	}
	return cl.UpdateClaude(ctx)
}

// InstallCLI 按当前 Client 绑定的 harness 安装对应 CLI（InstallAgy 或 InstallClaude）。
func (cl *Client) InstallCLI(ctx context.Context) (ClaudeUpdate, error) {
	if hc, ok := cl.c.(harnessCaller); ok && hc.harness == sessionproto.HarnessAgy {
		return cl.InstallAgy(ctx)
	}
	return cl.InstallClaude(ctx)
}

// Harnesses 是这台主机的核心认得的每种工具的描述，默认工具在最前（system.harnesses）。叫法是源语言，
// 按界面语言说用 sessionproto.HarnessInfo.In。
func (cl *Client) Harnesses(ctx context.Context) ([]sessionproto.HarnessInfo, error) {
	r, err := get[sessionproto.HarnessesReply](ctx, cl.c, "system.harnesses", nil)
	return r.Harnesses, err
}
