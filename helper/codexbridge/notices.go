package codexbridge

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

// approvedReview 是 guardianWarning 里自动审批通过的那种：每放行一条命令来一次，Codex 终端界面也不显示。
const approvedReview = "Automatic approval review approved ("

func (b *bridge) onNoticeNotification(method string, raw json.RawMessage) {
	var p struct {
		Message string `json:"message"`
		// configWarning
		Summary string `json:"summary"`
		Details string `json:"details"`
		// model/rerouted
		FromModel string `json:"fromModel"`
		ToModel   string `json:"toModel"`
		Reason    string `json:"reason"`
		// mcpServer/startupStatus/updated
		Name   string `json:"name"`
		Status string `json:"status"`
		Error  string `json:"error"`
		// hook/completed
		Run struct {
			Entries []struct {
				Kind string `json:"kind"`
				Text string `json:"text"`
			} `json:"entries"`
		} `json:"run"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	switch method {
	case "warning":
		b.notice(p.Message)
	case "guardianWarning":
		if !strings.HasPrefix(p.Message, approvedReview) {
			b.notice(p.Message)
		}
	case "configWarning":
		text := p.Summary
		if p.Details != "" {
			text += "\n" + p.Details
		}
		b.notice(text)
	case "model/rerouted":
		if b.activeTurn != nil && !b.activeTurn.finished && p.ToModel != "" {
			b.activeTurn.usage.Model = p.ToModel
			b.activeTurn.usage.Tier = b.speed.wanted(p.ToModel)
			b.activeTurn.usage.Billing = b.billingForModel(p.ToModel)
		}
		b.Emit(map[string]any{"type": "system", "subtype": "model_fallback", "original_model": p.FromModel, "fallback_model": p.ToModel, "trigger": p.Reason})
	case "mcpServer/startupStatus/updated":
		if p.Status == "failed" {
			b.notice("MCP " + p.Name + ": " + p.Error)
		}
	case "hook/completed":
		for _, e := range p.Run.Entries {
			switch e.Kind {
			case "warning", "stop", "error":
				b.notice(e.Text)
			}
		}
	}
}

func (b *bridge) notice(text string) {
	text = strings.TrimSpace(text)
	if text == "" || b.noticed[text] {
		return
	}
	if b.noticed == nil {
		b.noticed = map[string]bool{}
	}
	b.noticed[text] = true
	b.Emit(map[string]any{"type": "system", "subtype": "notice", "content": text})
}

var retryAttempt = regexp.MustCompile(`(\d+)/\d+`)

func (b *bridge) emitRetrying(message string) {
	attempt := 1
	if m := retryAttempt.FindStringSubmatch(message); m != nil {
		attempt, _ = strconv.Atoi(m[1])
	}
	b.Emit(map[string]any{"type": "system", "subtype": "api_retry", "attempt": attempt})
}

func (b *bridge) onReasoningPartAdded(raw json.RawMessage) {
	var p struct {
		TurnID       string `json:"turnId"`
		SummaryIndex int    `json:"summaryIndex"`
	}
	if json.Unmarshal(raw, &p) != nil || p.SummaryIndex <= 0 {
		return
	}
	if ts := b.streamFor(p.TurnID); ts != nil {
		ts.WriteDelta("thinking", "\n\n")
	}
}

// onRequestResolved：Codex 那边不再等这个确认了（超时、这一轮已停下），收回弹给用户的确认。
func (b *bridge) onRequestResolved(raw json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(raw, &p) != nil || len(p.RequestID) == 0 {
		return
	}
	key := bridgekit.IDKey(p.RequestID)
	for _, reg := range b.prompts.TakeWhere(func(pp pendingPrompt) bool { return bridgekit.IDKey(pp.rpcID) == key }) {
		b.EmitPromptCancel(reg.ReqID, "")
	}
}
