package agybridge

import (
	"encoding/json"
	"strconv"
	"strings"
)

// elicitQuestionMap 记录被转换成 ask_question 的 Antigravity 问答型 elicitation，
// 收到客户端的问答回应后再还原成 ACP 期望的 elicitation 应答。
type elicitQuestionMap struct {
	questions []elicitMappedQuestion
}

type elicitMappedQuestion struct {
	key      string // 如 "q1"
	otherKey string // 如 "q1_other"，没有时为空
	question string // 题干原文，对应 answers map 的键
	multi    bool
	options  []elicitMappedOption
}

type elicitMappedOption struct {
	constVal string
	label    string
}

type elicitSchema struct {
	Properties map[string]elicitProp `json:"properties"`
}

type elicitProp struct {
	Type  string          `json:"type"`
	Title string          `json:"title"`
	OneOf []elicitChoice  `json:"oneOf"`
	Items *elicitPropItem `json:"items"`
}

type elicitPropItem struct {
	OneOf []elicitChoice `json:"oneOf"`
}

type elicitChoice struct {
	Const string `json:"const"`
	Title string `json:"title"`
}

// parseAgyQuestionElicitation 判断 elicitation/create 是否为 Antigravity 的 ask_question 表单
// （成对的 q1/q1_other ... qN/qN_other，每题带 oneOf 单选或 items.oneOf 多选）。
// 命中时返回标准 ask_question 的 input 对象与反向映射表；否则返回 nil，保留原 elicitation。
func parseAgyQuestionElicitation(p acpElicitParams) (map[string]any, *elicitQuestionMap) {
	if p.URL != "" || (p.Mode != "" && p.Mode != "form") || len(p.RequestedSchema) == 0 {
		return nil, nil
	}
	var sch elicitSchema
	if json.Unmarshal(p.RequestedSchema, &sch) != nil {
		return nil, nil
	}
	count := countAgyQuestionPairs(sch.Properties)
	if count == 0 {
		return nil, nil
	}

	mapped := &elicitQuestionMap{questions: make([]elicitMappedQuestion, 0, count)}
	wireQuestions := make([]map[string]any, 0, count)
	for i := 1; i <= count; i++ {
		q, wireQ, ok := parseAgyQuestionItem(sch.Properties, i)
		if !ok {
			return nil, nil
		}
		mapped.questions = append(mapped.questions, q)
		wireQuestions = append(wireQuestions, wireQ)
	}
	return map[string]any{"questions": wireQuestions}, mapped
}

// countAgyQuestionPairs 校验 properties 严格由连续的 q1..qN（及可选的 qK_other）组成，禁止夹杂未知字段。
func countAgyQuestionPairs(props map[string]elicitProp) int {
	if len(props) == 0 {
		return 0
	}
	count := 0
	for {
		if _, ok := props["q"+strconv.Itoa(count+1)]; !ok {
			break
		}
		count++
	}
	expected := count
	for i := 1; i <= count; i++ {
		if _, ok := props["q"+strconv.Itoa(i)+"_other"]; ok {
			expected++
		}
	}
	if expected != len(props) {
		return 0
	}
	return count
}

func parseAgyQuestionItem(props map[string]elicitProp, index int) (elicitMappedQuestion, map[string]any, bool) {
	key := "q" + strconv.Itoa(index)
	otherKey := key + "_other"
	prop := props[key]
	title := strings.TrimSpace(prop.Title)
	if title == "" {
		return elicitMappedQuestion{}, nil, false
	}

	rawChoices, multi, ok := elicitPropChoices(prop)
	if !ok {
		return elicitMappedQuestion{}, nil, false
	}
	otherKey, ok = resolveOtherKey(props, otherKey)
	if !ok {
		return elicitMappedQuestion{}, nil, false
	}

	opts, wireOpts, ok := mapElicitChoices(rawChoices)
	if !ok {
		return elicitMappedQuestion{}, nil, false
	}
	q := elicitMappedQuestion{
		key:      key,
		otherKey: otherKey,
		question: title,
		multi:    multi,
		options:  opts,
	}
	wireQ := map[string]any{
		"question":        title,
		"options":         wireOpts,
		"is_multi_select": multi,
	}
	return q, wireQ, true
}

func elicitPropChoices(prop elicitProp) ([]elicitChoice, bool, bool) {
	switch prop.Type {
	case "string", "":
		return prop.OneOf, false, len(prop.OneOf) > 0
	case "array":
		if prop.Items == nil || len(prop.Items.OneOf) == 0 {
			return nil, false, false
		}
		return prop.Items.OneOf, true, true
	default:
		return nil, false, false
	}
}

func resolveOtherKey(props map[string]elicitProp, otherKey string) (string, bool) {
	otherProp, hasOther := props[otherKey]
	if !hasOther {
		return "", true
	}
	if otherProp.Type != "" && otherProp.Type != "string" {
		return "", false
	}
	return otherKey, true
}

func mapElicitChoices(raw []elicitChoice) ([]elicitMappedOption, []string, bool) {
	opts := make([]elicitMappedOption, 0, len(raw))
	wireOpts := make([]string, 0, len(raw))
	for _, c := range raw {
		if c.Const == "" || strings.TrimSpace(c.Title) == "" {
			return nil, nil, false
		}
		opts = append(opts, elicitMappedOption{constVal: c.Const, label: c.Title})
		wireOpts = append(wireOpts, c.Title)
	}
	return opts, wireOpts, true
}

// buildContent 将客户端 ask_question 回传的 updatedInput.answers 映射回 ACP elicitation content。
func (m *elicitQuestionMap) buildContent(updatedInput json.RawMessage) map[string]any {
	var in struct {
		Answers map[string]string `json:"answers"`
	}
	_ = json.Unmarshal(updatedInput, &in)
	content := make(map[string]any, len(m.questions))
	for _, q := range m.questions {
		ans := strings.TrimSpace(in.Answers[q.question])
		if ans == "" {
			continue
		}
		if !q.multi {
			fillSingleElicitAnswer(content, q, ans)
			continue
		}
		fillMultiElicitAnswer(content, q, ans)
	}
	return content
}

func fillSingleElicitAnswer(content map[string]any, q elicitMappedQuestion, ans string) {
	for _, o := range q.options {
		if ans == o.label {
			content[q.key] = o.constVal
			return
		}
	}
	if q.otherKey != "" {
		content[q.otherKey] = ans
	}
}

func fillMultiElicitAnswer(content map[string]any, q elicitMappedQuestion, ans string) {
	// 客户端按选项顺序用 ", " 拼接，自由输入排在末尾，逐项前缀剥离避免误切选项正文里的逗号。
	rem := ans
	var picked []string
	for _, o := range q.options {
		if rem == o.label {
			picked = append(picked, o.constVal)
			rem = ""
			break
		}
		if strings.HasPrefix(rem, o.label+", ") {
			picked = append(picked, o.constVal)
			rem = strings.TrimPrefix(rem, o.label+", ")
		}
	}
	if len(picked) > 0 {
		content[q.key] = picked
	}
	if other := strings.TrimSpace(rem); other != "" && q.otherKey != "" {
		content[q.otherKey] = other
	}
}
