package agystore

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// EffortOrder 是 Antigravity 支持的思考强度档位顺序（从低到高）。
var EffortOrder = []string{"low", "medium", "high", "xhigh", "max"}

// BaseModelInput 是 ACP configOptions[id="model"].options 里的一项基础模型输入。
type BaseModelInput struct {
	ID          string `json:"value"`
	DisplayName string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ModelVariant 是 ACP models.availableModels 里的一项原始模型变体（带完整 ID 与原生展示名）。
type ModelVariant struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// BaseModel 是归一化后的基础模型，附带它支持的思考强度档位与各档位对应的原生变体。
type BaseModel struct {
	ID                    string         `json:"id"`
	DisplayName           string         `json:"displayName"`
	Description           string         `json:"description,omitempty"`
	SupportedEffortLevels []string       `json:"supportedEffortLevels"`
	Variants              []ModelVariant `json:"variants,omitempty"`
	DefaultEffort         string         `json:"defaultEffort,omitempty"`
}

// ModelCatalog 是从 ACP session/new 解析并缓存的 Antigravity 模型目录。
type ModelCatalog struct {
	UpdatedAt int64          `json:"updatedAt"`
	DefaultID string         `json:"defaultId,omitempty"`
	Models    []BaseModel    `json:"models"`
	Variants  []ModelVariant `json:"variants,omitempty"`
}

// BuildModelCatalog 结合 ACP configOptions[id="model"] 与 models.availableModels 生成统一的模型目录。
func BuildModelCatalog(baseOpts []BaseModelInput, avail []ModelVariant, currentModelID, currentBaseID, currentEffort string) ModelCatalog {
	availByID := make(map[string]ModelVariant, len(avail))
	cleanAvail := make([]ModelVariant, 0, len(avail))
	for _, v := range avail {
		id := strings.TrimSpace(v.ID)
		if id == "" {
			continue
		}
		item := ModelVariant{ID: id, DisplayName: cmp.Or(strings.TrimSpace(v.DisplayName), id)}
		availByID[id] = item
		cleanAvail = append(cleanAvail, item)
	}
	if len(baseOpts) == 0 && len(cleanAvail) > 0 {
		baseOpts = inferBaseModels(cleanAvail)
	}
	models := make([]BaseModel, 0, len(baseOpts))
	for _, opt := range baseOpts {
		id := strings.TrimSpace(opt.ID)
		if id == "" {
			continue
		}
		models = append(models, buildBaseModel(opt, id, availByID, currentBaseID, currentEffort))
	}
	return ModelCatalog{
		UpdatedAt: time.Now().Unix(),
		DefaultID: strings.TrimSpace(currentModelID),
		Models:    models,
		Variants:  cleanAvail,
	}
}

func buildBaseModel(opt BaseModelInput, id string, availByID map[string]ModelVariant, currentBaseID, currentEffort string) BaseModel {
	levels := []string{}
	variants := []ModelVariant{}
	for _, lv := range EffortOrder {
		if v, ok := availByID[id+"-"+lv]; ok {
			levels = append(levels, lv)
			variants = append(variants, v)
		}
	}
	display := cmp.Or(strings.TrimSpace(opt.DisplayName), id)
	if len(levels) == 0 {
		if v, ok := availByID[id]; ok {
			variants = []ModelVariant{v}
		} else {
			variants = []ModelVariant{{ID: id, DisplayName: display}}
		}
		return BaseModel{
			ID:                    id,
			DisplayName:           display,
			Description:           strings.TrimSpace(opt.Description),
			SupportedEffortLevels: []string{},
			Variants:              variants,
		}
	}
	return BaseModel{
		ID:                    id,
		DisplayName:           display,
		Description:           strings.TrimSpace(opt.Description),
		SupportedEffortLevels: levels,
		Variants:              variants,
		DefaultEffort:         pickDefaultEffort(id, levels, currentBaseID, currentEffort),
	}
}

func pickDefaultEffort(id string, levels []string, currentBaseID, currentEffort string) string {
	if id == currentBaseID && currentEffort != "" && slices.Contains(levels, currentEffort) {
		return currentEffort
	}
	if slices.Contains(levels, "medium") {
		return "medium"
	}
	if slices.Contains(levels, "high") {
		return "high"
	}
	return levels[0]
}

// inferBaseModels 在缺少 configOptions.model 时从 availableModels 兜底归并：仅同基础 ID 至少 2 个变体时才拆档位。
func inferBaseModels(avail []ModelVariant) []BaseModelInput {
	counts := map[string]int{}
	for _, v := range avail {
		if base, _, ok := splitVariantID(v.ID); ok {
			counts[base]++
		}
	}
	seen := map[string]bool{}
	var out []BaseModelInput
	for _, v := range avail {
		if base, _, ok := splitVariantID(v.ID); ok && counts[base] >= 2 {
			if !seen[base] {
				seen[base] = true
				out = append(out, BaseModelInput{ID: base, DisplayName: stripEffortSuffix(v.DisplayName)})
			}
			continue
		}
		if !seen[v.ID] {
			seen[v.ID] = true
			out = append(out, BaseModelInput{ID: v.ID, DisplayName: v.DisplayName})
		}
	}
	return out
}

func splitVariantID(id string) (base, level string, ok bool) {
	for _, lv := range EffortOrder {
		if b, found := strings.CutSuffix(id, "-"+lv); found && b != "" {
			return b, lv, true
		}
	}
	return "", "", false
}

func stripEffortSuffix(name string) string {
	for _, suffix := range []string{" (Low)", " (Medium)", " (High)", " (XHigh)", " (Extra)", " (Max)"} {
		if trimmed, ok := strings.CutSuffix(name, suffix); ok && trimmed != "" {
			return trimmed
		}
	}
	return name
}

// FindBase 按基础模型 ID 查找模型定义。
func (c ModelCatalog) FindBase(baseID string) (BaseModel, bool) {
	baseID = strings.TrimSpace(baseID)
	for _, m := range c.Models {
		if m.ID == baseID {
			return m, true
		}
	}
	return BaseModel{}, false
}

// ResolveSetting 把 settings.json 的 model 值（原生展示名、旧版变体 ID 或基础模型 ID）解析为 (baseID, effort, known)。
func (c ModelCatalog) ResolveSetting(raw string) (baseID, effort string, known bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", true
	}
	for _, m := range c.Models {
		for _, v := range m.Variants {
			if v.DisplayName == raw || v.ID == raw {
				if len(m.SupportedEffortLevels) == 0 {
					return m.ID, "", true
				}
				if lv, ok := strings.CutPrefix(v.ID, m.ID+"-"); ok && slices.Contains(m.SupportedEffortLevels, lv) {
					return m.ID, lv, true
				}
				return m.ID, m.DefaultEffort, true
			}
		}
	}
	for _, m := range c.Models {
		if m.ID == raw || m.DisplayName == raw {
			return m.ID, m.DefaultEffort, true
		}
	}
	return raw, "", false
}

// PreferredEffort 为切换到的基础模型挑选目标思考强度：不可调返回空；支持 currentEffort 则沿用，否则用默认档位。
func (c ModelCatalog) PreferredEffort(baseID, currentEffort string) string {
	m, ok := c.resolveBaseModel(baseID)
	if !ok || len(m.SupportedEffortLevels) == 0 {
		return ""
	}
	if currentEffort != "" && slices.Contains(m.SupportedEffortLevels, currentEffort) {
		return currentEffort
	}
	return m.DefaultEffort
}

// SettingLabel 将 (baseID, effort) 转为应写入 ~/.gemini/antigravity-cli/settings.json 的原生展示名。
func (c ModelCatalog) SettingLabel(baseID, effort string) (label, resolvedEffort string, ok bool) {
	baseID = strings.TrimSpace(baseID)
	if baseID == "" {
		return "", "", true
	}
	m, found := c.resolveBaseModel(baseID)
	if !found {
		return "", "", false
	}
	if len(m.SupportedEffortLevels) == 0 {
		if len(m.Variants) > 0 {
			return m.Variants[0].DisplayName, "", true
		}
		return m.DisplayName, "", true
	}
	lv := strings.TrimSpace(effort)
	if lv == "" || !slices.Contains(m.SupportedEffortLevels, lv) {
		lv = m.DefaultEffort
	}
	wantID := m.ID + "-" + lv
	for _, v := range m.Variants {
		if v.ID == wantID {
			return v.DisplayName, lv, true
		}
	}
	return "", "", false
}

// SupportsEffortLevel 检查基础模型是否支持指定思考强度档位。
func (c ModelCatalog) SupportsEffortLevel(baseID, level string) bool {
	m, ok := c.resolveBaseModel(baseID)
	return ok && slices.Contains(m.SupportedEffortLevels, strings.TrimSpace(level))
}

func (c ModelCatalog) resolveBaseModel(idOrSetting string) (BaseModel, bool) {
	if m, ok := c.FindBase(idOrSetting); ok {
		return m, true
	}
	if baseID, _, known := c.ResolveSetting(idOrSetting); known && baseID != "" {
		return c.FindBase(baseID)
	}
	return BaseModel{}, false
}

// ModelCatalogCachePath 返回 Antigravity 模型目录的磁盘缓存路径（由 serve 与 agy-bridge 共用）。
func ModelCatalogCachePath(home string) string {
	return filepath.Join(home, ".local/state/zeta-agy-accounts/model-catalog.json")
}

// LoadModelCatalog 读取磁盘缓存的 Antigravity 模型目录；maxAge > 0 时检查有效期。
func LoadModelCatalog(home string, maxAge time.Duration) (ModelCatalog, bool) {
	if home == "" {
		return ModelCatalog{}, false
	}
	data, err := os.ReadFile(ModelCatalogCachePath(home))
	if err != nil {
		return ModelCatalog{}, false
	}
	var cat ModelCatalog
	if json.Unmarshal(data, &cat) != nil || len(cat.Models) == 0 {
		return ModelCatalog{}, false
	}
	if maxAge > 0 && (cat.UpdatedAt <= 0 || time.Since(time.Unix(cat.UpdatedAt, 0)) > maxAge) {
		return ModelCatalog{}, false
	}
	return cat, true
}

// SaveModelCatalog 原子写入 Antigravity 模型目录缓存。
func SaveModelCatalog(home string, cat ModelCatalog) error {
	if home == "" || len(cat.Models) == 0 {
		return nil
	}
	if cat.UpdatedAt == 0 {
		cat.UpdatedAt = time.Now().Unix()
	}
	path := ModelCatalogCachePath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cat, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// InvalidateModelCatalog 删除模型目录缓存（切换账号/中转、更新 agy 后调用）。
func InvalidateModelCatalog(home string) {
	if home == "" {
		return
	}
	_ = os.Remove(ModelCatalogCachePath(home))
}
