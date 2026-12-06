package agybridge

import (
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// maxDiffLines 是 ACP diff 块计算 structuredPatch 的前置行总数阈值；超过时返回 nil，退回核心按参数对比，
// 防止大文件落入 transcript.DiffMaxLines 放大 stdio 载荷。
const maxDiffLines = 2000

// buildToolPatch 从 ACP diff 块（oldText -> newText）构造 Zeta 识别的 tool_use_result（含 structuredPatch 与 create/update 类型）。
// agy 1.5.21 的 edit_file、write_file 在 diff 块里给的是整份文件（新建时 oldText 为 null），算出的行号就是文件里的行号
// （真实样本见 testdata/agy-1.5.21-file-edits.jsonl）；新旧合计超过 2000 行时不算，退回核心按参数对比。
func buildToolPatch(oldText, newText string) map[string]any {
	if oldText == newText {
		return nil
	}
	hunks := computePatchHunks(transcript.SplitDiffLines(oldText), transcript.SplitDiffLines(newText))
	return bridgekit.WrapStructuredPatch(oldText == "", hunks)
}

func computePatchHunks(oldLines, newLines []string) []bridgekit.PatchHunk {
	if len(oldLines)+len(newLines) > maxDiffLines {
		return nil
	}
	edits := transcript.DiffLines(oldLines, newLines)
	lines := make([]transcript.DiffLine, len(edits))
	for i, e := range edits {
		switch e.Op {
		case transcript.DiffOpEqual:
			lines[i] = transcript.DiffLine{Kind: transcript.DiffContext, Text: oldLines[e.OldIndex], Old: e.OldIndex + 1, New: e.NewIndex + 1}
		case transcript.DiffOpDelete:
			lines[i] = transcript.DiffLine{Kind: transcript.DiffRemoved, Text: oldLines[e.OldIndex], Old: e.OldIndex + 1}
		case transcript.DiffOpInsert:
			lines[i] = transcript.DiffLine{Kind: transcript.DiffAdded, Text: newLines[e.NewIndex], New: e.NewIndex + 1}
		}
	}
	grouped := transcript.GroupDiffLines(lines, transcript.DefaultDiffContext)
	if len(grouped) == 0 {
		return nil
	}
	out := make([]bridgekit.PatchHunk, 0, len(grouped))
	for _, h := range grouped {
		out = append(out, toPatchHunk(h))
	}
	return out
}

func toPatchHunk(h transcript.Hunk) bridgekit.PatchHunk {
	oldStart, newStart := 1, 1
	for _, l := range h.Lines {
		if l.Old > 0 {
			oldStart = l.Old
			break
		}
	}
	for _, l := range h.Lines {
		if l.New > 0 {
			newStart = l.New
			break
		}
	}
	oldLines, newLines := 0, 0
	lines := make([]string, 0, len(h.Lines))
	for _, l := range h.Lines {
		switch l.Kind {
		case transcript.DiffAdded:
			lines = append(lines, "+"+l.Text)
			newLines++
		case transcript.DiffRemoved:
			lines = append(lines, "-"+l.Text)
			oldLines++
		default:
			lines = append(lines, " "+l.Text)
			oldLines++
			newLines++
		}
	}
	return bridgekit.PatchHunk{
		OldStart: oldStart,
		OldLines: oldLines,
		NewStart: newStart,
		NewLines: newLines,
		Lines:    lines,
	}
}
