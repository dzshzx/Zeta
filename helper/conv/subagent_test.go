package conv

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// fakeSubagent 扮 Deps.Store.Subagent：记下每次的请求，按 reply 给结果。
type fakeSubagent struct {
	mu    sync.Mutex
	calls []SubagentRequest
	reply func(n int, req SubagentRequest) (SubagentResult, error) // n 是第几次（从 0 起）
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

const testFile = "/home/u/.claude/projects/p/s1/subagents/agent-a1.jsonl"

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

// fastPace 让对话 c 读记录的节奏快到测试里不用等。
func fastPace(c *Conversation) {
	_, _ = c.Call(func() (any, error) {
		c.subagents.pace = subagentPace{poll: 5 * time.Millisecond, slow: 10 * time.Millisecond,
			settle: 5 * time.Millisecond, slowAfter: 4}
		return nil, nil
	})
}

// subagentHarness 是开着一个对话（会话 s1、进程在回答）、子代理记录由 fake 给的 harness。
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

// subagentPushes 是客户端 client 收到的、给 toolUse 的 conv.subagent。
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

// subagentView 把推送拼成客户端手里的条目和最后一份概要；增量越界时测试失败。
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

// coreSubagentItems 是核心里这个子代理现在的条目（和客户端拼出来的比）。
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

// waitSubagentStopped 等子代理 toolUseID 停读：既没有在读，也没有排着的下一次。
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

// kinds 是条目的种类和要点（工作组写出各步的名字和状态）。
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

func TestSubagentWatchReadsIncrementally(t *testing.T) {
	fake := &fakeSubagent{reply: func(n int, _ SubagentRequest) (SubagentResult, error) {
		switch n {
		case 0: // 第一段：只读了一部分，后面还有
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
	// 第一次带 offset 0、还不知道子代理 id；后面还有时马上接着从上次读到的地方读，用记录里的子代理 id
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
	// 在跑、记录没新内容：照节奏一直读，内容没变时不推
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
	// 输出流里子代理的事件比记录先到：先补上
	h.feed(c, l,
		`{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]}}`,
		`{"type":"user","parent_tool_use_id":"toolu_1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"内容"}]}}`,
		// 别的子代理的不算
		`{"type":"assistant","parent_tool_use_id":"toolu_2","message":{"id":"m9","content":[{"type":"tool_use","id":"t9","name":"Bash","input":{}}]}}`)
	items, last := h.subagentView(1, "toolu_1")
	if got := kinds(items); !reflect.DeepEqual(got, []string{"work Read/success"}) || last["tool_uses"] != 1.0 {
		t.Fatalf("输出流补上的：%v，工具调用 %v", got, last["tool_uses"])
	}
	// 主列表不收子代理的事件
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:派个子代理"}) {
		t.Fatalf("主列表：%v", got)
	}
	// 记录追上了：输出流那份丢掉，工具调用不重复算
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
	// task_started 记下 Agent 调用对应的子代理 id，读记录时交给 zeta-helper 免得逐个翻 meta
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_1","task_type":"local_agent"}`)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "读到记录", func() bool { return fake.count() > 0 })
	if got := fake.call(0).AgentID; got != "a1" {
		t.Fatalf("子代理 id：%q", got)
	}
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})
	// 结局以输出流的为准：报了结局就不在跑，最后那个没结果的工具调用标记为已中断
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"a1","status":"completed"}`)
	items, last := h.subagentView(1, "toolu_1")
	if last["running"] != false || last["outcome"] != "completed" {
		t.Fatalf("报了结局还在跑：%v", last)
	}
	if got := kinds(items); !reflect.DeepEqual(got, []string{"work Read/failed"}) {
		t.Fatalf("条目：%v", got)
	}
	// 记录还在写（idle 小）时接着读；停下来以后不再读
	n := fake.count()
	waitFor(t, "结束后接着读", func() bool { return fake.count() > n+2 })
	mu.Lock()
	idle = subagentSettleMs
	mu.Unlock()
	waitSubagentStopped(t, c, "toolu_1", "记录停下后不再读")
}

// 做完的子代理被 SendMessage 续派：Claude Code 对同一个任务再发一次 task_started（带的是那次 SendMessage 调用，
// 2.1.334 实测）。上次报的结局不再算数，查看页重新算在跑、接着读记录。
func TestResumedSubagentRunsAgain(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 2, false, subagentSettleMs, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_1","task_type":"local_agent"}`)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"a1","status":"completed"}`)
	if _, last := h.subagentView(1, "toolu_1"); last["running"] != false || last["outcome"] != "completed" {
		t.Fatalf("报了结局还在跑：%v", last)
	}

	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_send","task_type":"local_agent"}`)
	if _, last := h.subagentView(1, "toolu_1"); last["running"] != true || last["outcome"] != nil {
		t.Fatalf("续派以后该重新算在跑、没有结局：%v", last)
	}
	n := fake.count()
	waitFor(t, "续派以后接着读记录", func() bool { return fake.count() > n+2 })

	// 续派的这一次做完，照样报结局
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"a1","status":"failed"}`)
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
	// 进程没了：没有结局的子代理也不算在跑了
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
	// 在跑时读不了也接着试；读成了 failure 就省掉
	mu.Lock()
	reply = func() (SubagentResult, error) { return SubagentResult{Missing: true}, nil }
	mu.Unlock()
	waitFor(t, "没找到记录", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		_, failed := last["failure"]
		return last["missing"] == true && last["loaded"] == true && !failed
	})
	// 不在跑又没找到：不再读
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
	// 客户端 1 停止看，客户端 2 放开对话：之后都不再收到，也不再读
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": false})
	h.call(2, "conv.close", map[string]any{"conv": "b"})
	a, b := len(h.subagentPushes(1, "toolu_1")), len(h.subagentPushes(2, "toolu_1"))
	h.feed(c, l, `{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]}}`)
	waitSubagentStopped(t, c, "toolu_1", "没人看时不读")
	if len(h.subagentPushes(1, "toolu_1")) != a || len(h.subagentPushes(2, "toolu_1")) != b {
		t.Fatal("停止看以后还在推")
	}
	// 再看时从整份重来，从上次读到的地方接着读；没人看时输出流的事件不收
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
	// /clear 换了新会话：之前的子代理记录在原来的会话目录里，两个都找
	h.feed(c, l, `{"type":"conversation_reset","new_conversation_id":"s2"}`)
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
	// 换了记录文件：从头来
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
	// 有人看着的不收；都有人看着时新的那个也留着
	for _, l := range s.logs {
		l.watchers[1] = &subagentWatcher{}
	}
	if l := s.log("new"); s.logs["new"] != l || len(s.logs) != subagentMaxLogs+1 {
		t.Fatalf("有人看着的被收掉了：%d 个", len(s.logs))
	}
}

// 查看页的状态由核心按先后定：在跑优先，没读到记录时正在读取或读失败，记录文件没有，结局，最后是没做完。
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

// 查看页的模型和思考强度：记录里有回答时用回答实际用的；还没有时用 meta 里、再是 Agent 调用参数里指定的；
// 连 meta 都没读到时整份用调用的参数。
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

// 在子代理里跑的技能（Claude Code 报 Skill 的结果是 forked）：输出流里的 task_started 带着那次 Skill 调用的 id，
// 那一步从这时起标成起了子代理、能点进子代理查看页，读记录时把子代理 id 交给 zeta-helper（它的 meta 里没有调用 id）。
// 事件的字段照 Claude Code 2.x 实际发的。
func TestForkedSkillStepOpensItsSubagent(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 2, false, 0, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	marked := func() bool { return stepOf(c, "toolu_skill").Subagent }
	h.feed(c, l, `{"type":"assistant","message":{"id":"m9","content":[{"type":"tool_use","id":"toolu_skill","name":"Skill","input":{"skill":"code-review"}}]}}`)
	if marked() {
		t.Fatal("技能还没报在子代理里跑，那一步不该标成起了子代理")
	}
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"aa652907e421fbd19","tool_use_id":"toolu_skill","description":"/code-review","subagent_type":"general-purpose","is_backgrounded":false,"spawn_depth":1,"task_type":"local_agent","skip_transcript":true,"ambient":true}`)
	if !marked() {
		t.Fatal("task_started 报了以后，那一步该标成起了子代理")
	}
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_skill", "watch": true})
	waitFor(t, "读到记录", func() bool { return fake.count() > 0 })
	if got := fake.call(0).AgentID; got != "aa652907e421fbd19" {
		t.Fatalf("交给 zeta-helper 的子代理 id：%q", got)
	}
}

// 用户直接输入、在子代理里跑的斜杠命令（/code-review）：Claude Code 2.1.333 不发 Skill 调用，task_started 不带 tool_use_id，
// 子代理的消息挂在「forked-command-<命令名>」下，结果是一段 local_command 输出。核心补出技能那一步，标成起了子代理、点得进查看页，
// 结局到了收尾。事件的字段照 2.1.333 在手机真机实测取到的。
func TestForkedCommandGetsAStepThatOpensItsSubagent(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 1, false, 0, promptEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	id := transcript.ForkedCommandID("ae97b81ce0b0e991b")
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"ae97b81ce0b0e991b","description":"/code-review","task_type":"local_agent"}`)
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
	// 子代理的消息挂在 forked-command-<命令名> 下：也推给看着补出来那一步的客户端
	h.feed(c, l,
		`{"type":"assistant","parent_tool_use_id":"forked-command-code-review","message":{"id":"s1","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]}}`,
		`{"type":"user","parent_tool_use_id":"forked-command-code-review","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"内容"}]}}`)
	if items, _ := h.subagentView(1, id); !reflect.DeepEqual(kinds(items), []string{"work Read/success"}) {
		t.Fatalf("输出流补上的：%v", kinds(items))
	}
	if _, last := h.subagentView(1, id); last["state"] != sessionproto.SubagentRunning {
		t.Fatalf("还在跑时查看页的状态：%v", last["state"])
	}
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"ae97b81ce0b0e991b","status":"completed"}`)
	if s := stepOf(c, id); s.Status != transcript.ToolSuccess || !s.Subagent {
		t.Fatalf("结局到了那一步该做完：%+v", s)
	}
	// 和载入历史后看到的一样（TestSubagentOutcomeFromHistoryStep）
	waitFor(t, "查看页显示已完成", func() bool {
		_, last := h.subagentView(1, id)
		return last["state"] == sessionproto.SubagentCompleted
	})
}

// stepOf 是主列表里 id 那一步（没有时是零值）。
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

// 用户停下的命令不补结果：那一步留着，这一轮结束时和别的调用一样标成已中断，不显示成失败。
func TestStoppedForkedCommandIsNotMarkedFailed(t *testing.T) {
	h, c, l := subagentHarness(t, &fakeSubagent{})
	id := transcript.ForkedCommandID("a2")
	h.feed(c, l,
		`{"type":"system","subtype":"task_started","task_id":"a2","description":"/code-review","task_type":"local_agent"}`,
		`{"type":"system","subtype":"task_notification","task_id":"a2","status":"stopped"}`)
	if s := stepOf(c, id); s.Status != transcript.ToolRunning {
		t.Fatalf("停下以后还没到一轮结束，那一步该留着：%+v", s)
	}
}

// 不是斜杠命令的子代理（没有调用、说明也不以 / 开头）不补步骤。
func TestTaskStartedWithoutCallOrCommandAddsNoStep(t *testing.T) {
	h, c, l := subagentHarness(t, &fakeSubagent{})
	count := func() any { v, _ := c.Call(func() (any, error) { return len(c.r.Items), nil }); return v }
	before := count()
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"a1","description":"compact","task_type":"local_agent"}`)
	if after := count(); after != before {
		t.Fatalf("不该补出条目：之前 %v 条，之后 %v 条", before, after)
	}
}

// 载入历史后没有 task_started：技能那一步照结果里带的子代理 id 标上，读记录时也用它。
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

// 载入历史后没有输出流的结局，在子代理里跑的技能的 meta.json 里也没有 finished（Claude Code 只给 Agent 一类工具起的子代理写）：
// 技能那一步有了结果，子代理就是答完了（结果出错时是失败了）。Agent 一类的那一步有结果不算：放后台的一派出去就有结果。
func TestSubagentOutcomeFromHistoryStep(t *testing.T) {
	for _, tc := range []struct {
		name, tool string
		result     *HistoryEvent
		want       string
	}{
		{"技能答完", "Skill", ptrEvent(histToolResult("toolu_x", "", false, "a1")), sessionproto.SubagentCompleted},
		{"技能出错", "Skill", ptrEvent(histToolResult("toolu_x", "", true, "a1")), sessionproto.SubagentFailed},
		{"技能没等到结果就中断了", "Skill", nil, sessionproto.SubagentUnfinished},
		{"Agent 派到后台", "Agent", ptrEvent(histToolResult("toolu_x", "", false, "a1")), sessionproto.SubagentUnfinished},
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

// 已读到旧 meta.finished=true 并停下轮询的子代理被 SendMessage 续派（收到新的 task_started）：
// 即使磁盘旧 meta 仍带着 finished=true 且之前没在 ended 里，也要切回运行态并重启增量读取，直到新的 task_notification 到达。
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

	h.feed(c, l, `{"type":"system","subtype":"task_started","tool_use_id":"toolu_a","task_id":"a1","task_type":"local_agent"}`)
	waitFor(t, "续派后切回在跑并读到新日志", func() bool {
		_, last := h.subagentView(1, "toolu_a")
		return last["running"] == true && last["state"] == sessionproto.SubagentRunning && fake.count() > readsBefore
	})

	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"a1","status":"completed"}`)
	waitFor(t, "新结局到达后回到已完成", func() bool {
		_, last := h.subagentView(1, "toolu_a")
		return last["running"] == false && last["state"] == sessionproto.SubagentCompleted
	})
}

// 失败通知的 summary 通过 conv.subagent 的 error 字段下发，续派唤醒或成功完成后清空。
func TestSubagentTaskNotificationErrorPropagationAndRecovery(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 2, false, subagentSettleMs, promptEvent, toolUseEvent)
		res.Meta = SubagentMeta{}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_1","task_type":"local_agent"}`)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "在跑", func() bool {
		_, last := h.subagentView(1, "toolu_1")
		return last["running"] == true && last["loaded"] == true
	})

	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"a1","status":"failed","summary":"API 请求限流"}`)
	_, last := h.subagentView(1, "toolu_1")
	if last["state"] != sessionproto.SubagentFailed || last["error"] != "API 请求限流" {
		t.Fatalf("失败时应透传 error：state=%v error=%v", last["state"], last["error"])
	}

	// 续派重新启动后，旧 error 立即清空
	h.feed(c, l, `{"type":"system","subtype":"task_started","task_id":"a1","tool_use_id":"toolu_send","task_type":"local_agent"}`)
	_, last = h.subagentView(1, "toolu_1")
	if _, hasErr := last["error"]; last["state"] != sessionproto.SubagentRunning || hasErr {
		t.Fatalf("续派恢复后应清空 error：state=%v error=%v", last["state"], last["error"])
	}

	// 完成后保持无 error
	h.feed(c, l, `{"type":"system","subtype":"task_notification","task_id":"a1","status":"completed","summary":"已完成"}`)
	_, last = h.subagentView(1, "toolu_1")
	if _, hasErr := last["error"]; last["state"] != sessionproto.SubagentCompleted || hasErr {
		t.Fatalf("完成后不应带 error：state=%v error=%v", last["state"], last["error"])
	}
}
