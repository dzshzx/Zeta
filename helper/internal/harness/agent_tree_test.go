package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestCodexHarnessWireAgentTreeAndFindSubagent(t *testing.T) {
	home := t.TempDir()
	e := NewEnvAt(home, "test")

	codexDir := codexstore.Dir(e.Home)
	codexRoot := "019c2222-0000-7000-8000-000000000001"
	codexL1 := "019c2222-0000-7000-8000-000000000002"
	codexL2 := "019c2222-0000-7000-8000-000000000003"
	dayDir := filepath.Join(codexDir, "sessions", "2026", "12", "08")
	if err := os.MkdirAll(dayDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile := func(id string, lines []string) {
		p := filepath.Join(dayDir, "rollout-2026-12-08T10-00-00-"+id+".jsonl")
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(codexRoot, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:00Z","type":"response_item","payload":{"type":"function_call","call_id":"cx_1","name":"spawn_agent","arguments":"{\"nickname\":\"L1\",\"prompt\":\"start L1\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:01Z","type":"response_item","payload":{"type":"function_call_output","call_id":"cx_1","output":"{\"agent_id\":\"` + codexL1 + `\"}"}}`,
	})
	writeFile(codexL1, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:01Z","type":"response_item","payload":{"type":"function_call","call_id":"cx_2","name":"spawn_agent","arguments":"{\"nickname\":\"L2\",\"prompt\":\"start L2\"}"}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:02Z","type":"response_item","payload":{"type":"function_call_output","call_id":"cx_2","output":"{\"agent_id\":\"` + codexL2 + `\"}"}}`,
		`{"ordinal":3,"timestamp":"2026-12-08T01:00:03Z","type":"response_item","payload":{"type":"function_call","call_id":"cx_send","name":"send_input","arguments":"{\"id\":\"` + codexL2 + `\",\"message\":\"extra context\"}"}}`,
		`{"ordinal":4,"timestamp":"2026-12-08T01:00:04Z","type":"event_msg","payload":{"type":"task_complete"}}`,
	})
	writeFile(codexL2, []string{
		`{"ordinal":1,"timestamp":"2026-12-08T01:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex L2 done"}]}}`,
		`{"ordinal":2,"timestamp":"2026-12-08T01:00:06Z","type":"event_msg","payload":{"type":"task_complete"}}`,
	})

	xh := Of(harnessdef.Codex)
	xc := xh.Conversation(e, nil)
	if xc.AgentTree == nil || xc.ReadAgentTreeMessage == nil {
		t.Fatal("codex Conversation 未接上 AgentTree / ReadAgentTreeMessage")
	}
	xsnap := xc.AgentTree(codexRoot, true)
	if xsnap == nil || len(xsnap.Nodes) != 2 {
		t.Fatalf("codex AgentTree = %+v", xsnap)
	}
	if n2, ok := xsnap.NodeByID(codexL2); !ok || n2.ParentID != codexL1 || n2.Depth != 2 {
		t.Fatalf("codex L2 node = (%+v, %v)", n2, ok)
	}
	xmsg, err := xc.ReadAgentTreeMessage([]string{codexRoot}, codexL1, "send-cx_send")
	if err != nil || xmsg.Content != "extra context" {
		t.Fatalf("codex ReadAgentTreeMessage = (%+v, %v)", xmsg, err)
	}
	if xf, ok, err := xh.FindSubagent(e, "cx_2", "", []string{codexRoot}); err != nil || !ok || xf.Meta.AgentID != codexL2 {
		t.Fatalf("codex FindSubagent nested = (%+v, %v, %v)", xf, ok, err)
	}
}
