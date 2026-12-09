package mobile

// 输入栏（双端共用控制投影与常用指令）：模型菜单、思考强度、权限模式、排队、用量与额度、常用指令，
// 以及共用的草稿簿访问入口。iOS 专属的有状态草稿与附件状态机拆至 ios_composer.go，仅在 !uiDrafts 时挂载。

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// modelToken 记录单条对话已绑定的模型来源实例，避免切中转或换工具后旧对话清单写回新来源。
type modelToken struct {
	backend string
	tool    string
	harness *hub.ModelHarness
}

func (c *Core) draftRunner() comp.Runner {
	return comp.Runner{
		Run:  func(fn func()) { sshlink.Go("mobile.drafts", fn) },
		Post: c.post,
	}
}

// drafts 返回草稿簿实例（首次调用时懒打开 zeta_drafts.json）。
// UIDrafts == true 时仅由显式 drafts.* 路由与删会话回调调用，状态投影读路径绝不触发懒打开。
func (c *Core) drafts() *comp.DraftBook {
	if c.draftBook == nil {
		store, err := settings.OpenDrafts(c.hub.Settings().DraftsDir())
		if err != nil {
			log.Printf("zeta: 读草稿：%v", err)
		}
		c.draftBook = comp.NewDraftBook(comp.DraftBookOptions{
			Store:     store,
			Runner:    c.draftRunner(),
			AutoTimer: true,
		})
	}
	return c.draftBook
}

// rowDraft 返回会话列表一行要标的草稿预览（纯只读）：
// 当前前台正在编辑的 activeKey 不标草稿；UIDrafts == true 且草稿簿尚未被 drafts.* 路由打开时直接返回空串，避免误打开 zeta_drafts.json。
func (c *Core) rowDraft(id, activeKey string) string {
	if activeKey != "" && id == activeKey {
		return ""
	}
	if c.uiDrafts {
		if c.draftBook == nil {
			return ""
		}
		draft, _ := c.draftBook.RowPreview(id)
		return draft
	}
	draft, _ := c.drafts().RowPreview(id)
	return draft
}

func draftKey(ch *hub.Chat, s chat.State) string {
	count := 0
	if ch.Session.ID == "" && s.Session == "" && ch.Conv.HasItems() {
		count = 1
	}
	return comp.DraftKey(ch.Session.ID, s.Session, count)
}

// ---- 模型（复用 hub 模型缓存与 hub/chat 模型清单规则）----

// Choice 是菜单里的一项（复用 hub/composer.Choice）。
type Choice = comp.Choice

// ModelMenu 是模型按钮：Chosen 是这个对话选的（空是默认），InUse 是 Claude Code（或中转）报的在用的那个的名字，InUseDefault 是它就是「默认」现在指向的（为假时按钮只写 InUse）；
// Harness 时菜单最上面有「默认」；Latest 直接列，Older 收进「更多模型」。CanOpen 为假时按钮不能点（没有可用账号，或菜单里一项也没有）。
type ModelMenu struct {
	Available     bool     `json:"available"`
	CanOpen       bool     `json:"can_open"`
	Harness       bool     `json:"harness"`
	Chosen        string   `json:"chosen"`
	ChosenName    string   `json:"chosen_name"`
	InUse         string   `json:"in_use"`
	InUseDefault  bool     `json:"in_use_default"`
	Orchestrators []Choice `json:"orchestrators,omitempty"`
	Latest        []Choice `json:"latest"`
	Older         []Choice `json:"older"`
}

func (c *Core) modelMenu(convID, backend string, s chat.State) (out ModelMenu, fallbackModel string, latest, older []chat.ModelOption) {
	out = ModelMenu{Latest: []Choice{}, Older: []Choice{}}
	r := c.hub.Remote(backend)
	if r == nil {
		return out, "", nil, nil
	}
	h := sessionproto.NormalizeHarness(s.Harness)
	tok := c.modelTokens[convID]
	if tok == nil {
		// 新对话头一回算菜单时顺带删掉已关掉的对话的标记，表里只剩还开着的
		for id := range c.modelTokens {
			if c.hub.Conv(id) == nil {
				delete(c.modelTokens, id)
			}
		}
		tok = &modelToken{}
		c.modelTokens[convID] = tok
	}
	if tok.backend != backend || tok.tool != h {
		tok.backend, tok.tool, tok.harness = backend, h, nil
	}
	src := c.hub.ModelSourceFor(backend, h, r, tok.harness == nil)
	src.ObserveConversation(&tok.harness, h, s.Models)
	spec := src.BuildMenu(h, s)
	out.Available = spec.Available
	out.CanOpen = spec.CanOpen
	out.Harness = spec.Harness
	out.Chosen = spec.Chosen
	out.ChosenName = spec.ChosenName
	out.InUse = spec.InUse
	out.InUseDefault = spec.InUseIsDefault
	out.Orchestrators = toMenuChoices(spec.Orchestrators)
	out.Latest = toMenuChoices(spec.Latest)
	out.Older = toMenuChoices(spec.Older)
	return out, spec.FallbackModel, spec.LatestOptions, spec.OlderOptions
}

// modelLists 返回用于解析模型显示名的有序候选列表（对话已报清单与已缓存的设备目录/清单），不触发新的网络请求。
// 只能在核心 goroutine 上调用。
func (c *Core) modelLists(backend string, s chat.State) [][]chat.ModelOption {
	return c.hub.ModelLists(backend, s.Harness, s.Models)
}

// convModelLists 返回对话 conv 的模型候选列表（核心 goroutine 上调用）。
func (c *Core) convModelLists(conv *chat.Conversation) [][]chat.ModelOption {
	if conv == nil {
		return nil
	}
	var backend string
	for _, ch := range c.hub.Convs() {
		if ch.Conv == conv {
			backend = ch.Backend
			break
		}
	}
	return c.modelLists(backend, conv.State())
}

// convModelListsBlocking 供 blocking 路由安全读取对话的模型候选列表。
func (c *Core) convModelListsBlocking(conv *chat.Conversation) [][]chat.ModelOption {
	var lists [][]chat.ModelOption
	c.wait(func() { lists = c.convModelLists(conv) }, true)
	if len(lists) == 0 && conv != nil {
		if s := conv.State(); len(s.Models) > 0 {
			lists = [][]chat.ModelOption{s.Models}
		}
	}
	return lists
}

func toMenuChoices(list []chat.MenuChoice) []Choice {
	if list == nil {
		return nil
	}
	out := make([]Choice, len(list))
	for i, ch := range list {
		out[i] = Choice{Value: ch.Value, Name: ch.Name}
	}
	return out
}

// ---- 用量与额度（同桌面版 composer.go 的 usageDetails、usageturns.go 和 accounts 的额度一节）----

// usageTurnsShown 同桌面版：各轮明细最多列最近这么多轮。
const usageTurnsShown = 50

// UsageView 是用量：数都按给人看的写好了，说明的句子由界面按这几个标记出字（同桌面版 contextNotes、totalsNote）。
type UsageView struct {
	Fraction         *float32   `json:"fraction"`
	Level            string     `json:"level"`
	Context          string     `json:"context"`
	ContextKnown     bool       `json:"context_known"`
	ContextEstimated bool       `json:"context_estimated"`
	AutoCompactOff   bool       `json:"auto_compact_off"`
	CompactAt        string     `json:"compact_at"`
	CompactPercent   *int       `json:"compact_percent"`
	Compactions      int        `json:"compactions"`
	Model            string     `json:"model"`
	AppliedEffort    string     `json:"applied_effort"`
	ShowTotals       bool       `json:"show_totals"`
	ShowCacheRead    bool       `json:"show_cache_read"`
	ShowCacheWrite   bool       `json:"show_cache_write"`
	CacheHitRate     string     `json:"cache_hit_rate"`
	Input            string     `json:"input"`
	CacheRead        string     `json:"cache_read"`
	CacheWrite       string     `json:"cache_write"`
	Output           string     `json:"output"`
	Cost             string     `json:"cost"`
	CostPartial      bool       `json:"cost_partial"`
	Earlier          bool       `json:"earlier"`
	TurnCount        int        `json:"turn_count"`
	Turns            []TurnView `json:"turns"`
}

// TurnView 是一轮：新的在前。
type TurnView struct {
	N        int    `json:"n"`
	Duration string `json:"duration"`
	Cost     string `json:"cost"`
	Detail   string `json:"detail"`
}

func usageView(u usage.Usage, earlier int, supportsAutoCompact bool, locale string, modelLists ...[]chat.ModelOption) UsageView {
	f := usage.FormatTokens
	showCacheRead := u.Total.CacheRead > 0
	showCacheWrite := u.Total.CacheWrite > 0
	out := UsageView{Fraction: u.Fraction, Level: cmp.Or(string(u.Level), string(usage.LevelNormal)), Context: comp.FormatContextSummary(u), ContextKnown: u.ContextTokens != nil,
		ContextEstimated: u.ContextEstimated, AutoCompactOff: supportsAutoCompact && u.AutoCompact != nil && !*u.AutoCompact, Compactions: u.Compactions,
		AppliedEffort: u.AppliedEffort, ShowTotals: comp.ShowUsageTotals(u, earlier), ShowCacheRead: showCacheRead,
		ShowCacheWrite: showCacheWrite, CacheHitRate: usage.FormatCacheHitRate(u.Total), Input: f(u.Total.Input),
		CacheRead: f(u.Total.CacheRead), CacheWrite: f(u.Total.CacheWrite), Output: f(u.Total.Output),
		Cost:        comp.FormatCost(u.TotalCost, u.CostEstimated),
		CostPartial: u.CostPartial, Earlier: earlier > 0, TurnCount: len(u.Turns), Turns: []TurnView{}}
	if u.Model != "" {
		out.Model = chat.ModelName(u.Model, modelLists...)
	}
	if supportsAutoCompact && u.CompactAt != nil && !out.AutoCompactOff {
		out.CompactAt = f(*u.CompactAt)
		if u.CompactFraction != nil {
			p := int(*u.CompactFraction * 100)
			out.CompactPercent = &p
		}
	}
	for i := len(u.Turns) - 1; i >= max(0, len(u.Turns)-usageTurnsShown); i-- {
		t := u.Turns[i]
		v := TurnView{N: i + 1, Cost: comp.FormatCost(t.CostUSD, t.CostEstimated),
			Detail: comp.FormatTurnDetail(locale, t.Tokens, showCacheRead, showCacheWrite)}
		if t.DurationMs != nil {
			v.Duration = tasks.FormatElapsedIn(locale, *t.DurationMs)
		}
		out.Turns = append(out.Turns, v)
	}
	return out
}

// ---- 交给界面的无状态控制投影 ----

// Composer 是 state 里 conversation.composer：输入栏要画的。
type Composer struct {
	Text          string         `json:"text"`
	Rev           int            `json:"rev"`
	Ready         bool           `json:"ready"`
	Uploading     bool           `json:"uploading"`
	Attachments   []Attachment   `json:"attachments"`
	Problems      []string       `json:"problems"`
	TooLarge      bool           `json:"too_large"`
	Process       bool           `json:"process"`
	Model         ModelMenu      `json:"model"`
	Effort        string         `json:"effort"`
	AppliedEffort string         `json:"applied_effort"`
	EffortLevels  []string       `json:"effort_levels"`
	Mode          string         `json:"mode"`
	ModeLabel     string         `json:"mode_label"`
	Modes         []Choice       `json:"modes"`
	Agent         string         `json:"agent,omitempty"`
	ExtraDirs     []string       `json:"extra_dirs,omitempty"`
	Sandbox       bool           `json:"sandbox,omitempty"`
	CanEditLaunch bool           `json:"can_edit_launch,omitempty"`
	Queued        []Queued       `json:"queued"`
	Steering      bool           `json:"steering"`
	Usage         UsageView      `json:"usage"`
	Quota         *QuotaView     `json:"quota"`
	AllowAll      *chat.AllowAll `json:"allow_all,omitempty"`
}

// Attachment 是输入栏上方一个待发的：Picture 的画成缩略图（Thumb 是本机的图片文件，空是灰块），别的画成文件标签。
type Attachment struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Icon      string `json:"icon,omitempty"`
	Picture   bool   `json:"picture"`
	Thumb     string `json:"thumb"`
	Uploading bool   `json:"uploading"`
	Percent   int    `json:"percent"`
	Failed    string `json:"failed"`
}

// Queued 是排队等发的一条：Preview 是正文的一行（空白并成一个空格），Extra 是另带的图和文件数。
type Queued struct {
	UUID    string `json:"uuid"`
	Preview string `json:"preview"`
	Images  int    `json:"images"`
	Extra   int    `json:"extra"`
}

// Sent 是 composer.send 的结果：发出去了（字和附件从输入栏拿掉）；Open 不为空时没发，是要打开设置页 config 或 permissions；
// Confirm 非空时没发，是要由界面按 Confirm 弹出结束对话确认框。
type Sent struct {
	Sent    bool               `json:"sent"`
	Open    string             `json:"open,omitempty"`
	Confirm *hub.ActionConfirm `json:"confirm,omitempty"`
}

// SlashView 是输入框上方要提示的斜杠命令或 $ 技能：没在打时 typing 为假、commands 为空。
type SlashView struct {
	Typing     bool           `json:"typing,omitempty"`
	CanPrepare bool           `json:"can_prepare,omitempty"`
	Trigger    string         `json:"trigger,omitempty"`
	Commands   []chat.Command `json:"commands"`
}

func queued(list []comp.QueuedItem) []Queued {
	out := make([]Queued, 0, len(list))
	for _, x := range list {
		out = append(out, Queued{UUID: x.UUID, Preview: x.Preview, Images: x.Images, Extra: x.Extra})
	}
	return out
}

// projectComposer 无副作用地为前台对话构建输入栏投影；!uiDrafts 时合并 iOS 草稿状态机快照。
func (c *Core) projectComposer(ch *hub.Chat, s chat.State, connected, convCanSwitch bool, locale string) *Composer {
	if ch == nil || ch.Conv == nil {
		return nil
	}
	menu, fallbackModel, latest, older := c.modelMenu(ch.ConvID, ch.Backend, s)
	effort := chat.BuildEffortSpec(s, fallbackModel, latest, older)

	var (
		text           string
		rev            int
		uploading      bool
		attachments    = []Attachment{}
		problems       = []string{}
		tooLarge       bool
		imageCount     int
		fileEntryCount int
	)
	if !c.uiDrafts && c.ios != nil {
		text = c.ios.text
		rev = c.ios.rev
		uploading = c.ios.att.Uploading()
		attachments = c.ios.attachments()
		if len(c.ios.att.Problems) > 0 {
			problems = slices.Clone(c.ios.att.Problems)
		}
		tooLarge = c.ios.att.TooLarge
		imageCount = len(c.ios.att.Images)
		fileEntryCount = len(c.ios.att.Entries())
	}

	proj := comp.Project(comp.ProjectionInput{
		HasConv:        true,
		Connected:      connected,
		CwdProblem:     locales.ErrorText(ch.CwdProblem),
		Uploading:      uploading,
		Text:           text,
		ImageCount:     imageCount,
		FileEntryCount: fileEntryCount,
		EmptySession:   ch.Session.ID == "",
		ConvCanSwitch:  convCanSwitch,
		Harness:        ch.Harness(),
		State:          s,
	})
	supportsAutoCompact := harnessdef.For(cmp.Or(s.Harness, ch.Harness())).Caps().AutoCompact
	v := &Composer{
		Text: text, Rev: rev, Ready: proj.Ready, Uploading: uploading, Attachments: attachments,
		Problems: problems, TooLarge: tooLarge, Process: s.Process, Model: menu,
		Effort: effort.Chosen, AppliedEffort: effort.Applied, EffortLevels: effort.Levels,
		Mode: proj.EffectiveMode, ModeLabel: proj.ModeLabel, Modes: proj.Modes,
		AllowAll: proj.AllowAll, Queued: queued(proj.Queued), Steering: s.Steering,
		Usage: usageView(s.Usage, s.Earlier, supportsAutoCompact, locale, s.Models, latest, older),
	}
	if s.Agent != nil {
		v.Agent = *s.Agent
	}
	v.ExtraDirs = slices.Clone(s.ExtraDirs)
	v.Sandbox = s.Sandbox
	v.CanEditLaunch = proj.CanEditLaunch
	if r := c.hub.Remote(ch.Backend); r != nil {
		if q := r.QuotaFor(s.Harness); q.Shown() {
			v.Quota = quotaView(q, c.Now())
		}
	}
	return v
}

// ---- 常用指令（同桌面版 savedprompts.go，存在设置里，见 settings.SavedPrompt）----

// Prompt 是常用指令的一条：Title 是显示的名字（没起名时取内容开头）。
type Prompt struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Title string `json:"title"`
}

// Prompts 是方法 prompts 的结果：Full 时不能再加。
type Prompts struct {
	List []Prompt `json:"list"`
	Full bool     `json:"full"`
}

func (c *Core) prompts() Prompts {
	list := c.hub.Prompts()
	out := Prompts{List: []Prompt{}, Full: len(list) >= settings.MaxPrompts}
	for _, p := range list {
		out.List = append(out.List, Prompt{ID: p.ID, Name: p.Name, Text: p.Text, Title: p.DisplayName()})
	}
	return out
}

func (c *Core) setPrompts(list []settings.SavedPrompt) (any, error) {
	if err := c.hub.SetPrompts(list); err != nil {
		return nil, err
	}
	return c.prompts(), nil
}

// ---- 共享控制方法 ----

type (
	suggestParams struct {
		ConvID        string         `json:"conv_id,omitempty"`
		Text          string         `json:"text"`
		Caret         int            `json:"caret"`
		AllowSettings bool           `json:"allow_settings"`
		Harness       string         `json:"harness,omitempty"`
		Commands      []chat.Command `json:"commands,omitempty"`
	}
	completeParams struct {
		ConvID  string `json:"conv_id,omitempty"`
		Text    string `json:"text"`
		Caret   int    `json:"caret"`
		Name    string `json:"name"`
		Harness string `json:"harness,omitempty"`
	}
	settingsCommandParams struct {
		ConvID  string `json:"conv_id,omitempty"`
		Text    string `json:"text"`
		Editing bool   `json:"editing,omitempty"`
		Harness string `json:"harness,omitempty"`
	}
	// SettingsCommandReply 是识别裸设置命令的结果（"config"、"permissions" 或空串）。
	SettingsCommandReply struct {
		Command string `json:"command"`
	}
	choiceParams struct {
		Value *string `json:"value"`
	}
	harnessValueParams struct {
		Value string `json:"value"`
	}
	cancelParams struct {
		UUID   string `json:"uuid"`
		Recall bool   `json:"recall"`
	}
	forceParams struct {
		Force bool `json:"force"`
	}
	promptParams struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Text   string `json:"text"`
		Delta  int    `json:"delta"`
		Dedupe bool   `json:"dedupe"`
	}
	// Completed 是选了斜杠命令以后输入框里的字和光标（UTF-16）。
	Completed struct {
		Text  string `json:"text"`
		Caret int    `json:"caret"`
	}
)

// resolveComposerChat 查找请求对应的对话；未传 conv_id 且调用方已显式提供 harness/commands 上下文时不再回退前台对话，避免串用旧前台会话。
func (c *Core) resolveComposerChat(convID string, hasExplicitContext bool) *hub.Chat {
	id := strings.TrimSpace(convID)
	if id == "" {
		if hasExplicitContext {
			return nil
		}
		id = c.hub.ForegroundID()
	}
	return c.hub.Conv(id)
}

func init() {
	reading("composer.suggest", func(c *Core, p suggestParams) (any, error) {
		out := SlashView{Commands: []chat.Command{}}
		var (
			s          chat.State
			hasConv    bool
			cwdProblem string
		)
		hasExplicit := p.Harness != "" || len(p.Commands) > 0
		if ch := c.resolveComposerChat(p.ConvID, hasExplicit); ch != nil && ch.Conv != nil {
			s = ch.Conv.State()
			hasConv = true
			cwdProblem = locales.ErrorText(ch.CwdProblem)
		} else if hasExplicit || p.AllowSettings {
			s = chat.State{Harness: p.Harness, Commands: p.Commands}
		} else {
			return out, nil
		}
		slash, cmds, typing := comp.SuggestCommandsUTF16(p.Text, p.Caret, s, p.AllowSettings)
		if !typing {
			return out, nil
		}
		out.Typing = true
		out.CanPrepare = comp.CanPrepareForSlash(hasConv, cwdProblem, s)
		out.Trigger = string(slash.TriggerChar())
		out.Commands = append(out.Commands, cmds...)
		return out, nil
	})
	reading("composer.complete", func(c *Core, p completeParams) (any, error) {
		harness := p.Harness
		if ch := c.resolveComposerChat(p.ConvID, p.Harness != ""); ch != nil {
			harness = ch.Harness()
		}
		text, caret := comp.CompleteUTF16For(p.Text, p.Caret, p.Name, harness)
		return Completed{Text: text, Caret: caret}, nil
	})
	reading("composer.settings_command", func(c *Core, p settingsCommandParams) (any, error) {
		harness := p.Harness
		if ch := c.resolveComposerChat(p.ConvID, p.Harness != ""); ch != nil {
			harness = ch.Harness()
		}
		return SettingsCommandReply{
			Command: comp.ResolveSettingsCommandFor(harness, p.Text, p.Editing),
		}, nil
	})
	onLoop("composer.quota", func(c *Core, p forceParams) (any, error) {
		if ch := c.hub.Conv(c.hub.ForegroundID()); ch != nil {
			if r := c.hub.Remote(ch.Backend); r != nil {
				r.QuotaFor(ch.Harness()).Refresh(p.Force)
				c.accountsSeq++
			}
		}
		return ok, nil
	})
	inChat("composer.harness", func(p harnessValueParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetHarness(ctx, p.Value) }, nil
	})
	inChat("composer.set_agent", func(p harnessValueParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAgent(ctx, p.Value) }, nil
	})
	inChat("composer.set_extra_dirs", func(p struct {
		Dirs []string `json:"dirs"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetExtraDirs(ctx, p.Dirs) }, nil
	})
	inChat("composer.set_sandbox", func(p struct {
		Sandbox bool `json:"sandbox"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetSandbox(ctx, p.Sandbox) }, nil
	})
	convBlocking("chat.artifact_read", coreTimeout, func(ctx context.Context, conv *chat.Conversation, p struct {
		Name string `json:"name"`
	}) (any, error) {
		return conv.ReadArtifact(ctx, p.Name)
	})
	inChat("composer.model", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, p.Value) }, nil
	})
	inChat("composer.effort", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetEffort(ctx, p.Value) }, nil
	})
	inChat("composer.mode", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, p.Value) }, nil
	})
	inChat("composer.set_allow_all", func(p struct {
		AllowAll bool `json:"allow_all"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAllowAll(ctx, p.AllowAll) }, nil
	})
	inChat("composer.steer", func(none) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Steer(ctx) }, nil
	})
	inChat("composer.cancel", func(p cancelParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, p.UUID, p.Recall) }, nil
	})
	inChat("composer.compact", func(none) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Compact(ctx) }, nil
	})

	reading("prompts", func(c *Core, _ none) (any, error) { return c.prompts(), nil })
	onLoop("prompts.add", func(c *Core, p promptParams) (any, error) {
		list := c.hub.Prompts()
		if problem := settings.PromptProblem(list, p.Name, p.Text, ""); problem != "" {
			return nil, errors.New(problem)
		}
		if p.Dedupe && settings.HasSamePrompt(list, p.Text) {
			return nil, locales.Err(locales.MobilePromptExists)
		}
		return c.setPrompts(settings.AddPrompt(list, newPromptID(), p.Name, p.Text))
	})
	onLoop("prompts.update", func(c *Core, p promptParams) (any, error) {
		list := c.hub.Prompts()
		if problem := settings.PromptProblem(list, p.Name, p.Text, p.ID); problem != "" {
			return nil, errors.New(problem)
		}
		return c.setPrompts(settings.UpdatePrompt(list, p.ID, p.Name, p.Text))
	})
	onLoop("prompts.remove", func(c *Core, p promptParams) (any, error) {
		return c.setPrompts(settings.RemovePrompt(c.hub.Prompts(), p.ID))
	})
	onLoop("prompts.move", func(c *Core, p promptParams) (any, error) {
		return c.setPrompts(settings.MovePrompt(c.hub.Prompts(), p.ID, p.Delta))
	})
}

func newPromptID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
