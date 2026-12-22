package agyparse

import "bytes"

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// StripUTF8BOM 剥离字节切片开头可能存在的 UTF-8 BOM（EF BB BF）。
func StripUTF8BOM(data []byte) []byte {
	return bytes.TrimPrefix(data, utf8BOM)
}

// NormalizeJSONC 将 JSONC 文本规范化为标准 JSON：
// 剥离前置 UTF-8 BOM，跳过双引号字符串及转义序列，剔除字符串外的 // 与闭合 /* */ 注释，
// 以及有效元素后紧邻 } 或 ] 的尾逗号。标准 JSON 零分配直接返回原切片；
// 未闭合字符串或未闭合块注释及非法孤立逗号（如 {,}、[,]、[1,,]）原样保留交由 json.Unmarshal 拒绝，绝不 panic。
func NormalizeJSONC(data []byte) []byte {
	src := StripUTF8BOM(data)
	if len(src) == 0 {
		return src
	}
	return stripJSONTrailingCommas(stripJSONComments(src))
}

// scanJSONString 从 src[start]（必须是 '"'）扫描到该 JSON 字符串结束后的下一个下标；
// 遇到未闭合字符串时返回 len(src)。
func scanJSONString(src []byte, start int) int {
	for i := start + 1; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(src)
}

func stripJSONComments(src []byte) []byte {
	var out []byte
	copied := 0
	for i := 0; i < len(src); {
		switch src[i] {
		case '"':
			i = scanJSONString(src, i)
		case '/':
			if i+1 < len(src) && src[i+1] == '/' {
				if out == nil {
					out = make([]byte, 0, len(src))
				}
				out = append(out, src[copied:i]...)
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				copied = i
				continue
			}
			if i+1 < len(src) && src[i+1] == '*' {
				end := i + 2
				for end+1 < len(src) && !(src[end] == '*' && src[end+1] == '/') {
					end++
				}
				if end+1 >= len(src) {
					// 未闭合块注释原样保留后续内容，交由 json.Unmarshal 拒绝。
					if out == nil {
						return src
					}
					return append(out, src[copied:]...)
				}
				if out == nil {
					out = make([]byte, 0, len(src))
				}
				out = append(out, src[copied:i]...)
				// 补空格防止两侧 token 拼接，并跳过 "*/"。
				out = append(out, ' ')
				i = end + 2
				copied = i
				continue
			}
			i++
		default:
			i++
		}
	}
	if out == nil {
		return src
	}
	return append(out, src[copied:]...)
}

func stripJSONTrailingCommas(src []byte) []byte {
	var out []byte
	copied := 0
	for i := 0; i < len(src); {
		switch src[i] {
		case '"':
			i = scanJSONString(src, i)
		case ',':
			j := i + 1
			for j < len(src) && isJSONWhitespace(src[j]) {
				j++
			}
			if j < len(src) && (src[j] == '}' || src[j] == ']') {
				prev := i - 1
				for prev >= 0 && isJSONWhitespace(src[prev]) {
					prev--
				}
				if prev >= 0 && src[prev] != '{' && src[prev] != '[' && src[prev] != ',' && src[prev] != ':' {
					if out == nil {
						out = make([]byte, 0, len(src))
					}
					out = append(out, src[copied:i]...)
					i++
					copied = i
					continue
				}
			}
			i++
		default:
			i++
		}
	}
	if out == nil {
		return src
	}
	return append(out, src[copied:]...)
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
