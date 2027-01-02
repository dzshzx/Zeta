package conv

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type noticeCase struct {
	name         string
	m            locales.Msg
	code, zh, en string
}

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
		{"带原因", modelFallbackNotice(bridgeproto.NoticeBody{OriginalModel: "gemini-4-neon", FallbackModel: "gemini-4-flash", Trigger: "overloaded"}), "noticeModelFallbackTrigger",
			"模型已从 gemini-4-neon 降级为 gemini-4-flash（overloaded）", "Model fell back from gemini-4-neon to gemini-4-flash (overloaded)"},
		{"两个模型", modelFallbackNotice(bridgeproto.NoticeBody{OriginalModel: "gemini-4-neon", FallbackModel: "gemini-4-flash"}), "noticeModelFallback",
			"模型已从 gemini-4-neon 降级为 gemini-4-flash", "Model fell back from gemini-4-neon to gemini-4-flash"},
		{"只有新模型", modelFallbackNotice(bridgeproto.NoticeBody{FallbackModel: "gemini-4-flash"}), "noticeModelFallbackTo", "模型已降级为 gemini-4-flash", "Model fell back to gemini-4-flash"},
		{"只有原因", modelFallbackNotice(bridgeproto.NoticeBody{Trigger: " overloaded "}), "noticeModelFallbackTrigger", "模型已触发降级（overloaded）", "Model fallback triggered (overloaded)"},
		{"什么都没有", modelFallbackNotice(bridgeproto.NoticeBody{}), "noticeModelFallbackUnknown", "模型已触发降级", "Model fallback triggered"},
	})
}

func TestAPIErrorNotice(t *testing.T) {
	all := bridgeproto.NoticeBody{
		Message:       " upstream 503 ",
		IsNetworkDown: true,
		IsSSLError:    true,
		ResetsAt:      "2026-12-05T12:00:00Z",
	}
	notice := func(b bridgeproto.NoticeBody) locales.Msg {
		m, raw := apiErrorFromNotice(b)
		if raw != "" {
			t.Fatalf("%+v：不该返回原文 %q", b, raw)
		}
		return m
	}
	checkNotices(t, []noticeCase{
		{"线索加原文", notice(all), "noticeApiErrorHintsDetail",
			"接口请求出错（网络连接断开、SSL 证书校验失败、触发限流，恢复时间 2026-12-05T12:00:00Z）：upstream 503",
			"API request failed (network disconnected, SSL certificate verification failed, rate limited until 2026-12-05T12:00:00Z): upstream 503"},
		{"只有线索", notice(bridgeproto.NoticeBody{IsNetworkDown: true}), "noticeApiErrorHints", "接口请求出错：网络连接断开", "API request failed: network disconnected"},
		{"什么都没有", notice(bridgeproto.NoticeBody{}), "noticeApiError", "接口请求出错", "API request failed"},
	})
	if m, raw := apiErrorFromNotice(bridgeproto.NoticeBody{Message: "overloaded_error"}); m.Key != "" || raw != "overloaded_error" {
		t.Fatalf("只有原文时应原样显示：种类码 %q、原文 %q", m.Key, raw)
	}
}

func TestAddActionError(t *testing.T) {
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

func TestStartFailedNoticeFromHost(t *testing.T) {
	checkNotices(t, []noticeCase{
		{"提前退出带输出", startFailedNotice(locales.Err("errHostExitedOutput", "reason", "exit status 1", "output", "boom"), "/w", "Codex"),
			"noticeStartFailed", "启动失败：托管进程提前退出（exit status 1）：boom", "Couldn't start: the hosted process exited early (exit status 1): boom"},
		{"提前退出", startFailedNotice(locales.Err("errHostExited", "reason", "signal: killed"), "/w", "Codex"),
			"noticeStartFailed", "启动失败：托管进程提前退出（signal: killed）", "Couldn't start: the hosted process exited early (signal: killed)"},
		{"就绪超时", startFailedNotice(locales.Err("errHostReadyTimeout"), "/w", "Codex"),
			"noticeStartFailed", "启动失败：等待托管进程就绪超时", "Couldn't start: timed out waiting for the hosted process to be ready"},
	})
}

func TestHandleTurnResultMaxTokensNotice(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "写长文"})
	l := h.link(0)
	l.emit(host.Line{N: 1, Data: []byte(initLine("s-max"))})
	l.emit(host.Line{N: 2, Data: []byte(busOut("agy", bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeMaxTokens,
		StopReason: bridgeproto.StopReasonMaxTokens,
	}))})
	c := h.conv(1, "a")
	waitFor(t, "max_tokens 结束并展示截断提示", func() bool {
		h.settle(c)
		return h.state(1, "busy") == false
	})
	var found bool
	v, _ := c.Call(func() (any, error) {
		for _, it := range c.r.Items {
			if it.Code == "noticeTurnMaxTokens" {
				found = true
			}
		}
		return found, nil
	})
	if v != true {
		t.Fatal("OutcomeMaxTokens 应展示 noticeTurnMaxTokens 截断提示")
	}
	h.mu.Lock()
	turns := append([]map[string]any(nil), h.clients[1].turns...)
	h.mu.Unlock()
	if len(turns) == 0 || turns[len(turns)-1]["outcome"] != outcomeDone {
		t.Fatalf("OutcomeMaxTokens 应保持非失败结束(done)，实际 turns=%v", turns)
	}
}
