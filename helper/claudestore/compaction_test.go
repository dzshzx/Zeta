package claudestore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func TestCompactionMultiBoundaryNoMixupAndCrossPageTurns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","message":{"content":"第一轮"}}`,
		`{"type":"assistant","uuid":"a1","message":{"id":"m1","content":[{"type":"text","text":"答1"}]}}`,
		`{"type":"user","uuid":"u2","message":{"content":"第二轮"}}`,
		`{"type":"assistant","uuid":"a2","message":{"id":"m2","content":[{"type":"text","text":"答2"}]}}`,
		// 第一次压缩：无 isCompactSummary（模拟旧/缺失摘要记录，不得串台读到第二次压缩的摘要！）
		`{"type":"system","subtype":"compact_boundary","uuid":"cb1","compactMetadata":{"trigger":"auto","preTokens":120000,"postTokens":18000}}`,
		`{"type":"user","uuid":"u3","message":{"content":"第三轮"}}`,
		`{"type":"assistant","uuid":"a3","message":{"id":"m3","content":[{"type":"text","text":"答3"}]}}`,
		// 第二次压缩：带 isCompactSummary
		`{"type":"system","subtype":"compact_boundary","uuid":"cb2","compactMetadata":{"trigger":"manual","preTokens":95000,"postTokens":12000}}`,
		`{"type":"user","uuid":"sum2","isCompactSummary":true,"message":{"content":"# 压缩摘要二\n保留上下文要点"}}`,
		`{"type":"user","uuid":"u4","message":{"content":"第四轮"}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	var compacts []*struct {
		anchor        string
		summaryAnchor string
		turns         int
		hasSummary    bool
		exclSys       bool
	}
	for _, ev := range tl.Events {
		if ev.Type == "system" && ev.Subtype == "compact_boundary" {
			if ev.Compaction == nil {
				t.Fatalf("compact_boundary missing Compaction metadata")
			}
			compacts = append(compacts, &struct {
				anchor        string
				summaryAnchor string
				turns         int
				hasSummary    bool
				exclSys       bool
			}{
				anchor:        ev.Compaction.Anchor,
				summaryAnchor: ev.Compaction.SummaryAnchor,
				turns:         ev.Compaction.CoveredTurns,
				hasSummary:    ev.Compaction.HasSummary,
				exclSys:       ev.Compaction.PostTokensExcludesSystem,
			})
		}
	}
	if len(compacts) != 2 {
		t.Fatalf("got %d compact boundaries, want 2", len(compacts))
	}
	if compacts[0].anchor != "cb1" || compacts[0].turns != 2 || compacts[0].hasSummary || !compacts[0].exclSys {
		t.Fatalf("compact #1 unexpected: %+v", compacts[0])
	}
	if compacts[1].anchor != "cb2" || compacts[1].summaryAnchor != "sum2" || compacts[1].turns != 1 || !compacts[1].hasSummary || !compacts[1].exclSys {
		t.Fatalf("compact #2 unexpected: %+v", compacts[1])
	}

	// 校验防串台：cb1 回读必须返回 available=false，绝不能串台拿到 sum2
	if sum, ok, _, err := ReadCompactionSummary(path, "cb1", "", 64<<10); err != nil || ok || sum != "" {
		t.Fatalf("cb1 leaked summary: (%q, %v, %v)", sum, ok, err)
	}
	// cb2 精确回读 sum2
	sum2, ok, trunc, err := ReadCompactionSummary(path, "cb2", "sum2", 64<<10)
	if err != nil || !ok || trunc || !strings.Contains(sum2, "压缩摘要二") {
		t.Fatalf("cb2 read summary = (%q, %v, %v, %v)", sum2, ok, trunc, err)
	}
	// 无锚点旧记录平滑降级
	if sum, ok, _, err := ReadCompactionSummary(path, "", "", 64<<10); err != nil || ok || sum != "" {
		t.Fatalf("legacy empty anchor should degrade cleanly: (%q, %v, %v)", sum, ok, err)
	}
}

func TestExtractToolUseResultBeforeClipAndReadFullToolResult(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "read.jsonl")
	longBody := strings.Repeat("line content 1234567890\n", 400) // ~9600 bytes > MaxText(6000)
	if len(longBody) <= fsutil.MaxText {
		t.Fatalf("expected longBody > MaxText")
	}
	escaped := strings.ReplaceAll(longBody, "\n", `\n`)
	lines := []string{
		`{"type":"assistant","uuid":"a1","message":{"id":"m1","content":[{"type":"tool_use","id":"toolu_read_1","name":"Read","input":{"file_path":"/repo/big.go"}}]}}`,
		`{"type":"user","uuid":"u1","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_read_1","content":"` + escaped + `"}]},"toolUseResult":{"type":"text","file":{"filePath":"/repo/big.go","startLine":1,"numLines":400,"totalLines":900}}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) < 2 {
		t.Fatalf("expected 2 events, got %d", len(tl.Events))
	}
	tur := tl.Events[1].ToolUseResult
	if tur == nil || tur.File == nil || tur.File.TotalLines != 900 || tur.File.NumLines != 400 || tur.File.StartLine != 1 {
		t.Fatalf("toolUseResult rich counts lost before ClipText: %+v", tur)
	}
	// ReadFullToolResult 回读未经 6000 字截断的原始正文
	full, totalLines, totalBytes, trunc, found, err := ReadFullToolResult(path, "toolu_read_1", 256<<10, 2000)
	if err != nil || !found || trunc || totalLines != 400 || totalBytes != len(longBody) || full != longBody {
		t.Fatalf("ReadFullToolResult = (len:%d, lines:%d, bytes:%d, trunc:%v, found:%v, err:%v)", len(full), totalLines, totalBytes, trunc, found, err)
	}
	// 硬护栏：2000 行 / 256 KiB（此处用更小限值验证截断）
	clipped, linesCount, _, trunc2, found2, err := ReadFullToolResult(path, "toolu_read_1", 256<<10, 50)
	if err != nil || !found2 || !trunc2 || linesCount != 400 || strings.Count(clipped, "\n")+1 != 50 {
		t.Fatalf("ReadFullToolResult line guard = (lines:%d, clippedLines:%d, trunc:%v, err:%v)", linesCount, strings.Count(clipped, "\n")+1, trunc2, err)
	}
}

func TestReadCompactionSummarySpacedUserAndMultiToolResultFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spaced.jsonl")
	lines := []string{
		`{"type": "system", "subtype": "compact_boundary", "uuid": "cb1"}`,
		`{"type": "user", "uuid": "u-next", "message": {"content": "regular user message"}}`,
		`{"type": "user", "uuid": "sum-next", "isCompactSummary": true, "message": {"content": "WRONG SUMMARY"}}`,
		`{"type":"user","uuid":"u-multi","message":{"content":[{"type":"tool_result","tool_use_id":"tu-empty","content":""},{"type":"tool_result","tool_use_id":"tu-other","content":"other"}]},"toolUseResult":{"file":{"content":"SHOULD NOT LEAK"}}}`,
		`{"type":"user","uuid":"u-single","message":{"content":[{"type":"tool_result","tool_use_id":"tu-single","content":""}]},"toolUseResult":{"file":{"content":"SINGLE FALLBACK"}}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if sum, ok, _, err := ReadCompactionSummary(path, "cb1", "", 64<<10); err != nil || ok || sum != "" {
		t.Fatalf("spaced JSON user message failed to stop compaction lookup: (%q, %v, %v)", sum, ok, err)
	}

	gotMulti, _, _, _, foundMulti, err := ReadFullToolResult(path, "tu-empty", 256<<10, 2000)
	if err != nil || !foundMulti || gotMulti != "" {
		t.Fatalf("multi tool_result must not fall back to toolUseResult.file.content: (%q, found=%v, err=%v)", gotMulti, foundMulti, err)
	}

	gotSingle, _, _, _, foundSingle, err := ReadFullToolResult(path, "tu-single", 256<<10, 2000)
	if err != nil || !foundSingle || gotSingle != "SINGLE FALLBACK" {
		t.Fatalf("single tool_result should fall back to toolUseResult.file.content: (%q, found=%v, err=%v)", gotSingle, foundSingle, err)
	}
}
