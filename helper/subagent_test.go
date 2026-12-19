package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

const testSession = "55555555-5555-5555-5555-555555555555"

func subagentLog(t *testing.T, e *env, agent, toolUse string, lines ...string) string {
	t.Helper()
	dir := e.Root + "/-p/" + testSession + "/subagents"
	path := dir + "/agent-" + agent + ".jsonl"
	writeLines(t, path, lines...)
	writeFile(t, dir+"/agent-"+agent+".meta.json", fmt.Sprintf(`{"toolUseId":%q,"agentType":"x","finished":true,"extra":1}`, toolUse))
	return path
}

func readSubagentAll(t *testing.T, e *env, toolUse string, chunk int) ([]conv.SubagentEvent, []conv.SubagentResult) {
	t.Helper()
	var events []conv.SubagentEvent
	var results []conv.SubagentResult
	offset, line := int64(0), int64(0)
	for i := 0; i < 100; i++ {
		res, err := sessions.ReadSubagent(e, conv.SubagentRequest{Offset: offset, Line: line, ToolUse: toolUse, Sessions: []string{testSession}}, chunk)
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, res)
		events = append(events, res.Events...)
		offset, line = res.Offset, res.Line
		if !res.More {
			return events, results
		}
	}
	t.Fatal("never finished")
	return nil, nil
}

func TestSubagentChunkedReadsSeeEveryLineOnce(t *testing.T) {
	e := testEnv(t)
	var lines []string
	lines = append(lines, `{"type":"user","message":{"content":"任务说明"}}`)
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"assistant","message":{"id":"m%d","content":[{"type":"text","text":"step %d %s"}]}}`, i, i, strings.Repeat("x", i*3)))
	}
	path := subagentLog(t, e, "a1", "toolu_1", lines...)
	longest := 0
	for _, l := range lines {
		longest = max(longest, len(l)+1)
	}
	full, _ := readSubagentAll(t, e, "toolu_1", 1<<20)
	// 块不比最长的一行短时，怎么分块都是同样的事件（比一行还短的块会跳过那一行，见下一个测试）
	for _, chunk := range []int{longest, longest + 1, longest + 97, 2*longest - 1, 1000} {
		events, results := readSubagentAll(t, e, "toolu_1", chunk)
		if len(events) != len(full) {
			t.Errorf("chunk %d: %d events, want %d", chunk, len(events), len(full))
			continue
		}
		for i := range events {
			if msgText(&events[i].Message) != msgText(&full[i].Message) {
				t.Errorf("chunk %d: event %d differs", chunk, i)
			}
		}
		last := results[len(results)-1]
		fi, _ := os.Stat(path)
		if last.Offset != fi.Size() || last.Line != int64(len(lines)) {
			t.Errorf("chunk %d: ended at %d/%d", chunk, last.Offset, last.Line)
		}
	}
	if !full[0].Prompt || msgText(&full[0].Message) != "任务说明" {
		t.Errorf("first event %+v", full[0])
	}
}

func TestSubagentSkipsAnOverlongLineAndWaitsForAnUnfinishedOne(t *testing.T) {
	e := testEnv(t)
	long := `{"type":"user","message":{"content":"` + strings.Repeat("z", 500) + `"}}`
	path := subagentLog(t, e, "a2", "toolu_2", `{"type":"user","message":{"content":"first"}}`, long, `{"type":"assistant","message":{"content":[{"type":"text","text":"after"}]}}`)
	events, _ := readSubagentAll(t, e, "toolu_2", 100)
	if got := []string{msgText(&events[0].Message), msgText(&events[1].Message)}; len(events) != 2 || got[0] != "first" || got[1] != "after" {
		t.Errorf("events %+v", events)
	}
	// 还没写完的超长行：位置不动，等它写完
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(path)
	_, _ = f.WriteString(`{"type":"user","message":{"content":"` + strings.Repeat("w", 300))
	f.Close()
	read, err := readSubagentChunkAt(t, path, fi.Size(), 3, 100)
	if err != nil || read.NextOffset != fi.Size() || read.Line != 3 || !read.Full || len(read.Data) != 0 {
		t.Errorf("unfinished long line: %+v %v", read, err)
	}
	req := conv.SubagentRequest{Offset: fi.Size(), Line: 3, ToolUse: "toolu_2", Sessions: []string{testSession}}
	wait, err := sessions.ReadSubagent(e, req, 100)
	if err != nil || wait.More || wait.Offset != req.Offset {
		t.Fatalf("没有完整记录时不应立刻重读 %+v %v", wait, err)
	}
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	resumed, err := sessions.ReadSubagent(e, req, 100)
	if err != nil || !resumed.More || resumed.Offset <= req.Offset || resumed.Line != 4 {
		t.Fatalf("换行后未跳过超长记录继续读取 %+v %v", resumed, err)
	}
}

func readSubagentChunkAt(t *testing.T, path string, offset, line int64, chunk int) (claudestore.SubagentRead, error) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return claudestore.ReadSubagentChunk(f, offset, line, chunk)
}

func TestSubagentFindsTheLogAndResetsWhenTheFileShrinks(t *testing.T) {
	e := testEnv(t)
	subagentLog(t, e, "a3", "toolu_3", `{"type":"user","message":{"content":"x"}}`)
	writeLines(t, e.Root+"/-p/"+testSession+"/subagents/agent-nometa.jsonl", `{"type":"user","message":{"content":"y"}}`)
	cases := []struct {
		req  conv.SubagentRequest
		want string
	}{
		{conv.SubagentRequest{ToolUse: "toolu_3", Sessions: []string{testSession}}, "a3"},
		{conv.SubagentRequest{ToolUse: "toolu_x", AgentID: "nometa", Sessions: []string{testSession}}, "nometa"},
		{conv.SubagentRequest{ToolUse: "toolu_x", AgentID: "a3", Sessions: []string{testSession}}, ""},
		{conv.SubagentRequest{ToolUse: "toolu_3", Sessions: []string{"66666666-6666-6666-6666-666666666666"}}, ""},
	}
	for _, c := range cases {
		res := mustSubagent(t, e, c.req)
		if res.Meta.AgentID != c.want || (c.want == "") != res.Missing {
			t.Errorf("%+v: %+v", c.req, res)
		}
	}
	res := mustSubagent(t, e, conv.SubagentRequest{Offset: 999, Line: 7, ToolUse: "toolu_3", Sessions: []string{testSession}})
	if !res.Reset || res.Line != 1 || len(res.Events) != 1 {
		t.Errorf("reset: %+v", res)
	}
	if !res.Meta.Finished || res.Meta.AgentType != "x" {
		t.Errorf("meta %+v", res.Meta)
	}
}

func TestSubagentPromptAfterLaunchedAndCompactAndQueued(t *testing.T) {
	e := testEnv(t)
	subagentLog(t, e, "a4", "toolu_4",
		`{"type":"launched","timestamp":"2026-12-01T00:00:00Z"}`,
		`{"type":"user","message":{"content":"initial prompt"}}`,
		`{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"auto","preTokens":120000,"postTokens":30000}}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":"follow-up note"}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"done"}]}}`,
	)
	res := mustSubagent(t, e, conv.SubagentRequest{ToolUse: "toolu_4", Sessions: []string{testSession}})
	if len(res.Events) != 4 {
		t.Fatalf("events = %d (%+v), want 4", len(res.Events), res.Events)
	}
	if !res.Events[0].Prompt || msgText(&res.Events[0].Message) != "initial prompt" {
		t.Errorf("first event should keep prompt mark: %+v", res.Events[0])
	}
	if res.Events[1].Type != "system" {
		t.Errorf("expected compact_boundary system event, got %+v", res.Events[1])
	}
	if res.Events[2].Type != "user" || res.Events[2].Prompt || msgText(&res.Events[2].Message) != "follow-up note" {
		t.Errorf("queued_command event = %+v", res.Events[2])
	}
	if res.Events[3].Type != "assistant" || msgText(&res.Events[3].Message) != "done" {
		t.Errorf("assistant event = %+v", res.Events[3])
	}
}
