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
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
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

func (h *testHarness) runTurn(serve func()) []busEvent {
	h.t.Helper()
	h.srv.on("turn/start", func(id, _ json.RawMessage) {
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.notifyRaw("turn/started", `{"threadId":"thr-1","turn":{"id":"t-1","status":"inProgress"}}`)
		serve()
	})
	h.sendUserText("u-1", "go")
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	return h.outBuf.Events(h.t)
}

const turnDone = `{"threadId":"thr-1","turn":{"id":"t-1","status":"completed"}}`

func toolCalls(events []busEvent) (names []string, inputs []map[string]any) {
	idxByID := map[string]int{}
	for _, ev := range events {
		switch b := ev.Body.(type) {
		case bridgeproto.ToolCallBody:
			var in map[string]any
			if len(b.RawInput) > 0 {
				_ = json.Unmarshal(b.RawInput, &in)
			}
			idxByID[b.ToolCallID] = len(names)
			names = append(names, b.Name)
			inputs = append(inputs, in)
		case bridgeproto.ToolUpdateBody:
			if i, ok := idxByID[b.ToolCallID]; ok && len(b.RawInput) > 0 {
				var in map[string]any
				if json.Unmarshal(b.RawInput, &in) == nil {
					inputs[i] = in
				}
			}
		}
	}
	return names, inputs
}

func texts(events []busEvent) []string {
	var out []string
	for _, ev := range events {
		if b, ok := ev.Body.(bridgeproto.ContentBlockStopBody); ok && b.BlockKind == "text" {
			out = append(out, b.Text)
		}
	}
	return out
}

func TestOtherThreadStaysOut(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"subAgentActivity","id":"call-1","kind":"started","agentThreadId":"child","agentPath":"/root/count_files","model":"gpt-6.1-terra"}}`)
		h.notifyRaw("turn/started", `{"threadId":"child","turn":{"id":"t-child"}}`)
		h.notifyRaw("item/completed", `{"threadId":"child","turnId":"t-child","item":{"type":"commandExecution","id":"c-child","command":"/usr/bin/zsh -lc 'ls -la'","status":"completed","exitCode":0}}`)
		h.notifyRaw("item/completed", `{"threadId":"child","turnId":"t-child","item":{"type":"agentMessage","id":"m-child","text":"子代理的话"}}`)
		h.notifyRaw("turn/completed", `{"threadId":"child","turn":{"id":"t-child","status":"completed"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"subAgentActivity","id":"call-2","kind":"interacted","agentThreadId":"child","agentPath":"/root/count_files"}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"agentMessage","id":"m-1","text":"有 4 个文件"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	if names, in := toolCalls(events); !slices.Equal(names, []string{"spawn_agent", "send_message"}) || in[0]["task_name"] != "count_files" {
		t.Errorf("工具步骤 = %v %v，应只有派出子代理、给它发消息两步", names, in)
	}
	if got := texts(events); !slices.Equal(got, []string{"有 4 个文件"}) {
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
	h.sendUserText("u-1", "go")
	<-started
	h.sendUserText("u-2", "再加一步")
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "u-2"
	})
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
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
func boundTurns(events []busEvent) []string {
	var out []string
	for _, ev := range events {
		switch b := ev.Body.(type) {
		case bridgeproto.CommandLifecycleBody:
			if b.State == bridgeproto.LifecycleStarted {
				out = append(out, "started "+b.CommandUUID)
			}
		case bridgeproto.TurnBoundBody:
			out = append(out, fmt.Sprintf("%s=%s", b.CommandUUID, b.TurnID))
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
	h.sendUserText("u-1", "/review")
	h.waitBus(func(ev busEvent) bool {
		res, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok && res.Outcome == bridgeproto.OutcomeCompleted
	})
	events := h.outBuf.Events(t)
	if names, _ := toolCalls(events); !slices.Equal(names, []string{"review_mode"}) {
		t.Errorf("工具步骤 = %v", names)
	}
	if got := texts(events); !slices.Equal(got, []string{"没有问题"}) {
		t.Errorf("回复 = %q，审查结论应只出现一次", got)
	}
	if got := boundTurns(events); !slices.Equal(got, []string{"started u-1", "u-1=t-inner", "u-1=t-1"}) {
		t.Errorf("轮次标识 = %v，应以应答里的为准", got)
	}
}

func TestStepsFromRealShapes(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	change := `{"threadId":"thr-1","turnId":"t-1","item":{"type":"fileChange","id":"fc","status":%s,"changes":[` +
		`{"path":"/repo/a.go","kind":{"type":"update","move_path":null},"diff":"@@ -1,2 +1,2 @@\n-old\n+new\n ctx\n"},` +
		`{"path":"/repo/n.txt","kind":{"type":"add"},"diff":"hi\n"}]}}`
	events := h.runTurn(func() {
		h.notifyRaw("item/started", strings.Replace(change, "%s", `"inProgress"`, 1))
		h.notifyRaw("item/completed", strings.Replace(change, "%s", `"completed"`, 1))
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"webSearch","id":"ws","query":"","action":null,"results":null}}`)
		h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"webSearch","id":"ws","query":"Go 1.27","action":{"type":"search","query":"Go 1.27","queries":null},"results":[{"type":"text_result","title":"Go 1.27","url":"https://go.dev","snippet":"发布"}]}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	names, in := toolCalls(events)
	if !slices.Equal(names, []string{"file_change", "file_add", "web_search"}) {
		t.Fatalf("工具步骤 = %v", names)
	}
	if in[1]["content"] != "hi\n" || in[2]["query"] != "Go 1.27" {
		t.Errorf("参数 = %v", in)
	}
	results := 0
	for _, ev := range events {
		if _, ok := ev.Body.(bridgeproto.ToolResultBody); ok {
			results++
		}
	}
	if results != 3 {
		t.Errorf("结果 %d 条，应每步一条", results)
	}
}

func TestNotices(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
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
	for _, ev := range events {
		nb, ok := ev.Body.(bridgeproto.NoticeBody)
		if !ok {
			continue
		}
		switch nb.Subtype {
		case "notice":
			got = append(got, nb.Message)
		case "api_retry":
			retry = nb.Attempt == 2
		case "model_fallback":
			fallback = nb.FallbackModel == "b"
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
	h.sendUserText("u-1", "go")
	askEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.PermissionRequestBody)
		return ok
	})
	ask := askEv.Body.(bridgeproto.PermissionRequestBody)
	var in map[string]any
	_ = json.Unmarshal(ask.Input, &in)
	if in["command"] != "rm a.txt" {
		t.Errorf("确认里的命令 = %v，应去掉外壳", in["command"])
	}
	h.notifyRaw("serverRequest/resolved", `{"threadId":"child","requestId":7}`)
	h.waitBus(func(ev busEvent) bool {
		c, ok := ev.Body.(bridgeproto.PromptCancelBody)
		return ok && c.RequestID == ask.RequestID
	})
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
	h.sendUserText("u-1", "go")
	h.waitBus(func(ev busEvent) bool {
		b, ok := ev.Body.(bridgeproto.ContentBlockStopBody)
		return ok && b.BlockKind == "text"
	})
	h.srv.on("thread/name/set", fail)
	if r := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "r-1", Action: bridgeproto.ControlInterrupt}); r.OK {
		t.Errorf("停不下来应报错：%+v", r)
	}
	if r := h.controlReq(bridgeproto.ControlRequestBody{RequestID: "r-2", Action: bridgeproto.ControlRenameSession, Title: "新名"}); r.OK {
		t.Errorf("改不了名应报错：%+v", r)
	}
	h.b.RunOnLoop(func() {
		if h.b.title != "原名" {
			t.Errorf("没改成，标题却成了 %q", h.b.title)
		}
	})
	h.notifyRaw("error", `{"threadId":"thr-1","turnId":"t-0","willRetry":false,"error":{"message":"旧的"}}`)
	h.notifyRaw("turn/completed", turnDone)
	resEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	if res := resEv.Body.(bridgeproto.TurnResultBody); res.Outcome != bridgeproto.OutcomeCompleted {
		t.Errorf("这一轮应当正常结束：%+v", res)
	}
}

func TestUnreadableOrUnsupportedImageRefSkippedGracefully(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	gotCh := make(chan []any, 1)
	h.srv.on("turn/start", func(id, params json.RawMessage) {
		var p map[string]any
		_ = json.Unmarshal(params, &p)
		if inp, ok := p["input"].([]any); ok {
			gotCh <- inp
		}
		h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-1", "status": "inProgress"}})
		h.srv.notify("turn/completed", map[string]any{"threadId": "thr-1", "turn": map[string]any{"id": "t-1", "status": "completed"}})
	})
	h.sendBus(bridgeproto.UserPromptBody{
		CommandUUID: "u-1",
		Blocks: []bridgeproto.ContentBlock{
			{Type: "text", Text: "看图"},
			{Type: "image", Ref: "/nonexistent/missing.png"},
		},
	})
	resEv := h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	if res := resEv.Body.(bridgeproto.TurnResultBody); res.IsError || res.Outcome != bridgeproto.OutcomeCompleted {
		t.Errorf("不可读图片 Ref 应优雅跳过而非阻断整轮：%+v", res)
	}
	if inp := <-gotCh; len(inp) != 1 {
		t.Errorf("不可读图片 Ref 应跳过 localImage，实际 input=%v", inp)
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
		var vals []string
		for _, m := range h.b.models {
			vals = append(vals, m.Value)
		}
		if !slices.Contains(vals, "a") || !slices.Contains(vals, "b") || h.b.defaultModel != "b" {
			t.Errorf("模型 = %v，默认 %q", vals, h.b.defaultModel)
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
		targetID := id
		ev := h.waitBus(func(ev busEvent) bool {
			tc, ok := ev.Body.(bridgeproto.TaskCompletedBody)
			return ok && tc.TaskID == targetID
		})
		if tc := ev.Body.(bridgeproto.TaskCompletedBody); tc.Status != want {
			t.Errorf("子代理 %s 的结局 = %q，应为 %s", id, tc.Status, want)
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
	h.sendUserText("u-1", "开始")
	<-starts
	h.sendUserText("u-2", "追加")
	if got := <-steered; got != "追加" {
		t.Fatalf("追加的是 %q", got)
	}
	h.sendControl(bridgeproto.ControlRequestBody{RequestID: "int", Action: bridgeproto.ControlInterrupt})
	h.waitBus(func(ev busEvent) bool {
		lc, ok := ev.Body.(bridgeproto.CommandLifecycleBody)
		return ok && lc.CommandUUID == "u-2" && lc.State == bridgeproto.LifecycleStarted
	})
	if r := h.waitControlResp("int"); r.OK {
		t.Fatalf("interrupt 应返回失败：%+v", r)
	}
	h.sendUserText("u-3", "再追加")
	if got := <-steered; got != "再追加" {
		t.Fatalf("停止失败后追加的是 %q", got)
	}
	h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"userMessage","id":"um-3"}}`)
	h.notifyRaw("turn/completed", turnDone)
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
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
		wantAgent := tc.want
		ev := h.waitBus(func(ev busEvent) bool {
			req, ok := ev.Body.(bridgeproto.PermissionRequestBody)
			return ok && (req.AgentID != "") == (wantAgent != "")
		})
		if req := ev.Body.(bridgeproto.PermissionRequestBody); req.AgentID != tc.want {
			t.Errorf("线程 %s 的确认标成了子代理 %q", tc.thread, req.AgentID)
		}
	}
}

func TestCommandFinishedAfterTurnStillReports(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	turnEvents := h.runTurn(func() {
		h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"bg","command":"make","status":"inProgress"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})

	// 回合结束时仍在运行的命令必须先晋升为 local_bash 后台任务，保证 host.Tracker 在 turn_result 后依然保持 Active。
	tracker := host.NewTracker("thr-1")
	var sawBgBeforeResult, sawStarted, sawResult bool
	for _, ev := range turnEvents {
		raw, err := bridgeproto.EncodeFrame(ev.Frame.Header, ev.Body)
		if err != nil {
			t.Fatalf("EncodeFrame: %v", err)
		}
		tracker.Observe(raw)
		switch b := ev.Body.(type) {
		case bridgeproto.BackgroundTasksChangedBody:
			if !sawResult && len(b.Tasks) == 1 && b.Tasks[0].TaskID == "bg" && b.Tasks[0].TaskType == bridgeproto.TaskTypeLocalBash && b.Tasks[0].Description == "make" {
				sawBgBeforeResult = true
			}
		case bridgeproto.TaskStartedBody:
			if b.TaskID == "bg" && b.TaskType == bridgeproto.TaskTypeLocalBash && b.IsBackgrounded {
				sawStarted = true
			}
		case bridgeproto.TurnResultBody:
			sawResult = true
		}
	}
	if !sawBgBeforeResult || !sawStarted {
		t.Fatalf("跨轮后台命令未在 turn_result 前登记为 local_bash 任务：changed=%v started=%v", sawBgBeforeResult, sawStarted)
	}
	if !tracker.Active() {
		t.Fatal("主轮结束但跨轮后台命令仍在跑时，host.Tracker.Active() 应保持为 true")
	}

	// 主轮结束后仍应接收命令输出增量并支持 controlGetTaskOutput 查询。
	h.notifyRaw("item/commandExecution/outputDelta", `{"threadId":"thr-1","turnId":"t-1","itemId":"bg","delta":"building...\n"}`)
	h.waitBus(func(ev busEvent) bool {
		tu, ok := ev.Body.(bridgeproto.ToolUpdateBody)
		return ok && tu.ToolCallID == "bg" && len(tu.Terminals) == 1 && tu.Terminals[0].OutputDelta == "building...\n"
	})
	h.sendBus(bridgeproto.ControlRequestBody{RequestID: "out-1", Action: bridgeproto.ControlGetTaskOutput, TaskID: "bg"})
	outEv := h.waitBus(func(ev busEvent) bool {
		cr, ok := ev.Body.(bridgeproto.ControlResponseBody)
		return ok && cr.RequestID == "out-1"
	})
	cr := outEv.Body.(bridgeproto.ControlResponseBody)
	if !cr.OK {
		t.Fatalf("跨轮查询后台命令输出失败：%+v", cr)
	}
	var outRes bridgeproto.TaskOutputResult
	if err := json.Unmarshal(cr.Result, &outRes); err != nil || !strings.Contains(outRes.Output, "building...") {
		t.Fatalf("跨轮后台命令输出不对：err=%v res=%+v", err, outRes)
	}

	// 命令真正结束后应补发 tool_result、task_completed 与空的 background_tasks_changed，之后 tracker 回到非活跃。
	h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"bg","command":"make","status":"completed","exitCode":0,"aggregatedOutput":"做完了"}}`)
	var sawToolRes, sawTaskDone, sawBgEmpty bool
	h.waitBus(func(ev busEvent) bool {
		raw, err := bridgeproto.EncodeFrame(ev.Frame.Header, ev.Body)
		if err != nil {
			t.Fatalf("EncodeFrame: %v", err)
		}
		tracker.Observe(raw)
		switch b := ev.Body.(type) {
		case bridgeproto.ToolResultBody:
			if b.ToolCallID == "bg" && strings.Contains(b.Text, "做完了") {
				sawToolRes = true
			}
		case bridgeproto.TaskCompletedBody:
			if b.TaskID == "bg" && b.Status == "completed" {
				sawTaskDone = true
			}
		case bridgeproto.BackgroundTasksChangedBody:
			if len(b.Tasks) == 0 {
				sawBgEmpty = true
			}
		}
		return sawToolRes && sawTaskDone && sawBgEmpty
	})
	if tracker.Active() {
		t.Fatal("跨轮后台命令结束后 host.Tracker.Active() 应回到 false")
	}
}

func TestFailedTurnDoesNotPromoteCommandAndCrossTurnCompletePreservesOutput(t *testing.T) {
	t.Run("failed_turn_does_not_promote", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
		events := h.runTurn(func() {
			h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-fail","command":"sleep 10","status":"inProgress"}}`)
			h.notifyRaw("turn/completed", `{"threadId":"thr-1","turn":{"id":"t-1","status":"failed","error":{"message":"upstream err"}}}`)
		})
		for _, ev := range events {
			if _, ok := ev.Body.(bridgeproto.BackgroundTasksChangedBody); ok {
				t.Fatalf("失败回合不应把未完成命令晋升为后台任务：%+v", ev.Body)
			}
		}
	})

	t.Run("cross_turn_complete_with_empty_turn_id_during_new_turn", func(t *testing.T) {
		h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
		turn1 := h.runTurn(func() {
			h.notifyRaw("item/started", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"bg-1","command":"make","status":"inProgress"}}`)
			h.notifyRaw("item/commandExecution/outputDelta", `{"threadId":"thr-1","turnId":"t-1","itemId":"bg-1","delta":"step 1\n"}`)
			h.notifyRaw("turn/completed", turnDone)
		})
		h.srv.on("turn/start", func(id, _ json.RawMessage) {
			h.srv.reply(id, map[string]any{"turn": map[string]any{"id": "t-2", "status": "inProgress"}})
			h.notifyRaw("turn/started", `{"threadId":"thr-1","turn":{"id":"t-2","status":"inProgress"}}`)
			// 新轮运行期间，旧跨轮命令带着空 turnId 完成：不得重发 ToolCallBody，且须保留缓存输出
			h.notifyRaw("item/completed", `{"threadId":"thr-1","item":{"type":"commandExecution","id":"bg-1","command":"make","status":"completed","exitCode":0}}`)
			h.notifyRaw("turn/completed", `{"threadId":"thr-1","turn":{"id":"t-2","status":"completed"}}`)
		})
		h.sendUserText("u-2", "second")
		h.waitBus(func(ev busEvent) bool {
			_, ok := ev.Body.(bridgeproto.TurnResultBody)
			return ok && ev.Frame.TurnID == "t-2"
		})
		events := h.outBuf.Events(h.t)[len(turn1):]
		var sawDupCall, sawResultWithBuf, sawTaskDone bool
		for _, ev := range events {
			switch b := ev.Body.(type) {
			case bridgeproto.ToolCallBody:
				if b.ToolCallID == "bg-1" {
					sawDupCall = true
				}
			case bridgeproto.ToolResultBody:
				if b.ToolCallID == "bg-1" && strings.Contains(b.Text, "step 1") && len(b.Terminals) == 1 {
					sawResultWithBuf = true
				}
			case bridgeproto.TaskCompletedBody:
				if b.TaskID == "bg-1" && b.Status == "completed" {
					sawTaskDone = true
				}
			}
		}
		if sawDupCall || !sawResultWithBuf || !sawTaskDone {
			t.Fatalf("新轮期间跨轮命令完成处理异常：dupCall=%v resultWithBuf=%v taskDone=%v", sawDupCall, sawResultWithBuf, sawTaskDone)
		}
	})
}

func TestLateRetryCannotChangeCurrentTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
		h.notifyRaw("error", `{"threadId":"thr-1","turnId":"old","willRetry":true,"error":{"message":"Reconnecting... 2/5"}}`)
		h.notifyRaw("turn/completed", turnDone)
	})
	if slices.ContainsFunc(events, func(ev busEvent) bool {
		nb, ok := ev.Body.(bridgeproto.NoticeBody)
		return ok && nb.Subtype == "api_retry"
	}) {
		t.Error("上一轮重试通知影响了当前轮")
	}
}

func TestLateItemsCannotSplitCurrentTurn(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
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
	if got := texts(events); !slices.Equal(got, []string{"本轮回答"}) {
		t.Errorf("迟到的条目污染或切断了新回答 %q", got)
	}
	if names, _ := toolCalls(events); len(names) != 0 {
		t.Error("迟到的工具调用在新轮次里重新开始", names)
	}
	if !slices.ContainsFunc(events, func(ev busEvent) bool {
		tr, ok := ev.Body.(bridgeproto.ToolResultBody)
		return ok && strings.Contains(tr.Text, "旧命令结束")
	}) {
		t.Error("缺少旧轮的后台命令结果")
	}
}

func TestLateUserItemDoesNotConsumeSteer(t *testing.T) {
	turn := &turnState{sid: "s", prevTurnID: "old", seenInitialUserMsg: true, pendingSteers: []*queuedSteer{{sent: true}}}
	b := &bridge{Runtime: bridgekit.NewRuntime(t.Context(), io.Discard), activeTurn: turn}
	b.initBus(io.Discard)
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
	h.sendUserText("u-1", "run tests")
	<-started
	h.waitBus(func(ev busEvent) bool {
		tc, ok := ev.Body.(bridgeproto.ToolCallBody)
		return ok && tc.ToolCallID == "cmd-1"
	})

	getTaskOut := func(reqID, taskID string) (bridgeproto.TaskOutputResult, string) {
		t.Helper()
		resp := h.controlReq(bridgeproto.ControlRequestBody{
			RequestID: reqID,
			Action:    bridgeproto.ControlGetTaskOutput,
			TaskID:    taskID,
		})
		if !resp.OK {
			return bridgeproto.TaskOutputResult{}, resp.Error
		}
		var out bridgeproto.TaskOutputResult
		h.decodeControlResult(resp, &out)
		return out, ""
	}

	// 未知 task_id 返回错误
	if _, errMsg := getTaskOut("r-miss", "no-such-cmd"); errMsg == "" {
		t.Fatal("未知 task_id 应报错")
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
	got, errMsg := getTaskOut("r-1", "cmd-1")
	if errMsg != "" || got.Output != "第一行\n第二行\n" || got.TotalBytes != int64(len("第一行\n第二行\n")) || got.Truncated {
		t.Fatalf("未截断读取异常：%+v err=%q", got, errMsg)
	}

	// 超过 8 KiB 且边界落在多字节 UTF-8 字符中间
	prefix := "第一行\n第二行\n"
	chunk := strings.Repeat("中", 3000) // 9000 bytes
	deltaJSON, _ := json.Marshal(map[string]any{"threadId": "thr-1", "turnId": "t-1", "itemId": "cmd-1", "delta": chunk})
	h.notifyRaw("item/commandExecution/outputDelta", string(deltaJSON))
	wantTotal := int64(len(prefix) + len(chunk))
	waitBytes(wantTotal)
	got, errMsg = getTaskOut("r-2", "cmd-1")
	if errMsg != "" || !got.Truncated || got.TotalBytes != wantTotal {
		t.Fatalf("截断元信息不对：%+v err=%q wantTotal=%d", got, errMsg, wantTotal)
	}
	if len(got.Output) > maxTaskOutputBytes || len(got.Output) < maxTaskOutputBytes-utf8.UTFMax {
		t.Fatalf("尾窗口长度异常：%d", len(got.Output))
	}
	if !utf8.ValidString(got.Output) || !strings.HasSuffix(prefix+chunk, got.Output) {
		t.Fatalf("尾窗口未对齐 UTF-8 边界或非真实尾部")
	}

	// 结束时不带 aggregatedOutput，finishStep 照旧用 outputBuf 兜底
	h.notifyRaw("item/completed", `{"threadId":"thr-1","turnId":"t-1","item":{"type":"commandExecution","id":"cmd-1","command":"go test ./...","status":"completed","exitCode":0}}`)
	ev := h.waitBus(func(ev busEvent) bool {
		tr, ok := ev.Body.(bridgeproto.ToolResultBody)
		return ok && tr.ToolCallID == "cmd-1"
	})
	tr := ev.Body.(bridgeproto.ToolResultBody)
	if !strings.Contains(tr.Text, "第一行") || !strings.Contains(tr.Text, strings.Repeat("中", 100)) {
		t.Fatalf("finishStep 未用完整 outputBuf 兜底")
	}
	if len(tr.Terminals) != 1 || tr.Terminals[0].TerminalID != "cmd-1" || tr.Terminals[0].Running || tr.Terminals[0].ExitCode != nil {
		t.Fatalf("终态 ToolResultBody 应携带收口的 Terminals（exitCode=0 时按 codexitem 契约为 nil），实际=%+v", tr.Terminals)
	}
	if tr.Terminals[0].Output != prefix+chunk {
		t.Fatalf("终态 Terminals[0].Output 未包含完整累积输出：len=%d want=%d", len(tr.Terminals[0].Output), len(prefix+chunk))
	}

	// 轮次结束前仍可读到最终尾输出，轮次结束后返回错误
	if got, errMsg = getTaskOut("r-3", "cmd-1"); errMsg != "" || !got.Truncated || got.TotalBytes != wantTotal {
		t.Fatalf("步骤刚结束时最后一次读取异常：%+v err=%q", got, errMsg)
	}
	h.notifyRaw("turn/completed", turnDone)
	h.waitBus(func(ev busEvent) bool {
		_, ok := ev.Body.(bridgeproto.TurnResultBody)
		return ok
	})
	if _, errMsg = getTaskOut("r-4", "cmd-1"); errMsg == "" {
		t.Fatal("轮次结束后应报错")
	}
}

func TestCommandExitCodeEmitsStructuredResult(t *testing.T) {
	h := newTestHarness(t, RunOptions{Options: bridgekit.Options{Cwd: "/repo"}})
	events := h.runTurn(func() {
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
	for _, ev := range events {
		r.ApplyBusFrame(ev.Frame, ev.Body, ev.Frame.TimestampMs)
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
	if deltaStep := gotSteps["cmd-delta"]; deltaStep == nil || len(deltaStep.Terminals) != 1 || deltaStep.Terminals[0].Running || deltaStep.Terminals[0].Output != "streamed stderr\n" || deltaStep.Terminals[0].ExitCode == nil || *deltaStep.Terminals[0].ExitCode != 4 {
		t.Fatalf("cmd-delta 终态终端块异常：%+v", deltaStep)
	}
}
