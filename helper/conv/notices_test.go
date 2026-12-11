package conv

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// noticeCase 是一条提示的期望：种类码、简体中文与英文出字。
type noticeCase struct {
	name         string
	m            locales.Msg
	code, zh, en string
}

// checkNotices 核对种类码与中英文出字；还核对经 JSON 推给客户端、解回来（嵌着的话变成带 code 的 map）后出字一样，
// 即中枢与桌面版收到的样子。
func checkNotices(t *testing.T, cases []noticeCase) {
	t.Helper()
	for _, tc := range cases {
		if m := tc.m; m.Key != tc.code || m.In("") != tc.zh || m.In("en") != tc.en {
			t.Errorf("%s：种类码 %q、中文 %q、英文 %q，想要 %q、%q、%q", tc.name, m.Key, m.In(""), m.In("en"), tc.code, tc.zh, tc.en)
			continue
		}
		raw, err := json.Marshal(tc.m)
		if err != nil {
			t.Fatalf("%s：编码 %v", tc.name, err)
		}
		var decoded locales.Msg
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("%s：解码 %v", tc.name, err)
		}
		if zh, en := decoded.InOr("", "?"), decoded.InOr("en", "?"); zh != tc.zh || en != tc.en {
			t.Errorf("%s：经 JSON 后中文 %q、英文 %q，想要 %q、%q", tc.name, zh, en, tc.zh, tc.en)
		}
	}
}

func TestModelFallbackMsg(t *testing.T) {
	checkNotices(t, []noticeCase{
		{"带原因", modelFallbackMsg(event{OriginalModel: "claude-opus-5-5", FallbackModel: "claude-opus-5", Trigger: "overloaded"}), "noticeModelFallbackTrigger",
			"模型已从 claude-opus-5-5 降级为 claude-opus-5（overloaded）", "Model fell back from claude-opus-5-5 to claude-opus-5 (overloaded)"},
		{"两个模型", modelFallbackMsg(event{OriginalModel: "claude-opus-5-5", FallbackModel: "claude-opus-5"}), "noticeModelFallback",
			"模型已从 claude-opus-5-5 降级为 claude-opus-5", "Model fell back from claude-opus-5-5 to claude-opus-5"},
		{"只有新模型", modelFallbackMsg(event{FallbackModel: "claude-opus-5"}), "noticeModelFallbackTo", "模型已降级为 claude-opus-5", "Model fell back to claude-opus-5"},
		{"只有原因", modelFallbackMsg(event{Trigger: " overloaded "}), "noticeModelFallbackTrigger", "模型已触发降级（overloaded）", "Model fallback triggered (overloaded)"},
		{"什么都没有", modelFallbackMsg(event{}), "noticeModelFallbackUnknown", "模型已触发降级", "Model fallback triggered"},
	})
}

func TestSessionWritesLostMsg(t *testing.T) {
	checkNotices(t, []noticeCase{
		{"磁盘满、两样", sessionWritesLostMsg(event{ErrorCode: "ENOSPC", Lost: []string{"transcript", "global_config"}}), "noticeWritesLostTargets",
			"本地持久化写入丢失（磁盘空间不足）：会话记录、全局配置", "Local data was not saved (disk full): session transcript, global config"},
		{"配额满、三样含不认得的", sessionWritesLostMsg(event{ErrorCode: "EDQUOT", Lost: []string{"transcript", "", "plans", "global_config"}}), "noticeWritesLostTargets",
			"本地持久化写入丢失（磁盘配额已满）：会话记录、plans、全局配置", "Local data was not saved (disk quota exceeded): session transcript, plans, global config"},
		{"不认得的错误码", sessionWritesLostMsg(event{ErrorCode: " EIO ", Lost: []string{"plans"}}), "noticeWritesLostTargets",
			"本地持久化写入丢失（EIO）：plans", "Local data was not saved (EIO): plans"},
		{"没有错误码与清单", sessionWritesLostMsg(event{}), "noticeWritesLost", "本地持久化写入丢失（写入失败）", "Local data was not saved (write failed)"},
	})
}

func TestAPIErrorNotice(t *testing.T) {
	all := event{Error: &apiErrorDetail{Formatted: " upstream 503 "}, IsNetworkDown: true, Connection: &apiErrorConn{IsSSLError: true},
		RateLimits: &apiRateLimits{ResetsAt: "2026-12-05T12:00:00Z"}}
	notice := func(e event) locales.Msg {
		m, raw := apiErrorNotice(e)
		if raw != "" {
			t.Fatalf("%+v：不该返回原文 %q", e, raw)
		}
		return m
	}
	checkNotices(t, []noticeCase{
		{"线索加原文", notice(all), "noticeApiErrorHintsDetail",
			"接口请求出错（网络连接断开、SSL 证书校验失败、触发限流，恢复时间 2026-12-05T12:00:00Z）：upstream 503",
			"API request failed (network disconnected, SSL certificate verification failed, rate limited until 2026-12-05T12:00:00Z): upstream 503"},
		{"只有线索", notice(event{IsNetworkDown: true}), "noticeApiErrorHints", "接口请求出错：网络连接断开", "API request failed: network disconnected"},
		{"什么都没有", notice(event{}), "noticeApiError", "接口请求出错", "API request failed"},
	})
	// 只有原文：原样显示 Claude Code 的报错（Message 补 Formatted 的空）
	if m, raw := apiErrorNotice(event{Error: &apiErrorDetail{Message: "overloaded_error"}}); m.Key != "" || raw != "overloaded_error" {
		t.Fatalf("只有原文时应原样显示：种类码 %q、原文 %q", m.Key, raw)
	}
}

func TestPermissionDeniedMsg(t *testing.T) {
	checkNotices(t, []noticeCase{
		{"工具与原因", permissionDeniedMsg(event{ToolName: "Bash", DenialReason: "规则禁止"}), "noticeToolDeniedReason", "工具 Bash 已被拒绝：规则禁止", "Tool Bash was denied: 规则禁止"},
		{"原因取 reason_code", permissionDeniedMsg(event{ToolName: "Bash", ReasonCode: "rule"}), "noticeToolDeniedReason", "工具 Bash 已被拒绝：rule", "Tool Bash was denied: rule"},
		{"只有工具", permissionDeniedMsg(event{ToolName: "Bash"}), "noticeToolDenied", "工具 Bash 已被权限规则拒绝", "Tool Bash was denied by a permission rule"},
		{"只有原因", permissionDeniedMsg(event{Reason: "hook"}), "noticeToolCallDeniedReason", "工具调用已被拒绝：hook", "Tool call was denied: hook"},
		{"什么都没有", permissionDeniedMsg(event{}), "noticeToolCallDenied", "工具调用已被权限规则拒绝", "Tool call was denied by a permission rule"},
	})
}

func TestInstructionSizeMsg(t *testing.T) {
	checkNotices(t, []noticeCase{
		{"路径与字符数", instructionSizeMsg(event{FilePath: "CLAUDE.md", Size: 50000, Limit: 40000}), "noticeInstructionTooLargeSize",
			"指令文件 CLAUDE.md 过大（50000 / 40000 字符），部分内容可能被截断",
			"Instruction file CLAUDE.md is too large (50000 / 40000 characters); some content may be cut off"},
		{"只有路径", instructionSizeMsg(event{FilePath: "CLAUDE.md", Size: 50000}), "noticeInstructionTooLargeFile",
			"指令文件 CLAUDE.md 过大，部分内容可能被截断", "Instruction file CLAUDE.md is too large; some content may be cut off"},
		{"什么都没有", instructionSizeMsg(event{}), "noticeInstructionTooLarge", "指令文件过大，部分内容可能被截断", "Instruction file is too large; some content may be cut off"},
	})
}

// addActionError：原文细节原样跟在后面；空细节只说做什么失败了。
func TestAddControlError(t *testing.T) {
	c := &Conversation{r: transcript.New("p")}
	c.addActionError(locales.M("noticeSetModelFailed"), " model not found ")
	c.addActionError(locales.M("noticeSetEffortFailed"), "  ")
	items := c.r.Items
	if len(items) != 2 {
		t.Fatalf("应有 2 条提示，得到 %d 条", len(items))
	}
	msg := func(i int) locales.Msg { return locales.Msg{Key: items[i].Code, Args: items[i].Args} }
	checkNotices(t, []noticeCase{
		{"原文细节", msg(0), "noticeActionFailed", "切换模型失败：model not found", "Failed to switch model: model not found"},
		{"空细节", msg(1), "noticeSetEffortFailed", "调整思考强度失败", "Failed to change thinking effort"},
	})
}

// 托管进程没起来：「启动失败」只说一遍，后面是托管进程的原因，冒号按语言统一。
func TestStartFailedNoticeFromHost(t *testing.T) {
	checkNotices(t, []noticeCase{
		{"提前退出带输出", startFailedNotice(locales.Err("errHostExitedOutput", "reason", "exit status 1", "output", "boom"), "/w", "Claude Code"),
			"noticeStartFailed", "启动失败：托管进程提前退出（exit status 1）：boom", "Couldn't start: the hosted process exited early (exit status 1): boom"},
		{"提前退出", startFailedNotice(locales.Err("errHostExited", "reason", "signal: killed"), "/w", "Claude Code"),
			"noticeStartFailed", "启动失败：托管进程提前退出（signal: killed）", "Couldn't start: the hosted process exited early (signal: killed)"},
		{"就绪超时", startFailedNotice(locales.Err("errHostReadyTimeout"), "/w", "Claude Code"),
			"noticeStartFailed", "启动失败：等待托管进程就绪超时", "Couldn't start: timed out waiting for the hosted process to be ready"},
	})
}
