package occupancy

import (
	"cmp"
	"context"
	"encoding/json"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	tailscaleTimeout = 2 * time.Second
	tailscaleFresh   = time.Minute
)

// Device 描述占用会话或发起请求的客户端所在设备。
// Local 为真表示本机（无 SSH 或回环地址）；否则 Name 为解析出的机器名或来源地址，全零值表示未知。
type Device struct {
	Name  string `json:"name,omitempty"`
	Local bool   `json:"local,omitempty"`
}

// TailscaleResolver 缓存 tailscale status --json 的地址到机器名映射，避免轮询占用时频繁起子进程。
type TailscaleResolver struct {
	fetch func(context.Context) ([]byte, error)
	now   func() time.Time
	fresh time.Duration

	mu    sync.Mutex
	at    time.Time
	names map[string]string
}

// DefaultTailscale 是包内共享的 Tailscale 名称解析器。
var DefaultTailscale = NewTailscaleResolver(nil)

// NewTailscaleResolver 创建一个 Tailscale 名称解析器；fetch 为 nil 时调用系统 tailscale status --json。
func NewTailscaleResolver(fetch func(context.Context) ([]byte, error)) *TailscaleResolver {
	if fetch == nil {
		fetch = func(ctx context.Context) ([]byte, error) {
			return exec.CommandContext(ctx, "tailscale", "status", "--json").Output()
		}
	}
	return &TailscaleResolver{
		fetch: fetch,
		now:   time.Now,
		fresh: tailscaleFresh,
	}
}

// Reset 清空已缓存的节点地址表。
func (r *TailscaleResolver) Reset() {
	r.mu.Lock()
	r.names = nil
	r.mu.Unlock()
}

// Name 返回 tailnet 中地址 ip 对应的机器名；未安装 tailscale 或找不到时返回空串。
func (r *TailscaleResolver) Name(ip string) string {
	if r == nil || ip == "" {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.names == nil || r.now().Sub(r.at) >= r.fresh {
		r.names, r.at = r.readNames(), r.now()
	}
	return r.names[ip]
}

type tailscaleNode struct {
	HostName     string
	TailscaleIPs []string
}

func (r *TailscaleResolver) readNames() map[string]string {
	names := map[string]string{}
	ctx, cancel := context.WithTimeout(context.Background(), tailscaleTimeout)
	defer cancel()
	out, err := r.fetch(ctx)
	if err != nil {
		return names
	}
	var status struct {
		Self *tailscaleNode
		Peer map[string]*tailscaleNode
	}
	if json.Unmarshal(out, &status) != nil {
		return names
	}
	recordTailscaleNode(names, status.Self)
	for _, p := range status.Peer {
		recordTailscaleNode(names, p)
	}
	return names
}

func recordTailscaleNode(names map[string]string, n *tailscaleNode) {
	if n == nil || n.HostName == "" {
		return
	}
	for _, ip := range n.TailscaleIPs {
		names[ip] = n.HostName
	}
}

// PlaceOf 根据 SSH_CONNECTION 与客户端上报设备名确定所在设备。
func (r *TailscaleResolver) PlaceOf(sshConnection, reported string) Device {
	ip, _, _ := strings.Cut(strings.TrimSpace(sshConnection), " ")
	if ip == "" {
		return Device{Local: true}
	}
	if addr := net.ParseIP(ip); addr != nil && addr.IsLoopback() {
		return Device{Local: true}
	}
	return Device{Name: cmp.Or(r.Name(ip), reported, ip)}
}

// IntroducedDevice 根据客户端握手信息确定所在设备；未握手（ok 为假）时返回未知。
func (r *TailscaleResolver) IntroducedDevice(device, ssh string, ok bool) Device {
	if !ok {
		return Device{}
	}
	return r.PlaceOf(ssh, device)
}

// PlaceOf 使用默认 Tailscale 解析器确定所在设备。
func PlaceOf(sshConnection, reported string) Device {
	return DefaultTailscale.PlaceOf(sshConnection, reported)
}

// IntroducedDevice 使用默认 Tailscale 解析器确定已握手客户端的所在设备。
func IntroducedDevice(device, ssh string, ok bool) Device {
	return DefaultTailscale.IntroducedDevice(device, ssh, ok)
}
