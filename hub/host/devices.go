package host

import (
	"context"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/egoist/mygo/i18n"
)

type hostEndpoint struct {
	target  string
	key     string
	hostKey string
}

func endpointOf(h sshlink.Host) hostEndpoint {
	return hostEndpoint{target: h.Target, key: h.Key, hostKey: h.HostKey}
}

func (d *Devices) hasConnected(h sshlink.Host) bool {
	if h.ID == "" {
		return false
	}
	d.mu.Lock()
	ep, ok := d.everConnected[h.ID]
	d.mu.Unlock()
	if !ok {
		return false
	}
	cur := endpointOf(h)
	if ep == cur {
		return true
	}
	return ep.key == "" && cur.key != "" &&
		ep.target == cur.target && ep.hostKey == cur.hostKey
}

func (d *Devices) markConnected(h sshlink.Host) {
	if h.ID == "" {
		return
	}
	d.mu.Lock()
	if d.everConnected == nil {
		d.everConnected = map[string]hostEndpoint{}
	}
	d.everConnected[h.ID] = endpointOf(h)
	d.mu.Unlock()
}

func (d *Devices) startServe(h sshlink.Host, retryInitial, trackConnected bool, opts hostlink.ServeOptions) *hostlink.Serve {
	opts.RetryInitial = retryInitial
	opts.Open = func(ctx context.Context) (*sshlink.Process, error) {
		return hostlink.OpenServe(ctx, d.shell(h), d.Helper)
	}
	opts.Lang = i18n.Locale
	hello := opts.Hello
	if trackConnected {
		opts.Hello = func(greet hostlink.Hello) {
			d.markConnected(h)
			if hello != nil {
				hello(greet)
			}
		}
	}
	return hostlink.StartServe(opts)
}

// Devices 是中枢碰设备的真实现：直连 SSH 探测、会话列表订阅、对话与大块连接、文件传输。
type Devices struct {
	Links  *sshlink.Links
	Helper *hostlink.Program
	// Device 是这台设备的名字，对话连接连上时报给核心（core.client），空是不报（见 ThisDevice）。
	Device string

	mu            sync.Mutex
	tz            string
	everConnected map[string]hostEndpoint
}

// NewDevices 用认证 auth 和已加载的 zeta-helper 建 Devices，SSH 连接闲一分钟断开。Device 由调用方填。
func NewDevices(auth sshlink.Resolver, helper *hostlink.Program) *Devices {
	return NewDevicesWithLinks(sshlink.NewLinks(auth, time.Minute), helper)
}

// NewDevicesWithLinks 用已建好的 SSH 连接池 links 和已加载的 zeta-helper 建 Devices，复用调用方配置的拨号器与回调；Device 由调用方填。
func NewDevicesWithLinks(links *sshlink.Links, helper *hostlink.Program) *Devices {
	return &Devices{Links: links, Helper: helper}
}

// SetTimeZone 设置设备连接使用的 IANA 时区（如 "Asia/Shanghai"）；空串回退系统默认时区。
func (d *Devices) SetTimeZone(tz string) {
	tz = strings.TrimSpace(tz)
	d.mu.Lock()
	d.tz = tz
	d.mu.Unlock()
}

func (d *Devices) timeZone() string {
	d.mu.Lock()
	tz := d.tz
	d.mu.Unlock()
	if tz != "" {
		return tz
	}
	return hostlink.LocalTimeZone()
}

func (d *Devices) shell(h sshlink.Host) hostlink.Shell {
	return hostlink.NewDirectShell(d.Links, h, LinuxName, d.timeZone())
}

// FetchHostKey 执行两步 TOFU 第一步：仅握手取远端主机公钥与 SHA-256 指纹，不进入私钥认证。阻塞。
func (d *Devices) FetchHostKey(ctx context.Context, target string) (sshlink.HostKeyInfo, error) {
	return d.Links.FetchHostKey(ctx, target)
}

// ProbeVerified 执行两步 TOFU 第二步：仅在远端主机公钥严格匹配 expected 时完成认证和远端探测。阻塞。
func (d *Devices) ProbeVerified(ctx context.Context, target, expected, key string) (Found, error) {
	return ProbeVerifiedWithTZ(ctx, d.Links, target, expected, key, d.timeZone())
}

// SessionWatch 是会话列表订阅的回调，都在后台 goroutine 上调用：Update 是推来的列表，Activity 是核心报的各会话忙闲
// （conv.activity，每次整份），ReadState 是主机权威的已读水位推送（readstate.update），Hello 是每次连上时 serve 的招呼，
// Problem 是连上（空）、断开或连不上（原因）。
type SessionWatch struct {
	Hello     func(hostlink.Hello)
	Update    func(hostlink.SessionsUpdate)
	Activity  func(map[string]hostlink.Activity)
	ReadState func(hostlink.ReadStateUpdate)
	Settings  func(sessionproto.CoreSettings)
	Problem   func(string)
}

// WatchSessions 订阅设备 h 的会话列表、各会话的忙闲、已读水位与主机核心设置（同一条连接，同 Kotlin 版的 SessionList）。
func (d *Devices) WatchSessions(h sshlink.Host, w SessionWatch) io.Closer {
	return d.startServe(h, d.hasConnected(h), true, hostlink.ServeOptions{
		Name:          "sessions:" + h.ID,
		Subscriptions: []string{"sessions.watch", "conv.activity", "readstate.watch", "system.settings_watch"},
		Hello:         w.Hello,
		Message: func(kind string, line []byte) {
			switch kind {
			case "zeta_sessions":
				u, err := parseNormalizedSessions(line, h.ID)
				if err != nil {
					log.Printf("host: 会话列表的推送解不开：%v", err)
					return
				}
				w.Update(u)
			case "conv.activity":
				a, err := hostlink.ParseActivity(line)
				if err != nil {
					log.Printf("host: 会话忙闲的推送解不开：%v", err)
					return
				}
				w.Activity(a)
			case "readstate.update":
				u, err := hostlink.ParseReadState(line)
				if err != nil {
					log.Printf("host: 会话已读水位的推送解不开：%v", err)
					return
				}
				if w.ReadState != nil {
					w.ReadState(u)
				}
			case "system.settings":
				s, err := sessionproto.ParseCoreSettings(line)
				if err != nil {
					log.Printf("host: 核心设置的推送解不开：%v", err)
					return
				}
				if w.Settings != nil {
					w.Settings(s)
				}
			}
		},
		Problem: w.Problem,
	})
}

func parseNormalizedSessions(line []byte, backend string) (hostlink.SessionsUpdate, error) {
	u, err := hostlink.ParseSessions(line, backend)
	if err != nil {
		return u, err
	}
	valid := u.Upsert[:0]
	for _, s := range u.Upsert {
		h, err := sessionproto.ParseHarness(s.Harness)
		if err != nil {
			continue
		}
		s.Harness = h
		valid = append(valid, s)
	}
	u.Upsert = valid
	return u, nil
}

// Retain 只留下 ids 这几台的直连 SSH 连接。
func (d *Devices) Retain(ids []string) {
	if d.Links != nil {
		d.Links.Retain(ids)
	}
}

// DropAll 断开所有直连 SSH 并唤醒重连退避中的 Serve 连接。
func (d *Devices) DropAll() {
	if d.Links != nil {
		d.Links.DropAll()
	}
	hostlink.KickRemote()
}

// DropIdle 静默清理无活跃租约的远程主机底层连接（绝不唤醒退避中的 Serve）。
func (d *Devices) DropIdle(idleHostIDs ...string) {
	if d.Links != nil {
		d.Links.DropIdle(idleHostIDs...)
	}
}
