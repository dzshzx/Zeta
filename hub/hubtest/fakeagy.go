package hubtest

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/dzshzx/Zeta/internal/testinput"
)

var (
	fakeAgyOnce sync.Once
	fakeAgyBin  string
	fakeAgyErr  error
)

// InstallFakeAgy 把纯 Go 假 Antigravity（tools/fake-agy）装成家目录 home 下的 ~/.local/bin/agy，
// 并将 scenario 写入 ~/.config/zeta-dev/fake-agy/scenario.jsonl。
func InstallFakeAgy(t interface {
	Helper()
	Fatal(...any)
}, repoRoot, home, scenario string) {
	t.Helper()
	fakeAgyOnce.Do(func() {
		dir, err := os.MkdirTemp("", "zeta-hubtest-fakeagy-*")
		if err != nil {
			fakeAgyErr = err
			return
		}
		name := "agy"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		out := filepath.Join(dir, name)
		if err := testinput.BuildFakeAgy(repoRoot, out); err != nil {
			fakeAgyErr = err
			return
		}
		fakeAgyBin = out
	})
	if fakeAgyErr != nil {
		t.Fatal("build fake-agy:", fakeAgyErr)
	}
	data, err := os.ReadFile(fakeAgyBin)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "agy"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	if scenario != "" {
		scDir := filepath.Join(home, ".config", "zeta-dev", "fake-agy")
		if err := os.MkdirAll(scDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(scDir, "scenario.jsonl"), []byte(scenario), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
