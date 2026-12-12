package claudestore

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

const wfSession = "77777777-2222-4333-8444-555555555555"

// wfHome 是一个带工作流记录的会话目录。
type wfHome struct {
	t       *testing.T
	proj    string // projects 目录
	session string // 会话目录
}

func newWfHome(t *testing.T) wfHome {
	proj := ProjectsDir(Dir(t.TempDir()))
	return wfHome{t, proj, filepath.Join(proj, "-demo", wfSession)}
}

func (h wfHome) runDir(run string) string {
	return filepath.Join(h.session, "subagents", "workflows", run)
}

// agent 写一个子代理：start 秒开始，lines 接在指令之后。
func (h wfHome) agent(run, id, label, phase string, start int, lines ...string) {
	writeClaudeMeta(h.t, h.runDir(run), id, map[string]any{"agentType": "workflow-subagent", "description": label, "workflowPhase": phase, "model": "claude-haiku-5-5"})
	text := fmt.Sprintf(`{"type":"user","timestamp":"2026-12-12T00:00:%02dZ","message":{"content":"做"}}`, start) + "\n"
	for _, l := range lines {
		text += l + "\n"
	}
	writeClaudeFile(h.t, filepath.Join(h.runDir(run), "agent-"+id+".jsonl"), text)
}

func (h wfHome) journal(run string, lines ...string) {
	text := `{"type":"launched"}` + "\n"
	for _, l := range lines {
		text += l + "\n"
	}
	writeClaudeFile(h.t, filepath.Join(h.runDir(run), "journal.jsonl"), text)
}

// root 用 lines 整份重写主对话记录。
func (h wfHome) root(lines ...string) {
	text := ""
	for _, l := range lines {
		text += l + "\n"
	}
	writeClaudeFile(h.t, h.session+".jsonl", text)
}

func launchedLine(run, task, name string, second int) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-12-12T00:00:%02dZ","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_%s","content":"Workflow launched"}]},"toolUseResult":{"status":"async_launched","taskId":%q,"taskType":"local_workflow","workflowName":%q,"runId":%q,"summary":"说明"}}`, second, run, task, name, run)
}

func (h wfHome) result(run string, v map[string]any) {
	writeClaudeFile(h.t, filepath.Join(h.session, "workflows", run+".json"), mustJSON(h.t, v))
}

// shape 是执行树的样子：每个节点「标签 状态」，子代理前面带阶段。
func shape(snap *sessionproto.AgentTreeSnapshot) []string {
	if snap == nil {
		return nil
	}
	var out []string
	for _, n := range snap.Nodes {
		s := n.Label + " " + n.Status
		if n.Phase != "" {
			s = n.Phase + "/" + s
		}
		out = append(out, s)
	}
	return out
}

func wantShape(t *testing.T, what string, snap *sessionproto.AgentTreeSnapshot, want ...string) {
	t.Helper()
	if got := shape(snap); !slices.Equal(got, want) {
		t.Fatalf("%s：%q，要 %q", what, got, want)
	}
}

const bashLine = `{"type":"assistant","timestamp":"2026-12-12T00:00:30Z","message":{"id":"m1","model":"claude-haiku-5-5","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}],"usage":{"input_tokens":100,"output_tokens":7}}}`

// 运行中看 journal 和各子代理的记录；写出结果后改看结果；主对话收到结局却没有结果时，没做完的算停了。
func TestWorkflowRunLifecycle(t *testing.T) {
	h := newWfHome(t)
	const run = "wf_11111111-aaa"
	h.root(launchedLine(run, "wtask1", "check", 1))
	h.agent(run, "a1", "read:a", "Read", 2, bashLine)
	h.agent(run, "a2", "read:b", "Read", 3)
	h.journal(run, `{"type":"started","agentId":"a1","label":"read:a","phase":"Read"}`, `{"type":"started","agentId":"a2","label":"read:b","phase":"Read"}`,
		`{"type":"result","agentId":"a2","result":"好"}`)
	r := NewAgentTreeReader()
	snap := r.ReadSummary(h.proj, wfSession)
	wantShape(t, "运行中", snap, "check waiting", "Read/read:a running", "Read/read:b completed")
	if n := snap.Nodes[0]; n.ID != "wtask1" || n.TypeName != sessionproto.AgentTypeWorkflow || n.Depth != 1 {
		t.Fatalf("工作流节点：%+v", n)
	}
	if n := snap.Nodes[1]; n.ParentID != "wtask1" || n.Depth != 2 || n.Activity == "" || n.ToolUses != 1 {
		t.Fatalf("在跑的子代理：%+v", n)
	}
	if got := snap.State().ActiveCount; got != 1 {
		t.Fatalf("在跑的只算子代理，不把工作流本身也算上：%d", got)
	}

	appendClaudeFile(t, h.session+".jsonl", `{"type":"user","timestamp":"2026-12-12T00:00:40Z","message":{"content":"<task-notification>\n<task-id>wtask1</task-id>\n<status>stopped</status>\n<summary>停了</summary>\n</task-notification>"}}`+"\n", time.Time{})
	wantShape(t, "主对话收到停止", r.ReadSummary(h.proj, wfSession), "check stopped", "Read/read:a stopped", "Read/read:b completed")

	h.result(run, map[string]any{"taskId": "wtask1", "workflowName": "check", "status": "completed", "startTime": 1797033601000, "durationMs": 9000,
		"workflowProgress": []map[string]any{
			{"type": "workflow_phase", "index": 1, "title": "Read"},
			{"type": "workflow_agent", "index": 1, "label": "read:a", "phaseTitle": "Read", "agentId": "a1", "state": "done", "startedAt": 1, "resultPreview": "没问题"},
			{"type": "workflow_agent", "index": 2, "label": "read:b", "phaseTitle": "Read", "agentId": "a2", "state": "error", "startedAt": 2, "error": "API Error: 400 boom"},
			{"type": "workflow_agent", "index": 3, "label": "read:c", "phaseTitle": "Read", "state": "start"},
		}})
	snap = r.ReadSummary(h.proj, wfSession)
	wantShape(t, "写出结果", snap, "check completed", "Read/read:a completed", "Read/read:b failed")
	if len(snap.Alerts) != 1 || snap.Alerts[0].NodeID != "a2" || snap.Nodes[1].Summary != "没问题" {
		t.Fatalf("失败要报、结果摘要要带上：%+v %+v", snap.Alerts, snap.Nodes[1])
	}

	// 同一次运行接着跑：journal 比结果新，旧结果作废
	h.root(launchedLine(run, "wtask2", "check", 50))
	h.journal(run, `{"type":"result","agentId":"a1"}`, `{"type":"started","agentId":"a2"}`)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(h.runDir(run), "journal.jsonl"), later, later); err != nil {
		t.Fatal(err)
	}
	wantShape(t, "接着跑", r.ReadSummary(h.proj, wfSession), "check waiting", "Read/read:a completed", "Read/read:b running")
}

// 被终止的运行没做完的子代理算停了；运行自己失败要报原因。
func TestWorkflowRunNotCompleted(t *testing.T) {
	h := newWfHome(t)
	progress := func(id string) []map[string]any {
		return []map[string]any{{"type": "workflow_agent", "index": 1, "label": id, "phaseTitle": "P", "agentId": id, "state": "progress", "startedAt": 5}}
	}
	h.journal("wf_1")
	h.journal("wf_2")
	h.result("wf_1", map[string]any{"taskId": "w1", "workflowName": "甲", "status": "killed", "startTime": 1, "workflowProgress": progress("a1"), "error": "Error: Workflow aborted\n    at x"})
	h.result("wf_2", map[string]any{"taskId": "w2", "workflowName": "乙", "status": "failed", "startTime": 2, "workflowProgress": progress("a2"), "error": "TypeError: x\n    at y"})
	snap := NewAgentTreeReader().ReadSummary(h.proj, wfSession)
	wantShape(t, "没做完", snap, "甲 stopped", "乙 failed", "P/a1 stopped", "P/a2 stopped")
	if f := snap.Nodes[1].Failure; f == nil || f.Text != "TypeError: x" {
		t.Fatalf("失败原因只取第一行：%+v", f)
	}
}

// 和普通子代理按开始先后排在一起，更深的仍在后面；工作流的子代理打得开，用量也算进会话。
func TestWorkflowRunsAmongSubagents(t *testing.T) {
	h := newWfHome(t)
	h.root(launchedLine("wf_1", "w1", "中间", 10))
	sub := filepath.Join(h.session, "subagents")
	for id, second := range map[string]int{"b1": 5, "b2": 20, "c1": 6} {
		meta := map[string]any{"agentType": "Explore", "description": id, "finished": true}
		if id == "c1" {
			meta["parentAgentId"], meta["spawnDepth"] = "b1", 2
		}
		writeClaudeMeta(t, sub, id, meta)
		writeClaudeFile(t, filepath.Join(sub, "agent-"+id+".jsonl"), fmt.Sprintf(`{"type":"user","timestamp":"2026-12-12T00:00:%02dZ","message":{"content":"x"}}`, second)+"\n")
	}
	h.agent("wf_1", "a1", "read:a", "Read", 11, bashLine)
	h.journal("wf_1", `{"type":"started","agentId":"a1"}`)
	h.agent("wf_2", "a2", "刚建目录", "Read", 12, bashLine) // 还没有 journal：先不列，用量照算
	r := NewAgentTreeReader()
	wantShape(t, "顺序", r.ReadSummary(h.proj, wfSession), "b1 completed", "中间 waiting", "b2 completed", "c1 completed", "Read/read:a running")

	f, ok, err := r.FindSubagent(h.proj, "a1", "a1", []string{wfSession})
	if err != nil || !ok || f.Meta.AgentID != "a1" || f.Path != filepath.Join(h.runDir("wf_1"), "agent-a1.jsonl") {
		t.Fatalf("打开工作流的子代理：%+v %v %v", f, ok, err)
	}
	got := LoadSubagentUsage(h.proj, h.session+".jsonl").UnmatchedModels()
	if want := (ctxusage.APITokens{Input: 200, Output: 14}); got[UsageBucket{Model: "claude-haiku-5-5"}] != want {
		t.Fatalf("用量：%+v", got)
	}
}
