package chat

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// Command 是后端引擎上报的一个斜杠命令或技能（Kind 为 "skill" 表示技能，其余为内置或普通命令）。
type Command struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	ArgumentHint string `json:"argumentHint"`
	Kind         string `json:"kind,omitempty"`
}

// Slash 是输入框里光标前正在打的斜杠命令或技能触发词。
// 光标前那个词以触发符（/，启用 DollarSkillTrigger 时兼认 $）开头、在开头或空白后面就提示，句中空一格再打也算；
// 紧挨着别的字（「hello/co」「你好，/co」）或光标前已经打了空白时不提示。
type Slash struct {
	// Trigger 是触发字符（'/' 或 '$'）；零值按 '/' 处理。
	Trigger rune
	// Prefix 是触发符到光标的命令名前缀（小写）。
	Prefix string
	// Start、End 是选了命令要换掉的那一段（按字符）：从触发符到光标后面连着的命令名字符（isNameChar）为止。
	// 紧跟在后面的别的字（中文句子里没有空格）不算进去，留在原处。
	Start, End int
}

// TriggerChar 返回有效的触发字符（默认为 '/'）。
func (s Slash) TriggerChar() rune {
	if s.Trigger == '$' {
		return '$'
	}
	return '/'
}

// SlashAtFor 按工具 harness 找 text 里光标 caret（按字符）前正在打的命令或技能触发词；工具支持 DollarSkillTrigger 时同时识别 / 与 $。
func SlashAtFor(text string, caret int, harness string) (s Slash, ok bool) {
	r := []rune(text)
	if caret < 0 || caret > len(r) {
		return Slash{}, false
	}
	start := caret
	for start > 0 && !unicode.IsSpace(r[start-1]) {
		start--
	}
	if start == caret {
		return Slash{}, false
	}
	trigger := r[start]
	allowDollar := harnessdef.For(harness).Caps().DollarSkillTrigger
	if trigger != '/' && (!allowDollar || trigger != '$') {
		return Slash{}, false
	}
	end := caret
	for end < len(r) && isNameChar(r[end]) {
		end++
	}
	return Slash{
		Trigger: trigger,
		Prefix:  strings.ToLower(string(r[start+1 : caret])),
		Start:   start,
		End:     end,
	}, true
}

func isNameChar(c rune) bool { return sessionproto.IsCommandNameRune(c) }

// Complete 是选了命令 name 以后输入框里的字和光标：那一段换成「/name」，后面接着空白时用它、不然补一个空格，光标放在空格后面接着打参数。
// / 后面的字正好以 name 开头时整个名字一起换掉：名字里有命令名字符以外的字（中文名）、光标停在名字中间时不留下后半截。
func (s Slash) Complete(text, name string) (string, int) {
	r := []rune(text)
	end := s.End
	if strings.HasPrefix(string(r[s.Start+1:]), name) {
		end = max(end, s.Start+1+utf8.RuneCountInString(name))
	}
	rest := r[end:]
	ins := string(s.TriggerChar()) + name
	if len(rest) == 0 || !unicode.IsSpace(rest[0]) {
		ins += " "
		return string(r[:s.Start]) + ins + string(rest), s.Start + utf8.RuneCountInString(ins)
	}
	return string(r[:s.Start]) + ins + string(rest), s.Start + utf8.RuneCountInString(ins) + 1
}

func commandShortName(lowerName string) string {
	i := strings.LastIndexByte(lowerName, ':')
	if i < 0 {
		return ""
	}
	return lowerName[i+1:]
}

// Suggest 是要提示的命令：prefix 为空时保持原顺序；非空时按全名精确、短名精确（最后一个 : 后的子串）、
// 全名前缀、短名前缀、子串包含分 5 档稳定排序，每档内严格保持原有使用频次顺序。本地命令排在核心命令后，替代同名的核心项。
func Suggest(commands []Command, prefix string, local ...Command) []Command {
	prefix = strings.ToLower(prefix)
	if prefix == "" {
		out := make([]Command, 0, len(commands)+len(local))
		for _, c := range commands {
			if c.Name == "" || strings.HasPrefix(c.Name, "__") {
				continue
			}
			if !slices.ContainsFunc(local, func(l Command) bool { return strings.EqualFold(c.Name, l.Name) }) {
				out = append(out, c)
			}
		}
		for _, c := range local {
			if c.Name == "" || strings.HasPrefix(c.Name, "__") {
				continue
			}
			out = append(out, c)
		}
		return out
	}

	var tiers [5][]Command
	add := func(c Command) {
		name := strings.ToLower(c.Name)
		short := commandShortName(name)
		switch {
		case name == prefix:
			tiers[0] = append(tiers[0], c)
		case short != "" && short == prefix:
			tiers[1] = append(tiers[1], c)
		case strings.HasPrefix(name, prefix):
			tiers[2] = append(tiers[2], c)
		case short != "" && strings.HasPrefix(short, prefix):
			tiers[3] = append(tiers[3], c)
		case strings.Contains(name, prefix):
			tiers[4] = append(tiers[4], c)
		}
	}
	for _, c := range commands {
		if c.Name == "" || strings.HasPrefix(c.Name, "__") {
			continue
		}
		if !slices.ContainsFunc(local, func(l Command) bool { return strings.EqualFold(c.Name, l.Name) }) {
			add(c)
		}
	}
	for _, c := range local {
		if c.Name == "" || strings.HasPrefix(c.Name, "__") {
			continue
		}
		add(c)
	}
	total := len(tiers[0]) + len(tiers[1]) + len(tiers[2]) + len(tiers[3]) + len(tiers[4])
	out := make([]Command, 0, total)
	for _, t := range tiers {
		out = append(out, t...)
	}
	return out
}

// SuggestFor 按触发方式过滤候选命令：$ 仅列出技能且不追加本地设置命令，/ 列出全部命令与技能并按前缀/包含分档。
func SuggestFor(commands []Command, slash Slash, local ...Command) []Command {
	if slash.TriggerChar() == '$' {
		skills := make([]Command, 0, len(commands))
		for _, c := range commands {
			if c.Kind == "skill" {
				skills = append(skills, c)
			}
		}
		return Suggest(skills, slash.Prefix)
	}
	return Suggest(commands, slash.Prefix, local...)
}

const (
	ConfigCommand      = "config"
	PermissionsCommand = "permissions"
)

// SettingsCommandsFor 是对话所用工具 harness 的本地设置命令说明；仅工具支持工具权限表（Caps.PermissionRules）时包含 /permissions。
func SettingsCommandsFor(harness string) []Command {
	info := harnessdef.For(harness).Info()
	cmds := []Command{
		{Name: ConfigCommand, Description: locales.ChatSlashConfig(info.Names.Title)},
	}
	if info.Caps.PermissionRules {
		cmds = append(cmds, Command{Name: PermissionsCommand, Description: locales.ChatSlashPermissions()})
	}
	return cmds
}

// SettingsCommand 是 text 单独是哪条设置命令（前后的空白不算），不是时为空。
func SettingsCommand(text string) string {
	switch text = strings.TrimSpace(text); text {
	case "/" + ConfigCommand, "/" + PermissionsCommand:
		return text[1:]
	}
	return ""
}

// SettingsCommandFor 是 text 在工具 harness 下单独对应的本地设置命令；工具不支持工具权限表时不拦截 /permissions。
func SettingsCommandFor(harness, text string) string {
	cmd := SettingsCommand(text)
	if cmd == PermissionsCommand && !harnessdef.For(harness).Info().Caps.PermissionRules {
		return ""
	}
	return cmd
}
