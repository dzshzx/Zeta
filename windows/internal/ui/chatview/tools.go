package chatview

import (
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// toolLook 是一次工具调用在列表里的样子：图标和一行标题。展开后的详情另算（ToolDetail）。
type toolLook struct {
	icon  *ui.SVG
	title string
}

// maxResultRunes：展开后结果最多显示这么多字，再多的截掉。
const maxResultRunes = 3000

// lookOf 是一步工具调用的样子，照核心随步骤下发的（docs/core.md「工具调用的样子」）：标题有种类码时按界面语言 locale 出字，
// 图标类别换成桌面版的图标。
func lookOf(s items.Step, locale string) toolLook {
	title := s.TitleSaid(locale)
	if title == "" {
		title = s.Name
	}
	return toolLook{toolIcon(s.Icon), title}
}

// toolIcon 是图标类别 kind 在桌面版的图标；认不出的是扳手。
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

// ToolDetail 是一次工具调用（工具名 name、参数 input）展开后先显示的参数说明，按界面语言 locale 出字。
// 桌面版和核心在同一个进程里，直接调核心的 transcript.PresentToolMap；要显示时才算（整份参数、Write 的整个文件可能很长）。
func ToolDetail(name string, input map[string]any, locale string) string {
	return transcript.PresentToolMap(name, input, locale).Detail
}

// toolIcons 把核心的图标类别对应到桌面版的图标。
var toolIcons = map[transcript.ToolIcon]*ui.SVG{
	transcript.IconTerminal:  iconTerminal,
	transcript.IconFile:      iconFile,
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
	transcript.IconWrench:    iconWrench,
}

// stepDetail 是一步工具调用展开后的文字：参数说明，空一行接结果（太长的截掉）。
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

// baseName 是路径的最后一段（结尾的 / 不算）。
func baseName(path string) string {
	path = strings.TrimRight(path, "/")
	return path[strings.LastIndexByte(path, '/')+1:]
}
