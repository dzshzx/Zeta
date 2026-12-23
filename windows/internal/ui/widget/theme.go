package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// 界面字号（单位 DIP），搭配四档基底字重（由内置可变字体 MiSansVF.ttf 连续 wght 轴提供，中英文全档一致）。
const (
	SizeHeadlineM  = 20 // 侧栏的 Zeta
	SizeHeadlineS  = 18 // 对话框标题、小顶栏标题
	SizeHeadlineXS = 16 // 列表行标题、对话标题
	SizeBodyXL     = 16 // 输入栏、气泡、回答
	SizeBodyL      = 15 // 会话行标题、菜单行
	SizeBodyM      = 14 // 行尾的值、按钮
	SizeBodyS      = 13 // 副标题、说明
	SizeBodyXS     = 12 // 分组标题、小字
)

// 四档包内私有基底字重（标准数值 400/500/600/700）。
const (
	weightRegular  = 400
	weightMedium   = 500
	weightSemiBold = 600
	weightBold     = 700
)

// 12 个跨端同构语义字重角色常量。
const (
	WeightBody            = weightRegular  // 正文、输入与默认说明文字
	WeightAction          = weightMedium   // 按钮、胶囊触发器与可点击操作文案
	WeightLabel           = weightMedium   // 表单字段标题、前缀标签、状态提示与行内提及
	WeightItemTitle       = weightMedium   // 列表行、成员、产物与任务条目的主体名称
	WeightSelected        = weightSemiBold // 选中态高亮（导航项、选项卡、分段器、激活会话与进行中待办）
	WeightPageTitle       = weightSemiBold // 页面顶栏、空态主标题与多选操作栏标题
	WeightDialogTitle     = weightSemiBold // 对话框与内嵌卡片标题
	WeightSectionTitle    = weightSemiBold // 卡片分组、悬停卡、空态预览与异常提示主标题
	WeightMetric          = weightSemiBold // 突出统计读数与页码计数
	WeightMarkdownHeading = weightSemiBold // Markdown 二至六级标题及计划预览标题
	WeightMarkdownLink    = weightMedium   // Markdown 链接最小字重（与 Android 对齐）
	WeightStrong          = weightBold     // 品牌标识与 Markdown 加粗/一级标题
)

// SystemDark 返回窗口当前是否处于深色模式（封装 c.Theme().Dark，避免业务层直接读取 mygo Theme）。
func SystemDark(c *ui.Context) bool { return c.Theme().Dark }

// MarkdownBaseTheme 返回桌面端统一的 Markdown 排版基础主题（含代码字体、代码块表面与深色勾选框修正），
// 供聊天消息、关于页、确认卡计划预览等所有 Markdown 视图复用。
func MarkdownBaseTheme(fontSize float32) markdown.Theme {
	k := Of()
	if fontSize <= 0 {
		fontSize = SizeBodyXL
	}
	checkbox := k.Primary
	if k.Dark {
		// mygo markdown.View 的勾选框对勾固定画成白色，深色下 k.Primary（#EDEDED）会白底白勾不可见，改用中灰底保对比度。
		checkbox = k.Quaternary
	}
	th := markdown.Theme{
		FontSize: fontSize, LineHeight: 25.0 / 16, CodeFont: Mono, CodeLineHeight: 20.0 / 13,
		Text: k.Text, Muted: k.Secondary, Link: k.PrimaryText, Strong: k.Text,
		StrongWeight: WeightStrong, LinkWeight: WeightMarkdownLink,
		CodeBackground: k.CodeEdge, CodeSize: SizeBodyS / fontSize, InlineCodeSize: max(0.85, SizeBodyXS/fontSize),
		BlockSpacing: 0.7, ItemSpacing: 0.3,
		Rule: k.Divider, QuoteBar: k.Divider, QuoteText: k.Secondary, TableBorder: k.Divider, TableHeader: k.CodeBody,
		CodeBlockBackground: k.CodeBody, CodeBlockBorder: k.CodeEdge, CodeBlockRadius: RadiusCard, CodeBlockPadding: 14.0 / fontSize,
		Mark: k.FindMatch, Checkbox: checkbox,
	}
	for i := range th.Headings {
		if i == 0 {
			th.Headings[i].Weight = WeightStrong
		} else {
			th.Headings[i].Weight = WeightMarkdownHeading
		}
	}
	return th
}

// EditorTheme 返回适配桌面配色的 Diff/编辑器主题，bg 非零时覆盖背景色（如 k.CodeBody）。
// 深色模式下收紧 Diff 增删基色并提亮行号与语法色，确保增删行底与词级高亮上的代码和行号均保持高对比度。
func EditorTheme(bg s.Color) *editor.Theme {
	c := ui.Current()
	k := Of()
	th := editor.DefaultTheme(c.Theme())
	th.GutterBorder = k.Divider
	if bg.A > 0 {
		th.Background = bg
	}
	if k.Dark {
		th.Added = k.DarkDiffAdded
		th.Deleted = k.DarkDiffDeleted
		th.Modified = k.DarkDiffModified
		th.LineNumber = k.DarkDiffLineNumber
		th.ActiveLineNumber = k.Text
		th.Tokens[editor.TokenKeyword].Color = k.DarkDiffKeyword
		th.Tokens[editor.TokenOperator].Color = k.DarkDiffKeyword
		th.Tokens[editor.TokenType].Color = k.DarkDiffType
		th.Tokens[editor.TokenFunction].Color = k.DarkDiffFunction
		th.Tokens[editor.TokenMeta].Color = k.DarkDiffFunction
		th.Tokens[editor.TokenProperty].Color = k.DarkDiffProperty
		th.Tokens[editor.TokenConstant].Color = k.DarkDiffProperty
		th.Tokens[editor.TokenNumber].Color = k.DarkDiffProperty
		th.Tokens[editor.TokenAttribute].Color = k.DarkDiffProperty
		th.Tokens[editor.TokenEscape].Color = k.DarkDiffProperty
		th.Tokens[editor.TokenHeading].Color = k.DarkDiffProperty
		th.Tokens[editor.TokenString].Color = k.DarkDiffString
		th.Tokens[editor.TokenLink].Color = k.DarkDiffString
		th.Tokens[editor.TokenCode].Color = k.DarkDiffString
		th.Tokens[editor.TokenComment].Color = k.DarkDiffComment
	}
	return th
}

// Sans 是正文界面字体：内置可变字体 MiSans VF，罕见字与表情回退系统字体。
const Sans = "MiSans VF, system-ui"

// Mono 是等宽字：西文代码走系统等宽（Windows 为 Cascadia Mono / Consolas，其余平台经 monospace 保持等宽），中文回退 MiSans VF。
const Mono = "Cascadia Mono, Consolas, monospace, MiSans VF"

// Theme 返回桌面配色的 mygo 主题：mygo 自带的控件（滚动条、输入框、提示、选中的文字）和没换样子的地方跟着它。
func Theme(darkMode bool) *ui.Theme {
	k := For(darkMode)
	t := ui.LightTheme()
	if darkMode {
		t = ui.DarkTheme()
	}
	t.Background = k.Window
	t.Surface = k.Field
	t.SurfaceHover = k.Hover
	t.SurfacePressed = k.Press
	t.Border = k.Divider
	t.Text = k.Text
	t.TextMuted = k.Secondary
	t.Accent = k.Primary
	t.AccentHover = k.Primary.Mix(k.OnPrimary, 0.12)
	t.AccentPressed = k.Primary.Mix(k.OnPrimary, 0.18)
	t.AccentText = k.OnPrimary
	t.InactiveAccent = k.Primary
	t.Danger = k.Error
	t.Warning = k.Warning
	t.Success = k.Success
	t.Selection = k.PrimaryText.Alpha(0.25)
	t.Focus = k.Primary.Alpha(0.55)
	t.Scrollbar = k.Tertiary
	t.ScrollbarWidth = 4
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: ScrollbarTrack,
		Thumb:      t.Scrollbar.Alpha(0.42),
		Hover:      t.Scrollbar.Alpha(0.72),
		Active:     t.Scrollbar,
	}
	t.Radius = RadiusRow
	t.FontSize = SizeBodyM
	t.Font = Sans
	return t
}
