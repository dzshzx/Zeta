package hostlink

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/klauspost/compress/zstd"
)

// Protocol 和 helper/core.Protocol 一致。
const Protocol = 11

// CodeProtocolMismatch 是协议版本不一致时服务端在 zeta_hello 或 zeta_reply 中返回的机器错误码。
const CodeProtocolMismatch = "protocol_mismatch"

// PingEvery 是多久发一次 ping：比那边的 90 秒短得多，丢一两次也不至于被当成走了。
const PingEvery = 30 * time.Second

// ServeOptions 是一条到 zeta-helper serve 的连接要的东西。
type ServeOptions struct {
	// Open 起 serve 进程；ctx 随 Serve.Close 取消，用于立即中断在途拨号与握手；起不来时的错误是给人看的原因。
	Open func(ctx context.Context) (*sshlink.Process, error)
	// Subscriptions 是连上、收到招呼后各发一次的方法（重连后也再发一遍，所以先收到的总是整份）。
	Subscriptions []string
	// Device 是这个客户端是哪台设备（Windows 的计算机名）：每次连上都先发 core.client 报给核心，核心记下最近是哪台在用哪个对话，
	// 别的包看到这个对话被占着时说得出在哪台设备上。核心不比这边的 serve 旧（serve 让旧核心交班），总认得它。
	Device string
	// Lang 是界面现在的语言（BCP 47，如 zh-Hans、en），和 Device 一起在 core.client 里报，核心给这条连接的应答按它出字
	// （docs/i18n.md）；换语言后调 Introduce 再报一次。可以是 nil（不报，核心用源语言）。
	Lang func() string
	// Hello 每次连上（收到对得上协议的 zeta_hello）时调，在读的 goroutine 上、Problem 报连上之前；可以是 nil。
	Hello func(Hello)
	// Message 收到推来的每一行（type 不是 zeta_reply 的），在读的 goroutine 上调用。
	Message func(kind string, line []byte)
	// Problem 每次连上（空）或断开、连不上（给人看的原因）时调用一次，在读的 goroutine 上。
	Problem func(why string)
	// Backoff 是第 attempt 次重连前等多久；nil 时照 ReconnectDelay。
	Backoff func(attempt int) time.Duration
	// Ping 是多久发一次 ping；0 时是 PingEvery。
	Ping time.Duration
	// Name 是日志里标识这条连接的名字（如 "chat:r-1"），空时默认 "serve"。
	Name string
	// RetryInitial 为真时，首次拨号失败也按退避继续重连，不因一次瞬时网络未就绪而永久退出。
	RetryInitial bool
	// DisableCompress 为真时在握手阶段不请求 zstd 流式压缩（默认在服务端支持时自动启用）。
	DisableCompress bool
}

// Hello 是 serve 连上时先发来的招呼（zeta_hello）里客户端要用的。
type Hello struct {
	// Hostname 是那台的主机名（同 uname -n）；查不到时是空。
	Hostname string `json:"hostname"`
}

// Serve 是到一台设备上 zeta-helper serve 的常驻连接（协议见 helper/serve.go），不为每个操作各起一次命令。
// 新建后就在自己的 goroutine 上连：连上过以后断了（网络、那边的进程没了）隔一会儿重连，重连后照样再订阅一遍；
// 第一次就没连上的不重试，报了原因就停。Close 以后不再重连、不再回调。
type Serve struct {
	opts   ServeOptions
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	closed  bool
	current *sshlink.Process
	conn    *sshlink.Process
	changed chan struct{}
	ended   bool
	why     string
	nextID  int64
	pending map[int64]chan reply
	writing sync.Mutex // 写请求时拿着（不和 mu 合用：写卡住时 Close 不跟着卡）
	stop    chan struct{}
	kick    chan struct{} // 网络切换或恢复时唤醒退避等待并重置 attempt
	kickSeq atomic.Uint64 // Kick 调用序号：首拨 connectOnce 途中收到 Kick 时在旧网络退出后再新试一轮
	// loopDone 在连、读、重连的 goroutine 退出时关掉：回调都在它上面调，关掉以后不会再有回调
	loopDone chan struct{}
}

// StartServe 开始连。
func StartServe(opts ServeOptions) *Serve {
	if opts.Backoff == nil {
		opts.Backoff = ReconnectDelay
	}
	if opts.Ping == 0 {
		opts.Ping = PingEvery
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Serve{
		opts:     opts,
		ctx:      ctx,
		cancel:   cancel,
		stop:     make(chan struct{}),
		loopDone: make(chan struct{}),
		kick:     make(chan struct{}, 1),
		changed:  make(chan struct{}),
		pending:  map[int64]chan reply{},
	}
	live.Lock()
	live.serves[s] = true
	live.Unlock()
	go s.loop()
	return s
}

func (s *Serve) tag() string {
	if s.opts.Name != "" {
		return s.opts.Name
	}
	return "serve"
}

// Kick 立刻打断重连退避并重置退避计数（换网或网络恢复后调用）；已连着或已关闭时无副作用。
func (s *Serve) Kick() {
	s.kickSeq.Add(1)
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Serve) drainKick() {
	select {
	case <-s.kick:
	default:
	}
}

// KickRemote 唤醒所有活跃的 Serve 连接（换网重连时调用）。
func KickRemote() {
	live.Lock()
	matched := make([]*Serve, 0, len(live.serves))
	for s := range live.serves {
		matched = append(matched, s)
	}
	live.Unlock()
	for _, s := range matched {
		s.Kick()
	}
}

var live = struct {
	sync.Mutex
	serves map[*Serve]bool
}{serves: map[*Serve]bool{}}

// IntroduceAll 让所有还没结束的连接再报一次 core.client（界面换了语言时调）。
func IntroduceAll() {
	live.Lock()
	all := make([]*Serve, 0, len(live.serves))
	for s := range live.serves {
		all = append(all, s)
	}
	live.Unlock()
	for _, s := range all {
		s.Introduce()
	}
}

// ReconnectDelay 是第 attempt 次重连前等多久：1、2、4、8 秒，15 秒，之后 30 秒，二十几次以后一分钟（同 Kotlin 版）。
func ReconnectDelay(attempt int) time.Duration {
	switch {
	case attempt <= 0:
		return 0
	case attempt <= 4:
		return time.Second << (attempt - 1)
	case attempt == 5:
		return 15 * time.Second
	case attempt <= 24:
		return 30 * time.Second
	}
	return time.Minute
}

// Close 不再要这条连接：关掉通道（那边的 serve 读到输入结束就退出），之后不再回调。
func (s *Serve) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.stop)
	s.cancel()
	p := s.current
	s.current = nil
	s.mu.Unlock()
	if p != nil {
		p.Close()
	}
	s.end("和 zeta-helper serve 的连接已关闭")
	return nil
}

func (s *Serve) end(why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	s.ended, s.why = true, why
	s.broadcastLocked()
	live.Lock()
	delete(live.serves, s)
	live.Unlock()
}

func (s *Serve) broadcastLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

type reply struct {
	result json.RawMessage
	err    error
}

// ReplyError 是 serve 答了 ok 为假时 Call 返回的错误（用 errors.As 取）：Error() 是应答里的 error（给人看的原因，没有时是
// 默认的一句），Code() 是应答里的 code，认得出的出错才带（比如 conv.earlier 的 history_changed、账号的 busy，
// 见 docs/core.md），没带时是空。Args 是应答里的 args：code 是核心文字表的键时，它和 code 一起能按客户端现在的语言重新出字
// （见 docs/i18n.md「文字表与生成命令」）。
type ReplyError struct {
	Message string
	Args    map[string]any
	code    string
}

func (e *ReplyError) Error() string { return e.Message }

// Code 是应答里的 code，没带时是空。
func (e *ReplyError) Code() string { return e.code }

// Call 发一个请求（params 的各项和 id、method 平级写出）并等它的 zeta_reply：ok 时返回 result（没有时为 nil），
// 否则返回 *ReplyError（serve 给的原因和 code）。还在连（第一次或重连）时等连上；连接在应答之前断了返回错误，不重发（请求可能已经生效）。
// 不再重连了（Close 了，或第一次就没连上）时直接返回最后的原因。不能在 Message、Problem 回调里调：应答要靠那个 goroutine 读。
func (s *Serve) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	p, err := s.connection(ctx)
	if err != nil {
		return nil, err
	}
	ch := make(chan reply, 1)
	id := s.write(p, method, params, ch)
	select {
	case r := <-ch:
		return r.result, r.err
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return nil, ctx.Err()
	}
}

var errDropped = errors.New("和 zeta-helper serve 的连接断了，没收到应答")

func (s *Serve) connection(ctx context.Context) (*sshlink.Process, error) {
	for {
		s.mu.Lock()
		p, changed, ended, why := s.conn, s.changed, s.ended, s.why
		s.mu.Unlock()
		switch {
		case ended:
			return nil, errors.New(orDefault(why, "和 zeta-helper serve 的连接已关闭"))
		case p != nil:
			return p, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// connect、disconnect 记下 p 能不能发请求。断开时等着应答的 Call 都返回 errDropped。
func (s *Serve) connect(p *sshlink.Process) {
	s.mu.Lock()
	s.conn = p
	s.broadcastLocked()
	s.mu.Unlock()
}

func (s *Serve) disconnect(p *sshlink.Process) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != p {
		return
	}
	s.conn = nil
	for id, ch := range s.pending {
		ch <- reply{err: errDropped}
		delete(s.pending, id)
	}
	s.broadcastLocked()
}

func (s *Serve) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Ended 报告该 Serve 循环是否已永久停止（主动 Close 或未开启 RetryInitial 且首次即失败）。
func (s *Serve) Ended() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ended
}

func (s *Serve) waitBackoff(attempt int, quiet bool) (stopped, woken bool) {
	delay := s.opts.Backoff(attempt)
	if !quiet {
		log.Printf("host info: serve[%s] backoff attempt=%d delay=%v", s.tag(), attempt, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-s.stop:
		return true, false
	case <-s.kick:
		log.Printf("host info: serve[%s] backoff woken by kick", s.tag())
		return false, true
	case <-timer.C:
		return false, false
	}
}

func (s *Serve) nextAttempt(attempt int, connected bool) int {
	if connected {
		return 1
	}
	return attempt + 1
}

func (s *Serve) loop() {
	defer close(s.loopDone)
	defer func() {
		if r := recover(); r != nil {
			sshlink.LogPanic("hostlink.Serve.loop", r)
			s.end(fmt.Sprintf("serve loop panic: %v", r))
		}
	}()
	attempt := 0
	everConnected := false
	lastWhy := ""
	for {
		quiet := attempt > 1 && lastWhy != ""
		if attempt > 0 {
			stopped, woken := s.waitBackoff(attempt, quiet)
			if stopped {
				return
			}
			if woken {
				attempt = 0
				quiet = false
			}
		}
		if !quiet {
			log.Printf("host info: serve[%s] dial attempt=%d", s.tag(), attempt)
		}
		kicksBefore := s.kickSeq.Load()
		connected, why, fatal := s.connectOnce()
		if s.isClosed() {
			return
		}
		if connected || attempt == 0 || why != lastWhy {
			log.Printf("host: serve[%s] disconnected connected=%v fatal=%v why=%s", s.tag(), connected, fatal, why)
		}
		lastWhy = why
		s.notifyProblem(why)
		everConnected = everConnected || connected
		if fatal {
			s.end(why)
			return
		}
		// 一次都没连上（地址不对、设备关着）：未开启 RetryInitial 时，若首拨途中收到网络切换 Kick 则在新网络上立即重拨一轮，否则报了原因就停
		if !everConnected && !s.opts.RetryInitial {
			if s.kickSeq.Load() != kicksBefore {
				s.drainKick()
				attempt = 0
				continue
			}
			s.end(why)
			return
		}
		attempt = s.nextAttempt(attempt, connected)
	}
}

func (s *Serve) notifyProblem(why string) {
	if s.opts.Problem == nil {
		return
	}
	sshlink.RunSafe("hostlink.Serve.Problem", func() { s.opts.Problem(why) })
}

func (s *Serve) notifyHello(h Hello) {
	if s.opts.Hello == nil {
		return
	}
	sshlink.RunSafe("hostlink.Serve.Hello", func() { s.opts.Hello(h) })
}

func (s *Serve) notifyMessage(kind string, line []byte) {
	if s.opts.Message == nil {
		return
	}
	sshlink.RunSafe("hostlink.Serve.Message", func() { s.opts.Message(kind, line) })
}

func (s *Serve) connectOnce() (connected bool, why string, fatal bool) {
	defer func() {
		if r := recover(); r != nil {
			sshlink.LogPanic("hostlink.Serve.connectOnce", r)
			why = fmt.Sprintf("serve connect panic: %v", r)
		}
	}()
	p, err := s.opts.Open(s.ctx)
	if err != nil {
		return false, err.Error(), false
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		p.Close()
		return false, "", false
	}
	s.current = p
	s.mu.Unlock()
	stderr := &tailBuffer{max: 2000}
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		sshlink.RunSafe("hostlink.Serve.stderr", func() { _, _ = io.Copy(stderr, p.Stderr) })
	}()
	done := make(chan struct{})
	refused, fatal := s.read(p, done, &connected)
	close(done)
	s.disconnect(p)
	s.mu.Lock()
	if s.current == p {
		s.current = nil
	}
	s.mu.Unlock()
	p.Close()
	code := p.Wait()
	<-errDone
	switch {
	case refused != "":
		return connected, refused, fatal
	case strings.TrimSpace(stderr.String()) != "":
		why = tail(stderr.String(), 300)
	default:
		why = fmt.Sprintf("和 zeta-helper serve 的连接断了（退出码 %d）", code)
	}
	if code == sshlink.ConnectionFailed {
		why = "连接断了：" + why
	}
	return connected, why, false
}

const maxServeLine = 64 * 1024 * 1024

func trimServeEOL(b []byte) []byte {
	b = bytes.TrimSuffix(b, []byte{'\n'})
	b = bytes.TrimSuffix(b, []byte{'\r'})
	return b
}

func readServeLine(br *bufio.Reader, maxLen int) ([]byte, error) {
	var full []byte
	for {
		frag, err := br.ReadSlice('\n')
		if err == nil {
			if len(full) == 0 {
				trimmed := trimServeEOL(frag)
				if len(trimmed) > maxLen {
					return nil, bufio.ErrTooLong
				}
				return trimmed, nil
			}
			if len(full)+len(frag) > maxLen+2 {
				return nil, bufio.ErrTooLong
			}
			full = append(full, frag...)
			trimmed := trimServeEOL(full)
			if len(trimmed) > maxLen {
				return nil, bufio.ErrTooLong
			}
			return trimmed, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			if len(full)+len(frag) > maxLen+2 {
				return nil, bufio.ErrTooLong
			}
			full = append(full, frag...)
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(frag) == 0 && len(full) == 0 {
				return nil, io.EOF
			}
			if len(full)+len(frag) > maxLen+2 {
				return nil, bufio.ErrTooLong
			}
			full = append(full, frag...)
			trimmed := trimServeEOL(full)
			if len(trimmed) > maxLen {
				return nil, bufio.ErrTooLong
			}
			return trimmed, nil
		}
		return nil, err
	}
}

// read 一行行读推来的消息：先等招呼，对上了就订阅、开始 ping，之后的交给 Message。对不上协议时返回原因，
// 遇 protocol_mismatch（含协议号不匹配与 core.client 握手拒连）时 fatal 为真以终止重连。
func (s *Serve) read(p *sshlink.Process, done <-chan struct{}, connected *bool) (refused string, fatal bool) {
	br := bufio.NewReaderSize(p.Stdout, 64*1024)
	var zr *zstd.Decoder
	defer func() {
		if zr != nil {
			zr.Close()
		}
	}()
	zstdActive := false
	for {
		line, err := readServeLine(br, maxServeLine)
		if err != nil {
			if zstdActive && !s.isClosed() &&
				!errors.Is(err, io.EOF) &&
				!errors.Is(err, io.ErrUnexpectedEOF) &&
				!errors.Is(err, io.ErrClosedPipe) &&
				!errors.Is(err, os.ErrClosed) {
				return "解压 serve 数据失败：" + err.Error(), false
			}
			return "", false
		}
		var head struct {
			Type     string          `json:"type"`
			Protocol int             `json:"protocol"`
			Compress json.RawMessage `json:"compress"`
			ID       json.RawMessage `json:"id"`
			OK       *bool           `json:"ok"`
			Error    string          `json:"error"`
			Code     string          `json:"code"`
			Args     map[string]any  `json:"args"`
			Result   json.RawMessage `json:"result"`
			Hello
		}
		if json.Unmarshal(line, &head) != nil {
			continue
		}
		switch {
		case *connected && head.Type == "zeta_stream":
			var algo string
			_ = json.Unmarshal(head.Compress, &algo)
			if algo != "zstd" {
				return "不支持的 serve 流压缩方式：" + algo, false
			}
			if !zstdActive {
				dec, err := zstd.NewReader(br,
					zstd.WithDecoderConcurrency(1),
					zstd.WithDecoderMaxWindow(1<<20),
				)
				if err != nil {
					return "初始化 zstd 解压失败：" + err.Error(), false
				}
				zr = dec
				br = bufio.NewReaderSize(zr, 64*1024)
				zstdActive = true
			}
		case *connected && head.Type == "zeta_reply":
			answered := s.answer(head.ID, head.OK != nil && *head.OK, head.Result, &ReplyError{Message: head.Error, Args: head.Args, code: head.Code})
			if head.OK != nil && !*head.OK && head.Code == CodeProtocolMismatch {
				return orDefault(head.Error, "客户端与主机的协议版本不一致，请更新 Zeta"), true
			}
			if answered {
				continue
			}
			// 订阅、ping 不等应答：答 false 是那边不认这个方法，两边的版本对不上
			if head.OK != nil && !*head.OK {
				s.notifyProblem(orDefault(head.Error, "zeta-helper serve 拒绝了请求"))
			}
		case *connected:
			s.notifyMessage(head.Type, line)
		case head.Type == "zeta_hello" && (head.Error != "" || head.Code == CodeProtocolMismatch):
			return orDefault(head.Error, "客户端与主机的协议版本不一致，请更新 Zeta"), head.Code == CodeProtocolMismatch
		case head.Type == "zeta_hello" && head.Protocol != Protocol:
			return "客户端与主机的协议版本不一致，请更新 Zeta", true
		case head.Type == "zeta_hello" && head.Protocol == Protocol:
			var methods []string
			_ = json.Unmarshal(head.Compress, &methods)
			wantZstd := !s.opts.DisableCompress && slices.Contains(methods, "zstd")
			*connected = true
			s.drainKick()
			log.Printf("host info: serve[%s] connected hostname=%q zstd=%v", s.tag(), head.Hostname, wantZstd)
			// 排在能 Call 之前：这条连接上的第一条消息就记在这台设备名下、按这个语言出字
			s.write(p, "core.client", s.introduction(wantZstd), nil)
			for _, method := range s.opts.Subscriptions {
				s.send(p, method)
			}
			sshlink.Go("hostlink.Serve.pings", func() { s.pings(p, done) })
			s.connect(p)
			s.notifyHello(head.Hello)
			s.notifyProblem("")
		default:
			return clip("zeta-helper serve 的协议对不上："+string(line), 300), false
		}
	}
}

// answer 把应答交给等着它的 Call：ok 时是 result，否则是 refusal（原因空着时补上默认的一句）。不是 Call 发的（订阅、ping）返回 false。
func (s *Serve) answer(rawID json.RawMessage, ok bool, result json.RawMessage, refusal *ReplyError) bool {
	id, err := strconv.ParseInt(string(rawID), 10, 64)
	if err != nil {
		return false
	}
	s.mu.Lock()
	ch, waiting := s.pending[id]
	delete(s.pending, id)
	s.mu.Unlock()
	if !waiting {
		return false
	}
	if !ok {
		refusal.Message = orDefault(refusal.Message, "zeta-helper serve 拒绝了请求")
		ch <- reply{err: refusal}
		return true
	}
	if string(result) == "null" {
		result = nil
	}
	ch <- reply{result: result}
	return true
}

func (s *Serve) send(p *sshlink.Process, method string) { s.write(p, method, nil, nil) }

func (s *Serve) introduction(wantZstd bool) map[string]any {
	m := map[string]any{"device": s.opts.Device, "protocol": Protocol}
	if s.opts.Lang != nil {
		m["lang"] = s.opts.Lang()
	}
	if wantZstd {
		m["compress"] = "zstd"
	}
	return m
}

// Introduce 再报一次 core.client（界面换了语言时）：连着时马上发，没连着时等下次连上照常报。
func (s *Serve) Introduce() {
	s.mu.Lock()
	p := s.conn
	s.mu.Unlock()
	if p != nil {
		s.write(p, "core.client", s.introduction(false), nil)
	}
}

func (s *Serve) write(p *sshlink.Process, method string, params map[string]any, ch chan reply) int64 {
	s.writing.Lock()
	defer s.writing.Unlock()
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	if ch != nil {
		if s.conn != p {
			s.mu.Unlock()
			ch <- reply{err: errDropped}
			return id
		}
		s.pending[id] = ch
	}
	s.mu.Unlock()
	msg := make(map[string]any, len(params)+2)
	maps.Copy(msg, params)
	msg["id"], msg["method"] = id, method
	line, err := json.Marshal(msg)
	if err != nil {
		s.answer(json.RawMessage(strconv.FormatInt(id, 10)), false, nil, &ReplyError{Message: "请求写不成 JSON：" + err.Error()})
		return id
	}
	_, _ = p.Stdin.Write(append(line, '\n'))
	return id
}

func (s *Serve) pings(p *sshlink.Process, done <-chan struct{}) {
	tick := time.NewTicker(s.opts.Ping)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-s.stop:
			return
		case <-tick.C:
			s.send(p, "ping")
		}
	}
}

// ensureProgram 确认 shell 那台上装好了 program（没装就装上，见 Program.Ensure），ctx 取消时中止。装不上时的错误是给人看的原因。
func ensureProgram(ctx context.Context, shell Shell, program *Program) error {
	r, err := program.EnsureContext(ctx, shell)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("连不上 " + shell.DisplayName() + "：" + err.Error())
	}
	if problem := shell.LinkProblem(r); problem != "" {
		return errors.New(problem)
	}
	if r.TimedOut {
		return errors.New(orDefault(tail(r.Stderr, 300), program.Name+" 检查超时"))
	}
	if r.Code != 0 {
		return errors.New(orDefault(tail(r.Stderr, 300), program.Name+" 没装上"))
	}
	return nil
}

// OpenServe 在 shell 那台上起 serve：没装 zeta-helper 就先装上；ctx 取消时立即中断在途拨号、安装与进程启动。
// 装不上时的错误是给人看的原因。
func OpenServe(ctx context.Context, shell Shell, program *Program) (*sshlink.Process, error) {
	if err := ensureProgram(ctx, shell, program); err != nil {
		return nil, err
	}
	p, err := shell.StartPlain(ctx, program.Command(shell.Name, "serve"))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("连不上 " + shell.DisplayName() + "：" + err.Error())
	}
	return p, nil
}

type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ReplyCode 是 serve 答出错时带的 code：err 的链上有带 Code() string 的错误（Call 返回的 *ReplyError 就是）时 ok 为真，
// code 是它的 code（没带时为空）；ok 为假时 err 不是 serve 答的出错（连不上、断了、超时）。
func ReplyCode(err error) (code string, ok bool) {
	var reply interface{ Code() string }
	if errors.As(err, &reply) {
		return reply.Code(), true
	}
	return "", false
}
