package chat

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// harnessInfo 是工具 name 编进去的描述（hub/chat 不分设备，同 PermissionModesFor）。
func harnessInfo(name string) sessionproto.HarnessInfo { return harnessdef.For(name).Info() }

// supportsEffort 报告工具描述 info 下的模型 model 支不支持思考强度档位 level：Orchestrator 预设不支持；描述按模型 ID 限定了档位
// （ModelEfforts）的只认那几档（空 Match 作该工具的兜底档位）；固定分档工具（EffortFixed）只认 Caps.EffortLevels。
func supportsEffort(info sessionproto.HarnessInfo, model, level string) bool {
	if !slices.Contains(sessionproto.KnownEffortLevels, level) || IsOrchestratorModel(model) {
		return false
	}
	if info.Caps.Effort == "" {
		return false
	}
	m := strings.ToLower(strings.TrimSpace(model))
	for _, e := range info.ModelEfforts {
		if strings.Contains(m, strings.ToLower(e.Match)) {
			return slices.Contains(e.Levels, level)
		}
	}
	if info.Caps.Effort == sessionproto.EffortFixed && len(info.Caps.EffortLevels) > 0 {
		return slices.Contains(info.Caps.EffortLevels, level)
	}
	return true
}

// CatalogModelOptions 把核心目录项（config.models.read）转为界面共用的 ModelOption，保留档位声明。
func CatalogModelOptions(models []coreapi.RelayModel) []ModelOption {
	out := make([]ModelOption, len(models))
	for i, m := range models {
		out[i] = ModelOption{
			Value:                 m.ID,
			DisplayName:           m.DisplayName,
			ResolvedModel:         m.ID,
			SupportsEffort:        m.SupportsEffort,
			SupportedEffortLevels: slices.Clone(m.SupportedEffortLevels),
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

// FallbackEffortLevels 返回工具描述 info 下模型 model 未显式声明档位时的兜底思考强度档位（Orchestrator 预设或无档位时返回非 nil 空切片），
// 从 sessionproto.FallbackEffortLevels 里挑，所以不会给出 none。
func FallbackEffortLevels(info sessionproto.HarnessInfo, model string) []string {
	if IsOrchestratorModel(model) {
		return []string{}
	}
	out := make([]string, 0, len(sessionproto.FallbackEffortLevels))
	for _, lv := range sessionproto.FallbackEffortLevels {
		if supportsEffort(info, model, lv) {
			out = append(out, lv)
		}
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

// EffortLevels 按对话状态与后备清单（空白对话尚未收到 initialize 时）计算当前生效模型支持的思考强度档位。
func (s State) EffortLevels(fallbackModel string, fallbackLists ...[]ModelOption) []string {
	active := s.ReportedModel
	if s.Model != nil && *s.Model != "" && *s.Model != DefaultModel {
		active = *s.Model
	}
	if active == "" {
		active = fallbackModel
	}
	info := harnessInfo(s.Harness)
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

// effortLevelsIn 返回工具描述 info 下的模型 model 在 lists 下支持的思考强度档位；模型明确不支持思考强度时返回空切片。
func effortLevelsIn(info sessionproto.HarnessInfo, model string, lists ...[]ModelOption) []string {
	if IsOrchestratorModel(model) {
		return []string{}
	}
	if levels, ok := declaredEffortLevelsIn(model, lists...); ok {
		return levels
	}
	return FallbackEffortLevels(info, model)
}

// declaredEffortLevelsIn 在 lists 里按两轮匹配找第一项显式声明了思考强度档位的 model
// （先全列表精确匹配 Value 或 ResolvedModel，若精确命中但均未声明档位则停止，不再按变体后缀剥离；
// 未精确命中时再按 SplitEffortVariant 剥离变体后缀后的基础 ID 匹配）；空值与 DefaultModel 不查。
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
	return fallbackModels()[harnessdef.For(harness).Name()]
}

// fallbackModels 是各工具的 FallbackModels（输入栏每次重画都要取，只算一次）。
var fallbackModels = sync.OnceValue(func() map[string][]ModelOption {
	out := map[string][]ModelOption{}
	for _, h := range harnessdef.All {
		for _, o := range h.Info().FallbackModels {
			out[h.Name()] = append(out[h.Name()], ModelOption{Value: o.Value, DisplayName: o.Label})
		}
	}
	return out
})

// CatalogModels 是工具 harness 的模型目录 catalog 当作它自己的模型清单时的那份（描述的 Caps.CatalogModels，对话还没报清单时
// 先用它）；不是这样的工具、在用中转时是 nil。
func CatalogModels(harness string, catalog coreapi.ModelCatalog) []ModelOption {
	if catalog.Relay != "" || !harnessInfo(harness).Caps.CatalogModels {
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

// modelInfo 是清单里一项的样子：full 是固定版本的完整 ID（不是别名）；series 是系列（完整 ID 看它自己，别名看它指向的完整 ID，
// 没报就按别名本身，opus 就是 opus 系列；「默认」没报指向谁时是空）；aliased：有别名指向这个完整 ID。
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

// newestUncovered 是没有别名的各系列里版本最新的那一项：系列 → 下标。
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
	fullModelID   = regexp.MustCompile(`^claude-([a-z]+)-(\d+(?:-\d{1,2})*)(?:-\d{8})?(\[1m\])?$`)
	legacyModelID = regexp.MustCompile(`^claude-(\d+(?:-\d{1,2})*)-([a-z]+)(?:-\d{8})?(\[1m\])?$`)
	dottedModelID = regexp.MustCompile(`^([a-z]+)-(\d+(?:\.\d+)*)(?:-([a-z][a-z0-9-]*?))?(?:-\d{8}|-\d{4}-\d{2}-\d{2})?$`)
)

// knownModelNames 汇总各工具描述里固定名称的模型别名（FallbackModels 与 SubagentModels，跳过随语言变化的默认/继承项）。
var knownModelNames = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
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

// modelSeries 是完整模型 ID 的系列和版本：
//   - Claude：claude-opus-4-6 → opus、[4 6]，claude-opus-5-5[1m] → opus[1m]、[5 5]
//   - 非 Claude 点分版本：gpt-6.2-sol → gpt-sol、[6 2]，gpt-6-luna → gpt-luna、[6]，gpt-5.4 → gpt、[5 4]
//
// 别名（opus、default）和认不出的 ok 为假。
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

// compareVersions 逐段比版本号，前面都一样时段数多的大。
func compareVersions(a, b []int) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return a[i] - b[i]
		}
	}
	return len(a) - len(b)
}

// ReadableModel 把完整模型 ID（claude-opus-5-5、claude-haiku-4-5-20251001、claude-opus-5-5[1m]、claude-3-5-sonnet-20241022）
// 及工具内置别名（opus、sonnet、haiku、fable、flash_lite、flash、pro）写成人看的名字；认不出的原样返回。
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
	if name, ok := knownModelNames()[strings.ToLower(id)]; ok {
		return name
	}
	return id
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

// Name 是菜单里给人看的名字：Claude Code 报了显示名就用它，没报时按 ID 写（ReadableModel）。
func (o ModelOption) Name() string {
	if o.DisplayName != "" {
		return o.DisplayName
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

// IsOrchestratorModel 报告 id 是否为 Antigravity 的 Orchestrator 预设模型。
func IsOrchestratorModel(id string) bool {
	return sessionproto.IsOrchestratorModel(id)
}

// OrchestratorPresetLabel 从 "Orchestrator (Neon)" 中提取子菜单短名 "Neon"；不匹配时回退显示名或 ID。
func OrchestratorPresetLabel(displayName, id string) string {
	const prefix = "Orchestrator ("
	name := strings.TrimSpace(displayName)
	if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ")") {
		if inner := strings.TrimSpace(name[len(prefix) : len(name)-1]); inner != "" {
			return inner
		}
	}
	if name != "" {
		return name
	}
	return strings.TrimSpace(id)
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
	IDName       string   `json:"idName,omitempty"`
	Older        bool     `json:"older"`
	EffortLevels []string `json:"effortLevels"`
	Orchestrator bool     `json:"orchestrator,omitempty"`
	Preset       string   `json:"preset,omitempty"`
}

// BuildModelChoices 把分好层的模型清单转换为默认模型下拉项（过滤 DefaultModel，标注 Older 与 Orchestrator 预设）。
func BuildModelChoices(latest, older []ModelOption) []ModelChoice {
	out := make([]ModelChoice, 0, len(latest)+len(older))
	add := func(m ModelOption, old bool) {
		item := ModelChoice{
			Value:        m.Value,
			Label:        m.Name(),
			ID:           m.FullID(),
			IDName:       ReadableModel(m.FullID()),
			Older:        old,
			EffortLevels: m.DeclaredEffortLevels(),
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

// ModelMenuSpec 是跨端共用的输入栏模型选择器投影。InUseIsDefault：没选模型时，在用的就是「默认」现在指向的那个
// （或清单说不出默认指向谁）；为假时按钮只写 InUse，不写「默认」，免得照会话记录接着别的模型的对话也显示成默认。
type ModelMenuSpec struct {
	Available      bool
	Harness        bool
	CanOpen        bool
	Chosen         string
	ChosenName     string
	InUse          string
	InUseIsDefault bool
	FallbackModel  string
	Orchestrators  []MenuChoice
	Latest         []MenuChoice
	Older          []MenuChoice
	LatestOptions  []ModelOption
	OlderOptions   []ModelOption
}

// BuildModelMenu 统一计算输入栏模型菜单的可用性、默认/当前模型展示与分组条目。
func BuildModelMenu(in ModelMenuInput) ModelMenuSpec {
	spec := ModelMenuSpec{
		Latest: []MenuChoice{},
		Older:  []MenuChoice{},
	}
	var latest, older []ModelOption
	if in.Ready {
		latest, older = ResolveModelOptions(in.Catalog, in.HarnessModels, in.Tool)
		spec.FallbackModel = in.Catalog.Model
	}
	spec.LatestOptions, spec.OlderOptions = latest, older
	spec.Available = in.Ready && !in.AccountWorking
	spec.Harness = spec.Available && in.Catalog.Relay == ""
	spec.CanOpen = spec.Available && (spec.Harness || len(latest) > 0)

	nameLists := modelNameLists(latest, older, in)
	if reported := EffectiveReportedModel(in.State, in.Catalog); reported != "" {
		spec.InUse = resolveModelName(reported, nameLists, in.Catalog.Models)
		spec.InUseIsDefault = IsDefaultTarget(reported, in.HarnessModels, latest, older)
	}
	if in.State.Model != nil && *in.State.Model != DefaultModel {
		spec.Chosen = *in.State.Model
		if spec.Chosen != "" {
			spec.ChosenName = resolveModelName(spec.Chosen, nameLists, in.Catalog.Models)
		}
	}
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
	spec.Latest = nonDefaultMenuChoices(flat)
	spec.Older = nonDefaultMenuChoices(older)
	return spec
}

// modelNameLists 汇总用于解析 InUse / ChosenName 显示名的候选模型清单：
// 即使 Ready 尚未为真（重开对话首帧目录仍在加载），也优先从对话初始快照自带的 Models 与已缓存的 HarnessModels 中查找显示名。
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

// resolveModelName 优先从已展开的选项列表查显示名，未命中时再只读扫描 Catalog.Models，避免每次状态推送无条件复制整份目录。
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
			name := m.DisplayName
			if name == "" {
				name = ReadableModel(m.ID)
			}
			return sessionproto.StripDisplayEffortSuffix(name), true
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
	Chosen      string
	Applied     string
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

// BuildEffortSpec 统一计算当前模型的思考强度可见性、允许档位、选中值与生效值。
func BuildEffortSpec(s State, fallbackModel string, lists ...[]ModelOption) EffortSpec {
	levels := s.EffortLevels(fallbackModel, lists...)
	chosen := ""
	if s.Effort != nil {
		chosen = *s.Effort
	}
	applied := s.Usage.AppliedEffort
	active := chosen
	if active == "" {
		active = applied
	}
	return EffortSpec{
		Visible:     len(levels) > 0,
		Chosen:      chosen,
		Applied:     applied,
		Active:      active,
		ActiveIndex: EffortLevelIndex(active, levels),
		Levels:      levels,
	}
}

// IsDefaultTarget：模型 id 是不是清单里「默认」那一项现在对应的完整模型（含思考强度变体后缀）；清单说不出默认指向谁时算是。
func IsDefaultTarget(id string, lists ...[]ModelOption) bool {
	base, _, hasVariant := sessionproto.SplitEffortVariant(id)
	for _, models := range lists {
		if i := slices.IndexFunc(models, func(o ModelOption) bool { return o.Value == DefaultModel }); i >= 0 && models[i].ResolvedModel != "" {
			resolved := models[i].ResolvedModel
			return resolved == id || (hasVariant && resolved == base)
		}
	}
	return true
}
