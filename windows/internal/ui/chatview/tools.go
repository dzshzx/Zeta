package chatview

import (
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// toolLook 是一次工具调用在列表里的样子：图标、一行标题、展开后先显示的参数说明（结果接在它后面）。
type toolLook struct {
	icon   *ui.SVG
	title  string
	detail string
}

// maxResultRunes：展开后结果最多显示这么多字，再多的截掉。
const maxResultRunes = 3000

// lookOf 是一步工具调用的样子：标题和说明由核心 transcript.PresentToolMap 按当前界面语言给出（各端同一套说法），
// 这里只把它的图标类别换成桌面版的图标。
func lookOf(s items.Step) toolLook {
	p := transcript.PresentToolMap(s.Name, s.Input, i18n.Locale())
	icon, ok := toolIcons[p.Icon]
	if !ok {
		icon = iconWrench
	}
	return toolLook{icon, p.Title, p.Detail}
}

// toolIcons 把核心的图标类别对应到桌面版的图标。
var toolIcons = map[transcript.ToolIcon]*ui.SVG{
	transcript.IconTerminal:  iconTerminal,
	transcript.IconFile:      iconFile,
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

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// stepDetail 是一步工具调用展开后的文字：参数说明，空一行接结果（太长的截掉）。
func stepDetail(look toolLook, result string) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(look.detail))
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

// DescribeTool 是一次工具调用（工具名 name、参数 input）的一行标题和说明，和列表里的说法一样；工具确认用。
func DescribeTool(name string, input map[string]any) (title, detail string) {
	look := lookOf(items.Step{Kind: items.Tool, Name: name, Input: input})
	return look.title, look.detail
}
