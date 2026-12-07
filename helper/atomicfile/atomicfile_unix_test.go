//go:build !windows

package atomicfile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWriteAtomicModeFollowsTheUmask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plain")
	previous := syscall.Umask(0o027)
	err := WriteAtomic(path, []byte("x"))
	syscall.Umask(previous)
	info, statErr := os.Stat(path)
	if err != nil || statErr != nil || info.Mode() != 0o640 {
		t.Errorf("WriteAtomic 的权限 = %v（%v, %v）", info.Mode(), err, statErr)
	}
}

func TestWriteDurableModeIsExactWhateverTheUmask(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, mask := range []int{0o077, 0o022, 0o777, 0} {
		for _, mode := range []os.FileMode{0o644, 0o600, 0o640} {
			previous := syscall.Umask(mask)
			err := WriteDurable(path, []byte("中文\n"), mode)
			syscall.Umask(previous)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode() != mode {
				t.Errorf("umask %o、mode %o：权限 = %v（%v）", mask, mode, info.Mode(), err)
			}
		}
	}
	if data, _ := os.ReadFile(path); string(data) != "中文\n" {
		t.Errorf("内容 = %q", data)
	}
	if got := dirNames(t, dir); len(got) != 1 {
		t.Errorf("目录里有 %v", got)
	}
}
