package testinput

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
		for _, goos := range []string{"linux", "windows"} {
			cmd := exec.Command("go", "list", "-deps", "-f", `{{with .Module}}{{if .Main}}{{$.Dir}}{{end}}{{end}}`, pkg)
			cmd.Dir = root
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
