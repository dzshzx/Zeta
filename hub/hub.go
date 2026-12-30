// Package hub 是桌面版的中枢：设备清单、侧栏看哪台设备（或全部设备）、各台的会话列表（订阅那边的 zeta-helper serve）和置顶。
// 界面只读它的状态、调它的方法，不自己连设备。
//
// 聊天窗格里的对话也在这里：开哪个会话、新对话、给对话用的各台 serve 连接（见 chat.go）。
//
// Hub 的方法都在主线程（界面线程）上调用；要等设备的事经 run 放到后台，拿到的结果经 post 交回主线程再改状态
// （界面上是窗口的 Update，改完重画）。例外是 FetchHostKey、ProbeVerified、ConfigHosts、Keys：它们不碰状态、会阻塞，在后台 goroutine 上调用。
package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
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
	// ProbeVerified 执行两步 TOFU 第二步：仅在主机公钥匹配 expected 时认证并运行远端探测。阻塞。
	ProbeVerified(ctx context.Context, target, expected, key string) (host.Found, error)
	// WatchSessions 订阅设备 h 的会话列表和各会话的忙闲，回调在后台 goroutine 上；Close 后不再回调。
	WatchSessions(h sshlink.Host, w host.SessionWatch) io.Closer
	// OpenChat 起一条到设备 h 的 serve 连接给对话用：推送、招呼、连接的变化在后台 goroutine 上交给 push、hello、problem
	// （见 host.Devices.OpenChat）。
	OpenChat(h sshlink.Host, push func(kind string, line []byte), hello func(hostlink.Hello), problem func(why string)) host.ChatLink
	// OpenBulk 另起一条到设备 h 的 serve 连接，只取大块数据（见 host.Devices.OpenBulk）。
	OpenBulk(h sshlink.Host) host.ChatLink
	// Retain 只留下 ids 这几台的直连连接。
	Retain(ids []string)
	// DropAll 统一断开所有直连 SSH 连接。
	DropAll()
	// DropIdle 静默清理无活跃租约远程主机的空闲直连 SSH（不触发重连唤醒）。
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
	// Download 把设备 h 上的普通文件 path 流式读入 dst（见 host.Devices.Download）。阻塞。
	Download(ctx context.Context, h sshlink.Host, path, document string, dst io.Writer, limit int64, progress func(int64)) (int64, error)
	// DownloadArchiveEntry 把设备 h 上压缩包 archive 内的常规文件条目 entry 流式解压写入 dst。阻塞。
	DownloadArchiveEntry(ctx context.Context, h sshlink.Host, archive, entry string, dst io.Writer, limit int64, progress func(int64)) (int64, error)
}

// SSHConfig 是本机 OpenSSH 配置的可选平台扩展端口：Windows 桌面版注入 *sshlink.OpenSSH，移动端留 nil。
type SSHConfig interface {
	// ConfigHosts 是这台电脑 ~/.ssh/config 里能选的主机。阻塞。
	ConfigHosts() ([]string, error)
	// Keys 是这台电脑 ~/.ssh 里能选的私钥。阻塞。
	Keys() []string
}

// Ports 是中枢依赖的设备端口集合：Conn 与 Files 为必选核心端口，
// SSHConfig（Windows）按平台按需注入（不需要的平台留 nil，无空壳实现）。
type Ports struct {
	Conn      Connector
	Files     Files
	SSHConfig SSHConfig
}

var (
	_ Connector = (*host.Devices)(nil)
	_ Files     = (*host.Devices)(nil)
	_ SSHConfig = (*sshlink.OpenSSH)(nil)
)

// StateRevs 是中枢各顶层状态块的单调变更版本号（仅主线程读写），在真实写点推进，
// 供上层增量投影直接判定变更而无需全量深比较。
type StateRevs struct {
	Devices    uint64 `json:"dv,omitempty"`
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
	sshConfig SSHConfig
	run       func(func())
	post      func(func())

	started              bool
	closed               bool
	hosts                []sshlink.Host
	coreSettings         map[string]*coreSettingsState
	pins                 localPins
	watches              map[string]io.Closer
	sessions             []hostlink.Session
	problems             map[string]func() string
	activity             map[string]map[string]hostlink.Activity
	lastKnownActivity    map[string]map[string]hostlink.Activity
	readState            map[string]map[string]hostlink.ReadStateEntry
	pendingRead          map[string]int64
	readInFlight         map[string]int64
	readNeedsResend      map[string]bool
	readRetryAttempt     map[string]int
	readRetryMu          sync.Mutex
	readRetryTimers      map[string]*time.Timer
	lastAlertedTurnEnd   map[string]int64
	localFinishedTurnEnd map[string]int64
	windowFocused        bool
	readingAtBottom      bool
	search               search
	view                 view
	archiveGen           map[string]uint64
	unarchiving          map[string]int
	pendingRanks         map[string]*pendingRank

	revs               StateRevs
	connProblemRev     map[string]uint64
	onForegroundChange func()
	onHostRemoved      func(id string)

	convs           *convTable
	convCache       *convSnapshotCache
	convCacheBudget int
	conns           map[string]*chatConn
	bulks           map[string]*bulkLink
	remotes         map[string]*Remote
	accountsSeq     atomic.Uint64
	quotaSeq        atomic.Uint64
	modelLists      map[modelKey]*ModelSource
	modelSeq        uint64
	alerted         func(Alert)

	phoneMu         sync.RWMutex
	phoneProvider   PhoneProviderConfig
	phoneGen        uint64
	onConvEvent     func(ConvEvent)
	hasEventHandler atomic.Bool
	trackRunning    bool
	away            atomic.Bool
	silent          atomic.Bool
	grace           atomic.Bool
	bgWatching      bool
	awayParkMu      sync.Mutex
	awayParkTimer   *time.Timer
	awayParkDelay   time.Duration

	// SearchDelay 是关键词停下多久才去搜对话内容（打字时不必每个字都搜一次）；测试里设成 0。
	SearchDelay time.Duration
	// Now 是模型缓存有效期使用的时钟（nil 时用 time.Now）；测试可替换。
	Now            func() time.Time
	bulkIdle       time.Duration
	reconnectRetry func(attempt int) time.Duration
}

// New 建中枢：设置 s，设备端口 p（Conn 与 Files 为必选，SSHConfig 按平台可选注入）；run 把要等设备的事放到后台，post 把一个函数交回主线程跑。还不连设备，界面起来后调 Start。
func New(s *settings.Settings, p Ports, run, post func(func())) *Hub {
	if p.Conn == nil || p.Files == nil {
		panic("hub.New: Conn and Files ports are required")
	}
	h := &Hub{
		settings:             s,
		conn:                 gatedConn{p.Conn},
		files:                gatedFiles{p.Files},
		sshConfig:            p.SSHConfig,
		run:                  safeWrap("hub.run", run),
		post:                 safeWrap("hub.post", post),
		hosts:                s.Hosts(),
		coreSettings:         map[string]*coreSettingsState{},
		pins:                 loadPins(s),
		watches:              map[string]io.Closer{},
		problems:             map[string]func() string{},
		conns:                map[string]*chatConn{},
		remotes:              map[string]*Remote{},
		connProblemRev:       map[string]uint64{},
		modelLists:           map[modelKey]*ModelSource{},
		activity:             map[string]map[string]hostlink.Activity{},
		lastKnownActivity:    map[string]map[string]hostlink.Activity{},
		readState:            map[string]map[string]hostlink.ReadStateEntry{},
		pendingRead:          map[string]int64{},
		readInFlight:         map[string]int64{},
		readNeedsResend:      map[string]bool{},
		readRetryAttempt:     map[string]int{},
		readRetryTimers:      map[string]*time.Timer{},
		lastAlertedTurnEnd:   map[string]int64{},
		localFinishedTurnEnd: map[string]int64{},
		windowFocused:        true,
		readingAtBottom:      true,
		convCache:            newConvSnapshotCache(defaultConvCacheBudget),
		archiveGen:           map[string]uint64{},
		unarchiving:          map[string]int{},
		pendingRanks:         map[string]*pendingRank{},
		SearchDelay:          searchDelay,
		bulks:                map[string]*bulkLink{},
		bulkIdle:             bulkIdle,
		convs:                newConvTable(),
	}
	h.settleBackend()
	return h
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

// OnHostRemoved 设置设备删除时的同步回调（仅主线程调用）。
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
	if id != "" {
		h.readingAtBottom = true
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
	if h.closed {
		return
	}
	h.started = true
	h.Refresh()
}

// Close 非阻塞幂等关闭中枢：撤销全部对话与打开等待者、取消全文检索、关闭会话订阅与长连、
// 停止后台停泊定时器并静默断开底层 SSH（不触发 KickRemote 重拨）。主线程上调用。
func (h *Hub) Close() {
	if h.closed {
		return
	}
	h.closed = true
	h.started = false
	h.stopAwayParkTimer()
	h.stopAllReadRetryTimers()
	if h.search.cancel != nil {
		h.search.cancel()
		h.search.cancel = nil
	}
	for _, e := range h.convs.list() {
		h.removeConvEntry(e.id)
		h.abandonEntryOpen(e, false)
		if e.conv != nil {
			h.convs.unbindConv(e.conv)
			e.conv = nil
		}
	}
	for id := range h.watches {
		h.unwatch(id)
	}
	for id := range h.conns {
		h.closeConn(id)
	}
	for id := range h.bulks {
		h.closeBulk(id)
	}
	h.conn.Retain(nil)
}

// SetTimeZone 更新设备连接使用的 IANA 时区（如 "Asia/Shanghai"）。
func (h *Hub) SetTimeZone(tz string) {
	h.conn.SetTimeZone(tz)
}

// DropAll 统一断开所有直连 SSH 连接（网络切换或关闭时调用）。
func (h *Hub) DropAll() {
	h.stopAwayParkTimer()
	h.conn.DropAll()
}

// RecoverDeadLinks 在网络切换清理完成后恢复已停止的会话列表订阅并重试前台失败对话：
// 仍在退避存活的 Serve 已由 DropAll 的 KickRemote 唤醒，不重复拆建；若真实 Serve 已 Ended，即便异步 Problem 尚未落盘也立即重建。主线程上调用。
func (h *Hub) RecoverDeadLinks() {
	if h.closed {
		return
	}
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

// 连接目标已换或已删除。旧目标的回执和排队中的位置写入都不再适用。
func (h *Hub) forgetTarget(id string) {
	delete(h.coreSettings, id)
	for key := range h.pendingRanks {
		if strings.HasPrefix(key, id+"/") {
			delete(h.pendingRanks, key)
		}
	}
}

func hostConnChanged(a, b sshlink.Host) bool {
	return a.Target != b.Target || a.Key != b.Key || a.HostKey != b.HostKey
}

// HostCount 返回当前设备总数，不分配切片。主线程上调用。
func (h *Hub) HostCount() int {
	return len(h.hosts)
}

func (h *Hub) hostIndex(id string) int {
	return slices.IndexFunc(h.hosts, func(x sshlink.Host) bool { return x.ID == id })
}

// Hosts 是设备清单。
func (h *Hub) Hosts() []sshlink.Host {
	all := make([]sshlink.Host, 0, len(h.hosts))
	for _, x := range h.hosts {
		all = append(all, h.decorateHost(x))
	}
	return all
}

func (h *Hub) Host(id string) (sshlink.Host, bool) {
	i := h.hostIndex(id)
	if i < 0 {
		return sshlink.Host{}, false
	}
	return h.decorateHost(h.hosts[i]), true
}

// Name 是设备 id 在界面上的名字。
func (h *Hub) Name(id string) string {
	if x, ok := h.Host(id); ok {
		return x.Name()
	}
	return locales.HubDeletedDevice()
}

// Backend 是侧栏正看着的设备：存着的那台不在清单里时是「连接」开着的第一台，都关着时是第一台；一台都没有时是空。
func (h *Hub) Backend() string {
	if stored := h.settings.Backend(); h.hostIndex(stored) >= 0 {
		return stored
	}
	if on := h.connectedIDs(); len(on) > 0 {
		return on[0]
	}
	if len(h.hosts) > 0 {
		return h.hosts[0].ID
	}
	return ""
}

// settleBackend 把 Backend 回退选中的那台存下来，之后开关别的设备的「连接」不会再换掉它。
func (h *Hub) settleBackend() {
	if b := h.Backend(); b != h.settings.Backend() {
		logSave(h.settings.SetBackend(b))
	}
}

// AllHosts：侧栏列全部设备的会话（设备菜单里选了「全部设备」）。
func (h *Hub) AllHosts() bool { return h.settings.PaneAll() && len(h.hosts) > 0 }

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
	if h.closed {
		return
	}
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
			h.unwatch(id)
			delete(h.problems, id)
			continue
		}
		if _, live := h.watches[id]; live && h.problems[id] == nil {
			continue
		}
		h.unwatch(id)
		h.watch(id)
	}
	h.ensurePhoneKeepAliveConns()
	if h.Problem() != prevProb {
		h.revs.Problem++
	}
	if h.Searching() && !slices.Equal(listed, h.search.listed) {
		h.startSearch(listed)
	}
}

func (h *Hub) watch(id string) {
	if h.closed {
		return
	}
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
		ReadState: func(u hostlink.ReadStateUpdate) {
			h.post(func() {
				if current() {
					h.readStateReceived(id, u)
				}
			})
		},
		Settings: func(s sessionproto.CoreSettings) {
			h.post(func() {
				if current() {
					h.ReceiveCoreSettings(id, s)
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
		h.dropActivity(id)
		_ = w.Close()
	}
}

func (h *Hub) dropActivity(id string) {
	if len(h.activity[id]) > 0 {
		h.changed()
		h.revs.Side++
	}
	delete(h.activity, id)
}

func (h *Hub) received(id string, u hostlink.SessionsUpdate) {
	defer h.changed()
	// 只给本次替换的会话记录旧下标。零值表示原列表中没有该会话。
	replaced := make(map[string]int, len(u.Upsert)+len(u.Remove))
	for _, s := range u.Upsert {
		replaced[s.ID] = 0
	}
	for _, sid := range u.Remove {
		replaced[sid] = 0
	}
	capacity := len(u.Upsert) + len(h.sessions)
	if u.Full {
		for i := range h.sessions {
			if h.sessions[i].Backend == id {
				capacity--
			}
		}
	}
	next := make([]hostlink.Session, 0, capacity)
	for _, s := range u.Upsert {
		parsed, err := sessionproto.ParseHarness(s.Harness)
		if err != nil {
			continue
		}
		s.Harness = parsed
		next = append(next, s)
	}
	upsertLen := len(next)
	for i, s := range h.sessions {
		if s.Backend == id {
			if _, ok := replaced[s.ID]; ok {
				replaced[s.ID] = i + 1
				continue
			}
			if u.Full {
				continue
			}
		}
		next = append(next, s)
	}
	var newlyArchived []string
	for i := range upsertLen {
		var previous hostlink.Session
		if pos := replaced[next[i].ID]; pos > 0 {
			previous = h.sessions[pos-1]
		}
		k := Key(next[i])
		h.reconcilePendingRank(k, &next[i], previous)
		if !next[i].Archived {
			h.archiveGen[k]++
		} else if !previous.Archived {
			if _, unread := h.unreadEntry(id, next[i].ID); unread {
				newlyArchived = append(newlyArchived, next[i].ID)
			}
		}
		if len(h.search.extra) > 0 {
			if _, ok := h.search.extra[k]; ok {
				h.search.extra[k] = next[i]
			}
		}
	}
	// 移出工作集不代表删除。取消置顶或取消归档的推送可能先于位置写入。
	h.sessions = next
	for _, sid := range newlyArchived {
		h.emitSessionRead(id, sid)
	}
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
		s := e.resolvedSessionFor(id)
		s.Backend = cmp.Or(s.Backend, backend)
		s.ID = cmp.Or(s.ID, id)
		return s, true
	}
	return hostlink.Session{}, false
}

// RemoteSessionTarget 是跨主机并行查会话时在主线程收集好的单台目标。
type RemoteSessionTarget struct {
	Backend string
	Remote  *Remote
}

// PrepareSessionLookup 在中枢主线程优先检查已启用主机（preferredBackend 在前）的内存缓存；
// 未命中时返回待并发查询的启用主机列表，供后台 goroutine 传给 LookupSessionTargets。
func (h *Hub) PrepareSessionLookup(id, preferredBackend string) (cached hostlink.Session, hit bool, targets []RemoteSessionTarget) {
	if id == "" {
		return hostlink.Session{}, false, nil
	}
	ids := h.connectedIDs()
	if preferredBackend != "" && h.Usable(preferredBackend) {
		if s, ok := h.Session(preferredBackend, id); ok && s.File != "" {
			return s, true, nil
		}
	}
	for _, bid := range ids {
		if bid == preferredBackend {
			continue
		}
		if s, ok := h.Session(bid, id); ok && s.File != "" {
			return s, true, nil
		}
	}
	targets = make([]RemoteSessionTarget, 0, len(ids))
	appendTarget := func(bid string) {
		if r := h.Remote(bid); r != nil {
			targets = append(targets, RemoteSessionTarget{Backend: bid, Remote: r})
		}
	}
	if preferredBackend != "" && h.Usable(preferredBackend) {
		appendTarget(preferredBackend)
	}
	for _, bid := range ids {
		if bid != preferredBackend {
			appendTarget(bid)
		}
	}
	return hostlink.Session{}, false, targets
}

// LookupSessionTargets 并发向 targets 发起 sessions.lookup，任一命中立即取消其余慢连并返回；
// 全部未命中且至少一台正常响应时返回 (零值, false, nil)，全部失败时返回首个非取消错误。
func LookupSessionTargets(ctx context.Context, targets []RemoteSessionTarget, id string) (hostlink.Session, bool, error) {
	if id == "" || len(targets) == 0 {
		return hostlink.Session{}, false, nil
	}
	lookupCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type outcome struct {
		session hostlink.Session
		found   bool
		err     error
	}
	ch := make(chan outcome, len(targets))
	for _, t := range targets {
		sshlink.Go("hub.lookup_any", func() {
			sent := false
			defer func() {
				if !sent {
					ch <- outcome{err: errors.New("lookup panicked")}
				}
			}()
			s, ok, err := LookupRemoteSession(lookupCtx, t.Remote, t.Backend, id)
			sent = true
			ch <- outcome{session: s, found: ok, err: err}
		})
	}
	var firstErr error
	anySuccess := false
	for range targets {
		res := <-ch
		if res.found {
			cancel()
			return res.session, true, nil
		}
		if res.err == nil {
			anySuccess = true
		} else if firstErr == nil && !errors.Is(res.err, context.Canceled) {
			firstErr = res.err
		}
	}
	if !anySuccess {
		if firstErr != nil {
			return hostlink.Session{}, false, firstErr
		}
		if ctx.Err() != nil {
			return hostlink.Session{}, false, ctx.Err()
		}
	}
	return hostlink.Session{}, false, nil
}

// LookupRemoteSession 经已取到的远端核心句柄 r 向 backend 发起 sessions.lookup 查询单个会话 id，供界面后台 goroutine 调用。
func LookupRemoteSession(ctx context.Context, r *Remote, backend, id string) (hostlink.Session, bool, error) {
	if id == "" {
		return hostlink.Session{}, false, nil
	}
	list, err := LookupRemoteSessions(ctx, r, backend, []string{id})
	if err != nil {
		return hostlink.Session{}, false, err
	}
	for _, s := range list {
		if s.ID == id {
			return s, true, nil
		}
	}
	return hostlink.Session{}, false, nil
}

// LookupRemoteSessions 经已取到的远端核心句柄 r 向 backend 批量发起 sessions.lookup 查询多个会话，供界面后台 goroutine 调用。
func LookupRemoteSessions(ctx context.Context, r *Remote, backend string, ids []string) ([]hostlink.Session, error) {
	if r == nil || backend == "" || len(ids) == 0 {
		return nil, nil
	}
	list, err := r.Core.LookupSessions(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]hostlink.Session, 0, len(list))
	for _, sum := range list {
		if sum.ID != "" && sum.File != "" {
			out = append(out, sessionSummaryToHostlink(backend, sum))
		}
	}
	return out, nil
}

func sessionSummaryToHostlink(backend string, sum coreapi.SessionSummary) hostlink.Session {
	cwd, _ := sum.Cwd.(string)
	if cwd == "" && sum.Cwd != nil {
		if raw, err := json.Marshal(sum.Cwd); err == nil && string(raw) != "null" {
			cwd = string(raw)
		}
	}
	harness := sum.Harness
	if parsed, err := sessionproto.ParseHarness(harness); err == nil {
		harness = parsed
	}
	return hostlink.Session{
		ID:             sum.ID,
		File:           sum.File,
		Cwd:            cwd,
		Title:          sum.Title,
		Preview:        sum.Preview,
		PreviewCode:    sum.PreviewCode,
		Harness:        harness,
		Updated:        sum.Updated,
		Created:        sum.Created,
		Replied:        sum.Replied,
		Rank:           sum.Rank,
		RankRev:        sum.RankRev,
		External:       sum.External,
		Shared:         sum.Shared,
		SharedNoteCode: sum.SharedNoteCode,
		SharedNote:     sum.SharedNote,
		Archived:       sum.Archived,
		Pinned:         sum.Pinned,
		Ended:          !sum.Live,
		Backend:        backend,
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

type view struct {
	fresh    bool
	now      time.Time
	current  hostlink.Session
	ordered  []hostlink.Session
	groups   Groups
	archived []hostlink.Session
}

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

func (h *Hub) withCurrent(current hostlink.Session, now time.Time) []hostlink.Session {
	if current.ID == "" || !slices.Contains(h.Listed(), current.Backend) ||
		slices.ContainsFunc(h.sessions, func(s hostlink.Session) bool { return sameSession(s, current) }) {
		return h.sessions
	}
	ms := now.UnixMilli()
	if parsed, err := sessionproto.ParseHarness(current.Harness); err == nil {
		current.Harness = parsed
	}
	if current.File != "" || current.RankRev > 0 {
		if current.RankRev == 0 {
			current.Rank = cmp.Or(current.Rank, float64(current.Created))
		}
		return append([]hostlink.Session{current}, h.sessions...)
	}
	current.Updated = cmp.Or(current.Updated, ms)
	current.Created = cmp.Or(current.Created, ms)
	current.Replied = cmp.Or(current.Replied, ms)
	current.Rank = cmp.Or(current.Rank, float64(ms))
	return append([]hostlink.Session{current}, h.sessions...)
}

// Key 是会话 s 在各台设备之间不重的键（多选、新回答的标记、搜索的命中都用它）：设备编号/会话号。
func Key(s hostlink.Session) string { return settings.PinKey(s.Backend, s.ID) }

// FetchHostKey 见 Connector；在后台 goroutine 上调用。
func (h *Hub) FetchHostKey(ctx context.Context, target string) (sshlink.HostKeyInfo, error) {
	return h.conn.FetchHostKey(ctx, target)
}

// ProbeVerified 执行两步 TOFU 第二步：仅在主机公钥匹配 expected 时完成认证和远端探测。阻塞，在后台 goroutine 上调用。
func (h *Hub) ProbeVerified(ctx context.Context, target, expected, key string) (host.Found, error) {
	return h.conn.ProbeVerified(ctx, target, expected, key)
}

// ConfigHosts 是能从 SSH 配置导入的主机：已经加过的、localhost 不列。阻塞。
func (h *Hub) ConfigHosts(known []string) ([]string, error) {
	if h.sshConfig == nil {
		return nil, nil
	}
	all, err := h.sshConfig.ConfigHosts()
	return slices.DeleteFunc(all, func(a string) bool { return a == "localhost" || slices.Contains(known, a) }), err
}

// Keys 返回桌面端 ~/.ssh 下可选的私钥清单；未注入 SSHConfig 端口的平台返回 nil。
func (h *Hub) Keys() []string {
	if h.sshConfig == nil {
		return nil
	}
	return h.sshConfig.Keys()
}

// AddHost 记下直连探测过的设备（地址 target、私钥 key、查到的 f），返回它。还没有设备时侧栏换到它。
func (h *Hub) AddHost(target, key string, f host.Found) (sshlink.Host, error) {
	x := sshlink.Host{
		ID:       sshlink.NewID(),
		Target:   target,
		Home:     f.Home,
		Hostname: f.Hostname,
		HostKey:  f.HostKey,
		Key:      key,
	}
	if parsed, err := sessionproto.ParseHarness(f.DefaultHarness()); err == nil {
		h.coreState(x.ID).snap.DefaultHarness = parsed
	}
	first := h.Backend() == ""
	saveErr := h.setHosts(append(slices.Clone(h.hosts), x))
	h.revs.Devices++
	if first {
		logSave(h.settings.SetBackend(x.ID))
		h.revs.Listed++
		h.revs.Backend++
	}
	h.Refresh()
	return h.decorateHost(x), saveErr
}

// RenameHost 更新设备 id 的自定义名称。主线程上调用。
func (h *Hub) RenameHost(id, name string) error {
	clean := strings.TrimSpace(name)
	i := h.hostIndex(id)
	if i < 0 {
		return nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].CustomName = clean
	h.revs.Devices++
	return h.setHosts(hosts)
}

// UpdateHost 存改过的远程设备 x（改名、私钥、认新的指纹）。连法相关的变了时会话列表按新的重连。
// 远程默认工作目录已收拢到目标主机核心，不再持久化在 remoteHosts 中。主线程上调用。
func (h *Hub) UpdateHost(x sshlink.Host) error {
	i := h.hostIndex(x.ID)
	if i < 0 {
		return nil
	}
	old := h.hosts[i]
	x.DefaultCwd = old.DefaultCwd
	hosts := slices.Clone(h.hosts)
	hosts[i] = x
	saveErr := h.setHosts(hosts)
	h.revs.Devices++
	if hostConnChanged(old, x) {
		if old.Target != x.Target {
			h.forgetTarget(x.ID)
		}
		h.unwatch(x.ID)
		h.closeConn(x.ID)
		h.closeBulk(x.ID)
		delete(h.remotes, x.ID)
		h.ForgetModels(x.ID)
		if old.Key != x.Key {
			other := slices.DeleteFunc(h.connectedIDs(), func(id string) bool { return id == x.ID })
			h.conn.Retain(other)
		}
		h.Refresh()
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
	i := h.hostIndex(id)
	if i < 0 {
		return nil
	}
	old := h.hosts[i]
	if old.Key != "" {
		return nil
	}
	hosts := slices.Clone(h.hosts)
	hosts[i].Key = keyID
	h.revs.Devices++
	return h.setHosts(hosts)
}

// RemoveHost 删掉设备 id：只是 Zeta 不再连它，那边的会话记录不动。正看着它时侧栏换到剩下的第一台。主线程上调用。
func (h *Hub) RemoveHost(id string) error {
	idx := h.hostIndex(id)
	if idx < 0 {
		return nil
	}
	prevBackend := h.Backend()
	prevAll := h.AllHosts()
	hosts := slices.Delete(slices.Clone(h.hosts), idx, idx+1)
	saveErr := h.setHosts(hosts)
	h.settleBackend()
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
	h.forgetTarget(id)
	h.clearHostReadState(id)
	h.unwatch(id)
	h.ForgetModels(id)
	h.Refresh()
	h.closeBackendConvs(id, "host_removed")
	h.snapshotCache().DeleteBackend(id)
	h.dropLinks(id)
	return saveErr
}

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

func logSave(err error) {
	if err != nil {
		log.Printf("zeta: 设置没存上：%v", err)
	}
}

// Prompts 是常用指令（存在设置里）。
func (h *Hub) Prompts() []settings.SavedPrompt { return h.settings.Prompts() }

func (h *Hub) SetPrompts(list []settings.SavedPrompt) error { return h.settings.SetPrompts(list) }
