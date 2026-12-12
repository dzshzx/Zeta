package main

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/transcript"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

func userLine(uuid, text string) string {
	return fmt.Sprintf(`{"type":"user","message":{"content":%q},"uuid":%q}`, text, uuid)
}

func answerLine(uuid, text string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"id":"m","model":"claude-x","content":[{"type":"text","text":%q}]},"uuid":%q}`, text, uuid)
}

func cutLine(cut, leaf string) string {
	l := "null"
	if leaf != "" {
		l = fmt.Sprintf("%q", leaf)
	}
	return fmt.Sprintf(`{"type":"last-prompt","cutUuid":%q,"leafUuid":%s,"explicit":true,"rewound":true}`, cut, l)
}

func historyTexts(t *testing.T, e *env, req conv.HistoryRequest) ([]string, conv.HistoryResult) {
	t.Helper()
	res := mustHistory(t, e, req)
	var texts []string
	for _, ev := range res.Events {
		texts = append(texts, msgText(ev.Message))
	}
	return texts, res
}

func TestHistoryAppliesRewindCuts(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/11111111-1111-1111-1111-111111111111.jsonl"
	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"cut found", []string{userLine("u1", "a"), answerLine("a1", "A"), userLine("u2", "b"), answerLine("a2", "B"), cutLine("u2", "a1"), userLine("u3", "c")}, "a|A|c"},
		{"cut missing, keep to leaf", []string{userLine("u1", "a"), answerLine("a1", "A"), userLine("u2", "b"), cutLine("nope", "a1")}, "a|A"},
		{"cut everything", []string{userLine("u1", "a"), answerLine("a1", "A"), cutLine("nope", ""), userLine("u2", "b")}, "b"},
		{"neither found", []string{userLine("u1", "a"), cutLine("nope", "nope")}, "a"},
		{"not explicit", []string{userLine("u1", "a"), `{"type":"last-prompt","cutUuid":"u1","leafUuid":null,"explicit":false,"rewound":true}`}, "a"},
	}
	for _, c := range cases {
		writeLines(t, file, c.lines...)
		texts, _ := historyTexts(t, e, conv.HistoryRequest{File: file})
		if got := strings.Join(texts, "|"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// longSession 造一个很长的会话：每轮一句用户的话、几次工具调用、一句回答；开头几轮有清单工具。
func longSession(t *testing.T, file string, turns int) int {
	t.Helper()
	var lines []string
	events := 0
	for turn := 0; turn < turns; turn++ {
		lines = append(lines, userLine(fmt.Sprintf("u%d", turn), fmt.Sprintf("turn %d", turn)))
		for i := 0; i < turn%9; i++ {
			id := fmt.Sprintf("c%d-%d", turn, i)
			name := "Bash"
			if turn < 3 && i == 0 {
				name = "TodoWrite"
			}
			lines = append(lines,
				fmt.Sprintf(`{"type":"assistant","message":{"id":"m","model":"claude-x","content":[{"type":"tool_use","id":%q,"name":%q,"input":{}}]},"uuid":"a%s"}`, id, name, id),
				fmt.Sprintf(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":%q,"content":"ok"}]},"uuid":"r%s"}`, id, id))
			events += 2
		}
		lines = append(lines, answerLine(fmt.Sprintf("a%d", turn), fmt.Sprintf("done %d", turn)))
		events += 2
	}
	writeLines(t, file, lines...)
	return events
}

func TestHistoryPagesBackToTheStart(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/22222222-2222-2222-2222-222222222222.jsonl"
	total := longSession(t, file, 900)
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	var pages [][]conv.HistoryEvent
	pages = append(pages, res.Events)
	if len(res.Events) > sessions.MaxEvents+sessions.MaxEvents/2 || res.Skipped == 0 {
		t.Fatalf("first page has %d events, skipped %d", len(res.Events), res.Skipped)
	}
	for res.Skipped > 0 {
		if len(res.TodoSeed) == 0 {
			t.Error("todo_seed is empty while the early TodoWrite calls are not loaded")
		}
		res = mustHistory(t, e, conv.HistoryRequest{File: file, Paging: true, End: res.Skipped, Anchor: res.Anchor})
		pages = append([][]conv.HistoryEvent{res.Events}, pages...)
	}
	var all []conv.HistoryEvent
	for _, p := range pages {
		all = append(all, p...)
	}
	if len(all) != total {
		t.Fatalf("pages hold %d events, want %d", len(all), total)
	}
	// 每页都从一轮的开头起（用户的话），不把工具调用和它的结果分到两页
	for _, p := range pages[1:] {
		if p[0].Type != "user" || hasToolResultBlock(p[0].Message) {
			t.Errorf("a page starts with %+v", p[0])
		}
	}
	whole := mustHistory(t, e, conv.HistoryRequest{File: file, Paging: true, End: len(all), Rest: true})
	if len(whole.Events) != total || whole.Skipped != 0 {
		t.Errorf("all: %d events, skipped %d", len(whole.Events), whole.Skipped)
	}
}

func hasToolResultBlock(m *transcript.Message) bool {
	if m == nil {
		return false
	}
	for _, b := range m.Content.Blocks {
		if b.Type == "tool_result" {
			return true
		}
	}
	return false
}

func TestHistoryRejectsStalePositions(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/33333333-3333-3333-3333-333333333333.jsonl"
	writeLines(t, file, userLine("u1", "a"), answerLine("a1", "A"), userLine("u2", "b"))
	for _, req := range []conv.HistoryRequest{
		{File: file, Paging: true, End: 2, Anchor: "u1"},
		{File: file, Paging: true, End: 0},
		{File: file, Paging: true, End: 4},
		{File: file, Paging: true, End: math.MaxInt},
	} {
		res := mustHistory(t, e, req)
		if !res.Stale || len(res.Events) != 0 {
			t.Errorf("%+v: %+v", req, res)
		}
	}
	texts, res := historyTexts(t, e, conv.HistoryRequest{File: file, Paging: true, End: 2, Anchor: "a1"})
	if strings.Join(texts, "|") != "a|A" || res.Skipped != 0 {
		t.Errorf("valid position: %v %+v", texts, res)
	}
}

func TestPageStartPrefersNearestTurnThenSafeCut(t *testing.T) {
	user := conv.HistoryEvent{Type: "user", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "x"}}}}}
	call := func(id string) conv.HistoryEvent {
		return conv.HistoryEvent{Type: "assistant", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "tool_use", ID: id}}}}}
	}
	result := func(id string) conv.HistoryEvent {
		return conv.HistoryEvent{Type: "user", Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "tool_result", ToolUseID: id}}}}}
	}
	var events []conv.HistoryEvent
	for i := 0; i < 40; i++ {
		events = append(events, call(fmt.Sprint(i)), result(fmt.Sprint(i)))
	}
	events[30] = user // 第 30 条是一轮的开头
	b := sessions.PageStarts(events)
	if got := sessions.PageStart(b, 80, 50); got != 30 {
		t.Errorf("nearest turn start: %d", got)
	}
	events[30] = call("30") // 没有一轮的开头：取最近的不拆开调用和结果的地方
	if got := sessions.PageStart(sessions.PageStarts(events), 80, 50); got != 30 {
		t.Errorf("nearest safe cut: %d", got)
	}
	if got := sessions.PageStart(b, 60, 50); got != 0 {
		t.Errorf("less than half a page left: %d", got)
	}
	// 一个调用的结果隔得很远：中间都不能切，只好从目标位置切
	far := []conv.HistoryEvent{call("far")}
	for i := 0; i < 90; i++ {
		far = append(far, conv.HistoryEvent{Type: "assistant", Message: &transcript.Message{}})
	}
	far = append(far, result("far"))
	if got := sessions.PageStart(sessions.PageStarts(far), 91, 40); got != 51 {
		t.Errorf("no good cut: %d", got)
	}
}

func TestHistoryHeaderModelAndCompactDedup(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/44444444-4444-4444-4444-444444444444.jsonl"
	writeLines(t, file,
		userLine("u1", "a"),
		`{"type":"assistant","message":{"id":"m","model":"claude-real","content":[{"type":"text","text":"x","signature":"s"}],"usage":{"input_tokens":1e6,"other":1}},"uuid":"a1","effort":"high"}`,
		`{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"manual","preTokens":12345678901234567890},"uuid":"c1"}`,
		`{"type":"user","message":{"content":"<command-name>/compact</command-name>"},"uuid":"cmd"}`,
		`{"type":"assistant","message":{"id":"s","model":"<synthetic>","content":[{"type":"text","text":"err"}]},"uuid":"syn"}`)
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.Model != "claude-real" || res.Effort != "high" {
		t.Errorf("header %+v", res)
	}
	if len(res.Events) != 4 || res.Events[2].Type != "system" || res.Events[3].Type != "assistant" {
		t.Fatalf("events %+v", res.Events)
	}
	compactRaw := jsonObj(t, res.Events[2].Raw)
	if pre := asObj(compactRaw["compact_metadata"])["pre_tokens"]; fmt.Sprint(pre) != "12345678901234567890" {
		t.Errorf("pre_tokens %v", pre)
	}
	assistRaw := jsonObj(t, res.Events[1].Raw)
	usage := asObj(asObj(assistRaw["message"])["usage"])
	if fmt.Sprint(usage["input_tokens"]) != "1e6" || usage["other"] != nil {
		t.Errorf("usage %v", usage)
	}
}

// ! 命令的两行原样交给 Zeta（它画成命令步骤），不当成用户说的话
func TestHistoryKeepsShellLinesRaw(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/55555555-5555-4555-8555-555555555555.jsonl"
	writeLines(t, file,
		`{"type":"user","message":{"role":"user","content":"<bash-input>pwd</bash-input>"},"uuid":"b1"}`,
		`{"type":"user","message":{"role":"user","content":"<bash-stdout>/w</bash-stdout><bash-stderr></bash-stderr>"},"uuid":"b2"}`,
		userLine("u1", "a"))
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	var texts []string
	for _, ev := range res.Events {
		texts = append(texts, msgText(ev.Message))
	}
	want := []string{"<bash-input>pwd</bash-input>", "<bash-stdout>/w</bash-stdout><bash-stderr></bash-stderr>", "a"}
	if fmt.Sprint(texts) != fmt.Sprint(want) {
		t.Errorf("texts %q, want %q", texts, want)
	}
}

func TestHistoryHeaderModelSwitchedInTerminal(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/55555555-5555-5555-5555-555555555555.jsonl"
	slashModel := func(uuid, name, rest string) string {
		return fmt.Sprintf(`{"type":"user","message":{"content":"<local-command-stdout>Set model to `+"`%s`"+`%s</local-command-stdout>"},"uuid":%q}`, name, rest, uuid)
	}
	// 一个回答都没有的会话：只有终端里换的模型
	writeLines(t, file, slashModel("s1", "Fable 5.2", " for this session only"))
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.SwitchedModel != "Fable 5.2" || res.Model != "" || len(res.Events) != 0 {
		t.Errorf("bare %+v", res)
	}
	// 回答之后换的算数，取最后一次；换了之后又有回答就以回答的为准
	writeLines(t, file,
		userLine("u1", "a"), answerLine("a1", "x"),
		slashModel("s1", "Opus 4.8", " and saved as your default for new sessions"),
		slashModel("s2", "Fable 5.2", " for this session only with `high` effort"))
	res = mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.SwitchedModel != "Fable 5.2" || res.Model != "claude-x" {
		t.Errorf("after answer %+v", res)
	}
	writeLines(t, file,
		slashModel("s1", "Fable 5.2", " for this session only"),
		userLine("u1", "a"), answerLine("a1", "x"))
	res = mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.SwitchedModel != "" {
		t.Errorf("answered since %+v", res)
	}
	// 换模型的那段被剪掉了（改写到它之前）：不算
	writeLines(t, file,
		userLine("u1", "a"), answerLine("a1", "x"),
		userLine("u2", "b"),
		slashModel("s1", "Fable 5.2", " for this session only"),
		`{"type":"last-prompt","explicit":true,"rewound":true,"cutUuid":"u2","leafUuid":"a1"}`)
	res = mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.SwitchedModel != "" || len(res.Events) != 2 {
		t.Errorf("cut %+v", res)
	}
}

// 终端里 hook 的附加上下文显示在第一条用户消息之后，记录里它写在那条消息前面
func TestHistoryShowsHookContextAfterFirstUserMessage(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/55555555-5555-5555-5555-555555555555.jsonl"
	writeLines(t, file,
		`{"type":"attachment","attachment":{"type":"hook_success","hookEvent":"SessionStart","stdout":"{}"},"uuid":"h0"}`,
		`{"type":"attachment","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["第一段","第二段"]},"uuid":"h1"}`,
		userLine("u1", "你好"),
		`{"type":"attachment","attachment":{"type":"hook_additional_context","hookEvent":"PreToolUse","content":["每次工具调用前"]},"uuid":"h2"}`,
		answerLine("a1", "嗯"))
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	if len(res.Events) != 3 {
		t.Fatalf("events %+v", res.Events)
	}
	if res.Events[0].Type != "user" || res.Events[1].Type != "system" || res.Events[1].Subtype != "hook_context" || res.Events[2].Type != "assistant" {
		t.Fatalf("order %+v", res.Events)
	}
	if res.Events[1].HookEvent != "SessionStart" || res.Events[1].Text != "第一段\n第二段" {
		t.Errorf("hook %+v", res.Events[1])
	}
	// 表头报上记录里有过的各段（一段一个指纹），别的 hook 事件的不算
	if want := []string{conv.HookContextKey("第一段"), conv.HookContextKey("第二段")}; !reflect.DeepEqual(res.HookSeen, want) {
		t.Errorf("hook_seen %v，应为 %v", res.HookSeen, want)
	}

	// 压缩之前的不算（Claude Code 已经看不到，hook 再给它会重新写），压缩之后的照算
	writeLines(t, file,
		`{"type":"attachment","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["第一段","第二段"]},"uuid":"h1"}`,
		userLine("u1", "你好"),
		`{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"manual","preTokens":100},"uuid":"c1"}`,
		`{"type":"attachment","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["第二段"]},"uuid":"h3"}`,
		userLine("u2", "接着"))
	if got, want := mustHistory(t, e, conv.HistoryRequest{File: file}).HookSeen, []string{conv.HookContextKey("第二段")}; !reflect.DeepEqual(got, want) {
		t.Errorf("压缩之后的 hook_seen %v，应为 %v", got, want)
	}

	// 被剪掉的那几轮里有过的照样算（Claude Code 比的是文件里的，见 helper/tests/contract/hookcontext）：
	// 提示跟着那一轮不再显示，表头里照报；事件里不带指纹
	writeLines(t, file,
		`{"type":"attachment","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["第一段"]},"uuid":"h1"}`,
		userLine("u1", "你好"),
		answerLine("a1", "嗯"),
		userLine("u2", "接着"),
		`{"type":"attachment","attachment":{"type":"hook_additional_context","hookEvent":"SessionStart","content":["第二段"]},"uuid":"h2"}`,
		userLine("u3", "再接着"),
		cutLine("u2", "a1"),
		userLine("u4", "改写的"))
	res = mustHistory(t, e, conv.HistoryRequest{File: file})
	if want := []string{conv.HookContextKey("第一段"), conv.HookContextKey("第二段")}; !reflect.DeepEqual(res.HookSeen, want) {
		t.Errorf("剪过以后的 hook_seen %v，应为 %v", res.HookSeen, want)
	}
	if len(res.Events) != 4 || res.Events[1].Text != "第一段" || res.Events[3].Type != "user" {
		t.Errorf("剪过以后的事件 %+v", res.Events)
	}
}

// 用户直接输入、在子代理里跑的命令（/code-review）：Claude Code 2.1.333 的记录里没有 Skill 调用，只有命令那条用户消息和
// 一段 local_command 输出，子代理记录第一条的 promptId 和命令那条的相同、meta 里没有 toolUseId（手机真机实测取到的）。
// 历史在输出前补出技能那一步和带子代理 id 的结果；不起子代理的命令（/context）和 Agent 发起的子代理不受影响。
func TestHistoryAddsStepForForkedCommand(t *testing.T) {
	e := testEnv(t)
	session := "44444444-4444-4444-4444-444444444444"
	file := e.Root + "/-p/" + session + ".jsonl"
	user := func(uuid, prompt, text string) string {
		return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":%q},"uuid":%q,"promptId":%q}`, text, uuid, prompt)
	}
	output := func(uuid, text string) string {
		return fmt.Sprintf(`{"type":"system","subtype":"local_command","content":%q,"uuid":%q}`,
			"<local-command-stdout>"+text+"</local-command-stdout>", uuid)
	}
	writeLines(t, file,
		// 被打断、没写输出的那一次：它的子代理不该被后面别的命令认领
		user("u0", "p0", "/code-review"),
		user("c1", "p1", "<local-command-caveat>Caveat: the command below was run directly in Claude Code.</local-command-caveat>"),
		user("u1", "p1", "/code-review low"),
		// 跑着的时候排队插进来的命令不改命令名
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"/context"},"uuid":"q1"}`,
		output("o1", "calc.py:2 — important"),
		`{"type":"user","message":{"role":"user","content":"/context"},"uuid":"u2"}`,
		output("o2", "context usage"),
	)
	dir := e.Root + "/-p/" + session + "/subagents/"
	writeLines(t, dir+"agent-ae97b81ce0b0e991b.jsonl",
		`{"type":"user","isSidechain":true,"agentId":"ae97b81ce0b0e991b","promptId":"p1","message":{"role":"user","content":"review"}}`)
	writeFile(t, dir+"agent-ae97b81ce0b0e991b.meta.json", `{"agentType":"general-purpose","requestShape":"foreground"}`)
	writeLines(t, dir+"agent-a000000000000000c.jsonl",
		`{"type":"user","isSidechain":true,"agentId":"a000000000000000c","promptId":"p0","message":{"role":"user","content":"review"}}`)
	writeFile(t, dir+"agent-a000000000000000c.meta.json", `{"agentType":"general-purpose"}`)
	// Agent 发起的子代理第一条也可能是同一个 promptId，meta 里有 toolUseId，不算
	writeLines(t, dir+"agent-b000000000000000a.jsonl",
		`{"type":"user","isSidechain":true,"agentId":"b000000000000000a","promptId":"p2","message":{"role":"user","content":"x"}}`)
	writeFile(t, dir+"agent-b000000000000000a.meta.json", `{"agentType":"Explore","toolUseId":"toolu_x"}`)

	var got []string
	for _, ev := range mustHistory(t, e, conv.HistoryRequest{File: file}).Events {
		if ev.Message == nil {
			continue
		}
		for _, block := range ev.Message.Content.Blocks {
			switch block.Type {
			case "tool_use":
				var in map[string]any
				_ = json.Unmarshal(block.Input, &in)
				got = append(got, fmt.Sprintf("调用 %s %s %v", block.ID, block.Name, in))
			case "tool_result":
				agentID := ""
				if ev.ToolUseResult != nil {
					agentID = ev.ToolUseResult.AgentID
				}
				got = append(got, fmt.Sprintf("结果 %s %s", block.ToolUseID, agentID))
			case "text":
				got = append(got, fmt.Sprintf("%s %s", ev.Type, block.Text))
			}
		}
	}
	want := []string{
		"user /code-review",
		"user /code-review low",
		"user /context",
		"调用 zeta-fork-ae97b81ce0b0e991b Skill map[skill:code-review]",
		"结果 zeta-fork-ae97b81ce0b0e991b ae97b81ce0b0e991b",
		"assistant calc.py:2 — important",
		"user /context",
		"assistant context usage",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("历史事件：\n%s\n应为：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// 查看页照补出来那一步的 id 和子代理 id 读记录：读得到这份记录
	agent := "ae97b81ce0b0e991b"
	subRes, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: transcript.ForkedCommandID(agent), AgentID: agent, Sessions: []string{session}}, sessions.SubagentChunk)
	if err != nil || subRes.Missing || subRes.Meta.AgentID != "ae97b81ce0b0e991b" {
		t.Fatalf("读补出来那一步的子代理：%v %+v", err, subRes)
	}
}

// 在子代理里跑的技能：记录里那条结果的 toolUseResult 带着子代理 id（Claude Code 2.x 实际写的字段：status 是 forked），
// 历史事件把它带上，聊天里那一步才点得进子代理查看页。就在主对话里跑的技能没有 agentId，不带。
func TestHistoryKeepsSubagentIDOfForkedSkill(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/33333333-3333-3333-3333-333333333333.jsonl"
	skill := func(message, id string) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"id":%q,"model":"claude-x","content":[{"type":"tool_use","id":%q,"name":"Skill","input":{"skill":"code-review"}}]},"uuid":%q}`, message, id, message)
	}
	result := func(uuid, id, toolUseResult string) string {
		return fmt.Sprintf(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":%q,"content":"done"}]},"toolUseResult":%s,"uuid":%q}`, id, toolUseResult, uuid)
	}
	writeLines(t, file,
		userLine("u1", "审一下"),
		skill("m1", "toolu_fork"),
		result("r1", "toolu_fork", `{"success":true,"commandName":"code-review","status":"forked","agentId":"aa652907e421fbd19","result":"[]"}`),
		skill("m2", "toolu_inline"),
		result("r2", "toolu_inline", `{"success":true,"commandName":"simplify"}`),
	)
	agents := map[string]*transcript.ToolUseResult{}
	for _, ev := range mustHistory(t, e, conv.HistoryRequest{File: file}).Events {
		if ev.Type != "user" || ev.Message == nil {
			continue
		}
		for _, block := range ev.Message.Content.Blocks {
			if block.Type == "tool_result" {
				agents[block.ToolUseID] = ev.ToolUseResult
			}
		}
	}
	if agents["toolu_fork"] == nil || agents["toolu_fork"].AgentID != "aa652907e421fbd19" || agents["toolu_inline"] != nil {
		t.Fatalf("各条结果带的 tool_use_result：%+v", agents)
	}
}

func TestHistoryServerToolsUsageFieldsToolReferenceAndTurnDuration(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/44444444-4444-4444-4444-444444444444.jsonl"
	writeLines(t, file,
		`{"type":"user","uuid":"u1","message":{"content":[{"type":"document","title":"spec.pdf","source":{"media_type":"application/pdf"}},{"type":"text","text":"check"}]}}`,
		`{"type":"assistant","uuid":"a1","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":30,"cache_creation_input_tokens":40,"cache_creation":{"ephemeral_5m_input_tokens":40},"speed":"fast"},"content":[`+
			`{"type":"redacted_thinking","data":"opaque"},`+
			`{"type":"server_tool_use","id":"srv_1","name":"advisor","input":{"q":"x"}},`+
			`{"type":"advisor_tool_result","tool_use_id":"srv_1","content":{"type":"advisor_result","text":"advice"}},`+
			`{"type":"tool_use","id":"ts_1","name":"ToolSearch","input":{"query":"demo"}}]}}`,
		`{"type":"user","uuid":"u2","message":{"content":[{"type":"tool_result","tool_use_id":"ts_1","content":[`+
			`{"type":"tool_reference","tool_name":"mcp__demo__fetch"},`+
			`{"type":"document","source":{"media_type":"application/pdf"}}]}]}}`,
		`{"type":"system","subtype":"turn_duration","durationMs":3456,"uuid":"d1"}`,
	)
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	if len(res.Events) != 4 {
		t.Fatalf("events = %d, want 4", len(res.Events))
	}
	// 用户消息保留 document 提示与正文
	if got := res.Events[0].Message.Content.Flatten(); got != "[Document: spec.pdf]\ncheck" {
		t.Errorf("user content = %q", got)
	}
	// assistant 保留 redacted_thinking、server_tool_use、advisor_tool_result，且 Raw 保留 cache_creation 与 speed
	aBlocks := res.Events[1].Message.Content.Blocks
	if len(aBlocks) != 4 || aBlocks[0].Type != "redacted_thinking" || aBlocks[1].Type != "server_tool_use" || aBlocks[2].Type != "advisor_tool_result" {
		t.Fatalf("assistant blocks = %+v", aBlocks)
	}
	if !strings.Contains(string(res.Events[1].Raw), `"ephemeral_5m_input_tokens":40`) || !strings.Contains(string(res.Events[1].Raw), `"speed":"fast"`) {
		t.Errorf("assistant raw usage lost fields: %s", res.Events[1].Raw)
	}
	// tool_result 保留 tool_reference 与 document
	trBlocks := res.Events[2].Message.Content.Blocks
	if len(trBlocks) != 1 || trBlocks[0].Content.Flatten() != "mcp__demo__fetch\n[Document: application/pdf]" {
		t.Errorf("tool_result flatten = %q", trBlocks[0].Content.Flatten())
	}
	// turn_duration 转成 system 事件并携带 duration_ms
	if res.Events[3].Type != "system" || res.Events[3].Subtype != "turn_duration" || !strings.Contains(string(res.Events[3].Raw), `"duration_ms":3456`) {
		t.Errorf("turn_duration event = %+v raw=%s", res.Events[3], res.Events[3].Raw)
	}
}

func TestHistoryCodexRollout(t *testing.T) {
	e := testEnv(t)
	sid := "01a24bc1-541c-7c71-8f02-a4b7b8b1edad"
	file := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "06", "rollout-2026-12-06T22-28-10-"+sid+".jsonl")
	writeLines(t, file,
		`{"ordinal":1,"timestamp":"2026-12-06T14:28:10.000Z","type":"session_meta","payload":{"id":"`+sid+`","session_id":"`+sid+`","cwd":"/work/repo","timestamp":"2026-12-06T14:28:10.000Z"}}`,
		`{"ordinal":2,"timestamp":"2026-12-06T14:28:11.000Z","type":"turn_context","payload":{"turn_id":"t1","cwd":"/work/repo","model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":3,"timestamp":"2026-12-06T14:28:12.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hello codex"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-06T14:28:13.000Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":1200,"cached_input_tokens":300,"output_tokens":150,"reasoning_output_tokens":50,"total_tokens":1700}}}}`,
		`{"ordinal":5,"timestamp":"2026-12-06T14:28:14.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi from codex"}]}}`,
	)

	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.Model != "gpt-5.4" || res.Effort != "high" {
		t.Fatalf("model/effort = %q/%q, want gpt-5.4/high", res.Model, res.Effort)
	}
	if len(res.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(res.Events))
	}
	if res.UsageBaseline == nil || res.UsageBaseline.Main.Input != 900 || res.UsageBaseline.Main.Output != 150 || res.UsageBaseline.Main.CacheRead != 300 {
		t.Fatalf("UsageBaseline = %+v, want main {900 150 300 0}", res.UsageBaseline)
	}
}

func TestZeroSubagentUsagesSafe(t *testing.T) {
	var zero harness.SubagentUsages
	if zero.Has("call_1") {
		t.Fatal("zero SubagentUsages.Has = true, want false")
	}
	buckets := map[claudestore.UsageBucket]ctxusage.APITokens{}
	zero.Add("call_1", buckets)
	if len(buckets) != 0 {
		t.Fatalf("zero SubagentUsages.Add mutated buckets: %+v", buckets)
	}
	if got := zero.Baseline(); got != nil {
		t.Fatalf("zero SubagentUsages.Baseline = %+v, want nil", got)
	}
	if got := zero.UnmatchedEvent(); got != nil {
		t.Fatalf("zero SubagentUsages.UnmatchedEvent = %+v, want nil", got)
	}
	if got := zero.Event("call_1"); got != nil {
		t.Fatalf("zero SubagentUsages.Event = %+v, want nil", got)
	}
}

func TestCodexUsageAcrossPagesAndInterruptedTurns(t *testing.T) {
	e := testEnv(t)
	file := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "06", "rollout-2026-12-06T22-28-10-019b1234-5678-7abc-def0-111111111111.jsonl")
	const user = `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"continue"}]}}`
	const count = `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":150,"cached_input_tokens":80,"output_tokens":18},"last_token_usage":{"input_tokens":50,"cached_input_tokens":40,"output_tokens":8}}}}`
	lines := []string{
		`{"type":"turn_context","payload":{"turn_id":"one","model":"gpt-6.3-astra"}}`, user,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":10}}}}`,
		user, count, count,
		`{"type":"event_msg","payload":{"type":"turn_aborted","turn_id":"one"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"two"}}`, user, count,
	}
	// 连续工具调用没有文字回复，最新页看不到第一轮。最后一笔用量在回答之后到达。
	for i := 0; i < sessions.MaxEvents*2; i++ {
		lines = append(lines, `{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"next"}]}}`)
	}
	lines = append(lines,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"model_context_window":475000,"total_token_usage":{"input_tokens":350,"cached_input_tokens":210,"output_tokens":38},"last_token_usage":{"input_tokens":200,"cached_input_tokens":130,"output_tokens":20}}}}`,
		`{"type":"turn_context","payload":{"turn_id":"three","model":"gpt-6.3-astra"}}`, user,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":210,"cached_input_tokens":200,"output_tokens":7}}}}`,
	)
	writeLines(t, file, lines...)
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	if res.Skipped == 0 || res.FullUsage == nil {
		t.Fatal("缺少分页或完整用量")
	}
	tracker := ctxusage.New()
	tracker.PrependHistory(res.FullUsage)
	u := tracker.Snapshot(nil)
	want := []ctxusage.Tokens{{Input: 70, CacheRead: 80, Output: 18}, {Input: 70, CacheRead: 130, Output: 20}, {Input: 10, CacheRead: 200, Output: 7}}
	if len(u.Turns) != len(want) || u.CostPartial || u.TotalCost == nil || !u.CostEstimated || u.ContextTokens == nil || *u.ContextTokens != 210 || u.ContextWindow == nil || *u.ContextWindow != 475000 {
		t.Fatalf("用量 = %+v", u)
	}
	for i, w := range want {
		if u.Turns[i].Tokens != w {
			t.Fatalf("第 %d 轮 = %+v，预期 %+v", i+1, u.Turns[i], w)
		}
	}
	earlier := mustHistory(t, e, conv.HistoryRequest{File: file, Paging: true, End: res.Skipped, Anchor: res.Anchor, Rest: true})
	if !earlier.UsageAlreadyCounted || earlier.FullUsage != nil || earlier.UsageBaseline != nil {
		t.Fatal("翻页不应重新汇总用量")
	}
}
