package claudecfg

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"sync"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/dzshzx/Zeta/helper/locales"
)

// parseTOMLObject 把 TOML 字节解成 *object，键按字典序排，保留所有未知表与字段。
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

// renderTOML 把 *object 序列化为 TOML 字节（空表写为空文件）。
func renderTOML(root *object) ([]byte, error) {
	if root == nil || root.len() == 0 {
		return []byte{}, nil
	}
	return toml.Marshal(objectToMap(root))
}

func parseTOMLSettingsFor(text []byte, exists bool, displayPath string) (*object, error) {
	if !exists || len(bytes.TrimSpace(text)) == 0 {
		return newObject(), nil
	}
	o, err := parseTOMLObject(text)
	if err != nil {
		return nil, invalidSettingsErr(displayPath)
	}
	return o, nil
}

// updateTOMLFile 读-改-写 TOML 配置文件：按读到时的校验值写回，撞上了在新内容上重做，保留所有未知字段。
func updateTOMLFile(path, displayPath string, mu *sync.Mutex, edit func(*object) error) (*object, error) {
	mu.Lock()
	defer mu.Unlock()
	for range 3 {
		doc, err := load(path, MaxText)
		if err != nil {
			return nil, err
		}
		root, err := parseTOMLSettingsFor([]byte(doc.Content), doc.Exists, displayPath)
		if err != nil {
			return nil, err
		}
		before, err := renderTOML(root)
		if err != nil {
			return nil, invalidSettingsErr(displayPath)
		}
		if err := edit(root); err != nil {
			return nil, err
		}
		after, err := renderTOML(root)
		if err != nil {
			return nil, invalidSettingsErr(displayPath)
		}
		if bytes.Equal(before, after) {
			return root, nil
		}
		expected := doc.SHA
		if !doc.Exists {
			expected = "-"
		}
		_, err = store(path, after, expected, "")
		if err == nil {
			return root, nil
		}
		if err != ErrConflict {
			return nil, err
		}
	}
	return nil, locales.Err("cfgSettingsBusy")
}
