package widget

import "github.com/egoist/mygo/ui"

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
func Choice(c *ui.Context, title, summary string, mark Mark, on bool) ui.Element {
	return ChoiceWithBadge(c, title, summary, "", mark, on)
}

// ChoiceWithBadge 是带克制小标签（如「推荐」）的选项行，复选/单选标记对齐第一行文字，避免多行说明把圆圈拉到段落腰部。
func ChoiceWithBadge(c *ui.Context, title, summary, badge string, mark Mark, on bool) ui.Element {
	k := Of(c)
	align := ui.Start
	if mark == MarkSwitch {
		align = ui.Center
	}
	row := ui.ButtonBase(c).Label(title).FillWidth().MinHeight(36).Padding(9, DialogPadding).Gap(10).AlignItems(align).
		FocusRingOffset(-2)
	switch mark {
	case MarkSwitch:
		row.Role(ui.RoleSwitch).Checked(on)
	case MarkCheck:
		row.Role(ui.RoleCheckBox).Checked(on)
	case MarkRadio:
		row.Role(ui.RoleRadio).Checked(on)
	}
	if !row.IsDisabled() {
		row.Cursor(ui.CursorPointer)
		switch {
		case row.Pressed():
			row.Background(k.Press)
		case row.Hovered():
			row.Background(k.Hover)
		}
	}
	row.Children(func() {
		if mark != MarkSwitch {
			ui.Box(c).Padding(1, 0, 0, 0).Shrink(0).Children(func() { MarkLook(c, mark, on) })
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			if badge != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(SizeBodyM).TextColor(k.Text)
					Surface{Shape: ShapeMicro, Fill: k.Hover}.Paint(ui.Box(c)).Padding(1, 6).Shrink(0).Children(func() {
						ui.Text(c, badge).FontSize(SizeBodyXS).TextColor(k.Secondary)
					})
				})
			} else {
				ui.Text(c, title).FontSize(SizeBodyM).TextColor(k.Text)
			}
			if summary != "" {
				ui.Text(c, summary).FontSize(SizeBodyS).TextColor(k.Secondary)
			}
		})
		if mark == MarkSwitch {
			MarkLook(c, mark, on)
		}
	})
	return row
}

// MarkLook 画一个标记的样子（不接收点击，点的是整行）：复选框是 18 的圆角方块，选中时主色底反色勾；单选是圆，选中时主色底反色点；开关见 switchLook。
func MarkLook(c *ui.Context, mark Mark, on bool) {
	if mark == MarkSwitch {
		switchLook(c, on)
		return
	}
	k := Of(c)
	if mark == MarkCheck {
		box := ui.Box(c).Size(18, 18).Shrink(0).Center()
		if on {
			Surface{Shape: ShapeMicro, Fill: k.Primary}.Paint(box).Children(func() {
				ui.Icon(c, IconOK).Size(12, 12).TextColor(k.OnPrimary)
			})
		} else {
			Surface{Shape: ShapeMicro, Edge: k.Tertiary, Width: 1.5}.Paint(box)
		}
		return
	}
	box := ui.Box(c).Size(18, 18).Shrink(0).Center().Radius(9).Border(1.5, k.Tertiary)
	if on {
		box.Background(k.Primary).Border(0, k.Primary).Children(func() {
			ui.Box(c).Size(7, 7).Radius(3.5).Background(k.OnPrimary)
		})
	}
}

// switchLook 画一个开关的样子（不接收点击，点的是整行）：同 Switch，40×20 的轨道，14 的白色滑块。
func switchLook(c *ui.Context, on bool) {
	k := Of(c)
	track, left := k.Track, float32(3)
	if on {
		track, left = k.Primary, 23
	}
	ui.Box(c).Size(40, 20).Radius(10).Shrink(0).Background(track).Children(func() {
		ui.Box(c).Absolute().Top(3).Left(left).Size(14, 14).Radius(7).Background(k.OnPrimary).
			Shadow(0, 1.14, 2.29, 0, ui.RGBA(0, 0, 0, 0.1))
	})
}
