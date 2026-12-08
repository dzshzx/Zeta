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
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

// ProjectionInput 是计算输入栏按钮可用性与权限/排队状态投影的输入。
type ProjectionInput struct {
	HasConv        bool
	Connected      bool
	CwdProblem     string
	Uploading      bool
	Text           string
	ImageCount     int
	FileEntryCount int
	EmptySession   bool
	ConvCanSwitch  bool
	Harness        string
	State          chat.State
}

// Projection 是跨端统一的输入栏控制状态投影。
type Projection struct {
	Ready            bool
	CanSend          bool
	CanStop          bool
	CanCompact       bool
	CanSteer         bool
	CanCancelQueued  bool
	CanSwitchHarness bool
	CanEditLaunch    bool
	EffectiveMode    string
	ModeLabel        string   // 权限模式按钮上显示的字（未选时按工具给：默认权限 / 默认模式）
	Modes            []Choice // 这个对话的工具能选的模式：Claude Code 五种，Antigravity 四种
	Queued           []QueuedItem
	AllowAll         *chat.AllowAll // Antigravity 对话的「本对话全部放行」（开、锁定），Claude Code 的对话为 nil
}

// Project 一次性算出输入栏的可用性、权限模式与排队摘要。
func Project(in ProjectionInput) Projection {
	ready := in.HasConv && in.CwdProblem == ""
	canSwitch := in.HasConv && in.EmptySession && in.State.CanSwitchHarness() && in.ConvCanSwitch
	harness := cmp.Or(in.State.Harness, in.Harness)
	effectiveMode := EffectiveMode(in.State.Mode)
	return Projection{
		Ready:            ready,
		CanSend:          CanSend(ready, in.Uploading, in.Text, in.ImageCount, in.FileEntryCount),
		CanStop:          in.HasConv && in.State.Busy,
		CanCompact:       in.HasConv && in.Connected && !in.State.Busy,
		CanSteer:         in.HasConv && len(in.State.Queued) > 0 && !in.State.Steering,
		CanCancelQueued:  in.HasConv && len(in.State.Queued) > 0,
		CanSwitchHarness: canSwitch,
		CanEditLaunch:    canSwitch,
		EffectiveMode:    effectiveMode,
		ModeLabel:        ModeLabelFor(harness, effectiveMode),
		Modes:            ModeChoicesFor(harness),
		AllowAll:         in.State.AllowAll,
		Queued:           ProjectQueued(in.State.Queued),
	}
}

// CanSend 报告输入栏此刻是否允许发出消息：对话就绪、无上传中附件，且至少有非空白文字、图片或已传文件之一。
func CanSend(ready, uploading bool, text string, imageCount, fileEntryCount int) bool {
	if !ready || uploading {
		return false
	}
	return strings.TrimSpace(text) != "" || imageCount > 0 || fileEntryCount > 0
}

// EffectiveMode 返回当前生效的权限模式：优先用户选中的，否则回退进程当前模式。
func EffectiveMode(mode chat.Mode) string {
	return cmp.Or(mode.User, mode.Process)
}

// ModeChoicesFor 返回工具 harness 按当前语言出好标签的有序模式选项列表（Antigravity 四种，没有完全放行）。
func ModeChoicesFor(harness string) []Choice {
	modes := chat.PermissionModesFor(harness)
	out := make([]Choice, 0, len(modes))
	for _, m := range modes {
		out = append(out, Choice{Value: m.Value, Name: m.Label()})
	}
	return out
}

// ModeLabelForInfo 从工具描述 info 返回权限模式 mode 按当前语言显示的标签；
// 空串返回工具描述里未选时的叫法（ModeUnset），不认识时原样返回。
func ModeLabelForInfo(info sessionproto.HarnessInfo, mode string) string {
	for _, m := range chat.PermissionModesForInfo(info) {
		if m.Value == mode {
			return m.Label()
		}
	}
	if mode == "" {
		return info.ModeUnset.In(i18n.Locale()).Label
	}
	return mode
}

// ModeLabelFor 返回工具 harness 下权限模式 mode 按当前语言显示的标签；
// 空串返回工具描述里未选时的叫法（ModeUnset），不认识时原样返回。
func ModeLabelFor(harness, mode string) string {
	return ModeLabelForInfo(harnessdef.For(harness).Info(), mode)
}

// ---- 斜杠命令与光标换算 ----

// UTF16ToRunes 把 UTF-16 代码单元偏移换算为 Unicode 码点偏移。
func UTF16ToRunes(text string, utf16Offset int) int {
	n, units := 0, 0
	for _, r := range text {
		if units >= utf16Offset {
			break
		}
		units += utf16.RuneLen(r)
		n++
	}
	return n
}

// utf16ToRunesExact 把 UTF-16 代码单元偏移精确换算为码点偏移；越界或落入代理对中间时 ok 为假。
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

// ShouldPrepareForSlash 判断输入斜杠命令时是否应该先预启动后台进程：
// 仅在光标前刚从“非斜杠词”变为“斜杠词”、对话就绪且进程尚未启动、未被占线时返回 true。
func ShouldPrepareForSlash(wasTyping, nowTyping, hasConv bool, cwdProblem string, s chat.State) bool {
	return nowTyping && !wasTyping && hasConv && cwdProblem == "" && !s.Process && !s.Blocked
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

// CompleteUTF16 在 UTF-16 光标处补全斜杠命令 name，返回替换后的文本与新的 UTF-16 光标。
func CompleteUTF16(text string, caretUTF16 int, name string) (string, int) {
	return CompleteUTF16For(text, caretUTF16, name, "")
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

// ResolveSettingsCommand 识别裸设置命令（/config、/permissions）；正在编辑旧消息时不拦截。
func ResolveSettingsCommand(text string, editing bool) string {
	if editing {
		return ""
	}
	return chat.SettingsCommand(text)
}

// ResolveSettingsCommandFor 按工具能力识别裸设置命令（工具不支持工具权限表时不拦截 /permissions）；正在编辑旧消息时不拦截。
func ResolveSettingsCommandFor(harness, text string, editing bool) string {
	if editing {
		return ""
	}
	return chat.SettingsCommandFor(harness, text)
}

// ---- 草稿与撤回 ----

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

// ---- 排队消息摘要 ----

// QueuedItem 是排队条里一条消息的跨端统一摘要。
type QueuedItem struct {
	UUID    string `json:"uuid"`
	Preview string `json:"preview"`
	Images  int    `json:"images"`
	Files   int    `json:"files"`
	Extra   int    `json:"extra"`
}

// SummarizeQueued 计算单条排队消息的正文单行预览与附件计数（图片文件与其内联缩小图不重复计数）。
func SummarizeQueued(m coreapi.Message) QueuedItem {
	extra := len(m.Images)
	for _, f := range m.Files {
		if !slices.ContainsFunc(m.Images, func(im coreapi.Image) bool { return im.Original == f }) {
			extra++
		}
	}
	return QueuedItem{
		UUID:    m.UUID,
		Preview: strings.Join(strings.Fields(m.Text), " "),
		Images:  len(m.Images),
		Files:   len(m.Files),
		Extra:   extra,
	}
}

// ProjectQueued 批量计算排队消息列表摘要。
func ProjectQueued(list []coreapi.Message) []QueuedItem {
	out := make([]QueuedItem, 0, len(list))
	for _, m := range list {
		out = append(out, SummarizeQueued(m))
	}
	return out
}

// ---- 用量格式化 ----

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
func ShowUsageTotals(u usage.Usage, earlier int) bool {
	return u.Total.Total() > 0 || len(u.Turns) > 0 || u.TotalCost != nil || earlier > 0
}

// FormatTurnDetail 按界面语言与整场对话的缓存开关拼装单轮 token 明细；四项合计不大于 0 时返回空串。
func FormatTurnDetail(locale string, t usage.Tokens, showCacheRead, showCacheWrite bool) string {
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
