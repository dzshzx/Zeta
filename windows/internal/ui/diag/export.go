package diag

import (
	"context"

	"github.com/dzshzx/Zeta/hub/diagbundle"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

func (p *Page) exportGroup(c *ui.Context) {
	widget.Group(c, "", locales.DiagExportNote(), func(l *widget.List) {
		row := widget.Row{Title: locales.DiagExport(), Arrow: true}
		switch {
		case p.exporting:
			row.Summary = locales.DiagExporting()
		case p.exportErr != nil:
			row.Summary = locales.DiagExportFailed(p.exportErr.Error())
		case p.saved != "":
			row.Summary = locales.DiagExportSaved(p.saved)
		}
		if !p.exporting {
			row.OnClick = p.export
		}
		l.Row(row)
	})
}

func (p *Page) export() {
	if p.exporting {
		return
	}
	devices := p.o.Devices()
	var env []Line
	if p.o.Env != nil {
		env = p.o.Env()
	}
	now := p.o.Now()
	p.exporting, p.saved, p.exportErr = true, "", nil
	p.o.Run(func() {
		header := locales.DiagBundleHeader(now.Format("2006-01-02 15:04:05 -0700"))
		data, err := diagbundle.Bundle(context.Background(), header, devices, env, p.o.Dir, now)
		saved := ""
		if err == nil {
			saved, err = p.o.Save("zeta-diag-"+now.Format("20060102-150405")+".zip", data)
		}
		p.o.Post(func() { p.exporting, p.saved, p.exportErr = false, saved, err })
	})
}
