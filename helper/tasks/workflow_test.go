package tasks

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestWorkflowIncompletePhaseIndices(t *testing.T) {
	var items []WorkflowItem
	if err := json.Unmarshal([]byte(`[
		{"type":"workflow_phase","index":0,"title":"读取"},
		{"type":"workflow_phase","title":"没有序号"},
		{"type":"workflow_phase","index":1,"title":"核对"},
		{"type":"workflow_phase","index":2,"title":"核对"},
		{"type":"workflow_agent","agentId":"read","phaseTitle":"读取","state":"done"},
		{"type":"workflow_agent","agentId":"no_index","phaseTitle":"没有序号","state":"done"},
		{"type":"workflow_agent","agentId":"check","phaseTitle":"核对","state":"done"}
	]`), &items); err != nil {
		t.Fatal(err)
	}
	got := WorkflowOf("probe", items)
	want := []sessionproto.WorkflowPhase{
		{Key: "0", Title: "读取", AgentIDs: []string{"read"}, Total: 1, Done: 1},
		{Key: "1", Title: "核对"},
		{Key: "2", Title: "核对"},
		{Key: "name:没有序号", Title: "没有序号", AgentIDs: []string{"no_index"}, Total: 1, Done: 1},
		{Key: "name:核对", Title: "核对", AgentIDs: []string{"check"}, Total: 1, Done: 1},
	}
	if !reflect.DeepEqual(got.Phases, want) {
		t.Fatalf("按名称只补唯一的序号，得到 %+v", got.Phases)
	}
}
