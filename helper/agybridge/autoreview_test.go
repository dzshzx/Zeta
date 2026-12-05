package agybridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-agy.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"1.5.25"},"agentCapabilities":{"_meta":{"antigravity":{"tier":true,"systemPrompt":{"append":true},"autoReview":true}}}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"22222222-3333-4444-5555-666666666666","configOptions":[{"id":"model","currentValue":"gemini-4-neon","options":[{"value":"gemini-4-neon","name":"Gemini 4 Neon"}]},{"id":"mode","currentValue":"accept-edits","options":[{"value":"accept-edits","name":"Accept edits"}]}]}}\n' "$id"
  elif [[ "$line" == *'"method":"session/set_config_option"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[]}}\n' "$id"
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    printf '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"22222222-3333-4444-5555-666666666666","update":{"sessionUpdate":"tool_call","toolCallId":"call_1","name":"run_command","status":"in_progress","kind":"execute","title":"echo hello","rawInput":{"CommandLine":"echo hello"}}}}\n'
    printf '{"jsonrpc":"2.0","id":"jetski-acp-front:2","method":"session/request_permission","params":{"sessionId":"22222222-3333-4444-5555-666666666666","toolCall":{"sessionUpdate":"tool_call","toolCallId":"call_1","name":"run_command","status":"pending","kind":"execute","title":"echo hello","rawInput":{"CommandLine":"echo hello"}},"options":[{"optionId":"allow","name":"Allow","kind":"allow_once"},{"optionId":"deny","name":"Deny","kind":"reject_once"}],"_meta":{"antigravity":{"autoReview":{"decision":"escalated","mode":"accept-edits","trigger":{"type":"default_fallback"}}}}}}\n'
    IFS= read -r _
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmp)
	t.Setenv("ZETA_AGY_BIN", fakeBin)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errBuf bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Run([]string{"--cwd", tmp}, inR, outW, &errBuf)
		_ = outW.Close()
	}()

	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = inW.Write(append(b, '\n'))
	}
	send(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})

	sc := bufio.NewScanner(outR)
	var gotReason string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.Contains(line, `"request_id":"init-1"`):
			send(map[string]any{
				"type":    "user",
				"uuid":    "u-1",
				"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "run echo hello"}}},
			})
		case strings.Contains(line, `"subtype":"can_use_tool"`):
			var cr struct {
				RequestID string `json:"request_id"`
				Request   struct {
					DecisionReason string `json:"decision_reason"`
				} `json:"request"`
			}
			if err := json.Unmarshal([]byte(line), &cr); err != nil {
				t.Fatalf("unmarshal can_use_tool: %v", err)
			}
			gotReason = cr.Request.DecisionReason
			send(map[string]any{
				"type": "control_response",
				"response": map[string]any{
					"subtype":    "success",
					"request_id": cr.RequestID,
					"response":   map[string]any{"behavior": "allow"},
				},
			})
		case strings.Contains(line, `"type":"result"`):
			_ = inW.Close()
		}
	}
	if code := <-done; code != 0 {
		t.Fatalf("bridge exited %d, stderr=%s", code, errBuf.String())
	}
	const want = "accept-edits: default fallback"
	if gotReason != want {
		t.Fatalf("decision_reason = %q, want %q", gotReason, want)
	}
}
