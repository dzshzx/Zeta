package claudecfg

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Antigravity CLI（agy）的配置目录与映射：
//   - CLI 设置：~/.gemini/antigravity-cli/settings.json（agentMode、toolPermission、model、permissions）
//   - 全局定制：~/.gemini/config/{rules,skills,agents,mcp_config.json,skills.json}
//   - 工作区定制：<cwd>/AGENTS.md、<cwd>/GEMINI.md、<cwd>/.agents/{rules,skills}

func agySettingsPath(home string) string {
	return agystore.SettingsPath(agystore.Dir(home))
}

func agyConfigDir(home string) string {
	return agystore.ConfigDir(home)
}

func agyRulesDir(home string) string {
	return agyConfigDir(home) + "/rules"
}

func agySkillsDir(home string) string {
	return agyConfigDir(home) + "/skills"
}

func agyAgentsDir(home string) string {
	return agyConfigDir(home) + "/agents"
}

func agyMcpConfigPath(home string) string {
	return agystore.MCPConfigPath(home)
}

// AgyCommonTools 与 AgyOtherTools 是 Antigravity CLI 的权限资源动作列表（供工具权限页展示）。
var AgyCommonTools = []ToolInfo{
	tool("command", locales.M("toolAgyCommand"), "command(git status)"),
	tool("read_file", locales.M("toolAgyReadFile"), "read_file(/var/log)"),
	tool("write_file", locales.M("toolAgyWriteFile"), "write_file(src/)"),
	tool("read_url", locales.M("toolAgyReadUrl"), "read_url(github.com)"),
	tool("mcp", locales.M("toolAgyMcp"), "mcp(github/*)"),
}

var AgyOtherTools = []ToolInfo{
	tool("execute_url", locales.M("toolAgyExecuteUrl"), "execute_url(localhost:3000)"),
	tool("download_url", locales.M("toolAgyDownloadUrl"), "download_url(github.com)"),
	tool("unsandboxed", locales.M("toolAgyUnsandboxed"), "unsandboxed(docker)"),
}

// AgyBuiltinGroup 返回 agy 全部内置资源动作组成的权限分组（不含 mcp，避免一键开关影响 MCP 服务器规则）。
func AgyBuiltinGroup() PermissionGroup {
	var names []string
	for _, t := range append(slices.Clone(AgyCommonTools), AgyOtherTools...) {
		if t.Name == "mcp" {
			continue
		}
		names = append(names, t.Name)
	}
	return PermissionGroup{Tools: names}
}

func agyDefaultsOf(s *object) Defaults {
	agentMode, hasAgentMode := s.str("agentMode")
	return Defaults{
		Model:          nonBlank(s, "model"),
		PermissionMode: agyModeToZeta(strings.TrimSpace(agentMode), hasAgentMode),
		ToolPermission: cmp.Or(nonBlank(s, "toolPermission"), harnessdef.AgyToolRequestReview),
		Efforts:        []ModelEffort{},
	}
}

func agyDefaultsWithCatalog(s *object, cat agystore.ModelCatalog) Defaults {
	d := agyDefaultsOf(s)
	if d.Model == "" || len(cat.Models) == 0 {
		return d
	}
	if baseID, effort, known := cat.ResolveSetting(d.Model); known {
		d.Model = baseID
		d.Effort = effort
	}
	return d
}

func (st *Store) agyDefaults(ctx context.Context, s *object) Defaults {
	d := agyDefaultsOf(s)
	if d.Model == "" {
		return d
	}
	return agyDefaultsWithCatalog(s, st.agyCatalog(ctx))
}

// setAgyDefaultModel 设 Antigravity 默认模型；空串清除 model 键，非空时只写原生展示名到 settings.json 的 model 键。
func (st *Store) setAgyDefaultModel(ctx context.Context, baseID string) (Defaults, error) {
	baseID = strings.TrimSpace(baseID)
	return st.editDefaults(ctx, func(s *object) error {
		if baseID == "" {
			s.del("model")
			return nil
		}
		cat := st.agyCatalog(ctx)
		_, curEffort, _ := cat.ResolveSetting(nonBlank(s, "model"))
		label, _, ok := cat.SettingLabel(baseID, curEffort)
		if !ok {
			label = baseID
		}
		s.set("model", label)
		return nil
	})
}

// setAgyDefaultEffort 设 Antigravity 默认思考强度：只更新 settings.json 的 model 键为对应变体的原生展示名；空串恢复为无变体默认名。
func (st *Store) setAgyDefaultEffort(ctx context.Context, level string) (Defaults, error) {
	level = strings.TrimSpace(level)
	return st.editDefaults(ctx, func(s *object) error {
		raw := nonBlank(s, "model")
		cat := st.agyCatalog(ctx)
		baseID, _, known := cat.ResolveSetting(raw)
		if !known || baseID == "" {
			if level == "" {
				return nil
			}
			return locales.Err("errAgyConfigUnsupported")
		}
		if level == "" {
			if label, _, ok := cat.SettingLabel(baseID, ""); ok {
				s.set("model", label)
			} else {
				s.del("model")
			}
			return nil
		}
		if !cat.SupportsEffortLevel(baseID, level) {
			return locales.Err("errAgyConfigUnsupported")
		}
		label, _, ok := cat.SettingLabel(baseID, level)
		if !ok {
			return locales.Err("errAgyConfigUnsupported")
		}
		s.set("model", label)
		return nil
	})
}

// AgyDefaultModeFromSettings 从 ~/.gemini/antigravity-cli/settings.json 的 JSON 解析默认模式：只看 agentMode，
// 是 default、acceptEdits、plan、auto 之一；文件不是 JSON 或 agentMode 不认识时为空。
func AgyDefaultModeFromSettings(data []byte) string {
	var raw struct {
		AgentMode *string `json:"agentMode"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return ""
	}
	agentMode, hasAgentMode := "", false
	if raw.AgentMode != nil {
		agentMode, hasAgentMode = strings.TrimSpace(*raw.AgentMode), true
	}
	return agyModeToZeta(agentMode, hasAgentMode)
}

// AgyToolPermissionFromSettings 从 settings.json 的 JSON 解析默认工具放行；没写时是 agy 的默认 request-review，
// 文件不是 JSON 时为空。
func AgyToolPermissionFromSettings(data []byte) string {
	var raw struct {
		ToolPermission string `json:"toolPermission"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return ""
	}
	return cmp.Or(strings.TrimSpace(raw.ToolPermission), harnessdef.AgyToolRequestReview)
}

func agyModeToZeta(agentMode string, hasAgentMode bool) string {
	switch agentMode {
	case "accept-edits":
		return "acceptEdits"
	case "plan", "default", "auto":
		return agentMode
	case "":
		if hasAgentMode {
			return "default"
		}
		// 没写 agentMode 时 agy（CLI 1.5.7+）以 auto 启动；agy acp 新建会话不照这条默认走，
		// 报的是 default，所以这里按 auto 返回，由桥设过去。
		return "auto"
	}
	return ""
}

// applyAgyDefaultMode 把默认模式 mode 写成 agentMode；不认识的模式出错。toolPermission 不动。
func applyAgyDefaultMode(s *object, mode string) error {
	switch mode {
	case "acceptEdits":
		s.set("agentMode", "accept-edits")
	case "auto", "plan":
		s.set("agentMode", mode)
	case "default":
		// CLI 1.5.7+ 省略 agentMode 时默认以 auto 启动；显式写空串表示始终以 default 启动。
		s.set("agentMode", "")
	default:
		return locales.Err("errAgyConfigUnsupported")
	}
	return nil
}

// agyWorkspaceConfigDirs 是 Antigravity 工作区定制目录的查找优先级。
var agyWorkspaceConfigDirs = []string{".agents", ".agent", "_agents", "_agent"}

// agyMemory 把 agy 的全局规则（~/.gemini/config/rules）与工作区规则（<wsRoot>/AGENTS.md、<wsRoot>/.agents/rules 等）映射成记忆页结构。
func (s *Store) agyMemory(cwd, project string) Memory {
	home := s.Home()
	cwd = cmp.Or(cwd, home)
	wsRoot := agyWorkspaceRoot(cwd, home)

	globalDir := agyRulesDir(home)
	globalInstr := ConfigFile{Path: globalDir + "/AGENTS.md"}
	if _, size, ok := readHead(globalInstr.Path, 0); ok {
		globalInstr.Exists, globalInstr.Size = true, size
	}

	projects := []MemoryProject{}
	wsRules := ""
	if wsRoot != "" && wsRoot != home {
		wsRules = agyWorkspaceRulesDir(wsRoot)
		projects = append(projects, MemoryProject{
			Key:     wsRoot,
			Label:   wsRoot,
			Count:   countMarkdownFiles(wsRules, ""),
			Default: true,
		})
	}
	projects = append(projects, MemoryProject{
		Key:     "global",
		Label:   "~/.gemini/config/rules",
		Count:   countMarkdownFiles(globalDir, "AGENTS.md"),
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
		m.Dir = globalDir
		m.Files = listMarkdownEntries(globalDir, "AGENTS.md")
		if head, size, ok := readHead(resolve(home, ".gemini/GEMINI.md"), 4096); ok {
			m.Files = append(m.Files, memoryEntry(resolve(home, ".gemini/GEMINI.md"), size, head))
		}
	} else {
		if selected == wsRoot && wsRules != "" {
			m.Dir = wsRules
		} else {
			m.Dir = agyWorkspaceRulesDir(selected)
		}
		idx := s.workspaceInstructionsFile(selected)
		m.Index = &idx
		m.Files = listMarkdownEntries(m.Dir, "")
		if idx.Path == selected+"/AGENTS.md" {
			if head, size, ok := readHead(selected+"/GEMINI.md", 4096); ok {
				m.Files = append(m.Files, memoryEntry(selected+"/GEMINI.md", size, head))
			}
		}
	}
	return m
}

func agyWorkspaceConfigPath(wsRoot, rel string, wantDir bool) string {
	for _, dir := range agyWorkspaceConfigDirs {
		p := filepath.Join(wsRoot, dir, rel)
		if st, err := os.Stat(p); err == nil && (!wantDir || st.IsDir()) {
			return p
		}
	}
	return filepath.Join(wsRoot, ".agents", rel)
}

func agyWorkspaceRulesDir(wsRoot string) string {
	return agyWorkspaceConfigPath(wsRoot, "rules", true)
}

func agyWorkspaceRoot(cwd, home string) string {
	real, g := probeGit(cwd)
	if real == "" {
		return resolve(home, cwd)
	}
	return cmp.Or(canonicalRoot(g), real)
}

func (s *Store) workspaceInstructionsFile(wsRoot string) ConfigFile {
	agents := wsRoot + "/AGENTS.md"
	if _, size, ok := readHead(agents, 0); ok {
		return ConfigFile{Path: agents, Exists: true, Size: size}
	}
	gemini := wsRoot + "/GEMINI.md"
	if _, size, ok := readHead(gemini, 0); ok {
		return ConfigFile{Path: gemini, Exists: true, Size: size}
	}
	return ConfigFile{Path: agents}
}

func countMarkdownFiles(dir, skipName string) int {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entries {
		if !e.IsDir() && isMemoryFileName(e.Name()) && e.Name() != skipName {
			n++
		}
	}
	return n
}

func listMarkdownEntries(dir, skipName string) []MemoryEntry {
	entries, _ := os.ReadDir(dir)
	var out []MemoryEntry
	for _, e := range entries {
		name := e.Name()
		if name == skipName || !isMemoryFileName(name) {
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

func (s *Store) checkAgyEditable(path string) error {
	if path != resolve("/", path) {
		return locales.Err("cfgBadPath")
	}
	name := baseName(path)
	if !isMemoryFileName(name) {
		return locales.Err("cfgOnlyMemoryFiles")
	}
	dir := parentDir(path)
	if dir == agyRulesDir(s.Home()) {
		return nil
	}
	if name == "AGENTS.md" || name == "GEMINI.md" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return nil
		}
	}
	for _, d := range agyWorkspaceConfigDirs {
		if strings.HasSuffix(dir, "/"+d+"/rules") {
			return nil
		}
	}
	return locales.Err("cfgNotEditable")
}

func (s *Store) agySkills(cwd string) Skills {
	out := Skills{User: []Skill{}, Synced: []SyncedSkill{}}
	seen := map[string]bool{}

	skipDot := func(name string) bool { return strings.HasPrefix(name, ".") }
	primary := agySkillsDir(s.Home())
	for _, sk := range readSkillDir(primary, nil, skipDot) {
		seen[sk.Name] = true
		out.User = append(out.User, sk)
	}

	var extraDirs []string
	if wsRoot := agyWorkspaceRoot(cmp.Or(cwd, s.Home()), s.Home()); wsRoot != "" && wsRoot != s.Home() {
		extraDirs = append(extraDirs, wsRoot+"/.agents/skills")
		extraDirs = append(extraDirs, declaredSkillDirsFrom(wsRoot+"/.agents/skills.json", s.Home(), wsRoot)...)
		extraDirs = append(extraDirs, pluginSubdirs(wsRoot+"/.agents/plugins", nil, "skills")...)
	}
	extraDirs = append(extraDirs, resolve(s.Home(), ".agents/skills"))
	extraDirs = append(extraDirs, declaredSkillDirs(s.Home())...)
	extraDirs = append(extraDirs, s.enabledPluginSubdirs("skills")...)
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

func (s *Store) agyDisabledPlugins() map[string]bool {
	out := map[string]bool{}
	data, _, ok := readHead(agyConfigDir(s.Home())+"/config.json", 512*1024)
	if !ok {
		return out
	}
	var cfg struct {
		Plugins map[string]struct {
			Enabled *bool `json:"enabled"`
		} `json:"plugins"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return out
	}
	for name, p := range cfg.Plugins {
		if p.Enabled != nil && !*p.Enabled {
			out[name] = true
		}
	}
	return out
}

func (s *Store) enabledPluginSubdirs(sub string) []string {
	return pluginSubdirs(agyConfigDir(s.Home())+"/plugins", s.agyDisabledPlugins(), sub)
}

func pluginSubdirs(pluginsRoot string, disabled map[string]bool, sub string) []string {
	entries, err := os.ReadDir(pluginsRoot)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if disabled[e.Name()] || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(pluginsRoot, e.Name(), sub)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			dirs = append(dirs, p)
		}
	}
	slices.Sort(dirs)
	return dirs
}

func readSkillDir(root string, settings *object, skip func(string) bool) []Skill {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []Skill
	for _, e := range entries {
		name := e.Name()
		if skip != nil && skip(name) {
			continue
		}
		p := filepath.Join(root, name)
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			continue
		}
		sk := Skill{Name: name}
		if head, _, ok := readHead(p+"/SKILL.md", 8192); ok {
			sk.Valid = true
			text, _, _ := splitFront(string(head))
			meta := parseFront(text)
			sk.Title, sk.Description = meta.get("name"), meta.get("description")
		}
		sk.Enabled = settings == nil || skillOverride(settings, sk.Name, sk.Title) != "off"
		out = append(out, sk)
	}
	return out
}

func declaredSkillDirs(home string) []string {
	return declaredSkillDirsFrom(agyConfigDir(home)+"/skills.json", home, "")
}

func declaredSkillDirsFrom(manifestPath, home, relBase string) []string {
	data, _, ok := readHead(manifestPath, 512*1024)
	if !ok {
		return nil
	}
	var cfg struct {
		Entries []struct {
			Path string `json:"path"`
		} `json:"entries"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil
	}
	var dirs []string
	for _, e := range cfg.Entries {
		p := strings.TrimSpace(e.Path)
		if p == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			p = resolve(home, rest)
		} else if !strings.HasPrefix(p, "/") {
			if relBase == "" {
				continue
			}
			p = resolve(relBase, p)
		}
		dirs = append(dirs, p)
	}
	return dirs
}
