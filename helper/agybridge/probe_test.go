package agybridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func TestProbeModelsCachesAndDeletesGhostSession(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-agy-probe.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"1.5.28"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    sid="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
    mkdir -p "$HOME/.gemini/antigravity-cli/conversations" "$HOME/.gemini/antigravity-cli/brain/$sid"
    : > "$HOME/.gemini/antigravity-cli/conversations/$sid.db"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","_meta":{"antigravity":{"tier":{"name":" Google AI Ultra ","id":"g1-ultra-tier"}}},"models":{"currentModelId":"gemini-4-neon-high","availableModels":[{"modelId":"gemini-4-neon-low","name":"Gemini 4 Neon (Low)"},{"modelId":"gemini-4-neon-high","name":"Gemini 4 Neon (High)"},{"modelId":"gemini-4-neon-xhigh","name":"Gemini 4 Neon (XHigh)"},{"modelId":"gemini-pro-orchestrator-neon","name":"Orchestrator (Neon)"},{"modelId":"gpt-oss-120b-medium","name":"GPT-OSS 120B (Medium)"}]},"configOptions":[{"id":"model","currentValue":"gemini-4-neon","options":[{"value":"gemini-4-neon","name":"Gemini 4 Neon"},{"value":"gemini-pro-orchestrator-neon","name":"Orchestrator (Neon)"},{"value":"gpt-oss-120b-medium","name":"GPT-OSS 120B (Medium)"}]},{"id":"thought_level","currentValue":"high","options":[{"value":"low","name":"Low"},{"value":"high","name":"High"},{"value":"xhigh","name":"Extra"}]}]}}\n' "$id" "$sid"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", fakeBin)

	cat, err := ProbeModels(context.Background(), tmp)
	if err != nil {
		t.Fatalf("ProbeModels: %v", err)
	}
	// 同一次探测的 session/new 报了套餐名：ProbeTier 取出来（去掉首尾空白）
	if tier, err := ProbeTier(context.Background(), tmp); err != nil || tier != "Google AI Ultra" {
		t.Fatalf("ProbeTier = %q, %v", tier, err)
	}
	if len(cat.Models) != 3 {
		t.Fatalf("len(Models) = %d, want 3", len(cat.Models))
	}
	neon, ok := cat.FindBase("gemini-4-neon")
	if !ok || !slices.Equal(neon.SupportedEffortLevels, []string{"low", "high", "xhigh"}) {
		t.Fatalf("neon = %+v", neon)
	}
	if orch, ok := cat.FindBase("gemini-pro-orchestrator-neon"); !ok || len(orch.SupportedEffortLevels) != 0 {
		t.Fatalf("orchestrator = %+v", orch)
	}
	// 已保存磁盘缓存
	if cached, ok := agystore.LoadModelCatalog(tmp, 0); !ok || len(cached.Models) != 3 {
		t.Fatalf("disk cache = (%d, %v)", len(cached.Models), ok)
	}
	// 已删除残留的 .db 与 brain 目录
	if _, err := os.Stat(filepath.Join(tmp, ".gemini/antigravity-cli/conversations/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.db")); !os.IsNotExist(err) {
		t.Fatalf("ghost .db should be deleted, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, ".gemini/antigravity-cli/brain/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")); !os.IsNotExist(err) {
		t.Fatalf("ghost brain dir should be deleted, stat err=%v", err)
	}
}

func TestBridgeSettingsDefaultEffortResetAndUnadjustableClear(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("GEMINI_API_KEY", "")
	agyDir := filepath.Join(tmp, ".gemini/antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"model":"Gemini 4 Neon (XHigh)"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	modelOpts := []any{
		map[string]any{"value": "gemini-4-neon", "name": "Gemini 4 Neon"},
		map[string]any{"value": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
	}
	effortOpts := []any{
		map[string]any{"value": "low", "name": "Low"},
		map[string]any{"value": "high", "name": "High"},
		map[string]any{"value": "xhigh", "name": "Extra"},
	}
	go func() {
		for m := range h.acpInCh {
			switch m.Method {
			case "session/new":
				h.sendACP(map[string]any{
					"jsonrpc": "2.0", "id": m.ID,
					"result": map[string]any{
						"sessionId": "11111111-2222-3333-4444-555555555555",
						"models": map[string]any{
							"currentModelId": "gemini-4-neon-high",
							"availableModels": []any{
								map[string]any{"modelId": "gemini-4-neon-low", "name": "Gemini 4 Neon (Low)"},
								map[string]any{"modelId": "gemini-4-neon-high", "name": "Gemini 4 Neon (High)"},
								map[string]any{"modelId": "gemini-4-neon-xhigh", "name": "Gemini 4 Neon (XHigh)"},
								map[string]any{"modelId": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
							},
						},
						"configOptions": []any{
							map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
							map[string]any{"id": "thought_level", "currentValue": "high", "options": effortOpts},
						},
					},
				})
			case "session/set_config_option":
				var p struct {
					ConfigID string `json:"configId"`
					Value    string `json:"value"`
				}
				_ = json.Unmarshal(m.Params, &p)
				var cfgOpts []any
				switch {
				case p.Value == "gemini-pro-orchestrator-neon":
					cfgOpts = []any{map[string]any{"id": "model", "currentValue": "gemini-pro-orchestrator-neon", "options": modelOpts}}
				case p.ConfigID == "mode":
					cfgOpts = []any{}
				case p.ConfigID == "thought_level":
					cfgOpts = []any{
						map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
						map[string]any{"id": "thought_level", "currentValue": p.Value, "options": effortOpts},
					}
				default:
					cfgOpts = []any{
						map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
						map[string]any{"id": "thought_level", "currentValue": "high", "options": effortOpts},
					}
				}
				h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"configOptions": cfgOpts}})
			case "session/close":
				h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
			}
		}
	}()

	getEffort := func(id string) string {
		h.sendStdin(map[string]any{"type": "control_request", "request_id": id, "request": map[string]any{"subtype": "get_settings"}})
		ev := h.waitControlReply(id)
		b, _ := json.Marshal(ev)
		return extractAppliedEffort(string(b))
	}

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})
	h.waitControlReply("init-1")

	// 1) 初始 get_settings 必须反映 settings.json 中的 xhigh
	if got := getEffort("gs-init"); got != "xhigh" {
		t.Errorf("init applied effort = %q, want xhigh", got)
	}
	// 2) 覆盖为 low
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "af-low", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": "low"}}})
	h.waitControlReply("af-low")
	// 3) 仅含权限字段的 apply_flag_settings（不含 effortLevel）不得重置 low
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "af-perm", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"permissions": map[string]any{"deny": []string{"mcp__phone__tap"}}}}})
	h.waitControlReply("af-perm")
	if got := getEffort("gs-after-perm"); got != "low" {
		t.Errorf("after-perm applied effort = %q, want low", got)
	}
	// 4) 显式传入 effortLevel: null 时恢复默认值（来自 settings.json 的 xhigh）
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "af-reset", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": nil}}})
	h.waitControlReply("af-reset")
	if got := getEffort("gs-reset"); got != "xhigh" {
		t.Errorf("reset applied effort = %q, want xhigh", got)
	}
	// 5) 切换到 Orchestrator（configOptions 中无 thought_level）时清空 currentEffort
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "sm-orch", "request": map[string]any{"subtype": "set_model", "model": "gemini-pro-orchestrator-neon"}})
	h.waitControlReply("sm-orch")
	if got := getEffort("gs-orch"); got != "" {
		t.Errorf("orchestrator applied effort = %q, want empty", got)
	}
}

func TestBridgePipelinedControlRequestsOrderAndMeta(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("GEMINI_API_KEY", "")
	agyDir := filepath.Join(tmp, ".gemini/antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"model":"Gemini 4 Neon (XHigh)"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	const sid = "11111111-2222-3333-4444-555555555599"
	h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	modelOpts := []any{
		map[string]any{"value": "gemini-4-neon", "name": "Gemini 4 Neon"},
		map[string]any{"value": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
	}
	effortOpts := []any{
		map[string]any{"value": "low", "name": "Low"},
		map[string]any{"value": "high", "name": "High"},
		map[string]any{"value": "xhigh", "name": "Extra"},
	}
	go func() {
		for m := range h.acpInCh {
			switch m.Method {
			case "session/new":
				_ = os.MkdirAll(filepath.Join(agyDir, "brain", sid), 0o755)
				h.sendACP(map[string]any{
					"jsonrpc": "2.0", "id": m.ID,
					"result": map[string]any{
						"sessionId": sid,
						"models": map[string]any{
							"currentModelId": "gemini-4-neon-high",
							"availableModels": []any{
								map[string]any{"modelId": "gemini-4-neon-low", "name": "Gemini 4 Neon (Low)"},
								map[string]any{"modelId": "gemini-4-neon-high", "name": "Gemini 4 Neon (High)"},
								map[string]any{"modelId": "gemini-4-neon-xhigh", "name": "Gemini 4 Neon (XHigh)"},
								map[string]any{"modelId": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
							},
						},
						"configOptions": []any{
							map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
							map[string]any{"id": "thought_level", "currentValue": "high", "options": effortOpts},
						},
					},
				})
			case "session/set_config_option":
				var p struct {
					ConfigID string `json:"configId"`
					Value    string `json:"value"`
				}
				_ = json.Unmarshal(m.Params, &p)
				var cfgOpts []any
				switch {
				case p.Value == "gemini-pro-orchestrator-neon":
					cfgOpts = []any{map[string]any{"id": "model", "currentValue": "gemini-pro-orchestrator-neon", "options": modelOpts}}
				case p.ConfigID == "mode":
					cfgOpts = []any{map[string]any{"id": "mode", "currentValue": p.Value}}
				case p.ConfigID == "thought_level":
					cfgOpts = []any{
						map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
						map[string]any{"id": "thought_level", "currentValue": p.Value, "options": effortOpts},
					}
				default:
					cfgOpts = []any{
						map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
						map[string]any{"id": "thought_level", "currentValue": "high", "options": effortOpts},
					}
				}
				h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"configOptions": cfgOpts}})
			case "session/close":
				h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
			}
		}
	}()

	replyBody := func(ev map[string]any) map[string]any {
		resp, _ := ev["response"].(map[string]any)
		body, _ := resp["response"].(map[string]any)
		return body
	}

	// 1) 流水线发送 initialize + get_context_usage + get_settings（不等待前一个回复）
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "p-init", "request": map[string]any{"subtype": "initialize"}},
		map[string]any{"type": "control_request", "request_id": "p-cu-1", "request": map[string]any{"subtype": "get_context_usage"}},
		map[string]any{"type": "control_request", "request_id": "p-gs-1", "request": map[string]any{"subtype": "get_settings"}},
	)
	initBody := replyBody(h.waitControlReply("p-init"))
	if initBody["current_model"] != "gemini-4-neon" {
		t.Fatalf("initialize current_model = %v, want gemini-4-neon", initBody["current_model"])
	}
	cu1Body := replyBody(h.waitControlReply("p-cu-1"))
	if cu1Body["model"] != "gemini-4-neon" {
		t.Fatalf("pipelined get_context_usage model = %v, want gemini-4-neon", cu1Body["model"])
	}
	gs1Raw, _ := json.Marshal(h.waitControlReply("p-gs-1"))
	if got := extractAppliedEffort(string(gs1Raw)); got != "xhigh" {
		t.Fatalf("pipelined get_settings effort = %q, want xhigh", got)
	}

	// 2) 流水线发送 apply_flag_settings(low) + get_settings
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "p-af-low", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": "low"}}},
		map[string]any{"type": "control_request", "request_id": "p-gs-2", "request": map[string]any{"subtype": "get_settings"}},
	)
	h.waitControlReply("p-af-low")
	gs2Raw, _ := json.Marshal(h.waitControlReply("p-gs-2"))
	if got := extractAppliedEffort(string(gs2Raw)); got != "low" {
		t.Fatalf("pipelined low get_settings effort = %q, want low", got)
	}

	// 3) 流水线发送 apply_flag_settings(null) + get_settings
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "p-af-null", "request": map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": nil}}},
		map[string]any{"type": "control_request", "request_id": "p-gs-3", "request": map[string]any{"subtype": "get_settings"}},
	)
	h.waitControlReply("p-af-null")
	gs3Raw, _ := json.Marshal(h.waitControlReply("p-gs-3"))
	if got := extractAppliedEffort(string(gs3Raw)); got != "xhigh" {
		t.Fatalf("pipelined reset get_settings effort = %q, want xhigh", got)
	}

	// 4) 流水线发送 set_model(gemini-pro-orchestrator-neon) + get_context_usage + get_settings，同时校验 .zeta_meta.json 清空 Effort
	h.sendStdin(
		map[string]any{"type": "control_request", "request_id": "p-sm-orch", "request": map[string]any{"subtype": "set_model", "model": "gemini-pro-orchestrator-neon"}},
		map[string]any{"type": "control_request", "request_id": "p-cu-4", "request": map[string]any{"subtype": "get_context_usage"}},
		map[string]any{"type": "control_request", "request_id": "p-gs-4", "request": map[string]any{"subtype": "get_settings"}},
	)
	h.waitControlReply("p-sm-orch")
	cu4Body := replyBody(h.waitControlReply("p-cu-4"))
	if cu4Body["model"] != "gemini-pro-orchestrator-neon" {
		t.Fatalf("pipelined orchestrator get_context_usage model = %v, want gemini-pro-orchestrator-neon", cu4Body["model"])
	}
	gs4Raw, _ := json.Marshal(h.waitControlReply("p-gs-4"))
	if got := extractAppliedEffort(string(gs4Raw)); got != "" {
		t.Fatalf("pipelined orchestrator get_settings effort = %q, want empty", got)
	}
	meta := agystore.ReadZetaMeta(agyDir, sid)
	if meta.Model != "gemini-pro-orchestrator-neon" || meta.Effort != "" {
		t.Fatalf(".zeta_meta.json = %#v, want Model=gemini-pro-orchestrator-neon Effort=\"\"", meta)
	}

	// 5) config_option_update 推来模型与模式变更时：发 status 且异步更新 .zeta_meta.json（含清空 Effort）
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update": map[string]any{
				"sessionUpdate": "config_option_update",
				"configOptions": []any{
					map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
					map[string]any{"id": "thought_level", "currentValue": "medium", "options": effortOpts},
					map[string]any{"id": "mode", "currentValue": "plan"},
				},
			},
		},
	})
	statusEv := h.waitOut("config_option_update mode status", func(ev map[string]any) bool {
		return ev["type"] == "system" && ev["subtype"] == "status" && ev["permissionMode"] == "plan"
	})
	if statusEv["permissionMode"] != "plan" {
		t.Fatalf("statusEv = %v", statusEv)
	}
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "p-gs-5", "request": map[string]any{"subtype": "get_settings"}})
	gs5Raw, _ := json.Marshal(h.waitControlReply("p-gs-5"))
	if got := extractAppliedEffort(string(gs5Raw)); got != "medium" {
		t.Fatalf("after config_option_update effort = %q, want medium", got)
	}
	meta = agystore.ReadZetaMeta(agyDir, sid)
	if meta.Model != "gemini-4-neon" || meta.Effort != "medium" {
		t.Fatalf(".zeta_meta.json after config_option_update = %#v, want gemini-4-neon/medium", meta)
	}
}

func extractAppliedEffort(line string) string {
	var msg struct {
		Response struct {
			Response struct {
				Applied struct {
					Effort string `json:"effort"`
				} `json:"applied"`
			} `json:"response"`
		} `json:"response"`
	}
	_ = json.Unmarshal([]byte(line), &msg)
	return msg.Response.Response.Applied.Effort
}

// TestResolveAgyBinPrefersPath 确认探测与对话找的是同一个 agy：PATH 里有时用 PATH 的，
// 不抢先用 ~/.local/bin/agy；PATH 里没有时问登录 shell，它在 PATH 末尾补上 ~/.local/bin。
func TestResolveAgyBinPrefersPath(t *testing.T) {
	home := t.TempDir()
	onPath := filepath.Join(t.TempDir(), "agy")
	localBin := filepath.Join(home, ".local/bin/agy")
	for _, p := range []string{onPath, localBin} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ZETA_AGY_BIN", "")
	t.Setenv("PATH", filepath.Dir(onPath))
	if got := resolveAgyBin(context.Background(), home); got != onPath {
		t.Errorf("PATH 里有 agy 时应用它：got %q want %q", got, onPath)
	}
	t.Setenv("PATH", t.TempDir()+":/usr/bin:/bin") // 只留系统目录，登录 shell 要用到 bash
	// /etc/profile 给的 PATH 因机器而异（本机系统目录里可能装着 agy）：临时 HOME 的 .bash_profile 把 PATH
	// 换成一个空目录，登录 shell 里能找到的就只有代码自己补上的 ~/.local/bin
	profile := "PATH=" + t.TempDir() + "\n"
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveAgyBin(context.Background(), home); got != localBin {
		t.Errorf("PATH 里没有时应经登录 shell 找到 ~/.local/bin/agy：got %q want %q", got, localBin)
	}
}
