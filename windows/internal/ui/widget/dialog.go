package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	s "github.com/egoist/mygo/style"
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
	// DangerOutline 是轻量否定/警告操作（如拒绝权限审批）：红字淡红边，与中性次按钮拉开语义层级。
	DangerOutline
)

// Action 是对话框的一个按钮。
type Action struct {
	Label string
	Style Style
	Run   func()
}

// DialogWidth 是对话框的宽度。
const DialogWidth = 440

// DialogPadding 是对话框里内容离两边的距离。
const DialogPadding = 24

// Confirm 在确认动作前放置标准取消按钮。取消、Esc 和点击遮罩都只关闭对话框。
func Confirm(open *bool, title, message string, accept Action) {
	Alert(open, title, message, Action{Label: locales.CommonCancel()}, accept)
}

// Alert 打开确认对话框。选择按钮后关上对话框并执行该按钮的动作；点击遮罩或按 Esc 只关闭。
func Alert(open *bool, title, message string, actions ...Action) {
	AlertWithDismiss(open, title, message, nil, actions...)
}

// AlertWithDismiss 在用户按 Esc 或点遮罩时额外执行 dismiss，供调用方清理待确认事项。
func AlertWithDismiss(open *bool, title, message string, dismiss func(), actions ...Action) {
	dialog(open, DialogWidth, nil, func(close func()) {
		DialogTitle(title, message)
		focus := -1
		for i, a := range actions {
			if a.Style == Recommend || a.Style == Destructive && focus < 0 {
				focus = i
			}
		}
		ButtonBar(func() {
			for i, a := range actions {
				b := DialogButton(a.Label, a.Style).Key(i)
				if i == focus {
					b.AutoFocus()
				}
				b.OnClick(viewstate.Action(func() {
					close()
					if a.Run != nil {
						a.Run()
					}
				}))
			}
		})
	}, dismiss)
}

// CompactDialog 判断弹窗是否采用紧凑排版，输入和操作控件仍用正常尺寸。
func CompactDialog() func() bool {
	c := ui.Current()
	return func() bool { return c.Size().Get().Height < 360 }
}

// DialogTitle 是对话框顶上的标题和说明（说明可以空，可以多行），左对齐。
func DialogTitle[V ui.StringValue](title string, message V) {
	DialogTitleWith(title, message, nil)
}

// DialogTitleWith 同 DialogTitle，标题行右侧可放状态徽章或操作按钮。
func DialogTitleWith[V ui.StringValue](title string, message V, right func()) {
	c := ui.Current()
	k := Of()
	fixed, static := any(message).(string)
	hasMessage := !static || fixed != ""
	bottom := float32(12)
	if hasMessage {
		bottom = 6
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(DialogPadding, DialogPadding, bottom, DialogPadding), s.When(CompactDialog(), s.PaddingY(6)), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(SizeHeadlineXS), s.FontWeight(s.Weight(WeightDialogTitle)), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0))
		if right != nil {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(right)
		}
	})
	if hasMessage {
		// 说明直接和输入框、按钮分配高度。留白放在文字上，滑轨贴着弹窗内沿。
		messageStyle := s.Of(s.FontSize(SizeBodyS), s.LineHeight(1.45), s.TextColor(k.Secondary))
		line := c.ShapeText("M", messageStyle, 0).Height
		ScrollBody().Key("dialog-message").Style(s.MinHeight(line), s.MarginBottom(12), ScrollHeightLimit(360, 0.55)).Selectable().Children(func() {
			ui.Text(message).Style(messageStyle, s.Width(s.Fill), s.Padding(0, DialogPadding))
		})
	}
}

// Dialog 显示标准宽度的对话框。dismiss 在用户按 Esc 或点遮罩关闭时执行。
func Dialog(open *bool, fn func(), dismiss ...func()) { WideDialog(open, DialogWidth, fn, dismiss...) }

// WideDialog 显示宽度为 width 的模态面板。
func WideDialog(open *bool, width float32, fn func(), dismiss ...func()) {
	var dismissed func()
	if len(dismiss) > 0 {
		dismissed = dismiss[0]
	}
	dialog(open, width, nil, func(func()) { fn() }, dismissed)
}

// FormDialog 固定标题和按钮，只让表单内容滚动。提交期间拒绝 Esc 和遮罩关闭，
// 请求完成后调用方仍可直接修改 open。无需等待结果的表单可传 nil。
func FormDialog(open, busy *bool, width float32, title string, fields, buttons func()) {
	dialog(open, width, busy, func(func()) {
		DialogTitle(title, "")
		DialogBody(12, fields).Key("form-body").Style(s.MaxHeight(520))
		ButtonBar(buttons)
	}, nil)
}

func dialog(open *bool, width float32, busy *bool, fn func(close func()), dismissed func()) {
	c := ui.Current()
	show := modelSignal(open)
	ui.Watch(show.Get, func(on, _ bool) {
		if !on && *open {
			if busy != nil && *busy {
				show.Set(true)
				return
			}
			*open = false
			if dismissed != nil {
				dismissed()
			}
			viewstate.Refresh()
		}
	})
	ui.DialogBase(show, func(backdrop, panel ui.Element) {
		k := Of()
		// 窗口按钮由系统绘制，面板在按钮下方的可用区域内居中。
		top := func() float32 { return c.TitleBar().Get().Bottom }
		backdrop.Style(s.Background(k.Mask), s.PaddingTop(top))
		panel.Style(s.Width(func() s.Length {
			w := c.Size().Get().Width
			if w > 32 {
				return s.Px(min(width, w-32))
			}
			return s.Px(width)
		}), s.MaxHeight(func() s.Length {
			h := c.Size().Get().Height
			return s.Px(max(0, min(h*0.9, h-top()-16)))
		}), s.Overflow(s.Clip))
		DialogShadow(Surface{Shape: ShapeDialog, Fill: k.Dialog, Edge: k.PopupEdge}.Paint(panel), k)
		fn(func() {
			*open = false
			show.Set(false)
		})
	})
}

// DialogBody 只滚动标题与操作栏之间的内容。横向留白放在滚动区内，
// 顶部留 3 DIP，防止首个控件的焦点环被截断。
func DialogBody(gap float32, fn func()) ui.Element {
	return ScrollBody().Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(3, DialogPadding, 8, DialogPadding), s.Gap(gap)).Children(fn)
	})
}

// DialogList 是居中对话框内嵌的列表卡片容器：左右对齐 DialogPadding，避免在弹窗内嵌套整页级 Group。
func DialogList(fn func()) ui.Element {
	k := Of()
	var card ui.Element
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, DialogPadding)).Children(func() {
		card = CardSurface(k).Paint(ui.Column()).Style(s.Width(s.Fill), s.Overflow(s.Clip)).Children(fn)
	})
	return card
}

func buttonBar() ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Padding(12, DialogPadding, 20, DialogPadding), s.When(CompactDialog(), s.PaddingY(6)), s.Gap(8), s.NoShrink(true))
}

// ButtonBar 是对话框底下的一排按钮：靠右，彼此 8，离两边 24、离底 20；按钮宽度跟着字。按钮在 fn 里从左往右加，
// 主按钮最后加（在最右）。
func ButtonBar(fn func()) {
	buttonBar().Style(s.Justify(s.End), s.Wrap(true)).Children(fn)
}

// ButtonBarWith 同 ButtonBar，左侧可放次要操作，右侧放主操作按钮。
func ButtonBarWith(left, right func()) {
	buttonBar().Style(s.Align(s.Center)).Children(func() {
		if left != nil {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Children(left)
		}
		ui.Spacer()
		if right != nil {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.End), s.Wrap(true), s.NoShrink(true)).Children(right)
		}
	})
}

// InputDialog 收集单行文字。输入满足 valid 时，点击确认或在输入框按 Enter 会关闭并提交。
func InputDialog[V ui.StringValue](open *bool, title string, summary V, value *string, label, confirm string, valid func() bool, submit func()) {
	dialog(open, DialogWidth, nil, func(close func()) {
		commit := viewstate.Action(func() {
			if valid() {
				close()
				submit()
			}
		})
		DialogTitle(title, summary)
		ui.Box().Style(s.Width(s.Fill), s.Padding(0, DialogPadding)).Children(func() {
			Input(value).Placeholder(label).OnSubmit(commit).Label(label).Key("input").
				Style(s.Width(s.Fill)).AutoFocus()
		})
		ButtonBar(func() {
			DialogButton(locales.CommonCancel(), Plain).OnClick(viewstate.Action(close))
			DialogButton(confirm, Recommend).Disabled(viewstate.Bind(func() bool { return !valid() })).OnClick(commit)
		})
	}, nil)
}

// Panel 是嵌在页面里的卡片（输入栏位置上的确认、提问，照 ChatGPT 客户端，不遮住对话）：样子同输入栏，标题和说明左对齐；
// body 超过 maxBody 高（也不超过窗口高的四成半）时滚动；buttons 是底下靠右的一排（用 DialogButton）。
func Panel(title, summary string, maxBody float32, body, buttons func()) {
	PanelWithAction(title, summary, maxBody, nil, body, buttons)
}

// PanelWithAction 在卡片标题右侧放一个操作按钮。
func PanelWithAction(title, summary string, maxBody float32, right, body, buttons func()) {
	k := Of()
	DockShadow(DockSurface(k).Paint(ui.Column()).Style(s.Width(s.Fill), s.Overflow(s.Clip)), k).Children(func() {
		DialogTitleWith(title, summary, right)
		ScrollBody().Key("body").Style(ScrollHeightLimit(maxBody, 0.45)).Children(func() {
			// 上下留 3 DIP 安全区，避免首/末行控件默认外扩 3 DIP 的焦点环被滚动视口裁平。
			ui.Column().Style(s.Width(s.Fill), s.Padding(3, 0), s.Gap(4)).Children(body)
		})
		ButtonBar(buttons)
	})
}
