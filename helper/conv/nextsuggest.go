package conv

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type suggestStreamKey struct {
	msgID      string
	blockIndex int
}

type suggestStreamEntry struct {
	stream         *nextsuggest.Stream
	hasVisibleText bool
}

func (c *Conversation) isMainSession() bool {
	return c.delegatedTaskID == ""
}

func (c *Conversation) nextSuggestionEnabled() bool {
	return c.deps.coreSettings().NextSuggestion
}

func (c *Conversation) usesInlineNextSuggestion() bool {
	return c.def().Caps().NextSuggestion == harnessdef.NextSuggestionInlinePrompt
}

func (c *Conversation) usesBridgeSampleNextSuggestion() bool {
	return c.def().Caps().NextSuggestion == harnessdef.NextSuggestionBridgeSample
}

func (c *Conversation) inPlanMode() bool {
	v := c.modes.view()
	if v.Process == "plan" || v.User == "plan" || v.Shown == "plan" {
		return true
	}
	return v.Process == "" && v.User == "" && strings.EqualFold(v.Native, "plan")
}

func (c *Conversation) clearNextSuggestion() bool {
	c.suggestGen++
	c.cancelPendingNextSuggestion()
	if c.nextSuggestion == "" {
		return false
	}
	c.nextSuggestion = ""
	c.changed()
	return true
}

// beginTurnSuggestState 在新一轮开始（首轮或续跑排队轮次）时重置轮内建议解析态并立即清空旧建议。
func (c *Conversation) beginTurnSuggestState(isCompact bool) {
	c.resetTurnSuggestState(isCompact)
	c.clearNextSuggestion()
}

func (c *Conversation) resetTurnSuggestState(isCompact bool) {
	c.suggestStreams = nil
	c.suggestStreamOrder = nil
	c.suggestMsgID = ""
	c.turnSuggestion = ""
	c.turnIsCompact = isCompact
	c.turnSuppressSuggest = false
	c.lastTurnID = ""
}

func (c *Conversation) finishReducerTurn(now int64) {
	c.flushNextSuggestStreams(now)
	c.r.FinishTurnAt(false, now)
}

func (c *Conversation) recordTurnSuggestion(hasVisibleText bool, suggestion string) {
	if suggestion != "" {
		c.turnSuggestion = suggestion
		return
	}
	if hasVisibleText {
		c.turnSuggestion = ""
	}
}

func (c *Conversation) resolveSuggestMsgID(msgID string) string {
	return cmp.Or(msgID, c.suggestMsgID)
}

func (c *Conversation) ensureSuggestStream(key suggestStreamKey) *suggestStreamEntry {
	if c.suggestStreams == nil {
		c.suggestStreams = map[suggestStreamKey]*suggestStreamEntry{}
	}
	entry := c.suggestStreams[key]
	if entry == nil {
		entry = &suggestStreamEntry{
			stream: nextsuggest.NewStream(),
		}
		c.suggestStreams[key] = entry
		c.suggestStreamOrder = append(c.suggestStreamOrder, key)
	}
	return entry
}

func (c *Conversation) handleSuggestContentDelta(f bridgeproto.Frame, b bridgeproto.ContentDeltaBody, now int64) bool {
	if !c.isMainSession() || b.BlockKind == "thinking" {
		return c.r.ApplyBusFrameForSession(f, b, now, c.file)
	}
	flushed := false
	if b.MessageID != "" && b.MessageID != c.suggestMsgID {
		flushed = c.flushNextSuggestStreams(now)
		c.suggestMsgID = b.MessageID
	}
	key := suggestStreamKey{msgID: c.resolveSuggestMsgID(b.MessageID), blockIndex: b.BlockIndex}
	entry := c.ensureSuggestStream(key)
	out := entry.stream.Write(b.Delta)
	if strings.TrimSpace(out) != "" {
		entry.hasVisibleText = true
	}
	if out == "" {
		return flushed
	}
	b.Delta = out
	return c.r.ApplyBusFrameForSession(f, b, now, c.file) || flushed
}

func (c *Conversation) flushStreamEntry(key suggestStreamKey, entry *suggestStreamEntry, now int64) bool {
	rem := entry.stream.Flush()
	if strings.TrimSpace(rem) != "" {
		entry.hasVisibleText = true
	}
	c.recordTurnSuggestion(entry.hasVisibleText, entry.stream.Suggestion())
	if rem == "" {
		return false
	}
	f := bridgeproto.Frame{Kind: bridgeproto.KindContentDelta, Harness: c.harness}
	b := bridgeproto.ContentDeltaBody{
		MessageID:  key.msgID,
		BlockIndex: key.blockIndex,
		BlockKind:  "text",
		Delta:      rem,
	}
	return c.r.ApplyBusFrameForSession(f, b, now, c.file)
}

func (c *Conversation) flushSuggestStreamEntry(key suggestStreamKey, now int64) bool {
	if c.suggestStreams == nil {
		return false
	}
	entry, ok := c.suggestStreams[key]
	if !ok {
		return false
	}
	delete(c.suggestStreams, key)
	if len(c.suggestStreams) == 0 {
		c.suggestStreams, c.suggestStreamOrder = nil, nil
	} else {
		c.suggestStreamOrder = slices.DeleteFunc(c.suggestStreamOrder, func(k suggestStreamKey) bool { return k == key })
	}
	return c.flushStreamEntry(key, entry, now)
}

func (c *Conversation) flushNextSuggestStreams(now int64) bool {
	if len(c.suggestStreamOrder) == 0 {
		c.suggestStreams, c.suggestStreamOrder = nil, nil
		return false
	}
	order, streams := c.suggestStreamOrder, c.suggestStreams
	c.suggestStreams, c.suggestStreamOrder = nil, nil
	changed := false
	for _, key := range order {
		entry := streams[key]
		if entry == nil {
			continue
		}
		if c.flushStreamEntry(key, entry, now) {
			changed = true
		}
	}
	return changed
}

func (c *Conversation) stripAssistantBody(b bridgeproto.AssistantMessageBody) bridgeproto.AssistantMessageBody {
	if !c.isMainSession() || len(b.Blocks) == 0 {
		return b
	}
	var cloned []bridgeproto.ContentBlock
	for i, blk := range b.Blocks {
		if blk.Type != "text" {
			continue
		}
		clean, sug := nextsuggest.Strip(blk.Text)
		if !c.r.HasHistoryText(b.MessageID, clean) {
			c.recordTurnSuggestion(strings.TrimSpace(clean) != "", sug)
		}
		if clean != blk.Text {
			if cloned == nil {
				cloned = slices.Clone(b.Blocks)
			}
			cloned[i].Text = clean
		}
	}
	if cloned != nil {
		b.Blocks = cloned
	}
	return b
}

func (c *Conversation) canPublishNextSuggestion(outcome string, isCompact, suppressed bool) bool {
	return outcome == outcomeDone &&
		c.isMainSession() &&
		c.nextSuggestionEnabled() &&
		!c.inPlanMode() &&
		!isCompact &&
		!suppressed &&
		len(c.prompts) == 0 &&
		len(c.delegatedPrompts) == 0 &&
		len(c.queued) == 0
}

func (c *Conversation) settleNextSuggestion(outcome string) {
	cand := c.turnSuggestion
	isCompact := c.turnIsCompact
	suppressed := c.turnSuppressSuggest
	turnID := c.lastTurnID
	c.resetTurnSuggestState(false)
	if !c.canPublishNextSuggestion(outcome, isCompact, suppressed) {
		c.suggestGen++
		c.cancelPendingNextSuggestion()
		c.nextSuggestion = ""
		return
	}
	if c.usesBridgeSampleNextSuggestion() {
		c.nextSuggestion = ""
		c.requestBridgeNextSuggestion(turnID)
		return
	}
	c.nextSuggestion = cand
}

func (c *Conversation) requestBridgeNextSuggestion(turnID string) {
	p := c.proc
	if p == nil {
		return
	}
	c.suggestGen++
	gen := c.suggestGen
	c.suggestPending = true
	p.requestOr(bridgeproto.ControlRequestBody{
		Action: bridgeproto.ControlGenerateNextSuggestion,
		TurnID: turnID,
	}, func(r bridgeproto.ControlResponseBody) {
		if gen != c.suggestGen {
			return
		}
		c.suggestPending = false
		if !r.OK || len(r.Result) == 0 {
			return
		}
		if c.busy || c.turnActive || !c.canPublishNextSuggestion(outcomeDone, false, false) {
			return
		}
		var res bridgeproto.NextSuggestionResult
		if bridgeproto.DecodeControlResult(r, &res) != nil {
			return
		}
		sug := nextsuggest.Sanitize(res.Suggestion)
		if sug == "" || sug == c.nextSuggestion {
			return
		}
		c.nextSuggestion = sug
		c.changed()
	}, func() {
		if gen == c.suggestGen {
			c.suggestPending = false
		}
	})
}

func (c *Conversation) cancelPendingNextSuggestion() {
	if !c.suggestPending {
		return
	}
	c.suggestPending = false
	if c.proc != nil && c.usesBridgeSampleNextSuggestion() {
		c.proc.request(bridgeproto.ControlRequestBody{
			Action: bridgeproto.ControlCancelNextSuggestion,
		}, nil)
	}
}

// StripHistoryAssistantMessage 剥离单条历史助手消息中的隐藏下一句建议注释，
// 返回清洗后的消息与是否发生实际变更；仅在首个变更块处惰性拷贝 Blocks，不修改调用方切片。
func StripHistoryAssistantMessage(msg transcript.Message) (transcript.Message, bool) {
	if len(msg.Content.Blocks) == 0 {
		if msg.Content.Text == "" {
			return msg, false
		}
		clean, _ := nextsuggest.Strip(msg.Content.Text)
		if clean != msg.Content.Text {
			msg.Content.Text = clean
			return msg, true
		}
		return msg, false
	}
	var cloned []transcript.Block
	for i, blk := range msg.Content.Blocks {
		if blk.Type != "text" || blk.Text == "" {
			continue
		}
		clean, _ := nextsuggest.Strip(blk.Text)
		if clean != blk.Text {
			if cloned == nil {
				cloned = slices.Clone(msg.Content.Blocks)
			}
			cloned[i].Text = clean
		}
	}
	if cloned != nil {
		msg.Content.Blocks = cloned
		return msg, true
	}
	return msg, false
}
