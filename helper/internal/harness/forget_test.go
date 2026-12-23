package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 快照缓存命中时交回的是同一份指针，清掉后重读会换一份。
func TestForgetSessionClearsAgyTree(t *testing.T) {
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
		write(filepath.Join(e.Agy, "brain", id, ".system_generated", "subagents", child+".json"),
			`{"conversationId":"`+child+`","subagentDescriptor":{"typeName":"worker","role":"w"},"state":"running"}`)
	}
	_, agyTree := e.agyAgentTree()
	read := map[string]func(id string) *sessionproto.AgentTreeSnapshot{
		"agy": func(id string) *sessionproto.AgentTreeSnapshot { return agyTree.ReadSummary(e.Agy, id) },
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

func TestForgetSessionClearsAgySessionLedger(t *testing.T) {
	const (
		gone  = "60000000-0000-4000-8000-000000000011"
		child = "60000000-0000-4000-8000-000000000012"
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
	rootTranscript := filepath.Join(e.Agy, "brain", gone, ".system_generated", "logs", "transcript.jsonl")
	childTranscript := filepath.Join(e.Agy, "brain", child, ".system_generated", "logs", "transcript.jsonl")
	write(rootTranscript,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-23T10:00:00Z","content":"hi"}`+"\n"+
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T10:00:01Z","model":"gemini-4-neon-high","input_tokens":1000,"output_tokens":100}`+"\n")
	write(childTranscript,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-23T10:00:02Z","model":"gemini-4-neon-high","input_tokens":2000,"output_tokens":200}`+"\n")
	write(filepath.Join(e.Agy, "brain", gone, ".system_generated", "subagents", child+".json"),
		`{"conversationId":"`+child+`","spawnStepIndex":1,"state":"done"}`)

	_, agyTree := e.agyAgentTree()
	if agyTree.ReadSummary(e.Agy, gone) == nil {
		t.Fatal("应先缓存执行树以便记录后代")
	}
	ledger := e.agySessionLedger()
	if snap := ledger.ReadSession(e.Agy, gone); snap == nil || len(snap.Turns) != 1 || snap.Turns[0].Tokens.Input != 3000 {
		t.Fatalf("首读账本不符：%+v", snap)
	}
	// 删除磁盘文件并 ForgetSession 后，不得从残留缓存中读回旧快照。
	_ = os.Remove(rootTranscript)
	_ = os.Remove(childTranscript)
	e.ForgetSession(gone)
	if snap := ledger.ReadSession(e.Agy, gone); snap != nil {
		t.Fatalf("ForgetSession 后仍读到已删会话账本：%+v", snap)
	}
}
