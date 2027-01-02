// Package about 是设置里的「关于」页：版本、源码、检查更新、有新版本时的更新与更新说明、开源许可、鸣谢。
package about

import (
	"cmp"
	"fmt"

	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/dzshzx/Zeta/windows/internal/update"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Updates 是关于页用到的更新功能，*update.Updater 就是。
type Updates interface {
	Enabled() bool
	Status() update.Status
	Check()
	Update()
	Cancel()
}

// Page 是「关于」页，调用方嵌进设置窗口，挂载 View：它只画一列内容，不带滚动，放进设置页的滚动区。
// Updates 的状态是后台 goroutine 改的，变了要重画（Updater.Changed 里调窗口的 Update）。字段在第一次 View 之前填好。
type Page struct {
	Version appversion.Version
	Updates Updates
	Prefs   update.Prefs // 「自动检查更新」开关读写的设置

	notes      markdown.Options
	notesTheme markdown.Theme
	open       map[string]bool // 展开着全文的许可证
	licenses   []License
	loadErr    error
	loaded     bool
}

// View 画整页：一组组白色圆角卡片，同手机版设置里的「关于」。
func (p *Page) View() ui.Element {
	return ui.Column().Style(style.Width(style.Fill)).Children(func() {
		status := ui.NewMemo(viewstate.Bind(p.Updates.Status))
		type check struct {
			phase    update.Phase
			manifest *update.Manifest
			reason   string
			auto     bool
		}
		ui.DynamicOn(viewstate.Bind(func() check {
			st := status.Get()
			return check{phase: st.Phase, manifest: st.Manifest, reason: st.Reason, auto: p.Updates.Enabled() && p.Prefs.AutoUpdateCheck()}
		}), func(result check) {
			p.aboutSection(update.Status{Phase: result.phase, Manifest: result.manifest, Reason: result.reason})
		})
		ui.DynamicOn(func() *update.Manifest {
			st := status.Get()
			if st.Phase == update.Available {
				return st.Manifest
			}
			return nil
		}, func(m *update.Manifest) {
			if m == nil {
				return
			}
			ui.DynamicOn(status.Get, func(st update.Status) {
				if st.Phase == update.Available && st.Manifest == m {
					p.releaseSection(st)
				}
			})
			p.releaseNotes(m.Notes)
		})
		creditsSection()
		p.licenseSection()
	})
}

func (p *Page) aboutSection(st update.Status) {
	c := ui.Current()
	widget.Group("", "", func(l *widget.List) {
		version := p.Version.Name
		if version == "" {
			version = locales.AboutVersionUnknown()
		}
		if !p.Version.Release() {
			version = locales.AboutVersionDev(version)
		}
		l.Row(widget.Row{Title: locales.AboutVersion(), Value: version})
		ref := appversion.SourceRef(p.Version.Name)
		if ref == "" {
			ref = "GitHub"
		}
		l.Row(widget.Row{Title: locales.AboutSource(), Value: ref, Arrow: true, OnClick: func() { c.OpenURL(appversion.SourceURL(p.Version.Name)) }})
		if !p.Updates.Enabled() {
			return
		}
		p.checkRow(l, st)
		on := p.Prefs.AutoUpdateCheck()
		l.SwitchRow("", locales.AboutAutoCheck(), "", &on, false).OnChange(viewstate.Action(func() {
			p.Prefs.SetAutoUpdateCheck(on)
		}))
	})
}

func (p *Page) checkRow(l *widget.List, st update.Status) {
	k := widget.Of()
	row := widget.Row{
		Title: locales.AboutCheck(),
		Arrow: st.Phase == update.Idle,
		End:   func() { checkResult(st) },
	}
	if st.Phase == update.CheckFailed {
		row.Summary = cmp.Or(st.Reason, locales.AboutCheckFailed())
		row.SummaryColor = widget.StatusTextColor(k, widget.StatusError)
	}
	if st.Phase != update.Checking && st.Phase != update.Available {
		row.OnClick = p.Updates.Check
	}
	l.Row(row)
}

func checkResult(st update.Status) {
	k := widget.Of()
	value := func(s string, color style.Color) {
		ui.Text(s).Style(style.FontSize(widget.SizeBodyM), style.TextColor(color), style.SingleLine(true))
	}
	switch st.Phase {
	case update.Checking:
		widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS)).Label(locales.AboutChecking())
	case update.UpToDate:
		value(locales.AboutUpToDate(), widget.StatusTextColor(k, widget.StatusNeutral))
	case update.CheckFailed:
		value(locales.CommonRetry(), widget.StatusTextColor(k, widget.StatusNeutral))
	case update.Available:
		widget.Badge(locales.AboutAvailable(st.Manifest.VersionName), widget.StatusRunning)
	}
}

func (p *Page) releaseSection(st update.Status) {
	m := st.Manifest
	widget.Group(locales.AboutRelease(), locales.AboutReleaseFooter(), func(l *widget.List) {
		row := widget.Row{Title: "Zeta " + m.VersionName, Summary: releaseSummary(st), End: func() { p.releaseButton(st.Step) }}
		l.Row(row)
		if st.Step == update.Downloading {
			l.Custom(func() {
				widget.ProgressBar(downloadProgress(st.Done, m.MSI.Size), style.Color{}, locales.AboutDownloadProgress()).Style(style.Grow(1))
			})
		}
	})
}

func (p *Page) releaseNotes(notes string) {
	widget.Group(locales.AboutNotes(), "", func(l *widget.List) {
		if notes == "" {
			notes = locales.AboutNoNotes()
		}
		p.notesTheme = widget.MarkdownBaseTheme(widget.SizeBodyL)
		p.notes.Theme = &p.notesTheme
		p.notes.LinkMenu = chatview.MarkdownLinkMenu
		l.Custom(func() { markdown.View(notes, &p.notes).Style(style.Grow(1), style.Padding(4, 0)) })
	})
}

func (p *Page) releaseButton(step update.Step) {
	switch step {
	case update.Ready:
		widget.SmallPrimaryButton(locales.AboutUpdate()).OnClick(viewstate.Action(func() {
			p.Updates.Update()
		}))
	case update.Failed:
		widget.SmallPrimaryButton(locales.CommonRetry()).OnClick(viewstate.Action(func() {
			p.Updates.Update()
		}))
	case update.Downloading:
		widget.SmallButton(locales.CommonCancel()).OnClick(viewstate.Action(func() {
			p.Updates.Cancel()
		}))
	case update.Verifying, update.Installing:
		widget.Spinner().Style(style.Width(widget.SpinnerSM), style.Height(widget.SpinnerSM))
	}
}

func releaseSummary(st update.Status) string {
	m := st.Manifest
	size := formatBytes(m.MSI.Size)
	switch st.Step {
	case update.Downloading:
		return locales.AboutDownloading(formatBytes(st.Done), size)
	case update.Verifying:
		return locales.AboutVerifying()
	case update.Installing:
		return locales.AboutInstalling()
	case update.Failed:
		return st.Reason
	}
	if len(m.PublishedAt) >= 10 {
		return locales.AboutPublished(size, m.PublishedAt[:10])
	}
	return size
}

// licenseSection 是开源许可：Zeta 自己的，再是 Windows 程序和主机上的程序带着的第三方组件，各一组，点一行展开全文。
func (p *Page) licenseSection() {
	if !p.loaded {
		p.licenses, p.loadErr = licenses()
		p.open, p.loaded = map[string]bool{}, true
	}
	widget.Group(locales.AboutLicenses(), locales.AboutLicensesFooter(),
		func(l *widget.List) {
			p.license(l, "Zeta", "Zeta（Apache-2.0）", func() string { return readLicense("Zeta") })
		})
	if p.loadErr != nil {
		ui.Column().Style(style.Padding(0, 16, 16, 16)).Children(func() {
			widget.Notice(locales.AboutLicensesLoadFailed(p.loadErr.Error()), widget.Failure)
		})
		return
	}
	for _, group := range []struct{ where, title string }{
		{"app", locales.AboutLicensesApp()},
		{"host", locales.AboutLicensesHost()},
	} {
		widget.Group(group.title, "", func(l *widget.List) {
			for _, li := range p.licenses {
				if li.Where == group.where {
					p.license(l, li.Where+" "+li.Module, li.Title(), li.Text)
				}
			}
		})
	}
}

func (p *Page) license(l *widget.List, key, title string, text func() string) {
	k := widget.Of()
	open := ui.NewSignal(p.open[key])
	ui.Watch(open.Get, func(on, _ bool) { p.open[key] = on })
	l.Custom(func() {
		ui.Column().Key(key).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			parts := ui.CollapsibleBase(open)
			parts.Trigger.Style(style.Width(style.Fill), style.MinHeight(32), style.Gap(8), style.Align(style.Center), widget.PointerCursor()).Label(title).
				Children(func() {
					widget.RowLabel(title, widget.SizeBodyM, k.Text)
					widget.FoldChevron(open.Get, 16).Style(style.Margin(0, -4, 0, -4))
				})
			parts.Panel(func(panel ui.Element) {
				panel.Style(style.Width(style.Fill), style.Padding(4, 0, 8, 0)).Selectable()
				widget.Footnote(text())
			})
		})
	})
}

// downloadProgress 把已下载字节数换算成 0 到 1 的进度；总大小未知（<=0）时返回 0，避免除零。
func downloadProgress(done, total int64) float32 {
	if total <= 0 || done <= 0 {
		return 0
	}
	if done >= total {
		return 1
	}
	return float32(done) / float32(total)
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value, suffix := float64(n)/unit, "KB"
	for _, s := range []string{"MB", "GB"} {
		if value < unit {
			break
		}
		value, suffix = value/unit, s
	}
	return fmt.Sprintf("%.1f %s", value, suffix)
}

func creditsSection() {
	c := ui.Current()
	widget.Group(locales.AboutCredits(), "", func(l *widget.List) {
		for _, cr := range credits {
			l.Row(widget.Row{Key: cr.url, Title: cr.name(), Summary: cr.summary(), Arrow: true, OnClick: func() { c.OpenURL(cr.url) }})
		}
	})
}
