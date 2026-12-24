package harnesscfg

import (
	"cmp"
	"context"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// McpServer 是给界面看的一个 MCP 服务器：密钥都只说有没有，不带值。
type McpServer struct {
	Name       string    `json:"name"`
	Scope      string    `json:"scope"`   // user、local、project、plugin
	Type       string    `json:"type"`    // http、sse、stdio、ws…
	URL        string    `json:"url"`     // 查询参数的值、用户名密码已经抹掉
	Command    string    `json:"command"` //
	Args       []string  `json:"args"`    // 像是密钥的参数已经换成“…”
	EnvKeys    []string  `json:"envKeys"`
	HeaderKeys []string  `json:"headerKeys"` // Authorization 之外的请求头
	Bearer     bool      `json:"bearer"`
	AuthHeader bool      `json:"authHeader"`
	OAuth      bool      `json:"oauth"`
	ShadowedBy string    `json:"shadowedBy"`         // 同名的服务器在优先级更高的范围里也有
	Disabled   bool      `json:"disabled,omitempty"` // 在当前项目中被禁用
	State      *McpState `json:"state,omitempty"`    // 配置层即可确定的展示终态（如被同名高优先级服务器遮蔽）；其余由健康检查给出
}

// McpState 是健康检查报的一个服务器的状态。
type McpState struct {
	State string `json:"state"` // connected、partial、failed、auth、pending、rejected、disabled、unchecked、unconfigured、unknown
	Issue string `json:"issue"` // 原因，网址换成了“…”
}

// McpStatus 是健康检查的结果；Servers 的键是 McpStatusKey。
type McpStatus struct {
	Servers map[string]McpState `json:"servers"`
}

// McpStatusKey 是一个服务器在 McpStatus.Servers 里的键。
func McpStatusKey(scope, name string) string { return scope + "/" + name }

// mcpScopes 按优先级排：同名时 local 生效，其次 project，最后 user。
var mcpScopes = []string{"local", "project", "user"}

type mcpEntry struct {
	name, scope string
	config      *object
	disabled    bool
}

func (e mcpEntry) String() string { return "mcpEntry(" + e.scope + "/" + e.name + ")" }

func (e mcpEntry) typ() string {
	if t, ok := e.config.str("type"); ok {
		return t
	}
	if _, ok := e.config.get("command"); ok {
		return "stdio"
	}
	return "http"
}

var (
	serverNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	mcpEnvKeyPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	mcpEnvLinePattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)
	secretArg         = regexp.MustCompile(`(?i)(key|token|secret|password|passwd|auth|bearer|credential)`)
	tokenLike         = regexp.MustCompile(`^(sk|ghp|gho|ghs|github_pat|xox[a-z]|AKIA)[-_A-Za-z0-9]{12,}$`)
	urlPattern        = regexp.MustCompile(`https?://\S+`)
	varRef            = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)
)

// ValidMcpName：字母、数字、下划线和连字符，最长 64。
func ValidMcpName(name string) bool { return serverNamePattern.MatchString(name) }

// SplitMcpArgs 把命令行参数文本拆成参数列表：空白分隔，单双引号内的空白保留。
func SplitMcpArgs(line string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	has := false
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, has = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if has || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// ParseMcpEnvText 解析多行环境变量文本（每行 KEY=VALUE，空行忽略）；格式不对时返回本地化报错。
func ParseMcpEnvText(text string) (map[string]string, error) {
	out := map[string]string{}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := mcpEnvLinePattern.FindStringSubmatch(line)
		if m == nil {
			return nil, locales.Err("cfgMcpEnvInvalid")
		}
		out[m[1]] = m[2]
	}
	return out, nil
}

func mcpScopeMsg(scope string) any {
	switch scope {
	case "user":
		return locales.M("cfgMcpScopeUser")
	case "local":
		return locales.M("cfgMcpScopeLocal")
	case "project":
		return locales.M("cfgMcpScopeProject")
	case "plugin":
		return locales.M("cfgMcpScopePlugin")
	default:
		return scope
	}
}

func shadowedMcpState(shadowedBy, lang string) McpState {
	return McpState{
		State: "shadowed",
		Issue: locales.M("cfgMcpShadowedBy", "scope", mcpScopeMsg(shadowedBy)).In(lang),
	}
}

func applyShadowedMcpStates(entries []mcpEntry, lang string, st *McpStatus) {
	if st.Servers == nil {
		st.Servers = map[string]McpState{}
	}
	for _, e := range entries {
		if w := mcpWinner(entries, e.name); w != nil && w.scope != e.scope {
			st.Servers[McpStatusKey(e.scope, e.name)] = shadowedMcpState(w.scope, lang)
		}
	}
}

func (s *Store) mcpEntries(cwd string) []mcpEntry {
	entries, _ := s.scanMcp(cwd)
	return entries
}

func (s *Store) scanMcp(cwd string) ([]mcpEntry, error) {
	return s.spec.mcp.scan(s, cwd)
}

// McpServers 列出配置里的服务器。cwd 是默认工作目录（空是家目录）。
func (s *Store) McpServers(cwd string) ([]McpServer, error) {
	entries, err := s.scanMcp(cwd)
	if err != nil {
		return nil, err
	}
	out := make([]McpServer, len(entries))
	for i, e := range entries {
		out[i] = describeMcp(e, entries, s.lang)
	}
	return out, nil
}

func describeMcp(e mcpEntry, all []mcpEntry, lang string) McpServer {
	cfg := e.config
	s := McpServer{Name: e.name, Scope: e.scope, Type: e.typ(), OAuth: cfg.obj("oauth") != nil, Disabled: e.disabled, EnvKeys: []string{}, HeaderKeys: []string{}}
	u, _ := cfg.str("url")
	s.URL = maskedURL(u)
	s.Command, _ = cfg.str("command")
	s.Args = maskedArgs(argStrings(cfg))
	if env := cfg.obj("env"); env != nil {
		s.EnvKeys = slices.Sorted(slices.Values(env.keys))
	}
	if headers := cfg.obj("headers"); headers != nil {
		for _, k := range headers.keys {
			if !strings.EqualFold(k, "authorization") {
				s.HeaderKeys = append(s.HeaderKeys, k)
				continue
			}
			s.AuthHeader = true
			v, _ := headers.str(k)
			s.Bearer = len(strings.TrimSpace(v)) >= 7 && strings.EqualFold(strings.TrimSpace(v)[:7], "bearer ")
		}
		slices.Sort(s.HeaderKeys)
	}
	if w := mcpWinner(all, e.name); w != nil && w.scope != e.scope {
		s.ShadowedBy = w.scope
		st := shadowedMcpState(w.scope, lang)
		s.State = &st
	}
	return s
}

func argStrings(cfg *object) []string {
	list, _ := cfg.vals["args"].([]any)
	out := make([]string, 0, len(list))
	for _, a := range list {
		if s, ok := a.(string); ok {
			out = append(out, s)
		} else {
			out = append(out, compactJSON(a))
		}
	}
	return out
}

func mcpWinner(entries []mcpEntry, name string) *mcpEntry {
	for _, scope := range mcpScopes {
		for i := range entries {
			if entries[i].name == name && entries[i].scope == scope {
				return &entries[i]
			}
		}
	}
	return nil
}

func maskedURL(raw string) string {
	if raw == "" {
		return raw
	}
	before, _, _ := strings.Cut(raw, "?")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return before
	}
	var b strings.Builder
	b.WriteString(u.Scheme + "://")
	if u.User != nil {
		b.WriteString("…@")
	}
	b.WriteString(u.Host + u.EscapedPath())
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, p := range parts {
			if k, _, ok := strings.Cut(p, "="); ok {
				parts[i] = k + "=…"
			}
		}
		b.WriteString("?" + strings.Join(parts, "&"))
	}
	return b.String()
}

func maskedArgs(args []string) []string {
	out := make([]string, 0, len(args))
	hideNext := false
	for _, a := range args {
		k, _, hasValue := strings.Cut(a, "=")
		switch {
		case hideNext:
			out = append(out, "…")
			hideNext = false
		case strings.HasPrefix(a, "-") && hasValue && secretArg.MatchString(k):
			out = append(out, k+"=…")
		case strings.HasPrefix(a, "-") && secretArg.MatchString(a):
			out = append(out, a)
			hideNext = true
		case tokenLike.MatchString(a):
			out = append(out, "…")
		default:
			out = append(out, a)
		}
	}
	return out
}

// McpStatus 逐个连接做健康检查。
func (s *Store) McpStatus(ctx context.Context, cwd string) (McpStatus, error) {
	return s.spec.mcp.status(s, ctx, cwd)
}

func mask(text string, secrets []string) string {
	s := slices.Clone(secrets)
	slices.SortFunc(s, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, secret := range s {
		if len(secret) >= 4 {
			text = strings.ReplaceAll(text, secret, "…")
		}
	}
	return text
}

func secretsOf(cfg *object) []string {
	var out []string
	if h := cfg.obj("headers"); h != nil {
		for _, k := range h.keys {
			if v, ok := h.str(k); ok {
				out = append(out, v, strings.TrimPrefix(v, "Bearer "))
			}
		}
	}
	if env := cfg.obj("env"); env != nil {
		for _, k := range env.keys {
			if v, ok := env.str(k); ok {
				out = append(out, v)
			}
		}
	}
	for _, a := range stringItems(cfg.vals["args"]) {
		if len(a) >= 12 {
			out = append(out, a)
		}
	}
	return out
}

func (s *Store) addJSON(ctx context.Context, cwd, scope, name string, cfg *object) error {
	return s.spec.mcp.addJSON(s, ctx, cwd, scope, name, cfg)
}

func (s *Store) addServer(ctx context.Context, name string, cfg *object) error {
	if !ValidMcpName(name) {
		return locales.Err("cfgMcpBadName")
	}
	entries, err := s.scanMcp(s.Home())
	if err != nil {
		return err
	}
	if slices.ContainsFunc(entries, func(e mcpEntry) bool { return e.name == name && e.scope == "user" }) {
		return locales.Err("cfgMcpExists", "name", name)
	}
	return s.addJSON(ctx, s.Home(), "user", name, cfg)
}

func bearerValue(token string) string {
	t := strings.TrimSpace(token)
	if len(t) >= 7 && strings.EqualFold(t[:7], "bearer ") {
		return t
	}
	return "Bearer " + t
}

// validateMCPHTTPURL 按 agy 1.6.4 口径校验规范 http/https MCP 地址：
// 必须为小写 http:// 或 https://，禁止空白/控制字符、内嵌凭据、空端口、越界端口与非 ASCII 主机名。
func validateMCPHTTPURL(raw string) bool {
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return false
	}
	for i := range len(raw) {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" {
		return false
	}
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	host := u.Hostname()
	if host == "" {
		return false
	}
	for i := range len(host) {
		if host[i] <= 0x20 || host[i] >= 0x7f {
			return false
		}
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}

// AddHTTPServer 加一个 HTTP 或 SSE（typ）服务器到用户配置（所有项目可用）。
func (s *Store) AddHTTPServer(ctx context.Context, name, typ, rawURL, token string) error {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if !ValidMcpName(name) {
		return locales.Err("cfgMcpBadName")
	}
	if !validateMCPHTTPURL(rawURL) {
		return locales.Err("cfgMcpURLInvalid")
	}
	cfg := newObject()
	cfg.set("type", typ)
	cfg.set("url", rawURL)
	if strings.TrimSpace(token) != "" {
		h := newObject()
		h.set("Authorization", bearerValue(token))
		cfg.set("headers", h)
	}
	return s.addServer(ctx, name, cfg)
}

// AddStdioServer 加一个命令行（stdio）服务器到用户配置。env 的顺序按键排。
func (s *Store) AddStdioServer(ctx context.Context, name, command string, args []string, env map[string]string) error {
	name = strings.TrimSpace(name)
	command = strings.TrimSpace(command)
	if !ValidMcpName(name) {
		return locales.Err("cfgMcpBadName")
	}
	if command == "" {
		return locales.Err("cfgMcpCommandMissing")
	}
	for k := range env {
		if !mcpEnvKeyPattern.MatchString(k) {
			return locales.Err("cfgMcpEnvInvalid")
		}
	}
	cfg := newObject()
	cfg.set("type", "stdio")
	cfg.set("command", command)
	list := make([]any, len(args))
	for i, a := range args {
		list[i] = a
	}
	cfg.set("args", list)
	if len(env) > 0 {
		e := newObject()
		for _, k := range slices.Sorted(maps.Keys(env)) {
			e.set(k, env[k])
		}
		cfg.set("env", e)
	}
	return s.addServer(ctx, name, cfg)
}

// RemoveMcp 删掉一个服务器。
func (s *Store) RemoveMcp(ctx context.Context, scope, name, cwd string) error {
	if !slices.Contains(mcpScopes, scope) {
		return locales.Err("cfgMcpBadScope")
	}
	return s.spec.mcp.remove(s, ctx, scope, name, cwd)
}

func (s *Store) entry(scope, name, cwd string) (mcpEntry, error) {
	entries, err := s.scanMcp(cwd)
	if err != nil {
		return mcpEntry{}, err
	}
	for _, e := range entries {
		if e.name == name && e.scope == scope {
			return e, nil
		}
	}
	return mcpEntry{}, locales.Err("cfgMcpNotFound")
}

// SetMcpToken 换掉 Bearer Token；空串是去掉身份认证。
func (s *Store) SetMcpToken(ctx context.Context, scope, name, cwd, token string) error {
	if scope != "user" && scope != "local" {
		return locales.Err("cfgMcpNotEditable")
	}
	return s.spec.mcp.setToken(s, ctx, scope, name, cwd, token)
}

func withToken(cfg *object, token string) *object {
	out := cloneObject(cfg)
	headers := newObject()
	if h := cfg.obj("headers"); h != nil {
		headers = cloneObject(h)
	}
	for _, k := range slices.Clone(headers.keys) {
		if strings.EqualFold(k, "authorization") {
			headers.del(k)
		}
	}
	if strings.TrimSpace(token) != "" {
		headers.set("Authorization", bearerValue(token))
	}
	if headers.len() == 0 {
		out.del("headers")
	} else {
		out.set("headers", headers)
	}
	return out
}

func cloneObject(o *object) *object {
	out := newObject()
	for _, k := range o.keys {
		out.set(k, o.vals[k])
	}
	return out
}
