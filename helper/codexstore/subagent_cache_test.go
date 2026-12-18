package codexstore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func subagentChunkEventsUncached(path string, data []byte, startLine int64) ([]conv.SubagentEvent, int64) {
	return SubagentChunkEvents(path, data, startLine)
}

func writeRolloutLines(t *testing.T, path string, lines []string) []byte {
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

func assertSubagentEventsEqual(t *testing.T, label string, got, want []conv.SubagentEvent) {
	t.Helper()
	if reflect.DeepEqual(got, want) {
		return
	}
	gotJSON, _ := json.MarshalIndent(got, "", "  ")
	wantJSON, _ := json.MarshalIndent(want, "", "  ")
	t.Fatalf("%s 事件不等价:\ngot:\n%s\nwant:\n%s", label, gotJSON, wantJSON)
}

// buildRichPaginatedSubagentRollout 构造覆盖父前缀裁剪、model/effort/speed 继承、用户图片、审查模式、
// 多轮工具调用、pendingView 图片结果、startedAt 回插与嵌套 spawn_agent 的完整子代理记录。
func buildRichPaginatedSubagentRollout(t *testing.T, dir string) (string, []string) {
	t.Helper()
	codexDir := Dir(dir)
	imgPath := filepath.Join(dir, "sample.png")
	if err := os.WriteFile(imgPath, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	const png2 = "AAAA"
	parentID := "019c8e12-1111-7000-8000-000000000101"
	childID := "019c8e12-2222-7000-8000-000000000202"
	grandID := "019c8e12-3333-7000-8000-000000000303"
	path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T10-00-00-"+childID+".jsonl")

	lines := []string{
		// 0: subagent session_meta，前 6 条（ordinal < 6）为父会话继承上下文
		`{"ordinal":0,"timestamp":"2026-12-15T10:00:00Z","type":"session_meta","payload":{"id":"` + childID + `","cli_version":"0.177.3","history_mode":"paginated","subagent_history_start_ordinal":6,"source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parentID + `"}}}}}`,
		// 1: 父会话 session_meta（应略过）
		`{"ordinal":1,"timestamp":"2026-12-15T09:58:00Z","type":"session_meta","payload":{"id":"` + parentID + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
		// 2: 父会话 turn_context（继承模型、思考强度、速度档）
		`{"ordinal":2,"timestamp":"2026-12-15T09:58:01Z","type":"turn_context","payload":{"turn_id":"parent-t1","model":"gpt-5.4","effort":"high","service_tier":"priority"}}`,
		// 3: 父会话 UserMessage（应略过，绝不能置 hasPrompt=true）
		`{"ordinal":3,"timestamp":"2026-12-15T09:58:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"pu1","content":[{"type":"text","text":"父会话问题"}]}}}`,
		// 4: 父会话 thread_settings_applied（更新继承的模型、思考强度与速度档）
		`{"ordinal":4,"timestamp":"2026-12-15T09:58:03Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-5.4-mini","reasoning_effort":"medium","service_tier":"fast"}}}`,
		// 5: 父会话 compacted（应略过）
		`{"ordinal":5,"timestamp":"2026-12-15T09:58:04Z","type":"compacted","payload":{}}`,
		// 6: 子代理首条用户图片（response_item）+ 7: 子代理首条用户指令（item_completed，应标 Prompt=true）
		`{"ordinal":6,"timestamp":"2026-12-15T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + png1 + `"}]}}`,
		`{"ordinal":7,"timestamp":"2026-12-15T10:00:01Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"检查图片与日志"}]}}}`,
		// 8: 进入审查模式 -> 9: 审查内部指令（被屏蔽） -> 10: 退出审查模式
		`{"ordinal":8,"timestamp":"2026-12-15T10:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"EnteredReviewMode","id":"rv1","review":"diff"}}}`,
		`{"ordinal":9,"timestamp":"2026-12-15T10:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"rvu","content":[{"type":"text","text":"Review internal prompt"}]}}}`,
		`{"ordinal":10,"timestamp":"2026-12-15T10:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"ExitedReviewMode","id":"rv2"}}}`,
		// 11: 外层 exec 调用，12-13 两个 ImageView，14 输出两张图（测试 pendingView.result 与跨块回填）
		`{"ordinal":11,"timestamp":"2026-12-15T10:00:04Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"exec-img","name":"exec","input":"view()"}}`,
		`{"ordinal":12,"timestamp":"2026-12-15T10:00:05Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"ImageView","id":"v1","path":"file://` + imgPath + `"}}}`,
		`{"ordinal":13,"timestamp":"2026-12-15T10:00:06Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"ImageView","id":"v2","path":"file://` + imgPath + `.missing.png"}}}`,
		`{"ordinal":14,"timestamp":"2026-12-15T10:00:07Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"exec-img","output":[{"type":"input_image","image_url":"data:image/png;base64,` + png1 + `"},{"type":"input_text","text":"ok"},{"type":"input_image","image_url":"data:image/png;base64,` + png2 + `"}]}}`,
		// 15: AgentMessage（ts=10:00:10）与 16: started_at_ms=10:00:08 的 CommandExecution（测试 startedAt 回插）
		`{"ordinal":15,"timestamp":"2026-12-15T10:00:10Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"图片看完，准备跑命令"}]}}}`,
		`{"ordinal":16,"timestamp":"2026-12-15T10:00:12Z","type":"event_msg","payload":{"type":"item_completed","started_at_ms":1765792808000,"item":{"type":"CommandExecution","id":"cmd1","command":["go","test"],"exit_code":0,"aggregated_output":"PASS"}}}`,
		// 17-18: 非 onlyCall 工具调用（无对应 item_completed，跨块时由 showPending 展示，收到 output 后落盘）
		`{"ordinal":17,"timestamp":"2026-12-15T10:00:13Z","type":"response_item","payload":{"type":"function_call","call_id":"lone-1","name":"exec_command","arguments":"{\"cmd\":\"ls -la\"}"}}`,
		`{"ordinal":18,"timestamp":"2026-12-15T10:00:14Z","type":"response_item","payload":{"type":"function_call_output","call_id":"lone-1","output":"total 4"}}`,
		// 19-21: 嵌套 spawn_agent（测试 pendingSubagent + SubAgentActivity + agentPaths 跨块）
		`{"ordinal":19,"timestamp":"2026-12-15T10:00:15Z","type":"response_item","payload":{"type":"function_call","call_id":"spawn-1","name":"spawn_agent","arguments":"{\"agent_type\":\"worker\",\"prompt\":\"查孙代理\"}"}}`,
		`{"ordinal":20,"timestamp":"2026-12-15T10:00:15Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"SubAgentActivity","id":"spawn-1","kind":"started","agent_thread_id":"` + grandID + `","agent_path":"grand-worker"}}}`,
		`{"ordinal":21,"timestamp":"2026-12-15T10:00:16Z","type":"response_item","payload":{"type":"function_call_output","call_id":"spawn-1","output":"{\"nickname\":\"grand\"}"}}`,
		// 22-24: 中途切换 turn_context（新模型与思考强度）+ 二次用户追问（Prompt 必须为 false）+ 最终回复
		`{"ordinal":22,"timestamp":"2026-12-15T10:00:17Z","type":"turn_context","payload":{"turn_id":"child-t2","model":"gpt-5.4","effort":"xhigh","service_tier":"priority"}}`,
		`{"ordinal":23,"timestamp":"2026-12-15T10:00:18Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u2","content":[{"type":"text","text":"补充总结"}]}}}`,
		`{"ordinal":24,"timestamp":"2026-12-15T10:00:19Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"全部完成"}]}}}`,
	}
	writeRolloutLines(t, path, lines)
	return path, lines
}

func TestSubagentChunkEventsIncrementalMatchesUncachedEverySplit(t *testing.T) {
	path, lines := buildRichPaginatedSubagentRollout(t, t.TempDir())
	n := len(lines)

	// 1) 所有二段切分位置（1..n-1）：缓存续读必须与无缓存从第 0 行重读逐事件字节等价。
	for cut := 1; cut < n; cut++ {
		c1 := []byte(strings.Join(lines[:cut], "\n") + "\n")
		c2 := []byte(strings.Join(lines[cut:], "\n") + "\n")

		want1, wLine1 := subagentChunkEventsUncached(path, c1, 0)
		want2, wLine2 := subagentChunkEventsUncached(path, c2, wLine1)

		cache := NewSubagentCache()
		got1, gLine1 := cache.SubagentChunkEvents(path, c1, 0)
		got2, gLine2 := cache.SubagentChunkEvents(path, c2, gLine1)

		if gLine1 != wLine1 || gLine2 != wLine2 {
			t.Fatalf("cut=%d 行号不等: got=(%d,%d) want=(%d,%d)", cut, gLine1, gLine2, wLine1, wLine2)
		}
		assertSubagentEventsEqual(t, fmt.Sprintf("cut=%d chunk1", cut), got1, want1)
		assertSubagentEventsEqual(t, fmt.Sprintf("cut=%d chunk2", cut), got2, want2)
		if hits := cache.metrics.stateHits.Load(); hits != 1 {
			t.Fatalf("cut=%d chunk2 未命中缓存: hits=%d fullScans=%d", cut, hits, cache.metrics.stateFullScans.Load())
		}
		if scans := cache.metrics.stateFullScans.Load(); scans != 0 {
			t.Fatalf("cut=%d 不应触发全量 seed: fullScans=%d", cut, scans)
		}
		if seedLines := cache.metrics.stateSeedLines.Load(); seedLines != 0 {
			t.Fatalf("cut=%d 精确命中不应扫描前序行: seedLines=%d", cut, seedLines)
		}
	}

	// 2) 逐行分块（每块仅 1 行，共 n 块）：验证多块连续续读与无缓存逐块重读 100% 等价，
	// 并且验证最终回复的模型/强度、首条 Prompt 唯一性、嵌套 agentId 以及 pendingView 不重复输出。
	var wantChunks [][]conv.SubagentEvent
	for i := 0; i < n; i++ {
		chunk := []byte(lines[i] + "\n")
		ev, next := subagentChunkEventsUncached(path, chunk, int64(i))
		if next != int64(i+1) {
			t.Fatalf("uncached line %d next=%d", i, next)
		}
		wantChunks = append(wantChunks, ev)
	}

	cache := NewSubagentCache()
	var allGot []conv.SubagentEvent
	var curLine int64
	for i := 0; i < n; i++ {
		chunk := []byte(lines[i] + "\n")
		ev, next := cache.SubagentChunkEvents(path, chunk, curLine)
		if next != int64(i+1) {
			t.Fatalf("cached line %d next=%d", i, next)
		}
		assertSubagentEventsEqual(t, fmt.Sprintf("single-line[%d]", i), ev, wantChunks[i])
		allGot = append(allGot, ev...)
		curLine = next
	}
	if hits, wantHits := cache.metrics.stateHits.Load(), int64(n-1); hits != wantHits {
		t.Fatalf("逐行续读命中数 = %d，期望 %d", hits, wantHits)
	}
	if scans := cache.metrics.stateFullScans.Load(); scans != 0 {
		t.Fatalf("逐行续读不应触发全量扫描: fullScans=%d", scans)
	}
	if seedLines := cache.metrics.stateSeedLines.Load(); seedLines != 0 {
		t.Fatalf("逐行续读不应重读前序行: seedLines=%d", seedLines)
	}

	promptCount := 0
	var lastModel, lastEffort, nestedAgent string
	var restoredRefs []string
	for _, ev := range allGot {
		if ev.Prompt {
			promptCount++
			if !strings.Contains(ev.Message.Content.Flatten(), "检查图片与日志") {
				t.Fatalf("Prompt 标错位置: %+v", ev)
			}
		}
		if ev.Type == "assistant" {
			lastModel = ev.Message.Model
			lastEffort = ev.Effort
		}
		if ev.ToolUseResult != nil && ev.ToolUseResult.AgentID != "" {
			nestedAgent = ev.ToolUseResult.AgentID
		}
		for _, blk := range ev.Message.Content.Blocks {
			if blk.Type == "tool_result" && (blk.ToolUseID == "v1" || blk.ToolUseID == "v2") {
				for _, inner := range blk.Content.Blocks {
					if inner.Type == "image" && strings.HasPrefix(inner.Ref, "14.") {
						restoredRefs = append(restoredRefs, blk.ToolUseID+":"+inner.Ref)
					}
				}
			}
		}
	}
	if promptCount != 1 {
		t.Fatalf("Prompt 标记次数 = %d，应为 1", promptCount)
	}
	if lastModel != "gpt-5.4" || lastEffort != "xhigh" {
		t.Fatalf("末条模型/强度 = (%q, %q)，期望 (gpt-5.4, xhigh)", lastModel, lastEffort)
	}
	if nestedAgent != "019c8e12-3333-7000-8000-000000000303" {
		t.Fatalf("嵌套子代理 ID = %q", nestedAgent)
	}
	if wantRefs := []string{"v1:14.0", "v2:14.1"}; !slices.Equal(restoredRefs, wantRefs) {
		t.Fatalf("pendingView 跨块图片补发 = %v，期望 %v（不重复输出）", restoredRefs, wantRefs)
	}

	// 3) 同块包含 ImageView 与 custom_tool_call_output 时原地更新 result，不产生重复 tool_result
	sameCache := NewSubagentCache()
	_, l11 := sameCache.SubagentChunkEvents(path, []byte(strings.Join(lines[:11], "\n")+"\n"), 0)
	sameChunkEv, _ := sameCache.SubagentChunkEvents(path, []byte(strings.Join(lines[11:], "\n")+"\n"), l11)
	sameChunkViewResults := 0
	for _, ev := range sameChunkEv {
		for _, blk := range ev.Message.Content.Blocks {
			if blk.Type == "tool_result" && (blk.ToolUseID == "v1" || blk.ToolUseID == "v2") {
				sameChunkViewResults++
			}
		}
	}
	if sameChunkViewResults != 2 {
		t.Fatalf("同块 ImageView+output 的 tool_result 数量 = %d，期望 2（原地回填不重复）", sameChunkViewResults)
	}
}

func TestSubagentChunkEventsLegacyFormatEverySplit(t *testing.T) {
	codexDir := Dir(t.TempDir())
	sid := "019c8e12-4444-7000-8000-000000000404"
	path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T11-00-00-"+sid+".jsonl")
	lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-15T11:00:00Z","type":"session_meta","payload":{"id":"` + sid + `"}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T11:00:01Z","type":"turn_context","payload":{"model":"gpt-5.3-codex","effort":"medium","service_tier":"priority"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T11:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"旧格式首条指令"}]}}`,
		`{"ordinal":3,"timestamp":"2026-12-15T11:00:03Z","type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"思考步骤"}]}}`,
		`{"ordinal":4,"timestamp":"2026-12-15T11:00:04Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"pwd\"}"}}`,
		`{"ordinal":5,"timestamp":"2026-12-15T11:00:05Z","type":"response_item","payload":{"type":"function_call_output","output":"/tmp"}}`,
		`{"ordinal":6,"timestamp":"2026-12-15T11:00:06Z","type":"compacted","payload":{}}`,
		`{"ordinal":7,"timestamp":"2026-12-15T11:00:07Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"第二条指令"}]}}`,
		`{"ordinal":8,"timestamp":"2026-12-15T11:00:08Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"旧格式回复"}]}}`,
	}
	writeRolloutLines(t, path, lines)

	// 单块全量 vs 逐行缓存续读完全等价（包含匿名 call_id 对 seq 的依赖）。
	fullWant, fullLine := subagentChunkEventsUncached(path, []byte(strings.Join(lines, "\n")+"\n"), 0)
	cache := NewSubagentCache()
	var got []conv.SubagentEvent
	var cur int64
	for i, l := range lines {
		ev, next := cache.SubagentChunkEvents(path, []byte(l+"\n"), cur)
		got = append(got, ev...)
		cur = next
		if i > 0 && cache.metrics.stateFullScans.Load() != 0 {
			t.Fatalf("legacy 第 %d 行触发了全量扫描", i)
		}
	}
	if cur != fullLine {
		t.Fatalf("legacy 行号 = %d，期望 %d", cur, fullLine)
	}
	assertSubagentEventsEqual(t, "legacy single-line vs full", got, fullWant)
}

func TestSubagentChunkEventsCacheHitCountersAndLiveAppend(t *testing.T) {
	cache := NewSubagentCache()
	codexDir := Dir(t.TempDir())
	sid := "019c8e12-5555-7000-8000-000000000505"
	path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T12-00-00-"+sid+".jsonl")

	part1 := []string{
		`{"ordinal":0,"timestamp":"2026-12-15T12:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T12:00:01Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T12:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"任务开始"}]}}}`,
	}
	part2 := []string{
		`{"ordinal":3,"timestamp":"2026-12-15T12:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"阶段一"}]}}}`,
		`{"ordinal":4,"timestamp":"2026-12-15T12:00:04Z","type":"turn_context","payload":{"model":"gpt-5.4-pro","effort":"xhigh"}}`,
	}
	part3 := []string{
		`{"ordinal":5,"timestamp":"2026-12-15T12:00:05Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"阶段二"}]}}}`,
		`{"ordinal":6,"timestamp":"2026-12-15T12:00:06Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m3","content":[{"type":"Text","text":"阶段三"}]}}}`,
	}

	// 模拟实时追加写入：第 1 块写盘并读
	raw1 := writeRolloutLines(t, path, part1)
	ev1, l1 := cache.SubagentChunkEvents(path, raw1, 0)
	if l1 != 3 || len(ev1) != 1 || !ev1[0].Prompt {
		t.Fatalf("chunk1 = (%+v, %d)", ev1, l1)
	}
	if cache.metrics.stateHits.Load() != 0 || cache.metrics.stateFullScans.Load() != 0 || cache.metrics.stateSeedLines.Load() != 0 {
		t.Fatalf("chunk1 统计异常: hits=%d full=%d lines=%d",
			cache.metrics.stateHits.Load(), cache.metrics.stateFullScans.Load(), cache.metrics.stateSeedLines.Load())
	}

	// 追加第 2 块并续读：必须命中缓存且 0 行回扫
	raw2 := []byte(strings.Join(part2, "\n") + "\n")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(raw2); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	ev2, l2 := cache.SubagentChunkEvents(path, raw2, l1)
	if l2 != 5 || len(ev2) != 1 || ev2[0].Message.Model != "gpt-5.4" || ev2[0].Effort != "high" {
		t.Fatalf("chunk2 = (%+v, %d)", ev2, l2)
	}
	if cache.metrics.stateHits.Load() != 1 || cache.metrics.stateFullScans.Load() != 0 || cache.metrics.stateSeedLines.Load() != 0 {
		t.Fatalf("chunk2 未命中缓存: hits=%d full=%d lines=%d",
			cache.metrics.stateHits.Load(), cache.metrics.stateFullScans.Load(), cache.metrics.stateSeedLines.Load())
	}

	// 追加第 3 块并续读：再次命中缓存且仍为 0 行回扫
	raw3 := []byte(strings.Join(part3, "\n") + "\n")
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(raw3); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	ev3, l3 := cache.SubagentChunkEvents(path, raw3, l2)
	if l3 != 7 || len(ev3) != 2 || ev3[0].Message.Model != "gpt-5.4-pro" || ev3[0].Effort != "xhigh" {
		t.Fatalf("chunk3 = (%+v, %d)", ev3, l3)
	}
	if cache.metrics.stateHits.Load() != 2 || cache.metrics.stateFullScans.Load() != 0 || cache.metrics.stateSeedLines.Load() != 0 {
		t.Fatalf("chunk3 未命中缓存: hits=%d full=%d lines=%d",
			cache.metrics.stateHits.Load(), cache.metrics.stateFullScans.Load(), cache.metrics.stateSeedLines.Load())
	}

	// 跳过超长行导致的断点前进（缓存停在 line 7，追加 2 行后直接从 line 8 续读）：
	// 应部分命中缓存，只扫描跳过的 1 行而非从第 0 行重读。
	skipLine := `{"ordinal":7,"timestamp":"2026-12-15T12:00:07Z","type":"turn_context","payload":{"model":"gpt-5.5-skip","effort":"low"}}` + "\n"
	tailLine := `{"ordinal":8,"timestamp":"2026-12-15T12:00:08Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m4","content":[{"type":"Text","text":"跳行后"}]}}}` + "\n"
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(skipLine + tailLine); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	ev4, l4 := cache.SubagentChunkEvents(path, []byte(tailLine), l3+1)
	if l4 != 9 || len(ev4) != 1 || ev4[0].Message.Model != "gpt-5.5-skip" || ev4[0].Effort != "low" {
		t.Fatalf("partial hit chunk4 = (%+v, %d)", ev4, l4)
	}
	if cache.metrics.stateHits.Load() != 3 || cache.metrics.stateFullScans.Load() != 0 || cache.metrics.stateSeedLines.Load() != 1 {
		t.Fatalf("部分命中统计异常: hits=%d full=%d lines=%d",
			cache.metrics.stateHits.Load(), cache.metrics.stateFullScans.Load(), cache.metrics.stateSeedLines.Load())
	}
}

func TestSubagentChunkEventsFallbackOnTruncationReplaceAndInodeChange(t *testing.T) {
	codexDir := Dir(t.TempDir())
	sid := "019c8e12-6666-7000-8000-000000000606"

	makeLines := func(model, effort, msg string) []string {
		return []string{
			`{"ordinal":0,"timestamp":"2026-12-15T13:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T13:00:01Z","type":"turn_context","payload":{"model":"` + model + `","effort":"` + effort + `"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T13:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"` + msg + `"}]}}}`,
			`{"ordinal":3,"timestamp":"2026-12-15T13:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"reply-` + model + `"}]}}}`,
		}
	}

	t.Run("truncation_shorter_than_offset", func(t *testing.T) {
		cache := NewSubagentCache()
		path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T13-00-01-"+sid+".jsonl")
		longLines := append(makeLines("gpt-old-long", "high", strings.Repeat("A", 300)),
			`{"ordinal":4,"timestamp":"2026-12-15T13:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"end"}]}}}`,
		)
		writeRolloutLines(t, path, longLines)
		chunk1 := []byte(strings.Join(longLines[:3], "\n") + "\n")
		_, l1 := cache.SubagentChunkEvents(path, chunk1, 0)
		if l1 != 3 {
			t.Fatalf("l1 = %d", l1)
		}

		// 截断为更短的新内容（size < 原 offset），再从 line 3 续读
		shortLines := makeLines("gpt-trunc", "low", "short")
		writeRolloutLines(t, path, shortLines)
		ev, _ := cache.SubagentChunkEvents(path, []byte(shortLines[3]+"\n"), 3)
		if cache.metrics.stateFullScans.Load() != 1 {
			t.Fatalf("截断后必须回退全量 seed: fullScans=%d hits=%d",
				cache.metrics.stateFullScans.Load(), cache.metrics.stateHits.Load())
		}
		if len(ev) != 1 || ev[0].Message.Model != "gpt-trunc" || ev[0].Effort != "low" {
			t.Fatalf("截断后未读到新模型/强度: %+v", ev)
		}
	})

	t.Run("atomic_replace_inode_change", func(t *testing.T) {
		cache := NewSubagentCache()
		path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T13-00-02-"+sid+".jsonl")
		oldLines := makeLines("gpt-inode-old", "high", "same-len-prompt")
		writeRolloutLines(t, path, oldLines)
		_, l1 := cache.SubagentChunkEvents(path, []byte(strings.Join(oldLines[:3], "\n")+"\n"), 0)
		oldStat := fsutil.StatFile(path)

		// 通过临时文件 + os.Rename 原子替换（新 inode）
		newLines := makeLines("gpt-inode-new", "low", "same-len-prompt")
		tmp := path + ".tmp"
		writeRolloutLines(t, tmp, newLines)
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
		newStat := fsutil.StatFile(path)
		if oldStat.Ino != 0 && newStat.Ino == oldStat.Ino {
			t.Skip("当前文件系统未分配新 inode")
		}

		ev, _ := cache.SubagentChunkEvents(path, []byte(newLines[3]+"\n"), l1)
		if cache.metrics.stateFullScans.Load() != 1 {
			t.Fatalf("原子替换后必须回退全量 seed: fullScans=%d hits=%d",
				cache.metrics.stateFullScans.Load(), cache.metrics.stateHits.Load())
		}
		if len(ev) != 1 || ev[0].Message.Model != "gpt-inode-new" || ev[0].Effort != "low" {
			t.Fatalf("原子替换后状态陈旧: %+v", ev)
		}
	})

	t.Run("in_place_same_inode_same_size_same_mtime_anchor_mismatch", func(t *testing.T) {
		cache := NewSubagentCache()
		path := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T13-00-03-"+sid+".jsonl")
		oldLines := makeLines("gpt-aaaa", "high", "prompt-1111")
		writeRolloutLines(t, path, oldLines)
		origStat := fsutil.StatFile(path)
		_, l1 := cache.SubagentChunkEvents(path, []byte(strings.Join(oldLines[:3], "\n")+"\n"), 0)

		// 原地覆写（保持相同 inode、相同字节长度、甚至还原相同 mtime），依靠头/尾锚点识破替换
		newLines := makeLines("gpt-bbbb", "high", "prompt-2222")
		newRaw := []byte(strings.Join(newLines, "\n") + "\n")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(newRaw); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		mt := time.Unix(0, origStat.MtimeNs)
		_ = os.Chtimes(path, mt, mt)

		afterStat := fsutil.StatFile(path)
		if afterStat.Size != origStat.Size || afterStat.Ino != origStat.Ino {
			t.Fatalf("原地覆写前置条件未成立: before=%+v after=%+v", origStat, afterStat)
		}

		ev, _ := cache.SubagentChunkEvents(path, []byte(newLines[3]+"\n"), l1)
		if cache.metrics.stateFullScans.Load() != 1 {
			t.Fatalf("同 stat 原地覆写后锚点未触发回退: fullScans=%d hits=%d",
				cache.metrics.stateFullScans.Load(), cache.metrics.stateHits.Load())
		}
		if len(ev) != 1 || ev[0].Message.Model != "gpt-bbbb" {
			t.Fatalf("同 stat 原地覆写后读到陈旧模型: %+v", ev)
		}
	})
}

func TestSubagentStateCacheLRUEviction(t *testing.T) {
	cache := NewSubagentCache()
	codexDir := Dir(t.TempDir())
	total := subagentStateCacheMaxPaths + 12
	paths := make([]string, total)
	linesByIdx := make([][]string, total)

	for i := 0; i < total; i++ {
		sid := fmt.Sprintf("019c8e12-7777-7000-8000-%012d", i+1)
		p := filepath.Join(codexDir, "sessions", "2026", "12", "15", "rollout-2026-12-15T14-00-00-"+sid+".jsonl")
		lines := []string{
			`{"ordinal":0,"timestamp":"2026-12-15T14:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
			`{"ordinal":1,"timestamp":"2026-12-15T14:00:01Z","type":"turn_context","payload":{"model":"model-` + fmt.Sprint(i) + `","effort":"medium"}}`,
			`{"ordinal":2,"timestamp":"2026-12-15T14:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"ok"}]}}}`,
		}
		writeRolloutLines(t, p, lines)
		paths[i] = p
		linesByIdx[i] = lines
		_, _ = cache.SubagentChunkEvents(p, []byte(strings.Join(lines[:2], "\n")+"\n"), 0)
	}

	if got := cache.state.len(); got != subagentStateCacheMaxPaths {
		t.Fatalf("LRU 缓存条目数 = %d，应上限于 %d", got, subagentStateCacheMaxPaths)
	}

	// 最新写入的条目应命中缓存
	evNewest, _ := cache.SubagentChunkEvents(paths[total-1], []byte(linesByIdx[total-1][2]+"\n"), 2)
	if len(evNewest) != 1 || evNewest[0].Message.Model != fmt.Sprintf("model-%d", total-1) {
		t.Fatalf("最新条目输出异常: %+v", evNewest)
	}
	if cache.metrics.stateHits.Load() != 1 || cache.metrics.stateFullScans.Load() != 0 {
		t.Fatalf("最新条目应命中缓存: hits=%d full=%d", cache.metrics.stateHits.Load(), cache.metrics.stateFullScans.Load())
	}

	// 最旧条目已被淘汰，应安全回退全量 seed 并得到正确结果
	evOldest, _ := cache.SubagentChunkEvents(paths[0], []byte(linesByIdx[0][2]+"\n"), 2)
	if len(evOldest) != 1 || evOldest[0].Message.Model != "model-0" {
		t.Fatalf("被淘汰条目回退结果异常: %+v", evOldest)
	}
	if cache.metrics.stateFullScans.Load() != 1 {
		t.Fatalf("被淘汰条目应触发全量 seed: full=%d", cache.metrics.stateFullScans.Load())
	}
}

func TestSubagentZstCacheHitGrowthReplaceAndLRU(t *testing.T) {
	cache := NewSubagentCache()
	codexDir := Dir(t.TempDir())
	sid := "019c8e12-8888-7000-8000-000000000808"
	zstPath := filepath.Join(codexDir, "archived_sessions", "rollout-2026-12-15T15-00-00-"+sid+".jsonl.zst")

	v1Lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-15T15:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cli_version":"0.177.3","history_mode":"paginated"}}`,
		`{"ordinal":1,"timestamp":"2026-12-15T15:00:01Z","type":"turn_context","payload":{"model":"gpt-zst-1","effort":"low"}}`,
		`{"ordinal":2,"timestamp":"2026-12-15T15:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"归档任务"}]}}}`,
		`{"ordinal":3,"timestamp":"2026-12-15T15:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"首版回答"}]}}}`,
	}
	v1Raw := strings.Join(v1Lines, "\n") + "\n"
	writeZst(t, zstPath, v1Raw)

	// 第 1 次解压：未命中
	d1, st1, err := cache.ReadSubagentZstStat(zstPath)
	if err != nil || string(d1) != v1Raw || !st1.Exists {
		t.Fatalf("1st ReadSubagentZstStat = (%q, %+v, %v)", string(d1), st1, err)
	}
	if cache.metrics.zstMisses.Load() != 1 || cache.metrics.zstHits.Load() != 0 {
		t.Fatalf("1st zst metrics: hits=%d misses=%d", cache.metrics.zstHits.Load(), cache.metrics.zstMisses.Load())
	}

	// 第 2 次解压：命中缓存且不受调用方篡改返回切片影响
	d1[0] = 'X'
	d2, err := cache.ReadSubagentZst(zstPath)
	if err != nil || string(d2) != v1Raw {
		t.Fatalf("2nd ReadSubagentZst = (%q, %v)", string(d2), err)
	}
	if cache.metrics.zstMisses.Load() != 1 || cache.metrics.zstHits.Load() != 1 {
		t.Fatalf("2nd zst metrics: hits=%d misses=%d", cache.metrics.zstHits.Load(), cache.metrics.zstMisses.Load())
	}

	// 全量解析缓存命中，且不受调用方篡改返回事件影响
	ev1, l1 := cache.SubagentChunkEvents(zstPath, d2, 0)
	if l1 != 4 || len(ev1) != 2 || !ev1[0].Prompt || ev1[1].Message.Model != "gpt-zst-1" {
		t.Fatalf("1st zst events = (%+v, %d)", ev1, l1)
	}
	ev1[1].Message.Model = "mutated-by-caller"
	ev2, l2 := cache.SubagentChunkEvents(zstPath, d2, 0)
	if l2 != 4 || len(ev2) != 2 || ev2[1].Message.Model != "gpt-zst-1" {
		t.Fatalf("2nd zst events = (%+v, %d)", ev2, l2)
	}
	if cache.metrics.zstParseHits.Load() != 1 {
		t.Fatalf("zstParseHits = %d，期望 1", cache.metrics.zstParseHits.Load())
	}

	// 解析出的事件也计入缓存预算
	if _, total := cache.zst.stats(); total != 2*int64(len(v1Raw)) {
		t.Fatalf("解析后缓存计 %d 字节，要 %d", total, 2*len(v1Raw))
	}

	// 分块读取 .jsonl.zst 亦与全量等价
	cut1 := []byte(strings.Join(v1Lines[:2], "\n") + "\n")
	cut2 := []byte(strings.Join(v1Lines[2:], "\n") + "\n")
	cEv1, cL1 := cache.SubagentChunkEvents(zstPath, cut1, 0)
	cEv2, cL2 := cache.SubagentChunkEvents(zstPath, cut2, cL1)
	if cL2 != l2 {
		t.Fatalf("zst chunked line = %d，want %d", cL2, l2)
	}
	assertSubagentEventsEqual(t, "zst chunked vs full", append(cEv1, cEv2...), ev2)

	// 文件增长后：必须触发重新解压并更新解析结果
	v2Lines := append(slices.Clone(v1Lines),
		`{"ordinal":4,"timestamp":"2026-12-15T15:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m2","content":[{"type":"Text","text":"新增归档回答"}]}}}`,
	)
	v2Raw := strings.Join(v2Lines, "\n") + "\n"
	writeZst(t, zstPath, v2Raw)

	d3, st3, err := cache.ReadSubagentZstStat(zstPath)
	if err != nil || string(d3) != v2Raw || st3.Size <= st1.Size {
		t.Fatalf("grown ReadSubagentZstStat = (%d bytes, %+v, %v)", len(d3), st3, err)
	}
	if cache.metrics.zstMisses.Load() != 2 {
		t.Fatalf("文件增长后应重新解压: misses=%d", cache.metrics.zstMisses.Load())
	}
	ev3, l3 := cache.SubagentChunkEvents(zstPath, d3, 0)
	if l3 != 5 || len(ev3) != 3 || ev3[2].Message.Content.Flatten() != "新增归档回答" {
		t.Fatalf("grown zst events = (%+v, %d)", ev3, l3)
	}

	// 验证 .zst LRU 条目数上限
	for i := 0; i < subagentZstCacheMaxEntries+6; i++ {
		p := filepath.Join(codexDir, "archived_sessions", fmt.Sprintf("rollout-2026-12-15T15-01-%02d-019c8e12-8888-7000-8000-%012d.jsonl.zst", i%60, i+1))
		writeZst(t, p, v1Raw)
		if _, err := cache.ReadSubagentZst(p); err != nil {
			t.Fatal(err)
		}
	}
	entries, totalBytes := cache.zst.stats()
	if entries > subagentZstCacheMaxEntries {
		t.Fatalf("zst LRU 条目数 = %d，超过上限 %d", entries, subagentZstCacheMaxEntries)
	}
	if totalBytes > subagentZstCacheMaxBytes {
		t.Fatalf("zst LRU 总字节数 = %d，超过上限 %d", totalBytes, subagentZstCacheMaxBytes)
	}
}

func TestSubagentCachesConcurrentRace(t *testing.T) {
	cache := NewSubagentCache()
	dir := t.TempDir()
	plainPath, lines := buildRichPaginatedSubagentRollout(t, dir)
	fullRaw := []byte(strings.Join(lines, "\n") + "\n")
	wantFull, wantLine := subagentChunkEventsUncached(plainPath, fullRaw, 0)

	zstPath := filepath.Join(Dir(dir), "archived_sessions", "rollout-2026-12-15T16-00-00-019c8e12-9999-7000-8000-000000000909.jsonl.zst")
	writeZst(t, zstPath, string(fullRaw))

	// 预先计算常见切分点的标准答案（与并发读写对比）
	cut := 13
	partA := []byte(strings.Join(lines[:cut], "\n") + "\n")
	partB := []byte(strings.Join(lines[cut:], "\n") + "\n")
	wantA, lineA := subagentChunkEventsUncached(plainPath, partA, 0)
	wantB, lineB := subagentChunkEventsUncached(plainPath, partB, lineA)

	var wg sync.WaitGroup
	errCh := make(chan error, 64)

	// 并发读 plain .jsonl（多切分点混合读）
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for iter := 0; iter < 15; iter++ {
				gotA, lA := cache.SubagentChunkEvents(plainPath, partA, 0)
				gotB, lB := cache.SubagentChunkEvents(plainPath, partB, lA)
				if lA != lineA || lB != lineB || !reflect.DeepEqual(gotA, wantA) || !reflect.DeepEqual(gotB, wantB) {
					errCh <- fmt.Errorf("plain worker %d iter %d mismatch", id, iter)
					return
				}
				// 同时测试调用方修改返回切片不会污染缓存
				if len(gotB) > 0 {
					gotB[0].Message.Model = "mutated"
				}
			}
		}(g)
	}

	// 并发读 .jsonl.zst（解压 + 全量事件解析）
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for iter := 0; iter < 15; iter++ {
				zraw, err := cache.ReadSubagentZst(zstPath)
				if err != nil {
					errCh <- fmt.Errorf("zst worker %d read err: %w", id, err)
					return
				}
				if !bytes.Equal(zraw, fullRaw) {
					errCh <- fmt.Errorf("zst worker %d content mismatch", id)
					return
				}
				gotEv, gotL := cache.SubagentChunkEvents(zstPath, zraw, 0)
				if gotL != wantLine || !reflect.DeepEqual(gotEv, wantFull) {
					errCh <- fmt.Errorf("zst worker %d events mismatch", id)
					return
				}
				zraw[0] = '!'
				if len(gotEv) > 0 {
					gotEv[0].Message.Model = "mutated"
				}
			}
		}(g)
	}

	// 并发对独立文件做原地原子替换 + 续读，同时并发触发 Stats / Invalidate 检查锁安全
	replacePath := filepath.Join(Dir(dir), "sessions", "2026", "12", "15", "rollout-2026-12-15T16-05-00-019c8e12-9999-7000-8000-000000000910.jsonl")
	writeRolloutLines(t, replacePath, lines)
	wg.Add(3)
	go func() {
		defer wg.Done()
		for iter := 0; iter < 10; iter++ {
			tmp := replacePath + fmt.Sprintf(".tmp-%d", iter)
			_ = os.WriteFile(tmp, fullRaw, 0o644)
			_ = os.Rename(tmp, replacePath)
		}
	}()
	go func() {
		defer wg.Done()
		for iter := 0; iter < 20; iter++ {
			_, l1 := cache.SubagentChunkEvents(replacePath, partA, 0)
			_, _ = cache.SubagentChunkEvents(replacePath, partB, l1)
		}
	}()
	go func() {
		defer wg.Done()
		for iter := 0; iter < 20; iter++ {
			_ = cache.Stats()
			_ = cache.CachedPaths()
			cache.Invalidate(replacePath)
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func TestSubagentZstShortReplacementDoesNotCachePollutedCheckpoint(t *testing.T) {
	cache := NewSubagentCache()
	dir := t.TempDir()
	zstPath := filepath.Join(Dir(dir), "archived_sessions", "rollout-2026-12-15T16-10-00-019c8e12-9999-7000-8000-000000000999.jsonl.zst")

	// 磁盘上只有 1 行，却以 startLine=5 续读旧块：归档不写续读检查点。
	shortRaw := `{"timestamp":"2026-12-15T16:10:00Z","type":"session_meta","payload":{"id":"019c8e12-9999-7000-8000-000000000999","cwd":"/repo"}}` + "\n"
	writeZst(t, zstPath, shortRaw)
	oldChunk := []byte(`{"timestamp":"2026-12-15T16:10:05Z","type":"event_msg","payload":{"type":"agent_message","message":"stale"}}` + "\n")
	_, _ = cache.SubagentChunkEvents(zstPath, oldChunk, 5)
	if n := cache.state.len(); n != 0 {
		t.Fatalf("短归档未读满 stopLine 不得写入污染检查点：cache len=%d", n)
	}
}

func TestSubagentCacheIsolationInvalidateAndNilSafety(t *testing.T) {
	dir := t.TempDir()
	plainPath, lines := buildRichPaginatedSubagentRollout(t, dir)
	cut := 11
	part1 := []byte(strings.Join(lines[:cut], "\n") + "\n")
	part2 := []byte(strings.Join(lines[cut:], "\n") + "\n")

	zstPath := filepath.Join(Dir(dir), "archived_sessions", "rollout-2026-12-15T16-20-00-019c8e12-9999-7000-8000-000000000988.jsonl.zst")
	fullRaw := strings.Join(lines, "\n") + "\n"
	writeZst(t, zstPath, fullRaw)

	// 1) nil 接收者与包级直调安全且结果等价，不写入任何全局状态
	var nilCache *SubagentCache
	want1, l1 := SubagentChunkEvents(plainPath, part1, 0)
	want2, l2 := nilCache.SubagentChunkEvents(plainPath, part2, l1)
	zRawNil, zStatNil, err := nilCache.ReadSubagentZstStat(zstPath)
	if err != nil || string(zRawNil) != fullRaw || !zStatNil.Exists {
		t.Fatalf("nilCache.ReadSubagentZstStat = (%d bytes, %+v, %v)", len(zRawNil), zStatNil, err)
	}
	wantZst, lZst := ReadSubagentZst(zstPath)
	if lZst != nil || string(wantZst) != fullRaw {
		t.Fatalf("ReadSubagentZst = (%d bytes, %v)", len(wantZst), lZst)
	}
	if s := nilCache.Stats(); s != (SubagentCacheStats{}) {
		t.Fatalf("nilCache.Stats() = %+v, want zero", s)
	}
	nilCache.Invalidate(plainPath, zstPath)
	nilCache.Clear()

	// 2) 两个独立 SubagentCache 互不串缓存、互不影响计数与清理
	c1 := NewSubagentCache()
	c2 := NewSubagentCache()

	got1A, l1A := c1.SubagentChunkEvents(plainPath, part1, 0)
	got1B, l1B := c1.SubagentChunkEvents(plainPath, part2, l1A)
	assertSubagentEventsEqual(t, "c1 chunk1", got1A, want1)
	assertSubagentEventsEqual(t, "c1 chunk2", got1B, want2)
	if l1B != l2 {
		t.Fatalf("c1 line=%d want %d", l1B, l2)
	}

	z1, err := c1.ReadSubagentZst(zstPath)
	if err != nil || string(z1) != fullRaw {
		t.Fatalf("c1.ReadSubagentZst = %v", err)
	}
	_, _ = c1.SubagentChunkEvents(zstPath, z1, 0)
	_, _ = c1.SubagentChunkEvents(zstPath, z1, 0)

	s1 := c1.Stats()
	if s1.StatePaths != 1 || s1.StateHits != 1 || s1.ZstEntries != 1 || s1.ZstMisses != 1 || s1.ZstParseHits != 1 || s1.ZstBytes <= 0 {
		t.Fatalf("c1 stats unexpected: %+v", s1)
	}
	if s2 := c2.Stats(); s2 != (SubagentCacheStats{}) {
		t.Fatalf("c2 应保持完全空白，实际 %+v", s2)
	}

	// c2 首次直接从 l1A 续读应触发自身的 fullScan 而非命中 c1；读 .zst 也应自身 miss
	got2B, l2B := c2.SubagentChunkEvents(plainPath, part2, l1A)
	assertSubagentEventsEqual(t, "c2 chunk2 unseeded", got2B, want2)
	if l2B != l2 {
		t.Fatalf("c2 line=%d want %d", l2B, l2)
	}
	if _, err := c2.ReadSubagentZst(zstPath); err != nil {
		t.Fatal(err)
	}
	s2 := c2.Stats()
	if s2.StateFullScans != 1 || s2.StateHits != 0 || s2.ZstMisses != 1 || s2.ZstHits != 0 {
		t.Fatalf("c2 stats should be isolated from c1: %+v", s2)
	}

	// 在 c1 中清理后 c1 清零而 c2 仍保留完整缓存
	c1.Invalidate(plainPath, zstPath)
	if after1 := c1.Stats(); after1.StatePaths != 0 || after1.ZstEntries != 0 || after1.ZstBytes != 0 {
		t.Fatalf("c1 Invalidate 后仍有残留: %+v", after1)
	}
	if after2 := c2.Stats(); after2.StatePaths != 1 || after2.ZstEntries != 1 || after2.ZstBytes <= 0 {
		t.Fatalf("c1 Invalidate 不得影响 c2: %+v", after2)
	}

	// 外部删除 .zst 文件后再次读取应自动驱逐陈旧缓存条目
	if err := os.Remove(zstPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c2.ReadSubagentZstStat(zstPath); err == nil {
		t.Fatal("已删除的 .zst 文件不应读取成功")
	}
	if afterDel := c2.Stats(); afterDel.ZstEntries != 0 || afterDel.ZstBytes != 0 {
		t.Fatalf(".zst 文件删除后未自动清理缓存: %+v", afterDel)
	}
}
