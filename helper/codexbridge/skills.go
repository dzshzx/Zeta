package codexbridge

import (
	"cmp"
	"encoding/json"
	"maps"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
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
		b.emitBus(bridgeproto.Header{}, bridgeproto.CommandsUpdatedBody{Commands: cmds})
	})
}

// parseSkillsList 给出启用的技能，以及按小写名字查的表；表里也收不撞名的短名。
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
	maps.Copy(byName, sessionproto.UniqueShortNames(byName))
	return ordered, byName
}

func (b *bridge) buildCommandsList() []bridgeproto.SlashCommand {
	b.skillsMu.RLock()
	skills := append([]codexSkill(nil), b.skills...)
	b.skillsMu.RUnlock()

	cmds := make([]bridgeproto.SlashCommand, 0, len(builtinCodexCommands)+len(skills))
	for _, c := range builtinCodexCommands {
		cmds = append(cmds, bridgeproto.SlashCommand{
			Name:        c.Name,
			Description: c.Description,
			Kind:        "command",
		})
	}
	for _, s := range skills {
		if isBuiltinCodexCommand(strings.ToLower(s.Name)) {
			continue
		}
		cmds = append(cmds, bridgeproto.SlashCommand{
			Name:        s.Name,
			Description: s.Description,
			Kind:        "skill",
		})
	}
	return cmds
}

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
		sk, ok := byName[key]
		if !ok {
			continue
		}
		seenKey := strings.ToLower(sk.Name)
		if !seen[seenKey] {
			seen[seenKey] = true
			dst = append(dst, sk)
		}
	}
	return dst
}
