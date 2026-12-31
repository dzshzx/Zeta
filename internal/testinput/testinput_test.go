package testinput

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoSourceTreeSkipsNonBuildDirs(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"pkg",
		"pkg/testdata/nested",
		"testdata",
		".hidden/sub",
		"tests/contract",
		"hosttest",
		"cmd/tool",
		"sub/inner",
	} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	visited := map[string]bool{}
	if err := walkGoSourceTree(root, helperSkipDirs, func(dir string) {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		visited[filepath.ToSlash(rel)] = true
	}); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{".", "pkg", "sub", "sub/inner"} {
		if !visited[want] {
			t.Errorf("期望遍历目录 %q，实际未遍历：%v", want, visited)
		}
	}
	for _, skip := range []string{"testdata", "pkg/testdata", "pkg/testdata/nested", ".hidden", ".hidden/sub", "tests", "tests/contract", "hosttest", "cmd", "cmd/tool"} {
		if visited[skip] {
			t.Errorf("目录 %q 应跳过，实际被遍历：%v", skip, visited)
		}
	}
}

func TestTreeFollowsSymlinkRootAndReportsMissing(t *testing.T) {
	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.MkdirAll(filepath.Join(realDir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := Tree(link); err != nil {
		t.Fatalf("Tree(symlink) 失败：%v", err)
	}
	if err := Tree(filepath.Join(dir, "does-not-exist")); err == nil {
		t.Fatal("不存在的目录应返回错误")
	}
}

func TestGoModRequiresBothFiles(t *testing.T) {
	dir := t.TempDir()
	if err := GoMod(dir); err == nil {
		t.Fatal("缺少 go.mod/go.sum 应返回错误")
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GoMod(dir); err == nil {
		t.Fatal("缺少 go.sum 应返回错误")
	}
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GoMod(dir); err != nil {
		t.Fatalf("go.mod 与 go.sum 齐备时失败：%v", err)
	}
}

func TestRepoRoot(t *testing.T) {
	root, err := RepoRoot()
	if err != nil {
		t.Fatalf("RepoRoot 失败：%v", err)
	}
	for _, rel := range []string{"go.mod", "go.sum", "helper"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Fatalf("仓根 %s 缺少 %s：%v", root, rel, err)
		}
	}
}

func TestHelperAndFakeAgyCoverGoListDeps(t *testing.T) {
	root, err := RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := GoInputs(root, "helper", "tools/fake-agy"); err != nil {
		t.Fatal(err)
	}

	helperCovered := map[string]bool{}
	if err := walkGoSourceTree(filepath.Join(root, "helper"), helperSkipDirs, func(dir string) {
		helperCovered[filepath.Clean(dir)] = true
	}); err != nil {
		t.Fatal(err)
	}
	fakeAgyCovered := map[string]bool{}
	for _, rel := range fakeAgyDirs {
		if err := walkGoSourceTree(filepath.Join(root, filepath.FromSlash(rel)), nil, func(dir string) {
			fakeAgyCovered[filepath.Clean(dir)] = true
		}); err != nil {
			t.Fatal(err)
		}
	}

	checkDeps := func(pkg string, covered map[string]bool) {
		t.Helper()
		pkgDir := root
		target := pkg
		if rel, ok := strings.CutPrefix(pkg, "./"); ok && rel != "" {
			pkgDir = filepath.Join(root, filepath.FromSlash(rel))
			target = "."
		}
		for _, goos := range []string{"linux", "windows"} {
			cmd := exec.Command("go", "list", "-deps", "-f", `{{with .Module}}{{if .Main}}{{$.Dir}}{{end}}{{end}}`, target)
			cmd.Dir = pkgDir
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH=amd64")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list %s (GOOS=%s): %v\n%s", pkg, goos, err, out)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				dir := filepath.Clean(strings.TrimSpace(line))
				if dir == "" || dir == "." {
					continue
				}
				if !covered[dir] {
					t.Errorf("%s (GOOS=%s) 依赖目录 %s 未被 testinput 登记覆盖", pkg, goos, dir)
				}
			}
		}
	}

	checkDeps("./helper", helperCovered)
	checkDeps("./tools/fake-agy", fakeAgyCovered)
}

func TestRootFileTouchPreservesTestCache(t *testing.T) {
	t.Setenv("GOFLAGS", "-count=1")
	srcFile, err := os.ReadFile("testinput.go")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	gocache := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("go.mod", "module example.com/m\n\ngo 1.24\n")
	write("go.sum", "")
	write("README.md", "v1\n")
	write("internal/testinput/testinput.go", string(srcFile))
	write("helper/main.go", "package main\nfunc main() {}\n")
	write("helper/tests/contract/fakeagy/fake.go", "package fakeagy\n")
	write("helper/atomicfile/a.go", "package atomicfile\n")
	write("helper/filelock/f.go", "package filelock\n")
	write("tools/fake-agy/main.go", "package main\nfunc main() {}\n")
	write("sub/sub_test.go", `package sub

import (
	"path/filepath"
	"testing"

	"example.com/m/internal/testinput"
)

func TestBuild(t *testing.T) {
	root, err := testinput.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := testinput.BuildHelper(root, filepath.Join(out, "helper")); err != nil {
		t.Fatal(err)
	}
	if err := testinput.BuildFakeAgy(root, filepath.Join(out, "fake-agy")); err != nil {
		t.Fatal(err)
	}
}
`)

	past := time.Now().Add(-10 * time.Second)
	if err := filepath.Walk(root, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, past, past)
	}); err != nil {
		t.Fatal(err)
	}

	baseEnv := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "GOCACHE", "GOFLAGS", "GOWORK":
			continue
		}
		baseEnv = append(baseEnv, kv)
	}
	baseEnv = append(baseEnv, "GOCACHE="+gocache, "GOWORK=off")

	runTest := func() string {
		t.Helper()
		cmd := exec.Command("go", "test", "./sub")
		cmd.Dir = root
		cmd.Env = baseEnv
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go test ./sub: %v\n%s", err, out)
		}
		return string(out)
	}

	first := runTest()
	if strings.Contains(first, "(cached)") {
		t.Fatalf("首次运行不应命中缓存：%s", first)
	}

	if err := os.Remove(filepath.Join(root, "README.md")); err != nil {
		t.Fatal(err)
	}
	write("THIRD_PARTY.md", "updated\n")

	second := runTest()
	if !strings.Contains(second, "(cached)") {
		t.Fatalf("仅改动仓根无关文档后子包测试缓存被击穿：\n%s", second)
	}
}
