// Package widget 是桌面版的外观：浅色、深色两套配色，字号，和界面常用的几样组件（页面与卡片分组、列表行、开关、按钮、
// 输入框、菜单、对话框、提示条）。配色和交互照 ChatGPT 的 Windows 客户端（黑白灰，主按钮黑底白字，蓝色只给链接），
// 尺寸是鼠标用的桌面尺寸，手机版的规矩不管这里；图标见 icons.go。
//
// 组件只管样子，行为用 mygo 的 base（ButtonBase、SwitchBase、MenuBase、DialogBase……），文字、读屏名字照调用方给的。
package widget

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Colors 是一套配色（浅色或深色），名字按用途起。
type Colors struct {
	Dark bool

	// Window 是聊天区底色，Page 是放卡片的页面底色，Sidebar 是侧栏底色，Card 是卡片底色。
	Window, Page, Sidebar, Card s.Color
	// nestedBlock 是卡片里的内嵌块底色（经 NestedBlockSurface / TableHeaderAttrs 使用，编译期杜绝叠加外框描边）。
	nestedBlock s.Color
	// Selected 是侧栏里选中的那一行（配合 Divider 描边微浮起）；SidebarHover 是侧栏专用悬停底色。
	Selected, SidebarHover s.Color
	// Dialog 是对话框底色，PopupEdge 是浮层与弹窗的细边。
	Dialog, PopupEdge s.Color
	// Tint 是淡淡的一层；Chip 是输入栏下面那排小圆钮和分段槽底；Hover 是悬停；Press 是按下。
	Tint, Chip, Hover, Press s.Color
	// Button 是次按钮的底色；DialogBlock 是对话框里命令、代码块的底色。
	Button, DialogBlock s.Color
	// Field 是输入栏主底座的面板，Edge 是它的细边；DockTray 是附着在主底座顶部的托盘底色；
	// CodeBody 是代码块底色，CodeEdge 是代码块的边。
	Field, Edge, DockTray, CodeBody, CodeEdge s.Color
	// Bubble 是用户消息的气泡底色（中性灰）。
	Bubble s.Color
	// Divider 是分隔线。
	Divider s.Color

	// Text、Secondary、Tertiary、Quaternary 是四档文字：
	// 正文；副标题、说明；行尾的值、箭头、提示文字；最淡的。DisabledText / DisabledFill 是禁用态按钮与控件的文字及底色。
	// EndedText 是协同看板里已结束成员的弱化名字色，EndedIcon 是侧栏与搜索列表已结束会话的行首图标色
	// （半透明随行底色自适应，兼顾与活跃图标 Text 的层次拉开及各表面 ≥ 3.0:1 可读性）。
	Text, Secondary, Tertiary, Quaternary, DisabledText, DisabledFill, EndedText, EndedIcon s.Color
	// Primary 是主按钮、开着的开关和勾选标记的底色（浅色黑、深色白）；PrimaryText 是链接和进行中主题蓝；
	// OnPrimary 是主按钮底上的反色字；DangerFill 是实心危险按钮底色，OnDanger 是其上的反色字；Halftone 是主色淡底。
	Primary, PrimaryText, OnPrimary, DangerFill, OnDanger, Halftone s.Color
	// Track 是关着的开关的轨道，ThumbOff 是关着的开关滑块颜色（深色下保持浅灰高对比度，避免黑滑块隐入暗轨道）。
	Track, ThumbOff s.Color
	// ScrimMid、ScrimBottom、ScrimSubtext 用于图片产物卡片底部暗色渐变遮罩及其副文字，确保浅色截图上仍清晰可读。
	ScrimMid, ScrimBottom, ScrimSubtext s.Color
	// DarkDiff* 用于深色模式代码差异与语法高亮对比度校准，避免暗红/暗绿行底压低代码与行号可读性。
	DarkDiffAdded, DarkDiffDeleted, DarkDiffModified, DarkDiffLineNumber                               s.Color
	DarkDiffKeyword, DarkDiffType, DarkDiffFunction, DarkDiffProperty, DarkDiffString, DarkDiffComment s.Color
	// Error 是出错的红，Warning 是警告文字用的高对比琥珀橙，WarningGraphic 是进度条/圆点/图标用的清亮琥珀橙，Success 是成功的绿。
	Error, Warning, WarningGraphic, Success s.Color
	// 色板：行首图标、Markdown 标记这类点缀色。
	Red, Orange, Yellow, Green, Blue, Purple s.Color
	// FindMatch、FindCurrent 是页内查找的高亮底色（普通命中、当前命中）；LineHighlight 是代码预览目标行范围的柔和底色。
	FindMatch, FindCurrent, LineHighlight s.Color
	// Mask 是对话框后面的遮罩，Shadow 是浮起元素/菜单/弹窗的阴影色，PanelShadow 是底部主底座的阴影色，
	// ControlShadow 是开关/分段滑块的微阴影色，TooltipShadow 是悬停提示气泡的阴影色。
	Mask, Shadow, PanelShadow, ControlShadow, TooltipShadow s.Color
	// PopupGlass 是菜单的底色（不透明）。
	PopupGlass s.Color
}

// light、dark 为黑白灰两套配色，主区与侧栏拉开一层轻微明度差：浅色主区 #FFFFFF、侧栏 #FAFAFA，
// 深色主区 #202020、侧栏 #171717；主按钮、开关、勾选是黑（深色里是 #EDEDED），蓝色只给链接和主题色的字。
var (
	light = &Colors{
		Window:       s.Hex("#FFFFFF"),
		Page:         s.Hex("#FCFCFC"),
		Sidebar:      s.Hex("#FAFAFA"),
		Card:         s.Hex("#FFFFFF"),
		nestedBlock:  s.Hex("#F5F5F5"),
		Selected:     s.Hex("#EDEDED"),
		SidebarHover: argb(0x06000000),
		Dialog:       s.Hex("#FFFFFF"),
		PopupEdge:    argb(0x14000000),

		Tint:        argb(0x0A000000),
		Chip:        argb(0x0D000000),
		Hover:       argb(0x0D000000),
		Press:       argb(0x1A000000),
		Button:      s.Hex("#FFFFFF"),
		DialogBlock: s.Hex("#F3F3F3"),

		Field:    s.Hex("#FFFFFF"),
		Edge:     argb(0x1A000000),
		DockTray: s.Hex("#F5F5F5"),
		CodeBody: s.Hex("#F9F9F9"),
		CodeEdge: argb(0x0F000000),
		Bubble:   s.Hex("#F4F4F4"),
		Divider:  argb(0x1A000000),

		Text:         s.Hex("#202428"),
		Secondary:    s.Hex("#4D5255"),
		Tertiary:     s.Hex("#696969"),
		Quaternary:   s.Hex("#CDCDCD"),
		DisabledText: s.Hex("#6B6B6B"),
		DisabledFill: s.Hex("#EDEDED"),
		EndedText:    s.Hex("#9A9A9A"),
		EndedIcon:    argb(0x6E000000),

		Primary:      s.Hex("#0D0D0D"),
		PrimaryText:  s.Hex("#0169CC"),
		OnPrimary:    s.Hex("#FFFFFF"),
		DangerFill:   s.Hex("#CC2925"),
		OnDanger:     s.Hex("#FFFFFF"),
		Halftone:     argb(0x140D0D0D),
		Track:        s.Hex("#D4D4D4"),
		ThumbOff:     s.Hex("#FFFFFF"),
		ScrimMid:     argb(0x8C000000),
		ScrimBottom:  argb(0xD9000000),
		ScrimSubtext: argb(0xEBFFFFFF),

		Error:          s.Hex("#CC2925"),
		Warning:        s.Hex("#A85400"),
		WarningGraphic: s.Hex("#D97706"),
		Success:        s.Hex("#007A30"),
		Red:            s.Hex("#CC2925"),
		Orange:         s.Hex("#E25507"),
		Yellow:         s.Hex("#FFC300"),
		Green:          s.Hex("#007A30"),
		Blue:           s.Hex("#0169CC"),
		Purple:         s.Hex("#924FF7"),

		FindMatch:     s.Hex("#FFC300").Alpha(0.30),
		FindCurrent:   s.Hex("#FFC300").Alpha(0.75),
		LineHighlight: s.Hex("#0169CC").Alpha(0.12),

		Mask:          argb(0x80000000),
		Shadow:        s.RGBA(0, 0, 0, 0.08),
		PanelShadow:   s.RGBA(0, 0, 0, 0.07),
		ControlShadow: s.RGBA(0, 0, 0, 0.12),
		TooltipShadow: s.RGBA(0, 0, 0, 0.20),

		PopupGlass: s.Hex("#FFFFFF"),
	}
	dark = &Colors{
		Dark:         true,
		Window:       s.Hex("#202020"),
		Page:         s.Hex("#111111"),
		Sidebar:      s.Hex("#171717"),
		Card:         s.Hex("#1A1A1A"),
		nestedBlock:  s.Hex("#222222"),
		Selected:     s.Hex("#303030"),
		SidebarHover: argb(0x0CFFFFFF),
		Dialog:       s.Hex("#1E1E1E"),
		PopupEdge:    argb(0x1FFFFFFF),

		Tint:        argb(0x0DFFFFFF),
		Chip:        argb(0x14FFFFFF),
		Hover:       argb(0x16FFFFFF),
		Press:       argb(0x1FFFFFFF),
		Button:      s.Hex("#2A2A2A"),
		DialogBlock: s.Hex("#262626"),

		Field:    s.Hex("#2D2D2D"),
		Edge:     argb(0x22FFFFFF),
		DockTray: s.Hex("#151515"),
		CodeBody: s.Hex("#1A1A1A"),
		CodeEdge: argb(0x14FFFFFF),
		Bubble:   s.Hex("#333333"),
		Divider:  argb(0x1EFFFFFF),

		Text:         s.Hex("#EDEDED"),
		Secondary:    s.Hex("#CDCDCD"),
		Tertiary:     s.Hex("#AFAFAF"),
		Quaternary:   s.Hex("#5D5D5D"),
		DisabledText: s.Hex("#919191"),
		DisabledFill: s.Hex("#282828"),
		EndedText:    s.Hex("#737373"),
		EndedIcon:    argb(0x5AFFFFFF),

		Primary:      s.Hex("#EDEDED"),
		PrimaryText:  s.Hex("#339CFF"),
		OnPrimary:    s.Hex("#0D0D0D"),
		DangerFill:   s.Hex("#D9302C"),
		OnDanger:     s.Hex("#FFFFFF"),
		Halftone:     argb(0x1AFFFFFF),
		Track:        s.Hex("#424242"),
		ThumbOff:     s.Hex("#D4D4D4"),
		ScrimMid:     argb(0x8C000000),
		ScrimBottom:  argb(0xD9000000),
		ScrimSubtext: argb(0xEBFFFFFF),

		DarkDiffAdded:      s.Hex("#46C25E"),
		DarkDiffDeleted:    s.Hex("#F57671"),
		DarkDiffModified:   s.Hex("#69B1FF"),
		DarkDiffLineNumber: s.Hex("#A3A3A3"),
		DarkDiffKeyword:    s.Hex("#FF9E94"),
		DarkDiffType:       s.Hex("#FFB870"),
		DarkDiffFunction:   s.Hex("#E0C0FF"),
		DarkDiffProperty:   s.Hex("#96CEFF"),
		DarkDiffString:     s.Hex("#BCE0FF"),
		DarkDiffComment:    s.Hex("#A8B2BC"),

		Error:          s.Hex("#FF7B78"),
		Warning:        s.Hex("#E5A100"),
		WarningGraphic: s.Hex("#E5A100"),
		Success:        s.Hex("#40C977"),
		Red:            s.Hex("#FF7B78"),
		Orange:         s.Hex("#FF9E6C"),
		Yellow:         s.Hex("#FFD240"),
		Green:          s.Hex("#40C977"),
		Blue:           s.Hex("#339CFF"),
		Purple:         s.Hex("#B588FF"),

		FindMatch:     s.Hex("#FFD240").Alpha(0.20),
		FindCurrent:   s.Hex("#FFD240").Alpha(0.45),
		LineHighlight: s.Hex("#339CFF").Alpha(0.18),

		Mask:          argb(0x80000000),
		Shadow:        s.RGBA(0, 0, 0, 0.38),
		PanelShadow:   s.RGBA(0, 0, 0, 0.22),
		ControlShadow: s.RGBA(0, 0, 0, 0.25),
		TooltipShadow: s.RGBA(0, 0, 0, 0.42),

		PopupGlass: s.Hex("#1E1E1E"),
	}
)

// For 返回浅色或深色那套。
func For(darkMode bool) *Colors {
	if darkMode {
		return dark
	}
	return light
}

// Of 返回当前窗口的配色。
func Of() *Colors { return For(SystemDark(ui.Current())) }

// WindowBackground 返回给系统窗口的底色 CSS 字符串（与 Colors.Window 同源），避免启动和切主题缩放时闪烁色差。
func WindowBackground(dark *bool) string {
	hex := func(c s.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	switch {
	case dark == nil:
		return fmt.Sprintf("light-dark(%s, %s)", hex(light.Window), hex(darkColorsWindow()))
	case *dark:
		return hex(darkColorsWindow())
	default:
		return hex(light.Window)
	}
}

func darkColorsWindow() s.Color { return dark.Window }

func argb(v uint32) s.Color {
	return s.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), float32(v>>24)/255)
}
