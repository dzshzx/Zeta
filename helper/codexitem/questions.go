package codexitem

import (
	"encoding/json"
	"strings"
)

// AsyncQuestion 的编号与桌面端和终端一致，同一条消息里题干相同也能分别作答。
type AsyncQuestion struct {
	Key     string   `json:"answer_key"`
	Title   string   `json:"question"`
	Options []string `json:"options"`
}

func asyncQuestions(id string, f fields) []AsyncQuestion {
	var questions []AsyncQuestion
	for i, q := range get[[]struct {
		Title   string   `json:"title"`
		Options []string `json:"options"`
	}](f, "questions") {
		if strings.TrimSpace(q.Title) == "" {
			continue
		}
		var key strings.Builder
		enc := json.NewEncoder(&key)
		enc.SetEscapeHTML(false)
		_ = enc.Encode([]any{"request_user_input_async", id, i})
		questions = append(questions, AsyncQuestion{strings.TrimSpace(key.String()), q.Title, q.Options})
	}
	return questions
}

// AsyncAnswer 通过原提问的控制应答提交，UUID 用于回报插话开始或撤回。
type AsyncAnswer struct {
	UUID    string          `json:"answer_uuid"`
	Replies []QuestionReply `json:"replies"`
}

type QuestionReply struct {
	ID       string `json:"questionItemId"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

const (
	replyOpen  = "<send_user_message_question_reply>"
	replyClose = "</send_user_message_question_reply>"
)

func marshalInertSigilString(s string) string {
	b, _ := json.Marshal(s)
	r := strings.NewReplacer("$", `\u0024`, "@", `\u0040`)
	return r.Replace(string(b))
}

func EncodeReplies(replies []QuestionReply) string {
	if len(replies) == 0 {
		body, _ := json.Marshal(replies)
		return replyOpen + "\n" + string(body) + "\n" + replyClose
	}
	var sb strings.Builder
	sb.WriteString(replyOpen)
	sb.WriteString("\n[")
	for i, rep := range replies {
		if i > 0 {
			sb.WriteByte(',')
		}
		ans, _ := json.Marshal(rep.Answer)
		sb.WriteString(`{"questionItemId":`)
		sb.WriteString(marshalInertSigilString(rep.ID))
		sb.WriteString(`,"question":`)
		sb.WriteString(marshalInertSigilString(rep.Question))
		sb.WriteString(`,"answer":`)
		sb.Write(ans)
		sb.WriteByte('}')
	}
	sb.WriteString("]\n")
	sb.WriteString(replyClose)
	return sb.String()
}

// ParseQuestionReply 只认完整的回答，引用片段仍按普通消息处理。
func ParseQuestionReply(text string) []QuestionReply {
	body, ok := strings.CutPrefix(text, replyOpen)
	if !ok {
		return nil
	}
	body, ok = strings.CutSuffix(body, replyClose)
	if !ok {
		return nil
	}
	var replies []QuestionReply
	if json.Unmarshal([]byte(body), &replies) != nil {
		var single QuestionReply
		if json.Unmarshal([]byte(body), &single) != nil {
			return nil
		}
		replies = []QuestionReply{single}
	}
	for _, r := range replies {
		if r.ID == "" || r.Question == "" || r.Answer == "" {
			return nil
		}
	}
	return replies
}

func DisplayReplies(replies []QuestionReply) string {
	parts := make([]string, 0, len(replies))
	for _, r := range replies {
		parts = append(parts, "> "+strings.ReplaceAll(strings.TrimSpace(r.Question), "\n", "\n> ")+"\n\n"+r.Answer)
	}
	return strings.Join(parts, "\n\n")
}
