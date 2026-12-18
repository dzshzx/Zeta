package gitreview

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

type fixture struct {
	t   *testing.T
	dir string
}

func checkout(t *testing.T) fixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("测试需要 Git")
	}
	base, err := os.MkdirTemp("/tmp", "zeta-review-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	t.Setenv("HOME", base)
	for _, v := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"} {
		p := filepath.Join(base, v)
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(v, p)
	}
	f := fixture{t, filepath.Join(base, "repo")}
	if err := os.Mkdir(f.dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.git("init", "-b", "main", "-q")
	f.git("config", "user.name", "Review")
	f.git("config", "user.email", "review@example.invalid")
	return f
}

func (f fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.dir
	b, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v: %s", args[0], err, b)
	}
	return strings.TrimSpace(string(b))
}

func (f fixture) write(path, s string) {
	f.t.Helper()
	p := filepath.Join(f.dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0600); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) read(q coreapi.ReviewQuery) coreapi.ReviewResult {
	f.t.Helper()
	if q.Cwd == "" {
		q.Cwd = f.dir
	}
	r, err := Read(context.Background(), q)
	if err != nil {
		f.t.Fatalf("read %+v: %v", q, err)
	}
	return r
}

func TestRepositorySummary(t *testing.T) {
	f := checkout(t)
	f.write("src/a", "one")
	f.git("add", ".")
	f.git("commit", "-qm", "first")
	f.write("src/a", "two")
	f.write("untracked", "three")
	q := coreapi.ReviewQuery{Scope: coreapi.ReviewRepository, Cwd: filepath.Join(f.dir, "src")}
	if got := f.read(q); !reflect.DeepEqual(got, coreapi.ReviewResult{Root: f.dir, Branch: "main"}) {
		t.Fatalf("摘要只需要目录和当前分支：%+v", got)
	}
	f.git("checkout", "--detach", "-q")
	if got := f.read(q); got.Root != f.dir || got.Branch != "" {
		t.Fatalf("未检出分支时仍在仓库内：%+v", got)
	}
	q.Cwd = filepath.Dir(f.dir)
	if _, err := Read(context.Background(), q); !errors.Is(err, noRepo) {
		t.Fatalf("非仓库目录：%v", err)
	}
}

func TestScopesAndPatches(t *testing.T) {
	f := checkout(t)
	f.write("a", "1\n")
	f.write("d/.gitignore", "ignored\n")
	f.git("add", ".")
	f.write("a", "1\n2\n")
	q := coreapi.ReviewQuery{Scope: "uncommitted"}
	if r := f.read(q); len(r.Files) != 2 || len(r.Commits) != 0 || r.Files[0].Added != 2 {
		t.Fatalf("首个提交之前: %+v", r)
	}
	f.git("commit", "-qam", "最初提交")
	first := f.git("rev-parse", "HEAD")
	root := f.read(coreapi.ReviewQuery{Scope: "commit", Commit: first[:10], Path: "a"})
	if root.Commit != first || !strings.Contains(root.Diff, "+2\n") {
		t.Fatalf("初始提交: %+v", root)
	}
	f.git("switch", "-qc", "feature")
	f.write("a", "1\n3\n")
	f.git("commit", "-qam", "改动一")
	head := f.git("rev-parse", "HEAD")
	f.write("a", "1\n4\n")
	f.git("add", "a")
	f.write("a", "1\n5\n6\n")
	f.write("d/ignored", "abc")
	f.write("d/file name\t中文", "a\nb")
	for _, tc := range []struct {
		scope    string
		added    int
		old, new string
		num      int
	}{
		{"uncommitted", 2, "-3\n", "+5\n", 2},
		{"unstaged", 2, "-4\n", "+5\n", 2},
		{"staged", 1, "-3\n", "+4\n", 1},
		{"branch", 1, "-2\n", "+3\n", 1},
		{"commit", 1, "-2\n", "+3\n", 1},
	} {
		q := coreapi.ReviewQuery{Scope: tc.scope, Cwd: filepath.Join(f.dir, "d")}
		r := f.read(q)
		if r.Root != f.dir || r.Branch != "feature" || !slices.Contains(r.Branches, "main") || len(r.Commits) != 2 || r.Commits[0].SHA != head || r.Commits[0].Subject != "改动一" {
			t.Fatalf("元数据: %+v", r)
		}
		if tc.scope == "branch" && r.Base != "main" || tc.scope == "commit" && r.Commit != head {
			t.Errorf("默认引用: %+v", r)
		}
		if len(r.Files) != tc.num || r.Files[0] != (coreapi.ReviewFile{Path: "a", Status: "M", Added: tc.added, Deleted: 1}) {
			t.Fatalf("%s: %+v", tc.scope, r)
		}
		q.Path = "a"
		patch := f.read(q)
		if !strings.Contains(patch.Diff, tc.old) || !strings.Contains(patch.Diff, tc.new) || patch.Truncated {
			t.Errorf("%s: %q", tc.scope, patch.Diff)
		}
		if tc.num == 2 {
			f2 := r.Files[1]
			if f2.Path != "d/file name\t中文" || f2.Added != 2 || f2.Status != "?" {
				t.Fatalf("未跟踪文件: %+v", f2)
			}
			q.Path = f2.Path
			if patch := f.read(q); !strings.Contains(patch.Diff, "+a\n+b\n\\ No newline") {
				t.Errorf("%+v", patch)
			}
		}
	}
}

func TestSafetyAndLimits(t *testing.T) {
	f := checkout(t)
	f.write("a", "a\n")
	f.write(".gitattributes", "a diff=custom filter=custom\n")
	f.git("add", ".")
	f.git("commit", "-qm", "初始")
	f.git("config", "core.fsmonitor", "touch ran")
	f.git("config", "diff.external", "touch ran")
	f.git("config", "diff.custom.textconv", "touch ran")
	f.git("config", "filter.custom.clean", "touch ran;cat")
	f.git("config", "filter.custom.required", "true")
	f.write("a", strings.Repeat("a\n", maxPatch))
	f.write("bin", "x\x00abc")
	f.write(":(glob)*", "literal")
	f.write("other", "must not appear")
	link := "link"
	if err := os.Symlink("other", filepath.Join(f.dir, link)); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(f.dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	r := f.read(coreapi.ReviewQuery{Scope: "unstaged", Path: "a"})
	if !r.Truncated || len(r.Diff) > maxPatch {
		t.Fatal("过大的补丁没有截断")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("只读变更触发了仓库脚本")
	}
	if b, err := os.ReadFile(index); err != nil || !bytes.Equal(before, b) {
		t.Fatal("索引被修改")
	}
	if b := f.read(coreapi.ReviewQuery{Scope: "uncommitted", Path: "bin"}); !b.Binary || b.Diff != "" {
		t.Fatalf("二进制: %+v", b)
	}
	if l := f.read(coreapi.ReviewQuery{Scope: "uncommitted", Path: link}); !strings.Contains(l.Diff, "+other\n") || strings.Contains(l.Diff, "must not appear") {
		t.Errorf("链接: %q", l.Diff)
	}
	if l := f.read(coreapi.ReviewQuery{Scope: "uncommitted", Path: ":(glob)*"}); !strings.Contains(l.Diff, "+literal") || strings.Contains(l.Diff, "must not appear") {
		t.Errorf("路径模式: %q", l.Diff)
	}
	for _, q := range []coreapi.ReviewQuery{{Scope: "staged", Path: "../a"}, {Scope: "unstaged", Path: "/etc/passwd"}, {Scope: "uncommitted", Path: ".git/config"}, {Scope: "commit", Commit: "--help"}, {Scope: "branch", Base: "--help"}, {Scope: "uncommitted", Context: 1001}, {Scope: "status"}} {
		q.Cwd = f.dir
		if _, err := Read(context.Background(), q); err == nil {
			t.Fatalf("应拒绝: %+v", q)
		}
	}
	if _, err := Read(context.Background(), coreapi.ReviewQuery{Cwd: filepath.Dir(f.dir), Scope: "staged"}); !errors.Is(err, noRepo) {
		t.Fatalf("非仓库: %v", err)
	}
}

func TestContextAndBinary(t *testing.T) {
	f := checkout(t)
	f.write("a", "start\n"+strings.Repeat("line\n", 10)+"end\n")
	f.write("b", "\x00abc")
	f.git("add", ".")
	f.git("commit", "-qm", "初始")
	f.write("a", "start\n"+strings.Repeat("line\n", 10)+"done\n")
	f.write("b", "\x00xyz")
	q := coreapi.ReviewQuery{Scope: "uncommitted", Path: "a"}
	if strings.Contains(f.read(q).Diff, "\n start\n") {
		t.Fatal("默认上下文过多")
	}
	q.Context = 20
	if !strings.Contains(f.read(q).Diff, "\n start\n") {
		t.Fatal("未展开上下文")
	}
	q.Path = "b"
	if !f.read(q).Binary {
		t.Fatal("未识别二进制差异")
	}
	q.Path = ""
	if r := f.read(q); !reflect.DeepEqual(r.Files, []coreapi.ReviewFile{{Path: "a", Status: "M", Added: 1, Deleted: 1}, {Path: "b", Status: "M", Binary: true}}) {
		t.Errorf("%+v", r.Files)
	}
}

func TestDirectoryIsNotAFileAndRecreatedFileIsUnique(t *testing.T) {
	f := checkout(t)
	f.write("d/a", "before\n")
	f.git("add", ".")
	f.git("commit", "-qm", "init")
	f.git("rm", "--cached", "d/a")
	f.write("d/a", "after\n")
	if _, err := Read(context.Background(), coreapi.ReviewQuery{Scope: "uncommitted", Cwd: f.dir, Path: "d"}); err == nil {
		t.Fatal("目录不能取代文件路径")
	}
	r := f.read(coreapi.ReviewQuery{Scope: "uncommitted"})
	if len(r.Files) != 1 || r.Files[0].Path != "d/a" || r.Files[0].Added != 1 || r.Files[0].Deleted != 1 {
		t.Fatalf("重复或漏记 %+v", r.Files)
	}
	d := f.read(coreapi.ReviewQuery{Scope: "uncommitted", Path: "d/a"})
	if !strings.Contains(d.Diff, "-before\n") || !strings.Contains(d.Diff, "+after\n") {
		t.Errorf("丢失删除或重建：%s", d.Diff)
	}
}

func TestReadCanceledContextReturnsCanceled(t *testing.T) {
	f := checkout(t)
	f.write("a", "one\n")
	f.git("add", ".")
	f.git("commit", "-qm", "init")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Read(ctx, coreapi.ReviewQuery{Scope: coreapi.ReviewRepository, Cwd: f.dir}); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消上下文应返回 context.Canceled，实得 %v", err)
	}
	if _, err := Read(ctx, coreapi.ReviewQuery{Scope: "uncommitted", Cwd: f.dir}); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消上下文（uncommitted）应返回 context.Canceled，实得 %v", err)
	}
}
