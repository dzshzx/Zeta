package transcript

import (
	"encoding/json"
	"testing"
)

// skippedText、skippedLine 是 Claude Code 2.1.345 实测的一行：同一条回复里排在 AskUserQuestion 后面的 Bash 没执行，补的结果。
const (
	skippedText = "[Tool call skipped: the turn paused before this call ran. Nothing refused it and it had no effects; re-run it if still needed.]"
	skippedLine = `{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t1","type":"tool_result",` +
		`"content":"` + skippedText + `","is_error":true}]},"tool_use_result":"` + skippedText + `"}`
)

func TestSkippedToolResultShownAsSkipped(t *testing.T) {
	var ev struct {
		Message       Message        `json:"message"`
		ToolUseResult *ToolUseResult `json:"tool_use_result"`
	}
	if err := json.Unmarshal([]byte(skippedLine), &ev); err != nil {
		t.Fatalf("解析实测报文：%v", err)
	}
	for _, replay := range []bool{false, true} {
		r, s := toolCall(t, "Bash", `{"command":"echo AFTER_ASK"}`, false)
		r.ApplyUser(ev.Message, replay, UserOptions{Result: ev.ToolUseResult})
		if s.Status != ToolFailed || s.ResultCode != "stepSkipped" || s.Result != "已跳过" {
			t.Fatalf("replay=%v：状态 %q、种类码 %q、结果 %q，想要 failed、stepSkipped、已跳过", replay, s.Status, s.ResultCode, s.Result)
		}
	}
}

// 只有出错的结果才认这个开头：正常结果里碰巧是这句话（比如 cat 了一个这样的文件）原样显示。
func TestSkippedPrefixOnlyOnError(t *testing.T) {
	text := "[Tool call skipped: literal file content]"
	r, s := toolCall(t, "Bash", `{"command":"cat x"}`, false)
	finishTool(r, "", false, Block{Type: "text", Text: text})
	if s.Status != ToolSuccess || s.ResultCode != "" || s.Result != text {
		t.Fatalf("正常结果被改了：状态 %q、种类码 %q、结果 %q", s.Status, s.ResultCode, s.Result)
	}
	r, s = toolCall(t, "Bash", `{"command":"false"}`, false)
	finishTool(r, "", true, Block{Type: "text", Text: "Exit code 1"})
	if s.Status != ToolFailed || s.ResultCode != "" || s.Result != "Exit code 1" {
		t.Fatalf("普通出错结果被改了：状态 %q、种类码 %q、结果 %q", s.Status, s.ResultCode, s.Result)
	}
}
