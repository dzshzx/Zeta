package agybridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
)

const (
	testSwarmCoordSID = "59484fb8-e546-44ff-bcc3-b24e1c5cbf57"
	testSwarmAlphaSID = "b7bf66b7-9073-48c4-9f85-40ebeb98eb3f"
	testSwarmBetaSID  = "053cc6a0-0011-482d-8186-067e768c00e8"
)

func writeSwarmRosterFixture(t *testing.T, agyDir, coordSID string, alphaWorking bool) {
	t.Helper()
	swarmDir := filepath.Join(agyDir, "brain", coordSID, ".system_generated", "swarm")
	if err := os.MkdirAll(swarmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(swarmDir, "swarm.json"), []byte(`{"version":1,"backend":"local","swarm_id":"sw-1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	wakeMode := "mentions"
	if alphaWorking {
		wakeMode = "working"
	}
	members := `{
  "title": "Test Swarm",
  "members": {
    "coordinator": {"conversation_id": "` + coordSID + `", "role": "coordinator", "wake_mode": "mentions"},
    "alpha": {"conversation_id": "` + testSwarmAlphaSID + `", "role": "worker", "wake_mode": "` + wakeMode + `"},
    "beta": {"conversation_id": "` + testSwarmBetaSID + `", "role": "worker", "wake_mode": "mentions"}
  }
}`
	if err := os.WriteFile(filepath.Join(swarmDir, "members.json"), []byte(members), 0o644); err != nil {
		t.Fatal(err)
	}
}

func acpUpdateMsg(sid string, update map[string]any) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update":    update,
		},
	}
}

// fakeTimerController 代替桥里用途是 kind 的那种定时器，由测试决定哪一个什么时候到点；别的用途的定时器不起、也不到点。
type fakeTimerController struct {
	kind    timerKind
	mu      sync.Mutex
	timers  []*fakeTimerEntry
	armedCh chan *fakeTimerEntry
}

type fakeTimerEntry struct {
	mu      sync.Mutex
	stopped bool
	fn      func()
}

func (e *fakeTimerEntry) fire() bool {
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return false
	}
	e.stopped = true
	fn := e.fn
	e.mu.Unlock()
	fn()
	return true
}

func (e *fakeTimerEntry) stop() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped {
		return false
	}
	e.stopped = true
	return true
}

func newFakeTimerController(kind timerKind) *fakeTimerController {
	return &fakeTimerController{kind: kind, armedCh: make(chan *fakeTimerEntry, 64)}
}

func (c *fakeTimerController) afterFunc(kind timerKind, _ time.Duration, fn func()) func() bool {
	if kind != c.kind {
		return func() bool { return true }
	}
	e := &fakeTimerEntry{fn: fn}
	c.mu.Lock()
	c.timers = append(c.timers, e)
	c.mu.Unlock()
	c.armedCh <- e
	return e.stop
}

func (c *fakeTimerController) waitArmed(t *testing.T) *fakeTimerEntry {
	t.Helper()
	select {
	case e := <-c.armedCh:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("等了 5 秒没有排上定时器")
		return nil
	}
}

// TestCancelIsNotificationWithoutBlocking 验证 session/cancel 以单向 JSON-RPC 通知发送（无 id），
// ACP 永不回复应答时 interrupt 也不会阻塞。
func TestCancelIsNotificationWithoutBlocking(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-cancel", "message": map[string]any{"content": "start"}})
	promptReq := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendStdin(map[string]any{"type": "control_request", "request_id": "int-now", "request": map[string]any{"subtype": "interrupt"}})
	cancelMsg := h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
	if len(cancelMsg.ID) != 0 {
		t.Fatalf("session/cancel 不应带 id，实际：%s", string(cancelMsg.ID))
	}
	if !strings.Contains(string(cancelMsg.Params), testSwarmCoordSID) {
		t.Fatalf("session/cancel 缺少 sessionId：%s", string(cancelMsg.Params))
	}
	// 不回复 session/cancel，interrupt 控制应答必须立刻到达
	h.waitControlReply("int-now")

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "cancelled"}})
	res := h.waitOut("取消结果", func(ev map[string]any) bool { return ev["type"] == "result" })
	if res["stop_reason"] != "cancelled" {
		t.Fatalf("stop_reason = %v，应为 cancelled", res["stop_reason"])
	}
}

func sendSwarmWaitTool(h *inProcBridge, sid, callID string) {
	h.sendACP(acpUpdateMsg(sid, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": callID, "name": "swarm_wait",
		"title": "swarm_wait", "kind": "other", "status": "in_progress", "rawInput": map[string]any{},
	}))
	h.sendACP(acpUpdateMsg(sid, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": callID, "name": "swarm_wait",
		"status": "completed", "rawOutput": map[string]any{"output": "waiting"},
	}))
}

func classifySwarmHandoffEvent(ev map[string]any) (string, bool) {
	switch ev["type"] {
	case "result":
		return "result", false
	case "command_lifecycle":
		if ev["command_uuid"] == "u-m2" && ev["state"] == "started" {
			return "m2_started", false
		}
	case "system":
		if ev["subtype"] == "init" {
			return "init", false
		}
	case "assistant":
		if b, _ := json.Marshal(ev); strings.Contains(string(b), `"m2-reply"`) {
			return "m2_reply", false
		}
	}
	return "", false
}

// TestSwarmConcurrentPreemptionAfterSwarmWait 验证协调者在 swarm_wait 完成后挂起时，
// 用户插话可并发发送新 session/prompt 抢占前轮，成员确认弹窗不被误取消，
// 且对外顺序严格为「前轮 result -> 新轮 started -> 新轮 init -> 新轮流 -> 新轮 result」。
func TestSwarmConcurrentPreemptionAfterSwarmWait(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	agyDir := agystore.Dir(h.b.home)
	h.b.agyDir = agyDir
	writeSwarmRosterFixture(t, agyDir, testSwarmCoordSID, true)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m1", "message": map[string]any{"content": "/swarm run"}})
	req1 := h.waitACP("M1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	sendSwarmWaitTool(h, testSwarmCoordSID, "sw-wait-1")
	h.waitOut("swarm_wait tool_result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"sw-wait-1"`) && strings.Contains(string(b), `"tool_result"`)
	})

	// 成员 alpha 发起确认弹窗，挂在 pendingPrompts 中
	h.sendACP(permRequestMsg(7001, testSwarmCoordSID, testSwarmAlphaSID+":cmd-1", "run_command"))
	permEv := h.waitOut("成员确认弹窗", func(ev map[string]any) bool { return ev["type"] == "control_request" })
	reqBody, _ := permEv["request"].(map[string]any)
	if reqBody["agent_label"] != "alpha" {
		t.Fatalf("成员确认 agent_label = %v，应为 alpha", reqBody["agent_label"])
	}

	// M1 仍挂起，用户插话 M2：必须立即并发发出第二个 session/prompt
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m2", "message": map[string]any{"content": "插话检查进度"}})
	req2 := h.waitACP("M2 并发 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(req1.ID)
	})

	// 模拟真实 agy acp：收到 M2 后立刻返回 M1 的 end_turn，然后推送 M2 的流并结束 M2
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": req1.ID,
		"result": map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 500, "outputTokens": 50}},
	})
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "m2-reply"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var tags []string
	var resultCount int
	var cancelledMemberPrompt bool
	h.waitOut("M2 result", func(ev map[string]any) bool {
		if ev["type"] == "control_cancel_request" {
			cancelledMemberPrompt = true
		}
		if tag, _ := classifySwarmHandoffEvent(ev); tag != "" {
			tags = append(tags, tag)
			if tag == "result" {
				resultCount++
				return resultCount == 2
			}
		}
		return false
	})
	if cancelledMemberPrompt {
		t.Fatal("swarm 并发插话交接时不应取消正在运行的成员确认弹窗")
	}
	want := []string{"result", "m2_started", "init", "m2_reply", "result"}
	if !slices.Equal(tags, want) {
		t.Fatalf("抢占交接事件顺序 = %v，应为 %v", tags, want)
	}
}

// TestSwarmPreemptionBuffersEarlyM2ChunkAndAfterTextWait 验证协调者发完文字后挂起时可抢占，
// 且在 M1 返回前提前到达的 M2 流式块会暂存并在 M1 result 与 M2 init 之后按序重放。
func TestSwarmPreemptionBuffersEarlyM2ChunkAndAfterTextWait(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m1", "message": map[string]any{"content": "/swarm add"}})
	req1 := h.waitACP("M1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "sw-add-1", "name": "swarm",
		"title": "swarm", "kind": "other", "status": "completed",
		"rawInput":  map[string]any{"action": "add", "name": "alpha"},
		"rawOutput": map[string]any{"output": `{"status":"added"}`},
	}))
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "已派发成员"},
	}))
	h.waitOut("M1 文本块", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"已派发成员"`)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m2", "message": map[string]any{"content": "换个方案"}})
	req2 := h.waitACP("M2 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(req1.ID)
	})

	// 故意在 req1 返回之前先发 M2 的 chunk，再用栅栏确保已进入事件循环并被缓冲
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "m2-reply"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req1.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var tags []string
	var results int
	h.waitOut("M2 result", func(ev map[string]any) bool {
		if tag, _ := classifySwarmHandoffEvent(ev); tag != "" {
			tags = append(tags, tag)
			if tag == "result" {
				results++
				return results == 2
			}
		}
		return false
	})
	want := []string{"result", "m2_started", "init", "m2_reply", "result"}
	if !slices.Equal(tags, want) {
		t.Fatalf("提前到达 chunk 后的交接顺序 = %v，应为 %v", tags, want)
	}
}

// TestSwarmPreemptionFromDiskWorkingCountAndLatePrevReturn 验证：
// 1. 本轮未调用 swarm 工具但磁盘名册显示 WorkingCount > 0 时，协调者发完文字后同样允许并发插话；
// 2. 若新轮早于被抢占的前轮返回，桥先结束前轮再发新轮，迟到的前轮返回不重复发 result 也不影响后续排队。
func TestSwarmPreemptionFromDiskWorkingCountAndLatePrevReturn(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	agyDir := agystore.Dir(h.b.home)
	h.b.agyDir = agyDir
	writeSwarmRosterFixture(t, agyDir, testSwarmCoordSID, true)

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m1", "message": map[string]any{"content": "follow up"}})
	req1 := h.waitACP("M1 prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "waiting for alpha"},
	}))
	h.waitOut("M1 text", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"waiting for alpha"`)
	})

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m2", "message": map[string]any{"content": "urgent"}})
	req2 := h.waitACP("M2 并发 prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(req1.ID)
	})

	// 模拟极端情况：M2 先返回，M1 后返回
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "m2-reply"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var tags []string
	var results int
	h.waitOut("两轮 result", func(ev map[string]any) bool {
		if tag, _ := classifySwarmHandoffEvent(ev); tag != "" {
			tags = append(tags, tag)
			if tag == "result" {
				results++
				return results == 2
			}
		}
		return false
	})
	want := []string{"result", "m2_started", "init", "m2_reply", "result"}
	if !slices.Equal(tags, want) {
		t.Fatalf("M2 先返回时的交接顺序 = %v，应为 %v", tags, want)
	}

	// 迟到的 M1 终于返回：不得再发第三个 result
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": req1.ID,
		"result": map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 100, "outputTokens": 10}},
	})
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "fence-late", "request": map[string]any{"subtype": "get_settings"}})
	h.waitOut("fence-late", func(ev map[string]any) bool {
		if ev["type"] == "result" {
			t.Fatalf("迟到的被抢占前轮不应重复发出 result：%v", ev)
		}
		return isControlReply(ev, "fence-late")
	})
}

// TestNonSwarmUsesStepInjectWithoutSwarmPreemption 验证普通非 swarm 对话收到忙碌新消息时：
// 走同轮自动单步插话（立即并发发 session/prompt，等 P1 交棒后再发 started），不走 swarm 抢占（期间不提前发 result）。
func TestNonSwarmUsesStepInjectWithoutSwarmPreemption(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	req1Released := make(chan struct{}, 1)
	h.b.RunOnLoop(func() {
		h.b.onTurnReleased = func(ts *turnState) {
			if ts.q.UUID == "u-1" {
				select {
				case req1Released <- struct{}{}:
				default:
				}
			}
		}
	})
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "first"}})
	req1 := h.waitACP("第一轮 prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "answering..."},
	}))
	h.waitOut("第一轮文本", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"answering..."`)
	})

	// 收到第二条消息：非 swarm 不抢占（不提前发 result），而是直接走单步插话并发发 session/prompt
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "second"}})
	req2 := h.waitACP("单步插话并发 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(req1.ID)
	})
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "fence-step", "request": map[string]any{"subtype": "get_settings"}})
	h.waitOut("fence-step", func(ev map[string]any) bool {
		if ev["type"] == "result" || (ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-2" && ev["state"] == "started") {
			t.Fatalf("非 swarm 单步插话在 P1 交棒前不应发 result 或 u-2 started：%v", ev)
		}
		return isControlReply(ev, "fence-step")
	})

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req1.ID, "result": map[string]any{"stopReason": "end_turn"}})
	select {
	case <-req1Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭")
	}
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "second-reply"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var order []string
	var results int
	h.waitOut("整轮 result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		switch ev["type"] {
		case "command_lifecycle":
			if ev["command_uuid"] == "u-2" && ev["state"] == "started" {
				order = append(order, "u2_started")
			}
		case "system":
			if ev["subtype"] == "init" {
				order = append(order, "init")
			}
		case "stream_event":
			if strings.Contains(string(b), `"second-reply"`) {
				order = append(order, "second_reply")
			}
		case "result":
			results++
			order = append(order, "result")
			return true
		}
		return false
	})
	if results != 1 {
		t.Fatalf("非 swarm 单步插话整轮只应发出 1 个 result，实际 %d", results)
	}
	want := []string{"u2_started", "second_reply", "result"}
	if !slices.Equal(order, want) {
		t.Fatalf("非 swarm 单步插话事件顺序 = %v，期望 %v", order, want)
	}
}

// TestSwarmIdlePreemptionAlongsideStepInject 验证同一 swarm 会话中两种并发机制并存：
// 1. 协调者工具正在执行时（非 idle-wait）收到新消息 -> 自动走单步插话（工具完成后紧跟 tool_result 发出 started，不拆轮）；
// 2. 随后 swarm_wait 完成进入闲置等待状态时再收到新消息 -> 仍走 /swarm 抢占（先发前轮 result 再起新轮 init）。
func TestSwarmIdlePreemptionAlongsideStepInject(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	agyDir := agystore.Dir(h.b.home)
	h.b.agyDir = agyDir
	writeSwarmRosterFixture(t, agyDir, testSwarmCoordSID, true)

	m1Released := make(chan struct{}, 1)
	m2Released := make(chan struct{}, 1)
	h.b.RunOnLoop(func() {
		h.b.onTurnReleased = func(ts *turnState) {
			switch ts.q.UUID {
			case "u-m1":
				select {
				case m1Released <- struct{}{}:
				default:
				}
			case "u-m2":
				select {
				case m2Released <- struct{}{}:
				default:
				}
			}
		}
	})

	// 1) M1 启动并处于 read_board 工具执行中
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m1", "message": map[string]any{"content": "/swarm run"}})
	req1 := h.waitACP("M1 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "rb-1", "name": "read_board",
		"title": "read_board", "kind": "other", "status": "in_progress", "rawInput": map[string]any{"since": 0},
	}))
	h.waitOut("rb-1 tool_use", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return ev["type"] == "assistant" && strings.Contains(string(b), `"rb-1"`)
	})

	// 2) 工具运行中发 M2：应走单步插话而非 swarm 抢占
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m2", "message": map[string]any{"content": "顺便看下 alpha"}})
	req2 := h.waitACP("M2 单步插话 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(req1.ID)
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req1.ID, "result": map[string]any{"stopReason": "end_turn"}})
	select {
	case <-m1Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭")
	}
	// rb-1 尚未完成：M2 started 与 M1 result 均不得提前发出
	h.sendStdin(map[string]any{"type": "control_request", "request_id": "fence-rb", "request": map[string]any{"subtype": "get_settings"}})
	h.waitOut("fence-rb", func(ev map[string]any) bool {
		if ev["type"] == "result" || (ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-m2" && ev["state"] == "started") {
			t.Fatalf("read_board 运行中不应发出 result 或 u-m2 started：%v", ev)
		}
		return isControlReply(ev, "fence-rb")
	})

	// 3) read_board 完成 -> tool_result -> u-m2 started；随后 M2 执行并完成 swarm_wait 进入等待态
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "rb-1", "name": "read_board",
		"status": "completed", "rawOutput": map[string]any{"output": `{"head":1}`},
	}))
	sendSwarmWaitTool(h, testSwarmCoordSID, "sw-wait-2")

	var phase1 []string
	h.waitOut("sw-wait-2 tool_result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		if ev["type"] == "result" {
			t.Fatalf("同轮单步插话完成 swarm_wait 前不应发 result：%v", ev)
		}
		if ev["type"] == "command_lifecycle" && ev["command_uuid"] == "u-m2" && ev["state"] == "started" {
			phase1 = append(phase1, "m2_started")
		}
		if ev["type"] == "user" {
			if strings.Contains(line, `"rb-1"`) {
				phase1 = append(phase1, "rb_result")
			}
			if strings.Contains(line, `"sw-wait-2"`) {
				phase1 = append(phase1, "wait_result")
				return true
			}
		}
		return false
	})
	wantPhase1 := []string{"rb_result", "m2_started", "wait_result"}
	if !slices.Equal(phase1, wantPhase1) {
		t.Fatalf("阶段一单步插话顺序 = %v，期望 %v", phase1, wantPhase1)
	}

	// 4) swarm_wait 已完成且协调者等待中，发 M3：必须触发 /swarm 闲置抢占！
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-m3", "message": map[string]any{"content": "改派 beta"}})
	req3 := h.waitACP("M3 抢占 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(req2.ID)
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req2.ID, "result": map[string]any{"stopReason": "end_turn"}})
	select {
	case <-m2Released:
	case <-h.b.acpDone():
		t.Fatal("ACP 提前关闭")
	}
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "m3-reply"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": req3.ID, "result": map[string]any{"stopReason": "end_turn"}})

	var phase2 []string
	var results int
	h.waitOut("M3 result", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		line := string(b)
		switch ev["type"] {
		case "result":
			phase2 = append(phase2, "result")
			results++
			return results == 2
		case "command_lifecycle":
			if ev["command_uuid"] == "u-m3" && ev["state"] == "started" {
				phase2 = append(phase2, "m3_started")
			}
		case "system":
			if ev["subtype"] == "init" {
				phase2 = append(phase2, "init")
			}
		case "assistant":
			if strings.Contains(line, `"m3-reply"`) {
				phase2 = append(phase2, "m3_reply")
			}
		}
		return false
	})
	wantPhase2 := []string{"result", "m3_started", "init", "m3_reply", "result"}
	if !slices.Equal(phase2, wantPhase2) {
		t.Fatalf("阶段二 swarm 抢占顺序 = %v，期望 %v", phase2, wantPhase2)
	}
}

// TestOutOfTurnStreamLifecycle 验证无进行中 session/prompt 时收到协调者推送：
// 1. 子代理前缀工具不触发轮外流；
// 2. 协调者思考/工具/文字自动开启轮外流（init -> stream -> assistant -> result）；
// 3. 协调者工具运行期间定时器到期不关闭轮外流，工具完成后无新事件满阈值关闭。
func TestOutOfTurnStreamLifecycle(t *testing.T) {
	h := startInProcBridge(t, testSwarmCoordSID)
	tc := newFakeTimerController(timerOutOfTurnIdle)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	h.b.RunOnLoop(func() {
		h.b.afterFunc = tc.afterFunc
		h.b.SetNowFunc(func() time.Time { return now })
	})

	// 子代理工具调用不得开启轮外流
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    testSwarmAlphaSID + ":sub-1",
		"name":          "run_command",
		"status":        "in_progress",
		"rawInput":      map[string]any{"CommandLine": "echo hi"},
	}))
	h.waitOut("子代理 tool_use", func(ev map[string]any) bool {
		return ev["type"] == "assistant" && ev["parent_tool_use_id"] == testSwarmAlphaSID
	})
	h.b.RunOnLoop(func() {
		if h.b.curStream != nil {
			t.Fatalf("子代理工具不应开启协调者轮外流")
		}
	})

	// 协调者轮外唤醒：先调 read_board（运行中）
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "rb-oot-1", "name": "read_board",
		"title": "read_board", "kind": "other", "status": "in_progress", "rawInput": map[string]any{"since": 0},
	}))
	t1 := tc.waitArmed(t)
	h.waitOut("轮外 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

	// 工具未完成时触发定时器：绝不能关闭轮外流
	if !t1.fire() {
		t.Fatal("工具未完成时的定时器应当有效并成功触发")
	}
	h.b.RunOnLoop(func() {
		if h.b.curStream == nil || !h.b.curStream.outOfTurn {
			t.Fatal("工具未完成时轮外流不应关闭")
		}
	})

	// 工具完成 + 输出总结文字
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "rb-oot-1", "name": "read_board",
		"status": "completed", "rawOutput": map[string]any{"output": `{"head":4}`},
	}))
	_ = tc.waitArmed(t)
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "全部成员已完成"},
	}))
	tFinal := tc.waitArmed(t)
	h.waitOut("轮外总结 delta", func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), `"全部成员已完成"`)
	})

	// 触发无活动定时器，干净关闭轮外流并发 result
	if !tFinal.fire() {
		t.Fatal("最终无活动定时器应当有效并成功触发")
	}
	res := h.waitOut("轮外 result", func(ev map[string]any) bool { return ev["type"] == "result" })
	if res["stop_reason"] != "end_turn" {
		t.Fatalf("轮外结束 stop_reason = %v，应为 end_turn", res["stop_reason"])
	}
	h.b.RunOnLoop(func() {
		if h.b.curStream != nil {
			t.Fatal("轮外流收尾后 curStream 应为 nil")
		}
	})
}

// TestOutOfTurnInterruptAndNewUserMessage 验证轮外流支持 interrupt 打断，以及进行中收到新用户消息时先收尾再起新轮。
func TestOutOfTurnInterruptAndNewUserMessage(t *testing.T) {
	t.Run("interrupt", func(t *testing.T) {
		h := startInProcBridge(t, testSwarmCoordSID)
		tc := newFakeTimerController(timerOutOfTurnIdle)
		h.b.RunOnLoop(func() { h.b.afterFunc = tc.afterFunc })

		h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
			"sessionUpdate": "agent_thought_chunk",
			"content":       map[string]any{"type": "text", "text": "thinking out of turn"},
		}))
		_ = tc.waitArmed(t)
		h.waitOut("轮外 init", func(ev map[string]any) bool { return ev["type"] == "system" && ev["subtype"] == "init" })

		h.sendStdin(map[string]any{"type": "control_request", "request_id": "int-oot", "request": map[string]any{"subtype": "interrupt"}})
		res := h.waitOut("轮外打断 result", func(ev map[string]any) bool { return ev["type"] == "result" })
		if res["stop_reason"] != "cancelled" {
			t.Fatalf("打断轮外流 stop_reason = %v，应为 cancelled", res["stop_reason"])
		}
		cancelMsg := h.waitACP("session/cancel", func(m bridgekit.RPCMessage) bool { return m.Method == "session/cancel" })
		if len(cancelMsg.ID) != 0 {
			t.Fatalf("session/cancel 不应带 id")
		}
		h.waitControlReply("int-oot")
	})

	t.Run("new_user_message", func(t *testing.T) {
		h := startInProcBridge(t, testSwarmCoordSID)
		tc := newFakeTimerController(timerOutOfTurnIdle)
		h.b.RunOnLoop(func() { h.b.afterFunc = tc.afterFunc })

		h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "oot-text"},
		}))
		_ = tc.waitArmed(t)
		h.waitOut("轮外文本", func(ev map[string]any) bool {
			b, _ := json.Marshal(ev)
			return strings.Contains(string(b), `"oot-text"`)
		})

		h.sendStdin(map[string]any{"type": "user", "uuid": "u-after-oot", "message": map[string]any{"content": "next question"}})
		var order []string
		h.waitOut("新轮 init", func(ev map[string]any) bool {
			switch ev["type"] {
			case "result":
				order = append(order, "oot_result")
			case "command_lifecycle":
				if ev["command_uuid"] == "u-after-oot" && ev["state"] == "started" {
					order = append(order, "new_started")
				}
			case "system":
				if ev["subtype"] == "init" {
					order = append(order, "new_init")
					return true
				}
			}
			return false
		})
		want := []string{"oot_result", "new_started", "new_init"}
		if !slices.Equal(order, want) {
			t.Fatalf("轮外流接新消息顺序 = %v，应为 %v", order, want)
		}
		promptReq := h.waitACP("新轮 session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
		h.sendACP(map[string]any{"jsonrpc": "2.0", "id": promptReq.ID, "result": map[string]any{"stopReason": "end_turn"}})
		h.waitOut("新轮 result", func(ev map[string]any) bool { return ev["type"] == "result" })
	})
}

func writeSwarmTranscriptFixture(t *testing.T, agyDir, coordSID string) {
	t.Helper()
	path := agystore.TranscriptPath(agyDir, coordSID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>/swarm</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm","args":{"action":"\"add\"","name":"\"alpha\"","brief":"\"do A\""}},{"name":"swarm","args":{"action":"\"add\"","name":"\"beta\"","brief":"\"do B\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"status\":\"added\",\"name\":\"alpha\",\"conversation_id\":\"` + testSwarmAlphaSID + `\"}"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"status\":\"added\",\"name\":\"beta\",\"conversation_id\":\"` + testSwarmBetaSID + `\"}"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"post_message","args":{"text":"\"@alpha status?\""}},{"name":"swarm_wait","args":{}}]}`,
		`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"seq\":3,\"status\":\"posted\"}"}`,
		`{"step_index":6,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"status\":\"parked\",\"head\":3}"}`,
		`{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"read_board","args":{"since":"0"}}]}`,
		`{"step_index":8,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"messages\":[{\"seq\":4,\"agent\":\"alpha\",\"text\":\"done\"}],\"head\":4}"}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSwarmEndToEndBackfillLabelAndPreemption 用内存管道端到端验证：
// 四个 swarm 工具无 rawOutput/content 时从 transcript.jsonl 回填（含并行两个 swarm add 按参数区分），
// 成员确认请求标注成员名 alpha，挂起等待期间并发插话成功抢占并有序输出。
func TestSwarmEndToEndBackfillLabelAndPreemption(t *testing.T) {
	tmp := t.TempDir()
	agyDir := agystore.Dir(tmp)
	writeSwarmRosterFixture(t, agyDir, testSwarmCoordSID, true)
	writeSwarmTranscriptFixture(t, agyDir, testSwarmCoordSID)

	h := startInProcBridgeWithOpts(t, testSwarmCoordSID, RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	h.sendStdin(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "start-swarm"}})

	p1 := h.waitACP("first session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })
	for _, upd := range []map[string]any{
		{"sessionUpdate": "tool_call", "toolCallId": "c-add-a", "name": "swarm", "title": "swarm", "kind": "other", "status": "in_progress", "rawInput": map[string]any{"action": "add", "name": "alpha", "brief": "do A"}},
		{"sessionUpdate": "tool_call_update", "toolCallId": "c-add-a", "name": "swarm", "status": "completed"},
		{"sessionUpdate": "tool_call", "toolCallId": "c-add-b", "name": "swarm", "title": "swarm", "kind": "other", "status": "in_progress", "rawInput": map[string]any{"action": "add", "name": "beta", "brief": "do B"}},
		{"sessionUpdate": "tool_call_update", "toolCallId": "c-add-b", "name": "swarm", "status": "completed"},
		{"sessionUpdate": "tool_call", "toolCallId": "c-post", "name": "post_message", "title": "post_message", "kind": "other", "status": "in_progress", "rawInput": map[string]any{"text": "@alpha status?"}},
		{"sessionUpdate": "tool_call_update", "toolCallId": "c-post", "name": "post_message", "status": "completed"},
		{"sessionUpdate": "tool_call", "toolCallId": "c-wait", "name": "swarm_wait", "title": "swarm_wait", "kind": "other", "status": "in_progress", "rawInput": map[string]any{}},
		{"sessionUpdate": "tool_call_update", "toolCallId": "c-wait", "name": "swarm_wait", "status": "completed"},
	} {
		h.sendACP(acpUpdateMsg(testSwarmCoordSID, upd))
	}
	h.sendACP(map[string]any{
		"jsonrpc": "2.0", "id": 801, "method": "session/request_permission",
		"params": map[string]any{
			"sessionId": testSwarmCoordSID,
			"toolCall": map[string]any{
				"toolCallId": testSwarmAlphaSID + ":cmd-9", "name": "run_command",
				"title": "Run echo", "kind": "execute",
				"rawInput": map[string]any{"CommandLine": "echo ok"},
			},
			"options": []any{map[string]any{"optionId": "opt-allow", "name": "Allow", "kind": "allow_once"}},
		},
	})

	resultsByTool := map[string]string{}
	permEv := h.waitOut("成员确认请求", func(ev map[string]any) bool {
		if ev["type"] == "user" {
			collectToolResultStrings(ev, resultsByTool)
		}
		return ev["type"] == "control_request"
	})
	req, _ := permEv["request"].(map[string]any)
	if got, _ := req["agent_label"].(string); got != "alpha" {
		t.Fatalf("成员确认 agent_label = %q，应为 alpha", got)
	}

	// 放行成员确认并立即并发插话抢占前轮
	h.sendStdin(
		allowResponseLine(permEv["request_id"].(string)),
		map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "check-board"}},
	)
	p2 := h.waitACP("并发抢占 session/prompt", func(m bridgekit.RPCMessage) bool {
		return m.Method == "session/prompt" && bridgekit.IDKey(m.ID) != bridgekit.IDKey(p1.ID)
	})
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1.ID, "result": map[string]any{"stopReason": "end_turn"}})
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "c-read", "name": "read_board",
		"title": "read_board", "kind": "other", "status": "in_progress", "rawInput": map[string]any{"since": 0},
	}))
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "c-read", "name": "read_board", "status": "completed",
	}))
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "all done"},
	}))
	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p2.ID, "result": map[string]any{"stopReason": "end_turn"}})

	resultCount := 0
	h.waitOut("两轮结束", func(ev map[string]any) bool {
		if ev["type"] == "user" {
			collectToolResultStrings(ev, resultsByTool)
		}
		if ev["type"] == "result" {
			resultCount++
			return resultCount == 2
		}
		return false
	})

	wantSubstr := map[string]string{
		"c-add-a": `"name":"alpha"`,
		"c-add-b": `"name":"beta"`,
		"c-post":  `"seq":3`,
		"c-wait":  `"status":"parked"`,
		"c-read":  `"head":4`,
	}
	for id, want := range wantSubstr {
		if got := resultsByTool[id]; !strings.Contains(got, want) {
			t.Fatalf("工具 %s 回填输出 = %q，应包含 %q", id, got, want)
		}
	}
}

// TestSwarmOutputDelayedBackfill 验证协同工具完成通知早于记录写入文件时，不误拿历史同名调用输出，
// 而在记录写入文件后经延迟复查定时器与轮次结束兜底正确补发带输出的结果。
func TestSwarmOutputDelayedBackfill(t *testing.T) {
	tmp := t.TempDir()
	agyDir := agystore.Dir(tmp)
	path := agystore.TranscriptPath(agyDir, testSwarmCoordSID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// 先写入一次已完成的历史 swarm_wait（step 2），随后开始当前调用（step 4 尚未写入文件）
	initialLines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>/swarm</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm_wait","args":{}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"status\":\"parked\",\"head\":1}"}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"swarm_wait","args":{}},{"name":"read_board","args":{"since":"1"}}]}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(initialLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := startInProcBridgeWithOpts(t, testSwarmCoordSID, RunOptions{Options: bridgekit.Options{Home: tmp, Cwd: tmp}})
	tc := newFakeTimerController(timerSwarmOutputRecheck)
	h.b.RunOnLoop(func() { h.b.afterFunc = tc.afterFunc })

	h.sendStdin(map[string]any{"type": "user", "uuid": "u-delay", "message": map[string]any{"content": "wait-board"}})
	p1 := h.waitACP("session/prompt", func(m bridgekit.RPCMessage) bool { return m.Method == "session/prompt" })

	// 1. 先让历史调用 c-wait-old 认领 step 2
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "c-wait-old", "name": "swarm_wait",
		"kind": "other", "status": "in_progress", "rawInput": map[string]any{},
	}))
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "c-wait-old", "name": "swarm_wait", "status": "completed",
	}))
	h.waitOut("old swarm_wait backfilled", func(ev map[string]any) bool {
		if ev["type"] != "user" {
			return false
		}
		got := map[string]string{}
		collectToolResultStrings(ev, got)
		return strings.Contains(got["c-wait-old"], `"head":1`)
	})

	// 2. 新调用 c-wait-new 与 c-read-new 完成通知早于记录写入到达：首次结果为空，但排队定时器
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "c-wait-new", "name": "swarm_wait",
		"kind": "other", "status": "in_progress", "rawInput": map[string]any{},
	}))
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "c-wait-new", "name": "swarm_wait", "status": "completed",
	}))
	timer1 := tc.waitArmed(t)
	h.waitOut("initial empty c-wait-new", func(ev map[string]any) bool {
		if ev["type"] != "user" {
			return false
		}
		got := map[string]string{}
		collectToolResultStrings(ev, got)
		v, ok := got["c-wait-new"]
		if ok && v != "" {
			t.Fatalf("未落盘时不应错拿旧输出：%q", v)
		}
		return ok
	})

	// 3. step 4 写入文件后触发复查定时器，应重发带新输出的 tool_result
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"step_index":4,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"status\":\"woke\",\"head\":2}"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if !timer1.fire() {
		t.Fatal("timer1 fire failed")
	}
	h.waitOut("delayed c-wait-new backfilled", func(ev map[string]any) bool {
		if ev["type"] != "user" {
			return false
		}
		got := map[string]string{}
		collectToolResultStrings(ev, got)
		return strings.Contains(got["c-wait-new"], `"head":2`)
	})

	// 4. c-read-new 通知先于 step 5 写入文件，随后 step 5 在轮次结束前写入，由 settleSwarmOutputs 兜底补齐
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call", "toolCallId": "c-read-new", "name": "read_board",
		"kind": "other", "status": "in_progress", "rawInput": map[string]any{"since": 1},
	}))
	h.sendACP(acpUpdateMsg(testSwarmCoordSID, map[string]any{
		"sessionUpdate": "tool_call_update", "toolCallId": "c-read-new", "name": "read_board", "status": "completed",
	}))
	_ = tc.waitArmed(t)
	h.waitOut("initial empty c-read-new", func(ev map[string]any) bool {
		if ev["type"] != "user" {
			return false
		}
		got := map[string]string{}
		collectToolResultStrings(ev, got)
		_, ok := got["c-read-new"]
		return ok
	})

	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"{\"messages\":[{\"seq\":2}],\"head\":2}"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	h.sendACP(map[string]any{"jsonrpc": "2.0", "id": p1.ID, "result": map[string]any{"stopReason": "end_turn"}})
	var settledRead string
	h.waitOut("turn end after settleSwarmOutputs", func(ev map[string]any) bool {
		if ev["type"] == "user" {
			got := map[string]string{}
			collectToolResultStrings(ev, got)
			if v, ok := got["c-read-new"]; ok && v != "" {
				settledRead = v
			}
		}
		return ev["type"] == "result"
	})
	if !strings.Contains(settledRead, `"seq":2`) {
		t.Fatalf("一轮结束前应由 settleSwarmOutputs 补齐 read_board 输出，实际 %q", settledRead)
	}
}

func collectToolResultStrings(ev map[string]any, dst map[string]string) {
	msg, _ := ev["message"].(map[string]any)
	blocks, _ := msg["content"].([]any)
	for _, raw := range blocks {
		blk, _ := raw.(map[string]any)
		if blk["type"] != "tool_result" {
			continue
		}
		id, _ := blk["tool_use_id"].(string)
		content, _ := blk["content"].(string)
		if id != "" {
			dst[id] = content
		}
	}
}
