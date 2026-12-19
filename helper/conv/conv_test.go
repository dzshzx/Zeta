package conv

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type fakeLink struct {
	mu       sync.Mutex
	sent     [][]byte
	stopped  bool
	left     bool
	key      string
	seq      uint64
	sendErr  error
	deferAck bool
	ackErr   string
	events   chan host.Event
	done     chan struct{}
	once     sync.Once
}

func newFakeLink(key string) *fakeLink {
	return &fakeLink{
		key:    key,
		events: make(chan host.Event),
		done:   make(chan struct{}),
	}
}

func (l *fakeLink) Events() <-chan host.Event { return l.events }

func (l *fakeLink) emit(ev host.Event) {
	select {
	case l.events <- ev:
	case <-l.done:
	}
}

func (l *fakeLink) Send(line []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sendErr != nil {
		return l.sendErr
	}
	if l.stopped || l.left {
		return host.ErrLinkClosed
	}
	l.sent = append(l.sent, line)
	return nil
}

func (l *fakeLink) SendTracked(line []byte) (uint64, error) {
	l.mu.Lock()
	if l.sendErr != nil {
		err := l.sendErr
		l.mu.Unlock()
		return 0, err
	}
	if l.stopped || l.left {
		l.mu.Unlock()
		return 0, host.ErrLinkClosed
	}
	l.seq++
	seq := l.seq
	deferAck := l.deferAck
	ackErr := l.ackErr
	l.sent = append(l.sent, line)
	l.mu.Unlock()
	if !deferAck {
		go l.emit(host.InputAck{Seq: seq, Err: ackErr})
	}
	return seq, nil
}

func (l *fakeLink) Stop() <-chan struct{} {
	l.mu.Lock()
	l.stopped = true
	l.mu.Unlock()
	l.once.Do(func() { close(l.done) })
	ch := make(chan struct{})
	close(ch)
	return ch
}

func (l *fakeLink) Leave() {
	l.mu.Lock()
	l.left = true
	l.mu.Unlock()
	l.once.Do(func() { close(l.done) })
}

func (l *fakeLink) Key() string { return l.key }

func (l *fakeLink) lines(kind string) []map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, b := range l.sent {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		t, _ := m["type"].(string)
		if req, ok := m["request"].(map[string]any); ok {
			t += "/" + fmt.Sprint(req["subtype"])
		}
		if t == kind {
			out = append(out, m)
		}
	}
	return out
}

type fakeClient struct {
	msgs   []map[string]any
	state  map[string]any
	items  []any
	byConv map[string][]any
	turns  []map[string]any
	other  []map[string]any
}

type harness struct {
	t           *testing.T
	m           *Manager
	mu          sync.Mutex
	clients     map[int]*fakeClient
	links       []*fakeLink
	starts      []host.StartOptions
	history     HistoryResult
	historyReqs []HistoryRequest
	historyHold chan struct{}
	attaches    []string
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, clients: map[int]*fakeClient{}}
	deps := Deps{
		PublishDelay: 2 * time.Millisecond,
		Host: HostRuntime{
			Attach: func(key string, from int) (Link, error) {
				h.mu.Lock()
				defer h.mu.Unlock()
				l := newFakeLink(key)
				h.links = append(h.links, l)
				h.attaches = append(h.attaches, key+"@"+strconv.Itoa(from))
				return l, nil
			},
			Start: func(o host.StartOptions) (Link, error) {
				h.mu.Lock()
				defer h.mu.Unlock()
				l := newFakeLink(o.Key)
				h.links = append(h.links, l)
				h.starts = append(h.starts, o)
				return l, nil
			},
		},
		Store: SessionStore{
			History: func(req HistoryRequest) (HistoryResult, error) {
				h.mu.Lock()
				hold := h.historyHold
				h.mu.Unlock()
				if hold != nil {
					<-hold
				}
				h.mu.Lock()
				defer h.mu.Unlock()
				h.historyReqs = append(h.historyReqs, req)
				return h.history, nil
			},
		},
	}
	h.m = NewManager(deps, func(client int, msg any) {
		b, err := json.Marshal(msg)
		if err != nil {
			t.Errorf("推送编不成 JSON：%v", err)
			return
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		h.mu.Lock()
		defer h.mu.Unlock()
		h.client(client).receive(t, m)
	})
	t.Cleanup(func() {
		h.m.stopSweeper()
		h.m.mu.Lock()
		all := make([]*Conversation, 0, len(h.m.all))
		for c := range h.m.all {
			all = append(all, c)
		}
		h.m.mu.Unlock()
		for _, c := range all {
			c.close()
			c.bg.Wait()
		}
	})
	return h
}

func (h *harness) client(id int) *fakeClient {
	c := h.clients[id]
	if c == nil {
		c = &fakeClient{}
		h.clients[id] = c
	}
	return c
}

func (c *fakeClient) receive(t *testing.T, m map[string]any) {
	c.msgs = append(c.msgs, m)
	switch m["type"] {
	case "conv.state":
		if m["full"] == true || c.state == nil {
			c.state = map[string]any{}
		}
		for k, v := range m {
			c.state[k] = v
		}
	case "conv.items":
		if c.byConv == nil {
			c.byConv = map[string][]any{}
		}
		convName, _ := m["conv"].(string)
		curItems, ok := c.byConv[convName]
		if !ok || convName == "" {
			curItems = c.items
		}
		saveItems := func(next []any) {
			if convName != "" {
				c.byConv[convName] = next
			}
			c.items = next
		}
		items, _ := m["items"].([]any)
		if m["full"] == true {
			saveItems(items)
			return
		}
		if a, ok := m["append"].(map[string]any); ok {
			it := curItems[int(m["at"].(float64))].(map[string]any)
			if id, _ := a["step_id"].(string); id != "" {
				for _, s := range it["steps"].([]any) {
					if s.(map[string]any)["id"] == id {
						it = s.(map[string]any)
						break
					}
				}
			}
			text, _ := it["text"].(string)
			it["text"] = text + a["text"].(string)
			return
		}
		if sp, ok := m["step_patch"].(map[string]any); ok {
			at := int(m["at"].(float64))
			item := curItems[at].(map[string]any)
			steps := append([]any{}, item["steps"].([]any)...)
			if updates, ok := sp["updates"].([]any); ok {
				for _, u := range updates {
					um := u.(map[string]any)
					steps[int(um["index"].(float64))] = um["step"]
				}
			}
			if appended, ok := sp["append"].([]any); ok {
				steps = append(steps, appended...)
			}
			item["steps"] = steps
			return
		}
		at, remove := int(m["at"].(float64)), int(m["remove"].(float64))
		if at+remove > len(curItems) {
			t.Errorf("增量越界：at %d remove %d，手里 %d 项", at, remove, len(curItems))
			return
		}
		saveItems(append(append(append([]any{}, curItems[:at]...), items...), curItems[at+remove:]...))
	case "conv.turn":
		c.turns = append(c.turns, m)
	default:
		c.other = append(c.other, m)
	}
}

func (h *harness) call(client int, method string, params map[string]any) any {
	h.t.Helper()
	params["method"] = method
	b, _ := json.Marshal(params)
	v, err := h.m.Request(client, method, b)
	if err != nil {
		h.t.Fatalf("%s：%v", method, err)
	}
	return v
}

func (h *harness) conv(client int, name string) *Conversation { return h.m.find(client, name) }

func (h *harness) link(i int) *fakeLink {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i >= len(h.links) {
		h.t.Fatalf("只起过 %d 个进程", len(h.links))
	}
	return h.links[i]
}

func (h *harness) feed(c *Conversation, l *fakeLink, lines ...string) {
	h.t.Helper()
	for _, line := range lines {
		l.emit(host.Line{Data: []byte(line)})
	}
	h.settle(c)
}

func (h *harness) settle(c *Conversation) {
	h.t.Helper()
	wants, gots := map[int][]byte{}, map[int][]any{}
	convNames := map[int]string{}
	h.m.mu.Lock()
	for id, names := range h.m.byName {
		for name, mc := range names {
			if mc == c {
				convNames[id] = name
				break
			}
		}
	}
	h.m.mu.Unlock()
	_, _ = c.Call(func() (any, error) {
		c.flush()
		for id := range c.holders {
			wants[id], _ = json.Marshal(itemsFor(c.options[id], c.r.Items))
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		for id, cl := range h.clients {
			if name := convNames[id]; name != "" {
				if items, ok := cl.byConv[name]; ok {
					gots[id] = items
					continue
				}
			}
			gots[id] = cl.items
		}
		return nil, nil
	})
	for id, got := range gots {
		b, ok := wants[id]
		if !ok {
			continue
		}
		var want []any
		_ = json.Unmarshal(b, &want)
		if want == nil {
			want = []any{}
		}
		if got == nil {
			got = []any{}
		}
		if !reflect.DeepEqual(got, want) {
			h.t.Fatalf("客户端 %d 拼出来的条目和核心里的不一样\n客户端：%v\n核心：%v", id, got, want)
		}
	}
}

func (h *harness) state(client int, key string) any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.client(client).state[key]
}

func (h *harness) texts(client int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, it := range h.client(client).items {
		m := it.(map[string]any)
		out = append(out, fmt.Sprintf("%v:%v", m["kind"], m["text"]))
	}
	return out
}

func initLine(session string, caps ...string) string {
	b, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init", "session_id": session, "model": "claude-fake",
		"permissionMode": "default", "capabilities": caps})
	return string(b)
}

func answerLines(msg, text string) []string {
	return []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"` + msg + `"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + text[:1] + `"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + text[1:] + `"}}}`,
		`{"type":"assistant","message":{"id":"` + msg + `","content":[{"type":"text","text":"` + text + `"}]}}`,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
	}
}

const resultOK = `{"type":"result","subtype":"success","is_error":false,"result":"ok"}`

func lifecycle(uuid, state string) string {
	return `{"type":"command_lifecycle","command_uuid":"` + uuid + `","state":"` + state + `"}`
}

func TestOneTurn(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/work", "options": map[string]any{"system_prompt": "hint"}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "  你好  "})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	if args := strings.Join(h.starts[0].Args, " "); strings.Contains(args, "--resume") || !strings.Contains(args, "--append-system-prompt "+imagesHint+" hint") {
		t.Fatalf("新对话的参数不对：%s", args)
	}
	users := l.lines("user")
	if len(users) != 1 || h.state(1, "busy") != true || h.state(1, "preview") != "你好" {
		t.Fatalf("发出去的：%v，busy %v，标题 %v", users, h.state(1, "busy"), h.state(1, "preview"))
	}
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:你好"}) {
		t.Fatalf("条目：%v", got)
	}
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "回答")...)
	h.feed(c, l, resultOK)
	if h.state(1, "session") != "s1" || h.state(1, "busy") != false {
		t.Fatalf("会话 %v，busy %v", h.state(1, "session"), h.state(1, "busy"))
	}
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:你好", "answer:回答"}) {
		t.Fatalf("条目：%v", got)
	}
	turns := h.client(1).turns
	if len(turns) != 2 || turns[0]["phase"] != "started" || turns[1]["outcome"] != "done" {
		t.Fatalf("一轮的起止：%v", turns)
	}
}

func TestQueueInterruptAndRecall(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	h.settle(c)
	queued, _ := h.state(1, "queued").([]any)
	if len(queued) != 2 {
		t.Fatalf("排队的：%v", queued)
	}
	second := queued[0].(map[string]any)["uuid"].(string)
	third := queued[1].(map[string]any)["uuid"].(string)
	h.feed(c, l, lifecycle(second, "started"))
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:一", "user:二"}) {
		t.Fatalf("条目：%v", got)
	}
	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	if n := len(l.lines("control_request/cancel_async_message")); n != 1 {
		t.Fatalf("撤回请求 %d 个", n)
	}
	h.feed(c, l, lifecycle(third, "cancelled"), resultOK)
	recalled, _ := h.state(1, "recalled").(map[string]any)
	if recalled["text"] != "三" || h.state(1, "busy") != false {
		t.Fatalf("撤回的 %v，busy %v", recalled, h.state(1, "busy"))
	}
	if got := h.texts(1); got[len(got)-1] != "notice:已停止" {
		t.Fatalf("条目：%v", got)
	}
	if v := h.call(1, "conv.take_recalled", map[string]any{"conv": "a"}); v.(*messageView).Text != "三" {
		t.Fatalf("取走的：%v", v)
	}
	h.settle(c)
	if h.state(1, "recalled") != nil {
		t.Fatalf("取走后还在：%v", h.state(1, "recalled"))
	}
}

func TestBusySendModesUnified(t *testing.T) {
	t.Run("steer_interrupts_and_resends_with_fresh_wire_uuid", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "插话"})
		queued, _ := h.state(1, "queued").([]any)
		if len(queued) != 1 {
			t.Fatalf("queued=%v", queued)
		}
		q0 := queued[0].(map[string]any)
		if q0["wait_mode"] != "after_step" || q0["can_cancel"] != true {
			t.Fatalf("Claude after_step 元数据不对：%v", q0)
		}
		origUsers := l.lines("user")
		if len(origUsers) != 2 {
			t.Fatalf("after_step 应写入进程 stdin，实际 user 数=%d", len(origUsers))
		}
		origWireUUID := origUsers[1]["uuid"].(string)

		h.call(1, "conv.steer", map[string]any{"conv": "a"})
		if h.state(1, "steering") != true {
			t.Fatal("steer 后应标记 steering=true")
		}
		reqs := l.lines("control_request/interrupt")
		if len(reqs) != 1 {
			t.Fatalf("interrupt 请求数=%d", len(reqs))
		}
		body := reqs[0]["request"].(map[string]any)
		if body["send_now"] != nil || body["cancel_queued"] != true {
			t.Fatalf("不再发 send_now，应发 cancel_queued=true：%v", reqs[0])
		}
		h.feed(c, l, lifecycle(origWireUUID, "cancelled"), resultOK)

		got := h.texts(1)
		if !slices.Contains(got, "notice:已打断，先处理插话") {
			t.Fatalf("打断后应提示已打断先处理插话：%v", got)
		}
		if !slices.Contains(got, "user:插话") {
			t.Fatalf("result 后应自动用新轮发出插话：%v", got)
		}
		afterUsers := l.lines("user")
		if len(afterUsers) != 3 {
			t.Fatalf("result 后应重新写入 stdin，实际 user 数=%d", len(afterUsers))
		}
		if afterUsers[2]["uuid"].(string) == origWireUUID {
			t.Fatalf("重发必须使用全新 wire UUID 避免 Claude 去重：%s", origWireUUID)
		}
		h.feed(c, l, resultOK)
		if h.state(1, "busy") != false {
			t.Fatal("新一轮结束后应回到空闲")
		}
	})

	t.Run("busy_mode_interrupt", func(t *testing.T) {
		params := map[string]any{"conv": "a", "text": "直接打断", "busy_mode": "interrupt"}
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"))

		h.call(1, "conv.send", params)
		if n := len(l.lines("user")); n != 1 {
			t.Fatalf("interrupt 模式在旧轮结束前不应提前写入 stdin，实际 %d", n)
		}
		reqs := l.lines("control_request/interrupt")
		if len(reqs) != 1 || reqs[0]["request"].(map[string]any)["cancel_queued"] != true {
			t.Fatalf("应发 1 次 cancel_queued=true 的 interrupt：%v", reqs)
		}
		h.feed(c, l, resultOK)
		if n := len(l.lines("user")); n != 2 {
			t.Fatalf("旧轮 result 后应自动写入新消息开启新一轮，实际 %d", n)
		}
	})

	t.Run("busy_mode_after_turn_holds_and_cancels_locally", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1", "step_inject_non_cancellable_v1"))

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "等整轮完", "busy_mode": "after_turn"})
		if n := len(l.lines("user")); n != 1 {
			t.Fatalf("after_turn 在整轮结束前不应写入进程 stdin，实际 %d", n)
		}
		queued := h.state(1, "queued").([]any)
		q0 := queued[0].(map[string]any)
		if q0["wait_mode"] != "after_turn" || q0["can_cancel"] != true {
			t.Fatalf("after_turn 元数据不对：%v", q0)
		}
		h.call(1, "conv.cancel", map[string]any{"conv": "a", "uuid": q0["uuid"], "recall": true})
		if len(l.lines("control_request/cancel_async_message")) != 0 {
			t.Fatal("本地暂扣消息撤回不应发 cancel_async_message")
		}
		if v := h.call(1, "conv.take_recalled", map[string]any{"conv": "a"}); v.(*messageView).Text != "等整轮完" {
			t.Fatalf("撤回内容不对：%v", v)
		}

		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "整轮后发", "busy_mode": "after_turn"})
		if n := len(l.lines("user")); n != 1 {
			t.Fatalf("未收 result 前不应发出，实际 %d", n)
		}
		h.feed(c, l, resultOK)
		if n := len(l.lines("user")); n != 2 {
			t.Fatalf("收到 result 后应自动发出，实际 %d", n)
		}
		if !slices.Contains(h.texts(1), "user:整轮后发") {
			t.Fatalf("新轮气泡未入流：%v", h.texts(1))
		}
	})
}

func TestPermissionPrompt(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "跑个命令"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"),
		`{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"},"tool_use_id":"t1"}}`,
		`{"type":"control_request","request_id":"r2","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"pwd"},"tool_use_id":"t2"}}`)
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 2 {
		t.Fatalf("等回应的：%v", prompts)
	}
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "r1", "reply": map[string]any{"kind": "allow"}})
	resp := l.lines("control_response")
	if len(resp) != 1 || !strings.Contains(fmt.Sprint(resp[0]), "updatedInput:map[command:ls]") {
		t.Fatalf("应答：%v", resp)
	}
	h.feed(c, l, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"/"}]}}`)
	if prompts, _ := h.state(1, "prompts").([]any); len(prompts) != 0 {
		t.Fatalf("答过的还在：%v", prompts)
	}
}

func TestProcessExitWhileBusy(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	l.emit(host.Exit{Code: 137})
	h.settle(c)
	turns := h.client(1).turns
	if last := turns[len(turns)-1]; last["outcome"] != "interrupted" || h.state(1, "process") != false {
		t.Fatalf("一轮的结局：%v，process %v", last, h.state(1, "process"))
	}
	if got := h.texts(1); got[len(got)-1] != "notice:Claude Code 进程已被终止" {
		t.Fatalf("条目：%v", got)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	if args := strings.Join(h.starts[1].Args, " "); !strings.Contains(args, "--resume s1") {
		t.Fatalf("接着会话的参数：%s", args)
	}
}

func TestHistoryAndSharing(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		Skipped: 12,
		Anchor:  "u0",
		Model:   "claude-x",
		Effort:  "high",
		Events: []HistoryEvent{
			histUser("u1", "旧问题"),
			histAnswer("m0", "旧回答"),
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:旧问题", "answer:旧回答"}) || h.state(1, "earlier") != float64(12) {
		t.Fatalf("条目 %v，earlier %v", got, h.state(1, "earlier"))
	}
	if h.state(1, "effort") != nil || h.state(1, "reported_model") != "claude-x" {
		t.Fatalf("未显式覆盖时 effort 应为 nil，模型为 claude-x；实际 effort=%v model=%v", h.state(1, "effort"), h.state(1, "reported_model"))
	}
	if u, _ := h.state(1, "usage").(map[string]any); u["applied_effort"] != "high" {
		t.Fatalf("历史默认思考强度应写入 usage.applied_effort=high，实际 %v", u)
	}
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	if h.conv(2, "b") != c {
		t.Fatal("同一个会话开出了两个对话")
	}
	h.call(2, "conv.send", map[string]any{"conv": "b", "text": "新问题"})
	h.settle(c)
	if h.client(1).state["conv"] != "a" || h.client(2).state["conv"] != "b" {
		t.Fatalf("推送里的名字：%v、%v", h.client(1).state["conv"], h.client(2).state["conv"])
	}
	if args := strings.Join(h.starts[0].Args, " "); !strings.Contains(args, "--resume s1") || strings.Contains(args, "--effort") {
		t.Fatalf("历史默认思考强度不应固化为 --effort 参数：%s", args)
	}
	for _, raw := range h.starts[0].OnJoin {
		if strings.Contains(string(raw), "effortLevel") {
			t.Fatalf("历史默认思考强度不应随 OnJoin 固化为显式覆盖：%s", raw)
		}
	}
}

func TestReleaseWhenIdle(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.m.Gone(1)
	start := time.Now()
	releasable := func(at time.Time) bool {
		v, _ := c.Call(func() (any, error) { return c.releasable(at), nil })
		return v == true
	}
	if releasable(start.Add(time.Hour)) {
		t.Fatal("还在回答就收掉了")
	}
	h.feed(c, l, resultOK)
	if releasable(start) || releasable(start.Add(releaseAfter-time.Second)) {
		t.Fatal("没等够就收掉了")
	}
	if !releasable(start.Add(releaseAfter)) || !l.left || l.stopped {
		t.Fatalf("闲满了没断开：left %v stopped %v", l.left, l.stopped)
	}
}

func TestManagerReleaseStopsSweeper(t *testing.T) {
	m := NewManager(Deps{}, func(int, any) {})
	select {
	case <-m.sweepDone:
		t.Fatal("Release 前清扫 goroutine 已提前退出")
	default:
	}

	m.Release()
	select {
	case <-m.sweepDone:
	default:
		t.Fatal("Release 返回后清扫 goroutine 未退出")
	}

	m.Release()
}

func histUser(uuid, text string) HistoryEvent {
	return HistoryEvent{
		Type: "user",
		UUID: uuid,
		Message: &transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: text}}},
		},
	}
}

func histAnswer(id, text string) HistoryEvent {
	return HistoryEvent{
		Type: "assistant",
		Message: &transcript.Message{
			ID:      id,
			Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: text}}},
		},
	}
}

func histToolUse(msgID, id, name, input string) HistoryEvent {
	return HistoryEvent{
		Type: "assistant",
		Message: &transcript.Message{
			ID: msgID,
			Content: transcript.Content{Blocks: []transcript.Block{{
				Type:  "tool_use",
				ID:    id,
				Name:  name,
				Input: json.RawMessage(input),
			}}},
		},
	}
}

func histToolResult(id, content string, isError bool, agentID string) HistoryEvent {
	ev := HistoryEvent{
		Type: "user",
		Message: &transcript.Message{
			Content: transcript.Content{Blocks: []transcript.Block{{
				Type:      "tool_result",
				ToolUseID: id,
				IsError:   isError,
				Content:   transcript.Content{Text: content},
			}}},
		},
	}
	if agentID != "" {
		ev.ToolUseResult = &transcript.ToolUseResult{AgentID: agentID}
	}
	return ev
}

func histHook(event, text string) HistoryEvent {
	return HistoryEvent{Type: "system", Subtype: "hook_context", HookEvent: event, Text: text}
}

func (h *harness) sendWhileLoading(text string) Pending {
	h.t.Helper()
	v, err := h.m.Start(1, "conv.send", mustJSON(h.t, map[string]any{"conv": "a", "text": text}))
	p, ok := v.(Pending)
	if err != nil || !ok || len(h.starts) != 0 {
		close(h.historyHold)
		h.t.Fatalf("读历史时提前发出了新消息：%v, %T", err, v)
	}
	return p
}

func TestSendDuringHistoryPreservesOrderAndRepeatedText(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		h := newHarness(t)
		h.history = HistoryResult{Events: []HistoryEvent{histUser("u1", "继续"), histAnswer("m1", "完成")}}
		h.historyHold = make(chan struct{})
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f"})
		c := h.conv(1, "a")
		waits := []Pending{h.sendWhileLoading("继续"), h.sendWhileLoading("再看一遍")}
		if cancel {
			h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
		}
		close(h.historyHold)
		for _, wait := range waits {
			if _, err := wait(); (err != nil) != cancel {
				t.Fatalf("cancel=%v, err=%v", cancel, err)
			}
		}
		waitLoaded(t, h, c)
		if cancel {
			if len(h.starts) != 0 {
				t.Fatal("取消后仍发出了消息")
			}
			continue
		}
		if got := h.texts(1); !slices.Equal(got, []string{"user:继续", "answer:完成", "user:继续"}) {
			t.Fatalf("误删重复输入或重复加载：%v", got)
		}
		if queue, _ := h.state(1, "queued").([]any); len(queue) != 1 || queue[0].(map[string]any)["text"] != "再看一遍" {
			t.Fatalf("排队次序错误：%v", queue)
		}
	}
}
