package conv

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type suggestStreamKey struct {
	msgID      string
	blockIndex int
}

type suggestStreamEntry struct {
	key            suggestStreamKey
	stream         *nextsuggest.Stream
	hasVisibleText bool
}

func (c *Conversation) isMainSession() bool {
	return c.delegatedTaskID == ""
}

func (c *Conversation) nextSuggestionEnabled() bool {
	return c.deps.coreSettings().NextSuggestion
}

func (c *Conversation) inPlanMode() bool {
	v := c.modes.view()
	if v.Process == "plan" || v.User == "plan" || v.Shown == "plan" {
		return true
	}
	return v.Process == "" && v.User == "" && strings.EqualFold(v.Native, "plan")
}

// clearNextSuggestion 立即清空当前已下发的下一句建议；若值实际发生变化则返回 true 并标记脏状态。
func (c *Conversation) clearNextSuggestion() bool {
	if c.nextSuggestion == "" {
		return false
	}
	c.nextSuggestion = ""
	c.changed()
	return true
}

// beginTurnSuggestState 在新一轮开始（首轮或续跑排队轮次）时重置轮内建议解析态并立即清空旧建议。
func (c *Conversation) beginTurnSuggestState(isCompact bool) {
	c.resetNextSuggestStreams()
	c.turnSuggestion = ""
	c.turnIsCompact = isCompact
	c.clearNextSuggestion()
}

func (c *Conversation) resetNextSuggestStreams() {
	c.suggestStreams = nil
	c.suggestStreamOrder = nil
	c.suggestMsgID = ""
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
			key:    key,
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
	if b.MessageID != "" && c.suggestMsgID == "" {
		c.suggestMsgID = b.MessageID
	}
	key := suggestStreamKey{msgID: c.resolveSuggestMsgID(b.MessageID), blockIndex: b.BlockIndex}
	entry := c.ensureSuggestStream(key)
	out := entry.stream.Write(b.Delta)
	if strings.TrimSpace(out) != "" {
		entry.hasVisibleText = true
	}
	if out == "" {
		return false
	}
	b.Delta = out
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
	c.suggestStreamOrder = slices.DeleteFunc(c.suggestStreamOrder, func(k suggestStreamKey) bool { return k == key })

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

func (c *Conversation) flushNextSuggestStreams(now int64) bool {
	if len(c.suggestStreamOrder) == 0 {
		return false
	}
	keys := slices.Clone(c.suggestStreamOrder)
	changed := false
	for _, key := range keys {
		if c.flushSuggestStreamEntry(key, now) {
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

func (c *Conversation) settleNextSuggestion(outcome string) {
	cand := c.turnSuggestion
	isCompact := c.turnIsCompact
	c.turnSuggestion = ""
	c.turnIsCompact = false
	if outcome != outcomeDone ||
		!c.isMainSession() ||
		!c.nextSuggestionEnabled() ||
		c.inPlanMode() ||
		isCompact ||
		len(c.prompts) > 0 ||
		len(c.delegatedPrompts) > 0 ||
		len(c.queued) > 0 {
		c.nextSuggestion = ""
		return
	}
	c.nextSuggestion = cand
}

func stripHistoryAssistantMessage(msg transcript.Message) transcript.Message {
	if len(msg.Content.Blocks) == 0 {
		if msg.Content.Text != "" {
			clean, _ := nextsuggest.Strip(msg.Content.Text)
			msg.Content.Text = clean
		}
		return msg
	}
	var cloned []transcript.Block
	for i, blk := range msg.Content.Blocks {
		if blk.Type != "text" {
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
	}
	return msg
}
