package agystore

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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

func TestWalkUsageStepsTreeWorkerModelAndThoughtTokens(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "11111111-1111-1111-1111-111111111111"
	subID := "22222222-2222-2222-2222-222222222222"
	nestedID := "33333333-3333-3333-3333-333333333333"
	alphaID := "44444444-4444-4444-4444-444444444444"
	betaID := "55555555-5555-5555-5555-555555555555"
	zetaChildID := "66666666-6666-6666-6666-666666666666"
	bareWorkerID := "77777777-7777-7777-7777-777777777777"

	// 顶层会话通过 ZetaMeta 设定模型 gemini-pro-orchestrator-neon，并含 worker 步骤、普通步骤与 invoke_subagent
	writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-02T01:00:00Z","content":"<USER_REQUEST>\n跑任务\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:01Z","model":"gemini-flash-worker-agy","input_tokens":100,"cache_read_tokens":200,"output_tokens":30,"thought_tokens":10}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:02Z","model":"gemini-4-carbon-high","input_tokens":1000,"cache_read_tokens":3000,"output_tokens":413,"thought_tokens":95,"tool_calls":[{"id":"call-sub","name":"invoke_subagent","args":{"TypeName":"\"research\""}}]}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:00:07Z","content":"conversationId: `+subID+`"}`,
	)
	WriteZetaMeta(agyDir, rootID, ZetaMeta{Model: "gemini-pro-orchestrator-neon", Effort: "high"})

	// 一级子代理又派二级子代理，且 output_tokens == 0 时回退取 thought_tokens
	writeTestTranscript(t, agyDir, subID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:03Z","model":"gemini-4-hydrogen-high","input_tokens":600,"cache_read_tokens":1500,"output_tokens":0,"thought_tokens":80,"tool_calls":[{"id":"call-nested","name":"invoke_subagent","args":{"Role":"\"reviewer\""}}]}`,
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-02T01:00:05Z","content":"conversationId: `+nestedID+`"}`,
	)
	writeTestTranscript(t, agyDir, nestedID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:04Z","model":"claude-opus-5-5-high","input_tokens":-5,"cache_read_tokens":1000,"cache_write_5m_tokens":120,"cache_write_1h_tokens":30,"output_tokens":50}`,
		// 零 token 步骤必须跳过
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:04.5Z","model":"claude-opus-5-5-high","input_tokens":0,"cache_read_tokens":0,"output_tokens":0}`,
	)

	// /swarm 成员（含 killed）
	writeTestTranscript(t, agyDir, alphaID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:06Z","model":"gemini-4-neon-medium","input_tokens":700,"cache_read_tokens":2000,"output_tokens":70}`,
	)
	writeTestTranscript(t, agyDir, betaID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:06.5Z","model":"gemini-4-hydrogen-low","input_tokens":800,"cache_read_tokens":2500,"output_tokens":80}`,
	)
	membersJSON := `{"title":"Demo","members":{` +
		`"coordinator":{"name":"coordinator","role":"coordinator","conversation_id":"` + rootID + `"},` +
		`"alpha":{"name":"alpha","role":"worker","conversation_id":"` + alphaID + `"},` +
		`"beta":{"name":"beta","conversation_id":"` + betaID + `","killed":true}` +
		`}}`
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, rootID), "members.json"), membersJSON)

	// 仅靠 .zeta_meta.json Parent 挂接的后代会话
	writeTestTranscript(t, agyDir, zetaChildID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:08Z","model":"gemini-4-neon-high","input_tokens":200,"output_tokens":20}`,
	)
	WriteZetaMeta(agyDir, zetaChildID, ZetaMeta{Parent: rootID})

	// 无 ZetaMeta 与前序非 worker 模型的独立顶层会话，worker 模型应原样保留
	writeTestTranscript(t, agyDir, bareWorkerID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-02T01:00:09Z","model":"gemini-flash-worker-agy","input_tokens":300,"output_tokens":30}`,
	)

	if files := AllTranscriptFiles(agyDir); len(files) != 7 {
		t.Fatalf("AllTranscriptFiles = %d, want 7", len(files))
	}

	treeSteps, err := ReadSessionTreeUsage(agyDir, rootID)
	if err != nil {
		t.Fatalf("ReadSessionTreeUsage: %v", err)
	}
	if len(treeSteps) != 7 {
		t.Fatalf("ReadSessionTreeUsage len = %d, want 7: %+v", len(treeSteps), treeSteps)
	}

	byKey := map[string]StepUsage{}
	var allSteps []StepUsage
	if err := WalkUsageSteps(agyDir, func(su StepUsage) error {
		allSteps = append(allSteps, su)
		byKey[su.Ukey] = su
		return nil
	}); err != nil {
		t.Fatalf("WalkUsageSteps: %v", err)
	}
	if len(allSteps) != 8 || len(byKey) != 8 {
		t.Fatalf("WalkUsageSteps got %d steps (%d unique keys), want 8", len(allSteps), len(byKey))
	}

	// 验证 worker 模型从 ZetaMeta 继承且不重复叠加 ThoughtTokens
	s1 := byKey["agy:"+rootID+":1"]
	if s1.Model != "gemini-pro-orchestrator-neon" || s1.RawModel != "gemini-flash-worker-agy" || !s1.IsWorkerModel ||
		s1.Agent != "main" || s1.RootSessionID != rootID || s1.ParentSessionID != "" ||
		s1.OutputTokens != 30 || s1.ReasoningTokens != 10 {
		t.Fatalf("root step 1 = %+v", s1)
	}
	// OutputTokens 已包含 ThoughtTokens（413 != 413+95）
	s2 := byKey["agy:"+rootID+":2"]
	if s2.Model != "gemini-4-carbon-high" || s2.OutputTokens != 413 || s2.ReasoningTokens != 95 || s2.Effort != "high" {
		t.Fatalf("root step 2 = %+v", s2)
	}
	// OutputTokens == 0 回退取 ThoughtTokens
	sSub := byKey["agy:"+subID+":0"]
	if sSub.RootSessionID != rootID || sSub.ParentSessionID != rootID || sSub.Agent != "research" ||
		sSub.OutputTokens != 80 || sSub.ReasoningTokens != 80 {
		t.Fatalf("sub step = %+v", sSub)
	}
	// 嵌套子代理归属到 rootID，负输入归零，保留 5m/1h cache write
	sNested := byKey["agy:"+nestedID+":0"]
	if sNested.RootSessionID != rootID || sNested.ParentSessionID != subID || sNested.Agent != "reviewer" ||
		sNested.FreshInputTokens != 0 || sNested.CachedInputTokens != 1000 ||
		sNested.CacheWrite5mTokens != 120 || sNested.CacheWrite1hTokens != 30 || sNested.CacheWriteTokens != 150 {
		t.Fatalf("nested step = %+v", sNested)
	}
	// swarm 成员与 ZetaMeta 子会话归属到 rootID
	if got := byKey["agy:"+alphaID+":0"]; got.RootSessionID != rootID || got.Agent != "worker" {
		t.Fatalf("swarm alpha = %+v", got)
	}
	if got := byKey["agy:"+betaID+":0"]; got.RootSessionID != rootID || got.Agent != "beta" {
		t.Fatalf("swarm beta = %+v", got)
	}
	if got := byKey["agy:"+zetaChildID+":0"]; got.RootSessionID != rootID || got.ParentSessionID != rootID {
		t.Fatalf("zeta child = %+v", got)
	}
	// 无 ZetaMeta 的裸 worker 会话保留原模型名
	if got := byKey["agy:"+bareWorkerID+":0"]; got.RootSessionID != bareWorkerID || got.Model != "gemini-flash-worker-agy" || !got.IsWorkerModel {
		t.Fatalf("bare worker = %+v", got)
	}
}

func TestScanTranscriptUsageIncrementalAndSessionGraph(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "aaaaaaaa-1111-2222-3333-444444444444"
	childID := "bbbbbbbb-1111-2222-3333-444444444444"

	rootPath := TranscriptPath(agyDir, rootID)
	if err := os.MkdirAll(filepath.Dir(rootPath), 0o755); err != nil {
		t.Fatal(err)
	}
	// 第一批：PLANNER_RESPONSE 发出 invoke_subagent，尾行未带换行符暂不消费
	chunk1 := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-03T01:00:00Z","model":"gemini-4-neon-high","input_tokens":500,"output_tokens":50,"tool_calls":[{"id":"call-1","name":"invoke_subagent","args":{"Role":"\"builder\""}}]}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"GENERIC","status":"DONE","tool_call_id":"call-1"`
	if err := os.WriteFile(rootPath, []byte(chunk1), 0o644); err != nil {
		t.Fatal(err)
	}
	res1, err := ScanTranscriptUsage(agyDir, rootPath, TranscriptUsageState{})
	if err != nil {
		t.Fatalf("ScanTranscriptUsage 1: %v", err)
	}
	if !res1.FilesRead || len(res1.Steps) != 1 || len(res1.State.InvokedChildren) != 0 ||
		res1.Steps[0].RootSessionID != "" || res1.Steps[0].Agent != "" {
		t.Fatalf("res1 = %+v", res1)
	}
	if StableFileKey(rootPath) != rootID+"/transcript.jsonl" {
		t.Fatalf("StableFileKey = %q", StableFileKey(rootPath))
	}

	// 补全第二批：GENERIC 结果补全并新增一步 worker 模型步骤（须延续上一批的 RealModel）
	f, err := os.OpenFile(rootPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	chunk2 := `,"created_at":"2026-12-03T01:00:01Z","content":"Created the following subagent: ` + childID + `"}` + "\n" +
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-03T01:00:02Z","model":"gemini-flash-worker-agy","input_tokens":100,"output_tokens":10}` + "\n"
	_, werr := f.WriteString(chunk2)
	_ = f.Close()
	if werr != nil {
		t.Fatal(werr)
	}

	res2, err := ScanTranscriptUsage(agyDir, rootPath, res1.State)
	if err != nil {
		t.Fatalf("ScanTranscriptUsage 2: %v", err)
	}
	if !res2.FilesRead || len(res2.Steps) != 1 || len(res2.State.InvokedChildren) != 1 {
		t.Fatalf("res2 = %+v", res2)
	}
	if res2.Steps[0].Model != "gemini-4-neon-high" || !res2.Steps[0].IsWorkerModel {
		t.Fatalf("incremental worker model = %+v", res2.Steps[0])
	}

	// 未变化再次扫描直接跳过
	resIdle, err := ScanTranscriptUsage(agyDir, rootPath, res2.State)
	if err != nil || resIdle.FilesRead || len(resIdle.Steps) != 0 {
		t.Fatalf("unchanged resIdle = (%+v, %v)", resIdle, err)
	}

	// 仅传入缓存的 invokedByParent 给 BuildSessionGraph（不重读 transcript）也能解析拓扑
	writeTestTranscript(t, agyDir, childID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-03T01:00:01Z","model":"gemini-4-hydrogen-high","input_tokens":50,"output_tokens":5}`,
	)
	g := BuildSessionGraph(agyDir, map[string][]ChildSessionRef{rootID: res2.State.InvokedChildren})
	if g.RootOf(childID) != rootID || g.ParentOf(childID) != rootID || g.AgentOf(childID) != "builder" {
		t.Fatalf("graph mismatch: root=%s parent=%s agent=%s", g.RootOf(childID), g.ParentOf(childID), g.AgentOf(childID))
	}
	if !slices.Equal(g.DescendantsOf(rootID), []string{childID}) {
		t.Fatalf("DescendantsOf = %v", g.DescendantsOf(rootID))
	}
}

func TestBuildSessionGraphSQLiteDBChildrenAndCycleGuard(t *testing.T) {
	if sqlite3Path() == "" {
		t.Skip("sqlite3 not installed")
	}
	agyDir := t.TempDir()
	rootID := "11111111-aaaa-bbbb-cccc-000000000001"
	dbChildID := "22222222-aaaa-bbbb-cccc-000000000002"
	cycA := "33333333-aaaa-bbbb-cccc-000000000003"
	cycB := "44444444-aaaa-bbbb-cccc-000000000004"

	writeTestTranscript(t, agyDir, rootID, `{"step_index":0,"type":"PLANNER_RESPONSE","created_at":"2026-12-03T00:00:00Z","model":"gemini-4-neon","input_tokens":10,"output_tokens":1}`)
	writeTestTranscript(t, agyDir, dbChildID, `{"step_index":0,"type":"PLANNER_RESPONSE","created_at":"2026-12-03T00:00:01Z","model":"gemini-4-neon","input_tokens":20,"output_tokens":2}`)
	writeTestTranscript(t, agyDir, cycA, `{"step_index":0,"type":"PLANNER_RESPONSE","created_at":"2026-12-03T00:00:02Z","model":"gemini-4-neon","input_tokens":30,"output_tokens":3}`)
	writeTestTranscript(t, agyDir, cycB, `{"step_index":0,"type":"PLANNER_RESPONSE","created_at":"2026-12-03T00:00:03Z","model":"gemini-4-neon","input_tokens":40,"output_tokens":4}`)

	// 写入互为父子的 ZetaMeta 环，验证不死循环
	WriteZetaMeta(agyDir, cycA, ZetaMeta{Parent: cycB})
	WriteZetaMeta(agyDir, cycB, ZetaMeta{Parent: cycA})

	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	sql := `
CREATE TABLE conversation_summaries (
  conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL DEFAULT "",
  workspace_uris text NOT NULL DEFAULT "", status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "", not_fully_idle numeric NOT NULL DEFAULT 0,
  killed numeric NOT NULL DEFAULT 0, last_user_input_time datetime NOT NULL DEFAULT ""
);
INSERT INTO conversation_summaries (conversation_id, step_count, parent_conversation_id) VALUES
  ('` + rootID + `', 1, ''),
  ('` + dbChildID + `', 1, '` + rootID + `');`
	if out, err := exec.Command(sqlite3Path(), dbPath, sql).CombinedOutput(); err != nil {
		t.Fatalf("init sqlite: %v %s", err, out)
	}

	g := BuildSessionGraph(agyDir, nil)
	if g.RootOf(dbChildID) != rootID || g.ParentOf(dbChildID) != rootID {
		t.Fatalf("dbChild graph = root:%s parent:%s", g.RootOf(dbChildID), g.ParentOf(dbChildID))
	}
	if !strings.Contains(strings.Join(g.DescendantsOf(rootID), ","), dbChildID) {
		t.Fatalf("root descendants = %v", g.DescendantsOf(rootID))
	}
	// cycA -> cycB 形成后，cycB -> cycA 的反向环边被拦截，确保存在明确根
	if g.RootOf(cycA) != g.RootOf(cycB) {
		t.Fatalf("cycle guard failed: cycA root=%s cycB root=%s", g.RootOf(cycA), g.RootOf(cycB))
	}
}

func TestScanTranscriptUsageRewriteAndAtomicReplace(t *testing.T) {
	agyDir := t.TempDir()
	sid := "cccccccc-1111-2222-3333-444444444444"
	line0 := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T05:00:00Z","model":"gemini-4-neon-high","input_tokens":100,"output_tokens":10}`
	path := writeTestTranscript(t, agyDir, sid, line0)

	res1, err := ScanTranscriptUsage(agyDir, path, TranscriptUsageState{})
	if err != nil || !res1.FilesRead || len(res1.Steps) != 1 || res1.Steps[0].FreshInputTokens != 100 {
		t.Fatalf("res1 = (%+v, %v)", res1, err)
	}
	if res1.State.Ino == 0 || res1.State.MtimeNs == 0 || len(res1.State.HeadAnchor) == 0 || len(res1.State.TailAnchor) == 0 {
		t.Fatalf("res1 state should populate file fingerprint: %+v", res1.State)
	}

	// 验证持久化 JSON 往返兼容（模拟 usagestats 写入/读取 SQLite）
	rawState, err := json.Marshal(res1.State)
	if err != nil {
		t.Fatal(err)
	}
	var persisted TranscriptUsageState
	if err := json.Unmarshal(rawState, &persisted); err != nil {
		t.Fatal(err)
	}

	// 旧版缓存（仅含 offset + scanned，不含指纹字段）在文件未变时直接跳过，不引发全量重扫
	legacy := TranscriptUsageState{Offset: res1.State.Offset, Scanned: true}
	resLegacy, err := ScanTranscriptUsage(agyDir, path, legacy)
	if err != nil || resLegacy.FilesRead || len(resLegacy.Steps) != 0 {
		t.Fatalf("legacy unchanged should skip: (%+v, %v)", resLegacy, err)
	}

	// 原地重写（同 inode、新文件长度大于原文件，头部与尾部锚点变化）：回退到 0 重扫
	rewritten := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T05:00:00Z","model":"gemini-4-neon-high","content":"REWRITTEN_PADDING_0123456789_0123456789","input_tokens":200,"output_tokens":20}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T05:00:01Z","model":"gemini-4-neon-high","input_tokens":50,"output_tokens":5}` + "\n"
	if err := os.WriteFile(path, []byte(rewritten), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)

	res2, err := ScanTranscriptUsage(agyDir, path, persisted)
	if err != nil || !res2.FilesRead || len(res2.Steps) != 2 {
		t.Fatalf("in-place rewrite should rescan from 0: (%+v, %v)", res2, err)
	}
	if res2.Steps[0].FreshInputTokens != 200 || res2.Steps[1].FreshInputTokens != 50 {
		t.Fatalf("rewritten steps = %+v", res2.Steps)
	}

	// 原子替换（新 inode、长度不短于原文件）：检测到 inode 变更并从头重扫
	tmpPath := path + ".tmp"
	replaced := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T05:00:00Z","model":"gemini-4-neon-high","content":"REWRITTEN_PADDING_0123456789_0123456789","input_tokens":300,"output_tokens":30}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T05:00:01Z","model":"gemini-4-neon-high","input_tokens":50,"output_tokens":5}` + "\n" +
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T05:00:02Z","model":"gemini-4-neon-high","input_tokens":60,"output_tokens":6}` + "\n"
	if err := os.WriteFile(tmpPath, []byte(replaced), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		t.Fatal(err)
	}

	res3, err := ScanTranscriptUsage(agyDir, path, res2.State)
	if err != nil || !res3.FilesRead || len(res3.Steps) != 3 {
		t.Fatalf("atomic replace should rescan from 0: (%+v, %v)", res3, err)
	}
	if res3.Steps[0].FreshInputTokens != 300 || res3.Steps[2].FreshInputTokens != 60 {
		t.Fatalf("replaced steps = %+v", res3.Steps)
	}

	// 非旧版状态（已带 Ino/MtimeNs）若缺失锚点且文件有新增内容，必须视为不可信并从头重扫
	broken := res3.State
	broken.HeadAnchor = nil
	broken.TailAnchor = nil
	broken.MtimeNs-- // 避开快速跳过，模拟文件变动后进入锚点校验
	res4, err := ScanTranscriptUsage(agyDir, path, broken)
	if err != nil || !res4.FilesRead || len(res4.Steps) != 3 || len(res4.State.HeadAnchor) == 0 || len(res4.State.TailAnchor) == 0 {
		t.Fatalf("missing anchors on non-legacy state should rescan and refill anchors: (%+v, %v)", res4, err)
	}

	// readAnchors 在偏移超过文件长度时必须报告 ok=false（避免并发截断后产生空锚点）
	f, _, err := fsutil.OpenRegularFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if h, tl, ok := readAnchors(f, res4.State.Offset+1024); ok || h != nil || tl != nil {
		t.Fatalf("readAnchors beyond EOF should fail: ok=%v head=%v tail=%v", ok, h, tl)
	}
}

func TestUsageReaderAndSessionGraphCoverSubagentsRegistryAndSharedCacheRace(t *testing.T) {
	agyDir := t.TempDir()
	rootID := "88888888-1111-4222-8333-000000000001"
	coordID := "88888888-1111-4222-8333-000000000002"
	workerID := "88888888-1111-4222-8333-000000000003"
	swarmID := "88888888-1111-4222-8333-000000000004"

	// 仅通过 .system_generated/subagents/*.json 登记多层后代（无 invoke_subagent 结果且无 SQLite DB）
	writeSubagentReg(t, agyDir, rootID, coordID, "DeepCoder", "Boost Coordinator", "SUBAGENT_STATE_ALIVE", 1)
	writeSubagentReg(t, agyDir, coordID, workerID, "DeepCoderWorkerL0", "L0 Worker", "SUBAGENT_STATE_ALIVE", 2)

	rootPath := writeTestTranscript(t, agyDir, rootID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:00:00Z","model":"gemini-4-neon-high","input_tokens":500,"cache_read_tokens":1000,"output_tokens":50}`,
	)
	writeTestTranscript(t, agyDir, coordID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:00:01Z","model":"gemini-4-hydrogen-high","input_tokens":300,"cache_read_tokens":600,"output_tokens":30}`,
	)
	writeTestTranscript(t, agyDir, workerID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:00:02Z","model":"gemini-4-carbon-high","input_tokens":200,"cache_read_tokens":400,"output_tokens":20}`,
	)
	writeTestTranscript(t, agyDir, swarmID,
		`{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T01:00:03Z","model":"gemini-4-neon-medium","input_tokens":100,"cache_read_tokens":200,"output_tokens":10}`,
	)
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, rootID), "swarm.json"), `{"version":1,"backend":"local","swarm_id":"s-usage"}`)
	writeTestFile(t, filepath.Join(swarmDirPath(agyDir, rootID), "members.json"),
		`{"title":"Demo","members":{"coordinator":{"conversation_id":"`+rootID+`"},"w1":{"conversation_id":"`+swarmID+`","role":"builder"}}}`)

	shared := NewSharedCache()
	tree := NewAgentTreeReader(shared, nil)
	sr := NewSwarmReaderWithCache(shared, nil)
	urShared := NewUsageReaderWithTree(tree)
	urIsolated := NewUsageReader()

	for name, r := range map[string]*UsageReader{"shared": urShared, "isolated": urIsolated} {
		got := r.ReadSession(agyDir, rootID)
		if got == nil {
			t.Fatalf("%s: ReadSession returned nil", name)
		}
		if got.ChildModels["gemini-4-hydrogen-high"] != [3]int64{300, 30, 600} ||
			got.ChildModels["gemini-4-carbon-high"] != [3]int64{200, 20, 400} ||
			got.ChildModels["gemini-4-neon-medium"] != [3]int64{100, 10, 200} {
			t.Fatalf("%s: ChildModels = %+v", name, got.ChildModels)
		}
	}

	hist := HistoryUsage(agyDir, rootPath)
	if hist.Unmatched["gemini-4-hydrogen-high"] != [3]int64{300, 30, 600} ||
		hist.Unmatched["gemini-4-carbon-high"] != [3]int64{200, 20, 400} ||
		hist.Unmatched["gemini-4-neon-medium"] != [3]int64{100, 10, 200} {
		t.Fatalf("HistoryUsage Unmatched = %+v", hist.Unmatched)
	}

	// BuildSessionGraph（无预设 invokedByParent 与空 map 预设）均能识别 subagents/*.json 注册表边
	for _, preset := range []map[string][]ChildSessionRef{nil, {}} {
		g := BuildSessionGraph(agyDir, preset)
		if g.ParentOf(coordID) != rootID || g.ParentOf(workerID) != coordID || g.RootOf(workerID) != rootID {
			t.Fatalf("preset=%v graph mismatch: coordParent=%s workerParent=%s workerRoot=%s", preset != nil, g.ParentOf(coordID), g.ParentOf(workerID), g.RootOf(workerID))
		}
		if g.AgentOf(coordID) != "Boost Coordinator" || g.AgentOf(workerID) != "L0 Worker" || g.AgentOf(swarmID) != "builder" {
			t.Fatalf("preset=%v agents = (%q, %q, %q)", preset != nil, g.AgentOf(coordID), g.AgentOf(workerID), g.AgentOf(swarmID))
		}
	}

	// 并发读写共享缓存（SwarmReader + AgentTreeReader + UsageReader + BuildSessionGraph）零竞态
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(4)
		go func() {
			defer wg.Done()
			for range 15 {
				_ = sr.Read(agyDir, rootID)
			}
		}()
		go func() {
			defer wg.Done()
			for range 15 {
				_ = tree.Read(agyDir, rootID)
			}
		}()
		go func() {
			defer wg.Done()
			for range 15 {
				_ = urShared.ReadSession(agyDir, rootID)
			}
		}()
		go func() {
			defer wg.Done()
			for range 15 {
				_ = BuildSessionGraph(agyDir, nil)
			}
		}()
	}
	wg.Wait()
}
