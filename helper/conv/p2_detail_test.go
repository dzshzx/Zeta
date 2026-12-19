package conv

import (
	"encoding/json"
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
