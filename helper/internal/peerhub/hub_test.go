package peerhub

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func callTool(t *testing.T, h *Hub, host, name string, args map[string]any) (text string, isErr bool) {
	t.Helper()
	msg, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      name,
			"arguments": args,
		},
	})
	raw, _ := json.Marshal(map[string]any{
		"host":    host,
		"message": json.RawMessage(msg),
	})
	v, err := h.Request(nil, core.Request{Method: "peer.call", Raw: raw})
	if err != nil {
		t.Fatalf("peer.call 失败: %v", err)
	}
	resMap := v.(map[string]any)
	respBytes := resMap["response"].(json.RawMessage)
	var rpc struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(respBytes, &rpc); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(rpc.Result.Content) > 0 {
		text = rpc.Result.Content[0].Text
	}
	return text, rpc.Result.IsError
}

func TestToolDefinitionsExposeOnlyExpectedTools(t *testing.T) {
	defs := ToolDefinitions()
	if len(defs) != 7 {
		t.Fatalf("zeta-peers 应暴露 7 个固定工具（2 互通 + 5 委派），got=%d", len(defs))
	}
	names := map[string]bool{}
	checkedDelegateProps := false
	checkedCleanupProps := false
	for _, d := range defs {
		var item struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"inputSchema"`
		}
		if err := json.Unmarshal(d, &item); err != nil {
			t.Fatal(err)
		}
		names[item.Name] = true
		if item.Name == "delegate_task" {
			for _, prop := range []string{"effort", "mode", "base_ref", "branch"} {
				if _, ok := item.InputSchema.Properties[prop]; !ok {
					t.Fatalf("delegate_task schema 应暴露 %s 字段: %s", prop, string(d))
				}
			}
			checkedDelegateProps = true
		}
		if item.Name == "cleanup_delegation" {
			for _, prop := range []string{"task_id", "force"} {
				if _, ok := item.InputSchema.Properties[prop]; !ok {
					t.Fatalf("cleanup_delegation schema 应暴露 %s 字段: %s", prop, string(d))
				}
			}
			checkedCleanupProps = true
		}
	}
	for _, want := range []string{
		"list_conversations",
		"send_to_conversation",
		"delegate_task",
		"get_delegation_status",
		"followup_delegation",
		"cancel_delegation",
		"cleanup_delegation",
	} {
		if !names[want] {
			t.Fatalf("工具清单缺少 %s，got=%v", want, names)
		}
	}
	if names["read_conversation_recent"] {
		t.Fatalf("不应暴露任意历史读取工具: %v", names)
	}
	if !checkedDelegateProps || !checkedCleanupProps {
		t.Fatalf("未校验 delegate_task / cleanup_delegation schema")
	}
}

func TestListConversationsFiltersSelfAndMarksBlockedOffline(t *testing.T) {
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			if key == "hk-a1" {
				return conv.PeerConvSummary{
					SessionID: "a1",
					Harness:   sessionproto.HarnessAgy,
					Title:     "Agy 主对话",
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		ActiveConvs: func() []conv.PeerConvSummary {
			return []conv.PeerConvSummary{
				{SessionID: "a1", Harness: sessionproto.HarnessAgy, Title: "Agy 主对话", State: "answering"},
				{SessionID: "a2", Harness: sessionproto.HarnessAgy, Title: "Agy 在线对等", State: "idle"},
				{SessionID: "x1", Harness: sessionproto.HarnessCodex, Title: "Codex 审查", State: "answering"},
			}
		},
		ListSessions: func(_ context.Context, _ string, _ int) []SessionEntry {
			return []SessionEntry{
				{SessionID: "x2", Harness: sessionproto.HarnessCodex, Title: "Codex 离线", Cwd: "/repo"},
			}
		},
		ScanOccupancy: func() map[string]bool {
			return map[string]bool{"x2": true}
		},
	})

	text, isErr := callTool(t, h, "zeta/hk-a1", "list_conversations", map[string]any{})
	if isErr {
		t.Fatalf("不应报错: %s", text)
	}
	var listed struct {
		Conversations []listedPeer `json:"conversations"`
	}
	if err := json.Unmarshal([]byte(text), &listed); err != nil {
		t.Fatalf("解析 list_conversations 结果失败: %v", err)
	}
	byID := map[string]listedPeer{}
	for _, c := range listed.Conversations {
		byID[c.SessionID] = c
	}
	if _, self := byID["a1"]; self {
		t.Fatalf("不应列出调用方自身: %s", text)
	}
	if _, ok := byID["a2"]; !ok {
		t.Fatalf("应包含同引擎在线对等 a2: %s", text)
	}
	if _, ok := byID["x1"]; !ok {
		t.Fatalf("应包含跨 CLI 目标 x1: %s", text)
	}
	if x2, ok := byID["x2"]; !ok || x2.State != "offline" || !x2.Blocked {
		t.Fatalf("离线被外部占用会话 x2 应标 blocked: %+v", x2)
	}
}

func TestSendAndRulesDeny(t *testing.T) {
	var delivered conv.PeerDeliveryRequest
	var deliveredTo string
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			switch key {
			case "hk-a1":
				return conv.PeerConvSummary{
					SessionID:   "a1",
					Harness:     sessionproto.HarnessAgy,
					Title:       "Agy 规划",
					AutoApprove: false,
					HopCount:    2,
				}, true
			case "hk-denied":
				return conv.PeerConvSummary{
					SessionID: "a2",
					Harness:   sessionproto.HarnessAgy,
					Denied:    map[string]bool{"send_to_conversation": true},
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		LookupSession: func(sid string) (SessionEntry, bool) {
			if sid == "x1" {
				return SessionEntry{SessionID: "x1", Harness: sessionproto.HarnessCodex, Title: "Codex 实现", Cwd: "/repo"}, true
			}
			return SessionEntry{}, false
		},
		Deliver: func(_ context.Context, sid, harness, title string, req conv.PeerDeliveryRequest) (conv.PeerDeliveryResult, error) {
			deliveredTo = sid
			delivered = req
			return conv.PeerDeliveryResult{Status: "queued_for_open", SessionID: sid, Harness: harness, Title: title}, nil
		},
	})

	text, isErr := callTool(t, h, "zeta/hk-a1", "send_to_conversation", map[string]any{
		"target_session_id": "x1",
		"message":           "请跑一次测试",
	})
	if isErr || !strings.Contains(text, `"queued_for_open"`) {
		t.Fatalf("send 失败: isErr=%v text=%s", isErr, text)
	}
	if deliveredTo != "x1" || delivered.From.Harness != sessionproto.HarnessAgy || delivered.FromHop != 2 || delivered.BusyMode != sessionproto.BusySendAfterStep {
		t.Fatalf("投递参数不符: to=%s req=%+v", deliveredTo, delivered)
	}

	errText, isErr := callTool(t, h, "", "list_conversations", map[string]any{})
	if !isErr || !strings.Contains(errText, "ZETA_HOST") {
		t.Fatalf("缺 ZETA_HOST 应返回错误: isErr=%v text=%s", isErr, errText)
	}

	denyText, isErr := callTool(t, h, "zeta/hk-denied", "send_to_conversation", map[string]any{
		"target_session_id": "x1",
		"message":           "被禁消息",
	})
	if !isErr || !strings.Contains(denyText, "禁用") {
		t.Fatalf("被 rules 禁止的 send 应返回错误: isErr=%v text=%s", isErr, denyText)
	}
	if _, isErr := callTool(t, h, "zeta/hk-denied", "list_conversations", map[string]any{}); isErr {
		t.Fatalf("未被禁止的 list_conversations 应放行")
	}

	if _, isErr := callTool(t, h, "zeta/hk-a1", "read_conversation_recent", map[string]any{"target_session_id": "x1"}); !isErr {
		t.Fatalf("不应暴露 read_conversation_recent 工具")
	}
}

func TestDelegatedChildBlockedFromReDelegatingAndScopeDiscovery(t *testing.T) {
	cwd := t.TempDir()
	var gotReq conv.DelegationRequest
	h := New(Options{
		ZetaName: "zeta",
		HostName: "test-host",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			switch key {
			case "hk-parent":
				return conv.PeerConvSummary{
					SessionID: "p1",
					Harness:   sessionproto.HarnessAgy,
					Title:     "主对话",
					Cwd:       cwd,
				}, true
			case "hk-child":
				return conv.PeerConvSummary{
					SessionID: "ch1",
					Harness:   sessionproto.HarnessCodex,
					Title:     "委派子对话",
					Cwd:       cwd,
					Delegated: true,
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		ActiveConvs: func() []conv.PeerConvSummary {
			return []conv.PeerConvSummary{
				{SessionID: "x1", Harness: sessionproto.HarnessCodex, Title: "Codex", Cwd: cwd, State: "waiting", Summary: "等待审批"},
			}
		},
		Delegate: func(req conv.DelegationRequest) (conv.DelegationTask, bool, error) {
			gotReq = req
			return conv.DelegationTask{
				TaskID:       "del-1",
				ChildHarness: req.TargetHarness,
				CurrentRound: 1,
				ExecStatus:   conv.DelegationExecRunning,
			}, false, nil
		},
	})

	// depth=1：委派子会话调用任何跨对话或再委派工具必须被拒绝
	for _, tool := range []string{"delegate_task", "send_to_conversation", "list_conversations", "cleanup_delegation"} {
		txt, isErr := callTool(t, h, "zeta/hk-child", tool, map[string]any{
			"target_harness": "agy",
			"task":           "再委派",
			"task_id":        "del-1",
		})
		if !isErr || !strings.Contains(txt, "depth=1") {
			t.Fatalf("委派子会话调用 %s 应被 depth=1 拦截: isErr=%v txt=%s", tool, isErr, txt)
		}
	}

	// 父会话发现应携带 scope 与 summary
	listTxt, isErr := callTool(t, h, "zeta/hk-parent", "list_conversations", map[string]any{})
	if isErr || !strings.Contains(listTxt, `"test-host"`) || !strings.Contains(listTxt, `"等待审批"`) {
		t.Fatalf("list_conversations 应包含 scope.host 与 summary: isErr=%v txt=%s", isErr, listTxt)
	}

	// 父会话正常派发委派并透传 effort
	delTxt, isErr := callTool(t, h, "zeta/hk-parent", "delegate_task", map[string]any{
		"target_harness": "codex",
		"task":           "只读审查",
		"effort":         " xhigh ",
	})
	if isErr || !strings.Contains(delTxt, `"del-1"`) {
		t.Fatalf("父会话 delegate_task 失败: isErr=%v txt=%s", isErr, delTxt)
	}
	if gotReq.Effort != "xhigh" {
		t.Fatalf("delegate_task 应透传修剪后的 effort=xhigh，实际=%q", gotReq.Effort)
	}
}

func TestPeerHubRejectsCanceledContext(t *testing.T) {
	called := false
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(string) (conv.PeerConvSummary, bool) {
			called = true
			return conv.PeerConvSummary{SessionID: "s1", Harness: sessionproto.HarnessAgy}, true
		},
	})
	var _ core.ContextHandler = h
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.RequestContext(ctx, nil, core.Request{Method: "peer.call", Raw: json.RawMessage(`{}`)}); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消 ctx 应返回 context.Canceled，实际 %v", err)
	}
	if called {
		t.Fatal("已取消 ctx 不应继续执行 peer.call")
	}
}

func TestPeerHubDeliverContextPropagatesCancel(t *testing.T) {
	started := make(chan struct{})
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(string) (conv.PeerConvSummary, bool) {
			return conv.PeerConvSummary{SessionID: "s1", Harness: sessionproto.HarnessAgy}, true
		},
		LookupActive: func(sid string) (conv.PeerConvSummary, bool) {
			if sid == "s2" {
				return conv.PeerConvSummary{SessionID: "s2", Harness: sessionproto.HarnessCodex, Title: "目标"}, true
			}
			return conv.PeerConvSummary{}, false
		},
		Deliver: func(ctx context.Context, _, _, _ string, _ conv.PeerDeliveryRequest) (conv.PeerDeliveryResult, error) {
			close(started)
			<-ctx.Done()
			return conv.PeerDeliveryResult{}, ctx.Err()
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	raw := json.RawMessage(`{"host":"zeta/hk","message":{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_to_conversation","arguments":{"target_session_id":"s2","message":"hi"}}}}`)
	errCh := make(chan error, 1)
	go func() {
		_, err := h.RequestContext(ctx, nil, core.Request{Method: "peer.call", Raw: raw})
		errCh <- err
	}()
	<-started
	cancel()
	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("DeliverContext 取消应返回 context.Canceled，实际 %v", err)
	}
}

func TestSendToConversationBusyModeDefaultsAndValidation(t *testing.T) {
	var calls []conv.PeerDeliveryRequest
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			if key == "hk-a1" {
				return conv.PeerConvSummary{
					SessionID: "a1",
					Harness:   sessionproto.HarnessAgy,
					Title:     "Agy 主对话",
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		LookupActive: func(sid string) (conv.PeerConvSummary, bool) {
			if sid == "x1" {
				return conv.PeerConvSummary{SessionID: "x1", Harness: sessionproto.HarnessCodex, Title: "Codex 目标"}, true
			}
			return conv.PeerConvSummary{}, false
		},
		Deliver: func(_ context.Context, sid, harness, title string, req conv.PeerDeliveryRequest) (conv.PeerDeliveryResult, error) {
			calls = append(calls, req)
			return conv.PeerDeliveryResult{Status: conv.PeerStatusDelivered, SessionID: sid, Harness: harness, Title: title}, nil
		},
	})

	validCases := []struct {
		name string
		args map[string]any
		want sessionproto.BusySendMode
	}{
		{
			name: "omitted defaults to after_step",
			args: map[string]any{"target_session_id": "x1", "message": "默认随步"},
			want: sessionproto.BusySendAfterStep,
		},
		{
			name: "empty defaults to after_step",
			args: map[string]any{"target_session_id": "x1", "message": "空串随步", "busy_mode": "  "},
			want: sessionproto.BusySendAfterStep,
		},
		{
			name: "explicit after_step",
			args: map[string]any{"target_session_id": "x1", "message": "显式随步", "busy_mode": "after_step"},
			want: sessionproto.BusySendAfterStep,
		},
		{
			name: "explicit after_turn",
			args: map[string]any{"target_session_id": "x1", "message": "显式整轮后", "busy_mode": "after_turn"},
			want: sessionproto.BusySendAfterTurn,
		},
	}
	for _, tc := range validCases {
		before := len(calls)
		txt, isErr := callTool(t, h, "zeta/hk-a1", "send_to_conversation", tc.args)
		if isErr {
			t.Fatalf("%s 不应报错: %s", tc.name, txt)
		}
		if len(calls) != before+1 || calls[len(calls)-1].BusyMode != tc.want {
			t.Fatalf("%s BusyMode 不符: calls=%+v want=%q", tc.name, calls, tc.want)
		}
	}

	for _, bad := range []string{"interrupt", "steer", "after_trun", "queue"} {
		before := len(calls)
		txt, isErr := callTool(t, h, "zeta/hk-a1", "send_to_conversation", map[string]any{
			"target_session_id": "x1",
			"message":           "非法模式",
			"busy_mode":         bad,
		})
		if !isErr {
			t.Fatalf("非法 busy_mode=%q 应返回错误，实际成功: %s", bad, txt)
		}
		if len(calls) != before {
			t.Fatalf("非法 busy_mode=%q 不应触发投递", bad)
		}
	}
}

func TestDelegateTaskModesAndCleanup(t *testing.T) {
	var gotDelegate conv.DelegationRequest
	var gotCleanup conv.DelegationCleanupRequest
	delegateCalls := 0
	cleanupCalls := 0
	h := New(Options{
		ZetaName: "zeta",
		SenderByHostKey: func(key string) (conv.PeerConvSummary, bool) {
			switch key {
			case "hk-parent":
				return conv.PeerConvSummary{
					SessionID: "p1",
					Harness:   sessionproto.HarnessAgy,
					Title:     "主会话",
					Cwd:       "/repo",
				}, true
			case "hk-child":
				return conv.PeerConvSummary{
					SessionID: "c1",
					Harness:   sessionproto.HarnessCodex,
					Delegated: true,
				}, true
			}
			return conv.PeerConvSummary{}, false
		},
		Delegate: func(req conv.DelegationRequest) (conv.DelegationTask, bool, error) {
			delegateCalls++
			gotDelegate = req
			task := conv.DelegationTask{
				TaskID:         "del-wt-1",
				ChildHarness:   req.TargetHarness,
				CurrentRound:   1,
				ExecStatus:     conv.DelegationExecRunning,
				DeliveryStatus: conv.DelegationDeliveryPending,
				AccessMode:     req.Mode,
			}
			if req.Mode == sessionproto.DelegatedAccessWrite {
				task.WorktreePath = "/wt/del-wt-1"
				task.WorktreeBranch = "zeta-del/wt-1"
				task.WorktreeBaseCommit = "abc123"
			}
			return task, false, nil
		},
		Cleanup: func(req conv.DelegationCleanupRequest) (conv.DelegationTask, error) {
			cleanupCalls++
			gotCleanup = req
			return conv.DelegationTask{
				TaskID:         req.TaskID,
				WorktreeStatus: sessionproto.WorktreeStatusCleaned,
				WorktreePath:   "/wt/del-wt-1",
				WorktreeBranch: "zeta-del/wt-1",
			}, nil
		},
	})

	// 1. 省略 mode 默认 read-only，不带 worktree 字段
	roTxt, isErr := callTool(t, h, "zeta/hk-parent", "delegate_task", map[string]any{
		"target_harness": "codex",
		"task":           "只读审查",
	})
	if isErr {
		t.Fatalf("默认只读 delegate_task 失败: %s", roTxt)
	}
	var roResp map[string]any
	if err := json.Unmarshal([]byte(roTxt), &roResp); err != nil {
		t.Fatal(err)
	}
	if roResp["mode"] != sessionproto.DelegatedAccessReadOnly || gotDelegate.Mode != sessionproto.DelegatedAccessReadOnly {
		t.Fatalf("省略 mode 应默认 read-only: resp=%v req=%+v", roResp, gotDelegate)
	}
	if _, hasWT := roResp["worktree_path"]; hasWT {
		t.Fatalf("只读响应不应带 worktree_path: %v", roResp)
	}

	// 2. 非法 mode 与 read-only 下传入 base_ref/branch 必须 fail-closed 拒绝
	beforeCalls := delegateCalls
	for _, tc := range []map[string]any{
		{"target_harness": "codex", "task": "x", "mode": "full-access"},
		{"target_harness": "codex", "task": "x", "mode": "read-only", "base_ref": "HEAD"},
		{"target_harness": "codex", "task": "x", "branch": "feat/a"},
	} {
		if txt, isErr := callTool(t, h, "zeta/hk-parent", "delegate_task", tc); !isErr {
			t.Fatalf("非法参数 %v 应被拒绝，实际=%s", tc, txt)
		}
	}
	if delegateCalls != beforeCalls {
		t.Fatalf("非法 delegate_task 不应调用后端 Delegate")
	}

	// 3. write 模式透传 base_ref / branch 并返回 worktree 字段
	rwTxt, isErr := callTool(t, h, "zeta/hk-parent", "delegate_task", map[string]any{
		"target_harness": "codex",
		"task":           "实现功能",
		"mode":           "write",
		"base_ref":       " main ",
		"branch":         " feat/wt ",
	})
	if isErr {
		t.Fatalf("write delegate_task 失败: %s", rwTxt)
	}
	var rwResp map[string]any
	if err := json.Unmarshal([]byte(rwTxt), &rwResp); err != nil {
		t.Fatal(err)
	}
	if gotDelegate.Mode != "write" || gotDelegate.BaseRef != "main" || gotDelegate.Branch != "feat/wt" {
		t.Fatalf("write 参数透传不符: %+v", gotDelegate)
	}
	if rwResp["mode"] != "write" || rwResp["worktree_path"] != "/wt/del-wt-1" ||
		rwResp["worktree_branch"] != "zeta-del/wt-1" || rwResp["worktree_base_commit"] != "abc123" {
		t.Fatalf("write 响应字段不符: %v", rwResp)
	}

	// 4. cleanup_delegation 正常路由（默认 force=false 与显式 force=true）
	clTxt, isErr := callTool(t, h, "zeta/hk-parent", "cleanup_delegation", map[string]any{
		"task_id": " del-wt-1 ",
	})
	if isErr || !strings.Contains(clTxt, `"cleaned"`) {
		t.Fatalf("cleanup_delegation 失败: isErr=%v txt=%s", isErr, clTxt)
	}
	if gotCleanup.ParentSession != "p1" || gotCleanup.TaskID != "del-wt-1" || gotCleanup.Force {
		t.Fatalf("cleanup 默认参数不符: %+v", gotCleanup)
	}
	if _, isErr := callTool(t, h, "zeta/hk-parent", "cleanup_delegation", map[string]any{
		"task_id": "del-wt-1",
		"force":   true,
	}); isErr || !gotCleanup.Force {
		t.Fatalf("cleanup force=true 应透传: isErr=%v got=%+v", isErr, gotCleanup)
	}

	// 5. depth=1 委派子会话调用 cleanup_delegation 必须被拒绝
	beforeCleanup := cleanupCalls
	if txt, isErr := callTool(t, h, "zeta/hk-child", "cleanup_delegation", map[string]any{"task_id": "del-wt-1"}); !isErr || !strings.Contains(txt, "depth=1") {
		t.Fatalf("depth=1 子会话调用 cleanup_delegation 应被拒绝: isErr=%v txt=%s", isErr, txt)
	}
	if cleanupCalls != beforeCleanup {
		t.Fatalf("depth=1 子会话不应触发后端 Cleanup")
	}
}
