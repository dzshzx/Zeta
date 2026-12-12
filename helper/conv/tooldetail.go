package conv

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

var errNoToolStep = locales.Err("errNoToolDetail")

type toolDetailReply struct {
	Text string `json:"text"`
}

// toolDetail 答 conv.tool_detail：按对话 key 取出主对话、子代理步骤或待确认请求的完整展开详情文本。
// 不要求连接拿着该对话，走大块连接取详情，避免大参数步骤或完整文件内容堵塞推送流。
func (m *Manager) toolDetail(client int, r request) (any, error) {
	m.mu.Lock()
	c := m.byKey(r.Key)
	m.mu.Unlock()
	if c == nil {
		return nil, errGone
	}
	lang := cmp.Or(strings.TrimSpace(r.Lang), m.deps.Coord.langOf(client))
	var file, preview string
	v, err := c.Call(func() (any, error) {
		text, err := c.toolDetailText(r.StepID, r.SubagentID, r.PromptID, lang)
		if err != nil {
			return nil, err
		}
		if r.SubagentID == "" && r.PromptID == "" && c.harness == sessionproto.HarnessClaude {
			if s, ok := findWorkToolStep(c.r.Items, r.StepID); ok && s.ResultInDetail {
				preview = s.Result
				if savedMCP.MatchString(preview) {
					file = c.deps.Store.sessionFile(c.session)
				}
			}
		}
		return toolDetailReply{Text: text}, nil
	})
	if err != nil {
		return nil, err
	}
	if preview != "" {
		result := preview
		if file != "" {
			if full := mcpFullResult(file, preview); full != "" {
				result = savedMCP.FindStringSubmatch(preview)[1] + "\n\n" + full
			}
		}
		detail := v.(toolDetailReply)
		if detail.Text != "" {
			detail.Text += "\n\n"
		}
		detail.Text += result
		return detail, nil
	}
	return v, nil
}

func (c *Conversation) toolDetailText(stepID, subagentID, promptID, lang string) (string, error) {
	if promptID != "" {
		p := c.findPrompt(promptID, prompt.KindPermission)
		if p == nil {
			return "", errNoPrompt
		}
		return transcript.PresentTool(p.ToolName, p.Input, lang).Detail, nil
	}
	if stepID == "" {
		return "", errors.New("缺 step_id 或 prompt_id")
	}
	if subagentID != "" {
		return c.subagentToolDetail(subagentID, stepID, lang)
	}
	if s, ok := findWorkToolStep(c.r.Items, stepID); ok {
		return s.Present(lang).Detail, nil
	}
	return "", errNoToolStep
}

func (c *Conversation) subagentToolDetail(subagentID, stepID, lang string) (string, error) {
	l := c.subagents.resolveLog(subagentID)
	if l == nil {
		return "", errNoToolStep
	}
	if name, input, ok := l.t.findToolStep(stepID); ok {
		return transcript.PresentTool(name, input, lang).Detail, nil
	}
	if s, ok := findWorkToolStep(l.t.items(l.running), stepID); ok {
		return s.Present(lang).Detail, nil
	}
	return "", errNoToolStep
}

func findWorkToolStep(list []*transcript.Item, stepID string) (*transcript.Step, bool) {
	for _, it := range slices.Backward(list) {
		if it.Kind != transcript.KindWork {
			continue
		}
		for _, s := range slices.Backward(it.Steps) {
			if s.Kind == transcript.StepTool && s.ID == stepID {
				return s, true
			}
		}
	}
	return nil, false
}
