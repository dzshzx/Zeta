package harnesscfg

import (
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// AgyPermActions 是 Antigravity CLI 权限引擎支持的 action(target) 动作集合，见官方 settings.json Schema 与 permissions 文档。
var AgyPermActions = []string{
	"command", "read_file", "write_file", "read_url",
	"execute_url", "download_url", "unsandboxed", "mcp",
}

var agyPermissions = newActionPermissionSpec(AgyCommonTools, AgyOtherTools, AgyBuiltinGroup, AgyPermActions)

type actionParsedRule struct {
	action    string
	target    string
	malformed bool
}

func parseActionRule(actions []string, rule string) actionParsedRule {
	open := strings.IndexByte(rule, '(')
	if open <= 0 || !strings.HasSuffix(rule, ")") {
		return actionParsedRule{malformed: true}
	}
	action := rule[:open]
	if !slices.Contains(actions, action) {
		return actionParsedRule{malformed: true}
	}
	target := rule[open+1 : len(rule)-1]
	if strings.TrimSpace(target) == "" {
		return actionParsedRule{malformed: true}
	}
	return actionParsedRule{action: action, target: target}
}

func actionRuleProblem(actions []string, rule string) error {
	switch {
	case strings.TrimSpace(rule) == "":
		return locales.Err("cfgRuleEmpty")
	case rule != strings.TrimSpace(rule):
		return locales.Err("cfgRuleSpaces")
	case strings.ContainsAny(rule, "\n\r\t"):
		return locales.Err("cfgRuleNewline")
	case parseActionRule(actions, rule).malformed:
		return locales.Err("cfgAgyRuleMalformed")
	}
	return nil
}

func actionWholeRule(action string) string         { return action + "(*)" }
func actionMcpServerRule(server string) string     { return "mcp(" + server + "/*)" }
func actionMcpToolRule(server, tool string) string { return "mcp(" + server + "/" + tool + ")" }

func actionToolState(actions []string, rs Rules, action string) ToolState {
	var st ToolState
	var whole []Behavior
	for _, r := range rs {
		p := parseActionRule(actions, r.Text)
		if p.malformed || p.action != action {
			continue
		}
		if p.target == "*" {
			whole = append(whole, r.Behavior)
		} else {
			st.Specific = append(st.Specific, r)
		}
	}
	st.Behavior = strongest(whole)
	return st
}

func actionServerState(actions []string, rs Rules, server string) ToolState {
	var st ToolState
	var whole []Behavior
	prefix := server + "/"
	for _, r := range rs {
		p := parseActionRule(actions, r.Text)
		if p.malformed || p.action != "mcp" {
			continue
		}
		switch {
		case p.target == prefix+"*" || p.target == server:
			whole = append(whole, r.Behavior)
		case strings.HasPrefix(p.target, prefix):
			st.Specific = append(st.Specific, r)
		}
	}
	own := strongest(whole)
	all := actionToolState(actions, rs, "mcp").Behavior
	combined := strongest([]Behavior{own, all})
	st.Behavior = combined
	st.Inherited = combined != "" && combined != own
	return st
}

func actionMcpToolOwn(actions []string, rs Rules, server, tool string) Behavior {
	target := server + "/" + tool
	var own []Behavior
	for _, r := range rs {
		p := parseActionRule(actions, r.Text)
		if !p.malformed && p.action == "mcp" && p.target == target {
			own = append(own, r.Behavior)
		}
	}
	return strongest(own)
}

func actionMcpToolState(actions []string, rs Rules, server, tool string) ToolState {
	ownB := actionMcpToolOwn(actions, rs, server, tool)
	srvB := actionServerState(actions, rs, server).Behavior
	combined := strongest([]Behavior{ownB, srvB})
	return ToolState{
		Behavior:  combined,
		Inherited: combined != "" && combined != ownB,
	}
}

func normalizeActionToolTarget(actions []string, tool string) (canonical string, match func(string) bool) {
	if slices.Contains(actions, tool) {
		canonical = actionWholeRule(tool)
		return canonical, func(rule string) bool {
			p := parseActionRule(actions, rule)
			return !p.malformed && p.action == tool && p.target == "*"
		}
	}
	p := parseActionRule(actions, tool)
	if !p.malformed && p.action == "mcp" && strings.HasSuffix(p.target, "/*") {
		srv := strings.TrimSuffix(p.target, "/*")
		return tool, func(rule string) bool {
			q := parseActionRule(actions, rule)
			return !q.malformed && q.action == "mcp" && (q.target == srv+"/*" || q.target == srv)
		}
	}
	return tool, func(rule string) bool { return rule == tool }
}

func actionWithTool(actions []string, s *object, tool string, b Behavior) error {
	canonical, matches := normalizeActionToolTarget(actions, tool)
	return editTables(s, func(t Behavior, list []any) []any {
		kept := slices.DeleteFunc(list, func(v any) bool { return matches(ruleText(v)) })
		if t == b {
			kept = append(kept, canonical)
		}
		return kept
	})
}

func actionGroupContains(actions []string, g PermissionGroup, rule string) bool {
	p := parseActionRule(actions, rule)
	if p.malformed {
		return false
	}
	if g.Server != "" {
		if p.action != "mcp" {
			return false
		}
		return p.target == g.Server || p.target == g.Server+"/*" || strings.HasPrefix(p.target, g.Server+"/")
	}
	for _, t := range g.Tools {
		action := strings.TrimSuffix(t, "(*)")
		if p.action == action {
			return true
		}
	}
	return false
}

// newActionPermissionSpec 按工具清单与允许动作表构造 action(target) 语法的权限适配器（Antigravity CLI 使用）。
func newActionPermissionSpec(common, other []ToolInfo, builtinGroup func() PermissionGroup, actions []string) *permissionSpec {
	allowed := slices.Clone(actions)
	return &permissionSpec{
		commonTools:   common,
		otherTools:    other,
		builtinGroup:  builtinGroup,
		ruleProblem:   func(rule string) error { return actionRuleProblem(allowed, rule) },
		ruleMalformed: func(rule string) bool { return parseActionRule(allowed, rule).malformed },
		wholeToolRule: actionWholeRule,
		mcpServerRule: actionMcpServerRule,
		mcpToolRule:   actionMcpToolRule,
		toolState:     func(rs Rules, action string) ToolState { return actionToolState(allowed, rs, action) },
		serverState:   func(rs Rules, server string) ToolState { return actionServerState(allowed, rs, server) },
		mcpToolState:  func(rs Rules, server, tool string) ToolState { return actionMcpToolState(allowed, rs, server, tool) },
		mcpToolOwn:    func(rs Rules, server, tool string) Behavior { return actionMcpToolOwn(allowed, rs, server, tool) },
		withTool:      func(o *object, tool string, b Behavior) error { return actionWithTool(allowed, o, tool, b) },
		groupContains: func(g PermissionGroup, rule string) bool { return actionGroupContains(allowed, g, rule) },
		groupToolKey:  func(tool string) string { return strings.TrimSuffix(tool, "(*)") },
		hasWholeTool: func(present []string, _ Behavior, action string) bool {
			return slices.ContainsFunc(present, func(r string) bool {
				p := parseActionRule(allowed, r)
				return !p.malformed && p.action == action && p.target == "*"
			})
		},
		hasWholeServer: func(present []string, _ Behavior, server string) bool {
			return slices.ContainsFunc(present, func(r string) bool {
				p := parseActionRule(allowed, r)
				return !p.malformed && p.action == "mcp" && (p.target == server+"/*" || p.target == server)
			})
		},
	}
}
