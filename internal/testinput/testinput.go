// Package testinput 让 go test 的测试缓存认得测试经子进程用到的本仓文件与构建环境，只给测试用。
//
// 合入前检查的 go test 用测试缓存：测试程序没变、测试进程读过的文件和环境变量也没变时，直接取上次的结果。
// 缓存只记测试进程自己打开或 stat 过的、模块目录里的路径（打开目录时连同其中每一项的大小和修改时间）；
// 子进程（go build、go list、脚本）读的文件与环境变量它看不见。这类输入由本包在启动子进程前统一登记。
package testinput

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	buildEnvVars   = []string{"GOFLAGS", "GOWORK", "GOENV", "CGO_ENABLED", "GOTOOLCHAIN", "GOEXPERIMENT"}
	helperSkipDirs = []string{"tests", "hosttest", "cmd"}
	fakeAgyDirs    = []string{
		"tools/fake-agy",
		"helper/tests/contract/fakeagy",
		"helper/atomicfile",
		"helper/filelock",
	}
)

// BuildOptions 控制子进程 go build 的附加参数与环境变量。
type BuildOptions struct {
	Args []string
	Env  []string
}

// Tree 打开 dir 和它下面的每一层目录：其中任何文件增删改，用到它的测试都重跑。
func Tree(dir string) error {
	// 末尾带上分隔符，dir 是符号链接时也当目录走
	return filepath.WalkDir(dir+string(filepath.Separator), func(_ string, _ fs.DirEntry, err error) error { return err })
}

// GoSourceTree 遍历 dir 下参与 Go 构建的目录，跳过 testdata、隐藏目录及 skipRel 指定的相对目录。
func GoSourceTree(dir string, skipRel ...string) error {
	return walkGoSourceTree(dir, skipRel, nil)
}

func walkGoSourceTree(dir string, skipRel []string, onDir func(string)) error {
	root := filepath.Clean(dir)
	skip := make(map[string]struct{}, len(skipRel))
	for _, s := range skipRel {
		s = filepath.ToSlash(filepath.Clean(s))
		if s != "" && s != "." {
			skip[s] = struct{}{}
		}
	}
	return filepath.WalkDir(root+string(filepath.Separator), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if rel == "." {
			if onDir != nil {
				onDir(root)
			}
			return nil
		}
		name := d.Name()
		if name == "testdata" || strings.HasPrefix(name, ".") {
			return filepath.SkipDir
		}
		if _, ok := skip[filepath.ToSlash(rel)]; ok {
			return filepath.SkipDir
		}
		if onDir != nil {
			onDir(filepath.Clean(path))
		}
		return nil
	})
}

// GoBuildEnv 读取子进程 go build/list 会观察的构建环境变量，使其纳入 go test 缓存键。
func GoBuildEnv() {
	for _, k := range buildEnvVars {
		_ = os.Getenv(k)
	}
}

// GoMod 打开仓根的 go.mod 与 go.sum，使模块依赖变更触发测试缓存失效。
func GoMod(repoRoot string) error {
	for _, name := range []string{"go.mod", "go.sum"} {
		f, err := os.Open(filepath.Join(repoRoot, name))
		if err != nil {
			return err
		}
		_ = f.Close()
	}
	return nil
}

// RepoRoot 查找包含 go.mod 与 helper/ 的仓根目录。
func RepoRoot() (string, error) {
	if dir, err := os.Getwd(); err == nil {
		if root, ok := findRepoRootUp(dir); ok {
			return root, nil
		}
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		if root, ok := findRepoRootUp(filepath.Dir(file)); ok {
			return root, nil
		}
	}
	return "", errors.New("testinput: 往上找不到包含 go.mod 与 helper/ 的仓根目录")
}

func findRepoRootUp(dir string) (string, bool) {
	for {
		stMod, errMod := os.Stat(filepath.Join(dir, "go.mod"))
		stHelper, errHelper := os.Stat(filepath.Join(dir, "helper"))
		if errMod == nil && !stMod.IsDir() && errHelper == nil && stHelper.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// GoInputs 登记构建环境变量、go.mod/go.sum 与指定源码目录（相对路径按 repoRoot 解析）。
func GoInputs(repoRoot string, dirs ...string) error {
	GoBuildEnv()
	if err := GoMod(repoRoot); err != nil {
		return err
	}
	for _, dir := range dirs {
		target := filepath.FromSlash(dir)
		if !filepath.IsAbs(target) {
			target = filepath.Join(repoRoot, target)
		}
		if err := GoSourceTree(target); err != nil {
			return err
		}
	}
	return nil
}

// Helper 登记子进程编译 ./helper（zeta-helper）所需的环境变量、go.mod/go.sum 与源码树。
// 前提：./helper 非测试构建不显式导入或 //go:embed testdata、隐藏目录、helper/tests、helper/hosttest 与 helper/cmd。
func Helper(repoRoot string) error {
	GoBuildEnv()
	if err := GoMod(repoRoot); err != nil {
		return err
	}
	return GoSourceTree(filepath.Join(repoRoot, "helper"), helperSkipDirs...)
}

// FakeAgy 登记子进程编译 ./tools/fake-agy 所需的环境变量、go.mod/go.sum 与相关本仓源码树。
func FakeAgy(repoRoot string) error {
	return GoInputs(repoRoot, fakeAgyDirs...)
}

// BuildHelper 先登记 ./helper 的构建输入，再在 repoRoot 编译 zeta-helper 到 out。
func BuildHelper(repoRoot, out string, opts ...BuildOptions) error {
	if err := Helper(repoRoot); err != nil {
		return err
	}
	return buildPackage(repoRoot, "./helper", out, opts...)
}

// BuildFakeAgy 先登记 ./tools/fake-agy 的构建输入，再在 repoRoot 编译假 Antigravity 到 out。
func BuildFakeAgy(repoRoot, out string, opts ...BuildOptions) error {
	if err := FakeAgy(repoRoot); err != nil {
		return err
	}
	return buildPackage(repoRoot, "./tools/fake-agy", out, opts...)
}

func buildPackage(repoRoot, pkg, out string, opts ...BuildOptions) error {
	absOut, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	pkgDir := repoRoot
	target := pkg
	if rel, ok := strings.CutPrefix(pkg, "./"); ok && rel != "" {
		pkgDir = filepath.Join(repoRoot, filepath.FromSlash(rel))
		target = "."
	}
	args := []string{"build"}
	var extraEnv []string
	for _, o := range opts {
		args = append(args, o.Args...)
		extraEnv = append(extraEnv, o.Env...)
	}
	args = append(args, "-o", absOut, target)
	cmd := exec.Command("go", args...)
	cmd.Dir = pkgDir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	if raw, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %w\n%s", pkg, err, raw)
	}
	return nil
}
