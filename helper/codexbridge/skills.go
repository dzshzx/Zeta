package codexbridge

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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

func (b *bridge) loadSkills() bool {
	params := map[string]any{}
	if strings.TrimSpace(b.opts.Cwd) != "" {
		params["cwds"] = []string{b.opts.Cwd}
	}
	raw, err := b.rpc.Call("skills/list", params)
	if err != nil {
		return false
	}
	skills, byName := parseSkillsList(raw)
	b.skillsMu.Lock()
	b.skills = skills
	b.skillByName = byName
	b.skillsMu.Unlock()
	return true
}

func (b *bridge) reloadSkillsAndEmit() {
	b.skillsReloadMu.Lock()
	defer b.skillsReloadMu.Unlock()
	if b.Closing.Load() || !b.loadSkills() {
		return
	}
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
			desc := fsutil.Squash(cmp.Or(ifaceDesc, strings.TrimSpace(s.ShortDescription), strings.TrimSpace(s.Description)))
			sk := codexSkill{Name: name, Description: desc, Path: path}
			byName[key] = sk
			ordered = append(ordered, sk)
		}
	}
	return ordered, byName
}

// buildCommandsList 汇总内置 / 命令与已启用技能：重名时内置命令占住 /name，同名技能仍可在 skillByName 中经 $name 调用。
func (b *bridge) buildCommandsList() []map[string]any {
	b.skillsMu.RLock()
	skills := append([]codexSkill(nil), b.skills...)
	b.skillsMu.RUnlock()

	cmds := make([]map[string]any, 0, len(builtinCodexCommands)+len(skills))
	for _, c := range builtinCodexCommands {
		cmds = append(cmds, map[string]any{
			"name":        c.Name,
			"description": c.Description,
		})
	}
	for _, s := range skills {
		if isBuiltinCodexCommand(strings.ToLower(s.Name)) {
			continue
		}
		cmds = append(cmds, map[string]any{
			"name":        s.Name,
			"description": s.Description,
			"kind":        "skill",
			"skillPath":   s.Path,
		})
	}
	return cmds
}

// appendMatchedSkills 扫描正文里的 /技能名 与 $技能名，把命中当前已启用技能且尚未记录的项追加到 dst。
// / 开头的内置命令名不作为技能注入，$ 开头允许显式命中同名技能。
func (b *bridge) appendMatchedSkills(dst []codexSkill, seen map[string]bool, text string) []codexSkill {
	tokens := sessionproto.ScanCommandTokens(text, true)
	if len(tokens) == 0 {
		return dst
	}
	b.skillsMu.RLock()
	byName := b.skillByName
	b.skillsMu.RUnlock()
	if len(byName) == 0 {
		return dst
	}
	for _, tok := range tokens {
		key := strings.ToLower(tok.Name)
		if tok.Trigger == '/' && isBuiltinCodexCommand(key) {
			continue
		}
		if sk, ok := byName[key]; ok && !seen[key] {
			seen[key] = true
			dst = append(dst, sk)
		}
	}
	return dst
}
