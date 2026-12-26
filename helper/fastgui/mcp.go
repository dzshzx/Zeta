package fastgui

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var coreGUITools = map[string]bool{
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

func extendToolSet(base map[string]bool, extras ...string) map[string]bool {
	out := maps.Clone(base)
	for _, name := range extras {
		out[name] = true
	}
	return out
}

// DefaultGUITools is the lean 13-tool GUI-only schema (~8KB) avoiding multi-tool schema bloat.
var DefaultGUITools = extendToolSet(coreGUITools, "find_apps", "release_gui")

// GUIEngagingTools are MCP tools that may acquire display/overlay/virtual-screen state
// requiring a release_gui call before exit.
var GUIEngagingTools = extendToolSet(coreGUITools, "screen_record")

var imageEdgeTools = coreGUITools

const recursiveToolName = "run_gui_task"

// FilterOptions controls which MCP tools are exposed to the vision model.
// run_gui_task is ALWAYS hard-excluded to prevent recursive invocation.
type FilterOptions struct {
	AllowAll             bool
	AllowTools           []string
	ExtraTools           []string
	SkipReleaseOnSuccess bool
}

// FilterTools selects tools exposed to the model:
// - allowAll=true exposes all discovered tools except run_gui_task;
// - non-empty allowList exposes listed tools (plus any extraTools) and auto-retains release_gui if any GUI-engaging tool is included;
// - otherwise exposes the lean 13-tool DefaultGUITools set unioned with extraTools.
// run_gui_task is always hard-excluded.
func FilterTools(all []ToolDef, allowAll bool, allowList []string, extraTools ...string) []ToolDef {
	return FilterToolsWithOptions(all, FilterOptions{
		AllowAll:   allowAll,
		AllowTools: allowList,
		ExtraTools: extraTools,
	})
}

// FilterToolsWithOptions selects tools exposed to the model according to opts.
// run_gui_task is always hard-excluded; release_gui is excluded when SkipReleaseOnSuccess is true.
func FilterToolsWithOptions(all []ToolDef, opts FilterOptions) []ToolDef {
	if opts.AllowAll {
		out := make([]ToolDef, 0, len(all))
		for _, td := range all {
			if td.Name == recursiveToolName {
				continue
			}
			if opts.SkipReleaseOnSuccess && td.Name == "release_gui" {
				continue
			}
			out = append(out, td)
		}
		return out
	}

	var allowed map[string]bool
	if len(opts.AllowTools) > 0 {
		allowed = make(map[string]bool, len(opts.AllowTools)+len(opts.ExtraTools)+1)
		needRelease := false
		for _, raw := range opts.AllowTools {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			allowed[name] = true
			if GUIEngagingTools[name] {
				needRelease = true
			}
		}
		for _, raw := range opts.ExtraTools {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			allowed[name] = true
			if GUIEngagingTools[name] {
				needRelease = true
			}
		}
		if needRelease && !opts.SkipReleaseOnSuccess {
			allowed["release_gui"] = true
		}
	} else {
		allowed = maps.Clone(DefaultGUITools)
		for _, raw := range opts.ExtraTools {
			name := strings.TrimSpace(raw)
			if name != "" {
				allowed[name] = true
			}
		}
	}

	delete(allowed, recursiveToolName)
	if opts.SkipReleaseOnSuccess {
		delete(allowed, "release_gui")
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
	out := make(map[string]any, len(args)+1)
	for k, v := range args {
		out[k] = v
	}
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
		if maxTimeout <= 10*time.Second {
			return baseTimeout
		}
		maxWaitMs := int64((maxTimeout - 10*time.Second) / time.Millisecond)
		var durMs int64
		for _, key := range []string{"duration_ms", "timeout_ms", "ms"} {
			if v, ok := asInt64Clamped(args[key], maxWaitMs); ok && v > durMs {
				durMs = v
			}
		}
		if durMs > 0 {
			if durMs >= maxWaitMs {
				return maxTimeout
			}
			needed := time.Duration(durMs)*time.Millisecond + 10*time.Second
			if needed > baseTimeout {
				return needed
			}
		}
		return baseTimeout
	}
	if toolName == "run_steps" {
		if rawSteps, ok := args["steps"].([]any); ok && len(rawSteps) > 0 {
			var stepDelayMs int64
			if v, ok := asInt64Clamped(args["step_delay_ms"], 1000); ok {
				stepDelayMs = clampInt64(v, 0, 1000)
			}
			count := len(rawSteps)
			if count > 16 {
				count = 16
			}
			var totalMs int64
			for i := 0; i < count; i++ {
				step, ok := rawSteps[i].(map[string]any)
				if !ok {
					continue
				}
				op := stepOp(step)
				switch op {
				case "wait":
					ms := int64(300)
					if v, ok := asInt64Clamped(step["duration_ms"], 3000); ok {
						ms = clampInt64(v, 0, 3000)
					} else if v, ok := asInt64Clamped(step["ms"], 3000); ok {
						ms = clampInt64(v, 0, 3000)
					}
					totalMs = satAddInt64(totalMs, ms)
				case "long_press":
					ms := int64(700)
					if v, ok := asInt64Clamped(step["duration_ms"], 5000); ok {
						ms = clampInt64(v, 300, 5000)
					}
					totalMs = satAddInt64(totalMs, ms)
				case "swipe":
					dur := int64(300)
					if v, ok := asInt64Clamped(step["duration_ms"], 5000); ok {
						dur = clampInt64(v, 50, 5000)
					}
					var hold int64
					if v, ok := asInt64Clamped(step["hold_ms"], 5000); ok {
						hold = clampInt64(v, 0, 5000)
					}
					totalMs = satAddInt64(totalMs, satAddInt64(dur, satAddInt64(hold, 300)))
				case "open_app":
					totalMs = satAddInt64(totalMs, 2000)
				}
				if i < count-1 {
					inter := stepDelayMs
					if (op == "scroll" || op == "swipe") && inter < 350 {
						inter = 350
					}
					totalMs = satAddInt64(totalMs, inter)
				}
			}
			totalMs = satAddInt64(totalMs, 550+10_000)
			maxTotalMs := int64(maxTimeout / time.Millisecond)
			if totalMs >= maxTotalMs {
				return maxTimeout
			}
			needed := time.Duration(totalMs) * time.Millisecond
			if needed > baseTimeout {
				return needed
			}
		}
	}
	return baseTimeout
}

func deepCopyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = deepCopyValue(v)
	}
	return out
}

func deepCopyValue(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		if tv == nil {
			return map[string]any(nil)
		}
		return deepCopyMap(tv)
	case []any:
		if tv == nil {
			return []any(nil)
		}
		cp := make([]any, len(tv))
		for i := range tv {
			cp[i] = deepCopyValue(tv[i])
		}
		return cp
	}
	if v == nil {
		return nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		if rv.IsNil() {
			return v
		}
		cp := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			val := iter.Value()
			var valCopy reflect.Value
			if val.IsValid() {
				copied := deepCopyValue(val.Interface())
				if copied == nil {
					valCopy = reflect.Zero(rv.Type().Elem())
				} else {
					valCopy = reflect.ValueOf(copied)
					if !valCopy.Type().AssignableTo(rv.Type().Elem()) {
						valCopy = val
					}
				}
			} else {
				valCopy = reflect.Zero(rv.Type().Elem())
			}
			cp.SetMapIndex(iter.Key(), valCopy)
		}
		return cp.Interface()
	case reflect.Slice:
		if rv.IsNil() {
			return v
		}
		cp := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		for i := 0; i < rv.Len(); i++ {
			elem := rv.Index(i)
			copied := deepCopyValue(elem.Interface())
			if copied == nil {
				cp.Index(i).Set(reflect.Zero(rv.Type().Elem()))
			} else {
				cv := reflect.ValueOf(copied)
				if cv.Type().AssignableTo(rv.Type().Elem()) {
					cp.Index(i).Set(cv)
				} else {
					cp.Index(i).Set(elem)
				}
			}
		}
		return cp.Interface()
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

func runStepsHasOp(toolName string, args map[string]any, targetOp string) bool {
	if toolName != "run_steps" {
		return false
	}
	rawSteps, ok := args["steps"].([]any)
	if !ok || len(rawSteps) == 0 {
		return false
	}
	for _, raw := range rawSteps {
		step, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if stepOp(step) == targetOp {
			return true
		}
	}
	return false
}

const (
	maxSafeIntFloat = 1e12
	minSafeIntFloat = -1e12
)

func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func satAddInt64(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

func asInt(v any) (int, bool) {
	var n int64
	switch tv := v.(type) {
	case int:
		return tv, true
	case int32:
		return int(tv), true
	case int64:
		n = tv
	case float64:
		if math.IsNaN(tv) || math.IsInf(tv, 0) || tv < minSafeIntFloat || tv > maxSafeIntFloat {
			return 0, false
		}
		n = int64(tv)
	case json.Number:
		if iv, err := tv.Int64(); err == nil {
			n = iv
		} else if fv, err := tv.Float64(); err == nil {
			if math.IsNaN(fv) || math.IsInf(fv, 0) || fv < minSafeIntFloat || fv > maxSafeIntFloat {
				return 0, false
			}
			n = int64(fv)
		} else {
			return 0, false
		}
	default:
		return 0, false
	}
	if n > math.MaxInt || n < math.MinInt {
		return 0, false
	}
	return int(n), true
}

func asInt64Clamped(v any, maxVal int64) (int64, bool) {
	if maxVal < 0 {
		return 0, false
	}
	switch tv := v.(type) {
	case int:
		if tv < 0 {
			return 0, false
		}
		if int64(tv) > maxVal {
			return maxVal, true
		}
		return int64(tv), true
	case int32:
		if tv < 0 {
			return 0, false
		}
		if int64(tv) > maxVal {
			return maxVal, true
		}
		return int64(tv), true
	case int64:
		if tv < 0 {
			return 0, false
		}
		if tv > maxVal {
			return maxVal, true
		}
		return tv, true
	case float64:
		if math.IsNaN(tv) || tv < 0 {
			return 0, false
		}
		if math.IsInf(tv, 1) || tv >= float64(maxVal) {
			return maxVal, true
		}
		return int64(tv), true
	case json.Number:
		if iv, err := tv.Int64(); err == nil {
			if iv < 0 {
				return 0, false
			}
			if iv > maxVal {
				return maxVal, true
			}
			return iv, true
		}
		fv, err := tv.Float64()
		if err == nil || (errors.Is(err, strconv.ErrRange) && math.IsInf(fv, 1)) {
			if math.IsNaN(fv) || fv < 0 {
				return 0, false
			}
			if math.IsInf(fv, 1) || fv >= float64(maxVal) {
				return maxVal, true
			}
			return int64(fv), true
		}
		return 0, false
	default:
		return 0, false
	}
}
