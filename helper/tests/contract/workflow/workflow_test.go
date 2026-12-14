// Package workflow 锁定 Zeta 显示工作流子代理所依赖的 Claude Code 行为（隔离 HOME、假 Messages API，2.1.345 实测）：
// task_progress 里的 workflow_progress 整份推各阶段与子代理；记录落在 subagents/workflows/<运行号>/，
// 结束后写 workflows/<运行号>.json。事件与文件直接交给 Zeta 自己的代码读，字段改名、挪位置都会在这里失败。
package workflow

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

const script = `export const meta = { name: 'probe', description: '探针工作流', phases: [{ title: 'Read' }, { title: 'Check' }] }
const rs = await parallel(['a', 'b'].map(k => () => agent('SUBAGENT-' + k, { label: 'read:' + k, phase: 'Read' })))
await agent('SUBAGENT-fail', { label: 'check:all', phase: 'Check' }).catch(() => null)
return rs`

func fakeModel(w http.ResponseWriter, r *http.Request) {
	if !harness.IsMessagesRequest(r) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	body, ok := harness.ReadMessagesRequest(w, r)
	if !ok {
		return
	}
	raw := harness.MustJSON(body["messages"])
	main := strings.Contains(raw, "GO-WF")
	blocks, stop := []map[string]any{harness.TextBlock("答完了")}, "end_turn"
	switch {
	case main && !strings.Contains(raw, "toolu_wf"):
		blocks, stop = []map[string]any{harness.ToolUseBlock("toolu_wf", "Workflow", map[string]any{"script": script})}, "tool_use"
	case !main && strings.Contains(raw, "SUBAGENT-fail"):
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"boom"}}`))
		return
	case !main && strings.Contains(raw, "SUBAGENT-b") && !strings.Contains(raw, "toolu_sub"):
		blocks, stop = []map[string]any{harness.ToolUseBlock("toolu_sub", "Bash", map[string]any{"command": "touch probe.txt"})}, "tool_use"
	}
	harness.WriteMessagesResponse(w, body["stream"] == true, "msg_"+harness.RandomUUID(), harness.Str(body, "model"), 10, blocks, stop)
}

type seen struct {
	Phase, Status string
}

func treeOf(t *testing.T, r *claudestore.AgentTreeReader, projects, session string) (run sessionproto.AgentTreeNode, agents map[string]seen, ids map[string]string) {
	t.Helper()
	snap := r.ReadSummary(projects, session)
	if snap == nil || len(snap.Nodes) == 0 || snap.Nodes[0].TypeName != sessionproto.AgentTypeWorkflow {
		t.Fatalf("执行树里没有工作流：%+v", snap)
	}
	agents, ids = map[string]seen{}, map[string]string{}
	for _, n := range snap.Nodes[1:] {
		if n.ParentID != snap.Nodes[0].ID {
			t.Errorf("%s 应挂在工作流底下：%q", n.Label, n.ParentID)
		}
		agents[n.Label], ids[n.Label] = seen{n.Phase, n.Status}, n.ID
	}
	return snap.Nodes[0], agents, ids
}

func TestWorkflowProgressAndRecords(t *testing.T) {
	harness.RequireClaude(t)
	home := harness.NewHome(t)
	server := httptest.NewServer(http.HandlerFunc(fakeModel))
	defer server.Close()
	const session = "6f0c3c1e-9a44-4a55-8c1b-0d3f5a7e9b22"
	c := harness.StartClaude(t, harness.ClaudeOptions{Home: home, BaseURL: server.URL, Settings: "{}", FastClose: true,
		Args: []string{"--permission-prompt-tool", "stdio", "--session-id", session}})
	c.Control(map[string]any{"subtype": "initialize"})
	c.User("GO-WF", "", nil)

	board := tasks.New()
	projects, reader := filepath.Join(home, ".claude", "projects"), claudestore.NewAgentTreeReader()
	fed := 0
	feed := func() {
		for _, e := range c.Events()[fed:] {
			b, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			board.Observe(b, time.Now().UnixMilli())
			fed++
		}
	}
	permission := func(tool string) (asked *harness.Asked) {
		c.Until(60*time.Second, func(o map[string]any) bool {
			asked = harness.AskedOf(o)
			return asked != nil && asked.ToolName == tool
		})
		feed()
		return asked
	}
	asked := permission("Workflow")
	c.Respond(asked.RequestID, harness.Allow(asked))

	asked = permission("Bash")
	if got := board.WorkflowAgentLabel(asked.AgentID); got != "read:b" {
		t.Errorf("在问的子代理应认得出是 read:b：%q", got)
	}
	var running map[string]seen
	var run sessionproto.AgentTreeNode
	harness.WaitUntil(10*time.Second, func() bool {
		run, running, _ = treeOf(t, reader, projects, session)
		return running["read:a"].Status == sessionproto.AgentNodeCompleted
	})
	if want := map[string]seen{
		"read:a": {"Read", sessionproto.AgentNodeCompleted},
		"read:b": {"Read", sessionproto.AgentNodeRunning},
	}; !reflect.DeepEqual(running, want) || run.Status != sessionproto.AgentNodeWaiting {
		t.Errorf("运行中的执行树：%s %v", run.Status, running)
	}
	c.Respond(asked.RequestID, harness.Allow(asked))

	c.Until(60*time.Second, func(o map[string]any) bool { return harness.Str(o, "subtype") == "task_notification" })
	feed()
	list := board.Tasks()
	if len(list) != 1 || list[0].Kind != tasks.KindAgent || list[0].State != tasks.StateCompleted {
		t.Fatalf("后台任务：%+v", list)
	}
	// 完成通知可能比执行记录落盘早到
	var agents map[string]seen
	var ids map[string]string
	harness.WaitUntil(10*time.Second, func() bool {
		run, agents, ids = treeOf(t, reader, projects, session)
		return run.Status == sessionproto.AgentNodeCompleted
	})
	if run.ID != list[0].ID || run.Status != sessionproto.AgentNodeCompleted || run.Label != "probe" || run.Role != "探针工作流" {
		t.Errorf("工作流节点要和后台任务 %s 对得上：%+v", list[0].ID, run)
	}
	if want := map[string]seen{
		"read:a":    {"Read", sessionproto.AgentNodeCompleted},
		"read:b":    {"Read", sessionproto.AgentNodeCompleted},
		"check:all": {"Check", sessionproto.AgentNodeFailed},
	}; !reflect.DeepEqual(agents, want) {
		t.Errorf("结束后的执行树：%v", agents)
	}
	if want := (&sessionproto.Workflow{Name: "probe", Tokens: 30, Phases: []sessionproto.WorkflowPhase{
		{Key: "1", Title: "Read", AgentIDs: []string{ids["read:a"], ids["read:b"]}, Total: 2, Done: 2},
		{Key: "2", Title: "Check", AgentIDs: []string{ids["check:all"]}, Total: 1, Failed: 1},
	}}); !reflect.DeepEqual(list[0].Workflow, want) {
		t.Errorf("各阶段进度与执行树不一致：%+v，预期 %+v", list[0].Workflow, want)
	}
	// 子代理的记录攒着写，稍后才落盘
	for label, id := range ids {
		if !harness.WaitUntil(10*time.Second, func() bool {
			f, ok, err := reader.FindSubagent(projects, id, id, []string{session})
			return err == nil && ok && f.Meta.AgentID == id
		}) {
			t.Errorf("打不开 %s 的记录", label)
		}
	}
}
