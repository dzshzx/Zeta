package sshlink

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

// LogPanic 把 where 处接住的 panic r 连同调用栈写进日志。
func LogPanic(where string, r any) {
	log.Printf("zeta: panic in %s: %v\n%s", where, r, debug.Stack())
}

// RunSafe 跑 fn，panic 时记日志后返回，不让它带崩整个进程；fn 为 nil 时什么都不做。
func RunSafe(where string, fn func()) {
	if fn == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			LogPanic(where, r)
		}
	}()
	fn()
}

// Go 在新 goroutine 上 RunSafe(where, fn)。
func Go(where string, fn func()) { go RunSafe(where, fn) }

// ConnectionFailed 是连不上或连接断了时命令的退出码，和 ssh 一样；远端命令的退出码原样带回。
const ConnectionFailed = 255

const (
	dialTimeout       = 15 * time.Second
	keepalivePause    = 15 * time.Second // 有通道开着时隔这么久发一次保活包
	keepaliveWait     = 30 * time.Second // 发了保活包以后对方这么久没有任何动静就当连接断了（加上间隔约 45 秒发现，同 Kotlin 版）
	maxSignersPerDial = 4                // 单次 SSH 握手最多试几把私钥：低于 OpenSSH 默认的 MaxAuthTries=6，超上限时分批重拨
	// ProbeTimeout 是一次性探测（Probe 类）没给时限时用的时限。
	ProbeTimeout = 45 * time.Second
)

// HostKeyChangedError：对方的主机公钥和记下的不一样。Seen 是对方现在的（base64）。
type HostKeyChangedError struct{ Seen string }

func (e *HostKeyChangedError) Error() string {
	return format(CodeHostKeyChanged, "", "")
}

// Links 是 Zeta 直连各台设备的 SSH：每台一条连接，每个命令开一个通道，省得每次握手。连接断了（发了保活包以后约 45 秒对方没有任何动静、
// 对方关了），上面的命令都以 ConnectionFailed 结束，下一个命令重新连。最后一个通道关掉 Idle 之后断开，闲着时不发保活包。
// 主机指纹在加设备时记下（Probe），以后连接只认这一个，变了就拒绝。哪个 goroutine 上用都行。
type Links struct {
	auth           Resolver
	idle           time.Duration
	keepalivePause time.Duration                         // 保活的间隔，测试里缩短
	keepaliveWait  time.Duration                         // 等对方动静的时间，测试里缩短
	afterIdle      func(time.Duration, func()) idleTimer // 定闲置断开的时限，测试里换成手动到点的
	dial           DialFunc
	onKeyMatched   func(hostID, keyID string)

	mu    sync.Mutex
	links map[string]*link // 设备编号 → 它的连接
}

// idleTimer 是 time.AfterFunc 给的那种定时器。
type idleTimer interface{ Stop() bool }

// afterIdle 过 d 以后调 f。
func afterIdle(d time.Duration, f func()) idleTimer { return time.AfterFunc(d, f) }

// DialFunc 连上 addr（主机:端口）的 TCP。
type DialFunc func(ctx context.Context, addr string) (net.Conn, error)

// NewLinks 用 auth 决定连到哪、用哪些私钥；最后一个通道关掉 idle 后断开连接。TCP 照系统的解析和路由连（SetDial 可以换）。
func NewLinks(auth Resolver, idle time.Duration) *Links {
	return &Links{auth: auth, idle: idle, dial: systemDial, links: map[string]*link{},
		keepalivePause: keepalivePause, keepaliveWait: keepaliveWait, afterIdle: afterIdle}
}

// SetDial 换掉连 TCP 的办法，在第一次用 l 之前调用。Android 上 Go 自己解析不了域名（没有 /etc/resolv.conf，又不用 cgo），
// 交给应用经系统解析（见 hub/androidbridge）。
func (l *Links) SetDial(dial DialFunc) { l.dial = dial }

// SetOnKeyMatched 登记「自动试通某把私钥」后的回调（在第一次用 l 之前调用）：
// 仅当设备原本未指定 Key、且这次通过认证的签名器带非空 SignerID 时触发。
func (l *Links) SetOnKeyMatched(fn func(hostID, keyID string)) { l.onKeyMatched = fn }

func systemDial(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// Auth 是决定连到哪、用哪些私钥的那个。
func (l *Links) Auth() Resolver { return l.auth }

// Start 在设备 h 上开一个通道跑 command（原样交给那边用户的 shell）。连接没有就先连（阻塞到连上或失败）；复用的连接刚好断了时换一条再试一次。
// 连不上时返回的错误是一句给人看的话（Describe）。
func (l *Links) Start(h Host, command string) (*Process, error) {
	return l.StartContext(context.Background(), h, command)
}

// StartContext 同 Start；ctx 取消时不再连、也不再开通道（还在连的就此放弃，命令不会在那边跑起来），返回 ctx 的错误。
func (l *Links) StartContext(ctx context.Context, h Host, command string) (*Process, error) {
	if h.Via != ViaDirect {
		return nil, &Error{Code: CodeViaDebianOnly, Arg: h.Name()}
	}
	key := ParseHostKey(h.HostKey)
	if key == nil {
		return nil, &Error{Code: CodeMissingHostKey, Arg: h.Name()}
	}
	lk := l.link(h, key.Marshal())
	startGen := lk.currentDropGen()
	client, reused, err := lk.client(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		if !reused || lk.currentDropGen() != startGen {
			lk.dropIfIdle(client)
		} else {
			lk.idleIfUnused(client)
		}
		return nil, err
	}
	p, err := lk.open(ctx, client, command)
	if err != nil && reused && ctx.Err() == nil {
		lk.drop(client)
		if client, reused, err = lk.client(ctx); err != nil {
			return nil, err
		}
		p, err = lk.open(ctx, client, command)
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if !reused || lk.currentDropGen() != startGen {
				lk.dropIfIdle(client)
			}
			return nil, ctxErr
		}
		return nil, Classify(err)
	}
	return p, nil
}

// HostKeyInfo 是两步 TOFU 第一步（仅握手、不认证、不执行命令）拿到的远端主机公钥信息。
type HostKeyInfo struct {
	HostKey     string // 对方主机公钥（SSH 线上格式的 base64，同 Host.HostKey）
	Fingerprint string // SHA-256 指纹（SHA256:...）
	Algorithm   string // 公钥算法类型（如 ssh-ed25519）
}

// errHostKeyCaptured 在 FetchHostKey 的 HostKeyCallback 中提前中止握手，确保不进入 userauth 阶段。
var errHostKeyCaptured = errors.New("host key captured")

// resolveTarget 只解析地址 target 的连接目标，不触碰任何私钥。
func (l *Links) resolveTarget(target string) (Target, error) {
	if tr, ok := l.auth.(TargetResolver); ok {
		return tr.ResolveTarget(target)
	}
	t, ok := ParseTarget(target)
	if !ok {
		return Target{}, &Error{Code: CodeBadDirectTarget}
	}
	return t, nil
}

// FetchHostKey 执行两步 TOFU 的第一步：仅完成 SSH 传输层握手并校验对方主机签名，取回主机公钥与 SHA-256 指纹，
// 随即断开连接；不加载私钥、不进入用户认证阶段，也不在远端执行任何命令。阻塞。
func (l *Links) FetchHostKey(ctx context.Context, target string) (HostKeyInfo, error) {
	t, err := l.resolveTarget(target)
	if err != nil {
		return HostKeyInfo{}, err
	}
	addr := t.Addr()
	conn, err := dialTCP(ctx, l.dial, addr)
	if err != nil {
		return HostKeyInfo{}, err
	}
	defer conn.Close()

	var captured ssh.PublicKey
	config := &ssh.ClientConfig{
		User: t.User,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			captured = key
			return errHostKeyCaptured
		},
		Timeout: dialTimeout,
	}
	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	sc, _, _, err := ssh.NewClientConn(conn, addr, config)
	stop()
	if sc != nil {
		_ = sc.Close()
	}
	if captured != nil {
		_, fp, alg := PublicKeyInfo(captured)
		return HostKeyInfo{
			HostKey:     EncodeHostKey(captured),
			Fingerprint: fp,
			Algorithm:   alg,
		}, nil
	}
	if ctx.Err() != nil {
		return HostKeyInfo{}, ctx.Err()
	}
	return HostKeyInfo{}, Classify(err)
}

// ProbePinnedKey 执行两步 TOFU 的第二步：要求 expected 为非空合法主机公钥（base64），
// 仅在远端主机公钥严格匹配 expected 时完成私钥认证并执行 command；主机公钥为空或损坏直接报错，
// 不匹配时返回 *HostKeyChangedError（不进入私钥认证）。阻塞。
func (l *Links) ProbePinnedKey(ctx context.Context, target, key, expected, command string, timeout time.Duration) (seen, matchedKey string, r Result, err error) {
	if strings.TrimSpace(expected) == "" {
		return "", "", Result{}, &Error{Code: CodeMissingHostKey, Arg: DisplayTarget(target)}
	}
	return l.probeWithKey(ctx, target, key, expected, command, timeout)
}

// ProbeWithKey 连一次 target 跑 command（加设备、检查连接时用），连接用完就断，不进连接池：只认主机公钥 expected（base64，空时谁都认），
// 返回对方的主机公钥（base64）、实际通过认证的私钥标识和命令的结果。指纹不对时是 *HostKeyChangedError，别的连不上是 Problem。阻塞。
func (l *Links) ProbeWithKey(target, key, expected, command string, timeout time.Duration) (seen, matchedKey string, r Result, err error) {
	return l.probeWithKey(context.Background(), target, key, expected, command, timeout)
}

func (l *Links) probeWithKey(ctx context.Context, target, key, expected, command string, timeout time.Duration) (seen, matchedKey string, r Result, err error) {
	var want []byte
	if expected != "" {
		k := ParseHostKey(expected)
		if k == nil {
			return "", "", Result{}, &Error{Code: CodeCorruptHostKey}
		}
		want = k.Marshal()
	}
	client, blob, matched, err := dial(ctx, l.auth, l.dial, target, key, want)
	if blob != nil {
		seen = base64.StdEncoding.EncodeToString(blob)
	}
	if err != nil {
		return seen, "", Result{}, err
	}
	defer client.Close()
	r, err = runOnceContext(ctx, client, command, timeout)
	return seen, matched, r, err
}

// runOnce 在 client 上开一个通道，限时 timeout 跑完 command 并收下结果（Probe 类一次性探测用）。
func runOnce(client *ssh.Client, command string, timeout time.Duration) (Result, error) {
	return runOnceContext(context.Background(), client, command, timeout)
}

func runOnceContext(ctx context.Context, client *ssh.Client, command string, timeout time.Duration) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	session, err := client.NewSession()
	if err != nil {
		return Result{}, Classify(err)
	}
	p, err := newProcess(session, Limited(command, timeout), func() {})
	if err != nil {
		return Result{}, Classify(err)
	}
	stop := context.AfterFunc(ctx, p.Close)
	defer stop()
	r := p.Capture(nil, timeout)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return r, nil
}

// Retain 只留下 ids 这几台的连接，别的断开（设备删了），上面的命令都以 ConnectionFailed 结束。
func (l *Links) Retain(ids []string) {
	keep := map[string]bool{}
	for _, id := range ids {
		keep[id] = true
	}
	l.mu.Lock()
	var gone []*link
	for id, lk := range l.links {
		if !keep[id] {
			gone = append(gone, lk)
			delete(l.links, id)
		}
	}
	l.mu.Unlock()
	for _, lk := range gone {
		lk.close()
	}
}

// DropAll 断开所有连接（换了网络：旧连接多半已经死了，不等保活超时）。
func (l *Links) DropAll() {
	l.mu.Lock()
	all := make([]*link, 0, len(l.links))
	for _, lk := range l.links {
		all = append(all, lk)
	}
	l.mu.Unlock()
	for _, lk := range all {
		lk.close()
	}
}

// DropIdle 断开当前无活跃通道（active == 0）的空闲直连 SSH 连接，返回实际关闭的连接数。
// 传入 ids 时仅检查这些设备编号；不传时检查全部连接。正在使用的连接不受影响。
func (l *Links) DropIdle(ids ...string) int {
	var filter map[string]struct{}
	if len(ids) > 0 {
		filter = make(map[string]struct{}, len(ids))
		for _, id := range ids {
			filter[id] = struct{}{}
		}
	}
	l.mu.Lock()
	targets := make([]*link, 0, len(l.links))
	for id, lk := range l.links {
		if filter != nil {
			if _, ok := filter[id]; !ok {
				continue
			}
		}
		targets = append(targets, lk)
	}
	l.mu.Unlock()
	dropped := 0
	for _, lk := range targets {
		if lk.dropIdle() {
			dropped++
		}
	}
	return dropped
}

// DropKey 断开正在使用指定私钥 key（含自动模式下通过该 key 建的连接）的主机连接。
func (l *Links) DropKey(key string) {
	if key == "" {
		return
	}
	l.mu.Lock()
	var gone []*link
	for id, lk := range l.links {
		lk.mu.Lock()
		match := lk.key == key || lk.matchedKey == key
		lk.mu.Unlock()
		if match {
			gone = append(gone, lk)
			delete(l.links, id)
		}
	}
	l.mu.Unlock()
	for _, lk := range gone {
		lk.close()
	}
}

// link 是设备 h 的连接；地址、私钥或指纹变了就换一条新的。
func (l *Links) link(h Host, hostKey []byte) *link {
	l.mu.Lock()
	defer l.mu.Unlock()
	old := l.links[h.ID]
	promotedFromAuto := false
	if old != nil && old.target == h.Target && bytes.Equal(old.hostKey, hostKey) {
		// 原本自动试通了某把私钥，上层随即将它写进 Host.Key：直接沿用当前这条已连好的连接；
		// 仍在途的旧自动模式调用（h.Key == ""，例如未重建的会话订阅）也继续沿用，
		// 避免新旧两种 Host 快照交替把已建好的 SSH 连接拆掉。
		old.mu.Lock()
		same := old.key == h.Key ||
			(old.key == "" && old.matchedKey == h.Key) ||
			(old.promotedFromAuto && h.Key == "")
		if same && old.key == "" && h.Key != "" {
			old.key = h.Key
			old.promotedFromAuto = true
		}
		promotedFromAuto = old.key == "" && old.matchedKey == "" && h.Key != ""
		old.mu.Unlock()
		if same {
			return old
		}
	}
	if old != nil {
		Go("sshlink.link.close", old.close)
	}
	lk := &link{
		owner:            l,
		hostID:           h.ID,
		target:           h.Target,
		key:              h.Key,
		hostKey:          hostKey,
		promotedFromAuto: promotedFromAuto,
	}
	l.links[h.ID] = lk
	return lk
}

// link 是一台设备的连接：没连上或断了时，下一个要用的去连（同一时间只连一次）。
type link struct {
	owner   *Links
	hostID  string
	target  string
	key     string
	hostKey []byte

	dialing sync.Mutex // 连的时候拿着：几个命令同时要连接时只连一次

	mu               sync.Mutex
	conn             *ssh.Client
	matchedKey       string        // 自动模式下上次拨号通过的那把密钥
	promotedFromAuto bool          // 最初以自动模式建起、匹配到密钥后沿用给写回 Host.Key 的调用
	gone             chan struct{} // conn 断了以后关掉
	wake             chan struct{} // active 从 0 变为大于 0 时唤醒保活协程
	active           int           // 开着或正在打开的通道
	idle             idleTimer     // 最后一个通道关掉后断开的定时器
	dropGen          uint64        // DropIdle 代次，消除在途拨号取消与 DropIdle 的竞态
}

func (lk *link) currentDropGen() uint64 {
	lk.mu.Lock()
	defer lk.mu.Unlock()
	return lk.dropGen
}

// dropIdle 仅在当前无活跃通道时立刻关闭连接，并递增 dropGen 通知并发取消的拨号立即自清。
func (lk *link) dropIdle() bool {
	lk.mu.Lock()
	lk.dropGen++
	if lk.conn == nil || lk.active > 0 {
		lk.mu.Unlock()
		return false
	}
	c := lk.conn
	lk.forgetLocked(c)
	lk.mu.Unlock()
	_ = c.Close()
	return true
}

// dropIfIdle 在无活跃通道时立即关闭指定连接 c（用于 ctx 取消后的自清）。
func (lk *link) dropIfIdle(c *ssh.Client) {
	lk.mu.Lock()
	if lk.conn != c || lk.active > 0 {
		lk.mu.Unlock()
		return
	}
	lk.forgetLocked(c)
	lk.mu.Unlock()
	_ = c.Close()
}

// client 是连着的连接，没有就连上。reused 是不是早就连着的（那样它可能刚好断了还没发现）。
func (lk *link) client(ctx context.Context) (c *ssh.Client, reused bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	lk.dialing.Lock()
	defer lk.dialing.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	lk.mu.Lock()
	c = lk.conn
	key := lk.key
	lk.mu.Unlock()
	if c != nil {
		return c, true, nil
	}
	var matched string
	var line *heardConn
	tcp := func(ctx context.Context, addr string) (net.Conn, error) {
		conn, err := lk.owner.dial(ctx, addr)
		if err != nil {
			return nil, err
		}
		line = &heardConn{Conn: conn}
		return line, nil
	}
	c, _, matched, err = dial(ctx, lk.owner.auth, tcp, lk.target, key, lk.hostKey)
	if err != nil {
		return nil, false, err
	}
	if err := ctx.Err(); err != nil {
		_ = c.Close()
		return nil, false, err
	}
	lk.mu.Lock()
	stop := make(chan struct{})
	wake := make(chan struct{}, 1)
	lk.conn, lk.gone, lk.wake, lk.active, lk.matchedKey = c, stop, wake, 0, matched
	lk.mu.Unlock()
	if key == "" && matched != "" && lk.owner.onKeyMatched != nil {
		cb := lk.owner.onKeyMatched
		Go("sshlink.onKeyMatched", func() { cb(lk.hostID, matched) })
	}
	Go("sshlink.link.wait", func() {
		defer close(stop)
		defer lk.forget(c)
		_ = c.Wait() // 连接断了、被关掉
	})
	Go("sshlink.link.keepalive", func() { lk.keepalive(c, line, stop, wake) })
	lk.idleIfUnused(c)
	return c, false, nil
}

// acquire 在开通道前占位并唤醒保活协程，避免复用闲置连接时无人探活而卡死在建会话阶段。
func (lk *link) acquire(c *ssh.Client) bool {
	lk.mu.Lock()
	defer lk.mu.Unlock()
	if lk.conn != c {
		return false
	}
	lk.active++
	if lk.idle != nil {
		lk.idle.Stop()
		lk.idle = nil
	}
	if lk.active == 1 && lk.wake != nil {
		select {
		case lk.wake <- struct{}{}:
		default:
		}
	}
	return true
}

// open 在连接 c 上开一个通道跑 command。
func (lk *link) open(ctx context.Context, c *ssh.Client, command string) (*Process, error) {
	if !lk.acquire(c) {
		return nil, errGone
	}
	session, err := lk.session(ctx, c)
	if err != nil {
		lk.release(c)
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		_ = session.Close()
		lk.release(c)
		return nil, err
	}
	p, err := newProcess(session, command, func() { lk.release(c) })
	if err != nil {
		return nil, err
	}
	return p, nil
}

// release：一个通道关了（或开通道中途失败）；最后一个关掉后过 Idle 断开连接。
func (lk *link) release(c *ssh.Client) {
	lk.mu.Lock()
	defer lk.mu.Unlock()
	if lk.conn != c {
		return
	}
	if lk.active > 0 {
		lk.active--
	}
	lk.armIdleLocked(c)
}

// idleIfUnused：c 上没有通道开着时，过 Idle 断开它。
func (lk *link) idleIfUnused(c *ssh.Client) {
	lk.mu.Lock()
	defer lk.mu.Unlock()
	lk.armIdleLocked(c)
}

func (lk *link) armIdleLocked(c *ssh.Client) {
	if lk.active > 0 || lk.conn != c {
		return
	}
	if lk.idle != nil {
		lk.idle.Stop()
	}
	lk.idle = lk.owner.afterIdle(lk.owner.idle, func() {
		RunSafe("sshlink.link.idle", func() {
			lk.mu.Lock()
			unused := lk.active == 0 && lk.conn == c
			lk.mu.Unlock()
			if unused {
				lk.drop(c)
			}
		})
	})
}

var heardEpoch = time.Now()

func monoNow() time.Time { return heardEpoch.Add(time.Since(heardEpoch)) }

// heardConn 记下最近一次从对方收到数据的时刻（基于单调时钟），保活靠它分清「断了」和「忙着」。
type heardConn struct {
	net.Conn
	at atomic.Int64 // 相对 heardEpoch 的单调纳秒偏移（+1 哨兵，0 表示尚未收到过数据）
}

func (h *heardConn) Read(p []byte) (int, error) {
	n, err := h.Conn.Read(p)
	if n > 0 {
		h.at.Store(int64(time.Since(heardEpoch)) + 1)
	}
	return n, err
}

func (h *heardConn) heard() time.Time {
	ns := h.at.Load()
	if ns == 0 {
		return heardEpoch.Add(-365 * 24 * time.Hour)
	}
	return heardEpoch.Add(time.Duration(ns - 1))
}

// keepalive：有通道开着时仅在距上次收到对端数据已满 keepalivePause 后才发保活包，对方 keepaliveWait 这么久什么都没发来（回音也没有）就断开
// （上面的命令随即以 ConnectionFailed 结束）；没有活跃通道时挂起等待 wake，不定期唤醒。只看回音不行：回音和别的内容走同一条连接、
// 按先后排队，往慢的网络上传大块内容（装 zeta-helper、传附件）或对方正发来大块内容时，回音排在几 MB 后面，晚到几十秒是常事；
// 这期间对方的窗口更新、输出一直在到，连接是好的。
func (lk *link) keepalive(c *ssh.Client, line *heardConn, stop, wake <-chan struct{}) {
	pause := lk.owner.keepalivePause
	wait := lk.owner.keepaliveWait
	timer := time.NewTimer(pause)
	timer.Stop()
	defer timer.Stop()
	for {
		if !lk.waitActive(c, stop, wake) {
			return
		}
		ready, alive := lk.waitKeepalivePause(c, line, pause, timer, stop)
		if !alive {
			return
		}
		if !ready {
			continue
		}
		if !lk.probeKeepalive(c, line, wait, timer, stop) {
			return
		}
	}
}

func (lk *link) isActive(c *ssh.Client) bool {
	lk.mu.Lock()
	busy := lk.conn == c && lk.active > 0
	lk.mu.Unlock()
	return busy
}

// waitActive 在没有活跃通道时挂起等待唤醒信号，返回是否应继续保活（false 表示连接已断开）。
func (lk *link) waitActive(c *ssh.Client, stop, wake <-chan struct{}) bool {
	for {
		select {
		case <-stop:
			return false
		default:
		}
		if lk.isActive(c) {
			return true
		}
		select {
		case <-stop:
			return false
		case <-wake:
		}
	}
}

// waitKeepalivePause 按最近一次收到对端数据的时刻顺延等待保活间隔；返回是否已满间隔并可发包探测、以及连接是否仍未断开。
func (lk *link) waitKeepalivePause(c *ssh.Client, line *heardConn, pause time.Duration, timer *time.Timer, stop <-chan struct{}) (ready, alive bool) {
	prevHeard := line.heard()
	for lk.isActive(c) {
		since := max(time.Since(prevHeard), 0)
		if since >= pause {
			return true, true
		}
		timer.Reset(pause - since)
		select {
		case <-stop:
			return false, false
		case <-timer.C:
		}
		cur := line.heard()
		if cur.Equal(prevHeard) {
			return lk.isActive(c), true
		}
		prevHeard = cur
	}
	return false, true
}

// probeKeepalive 发送一次保活包并在 wait 内等回音或任何对端数据；超时无动静或发送失败时断开连接并返回 false。
func (lk *link) probeKeepalive(c *ssh.Client, line *heardConn, wait time.Duration, timer *time.Timer, stop <-chan struct{}) bool {
	sent := monoNow()
	lastActivity := sent
	prevHeard := line.heard()
	reply := make(chan error, 1)
	Go("sshlink.keepalive.send", func() {
		var err error
		defer func() { reply <- err }()
		_, _, err = c.SendRequest("keepalive@openssh.com", true, nil)
	})
	for {
		// 仅在收到新对端数据时推进活动时刻（并钳制在 [lastActivity, now]），防止越界值把静默期清零
		now := monoNow()
		if cur := line.heard(); !cur.Equal(prevHeard) {
			prevHeard = cur
			if since := max(now.Sub(cur), 0); since < now.Sub(lastActivity) {
				lastActivity = now.Add(-since)
			}
		}
		quiet := now.Sub(lastActivity)
		if quiet >= wait {
			lk.drop(c)
			return false
		}
		timer.Reset(wait - quiet)
		select {
		case <-stop:
			return false
		case err := <-reply:
			if err != nil {
				lk.drop(c)
				return false
			}
			return true
		case <-timer.C:
		}
	}
}

// forget：连接 c 已经断了，下一个命令重新连。
func (lk *link) forget(c *ssh.Client) {
	lk.mu.Lock()
	defer lk.mu.Unlock()
	lk.forgetLocked(c)
}

func (lk *link) forgetLocked(c *ssh.Client) {
	if lk.conn == c {
		lk.conn = nil
		lk.wake = nil
		lk.active = 0
		if lk.idle != nil {
			lk.idle.Stop()
			lk.idle = nil
		}
	}
}

// drop 断开连接 c。
func (lk *link) drop(c *ssh.Client) {
	lk.forget(c)
	_ = c.Close()
}

// close 断开现在的连接（有的话）。
func (lk *link) close() {
	lk.mu.Lock()
	c := lk.conn
	lk.mu.Unlock()
	if c != nil {
		lk.drop(c)
	}
}

// dial 连上地址 target：实际连到哪、用哪些私钥问 auth，TCP 经 tcp 连。认 expected 这一个主机公钥（nil 时谁都认），seen 是对方的主机公钥
// （握手到那一步才有），matched 是认证通过的那把私钥在 Route.SignerIDs 里的标识。ctx 取消时放弃，返回 ctx 的错误。
func dial(ctx context.Context, auth Resolver, tcp DialFunc, target, key string, expected []byte) (c *ssh.Client, seen []byte, matched string, err error) {
	route, err := auth.Resolve(target, key)
	if err != nil {
		return nil, nil, "", err
	}
	if len(route.Signers) == 0 {
		return nil, nil, "", auth.Rejected(route)
	}
	plan := dialPlan{
		target:  route.Target,
		signers: route.Signers,
		algos:   hostKeyAlgorithms(expected),
		hostKey: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = key.Marshal()
			if expected != nil && !bytes.Equal(seen, expected) {
				return &HostKeyChangedError{Seen: base64.StdEncoding.EncodeToString(seen)}
			}
			return nil
		},
	}
	c, hit, err := dialSigners(ctx, tcp, plan)
	if errors.Is(err, errAuthRejected) {
		return nil, seen, "", auth.Rejected(route)
	}
	if err != nil {
		return nil, seen, "", err
	}
	if hit >= 0 && hit < len(route.SignerIDs) {
		matched = route.SignerIDs[hit]
	}
	return c, seen, matched, nil
}

// errAuthRejected：对方不认这几把私钥（或没给私钥），由调用方换成给人看的说法。
var errAuthRejected = errors.New("auth rejected")

// dialPlan 是一次拨号的输入：hostKey 核对对方的主机公钥，它返回的错误原样作为拨号结果。
type dialPlan struct {
	target  Target
	signers []ssh.Signer
	hostKey ssh.HostKeyCallback
	algos   []string
}

type authOutcome int

const (
	authFatal     authOutcome = iota // 非认证错误（主机密钥变化、网络不通、已取消等），立即停止
	authExhausted                    // 这一批全部试完且被拒绝，前进到下一批
	authCutShort                     // 服务端因认证次数上限提前断开，缩小批次重试本段
)

// dialSigners 用 p.signers 认证连上 p.target：私钥数超过单次上限时分批拨号，服务端因 MaxAuthTries 提前断开时缩小批次重试，
// 避免排在后面的私钥永远轮不到。hit 是认证通过的私钥在 p.signers 里的下标（没有私钥签名时为 -1）；都被拒时返回 errAuthRejected。
// 没有私钥时也握手一次，让主机公钥先得到核对。
func dialSigners(ctx context.Context, tcp DialFunc, p dialPlan) (c *ssh.Client, hit int, err error) {
	batchSize := maxSignersPerDial
	for start := 0; ; {
		end := min(start+batchSize, len(p.signers))
		c, hit, outcome, err := dialBatch(ctx, tcp, p, start, end)
		switch {
		case err == nil:
			return c, hit, nil
		case outcome == authFatal:
			return nil, -1, err
		case outcome == authCutShort && end-start > 1:
			batchSize = max((end-start)/2, 1)
		default:
			start = end
			if start >= len(p.signers) {
				return nil, -1, err
			}
		}
	}
}

func dialBatch(ctx context.Context, tcp DialFunc, p dialPlan, start, end int) (c *ssh.Client, hit int, outcome authOutcome, err error) {
	hit = -1
	batch := make([]ssh.Signer, 0, end-start)
	for i := start; i < end; i++ {
		// 签名在 NewClientConn 的调用链上同步发生，返回后再读 hit，不用加锁
		batch = append(batch, wrapSigner(p.signers[i], func() { hit = i }))
	}
	var sawHostKey bool
	var hostErr error
	config := &ssh.ClientConfig{
		User: p.target.User,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(batch...)},
		HostKeyCallback: func(host string, remote net.Addr, key ssh.PublicKey) error {
			sawHostKey = true
			hostErr = p.hostKey(host, remote, key)
			return hostErr
		},
		HostKeyAlgorithms: p.algos,
		Timeout:           dialTimeout,
	}
	addr := p.target.Addr()
	conn, err := dialTCP(ctx, tcp, addr)
	if err != nil {
		return nil, -1, authFatal, err
	}
	// 握手也限时：对方接了 TCP 却不说话时不一直等；ctx 取消时马上放弃
	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	sc, chans, reqs, err := ssh.NewClientConn(conn, addr, config)
	stop()
	if err == nil && ctx.Err() != nil {
		_ = sc.Close()
		return nil, -1, authFatal, ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		switch {
		case ctx.Err() != nil:
			return nil, -1, authFatal, ctx.Err()
		case hostErr != nil:
			return nil, -1, authFatal, hostErr
		case isAuthCutShort(err, sawHostKey):
			return nil, -1, authCutShort, errAuthRejected
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, -1, authExhausted, errAuthRejected
		}
		return nil, -1, authFatal, Classify(err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(sc, chans, reqs), hit, authFatal, nil
}

// dialTCP 在 dialTimeout 内经 tcp 建立 TCP 连接，ctx 取消时原样返回 ctx.Err()。
func dialTCP(ctx context.Context, tcp DialFunc, addr string) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	conn, err := tcp(dialCtx, addr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, Classify(err)
	}
	return conn, nil
}

// isAuthCutShort 判断服务端在 userauth 阶段因超过 MaxAuthTries 提前断开了连接。
func isAuthCutShort(err error, sawHostKey bool) bool {
	if err == nil || !sawHostKey {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "too many authentication failures") ||
		strings.Contains(msg, "disconnect, reason 2") ||
		errors.Is(err, io.EOF)
}

// hostKeyAlgorithms：先谈记下的那种主机公钥，对方有好几种时，不会因为换了一种而当成指纹变了。没记下时照默认的。
func hostKeyAlgorithms(expected []byte) []string {
	if expected == nil {
		return nil
	}
	key, err := ssh.ParsePublicKey(expected)
	if err != nil {
		return nil
	}
	if key.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	}
	return []string{key.Type()}
}

// Process 是一个通道上的远程命令（或兼容同一抽象的本机进程）。Stdout、Stderr 都要读（不读的话对方写满窗口就停下）。
// 调用方可以一边 Wait 一边读，先后不限；经 NewProcess 接进来的执行层要保证这三条：
//   - Wait 返回以后，命令退出前写出的输出仍然读得完。
//   - Wait 和读可以同时进行。
//   - Close 以后读的那边会结束（读到结尾或出错），还有别的进程拿着输出时也一样；这时还没读走的输出不保证读得到。
type Process struct {
	Stdin  io.WriteCloser
	Stdout io.Reader
	Stderr io.Reader

	waitFn    func() int
	closeFn   func()
	closeOnce sync.Once
}

// NewProcess 用自定义的标准流、等待函数与关闭函数构造 Process，供非直连 SSH 的执行层（如本机 Debian）复用同一进程抽象。
func NewProcess(stdin io.WriteCloser, stdout, stderr io.Reader, wait func() int, closeFn func()) *Process {
	return &Process{Stdin: stdin, Stdout: stdout, Stderr: stderr, waitFn: wait, closeFn: closeFn}
}

func newProcess(session *ssh.Session, command string, release func()) (*Process, error) {
	var doneOnce sync.Once
	done := func() { doneOnce.Do(release) }
	p := &Process{
		waitFn: func() int {
			err := session.Wait()
			done()
			var exit *ssh.ExitError
			switch {
			case err == nil:
				return 0
			case errors.As(err, &exit):
				return exit.ExitStatus()
			}
			return ConnectionFailed
		},
		closeFn: func() {
			_ = session.Close()
			done()
		},
	}
	var err error
	if p.Stdin, err = session.StdinPipe(); err == nil {
		if p.Stdout, err = session.StdoutPipe(); err == nil {
			if p.Stderr, err = session.StderrPipe(); err == nil {
				err = session.Start(command)
			}
		}
	}
	if err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// Wait 等命令结束，返回它的退出码；连接断了、通道被关掉而没有退出码的是 ConnectionFailed。
func (p *Process) Wait() int {
	if p.waitFn == nil {
		return ConnectionFailed
	}
	return p.waitFn()
}

// Close 关掉通道或结束进程（幂等）：那边的命令读到输入结束、写不出去就会退出（托管的 Claude Code 进程不受影响）。
func (p *Process) Close() {
	p.closeOnce.Do(func() {
		if p.closeFn != nil {
			p.closeFn()
		}
	})
}

// Result 是跑完一个命令收齐的输出。
type Result struct {
	Code     int
	Stdout   string
	Stderr   string
	TimedOut bool // 到时候还没结束，已经关掉了
}

// Capture 把 stdin 写进标准输入后关掉，收齐输出等它结束；到 timeout 还没结束就关掉通道，结果标成超时。
func (p *Process) Capture(stdin []byte, timeout time.Duration) Result {
	var stdout, stderr bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); _, _ = io.Copy(&stdout, p.Stdout) }()
	go func() { defer wg.Done(); _, _ = io.Copy(&stderr, p.Stderr) }()
	go func() {
		defer wg.Done()
		if len(stdin) > 0 {
			_, _ = p.Stdin.Write(stdin)
		}
		_ = p.Stdin.Close()
	}()
	code := make(chan int, 1)
	go func() { wg.Wait(); code <- p.Wait() }()
	select {
	case c := <-code:
		return Result{Code: c, Stdout: stdout.String(), Stderr: stderr.String()}
	case <-time.After(timeout):
		p.Close()
		<-code
		return Result{Code: ConnectionFailed, Stdout: stdout.String(), Stderr: stderr.String(), TimedOut: true}
	}
}

// errGone：要开通道的那条连接已经断了。
var errGone = &Error{Code: CodeDisconnected}

// session 在连接 c 上开一个会话通道。c 恰好在断时，x/crypto 可能在它丢掉所有通道之后才登记这个新通道，等确认就会一直等下去；
// 所以同时等 c 断掉与 ctx 取消，任一发生就放弃（后台等建会话返回后顺手关掉遗留会话）。
func (lk *link) session(ctx context.Context, c *ssh.Client) (*ssh.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lk.mu.Lock()
	gone := lk.gone
	current := lk.conn == c
	lk.mu.Unlock()
	if !current {
		return nil, errGone
	}
	type opened struct {
		s   *ssh.Session
		err error
	}
	done := make(chan opened, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				LogPanic("sshlink.session", r)
				done <- opened{err: errors.New("ssh session panic")}
			}
		}()
		s, err := c.NewSession()
		done <- opened{s, err}
	}()
	select {
	case r := <-done:
		return r.s, r.err
	case <-ctx.Done():
		Go("sshlink.session.cleanup", func() {
			if r := <-done; r.s != nil {
				_ = r.s.Close()
			}
		})
		return nil, ctx.Err()
	case <-gone:
		Go("sshlink.session.cleanup", func() {
			if r := <-done; r.s != nil {
				_ = r.s.Close()
			}
		})
		return nil, errGone
	}
}
