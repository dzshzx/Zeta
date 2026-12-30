package codexbridge

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
)

var nextSuggestTimeout = 20 * time.Second

func (b *bridge) cancelNextSuggestLocked() {
	if b.suggestCancel != nil {
		b.suggestCancel()
		b.suggestCancel = nil
	}
}

func (b *bridge) sampleEffortLocked(model string) string {
	if e, ok := b.efforts[model]; ok {
		if len(e.levels) == 0 {
			return ""
		}
		for _, pref := range []string{"none", "minimal", "low"} {
			if slices.Contains(e.levels, pref) {
				return pref
			}
		}
		return e.levels[0]
	}
	levels := harnessdef.Codex.Info().EffortLevelsFor(model)
	if slices.Contains(levels, "low") {
		return "low"
	}
	if len(levels) > 0 {
		return levels[0]
	}
	return ""
}

func (b *bridge) controlGenerateNextSuggestion(reqID, reqTurnID string) {
	if b.Closing.Load() || b.activeTurn != nil {
		b.replyControlSuccess(reqID, bridgeproto.NextSuggestionResult{})
		return
	}
	sid := b.SessionID()
	reqTurnID = strings.TrimSpace(reqTurnID)
	turnID := cmp.Or(reqTurnID, b.lastCompletedTurnID)
	if sid == "" || turnID == "" || b.lastCompletedTurnID == "" || (reqTurnID != "" && reqTurnID != b.lastCompletedTurnID) {
		b.replyControlSuccess(reqID, bridgeproto.NextSuggestionResult{})
		return
	}
	effort := b.sampleEffortLocked(cmp.Or(b.lastTurnModel, b.threadModel, b.currentModel, b.defaultModel))
	b.suggestGenSeq++
	genSeq := b.suggestGenSeq
	b.cancelNextSuggestLocked()
	ctx, cancel := context.WithTimeout(b.Ctx, nextSuggestTimeout)
	b.suggestCancel = cancel
	go b.runNextSuggestion(ctx, cancel, genSeq, reqID, sid, turnID, effort)
}

func (b *bridge) controlCancelNextSuggestion(reqID string) {
	b.suggestGenSeq++
	b.cancelNextSuggestLocked()
	b.replyControlSuccess(reqID, nil)
}

func (b *bridge) runNextSuggestion(ctx context.Context, cancel context.CancelFunc, genSeq uint64, reqID, sid, turnID, effort string) {
	defer cancel()
	params := map[string]any{
		"threadId":          sid,
		"expectedTurnId":    turnID,
		"prompt":            nextsuggest.SamplePrompt(),
		"stream":            false,
		"disableMcp":        true,
		"interruptOnCancel": true,
		"threadSource":      "next_suggestion",
	}
	if effort != "" {
		params["effort"] = effort
	}
	// 无条件省略 "model"，确保 codex app-server 继承源线程模型并复用 prompt_cache_key。
	suggestion := ""
	if ctx.Err() == nil && b.rpc != nil {
		raw, err := b.rpc.CallContext(ctx, "thread/sample", params, 0, func(rpcID int64) {
			go func() {
				_, _ = b.rpc.Call("thread/sample/cancel", map[string]any{"requestId": rpcID})
			}()
		})
		if err == nil {
			var res struct {
				Text *string `json:"text"`
			}
			if json.Unmarshal(raw, &res) == nil && res.Text != nil {
				suggestion = nextsuggest.Sanitize(*res.Text)
			}
		}
	}
	b.RunOnLoop(func() {
		if b.suggestGenSeq == genSeq {
			b.suggestCancel = nil
		}
		if b.Closing.Load() {
			return
		}
		if ctx.Err() != nil || b.suggestGenSeq != genSeq || b.SessionID() != sid || b.activeTurn != nil || b.lastCompletedTurnID != turnID {
			suggestion = ""
		}
		b.replyControlSuccess(reqID, bridgeproto.NextSuggestionResult{Suggestion: suggestion})
	})
}
