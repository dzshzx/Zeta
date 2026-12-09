// Package widget 是桌面版的外观：浅色、深色两套配色，字号，和界面常用的几样组件（页面与卡片分组、列表行、开关、按钮、
// 输入框、菜单、对话框、提示条）。配色和交互照 ChatGPT 的 Windows 客户端（黑白灰，主按钮黑底白字，蓝色只给链接），
// 尺寸是鼠标用的桌面尺寸；图标路径沿用 COUI 2（见 icons.go），手机版的规矩不管这里。
//
// 组件只管样子，行为用 mygo 的 base（ButtonBase、SwitchBase、MenuBase、DialogBase……），文字、读屏名字照调用方给的。
package widget

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Colors 是一套配色（浅色或深色），名字按用途起。
type Colors struct {
	Dark bool

	// Window 是聊天区底色，Page 是放卡片的页面底色，Sidebar 是侧栏底色，Card 是卡片底色。
	Window, Page, Sidebar, Card ui.Color
	// NestedBlock 是卡片里的内嵌块底色（文件改动卡、命令块等，不再叠一层外框描边）。
	NestedBlock ui.Color
	// Selected 是侧栏里选中的那一行（配合 Divider 描边微浮起）；SidebarHover 是侧栏专用悬停底色。
	Selected, SidebarHover ui.Color
	// Dialog 是对话框底色，PopupEdge 是浮层与弹窗的细边。
	Dialog, PopupEdge ui.Color
	// Tint 是淡淡的一层；Chip 是输入栏下面那排小圆钮和分段槽底；Hover 是悬停；Press 是按下。
	Tint, Chip, Hover, Press ui.Color
	// Button 是次按钮的底色；DialogBlock 是对话框里命令、代码块的底色。
	Button, DialogBlock ui.Color
	// Field 是输入栏主底座的面板，Edge 是它的细边；DockTray 是附着在主底座顶部的托盘底色；
	// CodeBody 是代码块底色，CodeEdge 是代码块的边。
	Field, Edge, DockTray, CodeBody, CodeEdge ui.Color
	// Bubble 是用户消息的气泡底色（中性灰）。
	Bubble ui.Color
	// Divider 是分隔线。
	Divider ui.Color

	// Text、Secondary、Tertiary、Quaternary 是四档文字：
	// 正文；副标题、说明；行尾的值、箭头、提示文字；最淡的。DisabledText 是禁用态文字色。
	// EndedText 是协同看板里已结束成员的弱化名字色，EndedIcon 是侧栏已结束会话的行首图标色。
	Text, Secondary, Tertiary, Quaternary, DisabledText, EndedText, EndedIcon ui.Color
	// Primary 是主按钮、开着的开关和勾选标记的底色（浅色黑、深色白）；PrimaryText 是链接和进行中主题蓝；
	// OnPrimary 是主按钮底上的反色字；DangerFill 是实心危险按钮底色，OnDanger 是其上的反色字；Halftone 是主色淡底。
	Primary, PrimaryText, OnPrimary, DangerFill, OnDanger, Halftone ui.Color
	// Track 是关着的开关的轨道。
	Track ui.Color
	// Error 是出错的红，Warning 是要注意的黄，Success 是成功的绿。
	Error, Warning, Success ui.Color
	// 色板：行首图标、权限模式的盾牌。
	Red, Orange, Yellow, Green, Blue, Cyan, Purple ui.Color
	// FindMatch、FindCurrent 是页内查找的高亮底色（普通命中、当前命中）。
	FindMatch, FindCurrent ui.Color
	// Mask 是对话框后面的遮罩，Shadow 是浮起元素/菜单/弹窗的阴影色，PanelShadow 是底部主底座的阴影色，
	// ControlShadow 是开关/分段滑块的微阴影色，TooltipShadow 是悬停提示气泡的阴影色。
	Mask, Shadow, PanelShadow, ControlShadow, TooltipShadow ui.Color
	// PopupGlass 是菜单的底色（不透明）。
	PopupGlass ui.Color
}

// light、dark 为黑白灰两套配色，主区与侧栏拉开一层轻微明度差：浅色主区 #FCFCFC、侧栏 #F4F5F6，
// 深色主区 #111111、侧栏 #0A0A0A；主按钮、开关、勾选是黑（深色里是 #EDEDED），蓝色只给链接和主题色的字。
var (
	light = &Colors{
		Window:       ui.Hex("#FCFCFC"),
		Page:         ui.Hex("#FCFCFC"),
		Sidebar:      ui.Hex("#F4F5F6"),
		Card:         ui.Hex("#FFFFFF"),
		NestedBlock:  ui.Hex("#F5F5F5"),
		Selected:     ui.Hex("#FFFFFF"),
		SidebarHover: argb(0x0A000000),
		Dialog:       ui.Hex("#FFFFFF"),
		PopupEdge:    argb(0x14000000),

		Tint:        argb(0x0A000000),
		Chip:        argb(0x0D000000),
		Hover:       argb(0x0D000000),
		Press:       argb(0x1A000000),
		Button:      ui.Hex("#FFFFFF"),
		DialogBlock: ui.Hex("#F3F3F3"),

		Field:    ui.Hex("#FFFFFF"),
		Edge:     argb(0x1A000000),
		DockTray: ui.Hex("#F5F5F5"),
		CodeBody: ui.Hex("#F9F9F9"),
		CodeEdge: argb(0x0F000000),
		Bubble:   argb(0x80E9E9E9),
		Divider:  argb(0x1A000000),

		Text:         ui.Hex("#0D0D0D"),
		Secondary:    ui.Hex("#525252"),
		Tertiary:     ui.Hex("#737373"),
		Quaternary:   ui.Hex("#CDCDCD"),
		DisabledText: ui.Hex("#9A9A9A"),
		EndedText:    ui.Hex("#9A9A9A"),
		EndedIcon:    ui.Hex("#757575"),

		Primary:     ui.Hex("#0D0D0D"),
		PrimaryText: ui.Hex("#0169CC"),
		OnPrimary:   ui.Hex("#FFFFFF"),
		DangerFill:  ui.Hex("#CC2925"),
		OnDanger:    ui.Hex("#FFFFFF"),
		Halftone:    argb(0x140D0D0D),
		Track:       ui.Hex("#D4D4D4"),

		Error:   ui.Hex("#CC2925"),
		Warning: ui.Hex("#A35400"),
		Success: ui.Hex("#007A30"),
		Red:     ui.Hex("#CC2925"),
		Orange:  ui.Hex("#E25507"),
		Yellow:  ui.Hex("#FFC300"),
		Green:   ui.Hex("#007A30"),
		Blue:    ui.Hex("#0169CC"),
		Cyan:    ui.Hex("#0091A8"),
		Purple:  ui.Hex("#924FF7"),

		FindMatch:   ui.Hex("#FFC300").Alpha(0.30),
		FindCurrent: ui.Hex("#FFC300").Alpha(0.75),

		Mask:          argb(0x80000000),
		Shadow:        ui.RGBA(0, 0, 0, 0.08),
		PanelShadow:   ui.RGBA(0, 0, 0, 0.045),
		ControlShadow: ui.RGBA(0, 0, 0, 0.12),
		TooltipShadow: ui.RGBA(0, 0, 0, 0.20),

		PopupGlass: ui.Hex("#FFFFFF"),
	}
	dark = &Colors{
		Dark:         true,
		Window:       ui.Hex("#111111"),
		Page:         ui.Hex("#111111"),
		Sidebar:      ui.Hex("#0A0A0A"),
		Card:         ui.Hex("#1A1A1A"),
		NestedBlock:  ui.Hex("#222222"),
		Selected:     ui.Hex("#212121"),
		SidebarHover: argb(0x0CFFFFFF),
		Dialog:       ui.Hex("#1E1E1E"),
		PopupEdge:    argb(0x1FFFFFFF),

		Tint:        argb(0x0DFFFFFF),
		Chip:        argb(0x14FFFFFF),
		Hover:       argb(0x16FFFFFF),
		Press:       argb(0x1FFFFFFF),
		Button:      ui.Hex("#2A2A2A"),
		DialogBlock: ui.Hex("#262626"),

		Field:    ui.Hex("#1A1A1A"),
		Edge:     argb(0x22FFFFFF),
		DockTray: ui.Hex("#151515"),
		CodeBody: ui.Hex("#1A1A1A"),
		CodeEdge: argb(0x14FFFFFF),
		Bubble:   argb(0xD92E2E2E),
		Divider:  argb(0x1EFFFFFF),

		Text:         ui.Hex("#EDEDED"),
		Secondary:    ui.Hex("#CDCDCD"),
		Tertiary:     ui.Hex("#AFAFAF"),
		Quaternary:   ui.Hex("#5D5D5D"),
		DisabledText: ui.Hex("#7A7A7A"),
		EndedText:    ui.Hex("#737373"),
		EndedIcon:    ui.Hex("#7A7A7A"),

		Primary:     ui.Hex("#EDEDED"),
		PrimaryText: ui.Hex("#339CFF"),
		OnPrimary:   ui.Hex("#0D0D0D"),
		DangerFill:  ui.Hex("#D9302C"),
		OnDanger:    ui.Hex("#FFFFFF"),
		Halftone:    argb(0x1AFFFFFF),
		Track:       ui.Hex("#4A4A4A"),

		Error:   ui.Hex("#FF7370"),
		Warning: ui.Hex("#E5A100"),
		Success: ui.Hex("#40C977"),
		Red:     ui.Hex("#FF7370"),
		Orange:  ui.Hex("#FF9E6C"),
		Yellow:  ui.Hex("#FFD240"),
		Green:   ui.Hex("#40C977"),
		Blue:    ui.Hex("#339CFF"),
		Cyan:    ui.Hex("#3CC4D6"),
		Purple:  ui.Hex("#B588FF"),

		FindMatch:   ui.Hex("#FFD240").Alpha(0.20),
		FindCurrent: ui.Hex("#FFD240").Alpha(0.45),

		Mask:          argb(0x80000000),
		Shadow:        ui.RGBA(0, 0, 0, 0.38),
		PanelShadow:   ui.RGBA(0, 0, 0, 0.22),
		ControlShadow: ui.RGBA(0, 0, 0, 0.25),
		TooltipShadow: ui.RGBA(0, 0, 0, 0.42),

		PopupGlass: ui.Hex("#1E1E1E"),
	}
)

// For 返回浅色或深色那套。
func For(darkMode bool) *Colors {
	if darkMode {
		return dark
	}
	return light
}

// Of 返回这一帧用的那套：跟着窗口的深浅色。
func Of(c *ui.Context) *Colors { return For(c.Theme().Dark) }

// WindowBackground 返回给系统窗口的底色 CSS 字符串（与 Colors.Window 同源），避免启动和切主题缩放时闪烁色差。
func WindowBackground(dark *bool) string {
	hex := func(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	switch {
	case dark == nil:
		return fmt.Sprintf("light-dark(%s, %s)", hex(light.Window), hex(darkColorsWindow()))
	case *dark:
		return hex(darkColorsWindow())
	default:
		return hex(light.Window)
	}
}

func darkColorsWindow() ui.Color { return dark.Window }

// argb 是 0xAARRGGBB 写法（透明度在前）的十六进制颜色值。
func argb(v uint32) ui.Color {
	return ui.Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: uint8(v >> 24)}
}
