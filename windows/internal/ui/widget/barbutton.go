package widget

import (
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 输入栏按钮共用同一高度，窄窗只保留图标。
const (
	BarButtonSize float32 = ControlSM
	BarIconSize   float32 = 18
)

const barScale = BarIconSize / 20

// BarButton 是纯图标按钮。完整说明同时用作悬停提示和读屏名字。
func BarButton(b ui.Element, label string, content func(s.Color)) ui.Element {
	return BarChoice(b, label, "", content)
}

// BarChoice 在空间足够时显示当前值和下拉箭头。长名字只在按钮上省略。
func BarChoice(b ui.Element, label, value string, content func(s.Color)) ui.Element {
	k := Of()
	b.Style(s.Height(BarButtonSize), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true)).Label(label).Tooltip(label).DimDisabled(false)
	shape := ShapeControl
	if value == "" {
		b.Style(s.Width(BarButtonSize))
		shape = Rounded(BarButtonSize / 2)
	} else {
		b.Style(s.Padding(0, 8), s.Gap(6))
	}
	Surface{Shape: shape}.PaintInteractive(b).Children(func() {
		content(k.Text)
		if value != "" {
			ui.Text(value).Style(s.FontSize(SizeBodyS), s.FontWeight(s.Weight(WeightAction)), barInk(k.Text), s.MaxWidth(132), s.SingleLine(true), s.Ellipsis("…"))
			ui.Icon(IconChevronDown).Style(s.Width(12), s.Height(12), s.TextColor(k.Secondary), s.Disabled(s.Opacity(0)))
		}
	})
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
	track := k.Tertiary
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
// Symbol 不为空时写这个元素符号（Antigravity 的 Ne、He、H、C、Ar）。
type ModelMark struct {
	Icon   *ui.SVG
	Symbol string
	Halo   bool
}

var modelIcons = map[string]*ui.SVG{
	"claude.opus":   IconModelClaudeOpus,
	"claude.sonnet": IconModelClaudeSonnet,
	"codex.astra":   IconModelCodexAstra,
	"codex.sol":     IconModelCodexSol,
	"codex.terra":   IconModelCodexTerra,
	"codex.luna":    IconModelCodexLuna,
	"default":       IconModelDefault,
}

// ModelMarkFor 按中枢给的模型图标键（hub/chat 的 ModelIconKey）与元素符号（IconSymbol）选模型按钮上画什么；
// 认不出的键（含空串、codex.gpt）且无符号时一律是通用的面具。
func ModelMarkFor(key, symbol string) ModelMark {
	if icon, ok := modelIcons[key]; ok {
		return ModelMark{Icon: icon}
	}
	if key == "agy.orch" || strings.HasPrefix(key, "agy.orch.") {
		return ModelMark{Halo: true, Symbol: symbol}
	}
	if symbol != "" {
		return ModelMark{Symbol: symbol}
	}
	return ModelMark{Icon: IconModelGeneric}
}

// ModelIcon 在圆钮的图标位里画 m，颜色 ink。元素符号按 dp 定字号（乘 barScale，不随字号设置缩放）：
// 非 Orchestrator 放进 18×18 微徽章（单字母 13.5、双字母 11.5 并稍收字距）；Orchestrator 外框画满 26dp 一圈、中间 11。
func ModelIcon(m ModelMark, ink s.Color) {
	if m.Icon != nil {
		ui.Icon(m.Icon).Style(s.Width(BarIconSize), s.Height(BarIconSize), barInk(ink))
		return
	}
	multi := utf8.RuneCountInString(m.Symbol) > 1
	glyph := func(size float32) {
		if m.Symbol == "" {
			return
		}
		t := ui.Text(m.Symbol).Style(s.FontSize(size), s.FixedLineHeight(size), s.FontWeight(s.Weight(WeightAction)), barInk(ink), s.SingleLine(true), s.Translate(0, -0.03*size))
		if multi {
			t.Style(s.LetterSpacing(-0.025 * size))
		}
	}
	if !m.Halo {
		k := Of()
		size := float32(13.5)
		if multi {
			size = 11.5
		}
		badge := ui.Box().Style(s.Width(BarIconSize), s.Height(BarIconSize), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true))
		Surface{Shape: ShapeMicro, Fill: k.Chip, Edge: k.Divider}.Paint(badge).Children(func() {
			glyph(size * barScale)
		})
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
