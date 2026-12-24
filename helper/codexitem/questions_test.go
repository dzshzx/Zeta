package codexitem

import (
	"slices"
	"strings"
	"testing"
)

func TestAsyncQuestionWire(t *testing.T) {
	want := []QuestionReply{{ID: `["request_user_input_async","call",0]`, Question: "保留？\n<原样>", Answer: "先等一下"}}
	wire := "<send_user_message_question_reply>\n" + `[{"questionItemId":"[\"request_user_input_async\",\"call\",0]","question":"保留？\n\u003c原样\u003e","answer":"先等一下"}]` + "\n</send_user_message_question_reply>"
	if EncodeReplies(want) != wire || !slices.Equal(ParseQuestionReply(wire), want) {
		t.Fatal(EncodeReplies(want))
	}
	for _, s := range []string{"说明：" + wire, wire + "继续", replyOpen + "null" + replyClose, replyOpen + `{"question":"少编号","answer":"test"}` + replyClose} {
		if len(ParseQuestionReply(s)) != 0 {
			t.Fatal(s)
		}
	}
}

func TestEncodeRepliesEscapesQuestionSigils(t *testing.T) {
	replies := []QuestionReply{{
		ID:       `["request_user_input_async","$call@1",0]`,
		Question: "是否使用 $skill-name 并检查 @README.md？",
		Answer:   "用 $my-skill 看 @main.go",
	}}
	wire := EncodeReplies(replies)
	// question 和 questionItemId 中的 $/@ 必须转义为 \u0024/\u0040，防止 Codex 核心把模型题干当成引用解析。
	if strings.Contains(wire, "$skill-name") || strings.Contains(wire, "@README.md") || strings.Contains(wire, "$call@1") {
		t.Fatalf("question/questionItemId 中的 $/@ 未转义：%s", wire)
	}
	if !strings.Contains(wire, `\u0024skill-name`) || !strings.Contains(wire, `\u0040README.md`) {
		t.Fatalf("缺少 \\u0024/\\u0040 转义：%s", wire)
	}
	// answer 中的 $/@ 保持原样，允许用户显式引用技能或文件。
	if !strings.Contains(wire, `"answer":"用 $my-skill 看 @main.go"`) {
		t.Fatalf("answer 中的 $/@ 不应被转义：%s", wire)
	}
	// 解码必须无损还原。
	if got := ParseQuestionReply(wire); !slices.Equal(got, replies) {
		t.Fatalf("round-trip mismatch: got=%+v want=%+v", got, replies)
	}
}
