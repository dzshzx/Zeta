package transcript

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

const maxTerminalOutputBytes = 256 << 10

// ApplyBusFrame 将 bridgeproto v2 中性总线帧归约进对话条目列表，无损承载实时 in_progress、
// terminal 块、完整 locations[]、多份 diff[]、思考块与图文结果。
func (r *Reducer) ApplyBusFrame(f bridgeproto.Frame, body bridgeproto.Body, now int64) bool {
	return r.ApplyBusFrameForSession(f, body, now, "")
}

// ApplyBusFrameForSession 同 ApplyBusFrame，同时附带当前会话文件路径，供磁盘引用图片（Ref）定位原图。
func (r *Reducer) ApplyBusFrameForSession(f bridgeproto.Frame, body bridgeproto.Body, now int64, sessionFile string) bool {
	if f.ParentAgentID != "" {
		return false
	}
	switch b := body.(type) {
	case bridgeproto.MessageStartBody:
		r.ApplyStream(StreamEvent{
			Type:    "message_start",
			Message: &Message{ID: b.MessageID, Model: b.Model},
		}, now)
		return true
	case bridgeproto.ContentDeltaBody:
		idx := b.BlockIndex
		if r.message == "" {
			r.ApplyStream(StreamEvent{
				Type:    "message_start",
				Message: &Message{ID: cmp.Or(b.MessageID, r.nextID("m"))},
			}, now)
		}
		if _, ok := r.live[idx]; !ok {
			if b.BlockKind == "thinking" {
				r.ApplyStream(StreamEvent{
					Type:         "content_block_start",
					Index:        &idx,
					ContentBlock: &Block{Type: "thinking", Fold: b.Fold},
				}, now)
			} else {
				r.ApplyStream(StreamEvent{
					Type:         "content_block_start",
					Index:        &idx,
					ContentBlock: &Block{Type: "text"},
				}, now)
			}
		}
		ev := StreamEvent{
			Type:  "content_block_delta",
			Index: &idx,
			Delta: &struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			}{},
		}
		if b.BlockKind == "thinking" {
			ev.Delta.Type = "thinking_delta"
			ev.Delta.Thinking = b.Delta
		} else {
			ev.Delta.Type = "text_delta"
			ev.Delta.Text = b.Delta
		}
		r.ApplyStream(ev, now)
		return true
	case bridgeproto.ContentBlockStopBody:
		idx := b.BlockIndex
		r.ApplyStream(StreamEvent{Type: "content_block_stop", Index: &idx}, now)
		return true
	case bridgeproto.AssistantMessageBody:
		blocks := make([]Block, 0, len(b.Blocks))
		for _, cb := range b.Blocks {
			blocks = append(blocks, Block{
				Type:     cb.Type,
				Text:     cb.Text,
				Thinking: cb.Thinking,
				Fold:     cb.Fold,
				ID:       cb.ToolID,
				Name:     cb.ToolName,
				Input:    cb.Input,
			})
		}
		if len(blocks) > 0 {
			r.ApplyAssistantAt(Message{
				ID:      b.MessageID,
				Model:   b.Model,
				Content: Content{Blocks: blocks},
			}, false, now)
			return true
		}
		return false
	case bridgeproto.ToolCallBody:
		r.applyBusToolStart(b.ToolCallID, b.Name, b.RawInput, b.Locations, b.Diffs, b.Terminals, now)
		return true
	case bridgeproto.ToolUpdateBody:
		r.applyBusToolProgress(b, now)
		return true
	case bridgeproto.ToolResultBody:
		r.applyBusToolResult(b, now, sessionFile)
		return true
	default:
		return false
	}
}

func (r *Reducer) ensureBusToolStep(callID, name string, rawInput json.RawMessage, now int64) (stepRef, bool) {
	if callID == "" {
		return stepRef{}, false
	}
	ref, exists := r.tools[callID]
	if !exists {
		s := &Step{
			Kind:      StepTool,
			ID:        callID,
			Name:      cmp.Or(name, "tool"),
			Input:     rawInput,
			Status:    ToolRunning,
			Subagent:  launchesSubagent(name),
			StartedAt: now,
		}
		return stepRef{step: s}, true
	}
	s := ref.step
	if name != "" {
		s.Name = name
	}
	if len(rawInput) > 0 {
		s.Input = rawInput
	}
	return ref, false
}

func (r *Reducer) commitBusToolStep(
	ref stepRef,
	created bool,
	locs []bridgeproto.ToolLocation,
	diffs []bridgeproto.ToolDiff,
	terms []bridgeproto.ToolTerminalBlock,
) {
	s := ref.step
	s.derive()
	applyRichToolFields(s, locs, diffs, terms)
	if len(diffs) == 0 && len(s.Diffs) > 0 && s.Status != ToolFailed && s.Diff == nil {
		first := s.Diffs[0]
		s.Diff = &first
	}
	if created {
		it := r.appendStep(s)
		r.tools[s.ID] = stepRef{item: it, step: s}
		return
	}
	touchStep(ref.item, s)
}

func (r *Reducer) applyBusToolStart(
	callID, name string,
	rawInput json.RawMessage,
	locs []bridgeproto.ToolLocation,
	diffs []bridgeproto.ToolDiff,
	terms []bridgeproto.ToolTerminalBlock,
	now int64,
) {
	ref, created := r.ensureBusToolStep(callID, name, rawInput, now)
	if ref.step == nil {
		return
	}
	r.commitBusToolStep(ref, created, locs, diffs, terms)
}

func (r *Reducer) applyBusToolProgress(b bridgeproto.ToolUpdateBody, now int64) {
	ref, created := r.ensureBusToolStep(b.ToolCallID, b.Name, b.RawInput, now)
	if ref.step == nil {
		return
	}
	s := ref.step
	if b.SubagentID != "" {
		s.Subagent = true
		s.agent = b.SubagentID
	}
	if txt := extractBusToolText(b.Content); txt != "" {
		s.Result = txt
	}
	if len(b.Terminals) > 0 {
		s.Look.LiveOutput = true
	}
	r.commitBusToolStep(ref, created, b.Locations, b.Diffs, b.Terminals)
}

func (r *Reducer) applyBusToolResult(b bridgeproto.ToolResultBody, now int64, sessionFile string) {
	ref, created := r.ensureBusToolStep(b.ToolCallID, b.Name, nil, now)
	if ref.step == nil {
		return
	}
	s := ref.step
	if b.IsError || b.Status == bridgeproto.ToolFailed || b.Status == bridgeproto.ToolCancelled {
		s.Status = ToolFailed
	} else {
		s.Status = ToolSuccess
	}
	if len(b.Terminals) == 0 && len(s.Terminals) > 0 {
		for i := range s.Terminals {
			s.Terminals[i].Running = false
			if s.Terminals[i].ExitCode == nil && b.ExitCode != nil {
				v := *b.ExitCode
				s.Terminals[i].ExitCode = &v
			}
		}
	}
	if now > 0 {
		s.EndedAt = now
	}
	if b.ExitCode != nil {
		v := *b.ExitCode
		s.exitCode = &v
	}
	text := b.Text
	if text == "" {
		text = extractBusToolText(b.Content)
	}
	s.Result = text
	var incomingImages []Image
	var seenRef, seenData map[string]bool
	var firstInlineData string
	var existingKeyByData map[string]string
	existingKeysLoaded := false
	for _, blk := range b.Content {
		if blk.Type != "image" {
			continue
		}
		if blk.Ref != "" {
			if seenRef == nil {
				seenRef = map[string]bool{}
			}
			if seenRef[blk.Ref] {
				continue
			}
			seenRef[blk.Ref] = true
			incomingImages = append(incomingImages, Image{Kind: "session", Ref: blk.Ref, File: sessionFile})
		} else if blk.Data != "" {
			if firstInlineData == "" {
				firstInlineData = blk.Data
			} else if blk.Data == firstInlineData || seenData[blk.Data] {
				continue
			} else {
				if seenData == nil {
					seenData = map[string]bool{}
				}
				seenData[blk.Data] = true
			}
			if !existingKeysLoaded {
				existingKeysLoaded = true
				for _, im := range s.Images {
					if im.Kind == "inline" && im.Data != "" && im.Key != "" {
						if existingKeyByData == nil {
							existingKeyByData = map[string]string{}
						}
						existingKeyByData[im.Data] = im.Key
					}
				}
			}
			key := existingKeyByData[blk.Data]
			if key == "" {
				key = r.nextID("i")
			}
			incomingImages = append(incomingImages, Image{Kind: "inline", Key: key, Data: blk.Data})
		}
	}
	if len(incomingImages) > 0 {
		s.Images = incomingImages
	}
	if b.SubagentID != "" {
		s.Subagent = true
		s.agent = b.SubagentID
	}
	r.commitBusToolStep(ref, created, b.Locations, b.Diffs, b.Terminals)
}

func applyRichToolFields(s *Step, locs []bridgeproto.ToolLocation, diffs []bridgeproto.ToolDiff, terms []bridgeproto.ToolTerminalBlock) {
	if len(locs) > 0 {
		s.Locations = slices.Clone(locs)
	}
	if len(terms) > 0 {
		s.Terminals = mergeTerminalBlocks(s.Terminals, terms)
	}
	if len(diffs) > 0 {
		converted := make([]Diff, 0, len(diffs))
		for _, d := range diffs {
			converted = append(converted, busDiffToTranscriptDiff(d))
		}
		s.Diffs = converted
		first := converted[0]
		s.Diff = &first
	}
}

func appendTerminalOutput(dst *bridgeproto.ToolTerminalBlock, delta string) {
	combined := dst.Output + delta
	if len(combined) <= maxTerminalOutputBytes {
		dst.Output = combined
		return
	}
	tail, _, truncated := tasks.TailUTF8(combined, int64(len(combined)), maxTerminalOutputBytes)
	dst.Output = tail
	if truncated {
		dst.Truncated = true
	}
}

func mergeTerminalBlocks(existing, incoming []bridgeproto.ToolTerminalBlock) []bridgeproto.ToolTerminalBlock {
	out := slices.Clone(existing)
	for _, tb := range incoming {
		if tb.TerminalID != "" {
			if idx := slices.IndexFunc(out, func(cur bridgeproto.ToolTerminalBlock) bool {
				return cur.TerminalID == tb.TerminalID
			}); idx >= 0 {
				cur := &out[idx]
				if tb.Output != "" {
					cur.Output = tb.Output
					cur.OutputDelta = ""
					cur.Truncated = tb.Truncated
				} else if tb.OutputDelta != "" {
					appendTerminalOutput(cur, tb.OutputDelta)
					cur.OutputDelta = ""
					if tb.Truncated {
						cur.Truncated = true
					}
				} else if tb.Truncated {
					cur.Truncated = true
				}
				cur.Running = tb.Running
				if tb.Command != "" {
					cur.Command = tb.Command
				}
				if tb.Cwd != "" {
					cur.Cwd = tb.Cwd
				}
				if tb.Signal != "" {
					cur.Signal = tb.Signal
				}
				if tb.ExitCode != nil {
					v := *tb.ExitCode
					cur.ExitCode = &v
				}
				continue
			}
		}
		entry := tb
		if entry.Output == "" && entry.OutputDelta != "" {
			appendTerminalOutput(&entry, entry.OutputDelta)
			entry.OutputDelta = ""
		}
		if entry.ExitCode != nil {
			v := *entry.ExitCode
			entry.ExitCode = &v
		}
		out = append(out, entry)
	}
	return out
}

func busDiffToTranscriptDiff(d bridgeproto.ToolDiff) Diff {
	out := Diff{
		Path:     d.Path,
		Created:  d.OldText == nil,
		Numbered: len(d.Hunks) > 0,
	}
	if len(d.Hunks) > 0 {
		out.Hunks = make([]Hunk, 0, len(d.Hunks))
		for _, h := range d.Hunks {
			var lines []DiffLine
			oldN, newN := h.OldStart, h.NewStart
			for _, raw := range h.Lines {
				switch {
				case strings.HasPrefix(raw, "+"):
					lines = append(lines, DiffLine{Kind: DiffAdded, Text: raw[1:], New: newN})
					newN++
				case strings.HasPrefix(raw, "-"):
					lines = append(lines, DiffLine{Kind: DiffRemoved, Text: raw[1:], Old: oldN})
					oldN++
				default:
					txt := raw
					if strings.HasPrefix(raw, " ") {
						txt = raw[1:]
					}
					lines = append(lines, DiffLine{Kind: DiffContext, Text: txt, Old: oldN, New: newN})
					oldN++
					newN++
				}
			}
			out.Hunks = append(out.Hunks, Hunk{Lines: lines})
		}
	} else {
		oldStr := ""
		if d.OldText != nil {
			oldStr = *d.OldText
		}
		oldLines := SplitDiffLines(oldStr)
		newLines := SplitDiffLines(d.NewText)
		edits := DiffLines(oldLines, newLines)
		diffLines := make([]DiffLine, len(edits))
		for i, e := range edits {
			switch e.Op {
			case DiffOpEqual:
				diffLines[i] = DiffLine{Kind: DiffContext, Text: oldLines[e.OldIndex], Old: e.OldIndex + 1, New: e.NewIndex + 1}
			case DiffOpDelete:
				diffLines[i] = DiffLine{Kind: DiffRemoved, Text: oldLines[e.OldIndex], Old: e.OldIndex + 1}
			case DiffOpInsert:
				diffLines[i] = DiffLine{Kind: DiffAdded, Text: newLines[e.NewIndex], New: e.NewIndex + 1}
			}
		}
		out.Hunks = GroupDiffLines(diffLines, DefaultDiffContext)
		out.Numbered = len(out.Hunks) > 0
	}
	return out
}

func extractBusToolText(blocks []bridgeproto.ToolContentBlock) string {
	var parts []string
	for _, blk := range blocks {
		if blk.Type == "text" && blk.Text != "" {
			parts = append(parts, blk.Text)
		}
	}
	return strings.Join(parts, "\n")
}
