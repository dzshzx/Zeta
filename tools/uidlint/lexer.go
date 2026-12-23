// uidlint 扫描 Android UI Kotlin 源码中的设计 Token 跨行语义槽（spacing / icon_size / raw_sp），
// 配合 scripts/uidlint-budget.txt 实行分包分槽棘轮门禁（只许降不许升），由 scripts/check.sh 执行。
package uidlint

import "unicode"

type tokKind int

const (
	tokIdent tokKind = iota
	tokNumber
	tokLParen
	tokRParen
	tokLBrace
	tokRBrace
	tokDot
	tokComma
	tokAssign
	tokOp
	tokOther
)

type token struct {
	kind tokKind
	text string
	line int
}

// lexKotlin 把 Kotlin 源码切分为词法记号流，完整跳过单行注释、嵌套块注释、三引号原始字符串、
// 普通双引号字符串与字符字面量，避免注释与文案中的 .dp/.sp 造成误报。
func lexKotlin(src string) []token {
	var out []token
	n := len(src)
	i := 0
	line := 1

	for i < n {
		ch := src[i]

		// 换行与空白
		if ch == '\n' {
			line++
			i++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			i++
			continue
		}

		// 单行注释 //
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}

		// 块注释 /* ... */（支持 Kotlin 嵌套块注释）
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			depth := 1
			i += 2
			for i < n && depth > 0 {
				if src[i] == '\n' {
					line++
					i++
				} else if src[i] == '/' && i+1 < n && src[i+1] == '*' {
					depth++
					i += 2
				} else if src[i] == '*' && i+1 < n && src[i+1] == '/' {
					depth--
					i += 2
				} else {
					i++
				}
			}
			continue
		}

		// 三引号原始字符串 """..."""
		if ch == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
			i += 3
			for i < n {
				if src[i] == '\n' {
					line++
					i++
					continue
				}
				if src[i] == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
					i += 3
					// Kotlin 允许结尾紧跟多余引号（如 """foo""""）
					for i < n && src[i] == '"' {
						i++
					}
					break
				}
				i++
			}
			out = append(out, token{kind: tokOther, text: `""`, line: line})
			continue
		}

		// 普通字符串 "..."
		if ch == '"' {
			startLine := line
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					if src[i+1] == '\n' {
						line++
					}
					i += 2
					continue
				}
				if src[i] == '\n' {
					line++
					i++
					break
				}
				if src[i] == '"' {
					i++
					break
				}
				i++
			}
			out = append(out, token{kind: tokOther, text: `""`, line: startLine})
			continue
		}

		// 字符字面量 '...'
		if ch == '\'' {
			startLine := line
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == '\n' || src[i] == '\'' {
					if src[i] == '\'' {
						i++
					}
					break
				}
				i++
			}
			out = append(out, token{kind: tokOther, text: "''", line: startLine})
			continue
		}

		// 数字字面量（支持整数、小数与可选 f/F 后缀，不吞掉紧跟的 .dp/.sp 点号）
		if ch >= '0' && ch <= '9' {
			start := i
			for i < n && (src[i] >= '0' && src[i] <= '9' || src[i] == '_') {
				i++
			}
			if i+1 < n && src[i] == '.' && src[i+1] >= '0' && src[i+1] <= '9' {
				i++
				for i < n && (src[i] >= '0' && src[i] <= '9' || src[i] == '_') {
					i++
				}
			}
			if i < n && (src[i] == 'f' || src[i] == 'F') {
				i++
			}
			out = append(out, token{kind: tokNumber, text: src[start:i], line: line})
			continue
		}

		// 标识符
		if isIdentStart(ch) {
			start := i
			i++
			for i < n && isIdentPart(src[i]) {
				i++
			}
			out = append(out, token{kind: tokIdent, text: src[start:i], line: line})
			continue
		}

		// 单字符符号
		switch ch {
		case '(':
			out = append(out, token{kind: tokLParen, text: "(", line: line})
		case ')':
			out = append(out, token{kind: tokRParen, text: ")", line: line})
		case '{':
			out = append(out, token{kind: tokLBrace, text: "{", line: line})
		case '}':
			out = append(out, token{kind: tokRBrace, text: "}", line: line})
		case '.':
			out = append(out, token{kind: tokDot, text: ".", line: line})
		case ',':
			out = append(out, token{kind: tokComma, text: ",", line: line})
		case '=':
			if i+1 < n && src[i+1] == '=' {
				out = append(out, token{kind: tokOther, text: "==", line: line})
				i += 2
				continue
			}
			out = append(out, token{kind: tokAssign, text: "=", line: line})
		case '+', '-', '*', '/':
			out = append(out, token{kind: tokOp, text: string(ch), line: line})
		default:
			if ch >= 0x80 {
				// 跳过非 ASCII 字符（如中文标识符或符号），按 UTF-8 rune 步进
				for _, r := range src[i:] {
					if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
						start := i
						for i < n {
							// 仅当后续字节为多字节或 ASCII 标识符字符时继续
							if src[i] < 0x80 && !isIdentPart(src[i]) {
								break
							}
							i++
						}
						out = append(out, token{kind: tokIdent, text: src[start:i], line: line})
						goto next
					}
					break
				}
			}
			out = append(out, token{kind: tokOther, text: string(ch), line: line})
		}
		i++
	next:
	}
	return out
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}
