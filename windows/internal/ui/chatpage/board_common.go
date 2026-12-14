package chatpage

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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

func boardAlertsCard(keyPrefix string, alerts []boardAlertItem, onClick func(targetID string)) {
	if len(alerts) == 0 {
		return
	}
	k := widget.Of()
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
	}.Paint(ui.Column()).Style(s.Margin(4, 16, 12, 16), s.Overflow(s.Clip))
	card.Children(func() {
		for i, alert := range alerts {
			if i > 0 {
				ui.Box().Style(s.Height(1), s.Margin(0, 16), s.Background(widget.StatusEdge(k, cardTone)))
			}
			boardAlertRow(keyPrefix, alert, onClick)
		}
	})
}

func boardNoticeBox(text string, tone widget.Tone) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 16, 8, 16)).Children(func() {
		widget.Notice(text, tone)
	})
}

func boardFollowLatestSwitch(follow *bool, onChange func(bool)) {
	k := widget.Of()
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(locales.BoardFollowLatest()).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true))
		widget.Switch(follow).Label(locales.BoardFollowLatest()).OnChange(viewstate.Action(func() { onChange(*follow) }))
	})
}

func paintRowState(k *widget.Colors, b ui.Element) {
	b.Style(s.Hover(s.Background(k.Hover)), s.Pressed(s.Background(k.Press)))
}

func boardFoldHeader(label string, open bool, toggle func()) ui.Element {
	b := widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(ui.ButtonBase().Label(label).Expanded(open).Style(s.Cursor(s.CursorPointer)))
	b.OnClick(viewstate.Action(toggle))
	return b.Style(s.Margin(4, 20), s.Padding(0, 8, 0, 12))
}

func boardAlertRow(keyPrefix string, alert boardAlertItem, onClick func(targetID string)) {
	k := widget.Of()
	targetID := strings.TrimSpace(alert.targetID)
	key := keyPrefix + alert.key
	var row ui.Element
	if targetID != "" && onClick != nil {
		row = ui.ButtonBase().Key(key).Label(alert.text).Style(s.Cursor(s.CursorPointer)).FocusRingOffset(-2)
		paintRowState(k, row)
		row.OnClick(viewstate.Action(func() { onClick(targetID) }))
	} else {
		row = ui.Row().Key(key)
	}
	row.Style(s.Width(s.Fill), s.MinHeight(40), s.Padding(8, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(widget.IconWarning).Style(s.Width(16), s.Height(16), s.TextColor(widget.StatusColor(k, boardAlertTone(alert.severity))), s.NoShrink(true))
		ui.Text(alert.text).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
		if targetID != "" && onClick != nil {
			ui.Icon(widget.IconForward).Style(s.Width(16), s.Height(16), s.TextColor(k.Tertiary), s.NoShrink(true))
		}
	})
}

func boardMessageSegment(key string, fill s.Color, first, last bool, body func()) {
	k := widget.Of()
	seg := widget.CardSegment(ui.Column().Key(key), k, fill, first, last)
	seg.Children(func() {
		if !first {
			ui.Box().Style(s.Height(1), s.Margin(0, 16), s.Background(k.Divider))
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(6)).Children(body)
	})
}

func boardBackToLatestOverlay(label string, onJump func()) {
	ui.Row().Key("board-back-to-latest").Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(12), s.Justify(s.Center)).PassThrough(true).
		Children(func() {
			widget.FloatingButton(widget.IconArrowDown, label).OnClick(viewstate.Action(onJump))
		})
}

func boardLoadingGroup() {
	widget.Group("", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
}

func boardStatusDot(tone widget.StatusTone, hollow bool) {
	if hollow {
		widget.StatusDotHollow(tone, widget.StatusDotMD)
		return
	}
	widget.StatusDot(tone, widget.StatusDotMD)
}
