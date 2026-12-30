// Package harnessdef 是核心对每种工具（Antigravity CLI、Codex CLI）不依赖主机的了解：叫什么、能做什么、对话进程怎么起。
// 核心里用到这些的地方（helper 的 package main、helper/conv、helper/harnesscfg）按工具名严格查找（Lookup），只调方法、不按名字分支；
// 加一种工具只加一个实现。要读写主机的那部分（账号、额度、会话记录）在 helper/internal/harness，它的实现嵌着这里的。
package harnessdef

import (
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Harness 是一种工具。实现是没有状态的值，可以在几个 goroutine 里同时用。
type Harness interface {
	// Name 是协议里的工具名（sessionproto.HarnessAgy、HarnessCodex）。
	Name() string
	// DisplayName 是给人看的名字（提示、出错里说「哪个工具」）。
	DisplayName() string
	// Caps 是这种工具能做的事。
	Caps() Caps
	// LaunchArgs 是起这种工具的对话进程的参数：host-run 把它们交给进程内的 agy、codex 桥接。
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

// NextSuggestionMode 描述工具生成「下一句建议」的方式。
type NextSuggestionMode uint8

const (
	// NextSuggestionInlinePrompt 通过追加系统提示词让模型在回复末尾输出单行隐藏注释。
	NextSuggestionInlinePrompt NextSuggestionMode = iota
	// NextSuggestionBridgeSample 通过桥接控制请求在轮次结束后调用独立采样接口（如 Codex thread/sample）。
	NextSuggestionBridgeSample
)

// Caps 是一种工具能做的事。为假的，核心里对应的入口（对话的方法、配置的方法）答「这个工具没有」，推送里不带。
// 各端也要知道的那些就是工具描述里的能力（sessionproto.HarnessCaps，原样下发），这里另加只有核心用的几项。
type Caps struct {
	sessionproto.HarnessCaps
	// Fork：从对话分支出新会话
	Fork bool
	// ForkAtTurn：支持在 session/fork 时按本轮末尾消息点直接截断分叉
	ForkAtTurn bool
	// StepInjectNonCancellable：回答进行中按单步插入（after_step）提前递入子进程后，等待期间不支持单条撤回/删除
	StepInjectNonCancellable bool
	// RenameViaProcess：活跃会话改名优先经子进程控制请求落盘（避免与进程双写索引，并把失败回传调用方）
	RenameViaProcess bool
	// ExternalTiming：步级首字延迟与解码耗时由桥接进程显式上报
	ExternalTiming bool
	// NextSuggestion：「下一句建议」的生成模式
	NextSuggestion NextSuggestionMode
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
	SystemPrompt string
	Agent        string
	ExtraDirs    []string
	Sandbox      bool
	AllowAll     bool
	CliDirName   string
	WorktreeRoot string
}

// Agy、Codex 是当前支持的两种工具。
var (
	Agy   Harness = agy{}
	Codex Harness = codex{}
)

// All 是全部受支持工具（按默认推荐顺序：Antigravity 优先，Codex 次之）。
var All = []Harness{Agy, Codex}

// DefaultNew 返回新建对话或新配置使用的默认工具（Antigravity）；与 Lookup 严格解耦，不用于旧数据回退。
func DefaultNew() Harness { return Agy }

// Lookup 严格按工具名查找受支持工具（仅认 "agy" / "codex"），缺失或未知一律 fail-closed 报错。
func Lookup(name string) (Harness, error) {
	parsed, err := sessionproto.ParseHarness(name)
	if err != nil {
		return nil, err
	}
	for _, h := range All {
		if h.Name() == parsed {
			return h, nil
		}
	}
	return nil, fmt.Errorf("%w: %q", sessionproto.ErrUnsupportedHarness, name)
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
	if l.WorktreeRoot != "" {
		args = append(args, "--worktree-root", l.WorktreeRoot)
	}
	return args
}

// imagesNote 是告诉模型发图规矩的提示，readTool 是该引擎读文件的工具名：用户附加的图片文件保存在主机上并列于消息开头的附件行，
// 受支持的图片同时由主机直接附入当前消息（引擎内部会做视觉尺寸缩放）；若需要原始分辨率、精确像素或文件元数据，直接用工具读取原文件。
func imagesNote(readTool string) string {
	return "When the user attaches image files ([Attached file: ...] lines), supported images are also attached directly from those host files (and may be downscaled by the runtime for vision). " +
		"If full resolution, exact pixels, metadata, or an unattached image format is needed, read the original file path with " + readTool + " or other tools instead of guessing."
}

func unaliasManual(mode string) string {
	if mode == "manual" {
		return "default"
	}
	return mode
}

type agy struct{}

func (agy) Name() string        { return sessionproto.HarnessAgy }
func (agy) DisplayName() string { return "Antigravity" }
func (agy) Caps() Caps {
	return Caps{Fork: true, ForkAtTurn: true, StepInjectNonCancellable: true, ExternalTiming: true, NextSuggestion: NextSuggestionInlinePrompt, HarnessCaps: sessionproto.HarnessCaps{
		Sandbox: true, AllowAll: true, ToolPermission: true, PermissionRules: true, RuleFiles: true, InProcessQuota: true, CatalogModels: true,
		SubagentTools: true, SubagentRawModel: true,
		Effort:     sessionproto.EffortPerModel,
		HookToggle: sessionproto.HookTogglePerEntry,
		Pages:      []string{sessionproto.PageAgySettings, sessionproto.PagePlugins, sessionproto.PageHooks, sessionproto.PageAgySidecars},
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
	return Caps{Fork: true, StepInjectNonCancellable: true, RenameViaProcess: true, ExternalTiming: true, NextSuggestion: NextSuggestionBridgeSample, HarnessCaps: sessionproto.HarnessCaps{
		AutoTitle: true, ContextWindow: true, AutoCompactLimit: true, RuleFiles: true, SkillToggle: true, DollarSkillTrigger: true, SubagentEffort: true,
		InProcessQuota: true, CatalogModels: true, Speed: true, SubagentDeviceModels: true,
		Effort:           sessionproto.EffortPerModel,
		EffortStandalone: true,
		HookToggle:       sessionproto.HookToggleGlobal,
		Pages:            []string{sessionproto.PagePlugins, sessionproto.PageHooks},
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
