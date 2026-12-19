package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/prompt"
)

type proxyApprovalEntry struct {
	taskID        string
	round         int
	generation    int
	parentSession string
	childConv     *Conversation
	origReqID     string
	prompt        *prompt.Prompt
}

func makeProxyReqID(taskID string, round int, origReqID string) string {
	return fmt.Sprintf("del:%s:r%d:%s", taskID, round, origReqID)
}

func deepClonePrompt(src *prompt.Prompt) *prompt.Prompt {
	if src == nil {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		cp := *src
		return &cp
	}
	var cp prompt.Prompt
	if err := json.Unmarshal(raw, &cp); err != nil {
		fallback := *src
		return &fallback
	}
	return &cp
}

func clonePromptForProxy(src *prompt.Prompt, proxyReqID, taskID, harness, session, title string, round int) *prompt.Prompt {
	cp := deepClonePrompt(src)
	if cp == nil {
		return nil
	}
	cp.RequestID = proxyReqID
	cp.DelegatedTaskID = taskID
	cp.DelegatedHarness = harness
	cp.DelegatedSession = session
	cp.DelegatedRound = round
	cp.DelegatedTitle = title
	// 只读委派子会话绝不暴露「总是允许」提权建议
	cp.Suggestions = nil
	cp.SuggestionLines = nil
	cp.SuggestionMsgs = nil
	if cp.AgentLabel == "" {
		cp.AgentLabel = cmp.Or(title, harness)
	}
	return cp
}

// syncChildPromptsToParent 将委派子会话当前的待审批请求投影进独立代理审批路由表，并同步推送至父会话全部持有者。
// 严格与父会话自身的 c.prompts / waiting 态 / dismissPrompts / interruptRequested 隔离。
func (m *Manager) syncChildPromptsToParent(child *Conversation, taskID string, round, generation int, parentSession string, childPrompts []*prompt.Prompt) {
	if m == nil || taskID == "" || parentSession == "" {
		return
	}
	t, ok := m.delegationsStore().Get(taskID)
	if !ok || t.CurrentRound != round || t.Generation != generation || !t.IsActive() {
		return
	}
	childTitle := cmp.Or(t.Title, t.ChildHarness)
	childHarness := t.ChildHarness
	childSession := t.ChildSession

	m.proxyMu.Lock()
	if m.proxyByReqID == nil {
		m.proxyByReqID = map[string]*proxyApprovalEntry{}
	}
	wantIDs := make(map[string]bool, len(childPrompts))
	for _, p := range childPrompts {
		if p == nil || p.Kind == prompt.KindPeerHold {
			continue
		}
		pid := makeProxyReqID(taskID, round, p.RequestID)
		wantIDs[pid] = true
		m.proxyByReqID[pid] = &proxyApprovalEntry{
			taskID:        taskID,
			round:         round,
			generation:    generation,
			parentSession: parentSession,
			childConv:     child,
			origReqID:     p.RequestID,
			prompt:        clonePromptForProxy(p, pid, taskID, childHarness, childSession, childTitle, round),
		}
	}
	for id, e := range m.proxyByReqID {
		if e.taskID == taskID && !wantIDs[id] {
			delete(m.proxyByReqID, id)
		}
	}
	hasWaiting := len(wantIDs) > 0
	m.proxyMu.Unlock()

	// 更新任务等待审批状态（不覆盖已终结状态，未变更时跳过写盘）
	_, _ = m.delegationsStore().Update(taskID, func(t *DelegationTask) error {
		if t.CurrentRound != round || t.Generation != generation || !t.IsActive() {
			return nil
		}
		nextStatus := t.ExecStatus
		if hasWaiting {
			nextStatus = DelegationExecWaitingApproval
		} else if t.ExecStatus == DelegationExecWaitingApproval {
			nextStatus = DelegationExecRunning
		}
		if nextStatus == t.ExecStatus {
			return nil
		}
		t.ExecStatus = nextStatus
		updateTaskRound(t, round, generation, func(r *DelegationRound) { r.ExecStatus = nextStatus })
		return nil
	})
	m.refreshParentDelegatedPrompts(parentSession)
	m.refreshParentAgentTree(parentSession)
}

// withdrawProxyPrompts 在轮次取消、结束或子进程异常退出时撤回该任务/轮次的全部代理审批，双端立即收卡。
func (m *Manager) withdrawProxyPrompts(taskID string, round int) {
	if m == nil || taskID == "" {
		return
	}
	affectedParents := map[string]bool{}
	m.proxyMu.Lock()
	for id, e := range m.proxyByReqID {
		if e.taskID == taskID && (round <= 0 || e.round == round) {
			affectedParents[e.parentSession] = true
			delete(m.proxyByReqID, id)
		}
	}
	m.proxyMu.Unlock()
	for parentSession := range affectedParents {
		m.refreshParentDelegatedPrompts(parentSession)
	}
}

func (m *Manager) delegatedPromptsForParent(parentSession string) []*prompt.Prompt {
	if m == nil || parentSession == "" {
		return nil
	}
	m.proxyMu.Lock()
	defer m.proxyMu.Unlock()
	var out []*prompt.Prompt
	for _, e := range m.proxyByReqID {
		if e.parentSession == parentSession && e.prompt != nil {
			out = append(out, deepClonePrompt(e.prompt))
		}
	}
	slices.SortFunc(out, func(a, b *prompt.Prompt) int {
		return strings.Compare(a.RequestID, b.RequestID)
	})
	return out
}

func (m *Manager) refreshParentDelegatedPrompts(parentSession string) {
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
		parent.delegatedPrompts = m.delegatedPromptsForParent(parentSession)
		parent.changedUrgent()
		parent.flush()
	})
}

// lookupAuthorizedProxyEntry 在不持有 m.proxyMu 的情况下 fail-closed 核对父会话归属，避免锁内同步调 Conversation.Call。
func (m *Manager) lookupAuthorizedProxyEntry(parentConv *Conversation, requestID string, remove bool) (*proxyApprovalEntry, error) {
	if parentConv == nil {
		return nil, errNoPrompt
	}
	m.proxyMu.Lock()
	entry, ok := m.proxyByReqID[requestID]
	m.proxyMu.Unlock()
	if !ok || entry.parentSession == "" {
		return nil, errNoPrompt
	}
	v, cerr := parentConv.Call(func() (any, error) { return parentConv.session, nil })
	if cerr != nil {
		return nil, errNoPrompt
	}
	parentSid, _ := v.(string)
	if parentSid == "" || parentSid != entry.parentSession {
		return nil, errNoPrompt
	}
	if !remove {
		return entry, nil
	}
	m.proxyMu.Lock()
	cur, ok := m.proxyByReqID[requestID]
	if !ok || cur != entry {
		m.proxyMu.Unlock()
		return nil, errNoPrompt
	}
	delete(m.proxyByReqID, requestID)
	m.proxyMu.Unlock()
	return entry, nil
}

func (m *Manager) deleteProxyEntry(requestID string, entry *proxyApprovalEntry) {
	m.proxyMu.Lock()
	if cur, ok := m.proxyByReqID[requestID]; ok && cur == entry {
		delete(m.proxyByReqID, requestID)
	}
	m.proxyMu.Unlock()
}

func (m *Manager) isProxyEntryActive(entry *proxyApprovalEntry) bool {
	task, exists := m.delegationsStore().Get(entry.taskID)
	return exists && task.CurrentRound == entry.round && task.Generation == entry.generation && task.IsActive()
}

func (m *Manager) recordProxyBlockedReason(entry *proxyApprovalEntry, reason string) {
	_, _ = m.delegationsStore().Update(entry.taskID, func(t *DelegationTask) error {
		t.BlockedReason = reason
		updateTaskRound(t, entry.round, entry.generation, func(r *DelegationRound) {
			r.BlockedReason = reason
		})
		return nil
	})
}

// tryAnswerProxyPrompt 检查 requestID 是否属于独立代理审批路由表；若是则按 (子会话, 轮次, origReqID) 回传子进程并双端撤卡。
func (m *Manager) tryAnswerProxyPrompt(parentConv *Conversation, requestID string, reply prompt.Reply) (handled bool, err error) {
	if m == nil || !strings.HasPrefix(requestID, "del:") {
		return false, nil
	}
	if reply.Kind == prompt.ReplyAllowAlways || reply.Kind == prompt.ReplyApprovePlan {
		return true, errors.New("delegated read-only child cannot accept allow_always or plan mode elevation")
	}
	entry, err := m.lookupAuthorizedProxyEntry(parentConv, requestID, false)
	if err != nil {
		return true, err
	}
	if !m.isProxyEntryActive(entry) {
		m.deleteProxyEntry(requestID, entry)
		m.refreshParentDelegatedPrompts(entry.parentSession)
		return true, errNoPrompt
	}
	if entry.childConv == nil {
		m.deleteProxyEntry(requestID, entry)
		m.refreshParentDelegatedPrompts(entry.parentSession)
		return true, errClosed
	}
	_, callErr := entry.childConv.Call(func() (any, error) {
		return nil, entry.childConv.answer(entry.origReqID, reply)
	})
	if callErr != nil {
		if errors.Is(callErr, errNoPrompt) || errors.Is(callErr, errClosed) {
			m.deleteProxyEntry(requestID, entry)
			m.refreshParentDelegatedPrompts(entry.parentSession)
		}
		m.refreshParentAgentTree(entry.parentSession)
		return true, callErr
	}
	// 子会话受理成功后从父会话全部持有者（Android 与 Windows）撤卡
	m.deleteProxyEntry(requestID, entry)
	m.refreshParentDelegatedPrompts(entry.parentSession)
	if reply.Kind == prompt.ReplyDeny {
		toolName := cmp.Or(entry.prompt.ToolName, "tool")
		reason := fmt.Sprintf("user denied delegated child tool request (%s)", toolName)
		if msg := strings.TrimSpace(reply.Feedback); msg != "" {
			reason += ": " + msg
		}
		m.recordProxyBlockedReason(entry, reason)
	}
	m.refreshParentAgentTree(entry.parentSession)
	return true, nil
}

// tryElicitProxyPrompt 处理跨工具委派子会话的 MCP 表单代理应答。
func (m *Manager) tryElicitProxyPrompt(parentConv *Conversation, client int, requestID string, action prompt.ElicitAction, values map[string][]string) (handled bool, problems map[string]string, err error) {
	if m == nil || !strings.HasPrefix(requestID, "del:") {
		return false, nil, nil
	}
	entry, err := m.lookupAuthorizedProxyEntry(parentConv, requestID, false)
	if err != nil {
		return true, nil, err
	}
	if !m.isProxyEntryActive(entry) {
		m.deleteProxyEntry(requestID, entry)
		m.refreshParentDelegatedPrompts(entry.parentSession)
		return true, nil, errNoPrompt
	}
	if entry.childConv == nil {
		m.deleteProxyEntry(requestID, entry)
		m.refreshParentDelegatedPrompts(entry.parentSession)
		return true, nil, errClosed
	}

	type elicitRes struct {
		problems map[string]string
		err      error
	}
	v, callErr := entry.childConv.Call(func() (any, error) {
		p, e := entry.childConv.elicit(client, entry.origReqID, action, values)
		return elicitRes{problems: p, err: e}, nil
	})
	if callErr != nil {
		if errors.Is(callErr, errClosed) {
			m.deleteProxyEntry(requestID, entry)
			m.refreshParentDelegatedPrompts(entry.parentSession)
		}
		return true, nil, callErr
	}
	res := v.(elicitRes)
	if len(res.problems) > 0 || res.err != nil {
		if errors.Is(res.err, errNoPrompt) {
			m.deleteProxyEntry(requestID, entry)
			m.refreshParentDelegatedPrompts(entry.parentSession)
		}
		return true, res.problems, res.err
	}

	m.deleteProxyEntry(requestID, entry)
	m.refreshParentDelegatedPrompts(entry.parentSession)

	if action == prompt.ElicitDecline || action == prompt.ElicitCancel {
		srv := cmp.Or(entry.prompt.Server, "MCP")
		m.recordProxyBlockedReason(entry, fmt.Sprintf("user declined delegated child elicitation (%s)", srv))
	}
	m.refreshParentAgentTree(entry.parentSession)
	return true, nil, nil
}
