package locales

import "unicode"

// Spaced 把几段字连起来，汉字和英文字母、数字相接处加一个空格（「work-pc 的 Zeta 中」）；空的段跳过。
func Spaced(parts ...string) string {
	var out []rune
	for _, p := range parts {
		r := []rune(p)
		if len(r) == 0 {
			continue
		}
		if n := len(out); n > 0 && needsSpace(out[n-1], r[0]) {
			out = append(out, ' ')
		}
		out = append(out, r...)
	}
	return string(out)
}

// SpaceWide 在一句话里汉字和英文字母、数字相接处补一个空格（文字表里的「{device}的{app}中」填上 work-pc 后成「work-pc 的…」）；
// 英文句子里没有汉字，原样返回。
func SpaceWide(s string) string {
	var out []rune
	for _, r := range s {
		if n := len(out); n > 0 && needsSpace(out[n-1], r) {
			out = append(out, ' ')
		}
		out = append(out, r)
	}
	return string(out)
}

func needsSpace(a, b rune) bool {
	return asciiWord(a) && wide(b) || wide(a) && asciiWord(b)
}

func asciiWord(r rune) bool {
	return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == ')' || r == '.')
}

// wide：汉字这类全角的字（CJK 各区起于 U+2E80）。
func wide(r rune) bool { return r >= 0x2E80 }
