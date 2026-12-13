// Package hubtest 是测试用的轻量设备端口桩（实现 hub.Connector、hub.Files、hub.SSHConfig 与 hub.LocalEnv）：
// 不连 SSH，探测照预先给的结果答，会话列表由测试推，对话与大块连接采用内存 RPC 桩。只给测试用。
package hubtest

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/testasset"
	"golang.org/x/crypto/ssh"
)

type cachedProgram struct {
	once sync.Once
	tmpl *hostlink.Program
	err  error
}

var programCache sync.Map

// LoadProgram 按需从磁盘读取中枢测试用的程序 name（hub/scripts/assets.sh 放好的），返回独立克隆实例。
func LoadProgram(t interface {
	Helper()
	Fatal(...any)
}, name string) *hostlink.Program {
	t.Helper()
	v, _ := programCache.LoadOrStore(name, &cachedProgram{})
	entry := v.(*cachedProgram)
	entry.once.Do(func() {
		entry.tmpl, entry.err = host.LoadProgram(testasset.ReadHelperAsset, name)
	})
	if entry.err != nil {
		t.Fatal(entry.err)
	}
	return entry.tmpl.Clone()
}

// RPCHandler 是内存连接桩对单个 RPC 方法的处理函数。
type RPCHandler func(l *ChatLink, c Call) (json.RawMessage, error)

// RecordedCall 记录内存连接桩收到的一次 RPC 请求。
type RecordedCall struct {
	Host string
	Call
}

// String 返回「设备编号 方法 参数JSON」，便于测试断言整条调用。
func (r RecordedCall) String() string { return r.Host + " " + r.Method + " " + r.JSON() }

// Devices 是轻量的内存设备端口桩。
//
// 分为三类桩数据：
//   - 连接与探测（hub.Connector）：Probes、OnChat、OnRPC 与 Handle 登记表；
//   - 文件传输与路径检查（hub.Files）：DirProblems、DirCheckErr、Paths；
//   - 可选平台扩展（hub.SSHConfig / hub.LocalEnv）：Config、ConfigErr、KeyList。
type Devices struct {
	// 连接与探测桩
	Probes map[string]Probe
	// OnChat 在每起一条对话连接时调（比如先定好该连接的 OnCall）。
	OnChat func(*ChatLink)
	// OnRPC 是所有 ChatLink/BulkLink 的统一内存 RPC 拦截器（可选）：
	// 优先于 Handle 登记表与 ChatLink.OnCall；handled 返回 false 时继续往下流转。
	OnRPC func(l *ChatLink, c Call) (res json.RawMessage, handled bool, err error)

	// 文件传输与路径检查桩
	DirProblems map[string]error
	DirCheckErr map[string]error
	Paths       map[string]hostlink.PathKind

	// 可选平台扩展桩（SSHConfig / LocalEnv）
	Config    []string
	ConfigErr error
	KeyList   []string

	mu              sync.Mutex
	hostKey         string
	handlers        map[string]RPCHandler
	coreSettings    map[string]sessionproto.CoreSettings
	rpcCalls        []RecordedCall
	watchers        []*watcher
	opened          map[string]int
	retained        []string
	retainedDropped [][]string
	dropped         [][]string
	idleDropped     [][]string
	sharedFolders   []hostlink.SharedFolder
	timeZone        string
	probed          []string
	probedVias      []string
	probedKeys      []string
	chats           []*ChatLink
	bulks           []*ChatLink
	checked         []string
	uploaded        []host.Upload
	removed         []string
	removedMore     *sync.Cond
}

// Probe 是一次探测的结果。
type Probe struct {
	Found host.Found
	Err   error
}

// NewDevices 建一套轻量假设备，各台的主机公钥都是同一把新生成的。
func NewDevices() *Devices {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		panic(err)
	}
	return &Devices{
		Probes:   map[string]Probe{},
		handlers: map[string]RPCHandler{},
		hostKey:  sshlink.EncodeHostKey(key),
		opened:   map[string]int{},
	}
}

// Handle 登记（或传 nil 清除）针对单个 RPC 方法的处理器，覆盖该设备上所有 ChatLink 与 BulkLink。
func (d *Devices) Handle(method string, fn RPCHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handlers == nil {
		d.handlers = map[string]RPCHandler{}
	}
	if fn == nil {
		delete(d.handlers, method)
		return
	}
	d.handlers[method] = fn
}

// Reply 登记一个静态 JSON 应答（传空串清除）。
func (d *Devices) Reply(method, raw string) {
	if raw == "" {
		d.Handle(method, nil)
		return
	}
	d.Handle(method, func(*ChatLink, Call) (json.RawMessage, error) {
		return json.RawMessage(raw), nil
	})
}

// FailMethod 登记一个固定报错（传 nil 清除）。
func (d *Devices) FailMethod(method string, err error) {
	if err == nil {
		d.Handle(method, nil)
		return
	}
	d.Handle(method, func(*ChatLink, Call) (json.RawMessage, error) {
		return nil, err
	})
}

func (d *Devices) lookupHandler(method string) (func(*ChatLink, Call) (json.RawMessage, bool, error), RPCHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.OnRPC, d.handlers[method]
}

func (d *Devices) recordCall(hostID string, c Call) {
	d.mu.Lock()
	d.rpcCalls = append(d.rpcCalls, RecordedCall{Host: hostID, Call: c})
	d.mu.Unlock()
}

// TakeCalls 取走并返回截至目前各连接上收到的、方法名以任一 prefix 开头的请求（无参数时取走全部）；
// 未匹配的调用留在队列中。不包含 system.cpu / system.harnesses / quota.watch。
func (d *Devices) TakeCalls(prefixes ...string) []RecordedCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(prefixes) == 0 {
		out := d.rpcCalls
		d.rpcCalls = nil
		return out
	}
	var out, rest []RecordedCall
	for _, rc := range d.rpcCalls {
		matched := false
		for _, p := range prefixes {
			if strings.HasPrefix(rc.Method, p) {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, rc)
		} else {
			rest = append(rest, rc)
		}
	}
	d.rpcCalls = rest
	return out
}

// TakeCallStrings 同 TakeCalls，返回每条调用的「设备编号 方法 参数JSON」字符串。
func (d *Devices) TakeCallStrings(prefixes ...string) []string {
	calls := d.TakeCalls(prefixes...)
	out := make([]string, len(calls))
	for i, c := range calls {
		out[i] = c.String()
	}
	return out
}

// HostKey 是各台的主机公钥（base64）。
func (d *Devices) HostKey() string { return d.hostKey }

// Found 是名叫 name 的一台连上后查到的样子。
func (d *Devices) Found(name string) host.Found {
	return host.Found{Home: "/home/" + name, Claude: "2.1.330", System: "Linux x86_64", Hostname: name, HostKey: d.hostKey}
}

func (d *Devices) FetchHostKey(_ context.Context, target string) (sshlink.HostKeyInfo, error) {
	d.mu.Lock()
	p, ok := d.Probes[target]
	d.mu.Unlock()
	if ok && p.Err != nil {
		return sshlink.HostKeyInfo{}, p.Err
	}
	hk := d.hostKey
	if ok && p.Found.HostKey != "" {
		hk = p.Found.HostKey
	}
	return sshlink.HostKeyInfo{HostKey: hk, Fingerprint: sshlink.Fingerprint(hk)}, nil
}

func (d *Devices) Probe(target, expected, key string) (host.Found, error) {
	return d.ProbeVia(target, sshlink.ViaDirect, expected, key)
}

func (d *Devices) ProbeVerified(_ context.Context, target, expected, key string) (host.Found, error) {
	if strings.TrimSpace(expected) == "" {
		return host.Found{}, errors.New("expected host key is required")
	}
	f, err := d.ProbeVia(target, sshlink.ViaDirect, expected, key)
	if err != nil {
		return host.Found{}, err
	}
	if f.HostKey != "" && f.HostKey != expected {
		return host.Found{}, &sshlink.HostKeyChangedError{Seen: f.HostKey}
	}
	return f, nil
}

func (d *Devices) ProbeVia(target, via, _, key string) (host.Found, error) {
	d.mu.Lock()
	d.probed = append(d.probed, target)
	d.probedVias = append(d.probedVias, via)
	d.probedKeys = append(d.probedKeys, key)
	p, ok := d.Probes[target]
	d.mu.Unlock()
	if !ok {
		f := d.Found(target)
		if via == sshlink.ViaDebian {
			f.HostKey = ""
		}
		return f, nil
	}
	return p.Found, p.Err
}

// ProbedKeys 返回每次 ProbeVia 传入的 key，按先后。
func (d *Devices) ProbedKeys() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.probedKeys)
}

// ProbedVias 返回每次 ProbeVia 传入的 via，按先后。
func (d *Devices) ProbedVias() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.probedVias)
}

func (d *Devices) DropAll(targets ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dropped = append(d.dropped, slices.Clone(targets))
}

// Dropped 返回每次 DropAll 收到的经 Debian 目标清单，按先后。
func (d *Devices) Dropped() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][]string, len(d.dropped))
	for i, item := range d.dropped {
		out[i] = slices.Clone(item)
	}
	return out
}

func (d *Devices) DropIdle(ids ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.idleDropped = append(d.idleDropped, slices.Clone(ids))
}

// IdleDropped 返回每次 DropIdle 收到的空闲主机编号清单，按先后。
func (d *Devices) IdleDropped() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][]string, len(d.idleDropped))
	for i, item := range d.idleDropped {
		out[i] = slices.Clone(item)
	}
	return out
}

func (d *Devices) SetLocal(*hostlink.DebianEnv) {}

func (d *Devices) SetLocalConfig(hostlink.DebianConfig) {}

func (d *Devices) SetLocalSharedFolders(folders []hostlink.SharedFolder) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sharedFolders = slices.Clone(folders)
}

// SharedFolders 返回最近一次设置的共享文件夹列表。
func (d *Devices) SharedFolders() []hostlink.SharedFolder {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.sharedFolders)
}

func (d *Devices) SetTimeZone(tz string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.timeZone = tz
}

// TimeZone 返回最近一次设置的 IANA 时区。
func (d *Devices) TimeZone() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.timeZone
}

// Probed 是探测过的地址，按先后。
func (d *Devices) Probed() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.probed)
}

// ConfigHosts 见 hub.SSHConfig / hub.LocalEnv。
func (d *Devices) ConfigHosts() ([]string, error) { return slices.Clone(d.Config), d.ConfigErr }

// EnsureLocalHelper 见 hub.LocalEnv：假设备不装，答一个固定的路径。
func (d *Devices) EnsureLocalHelper() (string, error) {
	return ".cache/zeta-dev/bin/zeta-helper-0000000000000000", nil
}

func (d *Devices) Keys() []string { return slices.Clone(d.KeyList) }

func (d *Devices) Retain(ids []string, dropDebianTargets ...string) {
	d.mu.Lock()
	d.retained = slices.Clone(ids)
	d.retainedDropped = append(d.retainedDropped, slices.Clone(dropDebianTargets))
	d.mu.Unlock()
}

// Retained 是上次 Retain 留下的。
func (d *Devices) Retained() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.retained
}

// RetainedDropped 返回每次 Retain 收到的待关闭经 Debian 目标清单，按先后。
func (d *Devices) RetainedDropped() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([][]string, len(d.retainedDropped))
	for i, item := range d.retainedDropped {
		out[i] = slices.Clone(item)
	}
	return out
}

type watcher struct {
	id     string
	w      host.SessionWatch
	closed bool
}

func (w *watcher) Close() error { w.closed = true; return nil }

// WatchSessions 见 hub.Connector：记下回调，等测试推。
func (d *Devices) WatchSessions(h sshlink.Host, sw host.SessionWatch) io.Closer {
	d.mu.Lock()
	defer d.mu.Unlock()
	w := &watcher{id: h.ID, w: sw}
	d.watchers = append(d.watchers, w)
	d.opened[h.ID]++
	return w
}

// Watching 是正订阅着的设备，按订阅的先后；没有是 nil。
func (d *Devices) Watching() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var ids []string
	for _, w := range d.watchers {
		if !w.closed {
			ids = append(ids, w.id)
		}
	}
	return ids
}

// Opened 是设备 id 一共订阅过几次。
func (d *Devices) Opened(id string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.opened[id]
}

func (d *Devices) last(id string, open bool) *watcher {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.watchers) - 1; i >= 0; i-- {
		w := d.watchers[i]
		if w.id == id && (!open || !w.closed) {
			return w
		}
	}
	return nil
}

// Push 替设备 id 开着的订阅推一份列表（会话的 Backend 填上 id；没给的发起时间、最新回答、手动排序的位置照真核心的补法补上：
// 发起时间同 Updated，最新回答同发起时间，位置同发起时间）。
func (d *Devices) Push(id string, u hostlink.SessionsUpdate) {
	if w := d.last(id, true); w != nil {
		w.w.Update(withBackend(u, id))
	}
}

// PushActivity 替设备 id 开着的订阅推一份各会话的忙闲（整份）。
func (d *Devices) PushActivity(id string, a map[string]hostlink.Activity) {
	if w := d.last(id, true); w != nil {
		w.w.Activity(a)
	}
}

// PushSettings 替设备 id 开着的订阅推一份核心设置快照，并同步更新桩内记录。
func (d *Devices) PushSettings(id string, s sessionproto.CoreSettings) {
	s.DefaultHarness = sessionproto.NormalizeHarness(s.DefaultHarness)
	d.mu.Lock()
	if d.coreSettings == nil {
		d.coreSettings = map[string]sessionproto.CoreSettings{}
	}
	d.coreSettings[id] = s
	d.mu.Unlock()
	if w := d.last(id, true); w != nil && w.w.Settings != nil {
		w.w.Settings(s)
	}
}

// CoreSettings 返回测试桩里设备 id 当前持有的核心设置（没设过时返回默认值）。
func (d *Devices) CoreSettings(id string) sessionproto.CoreSettings {
	d.mu.Lock()
	defer d.mu.Unlock()
	if s, ok := d.coreSettings[id]; ok {
		return s
	}
	return sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessClaude,
		AutoTitle:      true,
		IdleMinutes:    sessionproto.DefaultIdleMinutes,
	}
}

func (d *Devices) applyCoreSettingsPatch(id string, raw map[string]any) (sessionproto.CoreSettings, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return sessionproto.CoreSettings{}, err
	}
	var patch sessionproto.CoreSettingsPatch
	if err := json.Unmarshal(b, &patch); err != nil {
		return sessionproto.CoreSettings{}, err
	}
	d.mu.Lock()
	if d.coreSettings == nil {
		d.coreSettings = map[string]sessionproto.CoreSettings{}
	}
	cur, ok := d.coreSettings[id]
	if !ok {
		cur = sessionproto.CoreSettings{
			DefaultHarness: sessionproto.HarnessClaude,
			AutoTitle:      true,
			IdleMinutes:    sessionproto.DefaultIdleMinutes,
		}
	}
	if patch.DefaultHarness != nil && (!patch.IfUnset || !cur.DefaultHarnessSet) {
		v := strings.TrimSpace(*patch.DefaultHarness)
		if v == "" {
			cur.DefaultHarness = sessionproto.HarnessClaude
			cur.DefaultHarnessSet = false
		} else {
			cur.DefaultHarness = sessionproto.NormalizeHarness(v)
			cur.DefaultHarnessSet = true
		}
	}
	if patch.AutoTitle != nil && (!patch.IfUnset || !cur.AutoTitleSet) {
		cur.AutoTitle = *patch.AutoTitle
		cur.AutoTitleSet = true
	}
	if patch.AutoCompactPercent != nil && (!patch.IfUnset || !cur.AutoCompactPercentSet) {
		cur.AutoCompactPercent = *patch.AutoCompactPercent
		cur.AutoCompactPercentSet = true
	}
	if patch.DefaultCwd != nil && (!patch.IfUnset || cur.DefaultCwd == "") {
		clean, valid := sessionproto.NormalizeDefaultCwd(*patch.DefaultCwd)
		if !valid {
			d.mu.Unlock()
			return sessionproto.CoreSettings{}, errors.New("默认工作目录须为以 / 开头的绝对路径")
		}
		cur.DefaultCwd = clean
	}
	if patch.IdleMinutes != nil && (!patch.IfUnset || !cur.IdleMinutesSet) {
		cur.IdleMinutes = *patch.IdleMinutes
		cur.IdleMinutesSet = true
	}
	d.coreSettings[id] = cur
	d.mu.Unlock()
	if w := d.last(id, true); w != nil && w.w.Settings != nil {
		w.w.Settings(cur)
	}
	return cur, nil
}

// PushStale 替设备 id 已经关掉的订阅推一份（像断开前在路上的推送）。
func (d *Devices) PushStale(id string, u hostlink.SessionsUpdate) {
	if w := d.last(id, false); w != nil {
		w.w.Update(withBackend(u, id))
	}
}

// Greet 替设备 id 开着的订阅交来 serve 的招呼（像每次连上时那样），带主机名 hostname。
func (d *Devices) Greet(id, hostname string) {
	if w := d.last(id, true); w != nil && w.w.Hello != nil {
		w.w.Hello(hostlink.Hello{Hostname: hostname})
	}
}

// Fail 替设备 id 开着的订阅报连上（why 是空）或断开的原因。
func (d *Devices) Fail(id, why string) {
	if w := d.last(id, true); w != nil {
		w.w.Problem(why)
	}
}

func withBackend(u hostlink.SessionsUpdate, id string) hostlink.SessionsUpdate {
	u.Upsert = slices.Clone(u.Upsert)
	for i := range u.Upsert {
		u.Upsert[i].Backend = id
		s := &u.Upsert[i]
		s.Harness = sessionproto.NormalizeHarness(s.Harness)
		s.Created = cmp.Or(s.Created, s.Updated)
		s.Replied = cmp.Or(s.Replied, s.Created)
		s.Rank = cmp.Or(s.Rank, float64(s.Created))
	}
	return u
}

// Refuse 是假核心答出错时的错误：message 是给人看的原因，code 是应答里的 code（和真连接答的一样，hostlink.ReplyCode 认得出）。
func Refuse(message, code string) error { return refusal{message, code} }

type refusal struct{ message, code string }

func (r refusal) Error() string { return r.message }
func (r refusal) Code() string  { return r.code }
