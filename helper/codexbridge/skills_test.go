package codexbridge

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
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
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "init-skills",
		Action:    bridgeproto.ControlInitialize,
	})
	var initRes bridgeproto.InitializeResult
	h.decodeControlResult(resp, &initRes)
	var names []string
	var grillEntry bridgeproto.SlashCommand
	for _, cm := range initRes.Commands {
		names = append(names, cm.Name)
		if cm.Name == "grill-me" {
			grillEntry = cm
		}
	}
	wantNames := []string{"compact", "review", "clear", "grill-me"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("commands = %v, want %v", names, wantNames)
	}
	if grillEntry.Kind != "skill" || grillEntry.Description != "Interview me relentlessly" {
		t.Fatalf("grill-me entry = %+v", grillEntry)
	}
	h.b.skillsMu.RLock()
	grillPath := h.b.skillByName["grill-me"].Path
	h.b.skillsMu.RUnlock()
	if grillPath != "/home/u/.agents/skills/grill-me/SKILL.md" {
		t.Fatalf("grill-me path = %q", grillPath)
	}

	h.srv.notify("skills/changed", map[string]any{})
	updatedEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.CommandsUpdatedBody)
		return ok
	})
	updated := updatedEv.Body.(bridgeproto.CommandsUpdatedBody)
	var updatedNames []string
	for _, cm := range updated.Commands {
		updatedNames = append(updatedNames, cm.Name)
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
	h.sendUserText("u-1", "/grill-me 看看 /simplify/file.go 再用 $simplify")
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
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	// 2. 与内置命令重名的技能：$review 走普通 turn/start + skill 块；/review 仍走 review/start
	h.sendUserText("u-2", "$review 帮我看一下")
	select {
	case inputs := <-turnCh:
		if len(inputs) != 2 || inputs[1]["type"] != "skill" || inputs[1]["name"] != "review" {
			t.Fatalf("$review 应触发同名技能块：%+v", inputs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for $review turn/start")
	}

	h.sendUserText("u-3", "请查看 /grill-me/foo.go 文件")
	select {
	case inputs := <-turnCh:
		if len(inputs) != 1 || inputs[0]["type"] != "text" {
			t.Fatalf("路径不应误触发技能块：%+v", inputs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for path turn/start")
	}

	h.sendUserText("u-4", "/review")
	select {
	case <-reviewCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for /review review/start")
	}
}

func TestCodexSkillShortNameResolutionDisambiguationAndDedup(t *testing.T) {
	h := newTestHarness(t, RunOptions{})
	h.srv.on("skills/list", func(id, params json.RawMessage) {
		h.srv.reply(id, map[string]any{
			"data": []any{map[string]any{
				"cwd": "/w",
				"skills": []any{
					map[string]any{"name": "myplug:simplify", "description": "s", "path": "/p/myplug/simplify/SKILL.md", "enabled": true},
					map[string]any{"name": "plugA:deploy", "description": "da", "path": "/p/a/deploy/SKILL.md", "enabled": true},
					map[string]any{"name": "plugB:deploy", "description": "db", "path": "/p/b/deploy/SKILL.md", "enabled": true},
					map[string]any{"name": "review", "description": "full", "path": "/s/review/SKILL.md", "enabled": true},
					map[string]any{"name": "plugA:review", "description": "pr", "path": "/p/a/review/SKILL.md", "enabled": true},
					map[string]any{"name": "plugC:onlyshort", "description": "os", "path": "/p/c/onlyshort/SKILL.md", "enabled": true},
				},
			}},
		})
	})
	h.b.loadSkills()

	turnCh := make(chan []map[string]any, 6)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p struct {
			Input []map[string]any `json:"input"`
		}
		_ = json.Unmarshal(params, &p)
		turnCh <- p.Input
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-short", "status": "inProgress"}})
		h.srv.notify("turn/started", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-short"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-short", "status": "completed"}})
	})

	// 1. 唯一短名 /simplify 与全名 $MYPLUG:Simplify 同发时只附加一次且携带规范全名
	h.sendUserText("u-s1", "/simplify 再确认下 $MYPLUG:Simplify 和 $onlyshort")
	select {
	case inputs := <-turnCh:
		if len(inputs) != 3 {
			t.Fatalf("应附加 1 text + 2 unique skills，实得 %+v", inputs)
		}
		if inputs[1]["name"] != "myplug:simplify" || inputs[1]["path"] != "/p/myplug/simplify/SKILL.md" {
			t.Fatalf("第 1 个短名技能不对：%+v", inputs[1])
		}
		if inputs[2]["name"] != "plugC:onlyshort" || inputs[2]["path"] != "/p/c/onlyshort/SKILL.md" {
			t.Fatalf("第 2 个短名技能不对：%+v", inputs[2])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for short skill turn/start")
	}
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	// 2. 多插件同名短名（plugA:deploy / plugB:deploy）视为歧义不猜；写全名可命中
	h.sendUserText("u-s2", "$deploy 不猜，用 $plugB:deploy")
	select {
	case inputs := <-turnCh:
		if len(inputs) != 2 || inputs[1]["name"] != "plugB:deploy" {
			t.Fatalf("歧义短名不应触发且全名应触发 plugB:deploy：%+v", inputs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for ambiguous deploy turn/start")
	}
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	// 3. 存在同名全名技能 review 时，$review 命中全名 review 而非 plugA:review
	h.sendUserText("u-s3", "$review 与 $plugA:review")
	select {
	case inputs := <-turnCh:
		if len(inputs) != 3 || inputs[1]["name"] != "review" || inputs[2]["name"] != "plugA:review" {
			t.Fatalf("全名优先与显式命名空间不对：%+v", inputs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for review disambiguation")
	}
}
