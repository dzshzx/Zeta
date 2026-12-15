package claudecfg

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"sync"

	toml "github.com/pelletier/go-toml/v2"
)

func parseTOMLObject(data []byte) (*object, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return newObject(), nil
	}
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return mapToObject(raw), nil
}

func mapToObject(m map[string]any) *object {
	o := newObject()
	if len(m) == 0 {
		return o
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		o.set(k, tomlToObjectValue(m[k]))
	}
	return o
}

func tomlToObjectValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return mapToObject(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = tomlToObjectValue(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = mapToObject(item)
		}
		return out
	case int64:
		return json.Number(strconv.FormatInt(x, 10))
	case int:
		return json.Number(strconv.Itoa(x))
	case float64:
		return json.Number(strconv.FormatFloat(x, 'g', -1, 64))
	default:
		return x
	}
}

func objectToMap(o *object) map[string]any {
	out := make(map[string]any, len(o.keys))
	for _, k := range o.keys {
		v := o.vals[k]
		if v == nil {
			continue
		}
		out[k] = objectToTOMLValue(v)
	}
	return out
}

func objectToTOMLValue(v any) any {
	switch x := v.(type) {
	case *object:
		return objectToMap(x)
	case []any:
		if len(x) > 0 && allObjects(x) {
			tables := make([]map[string]any, len(x))
			for i, item := range x {
				tables[i] = objectToMap(item.(*object))
			}
			return tables
		}
		out := make([]any, 0, len(x))
		for _, item := range x {
			if item == nil {
				continue
			}
			out = append(out, objectToTOMLValue(item))
		}
		return out
	case json.Number:
		if n, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(x.String(), 64); err == nil {
			return f
		}
		return x.String()
	default:
		return x
	}
}

func allObjects(list []any) bool {
	for _, item := range list {
		if _, ok := item.(*object); !ok {
			return false
		}
	}
	return true
}

func renderTOML(root *object) ([]byte, error) {
	if root == nil || root.len() == 0 {
		return []byte{}, nil
	}
	return toml.Marshal(objectToMap(root))
}

func renderTOMLSettings(root *object) ([]byte, error) {
	data, err := renderTOML(root)
	if err == nil && root.header != "" {
		data = append([]byte(root.header+"\n"), data...)
	}
	return data, err
}

func parseTOMLSettingsFor(text []byte, exists bool, displayPath string) (*object, error) {
	if !exists || len(bytes.TrimSpace(text)) == 0 {
		return newObject(), nil
	}
	o, err := parseTOMLObject(text)
	if err != nil {
		return nil, invalidSettingsErr(displayPath)
	}
	for line := range bytes.Lines(text) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if line[0] != '#' {
			break
		}
		o.header = string(line)
		if compactPercent(o) != 0 {
			break
		}
		o.header = ""
	}
	return o, nil
}

func updateTOMLFile(path, displayPath string, mu *sync.Mutex, edit func(*object) error) (*object, error) {
	return updateObjectFile(path, displayPath, mu, parseTOMLSettingsFor, renderTOMLSettings, edit)
}
