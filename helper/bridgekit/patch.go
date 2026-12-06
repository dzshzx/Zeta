package bridgekit

// PatchHunk 对应 Zeta transcript.ToolUseResult.StructuredPatch 的一段对比。
type PatchHunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// WrapStructuredPatch 把若干 PatchHunk 包装为 Zeta 识别的 tool_use_result（type 为 "create" 或 "update"）；
// hunks 为空时返回 nil。
func WrapStructuredPatch(created bool, hunks []PatchHunk) map[string]any {
	if len(hunks) == 0 {
		return nil
	}
	kind := "update"
	if created {
		kind = "create"
	}
	return map[string]any{
		"type":            kind,
		"structuredPatch": hunks,
	}
}
