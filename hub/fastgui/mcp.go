package fastgui

import (
	"strings"
	"time"
)

// DefaultGUITools is the lean 13-tool GUI-only schema (~8KB) avoiding multi-tool schema bloat.
var DefaultGUITools = map[string]bool{
	"run_steps":    true,
	"screen":       true,
	"open_app":     true,
	"find_apps":    true,
	"tap":          true,
	"long_press":   true,
	"swipe":        true,
	"scroll":       true,
	"type_text":    true,
	"press_key":    true,
	"wait":         true,
	"show_to_user": true,
	"release_gui":  true,
}

// GUIEngagingTools are MCP tools that may acquire display/overlay/virtual-screen state
// requiring a release_gui call before exit.
var GUIEngagingTools = map[string]bool{
	"run_steps":     true,
	"screen":        true,
	"open_app":      true,
	"tap":           true,
	"long_press":    true,
	"swipe":         true,
	"scroll":        true,
	"type_text":     true,
	"press_key":     true,
	"wait":          true,
	"show_to_user":  true,
	"screen_record": true,
}

var imageEdgeTools = map[string]bool{
	"run_steps":    true,
	"screen":       true,
	"open_app":     true,
	"tap":          true,
	"long_press":   true,
	"swipe":        true,
	"scroll":       true,
	"type_text":    true,
	"press_key":    true,
	"wait":         true,
	"show_to_user": true,
}

// FilterTools selects tools exposed to the model:
// - allowAll=true exposes all discovered tools;
// - non-empty allowList exposes listed tools and auto-retains release_gui if any GUI-engaging tool is included;
// - otherwise exposes the lean 13-tool DefaultGUITools set.
func FilterTools(all []ToolDef, allowAll bool, allowList []string) []ToolDef {
	if allowAll {
		out := make([]ToolDef, len(all))
		copy(out, all)
		return out
	}

	var allowed map[string]bool
	needRelease := false
	if len(allowList) > 0 {
		allowed = make(map[string]bool, len(allowList)+1)
		for _, name := range allowList {
			allowed[name] = true
			if GUIEngagingTools[name] {
				needRelease = true
			}
		}
		if needRelease {
			allowed["release_gui"] = true
		}
	} else {
		allowed = DefaultGUITools
	}

	out := make([]ToolDef, 0, len(allowed))
	for _, td := range all {
		if allowed[td.Name] {
			out = append(out, td)
		}
	}
	return out
}

// ToOpenAITools converts MCP ToolDefs into OpenAI function tool definitions.
func ToOpenAITools(tools []ToolDef) []OpenAITool {
	out := make([]OpenAITool, 0, len(tools))
	for _, td := range tools {
		params := td.InputSchema
		if len(params) == 0 {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, OpenAITool{
			Type: "function",
			Function: OpenAIToolFunction{
				Name:        td.Name,
				Description: td.Description,
				Parameters:  params,
			},
		})
	}
	return out
}

// EnforceMaxImageEdge returns a shallow-copied argument map with image_max_edge bounded to maxEdge
// on visual tools without mutating the caller's map.
func EnforceMaxImageEdge(toolName string, args map[string]any, maxEdge int) map[string]any {
	out := deepCopyMap(args)
	if maxEdge <= 0 || !imageEdgeTools[toolName] {
		return out
	}
	cur, ok := asInt(out["image_max_edge"])
	if !ok || cur <= 0 || cur > maxEdge {
		out["image_max_edge"] = maxEdge
	}
	return out
}

// ComputeToolTimeout calculates a per-call timeout that dynamically accommodates explicit wait durations.
func ComputeToolTimeout(toolName string, args map[string]any, baseTimeout, maxTimeout time.Duration) time.Duration {
	if baseTimeout <= 0 {
		baseTimeout = DefaultToolTimeout
	}
	if maxTimeout < baseTimeout {
		maxTimeout = baseTimeout
	}
	if toolName == "wait" {
		durMs := 0
		for _, key := range []string{"duration_ms", "timeout_ms", "ms"} {
			if v, ok := asInt(args[key]); ok && v > durMs {
				durMs = v
			}
		}
		if durMs > 0 {
			needed := time.Duration(durMs)*time.Millisecond + 10*time.Second
			if needed > baseTimeout {
				if needed > maxTimeout {
					return maxTimeout
				}
				return needed
			}
		}
		return baseTimeout
	}
	if toolName == "run_steps" {
		if rawSteps, ok := args["steps"].([]any); ok {
			totalWaitMs := 0
			for _, item := range rawSteps {
				step, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if stepOp(step) == "wait" {
					ms := 300
					if v, ok := asInt(step["duration_ms"]); ok && v > 0 {
						ms = v
					} else if v, ok := asInt(step["ms"]); ok && v > 0 {
						ms = v
					}
					if ms > 3000 {
						ms = 3000
					}
					totalWaitMs += ms
				}
			}
			if totalWaitMs > 0 {
				needed := time.Duration(totalWaitMs)*time.Millisecond + 15*time.Second
				if needed > baseTimeout {
					if needed > maxTimeout {
						return maxTimeout
					}
					return needed
				}
			}
		}
	}
	return baseTimeout
}

func deepCopyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = deepCopyValue(v)
	}
	return out
}

func deepCopyValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		return deepCopyMap(tv)
	case []any:
		cp := make([]any, len(tv))
		for i := range tv {
			cp[i] = deepCopyValue(tv[i])
		}
		return cp
	default:
		return v
	}
}

func stepOp(step map[string]any) string {
	for _, key := range []string{"op", "action"} {
		if raw, ok := step[key].(string); ok {
			if norm := strings.ToLower(strings.TrimSpace(raw)); norm != "" {
				return norm
			}
		}
	}
	return ""
}

func asInt(v any) (int, bool) {
	switch tv := v.(type) {
	case int:
		return tv, true
	case int64:
		return int(tv), true
	case float64:
		return int(tv), true
	default:
		return 0, false
	}
}
