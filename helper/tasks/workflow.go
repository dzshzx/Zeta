package tasks

import (
	"cmp"
	"slices"
)

// maxWorkflowAgents 是记着名字的工作流子代理最多几个。
const maxWorkflowAgents = 512

// WorkflowItem 是 Claude Code 的 workflow_progress 里的一项：一个阶段（Type 是 workflow_phase）或一个子代理（workflow_agent）。
// 同一份清单有两处：运行中随 task_progress 整份推来；结束后写进会话目录的 workflows/<运行号>.json（2.1.345 实测）。
type WorkflowItem struct {
	Type  string `json:"type"`
	Index int    `json:"index"`
	// Title 是阶段的名字。
	Title string `json:"title"`

	Label      string `json:"label"`
	PhaseIndex int    `json:"phaseIndex"`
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
	ResultPreview  string `json:"resultPreview"`
	Error          string `json:"error"`
}

const (
	workflowPhaseItem = "workflow_phase"
	workflowAgentItem = "workflow_agent"
)

// IsAgent：这一项是子代理。
func (i WorkflowItem) IsAgent() bool { return i.Type == workflowAgentItem }

// Workflow 是一个工作流任务的总进度：按脚本里声明的先后列出各阶段，还没开始的也在内。
type Workflow struct {
	Name   string          `json:"name,omitempty"`
	Phases []WorkflowPhase `json:"phases"`
}

// WorkflowPhase 是一个阶段里子代理的计数；Total 是已经派出的（含排队的），脚本后面还会不会再派不知道。
// Title 为空的那一组是脚本里没归到阶段的子代理。
type WorkflowPhase struct {
	Title   string `json:"title"`
	Total   int    `json:"total"`
	Queued  int    `json:"queued,omitempty"`
	Running int    `json:"running,omitempty"`
	Done    int    `json:"done,omitempty"`
	Failed  int    `json:"failed,omitempty"`
}

// workflowOf 把进度清单归成各阶段的计数。
func workflowOf(name string, items []WorkflowItem) *Workflow {
	w := &Workflow{Name: name}
	at := map[int]int{} // 阶段序号 → 在 Phases 里的下标
	phase := func(index int, title string) *WorkflowPhase {
		i, ok := at[index]
		if !ok {
			i = len(w.Phases)
			at[index] = i
			w.Phases = append(w.Phases, WorkflowPhase{Title: title})
		}
		return &w.Phases[i]
	}
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b WorkflowItem) int { return cmp.Compare(a.Index, b.Index) })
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
		switch {
		case it.State == "done":
			p.Done++
		case it.State == "error":
			p.Failed++
		case it.StartedAt == 0:
			p.Queued++
		default:
			p.Running++
		}
	}
	return w
}

func sameWorkflow(a, b *Workflow) bool {
	return a == b || (a != nil && b != nil && a.Name == b.Name && slices.Equal(a.Phases, b.Phases))
}

// WorkflowAgentLabel 是工作流子代理 agentID 的名字（脚本里给的 label）；不是工作流派出的、或没有名字时为空。
func (b *Board) WorkflowAgentLabel(agentID string) string {
	label, _ := b.workflowAgents.get(agentID)
	return label
}
