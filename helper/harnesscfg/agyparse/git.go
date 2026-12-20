package agyparse

import (
	"cmp"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Resolve 把 path 词法归一化成 POSIX 绝对路径（.、..、重复 /），不碰文件系统；相对路径接在 base 上。
func Resolve(base, path string) string {
	full := path
	if !strings.HasPrefix(path, "/") {
		full = base + "/" + path
	}
	var parts []string
	for _, seg := range strings.Split(full, "/") {
		switch seg {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, seg)
		}
	}
	return "/" + strings.Join(parts, "/")
}

// ParentDir 返回 POSIX 路径的父目录；顶层或根目录返回 "/"。
func ParentDir(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i <= 0 {
		return "/"
	}
	return path[:i]
}

// BaseName 返回 POSIX 路径的最后一段（不含 "/"）。
func BaseName(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }

// ReadHead 读取普通文件开头最多 limit 字节与文件总大小；不存在、不是普通文件或读失败时 ok 为假。
func ReadHead(path string, limit int64) (head []byte, size int64, ok bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, false
	}
	defer f.Close()
	head, err = io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, 0, false
	}
	return head, st.Size(), true
}

// GitInfo 记录从 cwd 向上探测到的 .git 位置，以及 .git 为文件（worktree / submodule）时的元信息。
type GitInfo struct {
	Root         string
	dotGitFile   bool
	gitFile      string
	gitDir       string
	commonDir    *string
	backLink     *string
	backLinkReal string
	commonHasGit bool
}

// ProbeGit 从 cwd 向上查找第一个 .git；real 为 cwd 解析符号链接后的真实绝对路径（不存在时为空）。
func ProbeGit(cwd string) (real string, g GitInfo) {
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil || !filepath.IsAbs(real) {
		return "", GitInfo{}
	}
	for p := real; ; p = ParentDir(p) {
		dotGit := strings.TrimSuffix(p, "/") + "/.git"
		if st, err := os.Stat(dotGit); err == nil && st.IsDir() {
			return real, GitInfo{Root: p}
		} else if err == nil && st.Mode().IsRegular() {
			return real, gitFileInfo(p, dotGit)
		}
		if p == "/" {
			return real, GitInfo{}
		}
	}
}

func gitFileInfo(root, dotGit string) GitInfo {
	head := func(path string) (string, bool) {
		b, _, ok := ReadHead(path, 4096)
		return string(b), ok
	}
	content, _ := head(dotGit)
	g := GitInfo{Root: root, dotGitFile: true, gitFile: content}
	d := strings.TrimSpace(strings.TrimPrefix(content, "gitdir:"))
	g.gitDir = d
	if !strings.HasPrefix(d, "/") {
		g.gitDir = root + "/" + d
	}
	common := ""
	if c, ok := head(g.gitDir + "/commondir"); ok {
		g.commonDir, common = &c, c
	}
	if b, ok := head(g.gitDir + "/gitdir"); ok {
		g.backLink = &b
		g.backLinkReal = realpathMissing(g.gitDir, strings.TrimSpace(b))
	}
	first, _, _ := strings.Cut(common, "\n")
	u := first
	if !strings.HasPrefix(first, "/") {
		u = g.gitDir + "/" + first
	}
	_, err := os.Stat(u + "/.git")
	g.commonHasGit = err == nil
	return g
}

func realpathMissing(base, path string) string {
	p := Resolve(base, path)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	if real, err := filepath.EvalSymlinks(ParentDir(p)); err == nil {
		return Resolve(real, BaseName(p))
	}
	return p
}

// CanonicalRoot 解析 worktree 共用的主仓库根目录；非 worktree 返回 g.Root，不在仓库内返回空。
func (g GitInfo) CanonicalRoot() string {
	if g.Root == "" || !g.dotGitFile {
		return g.Root
	}
	content := strings.TrimSpace(g.gitFile)
	rest, ok := strings.CutPrefix(content, "gitdir:")
	if !ok || g.commonDir == nil || g.backLink == nil {
		return g.Root
	}
	gitDir := Resolve(g.Root, strings.TrimSpace(rest))
	commonDir := Resolve(gitDir, strings.TrimSpace(*g.commonDir))
	if ParentDir(gitDir) != Resolve(commonDir, "worktrees") || g.backLinkReal != Resolve(g.Root, ".git") {
		return g.Root
	}
	if BaseName(commonDir) != ".git" {
		if g.commonHasGit {
			return g.Root
		}
		return commonDir
	}
	return ParentDir(commonDir)
}

// WorkspaceRoot 返回 cwd 在 Antigravity 里归属的工作区根目录（git worktree 归并到主仓库，不在仓库内或路径不存在时按 home 归一化）。
func WorkspaceRoot(cwd, home string) string {
	real, g := ProbeGit(cwd)
	if real == "" {
		return Resolve(home, cwd)
	}
	return cmp.Or(g.CanonicalRoot(), real)
}
