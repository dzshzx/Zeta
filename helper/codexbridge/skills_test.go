package codexbridge

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestCodexSkillsInitializeAndChangedNotification(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	skillListCalls := 0
	h.srv.on("skills/list", func(id, params json.RawMessage) {
		skillListCalls++
		skills := []any{
			map[string]any{
				"name":        "grill-me",
				"description": "long fallback desc",
				"path":        "/home/u/.agents/skills/grill-me/SKILL.md",
				"enabled":     true,
				"interface": map[string]any{
					"shortDescription": "Interview me relentlessly",
				},
			},
			map[string]any{
				"name":        "disabled-skill",
				"description": "should skip",
				"path":        "/home/u/.agents/skills/disabled/SKILL.md",
				"enabled":     false,
			},
			map[string]any{
				"name":        "review",
				"description": "shadowed by builtin /review",
				"path":        "/home/u/.agents/skills/review/SKILL.md",
				"enabled":     true,
			},
		}
		if skillListCalls >= 2 {
			skills = append(skills, map[string]any{
				"name":             "simplify",
				"shortDescription": "Simplify changed code",
				"path":             "/home/u/.agents/skills/simplify/SKILL.md",
				"enabled":          true,
			})
		}
		h.srv.reply(id, map[string]any{
			"data": []any{map[string]any{"cwd": "/w", "skills": skills}},
		})
	})

	h.b.loadSkills()
	h.sendInbound(map[string]any{
		"type":       "control_request",
		"request_id": "init-skills",
		"request":    map[string]any{"subtype": "initialize"},
	})
	resp := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "control_response" {
			return false
		}
		r, _ := m["response"].(map[string]any)
		return r["request_id"] == "init-skills"
	})
	body := resp["response"].(map[string]any)["response"].(map[string]any)
	cmds := body["commands"].([]any)
	var names []string
	var grillEntry map[string]any
	for _, rawCmd := range cmds {
		cm := rawCmd.(map[string]any)
		names = append(names, cm["name"].(string))
		if cm["name"] == "grill-me" {
			grillEntry = cm
		}
	}
	wantNames := []string{"compact", "review", "clear", "grill-me"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("commands = %v, want %v", names, wantNames)
	}
	if grillEntry["kind"] != "skill" || grillEntry["description"] != "Interview me relentlessly" ||
		grillEntry["skillPath"] != "/home/u/.agents/skills/grill-me/SKILL.md" {
		t.Fatalf("grill-me entry = %+v", grillEntry)
	}

	// 触发 skills/changed 通知，应重新拉取并发出 commands_updated
	h.srv.notify("skills/changed", map[string]any{})
	updated := h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "system" && m["subtype"] == "commands_updated"
	})
	var updatedNames []string
	for _, rawCmd := range updated["commands"].([]any) {
		updatedNames = append(updatedNames, rawCmd.(map[string]any)["name"].(string))
	}
	if !slices.Contains(updatedNames, "simplify") {
		t.Fatalf("skills/changed 后未刷新出 simplify：%v", updatedNames)
	}
}

func TestCodexSkillInvocationForwardingAndConflict(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.srv.on("skills/list", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{
			"data": []any{map[string]any{
				"cwd": "/w",
				"skills": []any{
					map[string]any{"name": "grill-me", "description": "g", "path": "/s/grill-me/SKILL.md", "enabled": true},
					map[string]any{"name": "simplify", "description": "s", "path": "/s/simplify/SKILL.md", "enabled": true},
					map[string]any{"name": "review", "description": "rs", "path": "/s/review/SKILL.md", "enabled": true},
				},
			}},
		})
	})
	h.b.loadSkills()

	turnCh := make(chan []map[string]any, 4)
	reviewCh := make(chan struct{}, 2)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p struct {
			Input []map[string]any `json:"input"`
		}
		_ = json.Unmarshal(params, &p)
		turnCh <- p.Input
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-skill", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-skill"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-skill", "status": "completed"}})
	})
	h.srv.on("review/start", func(id, params json.RawMessage) {
		reviewCh <- struct{}{}
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-rev", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-rev"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-rev", "status": "completed"}})
	})

	// 1. /技能名 与 $技能名 混用，同时跳过长得像路径的 /simplify/file.go
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-1",
		"message": map[string]any{"content": "/grill-me 看看 /simplify/file.go 再用 $simplify"},
	})
	select {
	case inputs := <-turnCh:
		if len(inputs) != 3 {
			t.Fatalf("应包含 1 条 text + 2 条 skill，实得 %+v", inputs)
		}
		if inputs[0]["type"] != "text" || inputs[0]["text"] != "/grill-me 看看 /simplify/file.go 再用 $simplify" {
			t.Fatalf("正文不应被篡改：%+v", inputs[0])
		}
		if inputs[1]["type"] != "skill" || inputs[1]["name"] != "grill-me" || inputs[1]["path"] != "/s/grill-me/SKILL.md" {
			t.Fatalf("第 1 个技能块不对：%+v", inputs[1])
		}
		if inputs[2]["type"] != "skill" || inputs[2]["name"] != "simplify" || inputs[2]["path"] != "/s/simplify/SKILL.md" {
			t.Fatalf("第 2 个技能块不对：%+v", inputs[2])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for turn/start")
	}
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })

	// 2. 与内置命令重名的技能：$review 走普通 turn/start + skill 块；/review 仍走 review/start
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-2",
		"message": map[string]any{"content": "$review 帮我看一下"},
	})
	select {
	case inputs := <-turnCh:
		if len(inputs) != 2 || inputs[1]["type"] != "skill" || inputs[1]["name"] != "review" {
			t.Fatalf("$review 应触发同名技能块：%+v", inputs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for $review turn/start")
	}

	// 3. 路径 /grill-me/foo.go 不触发技能
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-3",
		"message": map[string]any{"content": "请查看 /grill-me/foo.go 文件"},
	})
	select {
	case inputs := <-turnCh:
		if len(inputs) != 1 || inputs[0]["type"] != "text" {
			t.Fatalf("路径不应误触发技能块：%+v", inputs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for path turn/start")
	}

	// 4. /review 仍走 review/start
	h.sendInbound(map[string]any{
		"type":    "user",
		"uuid":    "u-4",
		"message": map[string]any{"content": "/review"},
	})
	select {
	case <-reviewCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for /review review/start")
	}
}
