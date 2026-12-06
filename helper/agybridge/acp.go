// Package agybridge 把 Antigravity CLI 的 ACP 协议（agy acp --process-per-session，JSON-RPC 2.0）
// 桥接成 Zeta 托管层（helper/host 的 host-run 与 helper/conv）使用的 stream-json 与 control_request/control_response 协议，
// 并提供无端口 Unix 套接字的手机工具 MCP 转发（mcp-sock）。桥接在 host-run 进程里运行（RunWithOptions，由 helper/main.go 的 runHostDaemon 接入）。
package agybridge

import (
	"cmp"
	"encoding/json"
	"io"
	"regexp"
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

func buildACPArgs(extraDirs []string, agent string, sandbox bool) []string {
	args := []string{"acp", "--process-per-session"}
	for _, d := range extraDirs {
		if d != "" {
			args = append(args, "--add-dir", d)
		}
	}
	if agent != "" {
		args = append(args, "--agent", agent)
	}
	if sandbox {
		args = append(args, "--sandbox")
	}
	return args
}

func startACP(agyBin, home, cwd string, extraDirs []string, agent string, sandbox bool, stderr io.Writer, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) (*bridgekit.Client, error) {
	if agyBin == "" {
		agyBin = "agy"
	}
	return bridgekit.StartClient(bridgekit.StartConfig{
		Bin:    harnessdef.LookCLI(agyBin, home),
		Args:   buildACPArgs(extraDirs, agent, sandbox),
		Cwd:    cwd,
		Home:   home,
		Env:    []string{"BROWSER=true"},
		Stderr: stderr,
		Client: acpClientConfig(onNotify, onReq),
	})
}

// ClientVersion 是 CLI 入口（Run）与 ProbeModels 握手时报给 agy 的默认客户端版本；
// 进程内调用优先使用 RunOptions.ClientVersion。
var ClientVersion = "dev"

// minAgyVersion：agy acp 在 1.5.1 之前按客户端名字限制模型，只对 Zed 等编辑器开放第三方模型；
// 从这个版本起，报 Zeta 的名字也能用全部模型。
var (
	minAgyVersion      = [3]int{1, 5, 1}
	minAgyVersionLabel = "1.5.1"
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

// agyVersionAtLeast：version 里第一个 x.y.z 不低于 min；读不出 x.y.z 时为假。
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
