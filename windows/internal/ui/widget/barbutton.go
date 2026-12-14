package widget

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// 输入栏按钮共用同一高度，窄窗只保留图标。
const (
	BarButtonSize float32 = ControlMD
	BarIconSize   float32 = 18
)

const barScale = BarIconSize / 20

// BarButton 是纯图标按钮。完整说明同时用作悬停提示和读屏名字。
func BarButton(c *ui.Context, b ui.Element, label string, content func(ink ui.Color)) ui.Element {
	return BarChoice(c, b, label, "", content)
}

// BarChoice 在有空间时给菜单加上当前值和下拉箭头。长名字只在按钮上省略。
func BarChoice(c *ui.Context, b ui.Element, label, value string, content func(ink ui.Color)) ui.Element {
	k := Of(c)
	ink := k.Text
	if b.IsDisabled() {
		ink = k.DisabledText
	}
	b.Height(BarButtonSize).Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(label).Shrink(0).DimDisabled(false)
	shape := ShapeControl
	if value == "" {
		b.Width(BarButtonSize)
		shape = Rounded(BarButtonSize / 2)
	} else {
		b.Padding(0, 8).Gap(6)
	}
	Surface{Shape: shape}.PaintInteractive(c, b).Children(func() {
		content(ink)
		if value != "" {
			ui.Text(c, value).FontSize(SizeBodyS).FontWeight(WeightAction).TextColor(ink).MaxWidth(132).SingleLine().Ellipsis("…")
			if !b.IsDisabled() {
				ui.Icon(c, IconChevronDown).Size(12, 12).TextColor(k.Secondary)
			}
		}
	})
	return b
}

// BarIcon 是只画一个图标 icon 的 BarButton。
func BarIcon(c *ui.Context, b ui.Element, icon *ui.SVG, label string) ui.Element {
	return BarButton(c, b, label, func(ink ui.Color) { ui.Icon(c, icon).Size(BarIconSize, BarIconSize).TextColor(ink) })
}

// BarRing 是上下文用量的圆环（同手机版 UsageControls 的 ContextRing）：外径按 ZetaIcons.ROUND_OUTER 折算，和思考强度的表盘
// 一样大、和圆钮同心；用了的一段是 ink，轨道是半透明的正文色；fraction 为 0（还不知道）时只画轨道。
func BarRing(c *ui.Context, fraction float32, ink ui.Color) ui.Element {
	track := Of(c).Tertiary
	size := BarIconSize * roundOuter / 24
	ring := ui.Box(c).Size(size, size).Radius(size/2).Border(1.6*barScale, track)
	if f := max(0, min(1, fraction)); f > 0 {
		ring.BorderConicGradient(ui.ConicGradient{Stops: []ui.GradientStop{
			{Color: ink, At: 0}, {Color: ink, At: f}, {Color: track, At: f}, {Color: track, At: 1},
		}})
	}
	return ring
}

// BarDigits 是圆钮里的两位数（主机负载的 CPU 百分数，同手机版 HostCpuButton）：字高和旁边的图标相当，满载写 99，确切的数在提示里。
func BarDigits(c *ui.Context, n int, ink ui.Color) ui.Element {
	size := 14 * barScale
	return ui.Text(c, itoa(max(0, min(n, 99)))).FontSize(size).FixedLineHeight(size).FontWeight(WeightAction).FontFeatures("tnum").
		TextColor(ink).SingleLine().Translate(0, -0.35)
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
func ModelIcon(c *ui.Context, m ModelMark, ink ui.Color) {
	if m.Icon != nil {
		ui.Icon(c, m.Icon).Size(BarIconSize, BarIconSize).TextColor(ink)
		return
	}
	glyph := func(size float32) {
		if m.Symbol == "" {
			return
		}
		t := ui.Text(c, m.Symbol).FontSize(size).FixedLineHeight(size).FontWeight(WeightAction).TextColor(ink).SingleLine().
			Translate(0, -0.03*size)
		if len(m.Symbol) > 1 {
			t.LetterSpacing(-0.025 * size)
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
	ui.Box(c).Size(halo, halo).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, IconModelOrchestrator).Size(halo, halo).TextColor(ink).Absolute().Top(0).Left(0)
		glyph(11 * barScale)
	})
}

// BarBadge 是和 BarButton 一样的圆，但点不了（只看不点的读数，如主机负载）：没有悬停底色和手形光标，label 是悬停提示和读屏名字。
func BarBadge(c *ui.Context, label string, content func(ink ui.Color)) ui.Element {
	k := Of(c)
	b := ui.Box(c).Size(BarButtonSize, BarButtonSize).Radius(BarButtonSize / 2).Background(k.Chip).Justify(ui.Center).
		AlignItems(ui.Center).Label(label).Tooltip(label).Shrink(0)
	b.Children(func() { content(k.Text) })
	return b
}
