package harnesscfg

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// AccountEntry 描述工具页第一组（「账号与程序」）顶部的账号与额度入口；字段均为可比较值，便于局部重绘。
type AccountEntry struct {
	Quota    string
	Summary  string
	Disabled bool
}

// Sections 是工具页上的 4 组设置：账号与程序、新对话默认设置、上下文与压缩（支持对应能力时才显示）、工具配置。
func (p *Page) Sections(accounts func() AccountEntry, openAccount func()) {
	h := p.descriptor()
	ui.Dynamic(func() {
		info := h.Get()
		p.retainedAccountAndCLI(accounts, openAccount)
		p.retainedDefaults()
		if hasContextSection(info) {
			p.retainedContext()
		}
		p.configGroup(info)
	})
	p.noticeDialog()
}

func (p *Page) retainedAccountAndCLI(accounts func() AccountEntry, openAccount func()) {
	type accountCLIState struct {
		account          AccountEntry
		cliVersion, note string
		action           cliAction
		loaded           bool
	}
	ui.DynamicOn(viewstate.Bind(func() accountCLIState {
		var acc AccountEntry
		if accounts != nil {
			acc = accounts()
		}
		return accountCLIState{
			account:    acc,
			cliVersion: p.cli.version,
			note:       clientlocales.Now(p.cli.note),
			action:     p.cli.action,
			loaded:     p.cli.loaded,
		}
	}), func(s accountCLIState) {
		p.accountAndCLISection(accounts != nil, s.account, openAccount)
	})
}

func (p *Page) retainedDefaults() {
	type defaultsState struct {
		data          *coreapi.Defaults
		models        uint64
		err           errorKey
		working       bool
		modelsPending bool
	}
	ui.DynamicOn(viewstate.Bind(func() defaultsState {
		return defaultsState{p.defaults, p.modelsGen, errorKeyOf(p.defaultsErr), p.working, p.modelsPending}
	}), func(defaultsState) { p.defaultsSection() })
}

func hasContextSection(h sessionproto.HarnessInfo) bool {
	return h.Caps.ContextWindow || h.Caps.AutoCompactLimit
}

func (p *Page) retainedContext() {
	type contextState struct {
		defaults *coreapi.Defaults
		working  bool
	}
	ui.DynamicOn(viewstate.Bind(func() contextState {
		return contextState{
			defaults: p.defaults,
			working:  p.working,
		}
	}), func(contextState) { p.contextSection() })
}

func (p *Page) configGroup(h sessionproto.HarnessInfo) {
	widget.Group(locales.HarnesscfgConfigTitle(h.Names.Title), locales.HarnesscfgConfigFooter(h.Names.Title, h.Files.ConfigDir, h.Names.Command), func(l *widget.List) {
		for _, e := range []struct {
			key, label string
			v          view
			open       func()
		}{
			{"rules", locales.HarnesscfgRules(), viewRules, p.openRules},
			{"skills", "Skills", viewSkills, p.openSkills},
			{"mcp", locales.HarnesscfgMcpServers(), viewMcp, func() { p.initMcp(p.opts.Cwd) }},
			{"agents", locales.HarnesscfgSubagents(), viewAgents, p.openAgents},
		} {
			entry(l, e.key, e.label, "", "", true, func() {
				p.push(e.v)
				e.open()
			})
		}
		if h.Caps.PermissionRules {
			entry(l, "permissions", locales.HarnesscfgPermissions(), "", "", true, func() { p.OpenPermissions(p.opts.Cwd) })
		}
		pages := p.extraPages()
		for _, name := range h.Caps.Pages {
			e, ok := pages[name]
			if !ok { // 比本版新的核心多下发的配置页，这一版画不了
				continue
			}
			entry(l, e.key, e.label(), "", "", true, func() {
				p.push(e.v)
				e.open()
			})
		}
	})
}

type extraPage struct {
	key   string
	label func() string
	v     view
	open  func()
}

func (p *Page) extraPages() map[string]extraPage {
	return map[string]extraPage{
		sessionproto.PageAgySettings: {"agy-settings", locales.HarnesscfgAgySettings, viewAgySettings, p.openAgySettings},
		sessionproto.PagePlugins:     {"plugins", locales.HarnesscfgPlugins, viewPlugins, p.openPlugins},
		sessionproto.PageHooks:       {"hooks", locales.HarnesscfgHooks, viewHooks, p.openHooks},
		sessionproto.PageAgySidecars: {"sidecars", locales.HarnesscfgAgySidecars, viewSidecars, p.openSidecars},
	}
}

func (p *Page) setDefaults(change func(ctx context.Context) (coreapi.Defaults, error)) {
	if p.working || p.defaults == nil {
		return
	}
	p.working = true
	same := p.defaultsSlot.Pin()
	p.async(func(ctx context.Context) func() {
		d, err := change(ctx)
		return func() {
			p.working = false
			if !same() {
				return
			}
			if err != nil {
				p.failed(locales.HarnesscfgChangeFailed, err)
				return
			}
			prevModel := ""
			if p.defaults != nil {
				prevModel = p.defaults.Model
			}
			p.defaults = &d
			if p.opts.OnDefaults != nil {
				p.opts.OnDefaults(d, prevModel != "" && d.Model == "")
			}
		}
	})
}

func (p *Page) defaultsPendingRow(l *widget.List, title string) {
	pendingRow(l, locales.HarnesscfgNotRead(title), p.defaultsErr, p.RefreshDefaults)
}

func (p *Page) defaultsSection() {
	d := p.defaults
	h := p.harness()
	speeds := chat.DefaultSpeedChoices(p.models)
	footer := defaultsFooter(h, len(speeds) > 0)
	if p.modelsPending {
		footer = locales.HarnesscfgModelsPending() + "\n\n" + footer
	}
	widget.Group(locales.HarnesscfgDefaultsTitle(), footer, func(l *widget.List) {
		if d == nil {
			p.defaultsPendingRow(l, h.Names.Title)
			return
		}
		disabled := p.working
		item(l, locales.HarnesscfgDefaultModel(), "", func() { p.modelChoice(*d, disabled || p.modelSource == ModelSourceUnknown) })
		if h.Caps.Effort == sessionproto.EffortPerModel {
			p.modelEffortRow(l, *d, disabled)
		}
		if len(speeds) > 0 {
			p.speedRow(l, *d, speeds, disabled)
		}
		p.permissionModeRow(l, *d, disabled)
		if h.Caps.ToolPermission {
			p.toolPermissionRow(l, *d, disabled)
		}
	})
}

func defaultsFooter(h sessionproto.HarnessInfo, speed bool) string {
	effort, permissions := "", ""
	if h.Caps.Effort == sessionproto.EffortPerModel {
		effort = locales.HarnesscfgDefaultsEffortPerModel()
		if speed {
			effort = locales.HarnesscfgDefaultsEffortSpeedPerModel()
		}
	}
	if len(h.PermissionFields) > 0 {
		permissions = locales.HarnesscfgDefaultsPermissions()
	}
	return strings.TrimSpace(locales.HarnesscfgDefaultsFooter(h.Names.Title, effort, permissions))
}

func (p *Page) modelEffortRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	ec := p.effortConfig(d)
	if len(ec.InlineLevels) == 0 {
		return
	}
	followLabel := ""
	if ec.InlineClearable {
		followLabel = locales.HarnesscfgEffortFollow(p.harness().Names.Title)
	}
	effortChoiceRow(l, "default-effort", locales.HarnesscfgDefaultEffort(), ec.InlineLevels, ec.InlineValue, followLabel, disabled, func(level string) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
			return p.opts.Core.SetDefaultEffort(ctx, "", level)
		})
	})
}

// effortChoiceRow 渲染按模型允许档位过滤的思考强度下拉行，供默认思考强度与双模型编排共用；followLabel 非空时首项支持清回默认；已配置值超出允许档位时追加展示以免空白。
func effortChoiceRow(l *widget.List, key, title string, allowed []string, current, followLabel string, disabled bool, onPick func(string)) {
	var values, labels []string
	selected := -1
	if followLabel != "" {
		values = append(values, "")
		labels = append(labels, followLabel)
		if current == "" {
			selected = 0
		}
	}
	for _, lv := range EffortLevels {
		if !slices.Contains(allowed, lv.Value) {
			continue
		}
		if lv.Value == current {
			selected = len(values)
		}
		values = append(values, lv.Value)
		labels = append(labels, lv.Label())
	}
	if current != "" && selected < 0 {
		values = append(values, current)
		labels = append(labels, EffortLabel(current))
		selected = len(values) - 1
	}
	if len(values) == 0 {
		return
	}

	l.SelectRow(key, widget.Row{Title: title}, labels, selected, disabled, func(i int) { onPick(values[i]) })
}

// modelChoice 是默认模型的下拉（同手机版的 DefaultModelPreference）：第一项是不设（工具内置默认，default 也算不设），
// 接着是各系列最新的；旧版本收在最后一项「更多模型」的二级菜单里，选中的是旧版本时写在那一项右边。设着的不在清单里（别处
// 设的、下线的）时也列在上层。
func (p *Page) modelChoice(d coreapi.Defaults, disabled bool) {
	current := d.Model
	if current == "default" {
		current = ""
	}
	var top, older []Model
	for _, m := range p.models {
		if m.Older {
			older = append(older, m)
		} else {
			top = append(top, m)
		}
	}
	all := append(slices.Clone(top), older...)
	if current != "" && !slices.ContainsFunc(all, func(m Model) bool { return m.Value == current }) {
		unknown := Model{Value: current, Label: chat.ReadableModel(current)}
		top, all = append(top, unknown), append(all, unknown)
	}
	defaultLabel := locales.HarnesscfgModelBuiltin(p.harness().Names.Title)
	if p.modelSource != ModelSourceHarness {
		defaultLabel = locales.ComposerDefault()
	}
	shown, olderHint := defaultLabel, ""
	for _, m := range all {
		if m.Value == current {
			shown = m.Label
			if m.Older {
				olderHint = m.Label
			}
		}
	}
	set := func(value string) {
		if !disabled {
			p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) { return p.opts.Core.SetDefaultModel(ctx, value) })
		}
	}
	choices := func(m *widget.Menu, list []Model) {
		for _, mo := range list {
			m.Choice(mo.Label, mo.Value == current).OnClick(viewstate.Action(func() {
				if mo.Value != current {
					set(mo.Value)
				}
			}))
		}
	}
	widget.MenuButton(func(t ui.Element) {
		t.Disabled(disabled)
		widget.Dropdown(t, shown)
		t.Label(locales.HarnesscfgDefaultModel())
	}, func(m *widget.Menu) {
		m.Choice(defaultLabel, current == "").OnClick(viewstate.Action(func() {
			if current != "" {
				set("")
			}
		}))
		renderDeviceTopModels(m, top, current, choices, set)
		if len(older) > 0 {
			m.Sub(locales.CommonMoreModels(), olderHint, func(m *widget.Menu) { choices(m, older) })
		}
	}).Key("default-model")
}

func renderDeviceTopModels(m *widget.Menu, top []Model, current string, choices func(*widget.Menu, []Model), set func(string)) {
	sub, flat := chat.SplitOrchestrators(top, func(mo Model) string { return mo.Value })
	if len(sub) > 0 {
		hint := ""
		for _, mo := range sub {
			if mo.Value == current {
				hint = chat.OrchestratorPresetLabel(mo.Label, mo.Value)
			}
		}
		m.Sub(locales.HarnesscfgModelOrchestrator(), hint, func(sm *widget.Menu) {
			for _, mo := range sub {
				sm.Choice(chat.OrchestratorPresetLabel(mo.Label, mo.Value), mo.Value == current).OnClick(viewstate.Action(func() {
					if mo.Value != current {
						set(mo.Value)
					}
				}))
			}
		})
	}
	choices(m, flat)
}

// speedRow 是 Codex 的默认速度（config.toml 的 service_tier），speeds 是各模型能用的速度档。
func (p *Page) speedRow(l *widget.List, d coreapi.Defaults, speeds []chat.MenuChoice, disabled bool) {
	values, labels := make([]string, len(speeds)), make([]string, len(speeds))
	for i, s := range speeds {
		values[i], labels[i] = s.Value, s.Name
	}
	current := cmp.Or(d.Speed, sessionproto.SpeedStandard)
	if !slices.Contains(values, current) {
		values, labels = append(values, current), append(labels, chat.SpeedName(current))
	}
	valueChoice(l, "default-speed", locales.HarnesscfgDefaultSpeed(), values, labels, current, disabled, func(v string) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) { return p.opts.Core.SetDefaultSpeed(ctx, v) })
	})
}

// permissionModeRow 是默认权限模式，几种照中枢给的（按工具描述），没写时是描述里的 default_mode；另有「默认工具放行」的工具
// （caps.tool_permission）这一行只叫「默认模式」。
func (p *Page) permissionModeRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	h := p.harness()
	if len(h.PermissionFields) > 0 {
		p.permissionFieldRows(l, h.In(i18n.Locale()).PermissionFields, d, disabled)
		return
	}
	title, unset := locales.HarnesscfgDefaultMode(), h.DefaultMode
	if h.Caps.ToolPermission {
		title = locales.HarnesscfgDefaultModeShort()
	}
	values, labels := optionChoices(h.PermissionModeOptions, "")
	valueChoice(l, "default-mode", title, values, labels, cmp.Or(d.PermissionMode, unset), disabled, func(mode string) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
			return p.opts.Core.SetDefaultPermissionMode(ctx, mode)
		})
	})
}

// permissionFieldRows 是工具逐项选的权限设置（Codex 的审批策略、审批方、沙箱），代替默认权限模式那一行。
func (p *Page) permissionFieldRows(l *widget.List, fields []sessionproto.HarnessField, d coreapi.Defaults, disabled bool) {
	for _, f := range fields {
		values, labels := optionChoices(f.Options, "")
		current := d.PermissionFields[f.Key]
		if f.Custom != nil && current == f.Custom.Value {
			current = f.Custom.Label
		}
		valueChoice(l, "permission-"+f.Key, f.Label, values, labels, current, disabled, func(v string) {
			p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
				return p.opts.Core.SetPermissionField(ctx, f.Key, v)
			})
		})
	}
}

func optionChoices(opts []sessionproto.HarnessOption, defaultLabel string) (values, labels []string) {
	loc := i18n.Locale()
	extra := 0
	if defaultLabel != "" {
		extra = 1
	}
	values = make([]string, 0, len(opts)+extra)
	labels = make([]string, 0, len(opts)+extra)
	if defaultLabel != "" {
		values = append(values, "")
		labels = append(labels, defaultLabel)
	}
	for _, o := range opts {
		values = append(values, o.Value)
		labels = append(labels, o.In(loc).Label)
	}
	return values, labels
}

// toolPermissionRow 是 Antigravity 的「默认工具放行」，紧挨着「默认模式」：没写时取首项；改它不动模式。
func (p *Page) toolPermissionRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	values, labels := optionChoices(p.harness().ToolPermissionOptions, "")
	fallback := ""
	if len(values) > 0 {
		fallback = values[0]
	}
	valueChoice(l, "default-tool-perm", locales.HarnesscfgDefaultToolPerm(), values, labels, cmp.Or(d.ToolPermission, fallback), disabled,
		func(v string) {
			p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
				return p.opts.Core.SetDefaultToolPermission(ctx, v)
			})
		})
}

func valueChoice(l *widget.List, key, title string, values, labels []string, current string, disabled bool, set func(string)) {
	selected := slices.Index(values, current)
	if selected < 0 {
		labels = append(slices.Clip(labels), current)
		selected = len(labels) - 1
	}
	l.SelectRow(key, widget.Row{Title: title}, labels, selected, disabled, func(i int) {
		if i < len(values) {
			set(values[i])
		}
	})
}

func (p *Page) compactWindowRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	title := locales.HarnesscfgContextWindow()
	current := d.CompactWindow
	values := slices.DeleteFunc(slices.Clone(cfg.CompactWindows), func(n int64) bool { return n < d.CompactWindowMin })
	if current > 0 && !slices.Contains(values, current) {
		values = append(values, current)
	}
	labels := []string{locales.HarnesscfgContextWindowModel()}
	selected := 0
	for i, v := range values {
		labels = append(labels, usage.FormatTokens(v))
		if v == current {
			selected = i + 1
		}
	}
	l.SelectRow("context-window", widget.Row{Title: title}, labels, selected, disabled, func(i int) {
		var tokens int64
		if i > 0 {
			tokens = values[i-1]
		}
		if tokens != 0 && tokens < d.CompactWindowMin {
			return
		}
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) { return p.opts.Core.SetCompactWindow(ctx, tokens) })
	})
}

func (p *Page) autoCompactLimitRows(l *widget.List, d coreapi.Defaults, disabled bool) {
	title := locales.HarnesscfgAutoCompactLimit()
	labels := []string{locales.HarnesscfgAutoCompactLimitDefault()}
	selected := 0
	for i, opt := range d.AutoCompactChoices {
		labels = append(labels, locales.HarnesscfgAutoCompactChoice(opt.Percent, usage.FormatTokens(opt.Tokens)))
		if opt.Percent == d.AutoCompactPercent {
			selected = i + 1
		}
	}
	// 外部写入的固定阈值只展示原值，即便它恰好与某一档相等。
	if selected == 0 && d.AutoCompactTokenLimit > 0 {
		selected = len(labels)
		labels = append(labels, usage.FormatTokens(d.AutoCompactTokenLimit))
	}
	summary := ""
	if len(d.AutoCompactChoices) == 0 {
		summary = locales.HarnesscfgAutoCompactNeedsWindow()
	}
	l.SelectRow("auto-compact-limit", widget.Row{Title: title, Summary: summary}, labels, selected, disabled || len(labels) == 1, func(i int) {
		if i > len(d.AutoCompactChoices) {
			return
		}
		percent := 0
		if i > 0 {
			percent = d.AutoCompactChoices[i-1].Percent
		}
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
			return p.opts.Core.SetAutoCompactLimit(ctx, percent)
		})
	})

	scopes := p.harness().AutoCompactLimitScopes
	if len(scopes) > 0 || d.AutoCompactTokenLimitScope != "" {
		scopeValues, scopeLabels := optionChoices(scopes, locales.HarnesscfgAutoCompactScopeDefault())
		valueChoice(l, "auto-compact-scope", locales.HarnesscfgAutoCompactScope(), scopeValues, scopeLabels, d.AutoCompactTokenLimitScope, disabled, func(scope string) {
			p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
				return p.opts.Core.SetAutoCompactScope(ctx, scope)
			})
		})
	}
}

// accountAndCLISection 是「账号与程序」：账号与额度入口（传入时显示）以及 CLI 的版本与安装/更新操作。
func (p *Page) accountAndCLISection(hasAccount bool, acc AccountEntry, openAccount func()) {
	h := p.harness()
	widget.Group(locales.HarnesscfgAccountAndCLI(), locales.HarnesscfgCliFooter(h.Names.Command), func(l *widget.List) {
		if hasAccount {
			row := widget.Row{
				Key:      "accounts",
				Title:    locales.SettingsAccounts(),
				Summary:  acc.Summary,
				Value:    acc.Quota,
				Arrow:    true,
				Disabled: acc.Disabled,
			}
			if !acc.Disabled && openAccount != nil {
				row.OnClick = openAccount
			}
			l.Row(row)
		}
		p.cliRow(l)
	})
}

// contextSection 是「上下文与压缩」：仅在工具具备 ContextWindow / AutoCompactLimit 任一能力时渲染。
func (p *Page) contextSection() {
	h := p.harness()
	d := p.defaults
	widget.Group(locales.HarnesscfgContextTitle(), contextFooter(h), func(l *widget.List) {
		if d == nil {
			l.Message(locales.HarnesscfgNotRead(h.Names.Title))
			return
		}
		if h.Caps.ContextWindow {
			p.compactWindowRow(l, *d, p.working)
		}
		if h.Caps.AutoCompactLimit {
			p.autoCompactLimitRows(l, *d, p.working)
		}
	})
}

func contextFooter(h sessionproto.HarnessInfo) string {
	context := ""
	if h.Caps.ContextWindow {
		context = locales.HarnesscfgDefaultsContextWindow()
	}
	return strings.TrimSpace(locales.HarnesscfgContextFooter(context, ""))
}
