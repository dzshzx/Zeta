package claudecfg

import (
	"cmp"
	"context"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

type sidecarsState struct {
	list    []coreapi.AgySidecar
	load    loadState
	working bool
}

func (p *Page) openSidecars() {
	p.sidecars = sidecarsState{}
	p.sidecars.load.bind(p.topScope())
	p.reloadSidecars()
}

func (p *Page) reloadSidecars() {
	p.sidecars.load.goLoad(func(ctx context.Context) func() {
		list, err := p.opts.Core.Sidecars(ctx)
		return func() {
			if err != nil {
				p.sidecars.load.fail(p, locales.ClaudecfgAgySidecarsLoadFailed(), err)
				return
			}
			p.sidecars.list = list
			p.sidecars.load.succeed()
		}
	})
}

func (p *Page) sidecarsPage(c *ui.Context) {
	s := &p.sidecars
	pageTitle(c, "Sidecars", p.back, nil)
	body(c, "agy-sidecars", func() {
		footer := ""
		if file := p.harness().Files.Sidecars; file != "" { // 启停写的配置文件照工具描述（files.sidecars）
			footer = locales.ClaudecfgAgySidecarsFooter(file)
		}
		widget.Group(c, "Sidecars", footer, func(l *widget.List) {
			if s.load.render(l, locales.ClaudecfgAgySidecarsLoadFailed(), p.reloadSidecars) {
				return
			}
			if len(s.list) == 0 {
				emptyRow(l, locales.ClaudecfgAgySidecarsEmpty(), "")
				return
			}
			for _, sc := range s.list {
				summary := sc.Description
				if summary == "" {
					summary = sc.ID
				}
				item(l, sc.DisplayName, summary, func() {
					on := sc.Enabled
					if widget.Switch(c.Key("sc-"+sc.ID), &on).Label(locales.ClaudecfgEnableItem(cmp.Or(sc.DisplayName, sc.ID))).Disabled(s.working).Changed() {
						p.toggleSidecar(sc.ID, on)
					}
				})
			}
		})
	})
}

// toggleSidecar 启停一个 Sidecar，页面换成核心回的整份清单；清单以最后发起的读或改为准。
func (p *Page) toggleSidecar(id string, enabled bool) {
	p.sidecars.working = true
	inView, reportErr := p.sidecars.load.replace(p)
	p.async(func(ctx context.Context) func() {
		list, err := p.opts.Core.SetSidecarEnabled(ctx, id, enabled, nil)
		return func() {
			if !inView() {
				if err != nil && reportErr() {
					p.failed(locales.ClaudecfgChangeFailed(), err)
				}
				return
			}
			p.sidecars.working = false
			if err != nil {
				p.failed(locales.ClaudecfgChangeFailed(), err)
				return
			}
			p.sidecars.list = list
			p.sidecars.load.succeed()
		}
	})
}
