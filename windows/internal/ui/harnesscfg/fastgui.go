package harnesscfg

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const fastGUIDialogWidth float32 = 520

type fastGUIView int

const (
	fastGUIViewMain fastGUIView = iota
	fastGUIViewEdit
)

type fastGUIState struct {
	open         bool
	view         fastGUIView
	busy         bool
	enabled      bool
	maxTurnsText string
	mainWorking  bool
	mainProblem  error
	switchingID  string
	edit         fastGUIEndpointForm
	askDelete    bool
	deleting     bool
}

type fastGUIEditSnapshot struct {
	name     string
	baseURL  string
	model    string
	effort   string
	apiKey   string
	clearKey bool
}

type fastGUIEndpointForm struct {
	endpointID   string
	name         string
	baseURL      string
	origBaseURL  string
	model        string
	effort       string
	hasKey       bool
	keyRev       uint64
	apiKey       string
	clearKey     bool
	showKey      bool
	saving       bool
	testing      bool
	testGen      uint64
	testSnapshot fastGUIEditSnapshot
	problem      error
	testOK       bool
	testErr      error
}

func (f *fastGUIState) syncBusy() {
	f.busy = f.mainWorking || f.edit.saving || f.edit.testing || f.deleting || f.askDelete
}

func (e *fastGUIEndpointForm) isEdit() bool {
	return e.endpointID != ""
}

// hasKeySlot 以 HasKey || KeyRev > 0 判定已有密钥槽，确保 KeyRev > 0 && !HasKey 时仍支持清除自愈与换源校验。
func (e *fastGUIEndpointForm) hasKeySlot() bool {
	return e.isEdit() && (e.hasKey || e.keyRev > 0)
}

func (e *fastGUIEndpointForm) needsKeyOnOriginChange() bool {
	if !e.hasKeySlot() || e.clearKey || strings.TrimSpace(e.apiKey) != "" {
		return false
	}
	orig := strings.TrimSpace(e.origBaseURL)
	cur := strings.TrimSpace(e.baseURL)
	if cur == "" {
		return false
	}
	return !openaiclient.SameOrigin(orig, cur)
}

func (e *fastGUIEndpointForm) apiKeyPatch() *string {
	if trimmed := strings.TrimSpace(e.apiKey); trimmed != "" {
		return &trimmed
	}
	if e.clearKey {
		empty := ""
		return &empty
	}
	return nil
}

func (e *fastGUIEndpointForm) snapshot() fastGUIEditSnapshot {
	return fastGUIEditSnapshot{
		name:     e.name,
		baseURL:  e.baseURL,
		model:    e.model,
		effort:   e.effort,
		apiKey:   e.apiKey,
		clearKey: e.clearKey,
	}
}

func (e *fastGUIEndpointForm) validTestResult() (bool, error) {
	if !e.testOK && e.testErr == nil {
		return false, nil
	}
	if e.snapshot() != e.testSnapshot {
		return false, nil
	}
	return e.testOK, e.testErr
}

// fastGUIScalarKey 仅提取 Host.Group 所需的标量摘要键，避免把整份端点切片放进重绘键。
func fastGUIScalarKey(cs sessionproto.CoreSettings) (enabled, ready bool, activeName string) {
	if !cs.FastGUIEnabled {
		return false, false, ""
	}
	if !cs.FastGUIReady() {
		return true, false, ""
	}
	ep, _ := cs.ActiveFastGUIEndpoint()
	return true, true, strings.TrimSpace(ep.Name)
}

func fastGUISummaryText(cs sessionproto.CoreSettings) string {
	enabled, ready, activeName := fastGUIScalarKey(cs)
	switch {
	case !enabled:
		return locales.HarnesscfgFastGUIOff()
	case ready:
		return locales.HarnesscfgFastGUIOn(activeName)
	default:
		return locales.HarnesscfgFastGUIIncomplete()
	}
}

func fastGUIEndpointSummary(ep sessionproto.FastGUIEndpoint) string {
	return locales.HarnesscfgFastGUIEndpointSummary(
		strings.TrimSpace(ep.BaseURL),
		strings.TrimSpace(ep.Model),
		FastGUIEffortLabel(ep.ReasoningEffort),
	)
}

func fastGUIEndpointsSignature(list []sessionproto.FastGUIEndpoint) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	for _, ep := range list {
		b.WriteString(ep.ID)
		b.WriteByte('\x1f')
		b.WriteString(ep.Name)
		b.WriteByte('\x1f')
		b.WriteString(ep.BaseURL)
		b.WriteByte('\x1f')
		b.WriteString(ep.Model)
		b.WriteByte('\x1f')
		b.WriteString(ep.ReasoningEffort)
		b.WriteByte('\x1f')
		if ep.HasKey {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
		b.WriteByte(':')
		b.WriteString(strconv.FormatUint(ep.KeyRev, 10))
		b.WriteByte('\x1e')
	}
	return b.String()
}

func findFastGUIEndpoint(list []sessionproto.FastGUIEndpoint, id string) (sessionproto.FastGUIEndpoint, bool) {
	for _, ep := range list {
		if ep.ID == id {
			return ep, true
		}
	}
	return sessionproto.FastGUIEndpoint{}, false
}

// parseFastGUIMaxTurns 校验 MaxTurns 可选数字输入：留空存 0（默认 45），非空严格要求 1..200 的十进制正整数。
func parseFastGUIMaxTurns(raw string) (int, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, true
	}
	for _, r := range trimmed {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < sessionproto.MinFastGUIMaxTurns || n > sessionproto.MaxFastGUIMaxTurns {
		return 0, false
	}
	return n, true
}

func (h *Host) fastGUIRow(l *widget.List) {
	offline := h.core == nil
	cs, ready := h.currentCoreSettings()
	value := "—"
	if ready {
		value = fastGUISummaryText(cs)
	}
	row := widget.Row{
		Key:      "fastgui",
		Title:    locales.HarnesscfgFastGUI(),
		Summary:  locales.HarnesscfgFastGUISummary(),
		Value:    value,
		Arrow:    true,
		Disabled: offline || !ready,
	}
	if !offline && ready {
		row.OnClick = h.openFastGUI
	}
	l.Row(row).Label(locales.HarnesscfgOpenEntry(locales.HarnesscfgFastGUI()))
}

func (h *Host) openFastGUI() {
	cs, ok := h.currentCoreSettings()
	if !ok || h.core == nil {
		return
	}
	h.fastGUITestSlot.Cancel()
	maxTurnsText := ""
	if cs.FastGUIMaxTurns > 0 {
		maxTurnsText = strconv.Itoa(cs.FastGUIMaxTurns)
	}
	h.fastGUI = fastGUIState{
		open:         true,
		view:         fastGUIViewMain,
		enabled:      cs.FastGUIEnabled,
		maxTurnsText: maxTurnsText,
	}
}

func (h *Host) closeFastGUI() {
	h.fastGUITestSlot.Cancel()
	h.fastGUI.edit.testGen++
	h.fastGUI = fastGUIState{}
}

func (h *Host) openFastGUIEditor(ep *sessionproto.FastGUIEndpoint) {
	f := &h.fastGUI
	if !f.open || f.busy {
		return
	}
	if ep == nil {
		if cs, ok := h.currentCoreSettings(); ok && len(cs.FastGUIEndpoints) >= sessionproto.MaxFastGUIEndpoints {
			return
		}
	}
	h.fastGUITestSlot.Cancel()
	f.mainProblem = nil
	f.askDelete = false
	f.view = fastGUIViewEdit
	f.edit = fastGUIEndpointForm{}
	if ep != nil {
		f.edit.endpointID = ep.ID
		f.edit.name = ep.Name
		f.edit.baseURL = ep.BaseURL
		f.edit.origBaseURL = ep.BaseURL
		f.edit.model = ep.Model
		f.edit.effort = ep.ReasoningEffort
		f.edit.hasKey = ep.HasKey
		f.edit.keyRev = ep.KeyRev
	}
	f.syncBusy()
}

func (h *Host) closeFastGUIEditor() {
	f := &h.fastGUI
	h.fastGUITestSlot.Cancel()
	f.edit.testGen++
	f.askDelete = false
	f.view = fastGUIViewMain
	f.edit = fastGUIEndpointForm{}
	f.syncBusy()
}

func (h *Host) onFastGUIEditChanged() {
	f := &h.fastGUI
	e := &f.edit
	e.testGen++
	e.testOK = false
	e.testErr = nil
	e.problem = nil
	if e.testing {
		e.testing = false
		h.fastGUITestSlot.Cancel()
		f.syncBusy()
	}
}

func (h *Host) saveFastGUIMain() {
	f := &h.fastGUI
	if !f.open || f.view != fastGUIViewMain || f.busy || h.core == nil {
		return
	}
	maxTurns, ok := parseFastGUIMaxTurns(f.maxTurnsText)
	if !ok {
		f.mainProblem = clientlocales.Err(func() string {
			return locales.HarnesscfgFastGUIMaxTurnsInvalid(sessionproto.MinFastGUIMaxTurns, sessionproto.MaxFastGUIMaxTurns)
		})
		return
	}
	enabled := f.enabled
	patch := sessionproto.CoreSettingsPatch{
		FastGUIEnabled:  &enabled,
		FastGUIMaxTurns: &maxTurns,
	}
	f.mainProblem = nil
	f.mainWorking = true
	f.syncBusy()
	core := h.core
	h.applyCoreWrite(func(ctx context.Context) (sessionproto.CoreSettings, error) {
		return core.SetSettings(ctx, patch)
	}, func(err error) {
		f.mainWorking = false
		f.syncBusy()
		if err != nil {
			f.mainProblem = err
			return
		}
		h.closeFastGUI()
	})
}

func (h *Host) switchFastGUIEndpoint(endpointID string) {
	f := &h.fastGUI
	if !f.open || f.view != fastGUIViewMain || f.busy || h.core == nil || endpointID == "" {
		return
	}
	if cs, ok := h.currentCoreSettings(); ok && cs.FastGUIActiveID == endpointID {
		return
	}
	id := endpointID
	f.mainProblem = nil
	f.mainWorking = true
	f.switchingID = id
	f.syncBusy()
	core := h.core
	h.applyCoreWrite(func(ctx context.Context) (sessionproto.CoreSettings, error) {
		return core.SetSettings(ctx, sessionproto.CoreSettingsPatch{FastGUIActiveID: &id})
	}, func(err error) {
		f.mainWorking = false
		f.switchingID = ""
		f.syncBusy()
		if err != nil {
			f.mainProblem = err
		}
	})
}

func validateFastGUIEndpointCommon(e *fastGUIEndpointForm) (baseURL, model, effort string, err error) {
	baseURL = strings.TrimSpace(e.baseURL)
	if openaiclient.ValidateBaseURL(baseURL) != nil {
		return "", "", "", clientlocales.Err(locales.HarnesscfgFastGUIBaseURLInvalid)
	}
	model = strings.TrimSpace(e.model)
	if openaiclient.ValidateModel(model) != nil {
		return "", "", "", clientlocales.Err(func() string {
			return locales.HarnesscfgFastGUIModelInvalid(openaiclient.MaxModelLength)
		})
	}
	effort = strings.TrimSpace(e.effort)
	if !sessionproto.ValidFastGUIReasoningEffort(effort) {
		return "", "", "", clientlocales.Err(locales.HarnesscfgFastGUIEffortInvalid)
	}
	if openaiclient.ValidateAPIKey(e.apiKey) != nil {
		return "", "", "", clientlocales.Err(locales.HarnesscfgFastGUIAPIKeyInvalid)
	}
	if e.needsKeyOnOriginChange() {
		return "", "", "", clientlocales.Err(locales.HarnesscfgThinkingTranslateNeedKeyOnOriginChange)
	}
	return baseURL, model, effort, nil
}

func (h *Host) saveFastGUIEndpoint() {
	f := &h.fastGUI
	e := &f.edit
	if !f.open || f.view != fastGUIViewEdit || f.busy || h.core == nil {
		return
	}
	e.problem = nil
	name := strings.TrimSpace(e.name)
	if !sessionproto.ValidFastGUIEndpointName(name) {
		e.problem = clientlocales.Err(func() string {
			return locales.HarnesscfgFastGUINeedName(sessionproto.MaxFastGUIEndpointNameRunes)
		})
		return
	}
	baseURL, model, effort, err := validateFastGUIEndpointCommon(e)
	if err != nil {
		e.problem = err
		return
	}
	req := coreapi.SaveFastGUIEndpointRequest{
		EndpointID:      e.endpointID,
		Name:            name,
		BaseURL:         baseURL,
		Model:           model,
		ReasoningEffort: effort,
		APIKey:          e.apiKeyPatch(),
	}
	h.fastGUITestSlot.Cancel()
	e.testGen++
	e.testOK, e.testErr = false, nil
	e.saving = true
	f.syncBusy()
	core := h.core
	h.applyCoreWrite(func(ctx context.Context) (sessionproto.CoreSettings, error) {
		return core.SaveFastGUIEndpoint(ctx, req)
	}, func(err error) {
		e.saving = false
		f.syncBusy()
		if err != nil {
			e.problem = err
			return
		}
		h.closeFastGUIEditor()
	})
}

func (h *Host) requestDeleteFastGUIEndpoint() {
	f := &h.fastGUI
	e := &f.edit
	if !f.open || f.view != fastGUIViewEdit || !e.isEdit() || f.busy {
		return
	}
	f.askDelete = true
	f.syncBusy()
}

func (h *Host) confirmDeleteFastGUIEndpoint() {
	f := &h.fastGUI
	e := &f.edit
	if !f.open || f.view != fastGUIViewEdit || !e.isEdit() || e.saving || e.testing || f.deleting || h.core == nil {
		f.askDelete = false
		f.syncBusy()
		return
	}
	f.askDelete = false
	h.fastGUITestSlot.Cancel()
	e.testGen++
	e.testOK, e.testErr = false, nil
	e.problem = nil
	f.deleting = true
	f.syncBusy()
	endpointID := e.endpointID
	core := h.core
	h.applyCoreWrite(func(ctx context.Context) (sessionproto.CoreSettings, error) {
		return core.DeleteFastGUIEndpoint(ctx, endpointID)
	}, func(err error) {
		f.deleting = false
		f.syncBusy()
		if err != nil {
			e.problem = err
			return
		}
		h.closeFastGUIEditor()
	})
}

func (h *Host) runFastGUITest() {
	f := &h.fastGUI
	e := &f.edit
	if !f.open || f.view != fastGUIViewEdit || f.busy {
		return
	}
	if h.fastGUITest == nil && h.core == nil {
		return
	}
	e.problem = nil
	e.testOK, e.testErr = false, nil
	snap := e.snapshot()
	e.testSnapshot = snap

	baseURL, model, effort, err := validateFastGUIEndpointCommon(e)
	if err != nil {
		e.testErr = err
		return
	}
	req := coreapi.FastGUITestRequest{
		EndpointID:      e.endpointID,
		BaseURL:         &baseURL,
		APIKey:          e.apiKeyPatch(),
		Model:           &model,
		ReasoningEffort: &effort,
	}
	e.testing = true
	e.testGen++
	gen := e.testGen
	f.syncBusy()

	caller := h.fastGUITest
	core := h.core
	h.fastGUITestSlot.GoTimeout(sessionproto.FastGUITestTimeout, func(ctx context.Context) func() {
		var (
			res coreapi.FastGUITestResult
			err error
		)
		if caller != nil {
			res, err = caller(ctx, req)
		} else {
			res, err = core.TestFastGUI(ctx, req)
		}
		return func() {
			if !f.open || f.view != fastGUIViewEdit || e.testGen != gen {
				return
			}
			e.testing = false
			f.syncBusy()
			if e.snapshot() != snap {
				e.testOK = false
				e.testErr = nil
				return
			}
			if err != nil {
				e.testOK = false
				e.testErr = err
				return
			}
			if res.OK {
				e.testOK = true
				e.testErr = nil
				return
			}
			e.testOK = false
			if msg := strings.TrimSpace(res.Error); msg != "" {
				e.testErr = errors.New(msg)
			} else {
				e.testErr = clientlocales.Err(locales.HarnesscfgFastGUITestUnknownError)
			}
		}
	})
}

func (h *Host) fastGUIDialog() {
	c := ui.Current()
	f := &h.fastGUI
	type outerKey struct {
		open        bool
		view        fastGUIView
		busy        bool
		mainWorking bool
		saving      bool
		testing     bool
		deleting    bool
		activeID    string
		epSig       string
		editID      string
		hasKey      bool
		keyRev      uint64
		clearKey    bool
		effort      string
		syncGen     uint64
		locale      string
	}
	ui.DynamicOn(viewstate.Bind(func() outerKey {
		k := outerKey{
			open:        f.open,
			view:        f.view,
			busy:        f.busy,
			mainWorking: f.mainWorking,
			saving:      f.edit.saving,
			testing:     f.edit.testing,
			deleting:    f.deleting,
			editID:      f.edit.endpointID,
			hasKey:      f.edit.hasKey,
			keyRev:      f.edit.keyRev,
			clearKey:    f.edit.clearKey,
			effort:      f.edit.effort,
			syncGen:     h.syncGen,
			locale:      c.Locale(),
		}
		if f.open && f.view == fastGUIViewMain {
			cs, _ := h.currentCoreSettings()
			k.activeID = cs.FastGUIActiveID
			k.epSig = fastGUIEndpointsSignature(cs.FastGUIEndpoints)
		}
		return k
	}), func(k outerKey) {
		if !k.open {
			return
		}
		title := locales.HarnesscfgFastGUI()
		if k.view == fastGUIViewEdit {
			if f.edit.isEdit() {
				title = locales.HarnesscfgFastGUIEditEndpoint()
			} else {
				title = locales.HarnesscfgFastGUIAddEndpoint()
			}
		}
		widget.FormDialog(&f.open, &f.busy, fastGUIDialogWidth, title, func() {
			if k.view == fastGUIViewEdit {
				h.fastGUIEditFields()
			} else {
				h.fastGUIMainFields()
			}
		}, func() {
			if k.view == fastGUIViewEdit {
				h.fastGUIEditButtons()
			} else {
				h.fastGUIMainButtons()
			}
		})
	})
	h.fastGUIDeleteDialog()
}

func (h *Host) fastGUIMainFields() {
	c := ui.Current()
	f := &h.fastGUI
	disabled := f.busy
	cs, _ := h.currentCoreSettings()

	labeled(locales.HarnesscfgFastGUIEnabled(), func() {
		widget.Switch(&f.enabled).Key("fastgui-enabled").Label(locales.HarnesscfgFastGUIEnabled()).Disabled(disabled).
			OnChange(viewstate.Action(func() { f.mainProblem = nil }))
	})
	widget.InputField(
		"fastgui-max-turns",
		&f.maxTurnsText,
		locales.HarnesscfgFastGUIMaxTurns(),
		locales.HarnesscfgFastGUIMaxTurnsPlaceholder(sessionproto.DefaultFastGUIMaxTurns),
		locales.HarnesscfgFastGUIMaxTurnsNote(sessionproto.MinFastGUIMaxTurns, sessionproto.MaxFastGUIMaxTurns, sessionproto.DefaultFastGUIMaxTurns),
		1,
	).Disabled(disabled).OnChange(viewstate.Action(func() { f.mainProblem = nil }))

	k := widget.Of()
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		widget.SectionHeading(locales.HarnesscfgFastGUIEndpoints())
		widget.Card(func(l *widget.List) {
			if len(cs.FastGUIEndpoints) == 0 {
				l.Message(locales.HarnesscfgFastGUIEndpointsEmpty())
			}
			for _, ep := range cs.FastGUIEndpoints {
				ep := ep
				isCurrent := ep.ID != "" && ep.ID == cs.FastGUIActiveID
				summary := fastGUIEndpointSummary(ep)
				renderText := func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(ep.Name).Style(s.FontSize(widget.SizeBodyM), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"))
						ui.Text(summary).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.MaxLines(2), s.Ellipsis("…"))
					})
				}
				l.Custom(func() {
					if !isCurrent && !disabled {
						rowBtn := widget.Surface{Shape: widget.ShapeCard.Inner(4)}.PaintInteractive(
							ui.ButtonBase().Key("fastgui-switch:"+ep.ID).Label(ep.Name).
								Style(s.Grow(1), s.MinWidth(0), s.Padding(4, 8), s.Margin(0, 0, 0, -8), s.Align(s.Center)).
								OnClick(viewstate.Action(func() { h.switchFastGUIEndpoint(ep.ID) })),
						)
						rowBtn.Children(renderText)
					} else {
						ui.Row().Key("fastgui-ep:"+ep.ID).Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
							renderText()
							if isCurrent {
								ui.Text(locales.AccountsCurrent()).Style(s.FontSize(widget.SizeBodyM), s.TextColor(k.Tertiary), s.SingleLine(true), s.NoShrink(true))
							}
						})
					}
					widget.SmallButton(locales.CommonEdit()).
						Key("fastgui-edit:" + ep.ID).
						Label(locales.HarnesscfgFastGUIEditItem(ep.Name)).
						Disabled(disabled).
						OnClick(viewstate.Action(func() { h.openFastGUIEditor(&ep) }))
				})
			}
			atLimit := len(cs.FastGUIEndpoints) >= sessionproto.MaxFastGUIEndpoints
			addRow := widget.Row{
				Key:      "fastgui-ep-add",
				Title:    locales.HarnesscfgFastGUIAddEndpoint(),
				Arrow:    true,
				Disabled: disabled || atLimit,
			}
			if atLimit {
				addRow.Summary = locales.HarnesscfgFastGUIEndpointLimitReached(sessionproto.MaxFastGUIEndpoints)
			} else if !disabled {
				addRow.OnClick = func() { h.openFastGUIEditor(nil) }
			}
			l.Row(addRow)
		}).Style(s.Width(s.Fill))
	})

	type problemKey struct {
		err    errorKey
		locale string
	}
	ui.DynamicOn(viewstate.Bind(func() problemKey {
		return problemKey{err: errorKeyOf(f.mainProblem), locale: c.Locale()}
	}), func(problemKey) {
		if f.mainProblem != nil {
			problemText(f.mainProblem)
		}
	})
}

func (h *Host) fastGUIMainButtons() {
	f := &h.fastGUI
	disabled := f.busy
	busyLabel := locales.CommonSave()
	if f.mainWorking {
		busyLabel = locales.HarnesscfgPermSaving()
	}
	submitButtons(&f.open, disabled, locales.CommonSave(), busyLabel, h.saveFastGUIMain)
}

func (h *Host) fastGUIEditFields() {
	c := ui.Current()
	f := &h.fastGUI
	e := &f.edit
	disabled := f.busy

	widget.InputField(
		"fastgui-ep-name",
		&e.name,
		locales.HarnesscfgName(),
		locales.HarnesscfgFastGUINamePlaceholder(),
		"",
		1,
	).Disabled(disabled).OnChange(viewstate.Action(h.onFastGUIEditChanged))

	widget.InputField(
		"fastgui-ep-base-url",
		&e.baseURL,
		locales.HarnesscfgThinkingTranslateBaseURL(),
		"https://api.example.com/v1",
		"",
		1,
	).Disabled(disabled).OnChange(viewstate.Action(h.onFastGUIEditChanged))

	keyPlaceholder := locales.HarnesscfgThinkingTranslateAPIKeyOptional()
	if e.hasKeySlot() && !e.clearKey {
		if e.hasKey {
			keyPlaceholder = locales.AccountsRelayKeyKeep()
		} else {
			keyPlaceholder = locales.HarnesscfgFastGUIKeyMissingPlaceholder()
		}
	}
	widget.PasswordField(
		"fastgui-ep-api-key",
		&e.apiKey,
		&e.showKey,
		locales.HarnesscfgThinkingTranslateAPIKey(),
		keyPlaceholder,
		"",
		disabled,
	).OnChange(viewstate.Action(h.onFastGUIEditChanged))

	ui.Show(viewstate.Bind(func() bool {
		return e.hasKeySlot() && e.clearKey && strings.TrimSpace(e.apiKey) == ""
	}), func() {
		widget.Footnote(locales.HarnesscfgFastGUIClearKeyNote())
	})
	ui.Show(viewstate.Bind(func() bool {
		return e.isEdit() && !e.hasKey && e.keyRev > 0 && !e.clearKey && strings.TrimSpace(e.apiKey) == "" &&
			!(e.needsKeyOnOriginChange() && openaiclient.ValidateBaseURL(strings.TrimSpace(e.baseURL)) == nil)
	}), func() {
		widget.Notice(locales.HarnesscfgFastGUIKeyMissingNote(), widget.Caution)
	})
	if e.hasKeySlot() {
		clearLabel := locales.HarnesscfgThinkingTranslateClearKey()
		nextClear := true
		if e.clearKey {
			clearLabel = locales.HarnesscfgThinkingTranslateKeepKey()
			nextClear = false
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			widget.MutedTextButton(clearLabel).Key("fastgui-ep-clear-key").
				Style(s.Margin(0, 0, 0, -widget.TextButtonPadX)).
				Disabled(disabled).
				OnClick(viewstate.Action(func() {
					e.clearKey = nextClear
					if nextClear {
						e.apiKey = ""
					}
					h.onFastGUIEditChanged()
				}))
		})
	}
	ui.Show(viewstate.Bind(func() bool {
		return e.needsKeyOnOriginChange() && openaiclient.ValidateBaseURL(strings.TrimSpace(e.baseURL)) == nil
	}), func() {
		widget.Notice(locales.HarnesscfgThinkingTranslateOriginChangedNote(), widget.Caution)
	})

	widget.InputField(
		"fastgui-ep-model",
		&e.model,
		locales.HarnesscfgThinkingTranslateModel(),
		"vision-model",
		locales.HarnesscfgFastGUIModelNote(),
		1,
	).Disabled(disabled).OnChange(viewstate.Action(h.onFastGUIEditChanged))

	effortOpts := FastGUIEffortOptions()
	effortLabels := make([]string, len(effortOpts))
	selectedEffort := -1
	for i, opt := range effortOpts {
		effortLabels[i] = opt.Label()
		if opt.Value == e.effort {
			selectedEffort = i
		}
	}
	labeled(locales.HarnesscfgAgentEffort(), func() {
		widget.SelectMenuWithValue(
			"fastgui-ep-effort",
			locales.HarnesscfgAgentEffort(),
			FastGUIEffortLabel(e.effort),
			effortLabels,
			selectedEffort,
			disabled,
			func(i int) {
				e.effort = effortOpts[i].Value
				h.onFastGUIEditChanged()
			},
		)
	})

	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		testLabel := locales.HarnesscfgThinkingTranslateTest()
		if e.testing {
			testLabel = locales.HarnesscfgThinkingTranslateTesting()
		}
		widget.SmallButton(testLabel).Key("fastgui-ep-test").Disabled(disabled).OnClick(viewstate.Action(h.runFastGUITest))
		if e.testing {
			widget.Spinner().Style(s.Width(widget.SpinnerXS), s.Height(widget.SpinnerXS))
		}
	})

	type testResultKey struct {
		ok     bool
		err    errorKey
		locale string
	}
	ui.DynamicOn(viewstate.Bind(func() testResultKey {
		ok, err := e.validTestResult()
		return testResultKey{ok: ok, err: errorKeyOf(err), locale: c.Locale()}
	}), func(testResultKey) {
		ok, err := e.validTestResult()
		if ok {
			widget.Notice(locales.HarnesscfgThinkingTranslateTestOK(), widget.Success)
		} else if err != nil {
			widget.Notice(locales.HarnesscfgThinkingTranslateTestFailed(clientlocales.ErrorText(err)), widget.Failure)
		}
	})

	type problemKey struct {
		err    errorKey
		locale string
	}
	ui.DynamicOn(viewstate.Bind(func() problemKey {
		return problemKey{err: errorKeyOf(e.problem), locale: c.Locale()}
	}), func(problemKey) {
		if e.problem != nil {
			problemText(e.problem)
		}
	})
}

func (h *Host) fastGUIEditButtons() {
	f := &h.fastGUI
	e := &f.edit
	disabled := f.busy
	if e.isEdit() {
		widget.DialogButton(locales.CommonDelete(), widget.DangerOutline).
			Key("fastgui-ep-delete").
			Disabled(disabled).
			OnClick(viewstate.Action(h.requestDeleteFastGUIEndpoint))
		ui.Spacer()
	}
	widget.DialogButton(locales.CommonCancel(), widget.Plain).
		Key("fastgui-ep-cancel").
		Disabled(disabled).
		OnClick(viewstate.Action(h.closeFastGUIEditor))
	saveLabel := locales.CommonSave()
	if e.saving {
		saveLabel = locales.HarnesscfgPermSaving()
	}
	widget.DialogButton(saveLabel, widget.Recommend).
		Key("fastgui-ep-save").
		Disabled(disabled).
		OnClick(viewstate.Action(h.saveFastGUIEndpoint))
}

func (h *Host) fastGUIDeleteDialog() {
	c := ui.Current()
	f := &h.fastGUI
	type key struct {
		open   bool
		name   string
		active bool
		locale string
	}
	ui.DynamicOn(viewstate.Bind(func() key {
		if !f.open || !f.askDelete || f.view != fastGUIViewEdit || !f.edit.isEdit() {
			return key{}
		}
		cs, _ := h.currentCoreSettings()
		name := strings.TrimSpace(f.edit.name)
		if name == "" {
			if ep, ok := findFastGUIEndpoint(cs.FastGUIEndpoints, f.edit.endpointID); ok {
				name = ep.Name
			}
		}
		return key{
			open:   true,
			name:   name,
			active: cs.FastGUIActiveID != "" && cs.FastGUIActiveID == f.edit.endpointID,
			locale: c.Locale(),
		}
	}), func(k key) {
		if !k.open {
			return
		}
		msg := locales.HarnesscfgFastGUIDeleteMessage()
		if k.active {
			msg = locales.HarnesscfgFastGUIDeleteActiveMessage()
		}
		dismiss := func() {
			f.askDelete = false
			f.syncBusy()
		}
		widget.AlertWithDismiss(&f.askDelete, locales.HarnesscfgFastGUIDeleteTitle(k.name), msg, dismiss,
			widget.Action{Label: locales.CommonCancel(), Run: dismiss},
			widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: h.confirmDeleteFastGUIEndpoint},
		)
	})
}
