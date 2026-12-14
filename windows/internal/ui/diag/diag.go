// Package diag 是设置里的「诊断」：这台电脑上 Zeta 自己的运行日志（hub/runlog，能筛、能清空）和环境，各台设备上
// Claude Code 那边的日志（核心的 diag.*，见 docs/core.md「诊断」，点开看尾部）；「导出诊断包」把这些和这台电脑上 Zeta 的
// 诊断目录打成一个 zip，token、密码这类值先打码。同手机版设置里的诊断页，只是 Claude Code 的日志看的是远程设备。
package diag

import (
	"context"
	"fmt"
	"path"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/hub/diagbundle"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Device 是一台设备（Core 为 nil 时它的「连接」关着），Line 是环境信息的一行；诊断包由 hub/diagbundle 打。
type (
	Device = diagbundle.Device
	Line   = diagbundle.Line
)

// Options 是诊断页要的东西。
type Options struct {
	Devices func() []Device // 设置里的各台设备，按设置里的先后；主线程上调用
	Run     func(func())    // 在后台跑
	Post    func(func())    // 交回主线程跑（窗口的 Update）
	// Save 弹保存对话框把诊断包存下，返回存到哪；取消了是空的。阻塞，在后台调用。
	Save         func(name string, data []byte) (string, error)
	Env          func() []Line // 这台电脑上 Zeta 的环境（版本、Windows 版本、设备清单），放进诊断包；主线程上调用
	Dir          string        // 这台电脑上 Zeta 自己的诊断目录（设置目录的 diag：运行日志、崩溃记录、安装记录），里面的文件放进诊断包；空是没有
	Log          *runlog.Log   // Zeta 自己的运行日志；nil 时不列这一组
	Now          func() time.Time
	WrapLines    func() bool // 全局自动折行开关；nil 时默认开启
	SetWrapLines func(bool)
}

const timeout = 30 * time.Second

type device struct {
	loading bool
	loaded  bool
	files   []coreapi.DiagFile
	err     error
}

type file struct {
	received uint64 // 文件尾部最近一次读取结果的序号
	dev      Device
	f        coreapi.DiagFile
	loading  bool
	tail     coreapi.DiagTail
	err      error
	copiedAt time.Time
}

// Page 是诊断页。只在主线程上用。
type Page struct {
	o            Options
	devices      map[string]*device
	open         *file // 点开在看的，没有时为 nil
	log          logState
	wrapFallback bool

	exporting bool
	saved     string // 上次导出存到哪
	exportErr error
}

// New 建诊断页。
func New(o Options) *Page {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Page{o: o, devices: map[string]*device{}, wrapFallback: true}
}

func (p *Page) wrapLines() bool {
	if p.o.WrapLines != nil {
		return p.o.WrapLines()
	}
	return p.wrapFallback
}

func (p *Page) setWrapLines(on bool) {
	p.wrapFallback = on
	if p.o.SetWrapLines != nil {
		p.o.SetWrapLines(on)
	}
}

// Load 读一遍各台的日志清单（打开这一页、点「刷新」时）。「连接」关着的不读。
func (p *Page) Load() {
	for _, d := range p.o.Devices() {
		if d.Core != nil {
			p.loadDevice(d)
		}
	}
}

func (p *Page) state(id string) *device {
	s := p.devices[id]
	if s == nil {
		s = &device{}
		p.devices[id] = s
	}
	return s
}

func (p *Page) loadDevice(d Device) {
	s := p.state(d.ID)
	if s.loading {
		return
	}
	s.loading = true
	p.o.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		files, err := d.Core.DiagFiles(ctx)
		p.o.Post(func() {
			s.loading, s.loaded, s.err = false, true, err
			if err == nil {
				s.files = files
			}
		})
	})
}

func (p *Page) show(d Device, f coreapi.DiagFile) {
	p.open = &file{dev: d, f: f}
	p.reload()
}

func (p *Page) reload() {
	v := p.open
	if v == nil || v.loading {
		return
	}
	v.loading = true
	p.o.Run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		tail, err := v.dev.Core.ReadDiag(ctx, v.f.Path, true)
		p.o.Post(func() {
			v.loading, v.err = false, err
			v.received++
			if err == nil {
				v.tail = tail
			}
		})
	})
}

// Nested：在看文件或运行日志，Esc 先回到清单（交给 Back）。
func (p *Page) Nested() bool { return p.open != nil || p.log.open }

// Back 从看文件回到清单，没在看文件时从运行日志回到清单（设置页拿 Esc 的时候用）。
func (p *Page) Back() {
	if p.open != nil {
		p.open = nil
		return
	}
	p.log.open = false
}

// View 画诊断页：清单，或点开的那个文件、运行日志。
func (p *Page) View() {
	type route struct {
		file *file
		log  bool
	}
	ui.DynamicOn(viewstate.Bind(func() route { return route{p.open, p.log.open && p.o.Log != nil} }), func(r route) {
		switch {
		case r.file != nil:
			v := r.file
			type content struct {
				received         uint64
				loading, wrapped bool
			}
			ui.DynamicOn(viewstate.Bind(func() content { return content{v.received, v.loading, p.wrapLines()} }), func(content) { p.fileView() })
		case r.log:
			p.logView()
		default:
			p.groups()
		}
	})
}

// sameProblem 比较界面上显示的错误内容。
func sameProblem(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Error() == b.Error()
}

// changedGroup 保留父视图，在本组显示的数据变化时重新生成行。
func changedGroup[T any](read func() T, draw func(T), same func(T, T) bool) {
	value := ui.NewMemoFunc(viewstate.Bind(read), same)
	ui.Dynamic(func() { draw(value.Get()) })
}

func (p *Page) groups() {
	widget.HeaderWith(locales.DiagTitle(), nil, func() {
		widget.SmallButton(locales.CommonRefresh()).Disabled(viewstate.Bind(p.busy)).OnClick(viewstate.Action(p.Load))
	})
	widget.Body("diag", func() {
		if p.o.Log != nil {
			changedGroup(p.o.Log.Entries, func(entries []runlog.Entry) { p.runLogGroup(entries) }, slices.Equal)
		}
		if p.o.Env != nil {
			changedGroup(p.o.Env, func(lines []Line) { p.envGroup(lines) }, slices.Equal)
		}
		changedGroup(p.o.Devices, func(devices []Device) {
			if len(devices) == 0 {
				widget.Group("", "", func(l *widget.List) { l.Message(locales.DiagNoDevices()) })
			}
			for _, d := range devices {
				changedGroup(func() device { return *p.state(d.ID) }, func(device) {
					p.deviceGroups(d, len(devices) > 1)
				}, func(a, b device) bool {
					return a.loading == b.loading && a.loaded == b.loaded && sameProblem(a.err, b.err) && slices.Equal(a.files, b.files)
				})
			}
		}, slices.Equal)
		type exportState struct {
			busy  bool
			saved string
			err   error
		}
		ui.DynamicOn(viewstate.Bind(func() exportState { return exportState{p.exporting, p.saved, p.exportErr} }), func(exportState) { p.exportGroup() })
	})
}

func (p *Page) busy() bool {
	for _, s := range p.devices {
		if s.loading {
			return true
		}
	}
	return false
}

// deviceGroups 是一台设备的两组：对话进程的错误输出（在跑的、结束的），Claude Code 的调试日志。几台设备时组名带设备名。
func (p *Page) deviceGroups(d Device, named bool) {
	title := func(s string) string {
		if named {
			return locales.DiagNamedGroup(d.Name, s)
		}
		return s
	}
	s := p.state(d.ID)
	stderr := locales.DiagStderrFooter(finishedLimit)
	debug := locales.DiagDebugFooter(debugLimit)
	switch {
	case d.Core == nil:
		widget.Group(title(locales.DiagClaudeLogs()), "", func(l *widget.List) { l.Message(locales.DiagConnectionOff()) })
	case !s.loaded:
		widget.Group(title(locales.DiagClaudeLogs()), "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
	case s.err != nil:
		widget.Group(title(locales.DiagClaudeLogs()), "", func(l *widget.List) {
			widget.ErrorRow(l, locales.DiagDeviceLogsFailed(), s.err.Error(), func() { p.loadDevice(d) })
		})
	default:
		widget.Group(title(locales.DiagStderrGroup()), stderr, func(l *widget.List) {
			p.fileRows(l, d, s.files, locales.DiagStderrEmpty(), coreapi.DiagRunning, coreapi.DiagFinished)
		})
		for _, g := range debugGroups(s.files) {
			ui.Column().Key("debug/" + g.harness).Children(func() {
				widget.Group(title(g.title), debug, func(l *widget.List) {
					p.fileRows(l, d, g.files, locales.DiagDebugEmpty(), coreapi.DiagDebug)
				})
			})
		}
	}
}

type debugGroup struct {
	harness string
	title   string
	files   []coreapi.DiagFile
}

// debugGroups 按工具把调试日志分组：带工具名时按 Claude Code、Antigravity 等顺序分拆，没有工具名或为空时保留单个通用分组。
func debugGroups(files []coreapi.DiagFile) []debugGroup {
	byHarness := map[string][]coreapi.DiagFile{}
	var order []string
	for _, f := range files {
		if f.Kind != coreapi.DiagDebug {
			continue
		}
		if f.Harness != "" {
			if _, ok := byHarness[f.Harness]; !ok {
				order = append(order, f.Harness)
			}
		}
		byHarness[f.Harness] = append(byHarness[f.Harness], f)
	}
	if len(order) == 0 {
		return []debugGroup{{title: locales.DiagDebugGroup(), files: byHarness[""]}}
	}
	var out []debugGroup
	added := map[string]bool{}
	for _, h := range harnessdef.All {
		name := h.Name()
		if fs := byHarness[name]; len(fs) > 0 {
			out = append(out, debugGroup{harness: name, title: locales.DiagHarnessDebugGroup(h.DisplayName()), files: fs})
			added[name] = true
		}
	}
	for _, name := range order {
		if added[name] {
			continue
		}
		out = append(out, debugGroup{harness: name, title: locales.DiagHarnessDebugGroup(name), files: byHarness[name]})
	}
	if fs := byHarness[""]; len(fs) > 0 {
		out = append(out, debugGroup{title: locales.DiagDebugGroup(), files: fs})
	}
	return out
}

// 和核心里的份数一致（helper/diag.go），只用在说明里。
const (
	finishedLimit = 20
	debugLimit    = 30
)

func (p *Page) fileRows(l *widget.List, d Device, files []coreapi.DiagFile, empty string, kinds ...string) {
	n := 0
	for _, f := range files {
		if !contains(kinds, f.Kind) {
			continue
		}
		n++
		l.Row(widget.Row{Title: fileTitle(f), Summary: fileSummary(f, p.o.Now()), Arrow: true, Key: f.Path,
			OnClick: func() { p.show(d, f) }})
	}
	if n == 0 {
		l.Message(empty)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func fileTitle(f coreapi.DiagFile) string {
	if f.Kind == coreapi.DiagRunning {
		if f.Title != "" {
			return f.Title
		}
		return locales.DiagRunningConversation()
	}
	return path.Base(f.Path)
}

func fileSummary(f coreapi.DiagFile, now time.Time) string {
	return kindLabel(f.Kind) + " · " + sizeText(f.Size) + " · " + when(time.UnixMilli(f.Modified), now)
}

func kindLabel(kind string) string {
	switch kind {
	case coreapi.DiagRunning:
		return locales.DiagKindRunning()
	case coreapi.DiagFinished:
		return locales.DiagKindFinished()
	}
	return locales.DiagKindDebug()
}

func sizeText(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
}

func when(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	switch {
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format(locales.DiagWhenThisYear())
	}
	return t.Format(locales.DiagWhenOlder())
}

func (p *Page) fileView() {
	v := p.open
	k := widget.Of()
	wrapped := p.wrapLines()
	widget.HeaderWith(fileTitle(v.f), func() { p.open = nil }, func() {
		wrapLabel := locales.ChatWrapLines()
		if wrapped {
			wrapLabel = locales.ChatUnwrapLines()
		}
		widget.ToggleIconButton(widget.IconWrapText, wrapLabel, wrapped).Disabled(v.loading).OnClick(viewstate.Action(func() {
			wrapped = !wrapped
			p.setWrapLines(wrapped)
		}))
		widget.CopyIconButton(&v.copiedAt, locales.CommonCopy(), func() string { return v.tail.Text }, !v.loading && v.err == nil && v.tail.Text != "")
		widget.SmallButton(locales.CommonRefresh(), widget.ButtonHeight(widget.ControlMD)).Disabled(v.loading).OnClick(viewstate.Action(p.reload))
	})
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.MaxWidth(widget.PageWidth), style.AlignSelf(style.Center), style.Padding(8, 0, 16, 0), style.Gap(8)).
		Children(func() {
			info := v.dev.Name + " · " + v.f.Path
			if v.err == nil && !v.loading {
				info += " · " + sizeText(v.tail.Size)
				if v.tail.Truncated {
					info += " · " + locales.DiagTailTruncated()
				}
			}
			ui.Text(info).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(0, 32)).Selectable()
			switch {
			case v.loading && v.tail.Text == "":
				widget.Group("", "", func(l *widget.List) { widget.LoadingRow(l, locales.CommonLoading()) })
			case v.err != nil:
				widget.Group("", "", func(l *widget.List) {
					widget.ErrorRow(l, locales.DiagFileUnreadable(), v.err.Error(), p.reload)
				})
			case v.tail.Text == "":
				widget.Group("", "", func(l *widget.List) { widget.EmptyRow(l, locales.DiagEmptyFile()) })
			default:
				var box ui.Element
				if wrapped {
					box = ui.ScrollView().Key("diag-tail/"+v.f.Path).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Margin(0, 16)).Selectable()
				} else {
					box = ui.ScrollView().Style(style.Overflow(style.ScrollBoth), style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Margin(0, 16)).Key("diag-tail-nowrap/" + v.f.Path).Selectable()
				}
				widget.Surface{Shape: widget.ShapeBlock, Fill: k.CodeBody, Edge: k.CodeEdge}.Paint(box)
				box.Children(func() {
					el := ui.Text(v.tail.Text).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyXS), style.LineHeight(1.35), style.TextColor(k.Text), style.Padding(12, 16))
					if !wrapped {
						el.Style(style.NoWrap(true))
					}
				})
			}
		})
}
