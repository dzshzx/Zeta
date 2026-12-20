package chat

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Link 是对话菜单里「复制会话链接」复制出去的那个会话：贴给另一个 Antigravity 或 Codex 会话，它不用把会话全列一遍
// 就能找到这个会话、读它的记录、续接上下文。
//
// 文字给模型读，用固定的英文写法，不随界面语言变。各字段的依据（agy 1.5.20 实测）：
//   - 开头是工具和会话号。会话号是工具找记录与续接的钥匙：Antigravity 的在 ~/.gemini/antigravity-cli/brain/<会话号>/，
//     续接也按它（agy --conversation）。
//   - cwd 是工作目录：续接时要在那里起进程，工具才在原来的目录里干活。
//   - host 是会话所在设备的主机名（中枢记着的，远程设备是它报的 uname -n）：读的一方在别的机器上时据此知道要连过去，同一台时可以对一下。不知道时不写。
//   - title 只是让人和模型对得上是哪个会话，没有时不写。
type Link struct {
	Harness string
	Session string
	Cwd     string
	Host    string
	Title   string
}

const linkTitleMax = 80

// Link 是这个对话的会话链接（Host 由调用方按对话所在的设备填）。
func (s State) Link() Link {
	return Link{Harness: s.Harness, Session: s.Session, Cwd: s.Cwd, Title: s.Title}
}

// String 是放进剪贴板的文字；还没有会话号（空白新对话、还没开始的分支）时为空，界面据此不显示这一项。
func (l Link) String() string {
	session := oneLine(l.Session)
	if session == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(sessionproto.SessionLinkHead(l.Harness))
	b.WriteString(linkValue(session))
	field := func(key, value string) {
		if value != "" {
			b.WriteString(linkSeparator + key + ": " + value)
		}
	}
	field("cwd", linkDirectory(l.Cwd))
	field("host", linkValue(oneLine(l.Host)))
	field("title", linkValue(clip(oneLine(l.Title), linkTitleMax)))
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

const linkSeparator = " | "

func linkValue(s string) string {
	if strings.Contains(s, linkSeparator) || strings.HasPrefix(s, `"`) {
		return strconv.Quote(s)
	}
	return s
}

func linkDirectory(s string) string {
	if oneLine(s) != s {
		return strconv.Quote(s)
	}
	return linkValue(s)
}
