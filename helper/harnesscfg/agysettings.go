package harnesscfg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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

// AgySettingsDraft 是设置页提交的草稿，只写相对打开时改过的字段。
type AgySettingsDraft struct {
	ToolPermission          *string              `json:"toolPermission,omitempty"`
	EnableTerminalSandbox   bool                 `json:"enableTerminalSandbox"`
	AllowNonWorkspaceAccess bool                 `json:"allowNonWorkspaceAccess"`
	ArtifactReviewPolicy    string               `json:"artifactReviewPolicy"`
	UseG1Credits            bool                 `json:"useG1Credits"`
	Orchestrator            AgyOrchestratorDraft `json:"orchestrator"`
	SandboxProxy            AgySandboxProxyDraft `json:"sandboxProxy"`
	TrustedWorkspaces       []string             `json:"trustedWorkspaces"`
	CustomModelsConfig      string               `json:"customModelsConfig"`
	GCP                     AgyGCP               `json:"gcp"`
}

type catalogLoader func() agyparse.ModelCatalog

// ReadAgySettings 读取 ~/.gemini/antigravity-cli/settings.json 的 Antigravity 专有设置。
func (s *Store) ReadAgySettings(ctx context.Context) (AgySettings, error) {
	path := agyparse.SettingsPath(s.home)
	raw, err := s.readJSONMap(path)
	if err != nil {
		return AgySettings{}, err
	}
	return parseAgySettings(raw, func() agyparse.ModelCatalog { return s.agyCatalog(ctx) }), nil
}

// UpdateAgySettings 按 patch 局部更新 ~/.gemini/antigravity-cli/settings.json，保留未知字段。
func (s *Store) UpdateAgySettings(ctx context.Context, patch AgySettingsPatch) (AgySettings, error) {
	return s.mutateAgySettings(ctx, func(raw map[string]any, loadCatalog catalogLoader) error {
		return applyAgySettingsPatch(raw, loadCatalog, patch)
	})
}

var errNeedAgyCatalog = errors.New("harnesscfg: need agy model catalog")

const maxAgySettingsCatalogRetries = 3

func (s *Store) mutateAgySettings(ctx context.Context, apply func(map[string]any, catalogLoader) error) (AgySettings, error) {
	path := agyparse.SettingsPath(s.Home())
	var (
		loaded bool
		cat    agyparse.ModelCatalog
	)
	warmLoader := func() agyparse.ModelCatalog {
		if !loaded {
			cat = s.agyCatalog(ctx)
			loaded = true
		}
		return cat
	}
	// 目录探测可能要等很久，不能占着 settings.lock 做：先在锁外照现在的文件走一遍，要用目录就在这里取好。
	if raw, err := s.readJSONMap(path); err == nil && apply(raw, warmLoader) == nil {
		_ = parseAgySettings(raw, warmLoader)
	}
	var out AgySettings
	for attempt := range maxAgySettingsCatalogRetries {
		needCatalog := false
		lockedLoader := func() agyparse.ModelCatalog {
			if !loaded {
				needCatalog = true
				return agyparse.ModelCatalog{}
			}
			return cat
		}
		err := s.mutateJSONMap(s.settingsEditor(), func(raw map[string]any) error {
			needCatalog = false
			applyErr := apply(raw, lockedLoader)
			if needCatalog {
				return errNeedAgyCatalog
			}
			if applyErr != nil {
				return applyErr
			}
			parsed := parseAgySettings(raw, lockedLoader)
			if needCatalog {
				return errNeedAgyCatalog
			}
			out = parsed
			return nil
		})
		if !errors.Is(err, errNeedAgyCatalog) {
			return out, err
		}
		if attempt+1 >= maxAgySettingsCatalogRetries {
			return AgySettings{}, errNeedAgyCatalog
		}
		// 已释放 settings.lock：在锁外预热目录后再重新加锁重试。
		warmLoader()
	}
	return out, errNeedAgyCatalog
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

func readJSONMapFor(path, displayPath string) (map[string]any, error) {
	doc, err := load(path, MaxText)
	if err != nil {
		return nil, err
	}
	return parseJSONMap([]byte(doc.Content), displayPath)
}

// parseJSONMap 解析 JSON 对象；空文件和 null 当空对象。
func parseJSONMap(text []byte, displayPath string) (map[string]any, error) {
	m := map[string]any{}
	if len(bytes.TrimSpace(text)) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(text, &m); err != nil {
		return nil, invalidSettingsErr(displayPath)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// mutateJSONMap 经 editor 加锁改文件里的 JSON 对象，保留 fn 没动的键。
func (s *Store) mutateJSONMap(editor fileEditor, fn func(map[string]any) error) error {
	return editor.run(func(raw []byte, exists bool) ([]byte, error) {
		m, err := parseJSONMap(raw, displayConfigPath(s.home, editor.path))
		if err != nil {
			return nil, err
		}
		if err := fn(m); err != nil {
			return nil, err
		}
		if !exists && len(m) == 0 {
			return nil, nil
		}
		return fsutil.MarshalIndentJSON(m)
	})
}

func parseAgySettings(m map[string]any, loadCatalog catalogLoader) AgySettings {
	out := AgySettings{
		ToolPermission:          mapString(m, "toolPermission"),
		EnableTerminalSandbox:   mapBool(m, "enableTerminalSandbox"),
		AllowNonWorkspaceAccess: mapBool(m, "allowNonWorkspaceAccess"),
		ArtifactReviewPolicy:    mapString(m, "artifactReviewPolicy"),
		UseG1Credits:            mapBool(m, "useG1Credits"),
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

func resolveOrchestratorEffort(cat agyparse.ModelCatalog, baseID, curEffort string, effort *string) (string, error) {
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
	return sessionproto.DefaultOrchestratorEffort(cat.SupportedEffortLevels(baseID)), nil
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
