package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestConversationThroughCore(t *testing.T) {
	e, p := coreEnv(t, "zeta-dev")
	if pid := corePid(p); pid != 0 {
		t.Fatalf("开始前就有核心：%d", pid)
	}
	fakeAgyIn(t, e, []fakeagy.Turn{{
		Title: "假 AGY 起的标题",
		Steps: []fakeagy.Step{
			{Thinking: "想一想"},
			{Text: "你好，我是按剧本回话的假 AGY", Chunk: 4, DelayMs: 5},
		},
	}})

	// 客户端经 SSH 连来（来源是文档用的保留地址，tailscale 里对不上）：serve 给 core.client 补上它，核心用客户端报的名字
	t.Setenv("SSH_CONNECTION", "192.0.2.7 51234 192.0.2.1 22")
	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(fmt.Sprintf(`{"id":0,"method":"core.client","protocol":%d,"device":"Xiaomi 17"}`, core.Protocol))
	c.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","cwd":` + quote(e.Home) + `,"options":{"auto_title":true}}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["ok"] == true })
	c.send(`{"id":2,"method":"conv.send","conv":"a","text":"你好，介绍一下自己"}`)
	finished := view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	if finished["outcome"] != "done" || finished["conv"] != "a" {
		t.Fatalf("一轮的结局：%v", finished)
	}
	if view.state["title"] != "假 AGY 起的标题" {
		view.until(t, c, func(obj) bool { return view.state["title"] == "假 AGY 起的标题" })
	}
	got := view.texts()
	want := []string{"user:你好，介绍一下自己", "work:", "answer:你好，我是按剧本回话的假 AGY"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("拼出来的条目：%v", got)
	}
	steps := view.items[1].(map[string]any)["steps"].([]any)
	if len(steps) != 1 || steps[0].(map[string]any)["kind"] != "thinking" || steps[0].(map[string]any)["text"] != "想一想" {
		t.Fatalf("思考步骤：%v", steps)
	}
	if view.state["busy"] != false || view.state["process"] != true || view.state["session"] == "" {
		t.Fatalf("状态：busy %v process %v session %v", view.state["busy"], view.state["process"], view.state["session"])
	}
	key, _ := view.state["host_key"].(string)
	if meta, err := host.ReadMeta(filepath.Join(e.Hosts, key)); key == "" || err != nil || meta.Client.Name != "Xiaomi 17" {
		t.Fatalf("托管目录 %q 里记的设备：meta=%+v err=%v", key, meta, err)
	}

	// 改名：核心把新标题写进 AGY 注解并推新标题（假 AGY 不写 transcript，这里先摆一份）
	session, _ := view.state["session"].(string)
	transcript := agyPath(e, session)
	writeLines(t, transcript,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\n你好，介绍一下自己\n</USER_REQUEST>"}`,
	)
	c.send(`{"id":4,"method":"sessions.rename","session":` + quote(session) + `,"title":"  改过的\n名字 "}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("4") })
	if view.state["title"] != "改过的 名字" {
		t.Fatalf("改名后的标题：%v", view.state["title"])
	}
	if got := agystore.ReadAnnotation(e.Agy, session).Title; got != "改过的 名字" {
		t.Fatalf("AGY 注解标题：%q", got)
	}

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

// fakeAgyIn 把纯 Go fakeagy 测试替身包装脚本与剧本放到测试版的目录里，返回它的目录（含 marks/）；
// 同时配置 ZETA_AGY_BIN 与 ~/.local/bin/agy，使 core/host-run 托管的 agybridge 直接驱动它。
func fakeAgyIn(t *testing.T, e *env, turns []fakeagy.Turn) string {
	t.Helper()
	if testing.Short() {
		t.Skip("fake-agy e2e tests run only in full gate")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(e.Home, ".config", e.Name, "fake-agy")
	if err := os.MkdirAll(filepath.Join(fake, "marks"), 0o755); err != nil {
		t.Fatal(err)
	}
	scenarioPath := filepath.Join(fake, "scenario.jsonl")
	if err := fakeagy.WriteScenarioFile(scenarioPath, turns); err != nil {
		t.Fatal(err)
	}
	agyBin := filepath.Join(e.Home, ".local", "bin", "agy")
	if err := os.MkdirAll(filepath.Dir(agyBin), 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`#!/bin/sh
if [ "$1" = "usage" ] && [ -f %q ]; then
  cat %q
  exit 0
fi
exec env %s=1 %s=%q %q "$@"
`, filepath.Join(fake, "usage.json"), filepath.Join(fake, "usage.json"), fakeagy.EnvReexec, fakeagy.EnvScenario, scenarioPath, exe)
	if err := os.WriteFile(agyBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZETA_AGY_BIN", agyBin)
	t.Setenv(fakeagy.EnvScenario, scenarioPath)
	return fake
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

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

func TestHandoverKeepsATurnRunning(t *testing.T) {
	e, p := coreEnv(t, "zeta-dev")
	fake := fakeAgyIn(t, e, []fakeagy.Turn{{
		Steps: []fakeagy.Step{
			{Text: "前半", Chunk: 8, DelayMs: 1},
			{WaitMark: "go", WaitMs: 20000},
			{Text: "后半", Chunk: 8, DelayMs: 1},
		},
	}})

	useBuild(t, "5")
	a := startServe(t, e, testIdle)
	view := &convView{}
	a.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","cwd":` + quote(e.Home) + `}`)
	view.until(t, a, func(m obj) bool { return m["type"] == "zeta_reply" })
	a.send(`{"id":5,"method":"conv.mode","conv":"a","value":"plan"}`)
	a.send(`{"id":2,"method":"conv.send","conv":"a","text":"讲一段","mode":"acceptEdits"}`)
	view.until(t, a, func(obj) bool { return slices.Contains(view.texts(), "answer:前半") })
	session, _ := view.state["session"].(string)
	old := corePid(p)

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

	if err := os.WriteFile(filepath.Join(fake, "marks", "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	activity.until(t, b, answering("idle"))
	b.send(`{"id":2,"method":"conv.open","conv":"x","harness":"agy","session":` + quote(session) + `,"cwd":` + quote(e.Home) + `}`)
	reopened := &convView{}
	reopened.until(t, b, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("2") })
	if !slices.ContainsFunc(reopened.texts(), func(s string) bool { return strings.Contains(s, "后半") }) || reopened.state["process"] != true {
		t.Fatalf("接回以后的条目 %v，状态 %v", reopened.texts(), reopened.state)
	}
	if mode, _ := reopened.state["mode"].(map[string]any); mode["user"] != "plan" || mode["process"] != "acceptEdits" {
		t.Fatalf("接回以后的权限模式：%v", reopened.state["mode"])
	}
}

func TestPrepareAndRateLimitThroughCore(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	writeFile(t, filepath.Join(e.Agy, "antigravity-oauth-token"), `{"id_token_email":"a@example.com"}`)
	fake := fakeAgyIn(t, e, []fakeagy.Turn{{Steps: []fakeagy.Step{{Text: "好"}}}})
	writeFile(t, filepath.Join(fake, "usage.json"),
		`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[`+
			`{"id":"gemini-5h","window":"5h","remaining_fraction":0.58,"reset_time":"2099-12-31T00:00:00Z"}]}]}}}`)

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" })
	c.send(`{"id":2,"method":"conv.prepare","conv":"a"}`)
	view.until(t, c, func(obj) bool { return view.state["process"] == true })
	if view.state["busy"] != false || len(view.items) != 0 {
		t.Fatalf("预先起进程时发了消息：状态 %v，条目 %v", view.state, view.texts())
	}

	c.send(`{"id":3,"method":"conv.send","conv":"a","text":"你好"}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	c.send(`{"id":4,"method":"quota.usage","harness":"agy"}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("4") })
	c.send(`{"id":5,"method":"quota.get","harness":"agy"}`)
	reply := view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("5") })
	snap, _ := reply["result"].(map[string]any)["snapshot"].(map[string]any)
	windows, _ := snap["windows"].([]any)
	if len(windows) != 1 {
		t.Fatalf("存下的额度：%v", reply)
	}
	w := windows[0].(map[string]any)
	used, _ := w["used"].(json.Number).Float64()
	if w["limitId"] != "gemini" || math.Abs(used-0.42) > 1e-9 {
		t.Fatalf("5 小时窗口：%v", w)
	}
}

func TestConvRulesThroughCore(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeAgyIn(t, e, []fakeagy.Turn{{
		Steps: []fakeagy.Step{
			{Plan: &fakeagy.PlanStep{Entries: []fakeagy.ACPPlanEntry{
				{Content: "看图", Status: "in_progress", Priority: "high"},
				{Content: "回答", Status: "pending", Priority: "medium"},
			}}},
			{Text: "看完了"},
		},
	}})
	const session = "0c0ffee0-1234-4abc-8def-000000000001"
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
	writeLines(t, agyPath(e, session),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\n旧的问题\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-pro-fake","content":"旧的回答"}`,
	)
	agystore.WriteZetaMeta(e.Agy, session, agystore.ZetaMeta{Cwd: e.Home})

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","session":"` + session + `","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(obj) bool {
		return view.state["loading_history"] == false && slices.Contains(view.texts(), "answer:旧的回答")
	})
	user, _ := view.items[0].(map[string]any)
	if user["kind"] != "user" || user["forkable"] != true {
		t.Fatalf("旧会话的用户消息：%v", user)
	}
	if todos, _ := view.state["todos"].([]any); len(todos) != 0 {
		t.Fatalf("还没有清单：%v", todos)
	}

	c.send(`{"id":2,"method":"conv.send","conv":"a","text":"这张图里是什么","images":[{"media_type":"image/png","data":"` + png + `"}]}`)
	finished := view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	if finished["outcome"] != "done" {
		t.Fatalf("一轮的结局：%v", finished)
	}
	if got := view.texts(); !slices.Contains(got, "user:这张图里是什么") || !slices.Contains(got, "answer:看完了") {
		t.Fatalf("发出后的条目：%v", got)
	}
	var sentUser map[string]any
	for _, it := range view.items {
		if m, ok := it.(map[string]any); ok && m["kind"] == "user" && m["text"] == "这张图里是什么" {
			sentUser = m
		}
	}
	images, _ := sentUser["images"].([]any)
	if len(images) != 1 || images[0].(map[string]any)["data"] != png {
		t.Fatalf("发出的图：%v", sentUser)
	}
	todos, _ := json.Marshal(view.state["todos"])
	if !strings.Contains(string(todos), `"content":"看图"`) || !strings.Contains(string(todos), `"status":"in_progress"`) ||
		!strings.Contains(string(todos), `"content":"回答"`) || !strings.Contains(string(todos), `"status":"pending"`) {
		t.Fatalf("任务清单：%s", todos)
	}
	c.send(`{"id":3,"method":"conv.end","conv":"a"}`)
	view.until(t, c, func(obj) bool { return view.state["process"] == false })
}

// 从 AGY 会话历史载入包含 invoke_subagent 的对话后，点进子代理步骤：查看页返回已完成且不在运行。
func TestAgySubagentFromHistoryIsCompleted(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	seedAgySession(t, e)

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","session":"` + agyParentID + `","cwd":"/workspace/demo"}`)
	view.until(t, c, func(obj) bool {
		return view.state["loading_history"] == false && slices.Contains(view.texts(), "answer:登录模块已修复完毕。")
	})
	c.send(`{"id":2,"method":"conv.subagent","conv":"a","tool_use_id":"call-sub-1","watch":true}`)
	got := view.until(t, c, func(m obj) bool {
		return m["type"] == "conv.subagent" && m["tool_use_id"] == "call-sub-1" && m["loaded"] == true
	})
	if got["state"] != "completed" || got["outcome"] != "completed" || got["running"] != false {
		t.Fatalf("载入历史后点进子代理：state %v outcome %v running %v",
			got["state"], got["outcome"], got["running"])
	}
}
