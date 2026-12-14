// Package agybridge 把 Antigravity CLI 的 ACP 协议（agy acp --process-per-session，JSON-RPC 2.0）
// 桥接成 Zeta 托管层（helper/host 的 host-run 与 helper/conv）使用的 stream-json 与 control_request/control_response 协议。
// 桥接在 host-run 进程里运行（RunWithOptions，由 helper/main.go 的 runHostDaemon 接入）。
package agybridge

import (
	"cmp"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 管理类 ACP RPC 的默认超时，防止 agy acp 挂死永久阻塞配置队列或清理流程；
// session/prompt 是一整轮对话执行，不设超时。测试里可改短。
var (
	rpcTimeoutInitialize   = 30 * time.Second
	rpcTimeoutSessionOpen  = 30 * time.Second
	rpcTimeoutSetConfig    = 15 * time.Second
	rpcTimeoutSessionClose = 5 * time.Second
	acpCloseGrace          = 2 * time.Second
	acpKillWait            = 2 * time.Second
)

func defaultRPCTimeout(method string) time.Duration {
	switch method {
	case "initialize":
		return rpcTimeoutInitialize
	case "session/new", "session/resume", "session/fork":
		return rpcTimeoutSessionOpen
	case "session/set_config_option":
		return rpcTimeoutSetConfig
	case "session/close":
		return rpcTimeoutSessionClose
	default:
		return 0
	}
}

func acpClientConfig(onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) bridgekit.ClientConfig {
	return bridgekit.ClientConfig{
		Name:           "agy acp",
		JSONRPC2:       true,
		DefaultTimeout: defaultRPCTimeout,
		CloseGrace:     acpCloseGrace,
		KillWait:       acpKillWait,
		OnNotify:       onNotify,
		OnRequest:      onReq,
	}
}

// acpStartConfig 描述启动 agy acp 子进程及其附属回环反代的选项。
type acpStartConfig struct {
	Bin               string
	Home              string
	Cwd               string
	ExtraDirs         []string
	Agent             string
	Sandbox           bool
	CloudCodeProxy    bool
	CloudCodeEndpoint string
	Stderr            io.Writer
	OnNotify          func(string, json.RawMessage)
	OnRequest         func(json.RawMessage, string, json.RawMessage)
}

func buildACPArgs(cfg acpStartConfig) []string {
	args := []string{"acp", "--process-per-session", "--disable-telemetry"}
	if cfg.CloudCodeEndpoint != "" {
		args = append(args, "--cloud_code_endpoint="+cfg.CloudCodeEndpoint)
	}
	for _, d := range cfg.ExtraDirs {
		if d != "" {
			args = append(args, "--add-dir", d)
		}
	}
	if cfg.Agent != "" {
		args = append(args, "--agent", cfg.Agent)
	}
	if cfg.Sandbox {
		args = append(args, "--sandbox")
	}
	return args
}

func startACP(cfg acpStartConfig) (*bridgekit.Client, error) {
	agyBin := cfg.Bin
	if agyBin == "" {
		agyBin = "agy"
	}
	var proxy *cloudCodeProxy
	if cfg.CloudCodeProxy && cfg.CloudCodeEndpoint == "" {
		var err error
		proxy, err = startCloudCodeProxy("")
		if err != nil {
			return nil, err
		}
		cfg.CloudCodeEndpoint = proxy.URL()
	}
	env := []string{"BROWSER=true"}
	if isLoopbackURL(cfg.CloudCodeEndpoint) {
		env = append(env, loopbackNoProxyEnv()...)
	}
	clientCfg := acpClientConfig(cfg.OnNotify, cfg.OnRequest)
	clientCfg.OnClose = proxy.Close
	client, err := bridgekit.StartClient(bridgekit.StartConfig{
		Bin:    harnessdef.LookCLI(agyBin, cfg.Home),
		Args:   buildACPArgs(cfg),
		Cwd:    cfg.Cwd,
		Home:   cfg.Home,
		Env:    env,
		Stderr: cfg.Stderr,
		Client: clientCfg,
	})
	if err != nil {
		proxy.Close()
		return nil, err
	}
	return client, nil
}

func isLoopbackURL(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func loopbackNoProxyEnv() []string {
	merged := mergeNoProxyList(cmp.Or(os.Getenv("NO_PROXY"), os.Getenv("no_proxy")), "127.0.0.1", "localhost")
	return []string{"NO_PROXY=" + merged, "no_proxy=" + merged}
}

func mergeNoProxyList(existing string, required ...string) string {
	var items []string
	for part := range strings.SplitSeq(existing, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	for _, req := range required {
		if !slices.ContainsFunc(items, func(s string) bool { return strings.EqualFold(s, req) }) {
			items = append(items, req)
		}
	}
	return strings.Join(items, ",")
}

// ClientVersion 是 CLI 入口（Run）与 ProbeModels 握手时报给 agy 的默认客户端版本；
// 进程内调用优先使用 RunOptions.ClientVersion。
var ClientVersion = "dev"

// minAgyVersion：Zeta 依赖 agy 1.5.28 的逐轮分叉（session/fork _meta.jetbrains.air.fork.messageId）与 `agy login --no-browser`。
var (
	minAgyVersion      = [3]int{1, 5, 28}
	minAgyVersionLabel = "1.5.28"
	semverTriplet      = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)`)
)

// initializeACP 用 Zeta 的名字握手，并要求 agy 报的版本（agentInfo.version）不低于 minAgyVersion。
func initializeACP(c *bridgekit.Client, clientVersion string, caps map[string]any) (json.RawMessage, error) {
	raw, err := c.Call("initialize", map[string]any{
		"protocolVersion":    1,
		"clientInfo":         map[string]any{"name": "Zeta", "version": cmp.Or(clientVersion, "dev")},
		"clientCapabilities": caps,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		AgentInfo struct {
			Version string `json:"version"`
		} `json:"agentInfo"`
	}
	_ = json.Unmarshal(raw, &res)
	version := strings.TrimSpace(res.AgentInfo.Version)
	if version == "" {
		return nil, locales.Err("errAgyVersionUnknown", "min", minAgyVersionLabel)
	}
	if !agyVersionAtLeast(version, minAgyVersion) {
		return nil, locales.Err("errAgyTooOld", "version", version, "min", minAgyVersionLabel)
	}
	return raw, nil
}

func agyVersionAtLeast(version string, min [3]int) bool {
	m := semverTriplet.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	for i := range 3 {
		n, _ := strconv.Atoi(m[i+1])
		if n != min[i] {
			return n > min[i]
		}
	}
	return true
}
