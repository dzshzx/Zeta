package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/harnessdef"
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

	rec := OpenRecord(zstPath)
	if rec == nil {
		t.Fatalf("OpenRecord(%q) = nil", zstPath)
	}

	// 1. 首次读取（offset=0）：Reset=false，返回完整解压数据与压缩文件大小
	r1, err := rec.ReadSubagentChunk(0, 0, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(0): %v", err)
	}
	if r1.Reset || r1.Offset != 0 || r1.NextOffset != size1 || r1.Line != 0 || string(r1.Data) != v1Body {
		t.Fatalf("r1 = %+v", r1)
	}
	ev1, next1 := rec.SubagentEvents(r1.Data, r1.Line)
	if next1 != 4 || len(ev1) != 2 || !ev1[0].Prompt || ev1[1].Message.Model != "gpt-5.4" {
		t.Fatalf("ev1 = (%+v, %d)", ev1, next1)
	}

	// 2. 文件未变时以 offset=size1 轮询：直接返回空块且不触发 Reset
	rPoll, err := rec.ReadSubagentChunk(size1, next1, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(size1): %v", err)
	}
	if rPoll.Reset || len(rPoll.Data) != 0 || rPoll.NextOffset != size1 || rPoll.Line != next1 {
		t.Fatalf("rPoll = %+v", rPoll)
	}

	// 3. 文件未变时重开从 0 读取：命中 .zst 缓存，结果一致
	rReopen, err := rec.ReadSubagentChunk(0, 0, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(reopen): %v", err)
	}
	if rReopen.Reset || rReopen.NextOffset != size1 || string(rReopen.Data) != v1Body {
		t.Fatalf("rReopen = %+v", rReopen)
	}
	evReopen, nextReopen := rec.SubagentEvents(rReopen.Data, rReopen.Line)
	if nextReopen != next1 || len(evReopen) != len(ev1) {
		t.Fatalf("evReopen = (%+v, %d)", evReopen, nextReopen)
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
	rGrown, err := rec.ReadSubagentChunk(size1, next1, 1<<20)
	if err != nil {
		t.Fatalf("ReadSubagentChunk(grown): %v", err)
	}
	if !rGrown.Reset || rGrown.Offset != 0 || rGrown.NextOffset != size2 || rGrown.Line != 0 || string(rGrown.Data) != v2Body {
		t.Fatalf("rGrown = %+v", rGrown)
	}
	evGrown, nextGrown := rec.SubagentEvents(rGrown.Data, rGrown.Line)
	if nextGrown != 5 || len(evGrown) != 3 || evGrown[2].Message.Content.Flatten() != "增长后的第二段归档输出" {
		t.Fatalf("evGrown = (%+v, %d)", evGrown, nextGrown)
	}

	// 5. .zst 文件缩小时从旧 offset=size2 读取：安全重解并返回 Reset=true
	v3Body := strings.Join(v1Lines[:3], "\n") + "\n"
	size3 := writeTestZst(t, zstPath, v3Body)
	if size3 >= size2 {
		t.Fatalf("expected shrunk zst size < %d, got %d", size2, size3)
	}
	rShrunk, err := rec.ReadSubagentChunk(size2, nextGrown, 1<<20)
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
				rd, err := rec.ReadSubagentChunk(0, 0, 1<<20)
				if err != nil || string(rd.Data) != v3Body {
					t.Errorf("concurrent ReadSubagentChunk = (%+v, %v)", rd, err)
					return
				}
				evs, ln := rec.SubagentEvents(rd.Data, rd.Line)
				if ln != 3 || len(evs) != 1 || !evs[0].Prompt {
					t.Errorf("concurrent SubagentEvents = (%+v, %d)", evs, ln)
					return
				}
			}
		}()
	}
	wg.Wait()
}
