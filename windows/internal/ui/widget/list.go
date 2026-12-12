package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

// 设置页的骨架：页面顶上一行（返回键、标题），下面是一组组白色圆角卡片，卡片里是一行行设置。
// 设置页列表与分组卡片的排版尺寸（卡片离两边 16、离下一张 16）。

// PageWidth 是设置页内容最宽多少（卡片 768，两边各留 16），窗口再宽也居中。
const PageWidth = 768 + 32

// Header 是页面顶上一行，同时是标题栏（TitleRow）：有 back 时左边是浮起的圆形返回键，然后是标题（18 Medium）。
func Header(c *ui.Context, title string, back func()) {
	HeaderWith(c, title, back, nil)
}

// HeaderWith 同 Header，右侧可放置操作按钮（在系统窗口按钮左侧）。
func HeaderWith(c *ui.Context, title string, back, right func()) {
	HeaderSubtitle(c, title, "", back, right)
}

// HeaderSubtitle 同 HeaderWith，subtitle 不为空时标题下面再写一行小字，两行的字号同聊天页顶栏。
func HeaderSubtitle(c *ui.Context, title, subtitle string, back, right func()) {
	k := Of(c)
	TitleRow(c).Children(func() {
		if back != nil {
			IconButton(c, IconBack, locales.WidgetBack()).OnClick(back)
		}
		if subtitle == "" {
			ui.Text(c, title).FontSize(SizeHeadlineS).FontWeight(Medium).TextColor(k.Text).SingleLine().Ellipsis("…").Shrink(1)
		} else {
			ui.Column(c).Shrink(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(SizeBodyM).FontWeight(SemiBold).TextColor(k.Text).SingleLine().Ellipsis("…")
				ui.Text(c, subtitle).FontSize(SizeBodyXS).TextColor(k.Secondary).SingleLine().Ellipsis("…")
			})
		}
		if right != nil {
			ui.Spacer(c)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(right)
		}
	})
}

// HeaderCrumb 同 Header，标题是一段路径「parent › title」：parent 用次要色，title 是这一页（设备页里点进的工具页）。
func HeaderCrumb(c *ui.Context, parent, title string, back func()) {
	k := Of(c)
	TitleRow(c).Children(func() {
		if back != nil {
			IconButton(c, IconBack, locales.WidgetBack()).OnClick(back)
		}
		ui.Text(c, parent).FontSize(SizeHeadlineS).TextColor(k.Secondary).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		ui.Icon(c, IconForward).Size(16, 16).TextColor(k.Tertiary).Shrink(0)
		ui.Text(c, title).FontSize(SizeHeadlineS).FontWeight(Medium).TextColor(k.Text).SingleLine().Ellipsis("…").Shrink(0)
	})
}

// SectionHeading 画分组小标题（12px Medium 次要色）。
func SectionHeading(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(SizeBodyXS).FontWeight(Medium).TextColor(Of(c).Secondary).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…")
}

// Footnote 画卡片或分组底部的辅助说明小字（12px 次要色）。
func Footnote(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(SizeBodyXS).LineHeight(1.4).TextColor(Of(c).Secondary)
}

// Body 是设置页的内容：卡片后面的浅灰底，居中、最宽 PageWidth，竖着排、能滚动。
func Body(c *ui.Context, key string, fn func()) ui.Element {
	return ui.Scroll(c.Key(key)).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(PageWidth).AlignSelf(ui.Center).Padding(8, 0, 32, 0).Children(fn)
	})
}

// Group 是一组：分组标题（可以空）、白色圆角卡片里的各行、卡片下面的说明（可以空）。rows 用 l 一行行加。
func Group(c *ui.Context, title, footer string, rows func(l *List)) {
	GroupWith(c, title, footer, nil, rows)
}

// Card 建一张无外边距的白色圆角卡片（ShapeCard、Clip、上下留白 4），rows 用 l 一行行加。
// 供外层已自带左右留白的页面复用；整页设置卡片请用 Group / GroupWith。
func Card(c *ui.Context, rows func(l *List)) ui.Element {
	k := Of(c)
	l := &List{c: c}
	card := CardSurface(k).Paint(ui.Column(c)).Clip().Padding(4, 0)
	card.Children(func() { rows(l) })
	return card
}

// GroupWith 同 Group，headerEnd 不为空时放在分组标题行右侧（如「订阅额度」的刷新按钮）。
func GroupWith(c *ui.Context, title, footer string, headerEnd func(), rows func(l *List)) {
	ui.Column(c).FillWidth().Children(func() {
		if title != "" || headerEnd != nil {
			ui.Row(c).FillWidth().Padding(8, 16, 8, 32).Gap(8).AlignItems(ui.Center).Children(func() {
				if title != "" {
					SectionHeading(c, title).Grow(1)
				} else {
					ui.Spacer(c)
				}
				if headerEnd != nil {
					headerEnd()
				}
			})
		}
		Card(c, rows).Margin(0, 16)
		if footer != "" {
			Footnote(c, footer).Padding(8, 32, 0, 32)
		}
		ui.Box(c).Height(16)
	})
}

// List 是一张卡片里的行：每加一行，和上一行之间画一条分隔线。
type List struct {
	c *ui.Context
	n int
}

// divider 在第二行起的每一行前面画分隔线：从标题开头（start）画到离卡片右边 16 处，细到一个像素。
func (l *List) divider(start float32) {
	if l.n > 0 {
		ui.Box(l.c).Height(1).Margin(0, 16, 0, start).Background(Of(l.c).Divider)
	}
	l.n++
}

// Row 是一行设置（标准行与带跳转箭头行）的内容。
type Row struct {
	// Icon 是行首的图标（20，次要文字色，同 ChatGPT 的单色图标），没有就不画。
	Icon *ui.SVG
	// Title 是标题（14），Summary 是下面一行小字（13，次要文字色；SummaryColor 不是零值时用它，像出错原因用 Error）。
	Title, Summary string
	SummaryColor   ui.Color
	// SummaryMaxLines 限制副标题最多显示几行；0 表示不限行，>0 时超出以省略号截断。
	SummaryMaxLines int
	// Value 是右边的值（14，淡）。
	Value string
	// Tag 是右边一个中性的小标签（Tag，如「默认」），在 Value 前面。
	Tag string
	// Arrow：右边画箭头（点进下一页）。
	Arrow bool
	// Danger：标题用红色（删除这类）。
	Danger bool
	// End 画右边自己的控件（开关、按钮、下拉），在 Value 之后。
	End func()
	// OnClick 不为空时整行能点，悬停、按下时变色。
	OnClick func()
	// Key 区分同一张卡片里的行（行会增减时给）。
	Key any
}

func cardRowContainer(c *ui.Context, label string, onClick func()) ui.Element {
	if onClick == nil {
		return ui.Row(c).Padding(8, 16)
	}
	// 左右让出 4 DIP 与卡片上下 4 DIP 同心（ShapeCard 12 - 4 = 8），避免悬停底色覆盖卡片细边或焦点环被圆角裁断。
	row := Surface{Shape: ShapeCard.Inner(4)}.PaintInteractive(c,
		ui.ButtonBase(c).Label(label).Margin(0, 4).Padding(8, 12).FocusRingOffset(0),
	)
	row.OnClick(onClick)
	return row
}

// Row 加一行，返回这一行的元素（可以再加读屏名字之类）。
func (l *List) Row(r Row) ui.Element {
	c := l.c
	k := Of(c)
	start := float32(16)
	if r.Icon != nil {
		start += 20 + 12
	}
	l.divider(start)
	if r.Key != nil {
		c = c.Key(r.Key)
	}
	row := cardRowContainer(c, r.Title, r.OnClick).MinHeight(44).Gap(12).AlignItems(ui.Center)
	row.Children(func() {
		if r.Icon != nil {
			ui.Icon(c, r.Icon).Size(20, 20).TextColor(k.Secondary).Shrink(0)
		}
		r.texts(c, k)
		if r.Tag != "" || r.Value != "" || r.End != nil || r.Arrow {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
				if r.Tag != "" {
					Tag(c, r.Tag, StatusNeutral)
				}
				if r.Value != "" {
					ui.Text(c, r.Value).FontSize(SizeBodyM).TextColor(k.Tertiary).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				}
				if r.End != nil {
					r.End()
				}
				if r.Arrow {
					ui.Icon(c, IconForward).Size(16, 16).TextColor(k.Tertiary).Margin(0, -4, 0, -4).Shrink(0)
				}
			})
		}
	})
	return row
}

// texts 是一行左边的标题和下面的小字。整行可点击时不设 Selectable，避免副标题显示输入光标并拦截整行点击。
func (r Row) texts(c *ui.Context, k *Colors) {
	title, summary := k.Text, k.Secondary
	if r.Danger {
		title = k.Error
	}
	if r.SummaryColor.A > 0 {
		summary = r.SummaryColor
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
		ui.Text(c, r.Title).FontSize(SizeBodyM).TextColor(title).SingleLine().Ellipsis("…")
		if r.Summary != "" {
			t := ui.Text(c, r.Summary).FontSize(SizeBodyS).TextColor(summary)
			if r.SummaryMaxLines > 0 {
				t.MaxLines(r.SummaryMaxLines).Ellipsis("…")
			}
			if r.OnClick == nil {
				t.Selectable()
			}
		}
	})
}

// SwitchRow 加一行带开关的设置项（带读屏名 title），返回这一帧开关是否被切换。
func (l *List) SwitchRow(key, title, summary string, on *bool, disabled bool) bool {
	c := l.c
	changed := false
	var rowKey any
	if key != "" {
		rowKey = key
	}
	l.Row(Row{
		Key:     rowKey,
		Title:   title,
		Summary: summary,
		End: func() {
			sc := c
			if key != "" {
				sc = c.Key(key)
			}
			changed = Switch(sc, on).Label(title).Disabled(disabled).Changed()
		},
	})
	return changed
}

// CheckRow 加一行带右侧勾选标记的可选行，返回行元素便于调用方补充无障碍角色。
func (l *List) CheckRow(key, title, summary string, on bool, onClick func()) ui.Element {
	c := l.c
	k := Of(c)
	var rowKey any
	if key != "" {
		rowKey = key
	}
	var end func()
	if on {
		end = func() {
			ui.Icon(c, IconOK).Size(16, 16).TextColor(k.Primary).Shrink(0)
		}
	}
	return l.Row(Row{
		Key:     rowKey,
		Title:   title,
		Summary: summary,
		End:     end,
		OnClick: onClick,
	})
}

// CustomRow 加一行自定义横排内容，并与 Row 共用分隔线、4 DIP 同心缩进圆角、悬停/禁用态和焦点环策略。
func (l *List) CustomRow(key any, label string, gap float32, onClick func(), fn func()) ui.Element {
	c := l.c
	l.divider(16)
	if key != nil {
		c = c.Key(key)
	}
	row := cardRowContainer(c, label, onClick).MinHeight(44).Gap(gap).AlignItems(ui.Center)
	row.Children(fn)
	return row
}

// Custom 加一行自己排的内容（比如一行输入框和按钮），左右留 16、上下留 6，前面照样画分隔线。
func (l *List) Custom(fn func()) {
	l.divider(16)
	ui.Row(l.c).FillWidth().MinHeight(44).Padding(6, 16).Gap(12).AlignItems(ui.Center).Children(fn)
}

// Block 加一块纵向排布的自定义内容（输入框、表单字段、行内提示条等），左右留 16、上下留 10，前面照样画分隔线。
func (l *List) Block(fn func()) {
	l.divider(16)
	ui.Column(l.c).FillWidth().MinHeight(44).Padding(10, 16).Children(fn)
}

// Message 加一行灰字（列表空着、正在读之类的说明）。
func (l *List) Message(text string) {
	l.divider(16)
	ui.Text(l.c, text).FontSize(SizeBodyS).TextColor(Of(l.c).Secondary).Padding(14, 16)
}

// Context 是建这张卡片的界面上下文（行里要自己画东西时用）。
func (l *List) Context() *ui.Context { return l.c }
