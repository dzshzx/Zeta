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
	BackgroundEntryTree  = "tree"
	BackgroundEntrySwarm = "swarm"
	BackgroundEntryTasks = "tasks"
)

// BackgroundStatus 是聊天页「后台与多代理」各入口共用的投影：输入框上方泳道、「⋮」菜单项与抽屉标题都只读它。
// 本机后台虚拟屏只有手机端知道，由端上另行并入（显示与否、总数各加一）。
type BackgroundStatus struct {
	// Active：后台活跃。执行树、工作板或普通后台任务有东西在跑，有根节点在等子代理或工作板，或本轮派出过子代理且本轮未结束。
	// 失败只影响 Tone，不影响 Active。
	Active bool `json:"active"`
	// Running 是正在跑的个数（泳道胶囊上的数字），按代理去重，同 State.ActiveBackgroundCount。
	Running int `json:"running"`
	// Lane 是泳道胶囊上的数字：有在跑的就是 Running；没有时依次取本轮派出的根节点数、在等待的根节点数，不显示「代理 0」。
	Lane int `json:"lane"`
	// Total 是菜单项「后台与多代理 · N」与抽屉标题的 N：执行树节点数 + 工作板成员数 + 普通后台任务数，运行与否都不变口径。
	Total int `json:"total"`
	// HasEntries：对话里有执行树、工作板或普通后台任务，菜单项据此出现。
	HasEntries bool `json:"hasEntries"`
	// AgentsOnly：在跑的或留下的都是代理（执行树、工作板、代理类后台任务），泳道写「代理 N」，否则写「后台 N」。
	AgentsOnly bool `json:"agentsOnly"`
	// Tone 是泳道胶囊颜色：running、warning（在跑且有失败）或 neutral。
	Tone string `json:"tone"`
	// Activity 是泳道「代理 N」后面那句当前在做的事（单行），没有时为空。
	Activity string `json:"activity,omitempty"`
	// Order 是对话里有的几类入口（BackgroundEntry*）从上到下的顺序：按各自最近开始的时刻排，新的在上，不知道时刻的沉底。
	// 端上只按它排，本机后台虚拟屏不是代理，手机端固定放在最后。
	Order []string `json:"order,omitempty"`
}

// BackgroundStatus 按对话状态算出后台状态投影；busy 是本轮是否仍在进行（含中枢这边已知开始、核心状态还没到的那一会儿）。
func (s State) BackgroundStatus(busy bool) BackgroundStatus {
	roots := NonSwarmAgentTreeRoots(s.AgentTree, s.Swarm)
	hasTree := len(roots) > 0
	hasSwarm := hasSwarmBoard(s.Swarm)
	extra := s.ExtraTasks()

	total := 0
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
	lane := cmp.Or(running, dispatched, waiting)
	out := BackgroundStatus{
		Active:     active,
		Running:    running,
		Lane:       lane,
		Total:      total,
		HasEntries: hasTree || hasSwarm || len(extra) > 0,
		AgentsOnly: !hasNonAgentTask(extra),
		Tone:       BackgroundToneNeutral,
		Activity:   s.backgroundActivity(roots, extra),
		Order:      s.backgroundOrder(hasTree, hasSwarm, extra),
	}
	if active {
		out.Tone = BackgroundToneRunning
		if s.hasFailedAgent(roots) {
			out.Tone = BackgroundToneWarning
		}
	}
	return out
}

// BackgroundOrder 同 BackgroundStatus.Order，给只要顺序的桌面端详情轨用。
func (s State) BackgroundOrder() []string {
	return s.backgroundOrder(HasNonSwarmAgentTree(s.AgentTree, s.Swarm), hasSwarmBoard(s.Swarm), s.ExtraTasks())
}

// hasSwarmBoard 报告协同工作板有东西可看：有成员、多机不支持或读盘出错。
func hasSwarmBoard(sw *coreapi.SwarmState) bool {
	return sw != nil && (len(sw.Members) > 0 || sw.RemoteUnsupported || sw.ReadError != "")
}

// backgroundOrder 按最近开始的时刻排执行树、工作板与普通后台任务三类入口，新的在上；时刻相同时保持执行树、工作板、后台任务的先后。
func (s State) backgroundOrder(hasTree, hasSwarm bool, extra []tasks.Task) []string {
	type entry struct {
		kind string
		at   int64
	}
	treeAt, swarmAt := agentTreeLatestStarts(s.AgentTree, s.Swarm)
	var list []entry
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

func hasNonAgentTask(list []tasks.Task) bool {
	for _, t := range list {
		if t.Kind != tasks.KindAgent && t.Type != "local_agent" {
			return true
		}
	}
	return false
}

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
