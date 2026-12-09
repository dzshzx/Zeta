package widget_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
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
	if testing.Short() && dir == "" {
		t.Skip("preview tests run only in full gate or with ZETA_PREVIEW_DIR")
	}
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
	showPass      bool
	seg, sel, tab int
	input, search string
	path, secret  string
	copiedAt      time.Time
	diff          *editor.DiffState
}

func runSpecimen(t *testing.T, dir, name string, dark bool) {
	st := &specimenState{
		swOn:   true,
		input:  "https://example.com",
		search: "keyword",
		path:   "/workspace/project",
		secret: "example-secret-value",
		diff: &editor.DiffState{
			Layout:     editor.DiffUnified,
			Indicators: editor.DiffClassic,
			FitContent: true,
			Old:        editor.NewBuffer("old := 1\n"),
			New:        editor.NewBuffer("new := 2\n"),
		},
	}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		c.SetTheme(widget.Theme(widget.SystemDark(c)))
		renderSpecimenPage(c, st)
	}, 900, 2060, ui.TesterOptions{Dark: dark})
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
			specimenSection(c, "Buttons", func() { specimenButtons(c, st) })
			specimenSection(c, "Status Tones", func() { specimenStatuses(c) })
			specimenSection(c, "Pills & Progress", func() { specimenPillsAndProgress(c) })
			specimenSection(c, "Notices", func() { specimenNotices(c) })
			specimenSection(c, "Controls & Inputs", func() { specimenControls(c, st) })
			specimenSection(c, "Tabs, Dock & DialogList", func() { specimenTabsAndDock(c, st) })
			specimenSection(c, "Markdown & Code Themes", func() { specimenMarkdownAndEditor(c, st) })
			specimenSection(c, "Forms & States", func() { specimenFormsAndStates(c, st) })
		})
	})
}

func specimenSection(c *ui.Context, title string, body func()) {
	k := widget.Of(c)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		widget.SectionHeading(c, title)
		widget.CardSurface(k).Paint(ui.Column(c)).
			FillWidth().Padding(16).Gap(12).Children(body)
	})
}

func specimenButtons(c *ui.Context, st *specimenState) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		widget.PrimaryButton(c, "Primary")
		widget.DialogButton(c, "Secondary", widget.Plain)
		widget.DialogButton(c, "Danger", widget.Destructive)
		widget.PrimaryButton(c, "Disabled").Disabled(true)
		widget.SmallPrimaryButton(c, "Small Primary")
		widget.SmallButton(c, "Small")
		widget.SmallButton(c, "Small MD", widget.ButtonHeight(widget.ControlMD))
		widget.SmallDangerButton(c, "Small Danger")
		widget.CopyButton(c, &st.copiedAt, "Copy", "sample", true)
		widget.SendButton(c, "Send", true)
		widget.SendButton(c, "Send Off", false)
		widget.StopButton(c, "Stop")
	})
}

func specimenPillsAndProgress(c *ui.Context) {
	k := widget.Of(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		widget.FilterChip(c, "All", true)
		widget.FilterChip(c, "Active", false)
		widget.Badge(c, "Running", widget.StatusRunning)
		widget.Badge(c, "Ready", widget.StatusSuccess)
		widget.Tag(c, "Warning", widget.StatusWarning)
		widget.Tag(c, "Error", widget.StatusError)
		widget.FloatingButton(c, widget.IconArrowDown, "").Label("Scroll")
		widget.FloatingButton(c, widget.IconArrowDown, "Latest")
		widget.FoldChevron(c, false, 16)
		widget.FoldChevron(c, true, 16)
		widget.ExpandChevron(c, false, 16)
		widget.ExpandChevron(c, true, 16)
	})
	widget.ProgressBar(c, 0.65, k.PrimaryText, "Upload progress")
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
	widget.InputWithEnd(c, "path", &st.path, "Path", "Path", true, func() {
		widget.FlatButton(c, widget.IconForward, "Go", widget.FlatSM, widget.FlatIconSM)
	})
}

func specimenTabsAndDock(c *ui.Context, st *specimenState) {
	k := widget.Of(c)
	widget.TabBar(c, st.tab, []widget.TabItem{
		{Key: "overview", Label: "Overview", Count: 3},
		{Key: "logs", Label: "Logs"},
	}, func(i int) { st.tab = i })
	widget.DialogList(c, func() {
		ui.Row(c).FillWidth().Padding(8, 12).Children(func() {
			ui.Text(c, "DialogList item 1").FontSize(widget.SizeBodyM).TextColor(k.Text)
		})
		ui.Box(c).FillWidth().Height(1).Background(k.Divider)
		ui.Row(c).FillWidth().Padding(8, 12).Children(func() {
			ui.Text(c, "DialogList item 2").FontSize(widget.SizeBodyM).TextColor(k.Secondary)
		})
	})
	ui.Column(c).FillWidth().Gap(0).Children(func() {
		widget.DockTray(c, func() {
			ui.Row(c).FillWidth().MinHeight(widget.DockRowHeight).Padding(0, 14).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "DockTray attached row").FontSize(widget.SizeBodyS).TextColor(k.Text)
			})
		})
		widget.DockShadow(widget.DockSurface(k).Paint(ui.Box(c)).FillWidth().Padding(14).Children(func() {
			ui.Text(c, "DockSurface primary base").FontSize(widget.SizeBodyM).TextColor(k.Secondary)
		}), k)
	})
}

func specimenMarkdownAndEditor(c *ui.Context, st *specimenState) {
	k := widget.Of(c)
	mdTheme := widget.MarkdownBaseTheme(c, widget.SizeBodyM)
	markdown.View(c, "Inline `code` and **bold** text.\n\n```go\nfmt.Println(\"ok\")\n```", &markdown.Options{Theme: &mdTheme}).FillWidth()
	st.diff.Theme = widget.EditorTheme(c, k.NestedBlock)
	widget.Surface{Shape: widget.ShapeBlock, Fill: k.NestedBlock, Edge: k.Divider}.Paint(ui.Box(c)).FillWidth().Clip().Children(func() {
		editor.DiffView(c.Key("diff"), st.diff).FillWidth()
	})
}

func specimenFormsAndStates(c *ui.Context, st *specimenState) {
	widget.HeaderCrumb(c, "Device", "Tool page", func() {})
	widget.FormField(c, "Endpoint", "", "Invalid endpoint format", func() {
		widget.PasswordInput(c, "secret", &st.secret, &st.showPass, "API Key", "Enter key", false)
	})
	ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		widget.SelectMenu(c, "sel", "Choice", []string{"Option A", "Option B"}, st.sel, false, func(i int) { st.sel = i })
		widget.SelectMenuWithValue(c, "sel-dis", "Disabled", "—", []string{"Option A"}, -1, true, func(int) {})
		widget.TextButton(c, "Retry")
	})
	widget.StatLine(c, "Context", "42.0%")
	widget.Card(c, func(l *widget.List) {
		l.Row(widget.Row{Title: "Row with tag", Summary: "1.0 · 12% used", Tag: "Default", Arrow: true, OnClick: func() {}})
		widget.LoadingRow(l, "Loading…")
		widget.EmptyRow(l, "No items yet.")
		l.CustomRow("custom", "Custom action", 12, func() {}, func() {
			ui.Text(c, "Custom clickable row").FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Text).Grow(1)
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(widget.Of(c).Tertiary).Margin(0, -4, 0, -4).Shrink(0)
		})
		l.Block(func() {
			ui.Text(c, "Card block content").FontSize(widget.SizeBodyS).TextColor(widget.Of(c).Secondary)
		})
		widget.ErrorRow(l, "Request failed", "Connection timed out", func() {})
	}).FillWidth()
	k := widget.Of(c)
	ui.Column(c).FillWidth().Children(func() {
		widget.CardSegment(ui.Column(c), k, k.Card, true, false).Padding(10, 16).Children(func() {
			ui.Text(c, "CardSegment first").FontSize(widget.SizeBodyS).TextColor(k.Text)
		})
		widget.CardSegment(ui.Column(c), k, k.Card, false, true).Padding(10, 16).Children(func() {
			ui.Text(c, "CardSegment last").FontSize(widget.SizeBodyS).TextColor(k.Secondary)
		})
	})
	widget.Footnote(c, "Footnote helper text.")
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
	on, checked, changes, clicks := false, true, 0, 0
	tt := ui.NewTester(func(c *ui.Context) {
		widget.HeaderSubtitle(c, "Title", "Subtitle", nil, nil)
		widget.Group(c, "Group", "Foot", func(l *widget.List) {
			if l.SwitchRow("sw", "Auto Save", "Save on exit", &on, false) {
				changes++
			}
			l.CheckRow("ck", "Option A", "Enabled", checked, func() { clicks++ })
		})
	}, 600, 320)
	tt.Frame()
	if r, ok := tt.Find("Option A"); ok {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	} else {
		t.Fatal("未找到 CheckRow 标题")
	}
	if clicks != 1 {
		t.Errorf("点击 CheckRow 触发 %d 次，期望 1", clicks)
	}
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, "Auto Save"); !ok || sw.Checked {
		t.Fatalf("SwitchRow 无障碍状态异常: ok=%v checked=%v", ok, sw.Checked)
	}
	_ = changes
}

func testProgressBarAccess(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		widget.ProgressBar(c, 0.25, ui.Color{}, "Sync")
		widget.LoadingCenter(c, "Loading")
	}, 400, 200)
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, "Sync"); !ok || bar.Now != 0.25 {
		t.Fatalf("ProgressBar 无障碍进度异常: ok=%v now=%v", ok, bar.Now)
	}
}
