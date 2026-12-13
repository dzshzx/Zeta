package widget

import (
	"sync"

	"github.com/dzshzx/Zeta/hub/assets"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// 界面字号（单位 DIP）与五档字重（由内置可变字体 ZetaSC-VF.ttc 统一提供，中英文全档一致）。
const (
	SizeHeadlineM  = 20 // 侧栏的 Zeta
	SizeHeadlineS  = 18 // 对话框标题、小顶栏标题
	SizeHeadlineXS = 16 // 列表行标题、对话标题
	SizeBodyXL     = 16 // 输入栏、气泡、回答
	SizeBodyL      = 15 // 会话行标题、菜单行
	SizeBodyM      = 14 // 行尾的值、按钮
	SizeBodyS      = 13 // 副标题、说明
	SizeBodyXS     = 12 // 分组标题、小字
	Regular        = 400
	Medium         = 500
	Emphasis       = 550
	SemiBold       = 600
	Bold           = 700
)

var registerFontsOnce sync.Once

// RegisterFonts 将随包内置的可变字体集合（Zeta Sans SC + Zeta Mono SC）注册到 mygo 文字系统。
// 注册失败时保持静默回退到系统字体，避免无内嵌资源或异常环境下启动中断。
func RegisterFonts() {
	registerFontsOnce.Do(func() {
		data, err := assets.Read("fonts/ZetaSC-VF.ttc")
		if err != nil || len(data) == 0 {
			return
		}
		_ = ui.RegisterFont(data, "")
	})
}

// SystemDark 返回窗口当前是否处于深色模式（封装 c.Theme().Dark，避免业务层直接读取 mygo Theme）。
func SystemDark(c *ui.Context) bool { return c.Theme().Dark }

// MarkdownBaseTheme 返回桌面端统一的 Markdown 排版基础主题（含代码字体、代码块表面与深色勾选框修正），
// 供聊天消息、关于页、确认卡计划预览等所有 Markdown 视图复用。
func MarkdownBaseTheme(c *ui.Context, fontSize float32) markdown.Theme {
	k := Of(c)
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
		Text: k.Text, Muted: k.Secondary, Link: k.PrimaryText, Strong: k.Text, StrongWeight: Bold,
		CodeBackground: k.CodeEdge, CodeSize: 0.85, BlockSpacing: 0.7, ItemSpacing: 0.3,
		Rule: k.Divider, QuoteBar: k.Divider, QuoteText: k.Secondary, TableBorder: k.Divider, TableHeader: k.CodeBody,
		CodeBlockBackground: k.CodeBody, CodeBlockBorder: k.CodeEdge, CodeBlockRadius: RadiusCard, CodeBlockPadding: 14.0 / fontSize,
		Checkbox: checkbox,
	}
	for i := range th.Headings {
		if i == 0 {
			th.Headings[i].Weight = Bold
		} else {
			th.Headings[i].Weight = SemiBold
		}
	}
	return th
}

// EditorTheme 返回适配桌面配色的 Diff/编辑器主题，bg 非零时覆盖背景色（如 NestedBlock）。
func EditorTheme(c *ui.Context, bg ui.Color) *editor.Theme {
	th := editor.DefaultTheme(c.Theme())
	if bg.A > 0 {
		th.Background = bg
	}
	return th
}

// Sans 是正文界面字体：内置可变字体 Zeta Sans SC，罕见字与表情回退系统字体。
const Sans = "Zeta Sans SC, system-ui"

// Mono 是等宽字：内置 2:1 可变字体 Zeta Mono SC，缺字回退系统等宽字。
const Mono = "Zeta Mono SC, Cascadia Mono, Consolas, monospace"

// Theme 返回桌面配色的 mygo 主题：mygo 自带的控件（滚动条、输入框、提示、选中的文字）和没换样子的地方跟着它。
func Theme(darkMode bool) *ui.Theme {
	RegisterFonts()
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
	t.ScrollbarStyle.TrackWidth = ScrollbarTrack
	t.Radius = RadiusRow
	t.FontSize = SizeBodyM
	t.Font = Sans
	return t
}

// ScrollbarTrack 是滚动条占的宽（mygo 默认的滑块 6、两边各留 3）。滚动条悬浮在滚动区最右边、盖在内容上面，
// 内容贴着右边缘的滚动区（比如右对齐的数字）右边要留出这么宽，鼠标移进去时才不被挡住。
const ScrollbarTrack = 12
