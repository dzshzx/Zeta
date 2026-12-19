// Package harnessdef 是核心对每种工具（Claude Code、Antigravity CLI）不依赖主机的了解：叫什么、能做什么、对话进程怎么起。
// 核心里用到这些的地方（helper 的 package main、helper/conv、helper/claudecfg）按工具名取（For），只调方法、不按名字分支；
// 加一种工具只加一个实现。要读写主机的那部分（账号、额度、会话记录）在 helper/harness.go，它的实现嵌着这里的。
package harnessdef

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Harness 是一种工具。实现是没有状态的值，可以在几个 goroutine 里同时用。
type Harness interface {
	// Name 是协议里的工具名（sessionproto.HarnessClaude、HarnessAgy）。
	Name() string
	// DisplayName 是给人看的名字（提示、出错里说「哪个工具」）。
	DisplayName() string
	// Caps 是这种工具能做的事。
	Caps() Caps
	// LaunchArgs 是起这种工具的对话进程的参数：host-run 把它们交给 claude 命令行，或交给进程内的 agy、codex 桥接。
	LaunchArgs(Launch) []string
	// Info 是这种工具的描述（system.harnesses 下发的一项）。
	// 结果只读：几个调用方拿到的是同一份。
	Info() sessionproto.HarnessInfo
	// NormalizeMode 把权限模式名换成这种工具现用的写法（CLI 的别名、旧版本的名字）；空串和不认识的原样返回。
	NormalizeMode(mode string) string
	// LaunchEnv 是起对话进程时另加的环境变量，没有时为 nil。调用方不改它。
	LaunchEnv() map[string]string
	// Tools 是这种工具的工具调用名和参数怎么认（ToolNamed 合起来查）。结果只读。
	Tools() []Tool
}

// Caps 是一种工具能做的事。为假的，核心里对应的入口（对话的方法、配置的方法）答「这个工具没有」，推送里不带。
// 各端也要知道的那些就是工具描述里的能力（sessionproto.HarnessCaps，原样下发），这里另加只有核心用的几项。
type Caps struct {
	sessionproto.HarnessCaps
	// Rewind：编辑、重新生成、删一轮、还原代码
	Rewind bool
	// Fork：从对话分支出新会话
	Fork bool
	// ForkAtTurn：支持在 session/fork 时按本轮末尾消息点直接截断分叉（不走原地撤回 rewind_conversation）
	ForkAtTurn bool
	// CarriedUsage：会话记录里记着累计用量（cost-state），续上会话时接着累计
	CarriedUsage bool
	// StepInjectNonCancellable：回答进行中按单步插入（after_step）提前递入子进程后，等待期间不支持单条撤回/删除
	StepInjectNonCancellable bool
	// PeerDelivery：引擎原生支持 stream-json 对等消息扣留审批控制面（set_peer_delivery / decide_held_peer_message）
	PeerDelivery bool
	// AutoTitleReeval：长对话推进后允许重新评估并更新自动生成的标题（不覆盖用户手动改名）
	AutoTitleReeval bool
	// ProcessAutoTitle：底层进程自身会在后台自动推送 session_title_changed，需受 AutoTitle 设置开关门控
	ProcessAutoTitle bool
	// RenameViaProcess：活跃会话改名优先经子进程控制请求落盘（避免与进程双写索引，并把失败回传调用方）
	RenameViaProcess bool
	// ExternalTiming：步级首字延迟与解码耗时由桥接进程显式上报，核心不按 Claude 原生 stream_event 推算
	ExternalTiming bool
}

// Launch 是起对话进程要的：对话自己的状态和起进程用的客户端设置。哪种工具用不到的项不看。
type Launch struct {
	Cwd   string
	Title string
	// Session 是要接着的会话号；ForkSource 是分支的原会话号（Session 为空时从它分出新会话）；
	// ForkMessageID 是按点分叉时截断到的消息标识（如 Antigravity 的 "step-<N>"），空串表示整会话分叉。
	Session       string
	ForkSource    string
	ForkMessageID string
	Model         string
	Mode          string // 权限模式
	Effort        string
	// SystemPrompt 是追加的系统提示（客户端给的加上对话自己的），发图的规矩由各工具自己加在前面
	SystemPrompt          string
	Agent                 string
	ExtraDirs             []string
	Sandbox               bool
	AllowAll              bool
	CliDirName            string
	DisallowedTools       []string
	IsolateSettingSources bool
	MCPConfig             string
}

// Claude、Agy、Codex 是三种工具。
var (
	Claude Harness = claude{}
	Agy    Harness = agy{}
	Codex  Harness = codex{}
)

// All 是全部工具。
var All = []Harness{Claude, Agy, Codex}

// Default 是默认的工具：没说是哪种、名字认不出、会话记录或会话号上没有别的工具的记号时都按它。
var Default = Claude

// For 是名字 name 的工具；空串和不认识的是 Default（sessionproto.NormalizeHarness）。
func For(name string) Harness {
	name = sessionproto.NormalizeHarness(name)
	for _, h := range All {
		if h.Name() == name {
			return h
		}
	}
	return Default
}

func common(args []string, l Launch, hint string) []string {
	if l.Model != "" {
		args = append(args, "--model", l.Model)
	}
	if l.Mode != "" {
		args = append(args, "--permission-mode", l.Mode)
	}
	if l.Effort != "" {
		args = append(args, "--effort", l.Effort)
	}
	if prompt := strings.TrimSpace(hint + " " + l.SystemPrompt); prompt != "" {
		args = append(args, "--append-system-prompt", prompt)
	}
	return args
}

func choices(args []string, l Launch) []string {
	if l.Agent != "" {
		args = append(args, "--agent", l.Agent)
	}
	for _, d := range l.ExtraDirs {
		args = append(args, "--add-dir", d)
	}
	return args
}

// imagesNote 是告诉模型发图规矩的一句的开头，readTool 是这种工具读文件的工具名：用户选的图片，原文件传到主机上、
// 写进消息开头的附件行，客户端另把缩小的一份随消息内联、排在别的图后面、和附件行同序。内联的那份长边只有约 1568，看不清时去读原文件。
func imagesNote(readTool string) string {
	return "When the user attaches image files ([Attached file: ...] lines), the message also carries a downscaled copy of each one as an inline image, " +
		"after any other inline images and in the same order as those lines. If the inline copy is not enough for the task (small text, fine detail, exact pixels, metadata), " +
		"read the original file with " + readTool + " or other tools instead of guessing."
}

func unaliasManual(mode string) string {
	if mode == "manual" {
		return "default"
	}
	return mode
}

type claude struct{}

func (claude) Name() string        { return sessionproto.HarnessClaude }
func (claude) DisplayName() string { return "Claude Code" }

func (claude) NormalizeMode(mode string) string { return unaliasManual(mode) }

func (claude) Caps() Caps {
	return Caps{Rewind: true, Fork: true, CarriedUsage: true, PeerDelivery: true, AutoTitleReeval: true, ProcessAutoTitle: true, HarnessCaps: sessionproto.HarnessCaps{
		MCPPanel: true, AutoTitle: true, ContextWindow: true, AutoMemory: true, SkillToggle: true, AutoCompact: true,
		PermissionRules: true, PermissionExtras: true, SubagentEffort: true, Effort: sessionproto.EffortFixed, EffortLevels: sessionproto.EffortLevels,
		SubagentDeviceModels: true, SubagentTools: true, Ultracode: true, HookToggle: sessionproto.HookToggleGlobal,
		Pages: []string{sessionproto.PageAgyPlugins, sessionproto.PageAgyHooks},
	}}
}

// LaunchArgs：没指定模型时不带 --model，接着已有会话时 Claude Code 照记录用原来的模型。
func (claude) LaunchArgs(l Launch) []string {
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--permission-prompt-tool", "stdio"}
	// 接着原会话；分支则从原会话复制出新会话（发出第一条消息时才写出记录）
	switch {
	case l.Session != "":
		args = append(args, "--resume", l.Session)
	case l.ForkSource != "":
		args = append(args, "--resume", l.ForkSource, "--fork-session")
		if strings.TrimSpace(l.Title) != "" {
			args = append(args, "--name", l.Title)
		}
	}
	// 只是允许之后切到完全放行（没有它 set_permission_mode 切不过去），不放行任何东西
	args = append(args, "--allow-dangerously-skip-permissions")
	args = common(args, l, imagesNote("the Read tool"))
	args = choices(args, l)
	if l.IsolateSettingSources {
		args = append(args, "--setting-sources", "")
	}
	if l.MCPConfig != "" {
		args = append(args, "--mcp-config", l.MCPConfig)
	}
	if len(l.DisallowedTools) > 0 {
		args = append(args, "--disallowedTools", strings.Join(l.DisallowedTools, ","))
	}
	return args
}

// claudeEnv 打开 Claude Code 的文件快照，「还原代码」要用。
var claudeEnv = map[string]string{"CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING": "1"}

func (claude) LaunchEnv() map[string]string { return claudeEnv }

type agy struct{}

func (agy) Name() string        { return sessionproto.HarnessAgy }
func (agy) DisplayName() string { return "Antigravity" }
func (agy) Caps() Caps {
	return Caps{Fork: true, ForkAtTurn: true, StepInjectNonCancellable: true, ExternalTiming: true, HarnessCaps: sessionproto.HarnessCaps{
		Sandbox: true, AllowAll: true, ToolPermission: true, PermissionRules: true, RuleFiles: true, InProcessQuota: true, CatalogModels: true,
		SubagentTools: true,
		Effort:        sessionproto.EffortPerModel,
		HookToggle:    sessionproto.HookTogglePerEntry,
		Pages:         []string{sessionproto.PageAgySettings, sessionproto.PageAgyPlugins, sessionproto.PageAgyHooks, sessionproto.PageAgySidecars},
	}}
}

// LaunchArgs 是 host-run 交给进程内 agy 桥接的参数（helper/agybridge，经 bridgekit.ParseFlags 解析）。
func (agy) LaunchArgs(l Launch) []string {
	var args []string
	if l.Cwd != "" {
		args = append(args, "--cwd", l.Cwd)
	}
	switch {
	case l.Session != "":
		args = append(args, "--resume", l.Session)
	case l.ForkSource != "":
		args = append(args, "--resume", l.ForkSource, "--fork-session")
		if l.ForkMessageID != "" {
			args = append(args, "--fork-message-id", l.ForkMessageID)
		}
	}
	args = common(args, l, imagesNote("read_file"))
	if strings.TrimSpace(l.Title) != "" {
		args = append(args, "--title", l.Title)
	}
	args = choices(args, l)
	if l.Sandbox {
		args = append(args, "--sandbox")
	}
	if l.CliDirName != "" {
		args = append(args, "--cli-dir-name", l.CliDirName)
	}
	// 本对话全部放行跟着对话走：桥闲置收掉后再起（--resume）照样开着
	if l.AllowAll {
		args = append(args, "--allow-all")
	}
	return args
}

func (agy) LaunchEnv() map[string]string { return nil }

func (agy) NormalizeMode(mode string) string { return unaliasManual(mode) }

type codex struct{}

func (codex) Name() string        { return sessionproto.HarnessCodex }
func (codex) DisplayName() string { return "Codex" }

func (codex) Caps() Caps {
	return Caps{Fork: true, StepInjectNonCancellable: true, RenameViaProcess: true, ExternalTiming: true, HarnessCaps: sessionproto.HarnessCaps{
		AutoTitle: true, ContextWindow: true, AutoCompactLimit: true, RuleFiles: true, SkillToggle: true, DollarSkillTrigger: true, SubagentEffort: true,
		InProcessQuota: true, CatalogModels: true, Speed: true, SubagentDeviceModels: true,
		Effort:           sessionproto.EffortPerModel,
		EffortStandalone: true,
		HookToggle:       sessionproto.HookToggleGlobal,
		Pages:            []string{sessionproto.PageAgyPlugins, sessionproto.PageAgyHooks},
	}}
}

// LaunchArgs 是 host-run 交给进程内 codex 桥接的参数（helper/codexbridge，经 bridgekit.ParseFlags 解析）。
func (codex) LaunchArgs(l Launch) []string {
	var args []string
	if l.Cwd != "" {
		args = append(args, "--cwd", l.Cwd)
	}
	switch {
	case l.Session != "":
		args = append(args, "--resume", l.Session)
	case l.ForkSource != "":
		args = append(args, "--resume", l.ForkSource, "--fork-session")
	}
	args = common(args, l, imagesNote("view_image"))
	if strings.TrimSpace(l.Title) != "" {
		args = append(args, "--title", l.Title)
	}
	return choices(args, l)
}

func (codex) LaunchEnv() map[string]string { return nil }

func (codex) NormalizeMode(mode string) string {
	if norm, ok := NormalizeCodexMode(mode); ok && mode != "" {
		return norm
	}
	return mode
}
