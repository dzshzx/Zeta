package bridgeproto

import (
	"encoding/json"
	"strings"
)

// 常见状态与生命周期常量。
const (
	LifecycleQueued    = "queued"
	LifecycleStarted   = "started"
	LifecycleCompleted = "completed"
	LifecycleCancelled = "cancelled"

	StatusIdle           = "idle"
	StatusRunning        = "running"
	StatusRequesting     = "requesting"
	StatusCompacting     = "compacting"
	StatusRequiresAction = "requires_action"

	CancelReasonNewMessage = "new_message"
)

// 原生 stop_reason 常量（保留原生字符串，同时支持任何未列举的未来取值）。
const (
	StopReasonEndTurn         = "end_turn"
	StopReasonMaxTokens       = "max_tokens"
	StopReasonMaxTurnRequests = "max_turn_requests"
	StopReasonRefusal         = "refusal"
	StopReasonCancelled       = "cancelled"
	StopReasonToolUse         = "tool_use"
	StopReasonStopSequence    = "stop_sequence"
)

// 轮次结局常量。
const (
	OutcomeCompleted = "completed"
	OutcomeCancelled = "cancelled"
	OutcomeFailed    = "failed"
	OutcomeMaxTokens = "max_tokens"
	OutcomeRefusal   = "refusal"
)

// --- 能力 1：动态 configOptions[] 与无损模式映射 ---

// ConfigOptionChoice 表示单个配置项的可选取值。
type ConfigOptionChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// ConfigOption 表示 ACP 动态下发的会话配置项（如 model、thought_level、mode 及任意扩展配置项）。
type ConfigOption struct {
	ID           string               `json:"id"`
	Category     string               `json:"category,omitempty"`
	Name         string               `json:"name,omitempty"`
	Description  string               `json:"description,omitempty"`
	Type         string               `json:"type,omitempty"`
	CurrentValue string               `json:"current_value"`
	Options      []ConfigOptionChoice `json:"options,omitempty"`
}

// ConfigPermissionsMeta 补充桥接上报 ConfigPermissions 的隐式默认推导元数据（仅 helper 内部使用）。
type ConfigPermissionsMeta struct {
	ReviewerExplicit   bool `json:"reviewer_explicit,omitempty"`
	AutoReviewEligible bool `json:"auto_review_eligible,omitempty"`
}

// ModeState 完整记录当前会话的权限模式状态，无损保留原生模式名与规范模式名。
type ModeState struct {
	Native                string                 `json:"native,omitempty"`
	Canonical             string                 `json:"canonical,omitempty"`
	AllowAll              bool                   `json:"allow_all,omitempty"`
	AllowAllLocked        bool                   `json:"allow_all_locked,omitempty"`
	ConfigPermissions     map[string]string      `json:"config_permissions,omitempty"`
	ConfigPermissionsMeta *ConfigPermissionsMeta `json:"config_permissions_meta,omitempty"`
}

// ModelOption 表示会话可用的模型描述（供 AGY 与 Codex 共用）。
type ModelOption struct {
	Value                 string   `json:"value"`
	DisplayName           string   `json:"display_name,omitempty"`
	Description           string   `json:"description,omitempty"`
	DefaultEffort         string   `json:"default_effort,omitempty"`
	SupportsEffort        bool     `json:"supports_effort,omitempty"`
	SupportedEffortLevels []string `json:"supported_effort_levels,omitempty"`
	SpeedTiers            []string `json:"speed_tiers,omitempty"`
}

// SlashCommand 表示会话支持的斜杠命令或技能条目。
type SlashCommand struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ArgumentHint string `json:"argument_hint,omitempty"`
	Kind         string `json:"kind,omitempty"` // "command" | "skill"
}

// --- 能力 2：独立 ThoughtTokens 与计时统计 ---

// TokenUsage 表示单次或累计用量，显式分离 ThoughtTokens，保证实时流与磁盘账本口径一致。
type TokenUsage struct {
	InputTokens           int64 `json:"input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ThoughtTokens         int64 `json:"thought_tokens,omitempty"`
	CacheReadTokens       int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens      int64 `json:"cache_write_tokens,omitempty"`
	TotalTokens           int64 `json:"total_tokens,omitempty"`
	OutputIncludesThought bool  `json:"output_includes_thought,omitempty"`
}

// ModelUsageEntry 表示单个模型在会话内的累计用量与窗口信息。
type ModelUsageEntry struct {
	InputTokens           int64   `json:"input_tokens"`
	OutputTokens          int64   `json:"output_tokens"`
	ThoughtTokens         int64   `json:"thought_tokens,omitempty"`
	CacheReadTokens       int64   `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens      int64   `json:"cache_write_tokens,omitempty"`
	ContextWindow         int64   `json:"context_window,omitempty"`
	MaxOutputTokens       int64   `json:"max_output_tokens,omitempty"`
	CostUSD               float64 `json:"cost_usd,omitempty"`
	OutputIncludesThought bool    `json:"output_includes_thought,omitempty"`
}

// StepTiming 表示单步推理首字延迟与吞吐统计。
type StepTiming struct {
	TTFTMs       int64   `json:"ttft_ms,omitempty"`
	DurationMs   int64   `json:"duration_ms,omitempty"`
	OutputTokens int64   `json:"output_tokens,omitempty"`
	TokensPerSec float64 `json:"tokens_per_sec,omitempty"`
}

// --- 图文消息块 ---

// ContentBlock 表示入站用户消息或出站助手消息中的单个内容块。
type ContentBlock struct {
	Type      string          `json:"type"` // "text" | "thinking" | "image" | "tool_use" | "tool_result"
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Fold      bool            `json:"fold,omitempty"`
	MediaType string          `json:"media_type,omitempty"`
	Data      string          `json:"data,omitempty"`
	Ref       string          `json:"ref,omitempty"`
	ToolID    string          `json:"tool_id,omitempty"`
	ToolName  string          `json:"tool_name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// --- 能力 3：工具 terminal 块、完整 locations[]、多份 diff 与实时 in_progress ---

// ToolStatus 是工具调用的强类型生命周期状态。
type ToolStatus string

const (
	ToolPending    ToolStatus = "pending"
	ToolInProgress ToolStatus = "in_progress"
	ToolCompleted  ToolStatus = "completed"
	ToolFailed     ToolStatus = "failed"
	ToolCancelled  ToolStatus = "cancelled"
)

// ToolLocation 表示工具涉及的精确文件位置（含可选 1-based 行号）。
type ToolLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

// PatchHunk 表示单个统一 diff hunk。
type PatchHunk struct {
	OldStart int      `json:"old_start"`
	OldLines int      `json:"old_lines"`
	NewStart int      `json:"new_start"`
	NewLines int      `json:"new_lines"`
	Lines    []string `json:"lines"`
}

// ToolDiff 表示单份文件变更 diff（工具单次调用可携带多份 ToolDiff）。
type ToolDiff struct {
	Path    string      `json:"path"`
	OldText *string     `json:"old_text,omitempty"`
	NewText string      `json:"new_text"`
	Hunks   []PatchHunk `json:"hunks,omitempty"`
}

// ToolTerminalBlock 表示 ACP 工具的 terminal 内容块或实时终端输出流。
type ToolTerminalBlock struct {
	TerminalID  string `json:"terminal_id"`
	Command     string `json:"command,omitempty"`
	Cwd         string `json:"cwd,omitempty"`
	Output      string `json:"output,omitempty"`
	OutputDelta string `json:"output_delta,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	Signal      string `json:"signal,omitempty"`
	Running     bool   `json:"running,omitempty"`
}

// ToolContentBlock 表示工具输出中的单个有序内容块（文本、图片、diff、terminal 或资源引用）。
type ToolContentBlock struct {
	Type      string             `json:"type"` // "text" | "image" | "diff" | "terminal" | "resource" | "resource_link"
	Text      string             `json:"text,omitempty"`
	MediaType string             `json:"media_type,omitempty"`
	Data      string             `json:"data,omitempty"`
	Ref       string             `json:"ref,omitempty"`
	URI       string             `json:"uri,omitempty"`
	Diff      *ToolDiff          `json:"diff,omitempty"`
	Terminal  *ToolTerminalBlock `json:"terminal,omitempty"`
}

// --- 能力 4：plan.priority 与完整 6 态 ---

// PlanStatus 是计划条目的完整 6 态枚举（不再把 failed/cancelled/skipped 压扁成 completed）。
type PlanStatus string

const (
	PlanPending    PlanStatus = "pending"
	PlanInProgress PlanStatus = "in_progress"
	PlanCompleted  PlanStatus = "completed"
	PlanFailed     PlanStatus = "failed"
	PlanCancelled  PlanStatus = "cancelled"
	PlanSkipped    PlanStatus = "skipped"
)

// PlanPriority 是计划条目的优先级。
type PlanPriority string

const (
	PlanPriorityHigh   PlanPriority = "high"
	PlanPriorityMedium PlanPriority = "medium"
	PlanPriorityLow    PlanPriority = "low"
)

// PlanEntry 表示计划清单中的单条任务，无损保留 priority 与完整 6 态。
type PlanEntry struct {
	Key        string       `json:"key,omitempty"`
	Content    string       `json:"content"`
	ActiveForm string       `json:"active_form,omitempty"`
	Status     PlanStatus   `json:"status"`
	Priority   PlanPriority `json:"priority,omitempty"`
}

// NormalizePlanStatus 将上游状态字符串无损规整为完整 6 态之一。
func NormalizePlanStatus(raw string) PlanStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "in_progress", "in-progress", "inprogress":
		return PlanInProgress
	case "completed", "done":
		return PlanCompleted
	case "failed", "error":
		return PlanFailed
	case "cancelled", "canceled":
		return PlanCancelled
	case "skipped":
		return PlanSkipped
	default:
		return PlanPending
	}
}

// --- 能力 5：动态多选项 session/request_permission ---

// PermissionOptionKind 是 ACP 权限选项的语义分类。
type PermissionOptionKind string

const (
	PermissionAllowOnce    PermissionOptionKind = "allow_once"
	PermissionAllowAlways  PermissionOptionKind = "allow_always"
	PermissionRejectOnce   PermissionOptionKind = "reject_once"
	PermissionRejectAlways PermissionOptionKind = "reject_always"
)

// PermissionOption 表示动态权限弹窗里的单个可选按钮。
type PermissionOption struct {
	OptionID    string               `json:"option_id"`
	Name        string               `json:"name"`
	Kind        PermissionOptionKind `json:"kind"`
	Description string               `json:"description,omitempty"`
}

// IsRejectOptionKind 报告 kind 是否属于拒绝类权限选项（reject_once 或 reject_always）。
func IsRejectOptionKind(kind PermissionOptionKind) bool {
	return kind == PermissionRejectOnce || kind == PermissionRejectAlways
}

// LookupPermissionOptionKind 按 optionID（双侧 TrimSpace）查找 opts 中对应的权限选项类别；
// 空串、未命中或重复 option_id 且 Kind 冲突时，按 fail-closed 返回 ("", false)。
func LookupPermissionOptionKind(opts []PermissionOption, optionID string) (PermissionOptionKind, bool) {
	optID := strings.TrimSpace(optionID)
	if optID == "" {
		return "", false
	}
	var (
		found bool
		kind  PermissionOptionKind
	)
	for _, o := range opts {
		if strings.TrimSpace(o.OptionID) != optID {
			continue
		}
		if !found {
			found = true
			kind = o.Kind
			continue
		}
		if o.Kind != kind {
			return "", false
		}
	}
	if !found {
		return "", false
	}
	return kind, true
}

// --- 能力 7：子代理/后台任务控制面 ---

// TaskType 标识后台任务类型。
type TaskType string

const (
	TaskTypeLocalAgent  TaskType = "local_agent"
	TaskTypeLocalBash   TaskType = "local_bash"
	TaskTypeWorkflow    TaskType = "workflow"
	TaskTypeSwarmMember TaskType = "swarm_member"
)

// BackgroundTaskSummary 表示当前活跃的单个后台任务或子代理摘要。
type BackgroundTaskSummary struct {
	TaskID       string   `json:"task_id"`
	TaskType     TaskType `json:"task_type"`
	ToolUseID    string   `json:"tool_use_id,omitempty"`
	Description  string   `json:"description,omitempty"`
	SubagentType string   `json:"subagent_type,omitempty"`
	Status       string   `json:"status,omitempty"`
}

// SubagentControlOp 表示对子代理的控制动作。
type SubagentControlOp string

const (
	SubagentOpQuery   SubagentControlOp = "query"
	SubagentOpSend    SubagentControlOp = "send"
	SubagentOpStop    SubagentControlOp = "stop"
	SubagentOpKill    SubagentControlOp = "kill"
	SubagentOpKillAll SubagentControlOp = "kill_all"
	SubagentOpList    SubagentControlOp = "list"
)

// SubagentControlRequest 是子代理控制请求载荷。
type SubagentControlRequest struct {
	SessionID  string            `json:"session_id"`
	SubagentID string            `json:"subagent_id,omitempty"`
	ToolUseID  string            `json:"tool_use_id,omitempty"`
	Operation  SubagentControlOp `json:"operation"`
	Text       string            `json:"text,omitempty"`
}

// SubagentControls 是子代理控制查询与操作响应载荷。
type SubagentControls struct {
	CanSend      bool                    `json:"can_send"`
	CanStop      bool                    `json:"can_stop"`
	CanKill      bool                    `json:"can_kill,omitempty"`
	Model        string                  `json:"model,omitempty"`
	Effort       string                  `json:"effort,omitempty"`
	Status       string                  `json:"status,omitempty"`
	ActiveTurnID string                  `json:"active_turn_id,omitempty"`
	Tasks        []BackgroundTaskSummary `json:"tasks,omitempty"`
}

// ControlAction 是入站 control_request 的动作名称。
type ControlAction string

const (
	ControlInitialize             ControlAction = "initialize"
	ControlSetConfigOption        ControlAction = "set_config_option"
	ControlSetModel               ControlAction = "set_model"
	ControlSetPermissionMode      ControlAction = "set_permission_mode"
	ControlSetAllowAll            ControlAction = "set_allow_all"
	ControlApplyFlagSettings      ControlAction = "apply_flag_settings"
	ControlGetContextUsage        ControlAction = "get_context_usage"
	ControlGetSettings            ControlAction = "get_settings"
	ControlGetUsage               ControlAction = "get_usage"
	ControlInterrupt              ControlAction = "interrupt"
	ControlCancelQueuedMessage    ControlAction = "cancel_queued_message"
	ControlRenameSession          ControlAction = "rename_session"
	ControlGenerateSessionTitle   ControlAction = "generate_session_title"
	ControlGenerateNextSuggestion ControlAction = "generate_next_suggestion"
	ControlCancelNextSuggestion   ControlAction = "cancel_next_suggestion"
	ControlSubagentControl        ControlAction = "subagent_control"
	ControlStopTask               ControlAction = "stop_task"
	ControlGetTaskOutput          ControlAction = "get_task_output"
	ControlEndSession             ControlAction = "end_session"
)
