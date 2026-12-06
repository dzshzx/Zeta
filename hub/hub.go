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
	"io"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Devices 是中枢碰设备的几样事。真的是 host.Devices；界面测试里换成假的，不连设备。
type Devices interface {
	// Probe 直连 target 查一次（见 host.Probe）。阻塞。
	Probe(target, expected, key string) (host.Found, error)
	// ProbeVia 按连法 via（ViaDirect 或 ViaDebian）探测 target 一次。阻塞。
	ProbeVia(target, via, expected, key string) (host.Found, error)
	// WatchSessions 订阅设备 h 的会话列表和各会话的忙闲，回调在后台 goroutine 上；Close 后不再回调。
	WatchSessions(h sshlink.Host, w host.SessionWatch) io.Closer
	// ConfigHosts 是这台电脑 ~/.ssh/config 里能选的主机。阻塞。
	ConfigHosts() ([]string, error)
	// Keys 是这台电脑 ~/.ssh 里能选的私钥。阻塞。
	Keys() []string
	// PrepareRetain 同步只留下 ids 这几台的直连连接并收集待关闭的经 Debian 目标，返回可在主循环外执行的关闭主连接函数。
	PrepareRetain(ids []string, dropDebianTargets ...string) func()
	// DropAll 统一断开所有直连 SSH 与经 Debian 建立的 OpenSSH ControlMaster 连接。
	DropAll(targets ...string)
	// SetLocal 直接设置（nil 表示停用）本机 Debian 执行环境。
	SetLocal(env *hostlink.DebianEnv)
	// SetLocalConfig 按配置启用或更新本机 Debian 环境（Rootfs 为空时停用）。
	SetLocalConfig(cfg hostlink.DebianConfig)
	// SetLocalSharedFolders 更新本机 Debian 的共享文件夹挂载表。
	SetLocalSharedFolders(folders []hostlink.SharedFolder)
	// SetTimeZone 更新设备连接使用的 IANA 时区。
	SetTimeZone(tz string)
	// OpenChat 起一条到设备 h 的 serve 连接给对话用：推送、招呼、连接的变化在后台 goroutine 上交给 push、hello、problem
	// （见 host.Devices.OpenChat）。
	OpenChat(h sshlink.Host, push func(line []byte), hello func(hostlink.Hello), problem func(why string)) host.ChatLink
	// OpenBulk 另起一条到设备 h 的 serve 连接，只取大块数据（见 host.Devices.OpenBulk）。
	OpenBulk(h sshlink.Host) host.ChatLink
	// CheckDir 看设备 h 上进不进得去目录 path：进不去时是本地化错误，进得去是 nil，查不成时是第二个错误。阻塞。
	CheckDir(h sshlink.Host, path string) (error, error)
	// Upload 把本机的文件、文件夹或一段内容传到设备 h 上，返回那边的路径（见 host.Devices.Upload）。阻塞。
	Upload(ctx context.Context, h sshlink.Host, u host.Upload, progress func(int64)) (string, error)
	// RemoveUploaded 删掉设备 h 上 Upload 传上去的 path 那一次的目录（见 host.Devices.RemoveUploaded）。阻塞。
	RemoveUploaded(h sshlink.Host, path string)
	// CheckPath 查设备 h 上的路径是什么。阻塞。
	CheckPath(h sshlink.Host, path string) (hostlink.PathKind, error)
	// EnsureLocalHelper 确认手机本机 Debian 里装好了 zeta-helper，返回它相对家目录的路径（见 host.Devices.EnsureLocalHelper）。阻塞。
	EnsureLocalHelper() (string, error)
}

// Hub 见包的说明。
type Hub struct {
	settings *settings.Settings
	devices  Devices
	run      func(func())
	post     func(func())

	local    *sshlink.Host         // 可选的手机本机 Debian 设备（默认 nil，不改变桌面/iOS 行为）
	localCfg hostlink.DebianConfig // 上次生效的本机 Debian 配置，用于判断连接参数是否变化
	started  bool                  // Start 调用后为真
	hosts    []sshlink.Host
	pins     localPins                               // 本机设置里还没迁到核心的置顶（pins.go）
	watches  map[string]io.Closer                    // 订阅着的设备
	sessions []hostlink.Session                      // 列着的各台的会话，合在一起，不按什么排（侧栏的先后见 sorted）
	problems map[string]func() string                // 各台没读成会话列表的原因（显示时按界面当前的语言出字）
	activity map[string]map[string]hostlink.Activity // 各台的核心报的各会话忙闲：设备 → 会话号 → 样子
	unread   map[string]bool                         // 不在眼前时答完了一轮、还没点开看的会话（按 Key）
	search   search                                  // 侧栏的搜索（search.go）
	view     view                                    // 侧栏的分组和归档，算好的（Groups）

	chat        *Chat                     // 聊天窗格里的对话
	conns       map[string]*chatConn      // 各台给对话用的 serve 连接
	bulks       map[string]*bulkLink      // 各台取大块数据的 serve 连接（bulk.go）
	remotes     map[string]*Remote        // 设置里各台的 Claude Code 配置、账号与额度（remote.go）
	accountsSeq atomic.Uint64             // 账号/额度异步回调推进序号，供 state.delta 发出显式变更信号
	modelLists  map[modelKey]*ModelSource // 各台设备各工具的模型来源缓存（models.go）
	modelSeq    uint64                    // 模型来源唯一键序号
	alerted     func(Alert)               // 收提醒的（notify.go）

	phoneCfg        chat.OpenOptions              // 新开对话默认的手机工具与 MCP 配置（events.go）
	onConvEvent     func(ConvEvent)               // 全部活跃对话的结构化事件回调（events.go）
	hasEventHandler atomic.Bool                   // 是否注册了 onConvEvent（避免影响未监听时的同步清 busy）
	trackRunning    bool                          // 是否按 conv.activity 自动在后台接回进行中会话（Android 启用）
	away            atomic.Bool                   // 界面不在眼前：不订阅会话列表，闲着的对话连接关掉（away.go）
	bgWatching      bool                          // 是否有悬浮胶囊/数字助理正在后台观看对话（away.go，主线程读写）
	bg              map[string]*BackgroundSession // 后台活跃对话（定时任务、通知触发、openRunning），按 ConvID
	opening         []*openingConv                // 正在进行 conv.open 的在途请求（open.go）
	forking         []*forkingConv                // 正在进行 conv.fork 的在途请求（fork.go）
	metaMu          sync.Mutex                    // 保护 convs 映射（后台 Open 成功后可立即写入 unattended）
	convs           map[*chat.Conversation]*convMeta
	convSeq         uint64 // 已发出的 ConvID 个数，metaMu 保护

	// SearchDelay 是关键词停下多久才去搜对话内容（打字时不必每个字都搜一次）；测试里设成 0。
	SearchDelay time.Duration
	// Now 是模型缓存有效期使用的时钟（nil 时用 time.Now）；测试可替换。
	Now func() time.Time
	// bulkIdle 是取大块数据的连接闲多久关掉；测试里改短。
	bulkIdle time.Duration
	// reconnectRetry 是重连后 Reconnected 失败的重试间隔（nil 时走 defaultReconnectRetry）；测试里改短。
	reconnectRetry func(attempt int) time.Duration
}

// New 建中枢：设置 s，设备 d；run 把要等设备的事放到后台，post 把一个函数交回主线程跑。还不连设备，界面起来后调 Start。
func New(s *settings.Settings, d Devices, run, post func(func())) *Hub {
	return &Hub{settings: s, devices: gated{d}, run: safeWrap("hub.run", run), post: safeWrap("hub.post", post), hosts: s.Hosts(), pins: loadPins(s),
		watches: map[string]io.Closer{}, problems: map[string]func() string{}, conns: map[string]*chatConn{}, remotes: map[string]*Remote{},
		modelLists: map[modelKey]*ModelSource{},
		activity:   map[string]map[string]hostlink.Activity{}, unread: map[string]bool{}, SearchDelay: searchDelay,
		bulks: map[string]*bulkLink{}, bulkIdle: bulkIdle,
		bg: map[string]*BackgroundSession{}, convs: map[*chat.Conversation]*convMeta{}}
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

// HasLocal 表示当前中枢是否已配置并启用了本机 Debian 环境（桌面版与 iOS 版默认为 false）。
func (h *Hub) HasLocal() bool { return h.local != nil }

// SetLocal 按 cfg 启用或更新本机 Debian 环境；cfg.Rootfs 为空时停用本机 Debian。主线程上调用。
func (h *Hub) SetLocal(cfg hostlink.DebianConfig) {
	if cfg.Rootfs == "" {
		h.clearLocal()
		return
	}
	h.devices.SetLocalConfig(cfg)
	h.applyLocalConfig(cfg)
}

// SetLocalEnv 直接设置（传入 nil 表示停用）本机 Debian 环境实例。主线程上调用。
func (h *Hub) SetLocalEnv(env *hostlink.DebianEnv) {
	if env == nil {
		h.clearLocal()
		return
	}
	h.devices.SetLocal(env)
	h.applyLocalConfig(env.Config())
}

// SetLocalSharedFolders 更新本机 Debian 的共享文件夹挂载表。
func (h *Hub) SetLocalSharedFolders(folders []hostlink.SharedFolder) {
	h.devices.SetLocalSharedFolders(folders)
}

// SetTimeZone 更新设备连接使用的 IANA 时区（如 "Asia/Shanghai"）。
func (h *Hub) SetTimeZone(tz string) {
	h.devices.SetTimeZone(tz)
}

// PrepareDropAll 在主线程上收集当前经本机 Debian 的主机目标快照，返回可在后台安全执行的断开函数，避免阻塞主循环。
func (h *Hub) PrepareDropAll() func() {
	var targets []string
	for _, x := range h.hosts {
		if x.Via == sshlink.ViaDebian && x.Target != "" {
			targets = append(targets, x.Target)
		}
	}
	devices := h.devices
	return func() {
		devices.DropAll(targets...)
	}
}

// DropAll 统一断开所有直连 SSH 连接并清理经本机 Debian 建立的 OpenSSH ControlMaster 套接字（网络切换时调用）。
func (h *Hub) DropAll() {
	h.PrepareDropAll()()
}

func (h *Hub) clearLocal() {
	had := h.local != nil
	h.local = nil
	h.localCfg = hostlink.DebianConfig{}
	h.devices.SetLocal(nil)
	h.DropDebianConversations()
	if had && h.started {
		h.Refresh()
	}
}

func (h *Hub) applyLocalConfig(cfg hostlink.DebianConfig) {
	had := h.local != nil
	changedConn := had && localConnChanged(h.localCfg, cfg)
	h.localCfg = cfg
	h.local = &sshlink.Host{
		ID:         settings.Local,
		CustomName: h.settings.LocalName(),
		Hostname:   cmp.Or(cfg.DisplayName, settings.Local),
		Target:     settings.Local,
		Home:       cfg.Home,
		DefaultCwd: cmp.Or(h.settings.LocalCwd(), cfg.DefaultCwd, cfg.Home, "/workspace"),
		Via:        sshlink.ViaDebian,
	}
	if changedConn {
		h.DropDebianConversations()
	}
	if h.started {
		h.Refresh()
	}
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
	all = append(all, *h.local)
	all = append(all, h.hosts...)
	return all
}

// Host 是编号 id 的设备。
func (h *Hub) Host(id string) (sshlink.Host, bool) {
	if id == settings.Local && h.local != nil {
		return *h.local, true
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
	logSave(h.settings.SetPaneAll(false))
	logSave(h.settings.SetBackend(id))
	h.Refresh()
}

// ListAll 让侧栏列全部设备的会话（新对话仍开在 Backend 那台，换台见 NewChatOn）。
func (h *Hub) ListAll() {
	if len(h.Hosts()) == 0 {
		return
	}
	logSave(h.settings.SetPaneAll(true))
	h.Refresh()
}

// Refresh 让列着的各台的会话列表跟上那边：还没订阅的订阅上，订阅着但连不上的马上重连，不再列着的断开、它的会话拿掉；
// 「连接」关着的不订阅，留着上次的会话，问题那一行不提它（断开是用户自己关的）；界面不在眼前时（SetAway）各台都这样。
func (h *Hub) Refresh() {
	listed := h.Listed()
	for id := range h.watches {
		if !slices.Contains(listed, id) {
			h.unwatch(id)
		}
	}
	h.sessions = slices.DeleteFunc(h.sessions, func(s hostlink.Session) bool { return !slices.Contains(listed, s.Backend) })
	for k, s := range h.search.extra {
		if !slices.Contains(listed, s.Backend) {
			delete(h.search.extra, k)
		}
	}
	for id := range h.problems {
		if !slices.Contains(listed, id) {
			delete(h.problems, id)
		}
	}
	for id := range h.activity {
		if !slices.Contains(listed, id) {
			delete(h.activity, id)
		}
	}
	h.changed()
	for _, id := range listed {
		if h.away.Load() || h.Off(id) {
			h.unwatch(id) // 会话留着上次的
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
}

// watch 订阅设备 id 的会话列表。推来的经 post 回主线程，订阅已经换掉的不算。
func (h *Hub) watch(id string) {
	x, _ := h.Host(id)
	var w io.Closer
	current := func() bool { return w != nil && h.watches[id] == w }
	w = h.devices.WatchSessions(x, host.SessionWatch{
		Hello: func(hello hostlink.Hello) {
			h.post(func() {
				if current() {
					h.greeted(id, hello)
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
				if why == "" {
					delete(h.problems, id)
				} else {
					h.problems[id] = func() string { return locales.HubListFailed(why) }
				}
			})
		},
	})
	h.watches[id] = w
}

func (h *Hub) unwatch(id string) {
	if w, ok := h.watches[id]; ok {
		delete(h.watches, id)
		delete(h.activity, id) // 断开了就不留过时的忙闲
		_ = w.Close()
	}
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
		if k := Key(upsert[i]); len(h.search.extra) > 0 {
			if _, ok := h.search.extra[k]; ok {
				h.search.extra[k] = upsert[i]
			}
		}
	}
	for _, sid := range u.Remove {
		dropped[sid] = true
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
	if c := h.chat; c != nil && c.Backend == backend && c.Session.ID == id {
		return c.Session, true
	}
	return hostlink.Session{}, false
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

// Groups 是侧栏的分组，组内的先后和分组都照所选的排序（Sort，见 order.go）：最新回答、发起时间是置顶、今天、更早
// （今天按 now 所在时区的零点算，比的是所选的那个时间），手动排序是置顶和其余的一整组 Chats（这时 Today、Earlier 是空的）。
// 归档的不列。
type Groups struct {
	Pinned, Today, Earlier, Chats []hostlink.Session
}

// view 是按列表算好的侧栏分组和归档：列表、置顶、排序、列哪几台变了（changed）、开着的会话换了或过了零点才重算，
// 侧栏每帧取它不必每次都分一遍。
type view struct {
	fresh    bool
	now      time.Time // 上次算时的 now（拖动排序时照它重算）
	today    int64
	current  hostlink.Session
	ordered  []hostlink.Session // 全部（连同 current、归档的），照所选的排序
	groups   Groups
	archived []hostlink.Session
}

// changed：列表、置顶、排序或列哪几台变了，侧栏的分组要重算。
func (h *Hub) changed() { h.view.fresh = false }

// Groups 把列着的会话分组。current 是聊天窗格里开着的会话（没有会话号时不算）：列表里还没有它（新对话刚有了会话号、
// 那边的列表还没推来，或在最近 100 个之外）时也放进来，正开着的那个一直找得到。结果只读。
func (h *Hub) Groups(now time.Time, current hostlink.Session) Groups {
	return h.sorted(now, current).groups
}

// Archived 是列着的会话里归档了的（current 同 Groups），照所选的排序。结果只读。
func (h *Hub) Archived(now time.Time, current hostlink.Session) []hostlink.Session {
	return h.sorted(now, current).archived
}

// Ordered 是列着的会话（current 同 Groups，归档的也在），照所选的排序，置顶的不提前。结果只读。
func (h *Hub) Ordered(now time.Time, current hostlink.Session) []hostlink.Session {
	return h.sorted(now, current).ordered
}

// sorted 是算好的分组和归档，没算过或过时了先算。
func (h *Hub) sorted(now time.Time, current hostlink.Session) *view {
	today := startOfDay(now)
	v := &h.view
	if v.fresh && v.today == today && v.current == current {
		return v
	}
	mode := h.Sort()
	*v = view{fresh: true, now: now, today: today, current: current}
	v.ordered = slices.Clone(h.withCurrent(current, now))
	slices.SortFunc(v.ordered, func(a, b hostlink.Session) int { return compareIn(mode, a, b) })
	for _, s := range v.ordered {
		switch {
		case s.Archived:
			v.archived = append(v.archived, s)
		case h.Pinned(s):
			v.groups.Pinned = append(v.groups.Pinned, s)
		case mode == settings.SortManual:
			v.groups.Chats = append(v.groups.Chats, s)
		case inToday(mode, s, today):
			v.groups.Today = append(v.groups.Today, s)
		default:
			v.groups.Earlier = append(v.groups.Earlier, s)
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

// Probe、ProbeVia、ConfigHosts、Keys 见 Devices；在后台 goroutine 上调用。
func (h *Hub) Probe(target, expected, key string) (host.Found, error) {
	return h.devices.Probe(target, expected, key)
}

// ProbeVia 按连法 via（ViaDirect 或 ViaDebian）探测目标一次。阻塞，在后台 goroutine 上调用。
func (h *Hub) ProbeVia(target, via, expected, key string) (host.Found, error) {
	return h.devices.ProbeVia(target, via, expected, key)
}

// ConfigHosts 是能从 SSH 配置导入的主机：已经加过的、localhost 不列。阻塞。
func (h *Hub) ConfigHosts(known []string) ([]string, error) {
	all, err := h.devices.ConfigHosts()
	return slices.DeleteFunc(all, func(a string) bool { return a == "localhost" || slices.Contains(known, a) }), err
}

// Keys 见 Devices。
func (h *Hub) Keys() []string { return h.devices.Keys() }

// EnsureLocalHelper 见 Devices。
func (h *Hub) EnsureLocalHelper() (string, error) { return h.devices.EnsureLocalHelper() }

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
	if first {
		logSave(h.settings.SetBackend(x.ID))
	}
	// 只装了别的工具时（探测说的不是默认工具），新对话默认用它
	if d := f.DefaultHarness(); d != harnessdef.Default.Name() {
		logSave(h.SetDefaultHarness(x.ID, d))
	}
	h.Refresh()
	return x, saveErr
}

// PrepareUpdateHost 在主线程上存改过的设备 x（改名、默认工作目录、私钥、认新的指纹或换连法）并在连法变化时重连，
// 返回可在主循环外执行的清理函数以关闭不再保留的经 Debian OpenSSH 主连接。
func (h *Hub) PrepareUpdateHost(x sshlink.Host) (func(), error) {
	if x.ID == settings.Local {
		name := strings.TrimSpace(x.CustomName)
		cwd := strings.TrimSpace(x.DefaultCwd)
		// 调用方多半是拿 Host(Local) 的整份副本改一项再交来：目录和现在用的一样时它是推算出来的默认值，不当成用户定的存下去，
		// 不然只改个名字，以后 Linux 环境换了默认目录也跟不上
		setCwd := cwd != "" && (h.local == nil || cwd != h.local.DefaultCwd)
		if h.local != nil {
			h.local.CustomName = name
			if setCwd {
				h.local.DefaultCwd = cwd
			}
		}
		if err := h.settings.SetLocalName(name); err != nil {
			return func() {}, err
		}
		if setCwd {
			if err := h.settings.SetLocalCwd(cwd); err != nil {
				return func() {}, err
			}
		}
		return func() {}, nil
	}
	i := slices.IndexFunc(h.hosts, func(o sshlink.Host) bool { return o.ID == x.ID })
	if i < 0 {
		return func() {}, nil
	}
	old := h.hosts[i]
	hosts := slices.Clone(h.hosts)
	hosts[i] = x
	// 没存上时内存里已经换成新的（见 setHosts）：连接照新的重连，不然清单写着新连法、连着的还是旧的
	saveErr := h.setHosts(hosts)
	closeMasters := func() {}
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
			if fn := h.devices.PrepareRetain(other, h.unretainedDebianTargets(other, dropDebian)...); fn != nil {
				closeMasters = fn
			}
		}
		h.Refresh()
		// 对话也照新的连法重连：开着的在新连接上重新打开，编号保持不变
		h.reopenBackend(x.ID)
	}
	return closeMasters, saveErr
}

// UpdateHost 存改过的设备 x（改名、默认工作目录、私钥、认新的指纹或换连法）。连法相关的变了时会话列表按新的重连。
func (h *Hub) UpdateHost(x sshlink.Host) error {
	closeMasters, err := h.PrepareUpdateHost(x)
	if closeMasters != nil {
		closeMasters()
	}
	return err
}

// SetHostMatchedKey 在直连设备原先未指定私钥（自动模式）且刚通过认证试出 keyID 时记下该私钥并落盘，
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
	return h.setHosts(hosts)
}

// PrepareRemoveHost 在主线程上删掉设备 id 并同步清理状态，
// 返回可在主循环外执行的清理函数以关闭不再保留的经 Debian OpenSSH 主连接。
func (h *Hub) PrepareRemoveHost(id string) (func(), error) {
	idx := slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
	if idx < 0 {
		return func() {}, nil
	}
	removed := h.hosts[idx]
	hosts := slices.Delete(slices.Clone(h.hosts), idx, idx+1)
	// 没存上时内存里已经删掉这台（见 setHosts）：订阅、对话和连接照样收掉
	saveErr := h.setHosts(hosts)
	h.unwatch(id)
	h.ForgetModels(id)
	h.Refresh()
	if c := h.chat; c != nil && c.Backend == id {
		h.closeChatWithReason("host_removed")
	}
	h.closeBackgroundForBackend(id, "host_removed")
	var dropDebian []string
	if removed.Via == sshlink.ViaDebian && removed.Target != "" {
		dropDebian = append(dropDebian, removed.Target)
	}
	closeMasters := h.dropLinksAsync(id, dropDebian...)
	if closeMasters == nil {
		closeMasters = func() {}
	}
	return closeMasters, saveErr
}

// RemoveHost 删掉设备 id：只是 Zeta 不再连它，那边的会话记录不动。正看着它时侧栏换到剩下的第一台。
func (h *Hub) RemoveHost(id string) error {
	closeMasters, err := h.PrepareRemoveHost(id)
	if closeMasters != nil {
		closeMasters()
	}
	return err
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
