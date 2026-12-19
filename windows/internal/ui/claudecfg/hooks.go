package claudecfg

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// hooksFooter 是钩子页的说明：用户级、项目级钩子文件照工具描述（files.hooks、files.project_hooks），缺一个时不说。
func hooksFooter(f sessionproto.HarnessFiles) string {
	if f.Hooks == "" || f.ProjectHooks == "" {
		return ""
	}
	return locales.ClaudecfgAgyHooksFooter(f.Hooks, f.ProjectHooks)
}

// hookEvents 返回当前工具支持的钩子生命周期事件清单；描述里未给时回退到 Antigravity 的默认清单。
func hookEvents(h sessionproto.HarnessInfo) []string {
	if len(h.HookEvents) > 0 {
		return h.HookEvents
	}
	return sessionproto.AgyHookEvents
}

func defaultHookEvent(events []string) string {
	if slices.Contains(events, "PreToolUse") {
		return "PreToolUse"
	}
	if len(events) > 0 {
		return events[0]
	}
	return "PreToolUse"
}

type hooksState struct {
	view        *coreapi.AgyHooksView
	load        loadState
	working     bool
	editProblem string
	editOpen    bool
	draft       coreapi.AgyHookDraft
	timeoutIn   string
	deleting    *coreapi.AgyHookEntry
	deleteAsk   bool
}

func (p *Page) openHooks() {
	p.hooks = hooksState{}
	p.hooks.load.bind(p.topScope())
	p.reloadHooks()
}

func (p *Page) reloadHooks() {
	p.hooks.load.goLoad(func(ctx context.Context) func() {
		v, err := p.opts.Core.Hooks(ctx, p.opts.Cwd)
		return func() {
			if err != nil {
				p.hooks.load.fail(p, locales.ClaudecfgAgyHooksLoadFailed(), err)
				return
			}
			p.hooks.view = &v
			p.hooks.load.succeed()
		}
	})
}

func (p *Page) hooksPage() {
	s := &p.hooks
	h := p.harness()
	globalToggle := h.Caps.HookToggle == sessionproto.HookToggleGlobal
	widget.HeaderWith(locales.ClaudecfgAgyHooks(), p.back, func() {
		widget.SmallPrimaryButton(locales.ClaudecfgAgyHookAdd()).Disabled(s.working).OnClick(viewstate.Action(func() {
			s.draft = coreapi.AgyHookDraft{Scope: "user", Enabled: true, Event: defaultHookEvent(hookEvents(h))}
			s.timeoutIn = ""
			s.editOpen, s.editProblem = true, ""
		}))
	})
	widget.Body("agy-hooks", func() {
		if globalToggle && s.view != nil {
			widget.Group("", "", func(l *widget.List) {
				on := !s.view.Disabled
				l.SwitchRow("hooks-global-enable", locales.ClaudecfgHooksGlobalEnable(), locales.ClaudecfgHooksGlobalEnableSummary(), &on, s.working).OnChange(viewstate.Action(func() {
					p.setHookEnabled("user", "*", on)
				}))
			})
		}
		widget.Group(locales.ClaudecfgAgyHooks(), hooksFooter(h.Files), func(l *widget.List) {
			if s.load.render(l, locales.ClaudecfgAgyHooksLoadFailed(), func() {
				if !s.working {
					p.reloadHooks()
				}
			}) {
				return
			}
			if s.view == nil || len(s.view.Hooks) == 0 {
				emptyRow(l, locales.ClaudecfgAgyHooksEmpty(), "")
				return
			}
			for _, hk := range s.view.Hooks {
				p.hookRow(l, hk, globalToggle)
			}
		})
	})
	p.hookDialogs()
}

func hookScopeLabel(scope string) string {
	switch scope {
	case "user":
		return locales.ClaudecfgAgyHookScopeUser()
	case "project":
		return locales.ClaudecfgAgyHookScopeProject()
	case "plugin":
		return locales.ClaudecfgAgyHookScopePlugin()
	default:
		return scope
	}
}

func (p *Page) hookRow(l *widget.List, h coreapi.AgyHookEntry, globalToggle bool) {
	s := &p.hooks
	scopeLabel := hookScopeLabel(h.Scope)
	summary := scopeLabel
	if h.Plugin != "" {
		summary += " (" + h.Plugin + ")"
	}
	if len(h.Events) > 0 {
		summary += " · " + strings.Join(h.Events, ", ")
	}
	if h.Command != "" {
		summary += " · " + h.Command
	}
	maxLines := 2
	if h.ReadOnly {
		maxLines = 0
	}
	l.Row(widget.Row{Title: h.Name, Summary: summary, SummaryMaxLines: maxLines, End: func() {
		if h.ReadOnly {
			widget.Tag(locales.ClaudecfgAgyHookReadOnly(), widget.StatusNeutral)
			return
		}
		if !globalToggle {
			itemSwitch(locales.ClaudecfgAgyHookEnableOf(h.Name, scopeLabel), h.Enabled, s.working, func(on bool) { p.setHookEnabled(h.Scope, h.Name, on) }).Key("hk-" + h.Scope + "-" + h.Name)
		}
		widget.SmallButton(locales.CommonEdit()).Key("hke-" + h.Scope + "-" + h.Name).Label(locales.ClaudecfgEditItem(h.Name)).Disabled(s.working).OnClick(viewstate.Action(func() {
			s.draft = coreapi.AgyHookDraft{
				OriginalName: h.Name, OriginalRev: h.Rev, Name: h.Name, Scope: h.Scope, Enabled: h.Enabled,
				Event: h.Event, Matcher: h.Matcher, Command: h.Command, Timeout: h.Timeout,
			}
			if s.draft.Event == "" {
				s.draft.Event = defaultHookEvent(hookEvents(p.harness()))
			}
			s.timeoutIn = ""
			if h.Timeout > 0 {
				s.timeoutIn = strconv.Itoa(h.Timeout)
			}
			s.editOpen, s.editProblem = true, ""
		}))
		deleteItemButton(h.Name, s.working, func() {
			cp := h
			s.deleting, s.deleteAsk = &cp, true
		}).Key("hkd-" + h.Scope + "-" + h.Name)
	}})
}

func (p *Page) hookCall(do func(ctx context.Context) (coreapi.AgyHooksView, error)) {
	p.hooks.working = true
	inView, reportErr := p.hooks.load.replace(p)
	p.async(func(ctx context.Context) func() {
		v, err := do(ctx)
		return func() {
			if !inView() {
				if err != nil && reportErr() {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				return
			}
			p.hooks.working = false
			if err != nil {
				if p.hooks.editOpen {
					p.hooks.editProblem = err.Error()
				} else {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				if p.hooks.load.pending() {
					p.reloadHooks()
				}
				return
			}
			p.hooks.view = &v
			p.hooks.editOpen = false
			p.hooks.load.succeed()
		}
	})
}

func (p *Page) setHookEnabled(scope, name string, enabled bool) {
	p.hookCall(func(ctx context.Context) (coreapi.AgyHooksView, error) {
		return p.opts.Core.SetHookEnabled(ctx, p.opts.Cwd, scope, name, enabled)
	})
}

// parseHookTimeout 解析钩子超时秒数：留空视为 0 且合法，非负整数合法，非数字或负数非法。
func parseHookTimeout(raw string) (int, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, true
	}
	t, err := strconv.Atoi(trimmed)
	if err != nil || t < 0 {
		return 0, false
	}
	return t, true
}

func (p *Page) saveHook() {
	s := &p.hooks
	if s.working {
		return
	}
	d := s.draft
	d.Name = strings.TrimSpace(d.Name)
	d.Matcher = strings.TrimSpace(d.Matcher)
	d.Command = strings.TrimSpace(d.Command)
	globalToggle := p.harness().Caps.HookToggle == sessionproto.HookToggleGlobal
	if (!globalToggle && d.Name == "") || d.Command == "" {
		return
	}
	t, ok := parseHookTimeout(s.timeoutIn)
	if !ok {
		return
	}
	d.Timeout = t
	s.editProblem = ""
	p.hookCall(func(ctx context.Context) (coreapi.AgyHooksView, error) {
		return p.opts.Core.SaveHook(ctx, p.opts.Cwd, d)
	})
}

func (p *Page) deleteHook(scope, name, rev string) {
	p.hookCall(func(ctx context.Context) (coreapi.AgyHooksView, error) {
		return p.opts.Core.DeleteHook(ctx, p.opts.Cwd, scope, name, rev)
	})
}

func (p *Page) hookDialogs() {
	s := &p.hooks
	h := p.harness()
	globalToggle := h.Caps.HookToggle == sessionproto.HookToggleGlobal
	events := hookEvents(h)
	if s.editOpen {
		widget.FormDialog(&s.editOpen, &s.working, widget.DialogWidth, locales.ClaudecfgAgyHooks(), func() {
			if !globalToggle {
				widget.InputField("hk-name", &s.draft.Name, locales.ClaudecfgAgyHookFieldName(), locales.ClaudecfgAgyHookFieldNameHint(), "", 1).Disabled(s.working)
			}
			labeled(locales.ClaudecfgAgyHookFieldScope(), func() {
				scopes := []string{"user", "project"}
				labels := []string{locales.ClaudecfgAgyHookScopeUser(), locales.ClaudecfgAgyHookScopeProject()}
				idx := slices.Index(scopes, s.draft.Scope)
				widget.SelectMenuWithValue("hk-scope", locales.ClaudecfgAgyHookFieldScope(), hookScopeLabel(s.draft.Scope), labels, idx, s.working || s.draft.OriginalName != "", func(i int) { s.draft.Scope = scopes[i] })
			})
			labeled(locales.ClaudecfgAgyHookFieldEvent(), func() {
				idx := slices.Index(events, s.draft.Event)
				widget.SelectMenuWithValue("hk-event", locales.ClaudecfgAgyHookFieldEvent(), s.draft.Event, events, idx, s.working, func(i int) { s.draft.Event = events[i] })
			})
			if globalToggle || s.draft.Event == "PreToolUse" || s.draft.Event == "PostToolUse" {
				widget.InputField("hk-matcher", &s.draft.Matcher, locales.ClaudecfgAgyHookFieldMatcher(), locales.ClaudecfgAgyHookOptionalHint(), "", 1).Disabled(s.working)
			}
			widget.InputField("hk-cmd", &s.draft.Command, locales.ClaudecfgAgyHookFieldCommand(), locales.ClaudecfgAgyHookFieldCommandHint(), "", 1).Disabled(s.working)
			widget.InputField("hk-timeout", &s.timeoutIn, locales.ClaudecfgAgyHookFieldTimeout(), locales.ClaudecfgAgyHookOptionalHint(), "", 1).Disabled(s.working)
			if s.editProblem != "" {
				problemText(s.editProblem)
			}
		}, func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).Disabled(s.working).OnClick(viewstate.Action(func() { s.editOpen = false }))
			widget.DialogButton(locales.CommonSave(), widget.Recommend).Disabled(viewstate.Bind(func() bool {
				_, timeoutOK := parseHookTimeout(s.timeoutIn)
				nameOK := globalToggle || strings.TrimSpace(s.draft.Name) != ""
				return s.working || !timeoutOK || !nameOK || strings.TrimSpace(s.draft.Command) == ""
			})).OnClick(viewstate.Action(p.saveHook))
		})
	}
	if s.deleting != nil {
		widget.Confirm(&s.deleteAsk, locales.CommonDelete(), s.deleting.Name,
			widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
				hk := *s.deleting
				s.deleting = nil
				p.deleteHook(hk.Scope, hk.Name, hk.Rev)
			}})

		if !s.deleteAsk {
			s.deleting = nil
		}
	}
}
