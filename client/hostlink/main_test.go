package hostlink

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/testinput"
)

const testName = "zeta-test"

var helperSource = filepath.Join("..", "..", "helper")

var (
	helperOnce     sync.Once
	helperBinaries map[string][]byte
	helperBuildErr error
)

// ensureHelperBinaries 按需从仓里的 helper/ 编出 zeta-helper（linux 的 arm64、amd64 两份，编法同 hub/scripts/assets.sh）。
// 在 -short 模式下直接跳过，不扫描 helper/ 源码也不启动编译；首次编译前先用 testinput.Tree 登记源码树以兼容 Go 测试缓存。
func ensureHelperBinaries(t testing.TB) map[string][]byte {
	t.Helper()
	if testing.Short() {
		t.Skip("hostlink zeta-helper build tests run only in full gate")
	}
	helperOnce.Do(func() {
		if err := testinput.Tree(helperSource); err != nil {
			helperBuildErr = err
			return
		}
		dir, err := os.MkdirTemp("", "hostlink-helper-")
		if err != nil {
			helperBuildErr = err
			return
		}
		defer os.RemoveAll(dir)
		helperBinaries, helperBuildErr = buildHelper(dir)
	})
	if helperBuildErr != nil {
		t.Fatalf("hostlink: 编不出测试用的 zeta-helper：%v", helperBuildErr)
	}
	return helperBinaries
}

func buildHelper(dir string) (map[string][]byte, error) {
	binaries := map[string][]byte{}
	for _, arch := range Arches {
		out := filepath.Join(dir, "zeta-helper-"+arch)
		cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", out, ".")
		cmd.Dir = helperSource
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
		if text, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("%s：%w\n%s", arch, err, text)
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
	return NewProgram(ZetaHelper, ensureHelperBinaries(t))
}

func helperBytes(t testing.TB, arch string) []byte {
	t.Helper()
	return ensureHelperBinaries(t)[arch]
}
