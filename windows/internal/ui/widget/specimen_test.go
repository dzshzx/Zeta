package widget_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// TestStatusTones 核对浅深色下状态语义取色、淡底与细边均为有效颜色，且主按钮悬停混色不再与底色相同。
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

// TestSpecimenPreviews 在设了 ZETA_PREVIEW_DIR 时把基础零件与状态语义样板画成浅色、深色两张 PNG。
func TestSpecimenPreviews(t *testing.T) {
	dir := os.Getenv("ZETA_PREVIEW_DIR")
	for _, tc := range []struct {
		name string
		dark bool
	}{
		{"widget-specimen-light.png", false},
		{"widget-specimen-dark.png", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runSpecimen(t, dir, tc.name, tc.dark)
		})
	}
}

type specimenState struct {
	swOn, swOff   bool
	seg           int
	input, search string
}

func runSpecimen(t *testing.T, dir, name string, dark bool) {
	st := &specimenState{swOn: true, input: "https://example.com", search: "keyword"}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		c.SetTheme(widget.Theme(c.Theme().Dark))
		renderSpecimenPage(c, st)
	}, 900, 760, ui.TesterOptions{Dark: dark})
	tt.Frame()
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func renderSpecimenPage(c *ui.Context, st *specimenState) {
	k := widget.Of(c)
	ui.Scroll(c).Fill().Background(k.Window).Children(func() {
		ui.Column(c).FillWidth().Padding(24).Gap(20).Children(func() {
			specimenSection(c, "Buttons", func() { specimenButtons(c) })
			specimenSection(c, "Status Tones", func() { specimenStatuses(c) })
			specimenSection(c, "Notices", func() { specimenNotices(c) })
			specimenSection(c, "Controls & Inputs", func() { specimenControls(c, st) })
		})
	})
}

func specimenSection(c *ui.Context, title string, body func()) {
	k := widget.Of(c)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, title).FontSize(widget.SizeBodyXS).FontWeight(widget.Medium).TextColor(k.Secondary)
		widget.Surface{Shape: widget.ShapeCard, Fill: k.Card, Edge: k.Divider}.Paint(ui.Column(c)).
			FillWidth().Padding(16).Gap(12).Children(body)
	})
}

func specimenButtons(c *ui.Context) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		widget.PrimaryButton(c, "Primary")
		widget.Button(c, "Secondary")
		widget.DangerButton(c, "Danger")
		widget.PrimaryButton(c, "Disabled").Disabled(true)
		widget.SmallPrimaryButton(c, "Small Primary")
		widget.SmallButton(c, "Small")
		widget.SmallDangerButton(c, "Small Danger")
		widget.SendButton(c, "Send", true)
		widget.SendButton(c, "Send Off", false)
		widget.StopButton(c, "Stop")
	})
}

func specimenStatuses(c *ui.Context) {
	k := widget.Of(c)
	items := []struct {
		label  string
		tone   widget.StatusTone
		hollow bool
	}{
		{"Running", widget.StatusRunning, false},
		{"Success", widget.StatusSuccess, false},
		{"Warning", widget.StatusWarning, false},
		{"Error", widget.StatusError, false},
		{"Waiting", widget.StatusNeutral, true},
		{"Disabled", widget.StatusDisabled, false},
	}
	ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
		for _, it := range items {
			specimenStatusChip(c, k, it.label, it.tone, it.hollow)
		}
	})
}

func specimenStatusChip(c *ui.Context, k *widget.Colors, label string, tone widget.StatusTone, hollow bool) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		if hollow {
			widget.StatusDotHollow(c, tone, widget.StatusDotMD)
		} else {
			widget.StatusDot(c, tone, widget.StatusDotMD)
		}
		ui.Text(c, label).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).
			TextColor(widget.StatusTextColor(k, tone))
	})
}

func specimenNotices(c *ui.Context) {
	widget.Notice(c, "General informational note with neutral surface.", widget.Info)
	widget.Notice(c, "Connection is slow; retrying in 5 seconds.", widget.Caution)
	widget.Notice(c, "Failed to load configuration: permission denied.", widget.Failure)
	widget.Notice(c, "Configuration saved and verified.", widget.Success)
}

func specimenControls(c *ui.Context, st *specimenState) {
	ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
		widget.Switch(c, &st.swOn)
		widget.Switch(c, &st.swOff)
		widget.Segmented(c, "seg", "Mode", &st.seg, "Preview", "Edit")
		widget.IconButton(c, widget.IconCopy, "Copy")
		widget.ToggleIconButton(c, widget.IconWrapText, "Wrap", true)
	})
	ui.Row(c).Gap(12).FillWidth().Children(func() {
		widget.Input(c, &st.input).Grow(1)
		widget.SearchField(c, &st.search, "Search")
	})
}
