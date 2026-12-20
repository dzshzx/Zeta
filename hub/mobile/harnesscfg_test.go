package mobile

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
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
	d.Reply("config.defaults.read", `{"model":"gemini-4-neon"}`)
	old := sessionproto.DefaultCoreSettings("agy")
	old.DefaultCwd = "/old"
	fresh := sessionproto.DefaultCoreSettings("codex")
	fresh.DefaultCwd = "/fresh"
	fresh.AutoTitle = false
	d.Handle("system.settings", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		c.Do(func() { c.hub.ReceiveCoreSettings(id, fresh) })
		return json.Marshal(old)
	})
	got, err := c.harnessDefaults(id, "agy")
	if err != nil {
		t.Fatal(err)
	}
	var cached sessionproto.CoreSettings
	c.Do(func() { cached, _ = c.hub.CoreSettings(id) })
	if got.Local.Cwd != "/fresh" || got.Local.AutoTitle || cached != fresh {
		t.Fatalf("旧读取覆盖推送，返回 %+v，缓存 %+v", got.Local, cached)
	}
}

func TestDelayedSettingsWritePreservesNewerSettingsPush(t *testing.T) {
	c, d := newCore(t)
	id := addDevice(t, c, d)
	old := sessionproto.DefaultCoreSettings("agy")
	old.AutoTitle = false
	old.DefaultCwd = "/old"
	fresh := old
	fresh.DefaultCwd = "/fresh"
	d.Handle("system.set_settings", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		c.Do(func() { c.hub.ReceiveCoreSettings(id, fresh) })
		return json.Marshal(old)
	})
	d.Reply("config.defaults.read", `{"model":"gemini-4-neon"}`)
	current, _ := json.Marshal(fresh)
	d.Reply("system.settings", string(current))
	got, err := c.setHarnessLocal(setLocalParams{Backend: id, AutoTitle: &old.AutoTitle})
	if err != nil {
		t.Fatal(err)
	}
	var cached sessionproto.CoreSettings
	c.Do(func() { cached, _ = c.hub.CoreSettings(id) })
	if got.Cwd != "/fresh" || cached != fresh {
		t.Fatalf("写入回执覆盖推送，目录 %s，缓存 %+v", got.Cwd, cached)
	}
}

func TestHarnessLocalSettings(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		return nil, nil
	})
	got := call[harnessLocal](t, c, "harnesscfg.local", map[string]string{"backend": id})
	if !got.AutoTitle || got.Cwd == "" || len(got.CompactWindows) == 0 || len(got.IdleChoices) == 0 {
		t.Fatalf("默认 %+v", got)
	}
	got = call[harnessLocal](t, c, "harnesscfg.setlocal", map[string]any{"backend": id, "autoTitle": false})
	if got.AutoTitle {
		t.Fatalf("改后 %+v", got)
	}
	if again := call[harnessLocal](t, c, "harnesscfg.local", map[string]string{"backend": id}); again.AutoTitle {
		t.Fatalf("读回 %+v", again)
	}
	raw, _ := json.Marshal(map[string]any{"backend": "gone"})
	if out := string(c.Call("harnesscfg.local", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("没有的设备答 %s", out)
	}
}

func TestHarnessCfgRejectsMissingOrUnsupportedHarness(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(hubtest.Call) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	})
	for _, method := range []string{
		"harnesscfg.defaults",
		"harnesscfg.setdefaults",
		"harnesscfg.models",
		"harnesscfg.assistant_effort",
	} {
		for _, bad := range []string{"", "claude", "unknown"} {
			raw, _ := json.Marshal(map[string]any{"backend": id, "harness": bad})
			if out := string(c.Call(method, raw)); !strings.Contains(out, `"error"`) {
				t.Fatalf("%s(harness=%q) should fail closed, got %s", method, bad, out)
			}
		}
	}
	raw, _ := json.Marshal(map[string]any{"backend": id, "harness": "claude", "autoTitle": false})
	if out := string(c.Call("harnesscfg.setlocal", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("harnesscfg.setlocal(harness=claude) should fail closed, got %s", out)
	}
}

func TestAgyModelChoices(t *testing.T) {
	c, d := newCore(t)
	relay := true
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.models.read" && relay {
			return json.RawMessage(`{"relay":"r","model":"m1","models":[{"id":"m1","displayName":"M One"}]}`), nil
		}
		if call.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"","model":"gemini-4-neon","models":[` +
				`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high"]},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false}` +
				`]}`), nil
		}
		return nil, nil
	})
	got := call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "agy"})
	if got.Source != "relay" || len(got.Models) != 1 || got.Models[0].Label != "M One" || got.Models[0].ID != "m1" {
		t.Fatalf("中转 %+v", got)
	}
	relay = false
	got = call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "agy"})
	if got.Source != "harness" || len(got.Models) != 2 || got.Models[0].Value != "gemini-4-neon" || len(got.AgentModels) != 0 {
		t.Fatalf("Antigravity %+v", got)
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
	got := call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "codex"})
	if len(got.AgentModels) != 2 || got.AgentModels[0].Value != "gpt-6.3-astra" || got.AgentModels[1].Label != "GPT-6-Luna" ||
		!slices.Equal(got.AgentModels[0].EffortLevels, []string{"high", "ultra", "persistent"}) ||
		!slices.Equal(got.AgentModels[1].EffortLevels, []string{"low", "medium", "high"}) ||
		got.AgentModels[1].DefaultEffort != "medium" ||
		!slices.Equal(got.Models[0].EffortLevels, []string{"high"}) {
		t.Fatalf("Codex 子代理与默认模型清单：%+v", got)
	}
}

func effortDevice(t *testing.T) (*Core, *hubtest.Devices, string) {
	t.Helper()
	c, d := newCore(t)
	var mu sync.Mutex
	stored := map[string]map[string]any{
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

func TestHarnessDefaultsCarryEffortProjection(t *testing.T) {
	c, _, id := effortDevice(t)

	models := call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "agy"})
	if len(models.AgentModels) != 0 {
		t.Fatalf("Antigravity 子代理只支持固定档位：%+v", models.AgentModels)
	}
	if models.Effort != nil || models.Rev != 0 {
		t.Fatalf("默认配置还没读到，不该有思考强度投影：%+v", models.Effort)
	}
	agy := call[deviceDefaults](t, c, "harnesscfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if agy.Effort.InlineValue != "xhigh" || len(agy.Effort.InlineLevels) != 4 {
		t.Fatalf("agy defaults effort = %+v", agy.Effort)
	}

	codex := call[deviceDefaults](t, c, "harnesscfg.defaults", map[string]string{"backend": id, "harness": "codex"})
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
		return call[deviceDefaults](t, c, "harnesscfg.setdefaults", params)
	}
	_ = call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "agy"})
	first := call[deviceDefaults](t, c, "harnesscfg.defaults", map[string]string{"backend": id, "harness": "agy"})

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

	_ = call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "codex"})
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
		if out := string(c.Call("harnesscfg.setdefaults", raw)); !strings.Contains(out, `"error"`) {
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
	before := call[deviceDefaults](t, c, "harnesscfg.defaults", map[string]string{"backend": id, "harness": "agy"})
	if len(before.Effort.InlineLevels) != 0 {
		t.Fatalf("模型清单还没读到，Antigravity 不该有档位：%+v", before.Effort)
	}
	models := call[modelChoices](t, c, "harnesscfg.models", map[string]string{"backend": id, "harness": "agy"})
	if models.Effort == nil || models.Effort.InlineValue != "xhigh" || len(models.Effort.InlineLevels) != 4 || models.Rev <= before.Rev {
		t.Fatalf("清单读到后应带重算的投影：%+v，编号 %d → %d", models.Effort, before.Rev, models.Rev)
	}
}

func TestAssistantEffortFollowsChosenOrDefaultModel(t *testing.T) {
	c, d, id := effortDevice(t)
	levels := func(harness, model string) assistantEffort {
		t.Helper()
		return call[assistantEffort](t, c, "harnesscfg.assistant_effort", map[string]string{"backend": id, "harness": harness, "model": model})
	}
	all := []string{"low", "medium", "high", "xhigh"}
	if got := levels("agy", ""); !got.Ready || !slices.Equal(got.Levels, all) {
		t.Fatalf("模型清单和默认配置都没读过，该自己读来再答：%+v", got)
	}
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
	d.Handle("config.defaults.read", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return nil, &hostlink.ReplyError{Message: "读不了"}
	})
	if got := levels("codex", ""); got.Ready || len(got.Levels) != 0 {
		t.Fatalf("默认配置读不到，不该当成读好了：%+v", got)
	}
	if got := levels("codex", "gpt-5.4-mini"); !got.Ready || !slices.Equal(got.Levels, []string{"low", "medium", "high"}) {
		t.Fatalf("Codex 中转：%+v", got)
	}
}

func TestDefaultsReadDoesNotUndoNewerWrite(t *testing.T) {
	c, d, id := effortDevice(t)
	d.Handle("config.defaults.read", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		written, err := c.setHarnessDefaults(setDefaultsParams{
			backendParams: backendParams{Backend: id, Harness: "codex"},
			DefaultsPatch: cfg.DefaultsPatch{Effort: &cfg.EffortPatch{Level: "low"}},
		})
		if err != nil || written.Effort.InlineValue != "low" {
			t.Errorf("写入 %+v %v", written, err)
		}
		return json.RawMessage(`{"model":"","permissionMode":"config","efforts":[],"effort":"high"}`), nil
	})
	got, err := c.harnessDefaults(id, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if got.Defaults.Effort != "low" || got.Effort.InlineValue != "low" {
		t.Fatalf("写入前发起的读取撤销了写入：%+v", got)
	}
}
