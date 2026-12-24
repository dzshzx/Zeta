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

var inertSigilReplacer = strings.NewReplacer("$", `\u0024`, "@", `\u0040`)

type inertSigilString string

func (s inertSigilString) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(string(s))
	if err != nil {
		return nil, err
	}
	return []byte(inertSigilReplacer.Replace(string(b))), nil
}

type encodedQuestionReply struct {
	ID       inertSigilString `json:"questionItemId"`
	Question inertSigilString `json:"question"`
	Answer   string           `json:"answer"`
}

func EncodeReplies(replies []QuestionReply) string {
	if len(replies) == 0 {
		body, _ := json.Marshal(replies)
		return replyOpen + "\n" + string(body) + "\n" + replyClose
	}
	encoded := make([]encodedQuestionReply, len(replies))
	for i, rep := range replies {
		encoded[i] = encodedQuestionReply{
			ID:       inertSigilString(rep.ID),
			Question: inertSigilString(rep.Question),
			Answer:   rep.Answer,
		}
	}
	body, _ := json.Marshal(encoded)
	return replyOpen + "\n" + string(body) + "\n" + replyClose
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
