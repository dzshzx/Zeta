package mobile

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
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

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

func (c *Core) rowDraft(id, activeKey string) string {
	if activeKey != "" && id == activeKey || c.draftBook == nil {
		return ""
	}
	draft, _ := c.draftBook.RowPreview(id)
	return draft
}

func draftKey(ch *hub.Chat, s chat.State) string {
	count := 0
	if ch.Session.ID == "" && s.Session == "" && ch.Conv.HasItems() {
		count = 1
	}
	return comp.DraftKey(ch.Session.ID, s.Session, count)
}

// Choice 是菜单里的一项（复用 hub/composer.Choice）。
type Choice = comp.Choice

// ModelMenu 中 Chosen 是实际勾选的选项。会话显式选择另由 chosen_model 传递。
type ModelMenu struct {
	Available  bool   `json:"available"`
	CanOpen    bool   `json:"can_open"`
	Chosen     string `json:"chosen"`
	ChosenName string `json:"chosen_name"`
	// IconKey 是底栏模型按钮的图标键（chat.ModelIconKey），IconSymbol 是 Antigravity 元素符号（如 Ne、He）。
	IconKey       string   `json:"icon_key,omitempty"`
	IconSymbol    string   `json:"icon_symbol,omitempty"`
	Orchestrators []Choice `json:"orchestrators,omitempty"`
	Latest        []Choice `json:"latest"`
	Older         []Choice `json:"older"`
}

func (c *Core) modelMenu(convID, backend string, s chat.State) (out ModelMenu, spec chat.ModelMenuSpec) {
	out = ModelMenu{Latest: []Choice{}, Older: []Choice{}}
	r := c.hub.Remote(backend)
	if r == nil {
		return out, spec
	}
	h, err := sessionproto.ParseHarness(s.Harness)
	if err != nil {
		return out, spec
	}
	tok := c.modelTokens[convID]
	if tok == nil {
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
	spec = src.BuildMenu(h, s)
	chat.ApplyConfigOptionModels(&spec, s.ConfigOptions)
	out.Available = spec.Available
	out.CanOpen = spec.CanOpen
	out.Chosen = spec.Chosen
	out.ChosenName = spec.ChosenName
	out.IconKey = spec.IconKey
	out.IconSymbol = spec.IconSymbol
	out.Orchestrators = toMenuChoices(spec.Orchestrators)
	out.Latest = toMenuChoices(spec.Latest)
	out.Older = toMenuChoices(spec.Older)
	return out, spec
}

func (c *Core) modelLists(backend string, s chat.State) [][]chat.ModelOption {
	return c.hub.ModelLists(backend, s.Harness, s.Models)
}

func (c *Core) convModelLists(conv *chat.Conversation) [][]chat.ModelOption {
	if conv == nil {
		return nil
	}
	return c.convModelListsForState(conv, conv.State())
}

func (c *Core) convBackend(conv *chat.Conversation) string {
	if conv == nil {
		return ""
	}
	for _, ch := range c.hub.Convs() {
		if ch.Conv == conv {
			return ch.Backend
		}
	}
	return ""
}

func (c *Core) convModelListsForState(conv *chat.Conversation, s chat.State) [][]chat.ModelOption {
	if conv == nil {
		return nil
	}
	return c.modelLists(c.convBackend(conv), s)
}

func (c *Core) convModelListsForHarness(conv *chat.Conversation, s chat.State, targetHarness string) [][]chat.ModelOption {
	if conv == nil {
		return nil
	}
	backend := c.convBackend(conv)
	h, err := sessionproto.ParseHarness(cmp.Or(targetHarness, s.Harness))
	if err != nil {
		return nil
	}
	if cur, cerr := sessionproto.ParseHarness(s.Harness); cerr == nil && h == cur {
		return c.hub.ModelLists(backend, h, s.Models)
	}
	return c.hub.ModelLists(backend, h, nil)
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

const usageTurnsShown = 50

// UsageView 是用量：数都按给人看的写好了，说明的句子由界面按这几个标记出字（同桌面版 contextNotes、totalsNote）。
type UsageView struct {
	Fraction           *float32             `json:"fraction"`
	Level              string               `json:"level"`
	Context            string               `json:"context"`
	ContextKnown       bool                 `json:"context_known"`
	ContextEstimated   bool                 `json:"context_estimated"`
	Compactions        int                  `json:"compactions"`
	Model              string               `json:"model"`
	AppliedEffort      string               `json:"applied_effort"`
	ShowTotals         bool                 `json:"show_totals"`
	ShowCacheRead      bool                 `json:"show_cache_read"`
	ShowCacheWrite     bool                 `json:"show_cache_write"`
	CacheHitRate       string               `json:"cache_hit_rate"`
	Input              string               `json:"input"`
	CacheRead          string               `json:"cache_read"`
	CacheWrite         string               `json:"cache_write"`
	Output             string               `json:"output"`
	ThoughtTokens      string               `json:"thought_tokens,omitempty"`
	TotalThoughtTokens int64                `json:"total_thought_tokens,omitempty"`
	Cost               string               `json:"cost"`
	TTFT               string               `json:"ttft,omitempty"`
	Speed              string               `json:"speed,omitempty"`
	CostPartial        bool                 `json:"cost_partial"`
	Earlier            bool                 `json:"earlier"`
	TurnCount          int                  `json:"turn_count"`
	Turns              []TurnView           `json:"turns"`
	Background         *BackgroundUsageView `json:"background,omitempty"`
	TurnStats          map[string]string    `json:"turn_stats,omitempty"`
}

// BackgroundUsageView 是不属于单一父轮的后台协同成员小计视图。
type BackgroundUsageView struct {
	Cost          string `json:"cost"`
	Detail        string `json:"detail"`
	ThoughtTokens int64  `json:"thought_tokens,omitempty"`
}

// TurnView 是一轮：新的在前。
type TurnView struct {
	N             int    `json:"n"`
	TurnID        string `json:"turn_id,omitempty"`
	InFlight      bool   `json:"in_flight,omitempty"`
	Duration      string `json:"duration"`
	TTFT          string `json:"ttft,omitempty"`
	Speed         string `json:"speed,omitempty"`
	ThoughtTokens int64  `json:"thought_tokens,omitempty"`
	Cost          string `json:"cost"`
	Detail        string `json:"detail"`
	CacheDrop     string `json:"cache_drop,omitempty"`
}

func usageView(u usage.Usage, earlier int, busy bool, locale string, modelLists ...[]chat.ModelOption) UsageView {
	f := usage.FormatTokens
	showCacheRead := u.Total.CacheRead > 0
	showCacheWrite := u.Total.CacheWrite > 0
	out := UsageView{Fraction: u.Fraction, Level: cmp.Or(string(u.Level), string(usage.LevelNormal)), Context: comp.FormatContextSummary(u), ContextKnown: u.ContextTokens != nil,
		ContextEstimated: u.ContextEstimated, Compactions: u.Compactions,
		AppliedEffort: u.AppliedEffort, ShowTotals: comp.ShowUsageTotals(u, earlier), ShowCacheRead: showCacheRead,
		ShowCacheWrite: showCacheWrite, CacheHitRate: usage.FormatCacheHitRate(u.Total), Input: f(u.Total.Input),
		CacheRead: f(u.Total.CacheRead), CacheWrite: f(u.Total.CacheWrite), Output: f(u.Total.Output),
		TotalThoughtTokens: u.TotalThoughtTokens,
		Cost:               comp.FormatCost(u.TotalCost, u.CostEstimated),
		CostPartial:        u.CostPartial, Earlier: u.Incomplete, TurnCount: len(u.Turns), Turns: []TurnView{}}
	if u.Background != nil {
		out.Background = &BackgroundUsageView{
			Cost:          comp.FormatCost(u.Background.CostUSD, u.Background.CostEstimated),
			Detail:        comp.FormatTokensDetail(locale, u.Background.Tokens, showCacheRead, showCacheWrite),
			ThoughtTokens: u.Background.ThoughtTokens,
		}
	}
	if u.TotalThoughtTokens > 0 {
		out.ThoughtTokens = f(u.TotalThoughtTokens)
	}
	if u.AvgTTFTMs != nil {
		out.TTFT = usage.FormatTTFT(locale, *u.AvgTTFTMs)
	}
	if u.TokensPerSecond != nil {
		out.Speed = usage.FormatSpeed(*u.TokensPerSecond)
	}
	if u.Model != "" {
		out.Model = chat.ModelName(u.Model, modelLists...)
	}
	var turnStats map[string]string
	firstShown := max(0, len(u.Turns)-usageTurnsShown)
	for i := len(u.Turns) - 1; i >= 0; i-- {
		t := u.Turns[i]
		shown := i >= firstShown
		var duration string
		if shown && t.DurationMs != nil {
			duration = tasks.FormatElapsedIn(locale, *t.DurationMs)
		}
		if t.TurnID != "" && !(t.InFlight && busy) {
			if _, exists := turnStats[t.TurnID]; !exists {
				if stats := comp.FormatTurnStats(locale, t); stats != "" {
					if turnStats == nil {
						turnStats = make(map[string]string, len(u.Turns))
					}
					turnStats[t.TurnID] = stats
				}
			}
		}
		if shown {
			ttft, speed := comp.FormatTurnMetrics(locale, t)
			out.Turns = append(out.Turns, TurnView{
				N:             cmp.Or(t.Number, i+1),
				TurnID:        t.TurnID,
				InFlight:      t.InFlight,
				Duration:      duration,
				TTFT:          ttft,
				Speed:         speed,
				ThoughtTokens: t.ThoughtTokens,
				Cost:          comp.FormatCost(t.CostUSD, t.CostEstimated),
				Detail:        comp.FormatTurnDetail(locale, t, showCacheRead, showCacheWrite),
				CacheDrop:     comp.FormatTurnCacheDrop(locale, t.CacheDrop, modelLists...),
			})
		}
	}
	out.TurnStats = turnStats
	return out
}

// Composer 是 state 里 conversation.composer：输入栏要画的。
type Composer struct {
	Model         ModelMenu             `json:"model"`
	Effort        string                `json:"effort"`
	AppliedEffort string                `json:"applied_effort"`
	EffortModes   []Choice              `json:"effort_modes,omitempty"`
	EffortLevels  []string              `json:"effort_levels"`
	Speed         chat.SpeedSpec        `json:"speed"` // 思考强度菜单里的速度档（Codex）：choices 为空时不列
	Mode          string                `json:"mode"`
	ModeLabel     string                `json:"mode_label"`
	Modes         []Choice              `json:"modes"`
	Permissions   []comp.PermissionMenu `json:"permissions,omitempty"`
	Agent         string                `json:"agent,omitempty"`
	ExtraDirs     []string              `json:"extra_dirs,omitempty"`
	Sandbox       bool                  `json:"sandbox,omitempty"`
	CanEditLaunch bool                  `json:"can_edit_launch,omitempty"`
	Queued        []Queued              `json:"queued"`
	Steering      bool                  `json:"steering"`
	Usage         UsageView             `json:"usage"`
	AllowAll      *chat.AllowAll        `json:"allow_all,omitempty"`
}

// Queued 是排队等发的一条：Preview 是正文的一行（空白并成一个空格）。
type Queued struct {
	UUID      string `json:"uuid"`
	Preview   string `json:"preview"`
	WaitMode  string `json:"wait_mode,omitempty"`
	CanCancel *bool  `json:"can_cancel,omitempty"`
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
		var canCancel *bool
		if x.CanCancel != nil {
			v := *x.CanCancel
			canCancel = &v
		}
		out = append(out, Queued{
			UUID:      x.UUID,
			Preview:   x.Preview,
			WaitMode:  x.WaitMode,
			CanCancel: canCancel,
		})
	}
	return out
}

func (c *Core) projectComposer(ch *hub.Chat, s chat.State, convCanSwitch bool, locale string) *Composer {
	if ch == nil || ch.Conv == nil {
		return nil
	}
	menu, spec := c.modelMenu(ch.ConvID, ch.Backend, s)
	effort := spec.EffortMenu(s)
	chat.ApplyConfigOptionEffort(&effort, s.ConfigOptions)

	harness := cmp.Or(s.Harness, ch.Harness())
	info := c.hub.Harness(ch.Backend, harness)
	proj := comp.Project(comp.ProjectionInput{
		HasConv:       true,
		EmptySession:  ch.Session.ID == "",
		ConvCanSwitch: convCanSwitch,
		Harness:       harness,
		Info:          &info,
		State:         s,
	})
	v := &Composer{
		Model:         menu,
		AppliedEffort: effort.Active,
		EffortModes:   toMenuChoices(effort.Modes),
		EffortLevels:  effort.Levels,
		Speed:         chat.BuildSpeedSpec(s, spec.Harness, spec.FallbackModel, spec.LatestOptions, spec.OlderOptions),
		Mode:          proj.EffectiveMode, ModeLabel: proj.ModeLabel, Modes: proj.Modes, Permissions: proj.Permissions,
		AllowAll: proj.AllowAll, Queued: queued(proj.Queued), Steering: s.Steering,
		Usage: usageView(s.Usage, s.Earlier, s.Busy, locale, s.Models, spec.LatestOptions, spec.OlderOptions),
	}
	if s.Effort != nil {
		v.Effort = *s.Effort
	}
	if s.Agent != nil {
		v.Agent = *s.Agent
	}
	v.ExtraDirs = slices.Clone(s.ExtraDirs)
	v.Sandbox = s.Sandbox
	v.CanEditLaunch = proj.CanEditLaunch
	return v
}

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
	inChat("composer.speed", func(p harnessValueParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetSpeed(ctx, p.Value) }, nil
	})
	inChat("composer.mode", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, p.Value) }, nil
	})
	inChat("composer.permission", func(p struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error {
			return conv.TogglePermission(ctx, p.Key, p.Value)
		}, nil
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
