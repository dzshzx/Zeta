// Package sessionproto 是核心的会话方法（sessions.*、conv.occupant、conv.handoff）和对话推送里客户端也要用的类型、常量和规则：
// 导出文件名与合成、标题怎么清理、图片的类型与保存用的文件名、接管的结果与状态、错误代号、任务清单的项、子代理页的状态。
// 只放类型和纯函数，不依赖核心的其余部分，核心（helper 的 package main、helper/conv）和 Go 写的客户端（windows/）都导入它，
// 不各写一份。
package sessionproto

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 客户端要按原因分别处理的错误代号（zeta_reply 的 code）。
const (
	// CodeNoSession：这个会话号没有会话记录（会话在别处被删了），客户端把它从列表里拿掉
	CodeNoSession = "no_session"
	// CodeActive：sessions.delete 要删的会话正在进行，没删
	CodeActive = "active"
	// CodeHistoryChanged：conv.earlier 没读成，会话记录在别处改过；重试没用，要重新打开对话
	CodeHistoryChanged = "history_changed"
	// CodeNoSubscription：conv.quota 时这台主机在用中转（claude-switch 的非账号目标）或在用的登录已经结束，没有订阅额度可问（读 quota.get 分得清是哪种）；客户端不显示额度、不再自己起进程问
	CodeNoSubscription = "errNoSubscription"
	// CodeNoNoticeDetail：conv.notice_detail 未找到对应压缩摘要条目
	CodeNoNoticeDetail = "errNoNoticeDetail"
)

// TitleMax 是会话标题最多几个字（按字符数）。
const TitleMax = 200

// CleanTitle 是写进会话记录的标题：空白（含换行）压成一个空格、去掉首尾空白，最多 TitleMax 个字。
// 结果是空串时不能用作标题。
func CleanTitle(title string) string { return runePrefix(squash(title), TitleMax) }

// ExportTitleMax 是导出文件名里的标题最多几个字。
const ExportTitleMax = 40

// fileNameUnsafe 是文件名里不能用的字符（Windows 的保留字符和控制字符）连成的一段：导出时去掉，图片文件名里换成一个下划线。
var fileNameUnsafe = regexp.MustCompile(`[\\/:*?"<>|\p{C}]+`)

// ExportFileName 是导出文件的建议名字：Zeta-<标题>-<年月日>-<时分>.md，时刻照 at 自己的时区。
// 标题压掉多余空白、去掉文件名里不能用的字符，最多 ExportTitleMax 个字；空了是「对话」（用语言 lang 写）。
func ExportFileName(title string, at time.Time, lang string) string {
	clean := strings.TrimSpace(fileNameUnsafe.ReplaceAllString(squash(title), ""))
	clean = strings.TrimSpace(runePrefix(clean, ExportTitleMax))
	if clean == "" {
		clean = locales.M("exportUntitled").In(lang)
	}
	return "Zeta-" + clean + "-" + at.Format("20060102-1504") + ".md"
}

// AtOffset 是 t 换到比 UTC 快 minutes 分钟的时区（sessions.export 的 utc_offset）。
func AtOffset(t time.Time, minutes int) time.Time {
	return t.In(time.FixedZone("", minutes*60))
}

// Claude Code 在 ~/.claude/sessions 登记的忙闲（Occupancy.Status），和接管不成时的 stuck。
const (
	StatusIdle    = "idle"    // 闲着
	StatusWaiting = "waiting" // 在等确认
	StatusBusy    = "busy"    // 正在跑一轮
	StatusShell   = "shell"   // 在跑 ! 命令
	StatusUnknown = "unknown" // 旧版 Claude Code 不报忙闲
	StatusStuck   = "stuck"   // 接管时发了中断，到时候还没退出
)

// Occupancy 是 Zeta 之外占着一个会话的 Claude Code 进程的样子（终端里开着的，或另一个包托管的），「别处运行」卡片照它说话。
// conv.occupant 的 result。
type Occupancy struct {
	// Status：没有别处的进程占着时为 null；有时是 StatusIdle、StatusWaiting、StatusBusy、StatusShell，
	// 旧版 Claude Code 不报状态时是 StatusUnknown
	Status *string `json:"status"`
	// WaitingFor：在等确认时等的是什么（Claude Code 报了才有）
	WaitingFor *string `json:"waiting_for"`
	// HandsOver：现在能交给 Zeta：闲着、在等确认；Claude Code 看不出忙闲（旧版）时也算，agy 看不出时不算
	HandsOver bool `json:"hands_over"`
	// Shared：会话开在 agy 的共享 server 里（agy --server 终端或 Agent View 打开的），或 Codex 的 app-server 里
	// （连着常驻后台服务的终端、远程控制、IDE 打开的）。这个进程同时托管着别的会话，
	// Zeta 不能让它退出，所以 HandsOver 总是假；这一轮跑完、用户在那边退出这个对话后它就放开（Codex 约 1 分钟后）
	Shared bool `json:"shared,omitempty"`
	// SharedNoteCode：Shared 时给界面看的说明的种类码（docs/i18n.md，按工具不同），客户端按自己的语言出字（SharedNoteIn）；
	// SharedNote 是源语言原文
	SharedNoteCode string `json:"shared_note_code,omitempty"`
	SharedNote     string `json:"shared_note,omitempty"`
	// App：占着会话的是什么应用（几个占着时取 Status 那个）：AppTerminal、AppShared、AppZeta、AppZetaDev（Zeta 托管的给托管它的包名），
	// 别的给 Claude Code 登记的 entrypoint 原样（比如 claude-vscode、claude-desktop、sdk-ts）；登记里没有时省掉
	App string `json:"app,omitempty"`
	// Harness 是占着会话的进程是哪种工具的（工具名）。App 是 AppAgy（那种工具自己的应用）时，客户端用这种工具描述里的
	// 命令行名说它是什么；没人占着时省掉
	Harness string `json:"harness,omitempty"`
	// Device、Local：用户在哪台设备上用它。Local 为真是这台主机本机（终端是在本机开的，Zeta 是不经 SSH 或从回环地址连来的），
	// 这时 Device 省掉；不是本机时 Device 是那台的名字：连进来的 SSH 来源地址在 tailscale 里对得上的用 tailscale 的机器名，
	// 对不上时 Zeta 用它的客户端自己报的设备名（core.client），终端用地址。都省掉是不知道
	Device string `json:"device,omitempty"`
	Local  bool   `json:"local,omitempty"`
}

// SharedNoteIn 是共享占用的说明在语言 lang 里怎么说；未提供种类码与说明原文时回退到 fallback。
func (o Occupancy) SharedNoteIn(lang, fallback string) string {
	if o.SharedNoteCode == "" && o.SharedNote == "" {
		return fallback
	}
	if o.SharedNote != "" {
		fallback = o.SharedNote
	}
	return locales.Msg{Key: o.SharedNoteCode}.InOr(lang, fallback)
}

// Occupancy.App 的取值里 Zeta 自己认的几个。
const (
	AppTerminal = "terminal" // 终端里的 CLI（Claude Code 登记的 entrypoint 是 cli，或终端里的 agy）
	AppAgy      = "agy"      // Antigravity 桌面端等经 agy acp 占着会话
	AppShared   = "shared"   // 工具自己的共享服务（见 Occupancy.Shared）；会话是从终端、IDE 还是远程控制打开的看不出来
	AppZeta     = "zeta"     // Zeta 正式版（和桌面版同一个包）托管的
	AppZetaDev  = "zeta-dev" // Zeta 测试版托管的
)

// Harness 是会话和配置所属的 CLI 工具：Claude Code（默认）、Antigravity CLI（agy）或 Codex CLI（codex）。
const (
	HarnessClaude = "claude"
	HarnessAgy    = "agy"
	HarnessCodex  = "codex"
)

// ParseHarness 严格解析已知的 CLI 工具名及常见别名（如 claude-code、antigravity），未知或空白返回 false。
func ParseHarness(h string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(h)) {
	case HarnessClaude, "claude-code":
		return HarnessClaude, true
	case HarnessAgy, "antigravity":
		return HarnessAgy, true
	case HarnessCodex:
		return HarnessCodex, true
	default:
		return "", false
	}
}

// NormalizeHarness 把空串或不认识的值归一到默认的 claude。
func NormalizeHarness(h string) string {
	if parsed, ok := ParseHarness(h); ok {
		return parsed
	}
	return HarnessClaude
}

// SessionLinkHead 是会话链接中会话号前面的说法：说清是哪种工具的会话，后面直接接会话号。
// 链接给另一个会话里的模型读，用固定的英文写法。
func SessionLinkHead(harness string) string {
	switch NormalizeHarness(harness) {
	case HarnessAgy:
		return "Antigravity conversation "
	case HarnessCodex:
		return "Codex session "
	default:
		return "Claude Code session "
	}
}

const orchestratorModelPrefix = "gemini-pro-orchestrator"

// IsOrchestratorModel 报告 id 是否为 Antigravity 的 Orchestrator 预设模型。
func IsOrchestratorModel(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), orchestratorModelPrefix)
}

// DefaultOrchestratorEffort 返回双模型编排角色在未显式指定思考强度时的默认档位：优先 high，不支持时回退首个受支持档位。
func DefaultOrchestratorEffort(levels []string) string {
	if len(levels) == 0 {
		return ""
	}
	if slices.Contains(levels, "high") {
		return "high"
	}
	return levels[0]
}

// SplitEffortVariant 将带思考强度后缀的变体模型 ID（如 "gemini-4-neon-high"）拆为基础模型 ID 与档位名。
func SplitEffortVariant(id string) (base, level string, ok bool) {
	for _, lv := range KnownEffortLevels {
		if b, found := strings.CutSuffix(id, "-"+lv); found && b != "" {
			return b, lv, true
		}
	}
	return "", "", false
}

// StripDisplayEffortSuffix 去掉模型展示名末尾附带的英文思考强度后缀（如 " (High)"）。
func StripDisplayEffortSuffix(name string) string {
	for _, suffix := range []string{" (None)", " (Low)", " (Medium)", " (High)", " (XHigh)", " (Extra)", " (Max)"} {
		if trimmed, ok := strings.CutSuffix(name, suffix); ok && trimmed != "" {
			return trimmed
		}
	}
	return name
}

// Handoff 是把会话从别处接过来的结果：conv.handoff、sessions.handoff 的 result。
type Handoff struct {
	// Handed：交出来了（没人占着也算）
	Handed bool `json:"handed"`
	// Status：没交出来时那边的状态（同 Occupancy.Status），发了中断还不退的是 StatusStuck
	Status *string `json:"status"`
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func runePrefix(s string, n int) string {
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}
