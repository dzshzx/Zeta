package fakeclaude

import (
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

type fakeAPI struct {
	mode   string
	stalls atomic.Int32
	msgSeq atomic.Int64
}

func (a *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body, ok := harness.ParseObj(string(raw))
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if len(harness.Arr(body, "tools")) == 0 {
		reply := a.baseMessage("end_turn")
		reply["content"] = []map[string]any{harness.TextBlock(`{"title":"Fake title"}`)}
		writeJSON(w, http.StatusOK, harness.MustJSON(reply))
		return
	}
	if a.mode == "error" {
		writeJSON(w, http.StatusBadRequest, `{"type":"error","error":{"type":"invalid_request_error","message":"fake bad request"}}`)
		return
	}
	results := countToolResults(harness.Arr(body, "messages"))
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	a.streamReply(w, r, flusher, results)
}

func writeJSON(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

func countToolResults(messages []any) int {
	total := 0
	for _, m := range messages {
		msgObj, _ := m.(map[string]any)
		for _, item := range harness.Arr(msgObj, "content") {
			block, _ := item.(map[string]any)
			if harness.Str(block, "type") == "tool_result" {
				total++
			}
		}
	}
	return total
}

func (a *fakeAPI) baseMessage(stop any) map[string]any {
	id := fmt.Sprintf("msg_fake_%d", a.msgSeq.Add(1))
	return map[string]any{
		"id":            id,
		"type":          "message",
		"role":          "assistant",
		"model":         "claude-fake",
		"content":       []map[string]any{},
		"stop_reason":   stop,
		"stop_sequence": nil,
		"usage": map[string]any{
			"input_tokens":                10,
			"output_tokens":               1,
			"cache_creation_input_tokens": 0,
			"cache_read_input_tokens":     0,
		},
	}
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, eventType string, data map[string]any) bool {
	payload := make(map[string]any, len(data)+1)
	for k, v := range data {
		payload[k] = v
	}
	payload["type"] = eventType
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, harness.MustJSON(payload)); err != nil {
		return false
	}
	if flusher != nil {
		flusher.Flush()
	}
	return true
}

func writeBlock(w http.ResponseWriter, flusher http.Flusher, index int, start map[string]any, deltas ...map[string]any) {
	writeSSE(w, flusher, "content_block_start", map[string]any{
		"index":         index,
		"content_block": start,
	})
	for _, delta := range deltas {
		writeSSE(w, flusher, "content_block_delta", map[string]any{
			"index": index,
			"delta": delta,
		})
	}
	writeSSE(w, flusher, "content_block_stop", map[string]any{"index": index})
}

func endMessage(w http.ResponseWriter, flusher http.Flusher, stop string) {
	writeSSE(w, flusher, "message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": 20},
	})
	writeSSE(w, flusher, "message_stop", map[string]any{})
}

func isPhoneToolMode(mode string) bool {
	switch mode {
	case "tool", "deny", "denystop", "toolerr", "toolint", "endtool":
		return true
	default:
		return false
	}
}

func (a *fakeAPI) streamReply(w http.ResponseWriter, r *http.Request, flusher http.Flusher, results int) {
	writeSSE(w, flusher, "message_start", map[string]any{"message": a.baseMessage(nil)})
	if results == 0 && isPhoneToolMode(a.mode) {
		writeBlock(w, flusher, 0, harness.TextBlock(""), map[string]any{"type": "text_delta", "text": "Opening it."})
		writeBlock(
			w, flusher, 1,
			harness.ToolUseBlock("toolu_fake1", "mcp__phone__open_app", map[string]any{}),
			map[string]any{"type": "input_json_delta", "partial_json": `{"app":"com.android.traceur"}`},
		)
		endMessage(w, flusher, "tool_use")
		return
	}
	if results == 0 && a.mode == "bash" {
		writeBlock(
			w, flusher, 0,
			harness.ToolUseBlock("toolu_bash1", "Bash", map[string]any{}),
			map[string]any{"type": "input_json_delta", "partial_json": `{"command":"echo hi; echo err >&2","description":"Say hi"}`},
		)
		endMessage(w, flusher, "tool_use")
		return
	}
	index := 0
	if a.mode == "think" {
		writeBlock(
			w, flusher, index,
			map[string]any{"type": "thinking", "thinking": "", "signature": ""},
			map[string]any{"type": "thinking_delta", "thinking": "Let me think. "},
			map[string]any{"type": "thinking_delta", "thinking": "Done thinking."},
			map[string]any{"type": "signature_delta", "signature": "c2lnbmF0dXJl"},
		)
		index++
	}
	a.streamText(w, r, flusher, index)
}

func (a *fakeAPI) streamText(w http.ResponseWriter, r *http.Request, flusher http.Flusher, index int) {
	writeSSE(w, flusher, "content_block_start", map[string]any{
		"index":         index,
		"content_block": harness.TextBlock(""),
	})
	for _, part := range []string{"Hello ", "from the ", "fake API."} {
		if !writeSSE(w, flusher, "content_block_delta", map[string]any{
			"index": index,
			"delta": map[string]any{"type": "text_delta", "text": part},
		}) {
			return
		}
		time.Sleep(50 * time.Millisecond)
		if a.stallsHere() {
			keepAlive(w, r, flusher)
			return
		}
	}
	writeSSE(w, flusher, "content_block_stop", map[string]any{"index": index})
	endMessage(w, flusher, "end_turn")
}

func (a *fakeAPI) stallsHere() bool {
	return a.mode == "slow" || a.mode == "endslow" || (a.mode == "queue" && a.stalls.Add(1) == 1)
}

func keepAlive(w http.ResponseWriter, r *http.Request, flusher http.Flusher) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case <-r.Context().Done():
			return
		case <-deadline:
			return
		case <-ticker.C:
			if _, err := io.WriteString(w, ": keep\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
