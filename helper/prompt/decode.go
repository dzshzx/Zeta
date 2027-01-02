package prompt

import (
	"bytes"
	"encoding/json"
	"errors"
)

type wireQuestion struct {
	AnswerKey     string      `json:"answer_key"`
	Question      string      `json:"question"`
	Header        string      `json:"header"`
	Options       wireOptions `json:"options"`
	MultiSelect   bool        `json:"multiSelect"`
	IsMultiSelect bool        `json:"is_multi_select"`
}

type wireOption struct {
	Label       string  `json:"label"`
	Description string  `json:"description"`
	Preview     *string `json:"preview"`
}

// wireOptions 兼容两种提问选项数组：对象列表（{label, description, preview}）与字符串列表（Antigravity 的 string[]）；
// 其余元素丢弃，不连累别的。
type wireOptions []wireOption

// UnmarshalJSON 见 wireOptions。
func (o *wireOptions) UnmarshalJSON(data []byte) error {
	*o = nil
	var list []json.RawMessage
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) || json.Unmarshal(data, &list) != nil {
		return nil
	}
	*o = make(wireOptions, 0, len(list))
	for _, raw := range list {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		if trimmed[0] == '"' {
			var label string
			if json.Unmarshal(trimmed, &label) == nil {
				*o = append(*o, wireOption{Label: label})
			}
			continue
		}
		var v wireOption
		if isObject(trimmed) && decode(trimmed, &v) {
			*o = append(*o, v)
		}
	}
	return nil
}

type objects[T any] []T

// UnmarshalJSON 见 objects。
func (o *objects[T]) UnmarshalJSON(data []byte) error {
	*o = nil
	var list []json.RawMessage
	if !bytes.HasPrefix(data, []byte("[")) || json.Unmarshal(data, &list) != nil {
		return nil
	}
	*o = make(objects[T], 0, len(list))
	for _, raw := range list {
		var v T
		if isObject(raw) && decode(raw, &v) {
			*o = append(*o, v)
		}
	}
	return nil
}

// scalar 是 JSON 里的一个字符串、数字或布尔值，Text 是它的写法（字符串不带引号）。null、对象、数组时 OK 为假。
// JSON Schema 里的取值（enum、const、default）可以是数字，表单上都按字处理。
type scalar struct {
	Text string
	OK   bool
}

// UnmarshalJSON 见 scalar。
func (s *scalar) UnmarshalJSON(data []byte) error {
	*s = scalar{}
	switch {
	case len(data) == 0, data[0] == '{', data[0] == '[', bytes.Equal(data, []byte("null")):
	case data[0] == '"':
		s.OK = json.Unmarshal(data, &s.Text) == nil
	default:
		s.Text, s.OK = string(data), true
	}
	return nil
}

func texts(list []scalar) []string {
	var out []string
	for _, s := range list {
		if s.OK {
			out = append(out, s.Text)
		}
	}
	return out
}

type defaults []string

// UnmarshalJSON 认数组和单个值，别的当作没有。
func (d *defaults) UnmarshalJSON(data []byte) error {
	*d = nil
	var list []scalar
	if json.Unmarshal(data, &list) == nil {
		*d = texts(list)
		return nil
	}
	var one scalar
	if json.Unmarshal(data, &one) == nil && one.OK {
		*d = defaults{one.Text}
	}
	return nil
}

type member struct {
	key   string
	value json.RawMessage
}

type object []member

// UnmarshalJSON 见 object。
func (o *object) UnmarshalJSON(data []byte) error {
	*o = nil
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	for dec.More() {
		t, err := dec.Token()
		key, isKey := t.(string)
		var value json.RawMessage
		if err != nil || !isKey || dec.Decode(&value) != nil {
			*o = nil
			return nil
		}
		o.set(key, value)
	}
	return nil
}

// MarshalJSON 按原来的先后写出各项。
func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (o *object) set(key string, value json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].value = value
			return
		}
	}
	*o = append(*o, member{key, value})
}

func (o object) get(key string) json.RawMessage {
	for _, m := range o {
		if m.key == key {
			return m.value
		}
	}
	return nil
}

func decode(data []byte, v any) bool {
	err := json.Unmarshal(data, v)
	var typeErr *json.UnmarshalTypeError
	return err == nil || errors.As(err, &typeErr)
}

func isObject(raw json.RawMessage) bool {
	return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{"))
}
