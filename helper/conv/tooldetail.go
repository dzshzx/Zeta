package conv

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

const (
	// fullToolDetailMaxBytes 与 fullToolDetailMaxLines 是 conv.tool_detail(full=true) 的硬护栏（256 KiB / 2000 行）。
	fullToolDetailMaxBytes = 256 << 10
	fullToolDetailMaxLines = 2000
)

var errNoToolStep = locales.Err("errNoToolDetail")

type toolDetailReply struct {
	Text string `json:"text"`
	// Head 是 Text 里排在结果前面的那段（命令、参数），没接结果时为空；客户端据此把两段分开画。
	Head string `json:"head,omitempty"`
	// Result 是纯工具输出正文，不与 Head 混拼；无结果时为空。
	Result           string                       `json:"result,omitempty"`
	FileActivityView *transcript.FileActivityView `json:"file_activity_view,omitempty"`
	Diff             *transcript.Diff             `json:"diff,omitempty"`
	Truncated        bool                         `json:"truncated,omitempty"`
	TotalLines       int                          `json:"total_lines,omitempty"`
	TotalBytes       int                          `json:"total_bytes,omitempty"`
}

// toolDetail 答 conv.tool_detail：按对话 key 取出主对话、子代理步骤或待确认请求的完整展开详情文本（及按需延迟的 Diff）。
// 不要求连接拿着该对话，走大块连接取详情，避免大参数步骤、长结果或大 Diff 堵塞推送流。
// full=true 时施加 256 KiB / 2000 行硬护栏，并在历史结果被截断时按需回读远端原始 JSONL 会话记录。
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
	resultOut := ""
	var view *transcript.FileActivityView
	var truncated bool
	var totalLines, totalBytes int
	if d.preview != "" || (r.Full && d.stepID != "" && d.allowDiskFull) {
		result := d.preview
		diskRead := false
		if r.Full && d.stepID != "" && d.allowDiskFull && c.deps.Store.FullToolResult != nil {
			if strings.HasSuffix(result, fsutil.TruncMark) || result == "" {
				file := cmp.Or(d.sessionFile, c.deps.Store.sessionFile(d.session))
				if file != "" {
					if fullText, lines, bytesCount, trunc, found, ferr := c.deps.Store.FullToolResult(file, d.stepID, fullToolDetailMaxBytes, fullToolDetailMaxLines); ferr == nil && found {
						if fullText != "" || result == "" {
							result = fullText
							totalLines = lines
							totalBytes = bytesCount
							truncated = trunc
							diskRead = true
						}
					}
				}
			}
		}
		expandedMCP := false
		if d.expandMCP {
			if match := savedMCP.FindStringSubmatch(result); match != nil {
				file := cmp.Or(d.sessionFile, c.deps.Store.sessionFile(d.session))
				if full := mcpFullResult(file, match[1], match[2]); full != "" {
					result = match[1] + "\n\n" + full
					expandedMCP = true
				}
			}
		}
		if r.Full && (!diskRead || expandedMCP) {
			var trunc bool
			result, totalLines, totalBytes, trunc = fsutil.ClipFullDetail(result, fullToolDetailMaxBytes, fullToolDetailMaxLines)
			truncated = truncated || trunc
		}
		if diskRead {
			if d.upstreamTruncated {
				truncated = true
			}
		} else if d.fileTruncated {
			truncated = true
		}
		if result != "" {
			head = d.text
			resultOut = result
			if d.text != "" {
				d.text += "\n\n"
			}
			d.text += result
			if d.fileKind != "" && !d.failed {
				view = transcript.ParseFileActivityView(d.fileKind, result, d.startLine, !r.Full)
			}
		}
	}
	if d.fileKind != "" && !d.failed && d.allowDiskFull && view == nil && resultOut == "" {
		view = &transcript.FileActivityView{Kind: d.fileKind, Empty: true}
	}
	return toolDetailReply{
		Text:             d.text,
		Head:             head,
		Result:           resultOut,
		FileActivityView: view,
		Diff:             d.diff,
		Truncated:        truncated,
		TotalLines:       totalLines,
		TotalBytes:       totalBytes,
	}, nil
}

type toolDetail struct {
	text, preview, session, sessionFile, stepID                        string
	expandMCP, allowDiskFull, fileTruncated, upstreamTruncated, failed bool
	fileKind                                                           transcript.FileActivityKind
	startLine                                                          int
	diff                                                               *transcript.Diff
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
	return stepToolDetailFor(s, c.harness, c.session, cmp.Or(c.file, c.earlierFile), lang)
}

func stepToolDetailFor(s *transcript.Step, harness, session, sessionFile, lang string) toolDetail {
	d := toolDetail{
		text:              s.Present(lang).StepDetail(s.Name),
		diff:              cloneDiff(s.Diff),
		stepID:            s.ID,
		session:           session,
		sessionFile:       sessionFile,
		allowDiskFull:     s.Status != transcript.ToolRunning && s.ResultCode == "",
		fileTruncated:     s.FileActivity != nil && s.FileActivity.Truncated,
		upstreamTruncated: s.UpstreamTruncated(),
		failed:            s.Status == transcript.ToolFailed,
	}
	if s.FileActivity != nil {
		d.fileKind = s.FileActivity.Kind
		d.startLine = s.FileActivity.StartLine
	}
	if s.Result != "" && s.ResultCode == "" && s.Status != transcript.ToolRunning {
		d.preview = s.Result
		if harness == sessionproto.HarnessClaude && s.ResultInDetail {
			d.expandMCP = true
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
		return stepToolDetailFor(s, c.harness, "", l.t.file, lang), nil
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
