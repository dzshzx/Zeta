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

// testName 是测试里 Zeta 在那边的目录名（ZETA_NAME）；用哪个都行，客户端各自定。
const testName = "zeta-test"

// helperSource 是仓里的 helper/ 目录。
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
		// 编不出就失败，不跳过：没跑到的测试不算通过
		t.Fatalf("hostlink: 编不出测试用的 zeta-helper：%v", helperBuildErr)
	}
	return helperBinaries
}

// buildHelper 在 dir 里编出 helperSource 的两份，返回各自的内容。go 用 PATH 上的（go test 把它的工具链放在 PATH 最前）。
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

// testHelper 是按需编好的 zeta-helper。
func testHelper(t testing.TB) *Program {
	t.Helper()
	return NewProgram(ZetaHelper, ensureHelperBinaries(t))
}

// helperBytes 返回指定架构编好的 zeta-helper 字节内容。
func helperBytes(t testing.TB, arch string) []byte {
	t.Helper()
	return ensureHelperBinaries(t)[arch]
}
