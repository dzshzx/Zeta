// Package mobile 是 Android（经 hub/androidbridge 与 cmd/zeta-hub）与 iOS（经 cmd/zeta-ios）共用的移动端核心桥：
// 把桌面版的中枢（hub）跑在移动端，使用自身 Ed25519 密钥或导入私钥认证（不读 ~/.ssh），向上层只露按方法名调用的 JSON
// Call 和「有变化了」回调；协议写在 docs/ios.md「核心桥」与 docs/core.md。
//
// 中枢的方法要在同一个线程上调（见 hub 的包说明）。这里自己起一个 goroutine 当那个线程：中枢的 post 和界面的每次 Call
// 都排进它，逐个跑完后通知界面一次。会阻塞的（探测）不进这个 goroutine，在调用方的线程上跑。
package mobile

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata" // Android x86_64 模拟器（GOOS=linux）与 iOS 无系统 zoneinfo，内嵌一份保证 LoadLocation 可用

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Config 是起核心要的几样。
type Config struct {
	// Dir 是设置目录（应用的 Application Support 下），设置文件的格式同桌面版。
	Dir string
	// KeyStore 是直连 SSH 认证与导入密钥管理的统一密钥库端口：iOS 传入 MemoryKeyStore，Android 传入管道回调适配器。
	KeyStore host.KeyStore
	// Device 是这台手机的名字，对话连接连上时报给核心（core.client），别的客户端看到会话被占着时说在哪台设备上。空是不报。
	Device string
	// Changed 在状态有了变化时调，在核心的 goroutine 上；界面收到后自己挑时候调 Call("state")。
	Changed func()
	// Event 在任意活跃对话产生结构化事件（turnEnding/turnFinished/pendingChanged/conv.mcp 等）时调；iOS 传 nil 不受影响。
	Event func(Event)
	// Devices 可选的自定义设备层（Android 子进程注入带管道 SSH 认证与本机 Debian 的 Devices）；nil 时按 iOS 默认用 KeyStore 构建。
	Devices hub.Devices
	// TrackRunning 为真时自动按核心忙闲（conv.activity）在后台接回正在进行的会话；iOS 默认 false。
	TrackRunning bool
	// Away 为真时起来就当界面不在眼前（hub.SetAway）：Android 在后台被拉起时，回到前台前不订阅会话列表。
	Away bool
	// UIDrafts 为真时输入框的字和草稿归界面管（Android）：界面经 drafts.save、drafts.rekey、drafts.forget 交草稿，
	// 输入栏（composer.go）不跟着对话记草稿，草稿只有界面一个写入方。iOS 为假，字经 composer.draft 交给输入栏管。
	UIDrafts bool
	// Log 是 Zeta 自己的运行日志（入口打开，标准库 log 也接到它），设置里的诊断页看它；nil 时诊断页没有这一组。
	Log *runlog.Log
	// TimeZone 是设备当前的 IANA 时区（如 "Asia/Shanghai"）；Android 上 Go 的 time.Local 固定为 UTC，靠此字段按设备时区格式化本地时间。
	TimeZone string
	// Location 是已解析的设备时区（可选）；调用方已在启动前解析时直接传入，避免重复读取 tzdata。
	Location *time.Location
}

// Core 见包的说明。
type Core struct {
	hub      *hub.Hub
	dev      hub.Devices
	changed  func()
	keys     host.KeyStore
	memKeys  *MemoryKeyStore // 传入 MemoryKeyStore（iOS）时可用，提供 key / key.load / key.import / key.delete
	resolver sshlink.Resolver
	links    *sshlink.Links // Start 按默认方式构建时持有，供 dropDirectKey 断开正在用该密钥的直连
	// uiDrafts 见 Config.UIDrafts。
	uiDrafts bool
	dir      string                        // 设置目录，诊断包带上它下面 diag/ 里的文件
	log      *runlog.Log                   // Zeta 自己的运行日志，见 Config.Log
	loc      atomic.Pointer[time.Location] // 设备时区，供格式化重置时间、会话列表日期等；nil 时回退 time.Local

	eventMu sync.RWMutex
	onEvent func(Event)

	// 排给核心 goroutine 的事，按排进来的先后跑。不设上限：排的一方可能就是核心 goroutine 自己（中枢在主线程上也会 post），
	// 有上限的通道满了会卡死。wake 有事可做时有一个信号。
	queueMu  sync.Mutex
	queue    []job
	wake     chan struct{}
	closed   bool
	stopOnce sync.Once
	loopDone chan struct{}

	mu         sync.Mutex
	probes     map[string]probed // 探测过、还没加的设备：凭据 → 探测结果
	dirPickers dirPickerPool     // 移动端目录选择器托管的 hub/dirpicker.State 会话（dirs.go）

	seq atomic.Uint64 // 单调递增的状态序号，核心 goroutine 每跑完一件不是 quiet 的事递增；任意 goroutine 可读

	// 下面只在核心的 goroutine 上读写。
	resynced bool               // 调用 resync 后下次 state.delta 强制回退全量
	baseline *stateBaseline     // 上次交付给客户端的基准快照（用于计算增量 state.delta）
	shown    *chat.Conversation // 上次 state 交给界面的对话：换了对话时条目整份重发
	sidebar  sidebar            // 侧栏的提醒和没成的操作（sessions.go）
	composer *composer          // 输入栏（composer.go），comp 建
	relay    *relayDraft        // 账号页上正在添加或编辑的中转（accounts.go）

	said map[string]saidHarnesses // 各台设备的工具描述按界面语言说好的（harnesses.go，也只在核心的 goroutine 上读写）

	// 订阅着的后台对话（watchconv.go，也只在核心的 goroutine 上读写）：编号排好序；各自上次交了条目的是哪个对话，换了或还没交过时整份重发。
	bgWatch []string
	bgShown map[string]*chat.Conversation

	// 退后台推送节流：hub.Away() 且无 bgWatch 时，非关键流式推送（conv.items 正文追加、last_activity、live_usage）
	// 不唤醒界面；关键状态变化、工具步骤变化、关键事件、客户端主动请求或切回前台时立即推送。
	awayUrgent    atomic.Bool
	awaySnap      awaySummary
	awaySnapValid bool
	// accountsSeq 记录 mobile 侧同步触发的账号/中转/额度操作序号，与 hub.AccountsSeq() 合并驱动 state.delta 的 accounts_changed。
	accountsSeq uint64
}

// job 是排给核心 goroutine 的一件事；quiet 的（界面自己来取状态）跑完不算有变化，不然界面每取一次就又被叫来取一次。
// urgent 为真表示由客户端主动发起的调用（Do / onLoop），退后台时也立即通知界面；后台异步推送（post）为假。
type job struct {
	run    func()
	quiet  bool
	urgent bool
}

// awaySummary 是退后台节流时用于判断关键状态与当前步骤是否变化的轻量快照。
type awaySummary struct {
	hasChat        bool
	conv           *chat.Conversation
	backend        string
	opening        bool
	handing        bool
	handoffProblem bool
	connected      bool
	busy           bool
	blocked        bool
	rewinding      bool
	status         string
	statusCode     string
	step           chat.StepSig
	hasProblem     bool
	prompts        int
	runningTasks   int
	swarmWorking   int
	sideAlerts     int
	sideFailed     bool
	accountsSeq    uint64
	bgDigest       uint64
}

type probed struct {
	target string
	via    string
	key    string
	found  host.Found
}

// devices 是中枢要的 hub.Devices：iOS 上没有 ~/.ssh，导入配置和选私钥都答没有。
type devices struct{ *host.Devices }

func (devices) ConfigHosts() ([]string, error) { return nil, nil }
func (devices) Keys() []string                 { return nil }

// Start 起核心：读设置、取编进来的 zeta-helper，订阅列着的设备的会话列表。
func Start(c Config) (core *Core, err error) {
	defer func() {
		if r := recover(); r != nil {
			sshlink.LogPanic("mobile.Start", r)
			core, err = nil, fmt.Errorf("internal panic: %v", r)
		}
	}()
	prefs, err := settings.Load(c.Dir)
	if err != nil {
		log.Printf("zeta: %v", err)
	}
	var dev hub.Devices
	var resolver sshlink.Resolver
	var links *sshlink.Links
	if c.Devices != nil {
		dev = c.Devices
	} else {
		if c.KeyStore == nil {
			return nil, errors.New("key store is required")
		}
		resolver = &host.KeyStoreResolver{Store: c.KeyStore}
		set, err := host.NewDevices(resolver)
		if err != nil {
			return nil, err
		}
		set.Device = c.Device
		links = set.Links
		dev = devices{set}
	}
	core = New(prefs, dev, c.Changed)
	core.keys = c.KeyStore
	core.memKeys, _ = c.KeyStore.(*MemoryKeyStore)
	core.resolver = resolver
	core.links = links
	core.uiDrafts = c.UIDrafts
	if links != nil {
		links.SetOnKeyMatched(func(hostID, keyID string) {
			core.post(func() {
				if err := core.hub.SetHostMatchedKey(hostID, keyID); err != nil {
					log.Printf("zeta: save matched key for %s: %v", hostID, err)
				}
			})
		})
	}
	core.dir, core.log = c.Dir, c.Log
	switch {
	case c.Location != nil:
		core.setLocation(c.Location)
	case c.TimeZone != "":
		core.storeTimeZone(c.TimeZone)
	}
	if c.Event != nil {
		core.SetEventHandler(c.Event)
	}
	core.Do(func() {
		if c.TimeZone != "" {
			core.hub.SetTimeZone(c.TimeZone)
		}
		if c.TrackRunning {
			core.hub.SetTrackRunning(true)
		}
		core.hub.SetAway(c.Away)
		core.hub.Start()
	})
	return core, nil
}

// New 用设置 s、设备 d 建核心（测试里 d 是假设备），还没订阅设备：Start 建的已经订阅了，测试自己 Do(c.hub.Start)。
func New(s *settings.Settings, d hub.Devices, changed func()) *Core {
	if changed == nil {
		changed = func() {}
	}
	c := &Core{dev: d, changed: changed, probes: map[string]probed{}, said: map[string]saidHarnesses{}, wake: make(chan struct{}, 1),
		loopDone: make(chan struct{})}
	c.seq.Store(1)
	run := func(f func()) { sshlink.Go("mobile.run", f) }
	c.hub = hub.New(s, d, run, c.post)
	go c.loop()
	return c
}

// Seq 返回当前最新的状态序号（可在任意 goroutine 读取）。
func (c *Core) Seq() uint64 { return c.seq.Load() }

// Hub 返回底层中枢实例（供同仓子进程桥接在核心 goroutine 内调用）。
func (c *Core) Hub() *hub.Hub { return c.hub }

// LoadTimeZone 解析 IANA 时区名；为空或加载失败时返回 nil（由调用方回退系统默认时区）。
func LoadTimeZone(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		log.Printf("zeta: load timezone %q: %v", tz, err)
		return nil
	}
	return loc
}

// SetTimeZone 更新核心格式化本地时间与设备连接使用的 IANA 时区（如 "Asia/Shanghai"）；空串或无法加载时回退系统默认时区。
func (c *Core) SetTimeZone(tz string) {
	c.hub.SetTimeZone(tz)
	c.storeTimeZone(tz)
}

func (c *Core) storeTimeZone(tz string) {
	c.setLocation(LoadTimeZone(tz))
}

func (c *Core) setLocation(loc *time.Location) {
	c.loc.Store(loc)
	if c.log != nil {
		c.log.SetLocation(loc)
	}
}

// Now 返回按设备时区转换后的当前时刻（未设时区时使用 time.Local）；可在任意 goroutine 调用。
func (c *Core) Now() time.Time {
	if loc := c.loc.Load(); loc != nil {
		return time.Now().In(loc)
	}
	return time.Now()
}

// DropAll 在核心 goroutine 上触发断开直连并把经 Debian 主连接清理排入底层回收器，再在循环外等待清理完成。
func (c *Core) DropAll() {
	c.Do(c.hub.DropAll)
	if w, ok := c.dev.(interface{ WaitCleanup() }); ok {
		w.WaitCleanup()
	}
}

// Close 优雅关闭核心：关闭当前对话、断开连接、停止核心循环并等待底层回收器与草稿写盘收尾，幂等安全。
func (c *Core) Close() {
	c.stopOnce.Do(func() {
		c.dirPickers.closeAll()
		c.Do(func() {
			c.hub.CloseChat()
			c.hub.DropAll()
		})
		c.queueMu.Lock()
		c.closed = true
		close(c.wake)
		c.queueMu.Unlock()
		<-c.loopDone
		if closer, ok := c.dev.(interface{ Close() }); ok {
			closer.Close()
		}
		// 核心循环停了，不会再交新的存盘：等已经交出去的草稿写完，进程收掉时最后一次改动不丢、图片不写到一半
		if c.composer != nil && c.composer.book != nil {
			c.composer.book.Wait()
		}
	})
}

// post 把 f 排给核心 goroutine，不等它跑。
func (c *Core) post(f func()) { c.enqueue(job{run: f}) }

// Post 把 f 排给核心 goroutine 异步执行并在完成后递增状态序号与触发 Changed（供同仓桥接层调用）。
func (c *Core) Post(f func()) { c.post(f) }

func (c *Core) enqueue(j job) bool {
	c.queueMu.Lock()
	if c.closed {
		c.queueMu.Unlock()
		return false
	}
	c.queue = append(c.queue, j)
	select {
	case c.wake <- struct{}{}:
	default:
	}
	c.queueMu.Unlock()
	return true
}

// loop 是核心 goroutine：把排着的逐个跑完，一批里有不是 quiet 的就递增状态序号并通知界面一次。
func (c *Core) loop() {
	defer close(c.loopDone)
	for range c.wake {
		for {
			c.queueMu.Lock()
			batch := c.queue
			c.queue = nil
			c.queueMu.Unlock()
			if len(batch) == 0 {
				break
			}
			changed := false
			urgent := false
			for _, j := range batch {
				sshlink.RunSafe("mobile.loop", j.run)
				if !j.quiet {
					c.seq.Add(1)
					changed = true
					if j.urgent {
						urgent = true
					}
				}
			}
			if changed {
				c.maybeNotifyChanged(urgent)
			}
		}
	}
}

func (c *Core) awaySummary() awaySummary {
	s := awaySummary{
		sideAlerts:  len(c.sidebar.alerts),
		sideFailed:  c.sidebar.failed != "",
		accountsSeq: c.accountsSeqValue(),
		bgDigest:    c.backgroundAwayDigest(),
	}
	fgID := c.hub.ForegroundID()
	ch := c.hub.Conv(fgID)
	if ch == nil {
		return s
	}
	s.hasChat = true
	s.conv = ch.Conv
	s.backend = ch.Backend
	s.opening = ch.Opening
	s.handing = ch.Handoff.Handing
	s.handoffProblem = ch.Handoff.Problem != nil
	s.hasProblem = ch.Problem != nil || ch.CwdProblem != nil || c.hub.ConvLinkProblem(fgID) != ""
	if ch.Conv != nil {
		st := ch.Conv.State()
		s.connected = ch.Conv.Connected()
		s.busy = ch.Conv.Busy()
		s.blocked = st.Blocked
		s.rewinding = st.Rewinding
		s.status = st.Status
		s.statusCode = st.StatusCode
		s.step = ch.Conv.StepSignature()
		s.prompts = len(st.Prompts)
		s.runningTasks = st.RunningTasks()
		if st.Swarm != nil {
			s.swarmWorking = st.Swarm.WorkingCount
		}
	}
	return s
}

func (c *Core) backgroundAwayDigest() uint64 {
	const (
		fnvOffset uint64 = 14695981039346656037
		fnvPrime  uint64 = 1099511628211
	)
	mixU64 := func(h, v uint64) uint64 { return (h ^ v) * fnvPrime }
	mixStr := func(h uint64, s string) uint64 {
		for i := 0; i < len(s); i++ {
			h = (h ^ uint64(s[i])) * fnvPrime
		}
		return (h ^ 0xff) * fnvPrime
	}
	mixBool := func(h uint64, b bool) uint64 {
		if b {
			return mixU64(h, 1)
		}
		return mixU64(h, 0)
	}
	h := fnvOffset
	for _, bg := range c.hub.Convs() {
		if bg.Foreground {
			continue
		}
		h = mixStr(h, bg.ConvID)
		h = mixBool(h, bg.Conv != nil)
		if bg.Conv == nil {
			continue
		}
		st := bg.Conv.State()
		step := bg.Conv.StepSignature()
		h = mixBool(h, bg.Conv.Connected())
		h = mixBool(h, bg.Conv.Busy())
		h = mixBool(h, st.Blocked)
		h = mixStr(h, st.Status)
		h = mixStr(h, st.StatusCode)
		h = mixU64(h, uint64(len(st.Prompts)))
		h = mixU64(h, uint64(st.RunningTasks()))
		if st.Swarm != nil {
			h = mixU64(h, uint64(st.Swarm.WorkingCount))
		}
		h = mixU64(h, uint64(step.ItemCount))
		h = mixStr(h, string(step.LastKind))
		h = mixStr(h, step.LastID)
		h = mixU64(h, uint64(step.StepCount))
		h = mixStr(h, step.StepID)
		h = mixStr(h, string(step.StepKind))
		h = mixStr(h, step.StepName)
		h = mixStr(h, string(step.StepStatus))
		h = mixBool(h, step.StepRun)
	}
	return h
}

func (c *Core) accountsSeqValue() uint64 {
	return c.hub.AccountsSeq() + c.accountsSeq
}

func (c *Core) refreshAwaySnap() {
	if c.hub.Away() && len(c.bgWatch) == 0 {
		c.awaySnap = c.awaySummary()
		c.awaySnapValid = true
	} else {
		c.awaySnapValid = false
	}
}

func (c *Core) maybeNotifyChanged(urgent bool) {
	if !c.hub.Away() || len(c.bgWatch) > 0 {
		c.awaySnapValid = false
		c.awayUrgent.Store(false)
		sshlink.RunSafe("mobile.changed", c.changed)
		return
	}
	snap := c.awaySummary()
	if !c.awaySnapValid || urgent || c.awayUrgent.Swap(false) || snap != c.awaySnap {
		c.awaySnap = snap
		c.awaySnapValid = true
		sshlink.RunSafe("mobile.changed", c.changed)
		return
	}
}

// Do 在核心的 goroutine 上跑 f，等它跑完。不能在核心 goroutine 上调（会等自己）。
func (c *Core) Do(f func()) { _, _ = c.waitRan(f, false) }

// doOK 同 Do，但返回 f 是否真正执行（核心已关闭时返回 false）。
func (c *Core) doOK(f func()) bool {
	ran, _ := c.waitRan(f, false)
	return ran
}

func (c *Core) wait(f func(), quiet bool) (panicked any) {
	_, panicked = c.waitRan(f, quiet)
	return panicked
}

func (c *Core) waitRan(f func(), quiet bool) (ran bool, panicked any) {
	done := make(chan struct{})
	if !c.enqueue(job{run: func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = r
				sshlink.LogPanic("mobile.loop", r)
			}
			close(done)
		}()
		f()
	}, quiet: quiet, urgent: !quiet}) {
		return false, nil
	}
	<-done
	return true, panicked
}

// errClosed 是核心已经关掉、方法等不到结果时答的。
var errClosed = errors.New("core closed")

// await 在核心 goroutine 上调 start，等它交给 done 的结果：成了答 ok。给中枢里带完成回调的方法用（blocking 路由里调）。
// done 的结果经核心 goroutine 回来，核心关掉以后不会再有：start 没排上、或者等结果时核心关了，答 errClosed；start 里 panic 答那次 panic。
func (c *Core) await(start func(done func(error))) (any, error) {
	ch := make(chan error, 1)
	started := false
	panicked := c.wait(func() {
		started = true
		start(func(err error) {
			select {
			case ch <- err:
			default: // 只认第一次
			}
		})
	}, false)
	if panicked != nil {
		return nil, fmt.Errorf("internal panic: %v", panicked)
	}
	if !started {
		return nil, errClosed
	}
	var err error
	select {
	case err = <-ch:
	case <-c.loopDone:
		// 核心 goroutine 收工前交来的结果照用
		select {
		case err = <-ch:
		default:
			err = errClosed
		}
	}
	if err != nil {
		return nil, err
	}
	return ok, nil
}

// Call 调一个方法：params 是参数的 JSON（没有参数时可以是空），结果是结果的 JSON；出错时结果是 {"error":"原因"}。
// 方法见 docs/ios.md「核心桥」。可以在任意线程上调；probe 会阻塞到探测完（最多约 45 秒），别的很快返回。
func (c *Core) Call(method string, params []byte) (out []byte) {
	c.CallWith(method, params, func(b []byte) { out = b })
	return out
}

// CallWith 同 Call，只是通过 deliver 交付应答：对于在核心 goroutine 上完成的方法，deliver 在核心 goroutine 本次任务返回前调用，
// 从而在写出通道应答时严格早于本批结束的 changed 通知和后续推送。
func (c *Core) CallWith(method string, params []byte, deliver func([]byte)) {
	c.CallValueWith(method, params, func(result any, err error) {
		deliver(marshalReply(result, err))
	})
}

// CallValueWith 同 CallWith，但直接交付类型化的 (result, err)，供同进程调用方跳过中间 JSON 编解码与错误字段反解。
func (c *Core) CallValueWith(method string, params []byte, deliver func(any, error)) {
	var once sync.Once
	finish := func(result any, err error) {
		once.Do(func() { deliver(result, err) })
	}
	defer func() {
		if r := recover(); r != nil {
			sshlink.LogPanic("mobile.Call:"+method, r)
			finish(nil, fmt.Errorf("internal panic: %v", r))
		}
	}()
	if len(params) == 0 {
		params = []byte("{}")
	}
	if !json.Valid(params) {
		finish(nil, errors.New("params are not JSON"))
		return
	}
	c.dispatchWith(method, params, finish)
}

func marshalReply(result any, err error) []byte {
	if err != nil {
		out, _ := json.Marshal(ErrorReply{Error: locales.ErrorText(err)})
		return out
	}
	out, merr := json.Marshal(result)
	if merr != nil {
		out, _ = json.Marshal(ErrorReply{Error: merr.Error()})
	}
	return out
}

// ok 是没有别的结果的方法答的。
var ok = OKReply{OK: true}

var errUnknown = errors.New("unknown method")

// errNoKeyMgmt 是没经 Start 起（测试里 New 建的）、没有 Zeta 密钥时 key、key.load、key.import、key.delete 答的。
var errNoKeyMgmt = errors.New("key management not available in this mode")

// 聊天页和设备的方法（见 docs/ios.md「核心桥」）。别的领域在各自的文件里登记。
type (
	probeParams struct {
		Target string `json:"target"`
		Key    string `json:"key,omitempty"`
	}
	tokenParams struct {
		Token string `json:"token"`
	}
	idParams struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	awayParams struct {
		Away bool `json:"away"`
	}
	openParams struct {
		Backend string `json:"backend"`
		ID      string `json:"id"`
		File    string `json:"file,omitempty"`
		Cwd     string `json:"cwd,omitempty"`
		Title   string `json:"title,omitempty"`
		Harness string `json:"harness,omitempty"`
		// Key 只给 new：接回核心里这个还没有会话号的对话（见 hub.ReopenChat）
		Key string `json:"key,omitempty"`
	}
	earlierParams struct {
		Rest bool `json:"rest,omitempty"`
	}
	answerParams struct {
		RequestID string          `json:"request_id"`
		Reply     json.RawMessage `json:"reply"`
	}
)

func init() {
	blocking("probe", func(c *Core, p probeParams) (any, error) { return c.probe(p) })
	// state 和 state.delta 取走的是同一份条目变化（Conv.Take）：state 交出去的不在增量基准里，作废基准，下一次 state.delta
	// 回退全量；上一次是 state.delta 或 state.snapshot 取的（基准还在）时，这次 state 整份交条目，不漏掉那边取走的。
	// 只用 state 的界面（iOS）基准一直是空的，照常只交变化，也不必每次算基准
	reading("state", func(c *Core, _ none) (any, error) {
		if c.baseline != nil {
			c.forgetShown()
		}
		c.baseline = nil
		return c.state(), nil
	})
	reading("state.snapshot", func(c *Core, _ none) (any, error) {
		st := c.stateSnapshot()
		c.refreshAwaySnap()
		return st, nil
	})
	reading("state.delta", func(c *Core, p deltaParams) (any, error) {
		d := c.stateDelta(p.Since)
		c.refreshAwaySnap()
		return d, nil
	})
	onLoop("resync", func(c *Core, _ none) (any, error) {
		c.forgetShown() // 下一次 state 整份交条目
		c.resynced = true
		return ok, nil
	})
	onLoop("add", func(c *Core, p tokenParams) (any, error) { return c.add(p.Token) })
	onLoop("remove", func(c *Core, p idParams) (any, error) {
		return ok, c.hub.RemoveHost(p.ID)
	})
	onLoop("connect", func(c *Core, p idParams) (any, error) {
		return ok, c.hub.SetConnected(p.ID, p.On)
	})
	onLoop("list", func(c *Core, p idParams) (any, error) {
		if p.ID == "" {
			c.hub.ListAll()
		} else {
			c.hub.ListOnly(p.ID)
		}
		return ok, nil
	})
	onLoop("backend", func(c *Core, p idParams) (any, error) {
		if p.ID != "" {
			c.hub.UseBackend(p.ID)
		}
		return ok, nil
	})
	onLoop("refresh", func(c *Core, _ none) (any, error) {
		c.hub.Refresh()
		return ok, nil
	})
	onLoop("away", func(c *Core, p awayParams) (any, error) {
		c.hub.SetAway(p.Away)
		return ok, nil
	})
	registerChatRoutes()
}

func registerChatRoutes() {
	onLoop("open", func(c *Core, p openParams) (any, error) {
		return c.openConv(p)
	})
	// 先换设备再开一次：换设备时不能先在默认目录开一个，否则设备上多起一个 Claude Code 进程
	onLoop("new", func(c *Core, p openParams) (any, error) {
		return c.newConv(p)
	})
	onLoop("close", func(c *Core, _ none) (any, error) {
		c.hub.CloseChat()
		return ok, nil
	})
	inChat("interrupt", func(none) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) }, nil
	})
	inChat("answer", func(p answerParams) (convDo, error) {
		var r prompt.Reply
		if err := json.Unmarshal(p.Reply, &r); err != nil {
			return nil, fmt.Errorf("bad reply: %w", err)
		}
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Answer(ctx, p.RequestID, r) }, nil
	})
	inChat("earlier", func(p earlierParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.LoadEarlier(ctx, p.Rest) }, nil
	})
}

func (c *Core) openConv(p openParams) (OpenReply, error) {
	// 列表里有它时用列表里的那份（带记录文件、标题）；没有时（比如点通知打开另一台上的）只带设备和会话号，同桌面版 openListed
	s, found := c.session(p.Backend, p.ID)
	if !found {
		if _, known := c.hub.Host(p.Backend); !known || p.ID == "" {
			return OpenReply{}, locales.Err(locales.MobileSessionGone)
		}
		s = hostlink.Session{
			Backend: p.Backend,
			ID:      p.ID,
			File:    p.File,
			Cwd:     p.Cwd,
			Title:   p.Title,
			Harness: p.Harness,
		}
	}
	prevFG := c.hub.ForegroundID()
	convID := c.hub.OpenSession(s)
	if convID != "" && convID == prevFG {
		// 客户端显式重新 open 已在前台的同一对话（例如断线重连后重建本地视图对象），强制下一次 delta 整份对齐
		c.forgetShown()
		c.resynced = true
	}
	return OpenReply{OK: true, ConvID: convID}, nil
}

func (c *Core) newConv(p openParams) (OpenReply, error) {
	if p.Key != "" && p.Backend != "" {
		if _, known := c.hub.Host(p.Backend); !known {
			return OpenReply{OK: true}, nil
		}
		prevFG := c.hub.ForegroundID()
		convID := c.hub.ReopenChat(p.Backend, p.Key, p.Cwd, p.Harness)
		if convID != "" && convID == prevFG {
			c.forgetShown()
			c.resynced = true
		}
		return OpenReply{OK: true, ConvID: convID}, nil
	}
	if p.Backend != "" && !c.hub.UseBackend(p.Backend) {
		return OpenReply{OK: true}, nil
	}
	if _, known := c.hub.Host(c.hub.Backend()); !known {
		return OpenReply{OK: true}, nil
	}
	convID := c.hub.NewChatIn(p.Cwd)
	return OpenReply{OK: true, ConvID: convID}, nil
}

// session 从列表、搜索额外命中和当前打开的对话里按设备和会话号找会话。
func (c *Core) session(backend, id string) (hostlink.Session, bool) {
	return c.hub.Session(backend, id)
}

// Probed 是探测（probe、probe.via）与连接检查（device.check）共用的单一结果结构：
// 探测时带 Token 供 add 使用，检查已有设备时带更新后的 Device，指纹变化时 HostKeyChanged 为真并带回新公钥与指纹。
type Probed struct {
	Token          string  `json:"token"`
	Summary        string  `json:"summary"`
	Hostname       string  `json:"hostname"`
	Fingerprint    string  `json:"fingerprint"`
	Home           string  `json:"home,omitempty"`
	Claude         string  `json:"claude,omitempty"`
	Agy            string  `json:"agy,omitempty"`
	Codex          string  `json:"codex,omitempty"`
	System         string  `json:"system,omitempty"`
	HostKey        string  `json:"host_key,omitempty"`
	HostKeyChanged bool    `json:"host_key_changed,omitempty"`
	MatchedKey     string  `json:"matched_key,omitempty"`
	Device         *Device `json:"device,omitempty"`
}

func probedFromFound(f host.Found, token, matched string, dev *Device) Probed {
	return Probed{
		Token:       token,
		Summary:     f.Summary(),
		Hostname:    f.Hostname,
		Fingerprint: sshlink.Fingerprint(f.HostKey),
		Home:        f.Home,
		Claude:      f.Claude,
		Agy:         f.Agy,
		Codex:       f.Codex,
		System:      f.System,
		HostKey:     f.HostKey,
		MatchedKey:  matched,
		Device:      dev,
	}
}

func probeError(err error) (Probed, error) {
	var changed *sshlink.HostKeyChangedError
	if errors.As(err, &changed) {
		return Probed{
			HostKey:        changed.Seen,
			Fingerprint:    sshlink.Fingerprint(changed.Seen),
			HostKeyChanged: true,
		}, nil
	}
	return Probed{}, err
}

func (c *Core) probe(p probeParams) (Probed, error) {
	target := strings.TrimSpace(p.Target)
	key := strings.TrimSpace(p.Key)
	f, err := c.hub.Probe(target, "", key)
	if err != nil {
		return probeError(err)
	}
	matched := cmp.Or(key, f.MatchedKey)
	token := sshlink.NewID()
	c.mu.Lock()
	c.probes[token] = probed{target: target, key: matched, found: f}
	c.mu.Unlock()
	return probedFromFound(f, token, matched, nil), nil
}

// AddReply 是 add 与 device.add 的结果：保留 ok:true 兼容 iOS，并带上新设备的编号和完整设备投影。
type AddReply struct {
	OK     bool   `json:"ok"`
	ID     string `json:"id"`
	Device Device `json:"device"`
}

func (c *Core) add(token string) (any, error) {
	c.mu.Lock()
	p, found := c.probes[token]
	delete(c.probes, token)
	c.mu.Unlock()
	if !found {
		return nil, locales.Err(locales.MobileProbeFirst)
	}
	var (
		x   sshlink.Host
		err error
	)
	if p.via != "" {
		x, err = c.hub.AddHostVia(p.target, p.via, p.key, p.found)
	} else {
		x, err = c.hub.AddHost(p.target, p.key, p.found)
	}
	if err != nil {
		return nil, err
	}
	return AddReply{OK: true, ID: x.ID, Device: c.device(x)}, nil
}
