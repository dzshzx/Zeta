package chat

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

// 后台状态的语义色码（两端按同一套状态色渲染）。
const (
	BackgroundToneRunning = "running"
	BackgroundToneWarning = "warning"
	BackgroundToneNeutral = "neutral"
)

// 「后台与多代理」里的几类入口（BackgroundStatus.Order 的取值）。
const (
	BackgroundEntryWorkflow = "workflow"
	BackgroundEntryTree     = "tree"
	BackgroundEntrySwarm    = "swarm"
	BackgroundEntryTasks    = "tasks"
)

// 在跑的是哪一类（BackgroundStatus.Kind 的取值），决定胶囊上写「工作流 N」「协同 N」「代理 N」还是「后台 N」。
const (
	BackgroundKindWorkflow = "workflow"
	BackgroundKindSwarm    = "swarm"
	BackgroundKindAgents   = "agents"
	BackgroundKindMixed    = "mixed" // 有不是代理的后台任务
)

// BackgroundStatus 是聊天页「后台与多代理」各入口共用的投影：输入框上方泳道、「⋮」菜单项与抽屉标题都只读它。
// 本机后台虚拟屏只有手机端知道，由端上另行并入（显示与否、总数各加一）。
type BackgroundStatus struct {
	// Active：后台活跃。执行树、工作板或普通后台任务有东西在跑，有根节点在等子代理或工作板，或本轮派出过子代理且本轮未结束。
	// 失败只影响 Tone，不影响 Active。
	Active bool `json:"active"`
	// Running 是正在跑的个数（桌面端标题栏胶囊上的数字），按代理去重，同 State.ActiveBackgroundCount。
	Running int `json:"running"`
	// Rest 是手机泳道上的数字，不算工作流和协同队伍（它们另有进度条）：有在跑的就是在跑的个数；没有时依次取本轮派出的根节点数、
	// 在等待的根节点数；为 0 时不显示。
	Rest int `json:"rest"`
	// Total 是菜单项「后台与多代理 · N」与抽屉标题的 N：执行树节点数 + 工作板成员数 + 普通后台任务数，运行与否都不变口径。
	Total int `json:"total"`
	// HasEntries：对话里有执行树、工作板或普通后台任务，菜单项据此出现。
	HasEntries bool `json:"hasEntries"`
	// AgentsOnly：除工作流和协同队伍外都是代理（执行树、代理类后台任务），泳道写「代理 N」，否则写「后台 N」；有在跑的时只看在跑的，同 Rest。
	AgentsOnly bool `json:"agentsOnly"`
	// Kind 是在跑的是哪一类（BackgroundKind*）：只有一类时写那一类，混着时看在跑的里有没有不是代理的，写代理或后台。
	Kind string `json:"kind"`
	// Tone 是泳道胶囊颜色：running、warning（在跑且有失败）或 neutral。
	Tone string `json:"tone"`
	// Activity 是泳道「代理 N」后面那句当前在做的事（单行），没有时为空。
	Activity string `json:"activity,omitempty"`
	// Order 是对话里有的几类入口（BackgroundEntry*）从上到下的顺序：按各自最近开始的时刻排，新的在上，不知道时刻的沉底。
	// 端上只按它排，本机后台虚拟屏不是代理，手机端固定放在最后。
	Order []string `json:"order,omitempty"`
	// Extra 是要单独列出的普通后台任务的 ID，同 State.ExtraTasks。
	Extra []string `json:"extra,omitempty"`
}

// BackgroundStatus 按对话状态算出后台状态投影；busy 是本轮是否仍在进行（含中枢这边已知开始、核心状态还没到的那一会儿）。
func (s State) BackgroundStatus(busy bool) BackgroundStatus {
	roots := NonSwarmAgentTreeRoots(s.AgentTree, s.Swarm)
	hasTree := len(roots) > 0
	hasSwarm := HasSwarmBoard(s.Swarm)
	extra := s.ExtraTasks()

	total, workflows := 0, 0
	s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) {
		workflows++
		n := 0
		if _, p := s.workflowLive(r, t); p != nil {
			for _, ph := range p.Phases {
				n += ph.Total
			}
		}
		total += max(n, 1)
	})
	if hasTree {
		total += max(s.AgentTree.TotalNodes, len(roots))
	}
	if s.Swarm != nil {
		total += max(len(s.Swarm.Members), s.Swarm.WorkingCount)
	}
	total += len(extra)

	running := s.ActiveBackgroundCount()
	dispatched := 0
	if busy {
		dispatched = s.dispatchedThisTurn(roots)
	}
	waiting := s.waitingRoots(roots)
	active := running > 0 || dispatched > 0 || waiting > 0
	restActive := s.restActive(extra)
	rest := cmp.Or(restActive, dispatched, waiting)
	out := BackgroundStatus{
		Active:     active,
		Running:    running,
		Rest:       rest,
		Total:      total,
		HasEntries: workflows > 0 || hasTree || hasSwarm || len(extra) > 0,
		AgentsOnly: !slices.ContainsFunc(extra, func(t tasks.Task) bool { return isNonAgentTask(t) && (restActive == 0 || t.Running()) }),
		Kind:       s.backgroundKind(restActive, extra),
		Tone:       BackgroundToneNeutral,
		Activity:   s.backgroundActivity(roots, extra),
		Order:      s.BackgroundOrder(hasTree, hasSwarm, extra),
	}
	for _, t := range extra {
		out.Extra = append(out.Extra, t.ID)
	}
	if active {
		out.Tone = BackgroundToneRunning
		if s.hasFailedAgent(roots) {
			out.Tone = BackgroundToneWarning
		}
	}
	return out
}

// RestActive 是工作流和协同队伍以外在跑的个数。
func (s State) RestActive() int { return s.restActive(s.ExtraTasks()) }

// restActive 是 ActiveBackgroundCount 去掉工作流和协同队伍以后的数，extra 是 ExtraTasks。
func (s State) restActive(extra []tasks.Task) int {
	rest := State{Process: s.Process, Tasks: extra}
	if s.AgentTree != nil {
		rest.AgentTree = &coreapi.AgentTreeState{Roots: s.AgentTree.Roots, ActiveCount: s.AgentTree.ActiveCount}
	}
	return rest.ActiveBackgroundCount()
}

// backgroundKind 是在跑的是哪一类，rest 是工作流和协同队伍以外在跑的个数。
func (s State) backgroundKind(rest int, extra []tasks.Task) string {
	workflow := s.workflowsActive() > 0
	swarm := s.Process && s.Swarm != nil && s.Swarm.WorkingCount > 0
	switch {
	case workflow && !swarm && rest == 0:
		return BackgroundKindWorkflow
	case swarm && !workflow && rest == 0:
		return BackgroundKindSwarm
	case slices.ContainsFunc(extra, func(t tasks.Task) bool { return t.Running() && isNonAgentTask(t) }):
		return BackgroundKindMixed
	}
	return BackgroundKindAgents
}

// HasSwarmBoard 报告协同工作板有东西可看：有成员、多机不支持或读盘出错（错误只有空白不算）。
func HasSwarmBoard(sw *coreapi.SwarmState) bool {
	return sw != nil && (len(sw.Members) > 0 || sw.RemoteUnsupported || strings.TrimSpace(sw.ReadError) != "")
}

// BackgroundOrder 按最近开始的时刻排工作流、执行树、工作板与普通后台任务几类入口（即 BackgroundStatus.Order），新的在上；
// 时刻相同时保持这里的先后。后三类入口有没有由调用方算好传进来，桌面端详情轨每帧画时不必再算一遍。
func (s State) BackgroundOrder(hasTree, hasSwarm bool, extra []tasks.Task) []string {
	type entry struct {
		kind string
		at   int64
	}
	treeAt, swarmAt := agentTreeLatestStarts(s.AgentTree, s.Swarm)
	var list []entry
	var workflowAt int64 = -1
	s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) {
		at := r.StartedAt
		if t != nil {
			at = cmp.Or(at, t.StartedAt)
		}
		workflowAt = max(workflowAt, at)
	})
	if workflowAt >= 0 {
		list = append(list, entry{BackgroundEntryWorkflow, workflowAt})
	}
	if hasTree {
		list = append(list, entry{BackgroundEntryTree, treeAt})
	}
	if hasSwarm {
		list = append(list, entry{BackgroundEntrySwarm, swarmAt})
	}
	if len(extra) > 0 {
		var at int64
		for _, t := range extra {
			at = max(at, t.StartedAt)
		}
		list = append(list, entry{BackgroundEntryTasks, at})
	}
	slices.SortStableFunc(list, func(a, b entry) int { return cmp.Compare(b.at, a.at) })
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.kind
	}
	return out
}

// dispatchedThisTurn 数本轮派出的根节点：开始时刻不早于核心给的本轮开始时刻（同一台主机的时钟，各自取自工具记录与核心）。
// 比较按秒取整，因为 Antigravity 的记录只精确到秒。只认核心报的忙碌：中枢自己先知道本轮开始、核心状态还没到时，
// 手上的开始时刻可能还是上一轮的。核心不知道本轮何时开始（接回进程）时为 0。
func (s State) dispatchedThisTurn(roots []coreapi.AgentTreeRootSummary) int {
	if !s.Busy || s.TurnStartedAt <= 0 {
		return 0
	}
	from := s.TurnStartedAt - s.TurnStartedAt%1000
	n := 0
	for _, r := range roots {
		if r.StartedAt >= from {
			n++
		}
	}
	return n
}

// waitingRoots 数进程在世时处于等待（等子代理、等工作板）的根节点：它们没在跑，但这一摊活还没完。
func (s State) waitingRoots(roots []coreapi.AgentTreeRootSummary) int {
	if !s.Process {
		return 0
	}
	n := 0
	for _, r := range roots {
		if r.Status == sessionproto.AgentNodeWaiting {
			n++
		}
	}
	return n
}

func isNonAgentTask(t tasks.Task) bool { return t.Kind != tasks.KindAgent && t.Type != "local_agent" }

// backgroundActivity 取泳道那句当前在做的事：运行中的执行树根节点进度（最新的在前）优先，其次运行中的普通后台任务。
func (s State) backgroundActivity(roots []coreapi.AgentTreeRootSummary, extra []tasks.Task) string {
	if s.Process {
		for _, r := range roots {
			if r.ActiveCount == 0 && r.Status != sessionproto.AgentNodeRunning {
				continue
			}
			name := tasks.SingleLine(cmp.Or(r.Role, r.Label))
			act := tasks.SingleLine(r.Activity)
			switch {
			case name != "" && act != "" && act != name:
				return name + " · " + act
			case name != "":
				return name
			case act != "":
				return act
			}
		}
	}
	for _, t := range extra {
		if t.Running() {
			if txt := tasks.SingleLine(cmp.Or(t.Progress, t.Description, t.Command)); txt != "" {
				return txt
			}
		}
	}
	return ""
}

// hasFailedAgent 报告执行树或工作板里有失败节点/出错成员（只用于着色）。
func (s State) hasFailedAgent(roots []coreapi.AgentTreeRootSummary) bool {
	if s.Swarm != nil && s.Swarm.AlertCount > 0 {
		return true
	}
	if len(roots) > 0 && s.AgentTree.AlertCount > 0 {
		return true
	}
	for _, r := range roots {
		if strings.EqualFold(r.Status, sessionproto.AgentNodeFailed) {
			return true
		}
	}
	return false
}

// Background 是此刻的「后台与多代理」状态投影。
func (c *Conversation) Background() BackgroundStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.backgroundLocked()
}

func (c *Conversation) backgroundLocked() BackgroundStatus {
	return c.state.BackgroundStatus(c.state.Busy || c.turnRunning)
}
