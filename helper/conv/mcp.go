package conv

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 对话里的 MCP 服务器管理：问 Claude Code 进程自己（mcp_status 等控制请求），不跑 `claude mcp list`，
// 看到的就是这个进程连着的那些，开关、重连只对这个进程生效，不改配置文件。
// 登录（OAuth）照 Claude Code 的两步：mcp_authenticate 给登录网址，用户在浏览器里登录后，
// 把浏览器最后跳到的网址（localhost 回调，远程主机上打不开也不要紧）交回 mcp_oauth_callback_url。
// Claude Code 换到令牌后不会自己重连，核心接着发 mcp_reconnect 再取一次状态（2.1.332 上实测）。
// 每台服务器怎么显示（给什么操作、那一行的小字）也由核心定，客户端照字段画；小字只回给发请求的客户端，按它的语言写好。

// MCPServer 是 conv.mcp_status 结果里的一台服务器。不带 Claude Code 应答里的 config（里面可能有请求头里的令牌）。
type MCPServer struct {
	Name string `json:"name"`
	// connected、failed、needs-auth、pending、disabled（Claude Code 原值），客户端按它画状态点、定开关开没开
	Status string `json:"status"`
	// 这一行给的操作：toggle（开关）、login、reconnect；没有操作时为空
	Action string `json:"action,omitempty"`
	// 能退出登录（conv.mcp_logout）：连着的远程服务器（http、sse 才有 OAuth 登录）
	CanLogout bool `json:"can_logout,omitempty"`
	// Zeta 自己挂的（transport 为 sdk，如手机工具）：客户端放在最后一组，不给操作
	Builtin bool `json:"builtin,omitempty"`
	// 那一行的小字，按发请求那个客户端的语言写好（出错时是 Claude Code 的原文）
	Summary string `json:"summary"`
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

// phoneServer 是 Zeta 提供的手机工具 MCP 服务器名；legacyPhoneServer 兼容旧历史 sdk 条目。
const (
	phoneServer       = "zeta-phone-use"
	legacyPhoneServer = "phone"
)

// parseMCPStatus 读 mcp_status 应答的 response，定好每台怎么显示，小字用语言 lang。
func parseMCPStatus(raw json.RawMessage, lang string) MCPStatus {
	var r struct {
		MCPServers []struct {
			Name      string            `json:"name"`
			Status    string            `json:"status"`
			Error     string            `json:"error"`
			Transport string            `json:"transport"`
			Scope     string            `json:"scope"`
			Tools     []json.RawMessage `json:"tools"`
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &r)
	out := MCPStatus{Servers: []MCPServer{}}
	for _, s := range r.MCPServers {
		srv := MCPServer{Name: s.Name, Status: s.Status, Builtin: s.Transport == "sdk"}
		isPhone := s.Name == phoneServer || s.Name == legacyPhoneServer
		var line locales.Msg
		switch {
		case srv.Builtin && isPhone:
			line = locales.M("mcpRowPhone")
		case srv.Builtin:
			line = locales.M("mcpRowBuiltin")
		case s.Status == "connected":
			srv.Action = "toggle"
			srv.CanLogout = s.Transport == "http" || s.Transport == "sse"
			if isPhone {
				line = locales.M("mcpRowPhone")
			} else {
				line = locales.M("mcpRowConnected", "tools", len(s.Tools), "scope", scopeArg(s.Scope))
			}
		case s.Status == "disabled":
			srv.Action = "toggle"
			line = locales.M("mcpRowDisabled", "scope", scopeArg(s.Scope))
		case s.Status == "needs-auth":
			srv.Action = "login"
			line = locales.M("mcpRowNeedsAuth", "transport", s.Transport)
		case s.Status == "failed" && s.Error != "":
			srv.Action = "reconnect"
			srv.Summary = s.Error // Claude Code 的原文，不翻译
		case s.Status == "failed":
			srv.Action = "reconnect"
			line = locales.M("mcpRowFailed")
		case s.Status == "pending":
			line = locales.M("mcpRowPending")
		default:
			srv.Summary = s.Status
		}
		if line.Key != "" {
			srv.Summary = line.In(lang)
		}
		out.Servers = append(out.Servers, srv)
	}
	return out
}

// scopeArg 是配置在哪一级：认得的是一句话（用户级、项目级等），认不得的（启动参数给的 dynamic 这类）照原值。
func scopeArg(scope string) any {
	switch scope {
	case "user":
		return locales.M("mcpScopeUser")
	case "project":
		return locales.M("mcpScopeProject")
	case "local":
		return locales.M("mcpScopeLocal")
	case "claudeai":
		return locales.M("mcpScopeClaudeAi")
	}
	return scope
}

// mcpProcess 是发 MCP 控制请求的进程：工具不支持时（Caps.MCPPanel）出错；还没起进程时照 conv.prepare 起一个。
func (c *Conversation) mcpProcess(client int) (*process, error) {
	if !c.def().Caps().MCPPanel {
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

// mcpRequest 发 body：取不到进程、Claude Code 答了出错时把错误放进返回的通道；成了交给 then（在对话的 goroutine 上），
// 由它把结果放进 out。lang 是发请求那个客户端的语言，结果里的小字用它。
func (c *Conversation) mcpRequest(client int, body map[string]any, then func(p *process, r controlResponse, out chan<- answer, lang string)) <-chan answer {
	lang := c.deps.Coord.langOf(client)
	out := make(chan answer, 1)
	p, err := c.mcpProcess(client)
	if err != nil {
		out <- answer{err: err}
		return out
	}
	p.request(body, func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: mcpFailed(r)}
			return
		}
		then(p, r, out, lang)
	})
	return out
}

// mcpAsk 发 body，成了再取一次状态作结果；body 是 mcp_status 本身时直接给状态。
func (c *Conversation) mcpAsk(client int, body map[string]any) <-chan answer {
	return c.mcpRequest(client, body, func(p *process, r controlResponse, out chan<- answer, lang string) {
		if body["subtype"] == "mcp_status" {
			out <- answer{v: parseMCPStatus(r.Response, lang)}
			return
		}
		statusTo(p, out, lang, asStatus)
	})
}

// statusTo 问 mcp_status，结果（小字用语言 lang）经 wrap 放进 out。
func statusTo(p *process, out chan<- answer, lang string, wrap func(MCPStatus) any) {
	p.request(control("mcp_status"), func(r controlResponse) {
		if !r.ok() {
			out <- answer{err: mcpFailed(r)}
			return
		}
		out <- answer{v: wrap(parseMCPStatus(r.Response, lang))}
	})
}

func asStatus(s MCPStatus) any { return s }

// reconnectThenStatus 重连 name 再取状态：登录后用。重连失败也照样取状态，失败原因在那台服务器的小字里。
func reconnectThenStatus(p *process, name string, out chan<- answer, lang string, wrap func(MCPStatus) any) {
	p.request(control("mcp_reconnect", "serverName", name), func(controlResponse) { statusTo(p, out, lang, wrap) })
}

// mcpLogin 开始登录 name（mcp_authenticate）。
func (c *Conversation) mcpLogin(client int, name string) <-chan answer {
	return c.mcpRequest(client, control("mcp_authenticate", "serverName", name), func(p *process, r controlResponse, out chan<- answer, lang string) {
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
		reconnectThenStatus(p, name, out, lang, func(s MCPStatus) any { return MCPLogin{Servers: s.Servers} })
	})
}

// mcpLoginCallback 交回登录后浏览器最后跳到的网址（mcp_oauth_callback_url），成了就重连 name 并取状态。
// 网址不对（不是这次登录的、没有授权码）时答出错，这次登录还等着，可以再交。
func (c *Conversation) mcpLoginCallback(client int, name, callbackURL string) <-chan answer {
	body := control("mcp_oauth_callback_url", "serverName", name, "callbackUrl", callbackURL)
	return c.mcpRequest(client, body, func(p *process, _ controlResponse, out chan<- answer, lang string) {
		reconnectThenStatus(p, name, out, lang, asStatus)
	})
}
