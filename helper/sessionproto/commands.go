package sessionproto

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CommandToken 表示正文里扫描到的一个以 / 或 $ 开头的命令或技能触发词。
type CommandToken struct {
	Trigger rune
	Name    string
}

// IsCommandNameRune 判断 c 是否属于命令或技能名称允许的字符：ASCII 字母、数字及 - _ : .。
func IsCommandNameRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '-' || c == '_' || c == ':' || c == '.'
}

func isCommandNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		b == '-' || b == '_' || b == ':' || b == '.'
}

// ScanCommandTokens 扫描正文中位于开头或空白后的 /name（以及 allowDollar 时的 $name）；
// 名称后紧跟 '/' 时视为文件系统路径跳过。普通消息不含触发符时零分配短路返回。
func ScanCommandTokens(text string, allowDollar bool) []CommandToken {
	if !allowDollar {
		if strings.IndexByte(text, '/') < 0 {
			return nil
		}
	} else if !strings.ContainsAny(text, "/$") {
		return nil
	}
	var out []CommandToken
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch != '/' && (!allowDollar || ch != '$') {
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:i])
			if !unicode.IsSpace(prev) {
				continue
			}
		}
		j := i + 1
		for j < len(text) && isCommandNameByte(text[j]) {
			j++
		}
		if j == i+1 || (j < len(text) && text[j] == '/') {
			continue
		}
		out = append(out, CommandToken{Trigger: rune(ch), Name: text[i+1 : j]})
		i = j - 1
	}
	return out
}

// IsExitCommand 报告 text 去掉首尾空白后是否为纯 /exit 或 /quit 命令且不带附件。
func IsExitCommand(text string, attachments int) bool {
	if attachments > 0 {
		return false
	}
	trimmed := strings.TrimSpace(text)
	return trimmed == "/exit" || trimmed == "/quit"
}
