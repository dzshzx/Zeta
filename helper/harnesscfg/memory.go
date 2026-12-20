package harnesscfg

import (
	"os"

	"github.com/dzshzx/Zeta/helper/locales"
)

// ConfigFile 是一个配置文件在不在、多大。
type ConfigFile struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Size   int64  `json:"size"`
}

// MemoryProject 是规则/指令页上可选的一个项目或全局作用域。
type MemoryProject struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Count   int    `json:"count"`
	Default bool   `json:"default"`
}

// MemoryEntry 是一条规则或指令文档。
type MemoryEntry struct {
	Path        string `json:"path"`
	FileName    string `json:"fileName"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Size        int64  `json:"size"`
}

// Memory 是规则/指令页要显示的全部内容。
type Memory struct {
	Instructions ConfigFile      `json:"instructions"`
	Projects     []MemoryProject `json:"projects"`
	Selected     string          `json:"selected"`
	Dir          string          `json:"dir"`
	Index        *ConfigFile     `json:"index"`
	Files        []MemoryEntry   `json:"files"`
}

// Memory 读规则/指令页：cwd 是默认工作目录（空是家目录），project 是要看的作用域（空或不在列表里时选第一个）。
func (s *Store) Memory(cwd, project string) Memory {
	return s.spec.memorySkills.memory(s, cwd, project)
}

func memoryEntry(path string, size int64, head []byte) MemoryEntry {
	text, _, _ := splitFront(string(head))
	meta := parseFront(text)
	typ := meta.get("type")
	if typ == "" {
		typ = meta.values["metadata"].fields["type"]
	}
	return MemoryEntry{
		Path: path, FileName: baseName(path), Name: meta.get("name"),
		Description: meta.get("description"), Type: typ, Size: size,
	}
}

func (s *Store) checkEditable(path string) error {
	return s.spec.memorySkills.checkEditable(s, path)
}

// ReadDocument 读规则/指令页上的一个文件。
func (s *Store) ReadDocument(path string) (Document, error) {
	if err := s.checkEditable(path); err != nil {
		return Document{}, err
	}
	return load(path, MaxText)
}

// WriteDocument 写规则/指令页上的一个文件，返回新内容的 SHA。expectedSHA 是读到时的 SHA（文件原来不存在时为空）；
// 文件在编辑期间被别人改过时返回 ErrConflict。force 为 true 时不比对，直接覆盖。
func (s *Store) WriteDocument(path, content, expectedSHA string, force bool) (string, error) {
	if err := s.checkEditable(path); err != nil {
		return "", err
	}
	if len(content) > MaxText {
		return "", locales.Err("cfgContentTooBig")
	}
	return s.storeFile(path, []byte(content), writeOptions{expectedSHA: expectedSHA, force: force})
}

// DeleteMemory 删一条规则文件。
func (s *Store) DeleteMemory(path string) error {
	if err := s.checkEditable(path); err != nil {
		return err
	}
	name := baseName(path)
	if s.spec.memorySkills.protectedMemory(s.Home(), path, name) {
		return locales.Err("cfgCantDelete")
	}
	return withConfigLock(s.Home(), path, func() error { return removeConfigFile(path) })
}

func removeConfigFile(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return locales.Err("cfgDeleteFailed", "reason", pathReason(err))
	}
	return nil
}
