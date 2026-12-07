package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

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
	if entries := dirNames(t, filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("unexpected temp files left behind: %v", entries)
	}
}

func TestWriteAtomicReplacesTheFileAndLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	for _, text := range []string{"first", "second"} {
		if err := WriteAtomic(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(path); string(data) != text {
			t.Errorf("content = %q, want %q", data, text)
		}
	}
	if got := dirNames(t, dir); len(got) != 1 || got[0] != "state.json" {
		t.Errorf("files = %v", got)
	}
}

func TestWriteAtomicFailureKeepsTheOldFileAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	if err := WriteAtomic(filepath.Join(dir, "missing", "state.json"), []byte("x")); err == nil {
		t.Error("父目录不存在应当失败")
	}
	target := filepath.Join(dir, "target")
	if err := os.MkdirAll(filepath.Join(target, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(target, []byte("x")); err == nil {
		t.Error("替换非空目录应当失败")
	}
	if got := dirNames(t, dir); len(got) != 1 || got[0] != "target" {
		t.Errorf("files = %v", got)
	}
}

func TestTempPathIsHiddenBesideTheTarget(t *testing.T) {
	got := tempPath(filepath.Join("a", "b", "state.json"), "0011")
	want := filepath.Join("a", "b", ".state.json.0011.tmp")
	if got != want {
		t.Errorf("tempPath = %s, want %s", got, want)
	}
}

func TestWriteDurableFailureKeepsTheOldFileAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "is-a-directory")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDurable(target, []byte("x"), 0o600); err == nil {
		t.Error("把非空目录换成文件应当失败")
	}
	if got := dirNames(t, dir); len(got) != 1 {
		t.Errorf("留下了临时文件：%v", got)
	}
	if err := WriteDurable(filepath.Join(dir, "missing", "file"), []byte("x"), 0o600); err == nil {
		t.Error("父目录不存在应当失败")
	}
}
