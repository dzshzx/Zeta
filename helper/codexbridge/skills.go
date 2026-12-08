package codexbridge

import (
	"cmp"
	"encoding/json"
	"strings"
	"unicode"
)

type codexSkill struct {
	Name        string
	Description string
	Path        string
}

var builtinCodexCommands = []struct {
	Name        string
	Description string
}{
	{Name: "compact", Description: "Compact conversation context"},
	{Name: "review", Description: "Run code review on current changes"},
	{Name: "clear", Description: "Clear conversation and start a new thread"},
}

func isBuiltinCodexCommand(lowerName string) bool {
	for _, c := range builtinCodexCommands {
		if c.Name == lowerName {
			return true
		}
	}
	return false
}

func (b *bridge) loadSkills() {
	params := map[string]any{}
	if strings.TrimSpace(b.opts.Cwd) != "" {
		params["cwds"] = []string{b.opts.Cwd}
	}
	raw, err := b.rpc.Call("skills/list", params)
	if err != nil {
		return
	}
	skills, byName := parseSkillsList(raw)
	b.skillsMu.Lock()
	b.skills = skills
	b.skillByName = byName
	b.skillsMu.Unlock()
}

func (b *bridge) reloadSkillsAndEmit() {
	if b.Closing.Load() {
		return
	}
	b.loadSkills()
	cmds := b.buildCommandsList()
	b.PostToLoop(func() {
		if b.Closing.Load() {
			return
		}
		b.Emit(map[string]any{
			"type":     "system",
			"subtype":  "commands_updated",
			"commands": cmds,
		})
	})
}

func parseSkillsList(raw json.RawMessage) ([]codexSkill, map[string]codexSkill) {
	var res struct {
		Data []struct {
			Skills []struct {
				Name             string `json:"name"`
				Description      string `json:"description"`
				ShortDescription string `json:"shortDescription"`
				Path             string `json:"path"`
				Enabled          bool   `json:"enabled"`
				Interface        *struct {
					ShortDescription string `json:"shortDescription"`
				} `json:"interface"`
			} `json:"skills"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return nil, nil
	}
	byName := map[string]codexSkill{}
	var ordered []codexSkill
	for _, entry := range res.Data {
		for _, s := range entry.Skills {
			name := strings.TrimSpace(s.Name)
			path := strings.TrimSpace(s.Path)
			if !s.Enabled || name == "" || path == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, exists := byName[key]; exists {
				continue
			}
			ifaceDesc := ""
			if s.Interface != nil {
				ifaceDesc = strings.TrimSpace(s.Interface.ShortDescription)
			}
			desc := singleLineText(cmp.Or(ifaceDesc, strings.TrimSpace(s.ShortDescription), strings.TrimSpace(s.Description)))
			sk := codexSkill{Name: name, Description: desc, Path: path}
			byName[key] = sk
			ordered = append(ordered, sk)
		}
	}
	return ordered, byName
}

func singleLineText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// buildCommandsList 汇总内置 / 命令与已启用技能：重名时内置命令占住 /name，同名技能仍可在 skillByName 中经 $name 调用。
func (b *bridge) buildCommandsList() []map[string]any {
	b.skillsMu.RLock()
	skills := append([]codexSkill(nil), b.skills...)
	b.skillsMu.RUnlock()

	cmds := make([]map[string]any, 0, len(builtinCodexCommands)+len(skills))
	seen := make(map[string]bool, len(builtinCodexCommands)+len(skills))
	for _, c := range builtinCodexCommands {
		seen[c.Name] = true
		cmds = append(cmds, map[string]any{
			"name":        c.Name,
			"description": c.Description,
		})
	}
	for _, s := range skills {
		key := strings.ToLower(s.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		item := map[string]any{
			"name":        s.Name,
			"description": s.Description,
			"kind":        "skill",
			"skillPath":   s.Path,
		}
		cmds = append(cmds, item)
	}
	return cmds
}

// matchSkillsInText 扫描正文里的 /技能名 与 $技能名，返回命中当前已启用技能的有序去重列表。
// 后面紧跟 '/' 时视为文件路径跳过；/ 开头的内置命令名不作为技能注入，$ 开头允许显式命中同名技能。
func (b *bridge) matchSkillsInText(text string) []codexSkill {
	b.skillsMu.RLock()
	byName := b.skillByName
	b.skillsMu.RUnlock()
	if len(byName) == 0 || text == "" {
		return nil
	}
	r := []rune(text)
	seen := map[string]bool{}
	var out []codexSkill
	for i := 0; i < len(r); i++ {
		if r[i] != '/' && r[i] != '$' {
			continue
		}
		if i > 0 && !unicode.IsSpace(r[i-1]) {
			continue
		}
		j := i + 1
		for j < len(r) && isSkillNameRune(r[j]) {
			j++
		}
		if j == i+1 || (j < len(r) && r[j] == '/') {
			continue
		}
		key := strings.ToLower(string(r[i+1 : j]))
		if r[i] == '/' && isBuiltinCodexCommand(key) {
			i = j - 1
			continue
		}
		if sk, ok := byName[key]; ok && !seen[key] {
			seen[key] = true
			out = append(out, sk)
		}
		i = j - 1
	}
	return out
}

func isSkillNameRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_:.", c)
}
