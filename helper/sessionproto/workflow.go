package sessionproto

import "slices"

// Workflow 是一次工作流（Claude Code 的 Workflow 工具）的总进度：按脚本里声明的先后列出各阶段，还没开始的也在内。只读，换新时整个换掉。
type Workflow struct {
	Name string `json:"name,omitempty"`
	// Tokens 是各子代理用量之和（Claude Code 自己的口径：各自最后一条消息的上下文大小）。
	Tokens int64           `json:"tokens,omitempty"`
	Phases []WorkflowPhase `json:"phases"`
}

// WorkflowPhase 是一个阶段里子代理的计数；Total 是已经派出的（含排队的），脚本后面还会不会再派不知道。
// Title 为空的那一组是脚本里没归到阶段的子代理。
type WorkflowPhase struct {
	// Key 优先用脚本里的阶段序号（包括 0），缺序号时按名称归组。AgentIDs 用来区分同名阶段的成员。
	Key      string   `json:"key,omitempty"`
	AgentIDs []string `json:"agentIds,omitempty"`
	Title    string   `json:"title"`
	Total    int      `json:"total"`
	Running  int      `json:"running,omitempty"`
	Done     int      `json:"done,omitempty"`
	Failed   int      `json:"failed,omitempty"`
	// Queued 是排到了还没开始的子代理的名字：它们没有编号和记录，别处看不到。
	Queued []string `json:"queued,omitempty"`
}

// SameWorkflow：两份进度一样。
func SameWorkflow(a, b *Workflow) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a == b || (a.Name == b.Name && a.Tokens == b.Tokens && slices.EqualFunc(a.Phases, b.Phases, func(x, y WorkflowPhase) bool {
		return x.Key == y.Key && slices.Equal(x.AgentIDs, y.AgentIDs) && x.Title == y.Title && x.Total == y.Total && x.Running == y.Running && x.Done == y.Done && x.Failed == y.Failed && slices.Equal(x.Queued, y.Queued)
	}))
}
