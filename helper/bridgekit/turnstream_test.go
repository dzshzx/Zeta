package bridgekit

import (
	"reflect"
	"testing"
)

type turnStreamSummary struct {
	thinkingFoldOK   bool
	thinkingAggOK    bool
	textAggOK        bool
	toolStartOK      bool
	secondMsgStartOK bool
}

func (s *turnStreamSummary) observeStreamEvent(se map[string]any) {
	switch se["type"] {
	case "content_block_start":
		cb := se["content_block"].(map[string]any)
		if cb["type"] == "thinking" && cb["fold"] == true {
			s.thinkingFoldOK = true
		}
		if cb["type"] == "tool_use" && cb["id"] == "call-1" && se["index"] == 2 {
			s.toolStartOK = true
		}
	case "message_start":
		msg := se["message"].(map[string]any)
		if msg["id"] == "demo-turn-2-2" {
			s.secondMsgStartOK = true
		}
	}
}

func (s *turnStreamSummary) observeAssistant(ev map[string]any) {
	msg := ev["message"].(map[string]any)
	b0 := msg["content"].([]any)[0].(map[string]any)
	if b0["type"] == "thinking" && b0["thinking"] == "step one" && b0["fold"] == true {
		s.thinkingAggOK = true
	}
	if b0["type"] == "text" && b0["text"] == "hello" && msg["id"] == "demo-turn-2-1" {
		s.textAggOK = true
	}
}

func TestTurnStreamFramesAndAdvanceMsg(t *testing.T) {
	var emitted []map[string]any
	model := "demo-model"
	ts := NewTurnStream("demo-turn-2", func(v any) {
		emitted = append(emitted, v.(map[string]any))
	}, func() string { return model })

	if got := ts.MsgID(); got != "demo-turn-2-1" {
		t.Fatalf("initial MsgID = %q", got)
	}

	// thinking 增量 -> 切 text 自动关 thinking 并聚合 assistant 块 -> 开工具块 -> 推进分片
	ts.WriteDelta("thinking", "step ")
	ts.WriteDelta("thinking", "one")
	ts.WriteDelta("text", "hello")
	ts.StartToolBlock("call-1", "read_file")
	ts.EmitToolInput("call-1", "read_file", map[string]any{"Path": "a.go"})
	ts.AdvanceMsg()

	if got := ts.MsgID(); got != "demo-turn-2-2" {
		t.Fatalf("advanced MsgID = %q", got)
	}

	// 新分片写入 text 后收尾
	ts.WriteDelta("text", "done")
	ts.CloseOpenBlock()

	var sum turnStreamSummary
	for _, ev := range emitted {
		switch ev["type"] {
		case "stream_event":
			sum.observeStreamEvent(ev["event"].(map[string]any))
		case "assistant":
			sum.observeAssistant(ev)
		}
	}
	if !sum.thinkingFoldOK || !sum.thinkingAggOK || !sum.textAggOK || !sum.toolStartOK || !sum.secondMsgStartOK {
		t.Fatalf("checks failed: %+v", sum)
	}
}

func TestWrapStructuredPatch(t *testing.T) {
	if got := WrapStructuredPatch(true, nil); got != nil {
		t.Fatalf("empty hunks should return nil, got %v", got)
	}
	hunks := []PatchHunk{{OldStart: 1, OldLines: 0, NewStart: 1, NewLines: 1, Lines: []string{"+hi"}}}
	got := WrapStructuredPatch(true, hunks)
	if got["type"] != "create" || !reflect.DeepEqual(got["structuredPatch"], hunks) {
		t.Fatalf("unexpected create patch: %+v", got)
	}
	gotUpd := WrapStructuredPatch(false, hunks)
	if gotUpd["type"] != "update" {
		t.Fatalf("unexpected update patch: %+v", gotUpd)
	}
}
