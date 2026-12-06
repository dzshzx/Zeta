package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

func TestRemoveCandidateRefusesSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte("important"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "victim")); err != nil {
		t.Fatal(err)
	}
	c := Candidate{Root: root, Name: "victim", Dir: true, Size: 100}
	if _, ok := removeCandidate(c); ok {
		t.Error("removed a symlink candidate")
	}
	if !fsutil.Lexists(filepath.Join(outside, "keep")) {
		t.Error("symlink target was touched")
	}
	realDir := filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(realDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "sub", "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(realDir, "sub", "escape")); err != nil {
		t.Fatal(err)
	}
	if freed, ok := removeCandidate(Candidate{Root: root, Name: "real", Dir: true, Size: 42}); !ok || freed != 42 || fsutil.Lexists(realDir) {
		t.Errorf("real dir not removed: freed=%d ok=%v", freed, ok)
	}
	if !fsutil.Lexists(filepath.Join(outside, "keep")) {
		t.Error("nested symlink target was touched")
	}
}
