package codexitem

import (
	"slices"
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
