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
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestProbeModelsCachesAndDeletesGhostSession(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "fake-agy-probe.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"Antigravity ACP Server","version":"1.6.2"}}}\n' "$id"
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
	if cached, ok := agystore.LoadModelCatalog(tmp, 0); !ok || len(cached.Models) != 3 {
		t.Fatalf("disk cache = (%d, %v)", len(cached.Models), ok)
	}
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
		h.sendStdin(busControlReq(id, bridgeproto.ControlGetSettings, nil))
		ev := h.waitControlReply(id)
		b, _ := json.Marshal(ev)
		return extractAppliedEffort(string(b))
	}

	h.sendStdin(busControlReq("init-1", bridgeproto.ControlInitialize, nil))
	h.waitControlReply("init-1")

	if got := getEffort("gs-init"); got != "xhigh" {
		t.Errorf("init applied effort = %q, want xhigh", got)
	}
	h.sendStdin(busControlReq("af-low", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
		v := "low"
		r.EffortLevel = &v
	}))
	h.waitControlReply("af-low")
	h.sendStdin(busControlReq("af-perm", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
		r.DenyRules = []string{"mcp__phone__tap"}
	}))
	h.waitControlReply("af-perm")
	if got := getEffort("gs-after-perm"); got != "low" {
		t.Errorf("after-perm applied effort = %q, want low", got)
	}
	h.sendStdin(busControlReq("af-reset", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
		r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
	}))
	h.waitControlReply("af-reset")
	if got := getEffort("gs-reset"); got != "xhigh" {
		t.Errorf("reset applied effort = %q, want xhigh", got)
	}
	// 5) 切换到 Orchestrator（configOptions 中无 thought_level）时清空 currentEffort
	h.sendStdin(busControlReq("sm-orch", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
		r.Model = "gemini-pro-orchestrator-neon"
	}))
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
		payload, _ := ev["payload"].(map[string]any)
		res, _ := payload["result"].(map[string]any)
		return res
	}

	h.sendStdin(
		busControlReq("p-init", bridgeproto.ControlInitialize, nil),
		busControlReq("p-cu-1", bridgeproto.ControlGetContextUsage, nil),
		busControlReq("p-gs-1", bridgeproto.ControlGetSettings, nil),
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

	h.sendStdin(
		busControlReq("p-af-low", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			v := "low"
			r.EffortLevel = &v
		}),
		busControlReq("p-gs-2", bridgeproto.ControlGetSettings, nil),
	)
	h.waitControlReply("p-af-low")
	gs2Raw, _ := json.Marshal(h.waitControlReply("p-gs-2"))
	if got := extractAppliedEffort(string(gs2Raw)); got != "low" {
		t.Fatalf("pipelined low get_settings effort = %q, want low", got)
	}

	h.sendStdin(
		busControlReq("p-af-null", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
		}),
		busControlReq("p-gs-3", bridgeproto.ControlGetSettings, nil),
	)
	h.waitControlReply("p-af-null")
	gs3Raw, _ := json.Marshal(h.waitControlReply("p-gs-3"))
	if got := extractAppliedEffort(string(gs3Raw)); got != "xhigh" {
		t.Fatalf("pipelined reset get_settings effort = %q, want xhigh", got)
	}

	h.sendStdin(
		busControlReq("p-sm-orch", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-pro-orchestrator-neon"
		}),
		busControlReq("p-cu-4", bridgeproto.ControlGetContextUsage, nil),
		busControlReq("p-gs-4", bridgeproto.ControlGetSettings, nil),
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
		return ev["kind"] == string(bridgeproto.KindStatusUpdate) && ev["mode"] == "plan"
	})
	if statusEv["mode"] != "plan" {
		t.Fatalf("statusEv = %v", statusEv)
	}
	h.sendStdin(busControlReq("p-gs-5", bridgeproto.ControlGetSettings, nil))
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
		Payload struct {
			Result struct {
				Effort string `json:"effort"`
			} `json:"result"`
		} `json:"payload"`
	}
	_ = json.Unmarshal([]byte(line), &msg)
	return msg.Payload.Result.Effort
}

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

func TestBridgeResumeAndForkSyncSettingsDefaultAndRestorePrevModel(t *testing.T) {
	modelOpts := []any{
		map[string]any{"value": "gemini-4-neon", "name": "Gemini Neon"},
		map[string]any{"value": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
	}
	effortOpts := []any{
		map[string]any{"value": "low", "name": "Low"},
		map[string]any{"value": "high", "name": "High"},
		map[string]any{"value": "xhigh", "name": "Extra"},
	}
	acpSessionPayload := func(sid string) map[string]any {
		return map[string]any{
			"sessionId": sid,
			"models": map[string]any{
				"currentModelId": "gemini-4-neon-high",
				"availableModels": []any{
					map[string]any{"modelId": "gemini-4-neon-low", "name": "Gemini Neon (Low)"},
					map[string]any{"modelId": "gemini-4-neon-high", "name": "Gemini Neon (High)"},
					map[string]any{"modelId": "gemini-4-neon-xhigh", "name": "Gemini Neon (XHigh)"},
					map[string]any{"modelId": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
				},
			},
			"configOptions": []any{
				map[string]any{"id": "model", "currentValue": "gemini-4-neon", "options": modelOpts},
				map[string]any{"id": "thought_level", "currentValue": "high", "options": effortOpts},
			},
		}
	}
	serveFakeACP := func(h *inProcBridge, openMethod, outSID string, onSet func(configID, value string)) {
		go func() {
			curModel := "gemini-4-neon"
			curEffort := "high"
			for m := range h.acpInCh {
				switch m.Method {
				case openMethod:
					h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": acpSessionPayload(outSID)})
				case "session/set_config_option":
					var p struct {
						ConfigID string `json:"configId"`
						Value    string `json:"value"`
					}
					_ = json.Unmarshal(m.Params, &p)
					if onSet != nil {
						onSet(p.ConfigID, p.Value)
					}
					var cfgOpts []any
					switch {
					case p.ConfigID == "model" && p.Value == "gemini-pro-orchestrator-neon":
						curModel, curEffort = p.Value, ""
						cfgOpts = []any{map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts}}
					case p.ConfigID == "model":
						curModel, curEffort = p.Value, "high"
						cfgOpts = []any{
							map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts},
							map[string]any{"id": "thought_level", "currentValue": curEffort, "options": effortOpts},
						}
					case p.ConfigID == "thought_level":
						curEffort = p.Value
						cfgOpts = []any{
							map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts},
							map[string]any{"id": "thought_level", "currentValue": curEffort, "options": effortOpts},
						}
					default:
						cfgOpts = []any{}
					}
					h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"configOptions": cfgOpts}})
				case "session/close":
					h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
				}
			}
		}()
	}
	setupHome := func(t *testing.T, sid string, meta *agystore.ZetaMeta) (string, string) {
		t.Helper()
		tmp := t.TempDir()
		t.Setenv("GEMINI_API_KEY", "")
		agyDir := filepath.Join(tmp, ".gemini/antigravity-cli")
		if err := os.MkdirAll(filepath.Join(agyDir, "brain", sid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"model":"Gemini Neon (XHigh)"}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if meta != nil {
			agystore.WriteZetaMeta(agyDir, sid, *meta)
		}
		return tmp, agyDir
	}
	getSettings := func(h *inProcBridge, id string) (string, string) {
		h.sendStdin(busControlReq(id, bridgeproto.ControlGetSettings, nil))
		ev := h.waitControlReply(id)
		b, _ := json.Marshal(ev)
		var msg struct {
			Payload struct {
				Result struct {
					Model  string `json:"model"`
					Effort string `json:"effort"`
				} `json:"result"`
			} `json:"payload"`
		}
		_ = json.Unmarshal(b, &msg)
		return msg.Payload.Result.Model, msg.Payload.Result.Effort
	}

	t.Run("resume_syncs_default_xhigh_and_heals_meta", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555501"
		tmp, agyDir := setupHome(t, sid, &agystore.ZetaMeta{Model: "gemini-4-neon", Effort: "high"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid}})
		serveFakeACP(h, "session/resume", sid, nil)

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getSettings(h, "gs-1"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("resume default = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
		if meta := agystore.ReadZetaMeta(agyDir, sid); meta.Model != "gemini-4-neon" || meta.Effort != "xhigh" {
			t.Fatalf("healed .zeta_meta.json = %+v, want gemini-4-neon/xhigh", meta)
		}
		// 显式切 low 再切回默认，应回到 settings.json 的 xhigh 而非 ACP 内置 high。
		h.sendStdin(busControlReq("af-low", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			v := "low"
			r.EffortLevel = &v
		}))
		h.waitControlReply("af-low")
		h.sendStdin(busControlReq("af-reset", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
		}))
		h.waitControlReply("af-reset")
		if _, e := getSettings(h, "gs-reset"); e != "xhigh" {
			t.Fatalf("resume reset effort = %q, want xhigh", e)
		}
	})

	t.Run("resume_explicit_effort_avoids_spurious_default_and_resets_to_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555502"
		tmp, _ := setupHome(t, sid, &agystore.ZetaMeta{Model: "gemini-4-neon", Effort: "xhigh"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid, Effort: "low"}})
		var thoughtSets []string
		serveFakeACP(h, "session/resume", sid, func(configID, value string) {
			if configID == "thought_level" {
				thoughtSets = append(thoughtSets, value)
			}
		})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if _, e := getSettings(h, "gs-1"); e != "low" {
			t.Fatalf("resume explicit effort = %q, want low", e)
		}
		if len(thoughtSets) != 1 || thoughtSets[0] != "low" {
			t.Fatalf("thought_level sets on init = %v, want [low]", thoughtSets)
		}
		h.sendStdin(busControlReq("af-reset", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
		}))
		h.waitControlReply("af-reset")
		if _, e := getSettings(h, "gs-reset"); e != "xhigh" {
			t.Fatalf("reset effort after explicit resume = %q, want xhigh", e)
		}
	})

	t.Run("resume_restores_prev_non_default_model_and_switching_back_restores_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555503"
		tmp, agyDir := setupHome(t, sid, &agystore.ZetaMeta{Model: "gemini-pro-orchestrator-neon"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid}})
		serveFakeACP(h, "session/resume", sid, nil)

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getSettings(h, "gs-orch"); m != "gemini-pro-orchestrator-neon" || e != "" {
			t.Fatalf("resume non-default = (%q, %q), want (gemini-pro-orchestrator-neon, empty)", m, e)
		}
		if meta := agystore.ReadZetaMeta(agyDir, sid); meta.Model != "gemini-pro-orchestrator-neon" || meta.Effort != "" {
			t.Fatalf(".zeta_meta.json = %+v, want orchestrator with empty effort", meta)
		}
		// 界面直接点选 gemini-4-neon（非 "default"）时，无显式覆盖也应恢复 settings.json 的 xhigh。
		h.sendStdin(busControlReq("sm-neon", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-4-neon"
		}))
		h.waitControlReply("sm-neon")
		if m, e := getSettings(h, "gs-neon"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("switch back to default base model = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("resume_explicit_default_model_overrides_prev_model_and_applies_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555504"
		tmp, _ := setupHome(t, sid, &agystore.ZetaMeta{Model: "gemini-pro-orchestrator-neon"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid, Model: "default"}})
		serveFakeACP(h, "session/resume", sid, nil)

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getSettings(h, "gs-def"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("resume --model default = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("fork_syncs_settings_default_xhigh", func(t *testing.T) {
		const srcSID = "11111111-2222-3333-4444-555555555505"
		const forkSID = "11111111-2222-3333-4444-555555555506"
		tmp, agyDir := setupHome(t, srcSID, &agystore.ZetaMeta{Model: "gemini-4-neon", Effort: "xhigh"})
		if err := os.MkdirAll(filepath.Join(agyDir, "brain", forkSID), 0o755); err != nil {
			t.Fatal(err)
		}
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: srcSID, ForkSession: true}})
		serveFakeACP(h, "session/fork", forkSID, nil)

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getSettings(h, "gs-fork"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("fork default = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
		if meta := agystore.ReadZetaMeta(agyDir, forkSID); meta.Model != "gemini-4-neon" || meta.Effort != "xhigh" {
			t.Fatalf("fork .zeta_meta.json = %+v, want gemini-4-neon/xhigh", meta)
		}
	})

	t.Run("new_session_explicit_same_base_model_applies_default_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555507"
		tmp, _ := setupHome(t, sid, nil)
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Model: "gemini-4-neon"}})
		serveFakeACP(h, "session/new", sid, nil)

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getSettings(h, "gs-new"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("new --model gemini-4-neon = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})
}
