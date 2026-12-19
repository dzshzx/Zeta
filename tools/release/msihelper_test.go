package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckHelpers(t *testing.T) {
	apk, _ := sampleAPK(t)
	for _, c := range []struct {
		name  string
		files map[string]string // 解包得到的文件；nil 是解不开
		want  string
	}{
		{"same build", map[string]string{"Programs/Zeta/Zeta.exe": "MZ..helper for amd64..helper for arm64.."}, ""},
		{"another build of one arch", map[string]string{"Programs/Zeta/Zeta.exe": "MZ..helper for amd64..helper for arm46.."}, "linux-arm64）和 signed.apk 里的不是同一份"},
		{"no program", map[string]string{"Programs/Zeta/readme.txt": "helper for amd64 helper for arm64"}, "正好有一个 exe，实际 0 个"},
		{"two programs", map[string]string{"a.exe": "helper for amd64", "b.EXE": "helper for arm64"}, "实际 2 个"},
		{"broken msi", nil, "Zeta.msi 解不开"},
	} {
		t.Run(c.name, func(t *testing.T) {
			saved := command
			t.Cleanup(func() { command = saved })
			command = func(name string, args ...string) (string, error) {
				if name != "msiextract" || len(args) != 3 || args[0] != "-C" || args[2] != "/x/Zeta.msi" {
					t.Fatalf("调用 %s %q", name, args)
				}
				if c.files == nil {
					return "", errors.New("not an msi")
				}
				for rel, content := range c.files {
					path := filepath.Join(args[1], rel)
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				return "", nil
			}
			err := runCheckHelpers([]string{"-apk", apk, "-msi", "/x/Zeta.msi"})
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
