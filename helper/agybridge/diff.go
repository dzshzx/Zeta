package agybridge

import (
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// maxDiffLines 是 ACP diff 块计算 Hunks 的前置行总数阈值；超过时省略 Hunks，仍保留 Path/OldText/NewText，
// 防止大文件落入 transcript.DiffMaxLines 放大 stdio 载荷。
const maxDiffLines = 2000

// buildToolDiff 从 ACP diff 块（path, oldText -> newText）构造强类型 bridgeproto.ToolDiff。
// 当 oldText 为 nil（新建文件）时按空串算增量 hunk；新旧合计超过 2000 行时省略 Hunks。
func buildToolDiff(path string, oldText *string, newText string) bridgeproto.ToolDiff {
	td := bridgeproto.ToolDiff{
		Path:    path,
		NewText: newText,
	}
	oldVal := ""
	if oldText != nil {
		cp := *oldText
		td.OldText = &cp
		oldVal = cp
	}
	if oldVal != newText {
		td.Hunks = computePatchHunks(transcript.SplitDiffLines(oldVal), transcript.SplitDiffLines(newText))
	}
	return td
}

func computePatchHunks(oldLines, newLines []string) []bridgeproto.PatchHunk {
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
	out := make([]bridgeproto.PatchHunk, 0, len(grouped))
	for _, h := range grouped {
		out = append(out, toPatchHunk(h))
	}
	return out
}

func toPatchHunk(h transcript.Hunk) bridgeproto.PatchHunk {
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
	return bridgeproto.PatchHunk{
		OldStart: oldStart,
		OldLines: oldLines,
		NewStart: newStart,
		NewLines: newLines,
		Lines:    lines,
	}
}
