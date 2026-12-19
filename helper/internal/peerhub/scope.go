package peerhub

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxGitMetaBytes = 4096

type peerScope struct {
	Host string `json:"host,omitempty"`
	Repo string `json:"repo,omitempty"`
	Dir  string `json:"dir,omitempty"`
}

// resolveScopeAndBranch 不拉起子进程，直接沿 cwd 向上查找 .git/HEAD（兼容 worktree 的 gitdir 指针）
// 提取仓库名与当前分支名，用于在 list_conversations 中提供低开销上下文定位信息。
func resolveScopeAndBranch(hostName, cwd string) (peerScope, string) {
	dir := strings.TrimSpace(cwd)
	scope := peerScope{
		Host: hostName,
		Dir:  dir,
	}
	if dir == "" {
		return scope, ""
	}
	root, gitDir := findGitDir(dir)
	if root != "" {
		scope.Repo = filepath.Base(root)
	}
	branch := readGitBranch(gitDir)
	return scope, branch
}

func findGitDir(start string) (repoRoot, gitDir string) {
	cur := filepath.Clean(start)
	for {
		dotGit := filepath.Join(cur, ".git")
		info, err := os.Stat(dotGit)
		if err == nil {
			if info.IsDir() {
				return cur, dotGit
			}
			// worktree / submodule: .git 文件首行为 "gitdir: <path>"
			if raw, rerr := readLimitedFile(dotGit, maxGitMetaBytes); rerr == nil {
				firstLine, _, _ := strings.Cut(string(raw), "\n")
				line := strings.TrimSpace(firstLine)
				if after, ok := strings.CutPrefix(line, "gitdir:"); ok {
					target := strings.TrimSpace(after)
					if !filepath.IsAbs(target) {
						target = filepath.Clean(filepath.Join(cur, target))
					}
					return cur, target
				}
			}
			return cur, ""
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", ""
		}
		cur = parent
	}
}

func readLimitedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

func readGitBranch(gitDir string) string {
	if gitDir == "" {
		return ""
	}
	raw, err := readLimitedFile(filepath.Join(gitDir, "HEAD"), maxGitMetaBytes)
	if err != nil {
		return ""
	}
	firstLine, _, _ := strings.Cut(string(raw), "\n")
	line := strings.TrimSpace(firstLine)
	if ref, ok := strings.CutPrefix(line, "ref:"); ok {
		ref = strings.TrimSpace(ref)
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			return branch
		}
		return ref
	}
	if runes := []rune(line); len(runes) >= 7 {
		return string(runes[:7])
	}
	return line
}
