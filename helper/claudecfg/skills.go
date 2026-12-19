package claudecfg

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// ~/.claude/skills 下每个含 SKILL.md 的文件夹是一个 Skill。开关写的是 Claude Code 自己的设置：settings.json 的
// skillOverrides（关掉是 "off"），和它的 /skills 菜单一样，文件不动。账号同步的 Skill 在 ~/.claude/skills/synced，
// 由 Claude Code 从 claude.ai 拉下来，只列出来。

// Skill 是用户装的一个 Skill。
type Skill struct {
	Name        string `json:"name"`  // 文件夹名，也是 Skill 的名字（/名字、skillOverrides 的键）
	Title       string `json:"title"` // SKILL.md 里写的 name
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	Valid       bool   `json:"valid"` // 有 SKILL.md
}

// SyncedSkill 是账号同步的一个 Skill。
type SyncedSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// Command 是 ~/.claude/commands/ 或 <project>/.claude/commands/ 下的一个自定义斜杠命令。
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       string `json:"scope"` // "user" | "project"
	File        string `json:"file"`
}

// Skills 是 Skills 页的内容。
type Skills struct {
	User     []Skill       `json:"user"`
	Synced   []SyncedSkill `json:"synced"`
	Project  []Skill       `json:"project,omitempty"`  // 项目级 .claude/skills/
	Commands []Command     `json:"commands,omitempty"` // 用户级 ~/.claude/commands/ 与项目级 .claude/commands/
}

func (s *Store) skillsRoot() string { return s.spec.paths.skillsDir(s.Home()) }

// Skills 读 Skills 页。
func (s *Store) Skills() Skills { return s.SkillsIn("") }

// SkillsIn 读 Skills 页（agy 下同时扫描 cwd 所属工作区的 .agents/skills）。
func (s *Store) SkillsIn(cwd string) Skills {
	return s.spec.memorySkills.skills(s, cwd)
}

func (s *Store) claudeSkills(cwd string) Skills {
	settings := s.lenientSettings()
	root := s.skillsRoot()
	out := Skills{
		User:   readSkillDir(root, settings, func(name string) bool { return name == "synced" }),
		Synced: []SyncedSkill{},
	}
	if out.User == nil {
		out.User = []Skill{}
	}
	manifests, _ := filepath.Glob(root + "/synced/*/manifest.json")
	slices.Sort(manifests)
	seen := map[string]bool{}
	for _, path := range manifests {
		data, _, ok := readHead(path, 4<<20)
		if !ok {
			continue
		}
		var manifest struct {
			Skills []struct{ Name, Description string }
		}
		if json.Unmarshal(data, &manifest) != nil {
			continue
		}
		for _, m := range manifest.Skills {
			if m.Name == "" || seen[m.Name] {
				continue
			}
			seen[m.Name] = true
			out.Synced = append(out.Synced, SyncedSkill{m.Name, m.Description, skillOverride(settings, m.Name) != "off"})
		}
	}
	slices.SortFunc(out.User, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(out.Synced, func(a, b SyncedSkill) int { return cmp.Compare(a.Name, b.Name) })

	cmds := readCommandDir(commandsDir(s.Home()), "user")
	if strings.TrimSpace(cwd) != "" {
		if wsRoot := claudeWorkspaceRoot(cwd, s.Home()); wsRoot != "" && wsRoot != s.Home() {
			projSkills := readSkillDir(wsRoot+"/.claude/skills", settings, func(name string) bool { return strings.HasPrefix(name, ".") })
			slices.SortFunc(projSkills, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
			if len(projSkills) > 0 {
				out.Project = projSkills
			}
			cmds = append(cmds, readCommandDir(wsRoot+"/.claude/commands", "project")...)
		}
	}
	if len(cmds) > 0 {
		slices.SortFunc(cmds, func(a, b Command) int {
			if c := cmp.Compare(a.Name, b.Name); c != 0 {
				return c
			}
			return cmp.Compare(a.Scope, b.Scope)
		})
		out.Commands = cmds
	}
	return out
}

func readCommandDir(dir, scope string) []Command {
	var out []Command
	for _, rel := range agentFiles(dir, "", 0) {
		head, _, ok := readHead(dir+"/"+rel, 8192)
		if !ok {
			continue
		}
		text, _, _ := splitFront(string(head))
		meta := parseFront(text)
		name := strings.TrimSuffix(rel, ".md")
		name = strings.ReplaceAll(name, "/", ":")
		out = append(out, Command{
			Name:        name,
			Description: meta.get("description"),
			Scope:       scope,
			File:        rel,
		})
	}
	return out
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

func (st *Store) claudeSkillEnabled(name string) bool {
	return skillOverride(st.lenientSettings(), name) != "off"
}

func (st *Store) setClaudeSkillEnabled(s Skill, enabled bool) error {
	_, err := st.updateSettings(func(settings *object) error {
		existing := settings.obj("skillOverrides")
		overrides := existing
		if overrides == nil {
			overrides = newObject()
		}
		if enabled {
			for _, n := range []string{s.Title, s.Name} {
				if v, _ := overrides.str(n); n != "" && v == "off" {
					overrides.del(n)
				}
			}
		} else {
			overrides.set(s.Name, "off")
		}
		if existing == nil && overrides.len() > 0 {
			settings.set("skillOverrides", overrides)
		}
		return nil
	})
	return err
}

func (s *Store) cleanClaudeSkillConfig(name string) error {
	_, err := s.updateSettings(func(settings *object) error {
		if o := settings.obj("skillOverrides"); o != nil {
			o.del(name)
		}
		return nil
	})
	return err
}

// DeleteSkill 删掉一个 Skill 的文件夹（是链接就只删链接），顺带清掉它的 skillOverrides 项。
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

// SkillImport 是装 Skill 的结果。Exists 为 true 时什么都没装：已经有同名的，要用户确认替换（ExistingDescription 是原来那个的说明）。
type SkillImport struct {
	Name                string `json:"name"`
	Exists              bool   `json:"exists"`
	ExistingDescription string `json:"existingDescription"`
	Replaced            bool   `json:"replaced"`
	Enabled             bool   `json:"enabled"` // 装好了，但 skillOverrides 里停着它时为 false
}

// ImportSkill 从 ZIP 装一个 Skill：查过包、挑出 SKILL.md 那一层，先解到 ~/.claude 下的临时目录，再整个换上去。
// fileName 是 ZIP 的文件名（认不出名字时用它）；replace 为 true 时替换同名的。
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
