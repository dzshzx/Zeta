package peerhub

import (
	"os"
	"path/filepath"
	"strings"
)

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
			// worktree / submodule: .git 文件内为 "gitdir: <path>"
			if raw, rerr := os.ReadFile(dotGit); rerr == nil {
				line := strings.TrimSpace(string(raw))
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

func readGitBranch(gitDir string) string {
	if gitDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	if ref, ok := strings.CutPrefix(line, "ref:"); ok {
		ref = strings.TrimSpace(ref)
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			return branch
		}
		return ref
	}
	if len(line) >= 7 {
		return line[:7]
	}
	return line
}
