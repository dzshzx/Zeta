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
	c := m.byKeyLocked(r.Key)
	m.mu.Unlock()
	if c == nil {
		return nil, errGone
	}
	lang := cmp.Or(strings.TrimSpace(r.Lang), m.deps.Coord.langOf(client))
	v, err := c.Call(func() (any, error) {
		return c.toolDetailText(r.StepID, r.SubagentID, r.PromptID, lang)
	})
	if err != nil {
		return nil, err
	}
	d := v.(toolDetail)
	if d.preview != "" {
		result := d.preview
		if match := savedMCP.FindStringSubmatch(d.preview); match != nil {
			file := c.deps.Store.sessionFile(d.session)
			if full := mcpFullResult(file, match[1], match[2]); full != "" {
				result = match[1] + "\n\n" + full
			}
		}
		if d.text != "" {
			d.text += "\n\n"
		}
		d.text += result
	}
	return toolDetailReply{Text: d.text}, nil
}

type toolDetail struct {
	text, preview, session string
}

func (c *Conversation) toolDetailText(stepID, subagentID, promptID, lang string) (toolDetail, error) {
	if promptID != "" {
		p := c.findPrompt(promptID, prompt.KindPermission)
		if p == nil {
			return toolDetail{}, errNoPrompt
		}
		return toolDetail{text: transcript.PresentTool(p.ToolName, p.Input, lang).Detail}, nil
	}
	if stepID == "" {
		return toolDetail{}, errors.New("缺 step_id 或 prompt_id")
	}
	if subagentID != "" {
		text, err := c.subagentToolDetail(subagentID, stepID, lang)
		return toolDetail{text: text}, err
	}
	s, ok := findWorkToolStep(c.r.Items, stepID)
	if !ok {
		return toolDetail{}, errNoToolStep
	}
	d := toolDetail{text: s.Present(lang).StepDetail(s.Name)}
	if c.harness == sessionproto.HarnessClaude && s.ResultInDetail {
		d.preview, d.session = s.Result, c.session
	}
	return d, nil
}

func (c *Conversation) subagentToolDetail(subagentID, stepID, lang string) (string, error) {
	l := c.subagents.resolveLog(subagentID)
	if l == nil {
		return "", errNoToolStep
	}
	if name, input, ok := l.t.findToolStep(stepID); ok {
		return transcript.PresentTool(name, input, lang).StepDetail(name), nil
	}
	if s, ok := findWorkToolStep(l.t.items(l.running), stepID); ok {
		return s.Present(lang).StepDetail(s.Name), nil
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
