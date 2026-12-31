package harnesscfg

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

var errInvalidSettings = locales.Err("cfgSettingsInvalid", "path", harnessdef.Agy.Info().Files.Settings)

func invalidSettingsErr(displayPath string) error {
	if displayPath == "" {
		return errInvalidSettings
	}
	return locales.Err("cfgSettingsInvalid", "path", displayPath)
}

func parseSettings(text []byte, exists bool) (*object, error) {
	return parseSettingsFor(text, exists, "")
}

func parseSettingsFor(text []byte, exists bool, displayPath string) (*object, error) {
	text = agyparse.StripUTF8BOM(text)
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

// fileEditor 加锁读、改、写一个配置文件（规则见 fsutil.EditFile）。
type fileEditor struct {
	path string
	edit func(fn func(raw []byte, exists bool) ([]byte, error)) error
}

// settingsEditor 改这个工具的 settings 文件。
func (s *Store) settingsEditor() fileEditor {
	e := s.fileEditor(s.settingsFile())
	if edit := s.spec.paths.editSettings; edit != nil {
		e.edit = func(fn func([]byte, bool) ([]byte, error)) error { return edit(s.Home(), fn) }
	}
	return e
}

// fileEditor 改 path，锁按路径取（见 configLockPath）。
func (s *Store) fileEditor(path string) fileEditor {
	return fileEditor{path, func(fn func([]byte, bool) ([]byte, error)) error {
		return fsutil.EditFile(configLockPath(s.Home(), path), path, fn)
	}}
}

// run 加锁改这个文件：fn 的出错原样返回，读写文件的出错换成给用户看的说法。
func (e fileEditor) run(fn func(raw []byte, exists bool) ([]byte, error)) error {
	var fnErr error
	err := e.edit(func(raw []byte, exists bool) (next []byte, err error) {
		defer func() { fnErr = err }()
		if len(raw) > MaxText {
			return nil, locales.Err("cfgFileTooBig", "mib", MaxText>>20)
		}
		return fn(raw, exists)
	})
	switch {
	case err == nil || fnErr != nil:
		return err
	case errors.Is(err, fsutil.ErrEditBusy):
		return locales.Err("cfgSettingsBusy", "name", filepath.Base(e.path))
	case errors.Is(err, fsutil.ErrEditRead):
		return locales.Err("cfgCantRead", "name", filepath.Base(e.path))
	}
	return locales.Err("cfgWriteFailed", "reason", pathReason(err))
}

// updateSettings 改 settings.json（或 Codex 的 config.toml）：拿着这个文件的锁读出来、交给 edit 改、写回去；中途被不拿锁的
// 程序（工具自己）改了就在新内容上重做一遍。edit 报错时什么都不写。返回写回去的（没变化时是读到的）内容。
func (s *Store) updateSettings(edit func(*object) error) (*object, error) {
	format := jsonFormat
	if s.spec.paths.tomlSettings {
		format = tomlFormat
	}
	return updateObjectFile(s.settingsEditor(), s.settingsDisplayPath(), format, edit)
}

type objectFormat struct {
	parse  func(text []byte, exists bool, displayPath string) (*object, error)
	render func(*object) ([]byte, error)
}

var (
	jsonFormat = objectFormat{parseSettingsFor, func(o *object) ([]byte, error) { return []byte(renderJSON(o)), nil }}
	tomlFormat = objectFormat{parseTOMLSettingsFor, renderTOMLSettings}
)

func (s *Store) updateJSONFile(path, displayPath string, edit func(*object) error) (*object, error) {
	return updateObjectFile(s.fileEditor(path), displayPath, jsonFormat, edit)
}

func updateObjectFile(editor fileEditor, displayPath string, format objectFormat, edit func(*object) error) (*object, error) {
	var root *object
	err := editor.run(func(raw []byte, exists bool) ([]byte, error) {
		var err error
		if root, err = format.parse(raw, exists, displayPath); err != nil {
			return nil, err
		}
		before, err := format.render(root)
		if err != nil {
			return nil, invalidSettingsErr(displayPath)
		}
		if err := edit(root); err != nil {
			return nil, err
		}
		after, err := format.render(root)
		if err != nil {
			return nil, invalidSettingsErr(displayPath)
		}
		if bytes.Equal(before, after) {
			return raw, nil // 没改动：保留原有格式与注释（文件不存在时 raw 为空，不建文件）
		}
		return after, nil
	})
	if err != nil {
		return nil, err
	}
	return root, nil
}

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
