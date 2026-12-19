package codexbridge

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// notifyRaw 发一条通知；params 按 codex-cli 0.177.3 的真实写法给。
func (h *testHarness) notifyRaw(method, params string) {
	h.t.Helper()
	if !json.Valid([]byte(params)) {
		h.t.Errorf("params 不是 JSON：%s", params)
	}
	h.srv.notify(method, json.RawMessage(params))
}

func (h *testHarness) runTurn(serve func()) []map[string]any {
	h.t.Helper()
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("turn/started", `{"threadId":"thr-1","turn":{"id":"t-1","status":"inProgress"}}`)
		serve()
	})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "go"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	return h.outBuf.Lines()
}

const turnDone = `{"threadId":"thr-1","turn":{"id":"t-1","status":"completed"}}`

func toolCalls(lines []map[string]any) (names []string, inputs []map[string]any) {
	for _, m := range lines {
		msg, _ := m["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		for _, c := range content {
			if b, _ := c.(map[string]any); m["type"] == "assistant" && b["type"] == "tool_use" {
				in, _ := b["input"].(map[string]any)
				names, inputs = append(names, b["name"].(string)), append(inputs, in)
			}
		}
	}
	return names, inputs
}

func texts(lines []map[string]any) []string {
	var out []string
	for _, m := range lines {
		msg, _ := m["message"].(map[string]any)
		content, _ := msg["content"].([]any)
		for _, c := range content {
			if b, _ := c.(map[string]any); m["type"] == "assistant" && b["type"] == "text" {
				out = append(out, b["text"].(string))
			}
		}
	}
	return out
}

func TestOtherThreadStaysOut(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	lines := h.runTurn(func() {
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"subAgentActivity","id":"call-1","kind":"started","agentThreadId":"child","agentPath":"/root/count_files","model":"gpt-6.1-terra"}}`)
		h.notifyRaw("turn/started", `{"threadId":"child","turn":{"id":"t-child"}}`)
		h.notifyRaw("item/completed", `{"threadId":"child","turnId":"t-child","item":{"type":"commandExecution","id":"c-child","command":"/usr/bin/zsh -lc 'ls -la'","status":"completed","exitCode":0}}`)
		h.notifyRaw("item/completed", `{"threadId":"child","turnId":"t-child","item":{"type":"agentMessage","id":"m-child","text":"子代理的话"}}`)
		h.notifyRaw("turn/completed", `{"threadId":"child","turn":{"id":"t-child","status":"completed"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"subAgentActivity","id":"call-2","kind":"interacted","agentThreadId":"child","agentPath":"/root/count_files"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"m-1","text":"有 4 个文件"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	if names, in := toolCalls(lines); !slices.Equal(names, []string{"spawn_agent", "send_message"}) || in[0]["task_name"] != "count_files" {
		t.Errorf("工具步骤 = %v %v，应只有派出子代理、给它发消息两步", names, in)
	}
	if got := texts(lines); !slices.Equal(got, []string{"有 4 个文件"}) {
		t.Errorf("回复 = %q", got)
	}
}

func TestSteerRunsOnce(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	started := make(chan struct{}, 2)
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"userMessage","id":"um-1","clientId":null,"content":[{"type":"text","text":"go","text_elements":[]}]}}`)
		started <- struct{}{}
	})
	h.srv.on("turn/steer", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turnId": "t-1"})
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"userMessage","id":"um-2","clientId":null,"content":[{"type":"text","text":"再加一步","text_elements":[]}]}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "go"}})
	<-started
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-2", "message": map[string]any{"content": "再加一步"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-2" })
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	h.b.RunOnLoop(func() {
		if h.b.activeTurn != nil {
			t.Error("追加的消息又另开了一轮")
		}
	})
	if len(started) != 0 {
		t.Error("turn/start 发了两次")
	}
}

// boundTurns 按先后列出开始处理的用户消息（started <uuid>）与它们归入的轮次（<uuid>=<轮次>）。
func boundTurns(lines []map[string]any) []string {
	var out []string
	for _, m := range lines {
		switch {
		case m["type"] == "command_lifecycle" && m["state"] == "started":
			out = append(out, fmt.Sprint("started ", m["command_uuid"]))
		case m["subtype"] == "turn_bound":
			out = append(out, fmt.Sprintf("%v=%v", m["command_uuid"], m["turn_id"]))
		}
	}
	return out
}

func TestReviewEndsWithItsOwnTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.srv.on("review/start", func(id, _ json.RawMessage) {
		// 审查在内部子线程里跑，turn/started 带的是那边的编号，turn/completed 带的是应答里的
		h.notifyRaw("turn/started", `{"threadId":"thr-1","turn":{"id":"t-inner","status":"inProgress"}}`)
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}, "reviewThreadId": "thr-1"})
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"enteredReviewMode","id":"t-1","review":"current changes"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"exitedReviewMode","id":"t-1","review":"没有问题"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"m-1","text":"没有问题"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "/review"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" && m["subtype"] == "success" })
	lines := h.outBuf.Lines()
	if names, _ := toolCalls(lines); !slices.Equal(names, []string{"review_mode"}) {
		t.Errorf("工具步骤 = %v", names)
	}
	if got := texts(lines); !slices.Equal(got, []string{"没有问题"}) {
		t.Errorf("回复 = %q，审查结论应只出现一次", got)
	}
	if got := boundTurns(lines); !slices.Equal(got, []string{"started u-1", "u-1=t-inner", "u-1=t-1"}) {
		t.Errorf("轮次标识 = %v，应以应答里的为准", got)
	}
}

func TestStepsFromRealShapes(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	change := `{"threadId":"thr-1","turnId":"t-1","item":{"type":"fileChange","id":"fc","status":%s,"changes":[` +
		`{"path":"/repo/a.go","kind":{"type":"update","move_path":null},"diff":"@@ -1,2 +1,2 @@\n-old\n+new\n ctx\n"},` +
		`{"path":"/repo/n.txt","kind":{"type":"add"},"diff":"hi\n"}]}}`
	lines := h.runTurn(func() {
		h.notifyRaw("item/started", strings.Replace(change, "%s", `"inProgress"`, 1))
		h.notifyRaw("item/completed", strings.Replace(change, "%s", `"completed"`, 1))
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"webSearch","id":"ws","query":"","action":null,"results":null}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"webSearch","id":"ws","query":"Go 1.27","action":{"type":"search","query":"Go 1.27","queries":null},"results":[{"type":"text_result","title":"Go 1.27","url":"https://go.dev","snippet":"发布"}]}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	names, in := toolCalls(lines)
	if !slices.Equal(names, []string{"file_change", "file_add", "web_search"}) {
		t.Fatalf("工具步骤 = %v", names)
	}
	if in[1]["content"] != "hi\n" || in[2]["query"] != "Go 1.27" {
		t.Errorf("参数 = %v", in)
	}
	results := 0
	for _, m := range lines {
		if m["type"] == "user" {
			results++
		}
	}
	if results != 3 {
		t.Errorf("结果 %d 条，应每步一条", results)
	}
}

func TestNotices(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	lines := h.runTurn(func() {
		h.notifyRaw("warning", `{"threadId":"thr-1","message":"额度快用完了"}`)
		h.notifyRaw("warning", `{"threadId":"thr-1","message":"额度快用完了"}`)
		h.notifyRaw("warning", `{"threadId":"child","message":"别的线程"}`)
		h.notifyRaw("guardianWarning", `{"threadId":"thr-1","message":"Automatic approval review approved (risk: low): ls"}`)
		h.notifyRaw("configWarning", `{"summary":"配置有误","details":"第 3 行"}`)
		h.notifyRaw("mcpServer/startupStatus/updated", `{"threadId":"thr-1","name":"docs","status":"failed","error":"连不上"}`)
		h.notifyRaw("hook/completed", `{"threadId":"thr-1","turnId":"t-1","run":{"entries":[{"kind":"context","text":"不显示"},{"kind":"stop","text":"hook 叫停"}]}}`)
		h.notifyRaw("error", `{"threadId":"thr-1","turnId":"t-1","willRetry":true,"error":{"message":"Reconnecting... 2/5"}}`)
		h.notifyRaw("model/rerouted", `{"threadId":"thr-1","turnId":"t-1","fromModel":"a","toModel":"b","reason":"highRiskCyberActivity"}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	var got []string
	var retry, fallback bool
	for _, m := range lines {
		switch m["subtype"] {
		case "notice":
			got = append(got, m["content"].(string))
		case "api_retry":
			retry = m["attempt"] == 2.0
		case "model_fallback":
			fallback = m["fallback_model"] == "b"
		}
	}
	if want := []string{"额度快用完了", "配置有误\n第 3 行", "MCP docs: 连不上", "hook 叫停"}; !slices.Equal(got, want) {
		t.Errorf("提示 = %q，应为 %q", got, want)
	}
	if !retry || !fallback {
		t.Errorf("重试=%v 换模型=%v", retry, fallback)
	}
}

func TestResolvedRequestClosesPrompt(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", PermissionMode: "default"}})
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.srv.send(map[string]any{"id": 7, "method": "item/commandExecution/requestApproval", "params": json.RawMessage(
			`{"threadId":"thr-1","turnId":"t-1","itemId":"cmd","command":"/usr/bin/zsh -lc 'rm a.txt'","cwd":"/repo"}`)})
	})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "go"}})
	ask := h.waitEvent(func(m map[string]any) bool { return m["type"] == "control_request" })
	req, _ := ask["request"].(map[string]any)
	if in, _ := req["input"].(map[string]any); in["command"] != "rm a.txt" {
		t.Errorf("确认里的命令 = %v，应去掉外壳", in["command"])
	}
	h.notifyRaw("serverRequest/resolved", `{"threadId":"child","requestId":7}`)
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "control_cancel_request" && m["request_id"] == ask["request_id"]
	})
}

func (h *testHarness) controlReply(reqID string, request map[string]any) map[string]any {
	h.t.Helper()
	h.sendInbound(map[string]any{"type": "control_request", "request_id": reqID, "request": request})
	ev := h.waitEvent(func(m map[string]any) bool {
		r, _ := m["response"].(map[string]any)
		return m["type"] == "control_response" && r["request_id"] == reqID
	})
	return ev["response"].(map[string]any)
}

func TestControlErrorsAreReported(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo", Title: "原名"}})
	fail := func(id, _ json.RawMessage) {
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "不行"}})
	}
	h.srv.on("turn/interrupt", fail)
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"m-1","text":"在做"}}`)
	})
	h.srv.on("thread/name/set", func(id, _ json.RawMessage) { h.srv.reply(id, map[string]any{}) })
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "go"}})
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "assistant" })
	h.srv.on("thread/name/set", fail)
	if r := h.controlReply("r-1", map[string]any{"subtype": "interrupt"}); r["subtype"] != "error" {
		t.Errorf("停不下来应报错：%v", r)
	}
	if r := h.controlReply("r-2", map[string]any{"subtype": "rename_session", "title": "新名"}); r["subtype"] != "error" {
		t.Errorf("改不了名应报错：%v", r)
	}
	h.b.RunOnLoop(func() {
		if h.b.title != "原名" {
			t.Errorf("没改成，标题却成了 %q", h.b.title)
		}
	})
	h.notifyRaw("error", `{"threadId":"thr-1","turnId":"t-0","willRetry":false,"error":{"message":"旧的"}}`)
	h.notifyRaw("turn/completed", turnDone)
	if r := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" }); r["subtype"] != "success" {
		t.Errorf("这一轮应当正常结束：%v", r)
	}
}

func TestBadImageStopsTheTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.srv.on("turn/start", func(_, _ json.RawMessage) { t.Error("图片坏了，不该发出去") })
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": []any{
		map[string]any{"type": "text", "text": "看图"},
		map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": "!!"}},
	}}})
	r := h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	if text, _ := r["result"].(string); r["is_error"] != true || !strings.Contains(text, "图片") {
		t.Errorf("应说明图片没发出去：%v", r)
	}
}

func TestReviewTarget(t *testing.T) {
	for args, want := range map[string]string{
		"":                `{"type":"uncommittedChanges"}`,
		"--base main":     `{"branch":"main","type":"baseBranch"}`,
		"--commit abc123": `{"sha":"abc123","type":"commit"}`,
		"只看 a.go\n重点是并发":  `{"instructions":"只看 a.go\n重点是并发","type":"custom"}`,
		"--base":          `{"instructions":"--base","type":"custom"}`,
	} {
		if got, _ := json.Marshal(reviewTarget(args)); string(got) != want {
			t.Errorf("reviewTarget(%q) = %s，应为 %s", args, got, want)
		}
	}
}

func TestLoadModelsReadsEveryPage(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.srv.on("model/list", func(id, params json.RawMessage) {
		if strings.Contains(string(params), `"cursor":"p2"`) {
			h.srv.reply(id, json.RawMessage(`{"data":[{"model":"b","isDefault":true}],"nextCursor":null}`))
			return
		}
		h.srv.reply(id, json.RawMessage(`{"data":[{"model":"a"}],"nextCursor":"p2"}`))
	})
	h.b.RunOnLoop(func() { h.b.defaultModel = "" })
	h.b.loadModels()
	h.b.RunOnLoop(func() {
		if s := string(h.b.models); !strings.Contains(s, `"a"`) || !strings.Contains(s, `"b"`) || h.b.defaultModel != "b" {
			t.Errorf("模型 = %s，默认 %q", s, h.b.defaultModel)
		}
	})
}

// 子代理可能在主对话这一轮结束之后才做完；出错时 Codex 只发它自己那一轮的结束通知。
func TestSubagentEndsAfterMainTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.runTurn(func() {
		for _, id := range []string{"a", "b"} {
			h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"subAgentActivity","id":"call-`+id+`","kind":"started","agentThreadId":"`+id+`","agentPath":"/root/`+id+`"}}`)
		}
		h.notifyRaw("turn/completed", turnDone)
	})
	h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"subAgentActivity","id":"done-a","kind":"completed","agentThreadId":"a","agentPath":"/root/a"}}`)
	h.notifyRaw("turn/completed", `{"threadId":"b","turn":{"id":"t-b","status":"failed","error":{"message":"额度用完"}}}`)
	for id, want := range map[string]string{"a": "completed", "b": "failed"} {
		ev := h.waitEvent(func(m map[string]any) bool { return m["subtype"] == "task_notification" && m["task_id"] == id })
		if ev["status"] != want {
			t.Errorf("子代理 %s 的结局 = %v，应为 %s", id, ev["status"], want)
		}
	}
}

func TestFailedInterruptKeepsSteersOnce(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	steered, starts := make(chan string, 4), make(chan struct{}, 4)
	h.srv.on("turn/steer", func(id, params json.RawMessage) {
		var p struct {
			Input []struct{ Text string } `json:"input"`
		}
		_ = json.Unmarshal(params, &p)
		h.srv.reply(id, map[string]any{"turnId": "t-1"})
		steered <- p.Input[0].Text
	})
	h.srv.on("turn/interrupt", func(id, _ json.RawMessage) {
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"userMessage","id":"um-2"}}`)
		h.srv.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "busy"}})
	})
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		starts <- struct{}{}
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"userMessage","id":"um-1"}}`)
	})
	user := func(uuid, text string) {
		h.sendInbound(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": text}})
	}
	user("u-1", "开始")
	<-starts
	user("u-2", "追加")
	if got := <-steered; got != "追加" {
		t.Fatalf("追加的是 %q", got)
	}
	h.sendInbound(map[string]any{"type": "control_request", "request_id": "int", "request": map[string]any{"subtype": "interrupt"}})
	h.waitEvent(func(m map[string]any) bool {
		return m["type"] == "command_lifecycle" && m["command_uuid"] == "u-2" && m["state"] == "started"
	})
	h.waitEvent(func(m map[string]any) bool {
		r, _ := m["response"].(map[string]any)
		return m["type"] == "control_response" && r["request_id"] == "int" && r["subtype"] == "error"
	})
	user("u-3", "再追加")
	if got := <-steered; got != "再追加" {
		t.Fatalf("停止失败后追加的是 %q", got)
	}
	h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"userMessage","id":"um-3"}}`)
	h.notifyRaw("turn/completed", turnDone)
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	h.b.RunOnLoop(func() {
		if h.b.activeTurn != nil || h.b.queue.Len() != 0 {
			t.Error("已经收下的追加消息又排了一遍")
		}
	})
}

func TestSubagentApprovalNamesTheSubagent(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.runTurn(func() { h.notifyRaw("turn/completed", turnDone) })
	for i, tc := range []struct{ thread, want string }{{"thr-1", ""}, {"child", "child"}} {
		id := 900 + i
		h.srv.send(map[string]any{"id": id, "method": "item/commandExecution/requestApproval",
			"params": map[string]any{"threadId": tc.thread, "turnId": "t", "itemId": "c", "command": "rm -rf x"}})
		ev := h.waitEvent(func(m map[string]any) bool {
			r, _ := m["request"].(map[string]any)
			return m["type"] == "control_request" && r["subtype"] == "can_use_tool" && m["request_id"] != nil && (r["agent_id"] != nil) == (tc.want != "")
		})
		if got, _ := ev["request"].(map[string]any)["agent_id"].(string); got != tc.want {
			t.Errorf("线程 %s 的确认标成了子代理 %q", tc.thread, got)
		}
	}
}

func TestCommandFinishedAfterTurnStillReports(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	h.runTurn(func() {
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"bg","command":"make","status":"inProgress"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"bg","command":"make","status":"completed","exitCode":0,"aggregatedOutput":"做完了"}}`)
	h.waitEvent(func(m map[string]any) bool {
		b, _ := json.Marshal(m)
		return m["type"] == "user" && strings.Contains(string(b), "做完了") && strings.Contains(string(b), `"bg"`)
	})
}

func TestLateRetryCannotChangeCurrentTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	lines := h.runTurn(func() {
		h.notifyRaw("error", `{"threadId":"thr-1","turnId":"old","willRetry":true,"error":{"message":"Reconnecting... 2/5"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	if slices.ContainsFunc(lines, func(m map[string]any) bool { return m["subtype"] == "api_retry" }) {
		t.Error("上一轮重试通知影响了当前轮")
	}
}

func TestLateItemsCannotSplitCurrentTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	lines := h.runTurn(func() {
		h.notifyRaw("item/agentMessage/delta", `{"threadId":"thr-1","turnId":"t-1","itemId":"a","delta":"本轮"}`)
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"old","item":{"type":"commandExecution","id":"bg","command":"make","status":"inProgress"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"old","item":{"type":"commandExecution","id":"bg","command":"make","status":"completed","exitCode":0,"aggregatedOutput":"旧命令结束"}}`)
		h.notifyRaw("item/agentMessage/delta", `{"threadId":"thr-1","turnId":"old","itemId":"a","delta":"旧增量"}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"old","item":{"type":"agentMessage","id":"old","text":"旧消息"}}`)
		h.notifyRaw("turn/plan/updated", `{"threadId":"thr-1","turnId":"old","plan":[{"step":"旧计划","status":"completed"}]}`)
		h.notifyRaw("item/agentMessage/delta", `{"threadId":"thr-1","turnId":"t-1","itemId":"a","delta":"回答"}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"a","text":"本轮回答"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	if got := texts(lines); !slices.Equal(got, []string{"本轮回答"}) {
		t.Errorf("迟到的条目污染或切断了新回答 %q", got)
	}
	if names, _ := toolCalls(lines); len(names) != 0 {
		t.Error("迟到的工具调用在新轮次里重新开始", names)
	}
	if !slices.ContainsFunc(lines, func(m map[string]any) bool {
		b, _ := json.Marshal(m)
		return m["type"] == "user" && strings.Contains(string(b), "旧命令结束")
	}) {
		t.Error("缺少旧轮的后台命令结果")
	}
}

func TestLateUserItemDoesNotConsumeSteer(t *testing.T) {
	turn := &turnState{sid: "s", prevTurnID: "old", seenInitialUserMsg: true, pendingSteers: []*queuedSteer{{sent: true}}}
	b := &bridge{Runtime: bridgekit.NewRuntime(t.Context(), io.Discard), activeTurn: turn}
	b.SetSessionID("s")
	turn.stream = b.newTurnStream()
	b.curStream = turn.stream
	b.onItemStarted(json.RawMessage(`{"turnId":"old","item":{"type":"userMessage","id":"old-input","content":[]}}`))
	if len(turn.pendingSteers) != 1 {
		t.Fatal("尚未拿到新轮编号时，旧消息消费了新轮插话")
	}
}

func TestLateNoticeOfPreviousTurn(t *testing.T) {
	cur := &turnState{sid: "thr-1", prevTurnID: "t-1"}
	if cur.matches("t-1") || !cur.matches("t-2") || !cur.matches("") {
		t.Error("上一轮迟到的通知不该算到还没拿到编号的这一轮")
	}
}

func TestGetTaskOutputStreamsTailUTF8AndFinishStepFallback(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	started := make(chan struct{}, 1)
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("turn/started", `{"threadId":"thr-1","turn":{"id":"t-1","status":"inProgress"}}`)
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-1","command":"go test ./...","status":"inProgress"}}`)
		started <- struct{}{}
	})
	h.sendInbound(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "run tests"}})
	<-started
	h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "assistant" {
			return false
		}
		b, _ := json.Marshal(m)
		return strings.Contains(string(b), `"cmd-1"`)
	})

	parseReply := func(reqID, taskID string) tasks.Output {
		t.Helper()
		resp := h.controlReply(reqID, map[string]any{"subtype": "get_task_output", "task_id": taskID})
		b, _ := json.Marshal(resp)
		return tasks.ParseOutput(b)
	}

	// 未知 task_id 返回错误
	if got := parseReply("r-miss", "no-such-cmd"); got.Error == "" {
		t.Fatalf("未知 task_id 应报错，实际：%+v", got)
	}

	waitBytes := func(want int64) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			var got int64
			h.b.RunOnLoop(func() {
				if h.b.curStream != nil && h.b.curStream.tools["cmd-1"] != nil {
					got = h.b.curStream.tools["cmd-1"].totalBytes
				}
			})
			if got >= want {
				return
			}
			runtime.Gosched()
		}
		t.Fatalf("等待 totalBytes >= %d 超时", want)
	}

	// 未截断的多段增量
	h.notifyRaw("item/commandExecution/outputDelta", `{"threadId":"thr-1","turnId":"t-1","itemId":"cmd-1","delta":"第一行\n"}`)
	h.notifyRaw("item/commandExecution/outputDelta", `{"threadId":"thr-1","turnId":"t-1","itemId":"cmd-1","delta":"第二行\n"}`)
	waitBytes(int64(len("第一行\n第二行\n")))
	got := parseReply("r-1", "cmd-1")
	if got.Error != "" || got.Text != "第一行\n第二行\n" || got.TotalBytes != int64(len("第一行\n第二行\n")) || got.Truncated {
		t.Fatalf("未截断读取异常：%+v", got)
	}

	// 超过 8 KiB 且边界落在多字节 UTF-8 字符中间
	prefix := "第一行\n第二行\n"
	chunk := strings.Repeat("中", 3000) // 9000 bytes
	deltaJSON, _ := json.Marshal(map[string]any{"threadId": "thr-1", "turnId": "t-1", "itemId": "cmd-1", "delta": chunk})
	h.notifyRaw("item/commandExecution/outputDelta", string(deltaJSON))
	wantTotal := int64(len(prefix) + len(chunk))
	waitBytes(wantTotal)
	got = parseReply("r-2", "cmd-1")
	if got.Error != "" || !got.Truncated || got.TotalBytes != wantTotal {
		t.Fatalf("截断元信息不对：%+v，wantTotal=%d", got, wantTotal)
	}
	if len(got.Text) > maxTaskOutputBytes || len(got.Text) < maxTaskOutputBytes-utf8.UTFMax {
		t.Fatalf("尾窗口长度异常：%d", len(got.Text))
	}
	if !utf8.ValidString(got.Text) || !strings.HasSuffix(prefix+chunk, got.Text) {
		t.Fatalf("尾窗口未对齐 UTF-8 边界或非真实尾部")
	}

	// 结束时不带 aggregatedOutput，finishStep 照旧用 outputBuf 兜底
	h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-1","command":"go test ./...","status":"completed","exitCode":0}}`)
	ev := h.waitEvent(func(m map[string]any) bool {
		if m["type"] != "user" {
			return false
		}
		b, _ := json.Marshal(m)
		return strings.Contains(string(b), `"cmd-1"`)
	})
	b, _ := json.Marshal(ev)
	if !strings.Contains(string(b), "第一行") || !strings.Contains(string(b), strings.Repeat("中", 100)) {
		t.Fatalf("finishStep 未用完整 outputBuf 兜底")
	}

	// 轮次结束前仍可读到最终尾输出，轮次结束后返回错误
	if got := parseReply("r-3", "cmd-1"); got.Error != "" || !got.Truncated || got.TotalBytes != wantTotal {
		t.Fatalf("步骤刚结束时最后一次读取异常：%+v", got)
	}
	h.notifyRaw("turn/completed", turnDone)
	h.waitEvent(func(m map[string]any) bool { return m["type"] == "result" })
	if got := parseReply("r-4", "cmd-1"); got.Error == "" {
		t.Fatalf("轮次结束后应报错，实际：%+v", got)
	}
}

func TestCommandExitCodeEmitsStructuredResult(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	lines := h.runTurn(func() {
		// 1. 有输出且含误导性退出码文本
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-out","command":"false","status":"inProgress"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-out","command":"false","status":"failed","exitCode":3,"aggregatedOutput":"boom\nexit code 9\n"}}`)
		// 2. 结束时 aggregatedOutput 为空，但运行期间有 outputDelta（不应被伪造文本遮蔽）
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-delta","command":"sh -c fail","status":"inProgress"}}`)
		h.notifyRaw("item/commandExecution/outputDelta", `{"threadId":"thr-1","turnId":"t-1","itemId":"cmd-delta","delta":"streamed stderr\n"}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-delta","command":"sh -c fail","status":"failed","exitCode":4,"aggregatedOutput":""}}`)
		// 3. 完全空输出且非零退出码
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-empty","command":"exit 5","status":"inProgress"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-empty","command":"exit 5","status":"failed","exitCode":5,"aggregatedOutput":""}}`)
		h.notifyRaw("turn/completed", turnDone)
	})

	r := transcript.New("")
	for _, m := range lines {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var ev struct {
			Type          string                    `json:"type"`
			Message       *transcript.Message       `json:"message"`
			ToolUseResult *transcript.ToolUseResult `json:"tool_use_result"`
		}
		if err := json.Unmarshal(b, &ev); err != nil || ev.Message == nil {
			continue
		}
		switch ev.Type {
		case "assistant":
			r.ApplyAssistant(*ev.Message, false)
		case "user":
			r.ApplyUser(*ev.Message, false, transcript.UserOptions{Result: ev.ToolUseResult})
		}
	}

	gotSteps := map[string]*transcript.Step{}
	for _, it := range r.Items {
		for _, s := range it.Steps {
			gotSteps[s.ID] = s
		}
	}
	want := []struct {
		id      string
		code    int
		outcome string
		result  string
	}{
		{"cmd-out", 3, "boom", "boom\nexit code 9\n"},
		{"cmd-delta", 4, "streamed stderr", "streamed stderr\n"},
		{"cmd-empty", 5, "", ""},
	}
	for _, tc := range want {
		s := gotSteps[tc.id]
		if s == nil {
			t.Fatalf("缺少步骤 %s", tc.id)
		}
		if s.Status != transcript.ToolFailed || s.ExitCode == nil || *s.ExitCode != tc.code || s.Outcome != tc.outcome || s.Result != tc.result {
			t.Errorf("步骤 %s不对：status=%s exit_code=%v outcome=%q result=%q", tc.id, s.Status, s.ExitCode, s.Outcome, s.Result)
		}
	}
}
