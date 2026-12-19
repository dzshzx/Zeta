package chatview

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

type toolLook struct {
	icon  *ui.SVG
	title string
}

const maxResultRunes = 3000

func lookOf(s items.Step, locale string) toolLook {
	title := s.TitleSaid(locale)
	if title == "" {
		title = s.Name
	}
	return toolLook{toolIcon(s.Icon), title}
}

func toolIcon(kind string) *ui.SVG {
	if icon, ok := toolIcons[transcript.ToolIcon(kind)]; ok {
		return icon
	}
	return iconWrench
}

// FileIcon 按文件名或路径的扩展名返回桌面版对应的文件类型图标。
func FileIcon(name string) *ui.SVG {
	return toolIcon(string(transcript.FileIcon(name)))
}

// ToolDetail 是一次工具调用（工具名 name、原始参数 JSON input）展开后先显示的参数说明，按界面语言 locale 出字。
// 桌面版和核心在同一个进程里，直接调核心的 transcript.PresentTool；要显示时才算（整份参数、Write 的整个文件可能很长）。
func ToolDetail(name string, input json.RawMessage, locale string) string {
	return transcript.PresentTool(name, input, locale).Detail
}

var toolIcons = map[transcript.ToolIcon]*ui.SVG{
	transcript.IconTerminal:  iconTerminal,
	transcript.IconFile:      iconFile,
	transcript.IconFolder:    iconFolder,
	transcript.IconImage:     widget.IconImage,
	transcript.IconVideo:     widget.IconVideo,
	transcript.IconAudio:     widget.IconAudio,
	transcript.IconCode:      widget.IconCode,
	transcript.IconSheet:     widget.IconSheet,
	transcript.IconSlide:     widget.IconSlide,
	transcript.IconPdf:       widget.IconPdf,
	transcript.IconArchive:   widget.IconFileArchive,
	transcript.IconEdit:      iconEdit,
	transcript.IconSearch:    iconSearch,
	transcript.IconGlobe:     iconGlobe,
	transcript.IconAgent:     iconAgent,
	transcript.IconChecklist: iconChecklist,
	transcript.IconQuestion:  iconQuestion,
	transcript.IconSparkle:   iconSparkle,
	transcript.IconTimer:     widget.IconTimer,
	transcript.IconPuzzle:    iconPlug,
	transcript.IconPhone:     iconPhone,
	transcript.IconTap:       widget.IconTap,
	transcript.IconSwipe:     widget.IconSwipe,
	transcript.IconLink:      widget.IconLink,
	transcript.IconSettings:  iconSettings,
	transcript.IconInfo:      iconInfo,
	transcript.IconClipboard: iconClipboard,
	transcript.IconDelete:    iconDelete,
	transcript.IconWrench:    iconWrench,
}

func stepDetail(detail, result string) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(detail))
	if r := strings.TrimSpace(result); r != "" {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		if utf8.RuneCountInString(r) > maxResultRunes {
			r = string([]rune(r)[:maxResultRunes]) + "\n…"
		}
		b.WriteString(r)
	}
	return b.String()
}
