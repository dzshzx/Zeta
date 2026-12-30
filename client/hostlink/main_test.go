package hostlink

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/internal/testinput"
)

const testName = "zeta-test"

var (
	helperOnce     sync.Once
	helperProgram  *Program
	helperBuildErr error
)

// 首次编译前经 internal/testinput 登记构建输入以兼容 Go 测试缓存。
func ensureHelperProgram(t testing.TB) *Program {
	t.Helper()
	if testing.Short() {
		t.Skip("hostlink zeta-helper build tests run only in full gate")
	}
	helperOnce.Do(func() {
		repoRoot, err := testinput.RepoRoot()
		if err != nil {
			helperBuildErr = err
			return
		}
		dir, err := os.MkdirTemp("", "hostlink-helper-")
		if err != nil {
			helperBuildErr = err
			return
		}
		defer os.RemoveAll(dir)
		binaries, err := buildHelper(repoRoot, dir)
		if err != nil {
			helperBuildErr = err
			return
		}
		helperProgram = NewProgram(ZetaHelper, binaries)
	})
	if helperBuildErr != nil {
		t.Fatalf("hostlink: 编不出测试用的 zeta-helper：%v", helperBuildErr)
	}
	return helperProgram
}

func buildHelper(repoRoot, dir string) (map[string][]byte, error) {
	binaries := map[string][]byte{}
	for _, arch := range Arches {
		out := filepath.Join(dir, "zeta-helper-"+arch)
		if err := testinput.BuildHelper(repoRoot, out, testinput.BuildOptions{
			Args: []string{"-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid="},
			Env:  []string{"CGO_ENABLED=0", "GOOS=linux", "GOARCH=" + arch},
		}); err != nil {
			return nil, fmt.Errorf("%s：%w", arch, err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			return nil, err
		}
		binaries[arch] = data
	}
	return binaries, nil
}

func testHelper(t testing.TB) *Program {
	t.Helper()
	return ensureHelperProgram(t).Clone()
}

func packedHelperBytes(t testing.TB, arch string) []byte {
	t.Helper()
	p := ensureHelperProgram(t)
	out, err := p.packedBinary(arch, p.binaries[arch])
	if err != nil {
		t.Fatal(err)
	}
	return out
}
