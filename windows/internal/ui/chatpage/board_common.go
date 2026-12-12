package chatpage

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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
		ui.Text(c, locales.BoardFollowLatest()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).SingleLine()
		widget.Switch(c, follow).Label(locales.BoardFollowLatest())
	})
	if *follow != prev && onChange != nil {
		onChange(*follow)
	}
}

// paintRowState 给整行可点的按钮画按下和悬停的底色。
func paintRowState(k *widget.Colors, b ui.Element) {
	switch {
	case b.Pressed():
		b.Background(k.Press)
	case b.Hovered():
		b.Background(k.Hover)
	}
}

// boardFoldHeader 是点了展开收起的一组的标题行，文字和下面卡片里各行的对齐；里面的内容由调用方填。
func boardFoldHeader(c *ui.Context, label string, open bool, toggle func()) ui.Element {
	b := widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(c, ui.ButtonBase(c).Label(label).Expanded(open).Cursor(ui.CursorPointer))
	b.OnClick(toggle)
	return b.Margin(4, 20).Padding(0, 8, 0, 12)
}

func boardAlertRow(c *ui.Context, keyPrefix string, alert boardAlertItem, onClick func(targetID string)) {
	k := widget.Of(c)
	targetID := strings.TrimSpace(alert.targetID)
	key := keyPrefix + alert.key
	var row ui.Element
	if targetID != "" && onClick != nil {
		row = ui.ButtonBase(c.Key(key)).Label(alert.text).Cursor(ui.CursorPointer).FocusRingOffset(-2)
		paintRowState(k, row)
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
