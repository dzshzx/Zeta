package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestClaudeAndCodexHarnessWireAgentTreeAndFindSubagent(t *testing.T) {
	home := t.TempDir()
	e := NewEnvAt(home, "test")

	// 1. Claude Code harness 接入校验
	claudeRoot := "11111111-1111-4111-8111-111111111111"
	claudeSubDir := filepath.Join(e.Root, "-proj", claudeRoot, "subagents")
	if err := os.MkdirAll(claudeSubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.Root, "-proj", claudeRoot+".jsonl"), []byte(
		`{"type":"assistant","timestamp":"2026-12-08T01:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"toolu_c1","name":"Agent","input":{"description":"L1","prompt":"hello L1"}}]}}`+"\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeSubDir, "agent-a1.meta.json"), []byte(`{"agentType":"general-purpose","description":"L1","toolUseId":"toolu_c1","spawnDepth":1,"finished":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeSubDir, "agent-a1.jsonl"), []byte(`{"type":"assistant","timestamp":"2026-12-08T01:00:05Z","message":{"id":"m2","model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"L1 report body"}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeSubDir, "agent-a2.meta.json"), []byte(`{"agentType":"revise","description":"L2","toolUseId":"toolu_c2","parentAgentId":"a1","spawnDepth":2,"finished":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeSubDir, "agent-a2.jsonl"), []byte(`{"type":"assistant","timestamp":"2026-12-08T01:00:06Z","message":{"id":"m3","model":"claude-haiku-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"L2 report body"}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ch := For(sessionproto.HarnessClaude)
	cc := ch.Conversation(e, nil)
	if cc.AgentTree == nil || cc.ReadAgentTreeMessage == nil {
		t.Fatal("claude Conversation 未接上 AgentTree / ReadAgentTreeMessage")
	}
	csnap := cc.AgentTree(claudeRoot, true)
	if csnap == nil || len(csnap.Nodes) != 2 {
		t.Fatalf("claude AgentTree = %+v", csnap)
	}
	if n2, ok := csnap.NodeByID("a2"); !ok || n2.ParentID != "a1" || n2.Depth != 2 {
		t.Fatalf("claude L2 node = (%+v, %v)", n2, ok)
	}
	cmsg, err := cc.ReadAgentTreeMessage([]string{claudeRoot}, "a2", "report-a2")
	if err != nil || cmsg.Content != "L2 report body" {
		t.Fatalf("claude ReadAgentTreeMessage = (%+v, %v)", cmsg, err)
	}
	if cf, ok, err := ch.FindSubagent(e, "a2", "a2", []string{claudeRoot}); err != nil || !ok || cf.Meta.AgentID != "a2" {
		t.Fatalf("claude FindSubagent nested canonical = (%+v, %v, %v)", cf, ok, err)
	}

	// 2. Codex harness 接入校验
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

	xh := For(sessionproto.HarnessCodex)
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
