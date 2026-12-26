package fastgui

import (
	"strings"
	"unicode/utf8"
)

// PruneConfig controls high-watermark image archival and bounded reasoning_content trimming.
type PruneConfig struct {
	CompactTrigger         int
	KeepLastImages         int
	KeepLastReasoning      int
	MinReasoningPruneChars int
}

// PruneStats records how many historical images and reasoning blocks were pruned in a pass.
type PruneStats struct {
	ArchivedImages  int
	PrunedReasoning int
}

func hasImagePart(m Message) bool {
	for _, p := range m.Parts {
		if p.Type == "image_url" && p.ImageURL != nil {
			return true
		}
	}
	return false
}

// PruneHistory mutates msgs in place using a high-watermark strategy that preserves
// prompt KV cache prefixes between pruning passes and NEVER modifies assistant.Content.
//
// Image pruning triggers when image-bearing user messages reach CompactTrigger (default 12),
// archiving all but the newest KeepLastImages (default 3) while retaining non-boilerplate alerts.
// Reasoning pruning strictly requires total reasoning runes >= MinReasoningPruneChars (default 6000)
// regardless of whether image pruning ran, preventing short CoT erasure and multi-page amnesia.
func PruneHistory(msgs []Message, cfg PruneConfig) PruneStats {
	if cfg.CompactTrigger <= 0 {
		cfg.CompactTrigger = DefaultCompactTrigger
	}
	if cfg.KeepLastImages <= 0 {
		cfg.KeepLastImages = DefaultKeepLastImages
	}
	if cfg.KeepLastReasoning <= 0 {
		cfg.KeepLastReasoning = DefaultKeepLastReasoning
	}
	if cfg.MinReasoningPruneChars <= 0 {
		cfg.MinReasoningPruneChars = DefaultMinReasoningPruneChars
	}

	var stats PruneStats

	var imgIndices []int
	for i, m := range msgs {
		if m.Role == RoleUser && hasImagePart(m) {
			imgIndices = append(imgIndices, i)
		}
	}
	if len(imgIndices) >= cfg.CompactTrigger && len(imgIndices) > cfg.KeepLastImages {
		drop := imgIndices[:len(imgIndices)-cfg.KeepLastImages]
		for _, idx := range drop {
			kept := make([]ContentPart, 0, len(msgs[idx].Parts))
			kept = append(kept, ContentPart{Type: "text", Text: ArchivedImageNote})
			for _, p := range msgs[idx].Parts {
				if p.Type == "image_url" {
					continue
				}
				txt := strings.TrimSpace(p.Text)
				if txt == "" || txt == ImagePromptText {
					continue
				}
				kept = append(kept, ContentPart{Type: "text", Text: txt})
			}
			msgs[idx].Parts = kept
			msgs[idx].Content = ""
			stats.ArchivedImages++
		}
	}

	var rcIndices []int
	totalChars := 0
	for i, m := range msgs {
		if m.Role == RoleAssistant && m.ReasoningContent != "" {
			rcIndices = append(rcIndices, i)
			totalChars += utf8.RuneCountInString(m.ReasoningContent)
		}
	}
	if totalChars >= cfg.MinReasoningPruneChars && len(rcIndices) > cfg.KeepLastReasoning {
		drop := rcIndices[:len(rcIndices)-cfg.KeepLastReasoning]
		for _, idx := range drop {
			msgs[idx].ReasoningContent = ""
			stats.PrunedReasoning++
		}
	}

	return stats
}
