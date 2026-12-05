package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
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
	p.reloadPlugins()
}

func (p *Page) reloadPlugins() {
	current := p.plugins.load.begin(p)
	p.async(func(ctx context.Context) func() {
		list, err := p.opts.Core.Plugins(ctx)
		return func() {
			if !current() {
				return
			}
			if err != nil {
				p.plugins.load.fail(p, locales.ClaudecfgAgyPluginsLoadFailed(), err)
				return
			}
			p.plugins.list = list
			p.plugins.load.succeed()
		}
	})
}

func (p *Page) pluginsPage(c *ui.Context) {
	s := &p.plugins
	pageTitle(c, locales.ClaudecfgAgyPlugins(), p.back, func() {
		widget.SmallPrimaryButton(c, locales.ClaudecfgAgyPluginInstall()).Disabled(s.working).OnClick(func() {
			s.addOpen, s.addTarget = true, ""
		})
	})
	body(c, "agy-plugins", func() {
		widget.Group(c, locales.ClaudecfgAgyPlugins(), locales.ClaudecfgAgyPluginsFooter(), func(l *widget.List) {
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
				p.pluginRow(c, l, pl)
			}
		})
	})
	p.pluginDialogs(c)
}

func (p *Page) pluginRow(c *ui.Context, l *widget.List, pl coreapi.AgyPlugin) {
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
		if widget.Switch(c.Key("pl-"+pl.Name), &on).Label(locales.ClaudecfgEnableItem(pl.Name)).Disabled(s.working).Changed() {
			p.togglePlugin(pl.Name, on)
		}
		widget.SmallDangerButton(c.Key("rm-"+pl.Name), locales.CommonDelete()).Label(locales.ClaudecfgDeleteItem(pl.Name)).Disabled(s.working).OnClick(func() {
			cp := pl
			s.removing, s.removeAsk = &cp, true
		})
	})
}

// pluginCall 在后台执行一次插件改动，完成后用核心返回的最新列表替换页面状态；清单以最后发起的读或改为准。
func (p *Page) pluginCall(do func(ctx context.Context) ([]coreapi.AgyPlugin, error)) {
	p.plugins.working = true
	current := p.latest(&p.plugins.load.round)
	p.async(func(ctx context.Context) func() {
		list, err := do(ctx)
		return func() {
			if !current() {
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

func (p *Page) pluginDialogs(c *ui.Context) {
	s := &p.plugins
	if s.addOpen {
		dialog(c, &s.addOpen, locales.ClaudecfgAgyPluginInstall(), func() {
			widget.Input(c.Key("pl-target"), &s.addTarget).Placeholder("plugin-name / path / URL").FillWidth()
		}, func() {
			widget.DialogButton(c, locales.CommonCancel(), widget.Plain).OnClick(func() { s.addOpen = false })
			widget.DialogButton(c, locales.ClaudecfgAgyPluginInstall(), widget.Recommend).
				Disabled(strings.TrimSpace(s.addTarget) == "").OnClick(p.installPlugin)
		})
	}
	if s.removing != nil {
		if alert(c, &s.removeAsk, locales.ClaudecfgAgyPluginUninstall(), s.removing.Name, widget.Destructive, locales.CommonCancel(), locales.CommonDelete()) == 1 {
			name := s.removing.Name
			s.removing = nil
			p.uninstallPlugin(name)
		} else if !s.removeAsk {
			s.removing = nil
		}
	}
}
