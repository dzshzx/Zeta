package chatpage

import (
	"context"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pathAttach 是附件菜单「输入路径」的对话框（同 AttachPathDialogs.kt 的 PathAttachDialog）：填设备上的一个路径，
// 停下来一会儿就查它在不在、是文件还是文件夹，查到能读的才能引用（@路径，文件夹是 @路径/）。
type pathAttach struct {
	open    bool
	input   string
	checked string // 查过、正在查的输入
	scope   *async.Scope
	slot    *async.Slot
	result  pathResult
}

type pathResult struct {
	checking bool
	path     string // 归一化后的路径；能引用时不为空
	folder   bool
	problem  string // 不能引用的原因
}

var pathCheckDelay = 350 * time.Millisecond

var pathCheckResolve = resolvePath

func (a *Page) openPathDialog() {
	d := &a.path
	d.scope.Close()
	d.scope = a.scope.Child()
	d.slot = d.scope.Slot()
	d.open = true
	d.input = ""
	d.checked = ""
	d.result = pathResult{}
}

func (a *Page) pathDialog(p *chatPane) {
	d := &a.path
	if !d.open {
		return
	}
	ui.Watch(viewstate.Bind(func() string { return d.input }), func(_, _ string) { a.checkPath(p, d); viewstate.Refresh() })
	k := widget.Of()
	name := a.hub.Name(p.src.Backend)
	close := func() { d.open = false; d.scope.Close() }
	widget.Dialog(&d.open, func() {
		widget.DialogTitle(locales.PathDialogTitle(name), locales.PathDialogHint())
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, widget.DialogPadding, 4, widget.DialogPadding), s.Gap(6)).Children(func() {
			placeholder := strings.TrimRight(a.chatCwd(p), "/") + "/…"
			in := widget.InputWithEnd("path", &d.input, placeholder, locales.PathDialogPath(), false, func() {
				chatBranch(func() pathResult { return d.result }, func() {
					if label, color := pathKindLabel(k, d.result, d.input); label != "" {
						ui.Text(label).Style(s.FontSize(widget.SizeBodyS), s.TextColor(color), s.Padding(0, 4, 0, 0), s.NoShrink(true))
					}
				})
			}).OnSubmit(viewstate.Action(func() { a.attachPath(p) }))
			in.AutoFocus()
			chatBranch(func() string { return d.result.problem }, func() {
				if d.result.problem != "" {
					widget.InlineError(d.result.problem)
				}
			})
		})
		widget.ButtonBar(func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(close))
			widget.DialogButton(locales.PathDialogAttach(), widget.Recommend).Disabled(viewstate.Bind(func() bool { return d.result.path == "" })).
				OnClick(viewstate.Action(func() { a.attachPath(p) }))
		})
	}, close)
}

func pathKindLabel(k *widget.Colors, r pathResult, input string) (string, s.Color) {
	switch {
	case strings.TrimSpace(input) == "":
		return "", k.Text
	case r.checking:
		return locales.PathDialogChecking(), k.Secondary
	case r.path != "" && r.folder:
		return locales.PathDialogFolder(), k.PrimaryText
	case r.path != "":
		return locales.PathDialogFile(), k.PrimaryText
	case r.problem != "":
		return locales.PathDialogUnavailable(), k.Error
	}
	return "", k.Text
}

func (a *Page) checkPath(p *chatPane, d *pathAttach) {
	d.checked = d.input
	d.result = pathResult{}
	input := d.input
	if strings.TrimSpace(input) == "" {
		d.slot.Cancel()
		return
	}
	x, _ := a.hub.Host(p.src.Backend)
	path, ok := hostlink.NormalizePath(input, x.Home)
	if !ok {
		d.slot.Cancel()
		d.result.problem = locales.PathDialogNotAbsolute()
		if t := strings.TrimSpace(input); strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~") {
			d.result.problem = locales.PathDialogBadChars()
		}
		return
	}
	d.result.checking = true
	check := a.hub.PathChecker(p.src.Backend)
	d.slot.Debounce(pathCheckDelay, func(context.Context) func() {
		r := pathCheckResolve(check, path)
		return func() {
			d.result = r
		}
	})
}

// resolvePath 查 path，换成能不能引用和原因。
func resolvePath(check func(string) (hostlink.PathKind, error), path string) pathResult {
	kind, err := check(path)
	switch {
	case err != nil:
		return pathResult{problem: locales.PathDialogCheckError(err.Error())}
	case kind == hostlink.PathFolder:
		return pathResult{path: path, folder: true}
	case kind == hostlink.PathFile:
		return pathResult{path: path}
	case kind == hostlink.PathMissing:
		return pathResult{problem: locales.PathDialogMissing(path)}
	case kind == hostlink.PathDenied:
		return pathResult{problem: locales.PathDialogDenied(path)}
	}
	return pathResult{problem: locales.PathDialogCheckFailed()}
}

// attachPath 引用查好的路径，关上对话框；还没查好、不能引用时不动。
func (a *Page) attachPath(p *chatPane) {
	d := &a.path
	r := d.result
	if r.path == "" || d.input != d.checked {
		return
	}
	entry := hostlink.Reference(r.path, r.folder)
	p.att.EntryFile(entry, "")
	d.open = false
	d.scope.Close()
}

func (a *Page) chatCwd(p *chatPane) string {
	if p.state.Cwd != "" {
		return p.state.Cwd
	}
	return p.src.Session.Cwd
}
