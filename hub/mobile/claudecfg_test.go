package mobile

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// addDevice 加一台假设备，核心的请求交给 answer。
// addAnswering 加一台设备，它的核心照 answer 应答。
func addAnswering(t *testing.T, c *Core, d *hubtest.Devices, answer func(hubtest.Call) (json.RawMessage, error)) string {
	t.Helper()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(answer)
	}
	return addDevice(t, c, d)
}

// 自动压缩、压缩时机、自动标题存在客户端本地，各台各设；没设过时是默认值，改了重新读取是新的。
func TestClaudeLocalSettings(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(hubtest.Call) (json.RawMessage, error) { return nil, nil })
	got := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id})
	if !got.AutoCompact || !got.AutoTitle || got.CompactPercent != 0 || len(got.CompactPercents) == 0 || got.Cwd == "" {
		t.Fatalf("默认 %+v", got)
	}
	got = call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "autoTitle": false, "compactPercent": 70})
	if got.AutoTitle || got.CompactPercent != 70 || !got.AutoCompact {
		t.Fatalf("改后 %+v", got)
	}
	if again := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); again.AutoTitle || again.CompactPercent != 70 {
		t.Fatalf("读回 %+v", again)
	}
	raw, _ := json.Marshal(map[string]any{"backend": "gone"})
	if out := string(c.Call("claudecfg.local", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("没有的设备答 %s", out)
	}
}

// 有生效中转时是中转报的具体 ID；没有时要 Claude Code 的清单，假连接起不来时用常用的别名。
func TestClaudeModelChoices(t *testing.T) {
	c, d := newCore(t)
	relay := true
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.models.read" && relay {
			return json.RawMessage(`{"relay":"r","model":"m1","models":[{"id":"m1","displayName":"M One"}]}`), nil
		}
		if call.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		}
		return nil, nil
	})
	got := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id})
	if got.Source != "relay" || len(got.Models) != 1 || got.Models[0].Label != "M One" || got.Models[0].ID != "m1" ||
		len(got.AgentModels) != 1 || got.AgentModels[0].Value != "m1" {
		t.Fatalf("中转 %+v", got)
	}
	relay = false
	got = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id})
	if got.Source != "harness" || len(got.Models) == 0 || got.Models[0].Value != "fable" || len(got.AgentModels) != 0 {
		t.Fatalf("Claude Code %+v", got)
	}
	if len(got.OrchestratorModels) == 0 {
		t.Fatalf("expected orchestratorModels populated: %+v", got)
	}
}

func TestCodexAgentModelChoices(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.models.read" {
			return json.RawMessage(`{"models":[
				{"id":"gpt-6.3-astra","displayName":"GPT-6.3-Astra","supportedEffortLevels":["high","ultra","persistent"]},
				{"id":"gpt-6-luna","displayName":"GPT-6-Luna","defaultEffort":"medium","supportedEffortLevels":["low","medium","high"]}
			]}`), nil
		}
		return nil, nil
	})
	got := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "codex"})
	if len(got.AgentModels) != 2 || got.AgentModels[0].Value != "gpt-6.3-astra" || got.AgentModels[1].Label != "GPT-6-Luna" ||
		!slices.Equal(got.AgentModels[0].EffortLevels, []string{"high", "ultra", "persistent"}) ||
		!slices.Equal(got.AgentModels[1].EffortLevels, []string{"low", "medium", "high"}) ||
		got.AgentModels[1].DefaultEffort != "medium" ||
		!slices.Equal(got.Models[0].EffortLevels, []string{"high"}) {
		t.Fatalf("Codex 子代理与默认模型清单：%+v", got)
	}
}

func TestClaudeDefaultsMergeAndAutoCompactSync(t *testing.T) {
	c, d := newCore(t)
	failSet := false
	synced := false
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		switch call.Method {
		case "config.defaults.read":
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[],"effort":"","compactWindow":0,"autoCompactEnabled":false}`), nil
		case "config.defaults.setAutoCompact":
			if failSet {
				return nil, errors.New("remote write failed")
			}
			synced = true
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[],"effort":"","compactWindow":0,"autoCompactEnabled":true}`), nil
		default:
			return nil, nil
		}
	})
	merged := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if merged.Defaults.Model != "opus" || merged.Local.AutoCompact {
		t.Fatalf("merged defaults = %+v", merged)
	}
	// 远端同步失败时本地不改写。
	failSet = true
	raw, _ := json.Marshal(map[string]any{"backend": id, "harness": "claude", "autoCompact": true})
	if out := string(c.Call("claudecfg.setlocal", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("expected sync error, got %s", out)
	}
	if afterFail := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); afterFail.AutoCompact {
		t.Fatalf("local autoCompact should stay false after sync failure: %+v", afterFail)
	}
	// 远端同步成功后本地更新。
	failSet = false
	afterOK := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "harness": "claude", "autoCompact": true})
	if !synced || !afterOK.AutoCompact {
		t.Fatalf("expected synced=true and autoCompact=true, got synced=%v local=%+v", synced, afterOK)
	}
	// 未指定 harness 时（如备份导入/离线写入）仅写本地，不触发远端同步。
	failSet = true
	localOnly := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "autoCompact": false})
	if localOnly.AutoCompact {
		t.Fatalf("local-only setlocal should update local without remote sync: %+v", localOnly)
	}
}

// claudecfg.defaults 附带统一投影的 effort 配置，且 claudecfg.effort 可按当前缓存或显式传入模型清单无 I/O 重算。
func TestClaudeEffortConfigRPC(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		switch call.Method {
		case "config.models.read":
			switch call.Str("harness") {
			case "agy":
				return json.RawMessage(`{"relay":"","model":"gemini-4-neon","models":[` +
					`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},` +
					`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}` +
					`]}`), nil
			case "codex":
				return json.RawMessage(`{"relay":"oai-relay","model":"gpt-5.4","models":[` +
					`{"id":"gpt-5.4","displayName":"GPT-5.4"}` +
					`]}`), nil
			}
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		case "config.defaults.read":
			switch call.Str("harness") {
			case "agy":
				return json.RawMessage(`{"model":"gemini-4-neon","permissionMode":"auto","efforts":[],"effort":"xhigh"}`), nil
			case "codex":
				return json.RawMessage(`{"model":"","permissionMode":"full-auto","efforts":[],"effort":"high"}`), nil
			}
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[{"model":"claude-opus-5-5","level":"high"}],"effort":"medium"}`), nil
		default:
			return nil, nil
		}
	})

	// 1) Claude Code（fixed）：claudecfg.defaults 返回已配置的模型行与「其他模型」行
	dd := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if dd.Effort.Mode != "fixed" || len(dd.Effort.Rows) < 2 {
		t.Fatalf("claude defaults effort = %+v", dd.Effort)
	}
	if dd.Effort.Rows[0].Model != "claude-opus-5-5" || dd.Effort.Rows[0].Title != "Opus 5.5" || dd.Effort.Rows[0].Value != "high" {
		t.Fatalf("claude first row = %+v", dd.Effort.Rows[0])
	}
	if last := dd.Effort.Rows[len(dd.Effort.Rows)-1]; last.Model != "" || last.Value != "medium" {
		t.Fatalf("claude other-models row = %+v", last)
	}

	// 2) Antigravity（per_model）：先加载模型缓存，再拉 defaults 与 claudecfg.effort 均返回内联档位
	agyModels := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	if len(agyModels.AgentModels) != 0 {
		t.Fatalf("Antigravity 子代理只支持固定档位：%+v", agyModels.AgentModels)
	}
	agyDD := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if agyDD.Effort.InlineValue != "xhigh" || len(agyDD.Effort.InlineLevels) != 4 {
		t.Fatalf("agy defaults effort = %+v", agyDD.Effort)
	}
	// 切到 Orchestrator 后调 claudecfg.effort 重算，内联下拉隐藏
	orchEffort := call[cfg.EffortConfig](t, c, "claudecfg.effort", map[string]any{
		"backend": id,
		"harness": "agy",
		"defaults": map[string]any{
			"model":  "gemini-pro-orchestrator-neon",
			"effort": "",
		},
	})
	if len(orchEffort.InlineLevels) != 0 {
		t.Fatalf("Orchestrator 不应展示内联思考强度：%+v", orchEffort)
	}

	// 3) Codex（per_model + EffortStandalone）：未指定默认模型或走中转时仍返回可清空的内联档位
	codexDD := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "codex"})
	if !codexDD.Effort.InlineClearable || codexDD.Effort.InlineValue != "high" || len(codexDD.Effort.InlineLevels) == 0 {
		t.Fatalf("codex defaults effort = %+v", codexDD.Effort)
	}
	_ = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "codex"})
	codexRelayEffort := call[cfg.EffortConfig](t, c, "claudecfg.effort", map[string]any{
		"backend": id,
		"harness": "codex",
		"defaults": map[string]any{
			"model":  "gpt-5.4-mini",
			"effort": "",
		},
	})
	if !codexRelayEffort.InlineClearable || codexRelayEffort.InlineValue != "" || len(codexRelayEffort.InlineLevels) != 3 {
		t.Fatalf("codex relay mini effort = %+v", codexRelayEffort)
	}
}
