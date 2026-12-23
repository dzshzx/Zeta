package chat

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/locales"
)

// WorkflowMark 是一次运行、一个阶段或一个子代理的状态图标。
type WorkflowMark string

const (
	WorkflowPending WorkflowMark = "pending" // 还没开始、在排队，或到最后也没跑
	WorkflowRunning WorkflowMark = "running"
	WorkflowDone    WorkflowMark = "done"
	WorkflowFailed  WorkflowMark = "failed"
	WorkflowStopped WorkflowMark = "stopped" // 没做完就被停了
)

// Text 是状态的说法（「运行中」「已完成」「失败」「已停止」）；没开始的各处说法不同，这里为空。
func (m WorkflowMark) Text(lang string) string {
	msgs := locales.In(lang)
	switch m {
	case WorkflowRunning:
		return msgs.AgentTreeStatusRunning()
	case WorkflowDone:
		return msgs.AgentTreeStatusCompleted()
	case WorkflowFailed:
		return msgs.WorkflowFailed()
	case WorkflowStopped:
		return msgs.AgentTreeStatusStopped()
	}
	return ""
}

// WorkflowRun 是一次工作流的进度。
type WorkflowRun struct {
	ID string `json:"id"`
	// Title 是发起时写的说明，Name 是脚本里的名字（和 Title 一样时为空）。
	Title string       `json:"title"`
	Name  string       `json:"name,omitempty"`
	Mark  WorkflowMark `json:"mark"`
	// Stopping：已叫停、还没停下。
	Stopping bool `json:"stopping,omitempty"`
	// StartedAt、EndedAt 是主机 Unix 毫秒，EndedAt 还在跑时为 0；用时由界面按它们走字。
	StartedAt int64 `json:"startedAt,omitempty"`
	EndedAt   int64 `json:"endedAt,omitempty"`
	WorkflowCount
	// Summary 是运行中和失败的个数（「2 个运行中」），Failures 是其中要用红字写的那半句（「1 个失败」）。
	Summary  string `json:"summary,omitempty"`
	Failures string `json:"failures,omitempty"`
	// Tokens 是「共 715K Token」，不知道时为空。
	Tokens string `json:"tokens,omitempty"`
	// Record 是聊天里那行记录行尾的字：「进行中」，或结束后的「11 个子代理 · 1 个失败 · 5 分 20 秒」。
	Record string `json:"record"`
	// Now 是列表里那一行的字：在跑时是正在做的阶段和进度（「审查 3/6」），不知道在哪个阶段或结束后同 Record。
	Now string `json:"now"`
	// Phases 按脚本里的先后；Current 是正在做的那个的下标，没有时为 -1。
	Phases  []WorkflowPhase `json:"phases"`
	Current int             `json:"current"`
	harness string
}

func (r WorkflowRun) Running() bool { return r.Mark == WorkflowRunning }

// WorkflowCount 是一组子代理的计数：Ended 是已结束的（含失败的），Active 是正在运行的，Total 是已经派出的（含排队的）。进度条按它们画。
type WorkflowCount struct {
	Ended  int `json:"ended"`
	Failed int `json:"failed"`
	Active int `json:"active,omitempty"`
	Total  int `json:"total"`
}

// WorkflowPhase 是一个阶段。
type WorkflowPhase struct {
	Key      string `json:"key"`
	agentIDs []string
	Title    string       `json:"title"`
	Mark     WorkflowMark `json:"mark"`
	WorkflowCount
	// Progress 是「3/6」或「未开始」。
	Progress string `json:"progress"`
	// Expanded 是在页面上一开始要不要展开：正在做的，或结束后有失败的、只有一个的。
	Expanded bool `json:"expanded,omitempty"`
	queued   []string
}

// WorkflowRuns 是对话里的各次工作流，新的在前。
func (s State) WorkflowRuns(lang string) []WorkflowRun {
	var out []WorkflowRun
	s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) { out = append(out, s.workflowRun(r, t, lang)) })
	slices.SortStableFunc(out, func(a, b WorkflowRun) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	return out
}

func (s State) eachWorkflow(fn func(r coreapi.WorkflowRunSummary, t *tasks.Task)) {
	var runs []coreapi.WorkflowRunSummary
	if s.AgentTree != nil {
		runs = s.AgentTree.Workflows
	}
	// 以运行记录为准，同 ID 的任务取首条。剩余任务仍按原顺序列出。
	var byID map[string]*tasks.Task
	if len(runs) != 0 && len(s.Tasks) != 0 {
		byID = make(map[string]*tasks.Task, len(runs))
		for _, r := range runs {
			byID[r.ID] = nil
		}
		for i := range s.Tasks {
			t := &s.Tasks[i]
			if prev, ok := byID[t.ID]; ok && prev == nil {
				byID[t.ID] = t
			}
		}
	}
	for _, r := range runs {
		fn(r, byID[r.ID])
	}
	for i := range s.Tasks {
		t := &s.Tasks[i]
		if isWorkflowTask(*t) && byID[t.ID] == nil {
			fn(coreapi.WorkflowRunSummary{}, t)
		}
	}
}

func isWorkflowTask(t tasks.Task) bool { return t.Type == "local_workflow" || t.Workflow != nil }

type workflowStats struct {
	total, running int
	latest         int64
}

func (s State) workflowStats() workflowStats {
	stats := workflowStats{latest: -1}
	s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) {
		at := r.StartedAt
		if t != nil {
			at = cmp.Or(at, t.StartedAt)
		}
		stats.latest = max(stats.latest, at)
		mark, progress := s.workflowLive(r, t)
		total, running := 0, 0
		if progress != nil {
			for _, p := range progress.Phases {
				total += p.Total
				running += p.Running
			}
		}
		stats.total += max(total, 1)
		if mark == WorkflowRunning && (s.Process || t != nil && t.Running()) { // 在终端里跑的不算 Zeta 的后台
			stats.running += max(running, 1)
		}
	})
	return stats
}

func (s State) workflowLive(r coreapi.WorkflowRunSummary, t *tasks.Task) (WorkflowMark, *coreapi.Workflow) {
	if t != nil && (t.Running() || r.EndedAt == 0) {
		progress := t.Workflow
		if progress == nil || len(progress.Phases) == 0 {
			progress = cmp.Or(r.Workflow, progress)
		}
		switch t.State {
		case tasks.StateRunning:
			return WorkflowRunning, progress
		case tasks.StateCompleted:
			return WorkflowDone, progress
		case tasks.StateFailed:
			return WorkflowFailed, progress
		}
		return WorkflowStopped, progress
	}
	switch r.Status {
	case sessionproto.AgentNodeCompleted:
		return WorkflowDone, r.Workflow
	case sessionproto.AgentNodeFailed:
		return WorkflowFailed, r.Workflow
	case sessionproto.AgentNodeRunning, sessionproto.AgentNodeWaiting:
		if s.SessionAlive() {
			return WorkflowRunning, r.Workflow
		}
	}
	return WorkflowStopped, r.Workflow
}

func workflowID(r coreapi.WorkflowRunSummary, t *tasks.Task) string {
	if t != nil {
		return t.ID
	}
	return r.ID
}

func (s State) workflowRun(r coreapi.WorkflowRunSummary, t *tasks.Task, lang string) WorkflowRun {
	msgs := locales.In(lang)
	mark, progress := s.workflowLive(r, t)
	out := WorkflowRun{ID: workflowID(r, t), Title: r.Title, Mark: mark, StartedAt: r.StartedAt, EndedAt: r.EndedAt, Current: -1, harness: s.Harness}
	if t != nil {
		out.Title = cmp.Or(out.Title, t.Description)
		out.StartedAt = cmp.Or(out.StartedAt, t.StartedAt)
		out.Stopping = t.Stopping && t.Running()
		if t.Running() {
			out.EndedAt = 0
		} else if out.EndedAt == 0 && t.EndedAt != nil {
			out.EndedAt = *t.EndedAt
		}
	}
	if progress == nil {
		progress = &coreapi.Workflow{}
	}
	out.Name = tasks.SingleLine(progress.Name)
	out.Title = cmp.Or(tasks.SingleLine(out.Title), out.Name, msgs.WorkflowUntitled())
	if out.Name == out.Title {
		out.Name = ""
	}
	if progress.Tokens > 0 {
		out.Tokens = msgs.WorkflowTokens(usage.FormatTokens(progress.Tokens))
	}
	out.addPhases(progress.Phases, msgs)
	out.Record = out.record(lang)
	out.Now = out.Record
	if out.Running() && out.Current >= 0 {
		p := out.Phases[out.Current]
		out.Now = p.Title + " " + p.Progress
	}
	return out
}

func (r *WorkflowRun) addPhases(phases []coreapi.WorkflowPhase, msgs locales.Messages) {
	r.Phases = make([]WorkflowPhase, 0, len(phases))
	for i, p := range phases {
		active := 0
		if r.Running() {
			active = p.Running
		}
		v := WorkflowPhase{
			Key:           cmp.Or(p.Key, "name:"+p.Title),
			agentIDs:      p.AgentIDs,
			Title:         cmp.Or(tasks.SingleLine(p.Title), msgs.WorkflowAgentsGroup()),
			WorkflowCount: WorkflowCount{Ended: p.Done + p.Failed, Failed: p.Failed, Active: active, Total: p.Total},
			queued:        p.Queued,
		}
		v.Progress = strconv.Itoa(v.Ended) + "/" + strconv.Itoa(v.Total)
		switch {
		case v.Total == 0:
			v.Mark, v.Progress = WorkflowPending, msgs.WorkflowNotStarted()
			if !r.Running() {
				v.Progress = msgs.WorkflowNotRun()
			}
		case v.Ended < v.Total && r.Running():
			v.Mark = WorkflowRunning
			r.Current = i
		case v.Ended < v.Total:
			v.Mark = WorkflowStopped
		case p.Done == 0:
			v.Mark = WorkflowFailed
		default:
			v.Mark = WorkflowDone
		}
		r.Ended, r.Failed, r.Active, r.Total = r.Ended+v.Ended, r.Failed+v.Failed, r.Active+v.Active, r.Total+v.Total
		r.Phases = append(r.Phases, v)
	}
	if r.Running() && r.Current < 0 {
		r.Current = min(len(r.Phases)-1, 0)
		for i, p := range r.Phases {
			if p.Total > 0 {
				r.Current = i
			}
		}
	}
	for i := range r.Phases {
		p := &r.Phases[i]
		p.Expanded = i == r.Current || (!r.Running() && (p.Failed > 0 || len(r.Phases) == 1))
	}
	if r.Running() && r.Active > 0 {
		r.Summary = msgs.WorkflowRunningCount(r.Active)
	}
	if r.Failed > 0 {
		r.Failures = msgs.WorkflowFailedCount(r.Failed)
	}
}

func (r WorkflowRun) record(lang string) string {
	msgs := locales.In(lang)
	if r.Running() {
		return msgs.RecordOngoing()
	}
	var parts []string
	if r.Mark != WorkflowDone {
		parts = append(parts, r.Mark.Text(lang))
	}
	if detail := r.metrics(lang); detail != "" {
		parts = append(parts, detail)
	}
	return strings.Join(parts, " · ")
}

func (r WorkflowRun) metrics(lang string) string {
	msgs := locales.In(lang)
	var parts []string
	if r.Total > 0 {
		parts = append(parts, msgs.WorkflowAgentCount(r.Total))
	}
	if r.Failures != "" {
		parts = append(parts, r.Failures)
	}
	if r.StartedAt > 0 && r.EndedAt > r.StartedAt {
		parts = append(parts, tasks.FormatElapsedIn(lang, r.EndedAt-r.StartedAt))
	}
	return strings.Join(parts, " · ")
}

// EntrySummary 返回工作流列表行的无状态前缀摘要：
// 运行中有当前阶段时返回「阶段名 进度」（有失败时追加失败计数），其余运行态只返回失败计数或空；
// 结束态返回子代理数、失败数与耗时，避免与行尾状态词重复。
func (r WorkflowRun) EntrySummary(lang string) string {
	if !r.Running() {
		return r.metrics(lang)
	}
	var parts []string
	if r.Current >= 0 {
		parts = append(parts, r.Now)
	}
	if r.Failures != "" {
		parts = append(parts, r.Failures)
	}
	return strings.Join(parts, " · ")
}

// WorkflowPage 是一次工作流的页面：阶段连同各自的子代理，正在做的在最前、展开，做完的随后，没开始的在最后；
// 整个结束以后按脚本里的先后。
type WorkflowPage struct {
	WorkflowRun
	// Loaded：子代理的明细到了；没到时阶段里还没有子代理。
	Loaded bool                `json:"loaded"`
	Groups []WorkflowPageGroup `json:"groups"`
}

// WorkflowPageGroup 是页面上的一个阶段，Elapsed 是做完用了多久。
type WorkflowPageGroup struct {
	WorkflowPhase
	Elapsed string          `json:"elapsed,omitempty"`
	Agents  []WorkflowAgent `json:"agents"`
}

// WorkflowAgent 是页面上的一个子代理：失败的在前，再是在跑的、排队的、做完的、停了的。
type WorkflowAgent struct {
	// ID 用来打开它的完整步骤，还没开始的没有。
	ID    string       `json:"id,omitempty"`
	Label string       `json:"label"`
	Mark  WorkflowMark `json:"mark"`
	// Detail 是正在做的、结果或出错原因；Meta 是「模型 · 用时 · Token」。
	Detail string `json:"detail,omitempty"`
	Meta   string `json:"meta,omitempty"`
	Status string `json:"status"`
}

// WorkflowBoard 是看着的工作流（WorkflowTarget）派出的子代理，Rev 每换一版加一。
type WorkflowBoard struct {
	Loaded bool
	Rev    int
	agents []coreapi.AgentTreeNode
}

// WorkflowBoard 返回工作流 run 最近推来的子代理；没在看着或还没推来时 Loaded 为假。
func (c *Conversation) WorkflowBoard(run string) WorkflowBoard {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, _ := watchedAs[WorkflowBoard](c, WorkflowTarget(run)); b != nil {
		return *b
	}
	return WorkflowBoard{}
}

// followWorkflowsLocked 更新看着的各个工作流页，只动子代理有变化的那几个。
func (c *Conversation) followWorkflowsLocked(workflows []sessionproto.WorkflowNodes) bool {
	changed := false
	for target, val := range c.watched {
		if target.kind != watchWorkflow {
			continue
		}
		next := WorkflowBoard{Loaded: true, Rev: 1}
		if i := slices.IndexFunc(workflows, func(w sessionproto.WorkflowNodes) bool { return w.Run.ID == target.ID }); i >= 0 {
			next.agents = workflows[i].Agents
		}
		if cur, _ := val.(*WorkflowBoard); cur != nil {
			if reflect.DeepEqual(cur.agents, next.agents) {
				continue
			}
			next.Rev = cur.Rev + 1
		}
		c.watched[target] = &next
		changed = true
	}
	if changed {
		c.revs.Workflow++
	}
	return changed
}

// sameWorkflowInputs 报告工作流 id 的页面从两份对话状态里读到的是不是一样。
func sameWorkflowInputs(prev, next State, id string) bool {
	if prev.Harness != next.Harness {
		return false
	}
	read := func(s State) (runs []coreapi.WorkflowRunSummary, listed []tasks.Task) {
		s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) {
			if workflowID(r, t) != id {
				return
			}
			runs = append(runs, r)
			if t != nil {
				listed = append(listed, *t)
			}
		})
		return runs, listed
	}
	prevRuns, prevTasks := read(prev)
	nextRuns, nextTasks := read(next)
	return slices.EqualFunc(prevRuns, nextRuns, coreapi.WorkflowRunSummary.Same) && reflect.DeepEqual(prevTasks, nextTasks)
}

// WorkflowPage 是工作流 id 的页面，board 是它的子代理（要先看着）；没有这次工作流时 ok 为假。
func (s State) WorkflowPage(board WorkflowBoard, id, lang string, modelLists ...[]ModelOption) (page WorkflowPage, ok bool) {
	var selected WorkflowRun
	s.eachWorkflow(func(r coreapi.WorkflowRunSummary, t *tasks.Task) {
		if workflowID(r, t) != id {
			return
		}
		run := s.workflowRun(r, t, lang)
		if !ok || run.StartedAt > selected.StartedAt {
			selected, ok = run, true
		}
	})
	if !ok {
		return WorkflowPage{}, false
	}
	return selected.Page(board, lang, modelLists...), true
}

// Page 是这次工作流的页面，board 是它的子代理（要先看着）。
func (r WorkflowRun) Page(board WorkflowBoard, lang string, modelLists ...[]ModelOption) WorkflowPage {
	out := WorkflowPage{WorkflowRun: r, Loaded: board.Loaded}
	msgs := locales.In(lang)
	byAgent := map[string]int{}
	byTitle := map[string]int{}
	for i, p := range r.Phases {
		for _, id := range p.agentIDs {
			byAgent[id] = i
		}
		if _, ok := byTitle[p.Title]; !ok {
			byTitle[p.Title] = i
		}
	}
	byPhase := make([][]coreapi.AgentTreeNode, len(r.Phases))
	for _, n := range board.agents {
		i, ok := byAgent[n.ID]
		if !ok {
			// 工作流日志可能只有阶段名，成员尚未出现在进度清单里。
			i, ok = byTitle[cmp.Or(tasks.SingleLine(n.Phase), msgs.WorkflowAgentsGroup())]
		}
		if ok {
			byPhase[i] = append(byPhase[i], n)
		}
	}
	for i, p := range r.Phases {
		g := WorkflowPageGroup{WorkflowPhase: p, Agents: []WorkflowAgent{}}
		var from, to int64
		for _, n := range byPhase[i] {
			g.Agents = append(g.Agents, workflowAgentOf(n, r.harness, r.Running(), lang, modelLists...))
			if n.StartedAt > 0 && (from == 0 || n.StartedAt < from) {
				from = n.StartedAt
			}
			to = max(to, n.UpdatedAt)
		}
		if from > 0 && to > from && p.Mark != WorkflowRunning {
			g.Elapsed = tasks.FormatElapsedIn(lang, to-from)
		}
		for _, label := range p.queued {
			status := msgs.WorkflowQueued()
			if !r.Running() {
				status = msgs.WorkflowNotRun()
			}
			g.Agents = append(g.Agents, WorkflowAgent{Label: tasks.SingleLine(label), Mark: WorkflowPending, Status: status})
		}
		slices.SortStableFunc(g.Agents, func(a, b WorkflowAgent) int {
			return cmp.Compare(workflowAgentRank(a.Mark), workflowAgentRank(b.Mark))
		})
		out.Groups = append(out.Groups, g)
	}
	if r.Running() {
		slices.SortStableFunc(out.Groups, func(a, b WorkflowPageGroup) int {
			return cmp.Compare(workflowGroupRank(a), workflowGroupRank(b))
		})
	}
	return out
}

func workflowGroupRank(g WorkflowPageGroup) int {
	switch {
	case g.Expanded:
		return 0
	case g.Mark == WorkflowPending:
		return 2
	}
	return 1
}

func workflowAgentRank(m WorkflowMark) int {
	return slices.Index([]WorkflowMark{WorkflowFailed, WorkflowRunning, WorkflowPending, WorkflowDone, WorkflowStopped}, m)
}

// workflowAgentOf 是工作流页上的一个子代理；running 为假（这次运行已结束）时，停在运行或等待的归为已停止。
func workflowAgentOf(n coreapi.AgentTreeNode, harness string, running bool, lang string, modelLists ...[]ModelOption) WorkflowAgent {
	msgs := locales.In(lang)
	a := WorkflowAgent{ID: n.ID, Label: tasks.SingleLine(cmp.Or(n.Label, n.ID)), Detail: n.Summary}
	switch n.Status {
	case sessionproto.AgentNodeRunning, sessionproto.AgentNodeWaiting:
		a.Mark = WorkflowStopped
		if running {
			a.Mark, a.Detail = WorkflowRunning, n.ActivityIn(lang)
		}
	case sessionproto.AgentNodeCompleted:
		a.Mark = WorkflowDone
	case sessionproto.AgentNodeFailed:
		a.Mark = WorkflowFailed
		if n.Failure != nil {
			a.Detail = cmp.Or(n.Failure.TextIn(lang), a.Detail)
		}
	default:
		a.Mark = WorkflowStopped
	}
	a.Status = a.Mark.Text(lang)
	a.Detail = tasks.SingleLine(a.Detail)
	var meta []string
	if model := strings.TrimSpace(SubagentModelText(cmp.Or(n.Harness, harness), n.Model, n.Effort, lang, modelLists...)); model != "" {
		meta = append(meta, model)
	}
	if n.StartedAt > 0 && n.UpdatedAt > n.StartedAt {
		meta = append(meta, tasks.FormatElapsedIn(lang, n.UpdatedAt-n.StartedAt))
	}
	if n.Tokens > 0 {
		meta = append(meta, msgs.WorkflowAgentTokens(usage.FormatTokens(n.Tokens)))
	}
	a.Meta = strings.Join(meta, " · ")
	return a
}
