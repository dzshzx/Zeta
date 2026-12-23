// Package composer 统一封装与界面框架无关的输入栏纯规则：发送/排队/插话/停止/压缩按钮可用性、
// 权限模式与斜杠命令补全、草稿键/签名/预览/撤回拼接、排队消息摘要与用量文本格式化。
// Windows（windows/internal/ui）与核心桥（hub/mobile）共用本包。
package composer

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat"
	hublocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// DraftSaveDelay 是输入停顿多久后把草稿写盘。
const DraftSaveDelay = time.Second

// Choice 是下拉菜单或选项组里的一项。
type Choice struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// ProjectionInput 是计算输入栏启动项可改与权限/排队状态投影的输入。
type ProjectionInput struct {
	HasConv       bool
	EmptySession  bool
	ConvCanSwitch bool
	Harness       string
	Info          *sessionproto.HarnessInfo
	State         chat.State
}

// Projection 是跨端统一的输入栏控制状态投影。
type Projection struct {
	CanEditLaunch bool // 新对话发出第一句前能改工具与启动项
	EffectiveMode string
	ModeLabel     string   // 权限模式按钮上显示的字（未选时按工具给：默认权限 / 默认模式）
	Modes         []Choice // 这个对话的工具能选的模式（由各工具定义提供）
	Permissions   []PermissionMenu
	Queued        []QueuedItem
	AllowAll      *chat.AllowAll // Antigravity 对话的「本对话全部放行」（开、锁定），其余工具的对话为 nil
}

// ModeState 汇总当前对话经静态工具定义与 ACP 动态 configOptions 合并后的权限模式展示状态。
type ModeState struct {
	Effective string
	Label     string
	Native    string
	Extra     []chat.ConfigOptionChoice
}

// ResolveMode 按给定工具描述与会话状态解析生效权限模式、展示文案与静态清单之外的动态模式选项。
func ResolveMode(info sessionproto.HarnessInfo, s chat.State) ModeState {
	return resolveModeLocalized(info.In(i18n.Locale()), s)
}

func resolveModeLocalized(loc sessionproto.HarnessInfo, s chat.State) ModeState {
	modeOpt := chat.FindConfigOption(s.ConfigOptions, "mode", "mode")
	effective := s.Mode.Effective()
	if effective == "" && modeOpt != nil {
		effective = modeOpt.CurrentValue
	}
	native := strings.TrimSpace(s.Mode.Native)
	label := modeLabelLocalized(loc, effective)
	if _, known := loc.PermissionModeOption(effective); !known && effective != "" {
		matched := false
		if modeOpt != nil {
			for _, ch := range modeOpt.Options {
				if ch.Value == effective || (native != "" && ch.Value == native) {
					label = cmp.Or(ch.Name, ch.Value)
					matched = true
					break
				}
			}
		}
		if !matched && native != "" {
			label = native
		}
	}
	var extra []chat.ConfigOptionChoice
	if modeOpt != nil && len(modeOpt.Options) > 0 {
		for _, ch := range modeOpt.Options {
			if !slices.ContainsFunc(loc.PermissionModeOptions, func(o sessionproto.HarnessOption) bool { return o.Value == ch.Value }) {
				extra = append(extra, ch)
			}
		}
	}
	return ModeState{
		Effective: effective,
		Label:     label,
		Native:    native,
		Extra:     extra,
	}
}

// Project 一次性算出输入栏的启动项可改、权限模式与排队摘要。
func Project(in ProjectionInput) Projection {
	harness := cmp.Or(in.State.Harness, in.Harness)
	info := chat.HarnessInfo(harness)
	if in.Info != nil && in.Info.Name != "" {
		info = *in.Info
	}
	loc := info.In(i18n.Locale())
	resolved := resolveModeLocalized(loc, in.State)
	modes := modeChoicesLocalized(loc)
	for _, ch := range resolved.Extra {
		if !slices.ContainsFunc(modes, func(m Choice) bool { return m.Value == ch.Value }) {
			modes = append(modes, Choice{Value: ch.Value, Name: cmp.Or(ch.Name, ch.Value)})
		}
	}
	return Projection{
		CanEditLaunch: in.HasConv && in.EmptySession && in.State.CanSwitchHarness() && in.ConvCanSwitch,
		EffectiveMode: resolved.Effective,
		ModeLabel:     resolved.Label,
		Modes:         modes,
		Permissions:   permissionMenusLocalized(loc, resolved.Effective),
		AllowAll:      in.State.AllowAll,
		Queued:        ProjectQueued(in.State.Queued),
	}
}

// CanSend 报告输入栏此刻是否允许发出消息：对话就绪、无上传中附件，且至少有非空白文字、图片或已传文件之一。
func CanSend(ready, uploading bool, text string, imageCount, fileEntryCount int) bool {
	if !ready || uploading {
		return false
	}
	return strings.TrimSpace(text) != "" || imageCount > 0 || fileEntryCount > 0
}

// PermissionMenu 是输入栏里一项逐项权限（Codex 的审批策略、审批方、沙箱）：Value 是这个对话里选的，空是照设置；Label 是它的叫法。
// 选、取消都走 chat.Conversation.TogglePermission。
type PermissionMenu struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Value   string   `json:"value"`
	Label   string   `json:"label"`
	Choices []Choice `json:"choices"`
}

// PermissionMenus 是工具描述 info 的各项逐项权限在模式 mode 下的样子；没有逐项权限的工具为 nil。
func PermissionMenus(info sessionproto.HarnessInfo, mode string) []PermissionMenu {
	if len(info.PermissionFields) == 0 {
		return nil
	}
	return permissionMenusLocalized(info.In(i18n.Locale()), mode)
}

func permissionMenusLocalized(loc sessionproto.HarnessInfo, mode string) []PermissionMenu {
	if len(loc.PermissionFields) == 0 {
		return nil
	}
	var out []PermissionMenu
	picks, _ := loc.PermissionPicks(mode)
	unset := modeLabelLocalized(loc, loc.DefaultMode)
	for _, f := range loc.PermissionFields {
		m := PermissionMenu{Key: f.Key, Name: f.Label, Value: picks[f.Key], Label: unset}
		for _, o := range f.Options {
			m.Choices = append(m.Choices, Choice{Value: o.Value, Name: o.Label})
			if o.Value == m.Value {
				m.Label = o.Label
			}
		}
		out = append(out, m)
	}
	return out
}

// ModeChoicesForInfo 返回工具描述 info 按当前语言出好标签的有序模式选项列表。
func ModeChoicesForInfo(info sessionproto.HarnessInfo) []Choice {
	return modeChoicesLocalized(info.In(i18n.Locale()))
}

func modeChoicesLocalized(loc sessionproto.HarnessInfo) []Choice {
	modes := loc.PermissionModeOptions
	out := make([]Choice, 0, len(modes))
	for _, m := range modes {
		out = append(out, Choice{Value: m.Value, Name: m.Label})
	}
	return out
}

// ModeLabelForInfo 从工具描述 info 返回权限模式 mode 按当前语言显示的标签；
// 空串返回工具描述里未选时的叫法（ModeUnset），不认识时原样返回。
func ModeLabelForInfo(info sessionproto.HarnessInfo, mode string) string {
	return modeLabelLocalized(info.In(i18n.Locale()), mode)
}

func modeLabelLocalized(loc sessionproto.HarnessInfo, mode string) string {
	if opt, ok := loc.PermissionModeOption(mode); ok {
		return opt.Label
	}
	if mode == "" {
		return loc.ModeUnset.Label
	}
	return mode
}

// ModeLabelFor 返回工具 harness 下权限模式 mode 按当前语言显示的标签；
// 空串返回工具描述里未选时的叫法（ModeUnset），不认识时原样返回。
func ModeLabelFor(harness, mode string) string {
	return ModeLabelForInfo(chat.HarnessInfo(harness), mode)
}

func utf16ToRunesExact(text string, utf16Offset int) (int, bool) {
	if utf16Offset < 0 {
		return 0, false
	}
	n, units := 0, 0
	for _, r := range text {
		if units == utf16Offset {
			return n, true
		}
		if units > utf16Offset {
			return 0, false
		}
		units += utf16.RuneLen(r)
		n++
	}
	return n, units == utf16Offset
}

// RunesToUTF16 把 Unicode 码点偏移换算为 UTF-16 代码单元偏移。
func RunesToUTF16(text string, runeOffset int) int {
	units := 0
	for i, r := range []rune(text) {
		if i >= runeOffset {
			break
		}
		units += utf16.RuneLen(r)
	}
	return units
}

// CanPrepareForSlash 判断会话状态是否满足斜杠预启动前提：对话就绪、工作目录无故障且进程尚未启动、未被占线。
func CanPrepareForSlash(hasConv bool, cwdProblem string, s chat.State) bool {
	return hasConv && cwdProblem == "" && !s.Process && !s.Blocked
}

// ShouldPrepareForSlash 判断输入斜杠命令时是否应该先预启动后台进程：
// 仅在光标前刚从“非斜杠词”变为“斜杠词”且满足 CanPrepareForSlash 时返回 true。
func ShouldPrepareForSlash(wasTyping, nowTyping, hasConv bool, cwdProblem string, s chat.State) bool {
	return nowTyping && !wasTyping && CanPrepareForSlash(hasConv, cwdProblem, s)
}

// SuggestCommands 计算光标处（按码点）的斜杠命令建议列表；工具启用 DollarSkillTrigger 时兼认 $ 仅提示技能；allowSettings 为真时在 / 下追加本地设置命令。
func SuggestCommands(text string, caretRunes int, s chat.State, allowSettings bool) (chat.Slash, []chat.Command, bool) {
	slash, typing := chat.SlashAtFor(text, caretRunes, s.Harness)
	if !typing {
		return slash, nil, false
	}
	var local []chat.Command
	if allowSettings && slash.TriggerChar() == '/' {
		local = chat.SettingsCommandsFor(s.Harness)
	}
	return slash, chat.SuggestFor(s.Commands, slash, local...), true
}

// SuggestCommandsUTF16 按 UTF-16 代码单元光标计算斜杠命令建议列表；越界或落入代理对中间时不提示。
func SuggestCommandsUTF16(text string, caretUTF16 int, s chat.State, allowSettings bool) (chat.Slash, []chat.Command, bool) {
	caretRunes, ok := utf16ToRunesExact(text, caretUTF16)
	if !ok {
		return chat.Slash{}, nil, false
	}
	return SuggestCommands(text, caretRunes, s, allowSettings)
}

// CompleteUTF16For 按工具 harness 在 UTF-16 光标处补全斜杠命令或 $ 技能 name，返回替换后的文本与新的 UTF-16 光标；越界或落入代理对中间时原样返回。
func CompleteUTF16For(text string, caretUTF16 int, name, harness string) (string, int) {
	caretRunes, ok := utf16ToRunesExact(text, caretUTF16)
	if !ok {
		return text, caretUTF16
	}
	slash, ok := chat.SlashAtFor(text, caretRunes, harness)
	if !ok {
		return text, caretUTF16
	}
	next, caretRunes := slash.Complete(text, name)
	return next, RunesToUTF16(next, caretRunes)
}

// ResolveSettingsCommandFor 按工具能力识别裸设置命令（工具不支持工具权限表时不拦截 /permissions）；正在编辑旧消息时不拦截。
func ResolveSettingsCommandFor(harness, text string, editing bool) string {
	if editing {
		return ""
	}
	return chat.SettingsCommandFor(harness, text)
}

// DraftKey 计算草稿存储键：优先已有会话号，其次对话态会话号；空白新对话共用 drafts.NewKey，其余不存。
func DraftKey(sessionID, stateSession string, itemCount int) string {
	switch {
	case sessionID != "":
		return sessionID
	case stateSession != "":
		return stateSession
	case itemCount == 0:
		return drafts.NewKey
	}
	return ""
}

// ContentHash 计算内联图片内容的 128-bit 十六进制摘要（草稿存储文件名）。
func ContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// DraftSignature 为草稿文本、图片哈希列表与已传文件条目生成唯一变更签名。
func DraftSignature(text string, imageHashes, fileEntries []string) string {
	var b strings.Builder
	b.WriteString(text)
	for _, h := range imageHashes {
		b.WriteString("\x00i" + h)
	}
	for _, entry := range fileEntries {
		if entry != "" {
			b.WriteString("\x00f" + entry)
		}
	}
	return b.String()
}

// BuildDraftRecord 构造一份待保存的草稿记录（光标置于末尾，按 UTF-16 计数）。
func BuildDraftRecord(key, text string, at time.Time, images []drafts.Image, files []drafts.File) drafts.Draft {
	n := drafts.UTF16Len(text)
	return drafts.Draft{
		Key:       key,
		Text:      text,
		Selection: [2]int{n, n},
		Images:    images,
		Files:     files,
		At:        at.UnixMilli(),
	}
}

// RowDraftPreview 生成会话列表行尾的草稿单行预览；当前输入栏正在编辑的草稿不重复展示。
func RowDraftPreview(records map[string]drafts.Draft, activeKey, sessionID string) (string, bool) {
	if sessionID == "" || sessionID == activeKey {
		return "", false
	}
	r, ok := records[sessionID]
	if !ok {
		return "", false
	}
	r.Files = slices.Clone(r.Files)
	for i, f := range r.Files {
		if f.Label == "" {
			r.Files[i].Label = attach.EntryName(f.Entry)
		}
	}
	return drafts.Preview(r), true
}

// MergePutBackText 把撤回或发送失败的消息正文放回输入框前面，保留用户已经输入的内容。
func MergePutBackText(recalledText, currentText string) string {
	if recalledText == "" {
		return currentText
	}
	if strings.TrimSpace(currentText) != "" {
		return recalledText + "\n" + currentText
	}
	return recalledText
}

// QueuedItem 是排队条里一条消息的跨端统一摘要。
type QueuedItem struct {
	UUID      string `json:"uuid"`
	Preview   string `json:"preview"`
	Images    int    `json:"images"`
	Files     int    `json:"files"`
	Extra     int    `json:"extra"`
	WaitMode  string `json:"wait_mode,omitempty"`
	CanCancel *bool  `json:"can_cancel,omitempty"`
}

// SummarizeQueued 计算单条排队消息的正文单行预览与附件计数（图片文件与其内联缩小图不重复计数）。
func SummarizeQueued(m coreapi.Message) QueuedItem {
	extra := len(m.Images)
	for _, f := range m.Files {
		if !slices.ContainsFunc(m.Images, func(im coreapi.Image) bool { return im.Original == f }) {
			extra++
		}
	}
	var canCancel *bool
	if m.CanCancel != nil {
		v := *m.CanCancel
		canCancel = &v
	}
	return QueuedItem{
		UUID:      m.UUID,
		Preview:   strings.Join(strings.Fields(m.Text), " "),
		Images:    len(m.Images),
		Files:     len(m.Files),
		Extra:     extra,
		WaitMode:  m.WaitMode,
		CanCancel: canCancel,
	}
}

func ProjectQueued(list []coreapi.Message) []QueuedItem {
	out := make([]QueuedItem, 0, len(list))
	for _, m := range list {
		out = append(out, SummarizeQueued(m))
	}
	return out
}

// FormatCost 按统一口径格式化费用：无值返回 "—"，估算值加 "≈" 前缀。
func FormatCost(v *float64, estimated bool) string {
	if v == nil {
		return "—"
	}
	if estimated {
		return "≈" + usage.FormatCost(*v)
	}
	return usage.FormatCost(*v)
}

// FormatContextSummary 格式化上下文占用摘要（如 "12.3k / 200k · 6.2%"）；未知时返回空串。
func FormatContextSummary(u usage.Usage) string {
	if u.ContextTokens == nil {
		return ""
	}
	out := usage.FormatTokens(*u.ContextTokens)
	if u.ContextWindow != nil {
		out += " / " + usage.FormatTokens(*u.ContextWindow)
	}
	if u.Fraction != nil {
		out += " · " + strconv.FormatFloat(float64(*u.Fraction)*100, 'f', 1, 32) + "%"
	}
	return out
}

// ShowUsageTotals 报告用量弹窗是否需要显示「本对话累计」一节。
func ShowUsageTotals(u usage.Usage, _ int) bool {
	return u.Total.Total() > 0 || u.TotalThoughtTokens > 0 || len(u.Turns) > 0 || u.Background != nil || u.TotalCost != nil || u.Incomplete || u.AvgTTFTMs != nil || u.TokensPerSecond != nil
}

// FormatTurnMetrics 按界面语言格式化单轮的首字延迟与输出速度，缺少数据时对应项为空串。
func FormatTurnMetrics(locale string, turn usage.Turn) (ttft, speed string) {
	if ms, ok := turn.AvgTTFTMsValue(); ok {
		ttft = usage.FormatTTFT(locale, ms)
	}
	if tps, ok := turn.TokensPerSecondValue(); ok {
		speed = usage.FormatSpeed(tps)
	}
	return ttft, speed
}

// FormatTurnStats 按界面语言预格式化单轮操作栏胶囊文案：优先「首字延迟 · 输出速度」，缺一项取另一项，均无计时数据时回退到该轮耗时。
func FormatTurnStats(locale string, turn usage.Turn) string {
	ttft, speed := FormatTurnMetrics(locale, turn)
	switch {
	case ttft != "" && speed != "":
		return ttft + " · " + speed
	case ttft != "":
		return ttft
	case speed != "":
		return speed
	case turn.DurationMs != nil:
		return tasks.FormatElapsedIn(locale, *turn.DurationMs)
	default:
		return ""
	}
}

// FormatTokensDetail 按界面语言与整场对话的缓存开关拼装纯 token 明细；全 0 时返回空串。
func FormatTokensDetail(locale string, t usage.Tokens, showCacheRead, showCacheWrite bool) string {
	if t.Total() <= 0 {
		return ""
	}
	m := hublocales.In(locale)
	parts := make([]string, 0, 4)
	parts = append(parts, m.UsageTurnInput(usage.FormatTokens(t.Input)))
	if showCacheRead {
		cr := usage.FormatTokens(t.CacheRead)
		if rate := usage.FormatCacheHitRate(t); rate != "" {
			parts = append(parts, m.UsageTurnCacheReadRate(cr, rate))
		} else {
			parts = append(parts, m.UsageTurnCacheRead(cr))
		}
	}
	if showCacheWrite {
		parts = append(parts, m.UsageTurnCacheWrite(usage.FormatTokens(t.CacheWrite)))
	}
	parts = append(parts, m.UsageTurnOutput(usage.FormatTokens(t.Output)))
	return strings.Join(parts, " · ")
}

// FormatTurnDetail 按界面语言与整场对话的缓存开关拼装单轮明细（token、首字延迟、输出速度）；均无有效项时返回空串。
func FormatTurnDetail(locale string, turn usage.Turn, showCacheRead, showCacheWrite bool) string {
	m := hublocales.In(locale)
	parts := make([]string, 0, 3)
	if tok := FormatTokensDetail(locale, turn.Tokens, showCacheRead, showCacheWrite); tok != "" {
		parts = append(parts, tok)
	}
	ttft, speed := FormatTurnMetrics(locale, turn)
	if ttft != "" {
		parts = append(parts, m.UsageTurnTTFT(ttft))
	}
	if speed != "" {
		parts = append(parts, speed)
	}
	return strings.Join(parts, " · ")
}

// FormatTurnCacheDrop 按界面语言格式化单轮的 Prompt Cache 掉底归因；无掉底时返回空串。
func FormatTurnCacheDrop(locale string, drop *usage.CacheDrop, modelLists ...[]chat.ModelOption) string {
	if drop == nil {
		return ""
	}
	m := hublocales.In(locale)
	switch drop.Reason {
	case usage.CacheDropModelSwitch:
		from := cmp.Or(chat.ModelName(drop.FromModel, modelLists...), strings.TrimSpace(drop.FromModel))
		to := cmp.Or(chat.ModelName(drop.ToModel, modelLists...), strings.TrimSpace(drop.ToModel))
		if from == to && !strings.EqualFold(strings.TrimSpace(drop.FromModel), strings.TrimSpace(drop.ToModel)) {
			from = strings.TrimSpace(drop.FromModel)
			to = strings.TrimSpace(drop.ToModel)
		}
		return m.UsageTurnCacheDropModelSwitch(from, to)
	case usage.CacheDropCompactReset:
		return m.UsageTurnCacheDropCompactReset()
	case usage.CacheDropEffortSwitch:
		from := chat.EffortLabelIn(drop.FromValue, locale)
		to := chat.EffortLabelIn(drop.ToValue, locale)
		return m.UsageTurnCacheDropEffortSwitch(from, to)
	case usage.CacheDropErrorRetry:
		return m.UsageTurnCacheDropErrorRetry()
	case usage.CacheDropIdleTTL:
		gap := tasks.FormatElapsedIn(locale, max(int64(1), drop.GapSec)*1000)
		return m.UsageTurnCacheDropIdleTTL(gap)
	case usage.CacheDropPrefixBreak:
		return m.UsageTurnCacheDropPrefixBreak()
	case usage.CacheDropEvicted:
		return m.UsageTurnCacheDropEvicted()
	default:
		return ""
	}
}
