package harnesscfg

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// Skill 是用户装的一个 Skill。
type Skill struct {
	Name        string `json:"name"`  // 文件夹名，也是 Skill 的名字
	Title       string `json:"title"` // SKILL.md 里写的 name
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	Valid       bool   `json:"valid"` // 有 SKILL.md
}

// SyncedSkill 是来自工作区、扩展清单或插件的只读 Skill。
type SyncedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// Skills 是 Skills 页的内容。
type Skills struct {
	User   []Skill       `json:"user"`
	Synced []SyncedSkill `json:"synced"`
}

func (s *Store) skillsRoot() string { return s.spec.paths.skillsDir(s.Home()) }

// Skills 读 Skills 页。
func (s *Store) Skills() Skills { return s.SkillsIn("") }

// SkillsIn 读 Skills 页（同时扫描 cwd 所属工作区的只读技能目录）。
func (s *Store) SkillsIn(cwd string) Skills {
	return s.spec.memorySkills.skills(s, cwd)
}

func (st *Store) checkSkillName(name string) error {
	if name == "" || strings.Contains(name, "/") || strings.HasPrefix(name, ".") || slices.Contains(st.spec.memorySkills.reservedSkills, name) || hasControl(name) {
		return locales.Err("cfgSkillBadName")
	}
	return nil
}

// SetSkillEnabled 切换 Skill 启停（经 harnessMemorySkills 适配器写回对应工具的原生配置）。
func (st *Store) SetSkillEnabled(s Skill, enabled bool) error {
	if !st.spec.Caps().SkillToggle || st.spec.memorySkills.setSkillEnabled == nil {
		return st.unsupportedConfigErr()
	}
	if err := st.checkSkillName(s.Name); err != nil {
		return err
	}
	return st.spec.memorySkills.setSkillEnabled(st, s, enabled)
}

// DeleteSkill 删掉一个 Skill 的文件夹（是链接就只删链接），顺带清理工具侧残留开关。
func (s *Store) DeleteSkill(name string) error {
	if err := s.checkSkillName(name); err != nil {
		return err
	}
	root := s.skillsRoot()
	err := withConfigLock(s.Home(), root, func() error {
		path := root + "/" + name
		st, err := os.Lstat(path)
		switch {
		case err != nil:
			return locales.Err("cfgSkillNotFound")
		case st.Mode()&os.ModeSymlink != 0:
			err = os.Remove(path)
		case st.IsDir():
			err = os.RemoveAll(path)
		default:
			return locales.Err("cfgSkillNotFound")
		}
		if err != nil {
			return locales.Err("cfgDeleteFailed", "reason", pathReason(err))
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !s.spec.Caps().SkillToggle || s.spec.memorySkills.cleanSkillConfig == nil {
		return nil
	}
	return s.spec.memorySkills.cleanSkillConfig(s, name)
}

// SkillImport 是装 Skill 的结果。Exists 为 true 时什么都没装：已经有同名的，要用户确认替换。
type SkillImport struct {
	Name                string `json:"name"`
	Exists              bool   `json:"exists"`
	ExistingDescription string `json:"existingDescription"`
	Replaced            bool   `json:"replaced"`
	Enabled             bool   `json:"enabled"`
}

// ImportSkill 从 ZIP 装一个 Skill：查过包、挑出 SKILL.md 那一层，先解到同级临时目录，再原子替换。
func (s *Store) ImportSkill(fileName string, zipData []byte, replace bool) (SkillImport, error) {
	pkg, err := openSkillZip(zipData, fileName, s.spec.DisplayName())
	if err != nil {
		return SkillImport{}, err
	}
	root := s.skillsRoot()
	var out SkillImport
	err = withConfigLock(s.Home(), root, func() error {
		dest := root + "/" + pkg.name
		_, statErr := os.Lstat(dest)
		if statErr == nil && !replace {
			out = SkillImport{Name: pkg.name, Exists: true}
			if head, _, ok := readHead(dest+"/SKILL.md", 8192); ok {
				text, _, _ := splitFront(string(head))
				out.ExistingDescription = parseFront(text).get("description")
			}
			return nil
		}
		if err := os.MkdirAll(root, 0o777); err != nil {
			return locales.Err("cfgMkdirFailed", "reason", pathReason(err))
		}
		stage, err := os.MkdirTemp(filepath.Dir(root), ".zeta-skill-")
		if err != nil {
			return locales.Err("cfgMkdirFailed", "reason", pathReason(err))
		}
		defer os.RemoveAll(stage)
		if err := os.Chmod(stage, 0o755); err != nil {
			return locales.Err("cfgMkdirFailed", "reason", pathReason(err))
		}
		if err := pkg.unpack(stage); err != nil {
			return err
		}
		replaced := statErr == nil
		old := ""
		if replaced {
			old = stage + ".old"
			if err := os.Rename(dest, old); err != nil {
				return locales.Err("cfgSkillReplaceOld")
			}
			defer os.RemoveAll(old)
		}
		if err := os.Rename(stage, dest); err != nil {
			if old != "" {
				_ = os.Rename(old, dest)
			}
			return locales.Err("cfgSkillReplaceNew")
		}
		out = SkillImport{Name: pkg.name, Replaced: replaced}
		return nil
	})
	if err != nil {
		return SkillImport{}, err
	}
	if out.Exists {
		return out, nil
	}
	out.Enabled = true
	if s.spec.memorySkills.skillEnabled != nil {
		out.Enabled = s.spec.memorySkills.skillEnabled(s, pkg.name)
	}
	return out, nil
}
