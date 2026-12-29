package harnesscfg

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 直接按 MCP 协议连上服务器要工具清单（initialize → tools/list）。HTTP、SSE 从这台主机连，
// stdio 经登录 shell 起进程。用 OAuth 登录的取不到（Token 在引擎自己的凭据里）。

// McpTool 是 MCP 服务器的一个工具。
type McpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

const mcpProtocol = "2025-06-18"

var initializeParams = map[string]any{
	"protocolVersion": mcpProtocol,
	"capabilities":    map[string]any{},
	"clientInfo":      map[string]any{"name": "zeta", "version": "1"},
}

func rpcRequest(id int, method string, params any) []byte {
	if params == nil {
		params = map[string]any{}
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return b
}

func rpcNotification(method string) []byte {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	return b
}

type rpcMessage struct {
	ID     *json.RawMessage `json:"id"`
	Method string           `json:"method"`
	Result json.RawMessage  `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func rpcReply(data []byte, id int) (json.RawMessage, bool, error) {
	var batch []rpcMessage
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		if json.Unmarshal(data, &batch) != nil {
			return nil, false, nil
		}
	} else {
		var one rpcMessage
		if json.Unmarshal(data, &one) != nil {
			return nil, false, nil
		}
		batch = []rpcMessage{one}
	}
	want := fmt.Sprint(id)
	for _, m := range batch {
		if m.Method != "" || m.ID == nil || strings.TrimSpace(string(*m.ID)) != want {
			continue
		}
		if m.Error != nil {
			return nil, true, rawError(clip(m.Error.Message, 300))
		}
		if len(m.Result) == 0 {
			return json.RawMessage("{}"), true, nil
		}
		return m.Result, true, nil
	}
	return nil, false, nil
}

func listTools(call func(method string, params any) (json.RawMessage, error)) ([]McpTool, error) {
	var tools []McpTool
	var cursor string
	for range 20 {
		var params any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		raw, err := call("tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		_ = json.Unmarshal(raw, &page)
		for _, t := range page.Tools {
			tools = append(tools, McpTool{t.Name, clip(t.Description, 500)})
		}
		cursor = page.NextCursor
		if cursor == "" || len(tools) > 2000 {
			break
		}
	}
	return tools, nil
}

// McpTools 连上服务器 scope/name 取工具清单。cwd 是默认工作目录（空是家目录）。
func (s *Store) McpTools(ctx context.Context, scope, name, cwd string) ([]McpTool, error) {
	cwd = cmp.Or(cwd, s.Home())
	e, err := s.entry(scope, name, cwd)
	if err != nil {
		return nil, err
	}
	if e.config.obj("oauth") != nil {
		return nil, locales.Err("cfgMcpOAuth")
	}
	values, err := s.envValues(ctx, referencedVars(e.config))
	if err != nil {
		return nil, err
	}
	cfg := expandAll(e.config, values).(*object)
	secrets := secretsOf(cfg)
	for _, v := range values {
		secrets = append(secrets, v)
	}
	var tools []McpTool
	switch e.typ() {
	case "http", "sse":
		u, _ := cfg.str("url")
		if u == "" {
			return nil, locales.Err("cfgMcpNoURL")
		}
		headers := map[string]string{}
		if h := cfg.obj("headers"); h != nil {
			for _, k := range h.keys {
				if v, ok := h.str(k); ok {
					headers[k] = v
				}
			}
		}
		hc := &mcpHTTP{ctx: ctx, url: u, headers: headers}
		if e.typ() == "sse" {
			tools, err = hc.toolsSSE()
		} else {
			tools, err = hc.tools()
		}
	case "stdio":
		tools, err = s.stdioTools(ctx, cfg, cwd, secrets)
	default:
		return nil, locales.Err("cfgMcpTypeNoTools", "type", e.typ())
	}
	if err != nil {
		return nil, maskErr(err, secrets)
	}
	if tools == nil {
		tools = []McpTool{}
	}
	s.recordMcpToolsCache(e, tools, cwd)
	return tools, nil
}

func referencedVars(cfg *object) []string {
	seen := map[string]bool{}
	var out []string
	var scan func(v any)
	scan = func(v any) {
		switch v := v.(type) {
		case string:
			for _, m := range varRef.FindAllStringSubmatch(v, -1) {
				if !seen[m[1]] {
					seen[m[1]] = true
					out = append(out, m[1])
				}
			}
		case []any:
			for _, x := range v {
				scan(x)
			}
		case *object:
			for _, k := range v.keys {
				scan(v.vals[k])
			}
		}
	}
	for _, k := range []string{"url", "headers", "command", "args", "env"} {
		scan(cfg.vals[k])
	}
	return out
}

// expandAll 把配置里的字符串都展开：变量没设时用默认值，没有默认值就是空串。values 只放设了的变量。
func expandAll(v any, values map[string]string) any {
	switch v := v.(type) {
	case string:
		return varRef.ReplaceAllStringFunc(v, func(m string) string {
			sub := varRef.FindStringSubmatch(m)
			if val, ok := values[sub[1]]; ok {
				return val
			}
			return sub[2]
		})
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = expandAll(x, values)
		}
		return out
	case *object:
		out := newObject()
		for _, k := range v.keys {
			out.set(k, expandAll(v.vals[k], values))
		}
		return out
	}
	return v
}

// envValuesScript 输出登录环境里设了的变量：先是记号 @zeta（登录配置往标准输出打的字在它前面），再是名字和值，各以 NUL 结尾。
// 参数是变量名。
const envValuesScript = `printf '\n@zeta\0'; for v; do if [ -n "${!v+x}" ]; then printf '%s\0%s\0' "$v" "${!v}"; fi; done`

func (s *Store) envValues(ctx context.Context, names []string) (map[string]string, error) {
	values := map[string]string{}
	if len(names) == 0 {
		return values, nil
	}
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	cmd := s.loginCommand(ctx, envValuesScript, names, nil)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, locales.Err("cfgMcpEnvUnreadable")
	}
	_, body, ok := strings.Cut(out.String(), "\n@zeta\x00")
	if !ok {
		return nil, locales.Err("cfgMcpEnvUnreadable")
	}
	fields := strings.Split(body, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		values[fields[i]] = fields[i+1]
	}
	return values, nil
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// stdioScript 在 $1 里起 stdio 的 MCP 服务器，其余参数是命令和它的参数；cwd 不在时在家目录里起。配置里的环境变量经
// ZETA_MCP_ENV_<序号>=名字=值 带进来，读完登录配置以后再设上（压过登录环境里的），不放命令行。
const stdioScript = `for e in "${!ZETA_MCP_ENV_@}"; do export "${!e}"; unset "$e"; done
cd -- "$1" 2>/dev/null || cd; shift; exec "$@"`

const agyNodeStdioScript = `for e in "${!ZETA_MCP_ENV_@}"; do export "${!e}"; unset "$e"; done
cd -- "$1" 2>/dev/null || cd; shift
if ! command -v agy-node >/dev/null 2>&1 && command -v node >/dev/null 2>&1; then shift; exec node "$@"; fi
exec "$@"`

// stdioTools 经登录 shell 起 stdio 服务器（配置里的环境变量另外加上），按行收发 JSON-RPC。
func (s *Store) stdioTools(ctx context.Context, cfg *object, cwd string, secrets []string) ([]McpTool, error) {
	command, _ := cfg.str("command")
	if strings.TrimSpace(command) == "" {
		return nil, locales.Err("cfgMcpNoCommand")
	}
	var env []string
	if e := cfg.obj("env"); e != nil {
		for _, k := range e.keys {
			if v, ok := e.str(k); ok && envName.MatchString(k) {
				env = append(env, "ZETA_MCP_ENV_"+strconv.Itoa(len(env))+"="+k+"="+v)
			}
		}
	}
	// npx 之类第一次运行要先下载，给足时间
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	script := stdioScript
	if s.Harness() == harnessdef.Agy && command == "agy-node" {
		script = agyNodeStdioScript
	}
	cmd := s.loginCommand(ctx, script, append([]string{cwd, command}, argStrings(cfg)...), env)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, locales.Err("cfgMcpCantStart")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, locales.Err("cfgMcpCantStart")
	}
	stderr := &tailBuffer{keep: 4096}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, locales.Err("cfgMcpCantStart")
	}
	defer func() {
		stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			cancel()
			<-done
		}
	}()
	sess := &stdioSession{in: stdin, lines: bufio.NewScanner(stdout), ctx: ctx}
	sess.lines.Buffer(make([]byte, 64<<10), 16<<20)
	tools, err := sess.tools()
	if err != nil {
		if detail := lastLine(stderr.String()); detail != "" {
			return nil, locales.Err("cfgMcpFailedDetail", "reason", locales.ErrArg(err), "detail", clip(mask(detail, secrets), 200))
		}
		return nil, err
	}
	return tools, nil
}

type stdioSession struct {
	in    io.Writer
	lines *bufio.Scanner
	ctx   context.Context
	next  int
}

func (s *stdioSession) send(b []byte) error {
	if _, err := s.in.Write(append(b, '\n')); err != nil {
		return locales.Err("cfgMcpExited")
	}
	return nil
}

func (s *stdioSession) call(method string, params any) (json.RawMessage, error) {
	s.next++
	if err := s.send(rpcRequest(s.next, method, params)); err != nil {
		return nil, err
	}
	for s.lines.Scan() {
		line := bytes.TrimSpace(s.lines.Bytes())
		// 标准输出里不是 JSON 的行（登录配置打的字之类）跳过
		if len(line) == 0 || (line[0] != '{' && line[0] != '[') {
			continue
		}
		if result, ok, err := rpcReply(line, s.next); ok || err != nil {
			return result, err
		}
	}
	if s.ctx.Err() != nil {
		return nil, locales.Err("cfgMcpTimeout")
	}
	return nil, locales.Err("cfgMcpExited")
}

func (s *stdioSession) tools() ([]McpTool, error) {
	if _, err := s.call("initialize", initializeParams); err != nil {
		return nil, err
	}
	if err := s.send(rpcNotification("notifications/initialized")); err != nil {
		return nil, err
	}
	return listTools(s.call)
}

type tailBuffer struct {
	mu   sync.Mutex
	keep int
	b    []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.keep {
		t.b = t.b[len(t.b)-t.keep:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.b)
}

type mcpHTTP struct {
	ctx     context.Context
	url     string
	headers map[string]string
	session string
	next    int
}

const maxMCPHeaderValueBytes = 8192

var disallowedMCPFramingHeaders = map[string]bool{
	"host":              true,
	"content-length":    true,
	"transfer-encoding": true,
	"connection":        true,
	"proxy-connection":  true,
	"keep-alive":        true,
	"te":                true,
	"trailer":           true,
	"upgrade":           true,
}

// crossOriginSafeMCPHeaders 是跨源重定向时允许保留的无凭据协议头白名单（防止自定义头、认证头与 Mcp-Session-Id 跨源泄露）。
var crossOriginSafeMCPHeaders = map[string]bool{
	"Accept":               true,
	"Content-Type":         true,
	"User-Agent":           true,
	"Mcp-Protocol-Version": true,
}

func isValidHTTPHeaderToken(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if c <= 0x20 || c >= 0x7f {
			return false
		}
		switch c {
		case '(', ')', '<', '>', '@', ',', ';', ':', '\\', '"', '/', '[', ']', '?', '=', '{', '}':
			return false
		}
	}
	return true
}

func isValidHTTPHeaderValue(v string) bool {
	if len(v) > maxMCPHeaderValueBytes {
		return false
	}
	for i := range len(v) {
		c := v[i]
		if (c < 0x20 && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

func isDisallowedMCPUserHeader(name, value string) bool {
	if !isValidHTTPHeaderToken(name) || !isValidHTTPHeaderValue(value) {
		return true
	}
	return disallowedMCPFramingHeaders[strings.ToLower(name)]
}

func mcpEffectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func sameMCPOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		mcpEffectivePort(a) == mcpEffectivePort(b)
}

func isHTTPSDowngrade(from, to *url.URL) bool {
	return from != nil && to != nil &&
		strings.EqualFold(from.Scheme, "https") && !strings.EqualFold(to.Scheme, "https")
}

type mcpRedirectStateCtxKey struct{}

type mcpRedirectState struct {
	crossOrigin bool
}

func checkMCPRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return locales.Err("cfgMcpBadURL")
	}
	if req.URL == nil || !validateMCPHTTPURL(req.URL.String()) {
		return locales.Err("cfgMcpBadURL")
	}
	for _, prev := range via {
		if isHTTPSDowngrade(prev.URL, req.URL) {
			return locales.Err("cfgMcpBadURL")
		}
	}
	if slices.ContainsFunc(via, func(prev *http.Request) bool { return !sameMCPOrigin(prev.URL, req.URL) }) {
		if st, ok := req.Context().Value(mcpRedirectStateCtxKey{}).(*mcpRedirectState); ok && st != nil {
			st.crossOrigin = true
		}
		for k := range req.Header {
			if !crossOriginSafeMCPHeaders[http.CanonicalHeaderKey(k)] {
				req.Header.Del(k)
			}
		}
	}
	return nil
}

var mcpClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: checkMCPRedirect,
}

func (h *mcpHTTP) do(method, target string, body []byte, extra map[string]string) (*http.Response, error) {
	resp, _, err := h.doTracked(method, target, body, extra)
	return resp, err
}

func (h *mcpHTTP) doTracked(method, target string, body []byte, extra map[string]string) (*http.Response, bool, error) {
	if !validateMCPHTTPURL(target) {
		return nil, false, locales.Err("cfgMcpBadURL")
	}
	state := &mcpRedirectState{}
	ctx := context.WithValue(h.ctx, mcpRedirectStateCtxKey{}, state)
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, false, locales.Err("cfgMcpBadURL")
	}
	for k, v := range h.headers {
		if !isDisallowedMCPUserHeader(k, v) {
			req.Header.Set(k, v)
		}
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := mcpClient.Do(req)
	if err != nil {
		return nil, state.crossOrigin, networkError(err)
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return resp, state.crossOrigin, nil
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		resp.Body.Close()
		return nil, state.crossOrigin, locales.Err("cfgMcpUnauthorized", "status", strconv.Itoa(resp.StatusCode))
	}
	resp.Body.Close()
	return nil, state.crossOrigin, locales.Err("cfgMcpHTTPStatus", "status", strconv.Itoa(resp.StatusCode))
}

func networkError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return locales.Err("cfgMcpConnectTimeout")
		}
		err = ue.Err
	}
	if said, ok := errors.AsType[*locales.Error](err); ok {
		return said
	}
	return locales.Err("cfgMcpUnreachable", "detail", urlPattern.ReplaceAllString(err.Error(), "…"))
}

// post 发一条 Streamable HTTP 的消息；是请求时读它的回应（JSON 或一段事件流）。
func (h *mcpHTTP) post(body []byte, id int) (json.RawMessage, error) {
	extra := map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
	if h.session != "" {
		extra["Mcp-Session-Id"] = h.session
	}
	if h.next > 1 || id == 0 {
		extra["MCP-Protocol-Version"] = mcpProtocol
	}
	originURL, _ := url.Parse(h.url)
	resp, crossOrigin, err := h.doTracked(http.MethodPost, h.url, body, extra)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	finalURL := originURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL
	}
	if crossOrigin {
		// 发生跨源重定向后清空原站点凭据与旧会话；若落在新源（非 A→B→A 回跳）则将后续会话绑定到新源地址，
		// 避免把新源签发的 Mcp-Session-Id 回漏给原站点或在二次跨源跳上被剥离。
		h.headers = nil
		h.session = ""
		if !sameMCPOrigin(originURL, finalURL) && validateMCPHTTPURL(finalURL.String()) {
			h.url = finalURL.String()
			if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
				h.session = s
			}
		}
	} else if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
		h.session = s
	}
	if id == 0 {
		return nil, nil
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		return awaitSSE(newSSE(resp.Body), id)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, networkError(err)
	}
	result, ok, err := rpcReply(data, id)
	if !ok && err == nil {
		return nil, locales.Err("cfgMcpNoResult")
	}
	return result, err
}

// tools 走 Streamable HTTP：每个请求一次 POST。
func (h *mcpHTTP) tools() ([]McpTool, error) {
	call := func(method string, params any) (json.RawMessage, error) {
		h.next++
		return h.post(rpcRequest(h.next, method, params), h.next)
	}
	defer func() {
		if h.session != "" {
			if resp, err := h.do(http.MethodDelete, h.url, nil, map[string]string{"Mcp-Session-Id": h.session}); err == nil {
				resp.Body.Close()
			}
		}
	}()
	if _, err := call("initialize", initializeParams); err != nil {
		return nil, err
	}
	_, _ = h.post(rpcNotification("notifications/initialized"), 0)
	return listTools(call)
}

// toolsSSE 走旧的 SSE 传输：先 GET 一条事件流，从 endpoint 事件拿到发消息的地址，回应都从这条流里回来。
func (h *mcpHTTP) toolsSSE() ([]McpTool, error) {
	resp, err := h.do(http.MethodGet, h.url, nil, map[string]string{"Accept": "text/event-stream"})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	originURL, _ := url.Parse(h.url)
	baseURL := originURL
	if resp.Request != nil && resp.Request.URL != nil {
		baseURL = resp.Request.URL
	}
	events := newSSE(resp.Body)
	var (
		endpoint string
		epURL    *url.URL
	)
	for endpoint == "" {
		ev, ok := events.next()
		if !ok {
			return nil, locales.Err("cfgMcpNoEndpoint")
		}
		if ev.event == "endpoint" {
			rawEndpoint := strings.TrimSpace(ev.data)
			if rawEndpoint == "" || strings.HasPrefix(rawEndpoint, "#") {
				return nil, locales.Err("cfgMcpBadEndpoint")
			}
			ref, err := url.Parse(rawEndpoint)
			if err != nil {
				return nil, locales.Err("cfgMcpBadEndpoint")
			}
			epURL = baseURL.ResolveReference(ref)
			endpoint = epURL.String()
			if !validateMCPHTTPURL(endpoint) || isHTTPSDowngrade(originURL, epURL) || isHTTPSDowngrade(baseURL, epURL) {
				return nil, locales.Err("cfgMcpBadEndpoint")
			}
		}
	}
	postClient := h
	if !sameMCPOrigin(originURL, epURL) {
		cp := *h
		cp.headers = nil
		postClient = &cp
	}
	send := func(body []byte) error {
		r, err := postClient.do(http.MethodPost, endpoint, body, map[string]string{"Content-Type": "application/json"})
		if err == nil {
			r.Body.Close()
		}
		return err
	}
	call := func(method string, params any) (json.RawMessage, error) {
		h.next++
		if err := send(rpcRequest(h.next, method, params)); err != nil {
			return nil, err
		}
		return awaitSSE(events, h.next)
	}
	if _, err := call("initialize", initializeParams); err != nil {
		return nil, err
	}
	if err := send(rpcNotification("notifications/initialized")); err != nil {
		return nil, err
	}
	return listTools(call)
}

type sseEvent struct{ event, data string }

// sseReader 读 text/event-stream：一行行读，空行结束一个事件。
type sseReader struct{ lines *bufio.Scanner }

func newSSE(r io.Reader) *sseReader {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64<<10), 16<<20)
	return &sseReader{s}
}

func (r *sseReader) next() (sseEvent, bool) {
	ev := sseEvent{event: "message"}
	var data []string
	for r.lines.Scan() {
		line := strings.TrimSuffix(r.lines.Text(), "\r")
		switch {
		case line == "":
			if len(data) > 0 {
				ev.data = strings.Join(data, "\n")
				return ev, true
			}
			ev.event = "message"
		case strings.HasPrefix(line, ":"):
		case strings.HasPrefix(line, "event:"):
			ev.event = strings.TrimSpace(line[len("event:"):])
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[len("data:"):], " "))
		}
	}
	if len(data) > 0 {
		ev.data = strings.Join(data, "\n")
		return ev, true
	}
	return sseEvent{}, false
}

func awaitSSE(r *sseReader, id int) (json.RawMessage, error) {
	for {
		ev, ok := r.next()
		if !ok {
			return nil, locales.Err("cfgMcpClosed")
		}
		if ev.event != "message" {
			continue
		}
		if result, ok, err := rpcReply([]byte(ev.data), id); ok || err != nil {
			return result, err
		}
	}
}
