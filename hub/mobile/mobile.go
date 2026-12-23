// Package mobile 是 Android（经 hub/androidbridge 与 cmd/zeta-hub）的移动端核心桥：
// 把桌面版的中枢（hub）跑在手机上，SSH 认证经 Android 注入的密钥库端口完成（不读 ~/.ssh），向上层只露按方法名调用的 JSON
// Call 和「有变化了」回调。
//
// 中枢的方法要在同一个线程上调（见 hub 的包说明）。这里自己起一个 goroutine 当那个线程：中枢的 post 和界面的每次 Call
// 都排进它，逐个跑完后通知界面一次。会阻塞的（探测）不进这个 goroutine，在调用方的线程上跑。
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata" // Android x86_64 模拟器（GOOS=linux）无系统 zoneinfo，内嵌一份保证 LoadLocation 可用

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Config 是起核心要的几样。
type Config struct {
	// Dir 是设置目录（Android 应用私有目录 files/ 下），设置文件的格式同桌面版。
	Dir string
	// KeyStore 是直连 SSH 认证的密钥库端口（Android 传入管道回调适配器，必填），删导入密钥时经它丢掉缓存的私钥。
	KeyStore host.KeyStore
	// Changed 在状态有了变化时调，在核心的 goroutine 上；界面收到后自己挑时候调 Call("state.delta")。
	Changed func()
	// Event 在任意活跃对话产生结构化事件（turnEnding/turnFinished/pendingChanged/phone.call 等）时调；nil 时不推送。
	Event func(Event)
	// Ports 是设备端口集合（Android 子进程注入带管道 SSH 认证的端口），Conn 与 Files 必填。
	Ports hub.Ports
	// TrackRunning 为真时自动按核心忙闲（conv.activity）在后台接回正在进行的会话。
	TrackRunning bool
	// Away 为真时起来就当界面不在眼前（hub.SetAway）：Android 在后台被拉起时，回到前台前不订阅会话列表。
	Away bool
	// Silent 为真时起来就处于息屏静默态（hub.SetSilent）：暂停流式条目与额度订阅。
	Silent bool
	// Log 是 Zeta 自己的运行日志（入口打开，标准库 log 也接到它）；设备时区变了时跟着换它记时刻用的时区。
	Log *runlog.Log
	// TimeZone 是设备当前的 IANA 时区（如 "Asia/Shanghai"）；Android 上 Go 的 time.Local 固定为 UTC，靠此字段按设备时区格式化本地时间。
	TimeZone string
	// Location 是已解析的设备时区（可选）；调用方已在启动前解析时直接传入，避免重复读取 tzdata。
	Location *time.Location
}

// Core 见包的说明。
type Core struct {
	hub     *hub.Hub
	changed func()
	keys    host.KeyStore
	log     *runlog.Log
	loc     atomic.Pointer[time.Location]

	eventMu sync.RWMutex
	onEvent func(Event)

	queueMu  sync.Mutex
	queue    []job
	wake     chan struct{}
	closed   bool
	closing  atomic.Bool
	stopOnce sync.Once
	loopDone chan struct{}

	mu         sync.Mutex
	probes     map[string]probed
	dirPickers dirPickerPool
	speech     speechDesk

	seq atomic.Uint64

	sidebar      sidebar
	draftBook    *comp.DraftBook
	modelTokens  map[string]*modelToken
	relay        *relayDraft
	said         map[string]saidHarnesses
	busySendRev  uint64
	draftsRowRev uint64

	awayUrgent      atomic.Bool
	awayDigest      uint64
	awayDigestValid bool
	accountsSeq     uint64

	defaults    map[defaultsKey]*defaultsCache
	defaultsRev uint64
}

type job struct {
	run    func()
	quiet  bool
	urgent bool
}

type probed struct {
	target string
	key    string
	found  host.Found
	at     time.Time
}

// Start 起核心：读设置，订阅列着的设备的会话列表。
func Start(c Config) (core *Core, err error) {
	defer func() {
		if r := recover(); r != nil {
			sshlink.LogPanic("mobile.Start", r)
			core, err = nil, fmt.Errorf("internal panic: %v", r)
		}
	}()
	prefs, err := settings.Load(c.Dir)
	if err != nil {
		if errors.Is(err, settings.ErrUnsupportedSchema) || errors.Is(err, settings.ErrCorruptSettings) {
			return nil, fmt.Errorf("load settings: %w", err)
		}
		log.Printf("zeta: %v", err)
	}
	if c.Ports.Conn == nil || c.Ports.Files == nil {
		return nil, errors.New("device ports are required")
	}
	if c.KeyStore == nil {
		return nil, errors.New("key store is required")
	}
	core = New(prefs, c.Ports, c.Changed)
	core.keys = c.KeyStore
	core.log = c.Log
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
		if c.Silent {
			core.hub.SetSilent(true)
		}
		core.hub.Start()
	})
	return core, nil
}

// New 用设置 s、设备端口 p 建核心（测试里 p 为假设备端口），还没订阅设备：Start 建的已经订阅了，测试自己 Do(c.hub.Start)。
func New(s *settings.Settings, p hub.Ports, changed func()) *Core {
	if changed == nil {
		changed = func() {}
	}
	c := &Core{
		changed:     changed,
		probes:      map[string]probed{},
		said:        map[string]saidHarnesses{},
		modelTokens: map[string]*modelToken{},
		defaults:    map[defaultsKey]*defaultsCache{},
		// 界面端活得比中枢进程久：从当前时刻起编号，重启后的编号仍比它手上的大
		defaultsRev: uint64(time.Now().UnixMilli()),
		wake:        make(chan struct{}, 1),
		loopDone:    make(chan struct{}),
	}
	c.seq.Store(1)
	run := func(f func()) { sshlink.Go("mobile.run", f) }
	c.hub = hub.New(s, p, run, c.post)
	c.hub.OnForegroundChange(func() {
		if c.draftBook != nil {
			if _, previews := c.draftBook.List(); len(previews) > 0 {
				c.draftsRowRev++
			}
		}
	})
	c.hub.OnHostRemoved(func(id string) {
		delete(c.said, id)
		for k := range c.modelTokens {
			if strings.HasPrefix(k, id+"/") {
				delete(c.modelTokens, k)
			}
		}
		maps.DeleteFunc(c.defaults, func(k defaultsKey, _ *defaultsCache) bool { return k.backend == id })
	})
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

// DropAll 在核心 goroutine 上断开直连 SSH，再恢复已停止的订阅与前台失败对话（Close 期间不恢复，避免泄漏新订阅）。
func (c *Core) DropAll() {
	c.Do(func() {
		if c.closing.Load() {
			return
		}
		c.hub.DropAll()
		c.hub.RecoverDeadLinks()
	})
}

// Close 优雅关闭核心：关闭当前对话、断开连接、停止核心循环并等草稿写完，幂等安全。
func (c *Core) Close() {
	c.stopOnce.Do(func() {
		c.closing.Store(true)
		c.dirPickers.closeAll()
		c.speech.close()
		c.Do(func() {
			c.hub.CloseChat()
			c.hub.DropAll()
		})
		c.queueMu.Lock()
		c.closed = true
		close(c.wake)
		c.queueMu.Unlock()
		<-c.loopDone
		if c.draftBook != nil {
			c.draftBook.Wait()
		}
	})
}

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

func (c *Core) accountsSeqValue() uint64 {
	return c.hub.AccountsSeq() + c.accountsSeq
}

func (c *Core) awayWakeDigest() uint64 {
	const fnvPrime uint64 = 1099511628211
	h := c.hub.AwayUrgentHash()
	h = (h ^ c.sidebar.urgentRev) * fnvPrime
	h = (h ^ c.accountsSeqValue()) * fnvPrime
	return h
}

func (c *Core) maybeNotifyChanged(urgent bool) {
	if !c.hub.Away() || c.hub.BackgroundWatching() {
		c.awayDigestValid = false
		c.awayUrgent.Store(false)
		sshlink.RunSafe("mobile.changed", c.changed)
		return
	}
	digest := c.awayWakeDigest()
	if !c.awayDigestValid || urgent || c.awayUrgent.Swap(false) || digest != c.awayDigest {
		c.awayDigest = digest
		c.awayDigestValid = true
		sshlink.RunSafe("mobile.changed", c.changed)
		return
	}
}

// Do 在核心的 goroutine 上跑 f，等它跑完。不能在核心 goroutine 上调（会等自己）。
func (c *Core) Do(f func()) { _, _ = c.waitRan(f, false) }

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

var errClosed = errors.New("core closed")

func awaitValue[T any](c *Core, start func(done func(T, error))) (T, error) {
	type reply struct {
		val T
		err error
	}
	ch := make(chan reply, 1)
	started := false
	panicked := c.wait(func() {
		started = true
		start(func(val T, err error) {
			select {
			case ch <- reply{val: val, err: err}:
			default:
			}
		})
	}, false)
	var zero T
	if panicked != nil {
		return zero, fmt.Errorf("internal panic: %v", panicked)
	}
	if !started {
		return zero, errClosed
	}
	select {
	case out := <-ch:
		return out.val, out.err
	case <-c.loopDone:
		select {
		case out := <-ch:
			return out.val, out.err
		default:
			return zero, errClosed
		}
	}
}

func (c *Core) await(start func(done func(error))) (any, error) {
	res, err := awaitValue(c, func(done func(OKReply, error)) {
		start(func(err error) { done(ok, err) })
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// Call 调一个方法：params 是参数的 JSON（没有参数时可以是空），结果是结果的 JSON；出错时结果是 {"error":"原因"}。
// 可以在任意线程上调；probe 会阻塞到探测完（最多约 45 秒），别的很快返回。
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

var ok = OKReply{OK: true}

var errUnknown = errors.New("unknown method")

type (
	tokenParams struct {
		Token string `json:"token"`
	}
	idParams struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	awayParams struct {
		Away     bool  `json:"away"`
		Watching *bool `json:"watching,omitempty"`
		Silent   *bool `json:"silent,omitempty"`
		Grace    *bool `json:"grace,omitempty"`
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
	timezoneParams struct {
		TimeZone string `json:"timezone"`
	}
)

func init() {

	reading("state.delta", func(c *Core, p deltaParams) (any, error) {
		return c.stateDelta(p.Since, p.Cursor), nil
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
		c.hub.SetPresence(p.Away, p.Watching, p.Silent, p.Grace)
		return ok, nil
	})
	onLoop("app.set_timezone", func(c *Core, p timezoneParams) (any, error) {
		c.SetTimeZone(p.TimeZone)
		return ok, nil
	})
	registerChatRoutes()
}

func registerChatRoutes() {
	onLoop("open", func(c *Core, p openParams) (any, error) {
		return c.openConv(p)
	})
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
	convID := c.hub.OpenSession(s)
	return OpenReply{OK: true, ConvID: convID}, nil
}

func (c *Core) newConv(p openParams) (OpenReply, error) {
	if p.Key != "" && p.Backend != "" {
		if _, known := c.hub.Host(p.Backend); !known {
			return OpenReply{OK: true}, nil
		}
		convID := c.hub.ReopenChat(p.Backend, p.Key, p.Cwd, p.Harness)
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

func (c *Core) session(backend, id string) (hostlink.Session, bool) {
	return c.hub.Session(backend, id)
}

// Probed 是探测（probe）与连接检查（device.check）共用的单一结果结构：
// 探测时带 Token 供 add 使用，检查已有设备时带更新后的 Device，指纹变化时 HostKeyChanged 为真并带回新公钥与指纹。
type Probed struct {
	Token          string  `json:"token"`
	Summary        string  `json:"summary"`
	Hostname       string  `json:"hostname"`
	Fingerprint    string  `json:"fingerprint"`
	Home           string  `json:"home,omitempty"`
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

// AddReply 是 add 的结果：新设备的编号和完整设备投影。
type AddReply struct {
	ID     string `json:"id"`
	Device Device `json:"device"`
}

func (c *Core) add(token string) (any, error) {
	c.mu.Lock()
	c.pruneProbesLocked(time.Now())
	p, found := c.probes[token]
	delete(c.probes, token)
	c.mu.Unlock()
	if !found {
		return nil, locales.Err(locales.MobileProbeFirst)
	}
	x, err := c.hub.AddHost(p.target, p.key, p.found)
	if err != nil {
		return nil, err
	}
	return AddReply{ID: x.ID, Device: c.device(x)}, nil
}
