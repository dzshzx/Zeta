package conv

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	DelegationExecStarting        = "starting"
	DelegationExecRunning         = "running"
	DelegationExecWaitingApproval = "waiting_approval"
	DelegationExecCompleted       = "completed"
	DelegationExecFailed          = "failed"
	DelegationExecCancelled       = "cancelled"

	DelegationDeliveryPending           = "pending"
	DelegationDeliveryDelivered         = PeerStatusDelivered
	DelegationDeliveryQueued            = PeerStatusQueued
	DelegationDeliveryQueuedWaiting     = PeerStatusQueuedWaiting
	DelegationDeliveryQueuedForOpen     = PeerStatusQueuedForOpen
	DelegationDeliveryBlockedElsewhere  = PeerStatusBlockedElsewhere
	DelegationDeliveryBlockedParentGone = "blocked_parent_gone"
	DelegationDeliveryUnverified        = PeerStatusUnverified
	DelegationDeliveryFailed            = PeerStatusFailed

	maxDelegationTasks = 500
)

// DelegationRound 记录单次委派任务中某一轮（首轮或后续追问）的执行结果与回传状态。
type DelegationRound struct {
	Round          int          `json:"round"`
	Generation     int          `json:"generation"`
	IdempotencyKey string       `json:"idempotency_key,omitempty"`
	Prompt         string       `json:"prompt"`
	ExecStatus     string       `json:"exec_status"`
	DeliveryStatus string       `json:"delivery_status,omitempty"`
	Summary        string       `json:"summary,omitempty"`
	OutputPath     string       `json:"output_path,omitempty"`
	BlockedReason  string       `json:"blocked_reason,omitempty"`
	BlockedMsg     *locales.Msg `json:"blocked_msg,omitempty"`
	Error          string       `json:"error,omitempty"`
	AppliedEffort  string       `json:"applied_effort,omitempty"`
	Tokens         int64        `json:"tokens,omitempty"`
	StartedAt      int64        `json:"started_at,omitempty"`
	DeadlineAt     int64        `json:"deadline_at,omitempty"`
	FinishedAt     int64        `json:"finished_at,omitempty"`
}

// DelegationTask 记录一条核心托管的单层跨工具委派任务（只读或可写 worktree）的完整台账。
// 执行结果（ExecStatus / Summary / OutputPath）与回传结果（DeliveryStatus）分开记录。
type DelegationTask struct {
	TaskID               string            `json:"task_id"`
	IdempotencyKey       string            `json:"idempotency_key,omitempty"`
	ParentSession        string            `json:"parent_session"`
	ParentHarness        string            `json:"parent_harness,omitempty"`
	ParentTitle          string            `json:"parent_title,omitempty"`
	ChildHarness         string            `json:"child_harness"`
	ChildSession         string            `json:"child_session,omitempty"`
	ChildHostKey         string            `json:"child_host_key,omitempty"`
	Cwd                  string            `json:"cwd,omitempty"`
	Title                string            `json:"title,omitempty"`
	Model                string            `json:"model,omitempty"`
	Effort               string            `json:"effort,omitempty"`
	AppliedEffort        string            `json:"applied_effort,omitempty"`
	AccessMode           string            `json:"access_mode,omitempty"`
	WorktreePath         string            `json:"worktree_path,omitempty"`
	WorktreeBranch       string            `json:"worktree_branch,omitempty"`
	WorktreeRepoRoot     string            `json:"worktree_repo_root,omitempty"`
	WorktreeBaseRef      string            `json:"worktree_base_ref,omitempty"`
	WorktreeBaseCommit   string            `json:"worktree_base_commit,omitempty"`
	WorktreeBackend      string            `json:"worktree_backend,omitempty"`
	WorktreeStatus       string            `json:"worktree_status,omitempty"`
	WorktreeDirty        bool              `json:"worktree_dirty,omitempty"`
	WorktreeChangedFiles int               `json:"worktree_changed_files,omitempty"`
	WorktreeAheadCommits int               `json:"worktree_ahead_commits,omitempty"`
	WorktreeDiffStat     string            `json:"worktree_diff_stat,omitempty"`
	Depth                int               `json:"depth"`
	CurrentRound         int               `json:"current_round"`
	Generation           int               `json:"generation"`
	ExecStatus           string            `json:"exec_status"`
	DeliveryStatus       string            `json:"delivery_status,omitempty"`
	Summary              string            `json:"summary,omitempty"`
	OutputPath           string            `json:"output_path,omitempty"`
	BlockedReason        string            `json:"blocked_reason,omitempty"`
	BlockedMsg           *locales.Msg      `json:"blocked_msg,omitempty"`
	Error                string            `json:"error,omitempty"`
	Tokens               int64             `json:"tokens,omitempty"`
	CreatedAt            int64             `json:"created_at,omitempty"`
	DeadlineAt           int64             `json:"deadline_at,omitempty"`
	UpdatedAt            int64             `json:"updated_at,omitempty"`
	FinishedAt           int64             `json:"finished_at,omitempty"`
	Rounds               []DelegationRound `json:"rounds,omitempty"`
	blockedSeq           uint64
}

func (t DelegationTask) effectiveAccessMode() string {
	if t.AccessMode == sessionproto.DelegatedAccessWrite {
		return sessionproto.DelegatedAccessWrite
	}
	return sessionproto.DelegatedAccessReadOnly
}

func (t DelegationTask) isWritable() bool {
	return t.AccessMode == sessionproto.DelegatedAccessWrite
}

func (t *DelegationTask) applyWorktreeStatus(st worktreeStatus, nextStatus string) {
	t.WorktreeDirty = st.dirty
	t.WorktreeChangedFiles = st.changedFiles
	t.WorktreeAheadCommits = st.aheadCommits
	t.WorktreeDiffStat = st.diffStat
	if nextStatus != "" {
		t.WorktreeStatus = nextStatus
	}
}

// IsActive 报告该任务当前轮次是否仍在执行中或等待审批。
func (t DelegationTask) IsActive() bool {
	return t.ExecStatus == DelegationExecStarting ||
		t.ExecStatus == DelegationExecRunning ||
		t.ExecStatus == DelegationExecWaitingApproval
}

// MatchesRound 报告任务当前是否仍处于指定 (round, generation)。
func (t DelegationTask) MatchesRound(round, generation int) bool {
	return t.CurrentRound == round && t.Generation == generation
}

func (t DelegationTask) hasBlocked() bool {
	return t.BlockedReason != "" || t.BlockedMsg != nil
}

// clearBlocked 按单调序号 clearSeq 清除任务顶层及对应轮次的受阻原因；
// 当 clearSeq == 0 或已被更高或同序号覆盖时不做改动，返回值报告可见受阻字段是否发生变化。
func (t *DelegationTask) clearBlocked(round, generation int, clearSeq uint64) bool {
	if clearSeq == 0 || t.blockedSeq >= clearSeq {
		return false
	}
	t.blockedSeq = clearSeq
	return t.forceClearBlocked(round, generation)
}

func (t *DelegationTask) forceClearBlocked(round, generation int) bool {
	changed := false
	if t.hasBlocked() {
		t.BlockedReason = ""
		t.BlockedMsg = nil
		changed = true
	}
	updateTaskRound(t, round, generation, func(r *DelegationRound) {
		if r.BlockedReason != "" || r.BlockedMsg != nil {
			r.BlockedReason = ""
			r.BlockedMsg = nil
			changed = true
		}
	})
	return changed
}

type delegationStoreFile struct {
	Tasks []DelegationTask `json:"tasks,omitempty"`
}

// DelegationStore 持久化跨工具委派台账与限长外的全量正文落盘文件；所有写盘错误均显式上浮并回滚内存。
type DelegationStore struct {
	path      string
	outputDir string

	saveMu sync.Mutex
	mu     sync.RWMutex
	order  []string
	tasks  map[string]DelegationTask
	byIdem map[string]string // parentSession + "\x00" + idempotencyKey -> taskID
	memOut map[string]string // path == "" 时的内存正文存储（供测试与无盘运行）
}

// LoadDelegationStore 读取或初始化跨工具委派持久化台账；path 为空时仅在内存运行。
func LoadDelegationStore(path string) *DelegationStore {
	var outDir string
	if path != "" {
		outDir = filepath.Join(filepath.Dir(path), "delegation-outputs")
	}
	s := &DelegationStore{
		path:      path,
		outputDir: outDir,
		tasks:     map[string]DelegationTask{},
		byIdem:    map[string]string{},
		memOut:    map[string]string{},
	}
	if path == "" {
		return s
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	var disk delegationStoreFile
	if json.Unmarshal(raw, &disk) != nil {
		return s
	}
	for _, t := range disk.Tasks {
		if t.TaskID == "" {
			continue
		}
		s.tasks[t.TaskID] = cloneDelegationTask(t)
		s.order = append(s.order, t.TaskID)
		if t.IdempotencyKey != "" {
			s.byIdem[delegationIdemKey(t.ParentSession, t.IdempotencyKey)] = t.TaskID
		}
	}
	return s
}

func delegationIdemKey(parentSession, key string) string {
	return parentSession + "\x00" + strings.TrimSpace(key)
}

func validDelegationTaskID(taskID string) bool {
	return fsutil.IsSafePathSegment(taskID)
}

// cloneDelegationTask 复制任务快照（BlockedMsg 在写入入口深拷贝后视为不可变，读路径不再重复分配）。
func cloneDelegationTask(t DelegationTask) DelegationTask {
	t.Rounds = slices.Clone(t.Rounds)
	return t
}

func (s *DelegationStore) marshalLocked() ([]byte, error) {
	disk := delegationStoreFile{Tasks: make([]DelegationTask, 0, len(s.order))}
	for _, id := range s.order {
		if t, ok := s.tasks[id]; ok {
			disk.Tasks = append(disk.Tasks, t)
		}
	}
	return json.Marshal(disk)
}

func (s *DelegationStore) writeRawLocked(raw []byte) error {
	if s.path == "" {
		return nil
	}
	return atomicfile.Write(s.path, raw, 0o600)
}

// Create 先落盘保存任务号与去重键再启动子会话；若 (ParentSession, IdempotencyKey) 已存在则返回原任务且 deduplicated=true；
// 写盘失败时回滚内存状态，不留幽灵去重记录。
func (s *DelegationStore) Create(t DelegationTask) (DelegationTask, bool, error) {
	if s == nil {
		return t, false, nil
	}
	if !validDelegationTaskID(t.TaskID) {
		return DelegationTask{}, false, fmt.Errorf("invalid delegation task_id %q", t.TaskID)
	}
	now := time.Now().UnixMilli()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	t.UpdatedAt = now

	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.Lock()
	if t.IdempotencyKey != "" {
		ik := delegationIdemKey(t.ParentSession, t.IdempotencyKey)
		if existingID, ok := s.byIdem[ik]; ok {
			if existing, ok := s.tasks[existingID]; ok {
				s.mu.Unlock()
				return cloneDelegationTask(existing), true, nil
			}
		}
	}
	prevOrder := slices.Clone(s.order)
	prevTasks := maps.Clone(s.tasks)
	prevIdem := maps.Clone(s.byIdem)

	if _, exists := s.tasks[t.TaskID]; !exists {
		s.order = append(s.order, t.TaskID)
	}
	stored := cloneDelegationTask(t)
	stored.BlockedMsg = stored.BlockedMsg.Clone()
	for i := range stored.Rounds {
		stored.Rounds[i].BlockedMsg = stored.Rounds[i].BlockedMsg.Clone()
	}
	s.tasks[t.TaskID] = stored
	if t.IdempotencyKey != "" {
		s.byIdem[delegationIdemKey(t.ParentSession, t.IdempotencyKey)] = t.TaskID
	}
	for len(s.order) > maxDelegationTasks {
		old := s.order[0]
		s.order = s.order[1:]
		if prev, ok := s.tasks[old]; ok {
			if prev.IdempotencyKey != "" {
				ik := delegationIdemKey(prev.ParentSession, prev.IdempotencyKey)
				if s.byIdem[ik] == old {
					delete(s.byIdem, ik)
				}
			}
			delete(s.tasks, old)
		}
	}
	raw, err := s.marshalLocked()
	s.mu.Unlock()

	if err == nil {
		err = s.writeRawLocked(raw)
	}
	if err != nil {
		s.mu.Lock()
		s.order = prevOrder
		s.tasks = prevTasks
		s.byIdem = prevIdem
		s.mu.Unlock()
		return cloneDelegationTask(t), false, err
	}
	return cloneDelegationTask(t), false, nil
}

// Get 按任务号读取任务快照。
func (s *DelegationStore) Get(taskID string) (DelegationTask, bool) {
	if s == nil || taskID == "" {
		return DelegationTask{}, false
	}
	s.mu.RLock()
	t, ok := s.tasks[taskID]
	s.mu.RUnlock()
	if !ok {
		return DelegationTask{}, false
	}
	return cloneDelegationTask(t), true
}

// ByParent 返回归属 parentSession 的全部委派任务（按创建顺序）。
func (s *DelegationStore) ByParent(parentSession string) []DelegationTask {
	if s == nil || parentSession == "" {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []DelegationTask
	for _, id := range s.order {
		if t, ok := s.tasks[id]; ok && t.ParentSession == parentSession {
			out = append(out, cloneDelegationTask(t))
		}
	}
	return out
}

// AllActive 返回仍在运行中或有待回传结果的委派任务（供热交班 Adopt 恢复租约与补投）。
func (s *DelegationStore) AllActive() []DelegationTask {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []DelegationTask
	for _, id := range s.order {
		t, ok := s.tasks[id]
		if !ok {
			continue
		}
		if t.IsActive() || t.DeliveryStatus == DelegationDeliveryPending {
			out = append(out, cloneDelegationTask(t))
		}
	}
	return out
}

// IsDelegatedSession 报告 sessionID 是否为台账中已知的委派子会话（供离线会话列表过滤）。
func (s *DelegationStore) IsDelegatedSession(sessionID string) bool {
	if s == nil || sessionID == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, t := range s.tasks {
		if t.ChildSession == sessionID {
			return true
		}
	}
	return false
}

// Update 在持锁下原地修改任务并原子写盘；若 fn 返回错误或未修改任何字段则跳过落盘，写盘失败回滚内存。
// 注意：BlockedMsg 视为不可变值，fn 更新时须整体替换指针（如经 Clone），不得就地改写 Args map。
func (s *DelegationStore) Update(taskID string, fn func(*DelegationTask) error) (DelegationTask, error) {
	if s == nil || taskID == "" {
		return DelegationTask{}, fmt.Errorf("delegated task %s not found", taskID)
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.Lock()
	cur, ok := s.tasks[taskID]
	if !ok {
		s.mu.Unlock()
		return DelegationTask{}, fmt.Errorf("delegated task %s not found", taskID)
	}
	next := cloneDelegationTask(cur)
	if err := fn(&next); err != nil {
		s.mu.Unlock()
		return DelegationTask{}, err
	}
	nextCheck := next
	nextCheck.blockedSeq = cur.blockedSeq
	if reflect.DeepEqual(cur, nextCheck) {
		s.tasks[taskID] = next
		s.mu.Unlock()
		return cloneDelegationTask(next), nil
	}
	next.UpdatedAt = time.Now().UnixMilli()
	s.tasks[taskID] = next
	ret := cloneDelegationTask(next)
	raw, err := s.marshalLocked()
	s.mu.Unlock()

	if err == nil {
		err = s.writeRawLocked(raw)
	}
	if err != nil {
		s.mu.Lock()
		s.tasks[taskID] = cur
		rolled := cloneDelegationTask(cur)
		s.mu.Unlock()
		return rolled, err
	}
	return ret, nil
}

// WriteRoundOutput 将单轮委派完整输出原子落盘，返回落盘路径引用；写盘失败显式上浮错误。
func (s *DelegationStore) WriteRoundOutput(taskID string, round int, content string) (string, error) {
	if s == nil {
		return "", nil
	}
	if !validDelegationTaskID(taskID) || round <= 0 {
		return "", fmt.Errorf("invalid delegation output target %q round %d", taskID, round)
	}
	fileName := fmt.Sprintf("%s-r%d.md", taskID, round)
	if s.outputDir == "" {
		ref := "memory://delegation-outputs/" + fileName
		s.mu.Lock()
		s.memOut[ref] = content
		s.mu.Unlock()
		return ref, nil
	}
	outPath := filepath.Join(s.outputDir, fileName)
	if err := atomicfile.Write(outPath, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("failed to persist delegation output: %w", err)
	}
	return outPath, nil
}

// ReadRoundOutput 按任务号与轮次读取全量落盘输出（严格校验轮次存在且路径落在 outputDir 内）。
func (s *DelegationStore) ReadRoundOutput(taskID string, round int) (string, error) {
	if !validDelegationTaskID(taskID) {
		return "", fmt.Errorf("invalid delegated task %q", taskID)
	}
	t, ok := s.Get(taskID)
	if !ok {
		return "", fmt.Errorf("delegated task %s not found", taskID)
	}
	var (
		matched bool
		outPath string
		summary string
	)
	for _, r := range t.Rounds {
		if r.Round == round {
			matched = true
			outPath = r.OutputPath
			summary = r.Summary
			break
		}
	}
	if !matched {
		return "", fmt.Errorf("delegated task %s round %d not found", taskID, round)
	}
	if outPath == "" {
		return summary, nil
	}
	if strings.HasPrefix(outPath, "memory://") {
		s.mu.RLock()
		v := s.memOut[outPath]
		s.mu.RUnlock()
		return v, nil
	}
	if s.outputDir == "" {
		return "", fmt.Errorf("delegation output dir unavailable")
	}
	cleanDir := filepath.Clean(s.outputDir) + string(filepath.Separator)
	cleanPath := filepath.Clean(outPath)
	if !strings.HasPrefix(cleanPath, cleanDir) {
		return "", fmt.Errorf("delegation output path outside store dir")
	}
	raw, err := os.ReadFile(cleanPath)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
