package fastgui

import (
	"strings"
	"unicode/utf8"
)

const (
	// ArchivedTreeNote replaces archived historical control-tree tool observations.
	ArchivedTreeNote          = "[历史控件树已归档]"
	minArchivableTreeRunes    = 600
	maxArchivedTreeHeaderRune = 100
)

// PruneConfig controls high-watermark image archival, control-tree archival,
// and bounded reasoning_content trimming.
type PruneConfig struct {
	CompactTrigger         int
	KeepLastImages         int
	TreeCompactTrigger     int
	KeepLastTrees          int
	KeepLastReasoning      int
	MinReasoningPruneChars int
}

// PruneStats records how many historical images, control trees, and reasoning blocks were pruned in a pass.
type PruneStats struct {
	ArchivedImages  int
	ArchivedTrees   int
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

func isArchivableTreeContent(content string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" || strings.HasPrefix(trimmed, ArchivedTreeNote) {
		return false
	}
	if looksLikeControlTree(trimmed) {
		return true
	}
	return utf8.RuneCountInString(trimmed) >= minArchivableTreeRunes
}

func archiveTreeSummary(content string) string {
	trimmed := strings.TrimSpace(content)
	firstLine, _, _ := strings.Cut(trimmed, "\n")
	firstLine = strings.TrimSpace(firstLine)
	if firstLine == "" || strings.HasPrefix(firstLine, "[0]") || strings.HasPrefix(firstLine, "[1]") {
		return ArchivedTreeNote
	}
	lower := strings.ToLower(firstLine)
	if strings.Contains(lower, "app=") ||
		strings.Contains(lower, "pkg=") ||
		strings.Contains(lower, "package=") ||
		strings.Contains(lower, "activity=") ||
		strings.Contains(lower, "display") ||
		strings.HasPrefix(lower, "main") {
		return ArchivedTreeNote + " " + truncateRunes(firstLine, maxArchivedTreeHeaderRune)
	}
	return ArchivedTreeNote
}

// PruneHistory mutates msgs in place using a high-watermark strategy that preserves
// prompt KV cache prefixes between pruning passes and NEVER modifies assistant.Content.
//
// Image pruning triggers when image-bearing user messages reach CompactTrigger (default 12),
// archiving all but the newest KeepLastImages (default 3) while retaining non-boilerplate alerts.
// Control-tree pruning triggers when archivable role:"tool" messages reach TreeCompactTrigger (default 10),
// collapsing older trees to a single-line summary while keeping the newest KeepLastTrees (default 3).
// Reasoning pruning strictly requires total reasoning runes >= MinReasoningPruneChars (default 6000)
// regardless of whether image pruning ran, preventing short CoT erasure and multi-page amnesia.
func PruneHistory(msgs []Message, cfg PruneConfig) PruneStats {
	if cfg.CompactTrigger <= 0 {
		cfg.CompactTrigger = DefaultCompactTrigger
	}
	if cfg.KeepLastImages <= 0 {
		cfg.KeepLastImages = DefaultKeepLastImages
	}
	if cfg.TreeCompactTrigger <= 0 {
		cfg.TreeCompactTrigger = DefaultTreeCompactTrigger
	}
	if cfg.KeepLastTrees <= 0 {
		cfg.KeepLastTrees = DefaultKeepLastTrees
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

	var treeIndices []int
	for i, m := range msgs {
		if m.Role == RoleTool && isArchivableTreeContent(m.Content) {
			treeIndices = append(treeIndices, i)
		}
	}
	if len(treeIndices) >= cfg.TreeCompactTrigger && len(treeIndices) > cfg.KeepLastTrees {
		drop := treeIndices[:len(treeIndices)-cfg.KeepLastTrees]
		for _, idx := range drop {
			msgs[idx].Content = archiveTreeSummary(msgs[idx].Content)
			stats.ArchivedTrees++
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
