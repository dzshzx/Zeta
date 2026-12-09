package mobile

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func answerMobileAgy(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
	if req.Method == "conv.open" {
		h := req.Str("harness")
		if h == "" {
			h = "claude"
		}
		l.Push(`{"type":"conv.state","conv":"` + req.Conv() + `","harness":"` + h + `"}`)
		return nil, nil
	}
	if (req.Method == "quota.get" || req.Method == "quota.usage") && req.Str("harness") == "agy" {
		return json.RawMessage(`{"fresh":true,"snapshot":{"windows":[{"kind":"model_pool","group":"session","used":0.65,"severity":"normal","label":"Gemini Pro"}],"updatedAt":"2099-01-01T00:00:00Z"},"relay":""}`), nil
	}
	if req.Method == "accounts.list" {
		return json.RawMessage(`{"accounts":[],"relays":[]}`), nil
	}
	return json.RawMessage(`{}`), nil
}

// 设备默认工具（device.setharness）驱动首页设备行的额度提示与会话列表/对话状态的 harness 字段。
func TestMobileDeviceHarnessAndSessionState(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) { return answerMobileAgy(l, req) })
	}
	id := addBareDevice(t, c)
	if got := device(t, c, id); got.DefaultHarness != "claude" {
		t.Fatalf("initial DefaultHarness = %q", got.DefaultHarness)
	}
	call[map[string]bool](t, c, "device.setharness", map[string]string{"id": id, "harness": "agy"})
	call[map[string]bool](t, c, "settings.open", nil)
	until(t, c, changed, func() bool {
		r := c.hub.Remote(id)
		_, loaded := r.AccountsFor(sessionproto.HarnessAgy).State()
		return loaded && !r.QuotaFor(sessionproto.HarnessAgy).Refreshing() && r.QuotaFor(sessionproto.HarnessAgy).Shown()
	})
	if got := device(t, c, id); got.DefaultHarness != "agy" || got.Used != "65%" {
		t.Fatalf("agy device hint: %+v", got)
	}

	d.Push(id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s-agy", Title: "Agy 会话", Cwd: "/w", Harness: "agy", Updated: 10},
	}})
	c.Do(func() {})
	st := fullState(t, c)
	if len(st.Sessions) != 1 || st.Sessions[0].Harness != "agy" {
		t.Fatalf("sessions: %+v", st.Sessions)
	}
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && ch.Conv != nil })
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || fg.Harness != "agy" || !fg.CanSwitchHarness {
		t.Fatalf("new agy chat: %+v", fg)
	}
}

// 输入栏切换工具（composer.harness）与配置页模型列表（claudecfg.models 带 harness=agy）互不串缓存，且不可调模型显式序列化 effort_levels:[]。
func TestMobileComposerHarnessAndModels(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		x.mu.Lock()
		x.calls = append(x.calls, req)
		x.mu.Unlock()
		if req.Method == "config.models.read" && req.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"gemini-pro-orchestrator-neon","models":[` +
				`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]}` +
				`]}`), nil
		}
		if req.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		}
		return nil, nil
	})
	fg := fullState(t, x.c).ForegroundChat()
	if fg == nil || fg.Harness != "claude" || !fg.CanSwitchHarness {
		t.Fatalf("initial chat: %+v", fg)
	}
	call[map[string]bool](t, x.c, "composer.harness", map[string]string{"value": "agy"})
	hCall := x.waitCall(t, "conv.harness")
	if hCall.Str("value") != "agy" {
		t.Fatalf("conv.harness: %s", hCall.JSON())
	}
	x.push(t, `"harness":"agy"`)
	id := fullState(t, x.c).Devices[0].ID // 触发 modelMenu 启动 agy 的 ModelCatalog 查询
	until(t, x.c, x.changed, func() bool {
		s := x.c.hub.CachedModelSource(id, "agy")
		return s != nil && s.Ready()
	})
	rawState := string(x.c.Call("state.delta", []byte(`{"since":0}`)))
	if !strings.Contains(rawState, `"effort_levels":[]`) {
		t.Fatalf("不可调默认模型在空白对话上必须显式序列化 effort_levels:[]，实际：%s", rawState)
	}
	if comp := composerOf(t, x.c); len(comp.Model.Orchestrators) != 0 || len(comp.Model.Latest) != 2 ||
		comp.Model.Latest[0].Value != "gemini-pro-orchestrator-neon" || comp.Model.Latest[1].Value != "gemini-4-neon" {
		t.Fatalf("composer agy models (single orchestrator): %+v", comp.Model)
	}
	rawModels := string(x.c.Call("claudecfg.models", []byte(`{"backend":"`+id+`","harness":"agy"}`)))
	if !strings.Contains(rawModels, `"effortLevels":[]`) {
		t.Fatalf("claudecfg.models 不可调模型必须显式序列化 effortLevels:[]，实际：%s", rawModels)
	}
	got := call[modelChoices](t, x.c, "claudecfg.models", map[string]string{"backend": id, "harness": "agy"})
	if got.Source != "harness" || len(got.Models) != 2 || got.Models[0].Value != "gemini-4-neon" ||
		!slices.Equal(got.Models[0].EffortLevels, []string{"low", "medium", "high", "xhigh"}) ||
		got.Models[1].EffortLevels == nil || len(got.Models[1].EffortLevels) != 0 ||
		!got.Models[1].Orchestrator || got.Models[1].Preset != "Neon" {
		t.Fatalf("claudecfg.models(agy): %+v", got)
	}
}

// 多个 Orchestrator 预设在输入栏菜单里收进 Orchestrators 二级列表（短名 Neon/Carbon），用量显示友好模型名。
func TestMobileComposerMultipleOrchestratorsAndUsageModelName(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		if req.Method == "config.models.read" && req.Str("harness") == "agy" {
			return json.RawMessage(`{"relay":"","model":"gemini-pro-orchestrator-neon","models":[` +
				`{"id":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh"]},` +
				`{"id":"gemini-pro-orchestrator-neon","displayName":"Orchestrator (Neon)","supportsEffort":false,"supportedEffortLevels":[]},` +
				`{"id":"gemini-pro-orchestrator","displayName":"Orchestrator (Carbon)","supportsEffort":false,"supportedEffortLevels":[]}` +
				`]}`), nil
		}
		return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
	})
	call[map[string]bool](t, x.c, "composer.harness", map[string]string{"value": "agy"})
	x.push(t, `"harness":"agy","model":"gemini-pro-orchestrator-neon","usage":{"model":"gemini-pro-orchestrator-neon"}`)
	id := fullState(t, x.c).Devices[0].ID
	until(t, x.c, x.changed, func() bool {
		s := x.c.hub.CachedModelSource(id, "agy")
		return s != nil && s.Ready()
	})
	comp := composerOf(t, x.c)
	if len(comp.Model.Orchestrators) != 2 || comp.Model.Orchestrators[0].Name != "Neon" || comp.Model.Orchestrators[1].Name != "Carbon" {
		t.Fatalf("Orchestrators = %+v", comp.Model.Orchestrators)
	}
	if len(comp.Model.Latest) != 1 || comp.Model.Latest[0].Value != "gemini-4-neon" {
		t.Fatalf("Latest = %+v", comp.Model.Latest)
	}
	if comp.Model.ChosenName != "Orchestrator (Neon)" {
		t.Fatalf("ChosenName = %q, want Orchestrator (Neon)", comp.Model.ChosenName)
	}
	if comp.Usage.Model != "Orchestrator (Neon)" {
		t.Fatalf("Usage.Model = %q, want Orchestrator (Neon)", comp.Usage.Model)
	}
}

// 账号与中转路由带 harness=agy 时全部打到 AgyAccounts / AgyQuota，支持无 # 的回调链接登录。
func TestMobileAccountsHarnessRouting(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	var codeCall, saveCall hubtest.Call
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			switch req.Method {
			case "accounts.list":
				if req.Str("harness") == "agy" {
					return json.RawMessage(`{"current":{"name":"agy","email":"agy@example.com","current":true},"accounts":[{"name":"agy","email":"agy@example.com","current":true}],"relays":[]}`), nil
				}
				return json.RawMessage(`{"accounts":[],"relays":[]}`), nil
			case "accounts.login_start":
				return json.RawMessage(`{"url":"https://accounts.google.com/o/oauth2/v2/auth?x=1"}`), nil
			case "accounts.login_code":
				codeCall = req
			case "accounts.relay_save":
				saveCall = req
			case "quota.get":
				return quotaAnswer(""), nil
			}
			return json.RawMessage(`{}`), nil
		})
	}
	id := addBareDevice(t, c)
	call[map[string]bool](t, c, "accounts.open", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool {
		_, loaded := c.hub.Remote(id).AccountsFor(sessionproto.HarnessAgy).State()
		return loaded
	})
	v := call[Accounts](t, c, "accounts", map[string]string{"id": id, "harness": "agy"})
	if len(v.Accounts) != 1 || v.Accounts[0].Email != "agy@example.com" {
		t.Fatalf("agy accounts: %+v", v)
	}
	call[map[string]bool](t, c, "accounts.login", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool {
		a := c.hub.Remote(id).AccountsFor(sessionproto.HarnessAgy)
		_, ok := a.Login()
		return ok && a.Working() == ""
	})
	call[map[string]bool](t, c, "accounts.code", map[string]string{"id": id, "harness": "agy", "code": "http://localhost:43115/oauth-callback?code=4/0Axyz"})
	until(t, c, changed, func() bool {
		a := c.hub.Remote(id).AccountsFor(sessionproto.HarnessAgy)
		_, ok := a.Login()
		return !ok && a.Working() == ""
	})
	if codeCall.Str("harness") != "agy" || codeCall.Str("program") != "" {
		t.Fatalf("login_code: %s", codeCall.JSON())
	}
	call[map[string]bool](t, c, "relay.edit", map[string]string{"id": id, "harness": "agy"})
	call[map[string]bool](t, c, "relay.draft", map[string]string{"id": id, "harness": "agy", "name": "g1", "base_url": "https://generativelanguage.googleapis.com", "key": "k-test", "model": "gemini-3.1-pro-high"})
	call[map[string]bool](t, c, "relay.save", map[string]string{"id": id, "harness": "agy"})
	until(t, c, changed, func() bool { return c.relay.saved })
	if saveCall.Str("harness") != "agy" || saveCall.Str("name") != "g1" {
		t.Fatalf("relay_save: %s", saveCall.JSON())
	}
}
