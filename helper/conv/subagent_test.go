package conv

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type fakeSubagent struct {
	mu    sync.Mutex
	calls []SubagentRequest
	reply func(n int, req SubagentRequest) (SubagentResult, error)
}

func (f *fakeSubagent) run(req SubagentRequest) (SubagentResult, error) {
	f.mu.Lock()
	n := len(f.calls)
	f.calls = append(f.calls, req)
	reply := f.reply
	f.mu.Unlock()
	return reply(n, req)
}

func (f *fakeSubagent) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeSubagent) call(n int) SubagentRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[n]
}

const testFile = "/home/u/.zeta/projects/p/s1/subagents/agent-a1.jsonl"

func boolPtr(v bool) *bool { return &v }

func foundSubagent(offset, line int64, more bool, idleMs int64, events ...SubagentEvent) SubagentResult {
	return SubagentResult{
		File:   testFile,
		Offset: offset,
		Line:   line,
		More:   more,
		IdleMs: idleMs,
		Meta: SubagentMeta{
			AgentID:     "a1",
			AgentType:   "Explore",
			Description: "查代码",
			Background:  boolPtr(true),
		},
		Events: events,
	}
}

var (
	promptEvent = SubagentEvent{
		Type:   "user",
		Prompt: true,
		Message: transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "去查一下"}}},
		},
	}
	toolUseEvent = SubagentEvent{
		Type: "assistant",
		Message: transcript.Message{
			ID: "m1",
			Content: transcript.Content{Blocks: []transcript.Block{{
				Type:  "tool_use",
				ID:    "t1",
				Name:  "Read",
				Input: json.RawMessage(`{"file_path":"/a"}`),
			}}},
		},
	}
	toolDoneEvent = SubagentEvent{
		Type: "user",
		Message: transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{
				Type:      "tool_result",
				ToolUseID: "t1",
				Content:   transcript.Content{Text: "内容"},
			}}},
		},
	}
	reportEvent = SubagentEvent{
		Type: "assistant",
		Message: transcript.Message{
			ID:      "m2",
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "查完了"}}},
		},
	}
)

func fastPace(c *Conversation) {
	_, _ = c.Call(func() (any, error) {
		c.subagents.pace = subagentPace{poll: 5 * time.Millisecond, slow: 10 * time.Millisecond,
			settle: 5 * time.Millisecond, slowAfter: 4}
		return nil, nil
	})
}

func subagentHarness(t *testing.T, fake *fakeSubagent) (*harness, *Conversation, *fakeLink) {
	h := newHarness(t)
	h.m.deps.Store.Subagent = fake.run
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "session": "s1"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "派个子代理"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	fastPace(c)
	return h, c, l
}

func (h *harness) subagentPushes(client int, toolUse string) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, m := range h.client(client).other {
		if m["type"] == "conv.subagent" && m["tool_use_id"] == toolUse {
			out = append(out, m)
		}
	}
	return out
}

func (h *harness) subagentView(client int, toolUse string) ([]any, map[string]any) {
	h.t.Helper()
	var items []any
	var last map[string]any
	for _, m := range h.subagentPushes(client, toolUse) {
		got, _ := m["items"].([]any)
		if m["full"] == true {
			items = got
		} else {
			at, remove := int(m["at"].(float64)), int(m["remove"].(float64))
			if at+remove > len(items) {
				h.t.Fatalf("增量越界：at %d remove %d，手里 %d 项", at, remove, len(items))
			}
			items = append(append(append([]any{}, items[:at]...), got...), items[at+remove:]...)
		}
		last = m
	}
	return items, last
}

func coreSubagentItems(c *Conversation, toolUse string) []any {
	v, _ := c.Call(func() (any, error) {
		l := c.subagents.resolveLog(toolUse)
		if l == nil {
			return []byte("[]"), nil
		}
		return json.Marshal(l.items)
	})
	var out []any
	_ = json.Unmarshal(v.([]byte), &out)
	if out == nil {
		out = []any{}
	}
	return out
}

func waitSubagentStopped(t *testing.T, c *Conversation, toolUseID, what string) {
	t.Helper()
	waitFor(t, what, func() bool {
		v, _ := c.Call(func() (any, error) {
			l := c.subagents.resolveLog(toolUseID)
			return l != nil && !l.reading && l.timer == nil, nil
		})
		return v == true
	})
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("等不到：%s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func kinds(items []any) []string {
	var out []string
	for _, it := range items {
		m := it.(map[string]any)
		s := m["kind"].(string)
		if steps, ok := m["steps"].([]any); ok {
			for _, st := range steps {
				step := st.(map[string]any)
				s += " " + step["name"].(string) + "/" + step["status"].(string)
			}
		} else {
			s += ":" + m["text"].(string)
		}
		out = append(out, s)
	}
	return out
}

func TestSubagentFailedOrMissingReadClearsMore(t *testing.T) {
	for _, readErr := range []error{nil, errors.New("unreadable")} {
		reads := 0
		s := newSubagentObserver(subagentHost{
			holderName: func(int) (string, bool) { return "", false },
			reader:     func() func(SubagentRequest) (SubagentResult, error) { reads++; return nil },
		})
		l := &subagentLog{key: "a", watchers: map[int]*subagentWatcher{1: {}}, t: subagentTranscript{more: true, loaded: true}}
		s.logs = map[string]*subagentLog{"a": l}
		s.handleReadDone(l, 10, SubagentResult{Missing: readErr == nil}, readErr)
		stopSubagentTimer(l)
		if l.t.more || reads != 0 {
			t.Fatalf("读失败或记录消失后仍立即重读 err=%v reads=%d", readErr, reads)
		}
	}
}

func TestSubagentThinkingLiveFlag(t *testing.T) {
	thinkingEv := func(id, text string) SubagentEvent {
		return SubagentEvent{
			Type: "assistant",
			Message: transcript.Message{
				ID: id,
				Content: transcript.Content{Blocks: []transcript.Block{{
					Type:     "thinking",
					Thinking: text,
				}}},
			},
		}
	}
	findThinking := func(items []*transcript.Item, text string) *transcript.Step {
		for _, it := range items {
			for _, st := range it.Steps {
				if st.Kind == transcript.StepThinking && st.Text == text {
					return st
				}
			}
		}
		return nil
	}

	// 1. 首次从磁盘加载的历史子代理思考步（含分页 More=true -> false）均应为 Live == false
	var hist subagentTranscript
	hist.applyRead(foundSubagent(10, 1, true, 0, thinkingEv("h1", "第一页历史思考")))
	hist.applyRead(foundSubagent(20, 2, false, 0, thinkingEv("h2", "第二页历史思考")))
	if st := findThinking(hist.items(false), "第一页历史思考"); st == nil || st.Live {
		t.Fatalf("历史第一页思考步 Live 应为 false，got %+v", st)
	}
	if st := findThinking(hist.items(false), "第二页历史思考"); st == nil || st.Live {
		t.Fatalf("历史第二页思考步 Live 应为 false，got %+v", st)
	}

	// 2. 运行中：历史加载后的增量追读思考步应为 Live == true
	hist.applyRead(foundSubagent(30, 3, false, 0, thinkingEv("inc1", "运行中新增文件思考")))
	if st := findThinking(hist.items(true), "运行中新增文件思考"); st == nil || !st.Live {
		t.Fatalf("增量追读思考步 Live 应为 true，got %+v", st)
	}

	// 3. 实时流产出的思考步在 observeLive 时为 Live == true，被后续文件轮询吸收进 fileEvents 后仍保持 Live == true
	var liveTr subagentTranscript
	if !liveTr.observeLive(thinkingEv("live1", "实时流思考")) {
		t.Fatal("observeLive 应保留实时思考步")
	}
	if st := findThinking(liveTr.items(true), "实时流思考"); st == nil || !st.Live {
		t.Fatalf("实时流思考步 Live 应为 true，got %+v", st)
	}
	// 模拟首次文件轮询（loaded=false）同时包含了历史思考与刚才的实时思考
	liveTr.applyRead(foundSubagent(40, 2, false, 0,
		thinkingEv("old1", "磁盘既有思考"),
		thinkingEv("live1", "实时流思考"),
	))
	if st := findThinking(liveTr.items(true), "磁盘既有思考"); st == nil || st.Live {
		t.Fatalf("首次读盘既有思考步 Live 应为 false，got %+v", st)
	}
	if st := findThinking(liveTr.items(true), "实时流思考"); st == nil || !st.Live {
		t.Fatalf("被文件轮询吸收后的实时思考步 Live 应保持 true，got %+v", st)
	}

	// 4. 同文件 res.Reset=true 后重读（如 Codex .zst 增长）：历史思考步不应被误标为 Live，但 liveMessages 中的消息仍保留 Live
	sameFileReset := foundSubagent(20, 1, true, 0,
		thinkingEv("reset-old", "重置后第一页历史思考"),
		thinkingEv("live1", "实时流思考"),
	)
	sameFileReset.Reset = true
	liveTr.applyRead(sameFileReset)
	if st := findThinking(liveTr.items(true), "重置后第一页历史思考"); st == nil || st.Live {
		t.Fatalf("同文件 res.Reset 第一页历史思考 Live 应为 false，got %+v", st)
	}
	if st := findThinking(liveTr.items(true), "实时流思考"); st == nil || !st.Live {
		t.Fatalf("同文件 res.Reset 应保留既有 liveMessages 的 Live=true，got %+v", st)
	}
	liveTr.applyRead(foundSubagent(50, 3, false, 0, thinkingEv("reset-page2", "重置后第二页历史思考")))
	if st := findThinking(liveTr.items(true), "重置后第二页历史思考"); st == nil || st.Live {
		t.Fatalf("同文件 res.Reset 后续分页历史思考 Live 应为 false，got %+v", st)
	}
	liveTr.applyRead(foundSubagent(60, 4, false, 0, thinkingEv("reset-live", "重置收齐后新增思考")))
	if st := findThinking(liveTr.items(true), "重置收齐后新增思考"); st == nil || !st.Live {
		t.Fatalf("重置分页收齐后的增量追读思考 Live 应为 true，got %+v", st)
	}

	// 5. 切换记录文件（res.File != t.file）重读：清掉旧文件 liveMessages，历史思考步（含同 ID）均应为 Live == false
	switched := foundSubagent(30, 2, false, 0,
		thinkingEv("live1", "新文件同ID历史思考"),
		thinkingEv("new-old", "新文件历史思考"),
	)
	switched.File = "/other-agent.jsonl"
	liveTr.applyRead(switched)
	if st := findThinking(liveTr.items(true), "新文件同ID历史思考"); st == nil || st.Live {
		t.Fatalf("切换文件后同 ID 历史思考 Live 应为 false，got %+v", st)
	}
	if st := findThinking(liveTr.items(true), "新文件历史思考"); st == nil || st.Live {
		t.Fatalf("切换文件后历史思考 Live 应为 false，got %+v", st)
	}
}

func TestSubagentWatchReadsIncrementally(t *testing.T) {
	fake := &fakeSubagent{reply: func(n int, _ SubagentRequest) (SubagentResult, error) {
		switch n {
		case 0:
			return foundSubagent(100, 2, true, 0, promptEvent, toolUseEvent), nil
		case 1:
			return foundSubagent(200, 4, false, 0, toolDoneEvent, reportEvent), nil
		}
		return foundSubagent(200, 4, false, 0), nil
	}}
	h, c, _ := subagentHarness(t, fake)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "读到第二段并推出去", func() bool {
		items, _ := h.subagentView(1, "toolu_1")
		return len(items) == 2
	})
	wantFirst := SubagentRequest{Offset: 0, Line: 0, ToolUse: "toolu_1", AgentID: "", Sessions: []string{"s1"}, Cwd: "/w"}
	if got := fake.call(0); !reflect.DeepEqual(got, wantFirst) {
		t.Fatalf("第一次读的请求：%+v，应为 %+v", got, wantFirst)
	}
	wantSecond := SubagentRequest{Offset: 100, Line: 2, ToolUse: "toolu_1", AgentID: "a1", Sessions: []string{"s1"}, Cwd: "/w"}
	if got := fake.call(1); !reflect.DeepEqual(got, wantSecond) {
		t.Fatalf("接着读的请求：%+v，应为 %+v", got, wantSecond)
	}
	pushes := h.subagentPushes(1, "toolu_1")
	if pushes[0]["full"] != true || pushes[0]["conv"] != "a" || pushes[0]["loaded"] != false || pushes[0]["state"] != "running" {
		t.Fatalf("开始看时先推整份（还没读到）：%v", pushes[0])
	}
	for _, p := range pushes[1:] {
		if p["full"] == true {
			t.Fatalf("之后应只推增量：%v", p)
		}
	}
	items, last := h.subagentView(1, "toolu_1")
	if want := coreSubagentItems(c, "toolu_1"); !reflect.DeepEqual(items, want) {
		t.Fatalf("客户端拼出来的条目和核心里的不一样\n客户端：%v\n核心：%v", items, want)
	}
	if got := kinds(items); !reflect.DeepEqual(got, []string{"work Read/success", "answer:查完了"}) {
		t.Fatalf("条目：%v", got)
	}
	meta := last["meta"].(map[string]any)
	if meta["agent_id"] != "a1" || meta["agent_type"] != "Explore" || meta["description"] != "查代码" ||
		meta["background"] != true || meta["finished"] != false {
		t.Fatalf("meta：%v", meta)
	}
	if last["prompt"] != "去查一下" || last["tool_uses"] != 1.0 || last["running"] != true || last["loaded"] != true ||
		last["missing"] != false || last["file"] != testFile || last["skipped"] != 0.0 || last["state"] != "running" {
		t.Fatalf("概要：%v", last)
	}
	if _, ok := last["failure"]; ok {
		t.Fatalf("读成了不该带 failure：%v", last)
	}
	n, before := fake.count(), len(pushes)
	waitFor(t, "按节奏接着读", func() bool { return fake.count() > n+3 })
	if after := len(h.subagentPushes(1, "toolu_1")); after != before {
		t.Fatalf("没变化也推了：%d → %d", before, after)
	}
}

func TestSubagentLiveEventsAndDedup(t *testing.T) {
	var mu sync.Mutex
	file := foundSubagent(50, 1, false, 0, promptEvent)
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		mu.Lock()
		defer mu.Unlock()
		return file, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "读到记录", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["loaded"] == true
	})
	h.feed(c, l,
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "toolu_1"}, bridgeproto.AssistantMessageBody{
			MessageID: "m1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "t1", ToolName: "Read", Input: json.RawMessage(`{}`)}},
		}),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "toolu_1"}, bridgeproto.ToolResultBody{
			ToolCallID: "t1",
			Status:     bridgeproto.ToolCompleted,
			Text:       "内容",
		}),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "toolu_2"}, bridgeproto.AssistantMessageBody{
			MessageID: "m9",
			Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "t9", ToolName: "Bash", Input: json.RawMessage(`{}`)}},
		}),
	)
	items, last := h.subagentView(1, "toolu_1")
	if got := kinds(items); !reflect.DeepEqual(got, []string{"work Read/success"}) || last["tool_uses"] != 1.0 {
		t.Fatalf("输出流补上的：%v，工具调用 %v", got, last["tool_uses"])
	}
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:派个子代理"}) {
		t.Fatalf("主列表：%v", got)
	}
	mu.Lock()
	file = foundSubagent(150, 3, false, 0, toolUseEvent, toolDoneEvent)
	mu.Unlock()
	waitFor(t, "记录追上输出流", func() bool {
		v, _ := c.Call(func() (any, error) { return len(c.subagents.resolveLog("toolu_1").t.liveEvents), nil })
		return v == 0
	})
	h.settle(c)
	items, last = h.subagentView(1, "toolu_1")
	if got := kinds(items); !reflect.DeepEqual(got, []string{"work Read/success"}) || last["tool_uses"] != 1.0 {
		t.Fatalf("去重后：%v，工具调用 %v", got, last["tool_uses"])
	}
	if want := coreSubagentItems(c, "toolu_1"); !reflect.DeepEqual(items, want) {
		t.Fatalf("客户端拼出来的条目和核心里的不一样\n客户端：%v\n核心：%v", items, want)
	}
}

func TestSubagentOutcomeAndSettle(t *testing.T) {
	var mu sync.Mutex
	var idle int64
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		mu.Lock()
		defer mu.Unlock()
		res := foundSubagent(50, 2, false, idle, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:    "a1",
		ToolUseID: "toolu_1",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "读到记录", func() bool { return fake.count() > 0 })
	if got := fake.call(0).AgentID; got != "a1" {
		t.Fatalf("子代理 id：%q", got)
	}
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID: "a1",
		Status: "completed",
	}))
	items, last := h.subagentView(1, "toolu_1")
	if last["running"] != false || last["outcome"] != "completed" {
		t.Fatalf("报了结局还在跑：%v", last)
	}
	if got := kinds(items); !reflect.DeepEqual(got, []string{"work Read/failed"}) {
		t.Fatalf("条目：%v", got)
	}
	n := fake.count()
	waitFor(t, "结束后接着读", func() bool { return fake.count() > n+2 })
	mu.Lock()
	idle = subagentSettleMs
	mu.Unlock()
	waitSubagentStopped(t, c, "toolu_1", "记录停下后不再读")
}

// 做完的子代理被 SendMessage 续派：CLI 对同一个任务再发一次 task_started（带的是那次 SendMessage 调用）。
// 上次报的结局不再算数，查看页重新算在跑、接着读记录。
func TestResumedSubagentRunsAgain(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 2, false, subagentSettleMs, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:    "a1",
		ToolUseID: "toolu_1",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID: "a1",
		Status: "completed",
	}))
	if _, last := h.subagentView(1, "toolu_1"); last["running"] != false || last["outcome"] != "completed" {
		t.Fatalf("报了结局还在跑：%v", last)
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:    "a1",
		ToolUseID: "toolu_send",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	if _, last := h.subagentView(1, "toolu_1"); last["running"] != true || last["outcome"] != nil {
		t.Fatalf("续派以后该重新算在跑、没有结局：%v", last)
	}
	n := fake.count()
	waitFor(t, "续派以后接着读记录", func() bool { return fake.count() > n+2 })

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID: "a1",
		Status: "failed",
	}))
	if _, last := h.subagentView(1, "toolu_1"); last["running"] != false || last["outcome"] != "failed" {
		t.Fatalf("续派的这一次报了结局：%v", last)
	}
}

func TestSubagentMetaEndsRunningAndProcessEnd(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		return foundSubagent(50, 2, false, 0, promptEvent, toolUseEvent), nil
	}}
	h, _, _ := subagentHarness(t, fake)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})
	h.call(1, "conv.end", map[string]any{"conv": "a"})
	_, last := h.subagentView(1, "toolu_1")
	if last["running"] != false {
		t.Fatalf("进程没了还在跑：%v", last)
	}
}

func TestSubagentMissingAndFailure(t *testing.T) {
	var mu sync.Mutex
	var reply func() (SubagentResult, error)
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		mu.Lock()
		defer mu.Unlock()
		return reply()
	}}
	reply = func() (SubagentResult, error) { return SubagentResult{}, errors.New("读不了") }
	h, c, _ := subagentHarness(t, fake)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "推出读失败的原因", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["failure"] == "读不了"
	})
	mu.Lock()
	reply = func() (SubagentResult, error) { return SubagentResult{Missing: true}, nil }
	mu.Unlock()
	waitFor(t, "没找到记录", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		_, failed := last["failure"]
		return last["missing"] == true && last["loaded"] == true && !failed
	})
	h.feed(c, h.link(0), resultOK)
	waitSubagentStopped(t, c, "toolu_1", "没找到又不在跑时停下")
}

func TestSubagentUnwatchAndRelease(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		return foundSubagent(50, 2, false, 0, promptEvent), nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s1"})
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	h.call(2, "conv.subagent", map[string]any{"conv": "b", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "两边都读到", func() bool {
		_, a := h.subagentView(1, "toolu_1")
		_, b := h.subagentView(2, "toolu_1")
		return a["loaded"] == true && b["loaded"] == true
	})
	if p := h.subagentPushes(2, "toolu_1"); p[0]["conv"] != "b" || p[0]["full"] != true {
		t.Fatalf("推给第二个客户端的用它起的名字、先给整份：%v", p[0])
	}
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": false})
	h.call(2, "conv.close", map[string]any{"conv": "b"})
	a, b := len(h.subagentPushes(1, "toolu_1")), len(h.subagentPushes(2, "toolu_1"))
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "toolu_1"}, bridgeproto.AssistantMessageBody{
		MessageID: "m1",
		Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "t1", ToolName: "Read", Input: json.RawMessage(`{}`)}},
	}))
	waitSubagentStopped(t, c, "toolu_1", "没人看时不读")
	if len(h.subagentPushes(1, "toolu_1")) != a || len(h.subagentPushes(2, "toolu_1")) != b {
		t.Fatal("停止看以后还在推")
	}
	n := fake.count()
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "再看时接着读", func() bool { return fake.count() > n })
	if got := fake.call(n); got.Offset != 50 || got.Line != 2 {
		t.Fatalf("接着读的位置：%+v", got)
	}
	pushes := h.subagentPushes(1, "toolu_1")
	if pushes[a]["full"] != true {
		t.Fatalf("再看时应先推整份：%v", pushes[a])
	}
	if items, _ := h.subagentView(1, "toolu_1"); len(items) != 0 {
		t.Fatalf("没人看时收了输出流的事件：%v", items)
	}
}

func TestSubagentSessionsAfterClear(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		return SubagentResult{Missing: true}, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.ConversationResetBody{NewSessionID: "s2"}))
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "读一次", func() bool { return fake.count() > 0 })
	if got := fake.call(0).Sessions; !reflect.DeepEqual(got, []string{"s2", "s1"}) {
		t.Fatalf("找记录的会话：%v", got)
	}
}

func TestSubagentKeepsRecentEvents(t *testing.T) {
	events := make([]SubagentEvent, 0, subagentKeep+5)
	for i := range subagentKeep + 5 {
		id := "t" + strconv.Itoa(i)
		events = append(events, SubagentEvent{
			Type: "assistant",
			Message: transcript.Message{
				ID: "m" + id,
				Content: transcript.Content{Blocks: []transcript.Block{{
					Type:  "tool_use",
					ID:    id,
					Name:  "Read",
					Input: json.RawMessage(`{}`),
				}}},
			},
		})
	}
	var tr subagentTranscript
	res := foundSubagent(1, 1, false, 0, events...)
	res.Skipped = 3
	tr.applyRead(res)
	if len(tr.fileEvents) != subagentKeep || tr.skipped != 3+5 || tr.toolUses() != subagentKeep+5 {
		t.Fatalf("留下 %d 条，跳过 %d，工具调用 %d", len(tr.fileEvents), tr.skipped, tr.toolUses())
	}
	other := foundSubagent(1, 1, false, 0, toolUseEvent)
	other.File = "/other.jsonl"
	tr.applyRead(other)
	if len(tr.fileEvents) != 1 || tr.skipped != 0 || tr.prompt != "" || tr.toolUses() != 1 {
		t.Fatalf("换文件后：%d 条，跳过 %d，指令 %q", len(tr.fileEvents), tr.skipped, tr.prompt)
	}
}

func TestSubagentPace(t *testing.T) {
	p := defaultSubagentPace
	cases := []struct {
		running bool
		idle    int
		want    time.Duration
	}{{false, 0, 700 * time.Millisecond}, {true, 3, 1500 * time.Millisecond}, {true, 4, 4 * time.Second}}
	for _, tc := range cases {
		if got := p.delay(tc.running, tc.idle); got != tc.want {
			t.Errorf("在跑 %v、连着 %d 次没变：%v，应为 %v", tc.running, tc.idle, got, tc.want)
		}
	}
}

func TestRawDelta(t *testing.T) {
	enc := func(s ...string) []json.RawMessage {
		out := make([]json.RawMessage, len(s))
		for i, x := range s {
			out[i] = json.RawMessage(`"` + x + `"`)
		}
		return out
	}
	cases := []struct {
		old, now          []json.RawMessage
		at, remove, items int
		changed           bool
	}{
		{enc("a", "b"), enc("a", "b"), 0, 0, 0, false},
		{enc("a", "b"), enc("a", "b", "c"), 2, 0, 1, true},
		{enc("a", "b"), enc("a", "x"), 1, 1, 1, true},
		{enc("a", "b", "c"), enc("b", "c"), 0, 1, 0, true},
		{nil, enc("a"), 0, 0, 1, true},
	}
	for i, tc := range cases {
		at, remove, items, changed := rawDelta(tc.old, tc.now)
		if at != tc.at || remove != tc.remove || len(items) != tc.items || changed != tc.changed {
			t.Errorf("第 %d 个：at %d remove %d items %d changed %v", i, at, remove, len(items), changed)
		}
	}
}

func TestSubagentTrackerKeepsRecentLogs(t *testing.T) {
	var s subagentObserver
	for i := range subagentMaxLogs + 1 {
		s.log("u" + strconv.Itoa(i))
	}
	if _, ok := s.logs["u0"]; ok || len(s.logs) != subagentMaxLogs {
		t.Fatalf("应收掉最早看的那个：%d 个", len(s.logs))
	}
	for _, l := range s.logs {
		l.watchers[1] = &subagentWatcher{}
	}
	if l := s.log("new"); s.logs["new"] != l || len(s.logs) != subagentMaxLogs+1 {
		t.Fatalf("有人看着的被收掉了：%d 个", len(s.logs))
	}
}

func TestSubagentState(t *testing.T) {
	for _, c := range []struct {
		s    subagentStatus
		want string
	}{
		{subagentStatus{Running: true, Missing: true, Outcome: "completed"}, "running"},
		{subagentStatus{}, "loading"},
		{subagentStatus{Failure: "读不了", Outcome: "completed"}, "read_failed"},
		{subagentStatus{Loaded: true, Missing: true, Outcome: "completed"}, "missing"},
		{subagentStatus{Loaded: true, Outcome: "completed"}, "completed"},
		{subagentStatus{Loaded: true, Outcome: "failed"}, "failed"},
		{subagentStatus{Loaded: true, Outcome: "stopped"}, "stopped"},
		{subagentStatus{Loaded: true, Failure: "上次读不了"}, "unfinished"},
		{subagentStatus{Loaded: true, Outcome: "别的"}, "unfinished"},
	} {
		if got := subagentStateWithWaiting(c.s, false); got != c.want {
			t.Errorf("%+v：%q，要 %q", c.s, got, c.want)
		}
	}
}

func TestSubagentShowsTheModelAndEffortItActuallyUsed(t *testing.T) {
	obs := subagentObserver{}
	l := &subagentLog{key: "toolu_1", callID: "toolu_1", call: &agentCall{Model: "opus", Effort: "high"}}
	meta := func() *SubagentMeta {
		var s subagentStatus
		obs.fillStatus(l, &s)
		return s.Meta
	}
	if m := meta(); m == nil || m.Model != "opus" || m.Effort != "high" {
		t.Fatalf("还没读到记录：%+v", m)
	}
	res := foundSubagent(10, 1, false, 0, promptEvent)
	res.Meta = SubagentMeta{AgentID: "a1", Model: "sonnet"}
	l.t.applyRead(res)
	if m := meta(); m.Model != "sonnet" || m.Effort != "high" {
		t.Fatalf("只有 meta：%+v", m)
	}
	l.t.applyRead(foundSubagent(20, 2, false, 0,
		SubagentEvent{
			Type:   "assistant",
			Effort: "medium",
			Message: transcript.Message{
				ID:      "m1",
				Model:   "claude-sonnet-5-5",
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "x"}}},
			},
		},
		reportEvent,
	))
	if m := meta(); m.Model != "claude-sonnet-5-5" || m.Effort != "medium" {
		t.Fatalf("有了回答：%+v", m)
	}
}

// 在子代理里跑的技能（结果标记为 forked）：输出流里的 task_started 带着那次 Skill 调用的 id，
// 那一步从这时起标成起了子代理、能点进子代理查看页，读记录时把子代理 id 交给 zeta-helper（它的 meta 里没有调用 id）。
func TestForkedSkillStepOpensItsSubagent(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 2, false, 0, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	marked := func() bool { return stepOf(c, "toolu_skill").Subagent }
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: "m9",
		Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "toolu_skill", ToolName: "Skill", Input: json.RawMessage(`{"skill":"code-review"}`)}},
	}))
	if marked() {
		t.Fatal("技能还没报在子代理里跑，那一步不该标成起了子代理")
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:       "aa652907e421fbd19",
		ToolUseID:    "toolu_skill",
		Description:  "/code-review",
		SubagentType: "general-purpose",
		TaskType:     bridgeproto.TaskTypeLocalAgent,
	}))
	if !marked() {
		t.Fatal("task_started 报了以后，那一步该标成起了子代理")
	}
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_skill", "watch": true})
	waitFor(t, "读到记录", func() bool { return fake.count() > 0 })
	if got := fake.call(0).AgentID; got != "aa652907e421fbd19" {
		t.Fatalf("交给 zeta-helper 的子代理 id：%q", got)
	}
}

// 用户直接输入、在子代理里跑的斜杠命令（/code-review）：CLI 不发 Skill 调用，task_started 不带 tool_use_id，
// 子代理的消息挂在「forked-command-<命令名>」下，结果是一段 local_command 输出。核心补出技能那一步，标成起了子代理、点得进查看页，
// 结局到了收尾。
func TestForkedCommandGetsAStepThatOpensItsSubagent(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 1, false, 0, promptEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	id := transcript.ForkedCommandID("ae97b81ce0b0e991b")
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:      "ae97b81ce0b0e991b",
		Description: "/code-review",
		TaskType:    bridgeproto.TaskTypeLocalAgent,
	}))
	if s := stepOf(c, id); !s.Subagent || s.Status != transcript.ToolRunning || s.Name != "Skill" {
		t.Fatalf("task_started 报了以后该有在跑、起了子代理的技能那一步：%+v", s)
	}
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": id, "watch": true})
	waitFor(t, "读到记录", func() bool {
		_, last := h.subagentView(1, id)
		return last["loaded"] == true
	})
	if got := fake.call(0).AgentID; got != "ae97b81ce0b0e991b" {
		t.Fatalf("交给 zeta-helper 的子代理 id：%q", got)
	}
	h.feed(c, l,
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "forked-command-code-review"}, bridgeproto.AssistantMessageBody{
			MessageID: "s1",
			Blocks:    []bridgeproto.ContentBlock{{Type: "tool_use", ToolID: "t1", ToolName: "Read", Input: json.RawMessage(`{}`)}},
		}),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "forked-command-code-review"}, bridgeproto.ToolResultBody{
			ToolCallID: "t1",
			Status:     bridgeproto.ToolCompleted,
			Text:       "内容",
		}),
	)
	if items, _ := h.subagentView(1, id); !reflect.DeepEqual(kinds(items), []string{"work Read/success"}) {
		t.Fatalf("输出流补上的：%v", kinds(items))
	}
	if _, last := h.subagentView(1, id); last["state"] != sessionproto.SubagentRunning {
		t.Fatalf("还在跑时查看页的状态：%v", last["state"])
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID: "ae97b81ce0b0e991b",
		Status: "completed",
	}))
	if s := stepOf(c, id); s.Status != transcript.ToolSuccess || !s.Subagent {
		t.Fatalf("结局到了那一步该做完：%+v", s)
	}
	waitFor(t, "查看页显示已完成", func() bool {
		_, last := h.subagentView(1, id)
		return last["state"] == sessionproto.SubagentCompleted
	})
}

func stepOf(c *Conversation, id string) transcript.Step {
	v, _ := c.Call(func() (any, error) {
		for _, it := range c.r.Items {
			for _, s := range it.Steps {
				if s.ID == id {
					return *s, nil
				}
			}
		}
		return transcript.Step{}, nil
	})
	return v.(transcript.Step)
}

func TestStoppedForkedCommandIsNotMarkedFailed(t *testing.T) {
	h, c, l := subagentHarness(t, &fakeSubagent{})
	id := transcript.ForkedCommandID("a2")
	h.feed(c, l,
		busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{TaskID: "a2", Description: "/code-review", TaskType: bridgeproto.TaskTypeLocalAgent}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{TaskID: "a2", Status: "stopped"}),
	)
	if s := stepOf(c, id); s.Status != transcript.ToolRunning {
		t.Fatalf("停下以后还没到一轮结束，那一步该留着：%+v", s)
	}
}

func TestTaskStartedWithoutCallOrCommandAddsNoStep(t *testing.T) {
	h, c, l := subagentHarness(t, &fakeSubagent{})
	count := func() any { v, _ := c.Call(func() (any, error) { return len(c.r.Items), nil }); return v }
	before := count()
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:      "a1",
		Description: "compact",
		TaskType:    bridgeproto.TaskTypeLocalAgent,
	}))
	if after := count(); after != before {
		t.Fatalf("不该补出条目：之前 %v 条，之后 %v 条", before, after)
	}
}

func TestForkedSkillStepFromHistoryOpensItsSubagent(t *testing.T) {
	res := HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "审一下"),
			histToolUse("m1", "toolu_skill", "Skill", `{"skill":"code-review"}`),
			histToolResult("toolu_skill", "done", false, "aa652907e421fbd19"),
		},
	}
	r := readHistory(res, "/s.jsonl", "h", false).reducer
	var step *transcript.Step
	for _, it := range r.Items {
		for _, s := range it.Steps {
			if s.ID == "toolu_skill" {
				step = s
			}
		}
	}
	if step == nil || !step.Subagent || r.SubagentID("toolu_skill") != "aa652907e421fbd19" {
		t.Fatalf("历史里技能那一步：%+v，子代理 id %q", step, r.SubagentID("toolu_skill"))
	}
}

// 载入历史后没有输出流的结局，在子代理里跑的技能的 meta.json 里也没有 finished（只给 Agent 一类工具起的子代理写）：
// 技能那一步有了结果，子代理就是答完了（结果出错时是失败了）。Agent 一类的那一步有结果不算：放后台的一派出去就有结果。
func TestSubagentOutcomeFromHistoryStep(t *testing.T) {
	for _, tc := range []struct {
		name, tool string
		result     *HistoryEvent
		want       string
	}{
		{"invoke_subagent 派到后台", "invoke_subagent", ptrEvent(histToolResult("toolu_x", "", false, "a1")), sessionproto.SubagentUnfinished},
		{"invoke_subagent 没等到结果就中断了", "invoke_subagent", nil, sessionproto.SubagentUnfinished},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.m.deps.Store.Subagent = (&fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
				res := foundSubagent(50, 2, false, subagentSettleMs, promptEvent, reportEvent)
				res.Meta = SubagentMeta{AgentID: "a1", AgentType: "general-purpose"}
				return res, nil
			}}).run
			events := []HistoryEvent{
				histUser("u1", "审一下"),
				histToolUse("m1", "toolu_x", tc.tool, `{}`),
			}
			if tc.result != nil {
				events = append(events, *tc.result)
			}
			h.history = HistoryResult{Events: events}
			h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
			c := h.conv(1, "a")
			fastPace(c)
			waitLoaded(t, h, c)
			h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_x", "watch": true})
			waitFor(t, "读到记录", func() bool {
				_, last := h.subagentView(1, "toolu_x")
				return last["loaded"] == true
			})
			if _, last := h.subagentView(1, "toolu_x"); last["state"] != tc.want || last["running"] != false {
				t.Fatalf("状态 %v（在跑 %v），应为 %s", last["state"], last["running"], tc.want)
			}
		})
	}
}

func ptrEvent(e HistoryEvent) *HistoryEvent { return &e }

func TestResumedSubagentWithFinishedMetaRestartsPolling(t *testing.T) {
	fake := &fakeSubagent{reply: func(n int, _ SubagentRequest) (SubagentResult, error) {
		ev := reportEvent
		if n > 0 {
			ev = SubagentEvent{
				Type: "assistant",
				Message: transcript.Message{
					ID:      "m3",
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "续派后继续做"}}},
				},
			}
		}
		events := []SubagentEvent{ev}
		if n == 0 {
			events = []SubagentEvent{promptEvent, reportEvent}
		}
		res := foundSubagent(int64(100+n*20), int64(2+n), false, subagentSettleMs, events...)
		res.Meta = SubagentMeta{AgentID: "a1", AgentType: "Explore", Description: "查代码", Finished: true}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_a", "watch": true})
	waitFor(t, "首次读完旧 meta.finished 后停止轮询", func() bool {
		_, last := h.subagentView(1, "toolu_a")
		return last["loaded"] == true && last["running"] == false && last["state"] == sessionproto.SubagentCompleted
	})
	readsBefore := fake.count()

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		ToolUseID: "toolu_a",
		TaskID:    "a1",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	waitFor(t, "续派后切回在跑并读到新日志", func() bool {
		_, last := h.subagentView(1, "toolu_a")
		return last["running"] == true && last["state"] == sessionproto.SubagentRunning && fake.count() > readsBefore
	})

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID: "a1",
		Status: "completed",
	}))
	waitFor(t, "新结局到达后回到已完成", func() bool {
		_, last := h.subagentView(1, "toolu_a")
		return last["running"] == false && last["state"] == sessionproto.SubagentCompleted
	})
}

func TestSubagentTaskNotificationErrorPropagationAndRecovery(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 2, false, subagentSettleMs, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:    "a1",
		ToolUseID: "toolu_1",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID:  "a1",
		Status:  "failed",
		Summary: "API 请求限流",
	}))
	_, last := h.subagentView(1, "toolu_1")
	if last["state"] != sessionproto.SubagentFailed || last["error"] != "API 请求限流" {
		t.Fatalf("失败时应透传 error：state=%v error=%v", last["state"], last["error"])
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:    "a1",
		ToolUseID: "toolu_send",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	_, last = h.subagentView(1, "toolu_1")
	if _, hasErr := last["error"]; last["state"] != sessionproto.SubagentRunning || hasErr {
		t.Fatalf("续派恢复后应清空 error：state=%v error=%v", last["state"], last["error"])
	}

	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID:  "a1",
		Status:  "completed",
		Summary: "已完成",
	}))
	_, last = h.subagentView(1, "toolu_1")
	if _, hasErr := last["error"]; last["state"] != sessionproto.SubagentCompleted || hasErr {
		t.Fatalf("完成后不应带 error：state=%v error=%v", last["state"], last["error"])
	}
}

func TestSubagentToolUpdateReplacesLiveToolUseWithoutDoubleCount(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		return SubagentResult{Missing: true}, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:    "a-upd",
		ToolUseID: "toolu_upd",
		TaskType:  bridgeproto.TaskTypeLocalAgent,
	}))
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_upd", "watch": true})
	waitFor(t, "已订阅", func() bool {
		_, last := h.subagentView(1, "toolu_upd")
		return last != nil && last["loaded"] == true
	})

	callID := "a-upd:sub-tc-1"
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "a-upd"}, bridgeproto.ToolCallBody{
		ToolCallID: callID,
		Name:       "write_file",
		Status:     bridgeproto.ToolInProgress,
		RawInput:   json.RawMessage(`{"Path":"/w/old.go","Content":"old"}`),
	}))
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "a-upd"}, bridgeproto.ToolUpdateBody{
		ToolCallID: callID,
		Name:       "edit_file",
		Status:     bridgeproto.ToolInProgress,
		RawInput:   json.RawMessage(`{"Path":"/w/new.go","Target":"old","Replacement":"new"}`),
	}))
	// 相同载荷再推一次也不得增加计次
	h.feed(c, l, busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, ParentAgentID: "a-upd"}, bridgeproto.ToolUpdateBody{
		ToolCallID: callID,
		Name:       "edit_file",
		Status:     bridgeproto.ToolInProgress,
		RawInput:   json.RawMessage(`{"Path":"/w/new.go","Target":"old","Replacement":"new"}`),
	}))

	items, last := h.subagentView(1, "toolu_upd")
	if got, _ := last["tool_uses"].(float64); got != 1 {
		t.Fatalf("同 callID ToolUpdate 不应重复计次：tool_uses=%v，期望 1", last["tool_uses"])
	}
	raw, _ := json.Marshal(items)
	if !strings.Contains(string(raw), "edit_file") || !strings.Contains(string(raw), "/w/new.go") || strings.Contains(string(raw), "/w/old.go") {
		t.Fatalf("子代理查看页未原地替换为改写后工具名/入参：%s", string(raw))
	}
}

func TestSubagentMissingBeforeFirstReadAndTransientMissingKeepHistoricalThinkingNonLive(t *testing.T) {
	t.Run("missing before first paginated file read", func(t *testing.T) {
		var tr subagentTranscript
		// 首次轮询文件尚未落盘
		tr.applyRead(SubagentResult{Missing: true})
		if !tr.loaded || !tr.missing {
			t.Fatalf("Missing 后应标 loaded=true missing=true: loaded=%v missing=%v", tr.loaded, tr.missing)
		}

		// 随后首次读到真实文件首页（带 More=true）与第二页（More=false），均为历史回放
		tr.applyRead(SubagentResult{
			File:   "/tmp/sub-hist.jsonl",
			Offset: 100,
			Line:   1,
			More:   true,
			Events: []SubagentEvent{{
				Type: "assistant",
				Message: transcript.Message{
					ID: "m1",
					Content: transcript.Content{Blocks: []transcript.Block{{
						Type:     "thinking",
						Thinking: "historical page 1 thought",
					}}},
				},
			}},
		})
		tr.applyRead(SubagentResult{
			File:   "/tmp/sub-hist.jsonl",
			Offset: 200,
			Line:   2,
			More:   false,
			Events: []SubagentEvent{{
				Type: "assistant",
				Message: transcript.Message{
					ID: "m2",
					Content: transcript.Content{Blocks: []transcript.Block{{
						Type:     "thinking",
						Thinking: "historical page 2 thought",
					}}},
				},
			}},
		})

		items := tr.items(false)
		for _, it := range items {
			for _, st := range it.Steps {
				if st.Kind == transcript.StepThinking && st.Live {
					t.Fatalf("Missing 后首次读到的历史分页思考步不得标为 Live=true: %+v", st)
				}
			}
		}
	})

	t.Run("transient missing before offset-0 reread resets and keeps historical non-live", func(t *testing.T) {
		l := &subagentLog{}
		applySubagentReadResult(l, 0, SubagentResult{
			File:   "/tmp/sub-transient.jsonl",
			Offset: 100,
			Line:   1,
			Events: []SubagentEvent{{
				Type: "assistant",
				Message: transcript.Message{
					ID: "m1",
					Content: transcript.Content{Blocks: []transcript.Block{{
						Type:     "thinking",
						Thinking: "initial historical thought",
					}}},
				},
			}},
		})
		applySubagentReadResult(l, 100, SubagentResult{Missing: true})
		// 瞬时 Missing 后同路径从 offset=0 重读完整文件：应重置并保持非实时，不重复追加
		applySubagentReadResult(l, 0, SubagentResult{
			File:   "/tmp/sub-transient.jsonl",
			Offset: 200,
			Line:   2,
			Events: []SubagentEvent{
				{
					Type: "assistant",
					Message: transcript.Message{
						ID: "m1",
						Content: transcript.Content{Blocks: []transcript.Block{{
							Type:     "thinking",
							Thinking: "initial historical thought",
						}}},
					},
				},
				{
					Type: "assistant",
					Message: transcript.Message{
						ID: "m2",
						Content: transcript.Content{Blocks: []transcript.Block{{
							Type:     "thinking",
							Thinking: "second historical thought",
						}}},
					},
				},
			},
		})

		items := l.t.items(false)
		var thoughts []*transcript.Step
		for _, it := range items {
			for _, st := range it.Steps {
				if st.Kind == transcript.StepThinking {
					thoughts = append(thoughts, st)
				}
			}
		}
		if len(thoughts) != 2 {
			t.Fatalf("瞬时 Missing 后重读同文件应重置而非重复追加，期望 2 步，实际 %d: %+v", len(thoughts), thoughts)
		}
		for _, st := range thoughts {
			if st.Live {
				t.Fatalf("瞬时 Missing 后重读的历史思考步不得标为 Live=true: %+v", st)
			}
		}
	})
}
