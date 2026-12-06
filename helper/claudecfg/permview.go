package claudecfg

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 工具权限页要显示的，都在这边按规则算好：界面只画，不另写一份规则的解析。

// PermissionsView 是工具权限页的内容。
type PermissionsView struct {
	Version     string       `json:"version,omitempty"` // 持久化权限配置内容的稳定版本哈希，写回时可作并发校验
	Rules       []RuleView   `json:"rules"`             // 全部规则，按拒绝、询问、允许排
	Builtin     []ToolView   `json:"builtin"`           // 内置工具，常用的在前，More 的收在“更多内置工具”里
	BuiltinBulk BulkPair     `json:"builtinBulk"`       // 内置工具一键开启、关闭会加、删的规则
	Servers     []ServerView `json:"servers"`           // 配置里的 MCP 服务器（同名的只列一次）
	ServerTools []ToolView   `json:"serverTools"`       // 请求里给了 server 和 tools 时，那个服务器的每个工具
	// Focus 是请求里给的 server 整体的设置（同 Servers 的一项）；不在配置里的服务器（比如手机版自己接的 phone）也有，Scope 为空。没给 server 时为 null
	Focus *ServerView `json:"focus"`
	// AutoMode 是 settings.json 顶层 autoMode 规则集（仅 Claude Code）。
	AutoMode *AutoModeConfig `json:"autoMode,omitempty"`
	// AdditionalDirectories 是 permissions.additionalDirectories（仅 Claude Code）。
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
	// DisableBypassPermissionsMode 是 permissions.disableBypassPermissionsMode（仅 Claude Code）。
	DisableBypassPermissionsMode string `json:"disableBypassPermissionsMode,omitempty"`
}

// RuleView 是一条规则；Malformed 是括号不配对，工具认不出它。
type RuleView struct {
	Rule
	Malformed bool `json:"malformed"`
}

// ToolView 是一个工具一行。State 是生效的状态（MCP 工具算上整个服务器的设置）；Own 是它自己那条规则，下拉里显示的是它，
// 改的时候把 Rule 交给 SetToolPermission。
type ToolView struct {
	ToolInfo
	Rule  string    `json:"rule"`
	Own   Behavior  `json:"own"`
	More  bool      `json:"more"`
	State ToolState `json:"state"`
}

// BulkPair 是一组工具一键开启、关闭各会加、删的规则；空的说明已经全是那个状态。
type BulkPair struct {
	Enable  BulkChange `json:"enable"`
	Disable BulkChange `json:"disable"`
}

// ServerView 是一个 MCP 服务器整体的设置。
type ServerView struct {
	Name  string    `json:"name"`
	Rule  string    `json:"rule"` // 整个服务器的规则名（Claude 为 mcp__服务器，agy 为 mcp(服务器/*)）
	Scope string    `json:"scope"`
	OAuth bool      `json:"oauth"`
	State ToolState `json:"state"`
	Bulk  BulkPair  `json:"bulk"`
}

// permissionSpec 是原生支持工具权限表（permissions.allow/ask/deny）的引擎的规则语法、工具表与视图适配器。
// 权限视图构造与批量规则计算均按这里的参数运行，不硬编码某一引擎的工具清单或动作表。
type permissionSpec struct {
	commonTools  []ToolInfo
	otherTools   []ToolInfo
	builtinGroup func() PermissionGroup

	ruleProblem    func(rule string) error
	ruleMalformed  func(rule string) bool
	wholeToolRule  func(tool string) string
	mcpServerRule  func(server string) string
	mcpToolRule    func(server, tool string) string
	toolState      func(rs Rules, tool string) ToolState
	serverState    func(rs Rules, server string) ToolState
	mcpToolState   func(rs Rules, server, tool string) ToolState
	mcpToolOwn     func(rs Rules, server, tool string) Behavior
	withTool       func(o *object, tool string, b Behavior) error
	groupContains  func(g PermissionGroup, rule string) bool
	groupToolKey   func(tool string) string
	hasWholeTool   func(present []string, target Behavior, toolKey string) bool
	hasWholeServer func(present []string, target Behavior, server string) bool
	fillExtras     func(settings *object, v *PermissionsView)
}

func emptyPermissionsView() PermissionsView {
	return PermissionsView{
		Rules:       []RuleView{},
		Builtin:     []ToolView{},
		Servers:     []ServerView{},
		ServerTools: []ToolView{},
	}
}

func behaviorLocaleMsg(b Behavior) locales.Msg {
	switch b {
	case Allow:
		return locales.M("cfgBehaviorAllow")
	case Ask:
		return locales.M("cfgBehaviorAsk")
	default:
		return locales.M("cfgBehaviorDeny")
	}
}

// formatBulkSummary 生成一键开启/关闭确认弹窗的本地化摘要文案，三端直接展示不再各自拼接。
func formatBulkSummary(ch BulkChange, warnNoTools bool, toolName, lang string) string {
	if ch.Empty() {
		return ""
	}
	sep := locales.M("listSeparator").In(lang)
	order := []Behavior{Allow, Ask, Deny}
	var lines []string
	appendLines := func(add bool, rules []Rule) {
		for _, be := range order {
			var texts []string
			for _, r := range rules {
				if r.Behavior == be {
					texts = append(texts, r.Text)
				}
			}
			if len(texts) == 0 {
				continue
			}
			joined := strings.Join(texts, sep)
			var msg locales.Msg
			if add {
				msg = locales.M("cfgPermBulkAdd", "count", len(texts), "behavior", behaviorLocaleMsg(be), "rules", joined)
			} else {
				msg = locales.M("cfgPermBulkRemove", "count", len(texts), "behavior", behaviorLocaleMsg(be), "rules", joined)
			}
			lines = append(lines, msg.In(lang))
		}
	}
	appendLines(true, ch.Add)
	appendLines(false, ch.Remove)
	out := strings.Join(lines, "\n")
	if warnNoTools {
		warn := locales.M("cfgPermNoToolsWarning", "tool", toolName).In(lang)
		if out != "" {
			out += "\n\n" + warn
		} else {
			out = warn
		}
	}
	return out
}

// bulk 按当前引擎的语法与工具分组，计算整组开启（设为允许）或关闭（设为拒绝）要加、要删的规则。
func (p *permissionSpec) bulk(rs Rules, g PermissionGroup, enable bool) BulkChange {
	target, keep := Deny, Deny
	if enable {
		target, keep = Allow, Allow
	}
	var ch BulkChange
	for _, r := range rs {
		if r.Behavior != keep && p.groupContains(g, r.Text) && !slices.Contains(ch.Remove, r) {
			ch.Remove = append(ch.Remove, r)
		}
	}
	present := rs.Of(target)
	if g.Server != "" {
		if !p.hasWholeServer(present, target, g.Server) {
			ch.Add = append(ch.Add, Rule{target, p.mcpServerRule(g.Server)})
		}
		return ch
	}
	var seen []string
	for _, t := range g.Tools {
		key := p.groupToolKey(t)
		if slices.Contains(seen, key) {
			continue
		}
		seen = append(seen, key)
		if !p.hasWholeTool(present, target, key) {
			ch.Add = append(ch.Add, Rule{target, p.wholeToolRule(key)})
		}
	}
	return ch
}

func (p *permissionSpec) bulkPair(s *Store, rs Rules, g PermissionGroup) BulkPair {
	en := p.bulk(rs, g, true)
	dis := p.bulk(rs, g, false)
	en.Summary = formatBulkSummary(en, false, s.spec.DisplayName(), s.lang)
	dis.Summary = formatBulkSummary(dis, g.Server == "", s.spec.DisplayName(), s.lang)
	return BulkPair{Enable: en, Disable: dis}
}

func (p *permissionSpec) withBulk(s *object, g PermissionGroup, enable bool) error {
	rs, err := rulesOf(s)
	if err != nil {
		return err
	}
	ch := p.bulk(rs, g, enable)
	if ch.Empty() {
		return nil
	}
	return editTables(s, func(t Behavior, list []any) []any {
		kept := slices.DeleteFunc(list, func(v any) bool { return slices.Contains(ch.Remove, Rule{t, ruleText(v)}) })
		for _, r := range ch.Add {
			if r.Behavior == t {
				kept = append(kept, r.Text)
			}
		}
		return kept
	})
}

func (p *permissionSpec) view(s *Store, settings *object, rs Rules, cwd, server string, tools []string) PermissionsView {
	v := emptyPermissionsView()
	if settings != nil {
		v.Version = permissionsVersion(settings)
	}
	if p.fillExtras != nil {
		p.fillExtras(settings, &v)
	}
	for _, r := range rs {
		v.Rules = append(v.Rules, RuleView{r, p.ruleMalformed(r.Text)})
	}
	for i, t := range append(slices.Clone(p.commonTools), p.otherTools...) {
		st := p.toolState(rs, t.Name)
		v.Builtin = append(v.Builtin, ToolView{
			ToolInfo: t.in(s.lang),
			Rule:     p.wholeToolRule(t.Name),
			Own:      st.Behavior,
			More:     i >= len(p.commonTools),
			State:    st,
		})
	}
	v.BuiltinBulk = p.bulkPair(s, rs, p.builtinGroup())
	var seen []string
	for _, e := range s.mcpEntries(cwd) {
		if slices.Contains(seen, e.name) {
			continue
		}
		seen = append(seen, e.name)
		v.Servers = append(v.Servers, ServerView{
			Name:  e.name,
			Rule:  p.mcpServerRule(e.name),
			Scope: e.scope,
			OAuth: e.config.obj("oauth") != nil,
			State: p.serverState(rs, e.name),
			Bulk:  p.bulkPair(s, rs, PermissionGroup{Server: e.name}),
		})
	}
	if server != "" {
		focus := ServerView{
			Name:  server,
			Rule:  p.mcpServerRule(server),
			State: p.serverState(rs, server),
			Bulk:  p.bulkPair(s, rs, PermissionGroup{Server: server}),
		}
		if i := slices.IndexFunc(v.Servers, func(sv ServerView) bool { return sv.Name == server }); i >= 0 {
			focus = v.Servers[i]
		}
		v.Focus = &focus
		for _, t := range tools {
			rule := p.mcpToolRule(server, t)
			v.ServerTools = append(v.ServerTools, ToolView{
				ToolInfo: ToolInfo{Name: t},
				Rule:     rule,
				Own:      p.mcpToolOwn(rs, server, t),
				State:    p.mcpToolState(rs, server, t),
			})
		}
	}
	return v
}

// PermissionsView 把规则 rs 摊成页面：cwd 是默认工作目录（列 MCP 服务器用，空是家目录）；server 不空时另算它整体的设置和它的 tools。
// 不支持工具权限表的引擎返回空视图。
func (s *Store) PermissionsView(rs Rules, cwd, server string, tools []string) PermissionsView {
	if s.spec.permissions == nil || !s.spec.Caps().PermissionRules {
		return emptyPermissionsView()
	}
	return s.spec.permissions.view(s, s.lenientSettings(), rs, cwd, server, tools)
}
