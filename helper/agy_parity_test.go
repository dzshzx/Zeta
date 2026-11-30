package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
)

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
	// 模拟原生 agy 取消归档和取消置顶该会话。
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
