// Package hub 是桌面版的中枢：设备清单、侧栏看哪台设备（或全部设备）、各台的会话列表（订阅那边的 zeta-helper serve）和置顶。
// 界面只读它的状态、调它的方法，不自己连设备。
//
// 聊天窗格里的对话也在这里：开哪个会话、新对话、给对话用的各台 serve 连接（见 chat.go）。
//
// Hub 的方法都在主线程（界面线程）上调用；要等设备的事经 run 放到后台，拿到的结果经 post 交回主线程再改状态
// （界面上是窗口的 Update，改完重画）。例外是 Probe、ConfigHosts、Keys：它们不碰状态、会阻塞，在后台 goroutine 上调用。
package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Connector 是中枢连设备与探测的必选端口：会话列表订阅、对话与大块连接、探测、连接池回收与时区设置。
// 真的是 host.Devices；测试里换成轻量的内存连接桩，不连设备。
type Connector interface {
	// FetchHostKey 执行两步 TOFU 第一步：仅握手取远端主机公钥与 SHA-256 指纹，不进入私钥认证。阻塞。
	FetchHostKey(ctx context.Context, target string) (sshlink.HostKeyInfo, error)
	// Probe 直连 target 查一次（见 host.ProbeWithTZ）。阻塞。
	Probe(target, expected, key string) (host.Found, error)
	// ProbeVia 按连法 via（ViaDirect 或 ViaDebian）探测 target 一次。阻塞。
	ProbeVia(target, via, expected, key string) (host.Found, error)
	// ProbeVerified 执行两步 TOFU 第二步：仅在主机公钥匹配 expected 时认证并运行远端探测。阻塞。
	ProbeVerified(ctx context.Context, target, expected, key string) (host.Found, error)
	// WatchSessions 订阅设备 h 的会话列表和各会话的忙闲，回调在后台 goroutine 上；Close 后不再回调。
	WatchSessions(h sshlink.Host, w host.SessionWatch) io.Closer
	// OpenChat 起一条到设备 h 的 serve 连接给对话用：推送、招呼、连接的变化在后台 goroutine 上交给 push、hello、problem
	// （见 host.Devices.OpenChat）。
	OpenChat(h sshlink.Host, push func(line []byte), hello func(hostlink.Hello), problem func(why string)) host.ChatLink
	// OpenBulk 另起一条到设备 h 的 serve 连接，只取大块数据（见 host.Devices.OpenBulk）。
	OpenBulk(h sshlink.Host) host.ChatLink
	// Retain 只留下 ids 这几台的直连连接，并由底层异步关闭不再保留的经 Debian OpenSSH 主连接。
	Retain(ids []string, dropDebianTargets ...string)
	// DropAll 统一断开所有直连 SSH 与经 Debian 建立的 OpenSSH ControlMaster 连接。
	DropAll(targets ...string)
	// DropIdle 静默清理无活跃租约远程主机的空闲直连 SSH 与经 Debian ControlMaster（不触发重连唤醒）。
	DropIdle(ids ...string)
	// SetTimeZone 更新设备连接使用的 IANA 时区。
	SetTimeZone(tz string)
}

// Files 是中枢在设备上做路径检查与附件传输的必选端口。
type Files interface {
	// CheckDir 看设备 h 上进不进得去目录 path：进不去时是本地化错误，进得去是 nil，查不成时是第二个错误。阻塞。
	CheckDir(h sshlink.Host, path string) (error, error)
	// CheckPath 查设备 h 上的路径是什么。阻塞。
	CheckPath(h sshlink.Host, path string) (hostlink.PathKind, error)
	// Upload 把本机的文件、文件夹或一段内容传到设备 h 上，返回那边的路径（见 host.Devices.Upload）。阻塞。
	Upload(ctx context.Context, h sshlink.Host, u host.Upload, progress func(int64)) (string, error)
	// RemoveUploaded 删掉设备 h 上 Upload 传上去的 path 那一次的目录（见 host.Devices.RemoveUploaded）。阻塞。
	RemoveUploaded(h sshlink.Host, path string)
}

// SSHConfig 是本机 OpenSSH 配置的可选平台扩展端口：Windows 桌面版注入 *sshlink.OpenSSH，移动端留 nil。
type SSHConfig interface {
	// ConfigHosts 是这台电脑 ~/.ssh/config 里能选的主机。阻塞。
	ConfigHosts() ([]string, error)
	// Keys 是这台电脑 ~/.ssh 里能选的私钥。阻塞。
	Keys() []string
}

// LocalEnv 是手机本机 Debian 环境的可选平台扩展端口：Android 注入 *host.Devices，桌面版留 nil。
type LocalEnv interface {
	// SetLocal 直接设置（nil 表示停用）本机 Debian 执行环境。
	SetLocal(env *hostlink.DebianEnv)
	// SetLocalConfig 按配置启用或更新本机 Debian 环境（Rootfs 为空时停用）。
	SetLocalConfig(cfg hostlink.DebianConfig)
	// SetLocalSharedFolders 更新本机 Debian 的共享文件夹挂载表。
	SetLocalSharedFolders(folders []hostlink.SharedFolder)
	// EnsureLocalHelper 确认手机本机 Debian 里装好了 zeta-helper，返回它相对家目录的路径。阻塞。
	EnsureLocalHelper() (string, error)
	// ConfigHosts 扫描本机 Debian ~/.ssh/config 里可选的主机别名。阻塞。
	ConfigHosts() ([]string, error)
}

// Ports 是中枢依赖的设备端口集合：Conn 与 Files 为必选核心端口，
// SSHConfig（Windows）与 Local（Android）按平台按需注入（不需要的平台留 nil，无空壳实现）。
type Ports struct {
	Conn      Connector
	Files     Files
	SSHConfig SSHConfig
	Local     LocalEnv
}

var (
	_ Connector = (*host.Devices)(nil)
	_ Files     = (*host.Devices)(nil)
	_ LocalEnv  = (*host.Devices)(nil)
	_ SSHConfig = (*sshlink.OpenSSH)(nil)
)

// localDevice 拆开保存手机本机设备的「用户设置目录」与「当前生效目录」：
// userCwd 为用户主动存盘的目录（空时按 cfg.DefaultCwd → cfg.Home → "/workspace" 推导）；
// effectiveCwd 为当前生效的默认工作目录。
type localDevice struct {
	cfg          hostlink.DebianConfig
	customName   string
	userCwd      string
	effectiveCwd string
}

func (l *localDevice) resolveCwd() string {
	return cmp.Or(l.userCwd, l.cfg.DefaultCwd, l.cfg.Home, "/workspace")
}

func (l *localDevice) host() sshlink.Host {
	return sshlink.Host{
		ID:         settings.Local,
		CustomName: l.customName,
		Hostname:   cmp.Or(l.cfg.DisplayName, settings.Local),
		Target:     settings.Local,
		Home:       l.cfg.Home,
		DefaultCwd: l.effectiveCwd,
		Via:        sshlink.ViaDebian,
	}
}

// StateRevs 是中枢各顶层状态块的单调变更版本号（仅主线程读写），在真实写点推进，
// 供上层增量投影直接判定变更而无需全量深比较。
type StateRevs struct {
	Devices    uint64 `json:"dv,omitempty"`
	LocalName  uint64 `json:"ln,omitempty"`
	Listed     uint64 `json:"ls,omitempty"`
	Backend    uint64 `json:"bk,omitempty"`
	Sessions   uint64 `json:"ss,omitempty"`
	Problem    uint64 `json:"pb,omitempty"`
	Side       uint64 `json:"sd,omitempty"`
	Foreground uint64 `json:"fg,omitempty"`
	Models     uint64 `json:"md,omitempty"`
}

// Hub 见包的说明。
type Hub struct {
	settings  *settings.Settings
	conn      Connector
	files     Files
	sshConfig SSHConfig // 可选：本机 OpenSSH 配置（Windows）
	localEnv  LocalEnv  // 可选：本机 Debian 环境（Android）
	run       func(func())
	post      func(func())

	local             *localDevice // 可选的手机本机 Debian 设备（默认 nil，不改变桌面版行为）
	started           bool         // Start 调用后为真
	hosts             []sshlink.Host
	pins              localPins                               // 本机设置里还没迁到核心的置顶（pins.go）
	watches           map[string]io.Closer                    // 订阅着的设备
	sessions          []hostlink.Session                      // 列着的各台的会话，合在一起，不按什么排（侧栏的先后见 sorted）
	problems          map[string]func() string                // 各台没读成会话列表的原因（显示时按界面当前的语言出字）
	activity          map[string]map[string]hostlink.Activity // 各台的核心报的各会话忙闲：设备 → 会话号 → 样子
	lastKnownActivity map[string]map[string]hostlink.Activity // unwatch 断开订阅前保留的忙闲基线，用于重连比对补发 AlertFinished
	unread            map[string]bool                         // 不在眼前时答完了一轮、还没点开看的会话（按 Key）
	search            search                                  // 侧栏的搜索（search.go）
	view              view                                    // 侧栏的分组和归档，算好的（Groups）
	archiveGen        map[string]uint64                       // 会话归档状态变更代次，防在途乐观取消归档失败误回滚（按 Key，仅主线程读写）
	unarchiving       map[string]int                          // 在途的乐观取消归档计数，防并发发送/置顶误判为已取消归档（按 Key，仅主线程读写）
	rankSeq           uint64                                  // 在途乐观 Rank 变更单调序号（仅主线程读写）
	pendingRanks      map[string]pendingRank                  // 在途或待确认的乐观 Rank，防 sessions.watch 中间/迟到旧推送覆盖（按 Key，仅主线程读写）

	revs               StateRevs         // 各顶层块真实写点版本号（仅主线程读写）
	connProblemRev     map[string]uint64 // 各设备对话连接问题变更版本号（仅主线程读写）
	onForegroundChange func()            // 前台对话切换、就绪或改号时的回调（仅主线程调用）
	onHostRemoved      func(id string)   // 设备移除或停用本机 Debian 时的回调（仅主线程调用）

	convs       *convTable                // 唯一的活跃对话注册表（convtable.go）
	conns       map[string]*chatConn      // 各台给对话用的 serve 连接
	bulks       map[string]*bulkLink      // 各台取大块数据的 serve 连接（bulk.go）
	remotes     map[string]*Remote        // 设置里各台的 Claude Code 配置、账号与额度（remote.go）
	accountsSeq atomic.Uint64             // 账号/中转异步回调推进序号，驱动 AccountsChanged 与前台输入栏模型菜单刷新
	quotaSeq    atomic.Uint64             // 额度快照异步推送序号，仅驱动 AccountsChanged，不唤醒后台也不触发 composerDirty
	modelLists  map[modelKey]*ModelSource // 各台设备各工具的模型来源缓存（models.go）
	modelSeq    uint64                    // 模型来源唯一键序号
	alerted     func(Alert)               // 收提醒的（notify.go）

	phoneMu         sync.RWMutex        // 保护手机工具提供端快照（runConnected 后台读，主线程写）
	phoneProvider   PhoneProviderConfig // 手机提供端注册快照（events.go）
	phoneGen        atomic.Uint64       // 手机提供端快照版本，用于每条连接在首次对话前确保已同步注册
	onConvEvent     func(ConvEvent)     // 全部活跃对话与主机级手机工具的结构化事件回调（events.go）
	hasEventHandler atomic.Bool         // 是否注册了 onConvEvent（避免影响未监听时的同步清 busy）
	trackRunning    bool                // 是否按 conv.activity 自动在后台接回进行中会话（Android 启用）
	away            atomic.Bool         // 界面不在眼前：不订阅会话列表，闲着的对话连接关掉（away.go）
	silent          atomic.Bool         // 屏幕息屏静默：对话仅接收关键状态与回合结束，暂停流式增量与额度订阅（away.go）
	grace           atomic.Bool         // 锁屏短宽限期：暂缓拆 WatchSessions 与空闲 chatConn（away.go）
	bgWatching      bool                // 是否有悬浮胶囊/数字助理正在后台观看对话（away.go，主线程读写）
	awayParkMu      sync.Mutex          // 保护 awayParkTimer 启停
	awayParkTimer   *time.Timer         // 退后台后延迟释放闲置前台对话远端句柄的定时器（away.go）
	awayParkDelay   time.Duration       // 退后台闲置前台对话延迟释放时长；<=0 时取 defaultAwayParkDelay（测试可改短）

	// SearchDelay 是关键词停下多久才去搜对话内容（打字时不必每个字都搜一次）；测试里设成 0。
	SearchDelay time.Duration
	// Now 是模型缓存有效期使用的时钟（nil 时用 time.Now）；测试可替换。
	Now func() time.Time
	// bulkIdle 是取大块数据的连接闲多久关掉；测试里改短。
	bulkIdle time.Duration
	// reconnectRetry 是重连后 Reconnected 失败的重试间隔（nil 时走 defaultReconnectRetry）；测试里改短。
	reconnectRetry func(attempt int) time.Duration
}

// New 建中枢：设置 s，设备端口 p（Conn 与 Files 为必选，SSHConfig 与 Local 按平台可选注入）；run 把要等设备的事放到后台，post 把一个函数交回主线程跑。还不连设备，界面起来后调 Start。
func New(s *settings.Settings, p Ports, run, post func(func())) *Hub {
	if p.Conn == nil || p.Files == nil {
		panic("hub.New: Conn and Files ports are required")
	}
	return &Hub{
		settings:          s,
		conn:              gatedConn{p.Conn},
		files:             gatedFiles{p.Files},
		sshConfig:         p.SSHConfig,
		localEnv:          p.Local,
		run:               safeWrap("hub.run", run),
		post:              safeWrap("hub.post", post),
		hosts:             s.Hosts(),
		pins:              loadPins(s),
		watches:           map[string]io.Closer{},
		problems:          map[string]func() string{},
		conns:             map[string]*chatConn{},
		remotes:           map[string]*Remote{},
		connProblemRev:    map[string]uint64{},
		modelLists:        map[modelKey]*ModelSource{},
		activity:          map[string]map[string]hostlink.Activity{},
		lastKnownActivity: map[string]map[string]hostlink.Activity{},
		unread:            map[string]bool{},
		archiveGen:        map[string]uint64{},
		unarchiving:       map[string]int{},
		pendingRanks:      map[string]pendingRank{},
		SearchDelay:       searchDelay,
		bulks:             map[string]*bulkLink{},
		bulkIdle:          bulkIdle,
		convs:             newConvTable(),
	}
}

// StateRevs 返回当前各顶层块的真实写点版本号快照。主线程上调用。
func (h *Hub) StateRevs() StateRevs { return h.revs }

// ConvProblemRev 返回设备 backend 对话连接问题（LinkProblem）的版本号。主线程上调用。
func (h *Hub) ConvProblemRev(backend string) uint64 { return h.connProblemRev[backend] }

// TombstoneHead 返回活跃对话墓碑日志的当前头序号。主线程上调用。
func (h *Hub) TombstoneHead() uint64 { return h.convs.tombSeq }

// RemovedConvsSince 返回自序号 since 以来从活跃对话表移除的 convID 列表与最新墓碑头序号。
// 当 since 落后于墓碑保留下限或超前时 ok 为 false，调用方应回退全量对齐。主线程上调用。
func (h *Hub) RemovedConvsSince(since uint64) (ids []string, head uint64, ok bool) {
	return h.convs.removedSince(since)
}

// OnForegroundChange 设置前台对话切换、就绪或改号时的同步回调（仅主线程调用）。
func (h *Hub) OnForegroundChange(fn func()) { h.onForegroundChange = fn }

// OnHostRemoved 设置设备删除或停用本机 Debian 时的同步回调（仅主线程调用）。
func (h *Hub) OnHostRemoved(fn func(id string)) { h.onHostRemoved = fn }

func (h *Hub) notifyForegroundChange() {
	if h.onForegroundChange != nil {
		h.onForegroundChange()
	}
}

func (h *Hub) setForeground(id string) {
	if !h.convs.setForeground(id) {
		return
	}
	h.revs.Foreground++
	h.revs.Sessions++
	h.revs.Side++
	h.notifyForegroundChange()
}

// AwayUrgentHash 汇总所有活跃对话的正交唤醒版本号（StateUrgent、ItemsStruct、Connected）
// 与 Hub 级对话变更序号（增删、opening、handoff、problem、连接问题），供退后台省电唤醒判定。主线程上调用。
func (h *Hub) AwayUrgentHash() uint64 {
	const (
		fnvOffset uint64 = 14695981039346656037
		fnvPrime  uint64 = 1099511628211
	)
	mix := func(acc, v uint64) uint64 { return (acc ^ v) * fnvPrime }
	acc := mix(fnvOffset, h.convs.urgentRev)
	for _, e := range h.convs.list() {
		acc = mix(acc, e.urgentRev)
		acc = mix(acc, h.connProblemRev[e.backend])
		if e.conv != nil {
			su, is, cn := e.conv.AwayRevs()
			acc = mix(acc, e.conv.Gen())
			acc = mix(acc, su)
			acc = mix(acc, is)
			acc = mix(acc, cn)
		} else if e.status == convParked {
			acc = mix(acc, e.parkedGen)
			acc = mix(acc, e.parkedAway[0])
			acc = mix(acc, e.parkedAway[1])
			acc = mix(acc, e.parkedAway[2])
		}
	}
	return acc
}

func safeWrap(where string, sched func(func())) func(func()) {
	if sched == nil {
		return func(f func()) { sshlink.RunSafe(where, f) }
	}
	return func(f func()) {
		sched(func() { sshlink.RunSafe(where, f) })
	}
}

// Start 订阅侧栏列着的各台设备的会话列表。
func (h *Hub) Start() {
	h.started = true
	h.Refresh()
}

// HasLocal 表示当前中枢是否已配置并启用了本机 Debian 环境（桌面版默认为 false）。
func (h *Hub) HasLocal() bool { return h.local != nil }

// SetLocal 按 cfg 启用或更新本机 Debian 环境；cfg.Rootfs 为空时停用本机 Debian。主线程上调用。
func (h *Hub) SetLocal(cfg hostlink.DebianConfig) {
	if cfg.Rootfs == "" {
		h.clearLocal()
		return
	}
	if h.localEnv == nil {
		return
	}
	h.localEnv.SetLocalConfig(cfg)
	h.applyLocalConfig(cfg)
}

// SetLocalEnv 直接设置（传入 nil 表示停用）本机 Debian 环境实例。主线程上调用。
func (h *Hub) SetLocalEnv(env *hostlink.DebianEnv) {
	if env == nil {
		h.clearLocal()
		return
	}
	if h.localEnv == nil {
		return
	}
	h.localEnv.SetLocal(env)
	h.applyLocalConfig(env.Config())
}

// SetLocalSharedFolders 更新本机 Debian 的共享文件夹挂载表。
func (h *Hub) SetLocalSharedFolders(folders []hostlink.SharedFolder) {
	if h.localEnv != nil {
		h.localEnv.SetLocalSharedFolders(folders)
	}
}

// SetTimeZone 更新设备连接使用的 IANA 时区（如 "Asia/Shanghai"）。
func (h *Hub) SetTimeZone(tz string) {
	h.conn.SetTimeZone(tz)
}

// DropAll 统一断开所有直连 SSH 连接并清理经本机 Debian 建立的 OpenSSH ControlMaster 套接字（网络切换或关闭时调用）。
func (h *Hub) DropAll() {
	h.stopAwayParkTimer()
	var targets []string
	for _, x := range h.hosts {
		if x.Via == sshlink.ViaDebian && x.Target != "" {
			targets = append(targets, x.Target)
		}
	}
	h.conn.DropAll(targets...)
}

// RecoverDeadLinks 在网络切换清理完成后恢复已停止的会话列表订阅并重试前台失败对话：
// 仍在退避存活的 Serve 已由 DropAll 的 KickRemote 唤醒，不重复拆建；若真实 Serve 已 Ended，即便异步 Problem 尚未落盘也立即重建。主线程上调用。
func (h *Hub) RecoverDeadLinks() {
	if h.started {
		for _, id := range h.Listed() {
			if !h.shouldWatchHost(id) || !h.Usable(id) {
				continue
			}
			if !watchNeedsRebuild(h.watches[id], h.problems[id] != nil) {
				continue
			}
			h.unwatch(id)
			h.watch(id)
		}
	}
	h.reopenFailedForeground("")
}

func watchNeedsRebuild(w io.Closer, hasProblem bool) bool {
	if w == nil {
		return true
	}
	if s, ok := w.(interface{ Ended() bool }); ok {
		return s.Ended()
	}
	return hasProblem
}

func (h *Hub) clearLocal() {
	had := h.local != nil
	h.local = nil
	if h.localEnv != nil {
		h.localEnv.SetLocal(nil)
	}
	h.DropDebianConversations()
	if had {
		h.revs.Devices++
		h.revs.LocalName++
		h.revs.Listed++
		h.revs.Backend++
		h.revs.Problem++
		h.revs.Side++
		if h.onHostRemoved != nil {
			h.onHostRemoved(settings.Local)
		}
	}
	if had && h.started {
		h.Refresh()
	}
}

func (h *Hub) applyLocalConfig(cfg hostlink.DebianConfig) {
	changedConn := h.local != nil && localConnChanged(h.local.cfg, cfg)
	dev := &localDevice{
		cfg:        cfg,
		customName: h.settings.LocalName(),
		userCwd:    h.settings.LocalCwd(),
	}
	dev.effectiveCwd = dev.resolveCwd()
	h.local = dev
	h.revs.Devices++
	h.revs.LocalName++
	h.revs.Listed++
	h.revs.Backend++
	h.revs.Problem++
	h.revs.Side++
	if changedConn {
		h.DropDebianConversations()
	}
	if h.started {
		h.Refresh()
	}
}

// LocalCwd 返回用户主动设置的本机默认工作目录；未设置时返回空串（表示跟随 Linux 环境默认值）。
func (h *Hub) LocalCwd() string {
	return h.settings.LocalCwd()
}

func localConnChanged(a, b hostlink.DebianConfig) bool {
	return a.Rootfs != b.Rootfs ||
		a.User != b.User ||
		a.UID != b.UID ||
		a.GID != b.GID ||
		a.Home != b.Home ||
		a.BusyBox != b.BusyBox ||
		a.LinuxName != b.LinuxName ||
		a.AndroidUser != b.AndroidUser
}

// hostConnChanged：远程设备 a 换成 b 时连法相关的参数变了，要断开重连。
func hostConnChanged(a, b sshlink.Host) bool {
	return a.Target != b.Target || a.Key != b.Key || a.HostKey != b.HostKey || a.Via != b.Via
}

// Hosts 是设备清单：启用本机 Debian 时 local 排在最前，随后是远程设备；未启用时与远程设备清单完全一致。
func (h *Hub) Hosts() []sshlink.Host {
	if h.local == nil {
		return h.hosts
	}
	all := make([]sshlink.Host, 0, len(h.hosts)+1)
	all = append(all, h.local.host())
	all = append(all, h.hosts...)
	return all
}

// Host 是编号 id 的设备。
func (h *Hub) Host(id string) (sshlink.Host, bool) {
	if id == settings.Local && h.local != nil {
		return h.local.host(), true
	}
	i := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
	if i < 0 {
		return sshlink.Host{}, false
	}
	return h.hosts[i], true
}

// Name 是设备 id 在界面上的名字。
func (h *Hub) Name(id string) string {
	if x, ok := h.Host(id); ok {
		return x.Name()
	}
	return locales.HubDeletedDevice()
}

// Backend 是侧栏正看着的设备：存着的那台已经删了（或未启用手机本机）时是第一台；一台都没有时是空。
func (h *Hub) Backend() string {
	stored := h.settings.Backend()
	if _, ok := h.Host(stored); ok {
		return stored
	}
	if all := h.Hosts(); len(all) > 0 {
		return all[0].ID
	}
	return ""
}

// AllHosts：侧栏列全部设备的会话（设备菜单里选了「全部设备」）。
func (h *Hub) AllHosts() bool { return h.settings.PaneAll() && (h.local != nil || len(h.hosts) > 0) }

// Listed 是侧栏的会话列表列哪几台设备的。
func (h *Hub) Listed() []string {
	if h.AllHosts() {
		all := h.Hosts()
		ids := make([]string, len(all))
		for i, x := range all {
			ids[i] = x.ID
		}
		return ids
	}
	if b := h.Backend(); b != "" {
		return []string{b}
	}
	return nil
}

// ListOnly 让侧栏只列设备 id 的会话。
func (h *Hub) ListOnly(id string) {
	if _, ok := h.Host(id); !ok {
		return
	}
	prevListed := h.AllHosts()
	prevBackend := h.Backend()
	logSave(h.settings.SetPaneAll(false))
	logSave(h.settings.SetBackend(id))
	if prevListed || prevBackend != id {
		h.revs.Listed++
		if prevBackend != id {
			h.revs.Backend++
		}
		h.revs.Side++
	}
	h.Refresh()
}

// ListAll 让侧栏列全部设备的会话（新对话仍开在 Backend 那台，换台见 NewChatOn）。
func (h *Hub) ListAll() {
	if len(h.Hosts()) == 0 {
		return
	}
	if !h.AllHosts() {
		h.revs.Listed++
		h.revs.Side++
	}
	logSave(h.settings.SetPaneAll(true))
	h.Refresh()
}

// Refresh 让列着的各台的会话列表跟上那边：还没订阅的订阅上，订阅着但连不上的马上重连，不再列着的断开、它的会话拿掉；
// 「连接」关着的不订阅，留着上次的会话，问题那一行不提它（断开是用户自己关的）；界面不在眼前时（SetAway）各台都这样。
func (h *Hub) Refresh() {
	listed := h.Listed()
	prevProb := h.Problem()
	prevSessions := len(h.sessions)
	for id := range h.watches {
		if !slices.Contains(listed, id) {
			h.unwatch(id)
		}
	}
	h.sessions = slices.DeleteFunc(h.sessions, func(s hostlink.Session) bool { return !slices.Contains(listed, s.Backend) })
	rowsChanged := len(h.sessions) != prevSessions
	for k, s := range h.search.extra {
		if !slices.Contains(listed, s.Backend) {
			delete(h.search.extra, k)
			rowsChanged = true
		}
	}
	for id := range h.problems {
		if !slices.Contains(listed, id) {
			delete(h.problems, id)
		}
	}
	for id := range h.activity {
		if !slices.Contains(listed, id) {
			h.dropActivity(id)
			delete(h.lastKnownActivity, id)
		}
	}
	for id := range h.lastKnownActivity {
		if !slices.Contains(listed, id) {
			delete(h.lastKnownActivity, id)
		}
	}
	if rowsChanged {
		h.changed()
	} else {
		h.view.fresh = false
	}
	for _, id := range listed {
		if h.Off(id) || !h.shouldWatchHost(id) {
			h.unwatch(id) // 会话留着上次的，忙闲基线记入 lastKnownActivity
			delete(h.problems, id)
			continue
		}
		if h.NeedsDebian(id) && h.local == nil {
			h.unwatch(id)
			why := h.Unavailable(id)
			h.problems[id] = func() string { return why }
			continue
		}
		if _, live := h.watches[id]; live && h.problems[id] == nil {
			continue
		}
		h.unwatch(id)
		h.watch(id)
	}
	if h.Problem() != prevProb {
		h.revs.Problem++
	}
}

// watch 订阅设备 id 的会话列表。推来的经 post 回主线程，订阅已经换掉的不算。
func (h *Hub) watch(id string) {
	x, _ := h.Host(id)
	var w io.Closer
	current := func() bool { return w != nil && h.watches[id] == w }
	w = h.conn.WatchSessions(x, host.SessionWatch{
		Hello: func(hello hostlink.Hello) {
			h.post(func() {
				if current() {
					h.greeted(id, hello)
					h.reopenFailedForeground(id)
				}
			})
		},
		Update: func(u hostlink.SessionsUpdate) {
			h.post(func() {
				if current() {
					h.received(id, u)
				}
			})
		},
		Activity: func(a map[string]hostlink.Activity) {
			h.post(func() {
				if current() {
					h.activityReceived(id, a)
				}
			})
		},
		Problem: func(why string) {
			h.post(func() {
				if !current() {
					return
				}
				prevProb := h.Problem()
				if why == "" {
					delete(h.problems, id)
				} else {
					h.problems[id] = func() string { return locales.HubListFailed(why) }
				}
				if h.Problem() != prevProb {
					h.revs.Problem++
				}
			})
		},
	})
	h.watches[id] = w
}

func (h *Hub) unwatch(id string) {
	if w, ok := h.watches[id]; ok {
		delete(h.watches, id)
		if len(h.activity[id]) > 0 {
			cp := make(map[string]hostlink.Activity, len(h.activity[id]))
			for k, v := range h.activity[id] {
				cp[k] = v
			}
			h.lastKnownActivity[id] = cp
		}
		h.dropActivity(id) // 断开了就不留过时的忙闲显示，但基线保留在 lastKnownActivity
		_ = w.Close()
	}
}

// dropActivity 丢掉设备 id 的忙闲。会话行尾的忙闲和「后台对话」都按它算，所以丢掉了东西时会话列表与侧栏都要重发。
func (h *Hub) dropActivity(id string) {
	if len(h.activity[id]) > 0 {
		h.changed()
		h.revs.Side++
	}
	delete(h.activity, id)
}

// received：设备 id 推来了列表。整份时换掉它的那些；否则 Upsert 是新出现或变了的、Remove 是不再列出的，别的都留着。
// 置顶了却不在最新 100 个里的会话核心也列着，不用另外取。先后不管，侧栏的先后在 sorted 里排。
func (h *Hub) received(id string, u hostlink.SessionsUpdate) {
	defer h.changed()
	dropped := map[string]bool{}
	upsert := slices.Clone(u.Upsert)
	for i := range upsert {
		upsert[i].Harness = sessionproto.NormalizeHarness(upsert[i].Harness)
		dropped[upsert[i].ID] = true
		k := Key(upsert[i])
		upsert[i].Rank = h.reconcilePendingRank(k, upsert[i].Rank)
		if !upsert[i].Archived {
			h.archiveGen[k]++
		}
		if len(h.search.extra) > 0 {
			if _, ok := h.search.extra[k]; ok {
				h.search.extra[k] = upsert[i]
			}
		}
	}
	for _, sid := range u.Remove {
		dropped[sid] = true
		delete(h.pendingRanks, Key(hostlink.Session{Backend: id, ID: sid}))
	}
	kept := slices.DeleteFunc(slices.Clone(h.sessions), func(s hostlink.Session) bool {
		return s.Backend == id && (u.Full || dropped[s.ID])
	})
	h.sessions = append(upsert, kept...)
}

// Sessions 是列着的各台的会话，不按什么排（侧栏的先后见 Groups、Ordered）。只读。
func (h *Hub) Sessions() []hostlink.Session { return h.sessions }

// Session 按设备和会话号找会话，依次查列表、搜索额外命中和当前聊天窗格；找不到时返回零值和 false。
func (h *Hub) Session(backend, id string) (hostlink.Session, bool) {
	if backend == "" || id == "" {
		return hostlink.Session{}, false
	}
	if i := slices.IndexFunc(h.sessions, func(s hostlink.Session) bool { return s.Backend == backend && s.ID == id }); i >= 0 {
		return h.sessions[i], true
	}
	if s, ok := h.search.extra[Key(hostlink.Session{Backend: backend, ID: id})]; ok {
		return s, true
	}
	if e := h.convs.findByIdentity(backend, id, "", true); e != nil {
		return e.session, true
	}
	return hostlink.Session{}, false
}

// LookupRemoteSession 经已取到的远端核心句柄 r 向 backend 发起 sessions.lookup 查询单个会话 id，供界面后台 goroutine 调用。
func LookupRemoteSession(ctx context.Context, r *Remote, backend, id string) (hostlink.Session, bool, error) {
	if r == nil || backend == "" || id == "" {
		return hostlink.Session{}, false, nil
	}
	list, err := r.Core.LookupSessions(ctx, []string{id})
	if err != nil {
		return hostlink.Session{}, false, err
	}
	for _, sum := range list {
		if sum.ID == id && sum.File != "" {
			return sessionSummaryToHostlink(backend, sum), true, nil
		}
	}
	return hostlink.Session{}, false, nil
}

func sessionSummaryToHostlink(backend string, sum coreapi.SessionSummary) hostlink.Session {
	cwd, _ := sum.Cwd.(string)
	if cwd == "" && sum.Cwd != nil {
		if raw, err := json.Marshal(sum.Cwd); err == nil && string(raw) != "null" {
			cwd = string(raw)
		}
	}
	return hostlink.Session{
		ID:       sum.ID,
		File:     sum.File,
		Cwd:      cwd,
		Title:    sum.Title,
		Preview:  sum.Preview,
		Harness:  sessionproto.NormalizeHarness(sum.Harness),
		Updated:  sum.Updated,
		External: sum.External,
		Archived: sum.Archived,
		Pinned:   sum.Pinned,
		Ended:    !sum.Live,
		Backend:  backend,
	}
}

// Problem 是没读成会话列表的原因；都读成了是空。列着几台时每条前面注明是哪台。
func (h *Hub) Problem() string {
	listed := h.Listed()
	var lines []string
	for _, id := range listed {
		if problem := h.problems[id]; problem != nil {
			why := problem()
			if len(listed) > 1 {
				why = locales.HubProblemOnDevice(h.Name(id), why)
			}
			lines = append(lines, why)
		}
	}
	return strings.Join(lines, "\n")
}

// Groups 是侧栏的分组，固定分为置顶（Pinned）和对话（Chats）两组，各组按手动位置 Rank 降序排列（见 order.go）。
// 归档的不列。
type Groups struct {
	Pinned, Chats []hostlink.Session
}

// view 是按列表算好的侧栏分组和归档：列表、置顶、列哪几台变了（changed）或开着的会话换了才重算，
// 侧栏每帧取它不必每次都分一遍。
type view struct {
	fresh    bool
	now      time.Time // 上次算时的 now（拖动排序时照它重算）
	current  hostlink.Session
	ordered  []hostlink.Session // 全部（连同 current、归档的），按 Rank 降序
	groups   Groups
	archived []hostlink.Session
}

// changed：列表、置顶或列哪几台变了，侧栏的分组要重算。
func (h *Hub) changed() {
	h.view.fresh = false
	h.revs.Sessions++
}

// Groups 把列着的会话分组。current 是聊天窗格里开着的会话（没有会话号时不算）：列表里还没有它（新对话刚有了会话号、
// 那边的列表还没推来，或在最近 100 个之外）时也放进来，正开着的那个一直找得到。结果只读。
func (h *Hub) Groups(now time.Time, current hostlink.Session) Groups {
	return h.sorted(now, current).groups
}

// Archived 是列着的会话里归档了的（current 同 Groups），按 Rank 降序。结果只读。
func (h *Hub) Archived(now time.Time, current hostlink.Session) []hostlink.Session {
	return h.sorted(now, current).archived
}

// Ordered 是列着的会话（current 同 Groups，归档的也在），按 Rank 降序，置顶的不提前。结果只读。
func (h *Hub) Ordered(now time.Time, current hostlink.Session) []hostlink.Session {
	return h.sorted(now, current).ordered
}

// sorted 是算好的分组和归档，没算过或过时了先算。
func (h *Hub) sorted(now time.Time, current hostlink.Session) *view {
	v := &h.view
	if v.fresh && v.current == current {
		return v
	}
	*v = view{fresh: true, now: now, current: current}
	v.ordered = slices.Clone(h.withCurrent(current, now))
	slices.SortFunc(v.ordered, compareRank)
	for _, s := range v.ordered {
		switch {
		case s.Archived:
			v.archived = append(v.archived, s)
		case h.Pinned(s):
			v.groups.Pinned = append(v.groups.Pinned, s)
		default:
			v.groups.Chats = append(v.groups.Chats, s)
		}
	}
	return v
}

// withCurrent 是列着的会话，加上列表里还没有的 current（新会话：发起、最新回答的时间和手动排序的位置都算作 now，
// 所以在最上面；悬停卡片的「多久以前动过」也算作 now）。current 不在列着的设备上时不加。
func (h *Hub) withCurrent(current hostlink.Session, now time.Time) []hostlink.Session {
	if current.ID == "" || !slices.Contains(h.Listed(), current.Backend) ||
		slices.ContainsFunc(h.sessions, func(s hostlink.Session) bool { return sameSession(s, current) }) {
		return h.sessions
	}
	ms := now.UnixMilli()
	current.Harness = sessionproto.NormalizeHarness(current.Harness)
	current.Updated = cmp.Or(current.Updated, ms)
	current.Created = cmp.Or(current.Created, ms)
	current.Replied = cmp.Or(current.Replied, ms)
	current.Rank = cmp.Or(current.Rank, float64(ms))
	return append([]hostlink.Session{current}, h.sessions...)
}

// Key 是会话 s 在各台设备之间不重的键（多选、新回答的标记、搜索的命中都用它）：设备编号/会话号。
func Key(s hostlink.Session) string { return s.Backend + "/" + s.ID }

// FetchHostKey、Probe、ProbeVia、ProbeVerified 见 Connector；在后台 goroutine 上调用。
func (h *Hub) FetchHostKey(ctx context.Context, target string) (sshlink.HostKeyInfo, error) {
	return h.conn.FetchHostKey(ctx, target)
}

func (h *Hub) Probe(target, expected, key string) (host.Found, error) {
	return h.conn.Probe(target, expected, key)
}

// ProbeVia 按连法 via（ViaDirect 或 ViaDebian）探测目标一次。阻塞，在后台 goroutine 上调用。
func (h *Hub) ProbeVia(target, via, expected, key string) (host.Found, error) {
	return h.conn.ProbeVia(target, via, expected, key)
}

// ProbeVerified 执行两步 TOFU 第二步：仅在主机公钥匹配 expected 时完成认证和远端探测。阻塞，在后台 goroutine 上调用。
func (h *Hub) ProbeVerified(ctx context.Context, target, expected, key string) (host.Found, error) {
	return h.conn.ProbeVerified(ctx, target, expected, key)
}

// ConfigHosts 是能从 SSH 配置导入的主机：已经加过的、localhost 不列。阻塞。
func (h *Hub) ConfigHosts(known []string) ([]string, error) {
	var all []string
	var err error
	switch {
	case h.sshConfig != nil:
		all, err = h.sshConfig.ConfigHosts()
	case h.localEnv != nil:
		all, err = h.localEnv.ConfigHosts()
	default:
		return nil, nil
	}
	return slices.DeleteFunc(all, func(a string) bool { return a == "localhost" || slices.Contains(known, a) }), err
}

// Keys 返回桌面端 ~/.ssh 下可选的私钥清单；未注入 SSHConfig 端口的平台返回 nil。
func (h *Hub) Keys() []string {
	if h.sshConfig == nil {
		return nil
	}
	return h.sshConfig.Keys()
}

// EnsureLocalHelper 见 LocalEnv；未注入 LocalEnv 端口的平台返回未配置错误。
func (h *Hub) EnsureLocalHelper() (string, error) {
	if h.localEnv == nil {
		return "", locales.Err(locales.HostLocalNotConfigured)
	}
	return h.localEnv.EnsureLocalHelper()
}

// AddHost 记下直连探测过的设备（地址 target、私钥 key、查到的 f），返回它。还没有设备时侧栏换到它。
func (h *Hub) AddHost(target, key string, f host.Found) (sshlink.Host, error) {
	return h.AddHostVia(target, sshlink.ViaDirect, key, f)
}

// AddHostVia 按指定连法 via（ViaDirect 或 ViaDebian）记下探测过的远程设备，返回它。
func (h *Hub) AddHostVia(target, via, key string, f host.Found) (sshlink.Host, error) {
	if via != sshlink.ViaDebian {
		via = sshlink.ViaDirect
	}
	x := sshlink.Host{
		ID:         sshlink.NewID(),
		Target:     target,
		Home:       f.Home,
		DefaultCwd: f.Home,
		Via:        via,
		Hostname:   f.Hostname,
	}
	if via == sshlink.ViaDirect {
		x.HostKey = f.HostKey
		x.Key = key
	}
	first := h.Backend() == ""
	// 没存上时内存里已经有这台（见 setHosts）：后面的照做，这次运行里它能用，原因最后交回去
	saveErr := h.setHosts(append(slices.Clone(h.hosts), x))
	h.revs.Devices++
	if first {
		logSave(h.settings.SetBackend(x.ID))
		h.revs.Listed++
		h.revs.Backend++
	}
	// 只装了别的工具时（探测说的不是默认工具），新对话默认用它
	if d := f.DefaultHarness(); d != harnessdef.Default.Name() {
		logSave(h.SetDefaultHarness(x.ID, d))
	}
	h.Refresh()
	return x, saveErr
}

// RenameHost 更新设备 id 的自定义名称（本机设备仅修改本机名称，不影响用户设置目录）。主线程上调用。
func (h *Hub) RenameHost(id, name string) error {
	clean := strings.TrimSpace(name)
	if id == settings.Local {
		prevLocalName := h.settings.LocalName()
		if h.local != nil {
			h.local.customName = clean
			h.revs.Devices++
		}
		if clean != prevLocalName {
			h.revs.LocalName++
		}
		return h.settings.SetLocalName(clean)
	}
	i := slices.IndexFunc(h.hosts, func(o sshlink.Host) bool { return o.ID == id })
	if i < 0 {
		return nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].CustomName = clean
	h.revs.Devices++
	return h.setHosts(hosts)
}

// SetHostCwd 更新设备 id 的默认工作目录。对本机设备总是将用户设置的目录写入配置文件（即使与当前推导的默认值相同），
// 传空串时清除用户设置并回退到 Linux 环境默认值。主线程上调用。
func (h *Hub) SetHostCwd(id, cwd string) error {
	clean := strings.TrimSpace(cwd)
	if id == settings.Local {
		if h.local != nil {
			h.local.userCwd = clean
			h.local.effectiveCwd = h.local.resolveCwd()
			h.revs.Devices++
		}
		return h.settings.SetLocalCwd(clean)
	}
	i := slices.IndexFunc(h.hosts, func(o sshlink.Host) bool { return o.ID == id })
	if i < 0 {
		return nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].DefaultCwd = clean
	h.revs.Devices++
	return h.setHosts(hosts)
}

// UpdateHost 存改过的远程设备 x（改名、默认工作目录、私钥、认新的指纹或换连法）。连法相关的变了时会话列表按新的重连。
// 本机设备的改名与改目录请使用 RenameHost / SetHostCwd。主线程上调用。
func (h *Hub) UpdateHost(x sshlink.Host) error {
	if x.ID == settings.Local {
		return nil
	}
	i := slices.IndexFunc(h.hosts, func(o sshlink.Host) bool { return o.ID == x.ID })
	if i < 0 {
		return nil
	}
	old := h.hosts[i]
	hosts := slices.Clone(h.hosts)
	hosts[i] = x
	// 没存上时内存里已经换成新的（见 setHosts）：连接照新的重连，不然清单写着新连法、连着的还是旧的
	saveErr := h.setHosts(hosts)
	h.revs.Devices++
	if hostConnChanged(old, x) {
		h.unwatch(x.ID)
		h.closeConn(x.ID)
		h.closeBulk(x.ID)
		delete(h.remotes, x.ID)
		h.ForgetModels(x.ID)
		if old.Via != x.Via || old.Key != x.Key || (old.Via == sshlink.ViaDebian && old.Target != x.Target) {
			other := slices.DeleteFunc(h.connectedIDs(), func(id string) bool { return id == x.ID })
			var dropDebian []string
			if old.Via == sshlink.ViaDebian && old.Target != "" && (x.Via != sshlink.ViaDebian || old.Target != x.Target) {
				dropDebian = append(dropDebian, old.Target)
			}
			h.conn.Retain(other, h.unretainedDebianTargets(other, dropDebian)...)
		}
		h.Refresh()
		// 对话也照新的连法重连：开着的在新连接上重新打开，编号保持不变
		h.reopenBackend(x.ID)
	}
	return saveErr
}

// SetHostMatchedKey 在直连设备原先未指定私钥（自动模式）且刚通过认证试出 keyID 时记下该私钥并保存，
// 不走 UpdateHost，也不断开已在运行的会话列表订阅、对话连接或 SSH 连接（sshlink.Links 会直接沿用）。主线程上调用。
func (h *Hub) SetHostMatchedKey(id, keyID string) error {
	if keyID == "" {
		return nil
	}
	i := slices.IndexFunc(h.hosts, func(o sshlink.Host) bool { return o.ID == id })
	if i < 0 {
		return nil
	}
	old := h.hosts[i]
	if old.Via != sshlink.ViaDirect || old.Key != "" {
		return nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].Key = keyID
	h.revs.Devices++
	return h.setHosts(hosts)
}

// RemoveHost 删掉设备 id：只是 Zeta 不再连它，那边的会话记录不动。正看着它时侧栏换到剩下的第一台。主线程上调用。
func (h *Hub) RemoveHost(id string) error {
	idx := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
	if idx < 0 {
		return nil
	}
	removed := h.hosts[idx]
	prevBackend := h.Backend()
	prevAll := h.AllHosts()
	hosts := slices.Delete(slices.Clone(h.hosts), idx, idx+1)
	// 没存上时内存里已经删掉这台（见 setHosts）：订阅、对话和连接照样收掉
	saveErr := h.setHosts(hosts)
	h.revs.Devices++
	if h.Backend() != prevBackend {
		h.revs.Backend++
	}
	if h.AllHosts() != prevAll || (!h.AllHosts() && h.Backend() != prevBackend) {
		h.revs.Listed++
	}
	h.revs.Side++
	if h.onHostRemoved != nil {
		h.onHostRemoved(id)
	}
	h.unwatch(id)
	h.ForgetModels(id)
	h.Refresh()
	h.closeBackendConvs(id, "host_removed")
	var dropDebian []string
	if removed.Via == sshlink.ViaDebian && removed.Target != "" {
		dropDebian = append(dropDebian, removed.Target)
	}
	h.dropLinks(id, dropDebian...)
	return saveErr
}

// setHosts 换掉设备清单并存盘；存不上时内存里照样换（这次运行里能用），把原因交回去。
func (h *Hub) setHosts(hosts []sshlink.Host) error {
	h.hosts = hosts
	return h.settings.SetHosts(hosts)
}

// OtherNames 是除 id 之外各台设备的名字（起名字时查重）。
func (h *Hub) OtherNames(id string) []string {
	var names []string
	for _, x := range h.Hosts() {
		if x.ID != id {
			names = append(names, x.Name())
		}
	}
	return names
}

// logSave 记下没存上的设置：侧栏看哪台、置顶这类，没存上只是下次打开时不记得，不打扰用户。
func logSave(err error) {
	if err != nil {
		log.Printf("zeta: 设置没存上：%v", err)
	}
}

// Prompts 是常用指令（存在设置里）。
func (h *Hub) Prompts() []settings.SavedPrompt { return h.settings.Prompts() }

// SetPrompts 存常用指令。
func (h *Hub) SetPrompts(list []settings.SavedPrompt) error { return h.settings.SetPrompts(list) }
