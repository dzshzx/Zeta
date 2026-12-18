package fsutil

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Obj 是解析出来的 JSON 对象（数字保留原样，见 ParseJSON）。
type Obj = map[string]any

// jsonOptions：数字保留原文（json.Number），原样转出时不会被改写成 1e+06 之类；重名的键后一个整个替换前一个；
// 孤立的 \ud800 这类转义换成替代字符。
var jsonOptions = jsonv2.JoinOptions(
	jsonv2.WithUnmarshalers(jsonv2.UnmarshalFromFunc(numberText)),
	json.MergeWithLegacySemantics(true),
	jsontext.AllowDuplicateNames(true),
	jsontext.AllowInvalidUTF8(true),
)

func numberText(dec *jsontext.Decoder, v *any) error {
	if dec.PeekKind() != '0' {
		return errors.ErrUnsupported
	}
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	*v = json.Number(tok.String())
	return nil
}

// ParseJSON 解析一行（或一个文件）里的一个 JSON 值，前后只许有空白。
// 不是合法 UTF-8 的字节先按 Unicode 的通行做法换成替代字符。
func ParseJSON(data []byte) (any, bool) {
	if !utf8.Valid(data) {
		data = FixUTF8(data)
	}
	var v any
	if jsonv2.Unmarshal(data, &v, jsonOptions) != nil {
		return nil, false
	}
	return v, true
}

func ParseObject(data []byte) (Obj, bool) {
	v, ok := ParseJSON(data)
	m, isObj := v.(Obj)
	return m, ok && isObj
}

// ReadJSONObject 读一个 JSON 对象文件；读不了、不是合法 UTF-8、不是对象时为 nil。
func ReadJSONObject(path string) Obj {
	f, err := OpenFile(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || !utf8.Valid(data) {
		return nil
	}
	m, _ := ParseObject(data)
	return m
}

// Truthy：JSON 值算不算“有”：null、false、0、空串、空数组、空对象都不算。
func Truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case json.Number:
		f, err := strconv.ParseFloat(string(t), 64)
		return err != nil || f != 0
	case []any:
		return len(t) > 0
	case Obj:
		return len(t) > 0
	}
	return true
}

// AsObj：是对象就返回它，否则是空的（读字段都得到 nil）。
func AsObj(v any) Obj {
	m, _ := v.(Obj)
	return m
}

func AsList(v any) []any {
	l, _ := v.([]any)
	return l
}

// AsString：是字符串就返回它，否则是空串。
func AsString(v any) string {
	s, _ := v.(string)
	return s
}

// OrValue：v 算“有”时返回它，否则返回 fallback。
func OrValue(v any, fallback any) any {
	if Truthy(v) {
		return v
	}
	return fallback
}

// SizeOf 是数组、对象的项数或字符串的字符数，别的算 0。
func SizeOf(v any) int {
	switch t := v.(type) {
	case []any:
		return len(t)
	case Obj:
		return len(t)
	case string:
		return utf8.RuneCountInString(t)
	}
	return 0
}

// SameValue：两个 JSON 值相等（数字按数值比）。
func SameValue(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case json.Number:
		y, ok := b.(json.Number)
		return ok && numberKey(x) == numberKey(y)
	}
	return reflect.DeepEqual(a, b)
}

// ValueKey 把 JSON 值变成能当 map 键的字符串，相等的值（数字按数值）得到同一个键。
func ValueKey(v any) string {
	switch t := v.(type) {
	case nil:
		return "z"
	case string:
		return "s" + t
	case bool:
		return "b" + strconv.FormatBool(t)
	case json.Number:
		return "n" + numberKey(t)
	}
	return "j" + CompactJSON(v)
}

func numberKey(n json.Number) string {
	if i, err := n.Int64(); err == nil {
		return strconv.FormatInt(i, 10)
	}
	if f, err := n.Float64(); err == nil {
		if f == float64(int64(f)) && f < 1<<63 && f >= -(1<<63) {
			return strconv.FormatInt(int64(f), 10)
		}
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	return string(n)
}

// IsIntegerLiteral：JSON 数字写成整数（没有小数点和指数）。
func IsIntegerLiteral(n json.Number) bool { return !strings.ContainsAny(string(n), ".eE") }

const (
	MaxText = 6000
	// TruncMark 是截断处加的尾巴，不分语言；客户端不认它，改文件的工具参数被截断时看块上的 clipped
	TruncMark = "\n…"
)

// Clip 把值里过长的字符串（按字符数）截到 MaxText，数组、对象逐项处理，返回新的值。
func Clip(v any) any {
	switch t := v.(type) {
	case string:
		return ClipText(t)
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Clip(x)
		}
		return out
	case Obj:
		out := make(Obj, len(t))
		for k, x := range t {
			out[k] = Clip(x)
		}
		return out
	}
	return v
}

func ClipText(s string) string {
	if len(s) <= MaxText {
		return s
	}
	n := 0
	for i := range s {
		if n == MaxText {
			return s[:i] + TruncMark
		}
		n++
	}
	return s
}

// AppendQuoted 把字符串写成 JSON 字符串：只转义引号、反斜杠和控制字符（\b \f \n \r \t，其余写成 \u00xx），
// 别的字符原样。
func AppendQuoted(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"', '\\':
			b = append(b, '\\', c)
		case '\b':
			b = append(b, '\\', 'b')
		case '\f':
			b = append(b, '\\', 'f')
		case '\n':
			b = append(b, '\\', 'n')
		case '\r':
			b = append(b, '\\', 'r')
		case '\t':
			b = append(b, '\\', 't')
		default:
			if c < 0x20 {
				b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xf])
			} else {
				b = append(b, c)
			}
		}
	}
	return append(b, '"')
}

// SpacedJSON 把一段 JSON 按原来的键序重写成一行，项之间用 ", "、键值之间用 ": "（导出里工具参数的摘要）。
func SpacedJSON(raw []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var b []byte
	var stack []jsonLevel
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return string(b), len(stack) == 0 && len(b) > 0
		}
		if err != nil {
			return "", false
		}
		if d, ok := tok.(json.Delim); ok && (d == '}' || d == ']') {
			b = append(b, byte(d))
			stack = stack[:len(stack)-1]
			continue
		}
		if n := len(stack); n > 0 {
			b = stack[n-1].separate(b)
		}
		b = appendToken(b, tok)
		if d, ok := tok.(json.Delim); ok {
			stack = append(stack, jsonLevel{object: d == '{'})
		}
	}
}

type jsonLevel struct {
	object bool
	items  int
}

func (l *jsonLevel) separate(b []byte) []byte {
	switch {
	case l.object && l.items%2 == 1:
		b = append(b, ": "...)
	case l.items > 0:
		b = append(b, ", "...)
	}
	l.items++
	return b
}

func appendToken(b []byte, tok json.Token) []byte {
	switch t := tok.(type) {
	case json.Delim:
		return append(b, byte(t))
	case string:
		return AppendQuoted(b, t)
	case json.Number:
		return append(b, t...)
	case bool:
		return strconv.AppendBool(b, t)
	}
	return append(b, "null"...)
}

// PlainText 把 JSON 值写成一行文字：字符串原样，数字照原样，别的写成紧凑的 JSON。
func PlainText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return string(t)
	}
	return CompactJSON(v)
}

// CompactJSON 把值写成紧凑的 JSON（不转义 HTML 字符）。
func CompactJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

// MarshalIndentJSON 将值编码为不转义 HTML、缩进两格并带末尾换行的 JSON 字节切片。
func MarshalIndentJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// IndentJSON 把值写成缩进两格、给人看的 JSON（不转义 HTML 字符）；写不出来时为空。
func IndentJSON(v any) string {
	b, err := MarshalIndentJSON(v)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(b), "\n")
}

// MarshalRaw 将值编码为不转义 HTML 且不带换行的 json.RawMessage。
func MarshalRaw(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return nil
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

// ToInt64 从常见 JSON 数值类型读取 int64。
func ToInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// EpochMillis 把记录里的 ISO 8601 时刻（2026-11-20T08:00:00.123Z，或带时区偏移，或不带时区按本地时间）换成毫秒。
func EpochMillis(v any) (int64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.ReplaceAll(s, "Z", "+00:00")
	for _, layout := range []string{"2006-01-02T15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return int64(float64(t.UnixMicro()) / 1e6 * 1000), true
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return int64(float64(t.UnixMicro()) / 1e6 * 1000), true
		}
	}
	return 0, false
}
