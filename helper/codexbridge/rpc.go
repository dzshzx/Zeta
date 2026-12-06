// Package codexbridge 把 OpenAI Codex CLI 的 app-server 协议（codex app-server --listen stdio://，JSON-RPC over JSONL）
// 桥接成 Zeta 托管层（helper/host 的 host-run 与 helper/conv）使用的 stream-json 与 control_request/control_response 协议，
// 并经 mcp-sock 转发手机工具 MCP 请求。桥接在 host-run 进程里运行（RunWithOptions，由 helper/main.go 的 runHostDaemon 接入）。
package codexbridge

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

// 关键控制 RPC 的默认超时与子进程优雅强杀时限，防止 codex app-server 挂死永久阻塞配置队列或退出流程；测试里可改短。
var (
	rpcTimeoutInitialize = 30 * time.Second
	rpcTimeoutThreadOpen = 30 * time.Second
	rpcTimeoutControl    = 15 * time.Second
	rpcTimeoutInterrupt  = 10 * time.Second
	codexCloseGrace      = 2 * time.Second
	codexKillWait        = 2 * time.Second
)

func defaultRPCTimeout(method string) time.Duration {
	switch method {
	case "initialize":
		return rpcTimeoutInitialize
	case "thread/start", "thread/resume", "thread/fork", "turn/start", "turn/steer", "review/start":
		return rpcTimeoutThreadOpen
	case "model/list", "thread/name/set", "account/read", "account/rateLimits/read":
		return rpcTimeoutControl
	case "turn/interrupt":
		return rpcTimeoutInterrupt
	default:
		return 0
	}
}

func codexClientConfig(onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) bridgekit.ClientConfig {
	return bridgekit.ClientConfig{
		Name:           "codex app-server",
		JSONRPC2:       false,
		DefaultTimeout: defaultRPCTimeout,
		CloseGrace:     codexCloseGrace,
		KillWait:       codexKillWait,
		OnNotify:       onNotify,
		OnRequest:      onReq,
	}
}

// buildAppServerArgs 构造 codex app-server 启动参数；启用手机 MCP 时通过 -c 透传 stdio MCP 服务器配置，不改用户 config.toml。
func buildAppServerArgs(mcpSockPath, helperBin string) []string {
	args := []string{"app-server", "--listen", "stdio://"}
	if mcpSockPath != "" && helperBin != "" {
		args = append(args,
			"-c", fmt.Sprintf("mcp_servers.phone.command=%s", strconv.Quote(helperBin)),
			"-c", fmt.Sprintf("mcp_servers.phone.args=[%s,%s]", strconv.Quote("mcp-sock"), strconv.Quote(mcpSockPath)),
		)
	}
	return args
}

func startAppServer(codexBin, home, cwd, mcpSockPath, helperBin string, stderr io.Writer, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) (*bridgekit.Client, error) {
	if codexBin == "" {
		codexBin = "codex"
	}
	return bridgekit.StartClient(bridgekit.StartConfig{
		Bin:    harnessdef.LookCLI(codexBin, home),
		Args:   buildAppServerArgs(mcpSockPath, helperBin),
		Cwd:    cwd,
		Home:   home,
		Stderr: stderr,
		Client: codexClientConfig(onNotify, onReq),
	})
}

func initializeAppServer(c *bridgekit.Client, clientVersion string) (json.RawMessage, error) {
	raw, err := c.Call("initialize", map[string]any{
		"clientInfo": map[string]any{
			"name":    "Zeta",
			"version": cmp.Or(clientVersion, "dev"),
		},
		"capabilities": map[string]any{
			"experimentalApi": true,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := c.Notify("initialized", nil); err != nil {
		return nil, err
	}
	return raw, nil
}
