package claudecfg

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// OpenAI Codex CLI（codex）的配置目录与映射：
//   - 主配置：~/.codex/config.toml（model、model_reasoning_effort、model_context_window、approval_policy、sandbox_mode、mcp_servers.*）
//   - 全局指令与规则：~/.codex/AGENTS.md、~/.codex/rules/*.rules / *.md
//   - 技能与子代理：~/.codex/skills、~/.codex/agents
//   - 工作区定制：<wsRoot>/AGENTS.md、<wsRoot>/.agents/skills
//   - 模型缓存：~/.codex/models_cache.json

func codexDir(home string) string              { return resolve(home, ".codex") }
func codexSettingsPath(home string) string     { return codexDir(home) + "/config.toml" }
func codexInstructionsPath(home string) string { return codexDir(home) + "/AGENTS.md" }
func codexRulesDir(home string) string         { return codexDir(home) + "/rules" }
func codexSkillsDir(home string) string        { return codexDir(home) + "/skills" }
func codexAgentsDir(home string) string        { return codexDir(home) + "/agents" }
func codexModelsCachePath(home string) string  { return codexDir(home) + "/models_cache.json" }

var codexAgentKnown = []string{"name", "description", "model", "tools"}

func codexDefaultsOf(s *object) Defaults {
	approval := nonBlank(s, "approval_policy")
	sandbox := nonBlank(s, "sandbox_mode")
	return Defaults{
		Model:          nonBlank(s, "model"),
		Effort:         nonBlank(s, "model_reasoning_effort"),
		CompactWindow:  readCompactWindow(s, "model_context_window"),
		PermissionMode: harnessdef.CodexPolicyToMode(approval, sandbox),
		ApprovalPolicy: approval,
		SandboxMode:    sandbox,
		Efforts:        []ModelEffort{},
	}
}

// CodexDefaultModeFromConfig 从 ~/.codex/config.toml 原文解析 Codex 权限快捷档；文件无效或未设时返回空串。
func CodexDefaultModeFromConfig(data []byte) string {
	o, err := parseTOMLObject(data)
	if err != nil {
		return ""
	}
	return harnessdef.CodexPolicyToMode(nonBlank(o, "approval_policy"), nonBlank(o, "sandbox_mode"))
}

// applyCodexDefaultMode 把 Codex 原生快捷档（含旧别名）映射为 ~/.codex/config.toml 的 approval_policy + sandbox_mode。
// 空串表示清除两项，恢复 Codex 内置默认。
func applyCodexDefaultMode(s *object, mode string) error {
	if strings.TrimSpace(mode) == "" {
		s.del("approval_policy")
		s.del("sandbox_mode")
		return nil
	}
	approval, sandbox, ok := harnessdef.CodexModeToPolicy(mode)
	if !ok {
		return locales.Err("errConfigUnsupported", "tool", harnessdef.Codex.DisplayName())
	}
	s.set("approval_policy", approval)
	s.set("sandbox_mode", sandbox)
	return nil
}

func (st *Store) setCodexDefaultModel(ctx context.Context, model string) (Defaults, error) {
	model = strings.TrimSpace(model)
	return st.editDefaults(ctx, func(s *object) error {
		setOrDelete(s, "model", optional(model))
		return nil
	})
}

func (st *Store) setCodexDefaultEffort(ctx context.Context, level string) (Defaults, error) {
	level = strings.TrimSpace(level)
	return st.editDefaults(ctx, func(s *object) error {
		setOrDelete(s, "model_reasoning_effort", optional(level))
		return nil
	})
}

// codexModelCatalog 从 ~/.codex/models_cache.json 读取本地缓存的模型清单。
func (st *Store) codexModelCatalog(ctx context.Context) ModelCatalog {
	models := readCodexModelsCache(codexModelsCachePath(st.Home()))
	d, _ := st.localDefaults(ctx)
	return ModelCatalog{Models: models, Model: d.Model}
}

type codexCachedModel struct {
	Slug                     string            `json:"slug"`
	ID                       string            `json:"id"`
	DisplayName              string            `json:"display_name"`
	Name                     string            `json:"name"`
	Visibility               string            `json:"visibility"`
	SupportedReasoningLevels []json.RawMessage `json:"supported_reasoning_levels"`
}

func readCodexModelsCache(path string) []RelayModel {
	data, _, ok := readHead(path, 2<<20)
	if !ok || len(data) == 0 {
		return []RelayModel{}
	}
	var entries []codexCachedModel
	var wrapped struct {
		Models []codexCachedModel `json:"models"`
	}
	if json.Unmarshal(data, &wrapped) == nil && len(wrapped.Models) > 0 {
		entries = wrapped.Models
	} else if json.Unmarshal(data, &entries) != nil {
		return []RelayModel{}
	}
	out := make([]RelayModel, 0, len(entries))
	seen := map[string]bool{}
	for _, m := range entries {
		if v := strings.TrimSpace(m.Visibility); v != "" && !strings.EqualFold(v, "list") {
			continue
		}
		id := cmp.Or(strings.TrimSpace(m.Slug), strings.TrimSpace(m.ID))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		levels := parseCodexEffortLevels(m.SupportedReasoningLevels)
		supports := len(levels) > 0
		out = append(out, RelayModel{
			ID:                    id,
			DisplayName:           cmp.Or(strings.TrimSpace(m.DisplayName), strings.TrimSpace(m.Name), id),
			SupportsEffort:        &supports,
			SupportedEffortLevels: levels,
		})
	}
	return out
}

func parseCodexEffortLevels(raw []json.RawMessage) []string {
	var out []string
	for _, item := range raw {
		var s string
		if json.Unmarshal(item, &s) == nil {
			if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
				out = append(out, s)
			}
			continue
		}
		var obj struct {
			Effort          string `json:"effort"`
			ReasoningEffort string `json:"reasoning_effort"`
		}
		if json.Unmarshal(item, &obj) == nil {
			if lv := cmp.Or(strings.TrimSpace(obj.Effort), strings.TrimSpace(obj.ReasoningEffort)); lv != "" && !slices.Contains(out, lv) {
				out = append(out, lv)
			}
		}
	}
	return out
}

func isCodexRuleFileName(name string) bool {
	if isMemoryFileName(name) {
		return true
	}
	return strings.HasSuffix(name, ".rules") && len(name) > len(".rules") &&
		!strings.Contains(name, "/") && !strings.HasPrefix(name, ".") && !hasControl(name)
}

func countCodexRuleFiles(dir string) int {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entries {
		if !e.IsDir() && isCodexRuleFileName(e.Name()) {
			n++
		}
	}
	return n
}

func listCodexRuleEntries(dir string) []MemoryEntry {
	entries, _ := os.ReadDir(dir)
	out := []MemoryEntry{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !isCodexRuleFileName(name) {
			continue
		}
		p := dir + "/" + name
		if head, size, ok := readHead(p, 4096); ok {
			out = append(out, memoryEntry(p, size, head))
		}
	}
	slices.SortFunc(out, func(a, b MemoryEntry) int { return cmp.Compare(a.FileName, b.FileName) })
	return out
}

// codexMemory 把 Codex 的全局指令（~/.codex/AGENTS.md）、执行策略规则（~/.codex/rules）与工作区指令（<wsRoot>/AGENTS.md）映射成记忆页结构。
func (s *Store) codexMemory(cwd, project string) Memory {
	home := s.Home()
	cwd = cmp.Or(cwd, home)
	wsRoot := agyWorkspaceRoot(cwd, home)

	globalInstr := ConfigFile{Path: codexInstructionsPath(home)}
	if _, size, ok := readHead(globalInstr.Path, 0); ok {
		globalInstr.Exists, globalInstr.Size = true, size
	}
	rulesDir := codexRulesDir(home)

	projects := []MemoryProject{}
	if wsRoot != "" && wsRoot != home {
		projects = append(projects, MemoryProject{
			Key:     wsRoot,
			Label:   wsRoot,
			Count:   countMarkdownFiles(wsRoot+"/.agents/rules", ""),
			Default: true,
		})
	}
	projects = append(projects, MemoryProject{
		Key:     "global",
		Label:   "~/.codex/rules",
		Count:   countCodexRuleFiles(rulesDir),
		Default: false,
	})

	selected := projects[0].Key
	for _, p := range projects {
		if p.Key == project {
			selected = p.Key
			break
		}
	}

	m := Memory{
		Instructions: globalInstr,
		Projects:     projects,
		Selected:     selected,
	}
	if selected == "global" {
		m.Dir = rulesDir
		m.Files = listCodexRuleEntries(rulesDir)
	} else {
		m.Dir = selected + "/.agents/rules"
		idx := ConfigFile{Path: selected + "/AGENTS.md"}
		if _, size, ok := readHead(idx.Path, 0); ok {
			idx.Exists, idx.Size = true, size
		}
		m.Index = &idx
		m.Files = listMarkdownEntries(m.Dir, "")
	}
	return m
}

func (s *Store) checkCodexEditable(path string) error {
	if path != resolve("/", path) {
		return locales.Err("cfgBadPath")
	}
	home := s.Home()
	if path == codexInstructionsPath(home) {
		return nil
	}
	name := baseName(path)
	dir := parentDir(path)
	if dir == codexRulesDir(home) {
		if !isCodexRuleFileName(name) {
			return locales.Err("cfgOnlyMemoryFiles")
		}
		return nil
	}
	if !isMemoryFileName(name) {
		return locales.Err("cfgOnlyMemoryFiles")
	}
	if name == "AGENTS.md" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return nil
		}
	}
	if strings.HasSuffix(dir, "/.agents/rules") {
		return nil
	}
	return locales.Err("cfgNotEditable")
}

// codexSkills 扫描 ~/.codex/skills（用户技能）以及工作区/.agents/skills、~/.agents/skills、~/.codex/skills/.system（只读技能）。
func (s *Store) codexSkills(cwd string) Skills {
	out := Skills{User: []Skill{}, Synced: []SyncedSkill{}}
	seen := map[string]bool{}
	skipDot := func(name string) bool { return strings.HasPrefix(name, ".") }

	primary := codexSkillsDir(s.Home())
	for _, sk := range readSkillDir(primary, nil, skipDot) {
		seen[sk.Name] = true
		out.User = append(out.User, sk)
	}

	var extraDirs []string
	if wsRoot := agyWorkspaceRoot(cmp.Or(cwd, s.Home()), s.Home()); wsRoot != "" && wsRoot != s.Home() {
		extraDirs = append(extraDirs, wsRoot+"/.agents/skills")
	}
	extraDirs = append(extraDirs, resolve(s.Home(), ".agents/skills"))
	extraDirs = append(extraDirs, primary+"/.system")

	for _, d := range extraDirs {
		for _, sk := range readSkillDir(d, nil, skipDot) {
			if seen[sk.Name] {
				continue
			}
			seen[sk.Name] = true
			out.Synced = append(out.Synced, SyncedSkill{
				Name:        sk.Name,
				Description: sk.Description,
				Enabled:     true,
			})
		}
	}
	slices.SortFunc(out.User, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(out.Synced, func(a, b SyncedSkill) int { return cmp.Compare(a.Name, b.Name) })
	return out
}
