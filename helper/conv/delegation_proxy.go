package conv

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

type delegatedDenialState struct {
	seq       uint64 // 本轮拒绝审批与后续步骤推进的单调序号（防异步写盘倒挂）
	active    bool   // 最近一次审批拒绝后尚未观测到后续步骤推进
	reqID     string // 最近一次被拒绝代理审批的原始 request_id
	toolUseID string // 最近一次被拒绝工具调用的 tool_use_id（如有）
	replyID   string // 拒绝发生时最近的 assistant message.id
}

type proxyApprovalEntry struct {
	taskID          string
	round           int
	generation      int
	parentSession   string
	childConv       *Conversation
	origReqID       string
	prompt          *prompt.Prompt
	allowAlwaysIDs  map[string]bool
	allowAlwaysOpts []bridgeproto.PermissionOption
}

func makeProxyReqID(taskID string, round int, origReqID string) string {
	return fmt.Sprintf("del:%s:r%d:%s", taskID, round, origReqID)
}

func collectAllowAlwaysOptions(opts []bridgeproto.PermissionOption) (map[string]bool, []bridgeproto.PermissionOption) {
	var (
		ids    map[string]bool
		copied []bridgeproto.PermissionOption
	)
	for _, o := range opts {
		if o.Kind != bridgeproto.PermissionAllowAlways {
			continue
		}
		copied = append(copied, o)
		if id := strings.TrimSpace(o.OptionID); id != "" {
			if ids == nil {
				ids = map[string]bool{}
			}
			ids[id] = true
		}
	}
	return ids, copied
}

func (e *proxyApprovalEntry) pickSafeAllowOnceID() string {
	if e == nil || e.prompt == nil {
		return ""
	}
	for _, o := range e.prompt.Options {
		if o.Kind != bridgeproto.PermissionAllowOnce {
			continue
		}
		id := strings.TrimSpace(o.OptionID)
		if id == "" || e.allowAlwaysIDs[id] {
			continue
		}
		if kind, ok := e.prompt.OptionKindByID(id); ok && kind == bridgeproto.PermissionAllowOnce {
			return id
		}
	}
	return ""
}

func optionMatchesAnswer(o bridgeproto.PermissionOption, ans string) bool {
	if id := strings.TrimSpace(o.OptionID); id != "" && strings.EqualFold(id, ans) {
		return true
	}
	name := strings.TrimSpace(o.Name)
	return name != "" && strings.EqualFold(name, ans)
}

func (e *proxyApprovalEntry) matchesAllowAlwaysAnswer(answers map[string]string) bool {
	if e == nil || len(e.allowAlwaysOpts) == 0 {
		return false
	}
	for _, v := range answers {
		ans := strings.TrimSpace(v)
		if ans == "" {
			continue
		}
		for _, o := range e.allowAlwaysOpts {
			if optionMatchesAnswer(o, ans) {
				return true
			}
		}
	}
	return false
}

type answerOptionMatch struct {
	kind     bridgeproto.PermissionOptionKind
	matched  bool
	conflict bool
	emptyID  bool
}

func (e *proxyApprovalEntry) matchAnswerOption(answers map[string]string) answerOptionMatch {
	if e == nil || e.prompt == nil || len(e.prompt.Options) == 0 || len(answers) != 1 {
		return answerOptionMatch{}
	}
	var ans string
	for _, v := range answers {
		ans = strings.TrimSpace(v)
	}
	if ans == "" {
		return answerOptionMatch{}
	}
	var res answerOptionMatch
	for _, o := range e.prompt.Options {
		if !optionMatchesAnswer(o, ans) {
			continue
		}
		id := strings.TrimSpace(o.OptionID)
		if id == "" {
			res.emptyID = true
			continue
		}
		kind, ok := e.prompt.OptionKindByID(id)
		if !ok || e.allowAlwaysIDs[id] || kind == bridgeproto.PermissionAllowAlways {
			res.conflict = true
			continue
		}
		if res.matched && res.kind != kind {
			res.conflict = true
			continue
		}
		res.matched = true
		res.kind = kind
	}
	if res.emptyID && res.matched {
		// 同一答案同时命中空 OptionID 选项与有效选项时按冲突处理，避免意图歧义。
		res.conflict = true
	}
	return res
}

func clonePromptForProxy(src *prompt.Prompt, proxyReqID, taskID, harness, session, title string, round int) *prompt.Prompt {
	return clonePromptForTaskProxy(src, proxyReqID, DelegationTask{
		TaskID:       taskID,
		ChildHarness: harness,
		ChildSession: session,
		Title:        title,
	}, round)
}

func clonePromptForTaskProxy(src *prompt.Prompt, proxyReqID string, task DelegationTask, round int) *prompt.Prompt {
	cp := src.Clone()
	if cp == nil {
		return nil
	}
	title := cmp.Or(task.Title, task.ChildHarness)
	cp.RequestID = proxyReqID
	cp.DelegatedTaskID = task.TaskID
	cp.DelegatedHarness = task.ChildHarness
	cp.DelegatedSession = task.ChildSession
	cp.DelegatedRound = round
	cp.DelegatedTitle = title
	cp.DelegatedAccessMode = task.effectiveAccessMode()
	cp.DelegatedWorktreePath = task.WorktreePath
	cp.DelegatedWorktreeBranch = task.WorktreeBranch
	// 委派子会话（只读或可写 worktree）绝不暴露「总是允许」或计划模式提权建议
	cp.IsPlan = false
	cp.Suggestions = nil
	cp.SuggestionLines = nil
	cp.SuggestionMsgs = nil
	if len(cp.Options) > 0 {
		filtered := make([]bridgeproto.PermissionOption, 0, len(cp.Options))
		for _, o := range cp.Options {
			if o.Kind == bridgeproto.PermissionAllowAlways {
				continue
			}
			filtered = append(filtered, o)
		}
		if len(filtered) == 0 {
			cp.Options = nil
		} else {
			cp.Options = filtered
		}
	}
	if cp.AgentLabel == "" {
		cp.AgentLabel = title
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
	if !ok || !t.MatchesRound(round, generation) || !t.IsActive() {
		return
	}
	prepared := make(map[string]*proxyApprovalEntry, len(childPrompts))
	for _, p := range childPrompts {
		if p == nil || p.Kind == prompt.KindPeerHold {
			continue
		}
		pid := makeProxyReqID(taskID, round, p.RequestID)
		alwaysIDs, alwaysOpts := collectAllowAlwaysOptions(p.Options)
		prepared[pid] = &proxyApprovalEntry{
			taskID:          taskID,
			round:           round,
			generation:      generation,
			parentSession:   parentSession,
			childConv:       child,
			origReqID:       p.RequestID,
			prompt:          clonePromptForTaskProxy(p, pid, t, round),
			allowAlwaysIDs:  alwaysIDs,
			allowAlwaysOpts: alwaysOpts,
		}
	}

	m.delegMu.Lock()
	ad := m.activeDelegations[taskID]
	if ad == nil || ad.settled || ad.round != round || ad.generation != generation {
		m.delegMu.Unlock()
		return
	}
	clearedDenialSeq := ad.clearedDenialSeq
	m.proxyMu.Lock()
	if m.proxyByReqID == nil {
		m.proxyByReqID = map[string]*proxyApprovalEntry{}
	}
	for pid, entry := range prepared {
		m.proxyByReqID[pid] = entry
	}
	for id, e := range m.proxyByReqID {
		if e.taskID == taskID && (e.round < round || (e.round == round && e.generation <= generation)) && prepared[id] == nil {
			delete(m.proxyByReqID, id)
		}
	}
	hasWaiting := len(prepared) > 0
	m.proxyMu.Unlock()
	m.delegMu.Unlock()

	// 更新任务等待审批状态并顺带合并已推进的拒绝清理（不覆盖已终结状态，未变更时跳过写盘）
	_, _ = m.delegationsStore().Update(taskID, func(t *DelegationTask) error {
		if !t.MatchesRound(round, generation) || !t.IsActive() {
			return nil
		}
		t.clearBlocked(round, generation, clearedDenialSeq)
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
	var matched []*prompt.Prompt
	for _, e := range m.proxyByReqID {
		if e.parentSession == parentSession && e.prompt != nil {
			matched = append(matched, e.prompt)
		}
	}
	m.proxyMu.Unlock()
	if len(matched) == 0 {
		return nil
	}
	out := make([]*prompt.Prompt, len(matched))
	for i, p := range matched {
		out[i] = p.Clone()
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
		if len(parent.delegatedPrompts) > 0 {
			parent.clearNextSuggestion()
		}
		parent.changedUrgent()
		parent.flush()
	})
}

// lookupAuthorizedProxyEntry 在不持有 m.proxyMu 的情况下 fail-closed 核对父会话归属，避免锁内同步调 Conversation.Call。
func (m *Manager) lookupAuthorizedProxyEntry(parentConv *Conversation, requestID string) (*proxyApprovalEntry, error) {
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
	return entry, nil
}

func (m *Manager) resolveActiveProxyEntry(parentConv *Conversation, requestID string) (*proxyApprovalEntry, error) {
	entry, err := m.lookupAuthorizedProxyEntry(parentConv, requestID)
	if err != nil {
		return nil, err
	}
	if !m.isProxyEntryActive(entry) {
		m.deleteProxyEntry(requestID, entry)
		m.refreshParentDelegatedPrompts(entry.parentSession)
		return nil, errNoPrompt
	}
	if entry.childConv == nil {
		m.deleteProxyEntry(requestID, entry)
		m.refreshParentDelegatedPrompts(entry.parentSession)
		return nil, errClosed
	}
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
	return exists && task.MatchesRound(entry.round, entry.generation) && task.IsActive()
}

func isQuotaFailureText(text string) bool {
	f := sessionproto.ClassifyAgentFailure(text)
	return f != nil && f.Kind == "quota"
}

// delegatedTaskFailure 归类委派任务终态失败详情：真实终态错误命中额度/限流时优先上报 quota，
// 避免同轮较早的审批拒绝原因（含旧盘记录）掩盖额度错误；其余情况优先展示尚未被后续步骤覆盖的本地化受阻原因。
func delegatedTaskFailure(t DelegationTask) *sessionproto.AgentFailure {
	errFailure := sessionproto.ClassifyAgentFailure(t.Error)
	if errFailure != nil && errFailure.Kind == "quota" {
		return errFailure
	}
	if (t.BlockedMsg == nil || t.BlockedMsg.Key == "") && t.BlockedReason == "" {
		return errFailure
	}
	return sessionproto.ClassifyAgentFailureMsg(t.BlockedMsg, cmp.Or(t.BlockedReason, t.Error))
}

func (c *Conversation) markDelegatedDenial(reqID, toolUseID string) uint64 {
	if c.delegatedTaskID == "" {
		return 0
	}
	c.delegatedDenial.seq++
	c.delegatedDenial.active = true
	c.delegatedDenial.reqID = reqID
	c.delegatedDenial.toolUseID = toolUseID
	c.delegatedDenial.replyID = c.delegatedMainReplyID
	return c.delegatedDenial.seq
}

func (c *Conversation) noteDelegatedProgress() {
	c.recordDelegatedProgress(true)
}

func (c *Conversation) recordDelegatedProgress(asyncClear bool) {
	if c.delegatedTaskID == "" || !c.delegatedDenial.active {
		return
	}
	c.delegatedDenial.active = false
	c.delegatedDenial.reqID = ""
	c.delegatedDenial.toolUseID = ""
	c.delegatedDenial.replyID = ""
	c.delegatedDenial.seq++
	clearSeq := c.delegatedDenial.seq
	if c.mgr == nil {
		return
	}
	round, gen := c.currentDelegatedRound()
	c.mgr.markDelegatedDenialCleared(c.delegatedTaskID, c.delegatedParentSession, round, gen, clearSeq, asyncClear)
}

func (c *Conversation) observeDelegatedPromptProgress(p *prompt.Prompt) {
	if c.delegatedTaskID == "" || !c.delegatedDenial.active || p == nil || p.Kind == prompt.KindPeerHold {
		return
	}
	if p.RequestID != c.delegatedDenial.reqID {
		// enqueuePrompt 随后立即调用 syncDelegatedPrompts，合并在同一次落盘内清理旧拒绝原因
		c.recordDelegatedProgress(false)
	}
}

func (m *Manager) markDelegatedDenialCleared(taskID, parentSession string, round, generation int, clearSeq uint64, asyncClear bool) {
	if m == nil || taskID == "" || clearSeq == 0 {
		return
	}
	recorded := false
	m.delegMu.Lock()
	if ad := m.activeDelegations[taskID]; ad != nil && ad.round == round && ad.generation == generation {
		ad.clearedDenialSeq = max(ad.clearedDenialSeq, clearSeq)
		recorded = true
	}
	m.delegMu.Unlock()
	if !asyncClear && recorded {
		return
	}
	m.runBg(func() {
		m.clearProxyBlockedReason(taskID, parentSession, round, generation, clearSeq)
	})
}

func (m *Manager) clearProxyBlockedReason(taskID, parentSession string, round, generation int, clearSeq uint64) {
	changed := false
	_, err := m.delegationsStore().Update(taskID, func(t *DelegationTask) error {
		if !t.MatchesRound(round, generation) || (!t.IsActive() && t.ExecStatus != DelegationExecFailed) {
			return nil
		}
		changed = t.clearBlocked(round, generation, clearSeq)
		return nil
	})
	if err == nil && changed {
		m.refreshParentAgentTree(parentSession)
	}
}

func (m *Manager) recordProxyBlockedReasonAt(entry *proxyApprovalEntry, seq uint64, modelReason string, uiMsg locales.Msg) {
	if seq > 0 {
		m.delegMu.Lock()
		ad := m.activeDelegations[entry.taskID]
		superseded := ad != nil && ad.round == entry.round && ad.generation == entry.generation && ad.clearedDenialSeq >= seq
		m.delegMu.Unlock()
		if superseded {
			return
		}
	}
	_, _ = m.delegationsStore().Update(entry.taskID, func(t *DelegationTask) error {
		if !t.MatchesRound(entry.round, entry.generation) {
			return nil
		}
		if !t.IsActive() && t.ExecStatus != DelegationExecFailed {
			return nil
		}
		if t.ExecStatus == DelegationExecFailed && isQuotaFailureText(t.Error) {
			return nil
		}
		if seq > 0 && t.blockedSeq > seq {
			return nil
		}
		if seq > 0 {
			t.blockedSeq = seq
		}
		t.BlockedReason = modelReason
		t.BlockedMsg = uiMsg.Clone()
		updateTaskRound(t, entry.round, entry.generation, func(r *DelegationRound) {
			r.BlockedReason = modelReason
			r.BlockedMsg = uiMsg.Clone()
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
		return true, locales.Err("errDelegatedElevationDenied")
	}
	entry, err := m.resolveActiveProxyEntry(parentConv, requestID)
	if err != nil {
		return true, err
	}
	isReject := reply.Kind == prompt.ReplyDeny || reply.Kind == prompt.ReplyClarify
	optID := strings.TrimSpace(reply.OptionID)
	if optID != "" {
		// 对所有 ReplyKind 统一校验 option_id：先拦截 allow_always，再要求命中已剔除 allow_always 且无 Kind 冲突的白名单。
		if entry.allowAlwaysIDs[optID] {
			return true, locales.Err("errDelegatedElevationDenied")
		}
		kind, ok := entry.prompt.OptionKindByID(optID)
		if !ok {
			return true, fmt.Errorf("delegated permission option_id %q is not allowed", optID)
		}
		if kind == bridgeproto.PermissionAllowAlways {
			return true, locales.Err("errDelegatedElevationDenied")
		}
		if bridgeproto.IsRejectOptionKind(kind) {
			if reply.Kind == prompt.ReplyAllow {
				return true, fmt.Errorf("delegated allow reply cannot select reject option_id %q", optID)
			}
			isReject = true
		}
	}
	if len(entry.allowAlwaysOpts) > 0 {
		switch reply.Kind {
		case prompt.ReplyAllow:
			if optID == "" {
				allowOnceID := entry.pickSafeAllowOnceID()
				if allowOnceID == "" {
					return true, locales.Err("errDelegatedElevationDenied")
				}
				reply.OptionID = allowOnceID
			}
		case prompt.ReplyAnswer:
			// RespondBus(ReplyAnswer) 不透传 OptionID，始终需拦截命中 allow_always 或会默认回退到 allow_always 的答案。
			if entry.matchesAllowAlwaysAnswer(reply.Answers) {
				return true, locales.Err("errDelegatedElevationDenied")
			}
		}
	}
	if reply.Kind == prompt.ReplyAnswer {
		match := entry.matchAnswerOption(reply.Answers)
		if match.conflict || match.emptyID {
			if len(entry.allowAlwaysOpts) > 0 {
				return true, locales.Err("errDelegatedElevationDenied")
			}
			return true, fmt.Errorf("delegated answer does not match a unique allowed permission option")
		}
		if match.matched {
			if bridgeproto.IsRejectOptionKind(match.kind) {
				isReject = true
			}
		} else if len(entry.allowAlwaysOpts) > 0 && entry.pickSafeAllowOnceID() == "" {
			return true, locales.Err("errDelegatedElevationDenied")
		}
	}
	var denialSeq uint64
	_, callErr := entry.childConv.Call(func() (any, error) {
		curRound, curGen := entry.childConv.currentDelegatedRound()
		if entry.childConv.delegatedTaskID != entry.taskID || curRound != entry.round || curGen != entry.generation {
			return nil, errNoPrompt
		}
		if err := entry.childConv.answer(entry.origReqID, reply); err != nil {
			return nil, err
		}
		if isReject {
			if !entry.prompt.AsyncQuestion {
				denialSeq = entry.childConv.markDelegatedDenial(entry.origReqID, entry.prompt.ToolUseID)
			}
		} else {
			entry.childConv.noteDelegatedProgress()
		}
		return nil, nil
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
	if isReject && !entry.prompt.AsyncQuestion && denialSeq > 0 {
		toolName := cmp.Or(entry.prompt.ToolName, "tool")
		reason := fmt.Sprintf("user denied delegated child tool request (%s)", toolName)
		uiMsg := locales.M("delegatedToolDenied", "tool", toolName)
		if msg := strings.TrimSpace(reply.Feedback); msg != "" {
			reason += ": " + msg
			uiMsg = locales.M("delegatedToolDeniedWithFeedback", "tool", toolName, "feedback", msg)
		}
		m.recordProxyBlockedReasonAt(entry, denialSeq, reason, uiMsg)
	}
	m.refreshParentAgentTree(entry.parentSession)
	return true, nil
}

// tryElicitProxyPrompt 处理跨工具委派子会话的 MCP 表单代理应答。
func (m *Manager) tryElicitProxyPrompt(parentConv *Conversation, client int, requestID string, action prompt.ElicitAction, values map[string][]string) (handled bool, problems map[string]string, err error) {
	if m == nil || !strings.HasPrefix(requestID, "del:") {
		return false, nil, nil
	}
	entry, err := m.resolveActiveProxyEntry(parentConv, requestID)
	if err != nil {
		return true, nil, err
	}

	type elicitRes struct {
		problems  map[string]string
		err       error
		denialSeq uint64
	}
	v, callErr := entry.childConv.Call(func() (any, error) {
		curRound, curGen := entry.childConv.currentDelegatedRound()
		if entry.childConv.delegatedTaskID != entry.taskID || curRound != entry.round || curGen != entry.generation {
			return elicitRes{err: errNoPrompt}, nil
		}
		p, e := entry.childConv.elicit(client, entry.origReqID, action, values)
		var seq uint64
		if len(p) == 0 && e == nil {
			if action == prompt.ElicitDecline || action == prompt.ElicitCancel {
				seq = entry.childConv.markDelegatedDenial(entry.origReqID, "")
			} else {
				entry.childConv.noteDelegatedProgress()
			}
		}
		return elicitRes{problems: p, err: e, denialSeq: seq}, nil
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

	if (action == prompt.ElicitDecline || action == prompt.ElicitCancel) && res.denialSeq > 0 {
		srv := cmp.Or(entry.prompt.Server, "MCP")
		m.recordProxyBlockedReasonAt(
			entry,
			res.denialSeq,
			fmt.Sprintf("user declined delegated child elicitation (%s)", srv),
			locales.M("delegatedElicitationDeclined", "server", srv),
		)
	}
	m.refreshParentAgentTree(entry.parentSession)
	return true, nil, nil
}
