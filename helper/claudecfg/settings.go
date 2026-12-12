package claudecfg

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// ~/.claude/settings.json：只动要改的那一个键，别的键和顺序原样保留；写回的格式和 Claude Code 自己写的一样
// （两格缩进、末尾换行）。文件不是有效的 JSON 时不碰它。

var errInvalidSettings = locales.Err("cfgSettingsInvalid", "path", harnessdef.Claude.Info().Files.Settings)

func invalidSettingsErr(displayPath string) error {
	if displayPath == "" {
		return errInvalidSettings
	}
	return locales.Err("cfgSettingsInvalid", "path", displayPath)
}

// parseSettings：不存在或是空的给空对象；不是 JSON 对象时报错。
func parseSettings(text []byte, exists bool) (*object, error) {
	return parseSettingsFor(text, exists, "")
}

func parseSettingsFor(text []byte, exists bool, displayPath string) (*object, error) {
	if !exists || len(bytes.TrimSpace(text)) == 0 {
		return newObject(), nil
	}
	o, err := parseObject(text)
	if err != nil {
		return nil, invalidSettingsErr(displayPath)
	}
	return o, nil
}

func (s *Store) settingsFile() string {
	return s.spec.paths.settings(s.Home())
}

// lenientSettings 读的时候宽松一些：坏了也只当没设。
func (s *Store) lenientSettings() *object {
	data, _, ok := readHead(s.settingsFile(), MaxText)
	var (
		o   *object
		err error
	)
	if s.spec.paths.tomlSettings {
		o, err = parseTOMLSettingsFor(data, ok, s.settingsDisplayPath())
	} else {
		o, err = parseSettings(data, ok)
	}
	if err != nil {
		return newObject()
	}
	return o
}

func (s *Store) readSettings() (*object, error) {
	doc, err := load(s.settingsFile(), MaxText)
	if err != nil {
		return nil, err
	}
	if s.spec.paths.tomlSettings {
		return parseTOMLSettingsFor([]byte(doc.Content), doc.Exists, s.settingsDisplayPath())
	}
	return parseSettingsFor([]byte(doc.Content), doc.Exists, s.settingsDisplayPath())
}

var settingsMu sync.Mutex

// updateSettings 改 settings.json（或 Codex 的 config.toml）：读出来、交给 edit 改、按读到时的校验值写回去；
// 中途被别人改了就在新内容上重做一遍。edit 报错时什么都不写。返回写回去的（没变化时是读到的）内容。
func (s *Store) updateSettings(edit func(*object) error) (*object, error) {
	if s.spec.paths.tomlSettings {
		return updateTOMLFile(s.settingsFile(), s.settingsDisplayPath(), &settingsMu, edit)
	}
	return updateJSONFile(s.settingsFile(), s.settingsDisplayPath(), &settingsMu, edit)
}

func updateJSONFile(path, displayPath string, mu *sync.Mutex, edit func(*object) error) (*object, error) {
	return updateObjectFile(path, displayPath, mu,
		parseSettingsFor,
		func(o *object) ([]byte, error) { return []byte(renderJSON(o)), nil },
		edit,
	)
}

func updateObjectFile(
	path, displayPath string,
	mu *sync.Mutex,
	parse func([]byte, bool, string) (*object, error),
	render func(*object) ([]byte, error),
	edit func(*object) error,
) (*object, error) {
	mu.Lock()
	defer mu.Unlock()
	for range 3 {
		doc, err := load(path, MaxText)
		if err != nil {
			return nil, err
		}
		root, err := parse([]byte(doc.Content), doc.Exists, displayPath)
		if err != nil {
			return nil, err
		}
		before, err := render(root)
		if err != nil {
			return nil, invalidSettingsErr(displayPath)
		}
		if err := edit(root); err != nil {
			return nil, err
		}
		after, err := render(root)
		if err != nil {
			return nil, invalidSettingsErr(displayPath)
		}
		if bytes.Equal(before, after) {
			if !doc.Exists {
				return root, nil
			}
			if st, err := os.Stat(path); err == nil && st.Mode().Perm() == 0o600 {
				return root, nil
			}
			// 重复保存时只收紧权限，保留原有格式与注释。
			after = []byte(doc.Content)
		}
		expected := doc.SHA
		if !doc.Exists {
			expected = "-"
		}
		_, err = storeConfig(path, after, expected)
		if err == nil {
			return root, nil
		}
		if err != ErrConflict {
			return nil, err
		}
	}
	return nil, locales.Err("cfgSettingsBusy")
}

// childObject 是 parent 里 key 处的对象，没有时新建一个放进去；不是对象时报 bad。
func childObject(parent *object, key string, bad error) (*object, error) {
	v, ok := parent.get(key)
	if !ok {
		o := newObject()
		parent.set(key, o)
		return o, nil
	}
	o, isObj := v.(*object)
	if !isObj {
		return nil, bad
	}
	return o, nil
}

// nonBlank 是 key 处不全是空白的字符串，没有时为空。
func nonBlank(o *object, key string) string {
	if o == nil {
		return ""
	}
	s, _ := o.str(key)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// memorySettings 是 settings.json 里记忆页关心的几项。
type memorySettings struct {
	autoMemory bool
	autoDream  bool   // autoDreamEnabled 自动整理记忆开关
	forcedOff  bool   // env 里设了 CLAUDE_CODE_DISABLE_AUTO_MEMORY，开关不起作用
	customDir  string // autoMemoryDirectory 原样的值
}

func memorySettingsOf(s *object) memorySettings {
	m := memorySettings{autoMemory: true}
	if b, ok := s.vals["autoMemoryEnabled"].(bool); ok {
		m.autoMemory = b
	}
	if b, ok := s.vals["autoDreamEnabled"].(bool); ok {
		m.autoDream = b
	}
	if env := s.obj("env"); env != nil {
		v, _ := env.str("CLAUDE_CODE_DISABLE_AUTO_MEMORY")
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			m.forcedOff = true
		}
	}
	m.customDir, _ = s.str("autoMemoryDirectory")
	return m
}

// skillOverride 是 skillOverrides 里 names 中第一个有值的；Claude Code 停用 Skill 时写 "off"。
func skillOverride(s *object, names ...string) string {
	if s == nil {
		return ""
	}
	overrides := s.obj("skillOverrides")
	if overrides == nil {
		return ""
	}
	for _, n := range names {
		if n == "" {
			continue
		}
		if v, ok := overrides.vals[n]; ok {
			return scalarText(v)
		}
	}
	return ""
}

// scalarText 是 JSON 标量的文字（字符串原样，数字、布尔照写）；对象、数组、null 是空。
func scalarText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	}
	return ""
}
