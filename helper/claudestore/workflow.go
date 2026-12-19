package claudestore

import (
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

// Workflow 工具派出的子代理另放一层（Claude Code 2.1.345 实测，见 helper/tests/contract/workflow），<会话> 是会话目录：
//
//	<会话>/subagents/workflows/<运行号>/agent-<id>.jsonl、agent-<id>.meta.json  各子代理的记录
//	<会话>/subagents/workflows/<运行号>/journal.jsonl                          各子代理何时开始、完成、失败
//	<会话>/workflows/<运行号>.json                                             结束后写的整份结果，含各子代理的状态与摘要
//
// 已结束的只读那份整份结果，不去扫各子代理动辄上百 MB 的记录；还在跑的才看 journal 和记录。

func workflowRunDirs(subDir string) []string {
	root := fsutil.JoinPath(subDir, "workflows")
	names := fsutil.GlobNames(root, true, func(n string) bool { return strings.HasPrefix(n, "wf_") })
	slices.Sort(names)
	dirs := make([]string, 0, len(names))
	for _, n := range names {
		// 只认真实路径在会话目录里的
		if dir := fsutil.JoinPath(root, n); strings.HasPrefix(fsutil.RealPath(dir), subDir+"/") {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func agentRecordDirs(subDir string) []string {
	return append([]string{subDir}, workflowRunDirs(subDir)...)
}

// claudeWorkflowLaunch 是主对话里 Workflow 调用的结果（toolUseResult）：运行中只有这里说得出任务号和名字。
type claudeWorkflowLaunch struct {
	toolUseID, taskID, name, summary string
	tsMs                             int64
}

func recordClaudeWorkflowLaunch(content any, tuRes fsutil.Obj, tsMs int64, st *claudeTranscriptScan) {
	run := fsutil.AsString(tuRes["runId"])
	if run == "" || fsutil.AsString(tuRes["taskType"]) != "local_workflow" {
		return
	}
	if st.workflowRuns == nil {
		st.workflowRuns = map[string]claudeWorkflowLaunch{}
	}
	launch := claudeWorkflowLaunch{
		taskID:  fsutil.AsString(tuRes["taskId"]),
		name:    fsutil.AsString(tuRes["workflowName"]),
		summary: fsutil.AsString(tuRes["summary"]),
		tsMs:    tsMs,
	}
	for _, item := range fsutil.AsList(content) {
		launch.toolUseID = cmp.Or(launch.toolUseID, fsutil.AsString(fsutil.AsObj(item)["tool_use_id"]))
	}
	st.workflowRuns[run] = launch
}

// workflowResult 是 <会话>/workflows/<运行号>.json 里用到的部分。
type workflowResult struct {
	TaskID       string               `json:"taskId"`
	WorkflowName string               `json:"workflowName"`
	Summary      string               `json:"summary"`
	Status       string               `json:"status"` // completed | failed | killed
	Error        string               `json:"error"`
	StartTime    int64                `json:"startTime"`
	DurationMs   int64                `json:"durationMs"`
	Progress     []tasks.WorkflowItem `json:"workflowProgress"`
}

type workflowRun struct {
	id     string
	res    *workflowResult
	agents []workflowAgent
}

// workflowAgent 是还在跑的运行里已经开始的一个子代理。state 是 journal 里最后一条：started、result、failed。
type workflowAgent struct {
	*claudeAgentRecord
	state, phase string
}

// workflowJournal 是 journal.jsonl 里子代理 id → 最后一条的种类、所在阶段。
type workflowJournal struct {
	states, phases map[string]string
}

// statCache 按文件 stat 缓存读出来的内容，读的时候不持锁；取出来的是共用的，只读。
type statCache[V any] struct {
	mu sync.Mutex
	m  map[string]statCached[V]
}

type statCached[V any] struct {
	stat fsutil.FileStat
	v    V
}

func (c *statCache[V]) get(path string, st fsutil.FileStat, read func(string) V) V {
	c.mu.Lock()
	hit, ok := c.m[path]
	c.mu.Unlock()
	if ok && hit.stat == st {
		return hit.v
	}
	v := read(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= claudeMetaCacheMaxEntries {
		c.m = map[string]statCached[V]{}
	}
	c.m[path] = statCached[V]{st, v}
	return v
}

func (c *statCache[V]) forget(match func(path string) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.m, func(path string, _ statCached[V]) bool { return match(path) })
}

func (r *AgentTreeReader) loadWorkflowRuns(subDir string, entry *claudeTreeSnapEntry) []workflowRun {
	root := filepath.Join(subDir, "workflows")
	entry.dirStats[root] = fsutil.StatDir(root)
	var runs []workflowRun
	for _, dir := range workflowRunDirs(subDir) {
		run := workflowRun{id: filepath.Base(dir)}
		entry.dirStats[dir] = fsutil.StatDir(dir)
		resPath := filepath.Join(filepath.Dir(subDir), "workflows", run.id+".json")
		journal := filepath.Join(dir, "journal.jsonl")
		resStat, journalStat := fsutil.StatFile(resPath), fsutil.StatFile(journal)
		entry.metaStats[resPath], entry.jsonlStats[journal] = resStat, journalStat
		// 结果在 journal 之后写；journal 又动了是同一次运行接着跑，旧结果作废
		if resStat.Exists && resStat.MtimeNs >= journalStat.MtimeNs {
			run.res = r.workflowResults.get(resPath, resStat, readWorkflowResult)
		}
		if run.res == nil {
			run.agents = r.loadWorkflowAgents(dir, r.workflowJournals.get(journal, journalStat, readWorkflowJournal), entry)
		}
		if run.res != nil || journalStat.Exists {
			runs = append(runs, run)
		}
	}
	return runs
}

func readWorkflowResult(path string) *workflowResult {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var v workflowResult
	if json.Unmarshal(data, &v) != nil || v.Status == "" {
		return nil
	}
	return &v
}

func (r *AgentTreeReader) loadWorkflowAgents(dir string, journal workflowJournal, entry *claudeTreeSnapEntry) []workflowAgent {
	records, ids := r.loadClaudeAgentRecords(dir, r.readSubagentMetaNames(dir, entry.dirStats[dir]), entry)
	agents := make([]workflowAgent, 0, len(ids))
	for _, id := range ids {
		rec := records[id]
		agents = append(agents, workflowAgent{rec, journal.states[id], cmp.Or(rec.meta.WorkflowPhase, journal.phases[id])})
	}
	return agents
}

func readWorkflowJournal(path string) workflowJournal {
	j := workflowJournal{map[string]string{}, map[string]string{}}
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return j
	}
	defer f.Close()
	lr := fsutil.NewLineReader(f)
	for {
		line, ok := lr.Next()
		if !ok {
			return j
		}
		var l struct {
			Type    string `json:"type"`
			AgentID string `json:"agentId"`
			Phase   string `json:"phase"`
		}
		if json.Unmarshal(line, &l) != nil || l.AgentID == "" {
			continue
		}
		j.states[l.AgentID] = l.Type
		if l.Phase != "" {
			j.phases[l.AgentID] = l.Phase
		}
	}
}

func addWorkflowRuns(snap *sessionproto.AgentTreeSnapshot, runs []workflowRun, rootScan *claudeTranscriptScan) *sessionproto.AgentTreeSnapshot {
	if len(runs) == 0 {
		return snap
	}
	var top, deeper []sessionproto.AgentTreeNode
	for _, n := range snap.Nodes {
		if n.ParentID == snap.SessionID {
			top = append(top, n)
		} else {
			deeper = append(deeper, n)
		}
	}
	alerts := slices.Clone(snap.Alerts)
	for _, run := range runs {
		var launch claudeWorkflowLaunch
		var notif claudeTaskNotif
		if rootScan != nil {
			launch = rootScan.workflowRuns[run.id]
			notif = rootScan.taskNotifs[launch.taskID]
		}
		nodes := run.nodes(snap.SessionID, launch, notif)
		top, deeper = append(top, nodes[0]), append(deeper, nodes[1:]...)
		for _, n := range nodes {
			if a, ok := n.FailureAlert(); ok {
				alerts = append(alerts, a)
			}
		}
	}
	slices.SortStableFunc(top, func(a, b sessionproto.AgentTreeNode) int { return cmp.Compare(a.StartedAt, b.StartedAt) })
	return sessionproto.NewAgentTreeSnapshot(snap.SessionID, append(top, deeper...), snap.Messages, alerts, snap.TotalMessages)
}

func (w workflowRun) nodes(sessionID string, launch claudeWorkflowLaunch, notif claudeTaskNotif) []sessionproto.AgentTreeNode {
	res := cmp.Or(w.res, &workflowResult{TaskID: launch.taskID, WorkflowName: launch.name, Summary: launch.summary, StartTime: launch.tsMs})
	self := sessionproto.AgentTreeNode{
		// 和后台任务用同一个 id，两处对得上
		ID:        cmp.Or(res.TaskID, w.id),
		ParentID:  sessionID,
		Depth:     1,
		TypeName:  sessionproto.AgentTypeWorkflow,
		Role:      strings.TrimSpace(cmp.Or(res.Summary, res.WorkflowName)),
		Label:     strings.TrimSpace(cmp.Or(res.WorkflowName, w.id)),
		StartedAt: res.StartTime,
		ToolUseID: launch.toolUseID,
	}
	ended := w.res != nil || notif.status != ""
	var agents []sessionproto.AgentTreeNode
	if w.res != nil {
		agents = w.res.agentNodes()
	} else {
		for _, a := range w.agents {
			agents = append(agents, a.node(ended))
		}
	}
	slices.SortStableFunc(agents, func(a, b sessionproto.AgentTreeNode) int { return cmp.Compare(a.StartedAt, b.StartedAt) })
	if w.res != nil {
		self.Workflow = tasks.WorkflowOf(self.Label, w.res.Progress)
	} else {
		self.Workflow = workflowOfNodes(self.Label, agents)
	}
	running := false
	for i := range agents {
		a := &agents[i]
		a.ParentID, a.Depth, a.TypeName = self.ID, 2, "workflow-subagent"
		running = running || a.Status == sessionproto.AgentNodeRunning
		self.ToolUses += a.ToolUses
		self.UpdatedAt = max(self.UpdatedAt, a.UpdatedAt)
		if self.StartedAt == 0 {
			self.StartedAt = a.StartedAt
		}
	}
	if w.res != nil {
		self.UpdatedAt = w.res.StartTime + w.res.DurationMs
	}
	switch status := cmp.Or(res.Status, notif.status); {
	case status == "completed":
		self.Status = sessionproto.AgentNodeCompleted
	case status == "failed":
		self.Status = sessionproto.AgentNodeFailed
		self.Failure = sessionproto.ClassifyAgentFailure(cmp.Or(fsutil.FirstLine(strings.TrimSpace(res.Error)), notif.summary, "workflow failed"))
	case ended:
		self.Status = sessionproto.AgentNodeStopped
	case running:
		self.Status, self.WaitReason = sessionproto.AgentNodeWaiting, "subagent"
	default:
		self.Status = sessionproto.AgentNodeRunning
	}
	return append([]sessionproto.AgentTreeNode{self}, agents...)
}

func workflowOfNodes(name string, nodes []sessionproto.AgentTreeNode) *sessionproto.Workflow {
	w := tasks.WorkflowOf(name, nil)
	at := map[string]int{}
	for _, n := range nodes {
		i, ok := at[n.Phase]
		if !ok {
			i = len(w.Phases)
			at[n.Phase] = i
			w.Phases = append(w.Phases, sessionproto.WorkflowPhase{Title: n.Phase})
		}
		p := &w.Phases[i]
		p.Total++
		switch n.Status {
		case sessionproto.AgentNodeRunning:
			p.Running++
		case sessionproto.AgentNodeCompleted:
			p.Done++
		case sessionproto.AgentNodeFailed:
			p.Failed++
		}
	}
	return w
}

func (w *workflowResult) agentNodes() []sessionproto.AgentTreeNode {
	var out []sessionproto.AgentTreeNode
	for _, it := range w.Progress {
		if !it.IsAgent() || it.AgentID == "" {
			continue
		}
		n := sessionproto.AgentTreeNode{
			ID:        it.AgentID,
			Role:      it.Label,
			Label:     cmp.Or(it.Label, it.AgentID),
			Phase:     it.PhaseTitle,
			Model:     it.Model,
			ToolUses:  it.ToolCalls,
			Tokens:    it.Tokens,
			Summary:   fsutil.TruncateRunes(strings.TrimSpace(it.ResultPreview), sessionproto.AgentNodeSummaryMaxRunes),
			StartedAt: it.StartedAt,
			UpdatedAt: max(it.LastProgressAt, it.StartedAt+it.DurationMs),
		}
		switch it.State {
		case "done":
			n.Status = sessionproto.AgentNodeCompleted
		case "error":
			n.Status = sessionproto.AgentNodeFailed
			n.Failure = sessionproto.ClassifyAgentFailure(cmp.Or(it.Error, "subagent error"))
		default:
			n.Status = sessionproto.AgentNodeStopped
		}
		out = append(out, n)
	}
	return out
}

func (a workflowAgent) node(ended bool) sessionproto.AgentTreeNode {
	n := sessionproto.AgentTreeNode{
		ID:     a.id,
		Role:   strings.TrimSpace(a.meta.Description),
		Label:  cmp.Or(strings.TrimSpace(a.meta.Description), a.id),
		Phase:  a.phase,
		Model:  a.meta.Model,
		Status: sessionproto.AgentNodeRunning,
	}
	if sc := a.scan; sc != nil {
		n.Model = cmp.Or(sc.model, n.Model)
		n.Steps, n.ToolUses, n.Tokens = sc.steps, sc.toolUses, sc.tokens
		n.StartedAt, n.UpdatedAt = sc.startedAt, sc.updatedAt
		n.Summary = fsutil.TruncateRunes(strings.TrimSpace(sc.lastAnswer), sessionproto.AgentNodeSummaryMaxRunes)
	}
	switch {
	case a.state == "result":
		n.Status = sessionproto.AgentNodeCompleted
	case a.state == "failed":
		n.Status = sessionproto.AgentNodeFailed
		text := "subagent error"
		if a.scan != nil {
			text = cmp.Or(a.scan.lastError, text)
		}
		n.Failure = sessionproto.ClassifyAgentFailure(text)
	case ended:
		n.Status = sessionproto.AgentNodeStopped
	case a.scan != nil:
		n.Activity, n.ActivityKind = a.scan.lastActivity, a.scan.lastActivityKind
		if n.ActivityKind == "tool" {
			n.ActivityMsg = a.scan.lastActivityMsg
		}
	}
	return n
}
