// Package androidbridge 实现 Android 端通过子进程 stdio JSON-line 管道驱动 hub/mobile 核心的协议层。
//
// 启动后首行输出 {"type":"hello","protocol":1,"pid":<pid>}，随后逐行读取 Android 发来的 JSON 请求
// （init、call、drop_all、drop_key、parse_key、parse_ssh_config、probe_candidates、answer、shutdown），
// 并主动推送状态变更通知（changed）、结构化对话与手机工具事件（event）
// 及反向回调请求（call: public_key/sign/resolve/list_keys/imported_key）。
package androidbridge

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/assets"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/mobile"
	"github.com/dzshzx/Zeta/hub/runlog"
	"github.com/egoist/mygo/i18n"
	"golang.org/x/crypto/ssh"
)

// Protocol 是管道协议版本号，首行 hello 携带。
const Protocol = 1

// callWait 是等待 Android 回应一次反向回调（public_key、sign、resolve、list_keys、imported_key）的最大时长。
const callWait = 30 * time.Second

// DevicesFactory 允许测试注入自定义的 hub.Devices（离线测试不连真 SSH）。
type DevicesFactory func(
	auth sshlink.Resolver,
	dial func(context.Context, string) (net.Conn, error),
	onKeyMatched func(hostID, keyID string),
) (hub.Devices, *sshlink.Links, error)

// Options 是 Run 的可选配置。
type Options struct {
	// Idle 是直连 SSH 连接最后一个通道关闭后的闲置断开时长；0 时默认 1 分钟。
	Idle time.Duration
	// NewDevices 可选的自定义设备层工厂；为 nil 时使用真实的 host.NewDevices。
	NewDevices DevicesFactory
}

// Run 从 in 读取 JSON-line 请求、向 out 写入应答与主动推送，直到收到 shutdown 或 in 结束。
func Run(in io.Reader, out io.Writer, opts Options) (err error) {
	defer func() {
		if r := recover(); r != nil {
			sshlink.LogPanic("androidbridge.Run", r)
			err = fmt.Errorf("androidbridge panic: %v", r)
		}
	}()
	if opts.Idle == 0 {
		opts.Idle = time.Minute
	}
	s := &server{
		out:      out,
		opts:     opts,
		calls:    map[int64]chan answer{},
		imported: map[string]ssh.Signer{},
	}
	s.links = s.newLinks()
	defer s.cleanup()

	if err := s.send(helloMsg{Type: "hello", Protocol: Protocol, PID: os.Getpid()}); err != nil {
		return err
	}

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		if s.stopping.Load() {
			break
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var r request
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}
		s.handle(r)
		if s.stopping.Load() {
			break
		}
	}
	return scanner.Err()
}

type request struct {
	Method string          `json:"method"`
	ID     int64           `json:"id,omitempty"`
	Call   string          `json:"call,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`

	// drop_key / parse_key / parse_ssh_config / probe_candidates / set_lang
	Key              string          `json:"key,omitempty"`
	Lang             string          `json:"lang,omitempty"`
	KeyText          string          `json:"key_text,omitempty"`
	Passphrase       string          `json:"passphrase,omitempty"`
	Data             []byte          `json:"data,omitempty"`
	Target           string          `json:"target,omitempty"`
	Command          string          `json:"command,omitempty"`
	Name             string          `json:"name,omitempty"`
	TZ               string          `json:"tz,omitempty"`
	TimeoutMS        int64           `json:"timeout_ms,omitempty"`
	SSHGOutput       string          `json:"ssh_g_output,omitempty"`
	Home             string          `json:"home,omitempty"`
	LocalUser        string          `json:"local_user,omitempty"`
	KnownHostsOutput string          `json:"known_hosts_output,omitempty"`
	TrustedHostKeys  []string        `json:"trusted_host_keys,omitempty"`
	AcceptHostKey    string          `json:"accept_host_key,omitempty"`
	Candidates       []candidateSpec `json:"candidates,omitempty"`
	IncludeStore     bool            `json:"include_store,omitempty"`

	// answer（Android 对反向 call 的应答）
	Addrs []string `json:"addrs,omitempty"`
	Keys  []string `json:"keys,omitempty"`
	Error string   `json:"error,omitempty"`
}

type initParams struct {
	Dir           string                  `json:"dir"`
	Device        string                  `json:"device"`
	Lang          string                  `json:"lang"`
	AssetsDir     string                  `json:"assets_dir"`
	AssetFiles    map[string]string       `json:"asset_files"`
	LocalEnv      *mobile.LocalEnvParams  `json:"local_env"`
	SharedFolders []hostlink.SharedFolder `json:"shared_folders"`
	TimeZone      string                  `json:"timezone"`
	TrackRunning  *bool                   `json:"track_running"`
	Phone         bool                    `json:"phone"`
	MCPConfig     json.RawMessage         `json:"mcp_config"`
	// Away：起来时界面就不在眼前（应用在后台被拉起），先不订阅会话列表，见 hub.SetAway。
	Away bool `json:"away"`
}

type (
	helloMsg struct {
		Type     string `json:"type"`
		Protocol int    `json:"protocol"`
		PID      int    `json:"pid"`
	}
	replyMsg struct {
		Type   string          `json:"type"`
		ID     int64           `json:"id"`
		Result json.RawMessage `json:"result,omitempty"`
		Error  string          `json:"error,omitempty"`
	}
	initResult struct {
		OK  bool   `json:"ok"`
		Seq uint64 `json:"seq"`
	}
	changedMsg struct {
		Type string `json:"type"`
		Seq  uint64 `json:"seq"`
	}
	eventMsg struct {
		Type  string       `json:"type"`
		Seq   uint64       `json:"seq"`
		Event mobile.Event `json:"event"`
	}
	matchedKeyEvent struct {
		hostID string
		keyID  string
	}
)

type server struct {
	opts     Options
	stopping atomic.Bool

	writing sync.Mutex
	out     io.Writer

	mu             sync.Mutex
	core           *mobile.Core
	links          *sshlink.Links
	calls          map[int64]chan answer
	nextID         int64
	key            *appSigner
	imported       map[string]ssh.Signer
	pendingMatched []matchedKeyEvent
	wg             sync.WaitGroup
}

func (s *server) newLinks() *sshlink.Links {
	links := sshlink.NewLinks(appAuth{s}, s.opts.Idle)
	links.SetDial(s.dial)
	links.SetOnKeyMatched(s.onKeyMatched)
	return links
}

func (s *server) onKeyMatched(hostID, keyID string) {
	if hostID == "" || keyID == "" {
		return
	}
	s.mu.Lock()
	c := s.core
	if c == nil {
		s.pendingMatched = append(s.pendingMatched, matchedKeyEvent{hostID: hostID, keyID: keyID})
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	postMatchedKey(c, hostID, keyID)
}

func postMatchedKey(c *mobile.Core, hostID, keyID string) {
	c.Post(func() {
		if err := c.Hub().SetHostMatchedKey(hostID, keyID); err != nil {
			log.Printf("androidbridge: save matched key for %s: %v", hostID, err)
		}
	})
}

func (s *server) spawn(where string, fn func()) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		sshlink.RunSafe(where, fn)
	}()
}

func (s *server) send(v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	_, err := s.out.Write(b.Bytes())
	return err
}

func (s *server) sendReply(id int64, result any, err error) {
	msg := replyMsg{Type: "reply", ID: id}
	if err == nil && result != nil {
		raw, ok := result.(json.RawMessage)
		if !ok {
			raw, err = json.Marshal(result)
		}
		msg.Result = raw
	}
	if err != nil {
		msg.Result, msg.Error = nil, err.Error()
	}
	_ = s.send(msg)
}

func (s *server) handle(r request) {
	rt, ok := routes[r.Method]
	if !ok {
		if r.ID != 0 {
			s.sendReply(r.ID, nil, fmt.Errorf("unknown method: %s", r.Method))
		}
		return
	}
	if rt.async {
		s.spawn("androidbridge."+r.Method, func() { rt.run(s, r) })
		return
	}
	sshlink.RunSafe("androidbridge."+r.Method, func() { rt.run(s, r) })
}

func (s *server) currentCore() *mobile.Core {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.core
}

func (s *server) currentLinks() *sshlink.Links {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.links
}

func (s *server) handleInit(r request) {
	var p initParams
	if len(r.Params) > 0 {
		if err := json.Unmarshal(r.Params, &p); err != nil {
			s.sendReply(r.ID, nil, fmt.Errorf("invalid init params: %w", err))
			return
		}
	}
	if c := s.currentCore(); c != nil {
		s.sendReply(r.ID, initResult{OK: true, Seq: c.Seq()}, nil)
		return
	}

	lang := cmp.Or(p.Lang, "zh-Hans")
	i18n.SetLocaleFunc(func() string { return lang })
	if p.AssetsDir != "" {
		assets.SetExternalDir(p.AssetsDir)
	}
	for name, filePath := range p.AssetFiles {
		assets.SetFile(name, filePath)
	}

	var coreRef atomic.Pointer[mobile.Core]
	var initLoc *time.Location
	if tz := strings.TrimSpace(p.TimeZone); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			initLoc = loc
		}
	}
	nowInLoc := func() time.Time {
		if cur := coreRef.Load(); cur != nil {
			return cur.Now()
		}
		if initLoc != nil {
			return time.Now().In(initLoc)
		}
		return time.Now()
	}

	var rl *runlog.Log
	if p.Dir != "" {
		rl = runlog.Open(filepath.Join(p.Dir, "diag"), nowInLoc)
		log.SetFlags(0)
		log.SetOutput(rl)
	}

	dev, links, err := s.buildDevices(p.Device)
	if err != nil {
		s.sendReply(r.ID, nil, err)
		return
	}
	if p.TimeZone != "" {
		dev.SetTimeZone(p.TimeZone)
	}
	if len(p.SharedFolders) > 0 {
		dev.SetLocalSharedFolders(p.SharedFolders)
	}

	trackRunning := true
	if p.TrackRunning != nil {
		trackRunning = *p.TrackRunning
	}

	c, err := mobile.Start(mobile.Config{
		Dir:          p.Dir,
		Device:       p.Device,
		Log:          rl,
		TimeZone:     p.TimeZone,
		Devices:      dev,
		HasKey:       s.hasImportedKey,
		DropKey:      s.dropKey,
		TrackRunning: trackRunning,
		Away:         p.Away,
		// Android 的输入框自己管字，草稿经 drafts.* 交来
		UIDrafts: true,
		Changed: func() {
			if cur := coreRef.Load(); cur != nil {
				_ = s.send(changedMsg{Type: "changed", Seq: cur.Seq()})
			}
		},
		Event: func(ev mobile.Event) {
			_ = s.send(eventMsg{Type: "event", Seq: ev.Seq, Event: ev})
		},
	})
	if err != nil {
		s.sendReply(r.ID, nil, err)
		return
	}
	coreRef.Store(c)

	s.mu.Lock()
	s.core = c
	if links != nil {
		s.links = links
	}
	pending := s.pendingMatched
	s.pendingMatched = nil
	s.mu.Unlock()
	for _, ev := range pending {
		postMatchedKey(c, ev.hostID, ev.keyID)
	}

	if p.LocalEnv != nil && p.LocalEnv.Rootfs != "" {
		cfg := p.LocalEnv.ToDebianConfig()
		c.Do(func() { c.Hub().SetLocal(cfg) })
	}
	if p.Phone || len(bytes.TrimSpace(p.MCPConfig)) > 0 {
		opts := chat.OpenOptions{Phone: p.Phone, MCPConfig: p.MCPConfig}
		c.Do(func() { c.Hub().SetPhoneConfig(opts) })
	}

	s.sendReply(r.ID, initResult{OK: true, Seq: c.Seq()}, nil)
}

func (s *server) buildDevices(deviceName string) (hub.Devices, *sshlink.Links, error) {
	if s.opts.NewDevices != nil {
		return s.opts.NewDevices(appAuth{s}, s.dial, s.onKeyMatched)
	}
	set, err := host.NewDevices(appAuth{s})
	if err != nil {
		return nil, nil, err
	}
	set.Device = deviceName
	// 复用 Run 启动时已挂好 dial 与 onKeyMatched 的 Links（避免 DropKey/ProbeCandidates 指向旧实例）
	set.Links.DropAll()
	set.Links = s.currentLinks()
	return set, set.Links, nil
}

func (s *server) handleCall(r request) {
	c := s.currentCore()
	if c == nil {
		s.sendReply(r.ID, nil, errors.New("core not initialized"))
		return
	}
	method := cmp.Or(r.Call, r.Name)
	if method == "" {
		s.sendReply(r.ID, nil, errors.New("missing call method"))
		return
	}
	c.CallWith(method, r.Params, func(out []byte) {
		var errReply mobile.ErrorReply
		if json.Unmarshal(out, &errReply) == nil && errReply.Error != "" {
			s.sendReply(r.ID, nil, errors.New(errReply.Error))
			return
		}
		s.sendReply(r.ID, json.RawMessage(out), nil)
	})
}

func (s *server) handleDropAll(r request) {
	start := time.Now()
	log.Printf("host: drop_all requested")
	if c := s.currentCore(); c != nil {
		c.DropAll()
	}
	if links := s.currentLinks(); links != nil {
		links.DropAll()
	}
	hostlink.KickAll()
	log.Printf("host: drop_all completed elapsed=%v", time.Since(start).Round(time.Millisecond))
	s.sendReply(r.ID, mobile.OKReply{OK: true}, nil)
}

func (s *server) handleSetLang(r request) {
	lang := cmp.Or(r.Lang, "zh-Hans")
	i18n.SetLocaleFunc(func() string { return lang })
	hostlink.IntroduceAll()
	s.sendReply(r.ID, mobile.OKReply{OK: true}, nil)
}

func (s *server) handleShutdown(r request) {
	s.stopping.Store(true)
	s.cleanup()
	if r.ID != 0 {
		s.sendReply(r.ID, mobile.OKReply{OK: true}, nil)
	}
}

func (s *server) cleanup() {
	s.failCalls()
	s.mu.Lock()
	c := s.core
	s.core = nil
	s.pendingMatched = nil
	links := s.links
	s.mu.Unlock()
	if c != nil {
		c.Close()
	}
	if links != nil {
		links.DropAll()
	}
	s.wg.Wait()
}
