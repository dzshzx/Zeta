package tasks

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const maxWorkflowAgents = 512

// WorkflowItem 是 Claude Code 的 workflow_progress 里的一项：一个阶段（Type 是 workflow_phase）或一个子代理（workflow_agent）。
// 同一份清单有两处：运行中随 task_progress 整份推来；结束后写进会话目录的 workflows/<运行号>.json（2.1.345 实测）。
type WorkflowItem struct {
	Type  string `json:"type"`
	Index *int   `json:"index"`
	// Title 是阶段的名字。
	Title string `json:"title"`

	Label      string `json:"label"`
	PhaseIndex *int   `json:"phaseIndex"`
	PhaseTitle string `json:"phaseTitle"`
	// AgentID 在子代理真正开始后才有，排队时没有。
	AgentID string `json:"agentId"`
	Model   string `json:"model"`
	// State：start（StartedAt 为 0 时还在排队）、progress、done、error。
	State          string `json:"state"`
	StartedAt      int64  `json:"startedAt"`
	LastProgressAt int64  `json:"lastProgressAt"`
	DurationMs     int64  `json:"durationMs"`
	ToolCalls      int    `json:"toolCalls"`
	Tokens         int64  `json:"tokens"`
	ResultPreview  string `json:"resultPreview"`
	Error          string `json:"error"`
}

const (
	workflowPhaseItem = "workflow_phase"
	workflowAgentItem = "workflow_agent"
)

// IsAgent：这一项是子代理。
func (i WorkflowItem) IsAgent() bool { return i.Type == workflowAgentItem }

func (i WorkflowItem) order() int {
	if i.Index == nil {
		return math.MaxInt
	}
	return *i.Index
}

// 同名阶段不能靠名称猜序号，只有能唯一确定的才补齐。
func workflowIndices(items []WorkflowItem) map[string]*int {
	indices := map[string]*int{}
	for _, it := range items {
		index, title := it.PhaseIndex, it.PhaseTitle
		if it.Type == workflowPhaseItem {
			index, title = it.Index, it.Title
		} else if !it.IsAgent() {
			continue
		}
		if index == nil || title == "" {
			continue
		}
		if prev, ok := indices[title]; !ok {
			indices[title] = index
		} else if prev != nil && *prev != *index {
			indices[title] = nil
		}
	}
	return indices
}

// WorkflowOf 把进度清单归成各阶段的计数；name 是工作流的名字。
func WorkflowOf(name string, items []WorkflowItem) *sessionproto.Workflow {
	w := &sessionproto.Workflow{Name: name, Phases: []sessionproto.WorkflowPhase{}}
	at := map[string]int{}
	indices := workflowIndices(items)
	phase := func(index *int, title string) *sessionproto.WorkflowPhase {
		key := "name:" + title
		if index = cmp.Or(index, indices[title]); index != nil {
			key = strconv.Itoa(*index)
		}
		i, ok := at[key]
		if !ok {
			i = len(w.Phases)
			at[key] = i
			w.Phases = append(w.Phases, sessionproto.WorkflowPhase{Key: key, Title: title})
		}
		return &w.Phases[i]
	}
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b WorkflowItem) int { return cmp.Compare(a.order(), b.order()) })
	for _, it := range items {
		if it.Type == workflowPhaseItem {
			phase(it.Index, it.Title)
		}
	}
	for _, it := range items {
		if !it.IsAgent() {
			continue
		}
		p := phase(it.PhaseIndex, it.PhaseTitle)
		p.Total++
		if it.AgentID != "" {
			p.AgentIDs = append(p.AgentIDs, it.AgentID)
		}
		w.Tokens += it.Tokens
		switch {
		case it.State == "done":
			p.Done++
		case it.State == "error":
			p.Failed++
		case it.StartedAt == 0:
			p.Queued = append(p.Queued, it.Label)
		default:
			p.Running++
		}
	}
	return w
}

// WorkflowAgentLabel 是工作流子代理 agentID 的名字（脚本里给的 label）；不是工作流派出的、或没有名字时为空。
func (b *Board) WorkflowAgentLabel(agentID string) string {
	label, _ := b.workflowAgents.get(agentID)
	return label
}
