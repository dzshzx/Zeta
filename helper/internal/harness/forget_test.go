package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 快照缓存命中时交回的是同一份指针，清掉后重读会换一份。
func TestForgetSessionClearsAgyAndClaudeTrees(t *testing.T) {
	const (
		gone  = "60000000-0000-4000-8000-000000000001"
		kept  = "60000000-0000-4000-8000-000000000002"
		child = "60000000-0000-4000-8000-000000000003"
	)
	e := NewEnvAt(t.TempDir(), "zeta")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{gone, kept} {
		sub := filepath.Join(e.Root, "-demo", id, "subagents", "agent-a9000000000000001")
		write(sub+".meta.json", `{"agentType":"revise","description":"w","spawnDepth":1}`)
		write(sub+".jsonl", `{"type":"user","uuid":"u1","timestamp":"2026-12-08T02:00:00Z","message":{"content":"run"}}`+"\n")
		write(filepath.Join(e.Agy, "brain", id, ".system_generated", "subagents", child+".json"),
			`{"conversationId":"`+child+`","subagentDescriptor":{"typeName":"worker","role":"w"},"state":"running"}`)
	}
	_, agyTree := e.agyAgentTree()
	read := map[string]func(id string) *sessionproto.AgentTreeSnapshot{
		"claude": func(id string) *sessionproto.AgentTreeSnapshot { return e.claudeAgentTree().ReadSummary(e.Root, id) },
		"agy":    func(id string) *sessionproto.AgentTreeSnapshot { return agyTree.ReadSummary(e.Agy, id) },
	}
	before := map[string]*sessionproto.AgentTreeSnapshot{}
	for tool, f := range read {
		for _, id := range []string{gone, kept} {
			snap := f(id)
			if snap == nil || f(id) != snap {
				t.Fatalf("%s 没有缓存 %s 的快照", tool, id)
			}
			before[tool+id] = snap
		}
	}
	e.ForgetSession(gone)
	for tool, f := range read {
		if f(gone) == before[tool+gone] {
			t.Errorf("%s 仍留着已删会话的快照", tool)
		}
		if f(kept) != before[tool+kept] {
			t.Errorf("%s 清掉了别的会话的快照", tool)
		}
	}
}
