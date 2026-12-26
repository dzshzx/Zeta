package fastgui

import (
	"strings"
	"testing"
)

func makeImageUserMsg(extraAlert string) Message {
	parts := []ContentPart{
		{Type: "text", Text: ImagePromptText},
		{Type: "image_url", ImageURL: &ImageURL{URL: "data:image/jpeg;base64,AAAA"}},
	}
	if extraAlert != "" {
		parts = append(parts, ContentPart{Type: "text", Text: extraAlert})
	}
	return Message{Role: RoleUser, Parts: parts}
}

func TestPruneHistory_HighWatermarkImagesAndStrictReasoningThreshold(t *testing.T) {
	// 12 images triggers 12 -> 3 archive; short reasoning (< 6000 chars total) MUST NOT be wiped
	// even though image pruning ran (prevents r2 amnesia regression!).
	msgs := []Message{
		{Role: RoleSystem, Content: "sys"},
		{Role: RoleUser, Content: "task"},
	}
	for i := 0; i < 12; i++ {
		msgs = append(msgs,
			Message{
				Role:             RoleAssistant,
				Content:          "row-note",
				ReasoningContent: "short-cot-summary",
			},
			Message{Role: RoleTool, ToolCallID: "c", Content: "ok"},
		)
		alert := ""
		if i == 2 {
			alert = "[系统防死循环检测] keep this warning"
		}
		msgs = append(msgs, makeImageUserMsg(alert))
	}

	stats := PruneHistory(msgs, PruneConfig{
		CompactTrigger:         12,
		KeepLastImages:         3,
		KeepLastReasoning:      6,
		MinReasoningPruneChars: 6000,
	})
	if stats.ArchivedImages != 9 {
		t.Fatalf("ArchivedImages = %d, want 9", stats.ArchivedImages)
	}
	if stats.PrunedReasoning != 0 {
		t.Fatalf("PrunedReasoning = %d, want 0 (total reasoning below 6000 chars must NEVER be wiped)", stats.PrunedReasoning)
	}

	// Count remaining images & verify assistant.content + guard alert survived.
	imgCount := 0
	foundAlert := false
	for _, m := range msgs {
		if m.Role == RoleAssistant && m.Content != "row-note" {
			t.Fatalf("assistant content must never be pruned, got %q", m.Content)
		}
		if m.Role == RoleAssistant && m.ReasoningContent == "" {
			t.Fatalf("short reasoning_content must survive when total < 6000")
		}
		for _, p := range m.Parts {
			if p.Type == "image_url" {
				imgCount++
			}
			if strings.Contains(p.Text, "keep this warning") {
				foundAlert = true
			}
		}
	}
	if imgCount != 3 {
		t.Fatalf("remaining images = %d, want 3", imgCount)
	}
	if !foundAlert {
		t.Fatalf("expected loop guard alert text to survive image archival")
	}

	// Below watermark (3 images) should be a strict no-op (prefix preserved).
	stats2 := PruneHistory(msgs, PruneConfig{
		CompactTrigger:         12,
		KeepLastImages:         3,
		KeepLastReasoning:      6,
		MinReasoningPruneChars: 6000,
	})
	if stats2.ArchivedImages != 0 || stats2.PrunedReasoning != 0 {
		t.Fatalf("expected no-op below watermark, got %+v", stats2)
	}
}

func TestPruneHistory_PrunesOldReasoningOnlyWhenAtOrAboveThreshold(t *testing.T) {
	msgs := []Message{{Role: RoleSystem, Content: "sys"}}
	chunk := strings.Repeat("x", 900)
	for i := 0; i < 10; i++ {
		msgs = append(msgs, Message{
			Role:             RoleAssistant,
			Content:          "memo",
			ReasoningContent: chunk,
		})
	}
	// Total reasoning = 9000 >= 6000; KeepLastReasoning = 6 -> oldest 4 cleared, newest 6 kept.
	stats := PruneHistory(msgs, PruneConfig{
		CompactTrigger:         12,
		KeepLastImages:         3,
		KeepLastReasoning:      6,
		MinReasoningPruneChars: 6000,
	})
	if stats.PrunedReasoning != 4 {
		t.Fatalf("PrunedReasoning = %d, want 4", stats.PrunedReasoning)
	}
	nonEmpty := 0
	for i := 1; i < len(msgs); i++ {
		if msgs[i].Content != "memo" {
			t.Fatalf("msg[%d].Content mutated to %q", i, msgs[i].Content)
		}
		if msgs[i].ReasoningContent != "" {
			nonEmpty++
		}
	}
	if nonEmpty != 6 {
		t.Fatalf("remaining reasoning messages = %d, want 6", nonEmpty)
	}
}

func TestPruneHistory_HighWatermarkControlTrees(t *testing.T) {
	if DefaultMaxImageEdge != 1056 || DefaultCompactTrigger != 12 || DefaultKeepLastImages != 3 {
		t.Fatalf("existing image defaults must remain unchanged")
	}
	if DefaultTreeCompactTrigger != 10 || DefaultKeepLastTrees != 3 {
		t.Fatalf("unexpected tree defaults: trigger=%d keep=%d", DefaultTreeCompactTrigger, DefaultKeepLastTrees)
	}

	msgs := []Message{
		{Role: RoleSystem, Content: "sys"},
		{Role: RoleUser, Content: "task"},
	}
	// 添加 10 份控件树/长观测文本 tool 消息 + 2 份短确认 "ok"（不应被误归档）
	for i := 0; i < 10; i++ {
		content := "main app=com.example.demo\n[0] TextView item\n[1] Button ok"
		if i == 1 {
			// 纯长文本观测（无 [0] 行）同样应参与归档
			content = "display=bg package=com.example.long\n" + strings.Repeat("长观测文本", 150)
		}
		msgs = append(msgs, Message{Role: RoleTool, ToolCallID: "t", Content: content})
		if i == 0 || i == 5 {
			msgs = append(msgs, Message{Role: RoleTool, ToolCallID: "short", Content: "ok"})
		}
	}

	stats := PruneHistory(msgs, PruneConfig{})
	if stats.ArchivedTrees != 7 {
		t.Fatalf("ArchivedTrees = %d, want 7 (10 -> keep 3)", stats.ArchivedTrees)
	}

	// 检查最早一条已归档且保留首行包头信息，短消息 "ok" 未被修改，最新 3 条保留完整树
	archivedCount := 0
	for _, m := range msgs {
		if m.Role != RoleTool {
			continue
		}
		if m.Content == "ok" {
			continue
		}
		if strings.HasPrefix(m.Content, ArchivedTreeNote) {
			archivedCount++
			if strings.Contains(m.Content, "[1] Button ok") || strings.Contains(m.Content, strings.Repeat("长观测文本", 20)) {
				t.Fatalf("archived tree leaked full body: %q", m.Content)
			}
		}
	}
	if archivedCount != 7 {
		t.Fatalf("archived tool messages = %d, want 7", archivedCount)
	}
	if !strings.Contains(msgs[2].Content, "com.example.demo") {
		t.Fatalf("expected archived header to retain first-line package info, got %q", msgs[2].Content)
	}

	// 再次执行应为严格 no-op（不破坏 KV-cache 前缀）
	stats2 := PruneHistory(msgs, PruneConfig{})
	if stats2.ArchivedTrees != 0 {
		t.Fatalf("expected no-op below tree watermark, got %+v", stats2)
	}
}
