package conv

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func openCodexWithSession(t *testing.T, h *harness, sid, model, effort string, explicitEffort bool) {
	t.Helper()
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	if explicitEffort && effort != "" {
		h.call(1, "conv.effort", map[string]any{"conv": "a", "value": effort})
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "原消息"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		busOutHdr(bridgeproto.Header{Harness: "codex", SessionID: sid}, bridgeproto.SessionInitBody{SessionID: sid, Model: model, Mode: bridgeproto.ModeState{Canonical: "config"}}),
		busOut("codex", bridgeproto.AssistantMessageBody{MessageID: "a1", Blocks: []bridgeproto.ContentBlock{{Type: "text", Text: "原回答"}}}),
		resultOKFor("codex"))
	if !explicitEffort && effort != "" {
		_, id := lastRequest(t, l, "get_settings")
		h.respond(c, l, id, `{"effort":"`+effort+`"}`, "")
	}
	h.settle(c)
}

func TestCodexForkCarriesParentModelAndEffort(t *testing.T) {
	t.Run("未显式指定时起进程带出原会话模型与思考强度", func(t *testing.T) {
		h := newHarness(t)
		openCodexWithSession(t, h, "thr-src", "gpt-5.3", "high", false)

		lastAns := h.item(1, "answer", "原回答")["id"]
		b := h.forkFrom(lastAns)
		st := h.clientState(1, "b")
		if st["model"] != nil || st["reported_model"] != "gpt-5.3" {
			t.Fatalf("分支不应固化用户模型覆盖：model=%v reported_model=%v", st["model"], st["reported_model"])
		}
		if st["effort"] != nil {
			t.Fatalf("原会话未显式覆盖思考强度时分支也不应固化 effort：%v", st["effort"])
		}
		if u, _ := st["usage"].(map[string]any); u["applied_effort"] != "high" {
			t.Fatalf("分支应保留原会话 applied_effort=high 预览：%v", u)
		}

		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "分支追问"})
		h.settle(b)
		args := h.starts[1].Args
		if !slices.Contains(args, "--fork-session") || argAfter(args, "--resume") != "thr-src" ||
			argAfter(args, "--model") != "gpt-5.3" || argAfter(args, "--effort") != "high" {
			t.Fatalf("Codex 分支启动参数应带出原模型和思考强度，实际 %v", args)
		}
	})

	t.Run("原会话先选默认模型但实际在用模型非空时仍优先用户选的而非 default", func(t *testing.T) {
		h := newHarness(t)
		openCodexWithSession(t, h, "thr-src", "gpt-5.4", "medium", false)
		c := h.conv(1, "a")
		h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gpt-5.2"})
		// 模拟 init 尚未刷新 reportedModel 时 c.model 优先
		h.call(1, "conv.model", map[string]any{"conv": "a", "value": ""})
		_, _ = c.Call(func() (any, error) {
			c.reportedModel = "gpt-5.4"
			return nil, nil
		})
		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		if got := h.clientState(1, "b")["reported_model"]; got != "gpt-5.4" {
			t.Fatalf("原会话选了 default 时应回落到 reportedModel=gpt-5.4，实际 %v", got)
		}
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "问"})
		h.settle(b)
		if got := argAfter(h.starts[1].Args, "--model"); got != "gpt-5.4" {
			t.Fatalf("分支启动参数 --model = %q，应为 gpt-5.4", got)
		}
	})

	t.Run("分支后启动前显式换模型与思考强度", func(t *testing.T) {
		h := newHarness(t)
		openCodexWithSession(t, h, "thr-src", "gpt-5.3", "high", true)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		h.call(1, "conv.model", map[string]any{"conv": "b", "value": "gpt-5.4"})
		h.call(1, "conv.effort", map[string]any{"conv": "b", "value": "low"})
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "换模型后发"})
		h.settle(b)

		args := h.starts[1].Args
		if argAfter(args, "--model") != "gpt-5.4" || argAfter(args, "--effort") != "low" {
			t.Fatalf("分支显式修改后应按新选的起进程，实际 %v", args)
		}
	})

	t.Run("分支后启动前显式选默认模型与默认思考强度", func(t *testing.T) {
		h := newHarness(t)
		openCodexWithSession(t, h, "thr-src", "gpt-5.3", "high", false)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		h.call(1, "conv.model", map[string]any{"conv": "b", "value": ""})
		if usage, _ := h.clientState(1, "b")["usage"].(map[string]any); usage["applied_effort"] != "high" {
			t.Fatalf("仅改模型未改继承强度时，usage.applied_effort 应与 fork.effort 保持一致，实际 %v", usage)
		}
		h.call(1, "conv.effort", map[string]any{"conv": "b", "value": ""})
		if usage, _ := h.clientState(1, "b")["usage"].(map[string]any); usage != nil && usage["applied_effort"] != nil && usage["applied_effort"] != "" {
			t.Fatalf("分支显式选默认思考强度后应清掉继承的 applied_effort，实际 %v", usage)
		}
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "恢复默认后发"})
		h.settle(b)

		args := h.starts[1].Args
		if argAfter(args, "--model") != "default" {
			t.Fatalf("分支显式选默认模型后应传 --model default，实际 %v", args)
		}
		if slices.Contains(args, "--effort") {
			t.Fatalf("分支显式选默认思考强度后不应再带 --effort，实际 %v", args)
		}
	})

	t.Run("分支后启动前换到不支持原模式的模型应清掉不兼容继承强度", func(t *testing.T) {
		h := newHarness(t)
		toolOf(&h.m.deps, sessionproto.HarnessCodex).CachedModels = func() json.RawMessage {
			return json.RawMessage(`[
				{"value":"astra","supportsEffort":true,"supportedEffortLevels":["low","medium","persistent"]},
				{"value":"sol","supportsEffort":true,"supportedEffortLevels":["low","ultra"]}
			]`)
		}
		openCodexWithSession(t, h, "thr-src", "astra", "persistent", false)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		h.call(1, "conv.model", map[string]any{"conv": "b", "value": "sol"})
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "切模型"})
		h.settle(b)

		args := h.starts[1].Args
		if argAfter(args, "--model") != "sol" || slices.Contains(args, "--effort") {
			t.Fatalf("切到不支持 persistent 的模型后不应再带 --effort persistent，实际 %v", args)
		}
	})

	t.Run("分支预热进程启动后首轮前切到不支持原模式的模型应向进程重置思考强度", func(t *testing.T) {
		h := newHarness(t)
		toolOf(&h.m.deps, sessionproto.HarnessCodex).CachedModels = func() json.RawMessage {
			return json.RawMessage(`[
				{"value":"astra","supportsEffort":true,"supportedEffortLevels":["low","medium","persistent"]},
				{"value":"sol","supportsEffort":true,"supportedEffortLevels":["low","ultra"]}
			]`)
		}
		openCodexWithSession(t, h, "thr-src", "astra", "persistent", false)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		h.call(1, "conv.prepare", map[string]any{"conv": "b"})
		h.settle(b)
		bl := h.link(1)
		h.call(1, "conv.model", map[string]any{"conv": "b", "value": "sol"})
		h.settle(b)

		if !slices.ContainsFunc(bl.sent, func(line []byte) bool {
			return bytes.Contains(line, []byte(`"action":"apply_flag_settings"`)) && bytes.Contains(line, []byte(`"effort_level":""`))
		}) {
			t.Fatalf("预热进程已起时切到不支持 persistent 的模型应发 effort_level:\"\"，实际 sent=%v", bl.sent)
		}
	})

	t.Run("原会话显式设置模型与强度且分支落地拿会话号后重起不再带 fork 继承参数", func(t *testing.T) {
		h := newHarness(t)
		openCodexWithSession(t, h, "thr-src", "gpt-5.3", "high", true)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		if st := h.clientState(1, "b"); st["effort"] != "high" {
			t.Fatalf("原会话显式设置 effort=high 时分支也应保持 effort=high，实际 %v", st["effort"])
		}
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "分支首轮"})
		bl := h.link(1)
		h.settle(b)
		if argAfter(h.starts[1].Args, "--model") != "gpt-5.3" || argAfter(h.starts[1].Args, "--effort") != "high" {
			t.Fatalf("首轮启动参数应带原模型与原强度，实际 %v", h.starts[1].Args)
		}
		h.feed(b, bl,
			busOutHdr(bridgeproto.Header{Harness: "codex", SessionID: "thr-forked"}, bridgeproto.SessionInitBody{SessionID: "thr-forked", Model: "gpt-5.3", Mode: bridgeproto.ModeState{Canonical: "config"}}),
			busOut("codex", bridgeproto.AssistantMessageBody{MessageID: "fa1", Blocks: []bridgeproto.ContentBlock{{Type: "text", Text: "分支回答"}}}),
			resultOKFor("codex"))
		h.call(1, "conv.effort", map[string]any{"conv": "b", "value": ""})
		bl.emit(host.Exit{})
		h.settle(b)
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "重起后续接"})
		h.settle(b)
		args := h.starts[2].Args
		if argAfter(args, "--resume") != "thr-forked" || slices.Contains(args, "--fork-session") ||
			slices.Contains(args, "--model") || slices.Contains(args, "--effort") {
			t.Fatalf("已有新会话号且切回默认后重起不应再带旧 fork 继承参数，实际 %v", args)
		}
	})
}

func TestAgyForkCarriesParentModelAndRespectsDefaultEffort(t *testing.T) {
	t.Run("未手动改过思考强度时分叉只带模型不传 --effort 以保留跟随默认", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessAgy})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "原消息"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: "agy-src"}, bridgeproto.SessionInitBody{SessionID: "agy-src", Model: "gemini-4-carbon", Mode: bridgeproto.ModeState{Canonical: "auto"}}),
			busOut("agy", bridgeproto.AssistantMessageBody{MessageID: "a1", Blocks: []bridgeproto.ContentBlock{{Type: "text", Text: "原回答"}}}),
			resultOKFor("agy"))
		_, id := lastRequest(t, l, "get_settings")
		h.respond(c, l, id, `{"model":"gemini-4-carbon","effort":"high"}`, "")
		h.settle(c)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		st := h.clientState(1, "b")
		if st["effort"] != nil {
			t.Fatalf("非显式覆盖分叉不应固化 effort：%v", st["effort"])
		}
		if u, _ := st["usage"].(map[string]any); u["applied_effort"] != "high" {
			t.Fatalf("分叉初始预览 applied_effort = %v，应为 high", u)
		}
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "分支追问"})
		h.settle(b)
		args := h.starts[1].Args
		if !slices.Contains(args, "--fork-session") || argAfter(args, "--resume") != "agy-src" ||
			argAfter(args, "--model") != "gemini-4-carbon" {
			t.Fatalf("Antigravity 分支应带原模型与分叉参数，实际 %v", args)
		}
		if slices.Contains(args, "--effort") {
			t.Fatalf("未手动覆写时 Antigravity 分支不应传 --effort（避免锁死 effortOverridden），实际 %v", args)
		}
	})

	t.Run("原会话手动改过思考强度时分叉保留 --effort", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessAgy})
		h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "low"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "原消息"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l,
			busOutHdr(bridgeproto.Header{Harness: "agy", SessionID: "agy-src2"}, bridgeproto.SessionInitBody{SessionID: "agy-src2", Model: "gemini-4-carbon", Mode: bridgeproto.ModeState{Canonical: "auto"}}),
			busOut("agy", bridgeproto.AssistantMessageBody{MessageID: "a1", Blocks: []bridgeproto.ContentBlock{{Type: "text", Text: "原回答"}}}),
			resultOKFor("agy"))
		h.settle(c)

		b := h.forkFrom(h.item(1, "answer", "原回答")["id"])
		if got := h.clientState(1, "b")["effort"]; got != "low" {
			t.Fatalf("显式覆写分叉应保持 effort=low，实际 %v", got)
		}
		h.call(1, "conv.send", map[string]any{"conv": "b", "text": "分支追问"})
		h.settle(b)
		args := h.starts[1].Args
		if argAfter(args, "--model") != "gemini-4-carbon" || argAfter(args, "--effort") != "low" {
			t.Fatalf("显式覆写分叉应带出原模型和手动强度，实际 %v", args)
		}
	})
}
