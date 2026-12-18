// Package gitreview 在工作目录所在的主机读取 Git 文件清单和逐文件补丁。
package gitreview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const (
	maxFiles = 2000
	maxPatch = 1 << 20
	maxList  = 4 << 20
)

var (
	noRepo     = fsutil.NewCodedError(coreapi.ReviewNoRepo, errors.New("当前目录不在 Git 工作区内"))
	badRef     = fsutil.NewCodedError(coreapi.ReviewBadRef, errors.New("找不到所选的分支或提交"))
	missingGit = fsutil.NewCodedError(coreapi.ReviewMissingGit, errors.New("找不到 Git"))
	readError  = fsutil.NewCodedError(coreapi.ReviewError, errors.New("无法读取 Git 变更"))
	sha        = regexp.MustCompile(`^[a-fA-F0-9]{4,64}$`)
)

type repo struct {
	parent  context.Context
	ctx     context.Context
	dir     string
	options []string
	env     []string
}

func (r *repo) parentErr() error {
	if r.parent != nil {
		return r.parent.Err()
	}
	return nil
}

func (r *repo) mapErr(err, fallback error) error {
	if perr := r.parentErr(); perr != nil {
		return perr
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return fallback
}

// Read 的入口只接收受限的比较范围、引用和路径，既不接收命令行也不接收任意 revision 表达式，
// 并允许通过父上下文在客户端断开或退出时提前中止 git 子进程。
func Read(ctx context.Context, q coreapi.ReviewQuery) (coreapi.ReviewResult, error) {
	var result coreapi.ReviewResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if len(q.Cwd) > 4096 || len(q.Path) > 4096 || !filepath.IsAbs(q.Cwd) || q.Context < 0 || q.Context > 1000 || (q.Path != "" && !validPath(q.Path)) {
		return result, readError
	}
	if q.Context == 0 {
		q.Context = 3
	}
	parentCtx := ctx
	ctx, cancel := context.WithTimeout(parentCtx, 12*time.Second)
	defer cancel()
	r := repo{parent: parentCtx, ctx: ctx, dir: q.Cwd}
	if err := r.open(); err != nil {
		return result, err
	}
	result.Root = r.dir
	if q.Scope == coreapi.ReviewRepository {
		if q.Path != "" || q.Base != "" || q.Commit != "" {
			return coreapi.ReviewResult{}, readError
		}
		branch, err := r.text("symbolic-ref", "--short", "-q", "HEAD")
		if err != nil {
			if perr := r.parentErr(); perr != nil {
				return coreapi.ReviewResult{}, perr
			}
		} else {
			result.Branch = branch
		}
		return result, nil
	}
	args, err := r.comparison(q, &result)
	if err != nil {
		return result, err
	}
	args = append(args, "--no-textconv", "--no-ext-diff", "--no-color", "--no-renames", "--ignore-submodules=dirty")
	if q.Path == "" {
		err = r.files(args, &result)
	} else {
		err = r.patch(args, q, &result)
	}
	if err == nil && (q.Scope == "uncommitted" || q.Scope == "unstaged") {
		err = r.untracked(q.Path, &result)
	}
	return result, err
}

func validPath(p string) bool {
	return filepath.IsLocal(p) && filepath.Clean(p) == p && utf8.ValidString(p) &&
		!strings.ContainsRune(p, 0) && !strings.Contains("/"+p+"/", "/.git/") && p != "."
}

func (r *repo) open() error {
	r.env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "LC_ALL=C")
	// 不继承启动进程所在仓库的定位，保留主机 Git 配置中的全局忽略规则。
	r.env = slices.DeleteFunc(r.env, func(s string) bool {
		name, _, _ := strings.Cut(s, "=")
		switch name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_EXTERNAL_DIFF":
			return true
		}
		return false
	})
	r.options = []string{"--no-pager", "--literal-pathspecs", "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.quotePath=false", "-c", "diff.relative=false"}
	root, err := r.text("rev-parse", "--show-toplevel")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return missingGit
		}
		return r.mapErr(err, noRepo)
	}
	cwd, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		return noRepo
	}
	rel, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(rel) {
		return noRepo
	}
	r.dir = root
	// --no-ext-diff 和 --no-textconv 不会屏蔽工作树的 clean/process 过滤器。
	keys, err := r.text("config", "-z", "--name-only", "--get-regexp", `^filter\..*\.(clean|process|required)$`)
	if err != nil && !exitOne(err) {
		return r.mapErr(err, readError)
	}
	for key := range strings.SplitSeq(keys, "\x00") {
		if key == "" {
			continue
		}
		if strings.Contains(key, "=") {
			return readError
		}
		value := ""
		if strings.HasSuffix(key, ".required") {
			value = "false"
		}
		r.options = append(r.options, "-c", key+"="+value)
	}
	return nil
}

func exitOne(err error) bool {
	e, ok := errors.AsType[*exec.ExitError](err)
	return ok && e.ExitCode() == 1
}

// 超限时提前关闭管道；片段只用于显示，引用与配置等控制数据绝不截取后使用。
func (r *repo) run(limit int, args ...string) ([]byte, bool, error) {
	cmd := exec.CommandContext(r.ctx, "git", append(slices.Clip(r.options), args...)...)
	cmd.Dir, cmd.Env = r.dir, r.env
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err = cmd.Start(); err != nil {
		return nil, false, err
	}
	data, readErr := io.ReadAll(io.LimitReader(out, int64(limit+1)))
	_ = out.Close()
	err = cmd.Wait()
	if r.ctx.Err() != nil {
		return nil, false, r.ctx.Err()
	}
	if readErr != nil {
		return nil, false, readErr
	}
	if len(data) > limit {
		return data[:limit], true, nil
	}
	return data, false, err
}

func (r *repo) text(args ...string) (string, error) {
	b, cut, err := r.run(256<<10, args...)
	if cut {
		return "", readError
	}
	return strings.TrimSuffix(string(b), "\n"), err
}

func (r *repo) comparison(q coreapi.ReviewQuery, out *coreapi.ReviewResult) ([]string, error) {
	head, err := r.text("rev-parse", "--quiet", "--verify", "HEAD")
	if err != nil && !exitOne(err) {
		return nil, r.mapErr(err, readError)
	}
	if q.Path == "" {
		branch, err := r.text("symbolic-ref", "--short", "-q", "HEAD")
		if err != nil {
			if perr := r.parentErr(); perr != nil {
				return nil, perr
			}
		} else {
			out.Branch = branch
		}
	}
	if q.Path == "" || q.Scope == "branch" {
		refs, err := r.text("for-each-ref", "--count=500", "--format=%(refname:short)", "refs/heads", "refs/remotes")
		if err != nil {
			return nil, r.mapErr(err, readError)
		}
		if refs != "" {
			out.Branches = strings.Split(refs, "\n")
		}
	}
	if q.Path == "" && head != "" {
		log, cut, err := r.run(128<<10, "log", "--no-show-signature", "--no-decorate", "--max-count=50", "--format=%H %s", "-z", head, "--")
		if err != nil {
			return nil, r.mapErr(err, readError)
		}
		if cut {
			log = log[:bytes.LastIndexByte(log, 0)+1]
		}
		for line := range bytes.SplitSeq(log, []byte{0}) {
			if id, title, ok := strings.Cut(string(line), " "); ok {
				out.Commits = append(out.Commits, coreapi.ReviewCommit{SHA: id, Subject: title})
			}
		}
	}
	switch q.Scope {
	case "unstaged":
		return []string{"diff"}, nil
	case "staged":
		return []string{"diff", "--cached"}, nil
	case "uncommitted":
		if head == "" {
			// 初次提交前，暂存区和工作树一并与空树比较，hash-object 不加 -w 不落盘。
			head, err = r.text("hash-object", "-t", "tree", "--stdin")
			if err != nil {
				return nil, r.mapErr(err, readError)
			}
		}
		return []string{"diff", head}, nil
	case "commit":
		id := q.Commit
		if id == "" {
			id = head
		}
		if !sha.MatchString(id) {
			return nil, badRef
		}
		out.Commit, err = r.text("rev-parse", "--verify", "--quiet", id+"^{commit}")
		if err != nil {
			return nil, r.mapErr(err, badRef)
		}
		return []string{"diff-tree", "-r", "--root", "--no-commit-id", "--diff-merges=first-parent", out.Commit}, nil
	case "branch":
		base := q.Base
		if base == "" {
			upstream, err := r.text("rev-parse", "--abbrev-ref", "@{upstream}")
			if err != nil {
				if perr := r.parentErr(); perr != nil {
					return nil, perr
				}
			}
			for _, name := range []string{upstream, "origin/main", "main", "origin/master", "master"} {
				if slices.Contains(out.Branches, name) {
					base = name
					break
				}
			}
			if base == "" && len(out.Branches) > 0 {
				base = out.Branches[0]
			}
		}
		if head == "" || strings.HasPrefix(base, "-") || !slices.Contains(out.Branches, base) {
			return nil, badRef
		}
		out.Base = base
		if q.Path != "" {
			out.Branches = nil
		}
		common, err := r.text("merge-base", base, head)
		if err != nil {
			return nil, r.mapErr(err, badRef)
		}
		return []string{"diff", common, head}, nil
	default:
		return nil, readError
	}
}

func (r *repo) files(args []string, out *coreapi.ReviewResult) error {
	data, cut, err := r.run(maxList, append(args, "--raw", "--numstat", "-z", "--")...)
	if err != nil {
		return r.mapErr(err, readError)
	}
	out.Truncated = cut
	// --no-renames 使每条 raw 状态只跟一个路径；-z 让制表符、空格、换行都能原样保留。
	indices := make(map[string]int)
	for len(data) > 0 {
		line, tail, ok := bytes.Cut(data, []byte{0})
		if !ok {
			break
		}
		data = tail
		if len(line) > 0 && line[0] == ':' {
			name, tail, ok := bytes.Cut(data, []byte{0})
			if !ok {
				break
			}
			data = tail
			path := string(name)
			if !validPath(path) {
				out.Truncated = true
				continue
			}
			if _, found := indices[path]; found {
				continue
			}
			if len(out.Files) == maxFiles {
				out.Truncated = true
				continue
			}
			indices[path] = len(out.Files)
			out.Files = append(out.Files, coreapi.ReviewFile{Path: path, Status: string(line[len(line)-1])})
			continue
		}
		parts := bytes.SplitN(line, []byte{'\t'}, 3)
		if len(parts) != 3 {
			continue
		}
		idx, ok := indices[string(parts[2])]
		if !ok {
			continue
		}
		f := &out.Files[idx]
		f.Binary = string(parts[0]) == "-"
		f.Added, _ = strconv.Atoi(string(parts[0]))
		f.Deleted, _ = strconv.Atoi(string(parts[1]))
	}
	return nil
}

func (r *repo) patch(args []string, q coreapi.ReviewQuery, out *coreapi.ReviewResult) error {
	data, cut, err := r.run(maxPatch, append(args, "--raw", "-z", "--src-prefix=a/", "--dst-prefix=b/", "-U"+strconv.Itoa(q.Context), "--", q.Path)...)
	if err != nil {
		return r.mapErr(err, readError)
	}
	if len(data) == 0 {
		return nil
	}
	// Git 将目录路径理解为整棵子树。只在每条原始记录均命中所选文件时才返回补丁。
	header, patch, ok := bytes.Cut(data, []byte{0, 0})
	if !ok {
		return readError
	}
	for len(header) > 0 {
		_, rest, ok := bytes.Cut(header, []byte{0})
		name, tail, _ := bytes.Cut(rest, []byte{0})
		if !ok || string(name) != q.Path {
			return readError
		}
		header = tail
	}
	data = patch
	out.Truncated = cut
	out.Binary = bytes.Contains(data, []byte("\nBinary files "))
	out.Diff = strings.ToValidUTF8(string(data), "�")
	return nil
}
