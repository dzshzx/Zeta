package designsync

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// PinnedMiuixVersion 是 miuixBaselineColors 对应的上游 Miuix 版本；升依赖后必须复核字节码并更新基线。
const PinnedMiuixVersion = "0.9.5-rc06"

// miuixBaselineColors 固定自 miuix-ui-android-0.9.5-rc06.aar ColorsKt 默认色板（CSS #RRGGBB / #RRGGBBAA）。
var miuixBaselineColors = []ColorPair{
	{Name: "primary", Light: "#3482FF", Dark: "#277AF7", Source: "miuix"},
	{Name: "on-primary", Light: "#FFFFFF", Dark: "#FFFFFF", Source: "miuix"},
	{Name: "primary-container", Light: "#5D9BFF", Dark: "#338FE4", Source: "miuix"},
	{Name: "on-primary-container", Light: "#FFFFFF", Dark: "#FFFFFF", Source: "miuix"},
	{Name: "secondary", Light: "#E6E6E6", Dark: "#505050", Source: "miuix"},
	{Name: "on-secondary", Light: "#FFFFFF", Dark: "#FFFFFF", Source: "miuix"},
	{Name: "secondary-container", Light: "#F0F0F0", Dark: "#434343", Source: "miuix"},
	{Name: "on-secondary-container", Light: "#A9A9A9", Dark: "#7C7C7C", Source: "miuix"},
	{Name: "tertiary-container", Light: "#EAF2FF", Dark: "#2B3B54", Source: "miuix"},
	{Name: "on-tertiary-container", Light: "#3482FF", Dark: "#4788FF", Source: "miuix"},
	{Name: "background", Light: "#FFFFFF", Dark: "#242424", Source: "miuix"},
	{Name: "on-background", Light: "#000000", Dark: "#FFFFFFE6", Source: "miuix"},
	{Name: "surface", Light: "#F7F7F7", Dark: "#000000", Source: "miuix"},
	{Name: "on-surface", Light: "#000000", Dark: "#F2F2F2", Source: "miuix"},
	{Name: "surface-container", Light: "#FFFFFF", Dark: "#242424", Source: "miuix"},
	{Name: "surface-container-high", Light: "#F0F0F0", Dark: "#292929", Source: "miuix"},
	{Name: "surface-container-highest", Light: "#E8E8E8", Dark: "#2D2D2D", Source: "miuix"},
	{Name: "outline", Light: "#D9D9D9", Dark: "#404040", Source: "miuix"},
	{Name: "divider-line", Light: "#E0E0E0", Dark: "#393939", Source: "miuix"},
	{Name: "error", Light: "#E94634", Dark: "#F12522", Source: "miuix"},
	{Name: "on-error", Light: "#FFFFFF", Dark: "#FFFFFF", Source: "miuix"},
	{Name: "error-container", Light: "#FDF6F4", Dark: "#2E0603", Source: "miuix"},
	{Name: "on-error-container", Light: "#410002", Dark: "#FFDAD6", Source: "miuix"},
	{Name: "window-dimming", Light: "#0000004D", Dark: "#00000099", Source: "miuix"},
}

// miuixTextStyleSizes 固定自 miuix-ui-android-0.9.5-rc06.aar TextStylesKt（供继承未覆写 fontSize 的 ZetaType 角色读取）。
var miuixTextStyleSizes = map[string]int{
	"footnote1": 13,
	"footnote2": 11,
}

var requiredAndroidColorOrder = []string{
	"success",
	"success-text",
	"warning",
	"warning-text",
	"accent-purple",
	"user-bubble",
	"diff-added",
	"syntax-keyword",
	"syntax-string",
	"syntax-comment",
	"syntax-number",
	"syntax-type",
	"syntax-function",
	"syntax-annotation",
	"solid-capsule-fill",
	"solid-search-capsule-fill",
	"solid-float-panel-fill",
	"solid-secondary-popup-fill",
	"solid-panel-fill",
	"solid-panel-card-fill",
	"specular-rim-top",
	"specular-rim-bottom",
	"surface-sheen-top",
	"surface-sheen-bottom",
	"media-scrim",
	"on-media-scrim",
}

var reMiuixVersion = regexp.MustCompile(`(?m)^\s*miuix\s*=\s*"([^"]+)"`)

// ExtractAndroid 校验 Miuix 固定版本并从 Kotlin 源文件提取全部 Android 设计令牌。
func ExtractAndroid(repoRoot string) (AndroidTokens, error) {
	ver, err := verifyMiuixVersion(filepath.Join(repoRoot, "gradle", "libs.versions.toml"))
	if err != nil {
		return AndroidTokens{}, err
	}
	base := "app/src/main/kotlin/com/dzshzx/zeta/ui/components"
	j := func(rel string) string { return filepath.Join(repoRoot, filepath.FromSlash(rel)) }

	t := AndroidTokens{
		MiuixVersion: ver,
		MiuixColors:  append([]ColorPair(nil), miuixBaselineColors...),
	}
	if t.ZetaColors, err = extractAndroidColors(
		j(base+"/ZetaColors.kt"), base+"/ZetaColors.kt",
		j(base+"/StatusTone.kt"), base+"/StatusTone.kt",
	); err != nil {
		return t, err
	}
	if t.Spacing, err = extractDimContainer(j(base+"/ZetaSpacing.kt"), base+"/ZetaSpacing.kt", "ZetaSpacing", "object"); err != nil {
		return t, err
	}
	if t.Stroke, err = extractDimContainer(j(base+"/ZetaSpacing.kt"), base+"/ZetaSpacing.kt", "ZetaStroke", "value-class"); err != nil {
		return t, err
	}
	if t.IconSize, err = extractDimContainer(j(base+"/ZetaSizing.kt"), base+"/ZetaSizing.kt", "ZetaIconSize", "object"); err != nil {
		return t, err
	}
	if t.ControlSize, err = extractDimContainer(j(base+"/ZetaSizing.kt"), base+"/ZetaSizing.kt", "ZetaControlSize", "object"); err != nil {
		return t, err
	}
	if t.HandleSize, err = extractDimContainer(j(base+"/ZetaSizing.kt"), base+"/ZetaSizing.kt", "ZetaHandleSize", "object"); err != nil {
		return t, err
	}
	if t.DotSize, err = extractDimContainer(j(base+"/ZetaSizing.kt"), base+"/ZetaSizing.kt", "ZetaDotSize", "object"); err != nil {
		return t, err
	}
	if t.Elevation, err = extractDimContainer(j(base+"/ZetaSizing.kt"), base+"/ZetaSizing.kt", "ZetaElevation", "value-class"); err != nil {
		return t, err
	}
	if t.Corner, err = extractDimContainer(j(base+"/miuix/Surfaces.kt"), base+"/miuix/Surfaces.kt", "ZetaCorner", "value-class"); err != nil {
		return t, err
	}
	if t.Alpha, err = extractAlphaObject(j(base+"/ZetaAlpha.kt"), base+"/ZetaAlpha.kt"); err != nil {
		return t, err
	}
	if t.FontWeights, err = extractFontWeights(j(base+"/ZetaFonts.kt"), base+"/ZetaFonts.kt"); err != nil {
		return t, err
	}
	weightMap := make(map[string]int, len(t.FontWeights))
	for _, fw := range t.FontWeights {
		weightMap[fw.Name] = fw.Value
	}
	if t.TypeRoles, err = extractTypeRoles(j(base+"/ZetaType.kt"), base+"/ZetaType.kt", weightMap); err != nil {
		return t, err
	}
	if t.MotionSprings, t.EffectsFastMs, err = extractMotion(j(base+"/ZetaMotion.kt"), base+"/ZetaMotion.kt"); err != nil {
		return t, err
	}
	return t, nil
}

func verifyMiuixVersion(tomlPath string) (string, error) {
	raw, err := os.ReadFile(tomlPath)
	if err != nil {
		return "", fmt.Errorf("读取 gradle/libs.versions.toml 失败: %w", err)
	}
	m := reMiuixVersion.FindSubmatch(raw)
	if m == nil {
		return "", fmt.Errorf("gradle/libs.versions.toml 未找到 miuix 版本声明")
	}
	ver := string(m[1])
	if ver != PinnedMiuixVersion {
		return "", fmt.Errorf(
			"gradle/libs.versions.toml 中 miuix=%q 与 designsync 固定的基线 %q 不符；请从新版本 miuix-ui.aar 字节码重新提取并更新 tools/designsync/android.go 的 miuixBaselineColors / miuixTextStyleSizes 与 PinnedMiuixVersion",
			ver, PinnedMiuixVersion,
		)
	}
	return ver, nil
}

type ktTokKind int

const (
	ktIdent ktTokKind = iota
	ktNumber
	ktString
	ktLParen
	ktRParen
	ktLBrace
	ktRBrace
	ktDot
	ktComma
	ktAssign
	ktColon
	ktOther
)

type ktTok struct {
	kind ktTokKind
	text string
	line int
}

// lexKt 为极简确定性 Kotlin 词法切分器，跳过注释并保留字符串字面量与行号。
func lexKt(src string) []ktTok {
	var out []ktTok
	n, i, line := len(src), 0, 1
	for i < n {
		ch := src[i]
		switch {
		case ch == '\n':
			line++
			i++
		case ch == ' ' || ch == '\t' || ch == '\r':
			i++
		case ch == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
		case ch == '/' && i+1 < n && src[i+1] == '*':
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
		case ch == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"':
			start := line
			i += 3
			s := i
			for i < n {
				if src[i] == '\n' {
					line++
					i++
					continue
				}
				if src[i] == '"' && i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
					val := src[s:i]
					i += 3
					out = append(out, ktTok{ktString, val, start})
					break
				}
				i++
			}
		case ch == '"':
			start := line
			i++
			var sb strings.Builder
			for i < n {
				if src[i] == '\\' && i+1 < n {
					sb.WriteByte(src[i+1])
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
				sb.WriteByte(src[i])
				i++
			}
			out = append(out, ktTok{ktString, sb.String(), start})
		case ch == '0' && i+1 < n && (src[i+1] == 'x' || src[i+1] == 'X'):
			s := i
			i += 2
			for i < n && isHexByte(src[i]) {
				i++
			}
			out = append(out, ktTok{ktNumber, src[s:i], line})
		case ch >= '0' && ch <= '9':
			s := i
			for i < n && ((src[i] >= '0' && src[i] <= '9') || src[i] == '_') {
				i++
			}
			if i+1 < n && src[i] == '.' && src[i+1] >= '0' && src[i+1] <= '9' {
				i++
				for i < n && ((src[i] >= '0' && src[i] <= '9') || src[i] == '_') {
					i++
				}
			}
			if i < n && (src[i] == 'f' || src[i] == 'F') {
				i++
			}
			out = append(out, ktTok{ktNumber, src[s:i], line})
		case isKtIdentStart(ch):
			s := i
			i++
			for i < n && isKtIdentPart(src[i]) {
				i++
			}
			out = append(out, ktTok{ktIdent, src[s:i], line})
		default:
			k := ktOther
			switch ch {
			case '(':
				k = ktLParen
			case ')':
				k = ktRParen
			case '{':
				k = ktLBrace
			case '}':
				k = ktRBrace
			case '.':
				k = ktDot
			case ',':
				k = ktComma
			case '=':
				k = ktAssign
			case ':':
				k = ktColon
			}
			out = append(out, ktTok{k, string(ch), line})
			i++
		}
	}
	return out
}

func isHexByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isKtIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isKtIdentPart(b byte) bool {
	return isKtIdentStart(b) || (b >= '0' && b <= '9')
}

func matchBraceBody(toks []ktTok, openIdx int) []ktTok {
	depth := 0
	for j := openIdx; j < len(toks); j++ {
		if toks[j].kind == ktLBrace {
			depth++
		} else if toks[j].kind == ktRBrace {
			depth--
			if depth == 0 {
				return toks[openIdx+1 : j]
			}
		}
	}
	return nil
}

func extractNamedBody(toks []ktTok, keyword, name string) []ktTok {
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].kind == ktIdent && toks[i].text == keyword &&
			toks[i+1].kind == ktIdent && toks[i+1].text == name {
			for j := i + 2; j < len(toks); j++ {
				if toks[j].kind == ktLBrace {
					return matchBraceBody(toks, j)
				}
			}
		}
	}
	return nil
}

func extractCompanionBody(classBody []ktTok) []ktTok {
	for i := 0; i+2 < len(classBody); i++ {
		if classBody[i].kind == ktIdent && classBody[i].text == "companion" &&
			classBody[i+1].kind == ktIdent && classBody[i+1].text == "object" &&
			classBody[i+2].kind == ktLBrace {
			return matchBraceBody(classBody, i+2)
		}
	}
	return nil
}

// extractDimContainer 支持 `object X { val A = 4.dp }` 与 `value class X { companion object { val A = X(4.dp) } }`。
func extractDimContainer(path, rel, name, kind string) ([]DimToken, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	toks := lexKt(string(raw))
	var body []ktTok
	if kind == "value-class" {
		cls := extractNamedBody(toks, "class", name)
		if cls == nil {
			return nil, fmt.Errorf("%s: 未找到 value class %s", rel, name)
		}
		body = extractCompanionBody(cls)
		if body == nil {
			return nil, fmt.Errorf("%s: value class %s 缺少 companion object", rel, name)
		}
	} else {
		body = extractNamedBody(toks, "object", name)
		if body == nil {
			return nil, fmt.Errorf("%s: 未找到 object %s", rel, name)
		}
	}

	var out []DimToken
	for i := 0; i+5 < len(body); i++ {
		if body[i].text != "val" || body[i+1].kind != ktIdent || body[i+2].kind != ktAssign {
			continue
		}
		// 形式 1: val X = 4.dp
		if body[i+3].kind == ktNumber && body[i+4].kind == ktDot && body[i+5].text == "dp" {
			out = append(out, DimToken{
				Name:  body[i+1].text,
				Value: cleanKtNumber(body[i+3].text),
				Unit:  "dp",
				File:  rel,
				Line:  body[i+1].line,
			})
			continue
		}
		// 形式 2: val X = Name(4.dp)
		if i+8 < len(body) && body[i+3].kind == ktIdent && body[i+3].text == name &&
			body[i+4].kind == ktLParen && body[i+5].kind == ktNumber &&
			body[i+6].kind == ktDot && body[i+7].text == "dp" && body[i+8].kind == ktRParen {
			out = append(out, DimToken{
				Name:  body[i+1].text,
				Value: cleanKtNumber(body[i+5].text),
				Unit:  "dp",
				File:  rel,
				Line:  body[i+1].line,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: %s 未提取到任何 dp 令牌", rel, name)
	}
	return out, nil
}

func cleanKtNumber(s string) string {
	s = strings.ReplaceAll(s, "_", "")
	s = strings.TrimRight(s, "fF")
	return s
}

func extractAlphaObject(path, rel string) ([]FloatToken, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	body := extractNamedBody(lexKt(string(raw)), "object", "ZetaAlpha")
	if body == nil {
		return nil, fmt.Errorf("%s: 未找到 object ZetaAlpha", rel)
	}
	var out []FloatToken
	for i := 0; i+4 < len(body); i++ {
		if body[i].text == "const" && body[i+1].text == "val" &&
			body[i+2].kind == ktIdent && body[i+3].kind == ktAssign && body[i+4].kind == ktNumber {
			out = append(out, FloatToken{
				Name:  body[i+2].text,
				Value: cleanKtNumber(body[i+4].text),
				File:  rel,
				Line:  body[i+2].line,
			})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: ZetaAlpha 未提取到任何常量", rel)
	}
	return out, nil
}

var baseWeightMap = map[string]int{
	"Normal":   400,
	"Medium":   500,
	"SemiBold": 600,
	"Bold":     700,
}

func extractFontWeights(path, rel string) ([]IntToken, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	body := extractNamedBody(lexKt(string(raw)), "object", "ZetaFontWeight")
	if body == nil {
		return nil, fmt.Errorf("%s: 未找到 object ZetaFontWeight", rel)
	}
	local := map[string]int{}
	var out []IntToken
	for i := 0; i+3 < len(body); i++ {
		if body[i].text != "val" || body[i+1].kind != ktIdent {
			continue
		}
		name := body[i+1].text
		j := i + 2
		if j+1 < len(body) && body[j].kind == ktColon {
			j += 2
		}
		if j+1 >= len(body) || body[j].kind != ktAssign {
			continue
		}
		j++
		if j+2 < len(body) && body[j].text == "FontWeight" && body[j+1].kind == ktDot {
			if w, ok := baseWeightMap[body[j+2].text]; ok {
				local[name] = w
			}
			continue
		}
		if body[j].kind == ktIdent {
			if w, ok := local[body[j].text]; ok {
				out = append(out, IntToken{Name: name, Value: w, File: rel, Line: body[i+1].line})
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: ZetaFontWeight 未提取到语义字重角色", rel)
	}
	return out, nil
}

func extractTypeRoles(path, rel string, weights map[string]int) ([]TypeRole, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	body := extractNamedBody(lexKt(string(raw)), "object", "ZetaType")
	if body == nil {
		return nil, fmt.Errorf("%s: 未找到 object ZetaType", rel)
	}

	// 按顶级 val 边界切片，逐角色解析字号、行高、字重与 tnum。
	var starts []int
	depth := 0
	for i := 0; i < len(body); i++ {
		switch body[i].kind {
		case ktLBrace, ktLParen:
			depth++
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && body[i].text == "val" && i+1 < len(body) && body[i+1].kind == ktIdent {
				starts = append(starts, i)
			}
		}
	}

	var out []TypeRole
	for idx, st := range starts {
		end := len(body)
		if idx+1 < len(starts) {
			end = starts[idx+1]
		}
		seg := body[st:end]
		name := seg[1].text
		role := TypeRole{
			Name:       name,
			FontFamily: "Noto Sans SC",
			FontWeight: 400,
			File:       rel,
			Line:       seg[1].line,
		}
		baseStyle := ""
		for i := 0; i < len(seg); i++ {
			if seg[i].text == "monoTextStyle" {
				role.FontFamily = "JetBrains Mono"
			}
			if seg[i].text == "textStyles" && i+2 < len(seg) && seg[i+1].kind == ktDot && seg[i+2].kind == ktIdent {
				baseStyle = seg[i+2].text
			}
			if seg[i].text == "fontSize" && i+4 < len(seg) && seg[i+1].kind == ktAssign &&
				seg[i+2].kind == ktNumber && seg[i+3].kind == ktDot && seg[i+4].text == "sp" {
				v, err := strconv.Atoi(cleanKtNumber(seg[i+2].text))
				if err != nil {
					return nil, fmt.Errorf("%s:%d: %s fontSize 非整数 sp (%s)", rel, seg[i+2].line, name, seg[i+2].text)
				}
				role.FontSize = v
			}
			if seg[i].text == "lineHeight" && i+4 < len(seg) && seg[i+1].kind == ktAssign &&
				seg[i+2].kind == ktNumber && seg[i+3].kind == ktDot && seg[i+4].text == "sp" {
				v, err := strconv.Atoi(cleanKtNumber(seg[i+2].text))
				if err != nil {
					return nil, fmt.Errorf("%s:%d: %s lineHeight 非整数 sp (%s)", rel, seg[i+2].line, name, seg[i+2].text)
				}
				role.LineHeight = v
			}
			if seg[i].text == "fontWeight" && i+4 < len(seg) && seg[i+1].kind == ktAssign &&
				seg[i+2].text == "ZetaFontWeight" && seg[i+3].kind == ktDot && seg[i+4].kind == ktIdent {
				if w, ok := weights[seg[i+4].text]; ok {
					role.FontWeight = w
				}
			}
			if seg[i].text == "fontFeatureSettings" && i+2 < len(seg) && seg[i+1].kind == ktAssign &&
				seg[i+2].kind == ktString && strings.Contains(seg[i+2].text, "tnum") {
				role.Tnum = true
			}
		}
		if role.FontSize == 0 && baseStyle != "" {
			if sz, ok := miuixTextStyleSizes[baseStyle]; ok {
				role.FontSize = sz
				role.Note = fmt.Sprintf("inherits Miuix %s (%dsp)", baseStyle, sz)
			}
		}
		if role.FontSize == 0 {
			return nil, fmt.Errorf("%s:%d: %s 未能解析字号（base=%q）", rel, role.Line, name, baseStyle)
		}
		if role.LineHeight == 0 && baseStyle != "" {
			role.Note = strings.TrimSpace(role.Note + " · lineHeight inherits system/Miuix")
		}
		out = append(out, role)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: ZetaType 未提取到任何排版角色", rel)
	}
	return out, nil
}

func extractMotion(path, rel string) ([]MotionSpring, int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	body := extractNamedBody(lexKt(string(raw)), "object", "ZetaMotion")
	if body == nil {
		return nil, 0, fmt.Errorf("%s: 未找到 object ZetaMotion", rel)
	}
	consts := map[string]string{}
	constLines := map[string]int{}
	for i := 0; i+4 < len(body); i++ {
		if body[i].text == "const" && body[i+1].text == "val" &&
			body[i+2].kind == ktIdent && body[i+3].kind == ktAssign && body[i+4].kind == ktNumber {
			consts[body[i+2].text] = cleanKtNumber(body[i+4].text)
			constLines[body[i+2].text] = body[i+2].line
		}
	}
	parseInlineArgs := func(valName, callName string) (map[string]string, int) {
		for i := 0; i+4 < len(body); i++ {
			if body[i].text != "val" || body[i+1].text != valName {
				continue
			}
			line := body[i+1].line
			for j := i + 2; j < len(body); j++ {
				if body[j].text == callName && j+1 < len(body) && body[j+1].kind == ktLParen {
					args := map[string]string{}
					depth := 0
					for k := j + 1; k < len(body); k++ {
						if body[k].kind == ktLParen {
							depth++
						} else if body[k].kind == ktRParen {
							depth--
							if depth == 0 {
								return args, line
							}
						} else if depth == 1 && body[k].kind == ktIdent && k+2 < len(body) &&
							body[k+1].kind == ktAssign && body[k+2].kind == ktNumber {
							args[body[k].text] = cleanKtNumber(body[k+2].text)
						}
					}
				}
			}
		}
		return nil, 0
	}

	tweenMs, err := strconv.Atoi(consts["EffectsFastMs"])
	if err != nil || tweenMs <= 0 {
		return nil, 0, fmt.Errorf("%s: EffectsFastMs 解析失败 (%q)", rel, consts["EffectsFastMs"])
	}
	pressEnter, peLine := parseInlineArgs("PressEnter", "folmeSpring")
	pressExit, pxLine := parseInlineArgs("PressExit", "folmeSpring")
	winLand, wlLine := parseInlineArgs("WindowLandSpring", "FloatSpringSpec")
	winIme, wiLine := parseInlineArgs("WindowImeSpring", "FloatSpringSpec")

	springs := []MotionSpring{
		{
			Name:       "effects-fast",
			Kind:       "folme",
			Damping:    consts["EffectsFastDamping"],
			Response:   consts["EffectsFastResponse"],
			TweenMs:    tweenMs,
			TimingFunc: "cubic-bezier(0.4, 0, 0.2, 1)",
			File:       rel,
			Line:       constLines["EffectsFastResponse"],
		},
		{
			Name:       "effects-standard",
			Kind:       "folme",
			Damping:    consts["EffectsStandardDamping"],
			Response:   consts["EffectsStandardResponse"],
			TimingFunc: "cubic-bezier(0.4, 0, 0.2, 1)",
			File:       rel,
			Line:       constLines["EffectsStandardResponse"],
		},
		{
			Name:       "spatial-snappy",
			Kind:       "folme",
			Damping:    consts["SpatialSnappyDamping"],
			Response:   consts["SpatialSnappyResponse"],
			TimingFunc: "cubic-bezier(0.2, 0, 0, 1)",
			File:       rel,
			Line:       constLines["SpatialSnappyResponse"],
		},
		{
			Name:       "spatial-standard",
			Kind:       "folme",
			Damping:    consts["SpatialStandardDamping"],
			Response:   consts["SpatialStandardResponse"],
			TimingFunc: "cubic-bezier(0.2, 0, 0, 1)",
			File:       rel,
			Line:       constLines["SpatialStandardResponse"],
		},
		{
			Name:       "spatial-standard-exit",
			Kind:       "folme",
			Damping:    consts["SpatialStandardDamping"],
			Response:   consts["SpatialStandardExitResponse"],
			TimingFunc: "cubic-bezier(0.3, 0, 1, 1)",
			File:       rel,
			Line:       constLines["SpatialStandardExitResponse"],
		},
		{
			Name:       "press-enter",
			Kind:       "folme",
			Damping:    pressEnter["damping"],
			Response:   pressEnter["response"],
			TimingFunc: "cubic-bezier(0.2, 0, 0, 1)",
			File:       rel,
			Line:       peLine,
		},
		{
			Name:       "press-exit",
			Kind:       "folme",
			Damping:    pressExit["damping"],
			Response:   pressExit["response"],
			TimingFunc: "cubic-bezier(0.2, 0, 0, 1)",
			File:       rel,
			Line:       pxLine,
		},
		{
			Name:         "window-land",
			Kind:         "window",
			Damping:      winLand["dampingRatio"],
			Stiffness:    winLand["stiffness"],
			TimingFunc:   "cubic-bezier(0.2, 0, 0, 1)",
			DurationNote: "320ms",
			File:         rel,
			Line:         wlLine,
		},
		{
			Name:         "window-ime",
			Kind:         "window",
			Damping:      winIme["dampingRatio"],
			Stiffness:    winIme["stiffness"],
			TimingFunc:   "cubic-bezier(0.2, 0, 0, 1)",
			DurationNote: "200ms",
			File:         rel,
			Line:         wiLine,
		},
	}
	for _, s := range springs {
		if s.Damping == "" || (s.Kind == "folme" && s.Response == "") || (s.Kind == "window" && s.Stiffness == "") {
			return nil, 0, fmt.Errorf("%s: 动效 %s 缺少参数 (damping=%q response=%q stiffness=%q)", rel, s.Name, s.Damping, s.Response, s.Stiffness)
		}
	}
	return springs, tweenMs, nil
}

var (
	rePrivateColor = regexp.MustCompile(`(?m)^private\s+val\s+(\w+)\s*=\s*Color\((0x[0-9A-Fa-f]{8})\)`)
	reColorsProp   = regexp.MustCompile(`(?m)^val\s+Colors\.(\w+)\s*:\s*Color\s*\n\s*get\(\)\s*=\s*(.+)$`)
	reIfDarkExpr   = regexp.MustCompile(`^if\s*\(isDark\)\s+(.+?)\s+else\s+(.+)$`)
	reColorHexCall = regexp.MustCompile(`^Color\((0x[0-9A-Fa-f]{8})\)$`)
)

func argbHexToCSS(kotlinHex string) string {
	h := strings.TrimPrefix(strings.TrimPrefix(kotlinHex, "0x"), "0X")
	if len(h) != 8 {
		return "#" + strings.ToUpper(h)
	}
	aa, rgb := strings.ToUpper(h[:2]), strings.ToUpper(h[2:])
	if aa == "FF" {
		return "#" + rgb
	}
	return "#" + rgb + aa
}

func resolveColorExpr(expr string, priv map[string]string, statusSuccessLight string) string {
	expr = strings.TrimSpace(expr)
	switch expr {
	case "Color.Black":
		return "#000000"
	case "Color.White":
		return "#FFFFFF"
	case "statusTextColor(StatusTone.Success, this)":
		return statusSuccessLight
	}
	if m := reColorHexCall.FindStringSubmatch(expr); m != nil {
		return argbHexToCSS(m[1])
	}
	if hex, ok := priv[expr]; ok {
		return hex
	}
	return ""
}

func lineOf(src string, offset int) int {
	return strings.Count(src[:offset], "\n") + 1
}

func extractAndroidColors(colorsPath, colorsRel, statusPath, statusRel string) ([]ColorPair, error) {
	cRaw, err := os.ReadFile(colorsPath)
	if err != nil {
		return nil, err
	}
	sRaw, err := os.ReadFile(statusPath)
	if err != nil {
		return nil, err
	}
	cSrc, sSrc := string(cRaw), string(sRaw)

	priv := map[string]string{}
	for _, m := range rePrivateColor.FindAllStringSubmatch(cSrc, -1) {
		priv[m[1]] = argbHexToCSS(m[2])
	}
	statusPriv := map[string]string{}
	statusLine := map[string]int{}
	for _, idx := range rePrivateColor.FindAllStringSubmatchIndex(sSrc, -1) {
		name := sSrc[idx[2]:idx[3]]
		statusPriv[name] = argbHexToCSS(sSrc[idx[4]:idx[5]])
		statusLine[name] = lineOf(sSrc, idx[0])
	}

	found := map[string]ColorPair{}
	for _, idx := range reColorsProp.FindAllStringSubmatchIndex(cSrc, -1) {
		name := cSrc[idx[2]:idx[3]]
		expr := strings.TrimSpace(cSrc[idx[4]:idx[5]])
		line := lineOf(cSrc, idx[0])
		key := kebab(name)
		if m := reIfDarkExpr.FindStringSubmatch(expr); m != nil {
			dark := resolveColorExpr(m[1], priv, statusPriv["SuccessTextOnLight"])
			light := resolveColorExpr(m[2], priv, statusPriv["SuccessTextOnLight"])
			if dark != "" && light != "" {
				found[key] = ColorPair{Name: key, Light: light, Dark: dark, Source: "zeta", File: colorsRel, Line: line}
			}
		} else if single := resolveColorExpr(expr, priv, statusPriv["SuccessTextOnLight"]); single != "" {
			found[key] = ColorPair{Name: key, Light: single, Dark: single, Source: "zeta", File: colorsRel, Line: line}
		}
	}

	if stLight, ok := statusPriv["SuccessTextOnLight"]; ok {
		if stDark, ok2 := priv["SuccessGreenDark"]; ok2 {
			found["success-text"] = ColorPair{Name: "success-text", Light: stLight, Dark: stDark, Source: "zeta", File: statusRel, Line: statusLine["SuccessTextOnLight"]}
		}
	}
	if wLight, ok := statusPriv["WarningGraphicLight"]; ok {
		if wDark, ok2 := statusPriv["WarningBrightDark"]; ok2 {
			found["warning"] = ColorPair{Name: "warning", Light: wLight, Dark: wDark, Source: "zeta", File: statusRel, Line: statusLine["WarningGraphicLight"]}
		}
	}
	if wtLight, ok := statusPriv["WarningTextOnLight"]; ok {
		if wDark, ok2 := statusPriv["WarningBrightDark"]; ok2 {
			found["warning-text"] = ColorPair{Name: "warning-text", Light: wtLight, Dark: wDark, Source: "zeta", File: statusRel, Line: statusLine["WarningTextOnLight"]}
		}
	}

	out := make([]ColorPair, 0, len(requiredAndroidColorOrder))
	for _, key := range requiredAndroidColorOrder {
		cp, ok := found[key]
		if !ok {
			return nil, fmt.Errorf("%s / %s: 缺少必需的 Android 语义色令牌 %q", colorsRel, statusRel, key)
		}
		out = append(out, cp)
	}
	return out, nil
}
