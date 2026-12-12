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

// onNoticeNotification 把要让用户知道的通知转成对话里的一条提示。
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

// notice 在对话里加一条提示；同样的话一个进程只说一次。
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

// retryAttempt 取「Reconnecting... 2/5」里的第几次。
var retryAttempt = regexp.MustCompile(`(\d+)/\d+`)

func (b *bridge) emitRetrying(message string) {
	attempt := 1
	if m := retryAttempt.FindStringSubmatch(message); m != nil {
		attempt, _ = strconv.Atoi(m[1])
	}
	b.Emit(map[string]any{"type": "system", "subtype": "api_retry", "attempt": attempt})
}

// onReasoningPartAdded：一段思考里又起了一节。各节各有标题，不隔开会连成一行。
func (b *bridge) onReasoningPartAdded(raw json.RawMessage) {
	var p struct {
		SummaryIndex int `json:"summaryIndex"`
	}
	if ts := b.curStream; ts != nil && json.Unmarshal(raw, &p) == nil && p.SummaryIndex > 0 {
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
		b.Emit(map[string]any{"type": "control_cancel_request", "request_id": reg.ReqID})
	}
}
