package conv

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type fakeAgyQuota struct {
	subscribed bool
	usages     []accounts.Snapshot
}

func (q *fakeAgyQuota) RateLimit(bridgeproto.RateLimitBody) {}
func (q *fakeAgyQuota) ClaimQuery() bool                    { return false }
func (q *fakeAgyQuota) QueryDropped()                       {}
func (q *fakeAgyQuota) Subscribed() bool                    { return q.subscribed }
func (q *fakeAgyQuota) NotifyChanged()                      {}
func (q *fakeAgyQuota) Usage(snap accounts.Snapshot)        { q.usages = append(q.usages, snap) }

func toolOf(d *Deps, name string) *Harness {
	if d.Harnesses == nil {
		d.Harnesses = map[string]*Harness{}
	}
	if d.Harnesses[name] == nil {
		d.Harnesses[name] = &Harness{}
	}
	return d.Harnesses[name]
}

func agyTool(d *Deps) *Harness { return toolOf(d, sessionproto.HarnessAgy) }

func newAgyHarness(t *testing.T, extra func(*Deps)) *harness {
	t.Helper()
	h := &harness{t: t, clients: map[int]*fakeClient{}}
	deps := Deps{
		PublishDelay: 2 * time.Millisecond,
		Host: HostRuntime{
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
			History: func(HistoryRequest) (HistoryResult, error) {
				return HistoryResult{}, nil
			},
		},
	}
	if extra != nil {
		extra(&deps)
	}
	h.m = NewManager(deps, func(client int, msg any) {
		b, _ := json.Marshal(msg)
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

func callConvErr(t *testing.T, h *harness, method string, params map[string]any) error {
	t.Helper()
	params["method"] = method
	b, _ := json.Marshal(params)
	_, err := h.m.Request(1, method, b)
	return err
}

func TestAgyHarnessSwitchBeforeStart(t *testing.T) {
	cmds := NewCommandStore(filepath.Join(t.TempDir(), "commands.json"))
	cmds.RememberFor(sessionproto.HarnessCodex, "/w", json.RawMessage(`[{"name":"compact"}]`))
	cmds.RememberFor(sessionproto.HarnessAgy, "/w", json.RawMessage(`[{"name":"plan"}]`))
	h := newAgyHarness(t, func(d *Deps) {
		d.Store.Commands = cmds
		toolOf(d, sessionproto.HarnessAgy).DefaultMode = func() string { return "auto" }
		toolOf(d, sessionproto.HarnessCodex).DefaultMode = func() string { return "default" }
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	if h.state(1, "harness") != "codex" || !strings.Contains(stringify(h.state(1, "mode")), "default") {
		t.Fatalf("初始状态不对：harness=%v mode=%v", h.state(1, "harness"), h.state(1, "mode"))
	}
	if !strings.Contains(stringify(h.state(1, "commands")), "compact") {
		t.Fatalf("初始命令桶不对：%v", h.state(1, "commands"))
	}

	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": "agy"})
	if h.state(1, "harness") != "agy" || !strings.Contains(stringify(h.state(1, "mode")), "auto") {
		t.Fatalf("切到 agy 后状态不对：harness=%v mode=%v",
			h.state(1, "harness"), h.state(1, "mode"))
	}
	if got := stringify(h.state(1, "commands")); !strings.Contains(got, "plan") || strings.Contains(got, "compact") {
		t.Fatalf("切到 agy 后命令桶未隔离：%s", got)
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	if err := callConvErr(t, h, "conv.harness", map[string]any{"conv": "a", "value": "codex"}); err == nil {
		t.Fatal("对话开始后不应允许再切换引擎")
	}
}

func stringify(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAgyLaunchArgsAndNoClaudeHints(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{
		"conv":    "a",
		"cwd":     "/w",
		"title":   "测试标题",
		"harness": "agy",
		"options": map[string]any{"system_prompt": "遵守规范"},
	})
	h.call(1, "conv.preset", map[string]any{"conv": "a", "model": "gemini-4-pro", "effort": "high", "hint": "额外提示"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "你好"})

	if len(h.starts) != 1 {
		t.Fatalf("启动次数不对：%d", len(h.starts))
	}
	st := h.starts[0]
	if st.Harness != "agy" {
		t.Fatalf("StartOptions.Harness = %q", st.Harness)
	}
	if _, has := st.Env["CLAUDE_CODE_ENABLE_SDK_FILE_CHECKPOINTING"]; has {
		t.Fatalf("agy 不应注入 Claude 文件快照环境变量：%v", st.Env)
	}
	for _, want := range []string{"--cwd", "/w", "--model", "gemini-4-pro", "--effort", "high", "--title", "测试标题", "--append-system-prompt"} {
		if !slices.Contains(st.Args, want) {
			t.Fatalf("缺少启动参数 %q：%v", want, st.Args)
		}
	}
	joined := strings.Join(st.Args, "\n")
	if strings.Contains(joined, "Read tool") || !strings.Contains(joined, "read_file") || !strings.Contains(joined, "遵守规范") || !strings.Contains(joined, "额外提示") {
		t.Fatalf("系统提示拼接不对：%s", joined)
	}
}

func TestAgyUpdateStepsAndRewindDisabled(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "执行计划"})
	c, l := h.conv(1, "a"), h.link(0)
	const sid = "11111111-2222-3333-4444-555555555555"
	h.feed(c, l,
		initLine(sid),
		busOut("agy", bridgeproto.ToolCallBody{
			ToolCallID: "tc-steps", Name: "update_steps",
			RawInput: json.RawMessage(`{"steps":[{"title":"第一步","status":"done"},{"title":"第二步","status":"failed"},{"title":"第三步","status":"skipped"},{"title":"第四步","status":"in_progress"},{"title":"第五步","status":"pending"}]}`),
		}),
		busOut("agy", bridgeproto.ToolResultBody{ToolCallID: "tc-steps", Status: bridgeproto.ToolCompleted, Text: "ok"}),
	)
	h.feed(c, l, answerLines("m2", "全部就绪")...)
	h.feed(c, l, resultOK)

	todos := stringify(h.state(1, "todos"))
	for _, want := range []string{
		`"content":"第一步","key":"step-0","status":"completed"`,
		`"content":"第二步","key":"step-1","status":"failed"`,
		`"content":"第三步","key":"step-2","status":"skipped"`,
		`"content":"第四步","key":"step-3","status":"in_progress"`,
		`"content":"第五步","key":"step-4","status":"pending"`,
	} {
		if !strings.Contains(todos, want) {
			t.Fatalf("update_steps 未还原成清单（缺 %s）：%s", want, todos)
		}
	}
	u := h.item(1, "user", "执行计划")
	a := h.item(1, "answer", "全部就绪")
	if u["forkable"] != true {
		t.Fatalf("agy 最后一轮应标记可分支：u=%v", u)
	}
	uid, _ := u["id"].(string)
	aid, _ := a["id"].(string)
	for _, call := range []struct {
		method string
		params map[string]any
	}{
		{"conv.rewrite", map[string]any{"conv": "a", "target": uid, "text": "改"}},
		{"conv.drop", map[string]any{"conv": "a", "target": uid}},
	} {
		if err := callConvErr(t, h, call.method, call.params); err == nil {
			t.Fatalf("agy 对话调用 %s 应当返回不支持错误", call.method)
		}
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二步"})
	h.feed(c, l, initLine(sid))
	h.feed(c, l, answerLines("m3", "完成")...)
	h.feed(c, l, busOut("agy", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, ForkMessageID: "step-3"}))

	u1 := h.item(1, "user", "执行计划")
	u2 := h.item(1, "user", "第二步")
	a2 := h.item(1, "answer", "完成")
	if u1["forkable"] == true {
		t.Fatalf("agy 无锚点的非最后一轮不应标记可分支：u1=%v", u1)
	}
	if u2["forkable"] != true {
		t.Fatalf("agy 最后一轮应标记可分支：u2=%v", u2)
	}
	if err := callConvErr(t, h, "conv.fork", map[string]any{"conv": "a", "as": "mid-no-anchor", "last": aid}); err == nil {
		t.Fatal("agy 无锚点的中间轮分支应当失败")
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第三步"})
	h.feed(c, l, initLine(sid))
	h.feed(c, l, answerLines("m3b", "第三轮完成")...)
	h.feed(c, l, busOut("agy", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, ForkMessageID: "step-5"}))

	u2 = h.item(1, "user", "第二步")
	a3 := h.item(1, "answer", "第三轮完成")
	if u2["forkable"] != true {
		t.Fatalf("agy 带锚点的中间轮应标记可分支：u2=%v", u2)
	}
	h.call(1, "conv.fork", map[string]any{"conv": "a", "as": "mid", "last": a2["id"]})
	mid := h.conv(1, "mid")
	h.call(1, "conv.send", map[string]any{"conv": "mid", "text": "从中间轮接着问"})
	if len(h.starts) != 2 {
		t.Fatalf("中间轮分支启动次数不对：%d", len(h.starts))
	}
	if args := strings.Join(h.starts[1].Args, " "); !strings.Contains(args, "--resume "+sid+" --fork-session --fork-message-id step-3") {
		t.Fatalf("agy 中间轮分支参数缺 --fork-message-id：%s", args)
	}
	midLink := h.link(1)
	if n := len(midLink.lines("control_request/rewind_conversation")); n != 0 {
		t.Fatalf("agy 中间轮分支不应发 rewind_conversation，发了 %d 次", n)
	}
	const midSID = "33333333-4444-5555-6666-777777777777"
	h.feed(mid, midLink, initLine(midSID))
	h.feed(mid, midLink, answerLines("m-mid", "中间轮分支回答")...)
	h.feed(mid, midLink, busOut("agy", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted, ForkMessageID: "step-5"}))
	if h.clientState(1, "mid")["session"] != midSID || mid.forkSource != sid {
		t.Fatalf("中间轮分支拿到新会话号不对：session=%v forkSource=%q", h.clientState(1, "mid")["session"], mid.forkSource)
	}

	h.call(1, "conv.fork", map[string]any{"conv": "a", "as": "b", "last": a3["id"]})
	b := h.conv(1, "b")
	if h.clientState(1, "b")["harness"] != "agy" {
		t.Fatalf("分支对话未继承 agy 引擎：%v", h.clientState(1, "b")["harness"])
	}
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "分支里接着问"})
	if len(h.starts) != 3 {
		t.Fatalf("启动次数不对：%d", len(h.starts))
	}
	st := h.starts[2]
	if st.Harness != "agy" {
		t.Fatalf("分支启动引擎 = %q，应为 agy", st.Harness)
	}
	if args := strings.Join(st.Args, " "); !strings.Contains(args, "--resume "+sid+" --fork-session") || strings.Contains(args, "--fork-message-id") {
		t.Fatalf("agy 最后一轮分支启动参数不对：%s", args)
	}
	bl := h.link(2)
	if n := len(bl.lines("control_request/rewind_conversation")); n != 0 {
		t.Fatalf("agy 分支不应发 rewind_conversation，发了 %d 次", n)
	}
	const sid2 = "22222222-3333-4444-5555-666666666666"
	h.feed(b, bl, initLine(sid2))
	h.feed(b, bl, answerLines("m4", "分支回答")...)
	h.feed(b, bl, resultOK)
	if h.clientState(1, "b")["session"] != sid2 || b.forkSource != sid {
		t.Fatalf("分支拿到新会话号不对：session=%v forkSource=%q", h.clientState(1, "b")["session"], b.forkSource)
	}
	bl.emit(host.Exit{Code: 0})
	h.settle(b)
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "再问"})
	if args := strings.Join(h.starts[3].Args, " "); !strings.Contains(args, "--resume "+sid2) || strings.Contains(args, "--fork-session") {
		t.Fatalf("分支重连参数不对：%s", args)
	}
}

func TestAgyStepInjectNonCancellableAndInterruptUpgrade(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一问"})
	c, l := h.conv(1, "a"), h.link(0)
	initReqs := l.lines("control_request/initialize")
	if len(initReqs) == 0 {
		t.Fatal("未发出 initialize 控制请求")
	}
	initReqID := initReqs[0]["request_id"].(string)
	h.respond(c, l, initReqID, `{"capabilities":["step_inject_non_cancellable_v1"]}`, "")

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "插话一"})
	queued := h.state(1, "queued").([]any)
	if len(queued) != 1 {
		t.Fatalf("queued=%v", queued)
	}
	q0 := queued[0].(map[string]any)
	if q0["wait_mode"] != "after_step" || q0["can_cancel"] != false {
		t.Fatalf("agy after_step 应标记 can_cancel=false：%v", q0)
	}
	h.call(1, "conv.cancel", map[string]any{"conv": "a", "uuid": q0["uuid"], "recall": true})
	if len(l.lines("control_request/cancel_async_message")) != 0 {
		t.Fatal("can_cancel=false 的消息不应发 cancel_async_message")
	}

	h.call(1, "conv.steer", map[string]any{"conv": "a"})
	reqs := l.lines("control_request/interrupt")
	if len(reqs) != 1 || reqs[0]["request"].(map[string]any)["cancel_queued"] != true {
		t.Fatalf("steer 应发 cancel_queued=true 的 interrupt：%v", reqs)
	}
	h.feed(c, l, resultOK)
	got := h.texts(1)
	if !slices.Contains(got, "notice:已打断，先处理插话") || !slices.Contains(got, "user:插话一") {
		t.Fatalf("打断重发结果不对：%v", got)
	}
}

func TestAgyAutoDetectSessionAndDirectQuota(t *testing.T) {
	const sid = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	q := &fakeAgyQuota{subscribed: true}
	queried := 0
	h := newAgyHarness(t, func(d *Deps) {
		d.Store.SessionHarness = func(s, _ string) string {
			if s == sid {
				return sessionproto.HarnessAgy
			}
			return sessionproto.HarnessCodex
		}
		agyTool(d).Quota = q
		agyTool(d).QueryQuota = func() (*accounts.Snapshot, error) {
			queried++
			return &accounts.Snapshot{Subscription: "antigravity", Windows: []accounts.Window{}}, nil
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": sid, "cwd": "/w"})
	if h.state(1, "harness") != "agy" {
		t.Fatalf("未自动识别已有 agy 会话：%v", h.state(1, "harness"))
	}
	h.call(1, "conv.quota", map[string]any{"conv": "a"})
	if queried != 1 || len(q.usages) != 1 {
		t.Fatalf("无进程时 conv.quota 未走直接查询：queried=%d usages=%v", queried, q.usages)
	}
}

func TestAgyModelSwitchClearsIncompatibleEffort(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	_, initReqID := lastRequest(t, l, "initialize")
	h.respond(c, l, initReqID, `{"models":[`+
		`{"value":"gemini-4-neon","display_name":"Gemini 4 Neon","supports_effort":true,"supported_effort_levels":["low","medium","high","xhigh"]},`+
		`{"value":"claude-opus-5-5","display_name":"Claude Opus 5.5","supports_effort":true,"supported_effort_levels":["low","medium","high"]},`+
		`{"value":"gemini-pro-orchestrator-neon","display_name":"Orchestrator (Neon)","supports_effort":false,"supported_effort_levels":[]}`+
		`]}`, "")
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "xhigh"})
	if h.state(1, "effort") != "xhigh" {
		t.Fatalf("设置 xhigh 后 effort=%v", h.state(1, "effort"))
	}

	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "claude-opus-5-5"})
	if h.state(1, "effort") != nil {
		t.Fatalf("切到不支持 xhigh 的模型后 effort 应清空：%v", h.state(1, "effort"))
	}

	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "high"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-pro-orchestrator-neon"})
	if h.state(1, "effort") != nil {
		t.Fatalf("切到不可调模型后 effort 应清空：%v", h.state(1, "effort"))
	}
}

func TestAgyHarnessSwitchClearsModelAndEffort(t *testing.T) {
	codexModels := json.RawMessage(`[{"value":"gpt-5.4","displayName":"GPT 5.4"}]`)
	agyModels := json.RawMessage(`[{"value":"gemini-4-neon","displayName":"Gemini 4 Neon"}]`)
	h := newAgyHarness(t, func(d *Deps) {
		toolOf(d, sessionproto.HarnessCodex).DefaultMode = func() string { return "default" }
		toolOf(d, sessionproto.HarnessAgy).DefaultMode = func() string { return "auto" }
		toolOf(d, sessionproto.HarnessCodex).CachedModels = func() json.RawMessage { return codexModels }
		toolOf(d, sessionproto.HarnessAgy).CachedModels = func() json.RawMessage { return agyModels }
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex"})
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "full-access"})
	h.call(1, "conv.set_agent", map[string]any{"conv": "a", "value": "reviewer"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gpt-5.4"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "high"})

	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": "agy"})
	if h.state(1, "model") != nil || h.state(1, "effort") != nil || h.state(1, "agent") != nil {
		t.Fatalf("切到 agy 后 model/effort/agent 应清空：model=%v effort=%v agent=%v",
			h.state(1, "model"), h.state(1, "effort"), h.state(1, "agent"))
	}
	if mode := stringify(h.state(1, "mode")); !strings.Contains(mode, `"user":""`) || !strings.Contains(mode, `"shown":"auto"`) {
		t.Fatalf("切到 agy 后 modes.user 应清空并回落到 agy 默认模式：%s", mode)
	}
	if models := stringify(h.state(1, "models")); !strings.Contains(models, "gemini-4-neon") || strings.Contains(models, "gpt-5.4") {
		t.Fatalf("切到 agy 后未重载缓存模型：%s", models)
	}

	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
	h.call(1, "conv.set_agent", map[string]any{"conv": "a", "value": "planner"})
	h.call(1, "conv.set_sandbox", map[string]any{"conv": "a", "sandbox": true})
	h.call(1, "conv.set_allow_all", map[string]any{"conv": "a", "allow_all": true})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon"})
	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "xhigh"})

	h.call(1, "conv.harness", map[string]any{"conv": "a", "value": "codex"})
	if h.state(1, "model") != nil || h.state(1, "effort") != nil || h.state(1, "agent") != nil || h.state(1, "sandbox") != false {
		t.Fatalf("切回 codex 后 model/effort/agent/sandbox 应清空：model=%v effort=%v agent=%v sandbox=%v",
			h.state(1, "model"), h.state(1, "effort"), h.state(1, "agent"), h.state(1, "sandbox"))
	}
	if mode := stringify(h.state(1, "mode")); !strings.Contains(mode, `"user":""`) || !strings.Contains(mode, `"shown":"default"`) {
		t.Fatalf("切回 codex 后 modes.user 应清空并回落到 codex 默认模式：%s", mode)
	}
	if models := stringify(h.state(1, "models")); !strings.Contains(models, "gpt-5.4") || strings.Contains(models, "gemini-4-neon") {
		t.Fatalf("切回 codex 后未重载缓存模型：%s", models)
	}
}

func TestAgyStepStatus(t *testing.T) {
	cases := map[string]string{
		"done":        sessionproto.TodoCompleted,
		"skipped":     sessionproto.TodoSkipped,
		"failed":      sessionproto.TodoFailed,
		"cancelled":   sessionproto.TodoCancelled,
		"completed":   sessionproto.TodoCompleted,
		"in_progress": sessionproto.TodoInProgress,
		"pending":     sessionproto.TodoPending,
		"":            sessionproto.TodoPending,
	}
	for in, want := range cases {
		if got := agyStepStatus(in); got != want {
			t.Errorf("agyStepStatus(%q) = %q，应为 %q", in, got, want)
		}
	}
}

func TestAgyHistoryFoldsThinkingIntoWorkGroup(t *testing.T) {
	events := []HistoryEvent{
		histUser("u-0", "检查构建"),
		{
			Type: "assistant",
			Message: &transcript.Message{
				ID:    "a-1",
				Model: "gemini-4-neon-medium",
				Content: transcript.Content{Blocks: []transcript.Block{
					{Type: "thinking", Thinking: "Target tests passed successfully. Shifting focus to the next module.", Fold: true},
					{Type: "text", Text: "测试全部通过，开始检查下一模块。"},
					{Type: "tool_use", ID: "call-1", Name: "read_file", Input: json.RawMessage(`{"Path":"README.md"}`)},
				}},
			},
		},
		histToolResult("call-1", "ok", false, ""),
	}
	read := readHistoryWithLedger(HistoryResult{Events: events}, "/tmp/transcript.jsonl", "", "h-", false, nil)
	var sawWorkThinking, sawAnswer bool
	for _, it := range read.reducer.Items {
		if it.Kind == transcript.KindThought {
			t.Fatalf("agy 历史不应产出顶层 KindThought：%#v", it)
		}
		if it.Kind == transcript.KindWork {
			for _, st := range it.Steps {
				if st.Kind == transcript.StepThinking && strings.Contains(st.Text, "Target tests passed successfully.") {
					sawWorkThinking = true
				}
			}
		}
		if it.Kind == transcript.KindAnswer && it.Text == "测试全部通过，开始检查下一模块。" {
			sawAnswer = true
		}
	}
	if !sawWorkThinking || !sawAnswer {
		t.Fatalf("期望思考折入工作组且中文进度为正文：workThinking=%v answer=%v items=%#v", sawWorkThinking, sawAnswer, read.reducer.Items)
	}
}

func TestAgyOpenSeedsCachedModelsInInitialState(t *testing.T) {
	cached := json.RawMessage(`[{"value":"gemini-4-neon","displayName":"Gemini 4 Neon","supportsEffort":true}]`)
	h := newAgyHarness(t, func(d *Deps) {
		d.Harnesses = map[string]*Harness{
			sessionproto.HarnessAgy: {
				CachedModels: func() json.RawMessage { return cached },
			},
		}
	})
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.settle(h.conv(1, "a"))
	raw, err := json.Marshal(h.client(1).state["models"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"displayName":"Gemini 4 Neon"`) {
		t.Fatalf("初始 conv.state 未携带缓存模型显示名：%s", string(raw))
	}
}

func TestAgyModelSupportedEffortsVariantAndOrchestratorAndConversationResetUsage(t *testing.T) {
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})

	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "high"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-pro-orchestrator-neon"})
	if h.state(1, "effort") != nil {
		t.Fatalf("未拉取模型清单时切到 Orchestrator 也应清空 effort：%v", h.state(1, "effort"))
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "开始"})
	c, l := h.conv(1, "a"), h.link(0)
	initReqs := l.lines("control_request/initialize")
	if len(initReqs) == 0 {
		t.Fatal("未找到 initialize 请求")
	}
	initReqID := initReqs[0]["request_id"].(string)
	h.respond(c, l, initReqID, `{"current_model":"gemini-4-neon","models":[`+
		`{"value":"gemini-4-neon","display_name":"Gemini 4 Neon","supports_effort":true,"supported_effort_levels":["low","medium","high","xhigh"]},`+
		`{"value":"claude-opus-5-5","display_name":"Claude Opus 5.5","supports_effort":true,"supported_effort_levels":["low","medium","high"]}`+
		`]}`, "")
	if h.state(1, "reported_model") != "gemini-4-neon" {
		t.Fatalf("initialize current_model 未更新 reported_model：%v", h.state(1, "reported_model"))
	}

	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "xhigh"})
	flagBefore := len(l.lines("control_request/apply_flag_settings"))
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "claude-opus-5-5-high"})
	if h.state(1, "effort") != nil {
		t.Fatalf("切到不支持 xhigh 的变体模型 ID 时应清空 xhigh：%v", h.state(1, "effort"))
	}
	flags := l.lines("control_request/apply_flag_settings")
	if len(flags) != flagBefore+1 {
		t.Fatalf("切换模型清空 effort 后应下发 apply_flag_settings，实际数=%d", len(flags)-flagBefore)
	}
	if req, _ := flags[len(flags)-1]["request"].(map[string]any); req != nil {
		if v, exists := req["effort_level"]; !exists || v != "" {
			t.Fatalf("清空 effort 的 apply_flag_settings 应携带 effort_level:\"\"，实际=%v", req)
		}
	}

	setModelReqs := l.lines("control_request/set_model")
	setModelReqID := setModelReqs[len(setModelReqs)-1]["request_id"].(string)
	flagBeforeRollback := len(l.lines("control_request/apply_flag_settings"))
	h.respond(c, l, setModelReqID, "", "switch denied")
	if h.state(1, "effort") != "xhigh" {
		t.Fatalf("set_model 失败后应回滚 effort 为 xhigh：%v", h.state(1, "effort"))
	}
	flagsAfterRollback := l.lines("control_request/apply_flag_settings")
	if len(flagsAfterRollback) != flagBeforeRollback+1 {
		t.Fatalf("set_model 失败回滚 effort 时应补发 apply_flag_settings，实际数=%d", len(flagsAfterRollback)-flagBeforeRollback)
	}
	if req, _ := flagsAfterRollback[len(flagsAfterRollback)-1]["request"].(map[string]any); req != nil {
		if req["effort_level"] != "xhigh" {
			t.Fatalf("回滚 apply_flag_settings 应恢复 effort_level=xhigh，实际=%v", req)
		}
	}

	h.call(1, "conv.effort", map[string]any{"conv": "a", "value": "medium"})
	h.call(1, "conv.model", map[string]any{"conv": "a", "value": "gemini-4-neon-xhigh"})
	if h.state(1, "effort") != "medium" {
		t.Fatalf("切到支持 medium 的变体模型 ID 时应保留 medium：%v", h.state(1, "effort"))
	}

	cuBefore := len(l.lines("control_request/get_context_usage"))
	gsBefore := len(l.lines("control_request/get_settings"))
	h.feed(c, l, busOut("agy", bridgeproto.ConversationResetBody{NewSessionID: "new-sid-after-clear"}))
	if cuAfter := len(l.lines("control_request/get_context_usage")); cuAfter != cuBefore+1 {
		t.Fatalf("conversation_reset 后 get_context_usage 请求数 = %d，want %d", cuAfter, cuBefore+1)
	}
	if gsAfter := len(l.lines("control_request/get_settings")); gsAfter != gsBefore+1 {
		t.Fatalf("conversation_reset 后 get_settings 请求数 = %d，want %d", gsAfter, gsBefore+1)
	}
}

func TestAgyDropAnsweredPromptsScopedByAgentID(t *testing.T) {
	const childID = "11111111-2222-3333-4444-555555555555"
	h := newAgyHarness(t, nil)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "go"})
	l := h.link(0)
	h.feed(c, l, initLine("aaaaaaaa-1111-2222-3333-444444444444"))

	// 主会话与子会话同时挂起同名裸 ToolCallID 的待确认请求。
	h.feed(c, l, busOut("agy", bridgeproto.PermissionRequestBody{
		RequestID:  "req-main",
		ToolCallID: "bare-call-1",
		ToolName:   "run_command",
		Input:      json.RawMessage(`{"CommandLine":"echo main"}`),
	}))
	h.feed(c, l, busOut("agy", bridgeproto.PermissionRequestBody{
		RequestID:  "req-child",
		ToolCallID: "bare-call-1",
		ToolName:   "ask_question",
		AgentID:    childID,
		Input:      json.RawMessage(`{"questions":[]}`),
	}))
	if len(c.prompts) != 2 {
		t.Fatalf("初始 prompts = %d, want 2", len(c.prompts))
	}

	// 主会话工具完成（ParentAgentID == ""），只应清掉 req-main，保留子会话 req-child。
	h.feed(c, l, busOut("agy", bridgeproto.ToolResultBody{
		ToolCallID: "bare-call-1",
		Content:    []bridgeproto.ToolContentBlock{{Type: "text", Text: "main ok"}},
	}))
	if len(c.prompts) != 1 || c.prompts[0].RequestID != "req-child" {
		t.Fatalf("主会话 tool_result 不得误清子会话同名待确认项：%#v", c.prompts)
	}

	// 子会话工具完成（ParentAgentID == childID），应精确清掉 req-child。
	childResult, err := bridgeproto.EncodeFrame(
		bridgeproto.Header{Harness: bridgeproto.HarnessAgy, Direction: bridgeproto.DirOut, ParentAgentID: childID},
		bridgeproto.ToolResultBody{
			ToolCallID: childID + ":bare-call-1",
			Content:    []bridgeproto.ToolContentBlock{{Type: "text", Text: "child ok"}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	h.feed(c, l, string(childResult))
	if len(c.prompts) != 0 {
		t.Fatalf("子会话 tool_result 应清掉子会话待确认项，剩余 %#v", c.prompts)
	}
}
