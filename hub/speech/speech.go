// Package speech 把手机录的音实时转成文字：百炼的流式识别（WebSocket）、OpenAI 兼容和 DeepSeek 的整段转写（HTTP）三条路。
// 录音、权限、音频焦点和凭据存放在 app 那边；这里管协议、地址核对、时长与静音上限。凭据只在内存里经过，不写日志、不落盘。
package speech

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/hub/locales"
)

// 识别服务的种类。
const (
	ProviderDashScope = "dashscope"
	ProviderOpenAI    = "openai"
	ProviderDeepSeek  = "deepseek"
)

// 录音一律是 16 kHz 单声道 16 位小端 PCM。
const (
	SampleRate     = 16000
	bytesPerSecond = SampleRate * 2
)

// 一场识别的上限，都按收到的音频算，不看墙上时钟。
const (
	// MaxDuration 是一场最多录多久，到了就自己收尾，已说的照样交出去。
	MaxDuration = 3 * time.Minute
	// MaxSilence 是一直没有人声多久就停。
	MaxSilence = 12 * time.Second
	// idleTimeout：录音那头这么久没送来声音也没说结束，当它已经没了，断开连接。
	idleTimeout   = 5 * time.Second
	dialTimeout   = 8 * time.Second
	finishTimeout = 20 * time.Second
	dialAttempts  = 2
	silenceLevel  = 0.18
)

// 提前停下的原因（Status.Stop）。
const (
	StopEnd     = "end" // 说完了，停顿够 EndSilenceMS
	StopSilence = "silence"
	StopLimit   = "limit"
)

// Config 是用哪个识别服务。
type Config struct {
	Provider string `json:"provider"`
	// URL 为空时用这种服务的默认地址。
	URL   string `json:"url"`
	Key   string `json:"key"`
	Model string `json:"model"`
	// Vocabulary 是百炼的热词列表编号，Prompt 是给 OpenAI 兼容接口的提示词（用户自己填的术语）。
	Vocabulary string `json:"vocabulary"`
	Prompt     string `json:"prompt"`
	// AllowPlain 允许不加密的地址，只对回环和私网有效。
	AllowPlain bool `json:"allow_plain"`
	// MaxSeconds 是这一场最多录多少秒（当天额度剩下的），0 表示只受 MaxDuration 限制。
	MaxSeconds int `json:"max_seconds"`
	// EndSilenceMS：说过话以后静音这么久就当说完了，0 表示只由用户结束。
	EndSilenceMS int `json:"end_silence_ms"`
}

// Status 是到现在为止的进展。
type Status struct {
	Text string `json:"text"`
	// Level 是刚送来这段声音的大小，0 到 1。
	Level float64 `json:"level"`
	// Stop 不为空时别再录了，该 Finish 了。
	Stop string `json:"stop,omitempty"`
}

// Session 是一场识别。方法可以在任意 goroutine 上调用，Push 要按录音的先后。
type Session struct {
	cancel context.CancelFunc
	done   chan struct{}
	// wake 在来了新的声音或说完了时有信号。
	wake chan struct{}

	// limit 是这一场最多收多少字节声音。
	limit int
	// endQuiet 是说完后静音多少字节算结束，0 不看。
	endQuiet int

	mu       sync.Mutex
	queue    []byte
	received int
	quiet    int
	spoke    bool
	finished bool
	closed   bool
	text     transcript
	err      error
	idle     *time.Timer
}

// Start 开始一场识别，马上返回：连接在后台建，这期间送来的声音先攒着。只在配置有错时返回错误，连不上等错误由 Push、Finish 给。
func Start(cfg Config) (*Session, error) {
	run, err := prepare(&cfg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	limit := audioBytes(providerMaxDuration(cfg.Provider))
	if cfg.MaxSeconds > 0 {
		limit = min(limit, cfg.MaxSeconds*bytesPerSecond)
	}
	s := &Session{cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1), limit: limit, endQuiet: cfg.EndSilenceMS * bytesPerSecond / 1000}
	s.idle = time.AfterFunc(idleTimeout, s.Close)
	go func() {
		defer close(s.done)
		err := run(ctx, s, cfg)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil && s.err == nil {
			s.err = err
		}
		s.queue = nil
	}()
	return s, nil
}

// Check 核对配置能不能用，不连网。
func Check(cfg Config) error {
	_, err := prepare(&cfg)
	return err
}

func prepare(cfg *Config) (func(context.Context, *Session, Config) error, error) {
	cfg.Key = strings.TrimSpace(cfg.Key)
	cfg.URL = strings.TrimSpace(cfg.URL)
	cfg.Model = strings.TrimSpace(cfg.Model)
	if strings.ContainsFunc(cfg.Key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, locales.Err(locales.SpeechBadKey)
	}
	switch cfg.Provider {
	case ProviderDashScope:
		if cfg.Key == "" {
			return nil, locales.Err(locales.SpeechNoKey)
		}
		if cfg.URL == "" {
			cfg.URL = DefaultDashScopeURL
		}
		if cfg.Model == "" {
			cfg.Model = DefaultDashScopeModel
		}
		return runDashScope, CheckURL(cfg.URL, "ws", cfg.AllowPlain)
	case ProviderOpenAI:
		if cfg.Model == "" {
			cfg.Model = DefaultOpenAIModel
		}
		// 私网里自己架的服务可以没有密钥
		return runOpenAI, CheckURL(cfg.URL, "http", cfg.AllowPlain)
	case ProviderDeepSeek:
		if cfg.Key == "" {
			return nil, locales.Err(locales.SpeechNoKey)
		}
		if cfg.URL == "" {
			cfg.URL = DefaultDeepSeekURL
		}
		return runDeepSeek, CheckURL(cfg.URL, "http", cfg.AllowPlain)
	}
	return nil, locales.Err(locales.SpeechBadProvider)
}

func providerMaxDuration(provider string) time.Duration {
	if provider == ProviderDeepSeek {
		return DeepSeekMaxDuration
	}
	return MaxDuration
}

// CheckURL 核对识别服务的地址：只收加密的（scheme 加 s）；allowPlain 时回环和私网可以不加密。
func CheckURL(raw, scheme string, allowPlain bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return locales.Err(locales.SpeechBadURL)
	}
	switch u.Scheme {
	case scheme + "s":
		return nil
	case scheme:
		if !PrivateHost(u.Hostname()) {
			return locales.Err(locales.SpeechPlainPublic)
		}
		if !allowPlain {
			return locales.Err(locales.SpeechPlainPrivate)
		}
		return nil
	}
	return locales.Err(locales.SpeechBadURL)
}

// PrivateHost 报告主机是不是回环或私网的地址。只认写成 IP 的和 localhost：域名会解析到哪里事先说不准。
func PrivateHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || sharedRange.Contains(ip)
}

// Tailscale 一类组网用的共享地址段。
var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// Push 送来刚录的一段声音，返回到现在为止的进展。已经出错时返回那个错误。
func (s *Session) Push(pcm []byte) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Status{}, s.err
	}
	if s.closed || s.finished {
		return Status{}, locales.Err(locales.SpeechClosed)
	}
	s.idle.Reset(idleTimeout)
	pcm = pcm[:len(pcm)&^1]
	level := loudness(pcm)
	if level >= silenceLevel {
		s.quiet, s.spoke = 0, true
	} else {
		s.quiet += len(pcm)
	}
	if room := s.limit - s.received; len(pcm) > room {
		pcm = pcm[:max(room, 0)]
	}
	s.received += len(pcm)
	s.queue = append(s.queue, pcm...)
	s.signal()
	st := Status{Text: s.text.String(), Level: level}
	switch {
	case s.received >= s.limit:
		st.Stop = StopLimit
	case s.spoke && s.endQuiet > 0 && s.quiet >= s.endQuiet:
		st.Stop = StopEnd
	case s.quiet >= audioBytes(MaxSilence):
		st.Stop = StopSilence
	}
	return st, nil
}

// Finish 说完了：等最后的文字。已经识别出一部分后才断的，把这部分交出去，不算出错。
func (s *Session) Finish(ctx context.Context) (string, error) {
	s.mu.Lock()
	s.finished = true
	s.idle.Stop()
	s.signal()
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, finishTimeout)
	defer cancel()
	var late error
	select {
	case <-s.done:
	case <-ctx.Done():
		late = locales.Err(locales.SpeechTimeout)
	}
	s.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	if text := s.text.String(); text != "" {
		return text, nil
	}
	if late != nil {
		return "", late
	}
	return "", s.err
}

// Seconds 是这一场送了多少秒声音，记用量用。
func (s *Session) Seconds() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return float64(s.received) / bytesPerSecond
}

// Close 马上断开，没送完的声音不要了。可以重复调用。
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	s.queue = nil
	s.idle.Stop()
	s.mu.Unlock()
	s.cancel()
}

func (s *Session) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// take 取出攒着的声音，没有时等着；last 为真表示说完了、后面不会再有。
func (s *Session) take(ctx context.Context) (pcm []byte, last bool, err error) {
	for {
		s.mu.Lock()
		pcm, last = s.queue, s.finished
		s.queue = nil
		s.mu.Unlock()
		if len(pcm) > 0 || last {
			return pcm, last, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-s.wake:
		}
	}
}

func (s *Session) sentence(text string, end bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if text != "" && text != s.text.current {
		// 服务听出了新的字，就不算静音：小声说话时音量可能一直不过线
		s.quiet, s.spoke = 0, true
	}
	s.text.add(text, end)
}

// transcript 是说完的几句加上正在说的这句。
type transcript struct {
	closed, current string
}

func (t *transcript) add(text string, end bool) {
	t.current = text
	if end {
		t.closed, t.current = joinSpoken(t.closed, text), ""
	}
}

func (t *transcript) String() string { return strings.TrimSpace(joinSpoken(t.closed, t.current)) }

// joinSpoken 把两句连起来：两边都是拉丁字母或数字，或前一句以西文标点收尾时，中间加一个空格。
func joinSpoken(a, b string) string {
	a, b = strings.TrimRight(a, " "), strings.TrimLeft(b, " ")
	if a == "" || b == "" {
		return a + b
	}
	last, first := a[len(a)-1], b[0]
	if last < 0x80 && first < 0x80 && isWordByte(first) && (isWordByte(last) || strings.IndexByte(".,!?;:", last) >= 0) {
		return a + " " + b
	}
	return a + b
}

func isWordByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// loudness 是这段声音的大小：均方根换成分贝，-55 dB 到 -10 dB 对应 0 到 1。
func loudness(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := range n {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
		sum += v * v
	}
	rms := math.Sqrt(sum/float64(n)) / 32768
	if rms == 0 {
		return 0
	}
	return min(max((20*math.Log10(rms)+55)/45, 0), 1)
}

func audioBytes(d time.Duration) int { return int(d.Seconds()) * bytesPerSecond }

// describe 把网络出错换成给人看的一句，不带地址和凭据。
func describe(err error) error {
	var said interface{ UserFacing() }
	if err == nil || errors.As(err, &said) {
		return err
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
		return locales.Err(locales.SpeechTimeout)
	}
	return locales.Err(locales.SpeechNetwork)
}

// refused 是服务答的出错。detail 是服务的原文，去掉可能带着的密钥并截短。
func refused(status int, detail, key string) error {
	switch status {
	case 401, 403:
		return locales.Err(locales.SpeechUnauthorized)
	case 429:
		return locales.Err(locales.SpeechThrottled)
	}
	if key != "" {
		detail = strings.ReplaceAll(detail, key, "…")
	}
	detail = strings.Join(strings.Fields(detail), " ")
	if r := []rune(detail); len(r) > 160 {
		detail = string(r[:160]) + "…"
	}
	return locales.Err(func() string { return locales.SpeechRefused(detail) })
}
