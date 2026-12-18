package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/occupancy"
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

// 共享服务（agy 共享 server、Codex app-server）占着的会话照留，它的启动时刻不参与「可能还活着」的划线。
func TestNewCtxSharedHoldersKeepSessionOnly(t *testing.T) {
	holders := []occupancy.Holder{{PID: os.Getpid(), Session: "shared", Shared: true}}
	paths := HostPaths{
		Home:             t.TempDir(),
		SessionIDs:       func() map[string]bool { return nil },
		OccupancyHolders: func() []occupancy.Holder { return holders },
	}
	if ctx := NewCtx(paths, nil); !ctx.Keep["shared"] || ctx.HasOldest {
		t.Fatalf("共享服务：Keep=%v HasOldest=%v", ctx.Keep, ctx.HasOldest)
	}
	holders = append(holders, occupancy.Holder{PID: os.Getpid(), Session: "own"})
	if ctx := NewCtx(paths, nil); !ctx.Keep["own"] || !ctx.HasOldest {
		t.Fatalf("普通占用：Keep=%v HasOldest=%v", ctx.Keep, ctx.HasOldest)
	}
}
