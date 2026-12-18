package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

type pluginsState struct {
	list       []coreapi.AgyPlugin
	load       loadState
	working    bool
	addProblem string
	addOpen    bool
	addTarget  string
	removing   *coreapi.AgyPlugin
	removeAsk  bool
}

func (p *Page) openPlugins() {
	p.plugins = pluginsState{}
	p.plugins.load.bind(p.topScope())
	p.reloadPlugins()
}

func (p *Page) reloadPlugins() {
	p.plugins.load.goLoad(func(ctx context.Context) func() {
		list, err := p.opts.Core.Plugins(ctx)
		return func() {
			if err != nil {
				p.plugins.load.fail(p, locales.ClaudecfgAgyPluginsLoadFailed(), err)
				return
			}
			p.plugins.list = list
			p.plugins.load.succeed()
		}
	})
}

func (p *Page) pluginsPage() {
	s := &p.plugins
	widget.HeaderWith(locales.ClaudecfgAgyPlugins(), p.back, func() {
		widget.SmallPrimaryButton(locales.ClaudecfgAgyPluginInstall()).Disabled(s.working).OnClick(viewstate.Action(func() {
			s.addOpen, s.addTarget, s.addProblem = true, "", ""
		}))
	})
	widget.Body("agy-plugins", func() {
		widget.Group(locales.ClaudecfgAgyPlugins(), locales.ClaudecfgAgyPluginsFooter(), func(l *widget.List) {
			if s.load.render(l, locales.ClaudecfgAgyPluginsLoadFailed(), func() {
				if !s.working {
					p.reloadPlugins()
				}
			}) {
				return
			}
			if len(s.list) == 0 {
				emptyRow(l, locales.ClaudecfgAgyPluginsEmpty(), "")
				return
			}
			for _, pl := range s.list {
				p.pluginRow(l, pl)
			}
		})
	})
	p.pluginDialogs()
}

func (p *Page) pluginRow(l *widget.List, pl coreapi.AgyPlugin) {
	s := &p.plugins
	summary := pl.Description
	if pl.Version != "" {
		if summary != "" {
			summary = pl.Version + " · " + summary
		} else {
			summary = pl.Version
		}
	}
	item(l, pl.Name, summary, func() {
		itemSwitch(locales.ClaudecfgEnableItem(pl.Name), pl.Enabled, s.working, func(on bool) { p.togglePlugin(pl.Name, on) }).Key("pl-" + pl.Name)
		if pl.CanUpdate() {
			widget.FlatButton(widget.IconRefresh, locales.ClaudecfgUpdateItem(pl.Name), widget.FlatToolbar).Key("up-" + pl.Name).Disabled(s.working).OnClick(viewstate.Action(func() {
				p.updatePlugin(pl.Name)
			}))
		}
		deleteItemButton(pl.Name, s.working, func() {
			cp := pl
			s.removing, s.removeAsk = &cp, true
		}).Key("rm-" + pl.Name)
	})
}

func (p *Page) pluginCall(do func(ctx context.Context) ([]coreapi.AgyPlugin, error)) {
	p.plugins.working = true
	inView, reportErr := p.plugins.load.replace(p)
	p.async(func(ctx context.Context) func() {
		list, err := do(ctx)
		return func() {
			if !inView() {
				if err != nil && reportErr() {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				return
			}
			p.plugins.working = false
			if err != nil {
				if p.plugins.addOpen {
					p.plugins.addProblem = err.Error()
				} else {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				if p.plugins.load.pending() {
					p.reloadPlugins()
				}
				return
			}
			p.plugins.list = list
			p.plugins.addOpen = false
			p.plugins.load.succeed()
		}
	})
}

func (p *Page) togglePlugin(name string, enabled bool) {
	p.pluginCall(func(ctx context.Context) ([]coreapi.AgyPlugin, error) {
		return p.opts.Core.SetPluginEnabled(ctx, name, enabled)
	})
}

func (p *Page) installPlugin() {
	if p.plugins.working {
		return
	}
	target := strings.TrimSpace(p.plugins.addTarget)
	if target == "" {
		return
	}
	p.plugins.addProblem = ""
	p.pluginCall(func(ctx context.Context) ([]coreapi.AgyPlugin, error) {
		return p.opts.Core.InstallPlugin(ctx, target)
	})
}

func (p *Page) uninstallPlugin(name string) {
	p.pluginCall(func(ctx context.Context) ([]coreapi.AgyPlugin, error) {
		return p.opts.Core.UninstallPlugin(ctx, name)
	})
}

func (p *Page) updatePlugin(name string) {
	if p.plugins.working {
		return
	}
	p.pluginCall(func(ctx context.Context) ([]coreapi.AgyPlugin, error) {
		return p.opts.Core.UpdatePlugin(ctx, name)
	})
}

func (p *Page) pluginDialogs() {
	s := &p.plugins
	if s.addOpen {
		widget.FormDialog(&s.addOpen, &s.working, widget.DialogWidth, locales.ClaudecfgAgyPluginInstall(), func() {
			widget.InputField("pl-target", &s.addTarget, locales.ClaudecfgAgyPluginTarget(), locales.ClaudecfgAgyPluginTargetHint(), "", 1).Disabled(s.working)
			if s.addProblem != "" {
				problemText(s.addProblem)
			}
		}, func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).Disabled(s.working).OnClick(viewstate.Action(func() { s.addOpen = false }))
			widget.DialogButton(locales.ClaudecfgAgyPluginInstall(), widget.Recommend).
				Disabled(viewstate.Bind(func() bool { return s.working || strings.TrimSpace(s.addTarget) == "" })).OnClick(viewstate.Action(p.installPlugin))
		})
	}
	if s.removing != nil {
		widget.Confirm(&s.removeAsk, locales.ClaudecfgAgyPluginUninstall(), s.removing.Name,
			widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
				name := s.removing.Name
				s.removing = nil
				p.uninstallPlugin(name)
			}})

		if !s.removeAsk {
			s.removing = nil
		}
	}
}
