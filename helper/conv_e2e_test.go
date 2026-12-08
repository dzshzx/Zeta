package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
)

// 整条链路：客户端经 serve 发 conv.*，核心起 host-run，host-run 起按剧本回话的假 Claude（tools/fake-claude），
// 回答一路推回客户端。用测试版的目录名（zeta-dev）：只有测试版的 host-run 认假 Claude 的剧本（helper/host/env.go 的 resolveClaudeLaunch）。
func TestConversationThroughCore(t *testing.T) {
	for _, tool := range []string{"jq", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("假 Claude 要 %s：%v", tool, err)
		}
	}
	e0, p := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	if pid := corePid(p); pid != 0 {
		t.Fatalf("开始前就有核心：%d", pid)
	}
	fakeClaudeIn(t, e, `{"title":"假 Claude 起的标题","steps":[{"thinking":"想一想"},{"text":"你好，我是按剧本回话的假 Claude","chunk":4,"delay":5}]}`)

	// 客户端经 SSH 连来（来源是文档用的保留地址，tailscale 里对不上）：serve 给 core.client 补上它，核心用客户端报的名字
	t.Setenv("SSH_CONNECTION", "192.0.2.7 51234 192.0.2.1 22")
	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":0,"method":"core.client","device":"Xiaomi 17"}`)
	c.send(`{"id":1,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `,"options":{"auto_title":true}}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["ok"] == true })
	c.send(`{"id":2,"method":"conv.send","conv":"a","text":"你好，介绍一下自己"}`)
	finished := view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	if finished["outcome"] != "done" || finished["conv"] != "a" {
		t.Fatalf("一轮的结局：%v", finished)
	}
	view.until(t, c, func(obj) bool { return view.state["title"] == "假 Claude 起的标题" })
	got := view.texts()
	want := []string{"user:你好，介绍一下自己", "thought:想一想", "answer:你好，我是按剧本回话的假 Claude"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("拼出来的条目：%v", got)
	}
	if view.state["busy"] != false || view.state["process"] != true || view.state["session"] == "" {
		t.Fatalf("状态：busy %v process %v session %v", view.state["busy"], view.state["process"], view.state["session"])
	}
	// 发消息的客户端报的设备名记在托管目录的 meta.json 里，另一个包查别处占用时说得出在哪台设备上
	key, _ := view.state["host_key"].(string)
	if meta, err := host.ReadMeta(filepath.Join(e.Hosts, key)); key == "" || err != nil || meta.Client.Name != "Xiaomi 17" {
		t.Fatalf("托管目录 %q 里记的设备：meta=%+v err=%v", key, meta, err)
	}

	// 改名：核心往会话记录里追加 custom-title，推新标题（假 Claude 不写会话记录，这里先摆一份）
	session, _ := view.state["session"].(string)
	transcript := filepath.Join(e.Root, "-w", session+".jsonl")
	writeLines(t, transcript, `{"type":"user","sessionId":`+quote(session)+`}`)
	c.send(`{"id":4,"method":"sessions.rename","session":` + quote(session) + `,"title":"  改过的\n名字 "}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("4") })
	if view.state["title"] != "改过的 名字" {
		t.Fatalf("改名后的标题：%v", view.state["title"])
	}
	if data, _ := os.ReadFile(transcript); !strings.Contains(string(data), `{"type":"custom-title","customTitle":"改过的 名字","sessionId":`+quote(session)+`}`) {
		t.Fatalf("会话记录：%s", data)
	}

	// 结束进程：托管目录随之清掉
	c.send(`{"id":3,"method":"conv.end","conv":"a"}`)
	view.until(t, c, func(obj) bool { return view.state["process"] == false })
	deadline := time.Now().Add(15 * time.Second)
	for {
		entries, _ := os.ReadDir(e.Hosts)
		live := 0
		for _, d := range entries {
			if !strings.HasPrefix(d.Name(), ".") {
				live++
			}
		}
		if live == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("结束后托管目录还在：%v", entries)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// fakeClaudeIn 把假 Claude 和剧本放到测试版的目录里（tools/fake-claude），返回它的目录；测试版的 host-run 看到剧本就起它。
func fakeClaudeIn(t *testing.T, e *env, scenario string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("fake-claude e2e tests run only in full gate")
	}
	fake := e.Home + "/.config/zeta-dev/fake-claude"
	script, err := os.ReadFile("../tools/fake-claude/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fake+"/marks", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake+"/fake-claude.sh", script, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake+"/scenario.jsonl", []byte(scenario+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fake
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// convView 扮客户端：把 conv.state、conv.items 的整份和增量拼起来。
type convView struct {
	state map[string]any
	items []any
}

func (v *convView) apply(m obj) {
	switch m["type"] {
	case "conv.state":
		if m["full"] == true || v.state == nil {
			v.state = map[string]any{}
		}
		for k, x := range m {
			v.state[k] = x
		}
	case "conv.items":
		items, _ := m["items"].([]any)
		if m["full"] == true {
			v.items = items
			return
		}
		at, _ := m["at"].(json.Number).Int64()
		remove, _ := m["remove"].(json.Number).Int64()
		v.items = append(append(append([]any{}, v.items[:at]...), items...), v.items[at+remove:]...)
	}
}

// until 一行行读 serve 的输出并拼起来，直到 done 对某一行为真，返回那一行；限时 30 秒。
func (v *convView) until(t *testing.T, c *serveClient, done func(obj) bool) obj {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case m, ok := <-c.got:
			if !ok {
				t.Fatal("serve 关了输出")
			}
			if m["type"] == "zeta_reply" && m["ok"] == false {
				t.Fatalf("请求出错：%v", m)
			}
			v.apply(m)
			if done(m) {
				return m
			}
		case <-deadline:
			t.Fatalf("30 秒内没等到；现在的条目 %v，状态 %v", v.texts(), v.state)
		}
	}
}

func (v *convView) texts() []string {
	var out []string
	for _, it := range v.items {
		m := it.(map[string]any)
		text, _ := m["text"].(string)
		out = append(out, m["kind"].(string)+":"+text)
	}
	return out
}

// 交班时正在回答的对话不断：旧核心放开托管进程，新核心起来时接回它，这一轮在新核心里答完。
func TestHandoverKeepsATurnRunning(t *testing.T) {
	e0, p := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	fake := fakeClaudeIn(t, e, `{"steps":[{"text":"前半","chunk":8,"delay":1},{"wait":"go","ms":20000},{"text":"后半","chunk":8,"delay":1}]}`)

	useBuild(t, "5")
	a := startServe(t, e, testIdle)
	view := &convView{}
	a.send(`{"id":1,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `}`)
	view.until(t, a, func(m obj) bool { return m["type"] == "zeta_reply" })
	// 用户选了计划模式，这一条是后台运行的（进程在 acceptEdits 上）：接回后用户的模式照记下的恢复
	a.send(`{"id":5,"method":"conv.mode","conv":"a","value":"plan"}`)
	a.send(`{"id":2,"method":"conv.send","conv":"a","text":"讲一段","mode":"acceptEdits"}`)
	view.until(t, a, func(obj) bool { return slices.Contains(view.texts(), "answer:前半") })
	session, _ := view.state["session"].(string)
	old := corePid(p)

	// 新版本的 serve 连上来：旧核心交班，正在回答的那个由新核心接回
	useBuild(t, "9")
	b := startServe(t, e, testIdle)
	activity := &convView{}
	b.send(`{"id":1,"method":"conv.activity","watch":true}`)
	answering := func(state string) func(obj) bool {
		return func(m obj) bool {
			s, _ := m["sessions"].(map[string]any)
			x, _ := s[session].(map[string]any)
			return m["type"] == "conv.activity" && x["activity"] == state
		}
	}
	activity.until(t, b, answering("answering"))
	a.exited()
	if pid := corePid(p); pid == old || pid == 0 {
		t.Fatalf("核心没换：旧 %d，现在 %d", old, pid)
	}

	// 放行剧本：这一轮在新核心里答完
	if err := os.WriteFile(fake+"/marks/go", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	activity.until(t, b, answering("idle"))
	b.send(`{"id":2,"method":"conv.open","conv":"x","session":` + quote(session) + `,"cwd":` + quote(e.Home) + `}`)
	reopened := &convView{}
	reopened.until(t, b, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("2") })
	if !slices.ContainsFunc(reopened.texts(), func(s string) bool { return strings.Contains(s, "后半") }) || reopened.state["process"] != true {
		t.Fatalf("接回以后的条目 %v，状态 %v", reopened.texts(), reopened.state)
	}
	if mode, _ := reopened.state["mode"].(map[string]any); mode["user"] != "plan" || mode["process"] != "acceptEdits" {
		t.Fatalf("接回以后的权限模式：%v", reopened.state["mode"])
	}
}

// conv.prepare 经核心只起进程、不发消息；之后那一轮里 Claude Code 报的 rate_limit_event 由核心存进额度，quota.get 直接读到。
func TestPrepareAndRateLimitThroughCore(t *testing.T) {
	e0, _ := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	fakeLogin(t, e.Home, "uuid-a", "a@example.com")
	fakeClaudeIn(t, e, `{"steps":[{"emit":{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning",`+
		`"unifiedWindows":{"five_hour":{"utilization":0.42,"resetsAt":4102444800,"status":"allowed"}}}}},{"text":"好"}]}`)

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" })
	c.send(`{"id":2,"method":"conv.prepare","conv":"a"}`)
	view.until(t, c, func(obj) bool { return view.state["process"] == true })
	if view.state["busy"] != false || len(view.items) != 0 {
		t.Fatalf("预先起进程时发了消息：状态 %v，条目 %v", view.state, view.texts())
	}

	c.send(`{"id":3,"method":"conv.send","conv":"a","text":"你好"}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	c.send(`{"id":4,"method":"quota.get"}`)
	reply := view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("4") })
	snap, _ := reply["result"].(map[string]any)["snapshot"].(map[string]any)
	windows, _ := snap["windows"].([]any)
	if len(windows) != 1 {
		t.Fatalf("存下的额度：%v", reply)
	}
	if w := windows[0].(map[string]any); w["label"] != "5 小时" || w["used"] != json.Number("0.42") {
		t.Fatalf("5 小时窗口：%v", w)
	}
}

// 核心替客户端算的规则走一遍真链路：接着一个会话记录里带图的旧会话，重新生成（resend）时核心自己从记录里取回原消息的字和图、
// 剪掉那一轮再发；假 Claude 这一轮调 TodoWrite，任务清单经 conv.state 的 todos 推来。
func TestConvRulesThroughCore(t *testing.T) {
	e0, _ := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	fakeClaudeIn(t, e, `{"steps":[{"tool":"TodoWrite","input":{"todos":[{"content":"看图","status":"in_progress","activeForm":"正在看图"},{"content":"回答","status":"pending"}]},"result":"Todos have been modified successfully"},{"text":"看完了"}]}`)
	const session = "0c0ffee0-1234-4abc-8def-000000000001"
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	writeLines(t, filepath.Join(e.Root, "-w", session+".jsonl"),
		`{"type":"user","uuid":"aaaaaaaa-0000-4000-8000-000000000001","sessionId":"`+session+`","cwd":`+quote(e.Home)+
			`,"message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+png+`"}},{"type":"text","text":"这张图里是什么"}]}}`,
		`{"type":"assistant","uuid":"aaaaaaaa-0000-4000-8000-000000000002","sessionId":"`+session+`","message":{"id":"msg_old","role":"assistant","content":[{"type":"text","text":"旧的回答"}]}}`)

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","session":"` + session + `","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(obj) bool {
		return view.state["loading_history"] == false && slices.Contains(view.texts(), "answer:旧的回答")
	})
	user, _ := view.items[0].(map[string]any)
	if user["kind"] != "user" || user["rewindable"] != true || user["forkable"] != true {
		t.Fatalf("旧会话的用户消息：%v", user)
	}
	if todos, _ := view.state["todos"].([]any); len(todos) != 0 {
		t.Fatalf("还没有清单：%v", todos)
	}

	c.send(`{"id":2,"method":"conv.rewrite","conv":"a","target":` + quote(user["id"].(string)) + `,"resend":true}`)
	finished := view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	if finished["outcome"] != "done" {
		t.Fatalf("一轮的结局：%v", finished)
	}
	if got := view.texts(); strings.Join(got, "|") != "user:这张图里是什么|work:|answer:看完了" {
		t.Fatalf("重新生成后的条目：%v", got)
	}
	again := view.items[0].(map[string]any)
	images, _ := again["images"].([]any)
	if len(images) != 1 || images[0].(map[string]any)["data"] != png {
		t.Fatalf("重发的图：%v", again)
	}
	todos, _ := json.Marshal(view.state["todos"])
	want := `[{"active_form":"正在看图","content":"看图","key":"todo-0","status":"in_progress"},{"active_form":"回答","content":"回答","key":"todo-1","status":"pending"}]`
	if string(todos) != want {
		t.Fatalf("任务清单：%s", todos)
	}
	c.send(`{"id":3,"method":"conv.end","conv":"a"}`)
	view.until(t, c, func(obj) bool { return view.state["process"] == false })
}

// 用户直接输入、在子代理里跑的 /code-review 答完以后，另一个客户端从会话记录载入这个对话，点进补出来的技能那一步：
// 查看页的状态是已完成，和对话进行中看到的一样。测试数据是 Claude Code 2.1.334 真实写下的会话记录和子代理记录删减而来
// （testdata/forked-command）：这种子代理的 meta.json 里没有 toolUseId，也不写 finished，答完的凭据只有主记录里那段 local_command。
func TestForkedCommandSubagentFromHistoryIsCompleted(t *testing.T) {
	e0, _ := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	if err := os.CopyFS(filepath.Join(e.Root, "-w"), os.DirFS("testdata/forked-command")); err != nil {
		t.Fatal(err)
	}
	const session, agent = "19fddab5-8268-49ac-ab41-a764e6cc1a15", "aaac81864f13eb7ff"
	id := "zeta-fork-" + agent

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","session":"` + session + `","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(obj) bool {
		return view.state["loading_history"] == false && slices.Contains(view.texts(), "answer:terminal-turn-ok")
	})
	c.send(`{"id":2,"method":"conv.subagent","conv":"a","tool_use_id":"` + id + `","watch":true}`)
	got := view.until(t, c, func(m obj) bool {
		return m["type"] == "conv.subagent" && m["tool_use_id"] == id && m["loaded"] == true
	})
	if got["state"] != "completed" || got["outcome"] != "completed" || got["running"] != false || got["tool_uses"] != json.Number("6") {
		t.Fatalf("载入历史后点进补出来的那一步：state %v outcome %v running %v tool_uses %v",
			got["state"], got["outcome"], got["running"], got["tool_uses"])
	}
}
