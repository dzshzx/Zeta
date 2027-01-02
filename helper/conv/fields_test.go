package conv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (k *fakeClock) Now() time.Time { k.mu.Lock(); defer k.mu.Unlock(); return k.now }

func (k *fakeClock) set(ms int64) { k.mu.Lock(); k.now = time.UnixMilli(ms); k.mu.Unlock() }

func (h *harness) msgCount(client int) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.client(client).msgs)
}

func (h *harness) msgsSince(client, n int) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.client(client).msgs[n:])
}

func TestLastActivity(t *testing.T) {
	h := newHarness(t)
	clock := &fakeClock{}
	h.m.deps.Now = clock.Now
	clock.set(10_500)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	if got := h.state(1, "last_activity"); got != float64(10_000) {
		t.Fatalf("发出消息后：%v", got)
	}
	clock.set(13_100)
	h.feed(c, l, initLine("s1"), busOut("agy", bridgeproto.PromptCancelBody{RequestID: "nobody"}))
	if got := h.state(1, "last_activity"); got != float64(10_000) {
		t.Fatalf("没改列表的输出：%v", got)
	}
	clock.set(14_200)
	lines := answerLines("m1", "回答")
	h.feed(c, l, lines[:2]...)
	if got := h.state(1, "last_activity"); got != float64(14_000) {
		t.Fatalf("流式输出：%v", got)
	}
	clock.set(14_900)
	before := h.msgCount(1)
	h.feed(c, l, lines[2])
	for _, m := range h.msgsSince(1, before) {
		if m["type"] == "conv.state" && m["last_activity"] != nil {
			t.Fatalf("同一秒里又推了 last_activity：%v", m)
		}
	}
	clock.set(31_700)
	h.feed(c, l, busOut("agy", bridgeproto.NoticeBody{Subtype: "api_retry", Attempt: 2}))
	if got := h.state(1, "last_activity"); got != float64(31_000) || h.state(1, "status") != "请求出错，正在重试（第 2 次）" {
		t.Fatalf("重试：%v，%v", got, h.state(1, "status"))
	}
	if code, args := h.state(1, "status_code"), h.state(1, "status_args"); code != "statusRetrying" ||
		(locales.Msg{Key: code.(string), Args: args.(map[string]any)}).In("en") != "Request failed, retrying (attempt 2)" {
		t.Fatalf("重试的种类码：%v %v", code, args)
	}
	clock.set(40_000)
	h.feed(c, l, busOut("agy", bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusCompacting}))
	if got := h.state(1, "last_activity"); got != float64(40_000) {
		t.Fatalf("压缩：%v", got)
	}
}

func TestPromptAgentLabel(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "查一下"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"),
		busOut("agy", bridgeproto.AssistantMessageBody{
			MessageID: "m1",
			Blocks: []bridgeproto.ContentBlock{{
				Type:     "tool_use",
				ToolID:   "toolu_a",
				ToolName: "invoke_subagent",
				Input:    json.RawMessage(`{"description":"查资料","prompt":"去查"}`),
			}},
		}),
		busOut("agy", bridgeproto.TaskStartedBody{TaskID: "ag1", ToolUseID: "toolu_a", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "查资料"}),
		busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "r1", ToolName: "run_command", ToolCallID: "s1", AgentID: "ag1", Input: json.RawMessage(`{"CommandLine":"ls"}`)}),
		busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "r2", ToolName: "run_command", ToolCallID: "s2", AgentID: "ag-unknown", Input: json.RawMessage(`{"CommandLine":"pwd"}`)}),
		busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "r3", ToolName: "run_command", ToolCallID: "m2", Input: json.RawMessage(`{"CommandLine":"id"}`)}),
	)
	prompts, _ := h.state(1, "prompts").([]any)
	var labels []any
	for _, p := range prompts {
		labels = append(labels, p.(map[string]any)["agent_label"])
	}
	if want := []any{"查资料", "后台子代理", nil}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("叫法：%v", labels)
	}
}

func TestShownModeAndModelFromSession(t *testing.T) {
	h := newHarness(t)
	toolOf(&h.m.deps, sessionproto.HarnessAgy).DefaultMode = func() string { return "acceptEdits" }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	mode := func(client int) map[string]any { return h.state(client, "mode").(map[string]any) }
	if m := mode(1); m["shown"] != "acceptEdits" || m["user"] != "" {
		t.Fatalf("没选过：%v", m)
	}
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
	h.settle(h.conv(1, "a"))
	if m := mode(1); m["shown"] != "plan" || m["user"] != "plan" {
		t.Fatalf("选了以后：%v", m)
	}
	if h.state(1, "model_from_session") != false {
		t.Fatal("新对话的模型不是会话记录定的")
	}

	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s9", "cwd": "/w"})
	b := h.conv(2, "b")
	if h.state(2, "model_from_session") != true {
		t.Fatal("接着已有会话、没指定模型时应由会话记录定")
	}
	h.call(2, "conv.model", map[string]any{"conv": "b", "value": "gemini-x"})
	h.settle(b)
	if h.state(2, "model_from_session") != false {
		t.Fatal("指定了模型还算会话记录定的")
	}
	h.call(2, "conv.model", map[string]any{"conv": "b", "value": nil})
	h.settle(b)
	if h.state(2, "model_from_session") != false || h.state(2, "model") != "default" {
		t.Fatalf("选回默认：%v，%v", h.state(2, "model_from_session"), h.state(2, "model"))
	}
}

type renamer struct {
	mu    sync.Mutex
	calls []string
	fail  error
}

func (r *renamer) rename(file, title string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil {
		return "", r.fail
	}
	r.calls = append(r.calls, file+"="+title)
	return "写下的" + title, nil
}

func TestRenameKeepsUserTitle(t *testing.T) {
	h := newHarness(t)
	names := &renamer{}
	h.m.deps.Store.Rename = names.rename
	h.m.deps.Store.SessionFile = func(session string) string { return "/p/" + session + ".jsonl" }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "codex", "options": map[string]any{"auto_title": true}})
	if _, err := h.conv(1, "a").startRename("早了"); !errors.Is(err, errRenameNoSession) {
		t.Fatalf("没有会话号时改名：%v", err)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "帮我写一个排序函数，要稳定排序"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "好的，这是一个稳定的归并排序")...)
	h.feed(c, l, resultOK)
	_, titleID := lastRequest(t, l, "generate_session_title")

	go func() {
		_, rid := waitRequest(t, l, "rename_session", 1)
		h.respond(c, l, rid, "{}", "")
	}()
	if _, handled, err := h.m.RenameSession("s1", "排序"); !handled || err != nil {
		t.Fatalf("RenameSession: handled=%v err=%v", handled, err)
	}
	h.settle(c)
	if h.state(1, "title") != "排序" {
		t.Fatalf("改名：%v，标题 %v", names.calls, h.state(1, "title"))
	}
	if req, _ := lastRequest(t, l, "rename_session"); req["title"] != "排序" || req["target_session_id"] != "s1" {
		t.Fatalf("请桥接改名：%v", req)
	}
	h.respond(c, l, titleID, `{"title":"自动起的"}`, "")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "再加上测试用例，覆盖空数组"})
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m2", "测试用例如下，含空数组")...)
	h.feed(c, l, resultOK)
	if n := len(l.lines("control_request/generate_session_title")); n != 1 || h.state(1, "title") != "排序" {
		t.Fatalf("起标题请求 %d 个，标题 %v", n, h.state(1, "title"))
	}

	go func() {
		_, rid := waitRequest(t, l, "rename_session", 2)
		h.respond(c, l, rid, "", "写不进")
	}()
	if _, _, err := h.m.RenameSession("s1", "另一个"); err == nil {
		t.Fatal("写不成也答成了")
	}
	h.settle(c)
	if h.state(1, "title") != "排序" {
		t.Fatalf("写不成标题却变了：%v", h.state(1, "title"))
	}
}

func TestKeepUserMode(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	var kept []string
	missing := true
	h.m.deps.Host.UpdateMeta = func(key string, patch host.MetaPatch) error {
		mu.Lock()
		defer mu.Unlock()
		if missing {
			return fs.ErrNotExist
		}
		if patch.UserMode != nil {
			kept = append(kept, key+"="+*patch.UserMode)
		}
		return nil
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "plan"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	mu.Lock()
	missing = false
	mu.Unlock()
	h.feed(c, l, initLine("s1"), resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时任务", "mode": "acceptEdits"})
	h.feed(c, l, initLine("s1"), resultOK)
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": "default"})
	h.settle(c)
	mu.Lock()
	defer mu.Unlock()
	if want := []string{l.key + "=plan", l.key + "=default"}; !reflect.DeepEqual(kept, want) {
		t.Fatalf("记下的：%v", kept)
	}
}

// 升级前起的 Codex 进程不认现在的模式写法：权限没变就接着用它，要换时收掉它、续上会话起新的，不把新写法发给它。
func TestAdoptRestartsOldCodexProcessToChangeMode(t *testing.T) {
	const review, readOnly = "approval_policy=on-request,approvals_reviewer=auto_review", "sandbox_mode=read-only"
	h := newHarness(t)
	h.m.Adopt([]Hosted{{Key: "k1", Session: "s1", File: "/s1.jsonl", Cwd: "/w", Harness: sessionproto.HarnessCodex,
		Busy: true, Mode: "full-auto", UserMode: "full-auto"}})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	c := h.conv(1, "a")
	waitProcess(t, h, c)
	if mode := h.state(1, "mode").(map[string]any); mode["user"] != review || mode["process"] != review || mode["shown"] != review {
		t.Fatalf("权限模式：%v", mode)
	}
	old := linkOf(t, h, "k1")
	h.feed(c, old, resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	if len(h.starts) != 0 || old.stopped {
		t.Fatal("权限没变不该重起进程")
	}
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": readOnly})
	h.feed(c, old, resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "只读地看看"})
	if !old.stopped || len(h.starts) != 1 {
		t.Fatalf("旧进程收掉=%v，新起 %d 个", old.stopped, len(h.starts))
	}
	if start := h.starts[0]; !start.Replace(host.Snapshot{Mode: "full-auto"}) || !slices.Contains(start.Args, readOnly) || !slices.Contains(start.Args, "s1") {
		t.Fatalf("新进程：%+v", start)
	}
	old.mu.Lock()
	defer old.mu.Unlock()
	for _, line := range old.sent {
		if strings.Contains(string(line), "set_permission_mode") {
			t.Fatalf("不该向旧进程切模式：%s", line)
		}
	}
}

// 旧进程忙着时换了权限：排到整轮结束后的消息不能还在旧进程里按旧权限跑，这一轮结束就换进程，消息交给新的。
func TestAdoptRestartsOldCodexProcessBeforeHeldTurn(t *testing.T) {
	const readOnly = "sandbox_mode=read-only"
	h := newHarness(t)
	h.m.Adopt([]Hosted{{Key: "k1", Session: "s1", File: "/s1.jsonl", Cwd: "/w", Harness: sessionproto.HarnessCodex,
		Busy: true, Mode: "danger-full-access", UserMode: "danger-full-access"}})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	c := h.conv(1, "a")
	waitProcess(t, h, c)
	old := linkOf(t, h, "k1")
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": readOnly})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "只读地看看", "busy_mode": sessionproto.BusySendAfterTurn})
	if old.stopped || len(h.starts) != 0 {
		t.Fatal("这一轮还没结束，不该动旧进程")
	}
	h.feed(c, old, resultOK)
	if !old.stopped || len(h.starts) != 1 || !slices.Contains(h.starts[0].Args, readOnly) {
		t.Fatalf("旧进程收掉=%v，新起的：%+v", old.stopped, h.starts)
	}
	sent := func(l *fakeLink) string {
		l.mu.Lock()
		defer l.mu.Unlock()
		return string(bytes.Join(l.sent, []byte("\n")))
	}
	if strings.Contains(sent(old), "只读地看看") || !strings.Contains(sent(linkOf(t, h, h.starts[0].Key)), "只读地看看") {
		t.Fatal("暂扣的消息应交给新进程")
	}
	if busy := h.state(1, "busy"); busy != true {
		t.Fatalf("新一轮应在进行：busy=%v", busy)
	}
}

// 闲着的旧进程核心起来时不接，发消息时才按会话号接回：同样要认出来，权限变了就换进程，没变就接着用、之后要换时再换。
func TestStartRecognizesIdleOldCodexProcess(t *testing.T) {
	const readOnly = "sandbox_mode=read-only"
	open := func(t *testing.T, mode string) (*harness, func() bool) {
		h := newHarness(t)
		start, replaced := h.m.deps.Host.Start, false
		h.m.deps.Host.Start = func(o host.StartOptions) (Link, error) {
			replaced = o.Replace(host.Snapshot{Mode: "danger-full-access"})
			return start(o)
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w", "harness": sessionproto.HarnessCodex})
		h.call(1, "conv.mode", map[string]any{"conv": "a", "value": mode})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "看看"})
		return h, func() bool { return replaced }
	}
	if _, replaced := open(t, readOnly); !replaced() {
		t.Fatal("权限变了，不该接着用旧进程")
	}
	h, replaced := open(t, "danger-full-access")
	if replaced() {
		t.Fatal("权限没变，应接着用旧进程")
	}
	c, old := h.conv(1, "a"), linkOf(t, h, h.starts[0].Key)
	h.feed(c, old, resultOK)
	h.call(1, "conv.mode", map[string]any{"conv": "a", "value": readOnly})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "只读地看看"})
	if !old.stopped || len(h.starts) != 2 {
		t.Fatalf("接回的旧进程换权限时应重起：收掉=%v，起了 %d 个", old.stopped, len(h.starts))
	}
}

func TestAdoptRestoresUserModeAndAgentLabel(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	var kept []string
	h.m.deps.Host.UpdateMeta = func(key string, patch host.MetaPatch) error {
		if patch.UserMode != nil {
			mu.Lock()
			kept = append(kept, key+"="+*patch.UserMode)
			mu.Unlock()
		}
		return nil
	}
	toolOf(&h.m.deps, sessionproto.HarnessAgy).DefaultMode = func() string { return "default" }
	h.history = HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "跑一下测试"),
			histToolUse("m1", "toolu_a", "invoke_subagent", `{"description":"跑测试"}`),
		},
	}
	started := host.TaskEvent{Raw: json.RawMessage(busOut("agy", bridgeproto.TaskStartedBody{TaskID: "ag1", ToolUseID: "toolu_a", TaskType: bridgeproto.TaskTypeLocalAgent, Description: "跑测试"}))}
	pending := json.RawMessage(busOut("agy", bridgeproto.PermissionRequestBody{RequestID: "p1", ToolName: "run_command", ToolCallID: "s1", AgentID: "ag1", Input: json.RawMessage(`{"CommandLine":"ls"}`)}))
	h.m.Adopt([]Hosted{{Key: "k1", Harness: sessionproto.HarnessAgy, Session: "s1", File: "/s1.jsonl", Cwd: "/w", Lines: 4, Mode: "acceptEdits", UserMode: "plan",
		Pending: []json.RawMessage{pending}, Tasks: 1, TaskEvents: []host.TaskEvent{started}}})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	waitProcess(t, h, c)
	mode := h.state(1, "mode").(map[string]any)
	if mode["user"] != "plan" || mode["process"] != "acceptEdits" || mode["shown"] != "plan" {
		t.Fatalf("权限模式：%v", mode)
	}
	prompts, _ := h.state(1, "prompts").([]any)
	if len(prompts) != 1 || prompts[0].(map[string]any)["agent_label"] != "跑测试" {
		t.Fatalf("确认：%v", prompts)
	}
	h.call(1, "conv.answer", map[string]any{"conv": "a", "request_id": "p1", "reply": map[string]any{"kind": "allow"}})
	l := linkOf(t, h, "k1")
	h.feed(c, l, resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	if req, _ := lastRequest(t, l, "set_permission_mode"); req["mode"] != "plan" {
		t.Fatalf("切的模式：%v", req)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(kept) != 0 {
		t.Fatalf("接回时又写了一遍：%v", kept)
	}
}

func TestKeepDeviceOfTheLastSender(t *testing.T) {
	h := newHarness(t)
	var mu sync.Mutex
	var kept []string
	missing := true
	h.m.deps.Coord.ClientDevice = func(client int) Device {
		return map[int]Device{1: {Name: "phone"}, 2: {Local: true}}[client]
	}
	h.m.deps.Host.UpdateMeta = func(key string, patch host.MetaPatch) error {
		mu.Lock()
		defer mu.Unlock()
		if missing {
			return fs.ErrNotExist
		}
		if patch.Client != nil {
			kept = append(kept, fmt.Sprintf("%s=%s/%v", key, patch.Client.Name, patch.Client.Local))
		}
		return nil
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	mu.Lock()
	missing = false
	mu.Unlock()
	h.feed(c, l, initLine("s1"), resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, l, initLine("s1"), resultOK)
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s1", "cwd": "/w"})
	h.call(2, "conv.send", map[string]any{"conv": "b", "text": "三"})
	h.feed(c, l, initLine("s1"), resultOK)
	h.call(3, "conv.open", map[string]any{"conv": "c", "session": "s1", "cwd": "/w"})
	h.call(3, "conv.send", map[string]any{"conv": "c", "text": "四"})
	h.settle(c)
	mu.Lock()
	defer mu.Unlock()
	if want := []string{l.key + "=phone/false", l.key + "=/true", l.key + "=/false"}; !reflect.DeepEqual(kept, want) {
		t.Fatalf("记下的：%v", kept)
	}
}

func onJoinPermissionMode(opts host.StartOptions, existing host.Meta) (string, bool) {
	lines := slices.Clone(opts.OnJoin)
	if opts.OnJoinFor != nil {
		lines = append(lines, opts.OnJoinFor(existing)...)
	}
	for _, raw := range lines {
		_, body, err := bridgeproto.DecodeLenient(raw)
		if err != nil {
			continue
		}
		if req, ok := body.(bridgeproto.ControlRequestBody); ok && req.Action == bridgeproto.ControlSetPermissionMode {
			return req.Mode, true
		}
	}
	return "", false
}

func TestRejoinIdleProcessAfterHandoverRestoresUserOrDefaultMode(t *testing.T) {
	t.Run("codex_empty_user_mode_resets_idle_full_access_to_config", func(t *testing.T) {
		h := newHarness(t)
		toolOf(&h.m.deps, sessionproto.HarnessCodex).DefaultMode = func() string { return harnessdef.CodexModeConfig }
		var joinedMode string
		var hasJoinMode bool
		h.m.deps.Host.Start = func(o host.StartOptions) (Link, error) {
			if o.Replace != nil && o.Replace(host.Snapshot{
				Key:  "idle-codex",
				Mode: "approval_policy=never,sandbox_mode=danger-full-access",
				Meta: host.Meta{Harness: sessionproto.HarnessCodex, Session: "s-codex"},
			}) {
				t.Fatal("新版本空闲进程不应走旧别名替换重启")
			}
			joinedMode, hasJoinMode = onJoinPermissionMode(o, host.Meta{
				Harness: sessionproto.HarnessCodex,
				Session: "s-codex",
			})
			h.mu.Lock()
			defer h.mu.Unlock()
			l := newFakeLink("idle-codex")
			h.links = append(h.links, l)
			h.starts = append(h.starts, o)
			return l, nil
		}

		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-codex", "cwd": "/w", "harness": sessionproto.HarnessCodex})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "普通人工消息"})
		c, l := h.conv(1, "a"), h.link(0)
		h.settle(c)

		if !hasJoinMode || joinedMode != harnessdef.CodexModeConfig {
			t.Fatalf("复用空闲 Codex 进程应下发 %q 重置后台完全访问权限，实得 has=%v mode=%q", harnessdef.CodexModeConfig, hasJoinMode, joinedMode)
		}

		// 即使 initialize 回包短暂携带后台任务遗留的完全访问模式，也不得污染用户模式。
		_, initID := lastRequest(t, l, "initialize")
		h.respond(c, l, initID, `{"currentMode":"approval_policy=never,sandbox_mode=danger-full-access"}`, "")
		h.settle(c)
		mode := h.state(1, "mode").(map[string]any)
		if mode["user"] == "approval_policy=never,sandbox_mode=danger-full-access" {
			t.Fatalf("后台任务遗留模式不应污染 user 模式：%v", mode)
		}
	})

	t.Run("agy_saved_user_mode_restores_plan_on_idle_rejoin", func(t *testing.T) {
		h := newHarness(t)
		toolOf(&h.m.deps, sessionproto.HarnessAgy).DefaultMode = func() string { return "default" }
		var joinedMode string
		var hasJoinMode bool
		h.m.deps.Host.Start = func(o host.StartOptions) (Link, error) {
			joinedMode, hasJoinMode = onJoinPermissionMode(o, host.Meta{
				Harness:  sessionproto.HarnessAgy,
				Session:  "s-agy",
				UserMode: "plan",
			})
			h.mu.Lock()
			defer h.mu.Unlock()
			l := newFakeLink("idle-agy")
			h.links = append(h.links, l)
			h.starts = append(h.starts, o)
			return l, nil
		}

		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s-agy", "cwd": "/w", "harness": sessionproto.HarnessAgy})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续按计划看"})
		c := h.conv(1, "a")
		h.settle(c)

		if !hasJoinMode || joinedMode != "plan" {
			t.Fatalf("复用空闲进程应按 meta.user_mode 恢复 plan，实得 has=%v mode=%q", hasJoinMode, joinedMode)
		}
		mode := h.state(1, "mode").(map[string]any)
		if mode["user"] != "plan" || mode["shown"] != "plan" {
			t.Fatalf("恢复后 state.mode 应为 plan：%v", mode)
		}
	})
}
