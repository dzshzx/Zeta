package agyparse

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// EffortOrder 是 Antigravity 识别的思考强度档位顺序（从低到高），与 sessionproto.KnownEffortLevels 保持一致。
var EffortOrder = sessionproto.KnownEffortLevels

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
	DefaultModel string         `json:"defaultModel,omitempty"`
	UpdatedAt    int64          `json:"updatedAt"`
	Models       []BaseModel    `json:"models"`
	Variants     []ModelVariant `json:"variants,omitempty"`
}

// BuildModelCatalog 结合 ACP configOptions[id="model"] 与 models.availableModels 生成统一的模型目录。
func BuildModelCatalog(baseOpts []BaseModelInput, avail []ModelVariant, currentBaseID, currentEffort string) ModelCatalog {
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
		DefaultModel: currentBaseID,
		UpdatedAt:    time.Now().Unix(),
		Models:       models,
		Variants:     cleanAvail,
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
	var defaultEffort string
	if len(levels) == 0 {
		if v, ok := availByID[id]; ok {
			variants = []ModelVariant{v}
		} else {
			variants = []ModelVariant{{ID: id, DisplayName: display}}
		}
	} else {
		defaultEffort = pickDefaultEffort(id, levels, currentBaseID, currentEffort)
	}
	return BaseModel{
		ID:                    id,
		DisplayName:           display,
		Description:           strings.TrimSpace(opt.Description),
		SupportedEffortLevels: levels,
		Variants:              variants,
		DefaultEffort:         defaultEffort,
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
	return sessionproto.SplitEffortVariant(id)
}

func stripEffortSuffix(name string) string {
	return sessionproto.StripDisplayEffortSuffix(name)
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

// ResolveSetting 把 settings.json 的 model/orchestrator 值（原生展示名、变体 ID 或基础模型 ID）
// 解析为 (baseID, effort, known)：展示名精确匹配优先，未命中时按 ID 精确或大小写不敏感匹配（对齐 agy 1.6.4）。
func (c ModelCatalog) ResolveSetting(raw string) (baseID, effort string, known bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", true
	}
	resolveVariant := func(m BaseModel, v ModelVariant) (string, string, bool) {
		if len(m.SupportedEffortLevels) == 0 {
			return m.ID, "", true
		}
		if lv, ok := strings.CutPrefix(v.ID, m.ID+"-"); ok && slices.Contains(m.SupportedEffortLevels, lv) {
			return m.ID, lv, true
		}
		return m.ID, m.DefaultEffort, true
	}
	matchTier := func(matchVar func(ModelVariant) bool, matchBase func(BaseModel) bool) (string, string, bool) {
		for _, m := range c.Models {
			for _, v := range m.Variants {
				if matchVar(v) {
					return resolveVariant(m, v)
				}
			}
		}
		for _, m := range c.Models {
			if matchBase(m) {
				return m.ID, m.DefaultEffort, true
			}
		}
		return "", "", false
	}
	// 1. 原生展示名精确匹配优先；2. ID 精确匹配；3. ID 大小写不敏感匹配（agy 1.6.4）。
	if b, lv, ok := matchTier(func(v ModelVariant) bool { return v.DisplayName == raw }, func(m BaseModel) bool { return m.DisplayName == raw }); ok {
		return b, lv, true
	}
	if b, lv, ok := matchTier(func(v ModelVariant) bool { return v.ID == raw }, func(m BaseModel) bool { return m.ID == raw }); ok {
		return b, lv, true
	}
	if b, lv, ok := matchTier(func(v ModelVariant) bool { return strings.EqualFold(v.ID, raw) }, func(m BaseModel) bool { return strings.EqualFold(m.ID, raw) }); ok {
		return b, lv, true
	}
	return raw, "", false
}

// EffortLevels 按目录中的可用变体返回基础模型 baseID 支持的思考强度档位：
// 目录无变体信息或找不到该模型时 known 为 false；仅存在精确单变体（不可调）时返回空切片与 true。
func (c ModelCatalog) EffortLevels(baseID string) (levels []string, known bool) {
	if len(c.Variants) == 0 {
		return nil, false
	}
	exact := false
	found := map[string]bool{}
	prefix := baseID + "-"
	for _, v := range c.Variants {
		if v.ID == baseID {
			exact = true
			continue
		}
		if suffix, ok := strings.CutPrefix(v.ID, prefix); ok && slices.Contains(EffortOrder, suffix) {
			found[suffix] = true
		}
	}
	if len(found) > 0 {
		for _, lv := range EffortOrder {
			if found[lv] {
				levels = append(levels, lv)
			}
		}
		return levels, true
	}
	if exact {
		return []string{}, true
	}
	return nil, false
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
	if lv == "" || !slices.Contains(m.SupportedEffortLevels, lv) {
		lv = m.SupportedEffortLevels[0]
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

// SupportedEffortLevels 返回基础模型支持的思考强度档位顺序；未找到模型时返回 nil。
func (c ModelCatalog) SupportedEffortLevels(baseID string) []string {
	m, ok := c.resolveBaseModel(baseID)
	if !ok {
		return nil
	}
	return m.SupportedEffortLevels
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

// ModelCatalogCachePath 返回 Antigravity 模型目录的磁盘缓存路径（核心读，agy 桥接 helper/agybridge 探测模型后写）。
func ModelCatalogCachePath(home string) string {
	return filepath.Join(cmp.Or(home, "/"), ".local/state/zeta-agy-accounts/model-catalog.json")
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
	return atomicfile.Write(path, data, 0o644)
}

// InvalidateModelCatalog 删除模型目录缓存（切换账号/中转、更新 agy 后调用）。
func InvalidateModelCatalog(home string) {
	if home == "" {
		return
	}
	_ = os.Remove(ModelCatalogCachePath(home))
}
