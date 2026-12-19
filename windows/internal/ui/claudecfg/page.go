// Package claudecfg 是设置里一台设备上一种工具（Claude Code、Antigravity、Codex）的界面，做成能嵌进设置窗口的组件：工具页上的几组（新对话默认、
// 运行与版本、配置的入口），和点进去的各页（默认思考强度、记忆、Skills、MCP 服务器、Subagent、
// 工具权限）；另有整台主机一份的设置（Host，闲置超时）。只画、把操作经 helper/coreapi 交给那台的核心（config.*、system.*），要等设备的事放到后台，结果交回主线程再改状态。
package claudecfg

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Options 是嵌进来时要给的。
type Options struct {
	Core     *coreapi.Client // 这台设备的核心：配置（config.*）、主机设置（system.*）、CLI 版本（system.cli*）
	Harness  string          // 配的是哪种工具（协议里的工具名），空是默认工具
	Cwd      string          // 这台设备的默认工作目录（记忆的默认项目、MCP 的本地配置按它找），空是那边的家目录
	Run      func(func())    // 在后台跑
	Post     func(func())    // 交回主线程跑（窗口的 Update）
	Settings hub.CoreSettingsBinding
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
	defaultsErr     error
	defaultsSlot    *async.Slot
	coreSettings    *sessionproto.CoreSettings
	settingsWorking bool                    // 正在改主机核心设置（压缩时机）
	models          []Model                 // 默认模型下拉的选项（SetModelChoices）
	modelsGen       uint64                  // models 每次更新递增，用于默认思考强度投影缓存命中判定
	orchModels      []cfg.OrchestratorModel // 双模型编排可选基础模型（SetModelChoices 同步派生）
	agentModels     []cfg.AgentModel        // 子代理可选的具体模型及强度
	effortCache     effortConfigCache       // 默认思考强度投影按输入缓存，避免即时模式每帧重算
	modelSource     ModelSourceKind         // 模型从哪来
	modelsPending   bool                    // 还在读设备的模型清单
	working         bool                    // 正在改新对话默认
	compactWorking  bool                    // 正在同步自动压缩开关
	compactSyncGen  uint64                  // 自动压缩写回结束后递增，确保同步报错时开关能恢复原状态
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
	title   func() string
	message func() string
	err     error
	open    bool
}

func (n *notice) titleText() string {
	return clientlocales.Now(n.title)
}

func (n *notice) bodyText() string {
	if n.err != nil {
		return clientlocales.ErrorText(n.err)
	}
	return clientlocales.Now(n.message)
}

func errNotice(title func() string, err error) *notice {
	return &notice{title: title, err: err, open: true}
}

func msgNotice(title, message func() string) *notice {
	return &notice{title: title, message: message, open: true}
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

// ForCwd 进入工具页时按当前工作目录选择配置。保留已打开编辑器所绑定的项目。
func (p *Page) ForCwd(cwd string) *Page {
	if p.opts.Cwd == cwd || p.Open() {
		return p
	}
	opts := p.opts
	opts.Cwd = cwd
	return New(opts)
}

// Load 读这种工具的新对话默认（可能在那边的终端里改过）和 CLI 版本（设备首页的工具列表读过就不再读）：打开工具页时调。
func (p *Page) Load() {
	p.RefreshDefaults()
	p.LoadCLI()
}

// RefreshDefaults 重读生效的远端默认值与核心主机设置；较早的读取或写入回包不能覆盖它。
func (p *Page) RefreshDefaults() {
	p.defaults, p.defaultsErr = nil, nil
	finishRead := p.opts.Settings.BeginRead()
	p.defaultsSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		defaults, settings, err := cfg.ReadDefaults(ctx, p.opts.Core)
		return func() {
			if err != nil {
				p.defaultsErr = err
				return
			}
			cs, valid := finishRead(settings)
			if !valid {
				return
			}
			p.defaults = &defaults
			p.coreSettings = &cs
		}
	})
}

func (p *Page) currentCoreSettings() (sessionproto.CoreSettings, bool) {
	if cs, ok := p.opts.Settings.Current(); ok {
		return cs, true
	}
	if p.coreSettings != nil {
		return *p.coreSettings, true
	}
	return sessionproto.DefaultCoreSettings(""), false
}

func (p *Page) updateCoreSettings(patch sessionproto.CoreSettingsPatch) {
	if p.settingsWorking || p.opts.Core == nil {
		return
	}
	p.settingsWorking = true
	finishWrite := p.opts.Settings.BeginWrite()
	p.async(func(ctx context.Context) func() {
		snap, err := p.opts.Core.SetSettings(ctx, patch)
		return func() {
			p.settingsWorking = false
			if err != nil {
				p.failed(locales.ClaudecfgChangeFailed, err)
				return
			}
			if current, ok := finishWrite(snap); ok {
				p.coreSettings = &current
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

// descriptor 跟随核心报告的工具能力；未变的描述继续使用当前的设置控件。
func (p *Page) descriptor() *ui.Memo[sessionproto.HarnessInfo] {
	return ui.NewMemoFunc(viewstate.Bind(p.harness), func(a, b sessionproto.HarnessInfo) bool { return reflect.DeepEqual(a, b) })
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

func (p *Page) say(title, message func() string) {
	p.notice = msgNotice(title, message)
}

func (p *Page) failed(title func() string, err error) {
	p.notice = errNotice(title, err)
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
func (p *Page) SubPage() {
	type state struct {
		page     view
		scope    *async.Scope
		controls any
	}
	descriptor := p.descriptor()
	ui.Dynamic(func() {
		descriptor.Get()
		ui.DynamicOn(viewstate.Bind(func() state {
			return state{p.top(), p.topScope(), p.pageControls()}
		}), func(state) { p.subPage() })
	})
	p.noticeDialog()
}

// pageControls 返回会改变当前页面结构和菜单内容的状态。输入框自己的文字由信号保持。
func (p *Page) pageControls() any {
	switch p.top() {
	case viewEffort:
		return struct {
			defaults *coreapi.Defaults
			err      string
			models   uint64
			busy     bool
		}{p.defaults, clientlocales.ErrorText(p.defaultsErr), p.modelsGen, p.working}
	case viewMemory:
		m := &p.memory
		return struct {
			data    *coreapi.Memory
			project string
			load    loadKey
			working bool
		}{m.data, m.project, m.load.key(), m.working}
	case viewDocument:
		d := &p.doc
		return struct {
			version                                                        string
			preview, loading, saving, conflict, leaving, deleting, wrapped bool
		}{d.sha, d.preview, d.loading, d.saving, d.conflict, d.leaving, d.deleting, p.wrapLines()}
	case viewSkills:
		s := &p.skills
		return struct {
			data      *coreapi.Skills
			load      loadKey
			importing bool
			working   bool
			scope     *async.Scope
			pending   *pendingZip
			deleting  *coreapi.Skill
			deleteAsk bool
			showing   *notice
		}{s.data, s.load.key(), s.importing, s.working, s.scope, s.pending, s.deleting, s.deleteAsk, s.showing}
	case viewMcp, viewMcpServer:
		m := &p.mcp
		return struct {
			load                                                                               loadKey
			status                                                                             *coreapi.McpStatus
			budget                                                                             *coreapi.McpToolBudget
			tools                                                                              uint64
			kind, problem, statusErr, toolsErr                                                 string
			adding, editingToken, removing, busy, formBusy, checking, toolsBusy, budgetLoading bool
		}{m.load.key(), m.status, m.budget, m.toolsRead, m.form.typ, clientlocales.ErrorText(m.form.problem), clientlocales.ErrorText(m.statusErr), clientlocales.ErrorText(m.toolsErr),
			m.adding, m.tokenOpen, m.removing, m.working, m.form.working, m.checking, m.toolsBusy, m.budgetLoading}
	case viewAgents:
		return p.agents.load.key()
	case viewAgent:
		a := &p.agents
		d := &a.draft
		var selected []string
		for _, tool := range d.builtins {
			if d.checked[tool.Value] {
				selected = append(selected, tool.Value)
			}
		}
		return struct {
			models                              uint64
			model, effort, tools, problem       string
			saving, allTools, leaving, deleting bool
		}{p.modelsGen, d.model, d.effort, strings.Join(selected, "\x00"), clientlocales.ErrorText(a.problem), a.saving, d.allTools, a.leaving, a.delete}
	case viewPermissions, viewPermServer:
		return p.permissionControls()
	case viewAgySettings:
		a := &p.agySet
		return struct {
			load                                                     loadKey
			data                                                     *coreapi.AgySettings
			models                                                   uint64
			policy, planner, executor, plannerEffort, executorEffort string
			working, leaving, clearProxyPass                         bool
		}{a.load.key(), a.data, p.modelsGen, a.artifactReviewPolicy, a.plannerModel, a.executorModel, a.plannerEffort, a.executorEffort, a.working, a.leaving, a.clearProxyPass}
	case viewPlugins:
		s := &p.plugins
		return struct {
			load                      loadKey
			working, adding, deleting bool
			problem                   string
			target                    *coreapi.AgyPlugin
		}{s.load.key(), s.working, s.addOpen, s.removeAsk, clientlocales.ErrorText(s.addProblem), s.removing}
	case viewHooks:
		h := &p.hooks
		return struct {
			load                       loadKey
			working, editing, deleting bool
			event, scope, problem      string
			target                     *coreapi.AgyHookEntry
		}{
			h.load.key(), h.working, h.editOpen, h.deleteAsk, h.draft.Event, h.draft.Scope, clientlocales.ErrorText(h.editProblem), h.deleting,
		}
	case viewSidecars:
		return struct {
			load    loadKey
			working bool
		}{p.sidecars.load.key(), p.sidecars.working}
	default:
		return nil
	}
}

func (p *Page) subPage() {
	switch p.top() {
	case viewEffort:
		p.effortPage()
	case viewMemory:
		p.memoryPage()
	case viewDocument:
		p.documentPage()
	case viewSkills:
		p.skillsPage()
	case viewMcp:
		p.mcpPage()
	case viewMcpServer:
		p.mcpServerPage()
	case viewAgents:
		p.agentsPage()
	case viewAgent:
		p.agentPage()
	case viewPermissions:
		p.permissionsPage()
	case viewPermServer:
		p.permServerPage()
	case viewAgySettings:
		p.agySettingsPage()
	case viewPlugins:
		p.pluginsPage()
	case viewHooks:
		p.hooksPage()
	case viewSidecars:
		p.sidecarsPage()
	}
}

func (p *Page) noticeDialog() { drawNotice(&p.notice) }

func drawNotice(n **notice) {
	drawNoticeWith(n, locales.ClaudecfgOK)
}

func drawNoticeWith(n **notice, label func() string) {
	c := ui.Current()
	type key struct {
		notice *notice
		locale string
	}
	ui.DynamicOn(viewstate.Bind(func() key {
		return key{notice: *n, locale: c.Locale()}
	}), func(k key) {
		shown := k.notice
		if shown == nil {
			return
		}
		done := func() {
			if *n == shown {
				*n = nil
			}
		}
		widget.AlertWithDismiss(&shown.open, shown.titleText(), shown.bodyText(), done,
			widget.Action{Label: label(), Style: widget.Recommend, Run: done})
	})
}

func item(l *widget.List, label, summary string, fn func()) {
	l.Row(widget.Row{Title: label, Summary: summary, End: fn})
}

// itemSwitch 切换列表项的副本，实际配置由调用方提交，保存期间由页面禁用。
func itemSwitch(label string, on, disabled bool, set func(bool)) ui.Element {
	return widget.Switch(&on).Label(label).Disabled(disabled).OnChange(viewstate.Action(func() { set(on) }))
}

// deleteItemButton 用条目名区分同一列表中的多个删除按钮。
func deleteItemButton(name string, disabled bool, ask func()) ui.Element {
	return widget.SmallDangerButton(locales.CommonDelete()).Label(locales.ClaudecfgDeleteItem(name)).Disabled(disabled).OnClick(viewstate.Action(ask))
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

func muted(text string) ui.Element {
	return widget.Footnote(text).Style(s.Padding(0, 32, 12, 32))
}

func area(value *string, minLines, maxLines int) *ui.TextAreaElement {
	in := widget.TextArea(value, minLines, maxLines)
	in.Style(s.LineHeight(1.5))
	return in
}

// 提交时禁用两侧操作，成功后由调用方关闭，失败时保留草稿和错误提示。
func submitButtons(open *bool, busy bool, label, busyLabel string, submit func()) {
	widget.DialogButton(locales.CommonCancel(), widget.Plain).Disabled(busy).OnClick(viewstate.Action(func() { *open = false }))
	if busy {
		label = busyLabel
	}
	widget.DialogButton(label, widget.Recommend).Disabled(busy).OnClick(viewstate.Action(submit))
}

func labeled(label string, fn func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(widget.SizeBodyM), s.TextColor(widget.Of().Text), s.Grow(1))
		fn()
	})
}

func problemText(err error) ui.Element {
	return ui.Box().Style(s.Width(s.Fill)).Children(func() {
		widget.InlineError(clientlocales.ErrorText(err))
	})
}
