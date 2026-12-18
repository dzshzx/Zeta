package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/klauspost/compress/zstd"
)

func TestCodexAutoApprovesFollowsConfig(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, ".codex", "config.toml")
	if err := os.Mkdir(filepath.Dir(cfg), 0700); err != nil {
		t.Fatal(err)
	}
	auto := For("codex").Conversation(&Env{Home: home}, func() {}).AutoApproves
	if !auto("config", nil) {
		t.Fatal("没有配置时是完全访问，应算自动放行")
	}
	// 家目录是完全访问，但项目层报 on-request + user + workspace-write 时应不自动放行
	projectRestrict := map[string]string{
		harnessdef.CodexKeyApproval: harnessdef.CodexApprovalOnRequest,
		harnessdef.CodexKeyReviewer: harnessdef.CodexReviewerUser,
		harnessdef.CodexKeySandbox:  harnessdef.CodexSandboxWorkspace,
	}
	if auto("config", projectRestrict) {
		t.Fatal("家目录为完全访问但项目层为 on-request+user+workspace-write 时不应自动放行")
	}
	if err := os.WriteFile(cfg, []byte("approval_policy = 'on-request'\nsandbox_mode = 'workspace-write'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]bool{
		"config":                          false,
		"approvals_reviewer=auto_review":  true,
		"sandbox_mode=danger-full-access": true,
		"sandbox_mode=read-only":          false,
	} {
		if auto(mode, nil) != want {
			t.Errorf("AutoApproves(%q, nil) = %v", mode, !want)
		}
	}
	// 家目录受限，但项目层报 danger-full-access 时应自动放行
	projectOpen := map[string]string{
		harnessdef.CodexKeyApproval: harnessdef.CodexApprovalOnRequest,
		harnessdef.CodexKeyReviewer: harnessdef.CodexReviewerUser,
		harnessdef.CodexKeySandbox:  harnessdef.CodexSandboxOff,
	}
	if !auto("config", projectOpen) {
		t.Fatal("家目录受限但项目层为 danger-full-access 时应自动放行")
	}
	if auto("sandbox_mode=read-only", projectOpen) {
		t.Fatal("对话里另选 read-only 应覆盖项目层并阻止自动放行")
	}
}

func TestCodexModeCapabilitiesBeforeFirstTurn(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".codex")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := `{"models":[{"slug":"astra","visibility":"list","display_name":"Astra","default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"medium"},{"effort":"ultra"},{"effort":"persistent"}],"service_tiers":[{"id":"priority"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	h := For("codex").Conversation(&Env{Home: home}, func() {})
	var list []struct {
		Value, DefaultEffort              string
		SupportedEffortLevels, SpeedTiers []string
	}
	if err := json.Unmarshal(h.CachedModels(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Value != "astra" || list[0].DefaultEffort != "medium" || !slices.Equal(list[0].SupportedEffortLevels, []string{"medium", "ultra", "persistent"}) || !slices.Equal(list[0].SpeedTiers, []string{"priority"}) {
		t.Fatal(list)
	}
}

func writeTestZst(t *testing.T, path, body string) int64 {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	compressed := enc.EncodeAll([]byte(body), nil)
	if err := os.WriteFile(path, compressed, 0o644); err != nil {
		t.Fatal(err)
	}
	return int64(len(compressed))
}

func TestCodexRecordReadSubagentChunkZstCacheAndGrowthReset(t *testing.T) {
	home := t.TempDir()
	sid := "019c8e12-aaaa-7000-8000-000000000aaa"
	zstPath := filepath.Join(home, ".codex", "archived_sessions", "rollout-2026-12-15T17-00-00-"+sid+".jsonl.zst")

	v1Lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-15T17:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T17:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T17:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"归档子代理任务"}]}}}`,
		`{"ordinal":3,"timestamp":"2026-12-15T17:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"第一段归档输出"}]}}}`,
	}
	v1Body := strings.Join(v1Lines, "\n") + "\n"
	size1 := writeTestZst(t, zstPath, v1Body)

	e := NewEnvAt(home, "zeta")
	rec := OpenRecord(zstPath)
	if rec == nil {
		t.Fatalf("OpenRecord(%q) = nil", zstPath)
	}

	// 1. 首次读取（offset=0）：Reset=false，返回完整解压数据与压缩文件大小
	r1, err := rec.ReadSubagentChunk(e, 0, 0, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(0): %v", err)
	}
	if r1.Reset || r1.Offset != 0 || r1.NextOffset != size1 || r1.Line != 0 || string(r1.Data) != v1Body {
		t.Fatalf("r1 = %+v", r1)
	}
	ev1, next1 := rec.SubagentEvents(e, r1.Data, r1.Line)
	if next1 != 4 || len(ev1) != 2 || !ev1[0].Prompt || ev1[1].Message.Model != "gpt-5.4" {
		t.Fatalf("ev1 = (%+v, %d)", ev1, next1)
	}

	// 2. 文件未变时以 offset=size1 轮询：直接返回空块且不触发 Reset
	rPoll, err := rec.ReadSubagentChunk(e, size1, next1, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(size1): %v", err)
	}
	if rPoll.Reset || len(rPoll.Data) != 0 || rPoll.NextOffset != size1 || rPoll.Line != next1 {
		t.Fatalf("rPoll = %+v", rPoll)
	}

	// 3. 文件未变时重开从 0 读取：命中 .zst 缓存，结果一致
	rReopen, err := rec.ReadSubagentChunk(e, 0, 0, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(reopen): %v", err)
	}
	if rReopen.Reset || rReopen.NextOffset != size1 || string(rReopen.Data) != v1Body {
		t.Fatalf("rReopen = %+v", rReopen)
	}
	evReopen, nextReopen := rec.SubagentEvents(e, rReopen.Data, rReopen.Line)
	if nextReopen != next1 || len(evReopen) != len(ev1) {
		t.Fatalf("evReopen = (%+v, %d)", evReopen, nextReopen)
	}
	if st := e.CodexSubagentCacheStats(); st.ZstHits != 1 || st.ZstParseHits != 1 {
		t.Fatalf("重开应命中 e 的 .zst 与解析缓存: %+v", st)
	}

	// 4. .zst 文件增长后从旧 offset=size1 续读：安全重解并返回 Reset=true
	v2Lines := append(slices.Clone(v1Lines),
		`{"ordinal":4,"timestamp":"2026-12-15T17:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"增长后的第二段归档输出"}]}}}`,
	)
	v2Body := strings.Join(v2Lines, "\n") + "\n"
	size2 := writeTestZst(t, zstPath, v2Body)
	if size2 <= size1 {
		t.Fatalf("expected grown zst size > %d, got %d", size1, size2)
	}
	rGrown, err := rec.ReadSubagentChunk(e, size1, next1, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(grown): %v", err)
	}
	if !rGrown.Reset || rGrown.Offset != 0 || rGrown.NextOffset != size2 || rGrown.Line != 0 || string(rGrown.Data) != v2Body {
		t.Fatalf("rGrown = %+v", rGrown)
	}
	evGrown, nextGrown := rec.SubagentEvents(e, rGrown.Data, rGrown.Line)
	if nextGrown != 5 || len(evGrown) != 3 || evGrown[2].Message.Content.Flatten() != "增长后的第二段归档输出" {
		t.Fatalf("evGrown = (%+v, %d)", evGrown, nextGrown)
	}

	// 5. .zst 文件缩小时从旧 offset=size2 读取：安全重解并返回 Reset=true
	v3Body := strings.Join(v1Lines[:3], "\n") + "\n"
	size3 := writeTestZst(t, zstPath, v3Body)
	if size3 >= size2 {
		t.Fatalf("expected shrunk zst size < %d, got %d", size2, size3)
	}
	rShrunk, err := rec.ReadSubagentChunk(e, size2, nextGrown, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(shrunk): %v", err)
	}
	if !rShrunk.Reset || rShrunk.Offset != 0 || rShrunk.NextOffset != size3 || rShrunk.Line != 0 || string(rShrunk.Data) != v3Body {
		t.Fatalf("rShrunk = %+v", rShrunk)
	}

	// 6. 并发读取验证（配合 go test -race）
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				rd, err := rec.ReadSubagentChunk(e, 0, 0, 1<<20)
				if err != nil || string(rd.Data) != v3Body {
					t.Errorf("concurrent ReadSubagentChunk = (%+v, %v)", rd, err)
					return
				}
				evs, ln := rec.SubagentEvents(e, rd.Data, rd.Line)
				if ln != 3 || len(evs) != 1 || !evs[0].Prompt {
					t.Errorf("concurrent SubagentEvents = (%+v, %d)", evs, ln)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func writeTestRollout(t *testing.T, path string, lines []string) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(strings.Join(lines, "\n") + "\n")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCodexSubagentCacheIsolatedAcrossEnvs(t *testing.T) {
	home1 := t.TempDir()
	home2 := t.TempDir()
	e1 := NewEnvAt(home1, "zeta")
	e2 := NewEnvAt(home2, "zeta")

	sid := "019c8e12-bbbb-7000-8000-000000000101"
	zstID := "019c8e12-bbbb-7000-8000-000000000102"
	plainPath := filepath.Join(codexstore.Dir(home1), "sessions", "2026", "12", "15", "rollout-2026-12-15T18-00-00-"+sid+".jsonl")
	zstPath := filepath.Join(codexstore.Dir(home1), "archived_sessions", "rollout-2026-12-15T18-00-01-"+zstID+".jsonl.zst")

	plainLines := []string{
		`{"ordinal":0,"timestamp":"2026-12-15T18:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T18:00:01Z","type":"turn_context","payload":{"model":"gpt-env-1","effort":"high"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T18:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"环境一任务"}]}}}`,
		`{"ordinal":3,"timestamp":"2026-12-15T18:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"环境一答复"}]}}}`,
	}
	writeTestRollout(t, plainPath, plainLines)
	writeTestZst(t, zstPath, strings.Join(plainLines, "\n")+"\n")

	chunk1 := []byte(strings.Join(plainLines[:3], "\n") + "\n")
	chunk2 := []byte(plainLines[3] + "\n")

	// e1 写入增量检查点与 .zst 缓存
	recPlain := OpenRecord(plainPath)
	_, l1 := recPlain.SubagentEvents(e1, chunk1, 0)
	ev1, l2 := recPlain.SubagentEvents(e1, chunk2, l1)
	if l2 != 4 || len(ev1) != 1 || ev1[0].Message.Model != "gpt-env-1" {
		t.Fatalf("e1 chunk2 = (%+v, %d)", ev1, l2)
	}
	recZst := OpenRecord(zstPath)
	zRead1, err := recZst.ReadSubagentChunk(e1, 0, 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = recZst.SubagentEvents(e1, zRead1.Data, zRead1.Line)

	st1 := e1.CodexSubagentCacheStats()
	if st1.StatePaths != 1 || st1.StateHits != 1 || st1.ZstEntries != 1 || st1.ZstMisses != 1 || st1.ZstBytes <= 0 {
		t.Fatalf("e1 stats unexpected: %+v", st1)
	}
	if st2Init := e2.CodexSubagentCacheStats(); st2Init != (codexstore.SubagentCacheStats{}) {
		t.Fatalf("新 Env e2 不得受 e1 污染: %+v", st2Init)
	}

	// 即便 e2 读取完全相同的路径，也不得复用 e1 的增量检查点或 .zst 缓存
	ev2, l2b := recPlain.SubagentEvents(e2, chunk2, l1)
	if l2b != 4 || len(ev2) != 1 || ev2[0].Message.Model != "gpt-env-1" {
		t.Fatalf("e2 chunk2 = (%+v, %d)", ev2, l2b)
	}
	zRead2, err := recZst.ReadSubagentChunk(e2, 0, 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = recZst.SubagentEvents(e2, zRead2.Data, zRead2.Line)

	st2 := e2.CodexSubagentCacheStats()
	if st2.StateFullScans != 1 || st2.StateHits != 0 || st2.ZstMisses != 1 || st2.ZstHits != 0 || st2.ZstParseHits != 0 {
		t.Fatalf("e2 必须从自身冷缓存出发，不可串入 e1: %+v", st2)
	}
	if st1After := e1.CodexSubagentCacheStats(); st1After != st1 {
		t.Fatalf("e2 操作不应改动 e1 统计: before=%+v after=%+v", st1, st1After)
	}

	// nil *Env 与零值 &Env{} 兼容退化（无 panic、无全局残留）
	var nilEnv *Env
	for _, env := range []*Env{nilEnv, {Home: home1}} {
		ev, ln := recPlain.SubagentEvents(env, chunk2, l1)
		if ln != 4 || len(ev) != 1 || ev[0].Message.Model != "gpt-env-1" {
			t.Fatalf("nil/zero-env plain events = (%+v, %d)", ev, ln)
		}
		zr, err := recZst.ReadSubagentChunk(env, 0, 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		zev, _ := recZst.SubagentEvents(env, zr.Data, zr.Line)
		if len(zev) != 2 {
			t.Fatalf("nil/zero-env zst events = %+v", zev)
		}
	}
	nilEnv.ForgetSession(sid)
	if st1Final := e1.CodexSubagentCacheStats(); st1Final != st1 {
		t.Fatalf("nil/零值 Env 调用不应影响 e1 统计: %+v vs %+v", st1Final, st1)
	}
}

func TestCodexSessionDeleteClearsSubagentAndZstCache(t *testing.T) {
	setupTree := func(t *testing.T) (e *Env, parentID, parentPath, childID, childPath, grandID, grandPath string) {
		t.Helper()
		home := t.TempDir()
		e = NewEnvAt(home, "zeta")
		codexDir := codexstore.Dir(home)
		parentID = "019c8e12-cccc-7000-8000-000000000001"
		childID = "019c8e12-cccc-7000-8000-000000000002"
		grandID = "019c8e12-cccc-7000-8000-000000000003"

		parentPath = filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T19-00-00-"+parentID+".jsonl")
		childPath = filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T19-00-01-"+childID+".jsonl")
		grandPath = filepath.Join(codexDir, "archived_sessions", "rollout-2026-12-15T19-00-02-"+grandID+".jsonl.zst")

		writeTestRollout(t, parentPath, []string{
			`{"ordinal":0,"timestamp":"2026-12-15T19:00:00Z","type":"session_meta","payload":{"id":"` + parentID + `","cwd":"/repo"}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T19:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c_child","name":"spawn_agent","arguments":"{\"prompt\":\"run child\"}"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T19:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c_child","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
		})
		writeTestRollout(t, childPath, []string{
			`{"ordinal":0,"timestamp":"2026-12-15T19:00:01Z","type":"session_meta","payload":{"id":"` + childID + `","cli_version":"0.177.3","history_mode":"paginated","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parentID + `"}}}}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T19:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"medium"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T19:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"子线程任务"}]}}}`,
			`{"ordinal":3,"timestamp":"2026-12-15T19:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"c_grand","name":"spawn_agent","arguments":"{\"prompt\":\"run grand\"}"}}`,
			`{"ordinal":4,"timestamp":"2026-12-15T19:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c_grand","output":"{\"agent_id\":\"` + grandID + `\"}"}}`,
		})
		writeTestZst(t, grandPath, strings.Join([]string{
			`{"ordinal":0,"timestamp":"2026-12-15T19:00:03Z","type":"session_meta","payload":{"id":"` + grandID + `","cli_version":"0.177.3","history_mode":"paginated","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + childID + `"}}}}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T19:00:03Z","type":"turn_context","payload":{"model":"gpt-5.4-mini","effort":"low"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T19:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"孙线程任务"}]}}}`,
		}, "\n")+"\n")
		return
	}

	warmCaches := func(t *testing.T, e *Env, parentID, childPath, grandPath string, withTree bool) {
		t.Helper()
		if withTree {
			if _, ok, err := For("codex").FindSubagent(e, "c_child", "", []string{parentID}); err != nil || !ok {
				t.Fatalf("FindSubagent failed: ok=%v err=%v", ok, err)
			}
		}
		rawChild, err := os.ReadFile(childPath)
		if err != nil {
			t.Fatal(err)
		}
		rChild := OpenRecord(childPath)
		_, _ = rChild.SubagentEvents(e, rawChild, 0)

		rGrand := OpenRecord(grandPath)
		zRead, err := rGrand.ReadSubagentChunk(e, 0, 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = rGrand.SubagentEvents(e, zRead.Data, zRead.Line)

		st := e.CodexSubagentCacheStats()
		if st.StatePaths != 1 || st.ZstEntries != 1 || st.ZstBytes <= 0 {
			t.Fatalf("warmCaches stats unexpected: %+v", st)
		}
	}

	t.Run("delete_parent_record_with_warm_tree", func(t *testing.T) {
		e, parentID, parentPath, childID, childPath, _, grandPath := setupTree(t)
		warmCaches(t, e, parentID, childPath, grandPath, true)

		if _, err := DeleteRecord(e, parentPath); err != nil {
			t.Fatal(err)
		}
		if st := e.CodexSubagentCacheStats(); st.StatePaths != 0 || st.ZstEntries != 0 || st.ZstBytes != 0 {
			t.Fatalf("删除父会话后缓存未释放: %+v", st)
		}
		if snap := e.codexAgentTree().ReadSummary(codexstore.Dir(e.Home), parentID); snap != nil {
			t.Fatalf("父会话删除后执行树快照应失效: %+v", snap)
		}
		// 确认未删磁盘的子线程若手动再读也能正常重建，且删除子线程本身也会清理缓存
		if _, err := DeleteRecord(e, childPath); err != nil {
			t.Fatal(err)
		}
		if codexstore.HasRecordNamed(codexstore.Dir(e.Home), childID) {
			t.Fatal("childPath should be deleted")
		}
	})

	t.Run("delete_parent_record_without_prior_tree_scan", func(t *testing.T) {
		e, parentID, parentPath, _, childPath, _, grandPath := setupTree(t)
		warmCaches(t, e, parentID, childPath, grandPath, false)

		if _, err := DeleteRecord(e, parentPath); err != nil {
			t.Fatal(err)
		}
		if st := e.CodexSubagentCacheStats(); st.StatePaths != 0 || st.ZstEntries != 0 || st.ZstBytes != 0 {
			t.Fatalf("未预热执行树时删除父会话仍应释放子孙缓存: %+v", st)
		}
	})

	t.Run("delete_unrecorded_clears_cache", func(t *testing.T) {
		e, parentID, _, _, childPath, _, grandPath := setupTree(t)
		warmCaches(t, e, parentID, childPath, grandPath, true)

		del, ok, err := For("codex").DeleteUnrecorded(e, parentID)
		if err != nil || !ok || del.File == "" {
			t.Fatalf("DeleteUnrecorded = (%+v, %v, %v)", del, ok, err)
		}
		if st := e.CodexSubagentCacheStats(); st.StatePaths != 0 || st.ZstEntries != 0 || st.ZstBytes != 0 {
			t.Fatalf("DeleteUnrecorded 后缓存未释放: %+v", st)
		}
	})

	t.Run("forget_session_after_external_removal", func(t *testing.T) {
		e, parentID, parentPath, _, childPath, _, grandPath := setupTree(t)
		warmCaches(t, e, parentID, childPath, grandPath, true)

		if err := os.Remove(parentPath); err != nil {
			t.Fatal(err)
		}
		e.ForgetSession(parentID)
		if st := e.CodexSubagentCacheStats(); st.StatePaths != 0 || st.ZstEntries != 0 || st.ZstBytes != 0 {
			t.Fatalf("外部删文件后调用 ForgetSession 未释放缓存: %+v", st)
		}
	})
}

func TestCodexSubagentCacheEnvConcurrentReadAndDelete(t *testing.T) {
	home := t.TempDir()
	e1 := NewEnvAt(home, "zeta")
	e2 := NewEnvAt(t.TempDir(), "zeta")

	codexDir := codexstore.Dir(home)
	parentID := "019c8e12-dddd-7000-8000-000000000001"
	childID := "019c8e12-dddd-7000-8000-000000000002"
	parentPath := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T20-00-00-"+parentID+".jsonl")
	childPath := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T20-00-01-"+childID+".jsonl")
	zstPath := filepath.Join(codexDir, "archived_sessions", "rollout-2026-12-15T20-00-02-019c8e12-dddd-7000-8000-000000000003.jsonl.zst")

	childLines := []string{
		`{"ordinal":0,"timestamp":"2026-12-15T20:00:01Z","type":"session_meta","payload":{"id":"` + childID + `","cli_version":"0.177.3","history_mode":"paginated","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parentID + `"}}}}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T20:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T20:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"并发任务"}]}}}`,
	}
	writeTestRollout(t, parentPath, []string{
		`{"ordinal":0,"timestamp":"2026-12-15T20:00:00Z","type":"session_meta","payload":{"id":"` + parentID + `"}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T20:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"spawn_agent","arguments":"{\"prompt\":\"go\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T20:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"agent_id\":\"` + childID + `\"}"}}`,
	})
	rawChild := writeTestRollout(t, childPath, childLines)
	writeTestZst(t, zstPath, strings.Join(childLines, "\n")+"\n")

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _, _ = For("codex").FindSubagent(e1, "c1", "", []string{parentID})
				rc := OpenRecord(childPath)
				_, l := rc.SubagentEvents(e1, rawChild[:len(rawChild)/2], 0)
				_, _ = rc.SubagentEvents(e1, rawChild[len(rawChild)/2:], l)
				rz := OpenRecord(zstPath)
				if zr, err := rz.ReadSubagentChunk(e1, 0, 0, 1<<20); err == nil {
					_, _ = rz.SubagentEvents(e1, zr.Data, zr.Line)
				}
				_ = e1.CodexSubagentCacheStats()
			}
		}()
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		for j := 0; j < 20; j++ {
			e1.ForgetSession(parentID)
			e1.ForgetSession("019c8e12-dddd-7000-8000-000000000003")
		}
	}()
	go func() {
		defer wg.Done()
		for j := 0; j < 20; j++ {
			rc2 := OpenRecord(childPath)
			_, _ = rc2.SubagentEvents(e2, rawChild, 0)
			if st := e2.CodexSubagentCacheStats(); st.StatePaths > 1 {
				t.Errorf("e2 StatePaths = %d, want <= 1", st.StatePaths)
			}
		}
	}()
	wg.Wait()
}

func TestExportTimelineBlocksKeepsEmptyErrorExitCode(t *testing.T) {
	intPtr := func(v int) *int { return &v }
	events := []conv.HistoryEvent{
		{
			Type: "assistant",
			Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{
				{Type: "tool_use", ID: "c-empty-err", Name: "Bash", Input: json.RawMessage(`{"command":"rg nope"}`)},
				{Type: "tool_use", ID: "c-text-err", Name: "Bash", Input: json.RawMessage(`{"command":"false"}`)},
				{Type: "tool_use", ID: "c-ok", Name: "Bash", Input: json.RawMessage(`{"command":"true"}`)},
				{Type: "tool_use", ID: "c-zero-err", Name: "Bash", Input: json.RawMessage(`{"command":"zero"}`)},
			}}},
		},
		{
			Type:          "user",
			ToolUseResult: &transcript.ToolUseResult{ExitCode: intPtr(5)},
			Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{
				{Type: "tool_result", ToolUseID: "c-empty-err", IsError: true, Content: transcript.Content{Text: ""}},
			}}},
		},
		{
			Type:          "user",
			ToolUseResult: &transcript.ToolUseResult{ExitCode: intPtr(3)},
			Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{
				{Type: "tool_result", ToolUseID: "c-text-err", IsError: true, Content: transcript.Content{Text: "boom"}},
			}}},
		},
		{
			Type:          "user",
			ToolUseResult: &transcript.ToolUseResult{ExitCode: intPtr(2)},
			Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{
				{Type: "tool_result", ToolUseID: "c-ok", IsError: false, Content: transcript.Content{Text: ""}},
			}}},
		},
		{
			Type:          "user",
			ToolUseResult: &transcript.ToolUseResult{ExitCode: intPtr(0)},
			Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{
				{Type: "tool_result", ToolUseID: "c-zero-err", IsError: true, Content: transcript.Content{Text: ""}},
			}}},
		},
	}

	_, results := ExportTimelineBlocks(events)
	if got := results["c-empty-err"]["content"]; got != "exit code 5" || results["c-empty-err"]["is_error"] != true {
		t.Fatalf("空输出非零退出码错误未保留退出码：%+v", results["c-empty-err"])
	}
	if got := results["c-text-err"]["content"]; got != "boom" {
		t.Fatalf("有输出错误不应被退出码覆盖：%+v", results["c-text-err"])
	}
	if got := results["c-ok"]["content"]; got != "" {
		t.Fatalf("非错误空输出不应写入退出码：%+v", results["c-ok"])
	}
	if got := results["c-zero-err"]["content"]; got != "" {
		t.Fatalf("退出码 0 不应写入退出码：%+v", results["c-zero-err"])
	}
}
