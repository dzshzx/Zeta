package codexbridge

import (
	"encoding/json"
	"testing"
)

func TestMapItemToToolExtended(t *testing.T) {
	// CollabAgentTool 9-value enum mapping
	collabCases := map[string]string{
		"spawnAgent":     "spawn_agent",
		"sendInput":      "send_input",
		"resumeAgent":    "resume_agent",
		"wait":           "wait_agent",
		"closeAgent":     "close_agent",
		"sendMessage":    "send_message",
		"followupTask":   "followup_task",
		"interruptAgent": "interrupt_agent",
		"listAgents":     "list_agents",
	}
	for rawTool, want := range collabCases {
		gotName, in := mapItemToTool(codexItem{
			Type:              "collabAgentToolCall",
			Tool:              rawTool,
			Prompt:            "do work",
			ReceiverThreadIDs: []string{"thr-1"},
		})
		if gotName != want {
			t.Errorf("collabAgentToolCall(%q) = %q, want %q", rawTool, gotName, want)
		}
		if in["target"] != "thr-1" || in["message"] != "do work" {
			t.Errorf("collabAgentToolCall(%q) input = %+v", rawTool, in)
		}
	}

	// webSearch openPage -> _fetch, findInPage -> web_search with url+pattern
	name, in := mapItemToTool(codexItem{
		Type:   "webSearch",
		Action: json.RawMessage(`{"type":"openPage","url":"https://example.com"}`),
	})
	if name != "_fetch" || in["url"] != "https://example.com" {
		t.Fatalf("webSearch openPage = (%q, %+v)", name, in)
	}
	name, in = mapItemToTool(codexItem{
		Type:   "webSearch",
		Action: json.RawMessage(`{"type":"findInPage","url":"https://example.com","pattern":"hello"}`),
	})
	if name != "web_search" || in["pattern"] != "hello" || in["url"] != "https://example.com" {
		t.Fatalf("webSearch findInPage = (%q, %+v)", name, in)
	}

	// mcpToolCall with hyphenated server name
	name, in = mapItemToTool(codexItem{
		Type:      "mcpToolCall",
		Server:    "zeta-phone-use",
		Tool:      "screen",
		Arguments: json.RawMessage(`{"screenshot":true}`),
	})
	if name != "mcp__zeta-phone-use__screen" || in["screenshot"] != true {
		t.Fatalf("mcpToolCall = (%q, %+v)", name, in)
	}

	// dynamicToolCall
	name, in = mapItemToTool(codexItem{
		Type:      "dynamicToolCall",
		Namespace: "phone",
		Tool:      "screen",
		Arguments: json.RawMessage(`{"screenshot":true}`),
	})
	if name != "mcp__phone__screen" || in["screenshot"] != true {
		t.Fatalf("dynamicToolCall = (%q, %+v)", name, in)
	}

	// imageGeneration
	name, in = mapItemToTool(codexItem{
		Type:          "imageGeneration",
		Prompt:        "a cat",
		RevisedPrompt: "a fluffy cat",
		SavedPath:     "/tmp/cat.png",
	})
	if name != "image_generation" || in["savedPath"] != "/tmp/cat.png" {
		t.Fatalf("imageGeneration = (%q, %+v)", name, in)
	}
	res, isErr := formatItemResult(codexItem{Type: "imageGeneration", SavedPath: "/tmp/cat.png"}, "")
	if isErr || res != "/tmp/cat.png" {
		t.Fatalf("imageGeneration result = (%q, %v)", res, isErr)
	}

	// sleep
	name, in = mapItemToTool(codexItem{Type: "sleep", DurationMs: 5000})
	if name != "sleep" || in["duration_ms"] != "5000ms" {
		t.Fatalf("sleep = (%q, %+v)", name, in)
	}

	// enteredReviewMode / exitedReviewMode
	name, in = mapItemToTool(codexItem{Type: "enteredReviewMode", Review: "PR #42"})
	if name != "review_mode" || in["review"] != "PR #42" {
		t.Fatalf("enteredReviewMode = (%q, %+v)", name, in)
	}
}
