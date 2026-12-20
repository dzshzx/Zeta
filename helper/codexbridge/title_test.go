package codexbridge

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestGenerateSessionTitleUsesIsolatedEphemeralThread(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	var (
		mu             sync.Mutex
		sawConfigRead  bool
		ephemeralStart map[string]any
		turnStartReq   map[string]any
		unsubscribed   []string
		named          map[string]string
	)
	named = map[string]string{}

	h.srv.on("config/read", func(id, _ json.RawMessage) {
		mu.Lock()
		sawConfigRead = true
		mu.Unlock()
		h.srv.reply(id, map[string]any{
			"config": map[string]any{
				"mcp_servers": map[string]any{
					"github": map[string]any{"enabled": true},
				},
			},
		})
	})

	h.srv.on("thread/start", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if eph, _ := p["ephemeral"].(bool); eph {
			mu.Lock()
			ephemeralStart = p
			mu.Unlock()
			h.srv.reply(id, map[string]any{"thread": map[string]any{"id": "thr-title"}})
			return
		}
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-1"}})
	})

	h.srv.on("turn/start", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if p["threadId"] == "thr-title" {
			mu.Lock()
			turnStartReq = p
			mu.Unlock()
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-title", "status": "inProgress"}})
			// 临时线程意外发审批请求必须被静默拒绝，不向主会话弹窗。
			permReplyCh := make(chan bridgekit.RPCMessage, 1)
			h.srv.mu.Lock()
			h.srv.respCh[bridgekit.IDKey(json.RawMessage(`"srv-title-perm"`))] = permReplyCh
			h.srv.mu.Unlock()
			h.srv.send(map[string]any{
				"id":     "srv-title-perm",
				"method": "item/commandExecution/requestApproval",
				"params": map[string]any{"threadId": "thr-title", "itemId": "c1", "command": "ls"},
			})
			reply := <-permReplyCh
			if reply.Error == nil {
				t.Errorf("临时线程审批请求应被拒绝，实际返回：%#v", reply)
			}
			h.notifyRaw("item/completed", `{"threadId":"thr-title","turnId":"t-title","item":{"type":"agentMessage","id":"m-title","text":"{\"title\":\"修复同步冲突\"}"}}`)
			h.notifyRaw("turn/completed", `{"threadId":"thr-title","turn":{"id":"t-title","status":"completed"}}`)
			return
		}
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"m-1","text":"主回复"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})

	h.srv.on("thread/unsubscribe", func(id, raw json.RawMessage) {
		var p struct {
			ThreadID string `json:"threadId"`
		}
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		unsubscribed = append(unsubscribed, p.ThreadID)
		mu.Unlock()
		h.srv.reply(id, map[string]any{})
	})

	h.srv.on("thread/name/set", func(id, raw json.RawMessage) {
		var p struct {
			ThreadID string `json:"threadId"`
			Name     string `json:"name"`
		}
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		named[p.ThreadID] = p.Name
		mu.Unlock()
		h.srv.reply(id, map[string]any{})
	})

	// 先跑一轮主会话，确保主线程 thr-1 已建立。
	h.sendUserText("u-1", "请帮我修复同步冲突")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID:   "gen-1",
		Action:      bridgeproto.ControlGenerateSessionTitle,
		Description: "请帮我修复同步冲突\n\n好的，排查分支合并逻辑",
		Persist:     true,
	})
	var titleRes bridgeproto.SessionTitleResult
	h.decodeControlResult(resp, &titleRes)
	if titleRes.Title != "修复同步冲突" {
		t.Fatalf("返回标题 = %q，应为 修复同步冲突", titleRes.Title)
	}

	mu.Lock()
	defer mu.Unlock()
	if !sawConfigRead {
		t.Fatal("起临时标题线程前应读 config/read 以禁用 MCP")
	}
	if ephemeralStart == nil || ephemeralStart["threadSource"] != "thread_title" || ephemeralStart["sandbox"] != "read-only" || ephemeralStart["approvalPolicy"] != "never" {
		t.Fatalf("临时线程启动参数异常：%v", ephemeralStart)
	}
	cfgMap, _ := ephemeralStart["config"].(map[string]any)
	mcpMap, _ := cfgMap["mcp_servers"].(map[string]any)
	ghMap, _ := mcpMap["github"].(map[string]any)
	if ghMap["enabled"] != false {
		t.Fatalf("未禁用已有 MCP 服务器：%v", cfgMap["mcp_servers"])
	}
	if turnStartReq == nil || turnStartReq["outputSchema"] == nil {
		t.Fatalf("turn/start 缺少 outputSchema：%v", turnStartReq)
	}
	if len(unsubscribed) != 1 || unsubscribed[0] != "thr-title" {
		t.Fatalf("临时线程未正确 unsubscribe：%v", unsubscribed)
	}
	if named["thr-1"] != "修复同步冲突" {
		t.Fatalf("未通过 thread/name/set 落盘主线程标题：%v", named)
	}
	// 确认主会话流没有泄漏临时线程的文本或审批请求。
	for _, ev := range h.outBuf.Events(t) {
		if ev.Frame.IsPromptRequest() {
			t.Fatalf("临时线程审批泄漏到主会话：%+v", ev.Body)
		}
		if strings.Contains(string(ev.Raw), `\"title\":\"修复同步冲突\"`) {
			t.Fatalf("临时线程输出泄漏到主会话：%s", string(ev.Raw))
		}
	}
}

func TestGenerateSessionTitleCancelledByManualRename(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	started := make(chan struct{}, 1)
	var (
		mu       sync.Mutex
		setCalls []string
	)
	h.srv.on("thread/start", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if eph, _ := p["ephemeral"].(bool); eph {
			h.srv.reply(id, map[string]any{"thread": map[string]any{"id": "thr-title"}})
			return
		}
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-1"}})
	})
	h.srv.on("turn/start", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if p["threadId"] == "thr-title" {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-title", "status": "inProgress"}})
			started <- struct{}{}
			return
		}
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("turn/completed", turnDone)
	})
	h.srv.on("turn/interrupt", func(id, _ json.RawMessage) { h.srv.reply(id, map[string]any{}) })
	h.srv.on("thread/unsubscribe", func(id, _ json.RawMessage) { h.srv.reply(id, map[string]any{}) })
	h.srv.on("thread/name/set", func(id, raw json.RawMessage) {
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		setCalls = append(setCalls, p.Name)
		mu.Unlock()
		h.srv.reply(id, map[string]any{})
	})

	h.sendUserText("u-1", "请检查构建脚本")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	h.sendControl(bridgeproto.ControlRequestBody{
		RequestID:   "gen-cancel",
		Action:      bridgeproto.ControlGenerateSessionTitle,
		Description: "请检查构建脚本",
		Persist:     true,
	})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("没有启动标题生成线程")
	}

	// 生成尚未结束时用户手动改名，应取消生成且不覆盖用户名称。
	if r := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID: "ren-1",
		Action:    bridgeproto.ControlRenameSession,
		Title:     "用户手动名",
	}); !r.OK {
		t.Fatalf("手动改名失败：%+v", r)
	}
	var genRes bridgeproto.SessionTitleResult
	h.decodeControlResult(h.waitControlResp("gen-cancel"), &genRes)
	if genRes.Title != "" {
		t.Fatalf("被手动改名取消后应返回空标题，got %+v", genRes)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(setCalls) != 1 || setCalls[0] != "用户手动名" {
		t.Fatalf("thread/name/set 调用异常：%v", setCalls)
	}
}

func TestTitleRequiresConfigObject(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	for _, raw := range []string{`{}`, `{"config":null}`, `{"config":{}}`} {
		h.srv.on("config/read", func(id, _ json.RawMessage) { h.srv.reply(id, json.RawMessage(raw)) })
		disabled, err := h.b.readDisabledMCPServers("/repo")
		if (err == nil) != (raw == `{"config":{}}`) || len(disabled) != 0 {
			t.Errorf("配置 %s 返回 %v，错误 %v", raw, disabled, err)
		}
	}
}

func TestGenerateSessionTitleFailClosedOnConfigReadErrorAndRenameSessionGuard(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	ephemeralStarted := false
	h.srv.on("thread/start", func(id, raw json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if eph, _ := p["ephemeral"].(bool); eph {
			ephemeralStarted = true
			h.srv.reply(id, map[string]any{"thread": map[string]any{"id": "thr-title"}})
			return
		}
		h.srv.reply(id, map[string]any{"model": "gpt-5.4", "thread": map[string]any{"id": "thr-1"}})
	})
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("turn/completed", turnDone)
	})
	h.sendUserText("u-1", "排查问题")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})

	// config/read 失败时必须 fail-closed，不启动临时线程。
	h.srv.on("config/read", func(id, _ json.RawMessage) {
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "config unavailable"}})
	})
	resp := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID:   "gen-fail-closed",
		Action:      bridgeproto.ControlGenerateSessionTitle,
		Description: "排查问题",
		Persist:     true,
	})
	var genRes bridgeproto.SessionTitleResult
	h.decodeControlResult(resp, &genRes)
	if ephemeralStarted || genRes.Title != "" {
		t.Fatalf("config/read 失败未 fail-closed：ephemeralStarted=%v resp=%+v", ephemeralStarted, genRes)
	}

	// rename_session 传入不匹配的 target_session_id 必须返回错误而非静默成功。
	if r := h.controlReq(bridgeproto.ControlRequestBody{
		RequestID:       "ren-mismatch",
		Action:          bridgeproto.ControlRenameSession,
		Title:           "误改标题",
		TargetSessionID: "other-thread",
	}); r.OK {
		t.Fatalf("session_id 不匹配应报错：%+v", r)
	}
}
