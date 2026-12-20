package hubtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/dzshzx/Zeta/client/testinput"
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
		for _, p := range []string{
			filepath.Join(repoRoot, "go.mod"),
			filepath.Join(repoRoot, "go.sum"),
		} {
			if _, err := os.ReadFile(p); err != nil {
				fakeAgyErr = err
				return
			}
		}
		for _, dir := range []string{
			filepath.Join(repoRoot, "tools", "fake-agy"),
			filepath.Join(repoRoot, "helper", "tests", "contract", "fakeagy"),
			filepath.Join(repoRoot, "helper", "atomicfile"),
		} {
			if err := testinput.Tree(dir); err != nil {
				fakeAgyErr = err
				return
			}
		}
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
		cmd := exec.Command("go", "build", "-o", out, "./tools/fake-agy")
		cmd.Dir = repoRoot
		if raw, err := cmd.CombinedOutput(); err != nil {
			fakeAgyErr = &fakeAgyBuildError{err: err, out: string(raw)}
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

type fakeAgyBuildError struct {
	err error
	out string
}

func (e *fakeAgyBuildError) Error() string {
	return e.err.Error() + "\n" + e.out
}
