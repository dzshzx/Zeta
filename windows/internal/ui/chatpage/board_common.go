package chatpage

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

type boardTab struct {
	label  string
	active bool
	click  func()
}

func boardTabBar(c *ui.Context, tabs ...boardTab) {
	k := widget.Of(c)
	ui.Column(c).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(0, 16).Shrink(0).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.Divider).Children(func() {
			ui.Row(c).Gap(20).AlignItems(ui.Center).Children(func() {
				for _, t := range tabs {
					boardTabButton(c, t.label, t.active, t.click)
				}
			})
			ui.Spacer(c)
			ui.Text(c, locales.SwarmEscBack()).FontSize(widget.SizeBodyXS).TextColor(k.Tertiary).Shrink(0)
		})
	})
}

func boardTabButton(c *ui.Context, label string, active bool, onClick func()) {
	k := widget.Of(c)
	b := ui.ButtonBase(c).Label(label).Padding(8, 2, 10, 2).Cursor(ui.CursorPointer)
	ink := k.Secondary
	weight := 0
	if active {
		ink = k.Text
		weight = widget.Medium
		b.BorderWidth(0, 0, 2, 0).BorderColor(k.Primary)
	} else {
		b.BorderWidth(0, 0, 2, 0).BorderColor(ui.Color{})
		if b.Hovered() {
			ink = k.Text
		}
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(widget.SizeBodyM).FontWeight(weight).TextColor(ink).SingleLine()
	})
	b.OnClick(onClick)
}

type boardAlertItem struct {
	key      string
	text     string
	severity string
	targetID string
}

func boardAlertTone(severity string) widget.StatusTone {
	if severity == chat.SwarmAlertSeverityError {
		return widget.StatusError
	}
	return widget.StatusWarning
}

func boardAlertsCard(c *ui.Context, keyPrefix string, alerts []boardAlertItem, onClick func(targetID string)) {
	if len(alerts) == 0 {
		return
	}
	k := widget.Of(c)
	cardTone := widget.StatusWarning
	for _, alert := range alerts {
		if alert.severity == chat.SwarmAlertSeverityError {
			cardTone = widget.StatusError
			break
		}
	}
	card := widget.Surface{
		Shape: widget.ShapeCard,
		Fill:  widget.StatusFill(k, cardTone),
		Edge:  widget.StatusEdge(k, cardTone),
	}.Paint(ui.Column(c)).Margin(4, 16, 12, 16).Clip()
	card.Children(func() {
		for i, alert := range alerts {
			if i > 0 {
				ui.Box(c).Height(1).Margin(0, 16).Background(widget.StatusEdge(k, cardTone))
			}
			boardAlertRow(c, keyPrefix, alert, onClick)
		}
	})
}

func boardNoticeBox(c *ui.Context, text string, tone widget.Tone) {
	ui.Column(c).FillWidth().Padding(4, 16, 8, 16).Children(func() {
		widget.Notice(c, text, tone)
	})
}

func boardFollowLatestSwitch(c *ui.Context, follow *bool, onChange func(bool)) {
	k := widget.Of(c)
	prev := *follow
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, locales.SwarmFollowLatest()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
		widget.Switch(c, follow).Label(locales.SwarmFollowLatest())
	})
	if *follow != prev && onChange != nil {
		onChange(*follow)
	}
}

func boardAlertRow(c *ui.Context, keyPrefix string, alert boardAlertItem, onClick func(targetID string)) {
	k := widget.Of(c)
	targetID := strings.TrimSpace(alert.targetID)
	key := keyPrefix + alert.key
	var row ui.Element
	if targetID != "" && onClick != nil {
		row = ui.ButtonBase(c.Key(key)).Label(alert.text).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		switch {
		case row.Pressed():
			row.Background(k.Press)
		case row.Hovered():
			row.Background(k.Hover)
		}
		row.OnClick(func() { onClick(targetID) })
	} else {
		row = ui.Row(c.Key(key))
	}
	row.FillWidth().MinHeight(40).Padding(8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, widget.IconWarning).Size(16, 16).TextColor(widget.StatusColor(k, boardAlertTone(alert.severity))).Shrink(0)
		ui.Text(c, alert.text).FontSize(widget.SizeBodyS).FontWeight(widget.Medium).TextColor(k.Text).Grow(1).MinWidth(0)
		if targetID != "" && onClick != nil {
			ui.Icon(c, widget.IconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
		}
	})
}

func boardMessageSegment(c *ui.Context, key string, fill ui.Color, first, last bool, body func()) {
	k := widget.Of(c)
	seg := widget.CardSegment(ui.Column(c.Key(key)), k, fill, first, last)
	seg.Children(func() {
		if !first {
			ui.Box(c).Height(1).Margin(0, 16).Background(k.Divider)
		}
		ui.Column(c).FillWidth().Padding(12, 16).Gap(6).Children(body)
	})
}

func syncBoardFollowState(list *ui.ListState, followLatest *bool, scrollPending *bool) {
	first, last := list.Visible()
	if last < first {
		return
	}
	if list.AtEnd() {
		*scrollPending = false
		return
	}
	if *followLatest && !*scrollPending {
		*followLatest = false
		list.FollowEnd = false
	}
}

func boardShowBackToLatest(list *ui.ListState, rows int, followLatest bool) bool {
	if rows == 0 || followLatest {
		return false
	}
	first, last := list.Visible()
	return last >= first && !list.AtEnd()
}

func boardBackToLatestOverlay(c *ui.Context, show bool, label string, onJump func()) {
	if !show {
		return
	}
	ui.Row(c.Key("board-back-to-latest")).Absolute().Left(0).Right(0).Bottom(12).Justify(ui.Center).PassThrough().
		Children(func() {
			widget.FloatingButton(c, widget.IconArrowDown, label).OnClick(onJump)
		})
}

func boardLoadingGroup(c *ui.Context) {
	widget.Group(c, "", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
}

func boardStatusDot(c *ui.Context, tone widget.StatusTone, hollow bool) {
	if hollow {
		widget.StatusDotHollow(c, tone, widget.StatusDotMD)
		return
	}
	widget.StatusDot(c, tone, widget.StatusDotMD)
}
