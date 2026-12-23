package harnesscfg

import (
	"cmp"
	"context"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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
				p.sidecars.load.fail(p, locales.HarnesscfgAgySidecarsLoadFailed, err)
				return
			}
			p.sidecars.list = list
			p.sidecars.load.succeed()
		}
	})
}

func (p *Page) sidecarsPage() {
	s := &p.sidecars
	p.toolHeader(locales.HarnesscfgAgySidecars(), p.back, nil)
	widget.Body("agy-sidecars", func() {
		footer := ""
		if file := p.harness().Files.Sidecars; file != "" { // 启停写的配置文件照工具描述（files.sidecars）
			footer = locales.HarnesscfgAgySidecarsFooter(file)
		}
		widget.Group(locales.HarnesscfgAgySidecars(), footer, func(l *widget.List) {
			if s.load.render(l, locales.HarnesscfgAgySidecarsLoadFailed(), p.reloadSidecars) {
				return
			}
			if len(s.list) == 0 {
				emptyRow(l, locales.HarnesscfgAgySidecarsEmpty(), "")
				return
			}
			for _, sc := range s.list {
				summary := sc.Description
				if summary == "" {
					summary = sc.ID
				}
				item(l, sc.DisplayName, summary, func() {
					itemSwitch(locales.HarnesscfgEnableItem(cmp.Or(sc.DisplayName, sc.ID)), sc.Enabled, s.working, func(on bool) { p.toggleSidecar(sc.ID, on) }).Key("sc-" + sc.ID)
				})
			}
		})
	})
}

func (p *Page) toggleSidecar(id string, enabled bool) {
	p.sidecars.working = true
	inView, reportErr := p.sidecars.load.replace(p)
	p.async(func(ctx context.Context) func() {
		list, err := p.opts.Core.SetSidecarEnabled(ctx, id, enabled, nil)
		return func() {
			if !inView() {
				if err != nil && reportErr() {
					p.failed(locales.HarnesscfgChangeFailed, err)
				}
				return
			}
			p.sidecars.working = false
			if err != nil {
				p.failed(locales.HarnesscfgChangeFailed, err)
				return
			}
			p.sidecars.list = list
			p.sidecars.load.succeed()
		}
	})
}
