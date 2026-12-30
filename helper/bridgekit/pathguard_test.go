package bridgekit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWithinRootAndSymlinkGuards(t *testing.T) {
	base := t.TempDir()
	wt := filepath.Join(base, "wt")
	sibling := filepath.Join(base, "wt2")
	outside := filepath.Join(base, "main")
	for _, d := range []string{wt, sibling, outside} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	insideFile := filepath.Join(wt, "sub", "a.go")
	if err := os.MkdirAll(filepath.Dir(insideFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(insideFile, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 基本边界校验：空路径、相对路径、空字节、兄弟前缀目录、.. 穿越
	if WithinRoot("", insideFile) || WithinRoot(wt, "") {
		t.Fatal("空路径必须返回 false")
	}
	if WithinRoot(wt, "sub/a.go") || WithinRoot("wt", insideFile) {
		t.Fatal("相对路径必须返回 false")
	}
	if WithinRoot(wt, filepath.Join(wt, "bad\x00name")) {
		t.Fatal("含空字节路径必须返回 false")
	}
	if !WithinRoot(wt, wt) || !WithinRoot(wt, insideFile) {
		t.Fatal("root 本身与其内部文件必须返回 true")
	}
	if !WithinRoot(wt, filepath.Join(wt, "new", "deep", "file.go")) {
		t.Fatal("worktree 内尚不存在的新建文件路径必须返回 true")
	}
	if WithinRoot(wt, filepath.Join(sibling, "a.go")) {
		t.Fatal("同前缀兄弟目录 wt2 不得误判为在 wt 内")
	}
	if WithinRoot(wt, filepath.Join(wt, "..", "main", "x.go")) {
		t.Fatal(".. 穿越逃逸必须返回 false")
	}

	// 2. 父目录软链指向主工作区，目标文件尚不存在 -> 必须拦截
	escapeDirLink := filepath.Join(wt, "escape-dir")
	if err := os.Symlink(outside, escapeDirLink); err != nil {
		t.Fatal(err)
	}
	if WithinRoot(wt, filepath.Join(escapeDirLink, "nested", "new.go")) {
		t.Fatal("经父目录软链逃逸的新建文件必须返回 false")
	}

	// 3. 悬空软链指向主工作区尚不存在的文件 -> 必须拦截
	danglingAbs := filepath.Join(wt, "dangling-abs")
	if err := os.Symlink(filepath.Join(outside, "ghost.go"), danglingAbs); err != nil {
		t.Fatal(err)
	}
	if WithinRoot(wt, danglingAbs) {
		t.Fatal("指向外部的悬空绝对软链必须返回 false")
	}
	danglingRel := filepath.Join(wt, "sub", "dangling-rel")
	if err := os.Symlink("../../main/ghost2.go", danglingRel); err != nil {
		t.Fatal(err)
	}
	if WithinRoot(wt, danglingRel) {
		t.Fatal("指向外部的悬空相对软链必须返回 false")
	}

	// 4. 合法软链指向 worktree 内部 -> 放行
	internalLink := filepath.Join(wt, "ok-link")
	if err := os.Symlink(filepath.Join(wt, "sub"), internalLink); err != nil {
		t.Fatal(err)
	}
	if !WithinRoot(wt, filepath.Join(internalLink, "a.go")) || !WithinRoot(wt, filepath.Join(internalLink, "new.go")) {
		t.Fatal("指向 worktree 内部的软链必须返回 true")
	}

	// 5. 循环软链 -> fail-closed
	loopA := filepath.Join(wt, "loop-a")
	loopB := filepath.Join(wt, "loop-b")
	if err := os.Symlink(loopB, loopA); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(loopA, loopB); err != nil {
		t.Fatal(err)
	}
	if WithinRoot(wt, loopA) {
		t.Fatal("循环软链必须 fail-closed 返回 false")
	}
}

func TestResolveWithinRootAndParseWorktreeRootFlag(t *testing.T) {
	base := t.TempDir()
	wt := filepath.Join(base, "wt")
	sub := filepath.Join(wt, "pkg")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if !ResolveWithinRoot(wt, sub, "a.go") {
		t.Fatal("cwd 位于 worktree 内时相对路径应解析为 true")
	}
	if ResolveWithinRoot(wt, sub, "../../outside.go") {
		t.Fatal("相对路径穿越出 worktree 必须返回 false")
	}
	if ResolveWithinRoot(wt, "", "../../outside.go") {
		t.Fatal("cwd 为空时应基于 root 拒绝越界相对路径")
	}
	if ResolveWithinRoot(wt, filepath.Join(base, "other"), "a.go") {
		t.Fatal("cwd 在 worktree 外时相对路径必须返回 false")
	}

	t.Setenv("HOME", filepath.Join(base, "home"))
	if ResolveWithinRoot(wt, wt, "~/.ssh/authorized_keys") {
		t.Fatal("~/ 路径指向 worktree 外时必须返回 false")
	}

	opts := ParseFlags([]string{"--cwd", wt, "--worktree-root", filepath.Join(wt, "pkg", "..")})
	if opts.WorktreeRoot != filepath.Clean(wt) {
		t.Fatalf("WorktreeRoot = %q, want %q", opts.WorktreeRoot, filepath.Clean(wt))
	}
}
