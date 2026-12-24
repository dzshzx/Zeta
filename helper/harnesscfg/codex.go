package harnesscfg

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// OpenAI Codex CLI（codex）的配置目录与映射：
//   - 主配置：~/.codex/config.toml（model、model_reasoning_effort、model_context_window、approval_policy、approvals_reviewer、sandbox_mode、mcp_servers.*）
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

var codexAgentKnown = []string{"name", "description", "model", "model_reasoning_effort", "developer_instructions"}

func readPositiveInt64(s *object, key string) int64 {
	if n, ok := s.vals[key].(json.Number); ok {
		if v, err := strconv.ParseInt(n.String(), 10, 64); err == nil && v > 0 {
			return v
		}
	}
	return 0
}

func codexDefaultsOf(s *object, entries []codexCachedModel, relayModel string, relayActive bool) Defaults {
	w := codexWindow(s, entries, relayModel)
	d := Defaults{
		AutoCompactChoices:         codexCompactChoices(w.effective),
		Model:                      cmp.Or(relayModel, nonBlank(s, "model")),
		Effort:                     nonBlank(s, "model_reasoning_effort"),
		CompactWindow:              w.configured,
		CompactWindowMin:           w.minimum,
		PermissionMode:             harnessdef.CodexModeConfig,
		PermissionFields:           codexPermissionFields(s, codexAutoReviewEligible(s, relayActive)),
		AutoCompactTokenLimit:      readPositiveInt64(s, codexLimitKey),
		AutoCompactTokenLimitScope: nonBlank(s, "model_auto_compact_token_limit_scope"),
		Speed:                      codexSpeedOf(s),
		Efforts:                    []ModelEffort{},
	}
	d.AutoCompactPercent = validCompactPercent(s, w.effective)
	return d
}

// codexSpeedOf 是配置里的速度档（service_tier）；没设或不是速度档（如 flex）时是空串。
func codexSpeedOf(s *object) string {
	v, _ := sessionproto.NormalizeSpeed(nonBlank(s, "service_tier"))
	return v
}

// CodexDefaultSpeedFromConfig 从 ~/.codex/config.toml 原文读新对话默认的速度档；文件无效或未设时返回空串。
func CodexDefaultSpeedFromConfig(data []byte) string {
	o, err := parseTOMLObject(data)
	if err != nil {
		return ""
	}
	return codexSpeedOf(o)
}

// CodexConfigPermissions 保存 ~/.codex/config.toml 解析后的权限字段及默认自动审核资格，
// 供对话层在覆盖单次沙箱/审批策略时准确重算隐式 approvals_reviewer。
type CodexConfigPermissions struct {
	Fields             map[string]string
	ExplicitReviewer   bool
	AutoReviewEligible bool
}

// DefaultCodexConfigPermissions 返回 ~/.codex/config.toml 不存在时的默认权限与资格（默认官方端点允许按合规条件推导出 auto_review）。
func DefaultCodexConfigPermissions() CodexConfigPermissions {
	return CodexConfigPermissions{
		Fields:             maps.Clone(harnessdef.CodexPermissionDefaults),
		AutoReviewEligible: true,
	}
}

func codexAutoReviewEligible(s *object, relayActive bool) bool {
	if relayActive {
		return false
	}
	if s == nil {
		return true
	}
	if !usage.IsOfficialOpenAIProvider(nonBlank(s, "model_provider")) {
		return false
	}
	baseURL := nonBlank(s, "openai_base_url")
	if baseURL == "" {
		if providers := s.obj("model_providers"); providers != nil {
			if openai := providers.obj("openai"); openai != nil {
				baseURL = nonBlank(openai, "base_url")
			}
		}
	}
	if !sessionproto.IsOfficialOpenAIBaseURL(baseURL) {
		return false
	}
	if features := s.obj("features"); features != nil {
		if v, ok := features.vals["guardian_approval"].(bool); ok && !v {
			return false
		}
	}
	return true
}

// codexPermissionFields 是审批策略、审批方和沙箱现在生效的值。不认识的值原样给出，界面照原文显示，选一个就写回能用的。
func codexPermissionFields(s *object, eligible bool) map[string]string {
	return harnessdef.CodexPermissionsWithDefault(s.vals[harnessdef.CodexKeyApproval], nonBlank(s, harnessdef.CodexKeyReviewer),
		nonBlank(s, harnessdef.CodexKeySandbox), nonBlank(s, harnessdef.CodexKeyProfile), eligible)
}

// ParseCodexConfigPermissions 从 ~/.codex/config.toml 原文解析生效三项权限、是否显式指定审批方与自动审核资格。
func ParseCodexConfigPermissions(data []byte) CodexConfigPermissions {
	o, err := parseTOMLObject(data)
	if err != nil {
		return CodexConfigPermissions{}
	}
	eligible := codexAutoReviewEligible(o, false)
	return CodexConfigPermissions{
		Fields:             codexPermissionFields(o, eligible),
		ExplicitReviewer:   nonBlank(o, harnessdef.CodexKeyReviewer) != "",
		AutoReviewEligible: eligible,
	}
}

// setCodexPermission 写一项权限。配置里另选了权限档时跟着沙箱改，它优先于 sandbox_mode，不改就不生效。
func setCodexPermission(s *object, key, value string) {
	s.set(key, value)
	if key == harnessdef.CodexKeySandbox && nonBlank(s, harnessdef.CodexKeyProfile) != "" {
		s.set(harnessdef.CodexKeyProfile, harnessdef.CodexSandboxProfiles[value])
	}
}

func (st *Store) setCodexDefaultModel(ctx context.Context, model string) (Defaults, error) {
	model = strings.TrimSpace(model)
	return st.editCodexWindow(func(s *object, _ int64) error {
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
	models, defModel := codexCachedCatalog(st.Home())
	s, _ := st.readSettings()
	d := ModelCatalog{Models: models, Model: nonBlank(s, "model"), Effort: nonBlank(s, "model_reasoning_effort")}
	// 未配置时优先采用缓存中标记为默认的可见模型，否则与 Codex 的 mark_default_by_picker_visibility 一致取首个可见模型。
	if d.Model == "" && len(models) != 0 {
		d.Model = cmp.Or(defModel, models[0].ID)
	}
	return d
}

type codexCachedModel struct {
	ContextWindow            json.RawMessage           `json:"context_window"`
	MaxContextWindow         json.RawMessage           `json:"max_context_window"`
	Priority                 int                       `json:"priority"`
	DefaultEffort            string                    `json:"default_reasoning_level"`
	Slug                     string                    `json:"slug"`
	ID                       string                    `json:"id"`
	DisplayName              string                    `json:"display_name"`
	Name                     string                    `json:"name"`
	Visibility               string                    `json:"visibility"`
	IsDefault                bool                      `json:"is_default"`
	IsDefaultCamel           bool                      `json:"isDefault"`
	SupportedReasoningLevels []json.RawMessage         `json:"supported_reasoning_levels"`
	ServiceTiers             sessionproto.ServiceTiers `json:"service_tiers"`
}

func (m codexCachedModel) modelID() string {
	return cmp.Or(strings.TrimSpace(m.Slug), strings.TrimSpace(m.ID))
}
func (m codexCachedModel) visible() bool {
	v := strings.TrimSpace(m.Visibility)
	return v == "" || strings.EqualFold(v, "list")
}
func (m codexCachedModel) isDefault() bool {
	return m.IsDefault || m.IsDefaultCamel
}

func codexModelEntries(home string) []codexCachedModel {
	data, _, ok := readHead(codexModelsCachePath(home), 2<<20)
	if !ok || len(data) == 0 {
		return nil
	}
	var entries []codexCachedModel
	var wrapped struct {
		Models []codexCachedModel `json:"models"`
	}
	if json.Unmarshal(data, &wrapped) == nil && len(wrapped.Models) > 0 {
		entries = wrapped.Models
	} else if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	slices.SortStableFunc(entries, func(a, b codexCachedModel) int { return cmp.Compare(a.Priority, b.Priority) })
	return entries
}

// CodexCachedModels 是首轮前供对话和模型目录共用的可见模型清单。
func CodexCachedModels(home string) []RelayModel {
	models, _ := codexCachedCatalog(home)
	return models
}

func codexCachedCatalog(home string) ([]RelayModel, string) {
	entries := codexModelEntries(home)
	out := make([]RelayModel, 0, len(entries))
	seen := map[string]bool{}
	var defModel string
	for _, m := range entries {
		if !m.visible() {
			continue
		}
		id := m.modelID()
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if m.isDefault() && defModel == "" {
			defModel = id
		}
		levels := parseCodexEffortLevels(m.SupportedReasoningLevels)
		supports := len(levels) > 0
		out = append(out, RelayModel{
			ID: id, DefaultEffort: m.DefaultEffort,
			DisplayName:           cmp.Or(strings.TrimSpace(m.DisplayName), strings.TrimSpace(m.Name), id),
			SupportsEffort:        &supports,
			SupportedEffortLevels: levels,
			SpeedTiers:            m.ServiceTiers.Speeds(),
		})
	}
	return out, defModel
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

// codexSkillDisabledMap 从 ~/.codex/config.toml 的 [[skills.config]] 提取被显式禁用的路径和名称。
func codexSkillDisabledMap(cfg *object) (disabledPaths, disabledNames map[string]bool) {
	disabledPaths = map[string]bool{}
	disabledNames = map[string]bool{}
	if cfg == nil {
		return disabledPaths, disabledNames
	}
	skillsObj := cfg.obj("skills")
	if skillsObj == nil {
		return disabledPaths, disabledNames
	}
	list, _ := skillsObj.vals["config"].([]any)
	for _, raw := range list {
		item, ok := raw.(*object)
		if !ok {
			continue
		}
		enabled, hasEnabled := item.vals["enabled"].(bool)
		if !hasEnabled {
			continue
		}
		if p := nonBlank(item, "path"); p != "" {
			clean := filepath.Clean(p)
			if !enabled {
				disabledPaths[clean] = true
			} else {
				delete(disabledPaths, clean)
			}
		}
		if n := nonBlank(item, "name"); n != "" {
			if !enabled {
				disabledNames[n] = true
			} else {
				delete(disabledNames, n)
			}
		}
	}
	return disabledPaths, disabledNames
}

func isCodexSkillEnabled(dir, name, title string, disabledPaths, disabledNames map[string]bool) bool {
	if disabledPaths[filepath.Clean(filepath.Join(dir, name, "SKILL.md"))] {
		return false
	}
	if disabledNames[name] || (title != "" && disabledNames[title]) {
		return false
	}
	return true
}

func (st *Store) codexSkillEnabled(name string) bool {
	disabledPaths, disabledNames := codexSkillDisabledMap(st.lenientSettings())
	return isCodexSkillEnabled(codexSkillsDir(st.Home()), name, "", disabledPaths, disabledNames)
}

func codexSkillConfigMatcher(s Skill, skillPath string) func(*object) bool {
	return func(item *object) bool {
		if p := nonBlank(item, "path"); p != "" && filepath.Clean(p) == skillPath {
			return true
		}
		n := nonBlank(item, "name")
		return n != "" && (n == s.Name || (s.Title != "" && n == s.Title))
	}
}

func removeCodexSkillEntries(cfg *object, matches func(*object) bool) {
	skillsObj := cfg.obj("skills")
	if skillsObj == nil {
		return
	}
	list, _ := skillsObj.vals["config"].([]any)
	if len(list) == 0 {
		return
	}
	kept := make([]any, 0, len(list))
	for _, raw := range list {
		if item, ok := raw.(*object); ok && matches(item) {
			continue
		}
		kept = append(kept, raw)
	}
	if len(kept) > 0 {
		skillsObj.set("config", kept)
		return
	}
	skillsObj.del("config")
	if skillsObj.len() == 0 {
		cfg.del("skills")
	}
}

func disableCodexSkillEntry(cfg *object, s Skill, skillPath string, matches func(*object) bool) {
	skillsObj := cfg.obj("skills")
	if skillsObj == nil {
		skillsObj = newObject()
		cfg.set("skills", skillsObj)
	}
	list, _ := skillsObj.vals["config"].([]any)
	updated := false
	for _, raw := range list {
		if item, ok := raw.(*object); ok && matches(item) {
			item.set("enabled", false)
			updated = true
		}
	}
	if !updated {
		entry := newObject()
		if _, statErr := os.Stat(skillPath); statErr == nil {
			entry.set("path", skillPath)
		} else {
			entry.set("name", s.Name)
		}
		entry.set("enabled", false)
		list = append(slices.Clone(list), entry)
	}
	skillsObj.set("config", list)
}

func (st *Store) setCodexSkillEnabled(s Skill, enabled bool) error {
	skillPath := filepath.Clean(filepath.Join(codexSkillsDir(st.Home()), s.Name, "SKILL.md"))
	matches := codexSkillConfigMatcher(s, skillPath)
	_, err := st.updateSettings(func(cfg *object) error {
		if enabled {
			removeCodexSkillEntries(cfg, matches)
			return nil
		}
		disableCodexSkillEntry(cfg, s, skillPath, matches)
		return nil
	})
	return err
}

func (st *Store) cleanCodexSkillConfig(name string) error {
	return st.setCodexSkillEnabled(Skill{Name: name}, true)
}

// codexSkills 扫描 ~/.codex/skills（用户技能）以及工作区/.agents/skills、~/.agents/skills、~/.codex/skills/.system（只读技能）。
func (s *Store) codexSkills(cwd string) Skills {
	disabledPaths, disabledNames := codexSkillDisabledMap(s.lenientSettings())
	out := Skills{User: []Skill{}, Synced: []SyncedSkill{}}
	seen := map[string]bool{}
	skipDot := func(name string) bool { return strings.HasPrefix(name, ".") }

	primary := codexSkillsDir(s.Home())
	for _, sk := range readSkillDir(primary, nil, skipDot) {
		sk.Enabled = isCodexSkillEnabled(primary, sk.Name, sk.Title, disabledPaths, disabledNames)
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
				Enabled:     isCodexSkillEnabled(d, sk.Name, sk.Title, disabledPaths, disabledNames),
			})
		}
	}
	slices.SortFunc(out.User, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(out.Synced, func(a, b SyncedSkill) int { return cmp.Compare(a.Name, b.Name) })
	return out
}
