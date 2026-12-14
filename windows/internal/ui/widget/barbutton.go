package widget

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 输入栏底下那排圆钮（同手机版 ChatBottomBar 的 BarButton）：一律只画图标、不写字，当前值写在悬停提示和读屏名字里，
// 输入栏不会被文字撑宽。手机版是 36dp 的圆配 20dp 的图标位，桌面按鼠标尺寸收成 32 配 18，比例一样。
const (
	BarButtonSize float32 = ControlMD
	BarIconSize   float32 = 18
)

const barScale = BarIconSize / 20

// BarButton 给按钮 b（ButtonBase，或菜单的触发器）输入栏底栏圆钮的样子：BarButtonSize 的圆、淡灰底，悬停、按下时深一点；
// content 在正中画图标，ink 是图标的颜色：平时是正文色单色（同手机版去色后的底栏），b 点不了时是禁用色（变灰，不另外半透明）。
// label 是悬停提示，也是读屏名字，写全当前值，如「权限模式：逐项确认」。调用前先设好 b 的 Disabled。
func BarButton(b ui.Element, label string, content func(ink s.Color)) ui.Element {
	k := Of()
	b.Style(s.Width(BarButtonSize), s.Height(BarButtonSize), s.Radius(BarButtonSize/2),
		s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
		buttonFeedback(k.Chip, k.Chip.Mix(k.Text, 0.06), k.Chip.Mix(k.Text, 0.12))).
		Label(label).Tooltip(label).DimDisabled(false)
	b.Children(func() { content(k.Text) })
	return b
}

func barInk(ink s.Color) s.Attr {
	return s.Of(s.TextColor(ink), s.Disabled(s.TextColor(Of().DisabledText)))
}

// BarIcon 是只画一个图标 icon 的 BarButton。
func BarIcon(b ui.Element, icon *ui.SVG, label string) ui.Element {
	return BarButton(b, label, func(ink s.Color) {
		ui.Icon(icon).Style(s.Width(BarIconSize), s.Height(BarIconSize), barInk(ink))
	})
}

// BarRing 是上下文用量的圆环（同手机版 UsageControls 的 ContextRing）：外径按 ZetaIcons.ROUND_OUTER 折算，和思考强度的表盘
// 一样大、和圆钮同心；用了的一段是 ink，轨道是半透明的正文色；fraction 为 0（还不知道）时只画轨道。
func BarRing(fraction float32, ink s.Color) ui.Element {
	k := Of()
	track := k.Text.Alpha(0.12)
	if k.Dark {
		track = k.Text.Alpha(0.16)
	}
	size := BarIconSize * roundOuter / 24
	ring := ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.BorderWidth(1.6*barScale), s.BorderColor(track))
	if f := max(0, min(1, fraction)); f > 0 {
		gradient := func(color s.Color) s.Attr {
			return ui.BorderGradient(ui.ConicGradient{Stops: []ui.GradientStop{
				{Color: color, At: 0}, {Color: color, At: f}, {Color: track, At: f}, {Color: track, At: 1},
			}})
		}
		ring.Style(gradient(ink), s.Disabled(gradient(k.DisabledText)))
	}
	return ring
}

// BarDigits 是圆钮里的两位数（主机负载的 CPU 百分数，同手机版 HostCpuButton）：字高和旁边的图标相当，满载写 99，确切的数在提示里。
func BarDigits(n int, ink s.Color) ui.Element {
	size := 14 * barScale
	return ui.Text(itoa(max(0, min(n, 99)))).Style(s.FontSize(size), s.FixedLineHeight(size), s.FontWeight(s.Weight(WeightAction)), s.FontFeatures("tnum"), barInk(ink), s.SingleLine(true), s.Translate(0, -0.35))
}

// ModelMark 是模型按钮上画什么（同手机版 ModelButton 的 ModelIcon）：Icon 不为空时画它；否则 Halo 时先画 Orchestrator 的外框，
// Symbol 不为空时写这个元素符号（Antigravity 的 Ne、H、C、Ar）。
type ModelMark struct {
	Icon   *ui.SVG
	Symbol string
	Halo   bool
}

var modelIcons = map[string]*ui.SVG{
	"claude.fable":  IconModelClaudeFable,
	"claude.opus":   IconModelClaudeOpus,
	"claude.sonnet": IconModelClaudeSonnet,
	"claude.haiku":  IconModelClaudeHaiku,
	"claude.mythos": IconModelClaudeMythos,
	"codex.astra":   IconModelCodexAstra,
	"codex.sol":     IconModelCodexSol,
	"codex.terra":   IconModelCodexTerra,
	"codex.luna":    IconModelCodexLuna,
	"default":       IconModelDefault,
}

// agyElements 是 Antigravity 各元素写的符号。
var agyElements = map[string]string{"neon": "Ne", "hydrogen": "H", "carbon": "C", "argon": "Ar"}

// ModelMarkFor 按中枢给的模型图标键（hub/chat 的 ModelIconKey）选模型按钮上画什么；认不出的键（含空串、codex.gpt）一律是通用的面具。
func ModelMarkFor(key string) ModelMark {
	if icon, ok := modelIcons[key]; ok {
		return ModelMark{Icon: icon}
	}
	if rest, ok := strings.CutPrefix(key, "agy.orch"); ok {
		return ModelMark{Halo: true, Symbol: agyElements[strings.TrimPrefix(rest, ".")]}
	}
	if el, ok := strings.CutPrefix(key, "agy."); ok && agyElements[el] != "" {
		return ModelMark{Symbol: agyElements[el]}
	}
	return ModelMark{Icon: IconModelGeneric}
}

// ModelIcon 在圆钮的图标位里画 m，颜色 ink。元素符号按 dp 定字号（同手机版 ModelGlyph），不随字号设置缩放：
// 单字母 15.5、双字母 13.5（稍收字距）、Orchestrator 外框中间 11；外框比图标位大，画满圆钮里手机版 26dp 的那一圈。
func ModelIcon(m ModelMark, ink s.Color) {
	if m.Icon != nil {
		ui.Icon(m.Icon).Style(s.Width(BarIconSize), s.Height(BarIconSize), barInk(ink))
		return
	}
	glyph := func(size float32) {
		if m.Symbol == "" {
			return
		}
		t := ui.Text(m.Symbol).Style(s.FontSize(size), s.FixedLineHeight(size), s.FontWeight(s.Weight(WeightAction)), barInk(ink), s.SingleLine(true), s.Translate(0, -0.03*size))
		if len(m.Symbol) > 1 {
			t.Style(s.LetterSpacing(-0.025 * size))
		}
	}
	if !m.Halo {
		size := float32(15.5)
		if len(m.Symbol) > 1 {
			size = 13.5
		}
		glyph(size * barScale)
		return
	}
	halo := 26 * barScale
	ui.Box().Style(s.Width(halo), s.Height(halo), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Icon(IconModelOrchestrator).Style(s.Width(halo), s.Height(halo), barInk(ink), s.Position(s.Absolute), s.Top(0), s.Left(0))
		glyph(11 * barScale)
	})
}

// BarBadge 是和 BarButton 一样的圆，但点不了（只看不点的读数，如主机负载）：没有悬停底色和手形光标，label 是悬停提示和读屏名字。
func BarBadge(label string, content func(ink s.Color)) ui.Element {
	k := Of()
	b := ui.Box().Style(s.Width(BarButtonSize), s.Height(BarButtonSize), s.Radius(BarButtonSize/2), s.Background(k.Chip), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Label(label).Tooltip(label)
	b.Children(func() { content(k.Text) })
	return b
}
