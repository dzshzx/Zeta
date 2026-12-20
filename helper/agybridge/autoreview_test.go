package agybridge

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestFormatAutoReviewReason(t *testing.T) {
	tests := []struct {
		name string
		meta map[string]any
		want string
	}{
		{
			name: "agy 1.5.25 real sample default_fallback",
			meta: map[string]any{
				"antigravity": map[string]any{
					"autoReview": map[string]any{
						"decision": "escalated",
						"mode":     "accept-edits",
						"trigger":  map[string]any{"type": "default_fallback"},
					},
				},
			},
			want: "accept-edits: default fallback",
		},
		{
			name: "trigger with explicit reason",
			meta: map[string]any{
				"antigravity": map[string]any{
					"autoReview": map[string]any{
						"decision": "escalated",
						"mode":     "auto",
						"trigger": map[string]any{
							"type":   "sensitive_path",
							"reason": "Touches protected .env file",
						},
					},
				},
			},
			want: "auto: Touches protected .env file",
		},
		{
			name: "trigger with rule detail",
			meta: map[string]any{
				"antigravity": map[string]any{
					"autoReview": map[string]any{
						"decision": "escalated",
						"mode":     "auto",
						"trigger": map[string]any{
							"type": "ask_rule",
							"rule": "command(rm)",
						},
					},
				},
			},
			want: "auto: ask rule (command(rm))",
		},
		{
			name: "string trigger without mode",
			meta: map[string]any{
				"antigravity": map[string]any{
					"autoReview": map[string]any{
						"decision": "escalated",
						"trigger":  "irreversible_command",
					},
				},
			},
			want: "irreversible command",
		},
		{
			name: "missing autoReview",
			meta: map[string]any{"antigravity": map[string]any{}},
			want: "",
		},
		{
			name: "nil meta",
			meta: nil,
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatAutoReviewReason(tc.meta); got != tc.want {
				t.Fatalf("formatAutoReviewReason() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPermissionAutoReviewReason 验证 agy 1.5.25 在 session/request_permission 的 params._meta 里
// 携带 autoReview 时，agybridge 会将其透传为 control_request 的 decision_reason，而不是重复 toolCall.title。
func TestPermissionAutoReviewReason(t *testing.T) {
	h := startInProcBridge(t, testQueueSID)
	h.sendACP(map[string]any{
		"jsonrpc": "2.0",
		"id":      "jetski-acp-front:2",
		"method":  "session/request_permission",
		"params": map[string]any{
			"sessionId": testQueueSID,
			"toolCall": map[string]any{
				"sessionUpdate": "tool_call",
				"toolCallId":    "call_1",
				"name":          "run_command",
				"status":        "pending",
				"kind":          "execute",
				"title":         "echo hello",
				"rawInput":      map[string]any{"CommandLine": "echo hello"},
			},
			"options": []map[string]any{
				{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
				{"optionId": "deny", "name": "Deny", "kind": "reject_once"},
			},
			"_meta": map[string]any{
				"antigravity": map[string]any{
					"autoReview": map[string]any{
						"decision": "escalated",
						"mode":     "accept-edits",
						"trigger":  map[string]any{"type": "default_fallback"},
					},
				},
			},
		},
	})

	ev := h.waitOut("确认弹出", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindPermissionRequest })
	payload := busEvPayload(ev)
	const want = "accept-edits: default fallback"
	if got, _ := payload["decision_reason"].(string); got != want {
		t.Fatalf("decision_reason = %q, want %q", got, want)
	}
}
