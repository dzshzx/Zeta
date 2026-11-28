package conv

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 对话里的 MCP 服务器管理：问 Claude Code 进程自己（mcp_status 等控制请求），不跑 `claude mcp list`，
// 看到的就是这个进程连着的那些（含 --mcp-config 传进来的），开关、重连只对这个进程生效，不改配置文件。
// 登录（OAuth）照 Claude Code 的两步：mcp_authenticate 给登录网址，用户在浏览器里登录后，
// 把浏览器最后跳到的网址（localhost 回调，远程主机上打不开也不要紧）交回 mcp_oauth_callback_url。
// Claude Code 换到令牌后不会自己重连，核心接着发 mcp_reconnect 再取一次状态（2.1.332 上实测）。

// MCPServer 是 conv.mcp_status 结果里的一台服务器：Claude Code mcp_status 应答里的一项，不带 config
// （里面可能有请求头里的令牌）。
type MCPServer struct {
	Name string `json:"name"`
	// connected、failed、needs-auth、pending、disabled（Claude Code 原值）
	Status    string   `json:"status"`
	Error     string   `json:"error,omitempty"`
	Transport string   `json:"transport,omitempty"`
	Scope     string   `json:"scope,omitempty"`
	Version   string   `json:"version,omitempty"` // 服务器自报的版本（serverInfo.version），没连上时省掉
	Tools     []string `json:"tools"`             // 连上时提供的工具名
}

// MCPStatus 是 conv.mcp_status、conv.mcp_toggle 等的结果。
type MCPStatus struct {
	Servers []MCPServer `json:"servers"`
}

// MCPLogin 是 conv.mcp_login 的结果：要用户去登录时 auth_url 是登录网址；不用（已经登录、服务器不要求）时为空，
// servers 是重连后的状态。
type MCPLogin struct {
	AuthURL string `json:"auth_url"`
	// 登录完要不要把浏览器最后的网址交回来（conv.mcp_login_callback）；claude.ai 的连接器登录完就好，不用交
	CallbackExpected bool        `json:"callback_expected"`
	Servers          []MCPServer `json:"servers,omitempty"`
}

var errMCPClaudeOnly = locales.Err("errMcpClaudeOnly")

// parseMCPStatus 读 mcp_status 应答的 response。
func parseMCPStatus(raw json.RawMessage) MCPStatus {
	var r struct {
		MCPServers []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Error      string `json:"error"`
			Transport  string `json:"transport"`
			Scope      string `json:"scope"`
			ServerInfo *struct {
				Version string `json:"version"`
			} `json:"serverInfo"`
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &r)
	out := MCPStatus{Servers: []MCPServer{}}
	for _, s := range r.MCPServers {
		srv := MCPServer{Name: s.Name, Status: s.Status, Error: s.Error, Transport: s.Transport, Scope: s.Scope, Tools: []string{}}
		if s.ServerInfo != nil {
			srv.Version = s.ServerInfo.Version
		}
		for _, t := range s.Tools {
			srv.Tools = append(srv.Tools, t.Name)
		}
		out.Servers = append(out.Servers, srv)
	}
	return out
}

// mcpProcess 是发 MCP 控制请求的进程：Antigravity 对话不支持；还没起进程时照 conv.prepare 起一个。
func (c *Conversation) mcpProcess(client int) (*process, error) {
	if c.isAgy() {
		return nil, errMCPClaudeOnly
	}
	if c.proc == nil {
		c.prepare(client)
	}
	if c.proc == nil {
		return nil, errNoProcess
	}
	return c.proc, nil
}

// mcpFailed 是 Claude Code 答了出错时给客户端的错误，带它的原文。
func mcpFailed(r controlResponse) error { return locales.Err("errMcpFailed", "detail", r.Error) }

// mcpAsk 发 body，成功后再取一次状态作结果；body 为 nil 时只取状态。
func (c *Conversation) mcpAsk(client int, body map[string]any) <-chan answer {
	out := make(chan answer, 1)
	p, err := c.mcpProcess(client)
	if err != nil {
		out <- answer{err: err}
		return out
	}
	if body == nil {
		sendMCPStatus(p, out, nil)
		return out
	}
	p.request(body, func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: mcpFailed(r)}
			return
		}
		sendMCPStatus(p, out, nil)
	})
	return out
}

// sendMCPStatus 问 mcp_status，结果放进 out；as 不为 nil 时结果是 as 包过的状态。
func sendMCPStatus(p *process, out chan<- answer, as func(MCPStatus) any) {
	p.request(control("mcp_status"), func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: mcpFailed(r)}
			return
		}
		s := parseMCPStatus(r.Response)
		if as != nil {
			out <- answer{v: as(s)}
			return
		}
		out <- answer{v: s}
	})
}

// reconnectThenStatus 重连 name 再取状态：登录后用。重连失败也照样取状态，失败原因在那台服务器的 error 里。
func reconnectThenStatus(p *process, name string, out chan<- answer, as func(MCPStatus) any) {
	p.request(control("mcp_reconnect", "serverName", name), func(controlResponse) { sendMCPStatus(p, out, as) })
}

// mcpLogin 开始登录 name（mcp_authenticate）。
func (c *Conversation) mcpLogin(client int, name string) <-chan answer {
	out := make(chan answer, 1)
	p, err := c.mcpProcess(client)
	if err != nil {
		out <- answer{err: err}
		return out
	}
	p.request(control("mcp_authenticate", "serverName", name), func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: mcpFailed(r)}
			return
		}
		var a struct {
			AuthURL            string `json:"authUrl"`
			RequiresUserAction bool   `json:"requiresUserAction"`
			CallbackExpected   bool   `json:"callbackExpected"`
		}
		_ = json.Unmarshal(r.Response, &a)
		if a.RequiresUserAction && a.AuthURL != "" {
			out <- answer{v: MCPLogin{AuthURL: a.AuthURL, CallbackExpected: a.CallbackExpected}}
			return
		}
		reconnectThenStatus(p, name, out, func(s MCPStatus) any { return MCPLogin{Servers: s.Servers} })
	})
	return out
}

// mcpLoginCallback 交回登录后浏览器最后跳到的网址（mcp_oauth_callback_url），成了就重连 name 并取状态。
// 网址不对（不是这次登录的、没有授权码）时答出错，这次登录还等着，可以再交。
func (c *Conversation) mcpLoginCallback(client int, name, callbackURL string) <-chan answer {
	out := make(chan answer, 1)
	p, err := c.mcpProcess(client)
	if err != nil {
		out <- answer{err: err}
		return out
	}
	p.request(control("mcp_oauth_callback_url", "serverName", name, "callbackUrl", callbackURL), func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: mcpFailed(r)}
			return
		}
		reconnectThenStatus(p, name, out, nil)
	})
	return out
}
