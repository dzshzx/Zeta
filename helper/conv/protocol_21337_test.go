package conv

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestCommandsChangedEvent(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.CommandsUpdatedBody{
		Commands: []bridgeproto.SlashCommand{{Name: "review", Description: "代码审查"}},
	}))
	cmds, _ := h.state(1, "commands").([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "review" {
		t.Fatalf("commands_updated 未刷新命令列表：%v", cmds)
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.CommandsUpdatedBody{
		Commands: []bridgeproto.SlashCommand{{Name: "plan", Description: "规划"}},
	}))
	cmds, _ = h.state(1, "commands").([]any)
	if len(cmds) != 1 || cmds[0].(map[string]any)["name"] != "plan" {
		t.Fatalf("后续 commands_updated 未更新命令列表：%v", cmds)
	}
}

func TestControlRequestErrorRollback(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))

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

	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-pro"})
	_, modelReqID := lastRequest(t, l, "set_model")
	h.respond(c, l, modelReqID, "", "模型不可用")
	if h.state(1, "model") != nil {
		t.Fatalf("模型未回滚：%v", h.state(1, "model"))
	}
	if !hasNoticeContaining(h.texts(1), "切换模型失败：模型不可用") {
		t.Fatalf("缺少切换模型报错提示：%v", h.texts(1))
	}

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

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusCompacting}))
	if h.state(1, "status_code") != "statusCompacting" {
		t.Fatalf("应进入压缩状态：%v", h.state(1, "status_code"))
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.StatusUpdateBody{CompactResult: "failed", CompactError: "token 超限"}))
	if h.state(1, "status") != "" {
		t.Fatalf("压缩失败后应清除状态：%v", h.state(1, "status"))
	}
	if !hasNoticeContaining(h.texts(1), "压缩上下文失败：token 超限") {
		t.Fatalf("缺少压缩失败提示：%v", h.texts(1))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{
		Subtype:   "session_writes_lost",
		ErrorCode: "ENOSPC",
		Lost:      []string{"transcript", "global_config"},
	}))
	if !hasNoticeContaining(h.texts(1), "磁盘空间不足") || !hasNoticeContaining(h.texts(1), "会话记录") {
		t.Fatalf("缺少写入丢失提示：%v", h.texts(1))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{
		Subtype:       "model_fallback",
		Trigger:       "overloaded",
		OriginalModel: "gemini-4-neon",
		FallbackModel: "gemini-4-flash",
	}))
	if h.state(1, "reported_model") != "gemini-4-flash" {
		t.Fatalf("model_fallback 未更新 reported_model：%v", h.state(1, "reported_model"))
	}
	if !hasNoticeContaining(h.texts(1), "gemini-4-neon") || !hasNoticeContaining(h.texts(1), "gemini-4-flash") {
		t.Fatalf("缺少模型降级提示：%v", h.texts(1))
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{
		Subtype:       "model_fallback",
		FallbackModel: "gemini-4-lite",
		Message:       "Switched to Lite for this message",
	}))
	if !hasNoticeContaining(h.texts(1), "Switched to Lite for this message") {
		t.Fatalf("缺少模型降级说明：%v", h.texts(1))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{Subtype: "api_retry", Attempt: 1}))
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{
		Subtype:       "api_error",
		Message:       "upstream 503",
		IsNetworkDown: true,
		ResetsAt:      "2026-12-05T12:00:00Z",
	}))
	if h.state(1, "status") != "" {
		t.Fatalf("api_error 后应清除重试状态：%v", h.state(1, "status"))
	}
	if !hasNoticeContaining(h.texts(1), "upstream 503") || !hasNoticeContaining(h.texts(1), "网络连接断开") {
		t.Fatalf("缺少 API 错误提示：%v", h.texts(1))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{
		Subtype:      "permission_denied",
		ToolName:     "Bash",
		DenialReason: "规则禁止",
	}))
	if !hasNoticeContaining(h.texts(1), "工具 Bash 已被拒绝：规则禁止") {
		t.Fatalf("缺少 permission_denied 提示：%v", h.texts(1))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ElicitationRequestBody{
		RequestID:  "e1",
		ServerName: "srv",
		Mode:       "url",
		URL:        "https://example.com",
	}))
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 1 {
		t.Fatalf("应排入 elicitation：%v", prompts)
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ElicitationCompleteBody{
		RequestID:  "e1",
		ServerName: "srv",
	}))
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 0 {
		t.Fatalf("elicitation_complete 应移除对应 prompt：%v", prompts)
	}
	if !hasNoticeContaining(h.texts(1), "MCP 服务器 srv 授权已完成") {
		t.Fatalf("缺少 elicitation_complete 提示：%v", h.texts(1))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{Subtype: "api_retry", Attempt: 1}))
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusRequiresAction}))
	if h.state(1, "status") != "" {
		t.Fatalf("requires_action 应清除等待状态：%v", h.state(1, "status"))
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.NoticeBody{
		Subtype:  "instruction_size_warning",
		FilePath: "AGENTS.md",
		Size:     50000,
		Limit:    40000,
	}))
	if !hasNoticeContaining(h.texts(1), "AGENTS.md") || !hasNoticeContaining(h.texts(1), "50000 / 40000") {
		t.Fatalf("缺少 instruction_size_warning 提示：%v", h.texts(1))
	}
}

func TestPendingPromptsReconcile(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hello"})
	c, l := h.conv(1, "a"), h.link(0)
	_, initID := lastRequest(t, l, "initialize")

	h.feed(c, l,
		busOut(bridgeproto.HarnessAgy, bridgeproto.ElicitationRequestBody{
			RequestID:  "e-old",
			ServerName: "old",
			Message:    "旧表单",
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.PermissionRequestBody{
			RequestID: "p-keep",
			ToolName:  "Bash",
			Input:     json.RawMessage(`{"command":"ls"}`),
		}),
	)

	keepPerm := json.RawMessage(busOut(bridgeproto.HarnessAgy, bridgeproto.PermissionRequestBody{
		RequestID: "p-keep",
		ToolName:  "Bash",
		Input:     json.RawMessage(`{"command":"ls"}`),
	}))
	newElicit := json.RawMessage(busOut(bridgeproto.HarnessAgy, bridgeproto.ElicitationRequestBody{
		RequestID:  "e-new",
		ServerName: "new",
		Message:    "新表单",
	}))
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ControlResponseBody{
		RequestID:      initID,
		OK:             true,
		PendingPrompts: []json.RawMessage{keepPerm, newElicit},
	}))

	prompts, _ := h.state(1, "prompts").([]any)
	var ids []string
	for _, item := range prompts {
		ids = append(ids, item.(map[string]any)["request_id"].(string))
	}
	if !slices.Equal(ids, []string{"p-keep", "e-new"}) {
		t.Fatalf("pending_prompts 对齐错误：%v", ids)
	}

	// 空切片（经 wire 序列化保留 "pending_prompts":[]）应清掉全部已滞留弹窗。
	_, _ = c.Call(func() (any, error) {
		c.proc.request(initializeRequest(), func(r bridgeproto.ControlResponseBody) { c.initialized(r) })
		return nil, nil
	})
	_, initID2 := lastRequest(t, l, "initialize")
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ControlResponseBody{
		RequestID:      initID2,
		OK:             true,
		PendingPrompts: []json.RawMessage{},
	}))
	if left, _ := h.state(1, "prompts").([]any); len(left) != 0 {
		t.Fatalf("空 pending_prompts 应清空全部挂起弹窗，实际：%v", left)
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
	if req["cancel_queued"] != true {
		t.Fatalf("interrupt 载荷缺少 cancel_queued：%v", req)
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
