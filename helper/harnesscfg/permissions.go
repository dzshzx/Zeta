package harnesscfg

import (
	"regexp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

// Claude Code（2.1.327 实测）的工具权限：settings.json 的 permissions.allow / ask / deny 三张表（用户级，所有项目生效）。
// 改的时候只动那几条规则，permissions 里别的键（defaultMode 等）、表里别的规则和不认识的值原样留着。

// Behavior 是规则所在的表。
type Behavior string

const (
	Allow Behavior = "allow"
	Ask   Behavior = "ask"
	Deny  Behavior = "deny"
)

var behaviors = []Behavior{Deny, Ask, Allow}

// Rule 是一条规则和它所在的表。
type Rule struct {
	Behavior Behavior `json:"behavior"`
	Text     string   `json:"rule"`
}

// Rules 是读出来的规则（只取字符串，别的值留在文件里不动），按拒绝、询问、允许排，每张表里保持文件里的顺序。
type Rules []Rule

// Of 是一张表里的规则。
func (rs Rules) Of(b Behavior) []string {
	var out []string
	for _, r := range rs {
		if r.Behavior == b {
			out = append(out, r.Text)
		}
	}
	return out
}

// toolAliases 是 Claude Code 工具的旧名字，规则里写哪个都一样。
var toolAliases = map[string]string{
	"Task": "Agent", "KillShell": "TaskStop", "KillBash": "TaskStop", "ListPeers": "ListAgents", "Brief": "SendUserMessage",
}

func canonicalTool(name string) string {
	if a, ok := toolAliases[name]; ok {
		return a
	}
	return name
}

// parsedRule 是一条规则按 Claude Code 的写法拆开：工具 或 工具(参数)；括号不配对时 malformed，Claude Code 也不认。
type parsedRule struct {
	tool       string
	content    string
	hasContent bool
	malformed  bool
}

// whole：工具、工具()、工具(*) 都是整个工具（读写文件那几个工具在允许表里例外，见 wholeTool）。
func (p parsedRule) whole() bool {
	return !p.malformed && (!p.hasContent || p.content == "" || p.content == "*")
}

var rulePatternUnescaper = strings.NewReplacer(`\(`, "(", `\)`, ")", `\\`, `\`)

// SplitRulePattern 按工具权限规则语法拆解 `Tool` 或 `Tool(pattern)`：找第一个未转义的 `(` 与最后一个未转义的 `)`，
// 要求 `)` 在末尾且工具名内不含括号。括号未配对或格式非法时返回 ok=false。
func SplitRulePattern(rule string) (name, pattern string, hasPattern, ok bool) {
	if rule == "" {
		return "", "", false, false
	}
	if !strings.ContainsAny(rule, "()") {
		return rule, "", false, true
	}
	open, closeIdx := firstUnescaped(rule, '('), lastUnescaped(rule, ')')
	if open < 0 && closeIdx < 0 {
		return rule, "", false, true
	}
	if open <= 0 || closeIdx <= open || closeIdx != len(rule)-1 || strings.ContainsAny(rule[:open], "()") {
		return "", "", false, false
	}
	content := rulePatternUnescaper.Replace(rule[open+1 : closeIdx])
	return rule[:open], content, true, true
}

// parseRule 和 Claude Code 一样拆：第一个没转义的 ( 和最后一个没转义的 )，) 要在末尾，工具名里不能再有括号。
func parseRule(rule string) parsedRule {
	name, content, hasPattern, ok := SplitRulePattern(rule)
	if !ok {
		return parsedRule{tool: rule, malformed: true}
	}
	return parsedRule{tool: canonicalTool(name), content: content, hasContent: hasPattern}
}

func escapedAt(s string, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

func firstUnescaped(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c && !escapedAt(s, i) {
			return i
		}
	}
	return -1
}

func lastUnescaped(s string, c byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == c && !escapedAt(s, i) {
			return i
		}
	}
	return -1
}

// RuleProblem 是用户输入的一条规则有什么问题；没问题时为 nil。
func RuleProblem(rule string) error {
	switch {
	case strings.TrimSpace(rule) == "":
		return locales.Err("cfgRuleEmpty")
	case rule != strings.TrimSpace(rule):
		return locales.Err("cfgRuleSpaces")
	case strings.ContainsAny(rule, "\n\r\t"):
		return locales.Err("cfgRuleNewline")
	case parseRule(rule).malformed:
		return locales.Err("cfgRuleMalformed")
	}
	return nil
}

// RuleMalformed：括号不配对，Claude Code 认不出这条。
func RuleMalformed(rule string) bool { return parseRule(rule).malformed }

var errInvalidPermissions = locales.Err("cfgPermissionsInvalid", "path", harnessdef.Agy.Info().Files.Settings)

func (s *Store) wrapPermissionsErr(err error) error {
	if err == errInvalidPermissions {
		return locales.Err("cfgPermissionsInvalid", "path", s.settingsDisplayPath())
	}
	return err
}

func permissionsOf(s *object) (*object, error) {
	v, ok := s.get("permissions")
	if !ok {
		return nil, nil
	}
	p, isObj := v.(*object)
	if !isObj {
		return nil, errInvalidPermissions
	}
	return p, nil
}

func rulesOf(s *object) (Rules, error) {
	p, err := permissionsOf(s)
	if err != nil || p == nil {
		return nil, err
	}
	var out Rules
	for _, b := range behaviors {
		for _, r := range stringItems(p.vals[string(b)]) {
			out = append(out, Rule{b, r})
		}
	}
	return out, nil
}

func strongest(bs []Behavior) Behavior {
	for _, b := range behaviors {
		if slices.Contains(bs, b) {
			return b
		}
	}
	return ""
}

// workingDirStar：允许表里这几个读写文件的工具写成 工具(*) 或 工具() 时，Claude Code 只在工作目录里放行，不算整个工具；
// 拒绝、询问表里照样是整个工具。
var workingDirStar = []string{"Read", "Edit", "Write", "NotebookEdit", "Glob", "Grep", "LSP", "SendUserFile"}

func wholeTool(b Behavior, p parsedRule) bool {
	return p.whole() && !(b == Allow && p.hasContent && slices.Contains(workingDirStar, p.tool))
}

func matchesWhole(b Behavior, rule string, names []string) bool {
	p := parseRule(rule)
	return wholeTool(b, p) && slices.Contains(names, p.tool)
}

// ToolState 是一个工具（或一个 MCP 服务器）在权限页上的状态。
type ToolState struct {
	Behavior  Behavior `json:"behavior"`  // 整个工具的规则定下的结果；空是没写，按权限模式走
	Inherited bool     `json:"inherited"` // Behavior 来自整个 MCP 服务器的规则，不是这个工具自己的
	Specific  []Rule   `json:"specific"`  // 这个工具带参数的规则（比如 Bash(git push:*)）
}

// Tool 是一个内置工具（或 mcp__服务器__工具、整个服务器 mcp__服务器）整体的规则和它带参数的规则。
func (rs Rules) Tool(tool string) ToolState {
	names := []string{canonicalTool(tool)}
	var st ToolState
	var whole []Behavior
	for _, r := range rs {
		p := parseRule(r.Text)
		switch {
		case wholeTool(r.Behavior, p) && slices.Contains(names, p.tool):
			whole = append(whole, r.Behavior)
		case !p.malformed && !wholeTool(r.Behavior, p) && slices.Contains(names, p.tool):
			st.Specific = append(st.Specific, r)
		}
	}
	st.Behavior = strongest(whole)
	return st
}

// Server 是 MCP 服务器整体：mcp__服务器 和 mcp__服务器__* 是一回事。
func (rs Rules) Server(server string) ToolState {
	names := serverNames(server)
	var whole []Behavior
	for _, r := range rs {
		if matchesWhole(r.Behavior, r.Text, names) {
			whole = append(whole, r.Behavior)
		}
	}
	return ToolState{Behavior: strongest(whole)}
}

// McpTool 是 MCP 的一个工具：它自己的规则和整个服务器的规则一起算，取最严的。
func (rs Rules) McpTool(server, tool string) ToolState {
	own := rs.Tool(McpToolName(server, tool))
	whole := rs.Server(server).Behavior
	combined := strongest([]Behavior{own.Behavior, whole})
	own.Inherited = combined != "" && combined != own.Behavior
	own.Behavior = combined
	return own
}

func serverNames(server string) []string {
	n := McpServerName(server)
	return []string{n, n + "__*"}
}

var nonServerChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// McpServerName 是 MCP 服务器规范化前缀：mcp__服务器，服务器名里字母、数字、_、- 以外的字符换成 _。
func McpServerName(name string) string {
	return "mcp__" + nonServerChars.ReplaceAllString(name, "_")
}

// McpToolName 是 mcp__服务器__工具。
func McpToolName(server, tool string) string { return McpServerName(server) + "__" + tool }

// editTables 改 permissions 里的三张表：edit 拿到每张表（没有就是空的），返回新表；表没变就不动它。原来没有的表只在加了
// 规则时才建；原来有的表删空了留着 []，和 Claude Code 自己写的一样。
func editTables(s *object, edit func(b Behavior, list []any) []any) error {
	p, err := permissionsOf(s)
	if err != nil {
		return err
	}
	created := p == nil
	if created {
		p = newObject()
	}
	changed := false
	for _, b := range []Behavior{Allow, Ask, Deny} {
		before, had := p.get(string(b))
		list, isList := before.([]any)
		if had && !isList {
			return errInvalidPermissions
		}
		after := edit(b, slices.Clone(list))
		if compactJSON(after) == compactJSON(list) || (!had && len(after) == 0) {
			continue
		}
		p.set(string(b), after)
		changed = true
	}
	if changed && created {
		s.set("permissions", p)
	}
	return nil
}

func ruleText(v any) string {
	s, _ := v.(string)
	return s
}

func withRule(s *object, b Behavior, rule string) error {
	rs, err := rulesOf(s)
	if err != nil {
		return err
	}
	present := slices.Contains(rs.Of(b), rule)
	return editTables(s, func(t Behavior, list []any) []any {
		if t == b && present {
			return list
		}
		kept := slices.DeleteFunc(list, func(v any) bool { return ruleText(v) == rule })
		if t == b {
			kept = append(kept, rule)
		}
		return kept
	})
}

func withoutRule(s *object, b Behavior, rule string) error {
	return editTables(s, func(t Behavior, list []any) []any {
		if t != b {
			return list
		}
		return slices.DeleteFunc(list, func(v any) bool { return ruleText(v) == rule })
	})
}

var errRuleChanged = locales.Err("cfgRuleChanged")

func replaceRule(s *object, b Behavior, rule string, nb Behavior, nr string) error {
	rs, err := rulesOf(s)
	if err != nil {
		return err
	}
	if !slices.Contains(rs.Of(b), rule) {
		return errRuleChanged
	}
	if b != nb {
		if err := withoutRule(s, b, rule); err != nil {
			return err
		}
		return withRule(s, nb, nr)
	}
	return editTables(s, func(t Behavior, list []any) []any {
		if t != b {
			return slices.DeleteFunc(list, func(v any) bool { return ruleText(v) == nr })
		}
		replaced := false
		var out []any
		for _, v := range list {
			switch ruleText(v) {
			case rule:
				if !replaced {
					out = append(out, nr)
					replaced = true
				}
			case nr:
			default:
				out = append(out, v)
			}
		}
		return out
	})
}

// PermissionGroup 是一键开启、关闭的一组工具：内置工具（Tools，逐个写规则）或一个 MCP 服务器（Server，写整个服务器的规则）。
type PermissionGroup struct {
	Tools  []string `json:"tools,omitempty"`
	Server string   `json:"server,omitempty"`
}

// BulkChange 是一键开启、关闭要加、要删的规则，以及按客户端语言生成的确认弹窗摘要文案。
type BulkChange struct {
	Add     []Rule `json:"add"`
	Remove  []Rule `json:"remove"`
	Summary string `json:"summary,omitempty"`
}

// Empty：已经全是那个状态，没什么可改的。
func (c BulkChange) Empty() bool { return len(c.Add) == 0 && len(c.Remove) == 0 }

func (s *Store) requirePermissions() (*permissionSpec, error) {
	if s.spec.permissions == nil || !s.spec.Caps().PermissionRules {
		return nil, s.unsupportedConfigErr()
	}
	return s.spec.permissions, nil
}

// PermissionsQuery 是权限读写请求携带的视图与并发校验参数。
type PermissionsQuery struct {
	Cwd             string
	Server          string
	Tools           []string
	ExpectedVersion string
}

// permissionsVersion 根据持久化设置对象中的权限相关内容计算稳定的内容版本哈希，
// 跨 zeta-helper core 重启或交班保持不变，且修改非权限配置项（如默认模型）不触发误冲突。
func permissionsVersion(s *object) string {
	snap := newObject()
	if p, err := permissionsOf(s); err == nil && p != nil {
		perm := newObject()
		for _, b := range []Behavior{Allow, Ask, Deny} {
			if items := stringItems(p.vals[string(b)]); len(items) > 0 {
				perm.set(string(b), toAnySlice(items))
			}
		}
		if perm.len() > 0 {
			snap.set("permissions", perm)
		}
	}
	return sha256Hex([]byte(compactJSON(snap)))
}

// Permissions 读工具权限。
func (s *Store) Permissions() (Rules, error) {
	if _, err := s.requirePermissions(); err != nil {
		return nil, err
	}
	settings, err := s.readSettings()
	if err != nil {
		return nil, err
	}
	rs, err := rulesOf(settings)
	return rs, s.wrapPermissionsErr(err)
}

// ReadPermissionsView 读取规则、持久化内容版本并生成完整视图。
func (s *Store) ReadPermissionsView(q PermissionsQuery) (PermissionsView, error) {
	p, err := s.requirePermissions()
	if err != nil {
		return PermissionsView{}, err
	}
	settings, err := s.readSettings()
	if err != nil {
		return PermissionsView{}, err
	}
	rs, err := rulesOf(settings)
	if err != nil {
		return PermissionsView{}, s.wrapPermissionsErr(err)
	}
	return p.view(s, settings, rs, q.Cwd, q.Server, q.Tools), nil
}

func (s *Store) editPermissionsChecked(expectedVersion string, edit func(*object) error) (*object, Rules, error) {
	settings, err := s.updateSettings(func(o *object) error {
		if _, err := permissionsOf(o); err != nil {
			return err
		}
		if expectedVersion != "" && permissionsVersion(o) != expectedVersion {
			return locales.Err("cfgPermissionsConflict")
		}
		return edit(o)
	})
	if err != nil {
		return nil, nil, s.wrapPermissionsErr(err)
	}
	rs, err := rulesOf(settings)
	if err != nil {
		return nil, nil, s.wrapPermissionsErr(err)
	}
	return settings, rs, nil
}

func (s *Store) mutatePermissionsView(q PermissionsQuery, edit func(*permissionSpec, *object) error) (PermissionsView, error) {
	p, err := s.requirePermissions()
	if err != nil {
		return PermissionsView{}, err
	}
	settings, rs, err := s.editPermissionsChecked(q.ExpectedVersion, func(o *object) error {
		return edit(p, o)
	})
	if err != nil {
		return PermissionsView{}, err
	}
	return p.view(s, settings, rs, q.Cwd, q.Server, q.Tools), nil
}

// SetToolPermissionView 在文件锁与可选持久化版本校验下修改单个工具权限并返回最新视图。
func (s *Store) SetToolPermissionView(q PermissionsQuery, tool string, b Behavior) (PermissionsView, error) {
	if err := checkBehavior(b, true); err != nil {
		return PermissionsView{}, err
	}
	return s.mutatePermissionsView(q, func(p *permissionSpec, o *object) error {
		return p.withTool(o, tool, b)
	})
}

// AddPermissionRuleView 在文件锁与可选持久化版本校验下添加规则并返回最新视图。
func (s *Store) AddPermissionRuleView(q PermissionsQuery, r Rule) (PermissionsView, error) {
	return s.mutatePermissionsView(q, func(p *permissionSpec, o *object) error {
		if err := checkRuleFor(p, r); err != nil {
			return err
		}
		return withRule(o, r.Behavior, r.Text)
	})
}

// RemovePermissionRuleView 在文件锁与可选持久化版本校验下移除规则并返回最新视图。
func (s *Store) RemovePermissionRuleView(q PermissionsQuery, r Rule) (PermissionsView, error) {
	return s.mutatePermissionsView(q, func(_ *permissionSpec, o *object) error {
		return withoutRule(o, r.Behavior, r.Text)
	})
}

// ReplacePermissionRuleView 在文件锁与可选持久化版本校验下替换规则并返回最新视图。
func (s *Store) ReplacePermissionRuleView(q PermissionsQuery, old, nw Rule) (PermissionsView, error) {
	return s.mutatePermissionsView(q, func(p *permissionSpec, o *object) error {
		if err := checkRuleFor(p, nw); err != nil {
			return err
		}
		return replaceRule(o, old.Behavior, old.Text, nw.Behavior, nw.Text)
	})
}

// SetGroupPermissionView 在文件锁与可选持久化版本校验下批量开关一组工具并返回最新视图。
func (s *Store) SetGroupPermissionView(q PermissionsQuery, g PermissionGroup, enable bool) (PermissionsView, error) {
	return s.mutatePermissionsView(q, func(p *permissionSpec, o *object) error {
		return p.withBulk(o, g, enable)
	})
}

func checkBehavior(b Behavior, allowEmpty bool) error {
	if b == Allow || b == Ask || b == Deny || (allowEmpty && b == "") {
		return nil
	}
	return locales.Err("cfgUnknownBehavior", "behavior", string(b))
}

func checkRuleFor(p *permissionSpec, r Rule) error {
	if err := checkBehavior(r.Behavior, false); err != nil {
		return err
	}
	return p.ruleProblem(r.Text)
}

func toAnySlice(items []string) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}
