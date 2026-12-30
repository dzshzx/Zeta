package designsync

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// RenderAndroidBlocks 生成 docs/design/android-design.md 所需的全部托管块（严格兼容 @google/design.md v0.5.0）。
func RenderAndroidBlocks(t AndroidTokens) map[string]string {
	var cb strings.Builder
	cb.WriteString("```yaml\ncolors:\n  light:\n")
	for _, c := range t.MiuixColors {
		fmt.Fprintf(&cb, "    %s: %q\n", c.Name, c.Light)
	}
	for _, c := range t.ZetaColors {
		fmt.Fprintf(&cb, "    %s: %q\n", c.Name, c.Light)
	}
	cb.WriteString("  dark:\n")
	for _, c := range t.MiuixColors {
		fmt.Fprintf(&cb, "    %s: %q\n", c.Name, c.Dark)
	}
	for _, c := range t.ZetaColors {
		fmt.Fprintf(&cb, "    %s: %q\n", c.Name, c.Dark)
	}
	cb.WriteString("```")

	var tb strings.Builder
	tb.WriteString("```yaml\ntypography:\n")
	for _, r := range t.TypeRoles {
		fmt.Fprintf(&tb, "  %s:\n", kebab(r.Name))
		fmt.Fprintf(&tb, "    fontFamily: %q\n", r.FontFamily)
		fmt.Fprintf(&tb, "    fontSize: %dpx\n", r.FontSize)
		fmt.Fprintf(&tb, "    fontWeight: %d\n", r.FontWeight)
		if r.LineHeight > 0 {
			fmt.Fprintf(&tb, "    lineHeight: %dpx\n", r.LineHeight)
		}
		if r.Tnum {
			tb.WriteString("    fontFeature: \"'tnum' 1\"\n")
		}
	}
	tb.WriteString("```\n\n")
	tb.WriteString("| Role | Source Weight | Value |\n|---|---|---|\n")
	for _, w := range t.FontWeights {
		fmt.Fprintf(&tb, "| `ZetaFontWeight.%s` | %s | `%d` |\n", w.Name, weightLabel(w.Value), w.Value)
	}

	var sb strings.Builder
	sb.WriteString("```yaml\nspacing:\n")
	for _, d := range t.Spacing {
		fmt.Fprintf(&sb, "  unit-%s: %spx\n", kebab(d.Name), d.Value)
	}
	for _, d := range t.Stroke {
		fmt.Fprintf(&sb, "  stroke-%s: %spx\n", kebab(d.Name), d.Value)
	}
	for _, d := range t.IconSize {
		fmt.Fprintf(&sb, "  icon-%s: %spx\n", kebab(d.Name), d.Value)
	}
	for _, d := range t.ControlSize {
		fmt.Fprintf(&sb, "  control-%s: %spx\n", kebab(d.Name), d.Value)
	}
	for _, d := range t.HandleSize {
		fmt.Fprintf(&sb, "  handle-%s: %spx\n", kebab(d.Name), d.Value)
	}
	for _, d := range t.DotSize {
		fmt.Fprintf(&sb, "  dot-%s: %spx\n", kebab(d.Name), d.Value)
	}
	for _, d := range t.Elevation {
		fmt.Fprintf(&sb, "  elevation-%s: %spx\n", kebab(d.Name), d.Value)
	}
	sb.WriteString("```\n\n")
	sb.WriteString("| Alpha Token | Value |\n|---|---|\n")
	for _, a := range t.Alpha {
		fmt.Fprintf(&sb, "| `ZetaAlpha.%s` | `%s` |\n", a.Name, a.Value)
	}

	var rb strings.Builder
	rb.WriteString("```yaml\nrounded:\n")
	for _, d := range t.Corner {
		fmt.Fprintf(&rb, "  %s: %spx\n", kebab(d.Name), d.Value)
	}
	rb.WriteString("  full: 9999px\n```")

	// @google/design.md v0.5.0 motion schema 仅接受 duration/delay/timingFunction；
	// 原始 folmeSpring damping/response 与 Window 弹簧参数输出在下方的对照表内。
	var mb strings.Builder
	mb.WriteString("```yaml\nmotion:\n")
	for _, m := range t.MotionSprings {
		dur := m.DurationNote
		if dur == "" {
			if m.TweenMs > 0 {
				dur = fmt.Sprintf("%dms", m.TweenMs)
			} else {
				dur = fmt.Sprintf("%dms", responseToMs(m.Response))
			}
		}
		fmt.Fprintf(&mb, "  %s:\n    duration: %s\n    delay: 0ms\n    timingFunction: %q\n", m.Name, dur, m.TimingFunc)
	}
	mb.WriteString("```\n\n")
	mb.WriteString("| Token | Engine | Damping | Response | Derived Stiffness | Tween |\n|---|---|---|---|---|---|\n")
	for _, m := range t.MotionSprings {
		engine := "folmeSpring"
		resp := m.Response + "s"
		stiff := deriveStiffness(m.Response)
		tween := "—"
		if m.Kind == "window" {
			engine = "FloatSpringSpec"
			resp = "—"
			stiff = m.Stiffness
		}
		if m.TweenMs > 0 {
			tween = fmt.Sprintf("%dms", m.TweenMs)
		}
		fmt.Fprintf(&mb, "| `%s` | `%s` | `%s` | `%s` | `%s` | %s |\n", m.Name, engine, m.Damping, resp, stiff, tween)
	}

	return map[string]string{
		"android-colors":     strings.TrimRight(cb.String(), "\n"),
		"android-typography": strings.TrimRight(tb.String(), "\n"),
		"android-spacing":    strings.TrimRight(sb.String(), "\n"),
		"android-rounded":    strings.TrimRight(rb.String(), "\n"),
		"android-motion":     strings.TrimRight(mb.String(), "\n"),
	}
}

// RenderWindowsBlocks 生成 docs/design/windows-design.md 所需的全部托管块（严格兼容 @google/design.md v0.5.0）。
func RenderWindowsBlocks(t WindowsTokens) map[string]string {
	var cb strings.Builder
	cb.WriteString("```yaml\ncolors:\n  light:\n")
	for _, c := range t.Colors {
		if c.Light != "" {
			fmt.Fprintf(&cb, "    %s: %q\n", kebab(c.Name), c.Light)
		}
	}
	cb.WriteString("  dark:\n")
	for _, c := range t.Colors {
		if c.Dark != "" {
			fmt.Fprintf(&cb, "    %s: %q\n", kebab(c.Name), c.Dark)
		}
	}
	cb.WriteString("```")

	fontFamily := firstFontFamily(t.Sans)
	var tb strings.Builder
	tb.WriteString("```yaml\ntypography:\n")
	for _, sz := range t.FontSizes {
		name := strings.TrimPrefix(sz.Name, "Size")
		fmt.Fprintf(&tb, "  %s:\n    fontFamily: %q\n    fontSize: %dpx\n    fontWeight: 400\n    lineHeight: 1.5\n", kebab(name), fontFamily, sz.Value)
	}
	tb.WriteString("```\n\n")
	fmt.Fprintf(&tb, "- **Sans**: `%s`\n- **Mono**: `%s`\n\n", t.Sans, t.Mono)
	tb.WriteString("| Role | Value |\n|---|---|\n")
	for _, w := range t.FontWeights {
		fmt.Fprintf(&tb, "| `widget.%s` | `%d` (%s) |\n", w.Name, w.Value, weightLabel(w.Value))
	}

	var rb strings.Builder
	rb.WriteString("```yaml\nrounded:\n")
	for _, d := range t.Radii {
		name := strings.TrimPrefix(d.Name, "Radius")
		fmt.Fprintf(&rb, "  %s: %spx\n", kebab(name), d.Value)
	}
	rb.WriteString("```")

	var sb strings.Builder
	sb.WriteString("```yaml\nspacing:\n")
	for _, d := range t.StatusDots {
		fmt.Fprintf(&sb, "  %s: %spx\n", kebab(d.Name), d.Value)
	}
	sb.WriteString("```")

	return map[string]string{
		"windows-colors":     strings.TrimRight(cb.String(), "\n"),
		"windows-typography": strings.TrimRight(tb.String(), "\n"),
		"windows-rounded":    strings.TrimRight(rb.String(), "\n"),
		"windows-sizing":     strings.TrimRight(sb.String(), "\n"),
	}
}

func firstFontFamily(stack string) string {
	first, _, _ := strings.Cut(stack, ",")
	return strings.Trim(strings.TrimSpace(first), "\"'")
}

func weightLabel(w int) string {
	switch w {
	case 400:
		return "Regular"
	case 500:
		return "Medium"
	case 600:
		return "SemiBold"
	case 700:
		return "Bold"
	default:
		return "Custom"
	}
}

func responseToMs(r string) int {
	f, err := strconv.ParseFloat(r, 64)
	if err != nil {
		return 0
	}
	return int(math.Round(f * 1000))
}

func deriveStiffness(r string) string {
	f, err := strconv.ParseFloat(r, 64)
	if err != nil || f <= 0 {
		return "—"
	}
	omega := 2 * math.Pi / f
	return fmt.Sprintf("%.0f", omega*omega)
}
