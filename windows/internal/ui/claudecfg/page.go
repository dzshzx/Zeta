// Package claudecfg 是设置里一台设备上一种工具（Claude Code、Antigravity、Codex）的界面，做成能嵌进设置窗口的组件：工具页上的几组（新对话默认、
// 运行与版本、配置的入口），和点进去的各页（默认思考强度、记忆、Skills、MCP 服务器、Subagent、
// 工具权限）；另有整台主机一份的设置（Host，闲置超时）。只画、把操作经 helper/coreapi 交给那台的核心（config.*、system.*），要等设备的事放到后台，结果交回主线程再改状态。
package claudecfg

import (
	"context"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// Options 是嵌进来时要给的。
type Options struct {
	Core    *coreapi.Client // 这台设备的核心：配置（config.*）、主机设置（system.*）、CLI 版本（system.cli*）
	Harness string          // 配的是哪种工具（协议里的工具名），空是默认工具
	Cwd     string          // 这台设备的默认工作目录（记忆的默认项目、MCP 的本地配置按它找），空是那边的家目录
	Run     func(func())    // 在后台跑
	Post    func(func())    // 交回主线程跑（窗口的 Update）
	// CoreSettings 实时读取中枢缓存的这台主机核心设置（可为 nil，此时退回本页读回的快照）。
	CoreSettings func() (sessionproto.CoreSettings, bool)
	// OnCoreSettings 在本页成功读回或改写主机核心设置后通知外层同步缓存（可为 nil）。
	OnCoreSettings func(sessionproto.CoreSettings)
	// OpenZip 让用户选一个 Skill 的 ZIP，返回文件名和内容；取消时 name 为空。nil 时用系统的文件对话框。
	OpenZip        func() (name string, data []byte, err error)
	OnDefaultModel func(string) // 成功保存默认模型后通知聊天菜单；可以为 nil
	OnCLIChanged   func()       // 安装或更新 CLI 成功后通知外层清掉旧模型目录缓存；可以为 nil
	// Describe 是这台设备上工具 name 的描述（hub.Hub 的 Harness，叫法是源语言），每次用时调，那台的核心换了描述也跟着变
	Describe func(name string) sessionproto.HarnessInfo
	// WrapLines / SetWrapLines：全局控制文档预览代码块与纯文本编辑框的自动折行开关；未提供时回退默认开启。
	WrapLines    func() bool
	SetWrapLines func(bool)
}

// Model 是默认模型下拉的一项，直接复用 hub/chat.ModelChoice，消除与中枢之间的重复结构拷贝。
type Model = chat.ModelChoice

// ModelSourceKind 是这台设备的模型从哪来，决定默认模型下拉和思考强度页怎么列。
type ModelSourceKind int

const (
	ModelSourceUnknown ModelSourceKind = iota // 还不知道（没连上、正在读、读不到）：默认模型不能改
	ModelSourceHarness                        // Claude Code（账号）：清单是 Claude Code 报的或常用的别名，「默认」是它内置的默认
	ModelSourceRelay                          // 中转：清单是中转报的具体 ID
)

// SetModelChoices 换上默认模型下拉的选项（Older 的收进「更多模型」）、模型来源和是否还在读清单，同时刷新双模型编排可选基础模型。
func (p *Page) SetModelChoices(models []Model, src ModelSourceKind, pending bool) {
	p.models, p.modelSource, p.modelsPending = models, src, pending
	p.modelsGen++
	p.orchModels = cfg.OrchestratorModels(models)
	p.agentModels = cfg.AgentModels(p.harness(), models)
}

func (p *Page) modelSourceName() string {
	switch p.modelSource {
	case ModelSourceHarness:
		return cfg.ModelSourceHarness
	case ModelSourceRelay:
		return cfg.ModelSourceRelay
	default:
		return cfg.ModelSourceUnknown
	}
}

func (p *Page) effortConfig(d coreapi.Defaults) cfg.EffortConfig {
	h := p.harness()
	c := &p.effortCache
	if c.valid &&
		c.modelsGen == p.modelsGen &&
		c.modelSource == p.modelSource &&
		c.effortMode == h.Caps.Effort &&
		c.effortStandalone == h.Caps.EffortStandalone &&
		slices.Equal(c.effortLevels, h.Caps.EffortLevels) &&
		sameModelEffortRules(c.modelEfforts, h.ModelEfforts) &&
		c.model == d.Model &&
		c.effort == d.Effort &&
		slices.Equal(c.efforts, d.Efforts) {
		return c.value
	}
	ec := cfg.BuildEffortConfig(h, p.modelSourceName(), p.models, d)
	*c = effortConfigCache{
		valid:            true,
		modelsGen:        p.modelsGen,
		modelSource:      p.modelSource,
		effortMode:       h.Caps.Effort,
		effortStandalone: h.Caps.EffortStandalone,
		effortLevels:     slices.Clone(h.Caps.EffortLevels),
		modelEfforts:     cloneModelEffortRules(h.ModelEfforts),
		model:            d.Model,
		effort:           d.Effort,
		efforts:          slices.Clone(d.Efforts),
		value:            ec,
	}
	return ec
}

type effortConfigCache struct {
	valid            bool
	modelsGen        uint64
	modelSource      ModelSourceKind
	effortMode       string
	effortStandalone bool
	effortLevels     []string
	modelEfforts     []sessionproto.HarnessModelEffort
	model            string
	effort           string
	efforts          []coreapi.ModelEffort
	value            cfg.EffortConfig
}

func sameModelEffortRules(a, b []sessionproto.HarnessModelEffort) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Match != b[i].Match || !slices.Equal(a[i].Levels, b[i].Levels) {
			return false
		}
	}
	return true
}

func cloneModelEffortRules(in []sessionproto.HarnessModelEffort) []sessionproto.HarnessModelEffort {
	if len(in) == 0 {
		return nil
	}
	out := make([]sessionproto.HarnessModelEffort, len(in))
	for i, r := range in {
		out[i] = sessionproto.HarnessModelEffort{Match: r.Match, Levels: slices.Clone(r.Levels)}
	}
	return out
}

// 子页。
type view int

const (
	viewEffort view = iota + 1
	viewMemory
	viewDocument
	viewSkills
	viewMcp
	viewMcpServer
	viewAgents
	viewAgent
	viewPermissions
	viewPermServer
	viewAgySettings
	viewPlugins
	viewHooks
	viewSidecars
)

type stackEntry struct {
	view  view
	scope *async.Scope
}

// Page 是一台设备上的这部分界面的状态。
type Page struct {
	opts         Options
	scope        *async.Scope // 页面级作用域：承载已提交的写/删操作，不随子页关闭取消
	stack        []stackEntry // 点进去的子页，最后一个在显示
	wrapFallback bool

	defaults        *coreapi.Defaults
	defaultsErr     string
	defaultsSlot    *async.Slot
	coreSettings    *sessionproto.CoreSettings
	settingsWorking bool                    // 正在改主机核心设置（自动标题、压缩时机）
	models          []Model                 // 默认模型下拉的选项（SetModelChoices）
	modelsGen       uint64                  // models 每次更新递增，用于默认思考强度投影缓存命中判定
	orchModels      []cfg.OrchestratorModel // 双模型编排可选基础模型（SetModelChoices 同步派生）
	agentModels     []cfg.AgentModel        // 子代理可选的具体模型及强度
	effortCache     effortConfigCache       // 默认思考强度投影按输入缓存，避免即时模式每帧重算
	modelSource     ModelSourceKind         // 模型从哪来
	modelsPending   bool                    // 还在读设备的模型清单
	working         bool                    // 正在改新对话默认
	compactWorking  bool                    // 正在同步自动压缩开关
	claude          claudeState

	notice *notice

	memory   memoryState
	doc      documentState
	skills   skillsState
	mcp      mcpState
	agents   agentsState
	perm     permState
	agySet   agySettingsState
	plugins  pluginsState
	hooks    hooksState
	sidecars sidecarsState
}

type notice struct {
	title, message string
	open           bool
}

// New 建这台设备的页面状态；嵌进设备页时先调 Load。
func New(opts Options) *Page {
	if opts.OpenZip == nil {
		opts.OpenZip = openZipDialog
	}
	p := &Page{opts: opts, wrapFallback: true}
	p.scope = async.NewScope(async.FromRunPost(
		func(fn func()) { p.opts.Run(fn) },
		func(fn func()) { p.opts.Post(fn) },
	))
	p.defaultsSlot = p.scope.Slot()
	return p
}

func (p *Page) wrapLines() bool {
	if p.opts.WrapLines != nil {
		return p.opts.WrapLines()
	}
	return p.wrapFallback
}

func (p *Page) setWrapLines(on bool) {
	p.wrapFallback = on
	if p.opts.SetWrapLines != nil {
		p.opts.SetWrapLines(on)
	}
}

// Load 读这种工具的新对话默认（可能在那边的终端里改过）和 CLI 版本（设备首页的工具列表读过就不再读）：打开工具页时调。
func (p *Page) Load() {
	p.RefreshDefaults()
	p.LoadCLI()
}

// RefreshDefaults 重读生效的远端默认值与核心主机设置；较早的读取或写入回包不能覆盖它。
func (p *Page) RefreshDefaults() {
	p.defaults, p.defaultsErr = nil, ""
	p.defaultsSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		dd, err := cfg.ReadDefaults(ctx, p.opts.Core, p.opts.Cwd)
		return func() {
			if err != nil {
				p.defaultsErr = err.Error()
				return
			}
			d := dd.Defaults
			cs := dd.CoreSettings
			p.defaults = &d
			p.coreSettings = &cs
			if p.opts.OnCoreSettings != nil {
				p.opts.OnCoreSettings(cs)
			}
		}
	})
}

func (p *Page) currentCoreSettings() (sessionproto.CoreSettings, bool) {
	if p.opts.CoreSettings != nil {
		if cs, ok := p.opts.CoreSettings(); ok {
			return cs, true
		}
	}
	if p.coreSettings != nil {
		return *p.coreSettings, true
	}
	return sessionproto.CoreSettings{
		DefaultHarness: sessionproto.NormalizeHarness(""),
		AutoTitle:      true,
		IdleMinutes:    sessionproto.DefaultIdleMinutes,
	}, false
}

func (p *Page) updateCoreSettings(patch sessionproto.CoreSettingsPatch) {
	if p.settingsWorking || p.opts.Core == nil {
		return
	}
	p.settingsWorking = true
	p.async(func(ctx context.Context) func() {
		snap, err := p.opts.Core.SetSettings(ctx, patch)
		return func() {
			p.settingsWorking = false
			if err != nil {
				p.failed(locales.ClaudecfgChangeFailed(), err)
				return
			}
			cs := snap
			p.coreSettings = &cs
			if p.opts.OnCoreSettings != nil {
				p.opts.OnCoreSettings(cs)
			}
		}
	})
}

// Open 是有子页在显示：设备页这时改画 SubPage。
func (p *Page) Open() bool { return len(p.stack) > 0 }

// Back 关闭当前子页（有未保存改动时先弹放弃确认）并返回 true；没有打开子页时返回 false。
func (p *Page) Back() bool {
	if len(p.stack) == 0 {
		return false
	}
	switch p.top() {
	case viewDocument:
		p.leaveDocument()
	case viewAgent:
		p.leaveAgent()
	case viewAgySettings:
		p.leaveAgySettings()
	default:
		p.back()
	}
	return true
}

func (p *Page) harness() sessionproto.HarnessInfo {
	return p.opts.Describe(sessionproto.NormalizeHarness(p.opts.Harness))
}

// timeout 是一次操作最多等多久（健康检查、取工具清单要跑 claude 或连服务器，那边自己也有时限）。
const (
	timeout          = cfg.SlowCallTimeout
	cliActionTimeout = cfg.CLIActionTimeout
)

func (p *Page) async(work func(ctx context.Context) func()) {
	p.scope.GoTimeout(timeout, work)
}

func (p *Page) asyncTimeout(d time.Duration, work func(ctx context.Context) func()) {
	p.scope.GoTimeout(d, work)
}

func (p *Page) say(title, message string) {
	p.notice = &notice{title: title, message: message, open: true}
}

func (p *Page) failed(title string, err error) {
	p.say(title, err.Error())
}

func (p *Page) push(v view) *async.Scope {
	sc := p.scope.Child()
	p.stack = append(p.stack, stackEntry{view: v, scope: sc})
	return sc
}

func (p *Page) back() {
	if len(p.stack) > 0 {
		top := p.stack[len(p.stack)-1]
		p.stack = p.stack[:len(p.stack)-1]
		top.scope.Close()
	}
}

// backScope 只在当前栈顶仍是发起操作时的同一轮子页作用域时返回上一页，避免用户离开后晚到的回调退错页。
func (p *Page) backScope(sc *async.Scope) {
	if len(p.stack) > 0 && p.stack[len(p.stack)-1].scope == sc {
		p.back()
	}
}

func (p *Page) top() view {
	if len(p.stack) == 0 {
		return 0
	}
	return p.stack[len(p.stack)-1].view
}

func (p *Page) topScope() *async.Scope {
	if len(p.stack) == 0 {
		return p.scope
	}
	return p.stack[len(p.stack)-1].scope
}

// SubPage 画正在显示的子页（带标题和返回），占满设备页的位置。
func (p *Page) SubPage(c *ui.Context) {
	switch p.top() {
	case viewEffort:
		p.effortPage(c)
	case viewMemory:
		p.memoryPage(c)
	case viewDocument:
		p.documentPage(c)
	case viewSkills:
		p.skillsPage(c)
	case viewMcp:
		p.mcpPage(c)
	case viewMcpServer:
		p.mcpServerPage(c)
	case viewAgents:
		p.agentsPage(c)
	case viewAgent:
		p.agentPage(c)
	case viewPermissions:
		p.permissionsPage(c)
	case viewPermServer:
		p.permServerPage(c)
	case viewAgySettings:
		p.agySettingsPage(c)
	case viewPlugins:
		p.pluginsPage(c)
	case viewHooks:
		p.hooksPage(c)
	case viewSidecars:
		p.sidecarsPage(c)
	}
	p.noticeDialog(c)
}

func (p *Page) noticeDialog(c *ui.Context) { drawNotice(c, &p.notice) }

func drawNotice(c *ui.Context, n **notice) {
	if *n == nil {
		return
	}
	widget.Alert(c, &(*n).open, (*n).title, (*n).message, widget.Action{Label: locales.ClaudecfgOK(), Style: widget.Recommend})
	if !(*n).open {
		*n = nil
	}
}

func pageTitle(c *ui.Context, title string, back func(), actions func()) {
	widget.HeaderWith(c, title, back, actions)
}

func body(c *ui.Context, key string, fn func()) {
	widget.Body(c, key, fn)
}

func item(l *widget.List, label, summary string, fn func()) {
	l.Row(widget.Row{Title: label, Summary: summary, End: fn})
}

func valueItem(l *widget.List, label, value string) {
	l.Row(widget.Row{Title: label, Value: value})
}

func entry(l *widget.List, key, label, summary, value string, enabled bool, open func()) {
	r := widget.Row{Key: key, Title: label, Summary: summary, Value: value, Arrow: true}
	if enabled {
		r.OnClick = open
	}
	l.Row(r).Label(locales.ClaudecfgOpenEntry(label))
}

func emptyRow(l *widget.List, title, summary string) {
	if summary == "" {
		widget.EmptyRow(l, title)
		return
	}
	l.Row(widget.Row{Title: title, Summary: summary})
}

func loadingRow(l *widget.List, text string) {
	widget.LoadingRow(l, text)
}

func choice(c *ui.Context, key, name string, labels []string, selected int, disabled bool, pick func(int)) {
	widget.SelectMenu(c, key, name, labels, selected, disabled, pick)
}

func muted(c *ui.Context, text string) ui.Element {
	return widget.Footnote(c, text).Padding(0, 32, 12, 32)
}

func field(l *widget.List, key string, value *string, label, placeholder string, disabled bool) ui.Element {
	c := l.Context()
	var in ui.Element
	l.Block(func() {
		widget.FormField(c, label, "", "", func() {
			in = widget.LineInput(c.Key(key), value, 1).Placeholder(placeholder).Label(label).Disabled(disabled)
		})
	})
	return in
}

func area(c *ui.Context, value *string, minLines, maxLines int) ui.Element {
	return widget.TextArea(c, value, minLines, maxLines).LineHeight(1.5)
}

func dialog(c *ui.Context, open *bool, title string, fn, buttons func()) {
	widget.Dialog(c, open, func() {
		widget.DialogTitle(c, title, "")
		ui.Column(c).FillWidth().Padding(0, widget.DialogPadding, 8, widget.DialogPadding).Gap(12).Children(fn)
		widget.ButtonBar(c, buttons)
	})
}

func labeled(c *ui.Context, label string, fn func()) {
	ui.Row(c).FillWidth().MinHeight(40).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(widget.SizeBodyM).TextColor(widget.Of(c).Text).Grow(1)
		fn()
	})
}

func problemText(c *ui.Context, text string) ui.Element {
	return ui.Box(c).FillWidth().Children(func() {
		widget.InlineError(c, text)
	})
}

func alert(c *ui.Context, open *bool, title, message string, last widget.Style, labels ...string) int {
	actions := make([]widget.Action, len(labels))
	for i, l := range labels {
		actions[i] = widget.Action{Label: l}
	}
	if len(actions) > 0 {
		actions[len(actions)-1].Style = last
	}
	return widget.Alert(c, open, title, message, actions...)
}
