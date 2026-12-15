package codexstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUsageTranscriptFilesAndArchiveMoveDedup(t *testing.T) {
	home := t.TempDir()
	codexDir := Dir(home)

	activePath := filepath.Join(codexDir, "sessions", "2026", "12", "05", "rollout-2026-12-05T10-00-00-"+testSID1+".jsonl")
	archivedZst := filepath.Join(codexDir, "archived_sessions", "rollout-2026-12-04T09-00-00-"+testSID2+".jsonl.zst")

	if err := os.MkdirAll(filepath.Dir(activePath), 0o755); err != nil {
		t.Fatal(err)
	}
	line1 := `{"timestamp":"2026-12-05T10:00:00.000Z","type":"session_meta","payload":{"id":"` + testSID1 + `","session_id":"` + testSID1 + `","creator_account_id":"acct-chat-1","account_scoped":true,"thread_source":"user"}}` + "\n"
	line2 := `{"timestamp":"2026-12-05T10:00:01.000Z","type":"turn_context","payload":{"model":"gpt-6.2-astra","effort":"high"}}` + "\n"
	line3 := `{"timestamp":"2026-12-05T10:00:05.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":120,"reasoning_output_tokens":30,"total_tokens":1120},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":120,"reasoning_output_tokens":30,"total_tokens":1120}}}}` + "\n"
	if err := os.WriteFile(activePath, []byte(line1+line2+line3), 0o644); err != nil {
		t.Fatal(err)
	}
	writeZst(t, archivedZst, strings.Join([]string{
		`{"timestamp":"2026-12-04T09:00:00.000Z","type":"session_meta","payload":{"id":"` + testSID2 + `","session_id":"` + testSID2 + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-04T09:00:01.000Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"medium"}}`,
		`{"timestamp":"2026-12-04T09:00:05.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":500,"cached_input_tokens":100,"output_tokens":40,"total_tokens":540}}}}`,
	}, "\n")+"\n")

	files := UsageTranscriptFiles(codexDir)
	if len(files) != 2 {
		t.Fatalf("UsageTranscriptFiles = %v, want 2 files", files)
	}
	if files[0] != archivedZst || files[1] != activePath {
		t.Fatalf("UsageTranscriptFiles order = %v, want [%s %s]", files, archivedZst, activePath)
	}

	keyBefore := StableFileKey(activePath)
	if strings.Contains(keyBefore, "/") || strings.Contains(keyBefore, "\\") {
		t.Fatalf("StableFileKey 不应含目录：%q", keyBefore)
	}

	res1, err := ReadRolloutUsage(activePath, RolloutUsageState{})
	if err != nil {
		t.Fatalf("ReadRolloutUsage(active): %v", err)
	}
	if !res1.FilesRead || len(res1.Events) != 1 {
		t.Fatalf("res1 = %+v", res1)
	}
	// 归档：将文件从 sessions 移动到 archived_sessions，稳定键不变，再次读取应跳过且不重复
	movedPath := filepath.Join(codexDir, "archived_sessions", filepath.Base(activePath))
	if err := os.Rename(activePath, movedPath); err != nil {
		t.Fatal(err)
	}
	if StableFileKey(movedPath) != keyBefore {
		t.Fatalf("StableFileKey changed across move: %q -> %q", keyBefore, StableFileKey(movedPath))
	}
	res2, err := ReadRolloutUsage(movedPath, res1.State)
	if err != nil {
		t.Fatalf("ReadRolloutUsage(moved): %v", err)
	}
	if res2.FilesRead || len(res2.Events) != 0 {
		t.Fatalf("归档移动后未变化不应重读/重复事件：%+v", res2)
	}

	f, err := os.OpenFile(movedPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	line4 := `{"timestamp":"2026-12-05T10:00:12.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1600,"cached_input_tokens":800,"output_tokens":200,"reasoning_output_tokens":50,"total_tokens":1800},"last_token_usage":{"input_tokens":600,"cached_input_tokens":400,"output_tokens":80,"reasoning_output_tokens":20,"total_tokens":680}}}}` + "\n"
	_, werr := f.WriteString(line4)
	_ = f.Close()
	if werr != nil {
		t.Fatal(werr)
	}
	res3, err := ReadRolloutUsage(movedPath, res2.State)
	if err != nil {
		t.Fatalf("ReadRolloutUsage(appended): %v", err)
	}
	if !res3.FilesRead || len(res3.Events) != 1 {
		t.Fatalf("res3 = %+v, want 1 new event", res3)
	}
	ev := res3.Events[0]
	if ev.Model != "gpt-6.2-astra" || ev.FreshInputTokens != 200 || ev.CachedInputTokens != 400 ||
		ev.OutputTokens != 80 || ev.ReasoningTokens != 20 || ev.CreatorAccountID != "acct-chat-1" {
		t.Fatalf("unexpected incremental event: %+v", ev)
	}
}

func TestReadRolloutUsageZstIncrementalAndTruncateReset(t *testing.T) {
	codexDir := Dir(t.TempDir())
	p := filepath.Join(codexDir, "sessions", "2026", "12", "06", "rollout-2026-12-06T08-00-00-"+testSID1+".jsonl.zst")

	lines := []string{
		`{"timestamp":"2026-12-06T08:00:00Z","type":"session_meta","payload":{"id":"` + testSID1 + `","session_id":"` + testSID1 + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-06T08:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.1-sol","service_tier":"priority","reasoning_effort":"high"}}}`,
		`{"timestamp":"2026-12-06T08:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":250,"output_tokens":100,"reasoning_output_tokens":40,"total_tokens":1100},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":250,"output_tokens":100,"reasoning_output_tokens":40,"total_tokens":1100}}}}`,
	}
	writeZst(t, p, strings.Join(lines, "\n")+"\n")

	res1, err := ReadRolloutUsage(p, RolloutUsageState{})
	if err != nil || !res1.FilesRead || len(res1.Events) != 1 {
		t.Fatalf("first zst read = (%+v, %v)", res1, err)
	}
	ev1 := res1.Events[0]
	if ev1.Tier != "fast" || ev1.RawServiceTier != "priority" || ev1.Effort != "high" ||
		ev1.FreshInputTokens != 750 || ev1.CachedInputTokens != 250 || ev1.OutputTokens != 100 || ev1.ReasoningTokens != 40 ||
		ev1.CacheWrite5mTokens != 0 || ev1.CacheWrite1hTokens != 0 {
		t.Fatalf("unexpected zst event 1: %+v", ev1)
	}

	rawState, err := json.Marshal(res1.State)
	if err != nil {
		t.Fatal(err)
	}
	var restored RolloutUsageState
	if err := json.Unmarshal(rawState, &restored); err != nil {
		t.Fatal(err)
	}
	resIdle, err := ReadRolloutUsage(p, restored)
	if err != nil || resIdle.FilesRead || len(resIdle.Events) != 0 {
		t.Fatalf("unchanged zst should skip: (%+v, %v)", resIdle, err)
	}

	lines = append(lines,
		`{"timestamp":"2026-12-06T08:00:10Z","type":"turn_context","payload":{"service_tier":"default"}}`,
		`{"timestamp":"2026-12-06T08:00:15Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1500,"cached_input_tokens":500,"output_tokens":160,"reasoning_output_tokens":55,"total_tokens":1660},"last_token_usage":{"input_tokens":500,"cached_input_tokens":250,"output_tokens":60,"reasoning_output_tokens":15,"total_tokens":560}}}}`,
	)
	writeZst(t, p, strings.Join(lines, "\n")+"\n")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)

	res2, err := ReadRolloutUsage(p, restored)
	if err != nil || !res2.FilesRead || len(res2.Events) != 1 {
		t.Fatalf("second zst read = (%+v, %v)", res2, err)
	}
	ev2 := res2.Events[0]
	if ev2.Tier != "standard" || ev2.Model != "gpt-6.1-sol" ||
		ev2.FreshInputTokens != 250 || ev2.CachedInputTokens != 250 || ev2.OutputTokens != 60 || ev2.ReasoningTokens != 15 {
		t.Fatalf("unexpected zst event 2: %+v", ev2)
	}

	writeZst(t, p, strings.Join(lines[:3], "\n")+"\n")
	future2 := future.Add(2 * time.Second)
	_ = os.Chtimes(p, future2, future2)
	resReset, err := ReadRolloutUsage(p, res2.State)
	if err != nil || !resReset.FilesRead || len(resReset.Events) != 1 || resReset.Events[0].Ukey != ev1.Ukey {
		t.Fatalf("truncated zst reset = (%+v, %v)", resReset, err)
	}
}

func TestReadRolloutUsageDedupForkReplayTiersAutoReviewAndRateLimits(t *testing.T) {
	codexDir := Dir(t.TempDir())
	parentID := testSID1
	childID := testSID2
	guardianID := "019b1234-5678-7abc-def0-444444444444"

	// 1. 主会话：含重复 token_count、坏行、不完整尾行、turn_context/thread_settings_applied 切换 tier、rate_limits 窗口
	parentPath := filepath.Join(codexDir, "sessions", "2026", "12", "06", "rollout-2026-12-06T10-00-00-"+parentID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(parentPath), 0o755); err != nil {
		t.Fatal(err)
	}
	parentLines := strings.Join([]string{
		`{"timestamp":"2026-12-06T10:00:00Z","type":"session_meta","payload":{"id":"` + parentID + `","session_id":"` + parentID + `","creator_account_id":"acct-1","account_scoped":true,"thread_source":"user"}}`,
		`{"timestamp":"2026-12-06T10:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-astra","service_tier":"fast","approval_policy":"on-request","approvals_reviewer":"auto_review"}}}`,
		`{"timestamp":"2026-12-06T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":200,"output_tokens":80,"reasoning_output_tokens":20,"total_tokens":1080},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":200,"output_tokens":80,"reasoning_output_tokens":20,"total_tokens":1080}},"rate_limits":{"limit_id":"codex_bengalfox","limit_name":"Spark","plan_type":"plus","primary":{"used_percent":12,"window_minutes":300,"resets_at":1796600000},"secondary":{"used_percent":34,"window_minutes":10080,"resets_at":1796800000}}}}`,
		`{"timestamp":"2026-12-06T10:00:06Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":200,"output_tokens":80,"reasoning_output_tokens":20,"total_tokens":1080},"last_token_usage":{"input_tokens":1000,"cached_input_tokens":200,"output_tokens":80,"reasoning_output_tokens":20,"total_tokens":1080}}}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1200,"cached_input_tokens":200,"output_tokens":90,"total_tokens":1290}}}}`,
	}, "\n") + "\n" + `{"timestamp":"2026-12-06T10:00:10Z","type":"event_msg","payload":{"type":"token_count"` // 故意不加换行符

	if err := os.WriteFile(parentPath, []byte(parentLines), 0o644); err != nil {
		t.Fatal(err)
	}
	resP, err := ReadRolloutUsage(parentPath, RolloutUsageState{})
	if err != nil {
		t.Fatal(err)
	}
	if len(resP.Events) != 1 || len(resP.BadLines) != 1 {
		t.Fatalf("parent read = events:%d bad:%d (%+v)", len(resP.Events), len(resP.BadLines), resP)
	}
	evP := resP.Events[0]
	if evP.Tier != "fast" || evP.IsAutoReview || evP.ApprovalsReviewer != "auto_review" || evP.Agent != "main" {
		t.Fatalf("用户主会话仅启用 auto_review 不应标为 IsAutoReview: %+v", evP)
	}
	if evP.RateLimit == nil || evP.RateLimit.LimitID != "codex_bengalfox" || evP.RateLimit.PlanType != "plus" || len(evP.RateLimit.Windows) != 2 {
		t.Fatalf("rate_limit = %+v", evP.RateLimit)
	}

	// 2. 分叉子代理：含父会话 session_meta 重放与 ReplayUntil 内 token_count 重放
	forkPath := filepath.Join(codexDir, "sessions", "2026", "12", "06", "rollout-2026-12-06T10-01-00-"+childID+".jsonl")
	forkLines := strings.Join([]string{
		`{"timestamp":"2026-12-06T10:01:00.000Z","type":"session_meta","payload":{"id":"` + childID + `","session_id":"` + parentID + `","forked_from_id":"` + parentID + `","parent_thread_id":"` + parentID + `","thread_source":"subagent","agent_role":"reviewer","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parentID + `","agent_role":"reviewer"}}}}}`,
		// 重放的父会话 session_meta 不得覆盖子会话的 ThreadID / Agent
		`{"timestamp":"2026-12-06T10:01:00.010Z","type":"session_meta","payload":{"id":"` + parentID + `","session_id":"` + parentID + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-06T10:01:00.020Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"medium"}}`,
		// 重放的父会话 token_count（建档后 1 秒内），应跳过但更新 CumTotal / PrevTotal
		`{"timestamp":"2026-12-06T10:01:01.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":200,"output_tokens":80,"total_tokens":1080}}}}`,
		// 子会话自己的真实请求（建档 5 秒后），且无 last_token_usage，走 tokenDelta
		`{"timestamp":"2026-12-06T10:01:05.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1500,"cached_input_tokens":500,"output_tokens":140,"reasoning_output_tokens":30,"total_tokens":1640}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(forkPath, []byte(forkLines), 0o644); err != nil {
		t.Fatal(err)
	}
	resF, err := ReadRolloutUsage(forkPath, RolloutUsageState{})
	if err != nil {
		t.Fatal(err)
	}
	if len(resF.Events) != 1 {
		t.Fatalf("fork events = %d, want 1 (replay skipped): %+v", len(resF.Events), resF.Events)
	}
	evF := resF.Events[0]
	if evF.ThreadID != childID || evF.RootSessionID != parentID || evF.Agent != "reviewer" {
		t.Fatalf("fork attribution = %+v", evF)
	}
	// delta: input (1500-500)-(1000-200) = 200, cached 500-200 = 300, output 140-80 = 60
	if evF.FreshInputTokens != 200 || evF.CachedInputTokens != 300 || evF.OutputTokens != 60 || evF.ReasoningTokens != 30 {
		t.Fatalf("fork delta tokens = %+v, want (200, 300, 60, 30)", evF)
	}

	// 3. 自动审批 guardian_review（codex-auto-review）
	guardPath := filepath.Join(codexDir, "sessions", "2026", "12", "06", "rollout-2026-12-06T10-02-00-"+guardianID+".jsonl")
	guardLines := strings.Join([]string{
		`{"timestamp":"2026-12-06T10:02:00Z","type":"session_meta","payload":{"id":"` + guardianID + `","session_id":"` + parentID + `","parent_thread_id":"` + parentID + `","creator_account_id":"acct-1","account_scoped":true,"thread_source":"guardian_review","source":{"subagent":{"other":"guardian"}}}}`,
		`{"timestamp":"2026-12-06T10:02:00Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"codex-auto-review","service_tier":"default","approval_policy":"never","approvals_reviewer":"auto_review"}}}`,
		`{"timestamp":"2026-12-06T10:02:04Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":400,"cached_input_tokens":100,"output_tokens":30,"reasoning_output_tokens":10,"total_tokens":430},"last_token_usage":{"input_tokens":400,"cached_input_tokens":100,"output_tokens":30,"reasoning_output_tokens":10,"total_tokens":430}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(guardPath, []byte(guardLines), 0o644); err != nil {
		t.Fatal(err)
	}
	resG, err := ReadRolloutUsage(guardPath, RolloutUsageState{})
	if err != nil || len(resG.Events) != 1 {
		t.Fatalf("guardian read = (%+v, %v)", resG, err)
	}
	evG := resG.Events[0]
	if !evG.IsAutoReview || evG.Agent != "guardian" || evG.Model != "codex-auto-review" ||
		!evG.AccountScoped || evG.CreatorAccountID != "acct-1" || evG.RootSessionID != parentID || evG.ApprovalPolicy != "never" {
		t.Fatalf("unexpected guardian event: %+v", evG)
	}
}

func TestReadRolloutUsageTierClearedBySettings(t *testing.T) {
	p := filepath.Join(Dir(t.TempDir()), "sessions", "2026", "12", "06", "rollout-2026-12-06T08-00-00-"+testSID1+".jsonl.zst")
	tokens := func(total int) string {
		return fmt.Sprintf(`{"timestamp":"2026-12-06T08:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"total_tokens":%d},"last_token_usage":{"input_tokens":100,"total_tokens":100}}}}`, total, total)
	}
	writeZst(t, p, strings.Join([]string{
		`{"timestamp":"2026-12-06T08:00:00Z","type":"session_meta","payload":{"id":"` + testSID1 + `","session_id":"` + testSID1 + `","thread_source":"user"}}`,
		`{"timestamp":"2026-12-06T08:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"ultrafast"}}}`,
		tokens(100),
		`{"timestamp":"2026-12-06T08:00:06Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		tokens(200),
	}, "\n")+"\n")
	res, err := ReadRolloutUsage(p, RolloutUsageState{})
	if err != nil || len(res.Events) != 2 || res.Events[0].Tier != "ultrafast" || res.Events[1].Tier != "standard" {
		t.Fatalf("速度档：%+v（%v）", res.Events, err)
	}
}

func TestReadRolloutUsageSkipsSubagentInheritedPrefixAndKeepsSettings(t *testing.T) {
	p := filepath.Join(Dir(t.TempDir()), "sessions", "2026", "12", "10", "rollout-2026-12-10T08-00-00-"+testSID2+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"ordinal":0,"timestamp":"2026-12-10T08:00:00Z","type":"session_meta","payload":{"id":"` + testSID2 + `","session_id":"` + testSID1 + `","subagent_history_start_ordinal":4,"source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + testSID1 + `","agent_role":"worker"}}}}}`,
		`{"ordinal":1,"timestamp":"2026-12-10T08:00:00Z","type":"session_meta","payload":{"id":"` + testSID1 + `","session_id":"` + testSID1 + `","thread_source":"user"}}`,
		`{"ordinal":2,"timestamp":"2026-12-10T08:00:01Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","service_tier":"ultrafast"}}}`,
		// 父会话历史累计 1000，属于继承前缀（ordinal < 4），不得入库且不得污染子会话从 0 开始计数的 PrevTotal
		`{"ordinal":3,"timestamp":"2026-12-10T08:00:02Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"output_tokens":100,"total_tokens":1100}}}}`,
		// 子会话自身的首笔请求（ordinal == 4），从 0 独立累计且无 last_token_usage
		`{"ordinal":4,"timestamp":"2026-12-10T08:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":300,"cached_input_tokens":100,"output_tokens":40,"total_tokens":340}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := ReadRolloutUsage(p, RolloutUsageState{})
	if err != nil || len(res.Events) != 1 {
		t.Fatalf("subagent inherited prefix events = (%+v, %v), want 1 event", res.Events, err)
	}
	ev := res.Events[0]
	if ev.Model != "gpt-6.2-sol" || ev.Tier != "ultrafast" || ev.FreshInputTokens != 200 || ev.CachedInputTokens != 100 || ev.OutputTokens != 40 {
		t.Fatalf("unexpected subagent event: %+v", ev)
	}
}
