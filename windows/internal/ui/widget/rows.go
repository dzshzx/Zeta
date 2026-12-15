package widget

import (
	"math"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// LoadingRow 是分组卡片内统一的读取中行：文字加行尾 16px 加载圈。
func LoadingRow(l *List, text string) {
	if text == "" {
		text = locales.CommonLoading()
	}
	l.Row(Row{
		Title: text,
		End: func() {
			Spinner().Style(s.Width(SpinnerSM), s.Height(SpinnerSM)).Label(text)
		},
	})
}

// EmptyRow 是分组卡片内统一的空态行：置灰说明一行。
func EmptyRow(l *List, text string) {
	l.Message(text)
}

// ErrorRow 是分组卡片内统一的局部读取失败行：行首红色警示图标，标题与默认色原因说明，可选行尾「重试」按钮。
func ErrorRow(l *List, title, detail string, onRetry func()) {
	k := Of()
	l.Custom(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(4, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(IconWarning).Style(s.Width(18), s.Height(18), s.TextColor(k.Error), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(SizeBodyM), s.FontWeight(s.Weight(WeightSectionTitle)), s.TextColor(k.Text))
				if detail != "" {
					ui.Text(detail).Style(s.FontSize(SizeBodyS), s.LineHeight(1.4), s.TextColor(k.Secondary)).Selectable()
				}
			})
			if onRetry != nil {
				SmallButton(locales.CommonRetry()).OnClick(viewstate.Action(onRetry))
			}
		})
	})
}

// PageMessage 是整页为空或整页出错时的居中提示：最多两行文字，可选一个操作按钮（返回该按钮元素，无按钮时为空）。
func PageMessage(title, detail string, actionLabel string, onAction func()) ui.Element {
	return message(ui.Column().Style(s.Height(s.Fill), s.Padding(24)), title, detail, actionLabel, onAction)
}

// ScrollMessage 由外层滚动区限高。最后一项只留焦点环的空间，滚到底时能看见整个按钮。
func ScrollMessage(title, detail, actionLabel string, onAction func()) ui.Element {
	return message(ui.Column().Style(s.Padding(3, 24)), title, detail, actionLabel, onAction)
}

func message(col ui.Element, title, detail, actionLabel string, onAction func()) ui.Element {
	k := Of()
	var btn ui.Element
	col.Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		if title != "" {
			ui.Text(title).Style(s.FontSize(SizeBodyM), s.FontWeight(s.Weight(WeightSectionTitle)), s.TextColor(k.Text), s.TextAlign(s.Center))
		}
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(SizeBodyS), s.LineHeight(1.45), s.TextColor(k.Secondary), s.TextAlign(s.Center), s.MaxWidth(420))
		}
		if actionLabel != "" && onAction != nil {
			btn = SmallButton(actionLabel).Style(s.Margin(6, 0, 0, 0)).OnClick(viewstate.Action(onAction))
		}
	})
	return btn
}

// LoadingCenter 是整页或内容区居中加载占位：16px 加载圈加 14px 次要色文字。
func LoadingCenter(text string) {
	k := Of()
	if text == "" {
		text = locales.CommonLoading()
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(8)).Children(func() {
		Spinner().Style(s.Width(SpinnerSM), s.Height(SpinnerSM)).Label(text)
		ui.Text(text).Style(s.FontSize(SizeBodyM), s.TextColor(k.Secondary), s.SingleLine(true))
	})
}

// ProgressBar 画一条水平进度条：6px 高、3px 圆角、k.Track 槽色；fraction 夹在 0..1 之间，fill 为零值时用主题主色。
func ProgressBar(fraction float32, fill s.Color, label string) ui.Element {
	k := Of()
	clamped := float32(0)
	if !math.IsNaN(float64(fraction)) && !math.IsInf(float64(fraction), 0) {
		clamped = max(0, min(1, fraction))
	}
	if fill == (s.Color{}) {
		fill = k.Primary
	}
	bar := ui.Box().Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(k.Track), s.Overflow(s.Clip)).Role(ui.RoleProgress).Range(0, 1, float64(clamped))
	if label != "" {
		bar.Label(label)
	}
	if clamped > 0 {
		bar.Children(func() {
			ui.Box().Style(s.Width(s.Percent(clamped*100)), s.Height(6), s.Radius(3), s.Background(fill))
		})
	}
	return bar
}

// StatLine 是「名称 + 右对齐数值」的统计行（用量弹框、计划进度等），带左侧省略与等宽数字保护。
func StatLine(label, value string) {
	k := Of()
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		RowLabel(label, SizeBodyS, k.Secondary)
		NumericValue(value, k.Text)
	})
}
