package conv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func toolCall(msg, id, name, input, result string, failed bool) []string {
	lines := []string{busOut(bridgeproto.HarnessAgy, bridgeproto.AssistantMessageBody{
		MessageID: msg,
		Blocks: []bridgeproto.ContentBlock{{
			Type:     "tool_use",
			ToolID:   id,
			ToolName: name,
			Input:    json.RawMessage(input),
		}},
	})}
	if result != "" {
		status := bridgeproto.ToolCompleted
		if failed {
			status = bridgeproto.ToolFailed
		}
		lines = append(lines, busOut(bridgeproto.HarnessAgy, bridgeproto.ToolResultBody{
			ToolCallID: id,
			Status:     status,
			IsError:    failed,
			Text:       result,
		}))
	}
	return lines
}

func (h *harness) todos(client int) []string {
	list, _ := h.state(client, "todos").([]any)
	out := []string{}
	for _, x := range list {
		m := x.(map[string]any)
		out = append(out, m["key"].(string)+" "+m["status"].(string)+" "+m["content"].(string)+"/"+m["active_form"].(string))
	}
	return out
}

func (h *harness) todoPushes(client int) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.client(client).msgs {
		if _, ok := m["todos"]; ok && m["type"] == "conv.state" {
			n++
		}
	}
	return n
}

func TestTodosFollowStepTools(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开工"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	if got := h.todos(1); len(got) != 0 {
		t.Fatalf("还没有清单：%v", got)
	}
	h.feed(c, l, toolCall("m1", "t1", "update_steps", `{"steps":[{"title":"写代码","status":"in_progress"},{"title":"跑测试","status":"pending"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 in_progress 写代码/写代码", "step-1 pending 跑测试/跑测试"}) {
		t.Fatalf("新建中的清单：%v", got)
	}
	pushes := h.todoPushes(1)
	h.feed(c, l, answerLines("m5", "做着呢")...)
	if h.todoPushes(1) != pushes {
		t.Fatal("清单没变也推了 todos")
	}
	h.feed(c, l, toolCall("m6", "t6", "update_steps", `{"steps":[{"title":"写完代码","status":"done"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 completed 写完代码/写完代码"}) {
		t.Fatalf("做完一项：%v", got)
	}
	h.feed(c, l, toolCall("m8", "t8", "update_plan", `{"plan":[{"step":"下一件","status":"pending"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 pending 下一件/下一件"}) {
		t.Fatalf("新的一份清单：%v", got)
	}
}

func TestTodosFromSeedAndUpdateSteps(t *testing.T) {
	h := newHarness(t)
	var reducer TodoSeedReducer
	for _, ev := range []HistoryEvent{
		histToolUse("m0", "w0", "update_steps", `{"steps":[{"title":"读需求","status":"done"},{"title":"动手","status":"in_progress"},{"title":" ","status":"pending"}]}`),
		histToolResult("w0", "ok", false, ""),
	} {
		for _, blk := range ev.Message.Content.Blocks {
			switch {
			case ev.Type == "assistant" && blk.Type == "tool_use":
				in := blk.Input
				reducer.AddToolUse(ev.Message.ID, blk.ID, blk.Name, func() json.RawMessage { return in })
			case ev.Type == "user" && blk.Type == "tool_result":
				ct := blk.Content
				reducer.AddToolResult(blk.ToolUseID, blk.IsError, func() transcript.Content { return ct })
			}
		}
	}
	seed := reducer.Steps()
	h.history = HistoryResult{
		Skipped:  40,
		Anchor:   "u1",
		TodoSeed: seed,
		Events:   []HistoryEvent{histUser("u1", "接着做")},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.settle(c)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 completed 读需求/读需求", "step-1 in_progress 动手/动手"}) {
		t.Fatalf("从没载入的历史还原的清单：%v", got)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	l := h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, toolCall("m1", "w1", "update_steps", `{"steps":[{"title":"收尾","status":"pending"}]}`, "ok", false)...)
	if got := h.todos(1); !reflect.DeepEqual(got, []string{"step-0 pending 收尾/收尾"}) {
		t.Fatalf("后一次 update_steps 换掉整份：%v", got)
	}
}

func TestRoundsMatchTheChecks(t *testing.T) {
	r := transcript.New("")
	u1 := r.AddUser("一", nil, nil, "uuid-1")
	u1.ForkAnchor = "step-1"
	work := &transcript.Item{Kind: transcript.KindWork, ID: "w-1"}
	r.Items = append(r.Items, work)
	r.AddNotice("已停止", false)
	u2 := r.AddUser("二", nil, nil, "") // 无 ForkAnchor，且不是最后一轮：不能分叉
	r.AddNotice("已停止", false)
	u3 := r.AddUser("三", nil, nil, "uuid-3")
	failed := r.AddNotice("出错了", true)
	r.AddNotice("已停止", false)
	for _, session := range []string{"s1", ""} {
		c := &Conversation{r: r, session: session, harness: sessionproto.HarnessAgy}
		c.markRounds()
		want := map[*transcript.Item]transcript.Round{
			u1: {Forkable: session != "", Last: work.ID},
			u2: {Forkable: false, Last: ""},
			u3: {Forkable: session != "", Last: failed.ID},
		}
		for it, w := range want {
			got := transcript.Round{Forkable: it.Forkable, Last: it.RoundLast}
			if got != w {
				t.Errorf("会话号 %q，%s：%+v，要 %+v", session, it.Text, got, w)
			}
			_, _, ok := branchEnd(r.Items, it.ID, true)
			if it.Forkable != (ok && session != "") {
				t.Errorf("会话号 %q，%s：forkable %v，branchEnd %v", session, it.Text, it.Forkable, ok)
			}
		}
	}
	c := &Conversation{r: r, session: "s1", harness: sessionproto.HarnessAgy}
	c.markRounds()
	rev := u1.Rev()
	c.markRounds()
	if u1.Rev() != rev {
		t.Fatal("没变也改了 rev")
	}
}

func TestRoundsArePushed(t *testing.T) {
	h, c, l := twoTurns(t)
	first, second := h.item(1, "user", "一"), h.item(1, "user", "二")
	answer1, answer2 := h.item(1, "answer", "回答一"), h.item(1, "answer", "回答二")
	if first["round_last"] != answer1["id"] ||
		second["round_last"] != answer2["id"] || second["forkable"] != true {
		t.Fatalf("各轮：%v %v", first, second)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	h.settle(c)
	if third := h.item(1, "user", "三"); third["round_last"] != nil {
		t.Fatalf("刚发出的一轮：%v", third)
	}
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m3", "回答三")...)
	if third := h.item(1, "user", "三"); third["round_last"] != h.item(1, "answer", "回答三")["id"] {
		t.Fatalf("答出来以后：%v", third)
	}
}

const pngData = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func sentUser(t *testing.T, l *fakeLink) []map[string]any {
	t.Helper()
	users := l.lines("user")
	if len(users) == 0 {
		t.Fatal("没发用户消息")
	}
	var blocks []map[string]any
	b, _ := json.Marshal(users[len(users)-1]["blocks"])
	_ = json.Unmarshal(b, &blocks)
	return blocks
}

func TestOccupantIsWatchedAndReleases(t *testing.T) {
	rounds := make(chan chan time.Time, 16)
	old := occupantAfter
	occupantAfter = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		rounds <- ch
		return ch
	}
	t.Cleanup(func() { occupantAfter = old })
	nextRound := func() chan time.Time {
		t.Helper()
		select {
		case ch := <-rounds:
			return ch
		case <-time.After(5 * time.Second):
			t.Fatal("等不到盯着的那份开始下一轮")
			return nil
		}
	}
	h := newHarness(t)
	var mu sync.Mutex
	status, waiting := "waiting", "Bash"
	held := true
	calls := 0
	h.m.deps.Coord.Occupant = func(session string) sessionproto.Occupancy {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if !held || session != "s1" {
			return sessionproto.Occupancy{HandsOver: true}
		}
		s, w := status, waiting
		return sessionproto.Occupancy{Status: &s, WaitingFor: &w, HandsOver: s != "busy"}
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return calls }
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s1", "cwd": "/w"})
	occupant := func(client int) map[string]any { m, _ := h.state(client, "occupant").(map[string]any); return m }
	waitFor(t, "打开时就带着占用", func() bool {
		o := occupant(1)
		return h.state(1, "blocked") == true && o["status"] == "waiting" && o["waiting_for"] == "Bash" && o["hands_over"] == true
	})
	mu.Lock()
	status = "busy"
	mu.Unlock()
	round := nextRound()
	before := count()
	for i := 1; i <= 3; i++ {
		round <- time.Time{}
		round = nextRound()
		if got := count() - before; got != i {
			t.Fatalf("放行 %d 轮查了 %d 次", i, got)
		}
	}
	if n := len(rounds); n != 0 {
		t.Fatalf("还有 %d 份在等：盯了不止一份", n)
	}
	waitFor(t, "那边忙起来了", func() bool { o := occupant(2); return o["status"] == "busy" && o["hands_over"] == false })
	mu.Lock()
	held = false
	mu.Unlock()
	round <- time.Time{}
	waitFor(t, "那边退出后自动解开", func() bool {
		return h.state(1, "blocked") == false && h.state(1, "occupant") == nil && h.state(2, "blocked") == false
	})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	after := count()
	c := h.conv(1, "a")
	c.close()
	c.bg.Wait()
	if n := len(rounds); n != 0 || count() != after {
		t.Fatalf("解开以后还有 %d 份在盯，查了 %d → %d 次", n, after, count())
	}
}

func TestOccupantAfterHeldElsewhere(t *testing.T) {
	old := occupantPoll
	occupantPoll = 10 * time.Millisecond
	t.Cleanup(func() { occupantPoll = old })
	h := newHarness(t)
	var held atomic.Bool
	idle := "idle"
	h.m.deps.Coord.Occupant = func(session string) sessionproto.Occupancy {
		if held.Load() && session == "s1" {
			return sessionproto.Occupancy{Status: &idle, HandsOver: true}
		}
		return sessionproto.Occupancy{HandsOver: true}
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	held.Store(true)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	l.emit(host.Exit{Reason: host.ReasonHeldElsewhere})
	waitFor(t, "锁上并带着占用", func() bool {
		o, _ := h.state(1, "occupant").(map[string]any)
		return h.state(1, "blocked") == true && o["status"] == "idle"
	})
	held.Store(false)
	waitFor(t, "那边退出后解开", func() bool { return h.state(1, "blocked") == false })
	h.settle(c)
}

func TestCommandsAreRememberedPerCwd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core", "commands.json")
	h := newHarness(t)
	h.m.deps.Store.Commands = NewCommandStore(path)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	if h.state(1, "commands") != nil {
		t.Fatalf("还没拿到过就有命令：%v", h.state(1, "commands"))
	}
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	_, id := waitRequest(t, l, "initialize", 1)
	h.respond(c, l, id, `{"commands":[{"name":"review","description":"审查"},{"name":"__internal"},{"name":""},{"description":"没名字"},{"name":"compact"}]}`, "")
	if got := commandNames(h, 1); !reflect.DeepEqual(got, []string{"review", "compact"}) {
		t.Fatalf("内部命令、没有名字的没滤掉：%v", got)
	}

	h2 := newHarness(t)
	h2.m.deps.Store.Commands = NewCommandStore(path)
	h2.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h2.call(2, "conv.open", map[string]any{"conv": "b", "cwd": "/elsewhere"})
	waitFor(t, "记着的命令", func() bool {
		return reflect.DeepEqual(commandNames(h2, 1), []string{"review", "compact"}) && reflect.DeepEqual(commandNames(h2, 2), []string{"review", "compact"})
	})
	if len(h2.links) != 0 {
		t.Fatal("给命令还起了进程")
	}
	store := NewCommandStore(path)
	store.RememberFor(sessionproto.HarnessAgy, "/other", json.RawMessage(`[{"name":"other"}]`))
	if got := string(store.rankFor(sessionproto.HarnessAgy, store.recallRawFor(sessionproto.HarnessAgy, "/w"))); !strings.Contains(got, "review") {
		t.Fatalf("/w 的命令：%s", got)
	}
	if got := string(store.rankFor(sessionproto.HarnessAgy, store.recallRawFor(sessionproto.HarnessAgy, "/new"))); !strings.Contains(got, "other") {
		t.Fatalf("没记过的目录用最近的：%s", got)
	}
	if err := os.WriteFile(path, []byte("{坏"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := NewCommandStore(path)
	if got := bad.rankFor(sessionproto.HarnessAgy, bad.recallRawFor(sessionproto.HarnessAgy, "/w")); got != nil {
		t.Fatalf("坏文件读出了：%s", got)
	}
}

func commandNames(h *harness, client int) []string {
	var out []string
	list, _ := h.state(client, "commands").([]any)
	for _, x := range list {
		out = append(out, x.(map[string]any)["name"].(string))
	}
	return out
}

func (h *harness) taskOutputs(client int, task string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, m := range h.client(client).other {
		if m["type"] == "conv.task_output" && m["task"] == task {
			out = append(out, m["text"].(string))
		}
	}
	return out
}

func tickTaskOutput(c *Conversation, task string) bool {
	v, _ := c.Call(func() (any, error) {
		w := c.taskOutputs[task]
		if w == nil || w.timer == nil {
			return false, nil
		}
		w.timer.Stop()
		w.timer = nil
		c.readTaskOutput(task, w)
		return true, nil
	})
	return v == true
}

func TestTaskOutputIsPushedWhileWatched(t *testing.T) {
	old := taskOutputPoll
	taskOutputPoll = time.Hour
	t.Cleanup(func() { taskOutputPoll = old })
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "后台跑个命令"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskStartedBody{
		TaskID:      "b1",
		TaskType:    bridgeproto.TaskTypeLocalBash,
		Description: "构建",
	}))
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.BackgroundTasksChangedBody{
		Tasks: []bridgeproto.BackgroundTaskSummary{{
			TaskID:      "b1",
			TaskType:    bridgeproto.TaskTypeLocalBash,
			Description: "构建",
		}},
	}))

	if v := h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "b1", "watch": true}); v != nil {
		t.Fatalf("带 watch 的应答：%v", v)
	}
	answer := func(n int, text string) {
		t.Helper()
		_, id := waitRequest(t, l, "get_task_output", n)
		b, _ := json.Marshal(bridgeproto.TaskOutputResult{Output: text, TotalBytes: int64(len(text)), Truncated: false})
		h.respond(c, l, id, string(b), "")
	}
	next := func() {
		t.Helper()
		if !tickTaskOutput(c, "b1") {
			t.Fatal("在跑的任务没排下一次读")
		}
	}
	answer(1, "第一行\n")
	next()
	answer(2, "第一行\n")
	next()
	answer(3, "第一行\n第二行\n")
	if got := h.taskOutputs(1, "b1"); !reflect.DeepEqual(got, []string{"第一行\n", "第一行\n第二行\n"}) {
		t.Fatalf("推来的输出：%q", got)
	}
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TaskCompletedBody{
		TaskID:  "b1",
		Status:  "completed",
		Summary: "退出码 0",
	}))
	next()
	answer(4, "第一行\n第二行\n完成\n")
	if tickTaskOutput(c, "b1") {
		t.Fatal("结束后还排着下一次")
	}
	if n := len(l.lines("control_request/get_task_output")); n != 4 {
		t.Fatalf("结束后还在问：%d 次", n)
	}
	if got := h.taskOutputs(1, "b1"); len(got) != 3 || got[2] != "第一行\n第二行\n完成\n" {
		t.Fatalf("推来的输出：%q", got)
	}
	h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "b1", "watch": true})
	h.settle(c)
	if got := h.taskOutputs(1, "b1"); len(got) != 4 {
		t.Fatalf("再看时：%q", got)
	}
	h.call(1, "conv.task_output", map[string]any{"conv": "a", "task": "b1", "watch": false})
	if v, _ := c.Call(func() (any, error) { return len(c.taskOutputs), nil }); v != 0 {
		t.Fatalf("不看了还记着：%v", v)
	}
	got := make(chan any, 1)
	go func() {
		v, err := h.m.Request(1, "conv.task_output", []byte(`{"conv":"a","task":"b1"}`))
		if err != nil {
			v = err
		}
		got <- v
	}()
	answer(5, "一次")
	if o := <-got; !strings.Contains(string(raw(o)), "一次") {
		t.Fatalf("读一次：%v", o)
	}
}

func TestSubagentSummaryFromTheAgentCall(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		return SubagentResult{Missing: true}, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, toolCall("m1", "agent-1", "Agent",
		`{"description":"查代码","subagent_type":"Explore","prompt":"去查一下登录","run_in_background":true}`, "", false)...)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "agent-1", "watch": true})
	waitFor(t, "先用调用的参数说话", func() bool {
		_, last := h.subagentView(1, "agent-1")
		meta, _ := last["meta"].(map[string]any)
		return meta["description"] == "查代码" && meta["agent_type"] == "Explore" && meta["agent_id"] == "" && last["prompt"] == "去查一下登录"
	})
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "agent-x", "watch": true})
	waitFor(t, "找不到调用", func() bool {
		pushes := h.subagentPushes(1, "agent-x")
		return len(pushes) > 0 && pushes[len(pushes)-1]["meta"] == nil
	})
}

func TestSubagentMetaGapsFromTheAgentCall(t *testing.T) {
	fake := &fakeSubagent{reply: func(int, SubagentRequest) (SubagentResult, error) {
		res := foundSubagent(50, 1, false, 0, promptEvent)
		res.Meta = SubagentMeta{AgentID: "a1", Background: boolPtr(true)}
		return res, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.feed(c, l, toolCall("m1", "agent-1", "Agent",
		`{"description":"查代码","subagent_type":"Explore","prompt":"去查一下","run_in_background":true}`, "", false)...)
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "agent-1", "watch": true})
	waitFor(t, "空着的用调用的参数补上", func() bool {
		_, last := h.subagentView(1, "agent-1")
		meta, _ := last["meta"].(map[string]any)
		return meta["description"] == "查代码" && meta["agent_type"] == "Explore" && meta["agent_id"] == "a1"
	})
}

func TestUntitledTodoCarriesCode(t *testing.T) {
	b := todoBoard{tasks: map[string]sessionproto.Todo{}}
	b.update(map[string]any{"taskId": "9", "status": "in_progress"})
	todos := b.list()
	if len(todos) != 1 {
		t.Fatalf("兜底清单长度=%d", len(todos))
	}
	todo := todos[0]
	if todo.Content != "任务 #9" || todo.ContentCode != "todoUntitled" || todo.ContentIn("en") != "Task #9" || todo.ActiveFormIn("en") != "Task #9" {
		t.Fatalf("兜底标题：%+v %q", todo, todo.ContentIn("en"))
	}
	b.update(map[string]any{"taskId": "9", "subject": "写代码"})
	todo = b.list()[0]
	if todo.Content != "写代码" || todo.ContentCode != "" || todo.ContentIn("en") != "写代码" {
		t.Fatalf("给了标题以后：%+v", todo)
	}
}
