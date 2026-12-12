package prompt

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/locales"
)

type suggestion struct {
	Type        string        `json:"type"`
	Rules       objects[rule] `json:"rules"`       // addRules
	Behavior    string        `json:"behavior"`    // addRules
	Directories []scalar      `json:"directories"` // addDirectories
	Mode        string        `json:"mode"`        // setMode
	Destination string        `json:"destination"` // 规则记在哪
}

type rule struct {
	ToolName    *string `json:"toolName"`
	RuleContent *string `json:"ruleContent"`
}

func describeSuggestions(list []json.RawMessage) []locales.Msg {
	var lines []locales.Msg
	for _, raw := range list {
		var s suggestion
		if isObject(raw) && decode(raw, &s) {
			lines = append(lines, s.describe()...)
		}
	}
	return lines
}

func (s *suggestion) describe() []locales.Msg {
	switch s.Type {
	case "addRules":
		var lines []locales.Msg
		for _, r := range s.Rules {
			if r.ToolName == nil {
				continue
			}
			lines = append(lines, locales.M("suggestRule", "behavior", s.Behavior, "target", formatRuleTarget(r), "where", s.Destination))
		}
		return lines
	case "replaceRules":
		var lines []locales.Msg
		for _, r := range s.Rules {
			if r.ToolName != nil {
				lines = append(lines, locales.M("suggestReplaceRule", "behavior", s.Behavior, "target", formatRuleTarget(r), "where", s.Destination))
			}
		}
		if len(lines) == 0 {
			return []locales.Msg{locales.M("suggestReplaceRules", "where", s.Destination)}
		}
		return lines
	case "removeRules":
		var lines []locales.Msg
		for _, r := range s.Rules {
			if r.ToolName != nil {
				lines = append(lines, locales.M("suggestRemoveRule", "target", formatRuleTarget(r), "where", s.Destination))
			}
		}
		if len(lines) == 0 {
			return []locales.Msg{locales.M("suggestRemoveRules", "where", s.Destination)}
		}
		return lines
	case "addDirectories":
		var lines []locales.Msg
		for _, dir := range texts(s.Directories) {
			lines = append(lines, locales.M("suggestDirectory", "dir", dir, "where", s.Destination))
		}
		return lines
	case "removeDirectories":
		var lines []locales.Msg
		for _, dir := range texts(s.Directories) {
			lines = append(lines, locales.M("suggestRemoveDirectory", "dir", dir, "where", s.Destination))
		}
		return lines
	case "setMode":
		return []locales.Msg{locales.M("suggestMode", "mode", s.Mode)}
	default:
		return []locales.Msg{locales.M("suggestOther", "type", s.Type)}
	}
}

func formatRuleTarget(r rule) string {
	target := *r.ToolName
	if r.RuleContent != nil {
		target += "(" + *r.RuleContent + ")"
	}
	return target
}
