package conv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestToolDetailFullAndNoticeDetail(t *testing.T) {
	fullBody := strings.Repeat("line-data\n", 100)
	var diskReadCalls int
	var compactCalls int
	pre := int64(90000)
	post := int64(15000)

	h := newHarness(t)
	h.m.deps.Store.SessionFile = func(session string) string {
		if session == "sess-1" {
			return "/fake/sess-1.jsonl"
		}
		return ""
	}
	h.m.deps.Store.FullToolResult = func(file, stepID string, maxBytes, maxLines int) (string, int, int, bool, bool, error) {
		diskReadCalls++
		if file != "/fake/sess-1.jsonl" || stepID != "read-1" {
			return "", 0, 0, false, false, nil
		}
		return fullBody, 100, len(fullBody), false, true, nil
	}
	h.m.deps.Store.CompactionSummary = func(file, boundaryAnchor, summaryAnchor string, maxBytes int) (string, bool, bool, error) {
		compactCalls++
		if boundaryAnchor == "cb-1" && summaryAnchor == "sum-1" {
			return "## Compacted\n- Kept core state", true, false, nil
		}
		return "", false, false, nil
	}
	h.history = HistoryResult{
		Events: []HistoryEvent{
			{
				Type:    "assistant",
				Message: &transcript.Message{ID: "m1", Content: transcript.Content{Blocks: []transcript.Block{{Type: "tool_use", ID: "read-1", Name: "Read", Input: json.RawMessage(`{"file_path":"/repo/big.go"}`)}}}},
			},
			{
				Type:    "user",
				Message: &transcript.Message{Content: transcript.Content{Blocks: []transcript.Block{{Type: "tool_result", ToolUseID: "read-1", Content: transcript.Content{Text: "clipped preview" + fsutil.TruncMark}}}}},
			},
			{
				Type:    "system",
				Subtype: "compact_boundary",
				Raw:     json.RawMessage(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":90000,"post_tokens":15000}}`),
				Compaction: &transcript.Compaction{
					Trigger:                  "auto",
					PreTokens:                &pre,
					PostTokens:               &post,
					PostTokensExcludesSystem: true,
					CoveredTurns:             4,
					HasSummary:               true,
					Anchor:                   "cb-1",
					SummaryAnchor:            "sum-1",
				},
			},
			{
				Type:    "system",
				Subtype: "compact_boundary",
				Raw:     json.RawMessage(`{"type":"system","subtype":"compact_boundary"}`),
				Compaction: &transcript.Compaction{
					CoveredTurns: 2,
				},
			},
		},
	}

	h.call(1, "conv.open", map[string]any{"conv": "c", "session": "sess-1", "file": "/fake/sess-1.jsonl", "cwd": "/repo"})
	key := h.state(1, "key").(string)

	// 1. full=false stays fast in-memory preview (does not hit disk)
	previewRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "read-1"}).(toolDetailReply)
	if diskReadCalls != 0 || !strings.Contains(previewRes.Text, "clipped preview") {
		t.Fatalf("full=false unexpected: calls=%d res=%+v", diskReadCalls, previewRes)
	}

	// 2. full=true re-reads remote original JSONL
	fullRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "read-1", "full": true}).(toolDetailReply)
	if diskReadCalls != 1 || fullRes.Text != fullBody || fullRes.TotalLines != 100 || fullRes.TotalBytes != len(fullBody) || fullRes.Truncated {
		t.Fatalf("full=true unexpected: calls=%d res=%+v", diskReadCalls, fullRes)
	}

	// 3. conv.notice_detail loads anchored summary and degrades gracefully on legacy compaction
	c := h.m.byKeyLocked(key)
	var anchoredID, legacyID string
	_, _ = c.Call(func() (any, error) {
		for _, it := range c.r.Items {
			if it.Kind == transcript.KindNotice && it.Compaction != nil {
				if it.Compaction.Anchor == "cb-1" {
					anchoredID = it.ID
				} else {
					legacyID = it.ID
				}
			}
		}
		return nil, nil
	})
	if anchoredID == "" || legacyID == "" {
		t.Fatalf("missing compaction notices: anchored=%q legacy=%q", anchoredID, legacyID)
	}
	beforeCtx := h.state(1, "usage")
	nd := h.call(1, "conv.notice_detail", map[string]any{"key": key, "notice_id": anchoredID}).(noticeDetailReply)
	if !nd.Available || !strings.Contains(nd.Summary, "Kept core state") || nd.CoveredTurns != 4 || !nd.PostTokensExcludesSystem || nd.PreTokens == nil || *nd.PreTokens != 90000 {
		t.Fatalf("anchored notice_detail unexpected: %+v", nd)
	}
	legacy := h.call(1, "conv.notice_detail", map[string]any{"key": key, "notice_id": legacyID}).(noticeDetailReply)
	if legacy.Available || legacy.Summary != "" || legacy.CoveredTurns != 2 {
		t.Fatalf("legacy notice_detail should degrade cleanly: %+v", legacy)
	}
	// Context ring must NOT be cleared or mutated by loading notice_detail
	afterCtx := h.state(1, "usage")
	b1, _ := json.Marshal(beforeCtx)
	b2, _ := json.Marshal(afterCtx)
	if string(b1) != string(b2) {
		t.Fatalf("notice_detail mutated usage: before=%s after=%s", b1, b2)
	}
	if compactCalls != 1 {
		t.Fatalf("expected 1 CompactionSummary disk call (legacy skips disk), got %d", compactCalls)
	}
}

func TestToolDetailDiskReadEdgeCasesAndLiveCompactionTruncated(t *testing.T) {
	dir := t.TempDir()
	sessionFile := filepath.Join(dir, "sess.jsonl")
	savedDir := filepath.Join(dir, "sess", "tool-results")
	if err := os.MkdirAll(savedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	savedName := "mcp-task-result-1-abc.txt"
	savedPath := filepath.Join(savedDir, savedName)
	bigExpanded := strings.Repeat("mcp-line\n", 2100) // > fullToolDetailMaxLines (2000)
	if err := os.WriteFile(savedPath, []byte(bigExpanded), 0o600); err != nil {
		t.Fatal(err)
	}
	mcpPointer := "summary prefix\n\n[The complete 12345-character output was saved to " + savedPath + "; read or search it for the portion truncated above.]"

	h := newHarness(t)
	h.m.deps.Store.SessionFile = func(session string) string { return sessionFile }
	h.m.deps.Store.FullToolResult = func(file, stepID string, maxBytes, maxLines int) (string, int, int, bool, bool, error) {
		switch stepID {
		case "empty-disk":
			return "", 0, 0, false, true, nil
		case "grep-1":
			return "a.go:1:hit\nb.go:2:hit", 2, 22, false, true, nil
		case "mcp-1":
			return mcpPointer, 3, len(mcpPointer), false, true, nil
		default:
			return "", 0, 0, false, false, nil
		}
	}

	h.call(1, "conv.open", map[string]any{"conv": "c", "session": "sess", "file": sessionFile, "cwd": "/repo"})
	c := h.conv(1, "c")
	key := h.state(1, "key").(string)
	h.call(1, "conv.send", map[string]any{"conv": "c", "text": "go"})
	l := h.link(0)

	h.feed(c, l,
		initLine("s1"),
		`{"type":"assistant","message":{"id":"m1","content":[`+
			`{"type":"tool_use","id":"empty-disk","name":"Bash","input":{"command":"echo hi"}},`+
			`{"type":"tool_use","id":"grep-1","name":"Grep","input":{"pattern":"hit"}},`+
			`{"type":"tool_use","id":"mcp-1","name":"mcp__demo__run","input":{}}`+
			`]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"empty-disk","content":"keep-preview\n…"}]}}`,
		`{"type":"user","tool_use_result":{"mode":"content","numMatches":2,"appliedLimit":2},"message":{"content":[{"type":"tool_result","tool_use_id":"grep-1","content":"clipped\n…"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"mcp-1","content":"MCP tool \"demo/run\" moved to the background as task task-1."}]}}`,
	)
	notice := "<task-notification>\n<task-id>task-1</task-id>\n<status>completed</status>\n<summary>MCP task task-1 (demo/run) completed.</summary>\n<result>\nsummary prefix\n…\n</result>\n</task-notification>"
	_, _ = c.Call(func() (any, error) {
		if !c.r.ApplyMCPNotice(notice) {
			t.Error("ApplyMCPNotice did not match mcp-1")
		}
		c.changed()
		return nil, nil
	})

	// 1. diskRead returning empty fullText must NOT clobber non-empty preview.
	keepRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "empty-disk", "full": true}).(toolDetailReply)
	if !strings.Contains(keepRes.Text, "keep-preview") || keepRes.Head == "" {
		t.Fatalf("empty diskRead clobbered preview: %+v", keepRes)
	}

	// 2. diskRead must preserve upstream Grep appliedLimit/truncated flag.
	grepRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "grep-1", "full": true}).(toolDetailReply)
	if !grepRes.Truncated || !strings.Contains(grepRes.Text, "a.go:1:hit") {
		t.Fatalf("grep upstream truncation lost after diskRead: %+v", grepRes)
	}

	// 3. expandMCP still runs after diskRead and clips output to hard guardrails.
	mcpRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "mcp-1", "full": true}).(toolDetailReply)
	if !mcpRes.Truncated || !strings.Contains(mcpRes.Text, "mcp-line") || strings.Count(mcpRes.Text, "\n") > fullToolDetailMaxLines+20 {
		t.Fatalf("expandMCP after diskRead failed: trunc=%v lines=%d totalLines=%d", mcpRes.Truncated, strings.Count(mcpRes.Text, "\n")+1, mcpRes.TotalLines)
	}

	// 4. Empty result leaves Head empty (no dangling Head when no result is appended).
	h.feed(c, l,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"tool_use","id":"no-out","name":"Bash","input":{"command":"true"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"no-out","content":""}]}}`,
	)
	noOutRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "no-out", "full": true}).(toolDetailReply)
	if noOutRes.Head != "" {
		t.Fatalf("empty result must leave Head empty, got head=%q text=%q", noOutRes.Head, noOutRes.Text)
	}

	// 5. Live compaction summary > 64 KiB must report Truncated: true from conv.notice_detail.
	oversized := strings.Repeat("Z", noticeDetailMaxBytes+1024)
	h.feed(c, l,
		`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":50000}}`,
		`{"type":"user","uuid":"sum-big","isCompactSummary":true,"message":{"content":"`+oversized+`"}}`,
	)
	var liveNoticeID string
	_, _ = c.Call(func() (any, error) {
		for _, it := range c.r.Items {
			if it.Kind == transcript.KindNotice && it.Compaction != nil {
				liveNoticeID = it.ID
			}
		}
		return nil, nil
	})
	if liveNoticeID == "" {
		t.Fatal("missing live compaction notice")
	}
	nd := h.call(1, "conv.notice_detail", map[string]any{"key": key, "notice_id": liveNoticeID}).(noticeDetailReply)
	if !nd.Available || !nd.Truncated || len(nd.Summary) > noticeDetailMaxBytes {
		t.Fatalf("live oversized compaction notice_detail unexpected: avail=%v trunc=%v len=%d", nd.Available, nd.Truncated, len(nd.Summary))
	}
}

func TestToolDetailResultAndFileActivityView(t *testing.T) {
	var body strings.Builder
	body.WriteString("Showing lines 1-20 of 20\n")
	for i := 1; i <= 20; i++ {
		body.WriteString("line content\n")
	}
	rawBody := body.String()

	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "c", "cwd": "/repo"})
	c := h.conv(1, "c")
	key := h.state(1, "key").(string)
	h.call(1, "conv.send", map[string]any{"conv": "c", "text": "read"})
	l := h.link(0)

	h.feed(c, l,
		initLine("s1"),
		`{"type":"assistant","message":{"id":"m1","content":[`+
			`{"type":"tool_use","id":"r-inline","name":"read_file","input":{"Path":"/repo/a.go"}},`+
			`{"type":"tool_use","id":"r-fail","name":"read_file","input":{"Path":"/repo/missing.go"}},`+
			`{"type":"tool_use","id":"r-empty","name":"Glob","input":{"pattern":"*.none"}}`+
			`]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r-inline","content":`+mustJSONString(t, rawBody)+`}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r-fail","is_error":true,"content":"permission denied"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r-empty","content":""}]}}`,
	)

	// 1. full=false returns pure Result + preview FileActivityView (head+tail sampled)
	prev := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "r-inline"}).(toolDetailReply)
	if prev.Result != rawBody || prev.Head != "" {
		t.Fatalf("read_file preview Result/Head unexpected: head=%q result=%q", prev.Head, prev.Result)
	}
	if prev.FileActivityView == nil || prev.FileActivityView.Kind != transcript.FileActivityRead || prev.FileActivityView.HeadCount != 6 || prev.FileActivityView.Omitted != 11 || len(prev.FileActivityView.ReadLines) != 9 {
		t.Fatalf("preview FileActivityView unexpected: %+v", prev.FileActivityView)
	}

	// 2. full=true returns full FileActivityView even for inline steps
	full := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "r-inline", "full": true}).(toolDetailReply)
	if full.Result != rawBody || full.FileActivityView == nil || full.FileActivityView.Omitted != 0 || len(full.FileActivityView.ReadLines) != 20 {
		t.Fatalf("full FileActivityView unexpected: %+v", full.FileActivityView)
	}

	// 3. failed file activity tool returns pure error Result and nil FileActivityView
	failRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "r-fail"}).(toolDetailReply)
	if failRes.Result != "permission denied" || failRes.FileActivityView != nil {
		t.Fatalf("failed file activity reply unexpected: %+v", failRes)
	}

	// 4. empty successful file activity tool returns authoritative Empty: true view
	emptyRes := h.call(1, "conv.tool_detail", map[string]any{"key": key, "step_id": "r-empty"}).(toolDetailReply)
	if emptyRes.Result != "" || emptyRes.FileActivityView == nil || emptyRes.FileActivityView.Kind != transcript.FileActivityGlob || !emptyRes.FileActivityView.Empty {
		t.Fatalf("empty file activity reply unexpected: %+v", emptyRes)
	}
}

func mustJSONString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
