package agystore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUsageReaderAndHistoryUsageCoverSubagentsAndSwarm(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "11111111-1111-1111-1111-111111111111"
	subID := "22222222-2222-2222-2222-222222222222"
	nestedID := "33333333-3333-3333-3333-333333333333"
	alphaID := "44444444-4444-4444-4444-444444444444"
	betaID := "55555555-5555-5555-5555-555555555555"

	writeTestTranscript(t, agyDir, nestedID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:05Z","model":"gemini-4-carbon-high","input_tokens":400,"cache_read_tokens":1000,"output_tokens":40}`,
	)
	writeTestTranscript(t, agyDir, subID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:02Z","model":"gemini-4-hydrogen-high","input_tokens":600,"cache_read_tokens":1500,"output_tokens":60,"tool_calls":[{"id":"call-nested","name":"invoke_subagent","args":{"TypeName":"\"research\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:00:06Z","content":"conversationId: `+nestedID+`"}`,
	)
	alphaPath := writeTestTranscript(t, agyDir, alphaID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:03Z","model":"gemini-4-neon-medium","input_tokens":700,"cache_read_tokens":2000,"output_tokens":70}`,
	)
	writeTestTranscript(t, agyDir, betaID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:04Z","model":"gemini-4-hydrogen-low","input_tokens":800,"cache_read_tokens":2500,"output_tokens":0,"thought_tokens":80}`,
	)
	rootPath := writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-02T01:00:00Z","content":"<USER_REQUEST>\n跑任务\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:01Z","model":"gemini-4-neon-high","input_tokens":1000,"cache_read_tokens":3000,"output_tokens":100,"tool_calls":[{"id":"call-sub","name":"invoke_subagent","args":{"TypeName":"\"research\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:00:07Z","content":"conversationId: `+subID+`"}`,
	)

	// 写入 swarm/members.json（含协调者自己，以及在跑的 alpha 与已 kill 的 beta）
	membersJSON := `{"title":"Demo","members":{` +
		`"coordinator":{"name":"coordinator","conversation_id":"` + rootID + `"},` +
		`"alpha":{"name":"alpha","conversation_id":"` + alphaID + `"},` +
		`"beta":{"name":"beta","conversation_id":"` + betaID + `","killed":true}` +
		`}}`
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, rootID), "members.json"), membersJSON)

	reader := NewUsageReader()
	live := reader.ReadSession(agyDir, rootID)
	if live == nil {
		t.Fatal("ReadSession 返回 nil")
	}
	if live.MainTotal != [3]int64{1000, 100, 3000} || live.MainLatestModel != "gemini-4-neon-high" {
		t.Fatalf("Main = %v (%q), want [1000 100 3000] gemini-4-neon-high", live.MainTotal, live.MainLatestModel)
	}
	wantChildren := map[string][3]int64{
		"gemini-4-hydrogen-high": {600, 60, 1500},
		"gemini-4-carbon-high":   {400, 40, 1000},
		"gemini-4-neon-medium":   {700, 70, 2000},
		"gemini-4-hydrogen-low":  {800, 80, 2500},
	}
	for m, want := range wantChildren {
		if got := live.ChildModels[m]; got != want {
			t.Errorf("live.ChildModels[%s] = %v, want %v", m, got, want)
		}
	}
	if len(live.ChildModels) != len(wantChildren) {
		t.Fatalf("live.ChildModels len = %d, want %d: %+v", len(live.ChildModels), len(wantChildren), live.ChildModels)
	}

	// HistoryUsage 与 ReadSession 基线一致，且把 invoke_subagent 挂到 ByCall，swarm 成员挂到 Unmatched
	hist := HistoryUsage(agyDir, rootPath)
	if hist.MainTotal != live.MainTotal {
		t.Fatalf("hist.MainTotal = %v, want %v", hist.MainTotal, live.MainTotal)
	}
	if hist.ByCall["call-sub"]["gemini-4-hydrogen-high"] != [3]int64{600, 60, 1500} ||
		hist.ByCall["call-sub"]["gemini-4-carbon-high"] != [3]int64{400, 40, 1000} {
		t.Fatalf("hist.ByCall = %+v", hist.ByCall)
	}
	if hist.Unmatched["gemini-4-neon-medium"] != [3]int64{700, 70, 2000} ||
		hist.Unmatched["gemini-4-hydrogen-low"] != [3]int64{800, 80, 2500} {
		t.Fatalf("hist.Unmatched = %+v", hist.Unmatched)
	}
	for m, want := range wantChildren {
		if got := hist.ChildModels[m]; got != want {
			t.Errorf("hist.ChildModels[%s] = %v, want %v", m, got, want)
		}
	}

	// 追加一行新步数到 alpha，验证 stat 缓存自动失效并增量更新
	f, err := os.OpenFile(alphaPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n" + `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:09Z","model":"gemini-4-neon-medium","input_tokens":300,"cache_read_tokens":2700,"output_tokens":30}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	live2 := reader.ReadSession(agyDir, rootID)
	if got := live2.ChildModels["gemini-4-neon-medium"]; got != [3]int64{1000, 100, 4700} {
		t.Fatalf("after append alpha = %v, want [1000 100 4700]", got)
	}
}

func TestUsageReaderResolvesWorkerModelAndSkipsZeroTokens(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "66666666-6666-6666-6666-666666666666"
	childID := "77777777-7777-7777-7777-777777777777"

	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:01Z","model":"gemini-pro-orchestrator-neon","input_tokens":1000,"cache_read_tokens":2000,"output_tokens":100}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:02Z","model":"gemini-flash-worker-agy","input_tokens":300,"cache_read_tokens":500,"output_tokens":30,"tool_calls":[{"id":"call-c","name":"invoke_subagent","args":{"TypeName":"\"research\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:00:03Z","content":"conversationId: `+childID+`"}`,
	)
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:02Z","model":"gemini-4-hydrogen-high","input_tokens":0,"cache_read_tokens":0,"output_tokens":0}`,
	)

	reader := NewUsageReader()
	live := reader.ReadSession(agyDir, rootID)
	if live == nil {
		t.Fatal("ReadSession 返回 nil")
	}
	if live.MainLatestModel != "gemini-pro-orchestrator-neon" {
		t.Fatalf("MainLatestModel = %q, want gemini-pro-orchestrator-neon", live.MainLatestModel)
	}
	if live.MainTotal != [3]int64{1300, 130, 2500} {
		t.Fatalf("MainTotal = %v, want [1300 130 2500]", live.MainTotal)
	}
	if len(live.ChildModels) != 0 {
		t.Fatalf("零 token 子代理不应写入 ChildModels: %+v", live.ChildModels)
	}
}
