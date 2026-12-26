package widget

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 设置页的骨架：页面顶上一行（返回键、标题），下面是一组组白色圆角卡片，卡片里是一行行设置。
// 设置页列表与分组卡片的排版尺寸（卡片离两边 16、离下一张 16）。

// PageWidth 是设置页内容最宽多少（卡片 768，两边各留 16），窗口再宽也居中。
const PageWidth = 768 + 32

// Header 是页面顶上一行，同时是标题栏（TitleRow）：有 back 时左边是浮起的圆形返回键，然后是标题（18 WeightPageTitle）。
func Header(title string, back func()) {
	HeaderWith(title, back, nil)
}

// HeaderWith 同 Header，右侧可放置操作按钮（在系统窗口按钮左侧）。
func HeaderWith(title string, back, right func()) {
	HeaderSubtitle(title, "", back, right)
}

// HeaderSubtitle 同 HeaderWith，subtitle 不为空时标题下面再写一行小字，两行的字号同聊天页顶栏。
func HeaderSubtitle(title, subtitle string, back, right func()) {
	HeaderSubtitleBadge(title, subtitle, "", StatusNeutral, back, right)
}

// HeaderSubtitleBadge 同 HeaderSubtitle，badge 非空时在副标题旁展示只读状态徽章（不占用右上角动作按钮槽）。
func HeaderSubtitleBadge(title, subtitle, badge string, badgeTone StatusTone, back, right func()) {
	PageTitleRow(func() {
		headerSubtitleBody(title, subtitle, badge, badgeTone, back, right)
	})
}

// WideHeaderSubtitle 是全宽视图（如双栏看板、全宽文件/归档预览）的顶栏，不按 PageWidth 居中收窄。
func WideHeaderSubtitle(title, subtitle string, back, right func()) {
	TitleRow().Children(func() {
		headerSubtitleBody(title, subtitle, "", StatusNeutral, back, right)
	})
}

func headerBackButton(back func()) {
	if back != nil {
		// 图标按钮 32×32 内含 7 DIP 透明留白，微左移 6 DIP 让箭头视觉左缘与下方卡片左缘齐平。
		IconButton(IconBack, locales.WidgetBack()).Style(s.Margin(0, 0, 0, -6)).OnClick(viewstate.Action(back))
	}
}

func headerSubtitleBody(title, subtitle, badge string, badgeTone StatusTone, back, right func()) {
	k := Of()
	headerBackButton(back)
	if subtitle == "" && badge == "" {
		ui.Text(title).Style(s.FontSize(SizeHeadlineS), s.FontWeight(s.Weight(WeightPageTitle)), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
	} else {
		ui.Column().Style(s.Shrink(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(SizeBodyM), s.FontWeight(s.Weight(WeightPageTitle)), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"))
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				if subtitle != "" {
					ui.Text(subtitle).Style(s.FontSize(SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				}
				if badge != "" {
					Badge(badge, badgeTone)
				}
			})
		})
	}
	if right != nil {
		ui.Spacer()
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(right)
	}
}

// HeaderCrumb 同 Header，标题是一段路径「parent › title」：parent 用次要色，title 是这一页（设备页里点进的工具页）。
func HeaderCrumb(parent, title string, back func()) {
	HeaderCrumbWith(parent, title, back, nil)
}

// HeaderCrumbWith 同 HeaderCrumb，右侧可放置操作按钮。
func HeaderCrumbWith(parent, title string, back, right func()) {
	if parent == "" {
		HeaderWith(title, back, right)
		return
	}
	HeaderCrumbs([]string{parent}, title, back, right)
}

// HeaderCrumbs 画多级面包屑顶栏「p1 › p2 › title」：父级统一用次要色常重，当前页用正文色加粗，右侧可放动作区。
func HeaderCrumbs(parents []string, title string, back, right func()) {
	k := Of()
	PageTitleRow(func() {
		headerBackButton(back)
		for _, parent := range parents {
			if parent == "" {
				continue
			}
			ui.Text(parent).Style(s.FontSize(SizeHeadlineS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			ui.Icon(IconForward).Style(s.Width(16), s.Height(16), s.TextColor(k.Tertiary), s.NoShrink(true))
		}
		ui.Text(title).Style(s.FontSize(SizeHeadlineS), s.FontWeight(s.Weight(WeightPageTitle)), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
		if right != nil {
			ui.Spacer()
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(right)
		}
	})
}

// SectionHeading 画分组小标题（12px 次要色）。
func SectionHeading(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(SizeBodyXS), s.TextColor(Of().Secondary), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
}

// Footnote 画卡片或分组底部的辅助说明小字（12px 次要色）。
func Footnote(text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(SizeBodyXS), s.LineHeight(1.4), s.TextColor(Of().Secondary))
}

// Body 是设置页的内容：卡片后面的浅灰底，居中、最宽 PageWidth，竖着排、能滚动。
func Body(key string, fn func()) ui.Element {
	return ScrollPage().Key(key).Children(func() {
		PageColumn().Style(s.Padding(8, 0, 32, 0)).Children(fn)
	})
}

// Group 是一组：分组标题（可以空）、白色圆角卡片里的各行、卡片下面的说明（可以空）。rows 用 l 一行行加。
func Group(title, footer string, rows func(l *List)) {
	GroupWith(title, footer, nil, rows)
}

// Card 建一张无外边距的白色圆角卡片（ShapeCard、Clip、上下留白 4），rows 用 l 一行行加。
// 供外层已自带左右留白的页面复用；整页设置卡片请用 Group / GroupWith。
func Card(rows func(l *List)) ui.Element {
	c := ui.Current()
	k := Of()
	l := &List{c: c}
	card := CardSurface(k).Paint(ui.Column()).Style(s.Overflow(s.Clip), s.Padding(4, 0))
	card.Children(func() { rows(l) })
	return card
}

// GroupWith 同 Group，headerEnd 不为空时放在分组标题行右侧（如「订阅额度」的刷新按钮）。
func GroupWith(title, footer string, headerEnd func(), rows func(l *List)) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		if title != "" || headerEnd != nil {
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16, 8, 32), s.Gap(8), s.Align(s.Center)).Children(func() {
				if title != "" {
					SectionHeading(title).Style(s.Grow(1))
				} else {
					ui.Spacer()
				}
				if headerEnd != nil {
					headerEnd()
				}
			})
		}
		Card(rows).Style(s.Margin(0, 16))
		if footer != "" {
			Footnote(footer).Style(s.Padding(8, 32, 0, 32))
		}
		ui.Box().Style(s.Height(16))
	})
}

// List 是一张卡片里的行：每加一行，和上一行之间画一条分隔线。
type List struct {
	c        *ui.Context
	n        int
	prevIcon bool
}

func (l *List) divider(start float32) {
	if l.n > 0 {
		ui.Divider().Style(s.Margin(0, 16, 0, start))
	}
	l.n++
}

// Row 是一行设置（标准行与带跳转箭头行）的内容。
type Row struct {
	// Icon 是行首的图标（20，次要文字色，同 ChatGPT 的单色图标），没有就不画。
	Icon *ui.SVG
	// Title 是标题（14），Summary 是下面一行小字（13，次要文字色；SummaryColor 不是零值时用它，像出错原因用 Error）。
	// SummarySpans 非空时替代纯文本 Summary，供副标题混排等宽命令片段等富文本使用。
	Title, Summary string
	// SummaryFn / ValueFn 非空时以响应式文案函数绘制，供运行耗时等局部刷新使用，避免每秒触发整窗重绘。
	SummaryFn    func() string
	SummarySpans []ui.Span
	SummaryColor s.Color
	// SummaryMaxLines 限制副标题最多显示几行；0 表示不限行，>0 时超出以省略号截断。
	SummaryMaxLines int
	// Value 是右边的值（14，淡）。
	Value   string
	ValueFn func() string
	// Tag 是右边一个中性的小标签（Tag，如「默认」），在 Value 前面。
	Tag string
	// Arrow：右边画箭头（点进下一页）。
	Arrow bool
	// Danger：标题用红色（删除这类）。
	Danger bool
	// Disabled：整行置灰并禁止整行点击（连接断开等离线态时使用）。
	Disabled bool
	// End 画右边自己的控件（开关、按钮、下拉），在 Value 之后。
	End func()
	// OnClick 不为空时整行能点，悬停、按下时变色。
	OnClick func()
	// Key 区分同一张卡片里的行（行会增减时给）。
	Key any
}

func cardRowContainer(label string, onClick func()) ui.Element {
	if onClick == nil {
		return ui.Row().Style(s.Padding(8, 16))
	}
	// 左右让出 4 DIP 与卡片上下 4 DIP 同心（ShapeCard 12 - 4 = 8），避免悬停底色覆盖卡片细边或焦点环被圆角裁断。
	row := Surface{Shape: ShapeCard.Inner(4)}.PaintInteractive(
		ui.ButtonBase().Label(label).Style(s.Margin(0, 4), s.Padding(8, 12)).FocusRingOffset(0),
	)
	row.OnClick(viewstate.Action(onClick))
	return row
}

// Row 加一行，返回这一行的元素（可以再加读屏名字之类）。
func (l *List) Row(r Row) ui.Element {
	k := Of()
	start := float32(16)
	if l.prevIcon && r.Icon != nil {
		start += 20 + 12
	}
	l.divider(start)
	l.prevIcon = r.Icon != nil
	if r.Disabled {
		r.OnClick = nil
	}
	row := cardRowContainer(r.Title, r.OnClick).Style(s.MinHeight(44), s.Gap(12), s.Align(s.Center))
	if r.Disabled {
		row.Disabled(true).DimDisabled(false).Style(s.Opacity(0.55))
	}
	if r.Key != nil {
		row.Key(r.Key)
	}
	row.Children(func() {
		if r.Icon != nil {
			ui.Icon(r.Icon).Style(s.Width(20), s.Height(20), s.TextColor(k.Secondary), s.NoShrink(true))
		}
		r.texts(k)
		if r.Tag != "" || r.Value != "" || r.ValueFn != nil || r.End != nil || r.Arrow {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Shrink(1), s.MinWidth(0)).Children(func() {
				if r.Tag != "" {
					Tag(r.Tag, StatusNeutral)
				}
				if r.ValueFn != nil {
					ui.Text(r.ValueFn).Style(s.FontSize(SizeBodyM), s.TextColor(k.Tertiary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				} else if r.Value != "" {
					ui.Text(r.Value).Style(s.FontSize(SizeBodyM), s.TextColor(k.Tertiary), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
				}
				if r.End != nil {
					r.End()
				}
				if r.Arrow {
					ui.Icon(IconForward).Style(s.Width(16), s.Height(16), s.TextColor(k.Tertiary), s.Margin(0, -4, 0, -4), s.NoShrink(true))
				}
			})
		}
	})
	return row
}

// texts 是一行左边的标题和下面的小字。整行可点击时不设 Selectable，避免副标题显示输入光标并拦截整行点击。
func (r Row) texts(k *Colors) {
	title, summary := k.Text, k.Secondary
	if r.Danger {
		title = k.Error
	}
	if r.SummaryColor.A > 0 {
		summary = r.SummaryColor
	}
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
		ui.Text(r.Title).Style(s.FontSize(SizeBodyM), s.TextColor(title), s.SingleLine(true), s.Ellipsis("…"))
		if len(r.SummarySpans) > 0 || r.SummaryFn != nil || r.Summary != "" {
			var sub ui.Element
			switch {
			case len(r.SummarySpans) > 0:
				sub = ui.Spans(r.SummarySpans)
			case r.SummaryFn != nil:
				sub = ui.Text(r.SummaryFn)
			default:
				sub = ui.Text(r.Summary)
			}
			sub.Style(s.FontSize(SizeBodyS), s.TextColor(summary))
			if r.SummaryMaxLines > 0 {
				sub.Style(s.MaxLines(r.SummaryMaxLines), s.Ellipsis("…"))
			}
			if r.OnClick == nil && !r.Disabled {
				sub.Selectable()
			}
		}
	})
}

// SwitchRow 加一行带开关的设置项（带读屏名 title），返回开关供调用方注册 OnChange。
func (l *List) SwitchRow(key, title, summary string, on *bool, disabled bool) ui.Element {
	var rowKey any
	if key != "" {
		rowKey = key
	}
	var toggle ui.Element
	l.Row(Row{
		Key:     rowKey,
		Title:   title,
		Summary: summary,
		End: func() {
			toggle = Switch(on).Label(title).Disabled(disabled)
		},
	})
	return toggle
}

// CheckRow 加一行带右侧复选框的可选行（未勾选画空心框、已勾选画实心对勾），返回行元素便于调用方补充无障碍角色。
func (l *List) CheckRow(key, title, summary string, on bool, onClick func()) ui.Element {
	var rowKey any
	if key != "" {
		rowKey = key
	}
	return l.Row(Row{
		Key:     rowKey,
		Title:   title,
		Summary: summary,
		End: func() {
			MarkLook(MarkCheck, on)
		},
		OnClick: onClick,
	})
}

// CustomRow 加一行自定义横排内容，并与 Row 共用分隔线、4 DIP 同心缩进圆角、悬停/禁用态和焦点环策略。
func (l *List) CustomRow(key any, label string, gap float32, onClick func(), fn func()) ui.Element {
	l.divider(16)
	l.prevIcon = false
	row := cardRowContainer(label, onClick).Style(s.MinHeight(44), s.Gap(gap), s.Align(s.Center))
	if key != nil {
		row.Key(key)
	}
	row.Children(fn)
	return row
}

// Custom 加一行自己排的内容（比如一行输入框和按钮），左右留 16、上下留 6，前面照样画分隔线。
func (l *List) Custom(fn func()) {
	l.divider(16)
	l.prevIcon = false
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(44), s.Padding(6, 16), s.Gap(12), s.Align(s.Center)).Children(fn)
}

// Block 加一块纵向排布的自定义内容（输入框、表单字段、行内提示条等），左右留 16、上下留 10，前面照样画分隔线。
func (l *List) Block(fn func()) {
	l.divider(16)
	l.prevIcon = false
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(44), s.Padding(10, 16)).Children(fn)
}

// Message 加一行灰字（列表空着、正在读之类的说明）。
func (l *List) Message(text string) {
	l.divider(16)
	l.prevIcon = false
	ui.Text(text).Style(s.FontSize(SizeBodyS), s.TextColor(Of().Secondary), s.Padding(14, 16))
}

// Context 是建这张卡片的界面上下文（行里要自己画东西时用）。
func (l *List) Context() *ui.Context { return l.c }
