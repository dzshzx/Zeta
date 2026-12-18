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

// HasAgyElementToken 报告模型字符串 s（按空白、连字符、下划线、斜杠与括号切分后的独立词元）是否命中已知 Antigravity 元素名。
func HasAgyElementToken(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return false
	}
	for _, tok := range strings.FieldsFunc(s, isModelTokenSep) {
		if _, ok := agyElements[tok]; ok {
			return true
		}
	}
	return false
}

func isModelTokenSep(r rune) bool {
	return r == '-' || r == '_' || r == ' ' || r == '\t' || r == '(' || r == ')' || r == '[' || r == ']' || r == '/'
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
	return inner, inner != ""
}

// OrchestratorPresetElement 解析 Orchestrator 模型 ID 或原生展示名对应的 Antigravity 元素。
// 优先按 displayName 中 "Orchestrator (<Element>)" 的括号内预设识别，其次按 ID 解析（"gemini-pro-orchestrator" 默认对应 Carbon）。
func OrchestratorPresetElement(id, displayName string) (AgyElement, bool) {
	if inner, ok := orchestratorParenInner(strings.TrimSpace(displayName)); ok {
		if el, found := LookupAgyElement(inner); found {
			return el, true
		}
	}
	norm := strings.ToLower(strings.TrimSpace(id))
	if inner, ok := orchestratorParenInner(norm); ok {
		return LookupAgyElement(inner)
	}
	if rest, ok := strings.CutPrefix(norm, "gemini-pro-orchestrator"); ok {
		if rest == "" {
			// Antigravity 的 Orchestrator (Carbon) 模型 ID 不带 -carbon 后缀。
			return agyElements["carbon"], true
		}
		if el, cut := strings.CutPrefix(rest, "-"); cut {
			return LookupAgyElement(el)
		}
		return AgyElement{}, false
	}
	if el, ok := strings.CutPrefix(norm, "orchestrator-"); ok {
		return LookupAgyElement(el)
	}
	return AgyElement{}, false
}

// NormalizeOrchestratorModel 将 Orchestrator 原生展示名或短别名（如 "Orchestrator (Carbon)"、"orchestrator-neon"）
// 归一为标准模型 ID（"gemini-pro-orchestrator" 或 "gemini-pro-orchestrator-<element>"）；非已知 Orchestrator 预设返回 false。
func NormalizeOrchestratorModel(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	norm := strings.ToLower(trimmed)
	if !strings.HasPrefix(norm, "orchestrator") && !strings.HasPrefix(norm, "gemini-pro-orchestrator") {
		return "", false
	}
	el, ok := OrchestratorPresetElement(trimmed, "")
	if !ok {
		return "", false
	}
	if el.Key == "carbon" {
		return "gemini-pro-orchestrator", true
	}
	return "gemini-pro-orchestrator-" + el.Key, true
}
