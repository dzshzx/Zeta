package chat

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Link 是对话菜单里「复制会话链接」复制出去的那个会话：贴给另一个 Claude Code 或 Antigravity 会话，它不用把会话全列一遍
// 就能找到这个会话、读它的记录、给它发消息。
//
// 文字给模型读，用固定的英文写法，不随界面语言变。各字段的依据（Claude Code 2.1.333、agy 1.5.20 实测）：
//   - 开头是工具和会话号。会话号是两种工具找记录的钥匙：Claude Code 的在 ~/.claude/projects/<目录>/<会话号>.jsonl，
//     Antigravity 的在 ~/.gemini/antigravity-cli/brain/<会话号>/；续接也按它（claude --resume、agy --conversation）。
//     Claude Code 的 SendMessage 不认会话号，认的是 ~/.claude/sessions 里这个会话号登记的名字，那个名字只在进程活着时登记，
//     复制下来以后进程可能已经换了，所以不写进来，由读的一方按会话号去查。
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

// linkTitleMax 是 title 字段最多留多少个字，再长的截断加省略号。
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

// oneLine 把换行、制表等连续的空白并成一个空格，去掉首尾空白。
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// clip 把 s 截到最多 n 个字，截掉了时末尾加「…」。
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

const linkSeparator = " | "

// 含分隔符的值用双引号标出边界，原本以双引号开头的值也要转义。
func linkValue(s string) string {
	if strings.Contains(s, linkSeparator) || strings.HasPrefix(s, `"`) {
		return strconv.Quote(s)
	}
	return s
}

// 工作目录中的空白属于路径。合并空白会改变路径时，保留原值并转义换行等字符。
func linkDirectory(s string) string {
	if oneLine(s) != s {
		return strconv.Quote(s)
	}
	return linkValue(s)
}
