package transcript

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	// MaxCompactPhoneInputBytes 是出站精简模式下直连手机工具允许保留的最大参数字节数。
	MaxCompactPhoneInputBytes = 4096
	maxCompactFieldBytes      = 256
)

// LeanItem 生成适用于精简推送的条目浅拷贝（不修改原条目或 Steps）：
// stripImageData 为真时剥离实时图片原文（Data），leanSteps 为真时仅对直连手机工具保留紧凑参数并置空其余步骤 Input。
func LeanItem(it *Item, stripImageData, leanSteps bool) *Item {
	needImages := stripImageData && itemHasImageData(it)
	needSteps := leanSteps && itemHasHeavyStep(it)
	if !needImages && !needSteps {
		return it
	}
	lean := *it
	if needImages && it.Images != nil {
		lean.Images = leanImageSlice(it.Images)
	}
	if it.Steps != nil && (needImages || needSteps) {
		steps := make([]*Step, len(it.Steps))
		for i, s := range it.Steps {
			steps[i] = leanStep(s, stripImageData, leanSteps)
		}
		lean.Steps = steps
	}
	return &lean
}

// LeanStep 生成仅用于出站推送的精简 Step 浅拷贝（不修改原 Step）：
// 非直连手机工具一律置空 Input；直连手机工具（PhoneTool != "" && len(PhoneArgs) == 0）保留不超过 4 KiB 的紧凑参数。
func LeanStep(s *Step) *Step {
	return leanStep(s, false, true)
}

func leanStep(s *Step, stripImageData, leanInput bool) *Step {
	if s == nil {
		return nil
	}
	stripImg := stripImageData && stepHasImageData(s)
	leanTool := leanInput && s.Kind == StepTool && (len(s.Input) > 0 || hasLongPhoneArgs(s.Look.PhoneArgs))
	if !stripImg && !leanTool {
		return s
	}
	cp := *s
	if stripImg {
		cp.Images = leanImageSlice(s.Images)
	}
	if leanTool {
		if cp.Look.PhoneTool != "" && len(cp.Look.PhoneArgs) == 0 {
			cp.Input = CompactPhoneInput(cp.Input)
		} else {
			cp.Input = nil
			if len(cp.Look.PhoneArgs) > 0 {
				cp.Look.PhoneArgs = compactPhoneArgsMap(cp.Look.PhoneArgs)
			}
		}
	}
	return &cp
}

// CompactPhoneInput 在保证输出不超过 MaxCompactPhoneInputBytes 的前提下，保留手机工具参数的短字段并截断超长字符串字段。
func CompactPhoneInput(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil
	}
	if len(raw) <= MaxCompactPhoneInputBytes && !hasLongStringInMap(m) {
		return raw
	}
	compacted := compactAnyMap(m)
	b, err := json.Marshal(compacted)
	if err != nil {
		return nil
	}
	if len(b) <= MaxCompactPhoneInputBytes {
		return b
	}
	return json.RawMessage(`{}`)
}

func compactPhoneArgsMap(m map[string]any) map[string]any {
	if !hasLongStringInMap(m) {
		return m
	}
	return compactAnyMap(m)
}

func hasLongPhoneArgs(m map[string]any) bool {
	return len(m) > 0 && hasLongStringInMap(m)
}

func hasLongStringInMap(m map[string]any) bool {
	for _, v := range m {
		switch x := v.(type) {
		case string:
			if len(x) > maxCompactFieldBytes {
				return true
			}
		case map[string]any:
			if hasLongStringInMap(x) {
				return true
			}
		case []any:
			if len(x) > 8 {
				return true
			}
			for _, elem := range x {
				if s, ok := elem.(string); ok && len(s) > maxCompactFieldBytes {
					return true
				}
			}
		}
	}
	return false
}

func compactAnyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = compactAnyValue(v)
	}
	return out
}

func compactAnyValue(v any) any {
	switch x := v.(type) {
	case string:
		return clipBytesUTF8(x, maxCompactFieldBytes)
	case map[string]any:
		return compactAnyMap(x)
	case []any:
		n := min(len(x), 8)
		out := make([]any, n)
		for i := range n {
			out[i] = compactAnyValue(x[i])
		}
		return out
	default:
		return v
	}
}

func clipBytesUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	res := s[:cut]
	if !utf8.ValidString(res) {
		res = strings.ToValidUTF8(res, "\uFFFD")
	}
	return res + "…"
}

func itemHasImageData(it *Item) bool {
	for _, im := range it.Images {
		if im.Data != "" {
			return true
		}
	}
	for _, s := range it.Steps {
		if stepHasImageData(s) {
			return true
		}
	}
	return false
}

func stepHasImageData(s *Step) bool {
	for _, im := range s.Images {
		if im.Data != "" {
			return true
		}
	}
	return false
}

func itemHasHeavyStep(it *Item) bool {
	for _, s := range it.Steps {
		if s.Kind == StepTool && (len(s.Input) > 0 || hasLongPhoneArgs(s.Look.PhoneArgs)) {
			return true
		}
	}
	return false
}

func leanImageSlice(list []Image) []Image {
	if list == nil {
		return nil
	}
	out := make([]Image, len(list))
	for i, im := range list {
		im.Data = ""
		out[i] = im
	}
	return out
}
