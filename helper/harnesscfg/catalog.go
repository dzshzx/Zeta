package harnesscfg

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// RelayModel 是中转或模型目录报的一个模型。
type RelayModel = sessionproto.RelayModel

// ModelCatalog 是生效中转的名称、默认模型和可用模型列表。
type ModelCatalog = sessionproto.ModelCatalog

// RelayOps 注入当前工具的中转状态与模型操作（由外层按工具绑定，避免 harnesscfg 反向依赖 accounts）。
// 任一回调为空时按无中转处理。
type RelayOps struct {
	WithModelLock   func(func() error) error
	Active          func() bool
	ReadCatalog     func(ctx context.Context) (ModelCatalog, error)
	DefaultModel    func(ctx context.Context) (string, error)
	SetDefaultModel func(ctx context.Context, model string) (bool, error)
}

// Options 是建 Store 时由外层注入的可选能力（中转读写与 Antigravity 模型目录探测）。
// 零值合法：未注入时只读写本地配置文件，不联网、不探测。
type Options struct {
	// Relay 返回指定工具在这台主机上的中转读写回调；nil 表示无中转。
	Relay func(harness harnessdef.Harness, home string) RelayOps
	// ProbeAgyModels 通过临时 ACP 会话探测 Antigravity 模型目录；nil 时只读磁盘缓存。
	ProbeAgyModels func(ctx context.Context, home string) (agyparse.ModelCatalog, error)
	// ZetaName 是当前核心的目录名（正式版 zeta、测试版 zeta-dev），用于定位固定路径 zeta-phone-use 与缓存目录。
	ZetaName string
	// HelperExe 是当前 zeta-helper 可执行文件路径，安装手机 MCP 时防御性原子补链；为空时取 os.Executable()。
	HelperExe string
	// CoreDir 可选覆盖核心目录（测试用），用于读取 phone-tools-cache.json。
	CoreDir string
	// CLIInstalled 可选检测指定工具 CLI 是否安装；为空时通过登录 shell 的 command -v 检测。
	CLIInstalled func(ctx context.Context, h harnessdef.Harness) bool
}

const (
	agyCatalogTTL          = 24 * time.Hour
	agyCatalogProbeTimeout = 20 * time.Second
)

type agyProbeCall struct {
	done chan struct{}
	cat  agyparse.ModelCatalog
	err  error
}

// agyCatalogProber 负责按家目录去重 Antigravity 模型目录探测（同一 Store 及其派生副本共用）。
type agyCatalogProber struct {
	probe func(ctx context.Context, home string) (agyparse.ModelCatalog, error)
	mu    sync.Mutex
	calls map[string]*agyProbeCall
}

func newAgyCatalogProber(probe func(ctx context.Context, home string) (agyparse.ModelCatalog, error)) *agyCatalogProber {
	return &agyCatalogProber{
		probe: probe,
		calls: map[string]*agyProbeCall{},
	}
}

func (p *agyCatalogProber) get(ctx context.Context, home string) (agyparse.ModelCatalog, error) {
	if cat, ok := agyparse.LoadModelCatalog(home, agyCatalogTTL); ok {
		return cat, nil
	}
	if p == nil || p.probe == nil {
		if stale, ok := agyparse.LoadModelCatalog(home, 0); ok {
			return stale, nil
		}
		return agyparse.ModelCatalog{}, nil
	}

	p.mu.Lock()
	if call, ok := p.calls[home]; ok {
		p.mu.Unlock()
		select {
		case <-call.done:
			return call.cat, call.err
		case <-ctx.Done():
			return agyparse.ModelCatalog{}, ctx.Err()
		}
	}
	if cat, ok := agyparse.LoadModelCatalog(home, agyCatalogTTL); ok {
		p.mu.Unlock()
		return cat, nil
	}
	call := &agyProbeCall{done: make(chan struct{})}
	p.calls[home] = call
	p.mu.Unlock()

	probeCtx, cancel := context.WithTimeout(context.Background(), agyCatalogProbeTimeout)
	cat, err := p.probe(probeCtx, home)
	cancel()
	if err != nil || len(cat.Models) == 0 {
		if stale, ok := agyparse.LoadModelCatalog(home, 0); ok {
			cat, err = stale, nil
		}
	}
	call.cat, call.err = cat, err
	close(call.done)

	p.mu.Lock()
	delete(p.calls, home)
	p.mu.Unlock()

	return cat, err
}

func (st *Store) relayOps() RelayOps {
	if st.opts.Relay == nil {
		return RelayOps{}
	}
	return st.opts.Relay(st.Harness(), st.Home())
}

func (st *Store) relayActive() bool {
	ops := st.relayOps()
	return ops.Active != nil && ops.Active()
}

// agyCatalog 按需返回 Antigravity 模型目录；当前处于中转模式时不探测，返回空目录。
func (st *Store) agyCatalog(ctx context.Context) agyparse.ModelCatalog {
	if st.agyCat != nil {
		return *st.agyCat
	}
	if st.relayActive() {
		return agyparse.ModelCatalog{}
	}
	cat, err := st.agyProbe.get(ctx, st.Home())
	if err != nil {
		return agyparse.ModelCatalog{}
	}
	return cat
}

// prepareAgyCatalog 返回一份带着模型目录的请求副本，供接下来要拿账号锁或 settings.lock 的读写用：探测可能要等
// agyCatalogProbeTimeout，不能占着锁做，失败了也不在锁里重试。没设默认模型时用不着目录，除非 always。
func (st *Store) prepareAgyCatalog(ctx context.Context, always bool) *Store {
	if st.agyCat != nil {
		return st
	}
	if !always {
		if s, err := st.readSettings(); err != nil || nonBlank(s, "model") == "" {
			return st
		}
	}
	cat := st.agyCatalog(ctx)
	c := *st
	c.agyCat = &cat
	return &c
}

// ModelCatalog 返回当前工具真实生效的模型目录与默认模型：
// 在用中转时返回中转目录（中转未设默认模型时继承用户级默认模型）；不在用中转时按工具返回本地探测目录。
func (st *Store) ModelCatalog(ctx context.Context) (ModelCatalog, error) {
	out := ModelCatalog{Models: []RelayModel{}}
	if ops := st.relayOps(); ops.ReadCatalog != nil {
		var err error
		out, err = ops.ReadCatalog(ctx)
		if err != nil {
			return ModelCatalog{}, err
		}
		if out.Models == nil {
			out.Models = []RelayModel{}
		}
	}
	if out.Relay == "" && st.spec.defaults.localModelCatalog != nil {
		return st.spec.defaults.localModelCatalog(ctx, st), nil
	}
	if out.Relay != "" && st.spec.defaults.skipRelayModelFallback {
		return out, nil
	}
	d, _ := st.localDefaults(ctx)
	if out.Model == "" {
		out.Model = d.Model
	}
	out.Effort = d.Effort
	for _, v := range d.Efforts {
		if out.ModelEfforts == nil {
			out.ModelEfforts = map[string]string{}
		}
		out.ModelEfforts[v.Model] = v.Level
	}
	return out, nil
}

func (st *Store) agyModelCatalog(ctx context.Context) ModelCatalog {
	cat := st.agyCatalog(ctx)
	models := make([]RelayModel, len(cat.Models))
	for i, m := range cat.Models {
		supports := len(m.SupportedEffortLevels) > 0
		models[i] = RelayModel{
			ID: m.ID, DefaultEffort: m.DefaultEffort,
			DisplayName:           m.DisplayName,
			SupportsEffort:        &supports,
			SupportedEffortLevels: slices.Clone(m.SupportedEffortLevels),
		}
	}
	model := cat.DefaultModel
	var effort string
	var efforts map[string]string
	if s, err := st.readSettings(); err == nil {
		d := agyDefaultsWithCatalog(s, cat)
		if d.Model != "" {
			model = d.Model
		}
		if d.Effort != "" {
			effort = d.Effort
			if model != "" {
				efforts = map[string]string{model: d.Effort}
			}
		}
	}
	return ModelCatalog{Models: models, Model: model, Effort: effort, ModelEfforts: efforts}
}
