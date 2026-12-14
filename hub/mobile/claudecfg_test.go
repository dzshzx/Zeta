package mobile

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func addAnswering(t *testing.T, c *Core, d *hubtest.Devices, answer func(hubtest.Call) (json.RawMessage, error)) string {
	t.Helper()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(answer)
	}
	return addDevice(t, c, d)
}

func TestDefaultsReadDoesNotOverwriteNewerSettingsPush(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d)
	d.Reply("config.defaults.read", `{"model":"opus","autoCompactEnabled":true}`)
	old := sessionproto.DefaultCoreSettings("claude")
	old.DefaultCwd = "/old"
	fresh := sessionproto.DefaultCoreSettings("codex")
	fresh.DefaultCwd = "/fresh"
	fresh.AutoTitle = false
	d.Handle("system.settings", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		c.Do(func() { c.hub.ReceiveCoreSettings(id, fresh) })
		return json.Marshal(old)
	})
	got, err := c.claudeDefaults(id, "claude")
	if err != nil {
		t.Fatal(err)
	}
	var cached sessionproto.CoreSettings
	c.Do(func() { cached, _ = c.hub.CoreSettings(id) })
	if got.Local.Cwd != "/fresh" || got.Local.AutoTitle || cached != fresh {
		t.Fatalf("旧读取覆盖推送，返回 %+v，缓存 %+v", got.Local, cached)
	}
}

func TestDefaultsReadKeepsNewAutoCompactValue(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d)
	d.Reply("config.defaults.read", `{"autoCompactEnabled":true}`)
	d.Handle("system.settings", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		c.Do(func() { c.hub.RecordAutoCompact(id, false) })
		return json.Marshal(sessionproto.DefaultCoreSettings("claude"))
	})
	got, err := c.claudeDefaults(id, "claude")
	if err != nil {
		t.Fatal(err)
	}
	local := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id})
	if got.Defaults.AutoCompactEnabled == nil || *got.Defaults.AutoCompactEnabled || got.Local.AutoCompact || local.AutoCompact {
		t.Fatal("迟到的默认配置覆盖了已确认的自动压缩开关")
	}
}

func TestAutoCompactWriteDoesNotRequireCoreRead(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d)
	d.Reply("config.defaults.setAutoCompact", `{"autoCompactEnabled":false}`)
	d.FailMethod("system.settings", errors.New("settings unavailable"))
	got, err := c.setClaudeLocal(setLocalParams{Backend: id, AutoCompact: new(false)})
	if err != nil || got.AutoCompact {
		t.Fatalf("单独写入开关失败 %+v %v", got, err)
	}
}

func TestLocalPatchRetainsSuccessfulWrites(t *testing.T) {
	for _, failCLI := range []bool{true, false} {
		c, d := newCore(t)
		id := addDevice(t, c, d)
		if failCLI {
			d.FailMethod("config.defaults.setAutoCompact", errors.New("defaults error"))
		} else {
			d.Reply("config.defaults.setAutoCompact", `{"autoCompactEnabled":false}`)
			d.FailMethod("system.set_settings", errors.New("settings error"))
		}
		_, err := c.setClaudeLocal(setLocalParams{Backend: id, AutoCompact: new(false), AutoTitle: new(false)})
		if err == nil {
			t.Fatal("未报告部分写入失败")
		}
		local := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id})
		if local.AutoCompact != failCLI || local.AutoTitle == failCLI {
			t.Fatalf("本地状态没有保留成功写入的部分，CLI 失败 %v，得到 %+v", failCLI, local)
		}
	}
}

func TestDelayedSettingsWritePreservesNewerSettingsPush(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d)
	old := sessionproto.DefaultCoreSettings("claude")
	old.AutoTitle = false
	old.DefaultCwd = "/old"
	fresh := old
	fresh.DefaultCwd = "/fresh"
	d.Handle("system.set_settings", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		c.Do(func() { c.hub.ReceiveCoreSettings(id, fresh) })
		return json.Marshal(old)
	})
	d.Reply("config.defaults.read", `{"model":"opus"}`)
	current, _ := json.Marshal(fresh)
	d.Reply("system.settings", string(current))
	got, err := c.setClaudeLocal(setLocalParams{Backend: id, AutoTitle: &old.AutoTitle})
	if err != nil {
		t.Fatal(err)
	}
	var cached sessionproto.CoreSettings
	c.Do(func() { cached, _ = c.hub.CoreSettings(id) })
	if got.Cwd != "/fresh" || cached != fresh {
		t.Fatalf("写入回执覆盖推送，目录 %s，缓存 %+v", got.Cwd, cached)
	}
}

func TestClaudeLocalSettings(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.defaults.setAutoCompact" {
			return json.RawMessage(`{"autoCompactEnabled":false}`), nil
		}
		return nil, nil
	})
	got := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id})
	if !got.AutoCompact || !got.AutoTitle || got.CompactPercent != 0 || len(got.CompactPercents) == 0 || got.Cwd == "" {
		t.Fatalf("默认 %+v", got)
	}
	got = call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "autoCompact": false, "autoTitle": false, "compactPercent": 70})
	if got.AutoTitle || got.CompactPercent != 70 || got.AutoCompact {
		t.Fatalf("改后 %+v", got)
	}
	if again := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); again.AutoTitle || again.CompactPercent != 70 || again.AutoCompact {
		t.Fatalf("读回 %+v", again)
	}
	raw, _ := json.Marshal(map[string]any{"backend": "gone"})
	if out := string(c.Call("claudecfg.local", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("没有的设备答 %s", out)
	}
}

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
	autoCompact := false
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		switch call.Method {
		case "config.defaults.read":
			b, _ := json.Marshal(map[string]any{
				"model": "opus", "permissionMode": "default", "efforts": []any{}, "effort": "", "compactWindow": 0, "autoCompactEnabled": autoCompact,
			})
			return b, nil
		case "config.defaults.setAutoCompact":
			if failSet {
				return nil, errors.New("remote write failed")
			}
			synced = true
			autoCompact, _ = call.Params["value"].(bool)
			b, _ := json.Marshal(map[string]any{
				"model": "opus", "permissionMode": "default", "efforts": []any{}, "effort": "", "compactWindow": 0, "autoCompactEnabled": autoCompact,
			})
			return b, nil
		default:
			return nil, nil
		}
	})
	merged := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if merged.Defaults.Model != "opus" || merged.Local.AutoCompact {
		t.Fatalf("merged defaults = %+v", merged)
	}
	failSet = true
	raw, _ := json.Marshal(map[string]any{"backend": id, "harness": "claude", "autoCompact": true})
	if out := string(c.Call("claudecfg.setlocal", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("expected sync error, got %s", out)
	}
	afterFail := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if afterFail.Local.AutoCompact {
		t.Fatalf("autoCompact should stay false after remote write failure: %+v", afterFail.Local)
	}
	failSet = false
	afterOK := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "harness": "claude", "autoCompact": true, "compactPercent": 70, "autoTitle": false})
	if !synced || !afterOK.AutoCompact || afterOK.CompactPercent != 70 || afterOK.AutoTitle {
		t.Fatalf("expected core & remote synced, got synced=%v local=%+v", synced, afterOK)
	}
	if got := d.CoreSettings(id); got.AutoCompactPercent != 70 || got.AutoTitle {
		t.Fatalf("core settings not updated: %+v", got)
	}
}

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

	agyModels := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	if len(agyModels.AgentModels) != 0 {
		t.Fatalf("Antigravity 子代理只支持固定档位：%+v", agyModels.AgentModels)
	}
	agyDD := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if agyDD.Effort.InlineValue != "xhigh" || len(agyDD.Effort.InlineLevels) != 4 {
		t.Fatalf("agy defaults effort = %+v", agyDD.Effort)
	}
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

func TestAutoCompactPreservedAcrossNonAutoCompactHarnessAndClearedOnNil(t *testing.T) {
	c, d := newCore(t)
	var claudeAutoCompact *bool
	f := false
	claudeAutoCompact = &f
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.defaults.read" {
			if h, _ := call.Params["harness"].(string); h == "codex" {
				return json.RawMessage(`{"model":"gpt-5","permissionMode":"default"}`), nil
			}
			m := map[string]any{"model": "opus", "permissionMode": "default"}
			if claudeAutoCompact != nil {
				m["autoCompactEnabled"] = *claudeAutoCompact
			}
			b, _ := json.Marshal(m)
			return b, nil
		}
		return nil, nil
	})
	dd := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if dd.Local.AutoCompact {
		t.Fatalf("Claude autoCompact=false 应生效：%+v", dd.Local)
	}
	codexDD := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "codex"})
	if codexDD.Local.AutoCompact {
		t.Fatalf("读取 Codex defaults 不应把已关闭的 autoCompact 覆盖为 true：%+v", codexDD.Local)
	}
	afterCodexSet := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "harness": "codex", "autoTitle": false})
	if afterCodexSet.AutoCompact || afterCodexSet.AutoTitle {
		t.Fatalf("修改 Codex autoTitle 不应把 autoCompact 翻回 true：%+v", afterCodexSet)
	}
	claudeAutoCompact = nil
	ddReset := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if !ddReset.Local.AutoCompact {
		t.Fatalf("外部删掉 autoCompactEnabled 后应恢复默认 true：%+v", ddReset.Local)
	}
	if local := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); !local.AutoCompact {
		t.Fatalf("claudecfg.local 缓存应同步恢复为 true：%+v", local)
	}
}
