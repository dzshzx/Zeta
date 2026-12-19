package transcript

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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
	if !stripImageData && !leanSteps {
		return it
	}
	var steps []*Step
	for i, s := range it.Steps {
		step := LeanStepWith(s, stripImageData, leanSteps)
		if step != s {
			if steps == nil {
				steps = slices.Clone(it.Steps)
			}
			steps[i] = step
		}
	}
	stripImages := stripImageData && hasImageData(it.Images)
	if !stripImages && steps == nil {
		return it
	}
	lean := *it
	if stripImages {
		lean.Images = leanImageSlice(it.Images)
	}
	if steps != nil {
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
	stripImg := stripImageData && hasImageData(s.Images)
	if !leanInput || s.Kind != StepTool {
		if !stripImg {
			return s
		}
		cp := *s
		cp.Images = leanImageSlice(s.Images)
		return &cp
	}
	look := s.Look
	input, changed := LeanToolPayload(&look, s.Input)
	stripResult := stepHasStrippableResult(s)
	diffSummary, deferDiff := deferredDiffSummary(s.Diff)
	if !stripImg && !changed && !stripResult && !deferDiff && !stepNeedsDetailVer(s) {
		return s
	}
	cp := *s
	cp.Look, cp.Input = look, input
	if stripImg {
		cp.Images = leanImageSlice(s.Images)
	}
	if stripResult {
		cp.Result = ""
		if cp.Diff == nil {
			cp.ResultInDetail = true
			cp.HasDetail = true
		}
	}
	if deferDiff {
		cp.Diff = diffSummary
		cp.HasDetail = true
	}
	if stepNeedsDetailVer(&cp) {
		cp.DetailVer = stepDetailVer(s)
	}
	return &cp
}

func stepDetailVer(s *Step) string {
	h := sha256.New()
	var buf [8]byte
	writeBytes := func(b []byte) {
		binary.BigEndian.PutUint32(buf[:4], uint32(len(b)))
		_, _ = h.Write(buf[:4])
		_, _ = h.Write(b)
	}
	writeString := func(s string) { writeBytes(unsafe.Slice(unsafe.StringData(s), len(s))) }
	writeInt := func(v int) {
		binary.BigEndian.PutUint64(buf[:], uint64(v))
		_, _ = h.Write(buf[:])
	}
	writeString(s.Name)
	writeBytes(s.Input)
	writeString(string(s.Status))
	writeString(s.Result)
	writeString(s.ResultCode)
	var b1 [1]byte
	if s.ResultInDetail {
		b1[0] = 1
	}
	_, _ = h.Write(b1[:])
	if s.Diff == nil {
		b1[0] = 0
		_, _ = h.Write(b1[:])
	} else {
		b1[0] = 1
		_, _ = h.Write(b1[:])
		writeString(s.Diff.Path)
		var flags byte
		if s.Diff.Created {
			flags |= 1 << 0
		}
		if s.Diff.Overwrite {
			flags |= 1 << 1
		}
		if s.Diff.Numbered {
			flags |= 1 << 2
		}
		if s.Diff.Truncated {
			flags |= 1 << 3
		}
		if s.Diff.ReplaceAll {
			flags |= 1 << 4
		}
		if s.Diff.Deferred {
			flags |= 1 << 5
		}
		b1[0] = flags
		_, _ = h.Write(b1[:])
		writeInt(s.Diff.Added)
		writeInt(s.Diff.Removed)
		writeInt(s.Diff.LineCount)
		writeInt(len(s.Diff.Hunks))
		for _, hk := range s.Diff.Hunks {
			writeInt(len(hk.Lines))
			for _, ln := range hk.Lines {
				writeString(string(ln.Kind))
				writeString(ln.Text)
				writeInt(ln.Old)
				writeInt(ln.New)
			}
		}
	}
	if s.FileActivity != nil {
		b1[0] = 1
		if s.FileActivity.Truncated {
			b1[0] |= 1 << 1
		}
		_, _ = h.Write(b1[:])
		writeString(string(s.FileActivity.Kind))
		writeInt(s.FileActivity.StartLine)
		writeInt(s.FileActivity.EndLine)
		writeInt(s.FileActivity.TotalLines)
		writeInt(s.FileActivity.MatchCount)
		writeInt(s.FileActivity.FileCount)
		writeInt(s.FileActivity.EntryCount)
	}
	var sumBuf [sha256.Size]byte
	sum := h.Sum(sumBuf[:0])
	var hexBuf [8]byte
	hex.Encode(hexBuf[:], sum[:4])
	return string(hexBuf[:])
}

// LeanToolPayload 按出站精简口径处理步骤或待确认请求的工具入参并裁剪超长 PhoneArgs：
// 直连手机工具（PhoneTool != "" && len(PhoneArgs) == 0）保留紧凑参数，其余置空 Input 并在存在超长 PhoneArgs 时就地裁剪 look.PhoneArgs。
func LeanToolPayload(look *Look, input json.RawMessage) (json.RawMessage, bool) {
	hasLongArgs := look != nil && hasLongStringInMap(look.PhoneArgs)
	if len(input) == 0 && !hasLongArgs {
		return input, false
	}
	if look != nil && look.PhoneTool != "" && len(look.PhoneArgs) == 0 {
		return CompactPhoneInput(input), true
	}
	if hasLongArgs {
		look.PhoneArgs = compactAnyMap(look.PhoneArgs)
	}
	return nil, true
}

// CompactPhoneInput 在保证输出不超过 MaxCompactPhoneInputBytes 的前提下，保留手机工具参数的短字段并截断超长字符串字段。
func CompactPhoneInput(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	m, ok := fsutil.ParseObject(raw)
	if !ok || m == nil {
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

func hasImageData(images []Image) bool {
	for _, im := range images {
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

func stepNeedsDetailVer(s *Step) bool {
	return s.Kind == StepTool && (s.HasDetail || s.ResultInDetail || (s.Diff != nil && s.Diff.Deferred))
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
