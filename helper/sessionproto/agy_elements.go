package sessionproto

import "strings"

// AgyElement 描述 Antigravity 的元素系列模型（键名、规范展示名与化学符号）。
type AgyElement struct {
	Key    string
	Name   string
	Symbol string
}

// agyElements 是 Antigravity 元素系列模型的唯一定义来源，供模型图标、展示名精简与用量归属共用。
var agyElements = map[string]AgyElement{
	"neon":     {Key: "neon", Name: "Neon", Symbol: "Ne"},
	"helium":   {Key: "helium", Name: "Helium", Symbol: "He"},
	"hydrogen": {Key: "hydrogen", Name: "Hydrogen", Symbol: "H"},
	"carbon":   {Key: "carbon", Name: "Carbon", Symbol: "C"},
	"argon":    {Key: "argon", Name: "Argon", Symbol: "Ar"},
}

// LookupAgyElement 按元素名（大小写不敏感）返回 Antigravity 元素元数据。
func LookupAgyElement(name string) (AgyElement, bool) {
	el, ok := agyElements[strings.ToLower(strings.TrimSpace(name))]
	return el, ok
}

// AgyElements 返回全部已注册 Antigravity 元素元数据的副本。
func AgyElements() []AgyElement {
	out := make([]AgyElement, 0, len(agyElements))
	for _, el := range agyElements {
		out = append(out, el)
	}
	return out
}

// ParseGeminiElement 解析 Gemini 元素模型 ID（支持 gemini-<element>、gemini-<ver>-<element> 与可选 -tiered 后缀，大小写不敏感）。
// version 返回解析出的版本号段（无版本号时为空串）；版本号须由数字与非首尾、非连续小数点组成（如 4、4.1）；非元素模型（如 gemini-3.8-flash、gemini-4-pro）返回 false。
func ParseGeminiElement(id string) (el AgyElement, version string, tiered, ok bool) {
	s := strings.ToLower(strings.TrimSpace(id))
	rest, cut := strings.CutPrefix(s, "gemini-")
	if !cut || rest == "" {
		return AgyElement{}, "", false, false
	}
	if base, cutTier := strings.CutSuffix(rest, "-tiered"); cutTier {
		tiered = true
		rest = base
	}
	if found, exists := agyElements[rest]; exists {
		return found, "", tiered, true
	}
	ver, tail, hasDash := strings.Cut(rest, "-")
	if !hasDash || !isGeminiVersionSegment(ver) {
		return AgyElement{}, "", false, false
	}
	found, exists := agyElements[tail]
	if !exists {
		return AgyElement{}, "", false, false
	}
	return found, ver, tiered, true
}

func isGeminiVersionSegment(s string) bool {
	if s == "" || s[0] == '.' || s[len(s)-1] == '.' {
		return false
	}
	prevDot := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			if prevDot {
				return false
			}
			prevDot = true
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		prevDot = false
	}
	return true
}

// HasAgyElementToken 报告模型字符串 s（按空白、连字符、下划线、斜杠、点号、冒号与括号切分后的独立词元）是否命中已知 Antigravity 元素名。
func HasAgyElementToken(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for i := 0; i < len(lower); {
		for i < len(lower) && isModelTokenSepByte(lower[i]) {
			i++
		}
		start := i
		for i < len(lower) && !isModelTokenSepByte(lower[i]) {
			i++
		}
		if start < i {
			if _, ok := agyElements[lower[start:i]]; ok {
				return true
			}
		}
	}
	return false
}

func isModelTokenSepByte(b byte) bool {
	return b == '-' || b == '_' || b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' ||
		b == '(' || b == ')' || b == '[' || b == ']' || b == '/' || b == '.' || b == ':'
}

// OrchestratorPresetLabel 从 "Orchestrator (Neon)" 中提取子菜单短名 "Neon"；不匹配时回退显示名或 ID。
func OrchestratorPresetLabel(displayName, id string) string {
	name := strings.TrimSpace(displayName)
	if inner, ok := orchestratorParenInner(name); ok {
		return inner
	}
	if name != "" {
		return name
	}
	return strings.TrimSpace(id)
}

func orchestratorParenInner(name string) (string, bool) {
	const prefix = "orchestrator ("
	if len(name) <= len(prefix)+1 || !strings.HasSuffix(name, ")") {
		return "", false
	}
	if !strings.EqualFold(name[:len(prefix)], prefix) {
		return "", false
	}
	inner := strings.TrimSpace(name[len(prefix) : len(name)-1])
	return inner, inner != "" && !strings.ContainsAny(inner, "()")
}

// OrchestratorPresetElement 解析 Orchestrator 模型 ID 或原生展示名对应的 Antigravity 元素。
// 优先按 displayName 中 "Orchestrator (<Element>)" 的括号内预设识别，其次按 ID 解析（"gemini-pro-orchestrator" 默认对应 Carbon）。
func OrchestratorPresetElement(id, displayName string) (AgyElement, bool) {
	return orchestratorPresetElementNorm(strings.ToLower(strings.TrimSpace(id)), displayName)
}

func orchestratorPresetElementNorm(norm, displayName string) (AgyElement, bool) {
	if displayName != "" {
		if inner, ok := orchestratorParenInner(strings.TrimSpace(displayName)); ok {
			return LookupAgyElement(inner)
		}
	}
	if inner, ok := orchestratorParenInner(norm); ok {
		el, found := agyElements[inner]
		return el, found
	}
	if norm == orchestratorModelPrefix {
		// Antigravity 的 Orchestrator (Carbon) 模型 ID 不带 -carbon 后缀。
		return agyElements["carbon"], true
	}
	if el, ok := strings.CutPrefix(norm, orchestratorModelPrefix+"-"); ok {
		foundEl, found := agyElements[strings.TrimSpace(el)]
		return foundEl, found
	}
	if el, ok := strings.CutPrefix(norm, "orchestrator-"); ok {
		foundEl, found := agyElements[strings.TrimSpace(el)]
		return foundEl, found
	}
	return AgyElement{}, false
}

// NormalizeOrchestratorModel 将 Orchestrator 原生展示名或短别名（如 "Orchestrator (Carbon)"、"orchestrator-neon"）
// 归一为标准模型 ID（"gemini-pro-orchestrator" 或 "gemini-pro-orchestrator-<element>"）；非已知 Orchestrator 预设返回 false。
func NormalizeOrchestratorModel(raw string) (string, bool) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if !strings.HasPrefix(norm, "orchestrator") && !strings.HasPrefix(norm, orchestratorModelPrefix) {
		return "", false
	}
	el, ok := orchestratorPresetElementNorm(norm, "")
	if !ok {
		return "", false
	}
	if el.Key == "carbon" {
		return orchestratorModelPrefix, true
	}
	return orchestratorModelPrefix + "-" + el.Key, true
}
