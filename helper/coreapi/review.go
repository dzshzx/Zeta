package coreapi

import "context"

// files.review 失败时的 code。出错时不透传 Git 的原始输出。
const (
	ReviewNoRepo     = "review_no_repo"
	ReviewBadRef     = "review_bad_ref"
	ReviewMissingGit = "review_missing_git"
	ReviewError      = "review_error"
)

// ReviewRepository 只查工作区根目录和分支，不读文件清单、提交或补丁。
const ReviewRepository = "repository"

// ReviewQuery 以指定主机上的 Cwd 定位仓库。比较时 Path 为空取总览，非空只取仓库内该相对路径的补丁。
type ReviewQuery struct {
	Cwd     string `json:"cwd"`
	Scope   string `json:"scope"`            // repository、uncommitted、unstaged、staged、branch、commit
	Base    string `json:"base,omitempty"`   // branch 的比较基线
	Commit  string `json:"commit,omitempty"` // commit 的十六进制提交号
	Path    string `json:"path,omitempty"`
	Context int    `json:"context,omitempty"` // 补丁上下文行数，0 表示默认的 3 行
}

type ReviewCommit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
}

type ReviewFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"` // A/M/D/T/U 或未跟踪的 ?；移动按删除和新增列出
	Added     int    `json:"added"`
	Deleted   int    `json:"deleted"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"` // 未跟踪的大文件未完整计数
}

// ReviewResult 的分支与提交候选仅随总览下发。Diff 是包含文件头的统一格式补丁。
type ReviewResult struct {
	Root      string         `json:"root"`
	Branch    string         `json:"branch,omitempty"`
	Base      string         `json:"base,omitempty"`
	Commit    string         `json:"commit,omitempty"`
	Branches  []string       `json:"branches,omitempty"`
	Commits   []ReviewCommit `json:"commits,omitempty"`
	Files     []ReviewFile   `json:"files,omitempty"`
	Diff      string         `json:"diff,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
	Binary    bool           `json:"binary,omitempty"`
}

// Review 只在当前主机上读取，不刷新远端引用，也不写索引。
func (cl *Client) Review(ctx context.Context, q ReviewQuery) (ReviewResult, error) {
	return get[ReviewResult](ctx, cl.c, "files.review", params{"query": q})
}
