package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/sessionstore"
	"github.com/dzshzx/Zeta/helper/transcript"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

func historyTexts(t *testing.T, e *env, req conv.HistoryRequest) ([]string, conv.HistoryResult) {
	t.Helper()
	res := mustHistory(t, e, req)
	var texts []string
	for _, ev := range res.Events {
		texts = append(texts, msgText(ev.Message))
	}
	return texts, res
}

func longAgySession(t *testing.T, file string, turns int) int {
	t.Helper()
	var lines []string
	stepIdx := 0
	events := 0
	for turn := 0; turn < turns; turn++ {
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\nturn %d\n</USER_REQUEST>"}`,
			stepIdx, turn))
		stepIdx++
		events++
		for i := 0; i < turn%9; i++ {
			id := fmt.Sprintf("c%d-%d", turn, i)
			if turn < 3 && i == 0 {
				lines = append(lines, fmt.Sprintf(
					`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","tool_calls":[{"id":%q,"name":"update_steps","args":{"steps":"[{\"title\":\"task-%d\",\"status\":\"IN_PROGRESS\"}]"}}]}`,
					stepIdx, id, turn))
			} else {
				lines = append(lines, fmt.Sprintf(
					`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","tool_calls":[{"id":%q,"name":"run_command","args":{"CommandLine":"\"echo ok\""}}]}`,
					stepIdx, id))
			}
			stepIdx++
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T07:00:02Z","tool_call_id":%q,"output":"ok"}`,
				stepIdx, id))
			stepIdx++
			events += 2
		}
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:03Z","model":"gemini-4-pro","content":"done %d"}`,
			stepIdx, turn))
		stepIdx++
		events++
	}
	writeLines(t, file, lines...)
	return events
}

func TestHistoryPagesBackToTheStart(t *testing.T) {
	e := testEnv(t)
	file := agyPath(e, "22222222-2222-2222-2222-222222222222")
	turns := 400
	if testing.Short() {
		turns = 120
	}
	total := longAgySession(t, file, turns)
	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	var pages [][]conv.HistoryEvent
	pages = append(pages, res.Events)
	if len(res.Events) > sessions.MaxEvents+sessions.MaxEvents/2 || res.Skipped == 0 {
		t.Fatalf("first page has %d events, skipped %d", len(res.Events), res.Skipped)
	}
	for res.Skipped > 0 {
		if len(res.TodoSeed) == 0 {
			t.Error("todo_seed is empty while the early update_steps calls are not loaded")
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
	file := agyPath(e, "33333333-3333-3333-3333-333333333333")
	writeLines(t, file,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\na\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","content":"A"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:02Z","content":"<USER_REQUEST>\nb\n</USER_REQUEST>"}`,
	)
	for _, req := range []conv.HistoryRequest{
		{File: file, Paging: true, End: 2, Anchor: "step-0"},
		{File: file, Paging: true, End: 0},
		{File: file, Paging: true, End: 4},
		{File: file, Paging: true, End: math.MaxInt},
	} {
		res := mustHistory(t, e, req)
		if !res.Stale || len(res.Events) != 0 {
			t.Errorf("%+v: %+v", req, res)
		}
	}
	texts, res := historyTexts(t, e, conv.HistoryRequest{File: file, Paging: true, End: 2, Anchor: "step-1"})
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
	events[30] = user
	b := sessions.PageStarts(events)
	if got := sessions.PageStart(b, 80, 50); got != 30 {
		t.Errorf("nearest turn start: %d", got)
	}
	events[30] = call("30")
	if got := sessions.PageStart(sessions.PageStarts(events), 80, 50); got != 30 {
		t.Errorf("nearest safe cut: %d", got)
	}
	if got := sessions.PageStart(b, 60, 50); got != 0 {
		t.Errorf("less than half a page left: %d", got)
	}
	far := []conv.HistoryEvent{call("far")}
	for i := 0; i < 90; i++ {
		far = append(far, conv.HistoryEvent{Type: "assistant", Message: &transcript.Message{}})
	}
	far = append(far, result("far"))
	if got := sessions.PageStart(sessions.PageStarts(far), 91, 40); got != 51 {
		t.Errorf("no good cut: %d", got)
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
	buckets := map[sessionstore.UsageBucket]ctxusage.APITokens{}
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

func TestAgyHistoryFullUsageAcrossPagesAndStableTurnIDs(t *testing.T) {
	e := testEnv(t)
	rootID := "44444444-4444-4444-8444-444444444444"
	subID := "55555555-5555-4555-8555-555555555555"
	rootFile := agyPath(e, rootID)
	subFile := agyPath(e, subID)

	writeLines(t, subFile,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T06:00:05Z","model":"gemini-4-carbon-high","input_tokens":10000,"cache_read_tokens":50000,"output_tokens":1000}`,
	)

	var lines []string
	stepIdx := 0
	const totalTurns = 60
	for turn := 0; turn < totalTurns; turn++ {
		lines = append(lines, fmt.Sprintf(
			`{"step_index":%d,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-23T06:%02d:00Z","content":"<USER_REQUEST>\nturn %d\n</USER_REQUEST>"}`,
			stepIdx, turn%60, turn+1))
		stepIdx++
		if turn == 1 {
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T06:01:01Z","model":"gemini-4-neon-xhigh","input_tokens":1000,"cache_read_tokens":10000,"output_tokens":100,"tool_calls":[{"id":"call-early-sub","name":"invoke_subagent","args":{"TypeName":"\"revise\""}}]}`,
				stepIdx))
			stepIdx++
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-23T06:01:10Z","content":"conversationId: %s"}`,
				stepIdx, subID))
			stepIdx++
		} else {
			for j := 0; j < 2; j++ {
				id := fmt.Sprintf("c-%d-%d", turn, j)
				lines = append(lines, fmt.Sprintf(
					`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T06:%02d:01Z","model":"gemini-4-neon-xhigh","input_tokens":500,"cache_read_tokens":5000,"output_tokens":50,"tool_calls":[{"id":%q,"name":"run_command","args":{"CommandLine":"\"echo ok\""}}]}`,
					stepIdx, turn%60, id))
				stepIdx++
				lines = append(lines, fmt.Sprintf(
					`{"step_index":%d,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-23T06:%02d:02Z","tool_call_id":%q,"output":"ok"}`,
					stepIdx, turn%60, id))
				stepIdx++
			}
			lines = append(lines, fmt.Sprintf(
				`{"step_index":%d,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T06:%02d:03Z","model":"gemini-4-neon-xhigh","input_tokens":500,"cache_read_tokens":5000,"output_tokens":50,"content":"done %d"}`,
				stepIdx, turn%60, turn+1))
			stepIdx++
		}
	}
	writeLines(t, rootFile, lines...)

	res := mustHistory(t, e, conv.HistoryRequest{File: rootFile})
	if res.Skipped == 0 || res.FullUsage == nil {
		t.Fatalf("长 Antigravity 会话首次打开应分页且返回 FullUsage：skipped=%d fullUsage=%v", res.Skipped, res.FullUsage != nil)
	}
	tracker := ctxusage.New()
	tracker.SetLedgerMode(true)
	tracker.PrependHistory(res.FullUsage)
	u := tracker.SnapshotFor(nil, "agy")
	if u.Incomplete {
		t.Fatal("FullUsage 完整账本不应标 Incomplete")
	}
	if len(u.Turns) != totalTurns {
		t.Fatalf("FullUsage 应包含全部 %d 轮，实际 %d 轮", totalTurns, len(u.Turns))
	}
	// 早期第 2 轮的子代理（10000 input）必须归属在第 2 轮中，而非被分页丢弃
	if u.Turns[1].Tokens.Input != 11000 {
		t.Fatalf("第 2 轮应含早期子代理 10000 + 主步 1000 = 11000，实际 %+v", u.Turns[1].Tokens)
	}
	// 尾页的每个用户消息都必须携带与 Turns 匹配的稳定 TurnID（step-<N>）
	turnByID := map[string]bool{}
	for _, trn := range u.Turns {
		turnByID[trn.TurnID] = true
	}
	userSeen := 0
	for _, ev := range res.Events {
		if ev.Type == "user" && ev.TurnID != "" {
			userSeen++
			if !turnByID[ev.TurnID] {
				t.Fatalf("历史用户消息 TurnID=%q 未在 FullUsage.Turns 中找到", ev.TurnID)
			}
		}
	}
	if userSeen == 0 {
		t.Fatal("历史用户消息缺少稳定 TurnID，回答底栏 TurnStats 将断链")
	}

	earlier := mustHistory(t, e, conv.HistoryRequest{File: rootFile, Paging: true, End: res.Skipped, Anchor: res.Anchor, Rest: true})
	if !earlier.UsageAlreadyCounted || earlier.FullUsage != nil {
		t.Fatalf("翻页不应重复统计用量：already=%v full=%v", earlier.UsageAlreadyCounted, earlier.FullUsage != nil)
	}
}
