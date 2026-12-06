package claudecfg

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// AgyOrchestrator 是 Antigravity 规划/执行双模型配置（settings.json 的 orchestrator）。
// Planner/Executor 为写入 settings.json 的原生展示名，其余四个字段为按模型目录解析出的基础模型与思考强度。
type AgyOrchestrator struct {
	Planner        string `json:"planner"`
	Executor       string `json:"executor"`
	PlannerModel   string `json:"plannerModel,omitempty"`
	PlannerEffort  string `json:"plannerEffort,omitempty"`
	ExecutorModel  string `json:"executorModel,omitempty"`
	ExecutorEffort string `json:"executorEffort,omitempty"`
}

// AgyOrchestratorPatch 用于局部更新规划/执行双模型；两个角色互不覆盖，支持结构化模型/思考强度或原始展示名。
type AgyOrchestratorPatch struct {
	Planner        *string `json:"planner,omitempty"`
	Executor       *string `json:"executor,omitempty"`
	PlannerModel   *string `json:"plannerModel,omitempty"`
	PlannerEffort  *string `json:"plannerEffort,omitempty"`
	ExecutorModel  *string `json:"executorModel,omitempty"`
	ExecutorEffort *string `json:"executorEffort,omitempty"`
}

// AgySandboxProxy 是终端沙箱代理配置；读取时不返回密码明文，只返回 HasPassword。
type AgySandboxProxy struct {
	HTTP        string `json:"http"`
	HTTPS       string `json:"https"`
	NoProxy     string `json:"noProxy"`
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
}

// AgyGCP 是 Antigravity 的 GCP 项目与区域配置（settings.json 的 gcp）。
type AgyGCP struct {
	Project  string `json:"project"`
	Location string `json:"location"`
}

// AgySettings 是 ~/.gemini/antigravity-cli/settings.json 中面向用户的专有设置视图。
type AgySettings struct {
	ToolPermission          string          `json:"toolPermission"`
	EnableTerminalSandbox   bool            `json:"enableTerminalSandbox"`
	AllowNonWorkspaceAccess bool            `json:"allowNonWorkspaceAccess"`
	ArtifactReviewPolicy    string          `json:"artifactReviewPolicy"`
	UseG1Credits            bool            `json:"useG1Credits"`
	QueuedMessages          string          `json:"queuedMessages"`
	Orchestrator            AgyOrchestrator `json:"orchestrator"`
	SandboxProxy            AgySandboxProxy `json:"sandboxProxy"`
	TrustedWorkspaces       []string        `json:"trustedWorkspaces"`
	CustomModelsConfig      string          `json:"customModelsConfig"`
	GCP                     AgyGCP          `json:"gcp"`
}

// AgySandboxProxyPatch 用于局部更新 sandboxProxy；Password 为空且 ClearPassword 为假时保留原密码。
type AgySandboxProxyPatch struct {
	HTTP          *string `json:"http,omitempty"`
	HTTPS         *string `json:"https,omitempty"`
	NoProxy       *string `json:"noProxy,omitempty"`
	Username      *string `json:"username,omitempty"`
	Password      *string `json:"password,omitempty"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
}

// AgySettingsPatch 用于局部更新 ~/.gemini/antigravity-cli/settings.json（非空指针字段才改动）。
type AgySettingsPatch struct {
	ToolPermission          *string               `json:"toolPermission,omitempty"`
	EnableTerminalSandbox   *bool                 `json:"enableTerminalSandbox,omitempty"`
	AllowNonWorkspaceAccess *bool                 `json:"allowNonWorkspaceAccess,omitempty"`
	ArtifactReviewPolicy    *string               `json:"artifactReviewPolicy,omitempty"`
	UseG1Credits            *bool                 `json:"useG1Credits,omitempty"`
	QueuedMessages          *string               `json:"queuedMessages,omitempty"`
	Orchestrator            *AgyOrchestratorPatch `json:"orchestrator,omitempty"`
	SandboxProxy            *AgySandboxProxyPatch `json:"sandboxProxy,omitempty"`
	TrustedWorkspaces       *[]string             `json:"trustedWorkspaces,omitempty"`
	CustomModelsConfig      *string               `json:"customModelsConfig,omitempty"`
	GCP                     *AgyGCP               `json:"gcp,omitempty"`
}

// AgyOrchestratorDraft 是完整草稿提交里的双模型编排配置。
type AgyOrchestratorDraft struct {
	PlannerModel   string `json:"plannerModel"`
	PlannerEffort  string `json:"plannerEffort"`
	ExecutorModel  string `json:"executorModel"`
	ExecutorEffort string `json:"executorEffort"`
}

// AgySandboxProxyDraft 是完整草稿提交里的终端沙箱代理配置；Password 留空且 ClearPassword 为假时保留原密码。
type AgySandboxProxyDraft struct {
	HTTP          string `json:"http"`
	HTTPS         string `json:"https"`
	NoProxy       string `json:"noProxy"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"`
	ClearPassword bool   `json:"clearPassword,omitempty"`
}

// AgySettingsDraft 是设置页的整页结构化草稿：带着打开时读到的 AgySettings 提交时只写改过的字段（SaveAgySettingsFrom），
// 不带时整页写入（SaveAgySettings，旧客户端）；两种都保留未知键以及 nil 的 ToolPermission。
type AgySettingsDraft struct {
	ToolPermission          *string              `json:"toolPermission,omitempty"`
	EnableTerminalSandbox   bool                 `json:"enableTerminalSandbox"`
	AllowNonWorkspaceAccess bool                 `json:"allowNonWorkspaceAccess"`
	ArtifactReviewPolicy    string               `json:"artifactReviewPolicy"`
	UseG1Credits            bool                 `json:"useG1Credits"`
	QueuedMessages          string               `json:"queuedMessages"`
	Orchestrator            AgyOrchestratorDraft `json:"orchestrator"`
	SandboxProxy            AgySandboxProxyDraft `json:"sandboxProxy"`
	TrustedWorkspaces       []string             `json:"trustedWorkspaces"`
	CustomModelsConfig      string               `json:"customModelsConfig"`
	GCP                     AgyGCP               `json:"gcp"`
}

type catalogLoader func() agystore.ModelCatalog

// ReadAgySettings 读取 ~/.gemini/antigravity-cli/settings.json 的 Antigravity 专有设置。
func (s *Store) ReadAgySettings(ctx context.Context) (AgySettings, error) {
	path := agySettingsPath(s.home)
	raw, err := s.readJSONMap(path)
	if err != nil {
		return AgySettings{}, err
	}
	return parseAgySettings(raw, func() agystore.ModelCatalog { return s.agyCatalog(ctx) }), nil
}

// UpdateAgySettings 按 patch 局部更新 ~/.gemini/antigravity-cli/settings.json，保留未知字段。
func (s *Store) UpdateAgySettings(ctx context.Context, patch AgySettingsPatch) (AgySettings, error) {
	return s.mutateAgySettings(ctx, func(raw map[string]any, loadCatalog catalogLoader) error {
		return applyAgySettingsPatch(raw, loadCatalog, patch)
	})
}

// SaveAgySettings 直接按结构化完整草稿校验并写入 ~/.gemini/antigravity-cli/settings.json，保留未知字段与未提交的 ToolPermission。
func (s *Store) SaveAgySettings(ctx context.Context, draft AgySettingsDraft) (AgySettings, error) {
	return s.mutateAgySettings(ctx, func(raw map[string]any, loadCatalog catalogLoader) error {
		return applyAgySettingsDraft(raw, loadCatalog, draft)
	})
}

func (s *Store) mutateAgySettings(ctx context.Context, apply func(map[string]any, catalogLoader) error) (AgySettings, error) {
	path := agySettingsPath(s.home)
	var (
		once sync.Once
		cat  agystore.ModelCatalog
	)
	loadCatalog := func() agystore.ModelCatalog {
		once.Do(func() { cat = s.agyCatalog(ctx) })
		return cat
	}
	var out AgySettings
	err := s.mutateJSONMap(path, func(raw map[string]any) error {
		if err := apply(raw, loadCatalog); err != nil {
			return err
		}
		out = parseAgySettings(raw, loadCatalog)
		return nil
	})
	return out, err
}

func displayConfigPath(home, path string) string {
	if home != "" && strings.HasPrefix(path, home+"/") {
		return "~" + path[len(home):]
	}
	return path
}

func (s *Store) readJSONMap(path string) (map[string]any, error) {
	return readJSONMapFor(path, displayConfigPath(s.home, path))
}

func (s *Store) mutateJSONMap(path string, fn func(map[string]any) error) error {
	return mutateJSONMapFor(path, displayConfigPath(s.home, path), fn)
}

func readJSONMap(path string) (map[string]any, error) {
	return readJSONMapFor(path, path)
}

func readJSONMapFor(path, displayPath string) (map[string]any, error) {
	doc, err := load(path, MaxText)
	if err != nil {
		return nil, err
	}
	if !doc.Exists || strings.TrimSpace(doc.Content) == "" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(doc.Content), &m); err != nil {
		return nil, invalidSettingsErr(displayPath)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func mutateJSONMap(path string, fn func(map[string]any) error) error {
	return mutateJSONMapFor(path, path, fn)
}

func mutateJSONMapFor(path, displayPath string, fn func(map[string]any) error) error {
	for range 3 {
		doc, err := load(path, MaxText)
		if err != nil {
			return err
		}
		m := map[string]any{}
		expected := "-"
		if doc.Exists {
			expected = doc.SHA
			if strings.TrimSpace(doc.Content) != "" {
				if err := json.Unmarshal([]byte(doc.Content), &m); err != nil {
					return invalidSettingsErr(displayPath)
				}
				if m == nil { // 内容是 null：同 readJSONMap，当空对象
					m = map[string]any{}
				}
			}
		}
		if err := fn(m); err != nil {
			return err
		}
		buf, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return err
		}
		buf = append(buf, '\n')
		if _, err := store(path, buf, expected, ""); err == ErrConflict {
			continue
		} else {
			return err
		}
	}
	return ErrConflict
}

func parseAgySettings(m map[string]any, loadCatalog catalogLoader) AgySettings {
	out := AgySettings{
		ToolPermission:          mapString(m, "toolPermission"),
		EnableTerminalSandbox:   mapBool(m, "enableTerminalSandbox"),
		AllowNonWorkspaceAccess: mapBool(m, "allowNonWorkspaceAccess"),
		ArtifactReviewPolicy:    mapString(m, "artifactReviewPolicy"),
		UseG1Credits:            mapBool(m, "useG1Credits"),
		QueuedMessages:          mapString(m, "queuedMessages"),
		TrustedWorkspaces:       mapStringSlice(m, "trustedWorkspaces"),
		CustomModelsConfig:      mapString(m, "customModelsConfig"),
	}
	if orch := subMap(m, "orchestrator"); orch != nil {
		planner := mapString(orch, "planner")
		executor := mapString(orch, "executor")
		o := AgyOrchestrator{
			Planner:  planner,
			Executor: executor,
		}
		if planner != "" || executor != "" {
			if cat := loadCatalog(); len(cat.Models) > 0 {
				if baseID, effort, known := cat.ResolveSetting(planner); known {
					o.PlannerModel, o.PlannerEffort = baseID, effort
				}
				if baseID, effort, known := cat.ResolveSetting(executor); known {
					o.ExecutorModel, o.ExecutorEffort = baseID, effort
				}
			}
		}
		out.Orchestrator = o
	}
	if proxy := subMap(m, "sandboxProxy"); proxy != nil {
		out.SandboxProxy = AgySandboxProxy{
			HTTP:        mapString(proxy, "http"),
			HTTPS:       mapString(proxy, "https"),
			NoProxy:     mapString(proxy, "noProxy"),
			Username:    mapString(proxy, "username"),
			HasPassword: mapString(proxy, "password") != "",
		}
	}
	if gcp := subMap(m, "gcp"); gcp != nil {
		out.GCP = AgyGCP{
			Project:  mapString(gcp, "project"),
			Location: mapString(gcp, "location"),
		}
	}
	return out
}

func applyAgySettingsPatch(m map[string]any, loadCatalog catalogLoader, p AgySettingsPatch) error {
	setOptionalString(m, "toolPermission", p.ToolPermission)
	setOptionalBool(m, "enableTerminalSandbox", p.EnableTerminalSandbox)
	setOptionalBool(m, "allowNonWorkspaceAccess", p.AllowNonWorkspaceAccess)
	setOptionalString(m, "artifactReviewPolicy", p.ArtifactReviewPolicy)
	setOptionalBool(m, "useG1Credits", p.UseG1Credits)
	setOptionalString(m, "queuedMessages", p.QueuedMessages)
	setOptionalString(m, "customModelsConfig", p.CustomModelsConfig)
	if p.TrustedWorkspaces != nil {
		clean := cleanStringList(*p.TrustedWorkspaces)
		if len(clean) == 0 {
			delete(m, "trustedWorkspaces")
		} else {
			m["trustedWorkspaces"] = clean
		}
	}
	if p.Orchestrator != nil {
		if err := applyOrchestratorPatch(m, loadCatalog, *p.Orchestrator); err != nil {
			return err
		}
	}
	if p.SandboxProxy != nil {
		applyProxyPatch(m, *p.SandboxProxy)
	}
	if p.GCP != nil {
		applyGCPPatch(m, *p.GCP)
	}
	return nil
}

func applyAgySettingsDraft(m map[string]any, loadCatalog catalogLoader, d AgySettingsDraft) error {
	setOptionalString(m, "toolPermission", d.ToolPermission)
	m["enableTerminalSandbox"] = d.EnableTerminalSandbox
	m["allowNonWorkspaceAccess"] = d.AllowNonWorkspaceAccess
	setTrimmedOrDelete(m, "artifactReviewPolicy", d.ArtifactReviewPolicy)
	m["useG1Credits"] = d.UseG1Credits
	setTrimmedOrDelete(m, "queuedMessages", d.QueuedMessages)
	setTrimmedOrDelete(m, "customModelsConfig", d.CustomModelsConfig)
	clean := cleanStringList(d.TrustedWorkspaces)
	if len(clean) == 0 {
		delete(m, "trustedWorkspaces")
	} else {
		m["trustedWorkspaces"] = clean
	}
	if err := applyOrchestratorDraft(m, loadCatalog, d.Orchestrator); err != nil {
		return err
	}
	applyProxyDraft(m, d.SandboxProxy)
	applyGCPPatch(m, d.GCP)
	return nil
}

func applyOrchestratorDraft(m map[string]any, loadCatalog catalogLoader, d AgyOrchestratorDraft) error {
	sub := ensureSubMap(m, "orchestrator")
	if err := applyOrchestratorDraftRole(sub, loadCatalog, "planner", d.PlannerModel, d.PlannerEffort); err != nil {
		return err
	}
	if err := applyOrchestratorDraftRole(sub, loadCatalog, "executor", d.ExecutorModel, d.ExecutorEffort); err != nil {
		return err
	}
	if len(sub) == 0 {
		delete(m, "orchestrator")
	}
	return nil
}

func applyOrchestratorDraftRole(sub map[string]any, loadCatalog catalogLoader, key, model, effort string) error {
	model = strings.TrimSpace(model)
	effort = strings.TrimSpace(effort)
	if model == "" {
		delete(sub, key)
		return nil
	}
	curRaw := mapString(sub, key)
	cat := loadCatalog()
	_, _, curKnown := cat.ResolveSetting(curRaw)
	// 若原设置中保存的是目录未识别的旧原始展示名且用户未修改它，原样保留不误拒。
	if !curKnown && curRaw != "" && model == curRaw && effort == "" {
		return nil
	}
	var effortPtr *string
	if effort != "" {
		effortPtr = &effort
	}
	return applyOrchestratorRole(sub, func() agystore.ModelCatalog { return cat }, key, nil, &model, effortPtr)
}

func applyProxyDraft(m map[string]any, d AgySandboxProxyDraft) {
	p := AgySandboxProxyPatch{
		HTTP:          &d.HTTP,
		HTTPS:         &d.HTTPS,
		NoProxy:       &d.NoProxy,
		Username:      &d.Username,
		ClearPassword: d.ClearPassword,
	}
	if !d.ClearPassword && d.Password != "" {
		pass := d.Password
		p.Password = &pass
	}
	applyProxyPatch(m, p)
}

func applyOrchestratorPatch(m map[string]any, loadCatalog catalogLoader, p AgyOrchestratorPatch) error {
	sub := ensureSubMap(m, "orchestrator")
	if err := applyOrchestratorRole(sub, loadCatalog, "planner", p.Planner, p.PlannerModel, p.PlannerEffort); err != nil {
		return err
	}
	if err := applyOrchestratorRole(sub, loadCatalog, "executor", p.Executor, p.ExecutorModel, p.ExecutorEffort); err != nil {
		return err
	}
	if len(sub) == 0 {
		delete(m, "orchestrator")
	}
	return nil
}

func applyOrchestratorRole(sub map[string]any, loadCatalog catalogLoader, key string, raw, model, effort *string) error {
	if model == nil && effort == nil && raw == nil {
		return nil
	}
	if model == nil && effort == nil {
		setTrimmedOrDelete(sub, key, *raw)
		return nil
	}
	if model != nil && strings.TrimSpace(*model) == "" {
		delete(sub, key)
		return nil
	}
	cat := loadCatalog()
	curBase, curEffort, curKnown := cat.ResolveSetting(mapString(sub, key))
	baseID, err := resolveOrchestratorBaseID(model, curBase, curKnown)
	if err != nil {
		return err
	}
	lv, err := resolveOrchestratorEffort(cat, baseID, curEffort, effort)
	if err != nil {
		return err
	}
	label, _, ok := cat.SettingLabel(baseID, lv)
	if !ok {
		if effort != nil && strings.TrimSpace(*effort) != "" {
			return locales.Err("errAgyConfigUnsupported")
		}
		label = baseID
	}
	sub[key] = label
	return nil
}

func resolveOrchestratorBaseID(model *string, curBase string, curKnown bool) (string, error) {
	baseID := curBase
	if model != nil {
		baseID = strings.TrimSpace(*model)
	} else if !curKnown || curBase == "" {
		return "", locales.Err("errAgyConfigUnsupported")
	}
	if sessionproto.IsOrchestratorModel(baseID) {
		return "", locales.Err("errAgyConfigUnsupported")
	}
	return baseID, nil
}

func resolveOrchestratorEffort(cat agystore.ModelCatalog, baseID, curEffort string, effort *string) (string, error) {
	if effort != nil && strings.TrimSpace(*effort) != "" {
		lv := strings.TrimSpace(*effort)
		if len(cat.Models) > 0 && !cat.SupportsEffortLevel(baseID, lv) {
			return "", locales.Err("errAgyConfigUnsupported")
		}
		return lv, nil
	}
	if curEffort != "" && cat.SupportsEffortLevel(baseID, curEffort) {
		return curEffort, nil
	}
	// 未指定思考强度且该模型支持 high 时优先用 high（对齐 agy 1.5.15+ 默认档位）。
	if cat.SupportsEffortLevel(baseID, "high") {
		return "high", nil
	}
	return "", nil
}

func applyProxyPatch(m map[string]any, p AgySandboxProxyPatch) {
	sub := ensureSubMap(m, "sandboxProxy")
	setOptionalString(sub, "http", p.HTTP)
	setOptionalString(sub, "https", p.HTTPS)
	setOptionalString(sub, "noProxy", p.NoProxy)
	setOptionalString(sub, "username", p.Username)
	if p.ClearPassword {
		delete(sub, "password")
	} else if p.Password != nil && *p.Password != "" {
		sub["password"] = *p.Password
	}
	if len(sub) == 0 {
		delete(m, "sandboxProxy")
	}
}

func applyGCPPatch(m map[string]any, g AgyGCP) {
	sub := ensureSubMap(m, "gcp")
	setTrimmedOrDelete(sub, "project", g.Project)
	setTrimmedOrDelete(sub, "location", g.Location)
	if len(sub) == 0 {
		delete(m, "gcp")
	}
}

func setOptionalString(m map[string]any, key string, v *string) {
	if v == nil {
		return
	}
	setTrimmedOrDelete(m, key, *v)
}

func setTrimmedOrDelete(m map[string]any, key, v string) {
	if s := strings.TrimSpace(v); s == "" {
		delete(m, key)
	} else {
		m[key] = s
	}
}

func setOptionalBool(m map[string]any, key string, v *bool) {
	if v != nil {
		m[key] = *v
	}
}

func ensureSubMap(m map[string]any, key string) map[string]any {
	if existing := subMap(m, key); existing != nil {
		return existing
	}
	sub := map[string]any{}
	m[key] = sub
	return sub
}

func subMap(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func mapString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func mapBool(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}

func mapStringSlice(m map[string]any, key string) []string {
	switch arr := m[key].(type) {
	case []string:
		return cleanStringList(arr)
	case []any:
		out := make([]string, 0, len(arr))
		for _, it := range arr {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return []string{}
	}
}

func cleanStringList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
