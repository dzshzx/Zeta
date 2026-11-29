package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
)

func TestSwarmSeedExtraction(t *testing.T) {
	skipped := []obj{
		{"type": "assistant", "message": obj{"id": "m1", "content": []any{
			obj{"type": "tool_use", "id": "s1", "name": "swarm", "input": obj{"action": "title", "title": "测试"}},
			obj{"type": "tool_use", "id": "other", "name": "read_file", "input": obj{}},
		}}},
		{"type": "user", "message": obj{"content": []any{
			obj{"type": "tool_result", "tool_use_id": "s1", "content": "ok"},
			obj{"type": "tool_result", "tool_use_id": "other", "content": "ignored"},
		}}},
	}
	seed := swarmSeed(skipped)
	if len(seed) != 2 {
		t.Fatalf("swarmSeed len = %d, want 2", len(seed))
	}
}

func TestReconcileAgyMarksClearsStaleLocalMarks(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	id := "33333333-3333-3333-3333-333333333333"
	convFile := filepath.Join(e.agy, "conversations", id+".pb")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("pb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := archiveSessions(e, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	if err := pinSessions(e, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	// Simulate native agy unarchiving and unpinning the session.
	if err := agystore.SetAnnotationArchived(e.agy, id, false); err != nil {
		t.Fatal(err)
	}
	if err := agystore.SetAnnotationPinned(e.agy, id, false); err != nil {
		t.Fatal(err)
	}
	if archived := e.archivedSessions(); archived[id] {
		t.Errorf("expected stale archived mark for %s to be cleared", id)
	}
	if pinned := e.pinnedSessions(); pinned[id] {
		t.Errorf("expected stale pinned mark for %s to be cleared", id)
	}
	if readMarks(e.archive)[id] || readMarks(e.pinned)[id] {
		t.Errorf("expected local archive/pinned files to have %s removed", id)
	}
}
