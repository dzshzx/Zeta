package peerhub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
)

func (h *Hub) delegateTask(ctx context.Context, sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h.opts.Delegate == nil {
		return nil, errors.New("核心未启用跨工具委派")
	}
	var p struct {
		TargetHarness  string   `json:"target_harness"`
		Task           string   `json:"task"`
		Cwd            string   `json:"cwd"`
		Materials      []string `json:"materials"`
		Title          string   `json:"title"`
		Model          string   `json:"model"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		IdempotencyKey string   `json:"idempotency_key"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("参数格式错误: %w", err)
	}
	task, dedup, err := h.opts.Delegate(conv.DelegationRequest{
		ParentSession:   sender.SessionID,
		ParentHarness:   sender.Harness,
		ParentTitle:     sender.Title,
		ParentCwd:       sender.Cwd,
		ParentDelegated: sender.Delegated,
		TargetHarness:   strings.TrimSpace(p.TargetHarness),
		Task:            p.Task,
		Cwd:             strings.TrimSpace(p.Cwd),
		Materials:       p.Materials,
		Title:           strings.TrimSpace(p.Title),
		Model:           strings.TrimSpace(p.Model),
		TimeoutSeconds:  p.TimeoutSeconds,
		IdempotencyKey:  strings.TrimSpace(p.IdempotencyKey),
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
		"delivery_status":  task.DeliveryStatus,
		"deduplicated":     dedup,
	}, nil
}

func (h *Hub) getDelegationStatus(ctx context.Context, sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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

func (h *Hub) followupDelegation(ctx context.Context, sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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

func (h *Hub) cancelDelegation(ctx context.Context, sender conv.PeerConvSummary, raw json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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
