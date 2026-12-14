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
	"github.com/egoist/mygo/style"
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
	view      *coreapi.AgyHooksView
	load      loadState
	working   bool
	editOpen  bool
	draft     coreapi.AgyHookDraft
	timeoutIn string
	deleting  *coreapi.AgyHookEntry
	deleteAsk bool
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
	pageTitle(locales.ClaudecfgAgyHooks(), p.back, func() {
		widget.SmallPrimaryButton(locales.ClaudecfgAgyHookAdd()).Disabled(s.working).OnClick(viewstate.Action(func() {
			s.draft = coreapi.AgyHookDraft{Scope: "user", Enabled: true, Event: defaultHookEvent(hookEvents(h))}
			s.timeoutIn = ""
			s.editOpen = true
		}))
	})
	body("agy-hooks", func() {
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
			on := h.Enabled
			widget.Switch(&on).Key("hk-" + h.Scope + "-" + h.Name).Label(locales.ClaudecfgAgyHookEnableOf(h.Name, scopeLabel)).Disabled(s.working).OnChange(viewstate.Action(func() {
				p.setHookEnabled(h.Scope, h.Name, on)
			}))
		}
		widget.SmallButton(locales.CommonEdit()).Key("hke-" + h.Scope + "-" + h.Name).Label(locales.ClaudecfgEditItem(h.Name)).Disabled(s.working).OnClick(viewstate.Action(func() {
			s.draft = coreapi.AgyHookDraft{
				OriginalName: h.Name, Name: h.Name, Scope: h.Scope, Enabled: h.Enabled,
				Event: h.Event, Matcher: h.Matcher, Command: h.Command, Timeout: h.Timeout,
			}
			if s.draft.Event == "" {
				s.draft.Event = defaultHookEvent(hookEvents(p.harness()))
			}
			s.timeoutIn = ""
			if h.Timeout > 0 {
				s.timeoutIn = strconv.Itoa(h.Timeout)
			}
			s.editOpen = true
		}))
		widget.SmallDangerButton(locales.CommonDelete()).Key("hkd-" + h.Scope + "-" + h.Name).Label(locales.ClaudecfgDeleteItem(h.Name)).Disabled(s.working).OnClick(viewstate.Action(func() {
			cp := h
			s.deleting, s.deleteAsk = &cp, true
		}))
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
				p.failed(locales.ClaudecfgChangeFailed(), err)
				if !p.hooks.load.loaded && p.hooks.load.err == "" {
					p.reloadHooks()
				}
				return
			}
			p.hooks.view = &v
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
	s.editOpen = false
	p.hookCall(func(ctx context.Context) (coreapi.AgyHooksView, error) {
		return p.opts.Core.SaveHook(ctx, p.opts.Cwd, d)
	})
}

func (p *Page) deleteHook(scope, name string) {
	p.hookCall(func(ctx context.Context) (coreapi.AgyHooksView, error) {
		return p.opts.Core.DeleteHook(ctx, p.opts.Cwd, scope, name)
	})
}

func (p *Page) hookDialogs() {
	s := &p.hooks
	h := p.harness()
	globalToggle := h.Caps.HookToggle == sessionproto.HookToggleGlobal
	events := hookEvents(h)
	if s.editOpen {
		dialog(&s.editOpen, locales.ClaudecfgAgyHooks(), func() {
			if !globalToggle {
				widget.FormField(locales.ClaudecfgAgyHookFieldName(), "", "", func() {
					widget.Input(&s.draft.Name).Placeholder(locales.ClaudecfgAgyHookFieldNameHint()).Key("hk-name").Label(locales.ClaudecfgAgyHookFieldName()).
						Disabled(s.working).
						Style(style.Width(style.Fill))
				})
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
				widget.FormField(locales.ClaudecfgAgyHookFieldMatcher(), "", "", func() {
					widget.Input(&s.draft.Matcher).Placeholder(locales.ClaudecfgAgyHookOptionalHint()).Key("hk-matcher").Label(locales.ClaudecfgAgyHookFieldMatcher()).
						Disabled(s.working).
						Style(style.Width(style.Fill))
				})
			}
			widget.FormField(locales.ClaudecfgAgyHookFieldCommand(), "", "", func() {
				widget.Input(&s.draft.Command).Placeholder(locales.ClaudecfgAgyHookFieldCommandHint()).Key("hk-cmd").Label(locales.ClaudecfgAgyHookFieldCommand()).
					Disabled(s.working).
					Style(style.Width(style.Fill))
			})
			widget.FormField(locales.ClaudecfgAgyHookFieldTimeout(), "", "", func() {
				widget.Input(&s.timeoutIn).Placeholder(locales.ClaudecfgAgyHookOptionalHint()).Key("hk-timeout").Label(locales.ClaudecfgAgyHookFieldTimeout()).
					Disabled(s.working).
					Style(style.Width(style.Fill))
			})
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
		confirm(&s.deleteAsk, locales.CommonDelete(), s.deleting.Name, widget.Destructive, locales.CommonCancel(), locales.CommonDelete(), func() {
			sc, nm := s.deleting.Scope, s.deleting.Name
			s.deleting = nil
			p.deleteHook(sc, nm)
		})

		if !s.deleteAsk {
			s.deleting = nil
		}
	}
}
