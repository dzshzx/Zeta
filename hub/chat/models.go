package chat

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	helperlocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// HarnessInfo 返回工具 name 的描述信息；未知或非法工具名返回零值。
func HarnessInfo(name string) sessionproto.HarnessInfo {
	h, err := harnessdef.Lookup(name)
	if err != nil {
		return sessionproto.HarnessInfo{}
	}
	return h.Info()
}

// CatalogModelOptions 把核心目录项（config.models.read）转为界面共用的 ModelOption，保留档位声明。
func CatalogModelOptions(models []coreapi.RelayModel) []ModelOption {
	out := make([]ModelOption, len(models))
	for i, m := range models {
		out[i] = ModelOption{
			Value: m.ID, DefaultEffort: m.DefaultEffort,
			DisplayName:           m.DisplayName,
			ResolvedModel:         m.ID,
			SupportsEffort:        m.SupportsEffort,
			SupportedEffortLevels: slices.Clone(m.SupportedEffortLevels),
			SpeedTiers:            slices.Clone(m.SpeedTiers),
		}
	}
	return out
}

// NormalizeEffortLevels 按认得的思考强度顺序（sessionproto.KnownEffortLevels）过滤并排序允许的档位；无有效档位时返回 nil。
func NormalizeEffortLevels(allowed []string) []string {
	if len(allowed) == 0 {
		return nil
	}
	out := make([]string, 0, len(allowed))
	for _, lv := range sessionproto.KnownEffortLevels {
		if slices.Contains(allowed, lv) {
			out = append(out, lv)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// MatchModelTarget 对 items 执行两轮匹配：
// 第一轮按精确匹配 value 或非空 id，若命中过任意条目但均未通过 accept 则停止，不再剥离变体后缀；
// 第一轮未命中任何条目时，第二轮经 SplitEffortVariant 剥离思考强度变体后缀后按基础 ID 再匹配一次。
func MatchModelTarget[T any](items []T, target string, key func(T) (value, id string), accept func(T) bool) (T, bool) {
	var zero T
	if target == "" {
		return zero, false
	}
	match := func(want string) (item T, found, matched bool) {
		for _, it := range items {
			v, id := key(it)
			if v != want && (id == "" || id != want) {
				continue
			}
			matched = true
			if accept == nil || accept(it) {
				return it, true, true
			}
		}
		return zero, false, matched
	}
	if it, found, matched := match(target); found {
		return it, true
	} else if matched {
		return zero, false
	}
	if base, _, ok := sessionproto.SplitEffortVariant(target); ok {
		it, found, _ := match(base)
		return it, found
	}
	return zero, false
}

// DeclaredEffortLevels 返回模型显式声明的规范思考强度档位（按 sessionproto.KnownEffortLevels 从低到高过滤排序）：
// 有声明且含已知档位时返回新切片，明确不可调（或声明中无已知档位）时返回非 nil 空切片，未声明时返回 nil。
func (o ModelOption) DeclaredEffortLevels() []string {
	if len(o.SupportedEffortLevels) > 0 {
		if norm := NormalizeEffortLevels(o.SupportedEffortLevels); norm != nil {
			return norm
		}
		return []string{}
	}
	if o.SupportsEffort != nil && !*o.SupportsEffort {
		return []string{}
	}
	return nil
}

func (s State) activeModel(fallbackModel string) string {
	if s.Model != nil && *s.Model != "" && *s.Model != DefaultModel {
		return *s.Model
	}
	return cmp.Or(s.ReportedModel, fallbackModel)
}

// EffortLevels 按对话状态与后备清单（空白对话尚未收到 initialize 时）计算当前生效模型支持的思考强度档位。
func (s State) EffortLevels(fallbackModel string, fallbackLists ...[]ModelOption) []string {
	active := s.activeModel(fallbackModel)
	info := HarnessInfo(s.Harness)
	if len(s.Models) == 0 {
		return effortLevelsIn(info, active, fallbackLists...)
	}
	if len(fallbackLists) == 0 {
		return effortLevelsIn(info, active, s.Models)
	}
	lists := make([][]ModelOption, 0, 1+len(fallbackLists))
	lists = append(lists, s.Models)
	lists = append(lists, fallbackLists...)
	return effortLevelsIn(info, active, lists...)
}

func effortLevelsIn(info sessionproto.HarnessInfo, model string, lists ...[]ModelOption) []string {
	if IsOrchestratorModel(model) {
		return []string{}
	}
	if levels, ok := declaredEffortLevelsIn(model, lists...); ok {
		return levels
	}
	return info.EffortLevelsFor(model)
}

func declaredEffortLevelsIn(model string, lists ...[]ModelOption) ([]string, bool) {
	if model == "" || model == DefaultModel {
		return nil, false
	}
	match := func(target string) (levels []string, found, matched bool) {
		for _, models := range lists {
			for _, opt := range models {
				if opt.Value != target && (opt.ResolvedModel == "" || opt.ResolvedModel != target) {
					continue
				}
				matched = true
				if lv := opt.DeclaredEffortLevels(); lv != nil {
					return lv, true, true
				}
			}
		}
		return nil, false, matched
	}
	if levels, found, matched := match(model); found {
		return levels, true
	} else if matched {
		return nil, false
	}
	if base, _, ok := sessionproto.SplitEffortVariant(model); ok {
		levels, found, _ := match(base)
		return levels, found
	}
	return nil, false
}

// FallbackModels 是工具 harness 还没报模型清单时，输入栏和设备设置共用的模型（描述的 FallbackModels），没有时是 nil。
// 结果只读。
func FallbackModels(harness string) []ModelOption {
	name := HarnessInfo(harness).Name
	if name == "" {
		return nil
	}
	return fallbackModels()[name]
}

var fallbackModels = sync.OnceValue(func() map[string][]ModelOption {
	out := map[string][]ModelOption{}
	for _, h := range harnessdef.All {
		for _, o := range h.Info().FallbackModels {
			out[h.Name()] = append(out[h.Name()], ModelOption{Value: o.Value, DisplayName: o.Label})
		}
	}
	return out
})

// CatalogIsList 报告工具 harness 的模型目录是否就是它自己的模型清单（描述的 Caps.CatalogModels）。
func CatalogIsList(harness string) bool { return HarnessInfo(harness).Caps.CatalogModels }

// CatalogModels 是工具 harness 的模型目录 catalog 当作它自己的模型清单时的那份（描述的 Caps.CatalogModels，设备设置与还没报清单的
// 对话都用它）；不是这样的工具、在用中转时是 nil。
func CatalogModels(harness string, catalog coreapi.ModelCatalog) []ModelOption {
	if catalog.Relay != "" || !CatalogIsList(harness) {
		return nil
	}
	return CatalogModelOptions(catalog.Models)
}

// SplitModels 是模型菜单怎么分两层：和 Claude 应用一样只直接列
// 各系列最新的。「默认」和 Claude Code 报的别名（opus、fable、sonnet、haiku 等，总是指向那个系列最新的）照它给的顺序放上层
// latest；固定版本的完整 ID（claude-opus-4-6）是旧版本，收进 older（菜单里的「更多模型」），按系列（上层的顺序）、版本从新到旧排。
// 没有别名的系列，最新的那个完整 ID 也放上层；和别名指向同一个模型的完整 ID 不重复列。
func SplitModels(models []ModelOption) (latest, older []ModelOption) {
	info := parseModels(models)
	newest := newestUncovered(info)
	var order []string
	var rest []int
	for i, m := range models {
		j, uncovered := newest[info[i].series]
		switch {
		case !info[i].full || uncovered && j == i:
			latest = append(latest, m)
			if s := info[i].series; s != "" && !slices.Contains(order, s) {
				order = append(order, s)
			}
		case !info[i].aliased:
			rest = append(rest, i)
		}
	}
	slices.SortStableFunc(rest, func(a, b int) int {
		if d := slices.Index(order, info[a].series) - slices.Index(order, info[b].series); d != 0 {
			return d
		}
		return compareVersions(info[b].version, info[a].version)
	})
	for _, i := range rest {
		older = append(older, models[i])
	}
	return latest, older
}

type modelInfo struct {
	full    bool
	series  string
	version []int
	aliased bool
}

func parseModels(models []ModelOption) []modelInfo {
	info := make([]modelInfo, len(models))
	targets := map[string]bool{}
	for i, m := range models {
		s, v, ok := modelSeries(m.Value)
		info[i] = modelInfo{full: ok, series: s, version: v}
		if ok {
			continue
		}
		if m.ResolvedModel != "" {
			targets[m.ResolvedModel] = true
		}
		if s, _, ok := modelSeries(m.ResolvedModel); ok {
			info[i].series = s
		} else if m.Value != DefaultModel {
			info[i].series = m.Value
		}
	}
	for i, m := range models {
		info[i].aliased = info[i].full && targets[m.Value]
	}
	return info
}

func newestUncovered(info []modelInfo) map[string]int {
	covered := map[string]bool{}
	for _, x := range info {
		if !x.full && x.series != "" {
			covered[x.series] = true
		}
	}
	newest := map[string]int{}
	for i, x := range info {
		if !x.full || covered[x.series] {
			continue
		}
		if j, seen := newest[x.series]; !seen || compareVersions(x.version, info[j].version) > 0 {
			newest[x.series] = i
		}
	}
	return newest
}

// FullID 是这一项对应的完整模型 ID：value 本身是完整 ID（含非 claude-* 的具体模型 ID）时就是它，别名（opus）是报的 resolvedModel；
// 都没有（「默认」没报指向谁、认不出的别名）时为空。
func (m ModelOption) FullID() string {
	if _, _, ok := modelSeries(m.Value); ok {
		return m.Value
	}
	if m.ResolvedModel != "" {
		return m.ResolvedModel
	}
	if base, ok := strings.CutSuffix(m.Value, "-thinking"); ok {
		if _, _, ok := modelSeries(base); ok {
			return m.Value
		}
	}
	if !strings.HasPrefix(m.Value, "claude-") && strings.ContainsAny(m.Value, "-.0123456789") {
		return m.Value
	}
	return ""
}

var (
	fullModelID          = regexp.MustCompile(`^claude-([a-z]+)-(\d+(?:-\d{1,2})*)(?:-\d{8})?(\[1m\])?$`)
	legacyModelID        = regexp.MustCompile(`^claude-(\d+(?:-\d{1,2})*)-([a-z]+)(?:-\d{8})?(\[1m\])?$`)
	dottedModelID        = regexp.MustCompile(`^([a-z]+)-(\d+(?:\.\d+)*)(?:-([a-z][a-z0-9-]*?))?(?:-\d{8}|-\d{4}-\d{2}-\d{2})?$`)
	geminiElementDisplay = regexp.MustCompile(`^(?i)gemini(?:\s+\d+(?:\.\d+)*)?\s+([a-z]+)(?:\s+tiered)?(\s*\(.*\))?$`)
)

var knownModelNames = sync.OnceValue(func() map[string]string {
	out := map[string]string{
		"fable":  "Fable",
		"opus":   "Opus",
		"sonnet": "Sonnet",
		"haiku":  "Haiku",
	}
	add := func(opts []sessionproto.HarnessOption) {
		for _, o := range opts {
			if o.Value == "" || o.Label == "" || o.LabelCode != "" {
				continue
			}
			key := strings.ToLower(o.Value)
			if _, exists := out[key]; !exists {
				out[key] = o.Label
			}
		}
	}
	for _, h := range harnessdef.All {
		info := h.Info()
		add(info.FallbackModels)
		add(info.SubagentModels)
	}
	return out
})

func modelSeries(id string) (series string, version []int, ok bool) {
	if m := fullModelID.FindStringSubmatch(id); m != nil {
		return m[1] + m[3], parseVersion(m[2], "-"), true
	}
	if legacyModelID.MatchString(id) {
		return "", nil, false
	}
	if m := dottedModelID.FindStringSubmatch(id); m != nil {
		s := m[1]
		if m[3] != "" {
			s += "-" + m[3]
		}
		return s, parseVersion(m[2], "."), true
	}
	return "", nil, false
}

func parseVersion(s, sep string) []int {
	parts := strings.Split(s, sep)
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

func compareVersions(a, b []int) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return a[i] - b[i]
		}
	}
	return len(a) - len(b)
}

// shortenModelDisplayName 将 Antigravity 的 Gemini 元素模型展示名精简为对应元素名
// （如 "Gemini 4 Neon" → "Neon"、"Gemini Helium" → "Helium"、"Gemini 4 Hydrogen (High)" → "Hydrogen (High)"）；
// 非元素模型（如 "Gemini 3.5 Flash Lite"、"Gemini 4 Pro"）与其他品牌保持原名。
func shortenModelDisplayName(name string) string {
	trimmed := strings.TrimSpace(name)
	if len(trimmed) < 8 || (trimmed[0] != 'g' && trimmed[0] != 'G') || !strings.ContainsAny(trimmed, " \t") {
		return name
	}
	if m := geminiElementDisplay.FindStringSubmatch(trimmed); m != nil {
		if el, ok := sessionproto.LookupAgyElement(m[1]); ok {
			return el.Name + m[2]
		}
	}
	return name
}

// ReadableModel 把完整模型 ID（claude-opus-5-5、claude-haiku-4-5-20251001、claude-opus-5-5[1m]、claude-3-5-sonnet-20241022）、
// Antigravity 元素模型（gemini-4-neon、gemini-helium-tiered-xhigh 等）及工具内置别名（opus、sonnet、haiku、fable、flash_lite、flash、pro）
// 写成人看的名字；认不出的原样返回。
func ReadableModel(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if base, ok := strings.CutSuffix(id, "-thinking"); ok && base != "" {
		if name := readableClaudeModel(base); name != "" {
			return name + " (Thinking)"
		}
	}
	if name := readableClaudeModel(id); name != "" {
		return name
	}
	lower := strings.ToLower(id)
	if el, ok := geminiElementLower(lower); ok {
		return el.Name
	}
	if name, ok := knownModelNames()[lower]; ok {
		return name
	}
	return shortenModelDisplayName(id)
}

func readableClaudeModel(id string) string {
	var series, ver, ctx string
	if m := fullModelID.FindStringSubmatch(id); m != nil {
		series, ver, ctx = m[1], m[2], m[3]
	} else if m := legacyModelID.FindStringSubmatch(id); m != nil {
		ver, series, ctx = m[1], m[2], m[3]
	} else {
		return ""
	}
	name := strings.ToUpper(series[:1]) + series[1:] + " " + strings.ReplaceAll(ver, "-", ".")
	if ctx != "" {
		name += " (1M)"
	}
	return name
}

// Name 是菜单里给人看的名字：上报了显示名就按展示规则精简后返回，没报时按 ID 写（ReadableModel）。
func (o ModelOption) Name() string {
	if o.DisplayName != "" {
		return shortenModelDisplayName(o.DisplayName)
	}
	return ReadableModel(o.Value)
}

// ModelName 是模型 id 给人看的名字：先在 lists 里按完整 ID 或去掉思考强度变体后缀（-<effort>）后的基础 ID 查找，
// 找不到时按 ReadableModel 解析（Claude 完整/历史型号与工具内置别名），仍查不到则原样返回。
func ModelName(id string, lists ...[]ModelOption) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if name, ok := lookupModelName(id, lists...); ok {
		return name
	}
	if base, _, ok := sessionproto.SplitEffortVariant(id); ok {
		if name, ok := lookupModelName(base, lists...); ok {
			return name
		}
		if readable := ReadableModel(base); readable != base {
			return readable
		}
	}
	return ReadableModel(id)
}

func lookupModelName(id string, lists ...[]ModelOption) (string, bool) {
	for _, models := range lists {
		if i := slices.IndexFunc(models, func(o ModelOption) bool { return o.Value == id }); i >= 0 {
			return sessionproto.StripDisplayEffortSuffix(models[i].Name()), true
		}
	}
	return "", false
}

// EffortLabelIn 返回思考强度档位 effort 按语言 lang 本地化后的显示名；未知非空值原样返回。
func EffortLabelIn(effort, lang string) string {
	v := strings.TrimSpace(effort)
	if v == "" {
		return ""
	}
	msgs := helperlocales.In(lang)
	switch strings.ToLower(v) {
	case "none":
		return msgs.EffortNone()
	case "low":
		return msgs.EffortLow()
	case "medium":
		return msgs.EffortMedium()
	case "high":
		return msgs.EffortHigh()
	case "xhigh":
		return msgs.EffortXHigh()
	case "max":
		return msgs.EffortMax()
	default:
		return v
	}
}

var displayEffortSuffixes = []struct {
	suffix string
	level  string
}{
	{" (none)", "none"},
	{" (low)", "low"},
	{" (medium)", "medium"},
	{" (high)", "high"},
	{" (xhigh)", "xhigh"},
	{" (extra)", "xhigh"},
	{" (extra high)", "xhigh"},
	{" (max)", "max"},
}

// modelEffortSuffix 提取模型 ID 或展示名末尾附带的思考强度规范档位（none..max）；不含时返回空串。
func modelEffortSuffix(model string) string {
	lower := strings.ToLower(strings.TrimSpace(model))
	if lower == "" {
		return ""
	}
	if _, lv, ok := sessionproto.SplitEffortVariant(lower); ok {
		return lv
	}
	for _, s := range displayEffortSuffixes {
		if base, ok := strings.CutSuffix(lower, s.suffix); ok && strings.TrimSpace(base) != "" {
			return s.level
		}
	}
	return ""
}

// ModelShowsEffort 报告模型名或模型 ID 是否已包含思考强度后缀（如 -high、-xhigh 或 (High)）。
func ModelShowsEffort(model string) bool {
	return modelEffortSuffix(model) != ""
}

// SubagentModelParts 返回子代理面板要展示的模型名与需额外补显的思考强度：
// 声明了 SubagentRawModel 能力的工具直接保留远程返回的完整模型名/ID（不做元素名精简，也不剥离 -tiered 或思考强度后缀），其余工具沿用 ModelName；
// 仅当展示模型名本身已体现同一思考强度档位时才省去 extraEffort，避免把如 qwen-max + high 或不匹配的真实思考强度静默吞掉。
func SubagentModelParts(harness, model, effort string, lists ...[]ModelOption) (modelName, extraEffort string) {
	id := strings.TrimSpace(model)
	if id != "" {
		if harness != "" && HarnessInfo(harness).Caps.SubagentRawModel {
			modelName = id
		} else {
			modelName = ModelName(id, lists...)
		}
	}
	eff := strings.TrimSpace(effort)
	if eff != "" && modelEffortSuffix(modelName) != strings.ToLower(eff) {
		extraEffort = eff
	}
	return modelName, extraEffort
}

// SubagentModelText 将子代理的模型名与（在模型名未体现时）本地化思考强度拼为单段摘要文本。
func SubagentModelText(harness, model, effort, lang string, lists ...[]ModelOption) string {
	name, extraEffort := SubagentModelParts(harness, model, effort, lists...)
	effLabel := EffortLabelIn(extraEffort, lang)
	if name != "" && effLabel != "" {
		return name + " · " + effLabel
	}
	return cmp.Or(name, effLabel)
}

// IsOrchestratorModel 报告 id 是否为 Antigravity 的 Orchestrator 预设模型。
func IsOrchestratorModel(id string) bool {
	return sessionproto.IsOrchestratorModel(id)
}

// OrchestratorPresetLabel 从 "Orchestrator (Neon)" 中提取子菜单短名 "Neon"；不匹配时回退显示名或 ID。
func OrchestratorPresetLabel(displayName, id string) string {
	return sessionproto.OrchestratorPresetLabel(displayName, id)
}

// SplitOrchestrators 按 IsOrchestratorModel 拆分列表：≥2 个 Orchestrator 预设放入 submenu，
// 其余放入 flat；只有 1 个预设时不收进二级菜单，置于 flat 首位默认项之后（或最前）。
func SplitOrchestrators[T any](items []T, id func(T) string) (submenu, flat []T) {
	var orch, rest []T
	for _, item := range items {
		if IsOrchestratorModel(id(item)) {
			orch = append(orch, item)
		} else {
			rest = append(rest, item)
		}
	}
	if len(orch) >= 2 {
		return orch, rest
	}
	if len(orch) == 0 {
		return nil, items
	}
	if len(rest) > 0 && id(rest[0]) == DefaultModel {
		return nil, slices.Concat(rest[:1], orch, rest[1:])
	}
	return nil, slices.Concat(orch, rest)
}

// ResolveModelOptions 按中转目录、工具上报清单与 harness 统一算出两层可选模型（latest、older）。
// 中转只列它报的具体 ID；非中转时有工具清单则分层，还没报清单时模型目录就是清单的工具（CatalogModels）用目录里的，其余用后备清单。
func ResolveModelOptions(catalog coreapi.ModelCatalog, harness []ModelOption, tool string) (latest, older []ModelOption) {
	if catalog.Relay != "" {
		return CatalogModelOptions(catalog.Models), nil
	}
	if len(harness) == 0 {
		harness = CatalogModels(tool, catalog)
	}
	if len(harness) == 0 {
		return FallbackModels(tool), nil
	}
	return SplitModels(harness)
}

// ModelChoice 是设置页默认模型下拉的一项，供各端共用。
type ModelChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	ID    string `json:"id"`
	// IDName 是完整 ID 给人看的名字（ReadableModel：claude-opus-5-5 是 Opus 5.5），认不出时同 ID；没有完整 ID 时省掉。
	// 按模型存的设置（思考强度）照它说是哪个模型
	IDName                string   `json:"idName,omitempty"`
	Older                 bool     `json:"older"`
	EffortLevels          []string `json:"effortLevels"`
	SupportedEffortLevels []string `json:"-"` // 工具原始声明，包含子代理文件可指定的特殊模式
	DefaultEffort         string   `json:"-"` // 具体模型声明的默认强度
	SpeedTiers            []string `json:"-"` // 标准以外能用的速度档，供 DefaultSpeedChoices 汇总
	Orchestrator          bool     `json:"orchestrator,omitempty"`
	Preset                string   `json:"preset,omitempty"`
}

// BuildModelChoices 把分好层的模型清单转换为默认模型下拉项（过滤 DefaultModel，标注 Older 与 Orchestrator 预设）。
func BuildModelChoices(latest, older []ModelOption) []ModelChoice {
	out := make([]ModelChoice, 0, len(latest)+len(older))
	add := func(m ModelOption, old bool) {
		item := ModelChoice{
			Value:                 m.Value,
			Label:                 m.Name(),
			ID:                    m.FullID(),
			IDName:                ReadableModel(m.FullID()),
			Older:                 old,
			EffortLevels:          m.DeclaredEffortLevels(),
			SupportedEffortLevels: m.SupportedEffortLevels,
			DefaultEffort:         m.DefaultEffort,
			SpeedTiers:            m.SpeedTiers,
		}
		if IsOrchestratorModel(m.Value) {
			item.Orchestrator = true
			item.Preset = OrchestratorPresetLabel(m.Name(), m.Value)
		}
		out = append(out, item)
	}
	for _, m := range latest {
		if m.Value != DefaultModel {
			add(m, false)
		}
	}
	for _, m := range older {
		add(m, true)
	}
	return out
}

// MenuChoice 是下拉菜单里的键值对选项。
type MenuChoice struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// EffectiveReportedModel 返回当前对话实际在用的模型 ID：走中转且进程未起或未上报时回退为中转默认模型。
func EffectiveReportedModel(s State, catalog coreapi.ModelCatalog) string {
	reported := s.ReportedModel
	if catalog.Relay != "" && (!s.Process || reported == "") {
		reported = catalog.Model
	}
	return reported
}

// ModelMenuInput 是构造输入栏模型菜单规则的输入。
type ModelMenuInput struct {
	State          State
	Catalog        coreapi.ModelCatalog
	HarnessModels  []ModelOption
	Tool           string
	Ready          bool
	AccountWorking bool
}

// ModelMenuSpec 的 Chosen 是界面选中的实际模型，不写回会话覆盖值。
type ModelMenuSpec struct {
	fromRelay       bool
	accountWorking  bool
	Available       bool
	Harness         bool
	CanOpen         bool
	Chosen          string
	ChosenName      string
	InheritedEffort string
	FallbackModel   string
	// IconKey 是底栏模型按钮的图标键（ModelIconKey），IconSymbol 是对应的 Antigravity 元素符号（如 Ne、He），按选的、在用的、「默认」指向的模型依次取。
	IconKey       string
	IconSymbol    string
	Orchestrators []MenuChoice
	Latest        []MenuChoice
	Older         []MenuChoice
	LatestOptions []ModelOption
	OlderOptions  []ModelOption
}

// BuildModelMenu 统一计算输入栏模型菜单的可用性、默认/当前模型展示与分组条目。
func BuildModelMenu(in ModelMenuInput) ModelMenuSpec {
	spec := ModelMenuSpec{
		fromRelay:      in.Catalog.Relay != "",
		accountWorking: in.AccountWorking,
		Latest:         []MenuChoice{},
		Older:          []MenuChoice{},
	}
	own := in.HarnessModels
	if len(in.State.Models) > 0 && in.Catalog.Relay == "" {
		own = in.State.Models
	}
	var latest, older []ModelOption
	if in.Ready {
		latest, older = ResolveModelOptions(in.Catalog, own, in.Tool)
	}
	spec.LatestOptions, spec.OlderOptions = latest, older
	spec.Available = in.Ready && !in.AccountWorking
	spec.Harness = spec.Available && in.Catalog.Relay == ""
	nameLists := modelNameLists(latest, older, in)
	active := EffectiveReportedModel(in.State, in.Catalog)
	if in.State.Model != nil && *in.State.Model != "" && *in.State.Model != DefaultModel {
		active = *in.State.Model
	}
	if active == "" || active == DefaultModel {
		active = in.Catalog.Model
	}
	if active == DefaultModel {
		active = ""
	}

	if active == "" {
		for _, o := range own {
			if o.Value == DefaultModel {
				active = o.ResolvedModel
				break
			}
		}
	}
	spec.FallbackModel = active
	spec.Chosen = active
	if o, ok := menuModel(active, latest, older); ok {
		spec.Chosen = o.Value
		spec.InheritedEffort = in.Catalog.ModelEfforts[o.FullID()]
	}
	spec.InheritedEffort = cmp.Or(spec.InheritedEffort, in.Catalog.ModelEfforts[active], in.Catalog.Effort)
	spec.ChosenName = resolveModelName(spec.Chosen, nameLists, in.Catalog.Models)
	sub, flat := SplitOrchestrators(latest, func(o ModelOption) string { return o.Value })
	if len(sub) > 0 {
		spec.Orchestrators = make([]MenuChoice, 0, len(sub))
		for _, o := range sub {
			spec.Orchestrators = append(spec.Orchestrators, MenuChoice{
				Value: o.Value,
				Name:  OrchestratorPresetLabel(o.Name(), o.Value),
			})
		}
	}
	spec.IconKey, spec.IconSymbol = modelIconWithName(active, spec.ChosenName)
	spec.Latest = nonDefaultMenuChoices(flat)
	spec.Older = nonDefaultMenuChoices(older)
	spec.CanOpen = spec.Available && len(spec.Latest)+len(spec.Older)+len(spec.Orchestrators) > 0
	return spec
}

func menuModel(id string, lists ...[]ModelOption) (ModelOption, bool) {
	for _, list := range lists {
		if m, ok := MatchModelTarget(list, id, func(m ModelOption) (string, string) {
			if m.Value == DefaultModel {
				return "", ""
			}
			return m.Value, m.ResolvedModel
		}, nil); ok {
			return m, true
		}
	}
	return ModelOption{}, false
}

func modelNameLists(latest, older []ModelOption, in ModelMenuInput) [][]ModelOption {
	var lists [][]ModelOption
	if len(latest) > 0 {
		lists = append(lists, latest)
	}
	if len(older) > 0 {
		lists = append(lists, older)
	}
	if len(in.State.Models) > 0 {
		lists = append(lists, in.State.Models)
	}
	if len(in.HarnessModels) > 0 {
		lists = append(lists, in.HarnessModels)
	}
	return lists
}

func resolveModelName(id string, lists [][]ModelOption, catalog []coreapi.RelayModel) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return ""
	}
	if name, ok := lookupModelName(trimmed, lists...); ok {
		return name
	}
	if name, ok := lookupCatalogModelName(trimmed, catalog); ok {
		return name
	}
	if base, _, ok := sessionproto.SplitEffortVariant(trimmed); ok {
		if name, ok := lookupModelName(base, lists...); ok {
			return name
		}
		if name, ok := lookupCatalogModelName(base, catalog); ok {
			return name
		}
		if readable := ReadableModel(base); readable != base {
			return readable
		}
	}
	return ReadableModel(trimmed)
}

func lookupCatalogModelName(id string, catalog []coreapi.RelayModel) (string, bool) {
	for _, m := range catalog {
		if m.ID == id {
			return sessionproto.StripDisplayEffortSuffix(ModelOption{Value: m.ID, DisplayName: m.DisplayName}.Name()), true
		}
	}
	return "", false
}

func nonDefaultMenuChoices(list []ModelOption) []MenuChoice {
	out := make([]MenuChoice, 0, len(list))
	for _, o := range list {
		if o.Value != DefaultModel {
			out = append(out, MenuChoice{Value: o.Value, Name: o.Name()})
		}
	}
	return out
}

// EffortSpec 是跨端共用的思考强度选择器规则投影。
type EffortSpec struct {
	Visible     bool
	Modes       []MenuChoice
	Active      string
	ActiveIndex int
	Levels      []string
}

// EffortLevelIndex 返回思考强度档位在给定档位列表中的 1-based 索引，不在列表中时返回 0。
func EffortLevelIndex(level string, levels []string) int {
	if level == "" {
		return 0
	}
	if i := slices.Index(levels, level); i >= 0 {
		return i + 1
	}
	return 0
}

// EffortMenu 用配置补全进程还未上报的强度，不把继承的值写成显式覆盖。
func (m ModelMenuSpec) EffortMenu(s State) EffortSpec {
	if m.fromRelay {
		// 历史里的模型名和能力清单可能来自切换前的账号。与模型按钮使用同一份中转清单。
		if !s.Process && s.ReportedModel != "" && s.ReportedModel != m.FallbackModel {
			s.Usage.AppliedEffort = ""
		}
		s.ReportedModel, s.Models = m.FallbackModel, nil
	}
	return BuildEffortSpec(s, m.FallbackModel, m.InheritedEffort, m.LatestOptions, m.OlderOptions)
}

// FindConfigOption 在 ACP 动态下发的 configOptions 中按 category 或 id 查找首项（不区分大小写）。
func FindConfigOption(opts []ConfigOption, category, id string) *ConfigOption {
	for i := range opts {
		if (category != "" && strings.EqualFold(opts[i].Category, category)) || (id != "" && strings.EqualFold(opts[i].ID, id)) {
			return &opts[i]
		}
	}
	return nil
}

// ApplyConfigOptionModels 在常规模型清单未就绪（spec.CanOpen 为假）且未处于切号中时，用 ACP 动态下发的 model configOption 兜底填充菜单。
func ApplyConfigOptionModels(spec *ModelMenuSpec, opts []ConfigOption) {
	if spec.accountWorking || spec.CanOpen {
		return
	}
	opt := FindConfigOption(opts, "model", "model")
	if opt == nil || len(opt.Options) == 0 {
		return
	}
	choices := make([]MenuChoice, 0, len(opt.Options))
	chosen := cmp.Or(spec.Chosen, opt.CurrentValue)
	chosenName := spec.ChosenName
	for _, ch := range opt.Options {
		name := cmp.Or(ch.Name, ReadableModel(ch.Value))
		choices = append(choices, MenuChoice{Value: ch.Value, Name: name})
		if ch.Value == chosen && chosenName == "" {
			chosenName = name
		}
	}
	spec.Available = true
	spec.Latest = choices
	spec.Chosen = chosen
	spec.ChosenName = cmp.Or(chosenName, ReadableModel(chosen))
	if (spec.IconKey == "" || spec.IconKey == ModelIconDefault) && chosen != "" {
		spec.IconKey = ModelIconKey(chosen)
		spec.IconSymbol = ModelIconSymbol(spec.IconKey)
	}
	spec.CanOpen = len(choices) > 0
}

// ApplyConfigOptionEffort 在常规思考强度规则不可见（spec.Visible 为假）时，用 ACP 动态下发的 reasoning/thought_level 兜底，
// 并返回原始动态选项列表供界面按原生名称展示。
func ApplyConfigOptionEffort(spec *EffortSpec, opts []ConfigOption) []ConfigOptionChoice {
	if spec.Visible {
		return nil
	}
	opt := FindConfigOption(opts, "reasoning", "thought_level")
	if opt == nil || len(opt.Options) == 0 {
		return nil
	}
	if spec.Active == "" {
		spec.Active = opt.CurrentValue
	}
	levels := make([]string, 0, len(opt.Options))
	for i, ch := range opt.Options {
		levels = append(levels, ch.Value)
		if ch.Value == spec.Active {
			spec.ActiveIndex = i + 1
		}
	}
	spec.Visible = true
	spec.Levels = levels
	return opt.Options
}

// BuildEffortSpec 按当前模型声明分开普通档位和特殊模式。
func BuildEffortSpec(s State, fallbackModel, inherited string, lists ...[]ModelOption) EffortSpec {
	levels := s.EffortLevels(fallbackModel, lists...)
	model := s.activeModel(fallbackModel)
	o, ok := menuModel(model, s.Models)
	if !ok {
		o, _ = menuModel(model, lists...)
	}
	var modes []MenuChoice
	for _, choice := range []MenuChoice{{sessionproto.CodexUltra, "Ultra"}, {sessionproto.CodexPersistent, "Persistent"}} {
		if sessionproto.ValidEffort(s.Harness, choice.Value) && slices.Contains(o.SupportedEffortLevels, choice.Value) {
			modes = append(modes, choice)
		}
	}
	var chosen, active, variant string
	if base, level, ok := sessionproto.SplitEffortVariant(model); ok && base == o.Value {
		variant = level
	}
	if s.Effort != nil {
		chosen = *s.Effort
	}
	for _, v := range []string{chosen, s.Usage.AppliedEffort, variant, inherited, o.DefaultEffort} {
		if v != "" && (slices.Contains(levels, v) || slices.ContainsFunc(modes, func(c MenuChoice) bool { return c.Value == v })) {
			active = v
			break
		}
	}
	return EffortSpec{
		Visible:     len(levels) > 0 || len(modes) > 0,
		Modes:       modes,
		Active:      active,
		ActiveIndex: EffortLevelIndex(active, levels),
		Levels:      levels,
	}
}
