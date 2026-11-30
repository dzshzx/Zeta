package chatpage

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
)

// modelSource 对应一台设备的一个工具（claude 或 agy）的模型来源：那台的连接和账号设置的一个版本（current）。同一来源到期重查时原地换上新清单，
// 换了连接或账号设置就换新对象，旧请求只能写回旧对象。只在主线程上读写，后台读到的经 a.async 交回主线程再写。
type modelSource struct {
	remote   *hub.Remote
	tool     string
	revision uint64
	key      string // 输入栏模型菜单的键
	ready    bool
	pending  bool
	catalog  coreapi.ModelCatalog
	relay    []chat.ModelOption // catalog 里中转报的模型，读到时换好
	harness  *harnessModels
	probe    bool
	readAt   time.Time
	gen      uint64 // 可选的模型每变一次加一，设备页据此判断要不要重新交给配置页
}

// harnessModels 是工具报的模型清单和分好的两层（chat.SplitModels）。同一来源定期重查时保留；
// 查到过中转后换新的，之后回到订阅账号不沿用以前对话报的。
type harnessModels struct{ list, latest, older []chat.ModelOption }

const (
	modelsTimeout = hub.ModelsTimeout
	modelsTTL     = hub.ModelsTTL
)

func modelListKey(id, tool string) string {
	return hub.ModelListKey(id, tool)
}

// current 是 s 还对应 r 现在的连接和账号设置。
func (s *modelSource) current(r *hub.Remote) bool {
	return s != nil && s.remote == r && s.revision == r.AccountsFor(s.tool).ModelRevision()
}

func (s *modelSource) reuse(now time.Time, reopen bool) bool {
	if s.pending {
		return true
	}
	if reopen && (!s.ready || s.catalog.Relay != "") {
		return false
	}
	return hub.ModelCatalogFresh(s.ready, s.catalog, s.readAt, now)
}

func (a *Page) modelSource(id string, r *hub.Remote, reopen bool) *modelSource {
	return a.modelSourceFor(id, sessionproto.HarnessClaude, r, reopen)
}

func (a *Page) modelSourceFor(id, tool string, r *hub.Remote, reopen bool) *modelSource {
	h := sessionproto.NormalizeHarness(tool)
	listKey := modelListKey(id, h)
	if r == nil {
		delete(a.modelLists, listKey)
		return nil
	}
	s := a.modelLists[listKey]
	switch {
	case !s.current(r):
		s = &modelSource{remote: r, tool: h, revision: r.AccountsFor(h).ModelRevision(), harness: &harnessModels{}}
		s.key = fmt.Sprintf("model/%s/%p", listKey, s)
		if a.modelLists == nil {
			a.modelLists = map[string]*modelSource{}
		}
		a.modelLists[listKey] = s
	case s.reuse(a.now(), reopen):
		return s
	case s.catalog.Relay != "":
		s.harness = &harnessModels{}
	}
	a.readCatalog(s)
	return s
}

// readCatalog 在后台重读 s 的模型来源；读的期间照旧用上次读到的。
func (a *Page) readCatalog(s *modelSource) {
	s.pending = true
	core := s.remote.CoreFor(s.tool)
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
		defer cancel()
		catalog, err := core.ModelCatalog(ctx)
		return func() { s.setCatalog(catalog, err, a.now()) }
	})
}

func (s *modelSource) setCatalog(catalog coreapi.ModelCatalog, err error, at time.Time) {
	s.catalog = catalog
	s.ready, s.pending, s.readAt = hub.ModelCatalogReady(catalog, err), false, at
	s.relay = nil
	// 中转报的就是具体 ID，它对应的完整 ID 就是它自己（同手机版），之后和 Claude Code 的清单一样按 FullID 取
	opts := chat.CatalogModelOptions(catalog.Models)
	if catalog.Relay != "" {
		s.relay = opts
	} else if sessionproto.NormalizeHarness(s.tool) == sessionproto.HarnessAgy && len(opts) > 0 && len(s.harness.list) == 0 {
		s.setHarness(opts)
	}
	s.gen++
}

// setHarness 换上 Claude Code 报的清单，清单变了才重新分层。
func (s *modelSource) setHarness(list []chat.ModelOption) {
	h := s.harness
	if slices.EqualFunc(h.list, list, func(a, b chat.ModelOption) bool {
		return a.Value == b.Value && a.DisplayName == b.DisplayName && a.Description == b.Description &&
			a.ResolvedModel == b.ResolvedModel && slices.Equal(a.SupportedEffortLevels, b.SupportedEffortLevels)
	}) {
		return
	}
	h.list = list
	h.latest, h.older = chat.SplitModels(list)
	s.gen++
}

// useConversation 只在这份对话状态与当前模型来源相符时使用工具报的清单。
func (s *modelSource) useConversation(p *chatPane) {
	if s == nil || p.tool() != sessionproto.NormalizeHarness(s.tool) {
		return
	}
	if p.harness == nil {
		p.harness = s.harness
	}
	if s.ready && s.catalog.Relay == "" && p.harness == s.harness && len(p.state.Models) > 0 {
		s.setHarness(p.state.Models)
	}
}

func (s *modelSource) available() bool {
	return s != nil && s.ready && s.remote.AccountsFor(s.tool).Working() == ""
}

// choices 是可选的模型，分两层：复用 hub/chat.ResolveModelOptions。
func (s *modelSource) choices() (latest, older []chat.ModelOption) {
	if s == nil || !s.ready {
		return nil, nil
	}
	if s.catalog.Relay != "" {
		return s.relay, nil
	}
	if len(s.harness.list) > 0 {
		return s.harness.latest, s.harness.older
	}
	return chat.ResolveModelOptions(s.catalog, nil, s.tool)
}

func deviceModelChoices(s *modelSource) []claudecfg.Model {
	latest, older := s.choices()
	built := chat.BuildModelChoices(latest, older)
	out := make([]claudecfg.Model, len(built))
	for i, m := range built {
		out[i] = claudecfg.Model{Value: m.Value, Label: m.Label, ID: m.ID, Older: m.Older, EffortLevels: m.EffortLevels}
	}
	return out
}

// modelFeed 是设备页上次交给配置页的模型来源；没变就不再交。
type modelFeed struct {
	source                    *modelSource
	gen                       uint64
	available, pending, probe bool
}

// DeviceModels 是设备页上单个工具（Claude Code 或 Antigravity）的配置页用着的模型来源，零值是还没交过。
type DeviceModels struct {
	models *modelSource // 配置页显示的模型来源
	probed *modelSource // 本次打开首页已经向该工具要过清单的来源
	fed    *modelFeed   // 上次交给配置页的模型来源
}

// SyncDeviceModels 把设备 x 上工具 tool 的模型来源（连接是 remote）交给设备页的配置页 cfg，ts 是这个工具交过的。
func (a *Page) SyncDeviceModels(cfg *claudecfg.Page, x sshlink.Host, tool string, remote *hub.Remote, ts *DeviceModels) {
	s := a.modelSourceFor(x.ID, tool, remote, ts.models == nil)
	if ts.models != nil && ts.models != s {
		cfg.RefreshDefaults()
	}
	ts.models = s
	available := s.available()
	if available {
		if p := a.pane; p != nil && p.src.Backend == x.ID {
			s.useConversation(p)
		}
		a.askHarnessModels(x, s, ts)
	}
	a.feedDeviceModels(cfg, s, available, ts)
}

// feedDeviceModels 把 s 的模型交给配置页，和上次交的一样时不交。
func (a *Page) feedDeviceModels(cfg *claudecfg.Page, s *modelSource, available bool, ts *DeviceModels) {
	feed := modelFeed{source: s, available: available}
	if s != nil {
		feed.gen, feed.pending, feed.probe = s.gen, s.pending, s.probe
	}
	if ts.fed != nil && *ts.fed == feed {
		return
	}
	ts.fed = &feed
	switch {
	case !available:
		cfg.SetModelChoices(nil, claudecfg.ModelSourceUnknown, feed.pending)
	case s.catalog.Relay != "":
		cfg.SetModelChoices(deviceModelChoices(s), claudecfg.ModelSourceRelay, s.probe)
	default:
		cfg.SetModelChoices(deviceModelChoices(s), claudecfg.ModelSourceHarness, s.probe)
	}
}

func (a *Page) askHarnessModels(x sshlink.Host, s *modelSource, ts *DeviceModels) {
	if s.catalog.Relay != "" || len(s.harness.list) > 0 || ts.probed == s {
		return
	}
	ts.probed = s
	if s.probe {
		return
	}
	s.probe = true
	tool := s.tool
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
		defer cancel()
		list, err := s.remote.ModelsFor(ctx, x.DefaultCwd, tool)
		return func() {
			s.probe = false
			if err == nil && len(s.harness.list) == 0 {
				s.setHarness(list)
			}
		}
	})
}

// ForgetModels 丢掉设备 id 的模型来源（设备页打开时那台没有连接）。
func (a *Page) ForgetModels(id string) {
	delete(a.modelLists, modelListKey(id, sessionproto.HarnessClaude))
	delete(a.modelLists, modelListKey(id, sessionproto.HarnessAgy))
}

// SetDefaultModel 是设备页的配置页改了设备 id 上工具 tool 的默认模型：那份模型来源还对应连接 r 时记下 model。
func (a *Page) SetDefaultModel(id, tool string, r *hub.Remote, model string) {
	if s := a.modelLists[modelListKey(id, tool)]; s.current(r) {
		s.catalog.Model = model
	}
}
