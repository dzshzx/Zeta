package widget_test

import (
	"math"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// blendOver 按标准 Porter-Duff Source-Over 把 fg 叠在完全不透明的 bg 上。
func blendOver(fg, bg ui.Color) ui.Color {
	a := float64(fg.A) / 255.0
	inv := 1.0 - a
	mix := func(f, b uint8) uint8 {
		return uint8(math.Round(float64(f)*a + float64(b)*inv))
	}
	return ui.Color{
		R: mix(fg.R, bg.R),
		G: mix(fg.G, bg.G),
		B: mix(fg.B, bg.B),
		A: 255,
	}
}

// relLuminance 计算 sRGB 颜色的 WCAG 2.1 相对亮度（0..1）。
func relLuminance(c ui.Color) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// contrastRatio 返回 fg 叠在 bg 上后的 WCAG 对比度（1..21）。
func contrastRatio(fg, bg ui.Color) float64 {
	if fg.A < 255 {
		fg = blendOver(fg, bg)
	}
	l1, l2 := relLuminance(fg), relLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// TestSidebarHoverSelectedHierarchy 锁定浅/深色下侧栏底色、悬停合成色与选中底色的明度关系与区分度，
// 防止浅色悬停比选中更暗或二者撞色回潮。
func TestSidebarHoverSelectedHierarchy(t *testing.T) {
	// 浅色：Selected（白底微浮起） > Sidebar > SidebarHover（悬停微沉），选中与悬停位于底色两侧，一眼可辨。
	l := widget.For(false)
	lBase := relLuminance(l.Sidebar)
	lHover := relLuminance(blendOver(l.SidebarHover, l.Sidebar))
	lSel := relLuminance(l.Selected)
	if !(lSel > lBase && lBase > lHover) {
		t.Fatalf("浅色侧栏明度层级错乱：Selected=%.4f Sidebar=%.4f Hover=%.4f（期望 Selected > Sidebar > Hover）", lSel, lBase, lHover)
	}
	if lSel-lBase < 0.05 || lBase-lHover < 0.05 {
		t.Fatalf("浅色侧栏层间明度差过小：Selected=%.4f Sidebar=%.4f Hover=%.4f", lSel, lBase, lHover)
	}

	// 深色：Selected > SidebarHover > Sidebar，明度单调递增且层级清晰。
	d := widget.For(true)
	dBase := relLuminance(d.Sidebar)
	dHover := relLuminance(blendOver(d.SidebarHover, d.Sidebar))
	dSel := relLuminance(d.Selected)
	if !(dSel > dHover && dHover > dBase) {
		t.Fatalf("深色侧栏明度层级错乱：Selected=%.4f Hover=%.4f Sidebar=%.4f（期望 Selected > Hover > Sidebar）", dSel, dHover, dBase)
	}
	if dSel-dHover < 0.005 || dHover-dBase < 0.003 {
		t.Fatalf("深色侧栏层间明度差过小：Selected=%.4f Hover=%.4f Sidebar=%.4f", dSel, dHover, dBase)
	}
}

// TestColorContrastCompliance 按 WCAG AA 分层锁死正文（≥ 4.5:1）与图形/辅助文字（≥ 3.0:1）对比度，
// 覆盖主按钮、危险按钮、三档正文、已结束图标及状态语义色在卡片/侧栏/状态淡底上的表现。
func TestColorContrastCompliance(t *testing.T) {
	const (
		minText    = 4.5
		minGraphic = 3.0
	)
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		k := widget.For(dark)
		surfaces := []struct {
			name string
			bg   ui.Color
		}{
			{"Window", k.Window},
			{"Card", k.Card},
			{"Sidebar", k.Sidebar},
			{"Selected", k.Selected},
			{"SidebarHover", blendOver(k.SidebarHover, k.Sidebar)},
			{"DockTray", k.DockTray},
		}

		check := func(desc string, fg, bg ui.Color, minRatio float64) {
			t.Helper()
			if r := contrastRatio(fg, bg); r < minRatio {
				t.Errorf("[%s] %s 对比度 %.2f:1 低于门槛 %.1f:1 (fg=%+v bg=%+v)", mode, desc, r, minRatio, fg, bg)
			}
		}

		// 1. 实心主按钮与实心危险按钮反色字（正文级 ≥ 4.5:1）
		check("OnPrimary on Primary", k.OnPrimary, k.Primary, minText)
		check("OnDanger on DangerFill", k.OnDanger, k.DangerFill, minText)

		// 2. 各主要表面上的正文（Text / Secondary ≥ 4.5:1）与辅助文字/图标（Tertiary / EndedIcon ≥ 3.0:1）
		for _, s := range surfaces {
			check("Text on "+s.name, k.Text, s.bg, minText)
			check("Secondary on "+s.name, k.Secondary, s.bg, minText)
			check("Tertiary on "+s.name, k.Tertiary, s.bg, minGraphic)
		}
		check("EndedIcon on Sidebar", k.EndedIcon, k.Sidebar, minGraphic)
		check("EndedIcon on Selected", k.EndedIcon, k.Selected, minGraphic)
		check("EndedIcon on SidebarHover", k.EndedIcon, blendOver(k.SidebarHover, k.Sidebar), minGraphic)

		// 3. 四类彩色状态语义字（Running / Success / Warning / Error）在卡片、选中行及各自 StatusFill 淡底上 ≥ 4.5:1
		tones := []struct {
			name string
			tone widget.StatusTone
		}{
			{"Running", widget.StatusRunning},
			{"Success", widget.StatusSuccess},
			{"Warning", widget.StatusWarning},
			{"Error", widget.StatusError},
		}
		for _, tc := range tones {
			fg := widget.StatusTextColor(k, tc.tone)
			check(tc.name+" on Card", fg, k.Card, minText)
			check(tc.name+" on Selected", fg, k.Selected, minText)
			fillBg := blendOver(widget.StatusFill(k, tc.tone), k.Card)
			check(tc.name+" on StatusFill", fg, fillBg, minText)
		}

		// 4. 深色代码块底色（CodeBody）不得比 Card/Dialog 更亮，维持视觉纵深
		if dark && relLuminance(k.CodeBody) > relLuminance(k.Dialog) {
			t.Errorf("[dark] CodeBody (%.4f) 不应比 Dialog (%.4f) 更亮", relLuminance(k.CodeBody), relLuminance(k.Dialog))
		}
	}
}
