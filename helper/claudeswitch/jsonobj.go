package claudeswitch

import (
	"bytes"
	"encoding/json"
	"errors"
)

type object struct {
	keys []string
	vals map[string]json.RawMessage
}

func newObject() *object { return &object{vals: map[string]json.RawMessage{}} }

var errNotObject = errors.New("不是 JSON 对象")

func parseObject(data []byte) (*object, error) {
	if !json.Valid(data) {
		var probe any
		return nil, json.Unmarshal(data, &probe)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errNotObject
	}
	o := newObject()
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		o.set(tok.(string), raw)
	}
	return o, nil
}

func (o *object) set(key string, value json.RawMessage) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
}

func (o *object) get(key string) (json.RawMessage, bool) {
	v, ok := o.vals[key]
	return v, ok
}

func (o *object) len() int { return len(o.keys) }

func (o *object) filter(keep func(string) bool) *object {
	out := newObject()
	for _, k := range o.keys {
		if keep(k) {
			out.set(k, o.vals[k])
		}
	}
	return out
}

func (o *object) merged(other *object) *object {
	out := newObject()
	for _, src := range []*object{o, other} {
		for _, k := range src.keys {
			out.set(k, src.vals[k])
		}
	}
	return out
}

func (o *object) child(key string) (*object, error) {
	raw, ok := o.get(key)
	if !ok {
		return newObject(), nil
	}
	return parseObject(raw)
}

func (o *object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(o.vals[k])
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

type field struct {
	key   string
	value any
}

type fields []field

func (fs fields) MarshalJSON() ([]byte, error) {
	o := newObject()
	for _, f := range fs {
		raw, err := marshal(f.value)
		if err != nil {
			return nil, err
		}
		o.set(f.key, raw)
	}
	return o.MarshalJSON()
}

func pretty(v any) ([]byte, error) {
	compact, err := marshal(v)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func decode(raw json.RawMessage) any {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	return v
}

func str(raw json.RawMessage) string {
	s, _ := decode(raw).(string)
	return s
}

func text(raw json.RawMessage) string {
	if s, ok := decode(raw).(string); ok {
		return s
	}
	return string(raw)
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
