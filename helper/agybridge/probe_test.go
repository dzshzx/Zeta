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

type fakeModelACPConfig struct {
	openMethod string
	outSID     string
	neonLabel  string
	onOpen     func()
	onSet      func(configID, value string) error
	echoMode   bool
}

func fakeModelCatalogOpts(neonLabel string) (modelOpts, effortOpts []any) {
	if neonLabel == "" {
		neonLabel = "Gemini Neon"
	}
	modelOpts = []any{
		map[string]any{"value": "gemini-4-neon", "name": neonLabel},
		map[string]any{"value": "gemini-helium", "name": "Gemini Helium"},
		map[string]any{"value": "gemini-4-carbon", "name": "Gemini Carbon"},
		map[string]any{"value": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
	}
	effortOpts = []any{
		map[string]any{"value": "low", "name": "Low"},
		map[string]any{"value": "medium", "name": "Medium"},
		map[string]any{"value": "high", "name": "High"},
		map[string]any{"value": "xhigh", "name": "Extra"},
	}
	return modelOpts, effortOpts
}

func serveFakeModelACP(h *inProcBridge, cfg fakeModelACPConfig) {
	if cfg.openMethod == "" {
		cfg.openMethod = "session/new"
	}
	if cfg.neonLabel == "" {
		cfg.neonLabel = "Gemini Neon"
	}
	modelOpts, effortOpts := fakeModelCatalogOpts(cfg.neonLabel)
	carbonEffortOpts := []any{
		map[string]any{"value": "low", "name": "Low"},
		map[string]any{"value": "medium", "name": "Medium"},
		map[string]any{"value": "high", "name": "High"},
	}
	avail := []any{
		map[string]any{"modelId": "gemini-4-neon-low", "name": cfg.neonLabel + " (Low)"},
		map[string]any{"modelId": "gemini-4-neon-medium", "name": cfg.neonLabel + " (Medium)"},
		map[string]any{"modelId": "gemini-4-neon-high", "name": cfg.neonLabel + " (High)"},
		map[string]any{"modelId": "gemini-4-neon-xhigh", "name": cfg.neonLabel + " (XHigh)"},
		map[string]any{"modelId": "gemini-helium-low", "name": "Gemini Helium (Low)"},
		map[string]any{"modelId": "gemini-helium-medium", "name": "Gemini Helium (Medium)"},
		map[string]any{"modelId": "gemini-helium-high", "name": "Gemini Helium (High)"},
		map[string]any{"modelId": "gemini-helium-xhigh", "name": "Gemini Helium (XHigh)"},
		map[string]any{"modelId": "gemini-4-carbon-low", "name": "Gemini Carbon (Low)"},
		map[string]any{"modelId": "gemini-4-carbon-medium", "name": "Gemini Carbon (Medium)"},
		map[string]any{"modelId": "gemini-4-carbon-high", "name": "Gemini Carbon (High)"},
		map[string]any{"modelId": "gemini-pro-orchestrator-neon", "name": "Orchestrator (Neon)"},
	}
	effortsFor := func(model string) []any {
		if model == "gemini-4-carbon" {
			return carbonEffortOpts
		}
		return effortOpts
	}
	go func() {
		curModel := "gemini-4-neon"
		curEffort := "high"
		for m := range h.acpInCh {
			switch m.Method {
			case cfg.openMethod, "session/new":
				if cfg.onOpen != nil {
					cfg.onOpen()
				}
				curModel, curEffort = "gemini-4-neon", "high"
				h.sendACP(map[string]any{
					"jsonrpc": "2.0", "id": m.ID,
					"result": map[string]any{
						"sessionId": cfg.outSID,
						"models": map[string]any{
							"currentModelId":  "gemini-4-neon-high",
							"availableModels": avail,
						},
						"configOptions": []any{
							map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts},
							map[string]any{"id": "thought_level", "currentValue": curEffort, "options": effortOpts},
						},
					},
				})
			case "session/set_config_option":
				var p struct {
					ConfigID string `json:"configId"`
					Value    string `json:"value"`
				}
				_ = json.Unmarshal(m.Params, &p)
				if cfg.onSet != nil {
					if err := cfg.onSet(p.ConfigID, p.Value); err != nil {
						h.sendACP(map[string]any{
							"jsonrpc": "2.0", "id": m.ID,
							"error": map[string]any{"code": -32602, "message": err.Error()},
						})
						continue
					}
				}
				var cfgOpts []any
				switch {
				case p.ConfigID == "model" && p.Value == "gemini-pro-orchestrator-neon":
					curModel, curEffort = p.Value, ""
					cfgOpts = []any{map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts}}
				case p.ConfigID == "model":
					prevEffort := curEffort
					curModel = p.Value
					switch {
					case prevEffort == "":
						if curModel == "gemini-4-neon" {
							curEffort = "high"
						} else {
							curEffort = "medium"
						}
					case curModel == "gemini-4-carbon" && prevEffort == "xhigh":
						curEffort = "high"
					default:
						curEffort = prevEffort
					}
					cfgOpts = []any{
						map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts},
						map[string]any{"id": "thought_level", "currentValue": curEffort, "options": effortsFor(curModel)},
					}
				case p.ConfigID == "thought_level":
					if curModel == "gemini-4-carbon" && p.Value == "xhigh" {
						h.sendACP(map[string]any{
							"jsonrpc": "2.0", "id": m.ID,
							"error": map[string]any{"code": -32602, "message": "xhigh unsupported for carbon"},
						})
						continue
					}
					curEffort = p.Value
					cfgOpts = []any{
						map[string]any{"id": "model", "currentValue": curModel, "options": modelOpts},
						map[string]any{"id": "thought_level", "currentValue": curEffort, "options": effortsFor(curModel)},
					}
				case p.ConfigID == "mode" && cfg.echoMode:
					cfgOpts = []any{map[string]any{"id": "mode", "currentValue": p.Value}}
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

func setupAgySettingsHome(t *testing.T, settingModel, sid string, meta *agystore.ZetaMeta) (tmp, agyDir string) {
	t.Helper()
	tmp = t.TempDir()
	t.Setenv("GEMINI_API_KEY", "")
	agyDir = filepath.Join(tmp, ".gemini/antigravity-cli")
	if sid != "" {
		if err := os.MkdirAll(filepath.Join(agyDir, "brain", sid), 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{"model": settingModel})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if sid != "" && meta != nil {
		agystore.WriteZetaMeta(agyDir, sid, *meta)
	}
	return tmp, agyDir
}

func controlReplyBody(ev map[string]any) map[string]any {
	payload, _ := ev["payload"].(map[string]any)
	res, _ := payload["result"].(map[string]any)
	return res
}

func getBridgeSettings(h *inProcBridge, id string) (model, effort string) {
	h.sendStdin(busControlReq(id, bridgeproto.ControlGetSettings, nil))
	res := controlReplyBody(h.waitControlReply(id))
	model, _ = res["model"].(string)
	effort, _ = res["effort"].(string)
	return model, effort
}

func TestBridgeSettingsDefaultEffortResetAndUnadjustableClear(t *testing.T) {
	tmp, _ := setupAgySettingsHome(t, "Gemini 4 Neon (XHigh)", "", nil)

	h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	serveFakeModelACP(h, fakeModelACPConfig{
		outSID:    "11111111-2222-3333-4444-555555555555",
		neonLabel: "Gemini 4 Neon",
	})

	h.sendStdin(busControlReq("init-1", bridgeproto.ControlInitialize, nil))
	h.waitControlReply("init-1")

	if _, got := getBridgeSettings(h, "gs-init"); got != "xhigh" {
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
	if _, got := getBridgeSettings(h, "gs-after-perm"); got != "low" {
		t.Errorf("after-perm applied effort = %q, want low", got)
	}
	h.sendStdin(busControlReq("af-reset", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
		r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
	}))
	h.waitControlReply("af-reset")
	if _, got := getBridgeSettings(h, "gs-reset"); got != "xhigh" {
		t.Errorf("reset applied effort = %q, want xhigh", got)
	}
	// 5) 切换到 Orchestrator（configOptions 中无 thought_level）时清空 currentEffort
	h.sendStdin(busControlReq("sm-orch", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
		r.Model = "gemini-pro-orchestrator-neon"
	}))
	h.waitControlReply("sm-orch")
	if _, got := getBridgeSettings(h, "gs-orch"); got != "" {
		t.Errorf("orchestrator applied effort = %q, want empty", got)
	}
}

func TestBridgePipelinedControlRequestsOrderAndMeta(t *testing.T) {
	const sid = "11111111-2222-3333-4444-555555555599"
	tmp, agyDir := setupAgySettingsHome(t, "Gemini 4 Neon (XHigh)", "", nil)

	h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	modelOpts, effortOpts := fakeModelCatalogOpts("Gemini 4 Neon")
	serveFakeModelACP(h, fakeModelACPConfig{
		outSID:    sid,
		neonLabel: "Gemini 4 Neon",
		echoMode:  true,
		onOpen: func() {
			_ = os.MkdirAll(filepath.Join(agyDir, "brain", sid), 0o755)
		},
	})

	h.sendStdin(
		busControlReq("p-init", bridgeproto.ControlInitialize, nil),
		busControlReq("p-cu-1", bridgeproto.ControlGetContextUsage, nil),
		busControlReq("p-gs-1", bridgeproto.ControlGetSettings, nil),
	)
	initBody := controlReplyBody(h.waitControlReply("p-init"))
	if initBody["current_model"] != "gemini-4-neon" {
		t.Fatalf("initialize current_model = %v, want gemini-4-neon", initBody["current_model"])
	}
	cu1Body := controlReplyBody(h.waitControlReply("p-cu-1"))
	if cu1Body["model"] != "gemini-4-neon" {
		t.Fatalf("pipelined get_context_usage model = %v, want gemini-4-neon", cu1Body["model"])
	}
	if got, _ := controlReplyBody(h.waitControlReply("p-gs-1"))["effort"].(string); got != "xhigh" {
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
	if got, _ := controlReplyBody(h.waitControlReply("p-gs-2"))["effort"].(string); got != "low" {
		t.Fatalf("pipelined low get_settings effort = %q, want low", got)
	}

	h.sendStdin(
		busControlReq("p-af-null", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
		}),
		busControlReq("p-gs-3", bridgeproto.ControlGetSettings, nil),
	)
	h.waitControlReply("p-af-null")
	if got, _ := controlReplyBody(h.waitControlReply("p-gs-3"))["effort"].(string); got != "xhigh" {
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
	cu4Body := controlReplyBody(h.waitControlReply("p-cu-4"))
	if cu4Body["model"] != "gemini-pro-orchestrator-neon" {
		t.Fatalf("pipelined orchestrator get_context_usage model = %v, want gemini-pro-orchestrator-neon", cu4Body["model"])
	}
	if got, _ := controlReplyBody(h.waitControlReply("p-gs-4"))["effort"].(string); got != "" {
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
	if _, got := getBridgeSettings(h, "p-gs-5"); got != "medium" {
		t.Fatalf("after config_option_update effort = %q, want medium", got)
	}
	meta = agystore.ReadZetaMeta(agyDir, sid)
	if meta.Model != "gemini-4-neon" || meta.Effort != "medium" {
		t.Fatalf(".zeta_meta.json after config_option_update = %#v, want gemini-4-neon/medium", meta)
	}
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
	t.Run("resume_syncs_default_xhigh_and_heals_meta", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555501"
		tmp, agyDir := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, &agystore.ZetaMeta{Model: "gemini-4-neon", Effort: "high"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid}})
		serveFakeModelACP(h, fakeModelACPConfig{openMethod: "session/resume", outSID: sid})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getBridgeSettings(h, "gs-1"); m != "gemini-4-neon" || e != "xhigh" {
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
		if _, e := getBridgeSettings(h, "gs-reset"); e != "xhigh" {
			t.Fatalf("resume reset effort = %q, want xhigh", e)
		}
	})

	t.Run("resume_explicit_effort_avoids_spurious_default_and_resets_to_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555502"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, &agystore.ZetaMeta{Model: "gemini-4-neon", Effort: "xhigh"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid, Effort: "low"}})
		var thoughtSets []string
		serveFakeModelACP(h, fakeModelACPConfig{
			openMethod: "session/resume",
			outSID:     sid,
			onSet: func(configID, value string) error {
				if configID == "thought_level" {
					thoughtSets = append(thoughtSets, value)
				}
				return nil
			},
		})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if _, e := getBridgeSettings(h, "gs-1"); e != "low" {
			t.Fatalf("resume explicit effort = %q, want low", e)
		}
		if len(thoughtSets) != 1 || thoughtSets[0] != "low" {
			t.Fatalf("thought_level sets on init = %v, want [low]", thoughtSets)
		}
		h.sendStdin(busControlReq("af-reset", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
		}))
		h.waitControlReply("af-reset")
		if _, e := getBridgeSettings(h, "gs-reset"); e != "xhigh" {
			t.Fatalf("reset effort after explicit resume = %q, want xhigh", e)
		}
	})

	t.Run("resume_restores_prev_non_default_model_and_switching_back_restores_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555503"
		tmp, agyDir := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, &agystore.ZetaMeta{Model: "gemini-pro-orchestrator-neon"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid}})
		serveFakeModelACP(h, fakeModelACPConfig{openMethod: "session/resume", outSID: sid})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getBridgeSettings(h, "gs-orch"); m != "gemini-pro-orchestrator-neon" || e != "" {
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
		if m, e := getBridgeSettings(h, "gs-neon"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("switch back to default base model = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("resume_explicit_default_model_overrides_prev_model_and_applies_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555504"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, &agystore.ZetaMeta{Model: "gemini-pro-orchestrator-neon"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid, Model: "default"}})
		serveFakeModelACP(h, fakeModelACPConfig{openMethod: "session/resume", outSID: sid})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getBridgeSettings(h, "gs-def"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("resume --model default = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("fork_syncs_settings_default_xhigh", func(t *testing.T) {
		const srcSID = "11111111-2222-3333-4444-555555555505"
		const forkSID = "11111111-2222-3333-4444-555555555506"
		tmp, agyDir := setupAgySettingsHome(t, "Gemini Neon (XHigh)", srcSID, &agystore.ZetaMeta{Model: "gemini-4-neon", Effort: "xhigh"})
		if err := os.MkdirAll(filepath.Join(agyDir, "brain", forkSID), 0o755); err != nil {
			t.Fatal(err)
		}
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: srcSID, ForkSession: true}})
		serveFakeModelACP(h, fakeModelACPConfig{openMethod: "session/fork", outSID: forkSID})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getBridgeSettings(h, "gs-fork"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("fork default = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
		if meta := agystore.ReadZetaMeta(agyDir, forkSID); meta.Model != "gemini-4-neon" || meta.Effort != "xhigh" {
			t.Fatalf("fork .zeta_meta.json = %+v, want gemini-4-neon/xhigh", meta)
		}
	})

	t.Run("fork_on_lower_max_model_without_effort_restores_xhigh_on_switch_to_neon", func(t *testing.T) {
		const srcSID = "11111111-2222-3333-4444-555555555515"
		const forkSID = "11111111-2222-3333-4444-555555555516"
		tmp, agyDir := setupAgySettingsHome(t, "Gemini Neon (XHigh)", srcSID, &agystore.ZetaMeta{Model: "gemini-4-carbon", Effort: "medium"})
		if err := os.MkdirAll(filepath.Join(agyDir, "brain", forkSID), 0o755); err != nil {
			t.Fatal(err)
		}
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{
			Home: tmp, Cwd: tmp, Resume: srcSID, ForkSession: true, Model: "gemini-4-carbon",
		}})
		serveFakeModelACP(h, fakeModelACPConfig{openMethod: "session/fork", outSID: forkSID})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")
		if m, e := getBridgeSettings(h, "gs-fork-carbon"); m != "gemini-4-carbon" || e != "medium" {
			t.Fatalf("fork carbon = (%q, %q), want (gemini-4-carbon, medium)", m, e)
		}
		h.sendStdin(busControlReq("sm-neon", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-4-neon"
		}))
		h.waitControlReply("sm-neon")
		if m, e := getBridgeSettings(h, "gs-fork-neon"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("fork carbon->neon = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("new_session_explicit_same_base_model_applies_default_xhigh", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555507"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, nil)
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Model: "gemini-4-neon"}})
		serveFakeModelACP(h, fakeModelACPConfig{outSID: sid})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		if m, e := getBridgeSettings(h, "gs-new"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("new --model gemini-4-neon = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("set_model_default_and_clear_keep_effort_override_in_sync", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555508"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, nil)
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Effort: "low"}})
		serveFakeModelACP(h, fakeModelACPConfig{outSID: sid})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")
		if _, e := getBridgeSettings(h, "gs-init"); e != "low" {
			t.Fatalf("init effort = %q, want low", e)
		}
		// 显式切回 default 模型后应清掉 effortOverridden；再切 Orchestrator 回到 gemini-4-neon 仍应恢复 xhigh。
		h.sendStdin(busControlReq("sm-def", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "default"
		}))
		h.waitControlReply("sm-def")
		if _, e := getBridgeSettings(h, "gs-def"); e != "xhigh" {
			t.Fatalf("set model default effort = %q, want xhigh", e)
		}
		h.sendStdin(busControlReq("sm-orch", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-pro-orchestrator-neon"
		}))
		h.waitControlReply("sm-orch")
		h.sendStdin(busControlReq("sm-neon", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-4-neon"
		}))
		h.waitControlReply("sm-neon")
		if _, e := getBridgeSettings(h, "gs-neon"); e != "xhigh" {
			t.Fatalf("after default->orch->neon effort = %q, want xhigh", e)
		}
		// 未覆盖状态下执行 /clear 不应把默认 xhigh 固化为 effortOverridden。
		h.sendStdin(busUserText("u-clear", "/clear"))
		h.waitOut("clear result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })
		h.sendStdin(busControlReq("sm-orch-2", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-pro-orchestrator-neon"
		}))
		h.waitControlReply("sm-orch-2")
		h.sendStdin(busControlReq("sm-neon-2", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-4-neon"
		}))
		h.waitControlReply("sm-neon-2")
		if _, e := getBridgeSettings(h, "gs-after-clear"); e != "xhigh" {
			t.Fatalf("after /clear->orch->neon effort = %q, want xhigh", e)
		}
	})

	t.Run("rejected_initial_effort_does_not_poison_effort_override", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555509"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, &agystore.ZetaMeta{Model: "gemini-pro-orchestrator-neon"})
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Resume: sid, Effort: "low"}})
		serveFakeModelACP(h, fakeModelACPConfig{
			openMethod: "session/resume",
			outSID:     sid,
			onSet: func(configID, value string) error {
				if configID == "thought_level" && value == "low" {
					return os.ErrInvalid
				}
				return nil
			},
		})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")
		if m, e := getBridgeSettings(h, "gs-orch"); m != "gemini-pro-orchestrator-neon" || e != "" {
			t.Fatalf("init on orchestrator = (%q, %q), want (gemini-pro-orchestrator-neon, empty)", m, e)
		}
		// 经 set_config_option 切回 gemini-4-neon 时，因失败的初始 --effort 未置 effortOverridden，应恢复 xhigh。
		h.sendStdin(busControlReq("cfg-neon", bridgeproto.ControlSetConfigOption, func(r *bridgeproto.ControlRequestBody) {
			r.ConfigID = "model"
			r.Value = "gemini-4-neon"
		}))
		h.waitControlReply("cfg-neon")
		if m, e := getBridgeSettings(h, "gs-neon"); m != "gemini-4-neon" || e != "xhigh" {
			t.Fatalf("set_config_option back to default base model = (%q, %q), want (gemini-4-neon, xhigh)", m, e)
		}
	})

	t.Run("non_default_model_inherits_default_effort_and_falls_back_when_unsupported", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555510"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, nil)
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp, Model: "gemini-helium"}})
		serveFakeModelACP(h, fakeModelACPConfig{outSID: sid})

		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")
		if m, e := getBridgeSettings(h, "gs-helium"); m != "gemini-helium" || e != "xhigh" {
			t.Fatalf("new --model gemini-helium = (%q, %q), want (gemini-helium, xhigh)", m, e)
		}
		// 切到不支持 xhigh 的 Carbon，未覆盖时回退其自身默认档 medium；再切回 Helium 应恢复默认 xhigh。
		h.sendStdin(busControlReq("sm-carbon", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-4-carbon"
		}))
		h.waitControlReply("sm-carbon")
		if m, e := getBridgeSettings(h, "gs-carbon"); m != "gemini-4-carbon" || e != "medium" {
			t.Fatalf("switch helium->carbon = (%q, %q), want (gemini-4-carbon, medium)", m, e)
		}
		h.sendStdin(busControlReq("sm-helium", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-helium"
		}))
		h.waitControlReply("sm-helium")
		if m, e := getBridgeSettings(h, "gs-helium-2"); m != "gemini-helium" || e != "xhigh" {
			t.Fatalf("switch carbon->helium = (%q, %q), want (gemini-helium, xhigh)", m, e)
		}
		// 从不可调 Orchestrator 切到 Helium，同样恢复默认 xhigh。
		h.sendStdin(busControlReq("sm-orch", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-pro-orchestrator-neon"
		}))
		h.waitControlReply("sm-orch")
		h.sendStdin(busControlReq("sm-helium-orch", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-helium"
		}))
		h.waitControlReply("sm-helium-orch")
		if m, e := getBridgeSettings(h, "gs-helium-orch"); m != "gemini-helium" || e != "xhigh" {
			t.Fatalf("switch orch->helium = (%q, %q), want (gemini-helium, xhigh)", m, e)
		}
		// 在 Helium 上 /clear 仍沿用默认 xhigh。
		h.sendStdin(busUserText("u-clear", "/clear"))
		h.waitOut("clear result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })
		if m, e := getBridgeSettings(h, "gs-clear"); m != "gemini-helium" || e != "xhigh" {
			t.Fatalf("after /clear on helium = (%q, %q), want (gemini-helium, xhigh)", m, e)
		}
		// 手动覆盖为 low 后切到 Neon 保留 low；在 Helium 上清回默认则恢复 xhigh。
		h.sendStdin(busControlReq("af-low", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			v := "low"
			r.EffortLevel = &v
		}))
		h.waitControlReply("af-low")
		h.sendStdin(busControlReq("sm-neon", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-4-neon"
		}))
		h.waitControlReply("sm-neon")
		if m, e := getBridgeSettings(h, "gs-neon-low"); m != "gemini-4-neon" || e != "low" {
			t.Fatalf("overridden low helium->neon = (%q, %q), want (gemini-4-neon, low)", m, e)
		}
		h.sendStdin(busControlReq("sm-helium-low", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
			r.Model = "gemini-helium"
		}))
		h.waitControlReply("sm-helium-low")
		h.sendStdin(busControlReq("af-reset", bridgeproto.ControlApplyFlagSettings, func(r *bridgeproto.ControlRequestBody) {
			r.RawSettings = json.RawMessage(`{"effortLevel":null}`)
		}))
		h.waitControlReply("af-reset")
		if m, e := getBridgeSettings(h, "gs-helium-reset"); m != "gemini-helium" || e != "xhigh" {
			t.Fatalf("reset effort on helium = (%q, %q), want (gemini-helium, xhigh)", m, e)
		}
	})

	t.Run("new_session_unsupported_model_falls_back_to_model_default_and_unset_settings_does_not_leak_neon_high", func(t *testing.T) {
		const sid1 = "11111111-2222-3333-4444-555555555511"
		tmp1, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid1, nil)
		h1 := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp1, Cwd: tmp1, Model: "gemini-4-carbon"}})
		serveFakeModelACP(h1, fakeModelACPConfig{outSID: sid1})

		h1.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h1.waitControlReply("init")
		if m, e := getBridgeSettings(h1, "gs-carbon"); m != "gemini-4-carbon" || e != "medium" {
			t.Fatalf("new --model gemini-4-carbon = (%q, %q), want (gemini-4-carbon, medium)", m, e)
		}

		// settings.json 未设置默认模型时，切到 Helium 不应把 ACP 初始 Neon 的 high 误当成用户全局默认。
		const sid2 = "11111111-2222-3333-4444-555555555512"
		tmp2, _ := setupAgySettingsHome(t, "", sid2, nil)
		h2 := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp2, Cwd: tmp2, Model: "gemini-helium"}})
		serveFakeModelACP(h2, fakeModelACPConfig{outSID: sid2})

		h2.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h2.waitControlReply("init")
		if m, e := getBridgeSettings(h2, "gs-helium-unset"); m != "gemini-helium" || e != "medium" {
			t.Fatalf("new --model gemini-helium without settings default = (%q, %q), want (gemini-helium, medium)", m, e)
		}
	})

	t.Run("set_config_option_mode_normalizes_updates_userMode_and_survives_clear", func(t *testing.T) {
		const sid = "11111111-2222-3333-4444-555555555513"
		tmp, _ := setupAgySettingsHome(t, "Gemini Neon (XHigh)", sid, nil)
		h := startInProcBridgeWithOpts(t, "", RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
		var modeSets []string
		serveFakeModelACP(h, fakeModelACPConfig{
			outSID:   sid,
			echoMode: true,
			onSet: func(configID, value string) error {
				if configID == "mode" {
					modeSets = append(modeSets, value)
				}
				return nil
			},
		})
		h.sendStdin(busControlReq("init", bridgeproto.ControlInitialize, nil))
		h.waitControlReply("init")

		h.sendStdin(busControlReq("cfg-mode", bridgeproto.ControlSetConfigOption, func(r *bridgeproto.ControlRequestBody) {
			r.ConfigID = "mode"
			r.Value = "acceptEdits"
		}))
		statusEv := h.waitOut("mode status_update", func(ev map[string]any) bool {
			return busEvKind(ev) == bridgeproto.KindStatusUpdate && ev["mode"] == "acceptEdits"
		})
		if statusEv["mode"] != "acceptEdits" {
			t.Fatalf("statusEv = %v", statusEv)
		}
		h.waitControlReply("cfg-mode")
		if !slices.Contains(modeSets, "accept-edits") {
			t.Fatalf("acceptEdits 应规范化为 accept-edits 发给 ACP，实际 %v", modeSets)
		}
		// /clear 后沿用 userMode = acceptEdits
		modeSetsBeforeClear := len(modeSets)
		h.sendStdin(busUserText("u-clear", "/clear"))
		h.waitOut("clear result", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindTurnResult })
		if len(modeSets) <= modeSetsBeforeClear || modeSets[len(modeSets)-1] != "accept-edits" {
			t.Fatalf("/clear 后应沿用 userMode=accept-edits，实际 modeSets=%v", modeSets)
		}
	})
}
