package harnesscfg

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Host 是一台主机上不分工具、整台一份的设置（跨对话互通 MCP config.peer_mcp.*、独立手机工具 MCP config.phone_mcp.*、
// 自动生成对话标题与闲置超时 system.settings，存在那台主机上，各工具的进程共用），画在设备页「这台设备」一组里；各工具自己的设置在 Page。
type Host struct {
	core                  *coreapi.Client
	run, post             func(func()) // 同 Options 的 Run、Post
	settings              hub.CoreSettingsBinding
	thinkingTranslateTest hub.ThinkingTranslateTestCaller
	fastGUITest           hub.FastGUITestCaller
	scope                 *async.Scope
	fastGUITestSlot       *async.Slot
	coreSettings          *sessionproto.CoreSettings // 完整主机级核心设置缓存，还没读到时是 nil
	idleWorking           bool                       // 正在改闲置超时
	autoTitleWorking      bool                       // 正在改自动生成对话标题
	nextSuggestionWorking bool                       // 正在改下一句建议
	syncGen               uint64                     // 每次写回结束后递增，确保同步报错时开关能恢复原状态
	peerMcp               *coreapi.PeerMcpStatus     // 主机级 zeta-peers 安装状态，还没读到时是 nil
	peerMcpWorking        bool                       // 正在安装或卸载 zeta-peers
	phoneMcp              *coreapi.PhoneMcpStatus    // 主机级 zeta-phone-use 安装状态，还没读到时是 nil
	phoneMcpWorking       bool                       // 正在安装或卸载 zeta-phone-use
	translateForm         thinkingTranslateForm      // 思维链翻译配置表单弹窗状态
	fastGUI               fastGUIState               // 手机快速操作（FastGUI）设置与端点编辑弹窗状态
	notice                *notice
}

type thinkingTranslateForm struct {
	open            bool
	busy            bool
	saving          bool
	testing         bool
	enabled         bool
	baseURL         string
	origBaseURL     string
	model           string
	reasoningEffort string
	hasKey          bool
	apiKey          string
	clearKey        bool
	showKey         bool
	problem         error
	testOK          bool
	testErr         error
}

func (f *thinkingTranslateForm) syncBusy() {
	f.busy = f.saving || f.testing
}

func endpointNeedsKeyOnOriginChange(hasKeySlot, clearKey bool, apiKey, origBaseURL, baseURL string) bool {
	if !hasKeySlot || clearKey || strings.TrimSpace(apiKey) != "" {
		return false
	}
	orig := strings.TrimSpace(origBaseURL)
	cur := strings.TrimSpace(baseURL)
	if cur == "" {
		return false
	}
	return !openaiclient.SameOrigin(orig, cur)
}

func endpointAPIKeyPatch(apiKey string, clearKey bool) *string {
	if trimmed := strings.TrimSpace(apiKey); trimmed != "" {
		return &trimmed
	}
	if clearKey {
		empty := ""
		return &empty
	}
	return nil
}

func (f *thinkingTranslateForm) needsKeyOnOriginChange() bool {
	return endpointNeedsKeyOnOriginChange(f.hasKey, f.clearKey, f.apiKey, f.origBaseURL, f.baseURL)
}

func (f *thinkingTranslateForm) apiKeyPatch() *string {
	return endpointAPIKeyPatch(f.apiKey, f.clearKey)
}

// NewHost 建一台主机的整台设置；core 是那台的核心（system.settings 与 config.peer_mcp.* 不分工具；离线时可传 nil），run、post 同 Options。
func NewHost(core *coreapi.Client, run, post func(func())) *Host {
	h := &Host{core: core, run: run, post: post}
	h.scope = async.NewScope(async.FromRunPost(
		func(fn func()) { h.run(fn) },
		func(fn func()) { h.post(fn) },
	))
	h.fastGUITestSlot = h.scope.Slot()
	return h
}

// BindSettings 绑定中枢侧实时核心设置缓存与回写回调，使多端推送变更时设备页立即刷新。
func (h *Host) BindSettings(settings hub.CoreSettingsBinding) *Host {
	h.settings = settings
	return h
}

// BindThinkingTranslateTest 绑定经中枢 serve[bulk] 构造的思维链翻译连通性测试调用器。
func (h *Host) BindThinkingTranslateTest(caller hub.ThinkingTranslateTestCaller) *Host {
	h.thinkingTranslateTest = caller
	return h
}

// BindFastGUITest 绑定经中枢 serve[bulk] 构造的 FastGUI 端点连通性测试调用器。
func (h *Host) BindFastGUITest(caller hub.FastGUITestCaller) *Host {
	h.fastGUITest = caller
	return h
}

// Load 读那台的核心设置与 zeta-peers / zeta-phone-use 状态（可能在别的客户端上改过）。离线或读不到时对应项保持不可编辑。
func (h *Host) Load() {
	if cs, ok := h.settings.Current(); ok {
		h.cacheCoreSettings(cs)
	}
	if h.core == nil {
		return
	}
	h.loadSettings()
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		st, err := h.core.PeerMcpStatus(ctx)
		return func() {
			if err == nil {
				h.peerMcp = &st
			}
		}
	})
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		st, err := h.core.PhoneMcpStatus(ctx)
		return func() {
			if err == nil {
				h.phoneMcp = &st
			}
		}
	})
}

func (h *Host) cacheCoreSettings(cs sessionproto.CoreSettings) {
	cp := cs.Clone()
	h.coreSettings = &cp
}

func (h *Host) loadSettings() {
	if h.core == nil {
		return
	}
	finishRead := h.settings.BeginRead()
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		cs, err := h.core.Settings(ctx)
		return func() {
			if err == nil {
				if current, ok := finishRead(cs); ok {
					h.cacheCoreSettings(current)
				}
			}
		}
	})
}

// Group 显示主机上的跨对话互通、手机控制、手机快速操作（FastGUI）、自动生成对话标题、下一句建议、闲置超时和思维链翻译。读到新设置、离线态变化或开始写入时更新控件。
func (h *Host) Group(title, footer string) {
	c := ui.Current()
	type state struct {
		offline                            bool
		peer                               *coreapi.PeerMcpStatus
		phone                              *coreapi.PhoneMcpStatus
		csReady                            bool
		fastGUIEnabled                     bool
		fastGUIReady                       bool
		fastGUIActiveName                  string
		autoTitle                          bool
		nextSuggestion                     bool
		idle                               int
		translateEnabled                   bool
		translateBaseURL                   string
		translateModel                     string
		translateReasoningEffort           string
		translateHasKey                    bool
		translateKeyRev                    uint64
		autoTitleWorking                   bool
		nextSuggestionWorking, idleWorking bool
		peerWorking, phoneWorking          bool
		syncGen                            uint64
		locale                             string
	}
	ui.DynamicOn(viewstate.Bind(func() state {
		cs, csReady := h.currentCoreSettings()
		fgEnabled, fgReady, fgActiveName := fastGUIScalarKey(cs)
		return state{
			offline:                  h.core == nil,
			peer:                     h.peerMcp,
			phone:                    h.phoneMcp,
			csReady:                  csReady,
			fastGUIEnabled:           fgEnabled,
			fastGUIReady:             fgReady,
			fastGUIActiveName:        fgActiveName,
			autoTitle:                cs.AutoTitle,
			nextSuggestion:           cs.NextSuggestion,
			idle:                     cs.IdleMinutes,
			translateEnabled:         cs.ThinkingTranslateEnabled,
			translateBaseURL:         cs.ThinkingTranslateBaseURL,
			translateModel:           cs.ThinkingTranslateModel,
			translateReasoningEffort: cs.ThinkingTranslateReasoningEffort,
			translateHasKey:          cs.ThinkingTranslateHasKey,
			translateKeyRev:          cs.ThinkingTranslateKeyRev,
			autoTitleWorking:         h.autoTitleWorking,
			nextSuggestionWorking:    h.nextSuggestionWorking,
			idleWorking:              h.idleWorking,
			peerWorking:              h.peerMcpWorking,
			phoneWorking:             h.phoneMcpWorking,
			syncGen:                  h.syncGen,
			locale:                   c.Locale(),
		}
	}), func(state) {
		widget.Group(title, footer, func(l *widget.List) {
			h.peerMcpRow(l)
			h.phoneMcpRow(l)
			h.fastGUIRow(l)
			h.autoTitleRow(l)
			h.nextSuggestionRow(l)
			h.idleRow(l)
			h.thinkingTranslateRow(l)
		})
	})
}

func mcpHarnessCounts[T any](binaryReady bool, harnesses []T, flags func(T) (cliInstalled, configured, upToDate bool)) (configured, total int, needsUpdate bool) {
	for _, it := range harnesses {
		cliInstalled, isConfigured, upToDate := flags(it)
		if cliInstalled || isConfigured {
			total++
		}
		if isConfigured {
			configured++
			if !upToDate && cliInstalled {
				needsUpdate = true
			}
		}
	}
	if !binaryReady && configured > 0 {
		needsUpdate = true
	}
	return configured, total, needsUpdate
}

func (h *Host) mcpToggleRow(l *widget.List, switchKey, updateKey, title, summary string, ready, installed, needsUpdate, working bool, apply func(bool)) {
	offline := h.core == nil
	l.Row(widget.Row{
		Title:    title,
		Summary:  summary,
		Disabled: offline,
		End: func() {
			if !offline && needsUpdate && installed {
				btn := widget.SmallButton(locales.HarnesscfgCliUpdate())
				if updateKey != "" {
					btn = btn.Key(updateKey)
				}
				btn.Disabled(working).OnClick(viewstate.Action(func() {
					apply(true)
				}))
			}
			itemSwitch(title, installed, offline || !ready || working, apply).DimDisabled(!offline).Key(switchKey)
		},
	})
}

// peerMcpRow 是「跨对话互通（zeta-peers）」：展示本机各工具的安装数量，并提供一键启停与更新。
func (h *Host) peerMcpRow(l *widget.List) {
	summary, installed, needsUpdate := peerMcpSummary(h.peerMcp)
	h.mcpToggleRow(l, "peer-mcp", "", locales.HarnesscfgPeerMcp(), summary, h.peerMcp != nil, installed, needsUpdate, h.peerMcpWorking, h.applyPeerMcp)
}

func (h *Host) applyPeerMcp(enable bool) {
	if h.core == nil || h.peerMcpWorking {
		return
	}
	h.peerMcpWorking = true
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		var (
			st  coreapi.PeerMcpStatus
			err error
		)
		if enable {
			st, err = h.core.InstallPeerMcp(ctx, nil)
		} else {
			st, err = h.core.UninstallPeerMcp(ctx, nil)
		}
		return func() {
			h.peerMcpWorking = false
			if err != nil {
				h.notice = errNotice(locales.HarnesscfgChangeFailed, err)
				return
			}
			h.peerMcp = &st
		}
	})
}

func peerMcpSummary(st *coreapi.PeerMcpStatus) (summary string, installed, needsUpdate bool) {
	if st == nil {
		return "", false, false
	}
	configured, total, needsUpdate := mcpHarnessCounts(st.BinaryReady, st.Harnesses, func(it coreapi.PeerMcpHarnessStatus) (bool, bool, bool) {
		return it.CLIInstalled, it.Configured, it.UpToDate
	})
	if configured == 0 {
		return locales.HarnesscfgPeerMcpNotInstalled(), false, false
	}
	if needsUpdate {
		return locales.HarnesscfgPeerMcpInstalledNeedsUpdate(configured, total), true, true
	}
	return locales.HarnesscfgPeerMcpInstalled(configured, total), true, false
}

// phoneMcpRow 是「手机控制（zeta-phone-use）」：展示本机各工具的安装数量与已缓存工具数，并提供一键启停与更新。
func (h *Host) phoneMcpRow(l *widget.List) {
	summary, installed, needsUpdate := phoneMcpSummary(h.phoneMcp)
	h.mcpToggleRow(l, "phone-mcp", "phone-mcp-update", locales.HarnesscfgPhoneMcp(), summary, h.phoneMcp != nil, installed, needsUpdate, h.phoneMcpWorking, h.applyPhoneMcp)
}

func (h *Host) applyPhoneMcp(enable bool) {
	if h.core == nil || h.phoneMcpWorking {
		return
	}
	h.phoneMcpWorking = true
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		var (
			st  coreapi.PhoneMcpStatus
			err error
		)
		if enable {
			st, err = h.core.InstallPhoneMcp(ctx, nil)
		} else {
			st, err = h.core.UninstallPhoneMcp(ctx, nil)
		}
		return func() {
			h.phoneMcpWorking = false
			if err != nil {
				h.notice = errNotice(locales.HarnesscfgChangeFailed, err)
				return
			}
			h.phoneMcp = &st
		}
	})
}

func phoneMcpSummary(st *coreapi.PhoneMcpStatus) (summary string, installed, needsUpdate bool) {
	if st == nil {
		return "", false, false
	}
	configured, total, needsUpdate := mcpHarnessCounts(st.BinaryReady, st.Harnesses, func(it coreapi.PhoneMcpHarnessStatus) (bool, bool, bool) {
		return it.CLIInstalled, it.Configured, it.UpToDate
	})
	if configured == 0 {
		base := locales.HarnesscfgPhoneMcpNotInstalled()
		if st.CachedTools > 0 {
			return locales.HarnesscfgPhoneMcpCachedTools(base, st.CachedTools), false, false
		}
		return base, false, false
	}
	var base string
	if needsUpdate {
		base = locales.HarnesscfgPhoneMcpInstalledNeedsUpdate(configured, total)
	} else {
		base = locales.HarnesscfgPhoneMcpInstalled(configured, total)
	}
	if st.CachedTools > 0 {
		base = locales.HarnesscfgPhoneMcpCachedTools(base, st.CachedTools)
	}
	return base, true, needsUpdate
}

func (h *Host) currentCoreSettings() (sessionproto.CoreSettings, bool) {
	if cs, ok := h.settings.Current(); ok {
		return cs, true
	}
	if h.coreSettings != nil {
		return *h.coreSettings, true
	}
	return sessionproto.CoreSettings{}, false
}

func (h *Host) settingsToggleRow(l *widget.List, key, title, summary string, value func(sessionproto.CoreSettings) bool, working *bool, patch func(bool) sessionproto.CoreSettingsPatch) {
	offline := h.core == nil
	cs, csReady := h.currentCoreSettings()
	l.Row(widget.Row{
		Key:      key,
		Title:    title,
		Summary:  summary,
		Disabled: offline,
		End: func() {
			itemSwitch(title, value(cs), offline || !csReady || *working, func(next bool) {
				h.applySettings(working, patch(next))
			}).DimDisabled(!offline)
		},
	})
}

// autoTitleRow 是「自动生成对话标题」：整台设备共用的设备级开关。
func (h *Host) autoTitleRow(l *widget.List) {
	h.settingsToggleRow(l, "auto-title", locales.HarnesscfgAutoTitle(), locales.HarnesscfgAutoTitleSummary(),
		func(cs sessionproto.CoreSettings) bool { return cs.AutoTitle },
		&h.autoTitleWorking,
		func(next bool) sessionproto.CoreSettingsPatch {
			return sessionproto.CoreSettingsPatch{AutoTitle: &next}
		})
}

// nextSuggestionRow 是「下一句建议」：整台设备共用的设备级开关。
func (h *Host) nextSuggestionRow(l *widget.List) {
	h.settingsToggleRow(l, "next-suggestion", locales.HarnesscfgNextSuggestion(), locales.HarnesscfgNextSuggestionSummary(),
		func(cs sessionproto.CoreSettings) bool { return cs.NextSuggestion },
		&h.nextSuggestionWorking,
		func(next bool) sessionproto.CoreSettingsPatch {
			return sessionproto.CoreSettingsPatch{NextSuggestion: &next}
		})
}

func (h *Host) applySettings(working *bool, patch sessionproto.CoreSettingsPatch) {
	h.applySettingsWith(working, patch, func(err error) {
		if err != nil {
			h.notice = errNotice(locales.HarnesscfgChangeFailed, err)
		}
	})
}

func (h *Host) applySettingsWith(working *bool, patch sessionproto.CoreSettingsPatch, onDone func(err error)) {
	if h.core == nil || *working {
		return
	}
	*working = true
	h.applyCoreWrite(func(ctx context.Context) (sessionproto.CoreSettings, error) {
		return h.core.SetSettings(ctx, patch)
	}, func(err error) {
		*working = false
		if onDone != nil {
			onDone(err)
		}
	})
}

func (h *Host) applyCoreWrite(call func(ctx context.Context) (sessionproto.CoreSettings, error), onDone func(err error)) {
	finishWrite := h.settings.BeginWrite()
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		cs, err := call(ctx)
		return func() {
			h.syncGen++
			if err == nil {
				if current, ok := finishWrite(cs); ok {
					h.cacheCoreSettings(current)
				}
			}
			if onDone != nil {
				onDone(err)
			}
		}
	})
}

func (h *Host) currentIdle() (int, bool) {
	cs, ok := h.currentCoreSettings()
	return cs.IdleMinutes, ok
}

// idleRow 是「闲置超时」：存着的值不在几档里时（在别的客户端上设的）也列出来；还没读到时灰着。
func (h *Host) idleRow(l *widget.List) {
	offline := h.core == nil
	points := slices.Clone(cfg.IdleChoices)
	selected := -1
	curIdle, idleReady := h.currentIdle()
	if idleReady {
		if !slices.Contains(points, curIdle) {
			points = append(points, curIdle)
		}
		selected = slices.Index(points, curIdle)
	}
	var labels []string
	for _, m := range points {
		labels = append(labels, idleLabel(m))
	}
	value := "—"
	if selected >= 0 && selected < len(labels) {
		value = labels[selected]
	}
	l.SelectRowWithValue("idle-timeout", widget.Row{Title: locales.HarnesscfgIdleTimeout(), Disabled: offline}, value, labels, selected, !idleReady || h.idleWorking, func(i int) {
		minutes := points[i]
		h.applySettings(&h.idleWorking, sessionproto.CoreSettingsPatch{IdleMinutes: &minutes})
	})
}

func (h *Host) thinkingTranslateRow(l *widget.List) {
	offline := h.core == nil
	cs, ready := h.currentCoreSettings()
	value := "—"
	if ready {
		if cs.ThinkingTranslateReady() {
			value = locales.HarnesscfgThinkingTranslateOn(strings.TrimSpace(cs.ThinkingTranslateModel))
		} else {
			value = locales.HarnesscfgThinkingTranslateOff()
		}
	}
	row := widget.Row{
		Key:      "thinking-translate",
		Title:    locales.HarnesscfgThinkingTranslate(),
		Summary:  locales.HarnesscfgThinkingTranslateSummary(),
		Value:    value,
		Arrow:    true,
		Disabled: offline || !ready,
	}
	if !offline && ready {
		row.OnClick = func() { h.openThinkingTranslate(cs) }
	}
	l.Row(row).Label(locales.HarnesscfgOpenEntry(locales.HarnesscfgThinkingTranslate()))
}

func (h *Host) openThinkingTranslate(cs sessionproto.CoreSettings) {
	h.translateForm = thinkingTranslateForm{
		open:            true,
		enabled:         cs.ThinkingTranslateEnabled,
		baseURL:         cs.ThinkingTranslateBaseURL,
		origBaseURL:     cs.ThinkingTranslateBaseURL,
		model:           cs.ThinkingTranslateModel,
		reasoningEffort: cs.ThinkingTranslateReasoningEffort,
		hasKey:          cs.ThinkingTranslateHasKey,
	}
}

func (h *Host) saveThinkingTranslate() {
	f := &h.translateForm
	if !f.open || f.saving || f.testing || h.core == nil {
		return
	}
	baseURL := strings.TrimSpace(f.baseURL)
	model := strings.TrimSpace(f.model)
	reasoningEffort := strings.TrimSpace(f.reasoningEffort)
	if f.enabled && (baseURL == "" || model == "") {
		f.problem = clientlocales.Err(locales.HarnesscfgThinkingTranslateNeedConfig)
		return
	}
	if !sessionproto.ValidOpenAIReasoningEffort(reasoningEffort) {
		f.problem = clientlocales.Err(locales.HarnesscfgFastGUIEffortInvalid)
		return
	}
	if f.needsKeyOnOriginChange() {
		f.problem = clientlocales.Err(locales.HarnesscfgThinkingTranslateNeedKeyOnOriginChange)
		return
	}
	enabled := f.enabled
	patch := sessionproto.CoreSettingsPatch{
		ThinkingTranslateEnabled:         &enabled,
		ThinkingTranslateBaseURL:         &baseURL,
		ThinkingTranslateModel:           &model,
		ThinkingTranslateReasoningEffort: &reasoningEffort,
		ThinkingTranslateAPIKey:          f.apiKeyPatch(),
	}
	f.problem = nil
	f.testOK, f.testErr = false, nil
	f.busy = true
	h.applySettingsWith(&f.saving, patch, func(err error) {
		f.syncBusy()
		if err != nil {
			f.problem = err
			return
		}
		h.translateForm = thinkingTranslateForm{}
	})
}

func (h *Host) runThinkingTranslateTest() {
	f := &h.translateForm
	if !f.open || f.saving || f.testing {
		return
	}
	if h.thinkingTranslateTest == nil && h.core == nil {
		return
	}
	baseURL := strings.TrimSpace(f.baseURL)
	model := strings.TrimSpace(f.model)
	reasoningEffort := strings.TrimSpace(f.reasoningEffort)
	f.problem = nil
	f.testOK, f.testErr = false, nil
	if baseURL == "" || model == "" {
		f.testErr = clientlocales.Err(locales.HarnesscfgThinkingTranslateNeedConfig)
		return
	}
	if !sessionproto.ValidOpenAIReasoningEffort(reasoningEffort) {
		f.testErr = clientlocales.Err(locales.HarnesscfgFastGUIEffortInvalid)
		return
	}
	if f.needsKeyOnOriginChange() {
		f.testErr = clientlocales.Err(locales.HarnesscfgThinkingTranslateNeedKeyOnOriginChange)
		return
	}
	req := coreapi.ThinkingTranslateTestRequest{
		BaseURL:         &baseURL,
		APIKey:          f.apiKeyPatch(),
		Model:           &model,
		ReasoningEffort: &reasoningEffort,
	}
	f.testing = true
	f.syncBusy()
	caller := h.thinkingTranslateTest
	core := h.core
	h.scope.GoTimeout(sessionproto.ThinkingTranslateTimeout, func(ctx context.Context) func() {
		var (
			res coreapi.ThinkingTranslateTestResult
			err error
		)
		if caller != nil {
			res, err = caller(ctx, req)
		} else {
			res, err = core.TestThinkingTranslate(ctx, req)
		}
		return func() {
			f.testing = false
			f.syncBusy()
			if err != nil {
				f.testOK = false
				f.testErr = err
				return
			}
			if res.OK {
				f.testOK = true
				f.testErr = nil
				return
			}
			f.testOK = false
			if msg := strings.TrimSpace(res.Error); msg != "" {
				f.testErr = errors.New(msg)
			} else {
				f.testErr = nil
			}
		}
	})
}

func (h *Host) thinkingTranslateDialog() {
	c := ui.Current()
	f := &h.translateForm
	type key struct {
		open            bool
		saving          bool
		testing         bool
		hasKey          bool
		clearKey        bool
		reasoningEffort string
		problem         errorKey
		testOK          bool
		testErr         errorKey
		locale          string
	}
	ui.DynamicOn(viewstate.Bind(func() key {
		return key{
			open:            f.open,
			saving:          f.saving,
			testing:         f.testing,
			hasKey:          f.hasKey,
			clearKey:        f.clearKey,
			reasoningEffort: f.reasoningEffort,
			problem:         errorKeyIf(f.open, f.problem),
			testOK:          f.open && f.testOK,
			testErr:         errorKeyIf(f.open, f.testErr),
			locale:          c.Locale(),
		}
	}), func(k key) {
		if !k.open {
			return
		}
		disabled := f.saving || f.testing
		widget.FormDialog(&f.open, &f.busy, widget.DialogWidth, locales.HarnesscfgThinkingTranslate(), func() {
			labeled(locales.HarnesscfgThinkingTranslateEnabled(), func() {
				widget.Switch(&f.enabled).Key("thinking-translate-enabled").Label(locales.HarnesscfgThinkingTranslateEnabled()).Disabled(disabled)
			})
			widget.InputField("thinking-translate-base-url", &f.baseURL, locales.HarnesscfgThinkingTranslateBaseURL(), "https://api.openai.com/v1", "", 1).Disabled(disabled)
			placeholder := locales.HarnesscfgThinkingTranslateAPIKeyOptional()
			if f.hasKey && !f.clearKey {
				placeholder = locales.AccountsRelayKeyKeep()
			}
			widget.PasswordField("thinking-translate-api-key", &f.apiKey, &f.showKey, locales.HarnesscfgThinkingTranslateAPIKey(), placeholder, "", disabled)
			ui.Show(viewstate.Bind(func() bool { return f.hasKey && f.clearKey && strings.TrimSpace(f.apiKey) == "" }), func() {
				widget.Footnote(locales.HarnesscfgThinkingTranslateClearKeyNote())
			})
			if f.hasKey {
				clearLabel := locales.HarnesscfgThinkingTranslateClearKey()
				nextClear := true
				if f.clearKey {
					clearLabel = locales.HarnesscfgThinkingTranslateKeepKey()
					nextClear = false
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					widget.MutedTextButton(clearLabel).Key("thinking-translate-clear-key").
						Style(s.Margin(0, 0, 0, -widget.TextButtonPadX)).
						Disabled(disabled).
						OnClick(viewstate.Action(func() {
							f.clearKey = nextClear
							if nextClear {
								f.apiKey = ""
							}
						}))
				})
			}
			ui.Show(viewstate.Bind(func() bool {
				return f.needsKeyOnOriginChange() && openaiclient.ValidateBaseURL(strings.TrimSpace(f.baseURL)) == nil
			}), func() {
				widget.Notice(locales.HarnesscfgThinkingTranslateOriginChangedNote(), widget.Caution)
			})
			widget.InputField("thinking-translate-model", &f.model, locales.HarnesscfgThinkingTranslateModel(), "gpt-4o-mini", locales.HarnesscfgThinkingTranslateModelNote(), 1).Disabled(disabled)
			effortOpts := FastGUIEffortOptions()
			effortLabels := make([]string, len(effortOpts))
			selectedEffort := -1
			for i, opt := range effortOpts {
				effortLabels[i] = opt.Label()
				if opt.Value == f.reasoningEffort {
					selectedEffort = i
				}
			}
			labeled(locales.HarnesscfgAgentEffort(), func() {
				widget.SelectMenuWithValue(
					"thinking-translate-effort",
					locales.HarnesscfgAgentEffort(),
					FastGUIEffortLabel(f.reasoningEffort),
					effortLabels,
					selectedEffort,
					disabled,
					func(i int) {
						f.reasoningEffort = effortOpts[i].Value
						f.testOK, f.testErr = false, nil
					},
				)
			})
			widget.Footnote(locales.HarnesscfgThinkingTranslateReasoningEffortNote())
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				testLabel := locales.HarnesscfgThinkingTranslateTest()
				if f.testing {
					testLabel = locales.HarnesscfgThinkingTranslateTesting()
				}
				widget.SmallButton(testLabel).Key("thinking-translate-test").Disabled(disabled).OnClick(viewstate.Action(h.runThinkingTranslateTest))
				if f.testing {
					widget.Spinner().Style(s.Width(widget.SpinnerXS), s.Height(widget.SpinnerXS))
				}
			})
			if f.testOK {
				widget.Notice(locales.HarnesscfgThinkingTranslateTestOK(), widget.Success)
			} else if f.testErr != nil {
				widget.Notice(locales.HarnesscfgThinkingTranslateTestFailed(clientlocales.ErrorText(f.testErr)), widget.Failure)
			}
			if f.problem != nil {
				problemText(f.problem)
			}
		}, func() {
			busyLabel := locales.CommonSave()
			if f.saving {
				busyLabel = locales.HarnesscfgPermSaving()
			}
			submitButtons(&f.open, disabled, locales.CommonSave(), busyLabel, h.saveThinkingTranslate)
		})
	})
}

// Dialogs 是改没成时的提示框与主机设置弹窗；和主机设置画在同一页上。
func (h *Host) Dialogs() {
	drawNotice(&h.notice)
	h.fastGUIDialog()
	h.thinkingTranslateDialog()
}
