package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

func TestReviewOverServe(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("测试需要 Git")
	}
	tmp, err := os.MkdirTemp("/tmp", "zeta-serve-review-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("HOME", tmp)
	for _, v := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"} {
		p := filepath.Join(tmp, v)
		if err := os.WriteFile(p, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(v, p)
	}
	repo := filepath.Join(tmp, "repo")
	if err := exec.Command("git", "init", "-q", repo).Run(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "sample"), "新文件\n")
	_, c := startOneShots(t)
	p := `"query":{"cwd":` + quoted(repo) + `,"scope":"uncommitted"}`
	r := result(c, "files.review", p)
	files := asList(r["files"])
	if len(files) != 1 || asObj(files[0])["path"] != "sample" {
		t.Fatalf("文件清单 %+v", r)
	}
	q := `"query":{"cwd":` + quoted(repo) + `,"scope":"commit","commit":"--help"}`
	if got := refused(c, "files.review", q); got != coreapi.ReviewBadRef {
		t.Fatalf("错误码 %q", got)
	}
}
