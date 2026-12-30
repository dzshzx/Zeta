package conv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func isolateGitEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("ZETA_DELEGATION_WORKTREE_BACKEND", "git")
}

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", full...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v 失败: %v\nstderr: %s", args, err, errBuf.String())
	}
	return strings.TrimSpace(out.String())
}

func initTempGitRepo(t *testing.T, withCommit bool) string {
	t.Helper()
	isolateGitEnv(t)
	repo := filepath.Join(t.TempDir(), "sample-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	testGit(t, repo, "init", "-b", "main")
	testGit(t, repo, "config", "user.name", "Zeta Test")
	testGit(t, repo, "config", "user.email", "test@zeta.local")
	if withCommit {
		if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		testGit(t, repo, "add", "README.md")
		testGit(t, repo, "commit", "-m", "initial commit")
	}
	return repo
}

func argValue(args []string, flag string) (string, bool) {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func fakeLinkSent(link *fakeLink) [][]byte {
	link.mu.Lock()
	defer link.mu.Unlock()
	return slices.Clone(link.sent)
}

func hasControlAction(link *fakeLink, action bridgeproto.ControlAction) []bridgeproto.ControlRequestBody {
	var matched []bridgeproto.ControlRequestBody
	for _, raw := range fakeLinkSent(link) {
		f, body, err := bridgeproto.Decode(raw)
		if err != nil || f.Kind != bridgeproto.KindControlRequest {
			continue
		}
		req, ok := body.(bridgeproto.ControlRequestBody)
		if ok && req.Action == action {
			matched = append(matched, req)
		}
	}
	return matched
}

func assertPeerDeniedInRules(t *testing.T, link *fakeLink) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		reqs := hasControlAction(link, bridgeproto.ControlApplyFlagSettings)
		for _, r := range reqs {
			s := string(r.RawSettings)
			if strings.Contains(s, "mcp__zeta-peers") && strings.Contains(s, "mcp__zeta-peers__*") {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("子进程未收到 mcp__zeta-peers* 拒绝规则: %v", hasControlAction(link, bridgeproto.ControlApplyFlagSettings))
}

func TestDelegationWorktreeParallelWritableAndCancelIsolation(t *testing.T) {
	repo := initTempGitRepo(t, true)
	storeDir := t.TempDir()
	wtBase := filepath.Join(storeDir, "delegation-worktrees")
	var mu sync.Mutex
	links := map[string]*fakeLink{}
	startOpts := map[string]host.StartOptions{}

	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				l := newFakeLink(opts.Key)
				mu.Lock()
				links[opts.Key] = l
				startOpts[opts.Key] = opts
				mu.Unlock()
				return l, nil
			},
		},
		Store: SessionStore{
			Home:        storeDir,
			PeerLedger:  LoadPeerLedger(filepath.Join(storeDir, "peer.json")),
			Delegations: LoadDelegationStore(filepath.Join(storeDir, "delegations.json")),
		},
	}, func(int, any) {})
	m.wtDriver = defaultWorktreeDriver{baseDir: wtBase, forceBackend: worktreeBackendGit}
	defer m.Release()

	// 并行派发 4 个可写子任务：Agy->Codex、Codex->Agy、Agy->Agy、Codex->Codex
	specs := []struct {
		parentSid, parentH, targetH string
	}{
		{"p-a1", sessionproto.HarnessAgy, sessionproto.HarnessCodex},
		{"p-x1", sessionproto.HarnessCodex, sessionproto.HarnessAgy},
		{"p-a2", sessionproto.HarnessAgy, sessionproto.HarnessAgy},
		{"p-x2", sessionproto.HarnessCodex, sessionproto.HarnessCodex},
	}
	tasks := make([]DelegationTask, 0, len(specs))
	seenPaths := map[string]bool{}
	seenBranches := map[string]bool{}
	for i, sp := range specs {
		task, dedup, err := m.DelegateTask(DelegationRequest{
			ParentSession: sp.parentSid,
			ParentHarness: sp.parentH,
			ParentCwd:     repo,
			TargetHarness: sp.targetH,
			Mode:          sessionproto.DelegatedAccessWrite,
			Task:          fmt.Sprintf("修改子任务 %d", i+1),
		})
		if err != nil || dedup {
			t.Fatalf("派发可写任务 %d (%s->%s) 失败: dedup=%v err=%v", i, sp.parentH, sp.targetH, dedup, err)
		}
		if task.AccessMode != sessionproto.DelegatedAccessWrite || task.WorktreeStatus != sessionproto.WorktreeStatusActive {
			t.Fatalf("任务 %s 模式或 worktree 状态异常: %+v", task.TaskID, task)
		}
		if seenPaths[task.WorktreePath] || seenBranches[task.WorktreeBranch] {
			t.Fatalf("并行可写任务 worktree 或分支重复: %+v", task)
		}
		seenPaths[task.WorktreePath] = true
		seenBranches[task.WorktreeBranch] = true
		if resolveCanonicalPath(task.WorktreePath) == resolveCanonicalPath(repo) {
			t.Fatalf("worktree 不得指向主仓库: %s", task.WorktreePath)
		}
		if fi, err := os.Stat(filepath.Join(task.WorktreePath, ".git")); err != nil || fi.IsDir() {
			t.Fatalf("worktree 缺少 .git 文件指针: %s err=%v", task.WorktreePath, err)
		}
		if status := testGit(t, task.WorktreePath, "status", "--porcelain=v1"); status != "" {
			t.Fatalf("新创建的 worktree 应完全干净（不写入 Zeta 元数据），got=%q", status)
		}
		tasks = append(tasks, task)
	}

	// 核查双引擎可写启动参数与 mcp__zeta-peers* 拒绝规则
	for _, tk := range tasks {
		mu.Lock()
		opts := startOpts[tk.ChildHostKey]
		link := links[tk.ChildHostKey]
		mu.Unlock()
		if opts.Env[sessionproto.DelegatedMark] != "1" {
			t.Fatalf("任务 %s 缺少 %s=1", tk.TaskID, sessionproto.DelegatedMark)
		}
		wtRoot, ok := argValue(opts.Args, "--worktree-root")
		if !ok || wtRoot != tk.WorktreePath {
			t.Fatalf("任务 %s 未透传 --worktree-root=%s: args=%v", tk.TaskID, tk.WorktreePath, opts.Args)
		}
		if tk.ChildHarness == sessionproto.HarnessCodex {
			if mVal, ok := argValue(opts.Args, "--permission-mode"); !ok || mVal != "config" {
				t.Fatalf("Codex 可写委派应使用 --permission-mode config: args=%v", opts.Args)
			}
		} else {
			if slices.Contains(opts.Args, "--permission-mode") {
				t.Fatalf("Antigravity 可写委派不应传入 --permission-mode 覆盖本机默认: args=%v", opts.Args)
			}
			if slices.Contains(opts.Args, "--cli-dir-name") || slices.Contains(opts.Args, "--sandbox") {
				t.Fatalf("Antigravity 可写委派不应切 zeta-ro 或 --sandbox: args=%v", opts.Args)
			}
		}
		assertPeerDeniedInRules(t, link)
	}

	// 在 task[0] 提交变更、在 task[1] 写入未提交改动
	if err := os.WriteFile(filepath.Join(tasks[0].WorktreePath, "a.txt"), []byte("from-a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testGit(t, tasks[0].WorktreePath, "add", "a.txt")
	testGit(t, tasks[0].WorktreePath, "commit", "-m", "commit in task 0")
	if err := os.WriteFile(filepath.Join(tasks[1].WorktreePath, "b.txt"), []byte("from-b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 取消 task[0]，不影响 task[1] 与主工作区
	cancelled, err := m.CancelDelegation(DelegationCancelRequest{
		ParentSession: tasks[0].ParentSession,
		TaskID:        tasks[0].TaskID,
		Reason:        "stop task 0",
	})
	if err != nil || cancelled.ExecStatus != DelegationExecCancelled {
		t.Fatalf("取消 task[0] 失败: %+v err=%v", cancelled, err)
	}
	if cancelled.WorktreeStatus != sessionproto.WorktreeStatusPreserved || cancelled.WorktreeAheadCommits != 1 {
		t.Fatalf("取消后应保留 worktree 并记录领先提交数: %+v", cancelled)
	}
	if _, err := os.Stat(filepath.Join(tasks[0].WorktreePath, "a.txt")); err != nil {
		t.Fatalf("取消后 task[0] 文件应保留: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tasks[1].WorktreePath, "b.txt")); err != nil {
		t.Fatalf("取消 task[0] 不应影响 task[1]: %v", err)
	}
	if mainStatus := testGit(t, repo, "status", "--porcelain=v1"); mainStatus != "" {
		t.Fatalf("主工作区应保持干净，got=%q", mainStatus)
	}

	// Antigravity 可写子会话热态追问：即使首轮桥接上报了 acceptEdits，追问也不得发 set_permission_mode("default") 覆盖
	agyTask := tasks[1]
	mu.Lock()
	agyLink := links[agyTask.ChildHostKey]
	mu.Unlock()
	agyLink.emit(host.Line{N: 1, Data: []byte(busOut("agy", bridgeproto.SessionInitBody{
		SessionID: "agy-wt-1",
		Mode:      bridgeproto.ModeState{Canonical: "acceptEdits"},
	}))})
	agyLink.emit(host.Line{N: 2, Data: []byte(busOut("agy", bridgeproto.AssistantMessageBody{
		MessageID: "m1",
		Blocks:    []bridgeproto.ContentBlock{{Type: "text", Text: "first done"}},
	}))})
	agyLink.emit(host.Line{N: 3, Data: []byte(busOut("agy", bridgeproto.TurnResultBody{Outcome: bridgeproto.OutcomeCompleted}))})
	waitForDelegation(t, m, agyTask.TaskID, func(d DelegationTask) bool {
		return d.ExecStatus == DelegationExecCompleted && d.WorktreeStatus == sessionproto.WorktreeStatusPreserved
	})

	prevModeCalls := len(hasControlAction(agyLink, bridgeproto.ControlSetPermissionMode))
	if _, _, err := m.FollowupDelegation(DelegationFollowupRequest{
		ParentSession: agyTask.ParentSession,
		TaskID:        agyTask.TaskID,
		Message:       "继续补充测试",
	}); err != nil {
		t.Fatalf("Agy 可写追问失败: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if got := hasControlAction(agyLink, bridgeproto.ControlSetPermissionMode); len(got) != prevModeCalls {
		t.Fatalf("Agy 可写热态追问不应发送 set_permission_mode 覆盖本机默认模式: %+v", got)
	}
}

func TestDelegationWorktreePrecheckFailClosed(t *testing.T) {
	nonGit := t.TempDir()
	unborn := initTempGitRepo(t, false)
	repo := initTempGitRepo(t, true)
	testGit(t, repo, "branch", "existing-br")
	otherWT := filepath.Join(t.TempDir(), "other-wt")
	testGit(t, repo, "worktree", "add", "-b", "checked-out-br", otherWT, "HEAD")

	storeDir := t.TempDir()
	wtBase := filepath.Join(storeDir, "delegation-worktrees")
	var occupyNext bool
	spawned := 0
	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				spawned++
				return newFakeLink(opts.Key), nil
			},
		},
		Coord: SessionCoord{
			PathOccupants: func(path string) []PathOccupant {
				if occupyNext {
					return []PathOccupant{{PID: 99999, Harness: "codex", Session: "ext-1", Cwd: path}}
				}
				return nil
			},
		},
		Store: SessionStore{
			Home:        storeDir,
			Delegations: LoadDelegationStore(filepath.Join(storeDir, "delegations.json")),
		},
	}, func(int, any) {})
	m.wtDriver = defaultWorktreeDriver{baseDir: wtBase, forceBackend: worktreeBackendGit}
	defer m.Release()

	cases := []struct {
		name string
		req  DelegationRequest
	}{
		{"non-git dir", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: nonGit, Mode: "write", Task: "t"}},
		{"unborn repo", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: unborn, Mode: "write", Task: "t"}},
		{"invalid base_ref", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", BaseRef: "no-such-ref", Task: "t"}},
		{"flag base_ref", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", BaseRef: "--all", Task: "t"}},
		{"invalid branch", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "bad..branch", Task: "t"}},
		{"flag branch", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "-bad", Task: "t"}},
		{"existing branch", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "existing-br", Task: "t"}},
		{"checked out branch", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "checked-out-br", Task: "t"}},
		{"illegal mode", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "unsafe", Task: "t"}},
		{"read-only with base_ref", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "read-only", BaseRef: "HEAD", Task: "t"}},
		{"read-only with branch", DelegationRequest{ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Branch: "feat/x", Task: "t"}},
	}
	for _, tc := range cases {
		if _, _, err := m.DelegateTask(tc.req); err == nil {
			t.Fatalf("用例 %q 应 fail-closed 拒绝", tc.name)
		}
	}

	// PathOccupants 命中外部存活进程 -> fail-closed 拒绝
	occupyNext = true
	if _, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "occ-br", Task: "t",
	}); err == nil || !strings.Contains(err.Error(), "occupied") {
		t.Fatalf("PathOccupants 占用应 fail-closed 拒绝: err=%v", err)
	}
	occupyNext = false

	// 活跃可写任务已占用同一分支 -> fail-closed 拒绝
	if spawned != 0 {
		t.Fatalf("前置校验失败时不应启动任何子进程，got=%d", spawned)
	}
	okTask, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "active-br", Task: "t1",
	})
	if err != nil {
		t.Fatalf("正常派发应成功: %v", err)
	}
	if _, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p2", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Branch: "active-br", Task: "t2",
	}); err == nil {
		t.Fatalf("同分支已被活跃任务 %s 占用，应拒绝", okTask.TaskID)
	}
}

func TestDelegationWorktreePreservedOnCancelTimeoutCrashHandover(t *testing.T) {
	repo := initTempGitRepo(t, true)
	storeDir := t.TempDir()
	wtBase := filepath.Join(storeDir, "delegation-worktrees")
	delegPath := filepath.Join(storeDir, "delegations.json")
	peerPath := filepath.Join(storeDir, "peer.json")

	var mu sync.Mutex
	links := map[string]*fakeLink{}
	parentLink := newFakeLink("parent-hk")
	makeMgr := func() *Manager {
		m := NewManager(Deps{
			Host: HostRuntime{
				Start: func(opts host.StartOptions) (Link, error) {
					if opts.Title == "parent" {
						return parentLink, nil
					}
					l := newFakeLink(opts.Key)
					mu.Lock()
					links[opts.Key] = l
					mu.Unlock()
					return l, nil
				},
			},
			Store: SessionStore{
				Home:        storeDir,
				PeerLedger:  LoadPeerLedger(peerPath),
				Delegations: LoadDelegationStore(delegPath),
			},
		}, func(int, any) {})
		m.wtDriver = defaultWorktreeDriver{baseDir: wtBase, forceBackend: worktreeBackendGit}
		return m
	}

	m := makeMgr()
	const parentSid = "parent-preserve"
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"p","session":"`+parentSid+`","cwd":"`+repo+`","harness":"agy","title":"parent"}`)); err != nil {
		t.Fatal(err)
	}
	// 让父会话保持已初始化进程以接收结果信封
	_, _ = m.bySession[parentSid].Call(func() (any, error) {
		m.bySession[parentSid].ensureProcess("")
		return nil, nil
	})
	parentLink.emit(host.Line{N: 1, Data: []byte(initLine(parentSid))})

	// 1. 子进程崩溃 -> 保留脏 worktree 并通过信封回传 diff stat
	crashTask, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessCodex,
		Mode:          "write",
		Task:          "修改后崩溃",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(crashTask.WorktreePath, "crash.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testGit(t, crashTask.WorktreePath, "add", "crash.go")
	testGit(t, crashTask.WorktreePath, "commit", "-m", "partial work")
	if err := os.WriteFile(filepath.Join(crashTask.WorktreePath, "dirty.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	crashLink := links[crashTask.ChildHostKey]
	mu.Unlock()
	crashLink.emit(host.Exit{Code: 1, Stderr: "child crashed"})
	settled := waitForDelegation(t, m, crashTask.TaskID, func(d DelegationTask) bool {
		return d.ExecStatus == DelegationExecFailed
	})
	if settled.WorktreeStatus != sessionproto.WorktreeStatusPreserved || !settled.WorktreeDirty ||
		settled.WorktreeChangedFiles != 1 || settled.WorktreeAheadCommits != 1 || !strings.Contains(settled.WorktreeDiffStat, "crash.go") {
		t.Fatalf("崩溃后脏 worktree 应完整保留并统计变更: %+v", settled)
	}
	// 检查 AgentTreeSnapshot
	snap := delegatedAgentTreeSnapshotFromStore(m.delegationsStore(), parentSid, true)
	if snap == nil || len(snap.Nodes) != 1 || snap.Nodes[0].AccessMode != "write" || snap.Nodes[0].Worktree == nil ||
		snap.Nodes[0].Worktree.Status != sessionproto.WorktreeStatusPreserved || !snap.Nodes[0].Worktree.Dirty {
		t.Fatalf("AgentTreeSnapshot 应投影可写 worktree 状态: %+v", snap)
	}
	// 检查结果信封
	var foundEnvelope bool
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !foundEnvelope {
		for _, raw := range fakeLinkSent(parentLink) {
			s := string(raw)
			if strings.Contains(s, "zeta-delegation-result") &&
				strings.Contains(s, `mode=\"write\"`) &&
				strings.Contains(s, `dirty=\"true\"`) &&
				strings.Contains(s, "worktree-diff-stat") &&
				strings.Contains(s, "crash.go") {
				foundEnvelope = true
				break
			}
		}
		if !foundEnvelope {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !foundEnvelope {
		t.Fatalf("父会话未收到包含 worktree 信息与 diff stat 的结果信封")
	}

	// 2. 超时 -> 保留脏 worktree
	timeoutTask, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessCodex,
		Mode:          "write",
		Task:          "超时任务",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(timeoutTask.WorktreePath, "timeout.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.settleDelegatedRound(timeoutTask.TaskID, 1, 1, delegationOutcome{
		execStatus: DelegationExecFailed,
		errText:    "delegated task exceeded timeout budget",
	})
	tSettled, _ := m.delegationsStore().Get(timeoutTask.TaskID)
	if tSettled.WorktreeStatus != sessionproto.WorktreeStatusPreserved || !tSettled.WorktreeDirty {
		t.Fatalf("超时后应保留脏 worktree: %+v", tSettled)
	}

	// 3. Manager.Release() + Manager.Adopt() 热交班（失联结算 + 仍活跃恢复 delegatedProfile）
	handoverMissing, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessCodex,
		Mode:          "write",
		Task:          "交班失联任务",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(handoverMissing.WorktreePath, "miss.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	handoverActive, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessAgy,
		Mode:          "write",
		Task:          "交班活跃任务",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(handoverActive.WorktreePath, "act.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.Release()

	// 确认 Release 绝未删除任何 worktree
	for _, p := range []string{crashTask.WorktreePath, timeoutTask.WorktreePath, handoverMissing.WorktreePath, handoverActive.WorktreePath} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("Release 不得删除 worktree %s: %v", p, err)
		}
	}

	m2 := makeMgr()
	m2.deps.Host.Attach = func(key string, _ int) (Link, error) { return newFakeLink(key), nil }
	defer m2.Release()
	m2.Adopt([]Hosted{{
		Key:     handoverActive.ChildHostKey,
		Cwd:     handoverActive.WorktreePath,
		Title:   handoverActive.Title,
		Harness: sessionproto.HarnessAgy,
		Session: "agy-adopted-wt",
		Busy:    true,
	}})
	missSettled := waitForDelegation(t, m2, handoverMissing.TaskID, func(d DelegationTask) bool {
		return d.ExecStatus == DelegationExecFailed
	})
	if missSettled.WorktreeStatus != sessionproto.WorktreeStatusPreserved || !missSettled.WorktreeDirty {
		t.Fatalf("热交班失联后应保留脏 worktree 并标 preserved: %+v", missSettled)
	}
	actAfter, _ := m2.delegationsStore().Get(handoverActive.TaskID)
	if actAfter.WorktreeStatus != sessionproto.WorktreeStatusActive || !actAfter.WorktreeDirty {
		t.Fatalf("热交班活跃任务应保持 active 并刷新脏态: %+v", actAfter)
	}
	adoptedConv := m2.bySession["agy-adopted-wt"]
	if adoptedConv == nil {
		t.Fatalf("热交班应恢复活跃可写委派子会话")
	}
	v, _ := adoptedConv.Call(func() (any, error) {
		if adoptedConv.delegatedProfile == nil {
			return "", nil
		}
		return adoptedConv.delegatedProfile.worktreeRoot, nil
	})
	if v != handoverActive.WorktreePath {
		t.Fatalf("热交班应恢复 delegatedProfile.worktreeRoot=%s，got=%v", handoverActive.WorktreePath, v)
	}
}

func TestDelegationCleanupLifecycleAndGuards(t *testing.T) {
	repo := initTempGitRepo(t, true)
	storeDir := t.TempDir()
	wtBase := filepath.Join(storeDir, "delegation-worktrees")
	var mu sync.Mutex
	links := map[string]*fakeLink{}
	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				l := newFakeLink(opts.Key)
				mu.Lock()
				links[opts.Key] = l
				mu.Unlock()
				return l, nil
			},
		},
		Store: SessionStore{
			Home:        storeDir,
			Delegations: LoadDelegationStore(filepath.Join(storeDir, "delegations.json")),
		},
	}, func(int, any) {})
	m.wtDriver = defaultWorktreeDriver{baseDir: wtBase, forceBackend: worktreeBackendGit}
	defer m.Release()

	// 只读任务不可清理
	roTask, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p1", TargetHarness: "codex", ParentCwd: repo, Task: "只读",
	})
	if err != nil {
		t.Fatal(err)
	}
	m.settleDelegatedRound(roTask.TaskID, 1, 1, delegationOutcome{execStatus: DelegationExecCompleted, rawOutput: "ok"})
	if _, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: roTask.TaskID}); err == nil {
		t.Fatalf("只读任务应拒绝 cleanup")
	}

	// depth=1 子会话不可清理
	if _, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", ParentDelegated: true, TaskID: roTask.TaskID}); err == nil || !strings.Contains(err.Error(), "depth=1") {
		t.Fatalf("depth=1 应拒绝 cleanup: err=%v", err)
	}

	// 可写任务：活跃态拒绝清理、他会话拒绝清理
	rwDirty, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p1", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Task: "脏任务",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "other", TaskID: rwDirty.TaskID}); err == nil {
		t.Fatalf("跨会话应拒绝 cleanup")
	}
	if _, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: rwDirty.TaskID}); err == nil || !strings.Contains(err.Error(), "active") {
		t.Fatalf("活跃任务应拒绝 cleanup: err=%v", err)
	}

	// 制造未提交脏改动 + 领先提交
	if err := os.WriteFile(filepath.Join(rwDirty.WorktreePath, "c.txt"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testGit(t, rwDirty.WorktreePath, "add", "c.txt")
	testGit(t, rwDirty.WorktreePath, "commit", "-m", "ahead")
	if err := os.WriteFile(filepath.Join(rwDirty.WorktreePath, "d.txt"), []byte("2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.settleDelegatedRound(rwDirty.TaskID, 1, 1, delegationOutcome{execStatus: DelegationExecCompleted, rawOutput: "done"})

	// 未传 force -> 拒绝并报脏文件数与领先提交数
	if _, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: rwDirty.TaskID}); err == nil ||
		!strings.Contains(err.Error(), "1 uncommitted") || !strings.Contains(err.Error(), "1 commit") {
		t.Fatalf("脏/领先 worktree 未传 force 应拒绝并说明数量: err=%v", err)
	}
	// force=true -> 强制清理成功并幂等
	cleaned, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: rwDirty.TaskID, Force: true})
	if err != nil || cleaned.WorktreeStatus != sessionproto.WorktreeStatusCleaned || cleaned.WorktreeDirty || cleaned.WorktreeChangedFiles != 0 || cleaned.WorktreeAheadCommits != 0 {
		t.Fatalf("force=true 清理失败或未清零计数: %+v err=%v", cleaned, err)
	}
	if _, err := os.Stat(rwDirty.WorktreePath); !os.IsNotExist(err) {
		t.Fatalf("清理后 worktree 目录应已删除")
	}
	if exists, _ := gitBranchExists(repo, rwDirty.WorktreeBranch); exists {
		t.Fatalf("清理后分支 %s 应已删除", rwDirty.WorktreeBranch)
	}
	// 幂等再调一次
	if again, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: rwDirty.TaskID}); err != nil || again.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
		t.Fatalf("重复 cleanup 应幂等返回 cleaned: %+v err=%v", again, err)
	}
	// 清理后拒绝追问
	if _, _, err := m.FollowupDelegation(DelegationFollowupRequest{ParentSession: "p1", TaskID: rwDirty.TaskID, Message: "再改一下"}); err == nil || !strings.Contains(err.Error(), "cleaned") {
		t.Fatalf("已清理任务应拒绝 followup_delegation: err=%v", err)
	}

	// 干净 worktree 无需 force 即可清理
	rwClean, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p1", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Task: "干净任务",
	})
	if err != nil {
		t.Fatal(err)
	}
	m.settleDelegatedRound(rwClean.TaskID, 1, 1, delegationOutcome{execStatus: DelegationExecCompleted, rawOutput: "no changes"})
	if cl, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: rwClean.TaskID}); err != nil || cl.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
		t.Fatalf("干净 worktree 无需 force 应可清理: %+v err=%v", cl, err)
	}

	// 手动删除磁盘目录后拒绝 followup，且 cleanup 能安全 prune 并清分支
	rwManual, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p1", TargetHarness: "codex", ParentCwd: repo, Mode: "write", Task: "手动删目录",
	})
	if err != nil {
		t.Fatal(err)
	}
	m.settleDelegatedRound(rwManual.TaskID, 1, 1, delegationOutcome{execStatus: DelegationExecCompleted, rawOutput: "ok"})
	if err := os.RemoveAll(rwManual.WorktreePath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.FollowupDelegation(DelegationFollowupRequest{ParentSession: "p1", TaskID: rwManual.TaskID, Message: "hi"}); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("目录被手动删除后应拒绝 followup: err=%v", err)
	}
	if cl, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p1", TaskID: rwManual.TaskID}); err != nil || cl.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
		t.Fatalf("目录已手动删除时 cleanup 应 prune 并标 cleaned: %+v err=%v", cl, err)
	}
	if exists, _ := gitBranchExists(repo, rwManual.WorktreeBranch); exists {
		t.Fatalf("prune 后分支 %s 应已删除", rwManual.WorktreeBranch)
	}
}

func TestDelegationWritableProxyPromptsAndElevationGuards(t *testing.T) {
	repo := initTempGitRepo(t, true)
	storeDir := t.TempDir()
	wtBase := filepath.Join(storeDir, "delegation-worktrees")
	var mu sync.Mutex
	links := map[string]*fakeLink{}
	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				l := newFakeLink(opts.Key)
				mu.Lock()
				links[opts.Key] = l
				mu.Unlock()
				return l, nil
			},
		},
		Store: SessionStore{
			Home:        storeDir,
			Delegations: LoadDelegationStore(filepath.Join(storeDir, "delegations.json")),
		},
	}, func(int, any) {})
	m.wtDriver = defaultWorktreeDriver{baseDir: wtBase, forceBackend: worktreeBackendGit}
	defer m.Release()

	const parentSid = "parent-wt-proxy"
	const otherSid = "other-parent"
	if _, err := m.Request(1, "conv.open", []byte(`{"conv":"p","session":"`+parentSid+`","cwd":"`+repo+`","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Request(2, "conv.open", []byte(`{"conv":"o","session":"`+otherSid+`","cwd":"`+repo+`","harness":"agy"}`)); err != nil {
		t.Fatal(err)
	}

	task, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: parentSid,
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessCodex,
		Mode:          "write",
		Title:         "可写弹窗测试",
		Task:          "改代码并请求确认",
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	childLink := links[task.ChildHostKey]
	mu.Unlock()

	// 验证 GetDelegationStatus 会实时刷新脏态
	if err := os.WriteFile(filepath.Join(task.WorktreePath, "live.txt"), []byte("wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stAny, err := m.GetDelegationStatus(parentSid, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	stTask := stAny.(DelegationTask)
	if !stTask.WorktreeDirty || stTask.WorktreeChangedFiles != 1 {
		t.Fatalf("GetDelegationStatus 应实时刷新脏态: %+v", stTask)
	}

	// 发射工具/命令/文件变更/AskUserQuestion/Elicitation 多种弹窗
	childLink.emit(host.Line{N: 1, Data: []byte(busOut("codex", bridgeproto.PermissionRequestBody{
		RequestID: "req-cmd",
		ToolName:  "Bash",
		Input:     json.RawMessage(`{"command":"go test ./..."}`),
		Options: []bridgeproto.PermissionOption{
			{OptionID: "allow-once", Kind: bridgeproto.PermissionAllowOnce, Name: "Allow once"},
			{OptionID: "allow-always", Kind: bridgeproto.PermissionAllowAlways, Name: "Always allow"},
			{OptionID: "deny", Kind: bridgeproto.PermissionRejectOnce, Name: "Deny"},
		},
	}))})
	childLink.emit(host.Line{N: 2, Data: []byte(busOut("codex", bridgeproto.PermissionRequestBody{
		RequestID: "req-file",
		ToolName:  "edit_file",
		Input:     json.RawMessage(`{"path":"live.txt"}`),
	}))})
	childLink.emit(host.Line{N: 3, Data: []byte(busOut("codex", bridgeproto.PermissionRequestBody{
		RequestID: "req-ask",
		ToolName:  "AskUserQuestion",
		Input:     json.RawMessage(`{"questions":[{"question":"用哪种格式?","options":[{"label":"JSON"}]}]}`),
	}))})
	childLink.emit(host.Line{N: 4, Data: []byte(busOut("codex", bridgeproto.ElicitationRequestBody{
		RequestID:       "req-elicit",
		ServerName:      "custom-mcp",
		Message:         "需要确认配置",
		RequestedSchema: json.RawMessage(`{"type":"object","properties":{"confirm":{"type":"boolean"}}}`),
	}))})

	deadline := time.Now().Add(2 * time.Second)
	var proxied []*prompt.Prompt
	for time.Now().Before(deadline) {
		proxied = m.delegatedPromptsForParent(parentSid)
		if len(proxied) == 4 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(proxied) != 4 {
		t.Fatalf("应透传全部 4 类弹窗到父会话，实际=%d", len(proxied))
	}
	var cmdReqID string
	for _, p := range proxied {
		if p.DelegatedAccessMode != "write" || p.DelegatedWorktreePath != task.WorktreePath || p.DelegatedWorktreeBranch != task.WorktreeBranch {
			t.Fatalf("代理弹窗缺少 worktree 标注: %+v", p)
		}
		if p.IsPlan {
			t.Fatalf("可写代理弹窗仍应清除 IsPlan: %+v", p)
		}
		for _, o := range p.Options {
			if o.Kind == bridgeproto.PermissionAllowAlways {
				t.Fatalf("可写代理弹窗仍应过滤 allow_always: %+v", p.Options)
			}
		}
		if strings.HasSuffix(p.RequestID, ":req-cmd") {
			cmdReqID = p.RequestID
		}
	}

	// 拒绝 allow_always、approve_plan 与跨会话越权应答
	var locErr *locales.Error
	if handled, err := m.tryAnswerProxyPrompt(m.bySession[parentSid], cmdReqID, prompt.Reply{Kind: prompt.ReplyAllowAlways}); !handled || !errors.As(err, &locErr) || locErr.Key != "errDelegatedElevationDenied" {
		t.Fatalf("allow_always 应被拒绝: handled=%v err=%v", handled, err)
	}
	locErr = nil
	if handled, err := m.tryAnswerProxyPrompt(m.bySession[parentSid], cmdReqID, prompt.Reply{Kind: prompt.ReplyApprovePlan}); !handled || !errors.As(err, &locErr) || locErr.Key != "errDelegatedElevationDenied" {
		t.Fatalf("approve_plan 应被拒绝: handled=%v err=%v", handled, err)
	}
	if handled, err := m.tryAnswerProxyPrompt(m.bySession[otherSid], cmdReqID, prompt.Reply{Kind: prompt.ReplyAllow}); !handled || !errors.Is(err, errNoPrompt) {
		t.Fatalf("跨会话应拒绝应答: handled=%v err=%v", handled, err)
	}
}

func TestDelegationWorktreeWTBackendAndNoFallbackOnFailure(t *testing.T) {
	wtBin, err := exec.LookPath("wt")
	if err != nil {
		t.Skip("宿主机未安装 wt，跳过 wt 后端实测")
	}
	repo := initTempGitRepo(t, true)
	t.Setenv("ZETA_DELEGATION_WORKTREE_BACKEND", "wt")

	storeDir := t.TempDir()
	wtOutDir := filepath.Join(storeDir, "wt-managed")
	wtCfg := filepath.Join(storeDir, "wt.toml")
	cfgContent := fmt.Sprintf("worktree-path = %q\n", filepath.Join(wtOutDir, "{{ repo }}--{{ branch | sanitize }}"))
	if err := os.WriteFile(wtCfg, []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				return newFakeLink(opts.Key), nil
			},
		},
		Store: SessionStore{
			Home:        storeDir,
			Delegations: LoadDelegationStore(filepath.Join(storeDir, "delegations.json")),
		},
	}, func(int, any) {})
	m.wtDriver = defaultWorktreeDriver{
		wtBin:        wtBin,
		wtConfig:     wtCfg,
		baseDir:      filepath.Join(storeDir, "git-fallback"),
		forceBackend: worktreeBackendWT,
	}
	defer m.Release()

	task, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p-wt",
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessCodex,
		Mode:          "write",
		Task:          "wt 后端测试",
	})
	if err != nil {
		t.Fatalf("wt 后端创建 worktree 失败: %v", err)
	}
	if task.WorktreeBackend != worktreeBackendWT {
		t.Fatalf("应记录 backend=wt，实际=%q", task.WorktreeBackend)
	}
	if !strings.HasPrefix(task.WorktreePath, wtOutDir) {
		t.Fatalf("wt 后端应落入隔离 config 指定目录 %s，实际=%s", wtOutDir, task.WorktreePath)
	}
	if err := os.WriteFile(filepath.Join(task.WorktreePath, "wt.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.settleDelegatedRound(task.TaskID, 1, 1, delegationOutcome{execStatus: DelegationExecCompleted, rawOutput: "done"})
	if _, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p-wt", TaskID: task.TaskID}); err == nil {
		t.Fatalf("wt 脏 worktree 未传 force 应拒绝清理")
	}
	cleaned, err := m.CleanupDelegation(DelegationCleanupRequest{ParentSession: "p-wt", TaskID: task.TaskID, Force: true})
	if err != nil || cleaned.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
		t.Fatalf("wt force=true 清理失败: %+v err=%v", cleaned, err)
	}
	if _, err := os.Stat(task.WorktreePath); !os.IsNotExist(err) {
		t.Fatalf("wt 清理后目录应已删除: %s", task.WorktreePath)
	}

	// wt 失败时必须直接返回错误，不得悄悄回退 git 或主目录
	m.wtDriver = defaultWorktreeDriver{
		wtBin:        filepath.Join(storeDir, "missing-wt-bin"),
		baseDir:      filepath.Join(storeDir, "git-fallback"),
		forceBackend: worktreeBackendWT,
	}
	if _, _, err := m.DelegateTask(DelegationRequest{
		ParentSession: "p-wt",
		ParentHarness: sessionproto.HarnessAgy,
		ParentCwd:     repo,
		TargetHarness: sessionproto.HarnessCodex,
		Mode:          "write",
		Branch:        "wt-fail-br",
		Task:          "应失败不回退",
	}); err == nil {
		t.Fatalf("wt 失败时应直接报错，不得回退 git 或主目录")
	}
}
