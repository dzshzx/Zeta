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
	"diff-removed",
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

func isKtDeclStart(t ktTok) bool {
	if t.kind == ktOther && t.text == ";" {
		return true
	}
	if t.kind != ktIdent {
		return false
	}
	switch t.text {
	case "val", "var", "const", "fun", "private", "internal", "protected", "public", "override", "class", "object", "enum":
		return true
	}
	return false
}

// extractDimContainer 支持 `object X { val A[: Dp] = 4.dp }` 与 `value class X { companion object { val A[: X] = X(4.dp) } }`。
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
	depth := 0
	for i := 0; i < len(body); i++ {
		switch body[i].kind {
		case ktLBrace, ktLParen:
			depth++
			continue
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || body[i].kind != ktIdent || body[i].text != "val" {
			continue
		}
		if i+1 >= len(body) || body[i+1].kind != ktIdent {
			return nil, fmt.Errorf("%s:%d: %s 中 val 缺少名称", rel, body[i].line, name)
		}
		propName := body[i+1].text
		propLine := body[i+1].line
		j := i + 2
		// 跳过可选显式类型注解（如 `: Dp` 或 `: ZetaStroke`）。
		if j < len(body) && body[j].kind == ktColon {
			j++
			for j < len(body) && body[j].kind != ktAssign && !isKtDeclStart(body[j]) {
				j++
			}
		}
		if j >= len(body) || body[j].kind != ktAssign {
			return nil, fmt.Errorf("%s:%d: %s.%s 缺少 '=' 初始化表达式", rel, propLine, name, propName)
		}
		rhsStart := j + 1
		rhsEnd := rhsStart
		rDepth := 0
		for rhsEnd < len(body) {
			tok := body[rhsEnd]
			if rDepth == 0 && isKtDeclStart(tok) {
				break
			}
			switch tok.kind {
			case ktLBrace, ktLParen:
				rDepth++
			case ktRBrace, ktRParen:
				if rDepth > 0 {
					rDepth--
				}
			}
			rhsEnd++
		}
		rhs := body[rhsStart:rhsEnd]
		switch {
		case len(rhs) == 3 && rhs[0].kind == ktNumber && rhs[1].kind == ktDot && rhs[2].text == "dp":
			out = append(out, DimToken{
				Name:  propName,
				Value: cleanKtNumber(rhs[0].text),
				Unit:  "dp",
				File:  rel,
				Line:  propLine,
			})
		case len(rhs) == 6 && rhs[0].kind == ktIdent && rhs[0].text == name &&
			rhs[1].kind == ktLParen && rhs[2].kind == ktNumber &&
			rhs[3].kind == ktDot && rhs[4].text == "dp" && rhs[5].kind == ktRParen:
			out = append(out, DimToken{
				Name:  propName,
				Value: cleanKtNumber(rhs[2].text),
				Unit:  "dp",
				File:  rel,
				Line:  propLine,
			})
		default:
			return nil, fmt.Errorf("%s:%d: %s.%s 不支持的 dp 表达式", rel, propLine, name, propName)
		}
		i = rhsEnd - 1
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
	depth := 0
	for i := 0; i < len(body); i++ {
		switch body[i].kind {
		case ktLBrace, ktLParen:
			depth++
			continue
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || body[i].kind != ktIdent || body[i].text != "val" {
			continue
		}
		if i+1 >= len(body) || body[i+1].kind != ktIdent {
			return nil, fmt.Errorf("%s:%d: ZetaAlpha 中 val 缺少名称", rel, body[i].line)
		}
		propName := body[i+1].text
		propLine := body[i+1].line
		j := i + 2
		if j < len(body) && body[j].kind == ktColon {
			j++
			for j < len(body) && body[j].kind != ktAssign && !isKtDeclStart(body[j]) {
				j++
			}
		}
		if j >= len(body) || body[j].kind != ktAssign {
			return nil, fmt.Errorf("%s:%d: ZetaAlpha.%s 缺少 '=' 初始化表达式", rel, propLine, propName)
		}
		rhsStart := j + 1
		rhsEnd := rhsStart
		rDepth := 0
		for rhsEnd < len(body) {
			tok := body[rhsEnd]
			if rDepth == 0 && isKtDeclStart(tok) {
				break
			}
			switch tok.kind {
			case ktLBrace, ktLParen:
				rDepth++
			case ktRBrace, ktRParen:
				if rDepth > 0 {
					rDepth--
				}
			}
			rhsEnd++
		}
		rhs := body[rhsStart:rhsEnd]
		if len(rhs) != 1 || rhs[0].kind != ktNumber {
			return nil, fmt.Errorf("%s:%d: ZetaAlpha.%s 不支持的常量表达式", rel, propLine, propName)
		}
		out = append(out, FloatToken{
			Name:  propName,
			Value: cleanKtNumber(rhs[0].text),
			File:  rel,
			Line:  propLine,
		})
		i = rhsEnd - 1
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

type ktMotionCall struct {
	callee    string
	posArgs   [][]ktTok
	namedArgs map[string][]ktTok
	line      int
}

func parseKtCallArgs(toks []ktTok, openParenIdx int) (posArgs [][]ktTok, namedArgs map[string][]ktTok, closeIdx int, ok bool) {
	namedArgs = map[string][]ktTok{}
	depth := 0
	argStart := openParenIdx + 1
	flush := func(end int) {
		seg := toks[argStart:end]
		if len(seg) == 0 {
			return
		}
		if len(seg) >= 3 && seg[0].kind == ktIdent && seg[1].kind == ktAssign {
			namedArgs[seg[0].text] = seg[2:]
			return
		}
		posArgs = append(posArgs, seg)
	}
	for k := openParenIdx; k < len(toks); k++ {
		switch toks[k].kind {
		case ktLParen:
			depth++
		case ktRParen:
			depth--
			if depth == 0 {
				flush(k)
				return posArgs, namedArgs, k, true
			}
		case ktComma:
			if depth == 1 {
				flush(k)
				argStart = k + 1
			}
		}
	}
	return nil, nil, -1, false
}

func resolveMotionArg(toks []ktTok, consts map[string]string) (string, error) {
	if len(toks) != 1 {
		return "", fmt.Errorf("不支持的动效参数表达式（token 数=%d）", len(toks))
	}
	t := toks[0]
	switch t.kind {
	case ktNumber:
		return cleanKtNumber(t.text), nil
	case ktIdent:
		v, ok := consts[t.text]
		if !ok {
			return "", fmt.Errorf("引用了未定义或非常量的动效标识 %q", t.text)
		}
		return v, nil
	default:
		return "", fmt.Errorf("不支持的动效参数 %q", t.text)
	}
}

func pickCallArg(call ktMotionCall, name string, posIdx int) ([]ktTok, bool) {
	if v, ok := call.namedArgs[name]; ok {
		return v, true
	}
	if posIdx >= 0 && posIdx < len(call.posArgs) {
		return call.posArgs[posIdx], true
	}
	return nil, false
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
	calls := map[string]ktMotionCall{}

	depth := 0
	for i := 0; i < len(body); i++ {
		switch body[i].kind {
		case ktLBrace, ktLParen:
			depth++
			continue
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || body[i].kind != ktIdent {
			continue
		}
		isConst := false
		if body[i].text == "const" && i+1 < len(body) && body[i+1].text == "val" {
			isConst = true
			i++
		}
		if body[i].text != "val" && body[i].text != "fun" {
			continue
		}
		isFun := body[i].text == "fun"
		j := i + 1
		// 跳过 fun 可选泛型参数 `<T>`。
		if isFun && j < len(body) && body[j].kind == ktOther && body[j].text == "<" {
			gDepth := 0
			for j < len(body) {
				if body[j].text == "<" {
					gDepth++
				} else if body[j].text == ">" {
					gDepth--
					if gDepth == 0 {
						j++
						break
					}
				}
				j++
			}
		}
		if j >= len(body) || body[j].kind != ktIdent {
			continue
		}
		defName := body[j].text
		defLine := body[j].line
		j++
		// 扫描至顶级 `=`（自动跳过 fun 参数列表里的默认参数 `=` 与泛型返回类型）。
		pDepth, bDepth := 0, 0
		for j < len(body) {
			tok := body[j]
			if pDepth == 0 && bDepth == 0 {
				if tok.kind == ktAssign {
					break
				}
				if isKtDeclStart(tok) {
					j = len(body)
					break
				}
			}
			switch tok.kind {
			case ktLParen:
				pDepth++
			case ktRParen:
				if pDepth > 0 {
					pDepth--
				}
			case ktLBrace:
				bDepth++
			case ktRBrace:
				if bDepth > 0 {
					bDepth--
				}
			}
			j++
		}
		if j+1 >= len(body) || body[j].kind != ktAssign {
			continue
		}
		rhs := j + 1
		if isConst {
			if body[rhs].kind == ktNumber {
				consts[defName] = cleanKtNumber(body[rhs].text)
			}
			i = rhs
			continue
		}
		if body[rhs].kind == ktIdent && rhs+1 < len(body) && body[rhs+1].kind == ktLParen {
			posArgs, namedArgs, closeIdx, ok := parseKtCallArgs(body, rhs+1)
			if ok {
				calls[defName] = ktMotionCall{
					callee:    body[rhs].text,
					posArgs:   posArgs,
					namedArgs: namedArgs,
					line:      defLine,
				}
				i = closeIdx
				continue
			}
		}
	}

	resolveFolme := func(role, defName string) (damping, response string, line int, err error) {
		c, ok := calls[defName]
		if !ok || c.callee != "folmeSpring" {
			return "", "", 0, fmt.Errorf("%s: 动效 %s 缺少有效的 %s = folmeSpring(...) 定义", rel, role, defName)
		}
		dToks, ok := pickCallArg(c, "damping", 0)
		if !ok {
			return "", "", 0, fmt.Errorf("%s:%d: %s 缺少 damping 参数", rel, c.line, defName)
		}
		rToks, ok := pickCallArg(c, "response", 1)
		if !ok {
			return "", "", 0, fmt.Errorf("%s:%d: %s 缺少 response 参数", rel, c.line, defName)
		}
		damping, err = resolveMotionArg(dToks, consts)
		if err != nil {
			return "", "", 0, fmt.Errorf("%s:%d: %s damping 解析失败: %w", rel, c.line, defName, err)
		}
		response, err = resolveMotionArg(rToks, consts)
		if err != nil {
			return "", "", 0, fmt.Errorf("%s:%d: %s response 解析失败: %w", rel, c.line, defName, err)
		}
		return damping, response, c.line, nil
	}
	resolveWindow := func(role, defName string) (damping, stiffness string, line int, err error) {
		c, ok := calls[defName]
		if !ok || c.callee != "FloatSpringSpec" {
			return "", "", 0, fmt.Errorf("%s: 动效 %s 缺少有效的 %s = FloatSpringSpec(...) 定义", rel, role, defName)
		}
		dToks, ok := pickCallArg(c, "dampingRatio", 0)
		if !ok {
			return "", "", 0, fmt.Errorf("%s:%d: %s 缺少 dampingRatio 参数", rel, c.line, defName)
		}
		sToks, ok := pickCallArg(c, "stiffness", 1)
		if !ok {
			return "", "", 0, fmt.Errorf("%s:%d: %s 缺少 stiffness 参数", rel, c.line, defName)
		}
		damping, err = resolveMotionArg(dToks, consts)
		if err != nil {
			return "", "", 0, fmt.Errorf("%s:%d: %s dampingRatio 解析失败: %w", rel, c.line, defName, err)
		}
		stiffness, err = resolveMotionArg(sToks, consts)
		if err != nil {
			return "", "", 0, fmt.Errorf("%s:%d: %s stiffness 解析失败: %w", rel, c.line, defName, err)
		}
		return damping, stiffness, c.line, nil
	}

	tweenCall, ok := calls["effectsTweenFast"]
	if !ok || tweenCall.callee != "tween" {
		return nil, 0, fmt.Errorf("%s: 缺少有效的 effectsTweenFast = tween(...) 定义", rel)
	}
	tweenToks, ok := pickCallArg(tweenCall, "durationMillis", 0)
	if !ok {
		return nil, 0, fmt.Errorf("%s:%d: effectsTweenFast 缺少 durationMillis 参数", rel, tweenCall.line)
	}
	tweenStr, err := resolveMotionArg(tweenToks, consts)
	if err != nil {
		return nil, 0, fmt.Errorf("%s:%d: effectsTweenFast 时长解析失败: %w", rel, tweenCall.line, err)
	}
	tweenMs, err := strconv.Atoi(tweenStr)
	if err != nil || tweenMs <= 0 {
		return nil, 0, fmt.Errorf("%s:%d: effectsTweenFast 时长非正整数 (%q)", rel, tweenCall.line, tweenStr)
	}

	specs := []struct {
		name    string
		defName string
		kind    string
		timing  string
		tweenMs int
		durNote string
	}{
		{"effects-fast", "EffectsFast", "folme", "cubic-bezier(0.4, 0, 0.2, 1)", tweenMs, ""},
		{"effects-standard", "EffectsStandard", "folme", "cubic-bezier(0.4, 0, 0.2, 1)", 0, ""},
		{"spatial-snappy", "SpatialSnappy", "folme", "cubic-bezier(0.2, 0, 0, 1)", 0, ""},
		{"spatial-standard", "SpatialStandard", "folme", "cubic-bezier(0.2, 0, 0, 1)", 0, ""},
		{"spatial-standard-exit", "spatialStandardExit", "folme", "cubic-bezier(0.3, 0, 1, 1)", 0, ""},
		{"press-enter", "PressEnter", "folme", "cubic-bezier(0.2, 0, 0, 1)", 0, ""},
		{"press-exit", "PressExit", "folme", "cubic-bezier(0.2, 0, 0, 1)", 0, ""},
		{"window-land", "WindowLandSpring", "window", "cubic-bezier(0.2, 0, 0, 1)", 0, "320ms"},
		{"window-ime", "WindowImeSpring", "window", "cubic-bezier(0.2, 0, 0, 1)", 0, "200ms"},
	}
	springs := make([]MotionSpring, 0, len(specs))
	for _, sp := range specs {
		if sp.kind == "folme" {
			d, r, ln, err := resolveFolme(sp.name, sp.defName)
			if err != nil {
				return nil, 0, err
			}
			springs = append(springs, MotionSpring{
				Name:       sp.name,
				Kind:       "folme",
				Damping:    d,
				Response:   r,
				TweenMs:    sp.tweenMs,
				TimingFunc: sp.timing,
				File:       rel,
				Line:       ln,
			})
		} else {
			d, st, ln, err := resolveWindow(sp.name, sp.defName)
			if err != nil {
				return nil, 0, err
			}
			springs = append(springs, MotionSpring{
				Name:         sp.name,
				Kind:         "window",
				Damping:      d,
				Stiffness:    st,
				TimingFunc:   sp.timing,
				DurationNote: sp.durNote,
				File:         rel,
				Line:         ln,
			})
		}
	}
	return springs, tweenMs, nil
}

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

func parseKtArgbHex(lit string) (string, error) {
	if !strings.HasPrefix(lit, "0x") && !strings.HasPrefix(lit, "0X") {
		return "", fmt.Errorf("非 0x 十六进制字面量 %q", lit)
	}
	h := lit[2:]
	if len(h) != 8 {
		return "", fmt.Errorf("Color 字面量必须为 8 位 ARGB 十六进制 (%q)", lit)
	}
	for i := 0; i < len(h); i++ {
		if !isHexByte(h[i]) {
			return "", fmt.Errorf("Color 字面量含非法十六进制字符 (%q)", lit)
		}
	}
	return argbHexToCSS(lit), nil
}

func extractKtPrivateColors(toks []ktTok) map[string]string {
	priv := map[string]string{}
	depth := 0
	for i := 0; i < len(toks); i++ {
		switch toks[i].kind {
		case ktLBrace, ktLParen:
			depth++
			continue
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || toks[i].kind != ktIdent || toks[i].text != "private" {
			continue
		}
		if i+2 >= len(toks) || toks[i+1].text != "val" || toks[i+2].kind != ktIdent {
			continue
		}
		name := toks[i+2].text
		j := i + 3
		if j < len(toks) && toks[j].kind == ktColon {
			j++
			for j < len(toks) && toks[j].kind != ktAssign && !isKtDeclStart(toks[j]) {
				j++
			}
		}
		if j+4 < len(toks) && toks[j].kind == ktAssign &&
			toks[j+1].text == "Color" && toks[j+2].kind == ktLParen &&
			toks[j+3].kind == ktNumber && toks[j+4].kind == ktRParen {
			if css, err := parseKtArgbHex(toks[j+3].text); err == nil {
				priv[name] = css
			}
			i = j + 4
		}
	}
	return priv
}

type ktColorProp struct {
	expr []ktTok
	line int
}

func extractKtColorsProps(toks []ktTok) map[string]ktColorProp {
	props := map[string]ktColorProp{}
	depth := 0
	for i := 0; i < len(toks); i++ {
		switch toks[i].kind {
		case ktLBrace, ktLParen:
			depth++
			continue
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || toks[i].kind != ktIdent || toks[i].text != "val" {
			continue
		}
		// 匹配 `val Colors.<name>: Color get() = <expr>`
		if i+10 >= len(toks) ||
			toks[i+1].text != "Colors" || toks[i+2].kind != ktDot || toks[i+3].kind != ktIdent ||
			toks[i+4].kind != ktColon || toks[i+5].text != "Color" ||
			toks[i+6].text != "get" || toks[i+7].kind != ktLParen || toks[i+8].kind != ktRParen ||
			toks[i+9].kind != ktAssign {
			continue
		}
		propKey := kebab(toks[i+3].text)
		propLine := toks[i+3].line
		rhsStart := i + 10
		rhsEnd := rhsStart
		rDepth := 0
		for rhsEnd < len(toks) {
			tok := toks[rhsEnd]
			if rDepth == 0 && isKtDeclStart(tok) {
				break
			}
			switch tok.kind {
			case ktLBrace, ktLParen:
				rDepth++
			case ktRBrace, ktRParen:
				if rDepth > 0 {
					rDepth--
				}
			}
			rhsEnd++
		}
		props[propKey] = ktColorProp{expr: toks[rhsStart:rhsEnd], line: propLine}
		i = rhsEnd - 1
	}
	return props
}

type ktWhenBranch struct {
	expr []ktTok
	line int
}

func extractStatusWhenBranches(toks []ktTok, funcName string) (map[string]ktWhenBranch, int, error) {
	// 查找顶级 `fun <funcName>(tone: StatusTone, colors: Colors): Color = when (tone) { ... }`
	depth := 0
	var whenBody []ktTok
	fnLine := 0
	for i := 0; i+1 < len(toks); i++ {
		switch toks[i].kind {
		case ktLBrace, ktLParen:
			depth++
			continue
		case ktRBrace, ktRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 || toks[i].text != "fun" || toks[i+1].text != funcName {
			continue
		}
		fnLine = toks[i+1].line
		j := i + 2
		pDepth := 0
		for j < len(toks) {
			if toks[j].kind == ktLParen {
				pDepth++
			} else if toks[j].kind == ktRParen {
				pDepth--
			} else if pDepth == 0 && toks[j].kind == ktAssign {
				break
			} else if pDepth == 0 && isKtDeclStart(toks[j]) {
				j = len(toks)
				break
			}
			j++
		}
		if j+5 < len(toks) && toks[j].kind == ktAssign && toks[j+1].text == "when" && toks[j+2].kind == ktLParen {
			for k := j + 3; k < len(toks); k++ {
				if toks[k].kind == ktLBrace {
					whenBody = matchBraceBody(toks, k)
					break
				}
			}
			if whenBody != nil {
				break
			}
		}
	}
	if whenBody == nil {
		return nil, 0, fmt.Errorf("未找到 %s 的 when 分支", funcName)
	}

	// 找到所有顶级 `->` 并回溯条件边界以精确切分每个分支。
	type arrowInfo struct {
		condStart int
		arrowIdx  int
		tones     []string
	}
	var arrows []arrowInfo
	wDepth := 0
	for i := 0; i+1 < len(whenBody); i++ {
		switch whenBody[i].kind {
		case ktLBrace, ktLParen:
			wDepth++
			continue
		case ktRBrace, ktRParen:
			if wDepth > 0 {
				wDepth--
			}
			continue
		}
		if wDepth != 0 || whenBody[i].kind != ktOther || whenBody[i].text != "-" ||
			whenBody[i+1].kind != ktOther || whenBody[i+1].text != ">" {
			continue
		}
		// 回溯解析逗号分隔的 `StatusTone.<Name>` 或 `else`。
		condEnd := i
		pos := condEnd
		var tones []string
		for pos > 0 {
			if pos >= 1 && whenBody[pos-1].text == "else" {
				pos--
				tones = append(tones, "else")
				break
			}
			if pos >= 3 && whenBody[pos-3].text == "StatusTone" &&
				whenBody[pos-2].kind == ktDot && whenBody[pos-1].kind == ktIdent {
				tones = append(tones, whenBody[pos-1].text)
				pos -= 3
				if pos > 0 && whenBody[pos-1].kind == ktComma {
					pos--
					continue
				}
				break
			}
			break
		}
		if len(tones) == 0 {
			return nil, 0, fmt.Errorf("%s:%d: 无法识别的 when 条件", funcName, whenBody[i].line)
		}
		arrows = append(arrows, arrowInfo{condStart: pos, arrowIdx: i, tones: tones})
		i++
	}

	branches := map[string]ktWhenBranch{}
	for idx, ar := range arrows {
		rhsStart := ar.arrowIdx + 2
		rhsEnd := len(whenBody)
		if idx+1 < len(arrows) {
			rhsEnd = arrows[idx+1].condStart
		}
		expr := whenBody[rhsStart:rhsEnd]
		ln := whenBody[ar.arrowIdx].line
		for _, tone := range ar.tones {
			branches[tone] = ktWhenBranch{expr: expr, line: ln}
		}
	}
	return branches, fnLine, nil
}

type ktColorEnv struct {
	priv              map[string]string
	colorsSuccess     *ColorPair
	statusTextSuccess *ColorPair
}

func evalKtColorPair(toks []ktTok, env ktColorEnv) (light, dark string, err error) {
	if len(toks) >= 5 && toks[0].text == "if" && toks[1].kind == ktLParen {
		// 支持 `if (isDark) A else B` 与 `if (colors.isDark) A else B`。
		pDepth := 0
		closeParen := -1
		for i := 1; i < len(toks); i++ {
			if toks[i].kind == ktLParen {
				pDepth++
			} else if toks[i].kind == ktRParen {
				pDepth--
				if pDepth == 0 {
					closeParen = i
					break
				}
			}
		}
		if closeParen > 2 {
			cond := toks[2:closeParen]
			isDarkCond := (len(cond) == 1 && cond[0].text == "isDark") ||
				(len(cond) == 3 && cond[0].text == "colors" && cond[1].kind == ktDot && cond[2].text == "isDark")
			if isDarkCond {
				elseIdx := -1
				eDepth := 0
				for i := closeParen + 1; i < len(toks); i++ {
					switch toks[i].kind {
					case ktLParen, ktLBrace:
						eDepth++
					case ktRParen, ktRBrace:
						if eDepth > 0 {
							eDepth--
						}
					default:
						if eDepth == 0 && toks[i].text == "else" {
							elseIdx = i
						}
					}
					if elseIdx >= 0 {
						break
					}
				}
				if elseIdx <= closeParen+1 || elseIdx+1 >= len(toks) {
					return "", "", fmt.Errorf("if (isDark) 缺少完整的 then/else 分支")
				}
				dark, err = evalKtColorAtom(toks[closeParen+1:elseIdx], true, env)
				if err != nil {
					return "", "", err
				}
				light, err = evalKtColorAtom(toks[elseIdx+1:], false, env)
				if err != nil {
					return "", "", err
				}
				return light, dark, nil
			}
		}
	}
	light, err = evalKtColorAtom(toks, false, env)
	if err != nil {
		return "", "", err
	}
	dark, err = evalKtColorAtom(toks, true, env)
	if err != nil {
		return "", "", err
	}
	return light, dark, nil
}

func evalKtColorAtom(toks []ktTok, dark bool, env ktColorEnv) (string, error) {
	switch {
	case len(toks) == 3 && toks[0].text == "Color" && toks[1].kind == ktDot && toks[2].text == "Black":
		return "#000000", nil
	case len(toks) == 3 && toks[0].text == "Color" && toks[1].kind == ktDot && toks[2].text == "White":
		return "#FFFFFF", nil
	case len(toks) == 4 && toks[0].text == "Color" && toks[1].kind == ktLParen && toks[2].kind == ktNumber && toks[3].kind == ktRParen:
		return parseKtArgbHex(toks[2].text)
	case len(toks) == 3 && toks[0].text == "colors" && toks[1].kind == ktDot && toks[2].text == "success":
		if env.colorsSuccess == nil {
			return "", fmt.Errorf("colors.success 尚未解析")
		}
		if dark {
			return env.colorsSuccess.Dark, nil
		}
		return env.colorsSuccess.Light, nil
	case len(toks) == 8 && toks[0].text == "statusTextColor" && toks[1].kind == ktLParen &&
		toks[2].text == "StatusTone" && toks[3].kind == ktDot && toks[4].text == "Success" &&
		toks[5].kind == ktComma && toks[6].text == "this" && toks[7].kind == ktRParen:
		if env.statusTextSuccess == nil {
			return "", fmt.Errorf("statusTextColor(StatusTone.Success, this) 尚未解析")
		}
		if dark {
			return env.statusTextSuccess.Dark, nil
		}
		return env.statusTextSuccess.Light, nil
	case len(toks) == 1 && toks[0].kind == ktIdent:
		hex, ok := env.priv[toks[0].text]
		if !ok {
			return "", fmt.Errorf("未知颜色引用 %q", toks[0].text)
		}
		return hex, nil
	default:
		return "", fmt.Errorf("不支持的颜色表达式（token 数=%d）", len(toks))
	}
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
	cToks := lexKt(string(cRaw))
	sToks := lexKt(string(sRaw))

	priv := extractKtPrivateColors(cToks)
	statusPriv := extractKtPrivateColors(sToks)
	props := extractKtColorsProps(cToks)

	found := map[string]ColorPair{}
	// 先解析 colors.success，供 StatusTone.kt 的 statusTextColor(StatusTone.Success, ...) 引用。
	if succProp, ok := props["success"]; ok {
		l, d, err := evalKtColorPair(succProp.expr, ktColorEnv{priv: priv})
		if err != nil {
			return nil, fmt.Errorf("%s:%d: success 颜色求值失败: %w", colorsRel, succProp.line, err)
		}
		found["success"] = ColorPair{Name: "success", Light: l, Dark: d, Source: "zeta", File: colorsRel, Line: succProp.line}
	} else {
		return nil, fmt.Errorf("%s: 缺少必需的 Colors.success 定义", colorsRel)
	}
	succPair := found["success"]

	scBranches, _, err := extractStatusWhenBranches(sToks, "statusColor")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", statusRel, err)
	}
	stBranches, _, err := extractStatusWhenBranches(sToks, "statusTextColor")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", statusRel, err)
	}
	statusEnv := ktColorEnv{priv: statusPriv, colorsSuccess: &succPair}

	evalStatusBranch := func(fnName string, branches map[string]ktWhenBranch, tone, outKey string) error {
		br, ok := branches[tone]
		if !ok {
			return fmt.Errorf("%s: %s 缺少 StatusTone.%s 分支", statusRel, fnName, tone)
		}
		l, d, err := evalKtColorPair(br.expr, statusEnv)
		if err != nil {
			return fmt.Errorf("%s:%d: %s(StatusTone.%s) 求值失败: %w", statusRel, br.line, fnName, tone, err)
		}
		found[outKey] = ColorPair{Name: outKey, Light: l, Dark: d, Source: "zeta", File: statusRel, Line: br.line}
		return nil
	}
	if err := evalStatusBranch("statusColor", scBranches, "Warning", "warning"); err != nil {
		return nil, err
	}
	if err := evalStatusBranch("statusTextColor", stBranches, "Warning", "warning-text"); err != nil {
		return nil, err
	}
	if err := evalStatusBranch("statusTextColor", stBranches, "Success", "success-text"); err != nil {
		return nil, err
	}
	succTextPair := found["success-text"]

	// 校验其余属于 requiredAndroidColorOrder 的 Colors.* 扩展属性，遇到不支持表达式即显式报错。
	colorEnv := ktColorEnv{priv: priv, statusTextSuccess: &succTextPair}
	for _, key := range requiredAndroidColorOrder {
		if _, done := found[key]; done {
			continue
		}
		prop, ok := props[key]
		if !ok {
			return nil, fmt.Errorf("%s / %s: 缺少必需的 Android 语义色令牌 %q", colorsRel, statusRel, key)
		}
		l, d, err := evalKtColorPair(prop.expr, colorEnv)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: 语义色 %q 求值失败: %w", colorsRel, prop.line, key, err)
		}
		found[key] = ColorPair{Name: key, Light: l, Dark: d, Source: "zeta", File: colorsRel, Line: prop.line}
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
