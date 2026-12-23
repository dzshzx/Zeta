package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Mark 是选项行的标记。
type Mark int

const (
	// MarkCheck 是复选框：圆角方块，选中时主色底反色勾。
	MarkCheck Mark = iota
	// MarkRadio 是单选：圆，选中时主色底反色点。
	MarkRadio
	// MarkSwitch 是开关。
	MarkSwitch
)

// Choice 是对话框、设置里能点选的一行：标题（14），下面一行说明（13，可以空）。复选框和单选的标记在标题左边并对齐首行，
// 开关在右边（同 Windows 的设置）。整行是按钮，读屏名字是标题；点了做什么由调用方 OnClick。左右留 DialogPadding，
// 和对话框标题对齐。
func Choice(title, summary string, mark Mark, on bool) ui.Element {
	return ChoiceWithBadge(title, summary, "", mark, on)
}

// ChoiceWithBadge 是带克制小标签（如「推荐」）的选项行，复选/单选标记对齐第一行文字，避免多行说明把圆圈拉到段落腰部。
func ChoiceWithBadge(title, summary, badge string, mark Mark, on bool) ui.Element {
	k := Of()
	align := s.Start
	if mark == MarkSwitch {
		align = s.Center
	}
	row := ui.ButtonBase().Label(title).Style(s.Width(s.Fill), s.MinHeight(36), s.Padding(9, DialogPadding), s.Gap(10), s.Align(align)).
		FocusRingOffset(-2)
	switch mark {
	case MarkSwitch:
		row.Role(ui.RoleSwitch).Checked(on)
	case MarkCheck:
		row.Role(ui.RoleCheckBox).Checked(on)
	case MarkRadio:
		row.Role(ui.RoleRadio).Checked(on)
	}
	row.Style(ButtonFeedback(s.Transparent, k.Hover, k.Press))
	row.Children(func() {
		if mark != MarkSwitch {
			ui.Box().Style(s.Padding(1, 0, 0, 0), s.NoShrink(true)).Children(func() { MarkLook(mark, on) })
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			if badge != "" {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(SizeBodyM), s.TextColor(k.Text))
					Tag(badge, StatusNeutral)
				})
			} else {
				ui.Text(title).Style(s.FontSize(SizeBodyM), s.TextColor(k.Text))
			}
			if summary != "" {
				ui.Text(summary).Style(s.FontSize(SizeBodyS), s.TextColor(k.Secondary))
			}
		})
		if mark == MarkSwitch {
			MarkLook(mark, on)
		}
	})
	return row
}

// MarkLook 画一个标记的样子（不接收点击，点的是整行）：复选框是 18 的圆角方块，选中时主色底反色勾；单选是圆，选中时主色底反色点；开关见 switchLook。
func MarkLook(mark Mark, on bool) {
	if mark == MarkSwitch {
		switchLook(on)
		return
	}
	k := Of()
	if mark == MarkCheck {
		box := ui.Box().Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
		if on {
			Surface{Shape: ShapeMicro, Fill: k.Primary}.Paint(box).Children(func() {
				ui.Icon(IconOK).Style(s.Width(12), s.Height(12), s.TextColor(k.OnPrimary))
			})
		} else {
			Surface{Shape: ShapeMicro, Edge: k.Tertiary, Width: 1.5}.Paint(box)
		}
		return
	}
	box := ui.Box().Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(9), s.BorderWidth(1.5), s.BorderColor(k.Tertiary))
	if on {
		box.Style(s.Background(k.Primary), s.BorderWidth(0), s.BorderColor(k.Primary)).Children(func() {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(k.OnPrimary))
		})
	}
}

func switchLook(on bool) {
	k := Of()
	track, thumb, left := k.Track, k.ThumbOff, float32(3)
	if on {
		track, thumb, left = k.Primary, k.OnPrimary, 23
	}
	box := ui.Box().Style(s.Width(40), s.Height(20), s.Radius(10), s.NoShrink(true), s.Background(track))
	if k.Dark && !on {
		box.Style(s.BorderWidth(1), s.BorderColor(k.Edge))
	}
	box.Children(func() {
		ControlShadow(ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Left(left), s.Width(14), s.Height(14), s.Radius(7), s.Background(thumb)), k)
	})
}
