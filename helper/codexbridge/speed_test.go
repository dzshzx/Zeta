package codexbridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

// newSpeedHarness 起一个桥接：fast-only 只有 Fast，both 两档都有，plain 只有标准；thread 是 Codex 打开会话时报的速度档（空为 null）。
func newSpeedHarness(t *testing.T, opts bridgekit.Options, model, thread string) (h *testHarness, turnSpeed func() any) {
	t.Helper()
	return newConfiguredSpeedHarness(t, opts, model, thread, nil)
}

func newConfiguredSpeedHarness(t *testing.T, opts bridgekit.Options, model, thread string, config map[string]any) (h *testHarness, turnSpeed func() any) {
	t.Helper()
	h = newConfiguredHarness(t, RunOptions{Options: opts}, config)
	h.srv.on("model/list", func(id, params json.RawMessage) {
		var p struct{ IncludeHidden bool }
		_ = json.Unmarshal(params, &p)
		entry := func(name string, tiers ...string) map[string]any {
			list := []any{}
			for _, tier := range tiers {
				list = append(list, map[string]any{"id": tier, "name": tier, "description": ""})
			}
			return map[string]any{"id": name, "model": name, "displayName": name, "isDefault": name == "both", "serviceTiers": list}
		}
		models := []any{entry("both", "ultrafast", "priority", "flex"), entry("fast-only", "priority"), entry("plain")}
		if p.IncludeHidden { // 同 Codex：没要就不给
			hidden := entry("hidden", "priority")
			hidden["hidden"] = true
			models = append(models, hidden)
		}
		h.srv.reply(id, map[string]any{"data": models})
	})
	h.b.loadModels()
	method := "thread/start"
	if opts.Resume != "" {
		if opts.ForkSession {
			method = "thread/fork"
		} else {
			method = "thread/resume"
		}
	}
	h.srv.on(method, func(id, _ json.RawMessage) {
		reply := map[string]any{"model": model, "thread": map[string]any{"id": "thr-1"}, "serviceTier": nil}
		if thread != "" {
			reply["serviceTier"] = thread
		}
		h.srv.reply(id, reply)
	})
	h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlInitialize})
	next := h.turns()
	return h, func() any { return next().ServiceTier }
}

func (h *testHarness) setSpeed(value string) bridgeproto.ControlResponseBody {
	h.t.Helper()
	return h.controlReq(bridgeproto.ControlRequestBody{
		Action:      bridgeproto.ControlApplyFlagSettings,
		ServiceTier: strPtr(value),
	})
}

func (h *testHarness) appliedSpeed() string {
	h.t.Helper()
	var res bridgeproto.SettingsResult
	h.decodeControlResult(h.controlReq(bridgeproto.ControlRequestBody{
		Action: bridgeproto.ControlGetSettings,
	}), &res)
	return res.ServiceTier
}

func TestModelListCarriesSpeedTiers(t *testing.T) {
	h, _ := newSpeedHarness(t, bridgekit.Options{}, "both", "")
	var models []bridgeproto.ModelOption
	h.b.RunOnLoop(func() { models = slices.Clone(h.b.models) })
	got := map[string][]string{}
	for _, m := range models {
		got[m.Value] = m.SpeedTiers
	}
	if _, shown := got["hidden"]; shown || !slices.Equal(got["both"], []string{"priority", "ultrafast"}) || !slices.Equal(got["fast-only"], []string{"priority"}) || len(got["plain"]) != 0 {
		t.Fatalf("各模型的速度档：%v", got)
	}
}

func TestStandardSpeedSentWhenUnset(t *testing.T) {
	h, turnSpeed := newSpeedHarness(t, bridgekit.Options{}, "both", "")
	if applied, sent := h.appliedSpeed(), turnSpeed(); applied != "default" || sent != "default" {
		t.Fatalf("没设时报的是 %v，带的是 %v", applied, sent)
	}
}

// 模型清单里没有速度档的（旧版 Codex、不支持的服务商/中转）不带：旧版与中转认不得 serviceTier。
func TestSpeedNotSentWithoutTiers(t *testing.T) {
	h := newConfiguredHarness(t, RunOptions{}, map[string]any{"service_tier": "priority"})
	h.b.loadModels()
	if got := h.turns()().ServiceTier; got != nil {
		t.Fatalf("无速度档清单（含中转/旧版）即便配置了 service_tier 也不该带速度档：%v", got)
	}
}

func TestForkInheritsConfigUltrafastDegradeToFast(t *testing.T) {
	h, turnSpeed := newConfiguredSpeedHarness(t, bridgekit.Options{Resume: "thr-src", ForkSession: true}, "fast-only", "", map[string]any{"service_tier": "ultrafast"})
	if applied, sent := h.appliedSpeed(), turnSpeed(); applied != "priority" || sent != "priority" {
		t.Fatalf("分支继承默认 Ultrafast 在 fast-only 上应退到 priority：applied=%v sent=%v", applied, sent)
	}
}

func TestSpeedKeptForHiddenAndUnlistedModels(t *testing.T) {
	h, turnSpeed := newSpeedHarness(t, bridgekit.Options{Resume: "thr-1"}, "both", "priority")
	for _, model := range []string{"hidden", "vendor/both"} {
		h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlSetModel, Model: model})
		if applied, sent := h.appliedSpeed(), turnSpeed(); applied != "priority" || sent != "priority" {
			t.Fatalf("模型 %s 报的是 %v、带的是 %v", model, applied, sent)
		}
	}
}

// 新对话按默认 Ultrafast 逐档退档，换到支持的模型时恢复；界面显示和开轮请求用同一档。
func TestConfiguredSpeedFollowsModel(t *testing.T) {
	for _, reported := range []string{"", "default"} {
		t.Run(fmt.Sprintf("thread=%q", reported), func(t *testing.T) {
			h, turnSpeed := newConfiguredSpeedHarness(t, bridgekit.Options{}, "fast-only", reported, map[string]any{"service_tier": "ultrafast"})
			for _, step := range []struct{ model, want string }{
				{"fast-only", "priority"}, {"both", "ultrafast"}, {"plain", "default"}, {"fast-only", "priority"},
			} {
				h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlSetModel, Model: step.model})
				if applied, sent := h.appliedSpeed(), turnSpeed(); applied != step.want || sent != step.want {
					t.Fatalf("模型 %s 报的是 %v、带的是 %v，应为 %s", step.model, applied, sent, step.want)
				}
			}
			h.setSpeed("ultrafast")
			if applied, sent := h.appliedSpeed(), turnSpeed(); applied != "default" || sent != "default" {
				t.Fatalf("手动选择不支持的档位时报的是 %v、带的是 %v，应为标准", applied, sent)
			}
		})
	}
	// 配置默认 Fast（priority）在仅支持标准的模型上开新会话后，换到支持 Fast 的模型同样恢复 priority。
	hFast, turnFast := newConfiguredSpeedHarness(t, bridgekit.Options{}, "plain", "default", map[string]any{"service_tier": "priority"})
	for _, step := range []struct{ model, want string }{
		{"plain", "default"}, {"fast-only", "priority"}, {"both", "priority"},
	} {
		hFast.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlSetModel, Model: step.model})
		if applied, sent := hFast.appliedSpeed(), turnFast(); applied != step.want || sent != step.want {
			t.Fatalf("默认 Fast 模型 %s 报的是 %v、带的是 %v，应为 %s", step.model, applied, sent, step.want)
		}
	}
}

func TestChosenSpeedSentEveryTurn(t *testing.T) {
	h, turnSpeed := newSpeedHarness(t, bridgekit.Options{}, "both", "")
	for _, want := range []string{"ultrafast", "priority", "default"} {
		if resp := h.setSpeed(want); !resp.OK {
			t.Fatalf("选 %s：%+v", want, resp)
		}
		if got := h.appliedSpeed(); got != want {
			t.Fatalf("选 %s 后报的是 %v", want, got)
		}
		for range 2 {
			if got := turnSpeed(); got != want {
				t.Fatalf("选 %s 后这一轮带的是 %v", want, got)
			}
		}
	}
	if resp := h.setSpeed("warp"); resp.OK {
		t.Fatalf("认不出的速度档应报错：%+v", resp)
	}
}

func TestTokenUsageCarriesSpeedSentForTurn(t *testing.T) {
	h, _ := newConfiguredSpeedHarness(t, bridgekit.Options{}, "fast-only", "", map[string]any{"service_tier": "ultrafast"})
	started := make(chan struct{}, 1)
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-1", "status": "inProgress"}})
		started <- struct{}{}
	})
	h.sendUserText("u", "hi")
	<-started
	h.setSpeed("default")
	h.srv.notify("thread/tokenUsage/updated", map[string]any{
		"threadId": "thr-1", "turnId": "turn-1", "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 500}},
	})
	ev := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.UsageUpdateBody)
		return ok
	})
	u := ev.Body.(bridgeproto.UsageUpdateBody)
	if u.ServiceTier != "priority" {
		t.Fatalf("本轮用量应按开轮时退到的 Fast 计价：%+v", u)
	}
}

func TestModelReroutedUpdatesActiveTurnUsageModelAndTier(t *testing.T) {
	h, _ := newSpeedHarness(t, bridgekit.Options{}, "both", "")
	h.setSpeed("ultrafast")
	started := make(chan struct{}, 1)
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-r", "status": "inProgress"}})
		started <- struct{}{}
	})
	h.sendUserText("u", "hi")
	<-started
	h.srv.notify("model/rerouted", map[string]any{"fromModel": "both", "toModel": "plain", "reason": "capacity"})
	h.srv.notify("thread/tokenUsage/updated", map[string]any{
		"threadId": "thr-1", "turnId": "turn-r", "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 500}},
	})
	ev := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.UsageUpdateBody)
		return ok
	})
	u := ev.Body.(bridgeproto.UsageUpdateBody)
	if u.Model != "plain" || u.ServiceTier != "default" {
		t.Fatalf("model/rerouted 后本轮用量应同步更新为目标模型与对应档位：%+v", u)
	}
}

// 续接的会话沿用 Codex 恢复的那一档。换到不支持的模型按标准跑，换回来恢复：Codex 会把会话改成标准，不会自己换回来。
func TestResumedSpeedSurvivesUnsupportedModel(t *testing.T) {
	h, turnSpeed := newSpeedHarness(t, bridgekit.Options{Resume: "thr-1"}, "both", "ultrafast")
	for _, step := range []struct{ model, want string }{
		{"both", "ultrafast"}, {"fast-only", "default"}, {"plain", "default"}, {"both", "ultrafast"},
	} {
		h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlSetModel, Model: step.model})
		if got := h.appliedSpeed(); got != step.want {
			t.Fatalf("模型 %s 报的是 %v，应为 %s", step.model, got, step.want)
		}
		if got := turnSpeed(); got != step.want {
			t.Fatalf("模型 %s 这一轮带的是 %v，应为 %s", step.model, got, step.want)
		}
	}
}

// 压缩与审查的请求带不了模型、思考强度和速度档：先写进会话设置，再发请求。
func TestThreadSettingsSyncedBeforeCompactAndReview(t *testing.T) {
	for _, tc := range []struct{ command, method string }{{"/compact", "thread/compact/start"}, {"/review", "review/start"}} {
		t.Run(tc.method, func(t *testing.T) {
			h, _ := newSpeedHarness(t, bridgekit.Options{}, "both", "")
			h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlSetModel, Model: "fast-only"})
			h.controlReq(bridgeproto.ControlRequestBody{Action: bridgeproto.ControlApplyFlagSettings, EffortLevel: strPtr("high")})
			h.setSpeed("priority")
			calls := make(chan string, 4)
			h.srv.on("thread/settings/update", func(id, params json.RawMessage) {
				var p struct{ ThreadID, Model, Effort, ServiceTier string }
				_ = json.Unmarshal(params, &p)
				calls <- fmt.Sprint(p)
				h.srv.reply(id, map[string]any{})
			})
			h.srv.on(tc.method, func(id, _ json.RawMessage) {
				calls <- tc.method
				h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-x", "status": "completed"}})
			})
			h.sendUserText("u", tc.command)
			if first, second := <-calls, <-calls; first != "{thr-1 fast-only high priority}" || second != tc.method {
				t.Fatalf("发出的顺序：%q、%q", first, second)
			}
		})
	}
}

func TestTokenUsageCarriesBillingIdentity(t *testing.T) {
	runCase := func(t *testing.T, authJSON string, cfg map[string]any) string {
		t.Helper()
		home := t.TempDir()
		if authJSON != "" {
			if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte(authJSON), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		h, _ := newConfiguredSpeedHarness(t, bridgekit.Options{Home: home}, "both", "", cfg)
		started := make(chan struct{}, 1)
		h.srv.on("turn/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "turn-b", "status": "inProgress"}})
			started <- struct{}{}
		})
		h.sendUserText("u", "hi")
		<-started
		h.srv.notify("thread/tokenUsage/updated", map[string]any{
			"threadId": "thr-1", "turnId": "turn-b", "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 500}},
		})
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.UsageUpdateBody)
			return ok
		})
		var billing string
		h.b.RunOnLoop(func() {
			if h.b.activeTurn != nil {
				billing = h.b.activeTurn.usage.Billing
			}
		})
		return billing
	}

	t.Run("chatgpt_oauth", func(t *testing.T) {
		t.Setenv("OPENAI_BASE_URL", "")
		t.Setenv("OPENAI_API_KEY", "")
		if got := runCase(t, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-1","access_token":"tok"}}`, nil); got != "subscription" {
			t.Fatalf("ChatGPT OAuth billing = %q, want subscription", got)
		}
	})
	t.Run("api_key_auth", func(t *testing.T) {
		t.Setenv("OPENAI_BASE_URL", "")
		t.Setenv("OPENAI_API_KEY", "")
		if got := runCase(t, `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-dummy"}`, nil); got != "api" {
			t.Fatalf("API Key auth billing = %q, want api", got)
		}
	})
	t.Run("custom_model_provider", func(t *testing.T) {
		t.Setenv("OPENAI_BASE_URL", "")
		t.Setenv("OPENAI_API_KEY", "")
		if got := runCase(t, `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-1","access_token":"tok"}}`, map[string]any{"model_provider": "cpa"}); got != "relay" {
			t.Fatalf("custom model_provider billing = %q, want relay", got)
		}
	})
	t.Run("third_party_base_url", func(t *testing.T) {
		t.Setenv("OPENAI_BASE_URL", "https://cpa.example.com/v1")
		t.Setenv("OPENAI_API_KEY", "sk-cpa")
		if got := runCase(t, "", nil); got != "relay" {
			t.Fatalf("third-party OPENAI_BASE_URL billing = %q, want relay", got)
		}
	})
}

func TestSpeedWantedMatchesOverrideWithoutAnyTiers(t *testing.T) {
	s := speedState{
		config:    "priority",
		thread:    "priority",
		inherited: true,
		tiers:     map[string][]string{"relay-a": nil},
	}
	if got := s.override("unlisted-relay"); got != "" {
		t.Fatalf("无速度档清单 override = %q, want empty", got)
	}
	if got := s.wanted("unlisted-relay"); got != "default" {
		t.Fatalf("无速度档清单 wanted = %q, want default", got)
	}
	s.chosen = "priority"
	if got := s.wanted("unlisted-relay"); got != "priority" {
		t.Fatalf("显式选择时 wanted = %q, want priority", got)
	}
}
