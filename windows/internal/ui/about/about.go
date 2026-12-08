// Package about 是设置里的「关于」页：版本、源码、检查更新、有新版本时的更新与更新说明、开源许可、鸣谢。
package about

import (
	"fmt"

	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/dzshzx/Zeta/windows/internal/update"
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

// Page 是「关于」页，调用方嵌进设置窗口，每帧调 View：它只画一列内容，不带滚动，放进设置页的滚动区。
// Updates 的状态是后台 goroutine 改的，变了要重画（Updater.Changed 里调窗口的 Update）。字段在第一次 View 之前填好。
type Page struct {
	Version appversion.Version
	Updates Updates
	Prefs   update.Prefs // 「自动检查更新」开关读写的设置

	notes      markdown.Options
	notesTheme markdown.Theme
	notesCtx   *ui.Context
	open       map[string]bool // 展开着全文的许可证
	licenses   []License
	loadErr    error
	loaded     bool
}

// View 画整页：一组组白色圆角卡片，同手机版设置里的「关于」。
func (p *Page) View(c *ui.Context) ui.Element {
	return ui.Column(c).FillWidth().Children(func() {
		p.aboutSection(c)
		if st := p.Updates.Status(); st.Phase == update.Available {
			p.releaseSection(c, st)
		}
		creditsSection(c)
		p.licenseSection(c)
	})
}

func (p *Page) aboutSection(c *ui.Context) {
	widget.Group(c, "", "", func(l *widget.List) {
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
		st := p.Updates.Status()
		p.checkRow(l, st)
		on := p.Prefs.AutoUpdateCheck()
		if l.SwitchRow("", locales.AboutAutoCheck(), "", &on, false) {
			p.Prefs.SetAutoUpdateCheck(on)
		}
	})
}

// checkRow 是检查更新一行：右边是结果，点它再查一次；正在查、已有新版本时点不了。没查成时原因写在标题下面。
func (p *Page) checkRow(l *widget.List, st update.Status) {
	c := l.Context()
	row := widget.Row{Title: locales.AboutCheck(), End: func() { checkResult(c, st) }}
	if st.Phase == update.CheckFailed {
		row.Summary = st.Reason
	}
	if st.Phase != update.Checking && st.Phase != update.Available {
		row.OnClick = p.Updates.Check
	}
	l.Row(row)
}

// checkResult 是检查更新那一行右边的结果（14，同 COUI 行尾的值）。
func checkResult(c *ui.Context, st update.Status) {
	k := widget.Of(c)
	value := func(s string, color ui.Color) { ui.Text(c, s).FontSize(widget.SizeBodyM).TextColor(color).SingleLine() }
	switch st.Phase {
	case update.Checking:
		widget.Spinner(c).Size(widget.SpinnerXS, widget.SpinnerXS)
		value(locales.AboutChecking(), k.Tertiary)
	case update.UpToDate:
		value(locales.AboutUpToDate(), k.Tertiary)
	case update.CheckFailed:
		value(locales.AboutCheckFailed(), k.Error)
	case update.Available:
		value(locales.AboutAvailable(st.Manifest.VersionName), k.PrimaryText)
	}
}

// releaseSection 是新版本一节：版本号、大小或进度，按钮管下载和安装；下面是更新说明。
func (p *Page) releaseSection(c *ui.Context, st update.Status) {
	m := st.Manifest
	widget.Group(c, locales.AboutRelease(), locales.AboutReleaseFooter(), func(l *widget.List) {
		row := widget.Row{Title: "Zeta " + m.VersionName, Summary: releaseSummary(st), End: func() { p.releaseButton(c, st.Step) }}
		l.Row(row)
		if st.Step == update.Downloading {
			l.Custom(func() {
				widget.ProgressBar(c, downloadProgress(st.Done, m.MSI.Size), ui.Color{}, locales.AboutDownloadProgress()).Grow(1)
			})
		}
	})
	widget.Group(c, locales.AboutNotes(), "", func(l *widget.List) {
		notes := m.Notes
		if notes == "" {
			notes = locales.AboutNoNotes()
		}
		k := widget.Of(c)
		checkbox := k.Primary
		if k.Dark {
			checkbox = k.Quaternary
		}
		p.notesCtx = c
		p.notesTheme = markdown.Theme{FontSize: widget.SizeBodyL, Text: k.Text, Muted: k.Tertiary, Strong: k.Text, Link: k.PrimaryText, Checkbox: checkbox}
		p.notes.Theme = &p.notesTheme
		if p.notes.LinkMenu == nil {
			p.notes.LinkMenu = chatview.MarkdownLinkMenu(&p.notesCtx)
		}
		l.Custom(func() { markdown.View(c, notes, &p.notes).Grow(1).Padding(4, 0) })
	})
}

func (p *Page) releaseButton(c *ui.Context, step update.Step) {
	switch step {
	case update.Ready:
		if widget.SmallPrimaryButton(c, locales.AboutUpdate()).Clicked() {
			p.Updates.Update()
		}
	case update.Failed:
		if widget.SmallPrimaryButton(c, locales.CommonRetry()).Clicked() {
			p.Updates.Update()
		}
	case update.Downloading:
		if widget.SmallButton(c, locales.CommonCancel()).Clicked() {
			p.Updates.Cancel()
		}
	case update.Verifying, update.Installing:
		widget.Spinner(c).Size(widget.SpinnerSM, widget.SpinnerSM)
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
func (p *Page) licenseSection(c *ui.Context) {
	if !p.loaded {
		p.licenses, p.loadErr = licenses()
		p.open, p.loaded = map[string]bool{}, true
	}
	widget.Group(c, locales.AboutLicenses(), locales.AboutLicensesFooter(),
		func(l *widget.List) { p.license(l, "Zeta", "Zeta（Apache-2.0）", zetaLicense) })
	if p.loadErr != nil {
		ui.Column(c).Padding(0, 16, 16, 16).Children(func() {
			widget.Notice(c, locales.AboutLicensesLoadFailed(p.loadErr.Error()), widget.Failure)
		})
		return
	}
	for _, group := range []struct{ where, title string }{
		{"app", locales.AboutLicensesApp()},
		{"host", locales.AboutLicensesHost()},
	} {
		widget.Group(c, group.title, "", func(l *widget.List) {
			for _, li := range p.licenses {
				if li.Where == group.where {
					p.license(l, li.Where+" "+li.Module, li.Title(), li.Text)
				}
			}
		})
	}
}

// license 是一项许可：一行标题，右边的箭头展开时朝下，展开后下面是全文。key 在整页里不重复。
func (p *Page) license(l *widget.List, key, title string, text func() string) {
	c := l.Context()
	k := widget.Of(c)
	open := p.open[key]
	l.Custom(func() {
		ui.Column(c.Key(key)).Grow(1).MinWidth(0).Children(func() {
			parts := ui.CollapsibleBase(c, &open)
			parts.Trigger.FillWidth().MinHeight(32).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(title).
				Children(func() {
					ui.Text(c, title).FontSize(widget.SizeBodyM).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					widget.FoldChevronProgress(c, parts.Progress(), 16).Margin(0, -4, 0, -4)
				})
			panel := parts.Panel(func() {
				ui.Text(c, text()).FontSize(widget.SizeBodyXS).LineHeight(1.4).TextColor(k.Secondary).Selectable()
			})
			if panel.Valid() {
				panel.FillWidth().Padding(4, 0, 8, 0)
			}
		})
	})
	p.open[key] = open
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

// formatBytes 把字节数写成 12.3 MB 这样。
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

// creditsSection 是鸣谢：桌面版参照和依靠的几个项目，点一行用浏览器打开它的主页（同手机版的「鸣谢」页，桌面版放在关于页里）。
func creditsSection(c *ui.Context) {
	widget.Group(c, locales.AboutCredits(), "", func(l *widget.List) {
		for _, cr := range credits {
			l.Row(widget.Row{Key: cr.url, Title: cr.name(), Summary: cr.summary(), Arrow: true, OnClick: func() { c.OpenURL(cr.url) }})
		}
	})
}
