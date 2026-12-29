package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestReconcileAgyMarksClearsStaleLocalMarks(t *testing.T) {
	home := t.TempDir()
	e := newEnvAt(home, "zeta")
	id := "33333333-3333-3333-3333-333333333333"
	convFile := filepath.Join(e.Agy, "conversations", id+".pb")
	if err := os.MkdirAll(filepath.Dir(convFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(convFile, []byte("pb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sessions.ArchiveSessions(e, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	if err := sessions.PinSessions(e, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	// 模拟原生 agy 取消归档和取消置顶该会话。
	if err := agystore.SetAnnotationArchived(e.Agy, id, false); err != nil {
		t.Fatal(err)
	}
	if err := agystore.SetAnnotationPinned(e.Agy, id, false); err != nil {
		t.Fatal(err)
	}
	if archived := sessions.ArchivedSessions(e); archived[id] {
		t.Errorf("expected stale archived mark for %s to be cleared", id)
	}
	if pinned := sessions.PinnedSessions(e); pinned[id] {
		t.Errorf("expected stale pinned mark for %s to be cleared", id)
	}
	if sessions.ReadMarks(e.Archive)[id] || sessions.ReadMarks(e.Pinned)[id] {
		t.Errorf("expected local archive/pinned files to have %s removed", id)
	}
}

func TestUnpinAgySessionWithMissingConversationFiles(t *testing.T) {
	for _, withBrain := range []bool{false, true} {
		name := "without_brain"
		if withBrain {
			name = "with_brain"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			e := newEnvAt(home, "zeta")
			id := "44444444-4444-4444-8444-444444444444"
			if withBrain {
				if err := os.MkdirAll(filepath.Join(e.Agy, "brain", id), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := agystore.SetAnnotationPinned(e.Agy, id, true); err != nil {
				t.Fatal(err)
			}
			if !agystore.ReadAnnotation(e.Agy, id).Pinned {
				t.Fatalf("expected annotation %s to start pinned", id)
			}
			for _, ext := range []string{".pb", ".db"} {
				if _, err := os.Stat(filepath.Join(e.Agy, "conversations", id+ext)); !os.IsNotExist(err) {
					t.Fatalf("expected conversation file %s%s to be missing, err=%v", id, ext, err)
				}
			}
			if err := sessions.PinSessions(e, []string{id}, false); err != nil {
				t.Fatalf("PinSessions(false) failed: %v", err)
			}
			if agystore.ReadAnnotation(e.Agy, id).Pinned {
				t.Fatalf("expected pin cleared in annotations/%s.pbtxt", id)
			}
		})
	}
}
