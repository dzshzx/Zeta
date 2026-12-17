package widget

import (
	"embed"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// icons/ 里是桌面端用的 SVG 图标，除下面单独注明的 MiuixSymbolIcons 与 Lucide 图标外，均为 Zeta 自己画的（24×24，默认线宽 1.7、圆头圆角；
// 工具标识含实心及 Codex 1.95 粗描边，与手机版 app/.../ui/components/miuix/ZetaIcons.kt 同源）。颜色跟着文字。
//
//go:embed icons/*.svg
var iconFiles embed.FS

func icon(name string) *ui.SVG {
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

// 桌面窗口和工作区。
var (
	IconSidebarNew    = icon("sidebar-new")
	IconSidebarMore   = icon("sidebar-more")
	IconSidebarFilter = icon("sidebar-filter")
	IconThreadMore    = icon("thread-more")
	IconSummary       = icon("summary")
	IconSubagent      = icon("subagent")
)

// Zeta 自己画的：
var (
	IconUltra         = icon("ultra")
	IconPersistent    = icon("persistent")
	IconBack          = icon("back")
	IconMore          = icon("more")
	IconCopy          = icon("copy")
	IconSearch        = icon("search")
	IconSettings      = icon("settings")
	IconForward       = icon("chevron-forward") // 行尾的箭头
	IconOK            = icon("ok")
	IconDelete        = icon("delete")
	IconRefresh       = icon("refresh")
	IconEdit          = icon("edit")
	IconClose         = icon("close")
	IconFile          = icon("file")
	IconFolder        = icon("folder")
	IconTodo          = icon("select-all")
	IconTimer         = icon("timer")
	IconImage         = icon("image")
	IconFavorites     = icon("favorites")
	IconLink          = icon("link")
	IconPin           = icon("pin")
	IconTheme         = icon("theme")    // 设置里的外观
	IconDownload      = icon("download") // 看大图的保存
	IconBrand         = icon("brand")
	IconAsk           = icon("reply-all")
	IconOutline       = icon("outline")
	IconArrowUp       = icon("arrow-up")
	IconArrowDown     = icon("arrow-down")
	IconChevronDown   = icon("chevron-down")
	IconExpand        = icon("expand")
	IconCollapse      = icon("collapse")
	IconChevronUp     = icon("chevron-up")   // IconChevronDown 倒过来：查找栏的「上一个」、收起
	IconChevronBack   = icon("chevron-back") // 行尾箭头左右翻过来：看大图的上一张
	IconStop          = icon("stop")
	IconPaperclip     = icon("paperclip")
	IconSparkle       = icon("sparkle")
	IconBolt          = icon("bolt")
	IconWrench        = icon("wrench")
	IconBranch        = icon("branch")
	IconPuzzle        = icon("puzzle")
	IconGlobe         = icon("globe")
	IconLightbulb     = icon("lightbulb")
	IconSearchText    = icon("search-text")
	IconNewChat       = icon("new-chat")
	IconPhone         = icon("phone")
	IconSwipe         = icon("swipe")
	IconTap           = icon("tap")
	IconTerminal      = icon("terminal")
	IconServer        = icon("server")
	IconWarning       = icon("warning")
	IconClock         = icon("clock")
	IconInfo          = icon("info")           // 设置里的版本
	IconArchive       = icon("archive")        // 归档：侧栏底部看归档的入口与多选归档（同 ZetaIcons.kt 的 Archive）
	IconUnarchive     = icon("unarchive")      // 取消归档：多选底栏取消归档（同 ZetaIcons.kt 的 Unarchive）
	IconExit          = icon("exit")           // 结束对话：多选底栏结束（同 ZetaIcons.kt 的 Exit）
	IconSidebar       = icon("sidebar")        // 收起、展开侧栏（桌面版自己的）
	IconHarnessClaude = icon("harness-claude") // Claude Code 工具标识
	IconHarnessAgy    = icon("harness-agy")    // Antigravity 工具标识
	IconHarnessCodex  = icon("harness-codex")  // Codex 工具标识
	IconWrapText      = icon("wrap-text")      // 自动折行开关（同 ZetaIcons.kt 的 WrapText）
	IconCode          = icon("code")           // 代码与配置（同 ZetaIcons.Code）
	IconSheet         = icon("sheet")          // 表格文件（同 ZetaIcons.Sheet）
	IconPlus          = icon("plus")           // 添加入口（同 ZetaIcons.Plus）
)

// 文件类型图标，路径同 MiuixSymbolIcons（Apache-2.0，https://github.com/compose-miuix-ui/miuix）。
var (
	IconVideo       = icon("video")        // 视频文件（同 MiuixSymbolIcons.Video）
	IconAudio       = icon("audio")        // 音频文件（同 MiuixSymbolIcons.Music1）
	IconPdf         = icon("pdf")          // PDF 文档（同 MiuixSymbolIcons.GeneratePdf）
	IconFileArchive = icon("file-archive") // 压缩包与安装包（同 MiuixSymbolIcons.Compress）
	IconSlide       = icon("slide")        // 演示文稿（同 MiuixSymbolIcons.Ppt）
)

// 工作流与协同队伍的图标。流程、巡检是 Zeta 自己画的，其余路径取自 Lucide（ISC，https://lucide.dev，许可见关于页），
// 线宽改成和别的图标一样的 1.7。
var (
	IconFlow       = icon("flow")
	IconPulse      = icon("pulse")
	IconTeam       = icon("lucide-users-round")
	IconNetwork    = icon("lucide-network")
	IconOps        = icon("lucide-server")
	IconBuild      = icon("lucide-square-pen")
	IconResearch   = icon("lucide-telescope")
	IconReview     = icon("lucide-clipboard-check")
	IconCircleUser = icon("lucide-circle-user-round")
	IconExternal   = icon("lucide-external-link")
)

// 输入栏底栏模型按钮的图标（同 ZetaIcons.Model*，按中枢的模型图标键选，见 ModelMarkFor）。
var (
	IconModelClaudeFable  = icon("model-claude-fable")
	IconModelClaudeOpus   = icon("model-claude-opus")
	IconModelClaudeSonnet = icon("model-claude-sonnet")
	IconModelClaudeHaiku  = icon("model-claude-haiku")
	IconModelClaudeMythos = icon("model-claude-mythos")
	IconModelCodexAstra   = icon("model-codex-astra")
	IconModelCodexSol     = icon("model-codex-sol")
	IconModelCodexTerra   = icon("model-codex-terra")
	IconModelCodexLuna    = icon("model-codex-luna")
	IconModelOrchestrator = icon("model-orchestrator-halo") // Orchestrator 的外框，中间另写元素符号
	IconModelDefault      = icon("model-default")
	IconModelGeneric      = icon("model-generic")
)

// 权限模式的盾牌：里面的字母是模式的头一个字母（同手机版 Composer 的 modeIcon）。
var (
	IconShieldDefault = icon("shield-m") // 逐项确认（manual）
	IconShieldEdits   = icon("shield-e") // 自动接受编辑
	IconShieldPlan    = icon("shield-p") // 计划模式
	IconShieldAuto    = icon("shield-a") // 自动判断
	IconShieldBypass  = icon("shield-alert")
)

// 思考强度菜单里的 Ultracode 开关（同手机版 ZetaIcons.UltracodeOn、UltracodeOff）：开着是实心闪电，关着是同一道闪电的虚线轮廓。
var (
	IconUltracodeOn  = icon("ultracode-on")
	IconUltracodeOff = icon("ultracode-off")
	// IconBoltDouble 是速度档菜单里的 Ultrafast（同 ZetaIcons.BoltDouble）；标准、Fast 用上面两个
	IconBoltDouble = icon("bolt-double")
)

var gauges struct {
	sync.Mutex
	m map[gaugeKey]*ui.SVG
}

type gaugeKey struct {
	level, steps, bolts int
}

// 表盘与输入栏上下文圆环的尺寸（同 ZetaIcons）：roundOuter 是连线宽的外径，iconStroke 是默认线宽，都在 24 的画布里。
const (
	roundOuter = 19.5
	iconStroke = 1.7
)

// Gauge 是思考强度的表盘（照搬 ZetaIcons.gauge）：240° 的仪表弧上 steps 格刻度，从左下（150°）经正上方到右下（30°），
// 亮 level 格，指针指着最后亮的那格；level 为 0 是不知道档位，刻度全暗、指针朝上。圆心在画布正中，和外面的圆钮同心，
// 连线宽的外径和上下文圆环一样大。bolts 为 1 时在表盘下方露出单闪电，为 2 时在开口内画两道错开的实心闪电。
func Gauge(level, steps, bolts int) *ui.SVG {
	steps = max(steps, 1)
	level = max(0, min(level, steps))
	key := gaugeKey{level, steps, bolts}
	gauges.Lock()
	defer gauges.Unlock()
	if g, ok := gauges.m[key]; ok {
		return g
	}
	g := ui.MustParseSVG([]byte(gaugeSVG(level, steps, bolts)))
	if gauges.m == nil {
		gauges.m = map[gaugeKey]*ui.SVG{}
	}
	gauges.m[key] = g
	return g
}

// ultracodeUnderGauge 是表盘下面那道大闪电露出来的下半截（同手机版 ZetaIcons 的 ULTRACODE_UNDER_GAUGE）：
// 左上斜边、左折角、下尖、右斜边，上端截在表盘下方开口的上沿（y 14.4），和指针的轴心隔开。线宽 1.5，比刻度细一点。
const ultracodeUnderGauge = `<path d="M7.71 14.4L6.6 16.3L11.4 16.3L9.8 21.9L15.01 14.4" stroke-width="1.5"/>`
const ultrafastUnderGauge = `<path d="M10.75 15.1 6.6 19.1H9.28L8.55 22 12.7 17.87H10.04ZM15.95 14.45 12.95 17.35H14.6L13.93 20.6 17.95 16.73H15.51Z" fill="currentColor" stroke="none"/>`

func gaugeSVG(level, steps, bolts int) string {
	const cx, cy, r = 12.0, 12.0, (roundOuter - iconStroke) / 2
	const span, first = 240.0, 150.0
	polar := func(radius, deg float64) (float64, float64) {
		rad := deg * math.Pi / 180
		return cx + radius*math.Cos(rad), cy + radius*math.Sin(rad)
	}
	step := span / float64(steps)
	gap := max(6.0*5/float64(steps), 6.8)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="%g" stroke-linecap="round" stroke-linejoin="round">`, iconStroke)
	switch bolts {
	case 1:
		b.WriteString(ultracodeUnderGauge)
	case 2:
		b.WriteString(ultrafastUnderGauge)
	}
	for i := range steps {
		start, end := first+float64(i)*step+gap, first+float64(i+1)*step-gap
		x0, y0 := polar(r, start)
		x1, y1 := polar(r, end)
		large := 0
		if end-start > 180 {
			large = 1
		}
		opacity := 0.4
		if i < level {
			opacity = 1
		}
		fmt.Fprintf(&b, `<path d="M%.3f %.3fA%g %g 0 %d 1 %.3f %.3f" stroke-opacity="%.1f"/>`, x0, y0, r, r, large, x1, y1, opacity)
	}
	angle := 270.0
	if level > 0 {
		angle = first + (float64(level)-0.5)*step
	}
	nx, ny := polar(5.5, angle)
	fmt.Fprintf(&b, `<path d="M%g %gL%.3f %.3f"/>`, cx, cy, nx, ny)
	fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="1.7" fill="currentColor" stroke="none"/></svg>`, cx, cy)
	return b.String()
}
