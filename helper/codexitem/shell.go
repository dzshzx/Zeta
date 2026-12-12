package codexitem

import (
	"path"
	"strings"
)

// Unwrap 去掉 Codex 给命令套的外壳：它每条命令都交给用户的登录 shell 跑，通知里写成 /usr/bin/zsh -lc '…'（Rust shlex 的引号写法）。
// 不是这种写法、引号对不上时原样返回。
func Unwrap(command string) string {
	argv, ok := splitShell(command)
	if !ok {
		return command
	}
	return scriptOf(argv, command)
}

// CommandOf 是参数列表 argv 写成的一行命令，同样去掉外壳。
func CommandOf(argv []string) string { return scriptOf(argv, strings.Join(argv, " ")) }

// scriptOf 是 argv 交给 shell 跑的脚本；argv 不是「shell -lc 脚本」时是 whole。
func scriptOf(argv []string, whole string) string {
	if len(argv) != 3 || (argv[1] != "-lc" && argv[1] != "-c") {
		return whole
	}
	switch path.Base(argv[0]) {
	case "bash", "zsh", "sh":
		return argv[2]
	}
	return whole
}

// splitShell 按 POSIX 规则把一行命令拆成参数；引号没配上时 ok 为 false。
func splitShell(s string) (argv []string, ok bool) {
	var cur strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ', '\t', '\n':
			if inWord {
				argv = append(argv, cur.String())
				cur.Reset()
				inWord = false
			}
		case '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, false
			}
			inWord = true
			cur.WriteString(s[i+1 : i+1+end])
			i += end + 1
		case '"':
			inWord = true
			closed := false
			for i++; i < len(s); i++ {
				if s[i] == '"' {
					closed = true
					break
				}
				// 双引号里反斜杠只转义这几个字符，别的照写
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\\n", s[i+1]) >= 0 {
					i++
					if s[i] == '\n' {
						continue
					}
				}
				cur.WriteByte(s[i])
			}
			if !closed {
				return nil, false
			}
		case '\\':
			if i+1 >= len(s) {
				return nil, false
			}
			i++
			if s[i] != '\n' {
				inWord = true
				cur.WriteByte(s[i])
			}
		default:
			inWord = true
			cur.WriteByte(c)
		}
	}
	if inWord {
		argv = append(argv, cur.String())
	}
	return argv, true
}
