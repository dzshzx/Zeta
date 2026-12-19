package mobile

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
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
	merged := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if merged.Defaults.Model != "opus" || merged.Local.AutoCompact {
		t.Fatalf("merged defaults = %+v", merged)
	}
	failSet = true
	raw, _ := json.Marshal(map[string]any{"backend": id, "harness": "claude", "autoCompact": true})
	if out := string(c.Call("claudecfg.setlocal", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("expected sync error, got %s", out)
	}
	afterFail := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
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

func effortDevice(t *testing.T) (*Core, *hubtest.Devices, string) {
	t.Helper()
	c, d := newCore(t)
	var mu sync.Mutex
	stored := map[string]map[string]any{
		"":      {"model": "opus", "permissionMode": "default", "efforts": []any{map[string]any{"model": "claude-opus-5-5", "level": "high"}}, "effort": "medium"},
		"agy":   {"model": "gemini-4-neon", "permissionMode": "auto", "efforts": []any{}, "effort": "xhigh"},
		"codex": {"model": "", "permissionMode": "config", "efforts": []any{}, "effort": "high"},
	}
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		defaults := stored[call.Str("harness")]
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
		case "config.defaults.setModel":
			defaults["model"], defaults["effort"] = call.Str("value"), ""
		case "config.defaults.setEffort":
			defaults["effort"] = call.Str("value")
		case "config.defaults.setPermissionMode":
			defaults["permissionMode"] = call.Str("value")
		default:
			return nil, nil
		}
		return json.Marshal(defaults)
	})
	return c, d, id
}

func TestClaudeDefaultsCarryEffortProjection(t *testing.T) {
	c, _, id := effortDevice(t)
	dd := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if dd.Effort.Mode != "fixed" || len(dd.Effort.Rows) < 2 {
		t.Fatalf("claude defaults effort = %+v", dd.Effort)
	}
	if dd.Effort.Rows[0].Model != "claude-opus-5-5" || dd.Effort.Rows[0].Title != "Opus 5.5" || dd.Effort.Rows[0].Value != "high" {
		t.Fatalf("claude first row = %+v", dd.Effort.Rows[0])
	}
	if last := dd.Effort.Rows[len(dd.Effort.Rows)-1]; last.Model != "" || last.Value != "medium" {
		t.Fatalf("claude other-models row = %+v", last)
	}

	models := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	if len(models.AgentModels) != 0 {
		t.Fatalf("Antigravity 子代理只支持固定档位：%+v", models.AgentModels)
	}
	if models.Effort != nil || models.Rev != 0 {
		t.Fatalf("默认配置还没读到，不该有思考强度投影：%+v", models.Effort)
	}
	agy := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if agy.Effort.InlineValue != "xhigh" || len(agy.Effort.InlineLevels) != 4 {
		t.Fatalf("agy defaults effort = %+v", agy.Effort)
	}

	codex := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "codex"})
	if !codex.Effort.InlineClearable || codex.Effort.InlineValue != "high" || len(codex.Effort.InlineLevels) == 0 {
		t.Fatalf("codex defaults effort = %+v", codex.Effort)
	}
}

func TestSetDefaultsReturnsFreshEffortProjection(t *testing.T) {
	c, d, id := effortDevice(t)
	set := func(harness string, change map[string]any) deviceDefaults {
		t.Helper()
		params := map[string]any{"backend": id, "harness": harness}
		maps.Copy(params, change)
		return call[deviceDefaults](t, c, "claudecfg.setdefaults", params)
	}
	_ = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	first := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "agy"})

	lower := set("agy", map[string]any{"effort": map[string]any{"model": "", "level": "low"}})
	if lower.Defaults.Effort != "low" || lower.Effort.InlineValue != "low" || len(lower.Effort.InlineLevels) != 4 || lower.Rev <= first.Rev {
		t.Fatalf("改思考强度后 %+v", lower)
	}
	orchestrator := set("agy", map[string]any{"model": "gemini-pro-orchestrator-neon"})
	if orchestrator.Defaults.Model != "gemini-pro-orchestrator-neon" || len(orchestrator.Effort.InlineLevels) != 0 || orchestrator.Rev <= lower.Rev {
		t.Fatalf("Orchestrator 不应展示内联思考强度：%+v", orchestrator)
	}
	var catalogModel string
	c.Do(func() { catalogModel = c.hub.CachedModelSource(id, "agy").Catalog().Model })
	if catalogModel != "gemini-pro-orchestrator-neon" {
		t.Fatalf("输入栏的默认模型没跟上：%q", catalogModel)
	}
	if mode := set("agy", map[string]any{"permissionMode": "plan"}); mode.Defaults.PermissionMode != "plan" || len(mode.Effort.InlineLevels) != 0 {
		t.Fatalf("改权限模式后 %+v", mode)
	}

	_ = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "codex"})
	mini := set("codex", map[string]any{"model": "gpt-5.4-mini"})
	if !mini.Effort.InlineClearable || mini.Effort.InlineValue != "" || len(mini.Effort.InlineLevels) != 3 {
		t.Fatalf("codex relay mini effort = %+v", mini.Effort)
	}

	d.FailMethod("config.defaults.setEffort", errors.New("disk full"))
	for _, change := range []map[string]any{
		{"effort": map[string]any{"level": "high"}},
		{},
		{"model": "a", "speed": "b"},
	} {
		params := map[string]any{"backend": id, "harness": "agy"}
		maps.Copy(params, change)
		raw, _ := json.Marshal(params)
		if out := string(c.Call("claudecfg.setdefaults", raw)); !strings.Contains(out, `"error"`) {
			t.Fatalf("%v 应报错，得到 %s", change, out)
		}
	}
	raw, _ := json.Marshal(map[string]any{"backend": id, "method": "config.defaults.setModel", "params": map[string]any{"value": "x"}})
	if out := string(c.Call("core", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("默认配置不应能绕过中枢写入：%s", out)
	}
}

func TestModelChoicesReprojectEffortWithKnownDefaults(t *testing.T) {
	c, _, id := effortDevice(t)
	before := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if len(before.Effort.InlineLevels) != 0 {
		t.Fatalf("模型清单还没读到，Antigravity 不该有档位：%+v", before.Effort)
	}
	models := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	if models.Effort == nil || models.Effort.InlineValue != "xhigh" || len(models.Effort.InlineLevels) != 4 || models.Rev <= before.Rev {
		t.Fatalf("清单读到后应带重算的投影：%+v，编号 %d → %d", models.Effort, before.Rev, models.Rev)
	}
}

func TestAssistantEffortFollowsChosenOrDefaultModel(t *testing.T) {
	c, _, id := effortDevice(t)
	levels := func(harness, model string) assistantEffort {
		t.Helper()
		return call[assistantEffort](t, c, "claudecfg.assistant_effort", map[string]string{"backend": id, "harness": harness, "model": model})
	}
	if got := levels("agy", "gemini-4-neon"); got.Ready || len(got.Levels) != 0 {
		t.Fatalf("模型清单还没读到，不该当成读好了：%+v", got)
	}
	_ = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	if got := levels("agy", ""); got.Ready {
		t.Fatalf("跟随默认模型而默认配置还没读到：%+v", got)
	}
	all := []string{"low", "medium", "high", "xhigh"}
	for _, model := range []string{"gemini-4-neon", "gemini-4-neon-high"} {
		if got := levels("agy", model); !got.Ready || !slices.Equal(got.Levels, all) {
			t.Fatalf("%s：%+v", model, got)
		}
	}
	for _, model := range []string{"gemini-pro-orchestrator-neon", "gone"} {
		if got := levels("agy", model); !got.Ready || len(got.Levels) != 0 {
			t.Fatalf("%s 不能选思考强度：%+v", model, got)
		}
	}
	_ = call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if got := levels("agy", ""); !got.Ready || !slices.Equal(got.Levels, all) {
		t.Fatalf("跟随默认模型：%+v", got)
	}

	_ = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id, "harness": "codex"})
	if got := levels("codex", "gpt-5.4-mini"); !got.Ready || !slices.Equal(got.Levels, []string{"low", "medium", "high"}) {
		t.Fatalf("Codex 中转：%+v", got)
	}
}

func TestDefaultsReadDoesNotUndoNewerWrite(t *testing.T) {
	c, d, id := effortDevice(t)
	d.Handle("config.defaults.read", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		written, err := c.setClaudeDefaults(setDefaultsParams{
			backendParams: backendParams{Backend: id, Harness: "codex"},
			DefaultsPatch: cfg.DefaultsPatch{Effort: &cfg.EffortPatch{Level: "low"}},
		})
		if err != nil || written.Effort.InlineValue != "low" {
			t.Errorf("写入 %+v %v", written, err)
		}
		return json.RawMessage(`{"model":"","permissionMode":"config","efforts":[],"effort":"high"}`), nil
	})
	got, err := c.claudeDefaults(id, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if got.Defaults.Effort != "low" || got.Effort.InlineValue != "low" {
		t.Fatalf("写入前发起的读取撤销了写入：%+v", got)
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
	dd := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if dd.Local.AutoCompact {
		t.Fatalf("Claude autoCompact=false 应生效：%+v", dd.Local)
	}
	codexDD := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "codex"})
	if codexDD.Local.AutoCompact {
		t.Fatalf("读取 Codex defaults 不应把已关闭的 autoCompact 覆盖为 true：%+v", codexDD.Local)
	}
	afterCodexSet := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "harness": "codex", "autoTitle": false})
	if afterCodexSet.AutoCompact || afterCodexSet.AutoTitle {
		t.Fatalf("修改 Codex autoTitle 不应把 autoCompact 翻回 true：%+v", afterCodexSet)
	}
	claudeAutoCompact = nil
	ddReset := call[deviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if !ddReset.Local.AutoCompact {
		t.Fatalf("外部删掉 autoCompactEnabled 后应恢复默认 true：%+v", ddReset.Local)
	}
	if local := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); !local.AutoCompact {
		t.Fatalf("claudecfg.local 缓存应同步恢复为 true：%+v", local)
	}
}
