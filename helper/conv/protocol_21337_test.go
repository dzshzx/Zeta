package conv

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCommandsChangedEvent(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	h.feed(c, l, `{"type":"system","subtype":"commands_changed","commands":[{"name":"review","description":"代码审查"}]}`)
	cmds, _ := h.state(1, "commands").([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "review" {
		t.Fatalf("commands_changed 未刷新命令列表：%v", cmds)
	}

	h.feed(c, l, `{"type":"system","subtype":"commands_updated","commands":[{"name":"plan","description":"规划"}]}`)
	cmds, _ = h.state(1, "commands").([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "plan" {
		t.Fatalf("commands_updated 兼容失效：%v", cmds)
	}
}

func TestControlRequestErrorRollback(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	// 1. set_permission_mode 失败：回滚 user 和 process 模式并报错
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "bypassPermissions"})
	_, modeReqID := lastRequest(t, l, "set_permission_mode")
	h.respond(c, l, modeReqID, "", "策略禁止完全放行")
	mode := h.state(1, "mode").(map[string]any)
	if mode["user"] != "default" || mode["process"] != "default" {
		t.Fatalf("权限模式未回滚：%v", mode)
	}
	if !hasNoticeContaining(h.texts(1), "切换权限模式失败：策略禁止完全放行") {
		t.Fatalf("缺少权限模式报错提示：%v", h.texts(1))
	}

	// 2. set_model 失败：回滚 model 和 reported_model 并报错
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "opus"})
	_, modelReqID := lastRequest(t, l, "set_model")
	h.respond(c, l, modelReqID, "", "模型不可用")
	if h.state(1, "model") != nil {
		t.Fatalf("模型未回滚：%v", h.state(1, "model"))
	}
	if !hasNoticeContaining(h.texts(1), "切换模型失败：模型不可用") {
		t.Fatalf("缺少切换模型报错提示：%v", h.texts(1))
	}

	// 3. apply_flag_settings (effortLevel) 失败：回滚 effort 并报错
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "max"})
	_, effortReqID := lastRequest(t, l, "apply_flag_settings")
	h.respond(c, l, effortReqID, "", "不支持该档位")
	if h.state(1, "effort") != nil {
		t.Fatalf("思考强度未回滚：%v", h.state(1, "effort"))
	}
	if !hasNoticeContaining(h.texts(1), "调整思考强度失败：不支持该档位") {
		t.Fatalf("缺少思考强度报错提示：%v", h.texts(1))
	}
}

func TestManualModeAliasNormalized(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "manual"})
	if mode := h.state(1, "mode").(map[string]any); mode["user"] != "default" {
		t.Fatalf("manual 应映射为 default：%v", mode)
	}
}

func TestSystemEvents21337(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	// 压缩失败：清除 compacting 状态并上报错误
	h.feed(c, l, `{"type":"system","subtype":"status","status":"compacting"}`)
	if h.state(1, "status_code") != "statusCompacting" {
		t.Fatalf("应进入压缩状态：%v", h.state(1, "status_code"))
	}
	h.feed(c, l, `{"type":"system","subtype":"status","status":null,"compact_result":"failed","compact_error":"token 超限"}`)
	if h.state(1, "status") != "" {
		t.Fatalf("压缩失败后应清除状态：%v", h.state(1, "status"))
	}
	if !hasNoticeContaining(h.texts(1), "压缩上下文失败：token 超限") {
		t.Fatalf("缺少压缩失败提示：%v", h.texts(1))
	}

	// session_writes_lost
	h.feed(c, l, `{"type":"system","subtype":"session_writes_lost","error_code":"ENOSPC","lost":["transcript","global_config"]}`)
	if !hasNoticeContaining(h.texts(1), "磁盘空间不足") || !hasNoticeContaining(h.texts(1), "会话记录") {
		t.Fatalf("缺少写入丢失提示：%v", h.texts(1))
	}

	// model_fallback
	h.feed(c, l, `{"type":"system","subtype":"model_fallback","trigger":"overloaded","original_model":"claude-opus-5-5","fallback_model":"claude-sonnet-5-5"}`)
	if h.state(1, "reported_model") != "claude-sonnet-5-5" {
		t.Fatalf("model_fallback 未更新 reported_model：%v", h.state(1, "reported_model"))
	}
	if !hasNoticeContaining(h.texts(1), "claude-opus-5-5") || !hasNoticeContaining(h.texts(1), "claude-sonnet-5-5") {
		t.Fatalf("缺少模型降级提示：%v", h.texts(1))
	}
	// 带了说明（content）时原样显示 Claude Code 的说明
	h.feed(c, l, `{"type":"system","subtype":"model_fallback","fallback_model":"claude-opus-5","content":"Switched to Opus 5 for this message"}`)
	if !hasNoticeContaining(h.texts(1), "Switched to Opus 5 for this message") {
		t.Fatalf("缺少 Claude Code 给的降级说明：%v", h.texts(1))
	}

	// api_error
	h.feed(c, l, `{"type":"system","subtype":"api_retry","attempt":1}`)
	h.feed(c, l, `{"type":"system","subtype":"api_error","error":{"formatted":"upstream 503"},"is_network_down":true,"rate_limits":{"resets_at":"2026-12-05T12:00:00Z"}}`)
	if h.state(1, "status") != "" {
		t.Fatalf("api_error 后应清除重试状态：%v", h.state(1, "status"))
	}
	if !hasNoticeContaining(h.texts(1), "upstream 503") || !hasNoticeContaining(h.texts(1), "网络连接断开") {
		t.Fatalf("缺少 API 错误提示：%v", h.texts(1))
	}

	// 输出方向 apply_flag_settings
	h.feed(c, l, `{"type":"apply_flag_settings","settings":{"effortLevel":"xhigh","fastMode":true}}`)
	if h.state(1, "effort") != "xhigh" {
		t.Fatalf("apply_flag_settings 未同步 effort：%v", h.state(1, "effort"))
	}
	if _, err := c.Call(func() (any, error) {
		if c.fastModeState != "on" {
			return nil, fmt.Errorf("apply_flag_settings 未同步 fastMode：%q", c.fastModeState)
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	// permission_denied
	h.feed(c, l, `{"type":"system","subtype":"permission_denied","tool_name":"Bash","denial_reason":"规则禁止"}`)
	if !hasNoticeContaining(h.texts(1), "工具 Bash 已被拒绝：规则禁止") {
		t.Fatalf("缺少 permission_denied 提示：%v", h.texts(1))
	}

	// elicitation_complete 收起对应表单并提示
	h.feed(c, l, `{"type":"control_request","request_id":"e1","request":{"subtype":"elicitation","mcp_server_name":"srv","mode":"url","url":"https://example.com"}}`)
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 1 {
		t.Fatalf("应排入 elicitation：%v", prompts)
	}
	h.feed(c, l, `{"type":"system","subtype":"elicitation_complete","mcp_server_name":"srv","elicitation_id":"e1"}`)
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 0 {
		t.Fatalf("elicitation_complete 应移除对应 prompt：%v", prompts)
	}
	if !hasNoticeContaining(h.texts(1), "MCP 服务器 srv 授权已完成") {
		t.Fatalf("缺少 elicitation_complete 提示：%v", h.texts(1))
	}

	// session_state_changed
	h.feed(c, l, `{"type":"system","subtype":"api_retry","attempt":1}`)
	h.feed(c, l, `{"type":"system","subtype":"session_state_changed","state":"requires_action"}`)
	if h.state(1, "status") != "" {
		t.Fatalf("requires_action 应清除等待状态：%v", h.state(1, "status"))
	}

	// instruction_size_warning
	h.feed(c, l, `{"type":"system","subtype":"instruction_size_warning","file_path":"CLAUDE.md","size":50000,"limit":40000}`)
	if !hasNoticeContaining(h.texts(1), "CLAUDE.md") || !hasNoticeContaining(h.texts(1), "50000 / 40000") {
		t.Fatalf("缺少 instruction_size_warning 提示：%v", h.texts(1))
	}
}

func TestPendingElicitationReconcileAndFastMode(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	_, initID := lastRequest(t, l, "initialize")

	// 先排入一个旧的 elicitation 和一个 permission
	h.feed(c, l,
		`{"type":"control_request","request_id":"e-old","request":{"subtype":"elicitation","mcp_server_name":"old","message":"旧表单"}}`,
		`{"type":"control_request","request_id":"p-keep","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"}}}`,
	)

	// initialize 应答携带 pending_elicitation_requests（只留 e-new）与 fast_mode_state
	newElicit := json.RawMessage(`{"type":"control_request","request_id":"e-new","request":{"subtype":"elicitation","mcp_server_name":"new","message":"新表单"}}`)
	respLine, _ := json.Marshal(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": initID,
			"response": map[string]any{
				"fast_mode_state":           "off",
				"fast_mode_disabled_reason": "sdk_opt_in_required",
			},
			"pending_elicitation_requests": []json.RawMessage{newElicit},
		},
	})
	h.feed(c, l, string(respLine))

	prompts, _ := h.state(1, "prompts").([]any)
	var ids []string
	for _, item := range prompts {
		ids = append(ids, item.(map[string]any)["request_id"].(string))
	}
	if !slices.Equal(ids, []string{"p-keep", "e-new"}) {
		t.Fatalf("pending_elicitation_requests 对齐错误：%v", ids)
	}
	if _, err := c.Call(func() (any, error) {
		if c.fastModeState != "off" || c.fastModeDisabledReason != "sdk_opt_in_required" {
			return nil, fmt.Errorf("fast_mode 状态未解析：%q %q", c.fastModeState, c.fastModeDisabledReason)
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	// result 携带 fast_mode_state 更新
	h.feed(c, l, `{"type":"result","subtype":"success","fast_mode_state":"cooldown"}`)
	if _, err := c.Call(func() (any, error) {
		if c.fastModeState != "cooldown" {
			return nil, fmt.Errorf("result 未更新 fast_mode_state：%q", c.fastModeState)
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptPayload(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	req, _ := lastRequest(t, l, "interrupt")
	if req["cancel_queued"] != true || req["reason"] != "interrupt" {
		t.Fatalf("interrupt 载荷缺少 cancel_queued/reason：%v", req)
	}
}

func hasNoticeContaining(texts []string, substr string) bool {
	for _, s := range texts {
		if strings.HasPrefix(s, "notice:") && strings.Contains(s, substr) {
			return true
		}
	}
	return false
}
