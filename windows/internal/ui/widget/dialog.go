package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// 对话框是桌面的写法：宽 440，20 的平滑圆角，标题 16 左对齐，说明 13 次要文字色，四周留 24；
// 底下一排按钮靠右、宽度跟着字，主按钮在最右。Esc 关上；Alert 里推荐的那个按钮（没有就是危险操作那个）开着时带焦点，
// 按 Enter 就是点它。后面一层遮罩。

// Style 是对话框按钮的样子。
type Style int

const (
	// Plain 是普通按钮：细边次按钮。
	Plain Style = iota
	// Recommend 是推荐的那个：主按钮（浅色黑底白字、深色白底黑字）。
	Recommend
	// Destructive 是危险操作：红底白字。
	Destructive
)

// Action 是对话框的一个按钮。
type Action struct {
	Label string
	Style Style
}

// DialogWidth 是对话框的宽度。
const DialogWidth = 440

// DialogPadding 是对话框里内容离两边的距离。
const DialogPadding = 24

// Alert 在 *open 为真时显示对话框：标题、说明（可以空，过长时在内容区内滚动）和按钮。返回这一帧点了第几个按钮（从 0 数），
// 没点是 -1；点了按钮、点遮罩或按 Esc 都关上。
func Alert(c *ui.Context, open *bool, title, message string, actions ...Action) int {
	chosen := -1
	Dialog(c, open, func() {
		DialogTitle(c, title, message)
		if i := Actions(c, actions...); i >= 0 {
			chosen = i
			*open = false
		}
	})
	return chosen
}

// DialogTitle 是对话框顶上的标题和说明（说明可以空，可以多行），左对齐。
func DialogTitle(c *ui.Context, title, message string) {
	DialogTitleWith(c, title, message, nil)
}

// DialogTitleWith 同 DialogTitle，标题行右侧可放状态徽章或操作按钮。
func DialogTitleWith(c *ui.Context, title, message string, right func()) {
	k := Of(c)
	ui.Column(c).FillWidth().Padding(DialogPadding, DialogPadding, 12, DialogPadding).Gap(6).Children(func() {
		if right == nil {
			ui.Text(c, title).FontSize(SizeHeadlineXS).FontWeight(WeightDialogTitle).TextColor(k.Text)
		} else {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(SizeHeadlineXS).FontWeight(WeightDialogTitle).TextColor(k.Text).Grow(1).MinWidth(0)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(right)
			})
		}
		if message != "" {
			maxH := float32(360)
			if _, winH := c.Size(); winH > 0 && winH*0.55 < maxH {
				maxH = winH * 0.55
			}
			ui.Scroll(c.Key("dialog-message")).FillWidth().MaxHeight(maxH).Shrink(1).Selectable().Children(func() {
				ui.Text(c, message).FontSize(SizeBodyS).LineHeight(1.45).TextColor(k.Secondary).
					FillWidth().Padding(0, ScrollbarTrack, 0, 0)
			})
		}
	})
}

// Dialog 在 *open 为真时显示一个对话框面板，内容由 fn 排（标题用 DialogTitle，按钮用 Actions 或 ButtonBar）。
func Dialog(c *ui.Context, open *bool, fn func()) { WideDialog(c, open, DialogWidth, fn) }

// WideDialog 同 Dialog，宽 width（放列表的面板这类，比一般的对话框宽）。
func WideDialog(c *ui.Context, open *bool, width float32, fn func()) {
	k := Of(c)
	ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		backdrop.Background(k.Mask)
		winW, winH := c.Size()
		w := width
		if winW > 32 && w > winW-32 {
			w = winW - 32
		}
		DialogShadow(Surface{Shape: ShapeDialog, Fill: k.Dialog, Edge: k.PopupEdge}.Paint(panel).Width(w).Clip(), k)
		if winH > 0 {
			panel.MaxHeight(winH * 0.9)
		}
		panel.Children(fn)
	})
}

// DialogList 是居中对话框内嵌的列表卡片容器：左右对齐 DialogPadding，避免在弹窗内嵌套整页级 Group。
func DialogList(c *ui.Context, fn func()) ui.Element {
	k := Of(c)
	var card ui.Element
	ui.Box(c).FillWidth().Padding(0, DialogPadding).Children(func() {
		card = CardSurface(k).Paint(ui.Column(c)).FillWidth().Clip().Children(fn)
	})
	return card
}

// Actions 是对话框底下一排按钮，返回这一帧点了第几个（没点是 -1）。推荐的那个（没有时是危险操作那个）带焦点，Enter 点它。
func Actions(c *ui.Context, actions ...Action) int {
	chosen := -1
	focus := -1
	for i, a := range actions {
		if a.Style == Recommend || (a.Style == Destructive && focus < 0) {
			focus = i
		}
	}
	ButtonBar(c, func() {
		for i, a := range actions {
			b := DialogButton(c.Key(i), a.Label, a.Style)
			if i == focus {
				b.AutoFocus()
			}
			if b.Clicked() {
				chosen = i
			}
		}
	})
	return chosen
}

// ButtonBar 是对话框底下的一排按钮：靠右，彼此 8，离两边 24、离底 20；按钮宽度跟着字。按钮在 fn 里从左往右加，
// 主按钮最后加（在最右）。
func ButtonBar(c *ui.Context, fn func()) {
	ui.Row(c).FillWidth().Padding(12, DialogPadding, 20, DialogPadding).Gap(8).Justify(ui.End).Wrap().Shrink(0).Children(fn)
}

// ButtonBarWith 同 ButtonBar，左侧可放次要操作，右侧放主操作按钮。
func ButtonBarWith(c *ui.Context, left, right func()) {
	ui.Row(c).FillWidth().Padding(12, DialogPadding, 20, DialogPadding).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		if left != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(left)
		}
		ui.Spacer(c)
		if right != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Wrap().Shrink(0).Children(right)
		}
	})
}

// InputDialog 在 *open 为真时显示一个填一行字的对话框（Zeta 的 TextInputDialog）：标题、说明（填什么、或者哪里不对），
// 一个输入框（label 是占位和读屏名字），下面「取消」和 confirm；ok 为假时 confirm 点不了。点了 confirm（或在框里按 Enter）
// 返回 true 并关上；取消、点遮罩、按 Esc 只关上。
func InputDialog(c *ui.Context, open *bool, title, summary string, value *string, label, confirm string, ok bool) bool {
	done := false
	Dialog(c, open, func() {
		DialogTitle(c, title, summary)
		ui.Box(c).FillWidth().Padding(0, DialogPadding).Children(func() {
			// 在这一遍里看框里按没按 Enter：OnSubmit 的回调是上一遍登记的、在下一遍开始前才跑，改不到这一遍的 done
			if LineInput(c.Key("value"), value, 1).Placeholder(label).Label(label).AutoFocus().Submitted() && ok {
				done = true
			}
		})
		ButtonBar(c, func() {
			if DialogButton(c, locales.CommonCancel(), Plain).Clicked() {
				*open = false
			}
			if DialogButton(c, confirm, Recommend).Disabled(!ok).Clicked() {
				done = true
			}
		})
	})
	if done {
		*open = false
	}
	return done
}

// Panel 是嵌在页面里的卡片（输入栏位置上的确认、提问，照 ChatGPT 客户端，不遮住对话）：样子同输入栏，标题和说明左对齐；
// body 超过 maxBody 高（也不超过窗口高的四成半）时滚动；buttons 是底下靠右的一排（用 DialogButton）。
func Panel(c *ui.Context, title, summary string, maxBody float32, body, buttons func()) {
	PanelWithAction(c, title, summary, maxBody, nil, body, buttons)
}

// PanelWithAction 在卡片标题右侧放一个操作按钮。
func PanelWithAction(c *ui.Context, title, summary string, maxBody float32, right, body, buttons func()) {
	k := Of(c)
	_, winH := c.Size()
	if limit := winH * 0.45; winH > 0 && limit < maxBody {
		maxBody = limit
	}
	DockShadow(DockSurface(k).Paint(ui.Column(c)).FillWidth().Clip(), k).Children(func() {
		DialogTitleWith(c, title, summary, right)
		ui.Scroll(c.Key("body")).FillWidth().MaxHeight(maxBody).Shrink(1).Children(func() {
			// 上下留 3 DIP 安全区，避免首/末行控件默认外扩 3 DIP 的焦点环被滚动视口裁平。
			ui.Column(c).FillWidth().Padding(3, 0).Gap(4).Children(body)
		})
		ButtonBar(c, buttons)
	})
}
