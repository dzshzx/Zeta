package tasks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestBoardWorkflowProgress(t *testing.T) {
	b := New()
	b.see(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"w1","task_type":"local_workflow","description":"说明"}]}`, 1)
	b.see(`{"type":"system","subtype":"task_started","task_id":"w1","task_type":"local_workflow","workflow_name":"check"}`, 2)
	if got := single(t, b); got.Kind != KindAgent || !reflect.DeepEqual(got.Workflow, &sessionproto.Workflow{Name: "check", Phases: []sessionproto.WorkflowPhase{}}) {
		t.Fatalf("刚开始：%+v", got)
	}
	progress := `{"type":"system","subtype":"task_progress","task_id":"w1","description":"Read: a","workflow_progress":[
		{"type":"workflow_phase","index":2,"title":"Check"},{"type":"workflow_phase","index":1,"title":"Read"},
		{"type":"workflow_agent","index":1,"label":"a","phaseIndex":1,"phaseTitle":"Read","agentId":"x1","state":"done","startedAt":5},
		{"type":"workflow_agent","index":2,"label":"b","phaseIndex":1,"phaseTitle":"Read","agentId":"x2","state":"error","startedAt":5},
		{"type":"workflow_agent","index":3,"label":"c","phaseIndex":1,"phaseTitle":"Read","agentId":"x3","state":"progress","startedAt":5},
		{"type":"workflow_agent","index":4,"label":"d","phaseIndex":1,"phaseTitle":"Read","agentId":"x4","state":"start","startedAt":5},
		{"type":"workflow_agent","index":5,"label":"e","phaseIndex":1,"phaseTitle":"Read","state":"start"},
		{"type":"workflow_agent","index":6,"label":"f","agentId":"x6","state":"progress","startedAt":5}]}`
	eq(t, "有变化", b.see(progress, 3), true)
	eq(t, "一样的进度不算变化", b.see(progress, 4), false)
	want := &sessionproto.Workflow{Name: "check", Phases: []sessionproto.WorkflowPhase{
		{Key: "1", AgentIDs: []string{"x1", "x2", "x3", "x4"}, Title: "Read", Total: 5, Queued: []string{"e"}, Running: 2, Done: 1, Failed: 1}, {Key: "2", Title: "Check"}, {Key: "name:", AgentIDs: []string{"x6"}, Total: 1, Running: 1},
	}}
	if got := single(t, b).Workflow; !reflect.DeepEqual(got, want) {
		t.Fatalf("进度 %+v，要 %+v", got, want)
	}
	updated := strings.Replace(progress, `"state":"progress"`, `"state":"done"`, 1)
	eq(t, "只有子代理的状态变了", b.see(updated, 5), true)
	eq(t, "仅成员归属变化也应更新", b.see(strings.Replace(updated, `"agentId":"x3"`, `"agentId":"y3"`, 1), 6), true)
	eq(t, "子代理的名字", b.WorkflowAgentLabel("x3"), "c")
	eq(t, "不认识的", b.WorkflowAgentLabel("zz"), "")
}
