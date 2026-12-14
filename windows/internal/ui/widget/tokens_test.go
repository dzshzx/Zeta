package widget_test

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestStatusTones(t *testing.T) {
	tones := []widget.StatusTone{
		widget.StatusNeutral,
		widget.StatusRunning,
		widget.StatusSuccess,
		widget.StatusWarning,
		widget.StatusError,
		widget.StatusDisabled,
	}
	for _, dark := range []bool{false, true} {
		k := widget.For(dark)
		for _, tone := range tones {
			if c := widget.StatusColor(k, tone); c.A == 0 {
				t.Errorf("dark=%v tone=%d: StatusColor alpha is 0", dark, tone)
			}
			if c := widget.StatusTextColor(k, tone); c.A == 0 {
				t.Errorf("dark=%v tone=%d: StatusTextColor alpha is 0", dark, tone)
			}
			if c := widget.StatusFill(k, tone); c.A == 0 {
				t.Errorf("dark=%v tone=%d: StatusFill alpha is 0", dark, tone)
			}
			if c := widget.StatusEdge(k, tone); c.A == 0 {
				t.Errorf("dark=%v tone=%d: StatusEdge alpha is 0", dark, tone)
			}
		}
		th := widget.Theme(dark)
		if th.AccentPressed == th.Accent {
			t.Errorf("dark=%v: AccentPressed equals Accent", dark)
		}
	}
}

func TestTokensAndWidgets(t *testing.T) {
	for _, dark := range []bool{false, true} {
		k := widget.For(dark)
		if k.FindMatch.A == 0 || k.FindCurrent.A == 0 || k.PanelShadow.A == 0 {
			t.Errorf("dark=%v: FindMatch/FindCurrent/PanelShadow 存在零透明度色值", dark)
		}
	}
	testListSwitchAndCheckRows(t)
	testProgressBarAccess(t)
}

func testListSwitchAndCheckRows(t *testing.T) {
	on, clicks := false, 0
	tt := tester.New(t, func() {
		widget.HeaderSubtitle("Title", "Subtitle", nil, nil)
		widget.Group("Group", "Foot", func(l *widget.List) {
			l.SwitchRow("sw", "Auto Save", "Save on exit", &on, false)
			l.CheckRow("ck", "Option A", "Enabled", true, func() { clicks++ })
		})
	}, 600, 320)
	tt.Frame()
	if r, ok := tt.Find("Option A"); ok {
		tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	} else {
		t.Fatal("未找到 CheckRow 标题")
	}
	if clicks != 1 {
		t.Errorf("点击 CheckRow 触发 %d 次，期望 1", clicks)
	}
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "Auto Save"); !ok || sw.Checked {
		t.Fatalf("SwitchRow 无障碍状态异常: ok=%v checked=%v", ok, sw.Checked)
	}
}

func testProgressBarAccess(t *testing.T) {
	tt := tester.New(t, func() {
		widget.ProgressBar(0.25, s.Color{}, "Sync")
		widget.LoadingCenter("Loading")
	}, 400, 200)
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, "Sync"); !ok || bar.Now != 0.25 {
		t.Fatalf("ProgressBar 无障碍进度异常: ok=%v now=%v", ok, bar.Now)
	}
}

func TestWeightRoles(t *testing.T) {
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"WeightBody", widget.WeightBody, 400},
		{"WeightAction", widget.WeightAction, 500},
		{"WeightLabel", widget.WeightLabel, 500},
		{"WeightItemTitle", widget.WeightItemTitle, 500},
		{"WeightMarkdownLink", widget.WeightMarkdownLink, 500},
		{"WeightSelected", widget.WeightSelected, 600},
		{"WeightPageTitle", widget.WeightPageTitle, 600},
		{"WeightDialogTitle", widget.WeightDialogTitle, 600},
		{"WeightSectionTitle", widget.WeightSectionTitle, 600},
		{"WeightMetric", widget.WeightMetric, 600},
		{"WeightMarkdownHeading", widget.WeightMarkdownHeading, 600},
		{"WeightStrong", widget.WeightStrong, 700},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %d，期望 %d", tc.name, tc.got, tc.want)
		}
	}
}

func TestMarkdownBaseThemeWeights(t *testing.T) {
	if got := widget.Theme(false).Font; got != widget.Sans {
		t.Errorf("Theme.Font = %q，期望 %q", got, widget.Sans)
	}
	if !strings.Contains(widget.Sans, "MiSans VF") {
		t.Errorf("Sans = %q，期望包含 MiSans VF", widget.Sans)
	}
	if !strings.HasPrefix(widget.Mono, "Cascadia Mono, Consolas, monospace,") || !strings.Contains(widget.Mono, "MiSans VF") {
		t.Errorf("Mono = %q，期望西文走系统等宽、中文回退 MiSans VF", widget.Mono)
	}
	tt := tester.New(t, func() {
		th := widget.MarkdownBaseTheme(0)
		if th.StrongWeight != widget.WeightStrong {
			t.Errorf("StrongWeight = %d，期望 %d", th.StrongWeight, widget.WeightStrong)
		}
		if th.LinkWeight != widget.WeightMarkdownLink {
			t.Errorf("LinkWeight = %d，期望 %d", th.LinkWeight, widget.WeightMarkdownLink)
		}
		if th.LineHeight < 1.5 || th.CodeLineHeight < 1.5 {
			t.Errorf("LineHeight=%v CodeLineHeight=%v 偏小", th.LineHeight, th.CodeLineHeight)
		}
		if thinking := widget.MarkdownBaseTheme(widget.SizeBodyM); thinking.InlineCodeSize*thinking.FontSize < widget.SizeBodyXS-1e-3 {
			t.Errorf("thinking 行内代码字号 = %v DIP，低于最小字号 %v", thinking.InlineCodeSize*thinking.FontSize, widget.SizeBodyXS)
		}
		for i, h := range th.Headings {
			want := widget.WeightMarkdownHeading
			if i == 0 {
				want = widget.WeightStrong
			}
			if h.Weight != s.Weight(want) {
				t.Errorf("Headings[%d].Weight = %d，期望 %d", i, h.Weight, want)
			}
		}
	}, 200, 100)
	tt.Frame()
}
