package peerhub

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func (h *Hub) delegateTask(sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if h.opts.Delegate == nil {
		return nil, errors.New("核心未启用跨工具委派")
	}
	var p struct {
		TargetHarness  string   `json:"target_harness"`
		Task           string   `json:"task"`
		Mode           string   `json:"mode"`
		BaseRef        string   `json:"base_ref"`
		Branch         string   `json:"branch"`
		Cwd            string   `json:"cwd"`
		Materials      []string `json:"materials"`
		Title          string   `json:"title"`
		Model          string   `json:"model"`
		Effort         string   `json:"effort"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		IdempotencyKey string   `json:"idempotency_key"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	mode := strings.TrimSpace(p.Mode)
	if mode == "" {
		mode = sessionproto.DelegatedAccessReadOnly
	}
	if mode != sessionproto.DelegatedAccessReadOnly && mode != sessionproto.DelegatedAccessWrite {
		return nil, fmt.Errorf("不支持的 mode %q（仅允许 read-only 或 write）", p.Mode)
	}
	baseRef := strings.TrimSpace(p.BaseRef)
	branch := strings.TrimSpace(p.Branch)
	if mode == sessionproto.DelegatedAccessReadOnly && (baseRef != "" || branch != "") {
		return nil, errors.New("read-only 模式下禁止传入 base_ref 或 branch")
	}
	task, dedup, err := h.opts.Delegate(conv.DelegationRequest{
		ParentSession:   sender.SessionID,
		ParentHarness:   sender.Harness,
		ParentTitle:     sender.Title,
		ParentCwd:       sender.Cwd,
		ParentDelegated: sender.Delegated,
		TargetHarness:   strings.TrimSpace(p.TargetHarness),
		Task:            p.Task,
		Mode:            mode,
		BaseRef:         baseRef,
		Branch:          branch,
		Cwd:             strings.TrimSpace(p.Cwd),
		Materials:       p.Materials,
		Title:           strings.TrimSpace(p.Title),
		Model:           strings.TrimSpace(p.Model),
		Effort:          strings.TrimSpace(p.Effort),
		TimeoutSeconds:  p.TimeoutSeconds,
		IdempotencyKey:  strings.TrimSpace(p.IdempotencyKey),
	})
	if err != nil {
		return nil, err
	}
	effMode := cmp.Or(task.AccessMode, mode)
	resp := map[string]any{
		"task_id":          task.TaskID,
		"child_session_id": task.ChildSession,
		"harness":          task.ChildHarness,
		"round":            task.CurrentRound,
		"status":           task.ExecStatus,
		"delivery_status":  task.DeliveryStatus,
		"deduplicated":     dedup,
		"mode":             effMode,
	}
	if effMode == sessionproto.DelegatedAccessWrite {
		resp["worktree_path"] = task.WorktreePath
		resp["worktree_branch"] = task.WorktreeBranch
		resp["worktree_base_commit"] = task.WorktreeBaseCommit
	}
	return resp, nil
}

func (h *Hub) getDelegationStatus(sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if h.opts.DelegationState == nil {
		return nil, errors.New("核心未启用跨工具委派状态查询")
	}
	var p struct {
		TaskID string `json:"task_id"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("参数格式错误: %w", err)
		}
	}
	return h.opts.DelegationState(sender.SessionID, strings.TrimSpace(p.TaskID))
}

func (h *Hub) followupDelegation(sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if h.opts.Followup == nil {
		return nil, errors.New("核心未启用跨工具委派追问")
	}
	var p struct {
		TaskID         string `json:"task_id"`
		Message        string `json:"message"`
		TimeoutSeconds int    `json:"timeout_seconds"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	task, dedup, err := h.opts.Followup(conv.DelegationFollowupRequest{
		ParentSession:  sender.SessionID,
		TaskID:         strings.TrimSpace(p.TaskID),
		Message:        p.Message,
		TimeoutSeconds: p.TimeoutSeconds,
		IdempotencyKey: strings.TrimSpace(p.IdempotencyKey),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"task_id":          task.TaskID,
		"child_session_id": task.ChildSession,
		"harness":          task.ChildHarness,
		"round":            task.CurrentRound,
		"status":           task.ExecStatus,
		"deduplicated":     dedup,
	}, nil
}

func (h *Hub) cancelDelegation(sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if h.opts.Cancel == nil {
		return nil, errors.New("核心未启用跨工具委派取消")
	}
	var p struct {
		TaskID string `json:"task_id"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	task, err := h.opts.Cancel(conv.DelegationCancelRequest{
		ParentSession: sender.SessionID,
		TaskID:        strings.TrimSpace(p.TaskID),
		Reason:        strings.TrimSpace(p.Reason),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"task_id": task.TaskID,
		"round":   task.CurrentRound,
		"status":  task.ExecStatus,
	}, nil
}

func (h *Hub) cleanupDelegation(sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if h.opts.Cleanup == nil {
		return nil, errors.New("核心未启用跨工具委派 worktree 清理")
	}
	var p struct {
		TaskID string `json:"task_id"`
		Force  bool   `json:"force"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	task, err := h.opts.Cleanup(conv.DelegationCleanupRequest{
		ParentSession:   sender.SessionID,
		ParentDelegated: sender.Delegated,
		TaskID:          strings.TrimSpace(p.TaskID),
		Force:           p.Force,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"task_id":         task.TaskID,
		"worktree_status": task.WorktreeStatus,
		"worktree_path":   task.WorktreePath,
		"worktree_branch": task.WorktreeBranch,
	}, nil
}
