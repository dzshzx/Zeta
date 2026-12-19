package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEditFileRedoesOnOutsideWriteAndFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real", "cfg")
	link := filepath.Join(dir, "cfg")
	lock := filepath.Join(dir, "state", "cfg.lock")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	calls := 0
	if err := EditFile(lock, link, func(raw []byte, exists bool) ([]byte, error) {
		calls++
		if calls == 1 { // 不拿锁的程序在读和写之间改了它
			if err := os.WriteFile(target, []byte("outside"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return append(raw, '!'), nil
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(target)
	if calls != 2 || string(got) != "outside!" {
		t.Fatalf("调了 %d 次，写成 %q", calls, got)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("符号链接被替换了：%v %v", st, err)
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o600 {
		t.Fatalf("权限 = %o", st.Mode().Perm())
	}

	n := 0
	err := EditFile(lock, link, func([]byte, bool) ([]byte, error) {
		n++
		if err := os.WriteFile(target, []byte{byte(n)}, 0o600); err != nil {
			t.Fatal(err)
		}
		return []byte("mine"), nil
	})
	if !errors.Is(err, ErrEditBusy) {
		t.Fatalf("一直被改时 = %v", err)
	}
}

func TestEditFileSkipsAndReports(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "cfg")
	lock := filepath.Join(dir, "cfg.lock")
	if err := EditFile(lock, path, func(_ []byte, exists bool) ([]byte, error) {
		if exists {
			t.Error("文件不存在时 exists 应为假")
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("不用写时不该建目录：%v", err)
	}
	want := errors.New("bad")
	if err := EditFile(lock, path, func([]byte, bool) ([]byte, error) { return []byte("x"), want }); err != want {
		t.Fatalf("edit 的出错 = %v", err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EditFile(lock, path, func([]byte, bool) ([]byte, error) { return []byte("x"), nil }); !errors.Is(err, ErrEditRead) {
		t.Fatalf("目录 = %v", err)
	}
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if err := EditFile(lock, loop, func([]byte, bool) ([]byte, error) { return []byte("x"), nil }); !errors.Is(err, ErrEditRead) {
		t.Fatalf("成环的链接 = %v", err)
	}
}
