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
	// LeanDiffMaxInlineLines 与 LeanDiffMaxInlineBytes 控制出站精简步骤内联 Diff 的上限；超出时下发摘要并置 Deferred=true。
	LeanDiffMaxInlineLines = 24
	LeanDiffMaxInlineBytes = 2048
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
			steps[i] = LeanStepWith(s, stripImageData, leanSteps)
		}
		lean.Steps = steps
	}
	return &lean
}

// LeanStepWith 生成仅用于出站推送的精简 Step 浅拷贝（不修改原 Step）：
// stripImageData 为真时剥离实时图片原文（Data），leanInput 为真时非直连手机工具置空 Input、
// 直连手机工具（PhoneTool != "" && len(PhoneArgs) == 0）保留不超过 4 KiB 的紧凑参数；都不需要时返回原指针。
func LeanStepWith(s *Step, stripImageData, leanInput bool) *Step {
	if s == nil {
		return nil
	}
	stripImg := stripImageData && stepHasImageData(s)
	hasHeavy := leanInput && stepHasHeavyPayload(s)
	if !stripImg && !hasHeavy {
		return s
	}
	cp := *s
	if stripImg {
		cp.Images = leanImageSlice(s.Images)
	}
	if hasHeavy {
		if len(cp.Input) > 0 || HasLongPhoneArgs(cp.Look.PhoneArgs) {
			cp.Input, _ = LeanToolPayload(&cp.Look, cp.Input)
		}
		if stepHasStrippableResult(&cp) {
			cp.Result = ""
			if cp.Diff == nil {
				cp.ResultInDetail = true
				cp.HasDetail = true
			}
		}
		if summary, ok := deferredDiffSummary(cp.Diff); ok {
			cp.Diff = summary
			cp.HasDetail = true
		}
	}
	return &cp
}

// HasLongPhoneArgs 报告 PhoneArgs 是否包含需裁剪的长字段或过长数组。
func HasLongPhoneArgs(m map[string]any) bool {
	return len(m) > 0 && hasLongStringInMap(m)
}

// LeanToolPayload 按出站精简口径处理步骤或待确认请求的工具入参并裁剪超长 PhoneArgs：
// 直连手机工具（PhoneTool != "" && len(PhoneArgs) == 0）保留紧凑参数，其余置空 Input 并在存在超长 PhoneArgs 时就地裁剪 look.PhoneArgs。
func LeanToolPayload(look *Look, input json.RawMessage) (json.RawMessage, bool) {
	hasLongArgs := look != nil && HasLongPhoneArgs(look.PhoneArgs)
	if len(input) == 0 && !hasLongArgs {
		return input, false
	}
	if look != nil && look.PhoneTool != "" && len(look.PhoneArgs) == 0 {
		return CompactPhoneInput(input), true
	}
	if hasLongArgs {
		look.PhoneArgs = compactPhoneArgsMap(look.PhoneArgs)
	}
	return nil, true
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
	if !HasLongPhoneArgs(m) {
		return m
	}
	return compactAnyMap(m)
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

func stepHasStrippableResult(s *Step) bool {
	return s.Result != "" && s.ResultCode == "" && s.Status != ToolRunning
}

func diffStats(d *Diff) (added, removed, lines, bytes int) {
	if d == nil {
		return 0, 0, 0, 0
	}
	for _, h := range d.Hunks {
		for _, l := range h.Lines {
			lines++
			bytes += len(l.Text)
			switch l.Kind {
			case DiffAdded:
				added++
			case DiffRemoved:
				removed++
			}
		}
	}
	return added, removed, lines, bytes
}

func deferredDiffSummary(d *Diff) (*Diff, bool) {
	if d == nil || d.Deferred {
		return nil, false
	}
	added, removed, lines, bytes := diffStats(d)
	if lines <= LeanDiffMaxInlineLines && bytes <= LeanDiffMaxInlineBytes {
		return nil, false
	}
	return &Diff{
		Path:       d.Path,
		Created:    d.Created,
		Overwrite:  d.Overwrite,
		Numbered:   d.Numbered,
		Truncated:  d.Truncated,
		ReplaceAll: d.ReplaceAll,
		Added:      added,
		Removed:    removed,
		LineCount:  lines,
		Deferred:   true,
	}, true
}

func stepHasDeferrableDiff(s *Step) bool {
	if s.Diff == nil || s.Diff.Deferred {
		return false
	}
	_, _, lines, bytes := diffStats(s.Diff)
	return lines > LeanDiffMaxInlineLines || bytes > LeanDiffMaxInlineBytes
}

func stepHasHeavyPayload(s *Step) bool {
	if s.Kind != StepTool {
		return false
	}
	return len(s.Input) > 0 || HasLongPhoneArgs(s.Look.PhoneArgs) || stepHasStrippableResult(s) || stepHasDeferrableDiff(s)
}

func itemHasHeavyStep(it *Item) bool {
	for _, s := range it.Steps {
		if stepHasHeavyPayload(s) {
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
