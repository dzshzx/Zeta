package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// LoadingRow 是分组卡片内统一的读取中行：文字加行尾 16px 加载圈。
func LoadingRow(l *List, text string) {
	c := l.Context()
	if text == "" {
		text = locales.CommonLoading()
	}
	l.Row(Row{
		Title: text,
		End: func() {
			Spinner(c).Size(16, 16).Label(text)
		},
	})
}

// EmptyRow 是分组卡片内统一的空态行：置灰说明一行。
func EmptyRow(l *List, text string) {
	l.Message(text)
}

// ErrorRow 是分组卡片内统一的局部读取失败行：行首红色警示图标，标题与默认色原因说明，可选行尾「重试」按钮。
func ErrorRow(l *List, title, detail string, onRetry func()) {
	c := l.Context()
	k := Of(c)
	l.Custom(func() {
		ui.Row(c).FillWidth().MinHeight(44).Padding(10, 0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, IconWarning).Size(18, 18).TextColor(k.Error).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(SizeBodyM).FontWeight(Medium).TextColor(k.Text)
				if detail != "" {
					ui.Text(c, detail).FontSize(SizeBodyS).LineHeight(1.4).TextColor(k.Secondary).Selectable()
				}
			})
			if onRetry != nil {
				SmallButton(c, locales.CommonRefresh()).OnClick(onRetry)
			}
		})
	})
}

// PageMessage 是整页为空或整页出错时的居中提示：最多两行文字，可选一个操作按钮。
func PageMessage(c *ui.Context, title, detail string, actionLabel string, onAction func()) {
	k := Of(c)
	ui.Column(c).Fill().Center().Padding(24).Gap(8).Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(SizeBodyM).FontWeight(Medium).TextColor(k.Text).TextAlign(ui.Center)
		}
		if detail != "" {
			ui.Text(c, detail).FontSize(SizeBodyS).LineHeight(1.45).TextColor(k.Secondary).TextAlign(ui.Center).MaxWidth(420)
		}
		if actionLabel != "" && onAction != nil {
			SmallButton(c, actionLabel).Margin(6, 0, 0, 0).OnClick(onAction)
		}
	})
}

// StatLine 是「名称 + 右对齐数值」的统计行（用量弹框、计划进度等），带左侧省略与等宽数字保护。
func StatLine(c *ui.Context, label, value string) {
	k := Of(c)
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(SizeBodyS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		ui.Text(c, value).FontSize(SizeBodyS).FontFeatures("tnum").TextColor(k.Text).SingleLine().Shrink(0)
	})
}
