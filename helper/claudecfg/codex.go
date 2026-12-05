package claudecfg

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// OpenAI Codex CLI（codex）的配置目录与映射：
//   - 主配置：~/.codex/config.toml（model、model_reasoning_effort、approval_policy、sandbox_mode、mcp_servers.*）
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

// CodexCommonTools 与 CodexOtherTools 是 Codex CLI 的内置工具列表（供工具权限页展示）。
var CodexCommonTools = []ToolInfo{
	tool("exec_command", locales.M("toolAgyCommand"), "exec_command(git status)"),
	tool("apply_patch", locales.M("toolAgyWriteFile"), "apply_patch(src/)"),
	tool("web_search", locales.M("toolAgyReadUrl"), "web_search(golang)"),
	tool("view_image", locales.M("toolAgyReadFile"), "view_image(screenshot.png)"),
	tool("mcp", locales.M("toolAgyMcp"), "mcp(github/*)"),
}

var CodexOtherTools = []ToolInfo{
	tool("shell", locales.M("toolAgyCommand"), "shell(npm test)"),
	tool("file_change", locales.M("toolAgyWriteFile"), "file_change(README.md)"),
	tool("spawn_agent", locales.M("toolAgent"), "spawn_agent(reviewer)"),
}

// CodexBuiltinGroup 返回 Codex 全部内置工具组成的权限分组（不含 mcp）。
func CodexBuiltinGroup() PermissionGroup {
	var names []string
	for _, t := range append(slices.Clone(CodexCommonTools), CodexOtherTools...) {
		if t.Name == "mcp" {
			continue
		}
		names = append(names, t.Name)
	}
	return PermissionGroup{Tools: names}
}

var codexAgentKnown = []string{"name", "description", "model", "tools"}

func codexDefaultsOf(s *object) Defaults {
	return Defaults{
		Model:          nonBlank(s, "model"),
		Effort:         nonBlank(s, "model_reasoning_effort"),
		PermissionMode: codexModeToZeta(nonBlank(s, "approval_policy"), nonBlank(s, "sandbox_mode")),
		Efforts:        []ModelEffort{},
	}
}

// CodexDefaultModeFromConfig 从 ~/.codex/config.toml 原文解析 Zeta 权限模式；文件无效或未设时返回空串。
func CodexDefaultModeFromConfig(data []byte) string {
	o, err := parseTOMLObject(data)
	if err != nil {
		return ""
	}
	return codexModeToZeta(nonBlank(o, "approval_policy"), nonBlank(o, "sandbox_mode"))
}

func codexModeToZeta(approval, sandbox string) string {
	approval = strings.TrimSpace(approval)
	sandbox = strings.TrimSpace(sandbox)
	if approval == "" && sandbox == "" {
		return ""
	}
	switch {
	case sandbox == "danger-full-access" && approval == "never":
		return "bypassPermissions"
	case sandbox == "read-only":
		return "plan"
	case approval == "never":
		return "auto"
	case approval == "on-request":
		return "acceptEdits"
	case approval == "untrusted":
		return "default"
	case sandbox == "danger-full-access":
		return "bypassPermissions"
	default:
		return "default"
	}
}

// applyCodexDefaultMode 把 Zeta 的 5 档权限模式映射为 Codex 的 approval_policy + sandbox_mode。
// 空串表示清除两项，恢复 Codex 内置默认。
func applyCodexDefaultMode(s *object, mode string) error {
	switch mode {
	case "":
		s.del("approval_policy")
		s.del("sandbox_mode")
	case "default":
		s.set("approval_policy", "untrusted")
		s.set("sandbox_mode", "workspace-write")
	case "acceptEdits":
		s.set("approval_policy", "on-request")
		s.set("sandbox_mode", "workspace-write")
	case "plan":
		s.set("approval_policy", "on-request")
		s.set("sandbox_mode", "read-only")
	case "auto":
		s.set("approval_policy", "never")
		s.set("sandbox_mode", "workspace-write")
	case "bypassPermissions":
		s.set("approval_policy", "never")
		s.set("sandbox_mode", "danger-full-access")
	default:
		return locales.Err("errAgyConfigUnsupported")
	}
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

func (s *Store) codexPermissionsView(rs Rules, cwd, server string, tools []string) PermissionsView {
	v := PermissionsView{Rules: []RuleView{}, Builtin: []ToolView{}, Servers: []ServerView{}, ServerTools: []ToolView{}}
	for _, r := range rs {
		v.Rules = append(v.Rules, RuleView{r, codexRuleProblem(r.Text) != nil})
	}
	for i, t := range append(slices.Clone(CodexCommonTools), CodexOtherTools...) {
		v.Builtin = append(v.Builtin, ToolView{
			ToolInfo: t.in(s.lang), Rule: t.Name + "(*)", More: i >= len(CodexCommonTools),
		})
	}
	var seen []string
	for _, e := range s.mcpEntries(cwd) {
		if slices.Contains(seen, e.name) {
			continue
		}
		seen = append(seen, e.name)
		v.Servers = append(v.Servers, ServerView{
			Name: e.name, Rule: "mcp(" + e.name + "/*)", Scope: e.scope, OAuth: e.config.obj("oauth") != nil,
		})
	}
	if server != "" {
		focus := ServerView{Name: server, Rule: "mcp(" + server + "/*)"}
		if i := slices.IndexFunc(v.Servers, func(sv ServerView) bool { return sv.Name == server }); i >= 0 {
			focus = v.Servers[i]
		}
		v.Focus = &focus
		for _, t := range tools {
			v.ServerTools = append(v.ServerTools, ToolView{
				ToolInfo: ToolInfo{Name: t}, Rule: "mcp(" + server + "/" + t + ")",
			})
		}
	}
	return v
}

func codexRuleProblem(rule string) error {
	switch {
	case strings.TrimSpace(rule) == "":
		return locales.Err("cfgRuleEmpty")
	case rule != strings.TrimSpace(rule):
		return locales.Err("cfgRuleSpaces")
	case strings.ContainsAny(rule, "\n\r\t"):
		return locales.Err("cfgRuleNewline")
	}
	return nil
}
