package conv

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	worktreeBackendWT        = "wt"
	worktreeBackendGit       = "git"
	worktreeDiffStatMaxRunes = 1200
)

type worktreeCreateRequest struct {
	taskID     string
	parentCwd  string
	repoRoot   string
	commonDir  string
	baseRef    string
	baseCommit string
	branch     string
	checkPath  func(path string) error
}

type worktreeCreateResult struct {
	path    string
	branch  string
	backend string
}

type worktreeStatus struct {
	exists       bool
	dirty        bool
	changedFiles int
	aheadCommits int
	diffStat     string
}

type delegationWorktreeDriver interface {
	Create(req worktreeCreateRequest) (worktreeCreateResult, error)
	Remove(repoRoot, wtPath, branch, backend string, force bool) error
	Inspect(wtPath, baseCommit string) worktreeStatus
}

type defaultWorktreeDriver struct {
	wtBin        string
	wtConfig     string
	baseDir      string
	forceBackend string
}

func (m *Manager) defaultWorktreeBaseDir() string {
	store := m.delegationsStore()
	if store != nil && store.path != "" {
		return filepath.Join(filepath.Dir(store.path), "delegation-worktrees")
	}
	if home := strings.TrimSpace(m.deps.Store.Home); home != "" {
		return filepath.Join(home, ".cache", "zeta", "core", "delegation-worktrees")
	}
	return ""
}

func (m *Manager) worktreeDriver() delegationWorktreeDriver {
	if m.wtDriver != nil {
		return m.wtDriver
	}
	return defaultWorktreeDriver{
		baseDir: m.defaultWorktreeBaseDir(),
	}
}

func runCmdSplit(name string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.Command(name, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func runGit(args ...string) (stdout, stderr string, err error) {
	return runCmdSplit("git", args...)
}

func cmdExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func trimCmdErr(stderr string, err error) string {
	s := strings.TrimSpace(stderr)
	if s == "" && err != nil {
		s = err.Error()
	}
	return fsutil.RunePrefix(s, 400)
}

func resolveCanonicalPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = filepath.Clean(resolved)
	}
	return p
}

func sanitizeWorktreeSegment(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "task"
	}
	return out
}

func defaultDelegationBranch(taskID string) string {
	short := strings.TrimPrefix(strings.TrimSpace(taskID), "del-")
	return "zeta-del/" + sanitizeWorktreeSegment(short)
}

func (m *Manager) pathOccupants(targetPath string) []PathOccupant {
	if m.deps.Coord.PathOccupants != nil {
		return m.deps.Coord.PathOccupants(targetPath)
	}
	return nil
}

func (m *Manager) checkWorktreePathConflicts(taskID, targetPath string) error {
	resolved := resolveCanonicalPath(targetPath)
	if resolved == "" {
		return errors.New("empty worktree target path")
	}
	for _, other := range m.delegationsStore().AllActive() {
		if other.TaskID == taskID || !other.IsActive() || !other.isWritable() || other.WorktreePath == "" {
			continue
		}
		if resolveCanonicalPath(other.WorktreePath) == resolved {
			return fmt.Errorf("worktree path %s is already occupied by active delegated task %s", targetPath, other.TaskID)
		}
	}
	if holders := m.pathOccupants(targetPath); len(holders) > 0 {
		h := holders[0]
		return fmt.Errorf("worktree path %s is occupied by live process pid=%d harness=%s session=%s delegated=%v",
			targetPath, h.PID, h.Harness, h.Session, h.Delegated)
	}
	return nil
}

func (m *Manager) checkWorktreeBranchConflicts(taskID, repoRoot, branch string) error {
	resolvedRepo := resolveCanonicalPath(repoRoot)
	for _, other := range m.delegationsStore().AllActive() {
		if other.TaskID == taskID || !other.IsActive() || !other.isWritable() || other.WorktreeBranch == "" {
			continue
		}
		if other.WorktreeBranch != branch {
			continue
		}
		if other.WorktreeRepoRoot == "" || resolveCanonicalPath(other.WorktreeRepoRoot) == resolvedRepo {
			return fmt.Errorf("branch %q is already occupied by active delegated task %s", branch, other.TaskID)
		}
	}
	return nil
}

func listCheckedOutBranches(repoRoot string) (map[string]string, error) {
	stdout, stderr, err := runGit("-C", repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("failed to list git worktrees: %s", trimCmdErr(stderr, err))
	}
	branches := map[string]string{}
	var curPath string
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			curPath = ""
		case strings.HasPrefix(line, "worktree "):
			curPath = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "branch refs/heads/"):
			br := strings.TrimPrefix(line, "branch refs/heads/")
			branches[br] = curPath
		}
	}
	return branches, nil
}

func gitBranchExists(repoRoot, branch string) (bool, error) {
	_, stderr, err := runGit("-C", repoRoot, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err == nil {
		return true, nil
	}
	if cmdExitCode(err) == 1 {
		return false, nil
	}
	return false, fmt.Errorf("failed to verify branch %q: %s", branch, trimCmdErr(stderr, err))
}

func (m *Manager) createDelegatedWorktree(taskID, cwd, baseRef, branch string) (worktreeCreateResult, string, string, error) {
	if strings.HasPrefix(baseRef, "-") {
		return worktreeCreateResult{}, "", "", fmt.Errorf("invalid base_ref %q", baseRef)
	}
	if strings.HasPrefix(branch, "-") {
		return worktreeCreateResult{}, "", "", fmt.Errorf("invalid branch %q", branch)
	}

	repoTop, stderr, err := runGit("-C", cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return worktreeCreateResult{}, "", "", fmt.Errorf("writable delegation requires a valid Git repository: %s", trimCmdErr(stderr, err))
	}
	repoRoot := resolveCanonicalPath(repoTop)
	if repoRoot == "" {
		return worktreeCreateResult{}, "", "", errors.New("writable delegation failed to resolve Git repository root")
	}

	commonRaw, stderr, err := runGit("-C", cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return worktreeCreateResult{}, "", "", fmt.Errorf("writable delegation failed to resolve git common dir: %s", trimCmdErr(stderr, err))
	}
	commonDir := resolveCanonicalPath(commonRaw)

	effBaseRef := cmp.Or(strings.TrimSpace(baseRef), "HEAD")
	baseCommitRaw, stderr, err := runGit("-C", repoRoot, "rev-parse", "--verify", effBaseRef+"^{commit}")
	if err != nil {
		return worktreeCreateResult{}, "", "", fmt.Errorf("writable delegation failed to resolve base commit %q (repo may have no commits or invalid base_ref): %s", effBaseRef, trimCmdErr(stderr, err))
	}
	baseCommit := strings.TrimSpace(baseCommitRaw)
	if baseCommit == "" {
		return worktreeCreateResult{}, "", "", fmt.Errorf("writable delegation resolved empty base commit for %q", effBaseRef)
	}

	effBranch := strings.TrimSpace(branch)
	if effBranch == "" {
		effBranch = defaultDelegationBranch(taskID)
	}
	if _, stderr, err := runGit("check-ref-format", "--branch", effBranch); err != nil {
		return worktreeCreateResult{}, "", "", fmt.Errorf("invalid branch name %q: %s", effBranch, trimCmdErr(stderr, err))
	}
	if exists, err := gitBranchExists(repoRoot, effBranch); err != nil {
		return worktreeCreateResult{}, "", "", err
	} else if exists {
		return worktreeCreateResult{}, "", "", fmt.Errorf("branch %q already exists (refusing to reuse or overwrite)", effBranch)
	}
	checkedOut, err := listCheckedOutBranches(repoRoot)
	if err != nil {
		return worktreeCreateResult{}, "", "", err
	}
	if wtPath, ok := checkedOut[effBranch]; ok {
		return worktreeCreateResult{}, "", "", fmt.Errorf("branch %q is already checked out at %s", effBranch, wtPath)
	}
	if err := m.checkWorktreeBranchConflicts(taskID, repoRoot, effBranch); err != nil {
		return worktreeCreateResult{}, "", "", err
	}

	drv := m.worktreeDriver()
	checkedPath := false
	res, err := drv.Create(worktreeCreateRequest{
		taskID:     taskID,
		parentCwd:  cwd,
		repoRoot:   repoRoot,
		commonDir:  commonDir,
		baseRef:    effBaseRef,
		baseCommit: baseCommit,
		branch:     effBranch,
		checkPath: func(p string) error {
			checkedPath = true
			return m.checkWorktreePathConflicts(taskID, p)
		},
	})
	if err != nil {
		return worktreeCreateResult{}, "", "", err
	}
	if err := validateCreatedWorktree(res.path, repoRoot, cwd); err != nil {
		return worktreeCreateResult{}, "", "", err
	}
	if !checkedPath {
		if err := m.checkWorktreePathConflicts(taskID, res.path); err != nil {
			return worktreeCreateResult{}, "", "", err
		}
	}
	return res, repoRoot, baseCommit, nil
}

func validateCreatedWorktree(wtPath, repoRoot, parentCwd string) error {
	if strings.TrimSpace(wtPath) == "" {
		return errors.New("worktree backend returned empty path")
	}
	fi, err := os.Stat(wtPath)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("created worktree path %q does not exist or is not a directory", wtPath)
	}
	resolvedWT := resolveCanonicalPath(wtPath)
	resolvedRepo := resolveCanonicalPath(repoRoot)
	resolvedParent := resolveCanonicalPath(parentCwd)
	if resolvedWT == resolvedRepo || resolvedWT == resolvedParent {
		return fmt.Errorf("created worktree path %q must be distinct from repository root and parent cwd", wtPath)
	}
	gitPtr := filepath.Join(wtPath, ".git")
	if _, err := os.Stat(gitPtr); err != nil {
		return fmt.Errorf("created worktree path %q is missing .git worktree pointer: %w", wtPath, err)
	}
	return nil
}

func (d defaultWorktreeDriver) resolveWTBin() (string, bool) {
	if strings.TrimSpace(d.wtBin) != "" {
		return d.wtBin, true
	}
	p, err := exec.LookPath("wt")
	if err != nil || p == "" {
		return "", false
	}
	return p, true
}

func (d defaultWorktreeDriver) pickBackend() (backend string, wtBin string, err error) {
	pref := strings.ToLower(strings.TrimSpace(cmp.Or(d.forceBackend, os.Getenv("ZETA_DELEGATION_WORKTREE_BACKEND"))))
	switch pref {
	case worktreeBackendGit:
		return worktreeBackendGit, "", nil
	case worktreeBackendWT:
		bin, ok := d.resolveWTBin()
		if !ok {
			return "", "", errors.New("ZETA_DELEGATION_WORKTREE_BACKEND=wt requested, but wt binary was not found in PATH")
		}
		return worktreeBackendWT, bin, nil
	case "":
		if bin, ok := d.resolveWTBin(); ok {
			return worktreeBackendWT, bin, nil
		}
		return worktreeBackendGit, "", nil
	default:
		return "", "", fmt.Errorf("unsupported worktree backend %q (allowed: wt, git)", pref)
	}
}

func (d defaultWorktreeDriver) Create(req worktreeCreateRequest) (worktreeCreateResult, error) {
	backend, wtBin, err := d.pickBackend()
	if err != nil {
		return worktreeCreateResult{}, err
	}
	if backend == worktreeBackendWT {
		return d.createWithWT(wtBin, req)
	}
	return d.createWithGit(req)
}

func (d defaultWorktreeDriver) createWithWT(wtBin string, req worktreeCreateRequest) (worktreeCreateResult, error) {
	args := []string{"-C", req.repoRoot}
	if strings.TrimSpace(d.wtConfig) != "" {
		args = append(args, "--config", d.wtConfig)
	}
	args = append(args, "switch", "--create", req.branch, "--base", req.baseCommit, "--no-cd", "--format=json", "--yes")
	stdout, stderr, err := runCmdSplit(wtBin, args...)
	if err != nil {
		return worktreeCreateResult{}, fmt.Errorf("wt switch --create failed: %s", trimCmdErr(stderr, err))
	}
	var out struct {
		Path   string `json:"path"`
		Branch string `json:"branch"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil {
		return worktreeCreateResult{}, fmt.Errorf("failed to parse wt switch JSON output: %w (stderr: %s)", err, trimCmdErr(stderr, nil))
	}
	if strings.TrimSpace(out.Path) == "" || strings.TrimSpace(out.Branch) == "" {
		return worktreeCreateResult{}, fmt.Errorf("wt switch JSON output missing path or branch: %s", strings.TrimSpace(stdout))
	}
	return worktreeCreateResult{
		path:    filepath.Clean(strings.TrimSpace(out.Path)),
		branch:  strings.TrimSpace(out.Branch),
		backend: worktreeBackendWT,
	}, nil
}

func (d defaultWorktreeDriver) createWithGit(req worktreeCreateRequest) (worktreeCreateResult, error) {
	baseDir := strings.TrimSpace(d.baseDir)
	if baseDir == "" {
		return worktreeCreateResult{}, errors.New("cannot determine core delegation worktree directory")
	}
	repoName := sanitizeWorktreeSegment(filepath.Base(req.repoRoot))
	shortID := sanitizeWorktreeSegment(strings.TrimPrefix(req.taskID, "del-"))
	targetPath := filepath.Join(baseDir, repoName+"--"+shortID)
	if _, err := os.Stat(targetPath); err == nil {
		return worktreeCreateResult{}, fmt.Errorf("worktree target path %s already exists", targetPath)
	}
	if req.checkPath != nil {
		if err := req.checkPath(targetPath); err != nil {
			return worktreeCreateResult{}, err
		}
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return worktreeCreateResult{}, fmt.Errorf("failed to create delegation worktree base dir: %w", err)
	}
	if _, stderr, err := runGit("-C", req.repoRoot, "worktree", "add", "-b", req.branch, targetPath, req.baseCommit); err != nil {
		return worktreeCreateResult{}, fmt.Errorf("git worktree add failed: %s", trimCmdErr(stderr, err))
	}
	return worktreeCreateResult{
		path:    filepath.Clean(targetPath),
		branch:  req.branch,
		backend: worktreeBackendGit,
	}, nil
}

func (d defaultWorktreeDriver) Remove(repoRoot, wtPath, branch, backend string, force bool) error {
	_, statErr := os.Stat(wtPath)
	exists := statErr == nil
	if !exists {
		if repoRoot != "" {
			if _, stderr, err := runGit("-C", repoRoot, "worktree", "prune"); err != nil {
				return fmt.Errorf("git worktree prune failed: %s", trimCmdErr(stderr, err))
			}
			if branch != "" {
				if brExists, err := gitBranchExists(repoRoot, branch); err != nil {
					return err
				} else if brExists {
					flag := "-d"
					if force {
						flag = "-D"
					}
					if _, stderr, err := runGit("-C", repoRoot, "branch", flag, branch); err != nil {
						return fmt.Errorf("git branch %s %s failed: %s", flag, branch, trimCmdErr(stderr, err))
					}
				}
			}
		}
		return nil
	}

	if backend == worktreeBackendWT {
		wtBin, ok := d.resolveWTBin()
		if !ok {
			return errors.New("wt binary not found in PATH while removing wt-managed worktree")
		}
		args := []string{"-C", repoRoot}
		if strings.TrimSpace(d.wtConfig) != "" {
			args = append(args, "--config", d.wtConfig)
		}
		args = append(args, "remove", branch, "--foreground", "--format=json", "--yes")
		if force {
			args = append(args, "--force", "-D")
		}
		if _, stderr, err := runCmdSplit(wtBin, args...); err != nil {
			return fmt.Errorf("wt remove failed: %s", trimCmdErr(stderr, err))
		}
		return nil
	}

	rmArgs := []string{"-C", repoRoot, "worktree", "remove"}
	if force {
		rmArgs = append(rmArgs, "--force")
	}
	rmArgs = append(rmArgs, wtPath)
	if _, stderr, err := runGit(rmArgs...); err != nil {
		return fmt.Errorf("git worktree remove failed: %s", trimCmdErr(stderr, err))
	}
	if branch != "" {
		if brExists, err := gitBranchExists(repoRoot, branch); err != nil {
			return err
		} else if brExists {
			flag := "-d"
			if force {
				flag = "-D"
			}
			if _, stderr, err := runGit("-C", repoRoot, "branch", flag, branch); err != nil {
				return fmt.Errorf("git branch %s %s failed: %s", flag, branch, trimCmdErr(stderr, err))
			}
		}
	}
	return nil
}

func (d defaultWorktreeDriver) Inspect(wtPath, baseCommit string) worktreeStatus {
	return inspectWorktreeStatus(wtPath, baseCommit)
}

func inspectWorktreeStatus(wtPath, baseCommit string) worktreeStatus {
	if strings.TrimSpace(wtPath) == "" {
		return worktreeStatus{}
	}
	fi, err := os.Stat(wtPath)
	if err != nil || !fi.IsDir() {
		return worktreeStatus{exists: false}
	}
	st := worktreeStatus{exists: true}
	var porcelainLines []string
	if statusOut, _, err := runGit("-C", wtPath, "status", "--porcelain=v1"); err == nil {
		for _, line := range strings.Split(statusOut, "\n") {
			if strings.TrimSpace(line) != "" {
				porcelainLines = append(porcelainLines, strings.TrimRight(line, "\r"))
			}
		}
		st.changedFiles = len(porcelainLines)
		st.dirty = st.changedFiles > 0
	}
	if strings.TrimSpace(baseCommit) != "" {
		if aheadOut, _, err := runGit("-C", wtPath, "rev-list", "--count", baseCommit+"..HEAD"); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(aheadOut)); err == nil && n > 0 {
				st.aheadCommits = n
			}
		}
		if diffOut, _, err := runGit("-C", wtPath, "diff", "--stat", baseCommit); err == nil {
			trimmed := strings.TrimSpace(diffOut)
			if trimmed != "" {
				st.diffStat = fsutil.RunePrefix(trimmed, worktreeDiffStatMaxRunes)
			}
		}
	}
	if st.diffStat == "" && len(porcelainLines) > 0 {
		st.diffStat = fsutil.RunePrefix(strings.Join(porcelainLines, "\n"), worktreeDiffStatMaxRunes)
	}
	return st
}

// CleanupDelegation 显式移除归属父会话的已结束可写委派任务的 Git worktree 与分支；
// 若存在未提交改动或领先基线的提交且未传 force=true，则 fail-closed 拒绝并返回清晰说明。
func (m *Manager) CleanupDelegation(req DelegationCleanupRequest) (DelegationTask, error) {
	if m.isReleased() {
		return DelegationTask{}, errClosed
	}
	if req.ParentDelegated {
		return DelegationTask{}, errors.New("single-layer delegation limit (depth=1): delegated child sessions cannot clean up delegations")
	}
	if strings.TrimSpace(req.ParentSession) == "" {
		return DelegationTask{}, errors.New("missing parent session id")
	}
	taskID := strings.TrimSpace(req.TaskID)
	if taskID == "" {
		return DelegationTask{}, errors.New("task_id is required")
	}
	store := m.delegationsStore()
	cur, ok := store.Get(taskID)
	if !ok || cur.ParentSession != req.ParentSession {
		return DelegationTask{}, fmt.Errorf("delegated task %s not found for current session", taskID)
	}
	if cur.IsActive() {
		return DelegationTask{}, fmt.Errorf("delegated task %s round %d is still active (%s); cancel or wait before cleanup", taskID, cur.CurrentRound, cur.ExecStatus)
	}
	if !cur.isWritable() || cur.WorktreePath == "" {
		return DelegationTask{}, fmt.Errorf("delegated task %s has no managed worktree", taskID)
	}
	if cur.WorktreeStatus == sessionproto.WorktreeStatusCleaned {
		return cur, nil
	}

	drv := m.worktreeDriver()
	st := drv.Inspect(cur.WorktreePath, cur.WorktreeBaseCommit)
	if st.exists && (st.dirty || st.aheadCommits > 0) && !req.Force {
		_, _ = store.Update(taskID, func(t *DelegationTask) error {
			if t.WorktreeStatus == sessionproto.WorktreeStatusCleaned {
				return nil
			}
			t.applyWorktreeStatus(st, sessionproto.WorktreeStatusPreserved)
			return nil
		})
		m.refreshParentAgentTree(cur.ParentSession)
		return DelegationTask{}, fmt.Errorf("refusing to remove worktree for %s: %d uncommitted file(s), %d commit(s) ahead of base_commit (pass force=true to discard)",
			taskID, st.changedFiles, st.aheadCommits)
	}

	if cur.ChildSession != "" {
		if child := m.openSession(cur.ChildSession); child != nil {
			_, _ = child.Call(func() (any, error) {
				if child.delegatedTaskID == taskID && !child.active() && len(child.holders) == 0 && child.leaseCount == 0 {
					child.closeProcess(false)
				}
				return nil, nil
			})
		}
	}
	if err := drv.Remove(cur.WorktreeRepoRoot, cur.WorktreePath, cur.WorktreeBranch, cur.WorktreeBackend, req.Force); err != nil {
		return DelegationTask{}, err
	}
	updated, updErr := store.Update(taskID, func(t *DelegationTask) error {
		t.WorktreeStatus = sessionproto.WorktreeStatusCleaned
		t.WorktreeDirty = false
		t.WorktreeChangedFiles = 0
		t.WorktreeAheadCommits = 0
		t.WorktreeDiffStat = ""
		return nil
	})
	if updErr != nil {
		return DelegationTask{}, fmt.Errorf("worktree removed but failed to persist cleaned status: %w", updErr)
	}
	m.refreshParentAgentTree(cur.ParentSession)
	return updated, nil
}
