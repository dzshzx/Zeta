package claudecfg

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// Sections 是设备页上的三组：新对话默认、CLI 运行与版本更新、配置的入口。
func (p *Page) Sections(c *ui.Context) {
	h := p.harness()
	p.defaultsSection(c)
	p.runSection(c)
	widget.Group(c, locales.ClaudecfgConfigTitle(h.Names.Title), locales.ClaudecfgConfigFooter(h.Names.Title, h.Files.ConfigDir, h.Names.Command), func(l *widget.List) {
		for _, e := range []struct {
			key, label string
			v          view
			open       func()
		}{
			{"memory", memoryTitle(h), viewMemory, p.openMemory},
			{"skills", "Skills", viewSkills, p.openSkills},
			{"mcp", locales.ClaudecfgMcpServers(), viewMcp, p.openMcp},
			{"agents", locales.ClaudecfgSubagents(), viewAgents, p.openAgents},
		} {
			entry(l, e.key, e.label, "", "", true, func() {
				p.push(e.v)
				e.open()
			})
		}
		if h.Caps.PermissionRules {
			entry(l, "permissions", locales.ClaudecfgPermissions(), "", "", true, func() { p.OpenPermissions(p.opts.Cwd) })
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
	p.noticeDialog(c)
}

// extraPage 是工具描述的 caps.pages 里的一页：配置入口里的一行和点进去的子页。
type extraPage struct {
	key   string
	label func() string
	v     view
	open  func()
}

// extraPages 是这一版画得了的另有的配置页，按工具描述里的名字（sessionproto.Page*）查。
func (p *Page) extraPages() map[string]extraPage {
	return map[string]extraPage{
		sessionproto.PageAgySettings: {"agy-settings", locales.ClaudecfgAgySettings, viewAgySettings, p.openAgySettings},
		sessionproto.PageAgyPlugins:  {"plugins", locales.ClaudecfgAgyPlugins, viewPlugins, p.openPlugins},
		sessionproto.PageAgyHooks:    {"hooks", locales.ClaudecfgAgyHooks, viewHooks, p.openHooks},
		sessionproto.PageAgySidecars: {"sidecars", fixed("Sidecars"), viewSidecars, p.openSidecars},
	}
}

// setDefaults 在后台改一项默认值，写成了换上新的，没写成说一声。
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
				p.failed(locales.ClaudecfgChangeFailed(), err)
				return
			}
			p.defaults = &d
			if p.opts.OnDefaultModel != nil {
				p.opts.OnDefaultModel(d.Model)
			}
		}
	})
}

func (p *Page) defaultsPendingRow(l *widget.List, title string) {
	pendingRow(l, locales.ClaudecfgNotRead(title), p.defaultsErr, p.RefreshDefaults)
}

func (p *Page) defaultsSection(c *ui.Context) {
	d := p.defaults
	h := p.harness()
	footer := defaultsFooter(h)
	if p.modelsPending {
		footer = locales.ClaudecfgModelsPending() + "\n\n" + footer
	}
	widget.Group(c, locales.ClaudecfgDefaultsTitle(), footer, func(l *widget.List) {
		if d == nil {
			p.defaultsPendingRow(l, h.Names.Title)
			return
		}
		disabled := p.working
		item(l, locales.ClaudecfgDefaultModel(), "", func() { p.modelChoice(c, *d, disabled || p.modelSource == ModelSourceUnknown) })
		switch h.Caps.Effort {
		case sessionproto.EffortPerModel:
			p.modelEffortRow(l, *d, disabled)
		case sessionproto.EffortFixed:
			entry(l, "default-effort", locales.ClaudecfgDefaultEffort(), effortSummary(*d, h.Names.Title), "", true, func() { p.push(viewEffort) })
		}
		if h.HasOrthogonalPermissions() {
			p.approvalPolicyRow(l, *d, disabled)
			p.sandboxModeRow(l, *d, disabled)
		} else {
			p.permissionModeRow(l, *d, disabled)
		}
		if h.Caps.ToolPermission {
			p.toolPermissionRow(l, *d, disabled)
		}
		if h.Caps.ContextWindow {
			p.compactWindowRow(l, *d, disabled)
		}
		if h.Caps.AutoCompactLimit {
			p.autoCompactLimitRows(l, *d, disabled)
		}
	})
}

// defaultsFooter 是「新对话默认」的说明：思考强度怎么存照工具描述的分档方式，能设上下文窗口时再说它和自动压缩的关系。
func defaultsFooter(h sessionproto.HarnessInfo) string {
	effort, context := "", ""
	switch h.Caps.Effort {
	case sessionproto.EffortFixed:
		effort = locales.ClaudecfgDefaultsEffortFixed()
	case sessionproto.EffortPerModel:
		effort = locales.ClaudecfgDefaultsEffortPerModel()
	}
	if h.Caps.ContextWindow {
		context = locales.ClaudecfgDefaultsContextWindow()
	}
	return strings.TrimSpace(locales.ClaudecfgDefaultsFooter(h.Names.Title, effort, context))
}

// modelEffortRow 是思考强度按模型分档（工具描述的 per_model）时的默认思考强度：默认模型支持调节时显示内联下拉（只列该模型实际支持的档位）。
func (p *Page) modelEffortRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	if p.modelSource != ModelSourceHarness || d.Model == "" || d.Model == "default" {
		return
	}
	idx := slices.IndexFunc(p.models, func(m Model) bool {
		return m.Value == d.Model || (m.ID != "" && m.ID == d.Model)
	})
	if idx < 0 || len(p.models[idx].EffortLevels) == 0 {
		return
	}
	effortChoiceRow(l, "default-effort", locales.ClaudecfgDefaultEffort(), p.models[idx].EffortLevels, d.Effort, disabled, func(level string) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
			return p.opts.Core.SetDefaultEffort(ctx, "", level)
		})
	})
}

// effortChoiceRow 渲染按模型允许档位过滤的思考强度下拉行，供默认思考强度与双模型编排共用；已配置值超出允许档位时追加展示以免空白。
func effortChoiceRow(l *widget.List, key, title string, allowed []string, current string, disabled bool, onPick func(string)) {
	var values, labels []string
	selected := -1
	for _, lv := range effortLevels {
		if !slices.Contains(allowed, lv.value) {
			continue
		}
		if lv.value == current {
			selected = len(values)
		}
		values = append(values, lv.value)
		labels = append(labels, lv.label())
	}
	if current != "" && selected < 0 {
		values = append(values, current)
		labels = append(labels, effortLabel(current))
		selected = len(values) - 1
	}
	if len(values) == 0 {
		return
	}
	c := l.Context()
	item(l, title, "", func() {
		choice(c, key, title, labels, selected, disabled, func(i int) { onPick(values[i]) })
	})
}

// modelChoice 是默认模型的下拉（同手机版的 DefaultModelPreference）：第一项是不设（Claude Code 内置的默认，default 也算不设），
// 接着是各系列最新的；旧版本收在最后一项「更多模型」的二级菜单里，选中的是旧版本时写在那一项右边。设着的不在清单里（别处
// 设的、下线的）时也列在上层。
func (p *Page) modelChoice(c *ui.Context, d coreapi.Defaults, disabled bool) {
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
	defaultLabel := locales.ClaudecfgModelBuiltin(p.harness().Names.Title)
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
			if m.Choice(mo.Label, mo.Value == current) && mo.Value != current {
				set(mo.Value)
			}
		}
	}
	widget.MenuButton(c.Key("default-model"), func(t ui.Element) {
		t.Disabled(disabled)
		widget.Dropdown(c, t, shown)
		t.Label(locales.ClaudecfgDefaultModel())
	}, func(m *widget.Menu) {
		if m.Choice(defaultLabel, current == "") && current != "" {
			set("")
		}
		renderDeviceTopModels(m, top, current, choices, set)
		if len(older) > 0 {
			m.Sub(locales.CommonMoreModels(), olderHint, func(m *widget.Menu) { choices(m, older) })
		}
	})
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
		m.Sub("Orchestrator", hint, func(sm *widget.Menu) {
			for _, mo := range sub {
				if sm.Choice(chat.OrchestratorPresetLabel(mo.Label, mo.Value), mo.Value == current) && mo.Value != current {
					set(mo.Value)
				}
			}
		})
	}
	choices(m, flat)
}

// permissionModeRow 是默认权限模式，几种照中枢给的（按工具描述），没写时是描述里的 default_mode；另有「默认工具放行」的工具
// （caps.tool_permission）这一行只叫「默认模式」。
func (p *Page) permissionModeRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	h := p.harness()
	modes := chat.PermissionModesForInfo(h)
	title, unset := locales.ClaudecfgDefaultMode(), h.DefaultMode
	if h.Caps.ToolPermission {
		title = locales.ClaudecfgDefaultModeShort()
	}
	values := make([]string, len(modes))
	labels := make([]string, len(modes))
	for i, m := range modes {
		values[i], labels[i] = m.Value, m.Label()
	}
	valueChoice(l, "default-mode", title, values, labels, cmp.Or(d.PermissionMode, unset), disabled, func(mode string) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
			return p.opts.Core.SetDefaultPermissionMode(ctx, mode)
		})
	})
}

func (p *Page) approvalPolicyRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	p.orthogonalChoiceRow(l, "default-approval-policy", locales.ClaudecfgApprovalPolicy(), p.harness().ApprovalPolicies, d.ApprovalPolicy, disabled,
		func(ctx context.Context, v string) (coreapi.Defaults, error) {
			return p.opts.Core.SetDefaultApprovalPolicy(ctx, v)
		})
}

func (p *Page) sandboxModeRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	p.orthogonalChoiceRow(l, "default-sandbox-mode", locales.ClaudecfgSandboxMode(), p.harness().SandboxModes, d.SandboxMode, disabled,
		func(ctx context.Context, v string) (coreapi.Defaults, error) {
			return p.opts.Core.SetDefaultSandboxMode(ctx, v)
		})
}

// optionChoices 把结构化选项列表按当前界面语言拆成 values/labels；defaultLabel 非空时在首项插入空值默认项。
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

func (p *Page) orthogonalChoiceRow(l *widget.List, key, title string, opts []sessionproto.HarnessOption, current string, disabled bool, set func(context.Context, string) (coreapi.Defaults, error)) {
	values, labels := optionChoices(opts, locales.ClaudecfgModelBuiltin(p.harness().Names.Title))
	valueChoice(l, key, title, values, labels, current, disabled, func(v string) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) { return set(ctx, v) })
	})
}

// toolPermissionRow 是 Antigravity 的「默认工具放行」，紧挨着「默认模式」：没写时取首项；改它不动模式。
func (p *Page) toolPermissionRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	values, labels := optionChoices(p.harness().ResolvedToolPermissionOptions(), "")
	fallback := ""
	if len(values) > 0 {
		fallback = values[0]
	}
	valueChoice(l, "default-tool-perm", locales.ClaudecfgDefaultToolPerm(), values, labels, cmp.Or(d.ToolPermission, fallback), disabled,
		func(v string) {
			p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
				return p.opts.Core.SetDefaultToolPermission(ctx, v)
			})
		})
}

// valueChoice 是一行下拉：values 各项叫 labels 里同位置的名字，current 不在其中时原样列在最后（选它不改）。
func valueChoice(l *widget.List, key, title string, values, labels []string, current string, disabled bool, set func(string)) {
	c := l.Context()
	selected := slices.Index(values, current)
	if selected < 0 {
		labels = append(slices.Clip(labels), current)
		selected = len(labels) - 1
	}
	item(l, title, "", func() {
		choice(c, key, title, labels, selected, disabled, func(i int) {
			if i < len(values) {
				set(values[i])
			}
		})
	})
}

func (p *Page) tokenChoiceRow(l *widget.List, key, title, defaultLabel string, presets []int64, current int64, disabled bool, apply func(int64)) {
	c := l.Context()
	values := slices.Clone(presets)
	if current > 0 && !slices.Contains(values, current) {
		values = append(values, current)
	}
	labels := []string{defaultLabel}
	selected := 0
	for i, v := range values {
		labels = append(labels, formatTokens(v))
		if v == current {
			selected = i + 1
		}
	}
	item(l, title, "", func() {
		choice(c, key, title, labels, selected, disabled, func(i int) {
			var tokens int64
			if i > 0 {
				tokens = values[i-1]
			}
			apply(tokens)
		})
	})
}

func (p *Page) compactWindowRow(l *widget.List, d coreapi.Defaults, disabled bool) {
	p.tokenChoiceRow(l, "context-window", locales.ClaudecfgContextWindow(), locales.ClaudecfgContextWindowModel(), compactWindows, d.CompactWindow, disabled, func(tokens int64) {
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) { return p.opts.Core.SetCompactWindow(ctx, tokens) })
	})
}

func (p *Page) autoCompactLimitRows(l *widget.List, d coreapi.Defaults, disabled bool) {
	p.tokenChoiceRow(l, "auto-compact-limit", locales.ClaudecfgAutoCompactLimit(), locales.ClaudecfgAutoCompactLimitDefault(), autoCompactLimits, d.AutoCompactTokenLimit, disabled, func(tokens int64) {
		scope := d.AutoCompactTokenLimitScope
		if tokens == 0 {
			scope = ""
		}
		p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
			return p.opts.Core.SetAutoCompactLimit(ctx, tokens, scope)
		})
	})

	scopes := p.harness().AutoCompactLimitScopes
	if len(scopes) > 0 || d.AutoCompactTokenLimitScope != "" {
		scopeValues, scopeLabels := optionChoices(scopes, locales.ClaudecfgAutoCompactScopeDefault())
		valueChoice(l, "auto-compact-scope", locales.ClaudecfgAutoCompactScope(), scopeValues, scopeLabels, d.AutoCompactTokenLimitScope, disabled, func(scope string) {
			p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
				return p.opts.Core.SetAutoCompactLimit(ctx, d.AutoCompactTokenLimit, scope)
			})
		})
	}
}

// effortSummary：「Opus 5.5 超高，其他模型 高」；都没设时说由工具 name 定。
func effortSummary(d coreapi.Defaults, name string) string {
	var parts []string
	for _, e := range d.Efforts {
		parts = append(parts, locales.ClaudecfgEffortModelLevel(chat.ReadableModel(e.Model), effortLabel(e.Level)))
	}
	switch {
	case len(parts) == 0 && d.Effort == "":
		return locales.ClaudecfgEffortUnset(name)
	case len(parts) == 0:
		return effortLabel(d.Effort)
	case d.Effort != "":
		parts = append(parts, locales.ClaudecfgEffortModelLevel(locales.ClaudecfgEffortOtherModels(), effortLabel(d.Effort)))
	}
	return strings.Join(parts, locales.ClaudecfgCommaSeparator())
}

// runSection 是运行与版本：工具描述里有自动压缩的给自动压缩、压缩时机，有自动标题的给自动标题（这几项存在这台电脑上，每台设备各设各的），
// 再是闲置超时（存在那台主机上）和 CLI 的版本。
func (p *Page) runSection(c *ui.Context) {
	dev := p.opts.Device
	h := p.harness()
	widget.Group(c, h.Names.Title, locales.ClaudecfgClaudeFooter(h.Names.Command), func(l *widget.List) {
		if h.Caps.AutoCompact {
			p.compactRows(c, l, dev)
		}
		if h.Caps.AutoTitle {
			title := dev.AutoTitle()
			if l.SwitchRow("auto-title", locales.ClaudecfgAutoTitle(), locales.ClaudecfgAutoTitleSummary(h.Names.Title), &title, false) {
				p.saveDevice(dev.SetAutoTitle(title))
			}
		}
		p.idleRow(l)
		p.claudeRow(l)
	})
}

// compactRows 是自动压缩的开关和压缩时机。开关先在后台写远端 settings.json，成了再回到界面线程写本机这一项：
// 本机的自动压缩、压缩时机、自动标题存在同一串里、整串读改写，只在界面线程上写才不会互相盖掉。
func (p *Page) compactRows(c *ui.Context, l *widget.List, dev cfg.Device) {
	on := dev.AutoCompact()
	if l.SwitchRow("auto-compact", locales.ClaudecfgAutoCompact(), "", &on, p.compactWorking) {
		nextOn := on
		p.compactWorking = true
		p.async(func(ctx context.Context) func() {
			var err error
			if p.opts.Core != nil {
				_, err = p.opts.Core.SetAutoCompactEnabled(ctx, nextOn)
			}
			return func() {
				p.compactWorking = false
				if err != nil {
					p.failed(locales.ClaudecfgChangeFailed(), err)
					return
				}
				if err := dev.SetAutoCompact(nextOn); err != nil {
					p.saveDevice(err)
					return
				}
				if p.defaults != nil {
					v := nextOn
					p.defaults.AutoCompactEnabled = &v
				}
			}
		})
	}
	percent := dev.CompactPercent()
	points := append([]int{0}, cfg.CompactPercents...)
	if !slices.Contains(points, percent) {
		points = append(points, percent)
	}
	var labels []string
	for _, pt := range points {
		labels = append(labels, compactPercentLabel(pt))
	}
	item(l, locales.ClaudecfgCompactAt(), "", func() {
		choice(c, "compact-at", locales.ClaudecfgCompactAt(), labels, slices.Index(points, percent), !dev.AutoCompact() || p.compactWorking, func(i int) {
			p.saveDevice(dev.SetCompactPercent(points[i]))
		})
	})
}

// idleRow 是「闲置超时」：存着的值不在几档里时（在别的客户端上设的）也列出来；还没读到时灰着。
func (p *Page) idleRow(l *widget.List) {
	c := l.Context()
	points := slices.Clone(idleChoices)
	selected := -1
	if p.idle != nil {
		if !slices.Contains(points, *p.idle) {
			points = append(points, *p.idle)
		}
		selected = slices.Index(points, *p.idle)
	}
	var labels []string
	for _, m := range points {
		labels = append(labels, idleLabel(m))
	}
	item(l, locales.ClaudecfgIdleTimeout(), "", func() {
		value := "—"
		if selected >= 0 && selected < len(labels) {
			value = labels[selected]
		}
		widget.SelectMenuWithValue(c, "idle-timeout", locales.ClaudecfgIdleTimeout(), value, labels, selected, p.idle == nil || p.idleWorking, func(i int) {
			if p.idleWorking {
				return
			}
			minutes := points[i]
			p.idleWorking = true
			p.async(func(ctx context.Context) func() {
				m, err := p.opts.Core.SetIdleMinutes(ctx, minutes)
				return func() {
					p.idleWorking = false
					if err != nil {
						p.failed(locales.ClaudecfgChangeFailed(), err)
						return
					}
					p.idle = &m
				}
			})
		})
	})
}

func (p *Page) saveDevice(err error) {
	if err != nil {
		p.failed(locales.CommonSaveFailed(), err)
	}
}

// effortRow 是默认思考强度页的一行：model 空是没单独设的模型共用的那一档；levels 为空时回退到工具描述的默认档位表。
type effortRow struct {
	model, title, value string
	levels              []string
}

// effortRows：设过的模型、模型清单里支持思考强度的模型（按 Model.ID，同手机版 effortRows），同一个 ID 只列一次，最后是「其他模型」。
func (p *Page) effortRows(d coreapi.Defaults) []effortRow {
	var rows []effortRow
	// 中转的 ID 没有统一写法，用它报的名字；Claude Code 的完整 ID 按 ID 写（别名和 [1m] 可能对应同一个 ID，它们的名字代表不了这个 ID）。
	findModel := func(id string) (label string, hasLabel bool, levels []string) {
		for _, m := range p.models {
			if m.ID != id {
				continue
			}
			if !hasLabel {
				label, hasLabel = m.Label, true
			}
			if len(levels) == 0 && len(m.EffortLevels) > 0 {
				levels = m.EffortLevels
			}
			if hasLabel && len(levels) > 0 {
				break
			}
		}
		return
	}
	listed := map[string]bool{}
	for _, e := range d.Efforts {
		label, hasLabel, levels := findModel(e.Model)
		title := chat.ReadableModel(e.Model)
		if p.modelSource != ModelSourceHarness && hasLabel {
			title = label
		}
		rows = append(rows, effortRow{e.Model, title, e.Level, levels})
		listed[e.Model] = true
	}
	for _, m := range p.models {
		if m.EffortLevels != nil && len(m.EffortLevels) == 0 {
			continue
		}
		if m.ID != "" && !listed[m.ID] {
			title := chat.ReadableModel(m.ID)
			if p.modelSource != ModelSourceHarness {
				title = m.Label
			}
			rows = append(rows, effortRow{m.ID, title, "", m.EffortLevels})
			listed[m.ID] = true
		}
	}
	return append(rows, effortRow{"", locales.ClaudecfgEffortOtherModels(), d.Effort, nil})
}

func effortMenuLabels(followLabel string, levels []string) []string {
	labels := make([]string, 0, len(levels)+1)
	labels = append(labels, followLabel)
	for _, v := range levels {
		labels = append(labels, effortLabel(v))
	}
	return labels
}

// effortFooter 是默认思考强度页的底部说明：工具有终端斜杠命令（如 /effort）时说明与它共用配置，没有时省去该半句。
func effortFooter(h sessionproto.HarnessInfo) string {
	if h.EffortCommand != "" {
		return locales.ClaudecfgEffortFooterWithCommand(h.EffortCommand)
	}
	return locales.ClaudecfgEffortFooter()
}

// effortPage 是默认思考强度（工具描述的 effort 为 fixed 时）：每个模型一行，可选的是模型自报或描述里的几档（effort_levels），
// 写进 modelSettings.<模型>.effortLevel，「其他模型」是顶层的 effortLevel；已配置值不在可选档位里时也列在末尾并选中。
func (p *Page) effortPage(c *ui.Context) {
	pageTitle(c, locales.ClaudecfgDefaultEffort(), p.back, nil)
	body(c, "effort", func() {
		widget.Group(c, "", effortFooter(p.harness()), func(l *widget.List) {
			if p.defaults == nil {
				p.defaultsPendingRow(l, p.harness().Names.Title)
				return
			}
			defaultLevels := p.harness().Caps.EffortLevels
			followLabel := locales.ClaudecfgEffortFollow(p.harness().Names.Title)
			defaultLabels := effortMenuLabels(followLabel, defaultLevels)
			for _, row := range p.effortRows(*p.defaults) {
				levels := row.levels
				useDefault := len(levels) == 0
				if useDefault {
					levels = defaultLevels
				}
				extra := row.value != "" && !slices.Contains(levels, row.value)
				if extra {
					levels = append(slices.Clone(levels), row.value)
				}
				labels := defaultLabels
				if !useDefault || extra {
					labels = effortMenuLabels(followLabel, levels)
				}
				selected := 0
				if row.value != "" {
					selected = slices.Index(levels, row.value) + 1
				}
				item(l, row.title, "", func() {
					choice(c, "effort-"+row.model, row.title, labels, selected, p.working, func(i int) {
						level := ""
						if i > 0 {
							level = levels[i-1]
						}
						p.setDefaults(func(ctx context.Context) (coreapi.Defaults, error) {
							return p.opts.Core.SetDefaultEffort(ctx, row.model, level)
						})
					})
				})
			}
		})
	})
}
