package conv

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

var errNoToolStep = locales.Err("errNoToolDetail")

type toolDetailReply struct {
	Text string `json:"text"`
	// Head 是 Text 里排在结果前面的那段（命令、参数），没接结果时为空；客户端据此把两段分开画。
	Head string           `json:"head,omitempty"`
	Diff *transcript.Diff `json:"diff,omitempty"`
}

// toolDetail 答 conv.tool_detail：按对话 key 取出主对话、子代理步骤或待确认请求的完整展开详情文本（及按需延迟的 Diff）。
// 不要求连接拿着该对话，走大块连接取详情，避免大参数步骤、长结果或大 Diff 堵塞推送流。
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
	head := ""
	if d.preview != "" {
		head = d.text
		result := d.preview
		if d.expandMCP {
			if match := savedMCP.FindStringSubmatch(d.preview); match != nil {
				file := cmp.Or(d.sessionFile, c.deps.Store.sessionFile(d.session))
				if full := mcpFullResult(file, match[1], match[2]); full != "" {
					result = match[1] + "\n\n" + full
				}
			}
		}
		if d.text != "" {
			d.text += "\n\n"
		}
		d.text += result
	}
	return toolDetailReply{Text: d.text, Head: head, Diff: d.diff}, nil
}

type toolDetail struct {
	text, preview, session, sessionFile string
	expandMCP                           bool
	diff                                *transcript.Diff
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
		return c.subagentToolDetail(subagentID, stepID, lang)
	}
	s, ok := findWorkToolStep(c.r.Items, "", stepID)
	if !ok {
		return toolDetail{}, errNoToolStep
	}
	return c.stepToolDetail(s, lang), nil
}

func (c *Conversation) stepToolDetail(s *transcript.Step, lang string) toolDetail {
	return stepToolDetailFor(s, c.harness, c.session, "", lang)
}

func stepToolDetailFor(s *transcript.Step, harness, session, sessionFile, lang string) toolDetail {
	d := toolDetail{
		text: s.Present(lang).StepDetail(s.Name),
		diff: cloneDiff(s.Diff),
	}
	if s.Result != "" && s.ResultCode == "" && s.Status != transcript.ToolRunning {
		d.preview = s.Result
		if harness == sessionproto.HarnessClaude && s.ResultInDetail {
			d.expandMCP, d.session, d.sessionFile = true, session, sessionFile
		}
	} else if s.Result == "" && s.ResultCode == "" && s.Status == transcript.ToolFailed && s.ExitCode != nil && *s.ExitCode != 0 {
		d.preview = locales.In(lang).StepShellNoOutputExit(strconv.Itoa(*s.ExitCode))
	}
	return d
}

func cloneDiff(d *transcript.Diff) *transcript.Diff {
	if d == nil {
		return nil
	}
	cp := *d
	cp.Hunks = slices.Clone(d.Hunks)
	return &cp
}

func (c *Conversation) subagentToolDetail(subagentID, stepID, lang string) (toolDetail, error) {
	l := c.subagents.resolveLog(subagentID)
	if l == nil {
		return toolDetail{}, errNoToolStep
	}
	if s, ok := findWorkToolStep(l.t.items(l.running), l.t.agentID, stepID); ok {
		if isDelegatedLog(l) {
			harness := ""
			if l.treeNode != nil {
				harness = l.treeNode.Harness
			}
			if harness == "" {
				if target, ok := c.lookupDelegatedSubagent(cmp.Or(l.callID, l.key)); ok {
					harness = target.harness
				}
			}
			return stepToolDetailFor(s, harness, "", l.t.file, lang), nil
		}
		return c.stepToolDetail(s, lang), nil
	}
	if name, input, ok := l.t.findToolStep(stepID); ok {
		return toolDetail{text: transcript.PresentTool(name, input, lang).StepDetail(name)}, nil
	}
	return toolDetail{}, errNoToolStep
}

// 精确匹配优先。子代理的记录可能带有代理前缀，找不到原 ID 时取最新的同名步骤。
func findWorkToolStep(list []*transcript.Item, agentID, stepID string) (*transcript.Step, bool) {
	var fallback *transcript.Step
	want := stripAgentToolPrefix(agentID, stepID)
	for _, it := range slices.Backward(list) {
		if it.Kind != transcript.KindWork {
			continue
		}
		for _, s := range slices.Backward(it.Steps) {
			if s.Kind != transcript.StepTool {
				continue
			}
			if s.ID == stepID {
				return s, true
			}
			if agentID != "" && fallback == nil && stripAgentToolPrefix(agentID, s.ID) == want {
				fallback = s
			}
		}
	}
	return fallback, fallback != nil
}
