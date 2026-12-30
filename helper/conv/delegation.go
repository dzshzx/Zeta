package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

const (
	delegationDefaultTimeout = 5 * time.Minute
	delegationMinTimeout     = 5 * time.Second
	delegationMaxTimeout     = 30 * time.Minute
	delegationSummaryMaxRune = 2400
	delegationAgyROCliDir    = "zeta-ro"
	maxTrackedResetSessions  = 2000
)

// DelegationRequest 描述父会话发起的一次单层跨工具子代理委派请求（默认只读，显式 mode="write" 时在核心托管的隔离 Git worktree 中运行）。
type DelegationRequest struct {
	ParentSession   string
	ParentHarness   string
	ParentTitle     string
	ParentCwd       string
	ParentDelegated bool
	TargetHarness   string
	Task            string
	Mode            string
	BaseRef         string
	Branch          string
	Cwd             string
	Materials       []string
	Title           string
	Model           string
	Effort          string
	TimeoutSeconds  int
	IdempotencyKey  string
}

// DelegationCleanupRequest 描述父会话显式清理已结束可写委派任务 worktree 的请求。
type DelegationCleanupRequest struct {
	ParentSession   string
	ParentDelegated bool
	TaskID          string
	Force           bool
}

// DelegationFollowupRequest 描述对已有委派子会话发起的新一轮追问。
type DelegationFollowupRequest struct {
	ParentSession  string
	TaskID         string
	Message        string
	TimeoutSeconds int
	IdempotencyKey string
}

// DelegationCancelRequest 描述父会话取消某项委派任务当前轮次的请求。
type DelegationCancelRequest struct {
	ParentSession string
	TaskID        string
	Reason        string
}

type activeDelegation struct {
	taskID           string
	parentSession    string
	childConv        *Conversation
	round            int
	generation       int
	settled          bool
	timer            *time.Timer
	clearedDenialSeq uint64
}

type delegationOutcome struct {
	execStatus    string
	rawOutput     string
	errText       string
	tokens        int64
	appliedEffort string
}

type delegatedLaunchProfile struct {
	accessMode   string
	mode         string
	rules        json.RawMessage
	cliDirName   string
	sandbox      bool
	worktreeRoot string
	env          map[string]string
}

func (m *Manager) delegationsStore() *DelegationStore {
	if m.deps.Store.Delegations != nil {
		return m.deps.Store.Delegations
	}
	m.delegMu.Lock()
	defer m.delegMu.Unlock()
	if m.fallbackDelegations == nil {
		m.fallbackDelegations = LoadDelegationStore("")
	}
	return m.fallbackDelegations
}

func clampDelegationTimeout(sec int) time.Duration {
	if sec <= 0 {
		return delegationDefaultTimeout
	}
	d := time.Duration(sec) * time.Second
	if d < delegationMinTimeout {
		return delegationMinTimeout
	}
	if d > delegationMaxTimeout {
		return delegationMaxTimeout
	}
	return d
}

func normalizeTargetHarness(raw string) (string, error) {
	parsed, err := sessionproto.ParseHarness(raw)
	if err != nil {
		return "", fmt.Errorf("unsupported target_harness %q (allowed: agy, codex)", raw)
	}
	return parsed, nil
}

func formatDelegatedTaskPrompt(task string, materials []string) string {
	var b strings.Builder
	b.WriteString("[Zeta Read-Only Delegated Task (depth=1)]\n")
	b.WriteString("You are running as a read-only delegated child session. Do NOT modify files, do NOT request write/privilege escalation, and do NOT delegate further tasks.\n\n")
	if len(materials) > 0 {
		b.WriteString("Allowed reference materials:\n")
		for _, mat := range materials {
			if s := strings.TrimSpace(mat); s != "" {
				b.WriteString("- ")
				b.WriteString(s)
				b.WriteByte('\n')
			}
		}
		b.WriteByte('\n')
	}
	b.WriteString("Task:\n")
	b.WriteString(strings.TrimSpace(task))
	return b.String()
}

func formatWritableDelegatedTaskPrompt(task string, materials []string, wtPath, wtBranch, baseCommit string) string {
	var b strings.Builder
	b.WriteString("[Zeta Writable Delegated Task (depth=1)]\n")
	b.WriteString("You are running as a writable delegated child session inside an isolated Git worktree.\n")
	b.WriteString("Worktree path: " + wtPath + "\n")
	b.WriteString("Worktree branch: " + wtBranch + "\n")
	if baseCommit != "" {
		b.WriteString("Base commit: " + baseCommit + "\n")
	}
	b.WriteString("ONLY modify files inside this worktree directory. Do NOT modify the main workspace or files outside the worktree, and do NOT delegate further tasks.\n\n")
	if len(materials) > 0 {
		b.WriteString("Allowed reference materials:\n")
		for _, mat := range materials {
			if s := strings.TrimSpace(mat); s != "" {
				b.WriteString("- ")
				b.WriteString(s)
				b.WriteByte('\n')
			}
		}
		b.WriteByte('\n')
	}
	b.WriteString("Task:\n")
	b.WriteString(strings.TrimSpace(task))
	return b.String()
}

func writableModeForHarness(targetHarness string) (string, error) {
	switch targetHarness {
	case sessionproto.HarnessCodex:
		return harnessdef.CodexModeConfig, nil
	case sessionproto.HarnessAgy:
		return "", nil
	default:
		return "", fmt.Errorf("unsupported delegation harness %q", targetHarness)
	}
}

// prepareWritableProfile 为可写委派子会话构造限定在 worktreeRoot 内的启动档：
// Codex 沿用本机 config.toml 默认权限模式（mode="config"），Antigravity 沿用本机 settings.json 默认权限模式与 toolPermission（mode=""、cliDirName=""），
// 两家统一禁用 mcp__zeta-peers*、注入 ZETA_DELEGATED=1 并传递 --worktree-root。
func (m *Manager) prepareWritableProfile(targetHarness, worktreePath string) (delegatedLaunchProfile, error) {
	if strings.TrimSpace(worktreePath) == "" {
		return delegatedLaunchProfile{}, errors.New("writable delegation requires non-empty worktree path")
	}
	mode, err := writableModeForHarness(targetHarness)
	if err != nil {
		return delegatedLaunchProfile{}, err
	}
	return delegatedLaunchProfile{
		accessMode:   sessionproto.DelegatedAccessWrite,
		mode:         mode,
		rules:        marshalDenyRules(),
		cliDirName:   "",
		sandbox:      false,
		worktreeRoot: worktreePath,
		env: map[string]string{
			sessionproto.DelegatedMark: "1",
		},
	}, nil
}

func parseDelegationAccessMode(rawMode, baseRef, branch string) (string, error) {
	mode := strings.TrimSpace(rawMode)
	if mode == "" {
		mode = sessionproto.DelegatedAccessReadOnly
	}
	if mode != sessionproto.DelegatedAccessReadOnly && mode != sessionproto.DelegatedAccessWrite {
		return "", fmt.Errorf("unsupported mode %q (allowed: read-only, write)", rawMode)
	}
	if mode == sessionproto.DelegatedAccessReadOnly && (strings.TrimSpace(baseRef) != "" || strings.TrimSpace(branch) != "") {
		return "", errors.New("base_ref and branch are only allowed in write mode")
	}
	return mode, nil
}

func marshalDenyRules(tools ...string) json.RawMessage {
	deny := append(append([]string(nil), tools...), "mcp__zeta-peers", "mcp__zeta-peers__*")
	raw, _ := json.Marshal(map[string]any{
		"permissions": map[string]any{"deny": deny},
	})
	return raw
}

func updateTaskRound(t *DelegationTask, round, generation int, fn func(*DelegationRound)) {
	for i := range t.Rounds {
		if t.Rounds[i].Round == round && t.Rounds[i].Generation == generation {
			fn(&t.Rounds[i])
			return
		}
	}
}

// prepareReadOnlyProfile 为受支持的工具构造真只读与隔离启动档；无法落实时返回错误并拒绝启动。
func (m *Manager) prepareReadOnlyProfile(targetHarness string) (delegatedLaunchProfile, error) {
	baseEnv := map[string]string{
		sessionproto.DelegatedMark: "1",
	}
	switch targetHarness {
	case sessionproto.HarnessCodex:
		return delegatedLaunchProfile{
			mode:  "approval_policy=on-request,approvals_reviewer=user,sandbox_mode=read-only",
			rules: marshalDenyRules("file_change", "permissions"),
			env:   baseEnv,
		}, nil

	case sessionproto.HarnessAgy:
		if err := m.ensureAgyReadOnlySettings(); err != nil {
			return delegatedLaunchProfile{}, fmt.Errorf("failed to prepare Antigravity read-only isolated settings (refusing launch): %w", err)
		}
		return delegatedLaunchProfile{
			mode: "default",
			rules: marshalDenyRules(
				"write_file", "write_to_file", "edit_file", "multi_edit_file",
				"replace_file_content", "multi_replace_file_content",
				"Write", "Edit", "MultiEdit",
			),
			cliDirName: delegationAgyROCliDir,
			sandbox:    true,
			env:        baseEnv,
		}, nil

	default:
		return delegatedLaunchProfile{}, fmt.Errorf("unsupported delegation harness %q", targetHarness)
	}
}

// ensureAgyReadOnlySettings 为 Antigravity 准备独立的只读子目录 settings.json（toolPermission=ask，绝不继承全局 always-proceed）。
func (m *Manager) ensureAgyReadOnlySettings() error {
	home := strings.TrimSpace(m.deps.Store.Home)
	if home == "" {
		// 纯内存/无 HOME 单测环境跳过磁盘配置写入
		return nil
	}
	return agyparse.EnsureReadOnlySettings(home, delegationAgyROCliDir)
}

// DelegateTask 由父会话派发一个单层跨工具委派子会话（默认只读；mode="write" 时在核心托管的隔离 Git worktree 内运行）；
// 先落盘保存任务号与去重键，再启动独立子会话并立即返回。
func (m *Manager) DelegateTask(req DelegationRequest) (DelegationTask, bool, error) {
	if m.isReleased() {
		return DelegationTask{}, false, errClosed
	}
	if req.ParentDelegated {
		return DelegationTask{}, false, errors.New("single-layer delegation limit (depth=1): delegated child sessions cannot delegate further tasks")
	}
	if strings.TrimSpace(req.ParentSession) == "" {
		return DelegationTask{}, false, errors.New("missing parent session id")
	}
	taskText := strings.TrimSpace(req.Task)
	if taskText == "" {
		return DelegationTask{}, false, errors.New("delegation task prompt cannot be empty")
	}
	targetHarness, err := normalizeTargetHarness(req.TargetHarness)
	if err != nil {
		return DelegationTask{}, false, err
	}
	mode, err := parseDelegationAccessMode(req.Mode, req.BaseRef, req.Branch)
	if err != nil {
		return DelegationTask{}, false, err
	}
	effort := strings.ToLower(strings.TrimSpace(req.Effort))
	if effort != "" && !sessionproto.ValidEffort(targetHarness, effort) {
		return DelegationTask{}, false, fmt.Errorf("unsupported effort %q for harness %q", req.Effort, targetHarness)
	}
	cwd := cmp.Or(strings.TrimSpace(req.Cwd), strings.TrimSpace(req.ParentCwd))
	if cwd == "" {
		return DelegationTask{}, false, errors.New("missing working directory cwd")
	}
	baseRef := strings.TrimSpace(req.BaseRef)
	branch := strings.TrimSpace(req.Branch)

	// 1. 先检查幂等键（断线重试时仅创建一个子会话与 worktree，重连能找回原任务）
	store := m.delegationsStore()
	now := m.deps.now()
	timeout := clampDelegationTimeout(req.TimeoutSeconds)
	deadlineAt := now + timeout.Milliseconds()
	taskID := "del-" + newUUID()[:12]
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title, _ = truncatePeerPreview(taskText, 48)
	}
	initial := DelegationTask{
		TaskID:          taskID,
		IdempotencyKey:  strings.TrimSpace(req.IdempotencyKey),
		ParentSession:   req.ParentSession,
		ParentHarness:   req.ParentHarness,
		ParentTitle:     req.ParentTitle,
		ChildHarness:    targetHarness,
		Cwd:             cwd,
		Title:           title,
		Model:           strings.TrimSpace(req.Model),
		Effort:          effort,
		AccessMode:      mode,
		WorktreeBaseRef: baseRef,
		WorktreeBranch:  branch,
		Depth:           1,
		CurrentRound:    1,
		Generation:      1,
		ExecStatus:      DelegationExecStarting,
		DeliveryStatus:  DelegationDeliveryPending,
		DeadlineAt:      deadlineAt,
		CreatedAt:       now,
		UpdatedAt:       now,
		Rounds: []DelegationRound{{
			Round:          1,
			Generation:     1,
			IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
			Prompt:         taskText,
			ExecStatus:     DelegationExecStarting,
			DeliveryStatus: DelegationDeliveryPending,
			DeadlineAt:     deadlineAt,
			StartedAt:      now,
		}},
	}
	saved, dedup, err := store.Create(initial)
	if err != nil {
		return DelegationTask{}, false, fmt.Errorf("failed to persist delegation ledger: %w", err)
	}
	if dedup {
		return saved, true, nil
	}

	// 2. 按模式准备隔离启动档（可写模式先校验 Git 仓与分支/占用并创建独立 worktree，任一步失败均 fail-closed）
	var (
		profile    delegatedLaunchProfile
		promptBody string
	)
	if mode == sessionproto.DelegatedAccessWrite {
		wtRes, repoRoot, baseCommit, wtErr := m.createDelegatedWorktree(saved.TaskID, cwd, baseRef, branch)
		if wtErr != nil {
			if m.isReleased() {
				return DelegationTask{}, false, errClosed
			}
			failed := m.failDelegationRound(saved.TaskID, 1, 1, wtErr)
			m.refreshParentAgentTree(saved.ParentSession)
			return failed, false, wtErr
		}
		effBaseRef := cmp.Or(baseRef, "HEAD")
		saved, err = store.Update(saved.TaskID, func(t *DelegationTask) error {
			t.Cwd = wtRes.path
			t.WorktreePath = wtRes.path
			t.WorktreeBranch = wtRes.branch
			t.WorktreeRepoRoot = repoRoot
			t.WorktreeBaseRef = effBaseRef
			t.WorktreeBaseCommit = baseCommit
			t.WorktreeBackend = wtRes.backend
			t.WorktreeStatus = sessionproto.WorktreeStatusActive
			return nil
		})
		if err != nil {
			if m.isReleased() {
				return DelegationTask{}, false, errClosed
			}
			failed := m.failDelegationRound(saved.TaskID, 1, 1, err)
			m.refreshParentAgentTree(saved.ParentSession)
			return failed, false, err
		}
		profile, err = m.prepareWritableProfile(targetHarness, wtRes.path)
		promptBody = formatWritableDelegatedTaskPrompt(taskText, req.Materials, wtRes.path, wtRes.branch, baseCommit)
	} else {
		profile, err = m.prepareReadOnlyProfile(targetHarness)
		promptBody = formatDelegatedTaskPrompt(taskText, req.Materials)
	}
	if err != nil {
		if m.isReleased() {
			return DelegationTask{}, false, errClosed
		}
		failed := m.failDelegationRound(saved.TaskID, 1, 1, err)
		m.refreshParentAgentTree(saved.ParentSession)
		return failed, false, err
	}

	// 3. 创建带核心租约的独立子会话（不干扰任何已有主会话）
	var cur DelegationTask
	child, err := m.spawnDelegatedConversation(saved)
	if err == nil {
		cur, err = m.startDelegatedRound(saved, child, 1, 1, profile, promptBody, timeout)
	}
	if err != nil {
		if m.isReleased() {
			return DelegationTask{}, false, errClosed
		}
		failed := m.failDelegationRound(saved.TaskID, 1, 1, err)
		m.refreshParentAgentTree(saved.ParentSession)
		return failed, false, err
	}

	m.refreshParentAgentTree(saved.ParentSession)
	return cur, false, nil
}

func (m *Manager) failDelegationRound(taskID string, round, generation int, err error) DelegationTask {
	if m.isReleased() {
		return DelegationTask{}
	}
	var (
		hasWTStatus bool
		wtStatus    worktreeStatus
	)
	if cur, ok := m.delegationsStore().Get(taskID); ok && cur.MatchesRound(round, generation) &&
		cur.isWritable() && cur.WorktreePath != "" && cur.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
		wtStatus = m.worktreeDriver().Inspect(cur.WorktreePath, cur.WorktreeBaseCommit)
		hasWTStatus = true
	}
	failed, _ := m.delegationsStore().Update(taskID, func(t *DelegationTask) error {
		if !t.MatchesRound(round, generation) {
			return nil
		}
		t.ExecStatus = DelegationExecFailed
		t.DeliveryStatus = DelegationDeliveryFailed
		t.Error = err.Error()
		if hasWTStatus && t.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
			t.applyWorktreeStatus(wtStatus, sessionproto.WorktreeStatusPreserved)
		}
		t.FinishedAt = m.deps.now()
		updateTaskRound(t, round, generation, func(r *DelegationRound) {
			r.ExecStatus = DelegationExecFailed
			r.DeliveryStatus = DelegationDeliveryFailed
			r.Error = err.Error()
			r.FinishedAt = t.FinishedAt
		})
		return nil
	})
	return failed
}

func (m *Manager) spawnDelegatedConversation(task DelegationTask) (*Conversation, error) {
	m.mu.Lock()
	if m.isReleased() {
		m.mu.Unlock()
		return nil, errClosed
	}
	c := m.registerConvLocked(Spec{
		Session:                task.ChildSession,
		Cwd:                    task.Cwd,
		Title:                  task.Title,
		Harness:                task.ChildHarness,
		delegatedTaskID:        task.TaskID,
		delegatedParentSession: task.ParentSession,
	})
	m.mu.Unlock()
	return c, nil
}

func (m *Manager) registerActiveDelegation(taskID, parentSession string, child *Conversation, round, generation int, timeout time.Duration, checkReleased bool) (*activeDelegation, error) {
	ad := &activeDelegation{
		taskID:        taskID,
		parentSession: parentSession,
		childConv:     child,
		round:         round,
		generation:    generation,
	}
	m.delegMu.Lock()
	defer m.delegMu.Unlock()
	if checkReleased && m.isReleased() {
		return nil, errClosed
	}
	if m.activeDelegations == nil {
		m.activeDelegations = map[string]*activeDelegation{}
	}
	if prev := m.activeDelegations[taskID]; prev != nil && prev.timer != nil {
		prev.timer.Stop()
	}
	m.activeDelegations[taskID] = ad
	ad.timer = time.AfterFunc(timeout, func() {
		m.runBg(func() {
			m.settleDelegatedRound(taskID, round, generation, delegationOutcome{
				execStatus: DelegationExecFailed,
				errText:    fmt.Sprintf("delegated task exceeded %s timeout budget", timeout),
			})
		})
	})
	return ad, nil
}

func (m *Manager) startDelegatedRound(
	task DelegationTask,
	child *Conversation,
	round, generation int,
	profile delegatedLaunchProfile,
	promptBody string,
	timeout time.Duration,
) (DelegationTask, error) {
	// 先在 m.delegMu 保护下核验未交班并登记 activeDelegations，再挂单一定时器（避免极短超时先于登记触发或交班后泄漏）
	ad, err := m.registerActiveDelegation(task.TaskID, task.ParentSession, child, round, generation, timeout, true)
	if err != nil {
		return DelegationTask{}, err
	}

	var (
		hostKey, childSid string
		claimed           bool
	)
	_, err = child.Call(func() (any, error) {
		// 严格要求目标对话归属本委派任务且无人工持有者（拒绝复用未隔离的普通空闲会话）
		if child.delegatedTaskID != task.TaskID || len(child.holders) > 0 {
			return nil, errors.New("delegated child conversation is held by another session")
		}
		m.delegMu.Lock()
		stillActive := m.activeDelegations[task.TaskID] == ad && !ad.settled
		m.delegMu.Unlock()
		if !stillActive {
			return nil, errors.New("delegated round already settled before launch")
		}
		claimed = true
		child.delegatedParentSession = task.ParentSession
		child.delegatedRound = round
		child.delegatedGeneration = generation
		child.delegatedProfile = &profile
		child.delegatedDenial = delegatedDenialState{}
		child.delegatedLastErr = ""
		child.delegatedWaitingDrain = false
		child.sandbox = profile.sandbox
		child.allow.user = false
		if profile.mode != "" {
			child.modes.user = child.modes.normalize(profile.mode)
		}
		if task.Model != "" && child.model == nil {
			mv := task.Model
			child.model = &mv
		}
		if task.Effort != "" && child.effort == "" {
			child.effort = task.Effort
		}
		child.leaseCount = max(child.leaseCount, 1)
		p := child.authorize(profile.mode, false, profile.rules)
		if p == nil {
			if profile.accessMode == sessionproto.DelegatedAccessWrite {
				return nil, errors.New("failed to start writable delegated child process")
			}
			return nil, errors.New("failed to start read-only delegated child process")
		}
		hostKey = child.currentHostKey()
		childSid = child.session
		out := child.stageOutgoing(&outgoing{
			uuid:                newUUID(),
			text:                promptBody,
			waitMode:            sessionproto.BusySendAfterTurn, // 维护委派轮次与代际隔离，保持整轮后切换
			delegatedRound:      round,
			delegatedGeneration: generation,
		})
		child.deliverStaged(p, out, !child.busy || out.item != nil)
		return nil, nil
	})
	if err != nil {
		m.detachActiveDelegation(ad)
		if claimed {
			child.releaseDelegatedLease(task.TaskID, round, generation)
		}
		return DelegationTask{}, err
	}

	updated, updErr := m.delegationsStore().Update(task.TaskID, func(t *DelegationTask) error {
		if t.MatchesRound(round, generation) && t.IsActive() {
			t.ExecStatus = DelegationExecRunning
		}
		if hostKey != "" {
			t.ChildHostKey = hostKey
		}
		if childSid != "" {
			t.ChildSession = childSid
		}
		updateTaskRound(t, round, generation, func(r *DelegationRound) {
			if r.ExecStatus == DelegationExecStarting {
				r.ExecStatus = DelegationExecRunning
			}
		})
		return nil
	})
	if updErr != nil {
		if cur, ok := m.delegationsStore().Get(task.TaskID); ok {
			updated = cur
		}
	}
	return updated, nil
}

// stripDelegationTaskInternal 在 store.Get / store.ByParent 已返回的独占克隆副本上原地剥离内部界面种类码。
func stripDelegationTaskInternal(t DelegationTask) DelegationTask {
	t.BlockedMsg = nil
	for i := range t.Rounds {
		t.Rounds[i].BlockedMsg = nil
	}
	return t
}

func (m *Manager) refreshTaskWorktreeStatus(t DelegationTask) DelegationTask {
	if !t.isWritable() || t.WorktreePath == "" || t.WorktreeStatus == sessionproto.WorktreeStatusCleaned {
		return t
	}
	st := m.worktreeDriver().Inspect(t.WorktreePath, t.WorktreeBaseCommit)
	if st.dirty == t.WorktreeDirty && st.changedFiles == t.WorktreeChangedFiles &&
		st.aheadCommits == t.WorktreeAheadCommits && st.diffStat == t.WorktreeDiffStat {
		return t
	}
	updated, err := m.delegationsStore().Update(t.TaskID, func(cur *DelegationTask) error {
		if cur.WorktreeStatus == sessionproto.WorktreeStatusCleaned {
			return nil
		}
		cur.applyWorktreeStatus(st, "")
		return nil
	})
	if err != nil {
		return t
	}
	return updated
}

// GetDelegationStatus 查询单个任务或父会话名下的全部委派任务状态（仅暴露面向父模型的诊断字段，剥离内部界面种类码）。
// 对尚未清理的可写委派任务，实时刷新一次 worktree 脏态与变更统计。
func (m *Manager) GetDelegationStatus(parentSession, taskID string) (any, error) {
	if strings.TrimSpace(parentSession) == "" {
		return nil, errors.New("missing parent session id")
	}
	store := m.delegationsStore()
	if strings.TrimSpace(taskID) != "" {
		t, ok := store.Get(strings.TrimSpace(taskID))
		if !ok || t.ParentSession != parentSession {
			return nil, fmt.Errorf("delegated task %s not found for current session", taskID)
		}
		t = m.refreshTaskWorktreeStatus(t)
		return stripDelegationTaskInternal(t), nil
	}
	tasks := store.ByParent(parentSession)
	if tasks == nil {
		tasks = []DelegationTask{}
	}
	for i := range tasks {
		tasks[i] = stripDelegationTaskInternal(m.refreshTaskWorktreeStatus(tasks[i]))
	}
	return map[string]any{"tasks": tasks}, nil
}

// FollowupDelegation 沿用原任务号对应的同一子会话发起新一轮追问，并递增轮次与代次以隔绝旧轮迟到事件。
func (m *Manager) FollowupDelegation(req DelegationFollowupRequest) (DelegationTask, bool, error) {
	if m.isReleased() {
		return DelegationTask{}, false, errClosed
	}
	if strings.TrimSpace(req.ParentSession) == "" {
		return DelegationTask{}, false, errors.New("missing parent session id")
	}
	taskID := strings.TrimSpace(req.TaskID)
	msg := strings.TrimSpace(req.Message)
	if taskID == "" || msg == "" {
		return DelegationTask{}, false, errors.New("task_id and message are required")
	}
	store := m.delegationsStore()
	cur, ok := store.Get(taskID)
	if !ok || cur.ParentSession != req.ParentSession {
		return DelegationTask{}, false, fmt.Errorf("delegated task %s not found for current session", taskID)
	}
	// 追问幂等去重
	idemKey := strings.TrimSpace(req.IdempotencyKey)
	if idemKey != "" {
		for _, r := range cur.Rounds {
			if r.IdempotencyKey == idemKey {
				return cur, true, nil
			}
		}
	}
	if cur.IsActive() {
		return DelegationTask{}, false, fmt.Errorf("delegated task %s round %d is still active (%s); wait or cancel first", taskID, cur.CurrentRound, cur.ExecStatus)
	}

	var profile delegatedLaunchProfile
	var err error
	if cur.isWritable() {
		if cur.WorktreeStatus == sessionproto.WorktreeStatusCleaned {
			return DelegationTask{}, false, fmt.Errorf("cannot follow up: worktree for delegated task %s has been cleaned", taskID)
		}
		if cur.WorktreePath == "" {
			return DelegationTask{}, false, fmt.Errorf("cannot follow up: delegated task %s has no managed worktree path", taskID)
		}
		if fi, statErr := os.Stat(cur.WorktreePath); statErr != nil || !fi.IsDir() {
			return DelegationTask{}, false, fmt.Errorf("cannot follow up: worktree %s for delegated task %s no longer exists on disk", cur.WorktreePath, taskID)
		}
		profile, err = m.prepareWritableProfile(cur.ChildHarness, cur.WorktreePath)
	} else {
		profile, err = m.prepareReadOnlyProfile(cur.ChildHarness)
	}
	if err != nil {
		return DelegationTask{}, false, err
	}

	nextRound := cur.CurrentRound + 1
	nextGen := cur.Generation + 1
	now := m.deps.now()
	timeout := clampDelegationTimeout(req.TimeoutSeconds)
	deadlineAt := now + timeout.Milliseconds()
	var dedupTask DelegationTask
	errFollowupDedup := errors.New("followup deduplicated")
	_, err = store.Update(taskID, func(t *DelegationTask) error {
		if idemKey != "" {
			for _, r := range t.Rounds {
				if r.IdempotencyKey == idemKey {
					dedupTask = cloneDelegationTask(*t)
					return errFollowupDedup
				}
			}
		}
		if t.IsActive() {
			return fmt.Errorf("delegated task %s is still active", taskID)
		}
		nextRound = t.CurrentRound + 1
		nextGen = t.Generation + 1
		t.CurrentRound = nextRound
		t.Generation = nextGen
		t.ExecStatus = DelegationExecStarting
		t.DeliveryStatus = DelegationDeliveryPending
		t.DeadlineAt = deadlineAt
		t.BlockedReason = ""
		t.BlockedMsg = nil
		t.blockedSeq = 0
		t.AppliedEffort = ""
		t.Error = ""
		t.FinishedAt = 0
		if t.isWritable() && t.WorktreePath != "" {
			t.WorktreeStatus = sessionproto.WorktreeStatusActive
		}
		t.Rounds = append(t.Rounds, DelegationRound{
			Round:          nextRound,
			Generation:     nextGen,
			IdempotencyKey: idemKey,
			Prompt:         msg,
			ExecStatus:     DelegationExecStarting,
			DeliveryStatus: DelegationDeliveryPending,
			DeadlineAt:     deadlineAt,
			StartedAt:      now,
		})
		return nil
	})
	if errors.Is(err, errFollowupDedup) {
		return dedupTask, true, nil
	}
	if err != nil {
		return DelegationTask{}, false, fmt.Errorf("failed to persist followup ledger: %w", err)
	}

	// 占住台账新轮次后再获取/创建子会话，避免并发或写盘失败时泄漏带租约的孤儿对话；
	// 优先以 m.bySession 为单一事实来源复用热态子会话，回收或重启时按原 ChildSession 复接。
	var updated DelegationTask
	child := m.openSession(cur.ChildSession)
	reused := child != nil
	if child == nil {
		child, err = m.spawnDelegatedConversation(cur)
	}
	if err == nil {
		updated, err = m.startDelegatedRound(cur, child, nextRound, nextGen, profile, msg, timeout)
	}
	if reused && !m.isReleased() && errors.Is(err, errClosed) {
		// Conversation.Call 保证返回 errClosed 时闭包未曾执行；仅在台账本轮仍活跃时安全复接重试
		if latest, ok := store.Get(taskID); !ok || !latest.MatchesRound(nextRound, nextGen) || !latest.IsActive() {
			m.refreshParentAgentTree(req.ParentSession)
			return latest, false, fmt.Errorf("delegated task %s round %d is no longer active (%s)", taskID, nextRound, latest.ExecStatus)
		}
		if next := m.openSession(cur.ChildSession); next != nil && next != child {
			child, err = next, nil
		} else {
			child, err = m.spawnDelegatedConversation(cur)
		}
		if err == nil {
			updated, err = m.startDelegatedRound(cur, child, nextRound, nextGen, profile, msg, timeout)
		}
	}
	if err != nil {
		if m.isReleased() {
			return DelegationTask{}, false, errClosed
		}
		failed := m.failDelegationRound(taskID, nextRound, nextGen, err)
		m.refreshParentAgentTree(req.ParentSession)
		return failed, false, err
	}
	m.refreshParentAgentTree(req.ParentSession)
	return updated, false, nil
}

// CancelDelegation 取消父会话名下某项委派任务的当前轮次：撤回双端代理审批、打断子会话且不影响其他主会话或已终结轮次。
func (m *Manager) CancelDelegation(req DelegationCancelRequest) (DelegationTask, error) {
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
	// 已终结的轮次保持原终态，绝不被迟到的取消改写
	if !cur.IsActive() {
		return cur, nil
	}

	m.delegMu.Lock()
	ad := m.activeDelegations[taskID]
	var child *Conversation
	round, gen := cur.CurrentRound, cur.Generation
	if ad != nil && ad.round == round && ad.generation == gen {
		child = ad.childConv
	}
	m.delegMu.Unlock()

	reason := cmp.Or(strings.TrimSpace(req.Reason), "cancelled by parent session")
	m.settleDelegatedRound(taskID, round, gen, delegationOutcome{
		execStatus: DelegationExecCancelled,
		errText:    reason,
	})
	if child != nil {
		child.do(func() {
			if child.delegatedTaskID == taskID && child.delegatedRound == round && child.delegatedGeneration == gen {
				child.interrupt()
				child.flush()
			}
		})
	}
	out, _ := store.Get(taskID)
	return out, nil
}

// onDelegatedChildTurnFinished 由子会话轮次结束触发；对 Codex 兼容嵌套 collabAgentToolCall 子线程排水。
func (m *Manager) onDelegatedChildTurnFinished(c *Conversation, taskID string, round, generation int, outcome string, answerText string) {
	if m == nil || taskID == "" {
		return
	}
	// 若仍有嵌套后台子代理（如 Codex collabAgentToolCall）在跑且并非出错/打断，等待子线程排水后再终态结算
	if outcome != outcomeFailed && outcome != outcomeInterrupted && outcome != outcomeStopped {
		if bg := c.activeBackgroundCount(); bg > 0 {
			c.delegatedWaitingDrain = true
			return
		}
	}
	c.delegatedWaitingDrain = false
	execStatus := DelegationExecCompleted
	errText := ""
	switch outcome {
	case outcomeFailed:
		execStatus = DelegationExecFailed
		errText = cmp.Or(strings.TrimSpace(answerText), "delegated child turn failed")
	case outcomeInterrupted, outcomeStopped:
		execStatus = DelegationExecCancelled
		errText = "delegated child turn interrupted"
	}
	u := c.usageView()
	out := delegationOutcome{
		execStatus:    execStatus,
		rawOutput:     answerText,
		errText:       errText,
		tokens:        u.Total.Total(),
		appliedEffort: u.AppliedEffort,
	}
	m.runBg(func() {
		m.settleDelegatedRound(taskID, round, generation, out)
	})
}

// checkDelegatedBackgroundDrain 在子会话后台子代理数量归零且主轮已空闲时异步完成延迟排水结算。
func (m *Manager) checkDelegatedBackgroundDrain(c *Conversation) {
	if m.isReleased() || c == nil {
		return
	}
	var taskID string
	var round, gen int
	var out delegationOutcome
	needDrain := false
	_, err := c.Call(func() (any, error) {
		if c.delegatedTaskID == "" || !c.delegatedWaitingDrain || c.busy || c.activeBackgroundCount() > 0 {
			return nil, nil
		}
		tid := c.delegatedTaskID
		r, g := c.currentDelegatedRound()
		m.delegMu.Lock()
		ad := m.activeDelegations[tid]
		needDrain = ad != nil && !ad.settled && ad.round == r && ad.generation == g
		m.delegMu.Unlock()
		if !needDrain {
			return nil, nil
		}
		c.delegatedWaitingDrain = false
		u := c.usageView()
		taskID, round, gen = tid, r, g
		out = delegationOutcome{
			execStatus:    DelegationExecCompleted,
			rawOutput:     c.delegatedLastAnswerText(),
			tokens:        u.Total.Total(),
			appliedEffort: u.AppliedEffort,
		}
		return nil, nil
	})
	if err != nil || !needDrain {
		return
	}
	m.settleDelegatedRound(taskID, round, gen, out)
}

// onDelegatedChildExited 在委派子进程异常退出时立即标记当前活跃轮次为 failed，绝不误记为成功。
func (m *Manager) onDelegatedChildExited(taskID string, round, generation int, detail string) {
	if m == nil || taskID == "" {
		return
	}
	msg := cmp.Or(strings.TrimSpace(detail), "delegated child process exited unexpectedly")
	m.runBg(func() {
		m.settleDelegatedRound(taskID, round, generation, delegationOutcome{
			execStatus: DelegationExecFailed,
			errText:    msg,
		})
	})
}

func (m *Manager) settleDelegatedRound(taskID string, round, generation int, out delegationOutcome) {
	if m.isReleased() || taskID == "" {
		return
	}
	execStatus := out.execStatus
	errText := out.errText
	tokens := out.tokens
	appliedEffort := strings.TrimSpace(out.appliedEffort)
	// 原子抢占 (taskID, round, generation) 终态：同一轮次只结算一次，迟到的结果或迟到的取消均被忽略
	var (
		childConv        *Conversation
		clearedDenialSeq uint64
	)
	m.delegMu.Lock()
	ad := m.activeDelegations[taskID]
	if ad != nil && (ad.round != round || ad.generation != generation || ad.settled) {
		m.delegMu.Unlock()
		return
	}
	if ad != nil {
		ad.settled = true
		clearedDenialSeq = ad.clearedDenialSeq
		childConv = ad.childConv
		if ad.timer != nil {
			ad.timer.Stop()
			ad.timer = nil
		}
	}
	m.delegMu.Unlock()
	cleanupActive := func() {
		if ad == nil {
			return
		}
		target := ad
		ad = nil
		m.detachActiveDelegation(target)
	}
	defer cleanupActive()
	// 本轮结算后释放活跃租约（仅当子会话仍归属本任务且指向本轮次时释放，避免减扣后续已启动追问或他任务的租约）
	childConv.releaseDelegatedLease(taskID, round, generation)

	// 立即撤回本轮在双端挂起的全部代理审批卡片
	m.withdrawProxyPrompts(taskID, round)

	store := m.delegationsStore()
	cur, ok := store.Get(taskID)
	if !ok || !cur.MatchesRound(round, generation) || !cur.IsActive() {
		return
	}

	// 取消、超时、异常退出或完成均绝不自动删除 worktree；统一巡检实时脏态并置为 preserved。
	var (
		hasWTStatus bool
		wtStatus    worktreeStatus
	)
	if cur.isWritable() && cur.WorktreePath != "" && cur.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
		wtStatus = m.worktreeDriver().Inspect(cur.WorktreePath, cur.WorktreeBaseCommit)
		hasWTStatus = true
	}

	fullText := strings.TrimSpace(out.rawOutput)
	if fullText == "" && errText != "" {
		fullText = errText
	}
	outPath, writeErr := store.WriteRoundOutput(taskID, round, fullText)
	if writeErr != nil {
		if errText != "" {
			errText += "; " + writeErr.Error()
		} else {
			errText = writeErr.Error()
		}
	}
	summary, truncated := truncatePeerPreview(fullText, delegationSummaryMaxRune)
	if truncated && outPath != "" {
		summary += "\n...(full output persisted at " + outPath + ")"
	}
	if cur.Effort != "" && appliedEffort != "" && appliedEffort != cur.Effort {
		note := fmt.Sprintf("[effort fallback: requested=%s, applied=%s]", cur.Effort, appliedEffort)
		if summary != "" {
			summary = note + "\n" + summary
		} else {
			summary = note
		}
	}
	now := m.deps.now()
	quotaErr := execStatus == DelegationExecFailed && isQuotaFailureText(errText)
	applySettlement := func(t *DelegationTask, taskErr string) {
		t.ExecStatus = execStatus
		t.Summary = summary
		if outPath != "" {
			t.OutputPath = outPath
		}
		if taskErr != "" {
			t.Error = taskErr
		}
		if appliedEffort != "" {
			t.AppliedEffort = appliedEffort
		}
		if tokens > 0 {
			t.Tokens = tokens
		}
		if hasWTStatus && t.WorktreeStatus != sessionproto.WorktreeStatusCleaned {
			t.applyWorktreeStatus(wtStatus, sessionproto.WorktreeStatusPreserved)
		}
		t.FinishedAt = now
		updateTaskRound(t, round, generation, func(r *DelegationRound) {
			r.ExecStatus = execStatus
			r.Summary = summary
			r.OutputPath = outPath
			r.Error = taskErr
			r.AppliedEffort = appliedEffort
			r.Tokens = tokens
			r.FinishedAt = now
		})
		if quotaErr {
			t.forceClearBlocked(round, generation)
		} else {
			t.clearBlocked(round, generation, clearedDenialSeq)
		}
	}
	updated, persistErr := store.Update(taskID, func(t *DelegationTask) error {
		if !t.MatchesRound(round, generation) || !t.IsActive() {
			return nil
		}
		applySettlement(t, errText)
		return nil
	})
	if persistErr != nil {
		updated = cloneDelegationTask(cur)
		fallbackErr := persistErr.Error()
		if errText != "" {
			fallbackErr = errText + "; " + fallbackErr
		}
		applySettlement(&updated, fallbackErr)
	}
	// 终态落盘后立即移除 activeDelegations（不留无回收出口的永久哨兵，同时通过消费 ad 避免 defer 二次加锁）
	cleanupActive()

	m.deliverDelegationResultToParent(updated, round, generation)
	m.refreshParentAgentTree(updated.ParentSession)
}

func (m *Manager) setDelegationDeliveryStatus(taskID string, round, generation int, status, errNote string) {
	_, _ = m.delegationsStore().Update(taskID, func(t *DelegationTask) error {
		if !t.MatchesRound(round, generation) || t.IsActive() {
			return nil
		}
		t.DeliveryStatus = status
		if errNote != "" {
			if t.Error != "" {
				t.Error += "; " + errNote
			} else {
				t.Error = errNote
			}
		}
		updateTaskRound(t, round, generation, func(r *DelegationRound) {
			r.DeliveryStatus = status
		})
		return nil
	})
}

func (m *Manager) deliverDelegationResultToParent(task DelegationTask, round, generation int) {
	if task.ParentSession == "" {
		return
	}
	if task.ExecStatus == DelegationExecCancelled {
		m.setDelegationDeliveryStatus(task.TaskID, round, generation, DelegationDeliveryDelivered, "")
		return
	}
	// 核查父会话是否已被 /clear 清空换号：若已重置则绝不串入新会话，记录 blocked_parent_gone 供追溯
	if m.isSessionReset(task.ParentSession) {
		m.setDelegationDeliveryStatus(task.TaskID, round, generation, DelegationDeliveryBlockedParentGone, "")
		return
	}

	envelope := sessionproto.FormatDelegationResult(sessionproto.DelegationResultEnvelope{
		TaskID:               task.TaskID,
		Round:                round,
		Harness:              task.ChildHarness,
		Title:                task.Title,
		Status:               task.ExecStatus,
		OutputPath:           task.OutputPath,
		BlockedReason:        task.BlockedReason,
		Summary:              cmp.Or(task.Summary, task.Error),
		AccessMode:           task.effectiveAccessMode(),
		WorktreePath:         task.WorktreePath,
		WorktreeBranch:       task.WorktreeBranch,
		WorktreeBaseCommit:   task.WorktreeBaseCommit,
		WorktreeDirty:        task.WorktreeDirty,
		WorktreeChangedFiles: task.WorktreeChangedFiles,
		WorktreeAheadCommits: task.WorktreeAheadCommits,
		WorktreeStatus:       task.WorktreeStatus,
		WorktreeDiffStat:     task.WorktreeDiffStat,
	})
	idemKey := fmt.Sprintf("delegation:%s:r%d:g%d", task.TaskID, round, generation)
	res, err := m.DeliverPeer(task.ParentSession, task.ParentHarness, task.ParentTitle, PeerDeliveryRequest{
		From: sessionproto.PeerMeta{
			MsgID:   newUUID(),
			Name:    cmp.Or(task.Title, task.ChildHarness),
			Session: cmp.Or(task.ChildSession, task.TaskID),
			Harness: task.ChildHarness,
		},
		IdempotencyKey:  idemKey,
		FromAutoApprove: true, // 委派结果由核心结构化封装为不可信外部内容回传给发起任务的父会话
		FromHop:         0,
		Text:            envelope,
		BusyMode:        sessionproto.BusySendAfterStep,
	})
	deliveryStatus := res.Status
	errNote := ""
	if err != nil {
		if deliveryStatus == "" {
			deliveryStatus = DelegationDeliveryFailed
		}
		errNote = "parent delivery failed: " + err.Error()
	}
	if deliveryStatus == "" {
		deliveryStatus = DelegationDeliveryDelivered
	}
	m.setDelegationDeliveryStatus(task.TaskID, round, generation, deliveryStatus, errNote)
}

func (m *Manager) detachActiveDelegation(ad *activeDelegation) {
	if ad == nil {
		return
	}
	m.delegMu.Lock()
	if cur := m.activeDelegations[ad.taskID]; cur == ad {
		if cur.timer != nil {
			cur.timer.Stop()
			cur.timer = nil
		}
		delete(m.activeDelegations, ad.taskID)
	}
	m.delegMu.Unlock()
}

func (c *Conversation) releaseDelegatedLease(taskID string, round, generation int) {
	if c == nil {
		return
	}
	c.do(func() {
		if c.delegatedTaskID == taskID && c.delegatedRound == round && c.delegatedGeneration == generation && c.leaseCount > 0 {
			c.leaseCount--
		}
	})
}

func (m *Manager) markSessionReset(before string) {
	if m == nil || strings.TrimSpace(before) == "" {
		return
	}
	m.delegMu.Lock()
	if m.resetSessions == nil {
		m.resetSessions = map[string]bool{}
	}
	if !m.resetSessions[before] {
		for len(m.resetOrder) >= maxTrackedResetSessions {
			evict := m.resetOrder[0]
			m.resetOrder = m.resetOrder[1:]
			delete(m.resetSessions, evict)
		}
		m.resetSessions[before] = true
		m.resetOrder = append(m.resetOrder, before)
	}
	m.delegMu.Unlock()
}

// IsDelegatedSession 报告 sessionID 是否为台账中已知的委派子会话（供离线发现过滤）。
func (m *Manager) IsDelegatedSession(sessionID string) bool {
	if m == nil || sessionID == "" {
		return false
	}
	return m.delegationsStore().IsDelegatedSession(sessionID)
}

func (m *Manager) isSessionReset(sessionID string) bool {
	if m == nil || sessionID == "" {
		return false
	}
	m.delegMu.Lock()
	defer m.delegMu.Unlock()
	return m.resetSessions[sessionID]
}

type activeDelegationIndex struct {
	byKey map[string]DelegationTask
	bySid map[string]DelegationTask
}

func (m *Manager) indexActiveDelegations() activeDelegationIndex {
	idx := activeDelegationIndex{
		byKey: map[string]DelegationTask{},
		bySid: map[string]DelegationTask{},
	}
	for _, task := range m.delegationsStore().AllActive() {
		if !task.IsActive() {
			continue
		}
		if task.ChildHostKey != "" {
			idx.byKey[task.ChildHostKey] = task
		}
		if task.ChildSession != "" {
			idx.bySid[task.ChildSession] = task
		}
	}
	return idx
}

func (idx activeDelegationIndex) match(h Hosted) (DelegationTask, bool) {
	if h.Key != "" {
		if t, ok := idx.byKey[h.Key]; ok {
			return t, true
		}
	}
	if h.Session != "" {
		if t, ok := idx.bySid[h.Session]; ok {
			return t, true
		}
	}
	return DelegationTask{}, false
}

func applyDelegatedSpec(spec *Spec, task DelegationTask, busy bool, tasks int) {
	spec.delegatedTaskID = task.TaskID
	spec.delegatedParentSession = task.ParentSession
	spec.delegatedRound = task.CurrentRound
	spec.delegatedGeneration = task.Generation
	if busy {
		spec.delegatedTurnRound = task.CurrentRound
		spec.delegatedTurnGen = task.Generation
	} else if tasks > 0 {
		spec.delegatedWaitingDrain = true
	}
	if task.hasBlocked() {
		spec.delegatedDenial = delegatedDenialState{seq: 1, active: true}
	}
	spec.leaseCount = 1
}

func delegatedProfileFromTask(task DelegationTask) *delegatedLaunchProfile {
	if !task.isWritable() {
		return nil
	}
	mode, err := writableModeForHarness(task.ChildHarness)
	if err != nil {
		return nil
	}
	return &delegatedLaunchProfile{
		accessMode:   sessionproto.DelegatedAccessWrite,
		mode:         mode,
		rules:        marshalDenyRules(),
		worktreeRoot: task.WorktreePath,
		env: map[string]string{
			sessionproto.DelegatedMark: "1",
		},
	}
}

func (c *Conversation) restoreDelegatedFromTask(task DelegationTask, busy bool, tasks int) bool {
	var spec Spec
	applyDelegatedSpec(&spec, task, busy, tasks)
	sameRound := c.delegatedTaskID == task.TaskID &&
		c.delegatedRound == task.CurrentRound &&
		c.delegatedGeneration == task.Generation
	c.delegatedTaskID = spec.delegatedTaskID
	c.delegatedParentSession = spec.delegatedParentSession
	c.delegatedRound = spec.delegatedRound
	c.delegatedGeneration = spec.delegatedGeneration
	if p := delegatedProfileFromTask(task); p != nil {
		c.delegatedProfile = p
		c.sandbox = false
	}
	if !sameRound {
		if busy {
			c.delegatedTurnRound = spec.delegatedTurnRound
			c.delegatedTurnGen = spec.delegatedTurnGen
		}
		c.delegatedWaitingDrain = spec.delegatedWaitingDrain
		c.delegatedDenial = spec.delegatedDenial
	} else {
		if c.busy && c.delegatedTurnRound == 0 {
			c.delegatedTurnRound = spec.delegatedRound
			c.delegatedTurnGen = spec.delegatedGeneration
		}
		if !c.busy && c.activeBackgroundCount() > 0 {
			c.delegatedWaitingDrain = true
		}
		if spec.delegatedDenial.active && c.delegatedDenial.seq == 0 {
			c.delegatedDenial = spec.delegatedDenial
		}
	}
	c.leaseCount = max(c.leaseCount, spec.leaseCount)
	return !c.busy && c.delegatedWaitingDrain && c.activeBackgroundCount() == 0
}

func (c *Conversation) currentDelegatedRound() (int, int) {
	return cmp.Or(c.delegatedTurnRound, c.delegatedRound), cmp.Or(c.delegatedTurnGen, c.delegatedGeneration)
}

// adoptDelegatedTasks 在核心热升级 Adopt 时恢复仍在运行的委派子会话租约与超时预算，并补投尚未确认回传的结果。
func (m *Manager) adoptDelegatedTasks(hosted []Hosted) {
	active := m.delegationsStore().AllActive()
	if len(active) == 0 {
		return
	}
	byKey := map[string]Hosted{}
	bySid := map[string]Hosted{}
	for _, h := range hosted {
		if h.Key != "" {
			byKey[h.Key] = h
		}
		if h.Session != "" {
			bySid[h.Session] = h
		}
	}
	now := m.deps.now()
	for _, task := range active {
		task := task
		if !task.IsActive() {
			if task.DeliveryStatus == DelegationDeliveryPending {
				m.runBg(func() {
					m.deliverDelegationResultToParent(task, task.CurrentRound, task.Generation)
				})
			}
			continue
		}
		h, ok := byKey[task.ChildHostKey]
		if !ok && task.ChildSession != "" {
			h, ok = bySid[task.ChildSession]
		}
		if !ok || !h.Active() {
			// 核心交班时托管子进程已经不存在或已空闲：标记为失败而非悬空或误记成功
			m.runBg(func() {
				m.settleDelegatedRound(task.TaskID, task.CurrentRound, task.Generation, delegationOutcome{
					execStatus: DelegationExecFailed,
					errText:    "delegated child process missing after core handover",
				})
			})
			continue
		}
		remaining := delegationDefaultTimeout
		if task.DeadlineAt > 0 {
			remaining = time.Duration(task.DeadlineAt-now) * time.Millisecond
			if remaining <= 0 {
				m.runBg(func() {
					m.settleDelegatedRound(task.TaskID, task.CurrentRound, task.Generation, delegationOutcome{
						execStatus: DelegationExecFailed,
						errText:    "delegated task exceeded timeout budget during core handover",
					})
				})
				continue
			}
		}
		m.mu.Lock()
		c := m.bySession[h.Session]
		var candidates []*Conversation
		if c == nil {
			candidates = make([]*Conversation, 0, len(m.all))
			for conv := range m.all {
				candidates = append(candidates, conv)
			}
		}
		m.mu.Unlock()
		if c == nil {
			for _, conv := range candidates {
				v, err := conv.Call(func() (any, error) { return conv.currentHostKey() == h.Key, nil })
				if err == nil && v == true {
					c = conv
					break
				}
			}
		}
		if c == nil {
			m.mu.Lock()
			if h.Session != "" {
				c = m.bySession[h.Session]
			}
			if c == nil {
				spec := Spec{
					Session: h.Session,
					File:    h.File,
					Cwd:     cmp.Or(h.Cwd, task.Cwd),
					Title:   cmp.Or(h.Title, task.Title),
					Harness: cmp.Or(h.Harness, task.ChildHarness),
					attach:  &h,
				}
				applyDelegatedSpec(&spec, task, h.Busy, h.Tasks)
				c = m.registerConvLocked(spec)
			}
			m.mu.Unlock()
		}

		_, _ = m.registerActiveDelegation(task.TaskID, task.ParentSession, c, task.CurrentRound, task.Generation, remaining, false)

		latestTask := task
		if cur, ok := m.delegationsStore().Get(task.TaskID); ok && cur.MatchesRound(task.CurrentRound, task.Generation) && cur.IsActive() {
			latestTask = cur
		}
		latestTask = m.refreshTaskWorktreeStatus(latestTask)
		v, _ := c.Call(func() (any, error) {
			needDrain := c.restoreDelegatedFromTask(latestTask, h.Busy, h.Tasks)
			c.syncDelegatedPrompts()
			return needDrain, nil
		})
		if v == true {
			m.runBg(func() { m.checkDelegatedBackgroundDrain(c) })
		}
	}
}

func (c *Conversation) delegatedLastAnswerText() string {
	for i := len(c.r.Items) - 1; i >= 0; i-- {
		it := c.r.Items[i]
		if it.Kind == transcript.KindUser {
			break
		}
		if it.Kind == transcript.KindAnswer {
			if txt := strings.TrimSpace(cmp.Or(it.DisplayText(), it.Text)); txt != "" {
				return txt
			}
		}
	}
	return strings.TrimSpace(c.turnPreview)
}

func (m *Manager) refreshParentAgentTree(parentSession string) {
	if m == nil || parentSession == "" {
		return
	}
	m.mu.Lock()
	parent := m.bySession[parentSession]
	m.mu.Unlock()
	if parent == nil {
		return
	}
	parent.do(func() {
		parent.agentTree.refreshAsync()
	})
}

const delegatedNodePrefix = "delegation:"

func isDelegatedNodeID(id string) bool {
	taskID, ok := strings.CutPrefix(id, delegatedNodePrefix)
	return ok && taskID != ""
}

type delegatedSubagentTarget struct {
	harness string
	session string
	cwd     string
	prompt  string
	meta    SubagentMeta
}

func harnessDisplayName(name string) string {
	if h, err := harnessdef.Lookup(name); err == nil {
		return h.DisplayName()
	}
	return name
}

func (c *Conversation) lookupDelegatedSubagent(nodeID string) (delegatedSubagentTarget, bool) {
	taskID, ok := strings.CutPrefix(nodeID, delegatedNodePrefix)
	if !ok || taskID == "" {
		return delegatedSubagentTarget{}, false
	}
	store := c.delegationsStore()
	if store == nil {
		return delegatedSubagentTarget{}, false
	}
	t, exists := store.Get(taskID)
	if !exists || t.ParentSession == "" {
		return delegatedSubagentTarget{}, false
	}
	if t.ParentSession != c.session && (c.forkSource == "" || t.ParentSession != c.forkSource) {
		return delegatedSubagentTarget{}, false
	}
	var prompt string
	if len(t.Rounds) > 0 {
		prompt = t.Rounds[0].Prompt
	}
	status := delegationNodeStatus(t.ExecStatus)
	meta := SubagentMeta{
		AgentID:     nodeID,
		AgentType:   t.ChildHarness,
		Description: cmp.Or(t.Title, harnessDisplayName(t.ChildHarness), t.ChildHarness),
		Model:       t.Model,
		Finished:    status == sessionproto.AgentNodeCompleted,
		Failed:      status == sessionproto.AgentNodeFailed,
		Stopped:     status == sessionproto.AgentNodeStopped || status == sessionproto.AgentNodeKilled,
	}
	return delegatedSubagentTarget{
		harness: t.ChildHarness,
		session: t.ChildSession,
		cwd:     t.Cwd,
		prompt:  prompt,
		meta:    meta,
	}, true
}

// delegatedAgentTreeSnapshotFromStore 将归属 parentSession 的跨工具委派子任务投影为标准 AgentTreeSnapshot 节点与消息。
func delegatedAgentTreeSnapshotFromStore(store *DelegationStore, parentSession string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
	if store == nil || parentSession == "" {
		return nil
	}
	tasks := store.ByParent(parentSession)
	if len(tasks) == 0 {
		return nil
	}
	nodes := make([]sessionproto.AgentTreeNode, 0, len(tasks))
	var msgs []sessionproto.AgentTreeMessage
	var alerts []sessionproto.AgentTreeAlert
	for idx, t := range tasks {
		nodeID := delegatedNodePrefix + t.TaskID
		node := sessionproto.AgentTreeNode{
			ID:             nodeID,
			ParentID:       parentSession,
			Depth:          1,
			TypeName:       t.ChildHarness,
			Role:           harnessDisplayName(t.ChildHarness),
			Label:          cmp.Or(t.Title, t.ChildHarness),
			Harness:        t.ChildHarness,
			SessionID:      t.ChildSession,
			Delegated:      true,
			Round:          t.CurrentRound,
			AccessMode:     t.effectiveAccessMode(),
			Model:          t.Model,
			Tokens:         t.Tokens,
			Status:         delegationNodeStatus(t.ExecStatus),
			Summary:        t.Summary,
			SpawnStepIndex: idx + 1,
			StartedAt:      t.CreatedAt,
			UpdatedAt:      t.UpdatedAt,
		}
		if t.isWritable() || t.WorktreePath != "" {
			node.Worktree = &sessionproto.AgentTreeWorktree{
				Path:         t.WorktreePath,
				Branch:       t.WorktreeBranch,
				BaseCommit:   t.WorktreeBaseCommit,
				Dirty:        t.WorktreeDirty,
				ChangedFiles: t.WorktreeChangedFiles,
				AheadCommits: t.WorktreeAheadCommits,
				Status:       t.WorktreeStatus,
			}
		}
		if t.ExecStatus == DelegationExecWaitingApproval {
			node.WaitReason = "waiting_approval"
		}
		if t.ExecStatus == DelegationExecFailed {
			node.Failure = delegatedTaskFailure(t)
			if alert, ok := node.FailureAlert(); ok {
				alerts = append(alerts, alert)
			}
		}
		nodes = append(nodes, node)
		if includeMessages {
			for _, r := range t.Rounds {
				promptPreview, _ := truncatePeerPreview(r.Prompt, 160)
				msgs = append(msgs, sessionproto.AgentTreeMessage{
					ID:        fmt.Sprintf("%s:r%d:prompt", t.TaskID, r.Round),
					Kind:      "delegate",
					NodeID:    nodeID,
					FromID:    parentSession,
					ToID:      nodeID,
					Preview:   promptPreview,
					Timestamp: r.StartedAt,
				})
				if r.Summary != "" || r.Error != "" {
					kind := "report"
					if r.ExecStatus == DelegationExecFailed {
						kind = "error"
					}
					resPreview, _ := truncatePeerPreview(cmp.Or(r.Summary, r.Error), 160)
					msgs = append(msgs, sessionproto.AgentTreeMessage{
						ID:        fmt.Sprintf("%s:r%d:result", t.TaskID, r.Round),
						Kind:      kind,
						NodeID:    nodeID,
						FromID:    nodeID,
						ToID:      parentSession,
						Preview:   resPreview,
						Timestamp: r.FinishedAt,
					})
				}
			}
		}
	}
	return sessionproto.NewAgentTreeSnapshot(parentSession, nodes, msgs, alerts, len(msgs))
}

func (m *Manager) readDelegatedAgentTreeMessage(callerSessions []string, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, bool, error) {
	taskID, ok := strings.CutPrefix(nodeID, delegatedNodePrefix)
	if !ok || taskID == "" {
		return sessionproto.AgentTreeMessageContent{}, false, nil
	}
	t, exists := m.delegationsStore().Get(taskID)
	if !exists || t.ParentSession == "" || !slices.Contains(callerSessions, t.ParentSession) {
		return sessionproto.AgentTreeMessageContent{}, true, locales.Err("errAgentTreeNodeNotInConv")
	}
	// messageID 格式必须严格匹配：<taskID>:r<N>:prompt 或 <taskID>:r<N>:result
	rest, ok := strings.CutPrefix(messageID, taskID+":r")
	if !ok {
		return sessionproto.AgentTreeMessageContent{}, true, locales.Err("errAgentTreeInvalidMessage")
	}
	numStr, kind, ok := strings.Cut(rest, ":")
	if !ok || (kind != "prompt" && kind != "result") {
		return sessionproto.AgentTreeMessageContent{}, true, locales.Err("errAgentTreeInvalidMessage")
	}
	round, err := strconv.Atoi(numStr)
	if err != nil || round <= 0 {
		return sessionproto.AgentTreeMessageContent{}, true, locales.Err("errAgentTreeInvalidMessage")
	}
	var matched DelegationRound
	found := false
	for _, r := range t.Rounds {
		if r.Round == round {
			matched = r
			found = true
			break
		}
	}
	if !found {
		return sessionproto.AgentTreeMessageContent{}, true, locales.Err("errAgentTreeMessageNotFound")
	}
	parentLabel := cmp.Or(t.ParentTitle, t.ParentHarness)
	childLabel := cmp.Or(t.Title, t.ChildHarness)
	msg := sessionproto.AgentTreeMessageContent{
		ID:     messageID,
		NodeID: nodeID,
		Title:  t.Title,
	}
	if kind == "prompt" {
		msg.FromID, msg.FromLabel = t.ParentSession, parentLabel
		msg.ToID, msg.ToLabel = nodeID, childLabel
		msg.Content, msg.Timestamp = matched.Prompt, matched.StartedAt
		return msg, true, nil
	}
	content, err := m.delegationsStore().ReadRoundOutput(taskID, round)
	if err != nil {
		return sessionproto.AgentTreeMessageContent{}, true, locales.Err("errAgentTreeMessageReadFailed", "detail", err.Error())
	}
	msg.FromID, msg.FromLabel = nodeID, childLabel
	msg.ToID, msg.ToLabel = t.ParentSession, parentLabel
	msg.Content, msg.Timestamp = content, matched.FinishedAt
	return msg, true, nil
}

func delegationNodeStatus(execStatus string) string {
	switch execStatus {
	case DelegationExecStarting, DelegationExecRunning:
		return sessionproto.AgentNodeRunning
	case DelegationExecWaitingApproval:
		return sessionproto.AgentNodeWaiting
	case DelegationExecCompleted:
		return sessionproto.AgentNodeCompleted
	case DelegationExecFailed:
		return sessionproto.AgentNodeFailed
	case DelegationExecCancelled:
		return sessionproto.AgentNodeStopped
	default:
		return sessionproto.AgentNodeRunning
	}
}

func mergeAgentTreeSnapshots(native, delegated *sessionproto.AgentTreeSnapshot) *sessionproto.AgentTreeSnapshot {
	if delegated == nil || len(delegated.Nodes) == 0 {
		return native
	}
	if native == nil {
		return delegated
	}
	nodes := make([]sessionproto.AgentTreeNode, 0, len(native.Nodes)+len(delegated.Nodes))
	nodes = append(nodes, native.Nodes...)
	nodes = append(nodes, delegated.Nodes...)
	msgs := make([]sessionproto.AgentTreeMessage, 0, len(native.Messages)+len(delegated.Messages))
	msgs = append(msgs, native.Messages...)
	msgs = append(msgs, delegated.Messages...)
	alerts := make([]sessionproto.AgentTreeAlert, 0, len(native.Alerts)+len(delegated.Alerts))
	alerts = append(alerts, native.Alerts...)
	alerts = append(alerts, delegated.Alerts...)
	totalMsgs := native.TotalMessages + delegated.TotalMessages
	merged := sessionproto.NewAgentTreeSnapshot(native.SessionID, nodes, msgs, alerts, totalMsgs)
	merged.ReadError = native.ReadError
	merged.Stale = native.Stale
	return merged
}
