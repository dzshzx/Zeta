package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCreatesDirsAndReplacesAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	if err := Write(path, []byte("v1"), 0o600); err != nil {
		t.Fatalf("first Write: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %o, want 0600", got)
	}
	if err := Write(path, []byte("v2"), 0o644); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "v2" {
		t.Fatalf("ReadFile = %q (%v), want v2", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected temp files left behind: %v (err=%v)", entries, err)
	}
}
