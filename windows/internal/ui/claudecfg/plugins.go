package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
)

type pluginsState struct {
	list      []coreapi.AgyPlugin
	load      loadState
	working   bool
	addOpen   bool
	addTarget string
	removing  *coreapi.AgyPlugin
	removeAsk bool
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
	pageTitle(locales.ClaudecfgAgyPlugins(), p.back, func() {
		widget.SmallPrimaryButton(locales.ClaudecfgAgyPluginInstall()).Disabled(s.working).OnClick(viewstate.Action(func() {
			s.addOpen, s.addTarget = true, ""
		}))
	})
	body("agy-plugins", func() {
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
		on := pl.Enabled
		widget.Switch(&on).Key("pl-" + pl.Name).Label(locales.ClaudecfgEnableItem(pl.Name)).Disabled(s.working).OnChange(viewstate.Action(func() {
			p.togglePlugin(pl.Name, on)
		}))
		widget.SmallDangerButton(locales.CommonDelete()).Key("rm-" + pl.Name).Label(locales.ClaudecfgDeleteItem(pl.Name)).Disabled(s.working).OnClick(viewstate.Action(func() {
			cp := pl
			s.removing, s.removeAsk = &cp, true
		}))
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
				p.failed(locales.ClaudecfgChangeFailed(), err)
				if !p.plugins.load.loaded && p.plugins.load.err == "" {
					p.reloadPlugins()
				}
				return
			}
			p.plugins.list = list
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
	p.plugins.addOpen = false
	p.pluginCall(func(ctx context.Context) ([]coreapi.AgyPlugin, error) {
		return p.opts.Core.InstallPlugin(ctx, target)
	})
}

func (p *Page) uninstallPlugin(name string) {
	p.pluginCall(func(ctx context.Context) ([]coreapi.AgyPlugin, error) {
		return p.opts.Core.UninstallPlugin(ctx, name)
	})
}

func (p *Page) pluginDialogs() {
	s := &p.plugins
	if s.addOpen {
		dialog(&s.addOpen, locales.ClaudecfgAgyPluginInstall(), func() {
			widget.FormField(locales.ClaudecfgAgyPluginTarget(), "", "", func() {
				widget.Input(&s.addTarget).Placeholder(locales.ClaudecfgAgyPluginTargetHint()).Key("pl-target").Label(locales.ClaudecfgAgyPluginTarget()).
					Disabled(s.working).
					Style(style.Width(style.Fill))
			})
		}, func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).Disabled(s.working).OnClick(viewstate.Action(func() { s.addOpen = false }))
			widget.DialogButton(locales.ClaudecfgAgyPluginInstall(), widget.Recommend).
				Disabled(viewstate.Bind(func() bool { return s.working || strings.TrimSpace(s.addTarget) == "" })).OnClick(viewstate.Action(p.installPlugin))
		})
	}
	if s.removing != nil {
		confirm(&s.removeAsk, locales.ClaudecfgAgyPluginUninstall(), s.removing.Name, widget.Destructive, locales.CommonCancel(), locales.CommonDelete(), func() {
			name := s.removing.Name
			s.removing = nil
			p.uninstallPlugin(name)
		})

		if !s.removeAsk {
			s.removing = nil
		}
	}
}
