package chatpage

import (
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/ui/claudecfg"
)

// modelDisplayName 用中枢 chat.ModelName 解析模型显示名（先查对话与设备的模型清单，查不到回退可读名或原 ID）。
func (a *Page) modelDisplayName(p *chatPane, id string) string {
	var lists [][]chat.ModelOption
	if p != nil {
		if a != nil && a.hub != nil && p.src != nil {
			lists = a.hub.ModelLists(p.src.Backend, p.tool(), p.state.Models)
		} else if len(p.state.Models) > 0 {
			lists = [][]chat.ModelOption{p.state.Models}
		}
	}
	return chat.ModelName(id, lists...)
}

func deviceModelChoices(s *hub.ModelSource) []claudecfg.Model {
	built := s.BuildChoices()
	out := make([]claudecfg.Model, len(built))
	for i, m := range built {
		out[i] = claudecfg.Model{Value: m.Value, Label: m.Label, ID: m.ID, Older: m.Older, EffortLevels: m.EffortLevels}
	}
	return out
}

// modelFeed 是设备页上次交给配置页的模型来源；没变就不再交。
type modelFeed struct {
	source                    *hub.ModelSource
	gen                       uint64
	available, pending, probe bool
}

// DeviceModels 是设备页上单个工具的配置页用着的模型来源，零值是还没交过。
type DeviceModels struct {
	models *hub.ModelSource // 配置页显示的模型来源
	probed *hub.ModelSource // 本次打开首页已经向该工具要过清单的来源
	fed    *modelFeed       // 上次交给配置页的模型来源
}

// SyncDeviceModels 把设备 x 上工具 tool 的模型来源（连接是 remote）交给设备页的配置页 cfg，ts 是这个工具交过的。
func (a *Page) SyncDeviceModels(cfg *claudecfg.Page, x sshlink.Host, tool string, remote *hub.Remote, ts *DeviceModels) {
	s := a.hub.ModelSourceFor(x.ID, tool, remote, ts.models == nil)
	if ts.models != nil && ts.models != s {
		cfg.RefreshDefaults()
	}
	ts.models = s
	available := s.Available()
	if available {
		if p := a.pane; p != nil && p.src.Backend == x.ID {
			s.ObserveConversation(&p.harness, p.tool(), p.state.Models)
		}
		if ts.probed != s && s.Probe(x.DefaultCwd) != nil {
			ts.probed = s
		}
	}
	a.feedDeviceModels(cfg, s, available, ts)
}

// feedDeviceModels 把 s 的模型交给配置页，和上次交的一样时不交。
func (a *Page) feedDeviceModels(cfg *claudecfg.Page, s *hub.ModelSource, available bool, ts *DeviceModels) {
	feed := modelFeed{source: s, available: available}
	if s != nil {
		feed.gen, feed.pending, feed.probe = s.Gen(), s.Pending(), s.Probing()
	}
	if ts.fed != nil && *ts.fed == feed {
		return
	}
	ts.fed = &feed
	switch {
	case !available:
		cfg.SetModelChoices(nil, claudecfg.ModelSourceUnknown, feed.pending)
	case s.Catalog().Relay != "":
		cfg.SetModelChoices(deviceModelChoices(s), claudecfg.ModelSourceRelay, feed.probe)
	default:
		cfg.SetModelChoices(deviceModelChoices(s), claudecfg.ModelSourceHarness, feed.probe)
	}
}

// ForgetModels 丢掉设备 id 的模型来源（设备页打开时那台没有连接）。
func (a *Page) ForgetModels(id string) {
	a.hub.ForgetModels(id)
}

// SetDefaultModel 是设备页的配置页改了设备 id 上工具 tool 的默认模型：那份模型来源还对应连接 r 时记下 model。
func (a *Page) SetDefaultModel(id, tool string, r *hub.Remote, model string) {
	a.hub.SetDefaultModel(id, tool, r, model)
}
