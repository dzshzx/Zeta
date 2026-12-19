package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

const (
	delegationDefaultTimeout = 5 * time.Minute
	delegationMinTimeout     = 5 * time.Second
	delegationMaxTimeout     = 30 * time.Minute
	delegationSummaryMaxRune = 2400
	delegationAgyROCliDir    = "zeta-ro"
)

// DelegationRequest 描述父会话发起的一次单层只读跨工具子代理委派请求。
type DelegationRequest struct {
	ParentSession   string
	ParentHarness   string
	ParentTitle     string
	ParentCwd       string
	ParentDelegated bool
	TargetHarness   string
	Task            string
	Cwd             string
	Materials       []string
	Title           string
	Model           string
	TimeoutSeconds  int
	IdempotencyKey  string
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
	taskID        string
	parentSession string
	childConv     *Conversation
	round         int
	generation    int
	settled       bool
	timer         *time.Timer
}

type delegatedLaunchProfile struct {
	mode                  string
	rules                 json.RawMessage
	cliDirName            string
	sandbox               bool
	disallowedTools       []string
	isolateSettingSources bool
	env                   map[string]string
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
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case sessionproto.HarnessClaude, "claude-code":
		return sessionproto.HarnessClaude, nil
	case sessionproto.HarnessCodex:
		return sessionproto.HarnessCodex, nil
	case sessionproto.HarnessAgy, "antigravity":
		return sessionproto.HarnessAgy, nil
	default:
		return "", fmt.Errorf("unsupported target_harness %q (allowed: claude, codex, agy)", raw)
	}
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

// prepareReadOnlyProfile 为三家工具构造真只读与隔离启动档；无法落实时返回错误并拒绝启动。
func (m *Manager) prepareReadOnlyProfile(targetHarness string) (delegatedLaunchProfile, error) {
	baseEnv := map[string]string{
		sessionproto.DelegatedMark: "1",
	}
	switch targetHarness {
	case sessionproto.HarnessCodex:
		rules, _ := json.Marshal(map[string]any{
			"permissions": map[string]any{
				"deny": []string{
					"file_change",
					"permissions",
					"mcp__zeta-peers",
					"mcp__zeta-peers__*",
				},
			},
		})
		return delegatedLaunchProfile{
			mode:  "approval_policy=on-request,approvals_reviewer=user,sandbox_mode=read-only",
			rules: rules,
			env:   baseEnv,
		}, nil

	case sessionproto.HarnessClaude:
		rules, _ := json.Marshal(map[string]any{
			"permissions": map[string]any{
				"deny": []string{
					"Edit",
					"Write",
					"NotebookEdit",
					"Agent",
					"SendMessage",
					"ListAgents",
					"mcp__zeta-peers",
					"mcp__zeta-peers__*",
				},
			},
		})
		return delegatedLaunchProfile{
			mode:  "default",
			rules: rules,
			disallowedTools: []string{
				"Edit", "Write", "NotebookEdit", "Agent", "SendMessage", "ListAgents",
				"mcp__zeta-peers__delegate_task",
				"mcp__zeta-peers__send_to_conversation",
				"mcp__zeta-peers__followup_delegation",
				"mcp__zeta-peers__cancel_delegation",
				"mcp__zeta-peers__get_delegation_status",
				"mcp__zeta-peers__list_conversations",
			},
			isolateSettingSources: true,
			env:                   baseEnv,
		}, nil

	case sessionproto.HarnessAgy:
		if err := m.ensureAgyReadOnlySettings(); err != nil {
			return delegatedLaunchProfile{}, fmt.Errorf("failed to prepare Antigravity read-only isolated settings (refusing launch): %w", err)
		}
		rules, _ := json.Marshal(map[string]any{
			"permissions": map[string]any{
				"deny": []string{
					"write_file",
					"edit_file",
					"replace_file_content",
					"multi_replace_file_content",
					"mcp__zeta-peers",
					"mcp__zeta-peers__*",
				},
			},
		})
		return delegatedLaunchProfile{
			mode:       "default",
			rules:      rules,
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
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	roDir := filepath.Join(agyDir, delegationAgyROCliDir)
	if err := os.MkdirAll(roDir, 0o700); err != nil {
		return err
	}
	cfg := map[string]any{
		"toolPermission": "ask",
	}
	// 仅保留模型与中转提供方（若存在），绝不拷贝 always-proceed 或自动放行字段
	if raw, err := os.ReadFile(filepath.Join(agyDir, "settings.json")); err == nil {
		var orig map[string]any
		if json.Unmarshal(raw, &orig) == nil {
			for _, k := range []string{"model", "modelProvider", "geminiApiKey", "baseUrl"} {
				if v, ok := orig[k]; ok {
					cfg[k] = v
				}
			}
		}
	}
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(roDir, "settings.json"), encoded, 0o600)
}

// DelegateTask 由父会话派发一个单层只读跨工具委派子会话；先落盘保存任务号与去重键，再启动独立子会话并立即返回。
func (m *Manager) DelegateTask(req DelegationRequest) (DelegationTask, bool, error) {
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
	cwd := cmp.Or(strings.TrimSpace(req.Cwd), strings.TrimSpace(req.ParentCwd))
	if cwd == "" {
		return DelegationTask{}, false, errors.New("missing working directory cwd")
	}

	// 1. 先检查幂等键（断线重试时仅创建一个子会话，重连能找回原任务）
	store := m.delegationsStore()
	now := m.deps.now()
	taskID := "del-" + newUUID()[:12]
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title, _ = truncatePeerPreview(taskText, 48)
	}
	initial := DelegationTask{
		TaskID:         taskID,
		IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
		ParentSession:  req.ParentSession,
		ParentHarness:  req.ParentHarness,
		ParentTitle:    req.ParentTitle,
		ChildHarness:   targetHarness,
		Cwd:            cwd,
		Title:          title,
		Model:          strings.TrimSpace(req.Model),
		Depth:          1,
		CurrentRound:   1,
		Generation:     1,
		ExecStatus:     DelegationExecStarting,
		DeliveryStatus: DelegationDeliveryPending,
		CreatedAt:      now,
		UpdatedAt:      now,
		Rounds: []DelegationRound{{
			Round:          1,
			Generation:     1,
			IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
			Prompt:         taskText,
			ExecStatus:     DelegationExecStarting,
			DeliveryStatus: DelegationDeliveryPending,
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

	// 2. 准备三家真只读隔离档（无法落实时拒绝启动并标记任务失败）
	profile, err := m.prepareReadOnlyProfile(targetHarness)
	if err != nil {
		failed, _ := store.Update(saved.TaskID, func(t *DelegationTask) error {
			t.ExecStatus = DelegationExecFailed
			t.Error = err.Error()
			t.FinishedAt = m.deps.now()
			if len(t.Rounds) > 0 {
				t.Rounds[0].ExecStatus = DelegationExecFailed
				t.Rounds[0].Error = err.Error()
				t.Rounds[0].FinishedAt = t.FinishedAt
			}
			return nil
		})
		return failed, false, err
	}

	// 3. 创建带核心租约的独立子会话（不干扰任何已有主会话）
	child := m.spawnDelegatedConversation(saved, profile)
	timeout := clampDelegationTimeout(req.TimeoutSeconds)
	promptBody := formatDelegatedTaskPrompt(taskText, req.Materials)
	if err := m.startDelegatedRound(saved.TaskID, saved.ParentSession, child, 1, 1, profile, promptBody, timeout); err != nil {
		m.releaseDelegatedLease(saved.TaskID, child)
		failed, _ := store.Update(saved.TaskID, func(t *DelegationTask) error {
			t.ExecStatus = DelegationExecFailed
			t.Error = err.Error()
			t.FinishedAt = m.deps.now()
			if len(t.Rounds) > 0 {
				t.Rounds[0].ExecStatus = DelegationExecFailed
				t.Rounds[0].Error = err.Error()
				t.Rounds[0].FinishedAt = t.FinishedAt
			}
			return nil
		})
		m.refreshParentAgentTree(saved.ParentSession)
		return failed, false, err
	}

	cur, _ := store.Get(saved.TaskID)
	m.refreshParentAgentTree(saved.ParentSession)
	return cur, false, nil
}

func (m *Manager) spawnDelegatedConversation(task DelegationTask, profile delegatedLaunchProfile) *Conversation {
	m.mu.Lock()
	m.seq++
	id := "c" + strconv.Itoa(m.seq)
	c := New(id, Spec{
		Session:      task.ChildSession,
		Cwd:          task.Cwd,
		Title:        task.Title,
		Harness:      task.ChildHarness,
		stateRefs:    m.stateRefs,
		isFenceStale: m.isFenceStale,
	}, m.deps, m.send)
	m.all[c] = true
	if task.ChildSession != "" {
		m.bySession[task.ChildSession] = c
	}
	m.mu.Unlock()

	_, _ = c.Call(func() (any, error) {
		c.delegatedTaskID = task.TaskID
		c.delegatedParentSession = task.ParentSession
		c.delegatedRound = task.CurrentRound
		c.delegatedGeneration = task.Generation
		c.delegatedProfile = &profile
		c.leaseCount = 1
		c.sandbox = profile.sandbox
		c.allow.user = false
		c.modes.user = c.modes.normalize(profile.mode)
		if task.Model != "" {
			model := task.Model
			c.model = &model
		}
		return nil, nil
	})
	return c
}

func (m *Manager) startDelegatedRound(
	taskID, parentSession string,
	child *Conversation,
	round, generation int,
	profile delegatedLaunchProfile,
	promptBody string,
	timeout time.Duration,
) error {
	ad := &activeDelegation{
		taskID:        taskID,
		parentSession: parentSession,
		childConv:     child,
		round:         round,
		generation:    generation,
	}
	// 单一超时预算覆盖就绪等待与回复等待全过程
	ad.timer = time.AfterFunc(timeout, func() {
		m.settleDelegatedRound(taskID, round, generation, DelegationExecFailed, "", fmt.Sprintf("delegated task exceeded %s timeout budget", timeout))
	})

	m.delegMu.Lock()
	if m.activeDelegations == nil {
		m.activeDelegations = map[string]*activeDelegation{}
	}
	if prev := m.activeDelegations[taskID]; prev != nil && prev.timer != nil {
		prev.timer.Stop()
	}
	m.activeDelegations[taskID] = ad
	m.delegMu.Unlock()

	var hostKey, childSid string
	_, err := child.Call(func() (any, error) {
		child.delegatedRound = round
		child.delegatedGeneration = generation
		child.delegatedProfile = &profile
		child.leaseCount = max(child.leaseCount, 1)
		p := child.authorize(profile.mode, false, profile.rules)
		if p == nil {
			return nil, errors.New("failed to start read-only delegated child process")
		}
		hostKey = child.currentHostKey()
		childSid = child.session
		out := child.stage(promptBody, nil, nil, sessionproto.BusySendAfterTurn)
		child.deliverStaged(p, out, !child.busy || out.item != nil)
		return nil, nil
	})
	if err != nil {
		ad.timer.Stop()
		return err
	}

	_, _ = m.delegationsStore().Update(taskID, func(t *DelegationTask) error {
		if t.CurrentRound == round && t.Generation == generation && t.IsActive() {
			t.ExecStatus = DelegationExecRunning
		}
		if hostKey != "" {
			t.ChildHostKey = hostKey
		}
		if childSid != "" {
			t.ChildSession = childSid
		}
		for i := range t.Rounds {
			if t.Rounds[i].Round == round && t.Rounds[i].Generation == generation && t.Rounds[i].ExecStatus == DelegationExecStarting {
				t.Rounds[i].ExecStatus = DelegationExecRunning
			}
		}
		return nil
	})
	return nil
}

// GetDelegationStatus 查询单个任务或父会话名下的全部委派任务状态。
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
		return t, nil
	}
	tasks := store.ByParent(parentSession)
	if tasks == nil {
		tasks = []DelegationTask{}
	}
	return map[string]any{"tasks": tasks}, nil
}

// FollowupDelegation 沿用原任务号对应的同一子会话发起新一轮追问，并递增轮次与代次以隔绝旧轮迟到事件。
func (m *Manager) FollowupDelegation(req DelegationFollowupRequest) (DelegationTask, bool, error) {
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
	if req.IdempotencyKey != "" {
		for _, r := range cur.Rounds {
			if r.IdempotencyKey == req.IdempotencyKey {
				return cur, true, nil
			}
		}
	}
	if cur.IsActive() {
		return DelegationTask{}, false, fmt.Errorf("delegated task %s round %d is still active (%s); wait or cancel first", taskID, cur.CurrentRound, cur.ExecStatus)
	}

	profile, err := m.prepareReadOnlyProfile(cur.ChildHarness)
	if err != nil {
		return DelegationTask{}, false, err
	}

	// 优先复用热态租约子会话；若核心刚重启且子会话未挂在内存则按原 ChildSession 复接
	m.delegMu.Lock()
	var child *Conversation
	if ad := m.activeDelegations[taskID]; ad != nil {
		child = ad.childConv
	}
	m.delegMu.Unlock()
	if child == nil && cur.ChildSession != "" {
		m.mu.Lock()
		child = m.bySession[cur.ChildSession]
		m.mu.Unlock()
	}
	if child == nil {
		child = m.spawnDelegatedConversation(cur, profile)
	}

	nextRound := cur.CurrentRound + 1
	nextGen := cur.Generation + 1
	now := m.deps.now()
	_, err = store.Update(taskID, func(t *DelegationTask) error {
		if t.IsActive() {
			return fmt.Errorf("delegated task %s is still active", taskID)
		}
		t.CurrentRound = nextRound
		t.Generation = nextGen
		t.ExecStatus = DelegationExecStarting
		t.DeliveryStatus = DelegationDeliveryPending
		t.BlockedReason = ""
		t.Error = ""
		t.FinishedAt = 0
		t.Rounds = append(t.Rounds, DelegationRound{
			Round:          nextRound,
			Generation:     nextGen,
			IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
			Prompt:         msg,
			ExecStatus:     DelegationExecStarting,
			DeliveryStatus: DelegationDeliveryPending,
			StartedAt:      now,
		})
		return nil
	})
	if err != nil {
		return DelegationTask{}, false, fmt.Errorf("failed to persist followup ledger: %w", err)
	}

	timeout := clampDelegationTimeout(req.TimeoutSeconds)
	if err := m.startDelegatedRound(taskID, req.ParentSession, child, nextRound, nextGen, profile, msg, timeout); err != nil {
		failed, _ := store.Update(taskID, func(t *DelegationTask) error {
			if t.CurrentRound != nextRound || t.Generation != nextGen {
				return nil
			}
			t.ExecStatus = DelegationExecFailed
			t.Error = err.Error()
			t.FinishedAt = m.deps.now()
			for i := range t.Rounds {
				if t.Rounds[i].Round == nextRound && t.Rounds[i].Generation == nextGen {
					t.Rounds[i].ExecStatus = DelegationExecFailed
					t.Rounds[i].Error = err.Error()
					t.Rounds[i].FinishedAt = t.FinishedAt
				}
			}
			return nil
		})
		m.refreshParentAgentTree(req.ParentSession)
		return failed, false, err
	}
	cur, _ = store.Get(taskID)
	m.refreshParentAgentTree(req.ParentSession)
	return cur, false, nil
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
	m.settleDelegatedRound(taskID, round, gen, DelegationExecCancelled, "", reason)
	if child != nil {
		child.do(func() {
			child.interrupt()
			child.flush()
		})
	}
	out, _ := store.Get(taskID)
	return out, nil
}

// onDelegatedChildTurnFinished 由子会话轮次结束触发；对 Codex 兼容嵌套 collabAgentToolCall 子线程排水。
func (m *Manager) onDelegatedChildTurnFinished(c *Conversation, taskID string, round, generation int, outcome string, answerText string, tokens int64) {
	if m == nil || taskID == "" {
		return
	}
	// 若仍有嵌套后台子代理（如 Codex collabAgentToolCall）在跑且并非出错/打断，等待子线程排水后再终态结算
	if outcome != outcomeFailed && outcome != outcomeInterrupted && outcome != outcomeStopped {
		if bg := c.activeBackgroundCount(); bg > 0 {
			return
		}
	}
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
	go m.settleDelegatedRoundWithTokens(taskID, round, generation, execStatus, answerText, errText, tokens)
}

// onDelegatedChildBackgroundDrained 在子会话后台子代理数量归零且主轮已空闲时完成延迟排水结算。
func (m *Manager) onDelegatedChildBackgroundDrained(c *Conversation, taskID string, round, generation int) {
	if m == nil || taskID == "" || c == nil {
		return
	}
	answerText := c.delegatedLastAnswerText()
	tokens := c.usageView().Total.Total()
	go m.settleDelegatedRoundWithTokens(taskID, round, generation, DelegationExecCompleted, answerText, "", tokens)
}

// onDelegatedChildExited 在委派子进程异常退出时立即标记当前活跃轮次为 failed，绝不误记为成功。
func (m *Manager) onDelegatedChildExited(taskID string, round, generation int, detail string) {
	if m == nil || taskID == "" {
		return
	}
	msg := cmp.Or(strings.TrimSpace(detail), "delegated child process exited unexpectedly")
	go m.settleDelegatedRoundWithTokens(taskID, round, generation, DelegationExecFailed, "", msg, 0)
}

func (m *Manager) settleDelegatedRound(taskID string, round, generation int, execStatus, rawOutput, errText string) {
	m.settleDelegatedRoundWithTokens(taskID, round, generation, execStatus, rawOutput, errText, 0)
}

func (m *Manager) settleDelegatedRoundWithTokens(taskID string, round, generation int, execStatus, rawOutput, errText string, tokens int64) {
	if m == nil || taskID == "" {
		return
	}
	// 原子抢占 (taskID, round, generation) 终态：同一轮次只结算一次，迟到的结果或迟到的取消均被忽略
	m.delegMu.Lock()
	ad := m.activeDelegations[taskID]
	if ad != nil && (ad.round != round || ad.generation != generation || ad.settled) {
		m.delegMu.Unlock()
		return
	}
	if ad != nil {
		ad.settled = true
		if ad.timer != nil {
			ad.timer.Stop()
			ad.timer = nil
		}
	}
	m.delegMu.Unlock()

	// 立即撤回本轮在双端挂起的全部代理审批卡片
	m.withdrawProxyPrompts(taskID, round)

	store := m.delegationsStore()
	cur, ok := store.Get(taskID)
	if !ok || cur.CurrentRound != round || cur.Generation != generation || !cur.IsActive() {
		return
	}

	fullText := strings.TrimSpace(rawOutput)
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
	now := m.deps.now()
	updated, persistErr := store.Update(taskID, func(t *DelegationTask) error {
		if t.CurrentRound != round || t.Generation != generation || !t.IsActive() {
			return nil
		}
		t.ExecStatus = execStatus
		t.Summary = summary
		if outPath != "" {
			t.OutputPath = outPath
		}
		if errText != "" {
			t.Error = errText
		}
		if tokens > 0 {
			t.Tokens = tokens
		}
		t.FinishedAt = now
		for i := range t.Rounds {
			if t.Rounds[i].Round == round && t.Rounds[i].Generation == generation {
				t.Rounds[i].ExecStatus = execStatus
				t.Rounds[i].Summary = summary
				t.Rounds[i].OutputPath = outPath
				t.Rounds[i].Error = errText
				t.Rounds[i].Tokens = tokens
				t.Rounds[i].FinishedAt = now
			}
		}
		return nil
	})
	if persistErr != nil {
		updated.Error = strings.TrimSpace(updated.Error + "; " + persistErr.Error())
	}

	m.deliverDelegationResultToParent(updated, round, generation)
	m.refreshParentAgentTree(updated.ParentSession)
}

func (m *Manager) deliverDelegationResultToParent(task DelegationTask, round, generation int) {
	if task.ParentSession == "" {
		return
	}
	// 取消由父会话显式发起时可选择只写台账或回传取消确认；此处仅在非主动取消（或有受阻/失败）时自动回传父会话，
	// 但若是 completed / failed 必须可靠回传，若是 cancelled 标记 delivered/skipped 不打扰父会话（仍可查台账）。
	if task.ExecStatus == DelegationExecCancelled {
		_, _ = m.delegationsStore().Update(task.TaskID, func(t *DelegationTask) error {
			t.DeliveryStatus = DelegationDeliveryDelivered
			for i := range t.Rounds {
				if t.Rounds[i].Round == round && t.Rounds[i].Generation == generation {
					t.Rounds[i].DeliveryStatus = DelegationDeliveryDelivered
				}
			}
			return nil
		})
		return
	}

	// 核查父会话是否已被 /clear 清空换号：若已重置则绝不串入新会话，记录 blocked_parent_gone 供追溯
	if m.isSessionReset(task.ParentSession) {
		_, _ = m.delegationsStore().Update(task.TaskID, func(t *DelegationTask) error {
			t.DeliveryStatus = DelegationDeliveryBlockedParentGone
			for i := range t.Rounds {
				if t.Rounds[i].Round == round && t.Rounds[i].Generation == generation {
					t.Rounds[i].DeliveryStatus = DelegationDeliveryBlockedParentGone
				}
			}
			return nil
		})
		return
	}

	envelope := sessionproto.FormatDelegationResultEnvelope(
		task.TaskID,
		round,
		task.ChildHarness,
		task.Title,
		task.ExecStatus,
		task.OutputPath,
		task.BlockedReason,
		cmp.Or(task.Summary, task.Error),
	)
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
		BusyMode:        sessionproto.BusySendAfterTurn,
	})
	deliveryStatus := res.Status
	if err != nil && deliveryStatus == "" {
		deliveryStatus = DelegationDeliveryFailed
	}
	if deliveryStatus == "" {
		deliveryStatus = DelegationDeliveryDelivered
	}
	_, _ = m.delegationsStore().Update(task.TaskID, func(t *DelegationTask) error {
		t.DeliveryStatus = deliveryStatus
		if err != nil {
			if t.Error != "" {
				t.Error += "; parent delivery failed: " + err.Error()
			} else {
				t.Error = "parent delivery failed: " + err.Error()
			}
		}
		for i := range t.Rounds {
			if t.Rounds[i].Round == round && t.Rounds[i].Generation == generation {
				t.Rounds[i].DeliveryStatus = deliveryStatus
			}
		}
		return nil
	})
}

func (m *Manager) releaseDelegatedLease(taskID string, child *Conversation) {
	m.delegMu.Lock()
	if ad := m.activeDelegations[taskID]; ad != nil {
		if ad.timer != nil {
			ad.timer.Stop()
		}
		delete(m.activeDelegations, taskID)
	}
	m.delegMu.Unlock()
	if child != nil {
		child.do(func() {
			if child.leaseCount > 0 {
				child.leaseCount--
			}
		})
	}
}

func (m *Manager) markSessionReset(before string) {
	if m == nil || strings.TrimSpace(before) == "" {
		return
	}
	m.delegMu.Lock()
	if m.resetSessions == nil {
		m.resetSessions = map[string]bool{}
	}
	m.resetSessions[before] = true
	m.delegMu.Unlock()
}

func (m *Manager) isSessionReset(sessionID string) bool {
	if m == nil || sessionID == "" {
		return false
	}
	m.delegMu.Lock()
	defer m.delegMu.Unlock()
	return m.resetSessions[sessionID]
}

// adoptDelegatedTasks 在核心热升级 Adopt 时恢复仍在运行的委派子会话租约，并补投尚未确认回传的结果。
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
	for _, task := range active {
		if !task.IsActive() {
			if task.DeliveryStatus == DelegationDeliveryPending {
				go m.deliverDelegationResultToParent(task, task.CurrentRound, task.Generation)
			}
			continue
		}
		h, ok := byKey[task.ChildHostKey]
		if !ok && task.ChildSession != "" {
			h, ok = bySid[task.ChildSession]
		}
		if !ok {
			// 核心交班时托管子进程已经不存在：标记为失败而非悬空或误记成功
			go m.settleDelegatedRound(task.TaskID, task.CurrentRound, task.Generation, DelegationExecFailed, "", "delegated child process missing after core handover")
			continue
		}
		m.mu.Lock()
		c := m.bySession[h.Session]
		if c == nil {
			for conv := range m.all {
				v, err := conv.Call(func() (any, error) { return conv.currentHostKey() == h.Key, nil })
				if err == nil && v == true {
					c = conv
					break
				}
			}
		}
		if c == nil {
			m.seq++
			c = New("c"+strconv.Itoa(m.seq), Spec{
				Session:      h.Session,
				File:         h.File,
				Cwd:          cmp.Or(h.Cwd, task.Cwd),
				Title:        cmp.Or(h.Title, task.Title),
				Harness:      cmp.Or(h.Harness, task.ChildHarness),
				attach:       &h,
				stateRefs:    m.stateRefs,
				isFenceStale: m.isFenceStale,
			}, m.deps, m.send)
			m.all[c] = true
			if h.Session != "" {
				m.bySession[h.Session] = c
			}
		}
		m.mu.Unlock()

		_, _ = c.Call(func() (any, error) {
			c.delegatedTaskID = task.TaskID
			c.delegatedParentSession = task.ParentSession
			c.delegatedRound = task.CurrentRound
			c.delegatedGeneration = task.Generation
			c.leaseCount = max(c.leaseCount, 1)
			return nil, nil
		})
		m.delegMu.Lock()
		if m.activeDelegations == nil {
			m.activeDelegations = map[string]*activeDelegation{}
		}
		m.activeDelegations[task.TaskID] = &activeDelegation{
			taskID:        task.TaskID,
			parentSession: task.ParentSession,
			childConv:     c,
			round:         task.CurrentRound,
			generation:    task.Generation,
		}
		m.delegMu.Unlock()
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

// delegatedAgentTreeSnapshot 将归属 parentSession 的跨工具委派子任务投影为标准 AgentTreeSnapshot 节点与消息。
func (m *Manager) delegatedAgentTreeSnapshot(parentSession string, includeMessages bool) *sessionproto.AgentTreeSnapshot {
	if m == nil || parentSession == "" {
		return nil
	}
	tasks := m.delegationsStore().ByParent(parentSession)
	if len(tasks) == 0 {
		return nil
	}
	snap := &sessionproto.AgentTreeSnapshot{
		SessionID: parentSession,
		Nodes:     make([]sessionproto.AgentTreeNode, 0, len(tasks)),
	}
	for idx, t := range tasks {
		nodeID := "delegation:" + t.TaskID
		node := sessionproto.AgentTreeNode{
			ID:             nodeID,
			ParentID:       parentSession,
			Depth:          1,
			TypeName:       t.ChildHarness,
			Role:           harnessdef.For(t.ChildHarness).DisplayName(),
			Label:          cmp.Or(t.Title, t.ChildHarness),
			Harness:        t.ChildHarness,
			SessionID:      t.ChildSession,
			Delegated:      true,
			Round:          t.CurrentRound,
			Model:          t.Model,
			Tokens:         t.Tokens,
			Status:         delegationNodeStatus(t.ExecStatus),
			Summary:        t.Summary,
			SpawnStepIndex: idx + 1,
			StartedAt:      t.CreatedAt,
			UpdatedAt:      t.UpdatedAt,
		}
		if t.ExecStatus == DelegationExecWaitingApproval {
			node.WaitReason = "waiting_approval"
		}
		if t.ExecStatus == DelegationExecFailed || t.BlockedReason != "" {
			node.Failure = sessionproto.ClassifyAgentFailure(cmp.Or(t.BlockedReason, t.Error))
		}
		snap.Nodes = append(snap.Nodes, node)
		if includeMessages {
			for _, r := range t.Rounds {
				snap.Messages = append(snap.Messages, sessionproto.AgentTreeMessage{
					ID:        fmt.Sprintf("%s:r%d:prompt", t.TaskID, r.Round),
					Kind:      "delegate",
					NodeID:    nodeID,
					FromID:    parentSession,
					ToID:      nodeID,
					Preview:   firstLinePreview(r.Prompt, 160),
					Timestamp: r.StartedAt,
				})
				if r.Summary != "" || r.Error != "" {
					kind := "report"
					if r.ExecStatus == DelegationExecFailed {
						kind = "error"
					}
					snap.Messages = append(snap.Messages, sessionproto.AgentTreeMessage{
						ID:        fmt.Sprintf("%s:r%d:result", t.TaskID, r.Round),
						Kind:      kind,
						NodeID:    nodeID,
						FromID:    nodeID,
						ToID:      parentSession,
						Preview:   firstLinePreview(cmp.Or(r.Summary, r.Error), 160),
						Timestamp: r.FinishedAt,
					})
				}
			}
		}
	}
	return snap
}

func (m *Manager) readDelegatedAgentTreeMessage(nodeID, messageID string) (sessionproto.AgentTreeMessageContent, bool, error) {
	taskID, ok := strings.CutPrefix(nodeID, "delegation:")
	if !ok || taskID == "" {
		return sessionproto.AgentTreeMessageContent{}, false, nil
	}
	t, exists := m.delegationsStore().Get(taskID)
	if !exists {
		return sessionproto.AgentTreeMessageContent{}, true, fmt.Errorf("delegated task %s not found", taskID)
	}
	// messageID 格式：<taskID>:r<N>:prompt 或 <taskID>:r<N>:result
	round := t.CurrentRound
	isPrompt := strings.HasSuffix(messageID, ":prompt")
	if rest, ok := strings.CutPrefix(messageID, taskID+":r"); ok {
		if numStr, _, ok := strings.Cut(rest, ":"); ok {
			if n, err := strconv.Atoi(numStr); err == nil && n > 0 {
				round = n
			}
		}
	}
	var content string
	var ts int64
	if isPrompt {
		for _, r := range t.Rounds {
			if r.Round == round {
				content = r.Prompt
				ts = r.StartedAt
				break
			}
		}
		return sessionproto.AgentTreeMessageContent{
			ID:        messageID,
			NodeID:    nodeID,
			FromID:    t.ParentSession,
			FromLabel: cmp.Or(t.ParentTitle, t.ParentHarness),
			ToID:      nodeID,
			ToLabel:   cmp.Or(t.Title, t.ChildHarness),
			Title:     t.Title,
			Content:   content,
			Timestamp: ts,
		}, true, nil
	}
	content, err := m.delegationsStore().ReadRoundOutput(taskID, round)
	if err != nil {
		return sessionproto.AgentTreeMessageContent{}, true, err
	}
	for _, r := range t.Rounds {
		if r.Round == round {
			ts = r.FinishedAt
			break
		}
	}
	return sessionproto.AgentTreeMessageContent{
		ID:        messageID,
		NodeID:    nodeID,
		FromID:    nodeID,
		FromLabel: cmp.Or(t.Title, t.ChildHarness),
		ToID:      t.ParentSession,
		ToLabel:   cmp.Or(t.ParentTitle, t.ParentHarness),
		Title:     t.Title,
		Content:   content,
		Timestamp: ts,
	}, true, nil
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

func firstLinePreview(s string, limit int) string {
	out, _ := truncatePeerPreview(s, limit)
	return out
}

func mergeAgentTreeSnapshots(native, delegated *sessionproto.AgentTreeSnapshot) *sessionproto.AgentTreeSnapshot {
	if delegated == nil || len(delegated.Nodes) == 0 {
		return native
	}
	if native == nil {
		return delegated
	}
	merged := &sessionproto.AgentTreeSnapshot{
		SessionID: native.SessionID,
		Nodes:     make([]sessionproto.AgentTreeNode, 0, len(native.Nodes)+len(delegated.Nodes)),
		Messages:  make([]sessionproto.AgentTreeMessage, 0, len(native.Messages)+len(delegated.Messages)),
	}
	merged.Nodes = append(merged.Nodes, native.Nodes...)
	merged.Nodes = append(merged.Nodes, delegated.Nodes...)
	merged.Messages = append(merged.Messages, native.Messages...)
	merged.Messages = append(merged.Messages, delegated.Messages...)
	return merged
}
