package bridgeproto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"time"
)

// Body 由每一种强类型帧体实现，用于将 Header.Kind 与具体 Go 结构一一绑定。
type Body interface {
	FrameKind() FrameKind
	DefaultDirection() Direction
}

// Frame 是总线上传输与落盘（out.jsonl）的完整 NDJSON 帧信封。
type Frame struct {
	Header
	Payload json.RawMessage `json:"payload,omitempty"`
}

// UnknownBody 在宽松解码（DecodeLenient）遇到未知 FrameKind 时保留原始载荷。
type UnknownBody struct {
	Kind FrameKind
	Raw  json.RawMessage
}

func (u UnknownBody) FrameKind() FrameKind        { return u.Kind }
func (u UnknownBody) DefaultDirection() Direction { return "" }

// ============================================================================
// 入站帧体（host/conv -> bridge）
// ============================================================================

// UserPromptBody 是用户消息入站帧（含普通提问、图片、/clear、/compact、/review 与旁注）。
type UserPromptBody struct {
	CommandUUID string         `json:"command_uuid,omitempty"`
	Blocks      []ContentBlock `json:"blocks"`
	ShouldQuery *bool          `json:"should_query,omitempty"`
	IsClear     bool           `json:"is_clear,omitempty"`
	IsCompact   bool           `json:"is_compact,omitempty"`
	IsReview    bool           `json:"is_review,omitempty"`
}

func (UserPromptBody) FrameKind() FrameKind        { return KindUserPrompt }
func (UserPromptBody) DefaultDirection() Direction { return DirIn }

// BashCommandBody 是本地 `!` 命令执行入站帧。
type BashCommandBody struct {
	CommandUUID string `json:"command_uuid"`
	Command     string `json:"command"`
	Cwd         string `json:"cwd,omitempty"`
}

func (BashCommandBody) FrameKind() FrameKind        { return KindBashCommand }
func (BashCommandBody) DefaultDirection() Direction { return DirIn }

// ControlRequestBody 是强类型控制请求入站帧。
type ControlRequestBody struct {
	RequestID       string                  `json:"request_id"`
	Action          ControlAction           `json:"action"`
	ConfigID        string                  `json:"config_id,omitempty"`
	Value           string                  `json:"value,omitempty"`
	Model           string                  `json:"model,omitempty"`
	Mode            string                  `json:"mode,omitempty"`
	NativeMode      string                  `json:"native_mode,omitempty"`
	AllowAll        *bool                   `json:"allow_all,omitempty"`
	EffortLevel     *string                 `json:"effort_level,omitempty"`
	ServiceTier     *string                 `json:"service_tier,omitempty"`
	AllowRules      []string                `json:"allow_rules,omitempty"`
	DenyRules       []string                `json:"deny_rules,omitempty"`
	RawSettings     json.RawMessage         `json:"raw_settings,omitempty"`
	CancelQueued    bool                    `json:"cancel_queued,omitempty"`
	CommandUUID     string                  `json:"command_uuid,omitempty"`
	Title           string                  `json:"title,omitempty"`
	TargetSessionID string                  `json:"target_session_id,omitempty"`
	Description     string                  `json:"description,omitempty"`
	TurnID          string                  `json:"turn_id,omitempty"`
	Persist         bool                    `json:"persist,omitempty"`
	TaskID          string                  `json:"task_id,omitempty"`
	Subagent        *SubagentControlRequest `json:"subagent,omitempty"`
}

func (ControlRequestBody) FrameKind() FrameKind        { return KindControlRequest }
func (ControlRequestBody) DefaultDirection() Direction { return DirIn }

// PermissionResponseBody 是用户对动态多选项权限审批（能力 5）的应答入站帧。
type PermissionResponseBody struct {
	RequestID          string          `json:"request_id"`
	Outcome            string          `json:"outcome"` // "selected" | "cancelled"
	OptionID           string          `json:"option_id,omitempty"`
	Behavior           string          `json:"behavior,omitempty"` // "allow" | "deny"
	Scope              string          `json:"scope,omitempty"`    // "once" | "turn" | "session" | "always"
	SetMode            string          `json:"set_mode,omitempty"`
	UpdatedInput       json.RawMessage `json:"updated_input,omitempty"`
	GrantedPermissions json.RawMessage `json:"granted_permissions,omitempty"`
	Message            string          `json:"message,omitempty"`
	Interrupt          bool            `json:"interrupt,omitempty"`
}

func (PermissionResponseBody) FrameKind() FrameKind        { return KindPermissionResponse }
func (PermissionResponseBody) DefaultDirection() Direction { return DirIn }

// ElicitationResponseBody 是用户对结构化 JSON-Schema 征询（能力 6）的应答入站帧。
type ElicitationResponseBody struct {
	RequestID string          `json:"request_id"`
	Action    string          `json:"action"` // "accept" | "decline" | "cancel"
	Content   json.RawMessage `json:"content,omitempty"`
}

func (ElicitationResponseBody) FrameKind() FrameKind        { return KindElicitationResponse }
func (ElicitationResponseBody) DefaultDirection() Direction { return DirIn }

// ============================================================================
// 出站帧体（bridge -> host/conv）
// ============================================================================

// SessionInitBody 是会话/轮次初始化帧，携带动态 configOptions[]、模型列表、命令与模式状态。
type SessionInitBody struct {
	SessionID        string         `json:"session_id"`
	Model            string         `json:"model,omitempty"`
	Effort           string         `json:"effort,omitempty"`
	Mode             ModeState      `json:"mode,omitempty"`
	ConfigOptions    []ConfigOption `json:"config_options,omitempty"`
	Models           []ModelOption  `json:"models,omitempty"`
	Commands         []SlashCommand `json:"commands,omitempty"`
	Capabilities     []string       `json:"capabilities,omitempty"`
	TierName         string         `json:"tier_name,omitempty"`
	ServiceTier      string         `json:"service_tier,omitempty"`
	UserMessageUUIDs []string       `json:"user_message_uuids,omitempty"`
	ContextNote      bool           `json:"context_note,omitempty"`
}

func (SessionInitBody) FrameKind() FrameKind        { return KindSessionInit }
func (SessionInitBody) DefaultDirection() Direction { return DirOut }

// ConfigOptionsUpdatedBody 是动态 configOptions[] 与模式映射变更通知（能力 1）。
type ConfigOptionsUpdatedBody struct {
	ConfigOptions []ConfigOption `json:"config_options"`
	Mode          *ModeState     `json:"mode,omitempty"`
	CurrentModel  string         `json:"current_model,omitempty"`
	CurrentEffort string         `json:"current_effort,omitempty"`
	Models        []ModelOption  `json:"models,omitempty"`
}

func (ConfigOptionsUpdatedBody) FrameKind() FrameKind        { return KindConfigOptionsUpdated }
func (ConfigOptionsUpdatedBody) DefaultDirection() Direction { return DirOut }

// StatusUpdateBody 是会话状态或权限模式更新帧。
type StatusUpdateBody struct {
	Status           string     `json:"status,omitempty"`
	Mode             *ModeState `json:"mode,omitempty"`
	CompactResult    string     `json:"compact_result,omitempty"`
	CompactError     string     `json:"compact_error,omitempty"`
	UserMessageUUIDs []string   `json:"user_message_uuids,omitempty"`
}

func (StatusUpdateBody) FrameKind() FrameKind        { return KindStatusUpdate }
func (StatusUpdateBody) DefaultDirection() Direction { return DirOut }

// CommandLifecycleBody 报告入站用户消息或本地命令的排队/开始/完成/撤回状态。
type CommandLifecycleBody struct {
	CommandUUID string `json:"command_uuid"`
	State       string `json:"state"` // queued | started | completed | cancelled
}

func (CommandLifecycleBody) FrameKind() FrameKind        { return KindCommandLifecycle }
func (CommandLifecycleBody) DefaultDirection() Direction { return DirOut }

// TurnBoundBody 绑定用户消息 UUID 到后端原生轮次号（Codex turnId）。
type TurnBoundBody struct {
	TurnID      string `json:"turn_id"`
	CommandUUID string `json:"command_uuid,omitempty"`
}

func (TurnBoundBody) FrameKind() FrameKind        { return KindTurnBound }
func (TurnBoundBody) DefaultDirection() Direction { return DirOut }

// MessageStartBody 标志一个助手消息分片开始。
type MessageStartBody struct {
	MessageID string `json:"message_id"`
	Model     string `json:"model,omitempty"`
	Role      string `json:"role,omitempty"`
}

func (MessageStartBody) FrameKind() FrameKind        { return KindMessageStart }
func (MessageStartBody) DefaultDirection() Direction { return DirOut }

// ContentDeltaBody 是流式正文或思考增量帧（高频帧）。
type ContentDeltaBody struct {
	MessageID  string `json:"message_id,omitempty"`
	BlockIndex int    `json:"block_index"`
	BlockKind  string `json:"block_kind"` // "text" | "thinking"
	Delta      string `json:"delta"`
	Signature  string `json:"signature,omitempty"`
	Fold       bool   `json:"fold,omitempty"`
}

func (ContentDeltaBody) FrameKind() FrameKind        { return KindContentDelta }
func (ContentDeltaBody) DefaultDirection() Direction { return DirOut }

// ContentBlockStopBody 标志单个流式正文/思考块闭合。
type ContentBlockStopBody struct {
	MessageID  string `json:"message_id,omitempty"`
	BlockIndex int    `json:"block_index"`
	BlockKind  string `json:"block_kind"` // "text" | "thinking"
	Text       string `json:"text,omitempty"`
	Signature  string `json:"signature,omitempty"`
	Fold       bool   `json:"fold,omitempty"`
}

func (ContentBlockStopBody) FrameKind() FrameKind        { return KindContentBlockStop }
func (ContentBlockStopBody) DefaultDirection() Direction { return DirOut }

// AssistantMessageBody 是汇总后的助手消息帧。
type AssistantMessageBody struct {
	MessageID  string         `json:"message_id,omitempty"`
	Model      string         `json:"model,omitempty"`
	Blocks     []ContentBlock `json:"blocks,omitempty"`
	Usage      *TokenUsage    `json:"usage,omitempty"`
	StopReason string         `json:"stop_reason,omitempty"`
	Aborted    bool           `json:"aborted,omitempty"`
}

func (AssistantMessageBody) FrameKind() FrameKind        { return KindAssistantMessage }
func (AssistantMessageBody) DefaultDirection() Direction { return DirOut }

// UserReplayBody 是回放类用户消息帧（如本地 `!` 命令输入输出回放）。
type UserReplayBody struct {
	Content  string         `json:"content,omitempty"`
	Blocks   []ContentBlock `json:"blocks,omitempty"`
	IsReplay bool           `json:"is_replay,omitempty"`
}

func (UserReplayBody) FrameKind() FrameKind        { return KindUserReplay }
func (UserReplayBody) DefaultDirection() Direction { return DirOut }

// ToolCallBody 是工具调用开始帧（能力 3）。
type ToolCallBody struct {
	ToolCallID string              `json:"tool_call_id"`
	Name       string              `json:"name"`
	Title      string              `json:"title,omitempty"`
	Kind       string              `json:"kind,omitempty"`
	Status     ToolStatus          `json:"status,omitempty"`
	RawInput   json.RawMessage     `json:"raw_input,omitempty"`
	Locations  []ToolLocation      `json:"locations,omitempty"`
	Content    []ToolContentBlock  `json:"content,omitempty"`
	Diffs      []ToolDiff          `json:"diffs,omitempty"`
	Terminals  []ToolTerminalBlock `json:"terminals,omitempty"`
	Meta       json.RawMessage     `json:"meta,omitempty"`
}

func (ToolCallBody) FrameKind() FrameKind        { return KindToolCall }
func (ToolCallBody) DefaultDirection() Direction { return DirOut }

// ToolUpdateBody 是工具执行中的实时增量更新帧（能力 3：in_progress、terminal、完整 locations[]、多份 diff）。
type ToolUpdateBody struct {
	ToolCallID       string              `json:"tool_call_id"`
	Name             string              `json:"name,omitempty"`
	Title            string              `json:"title,omitempty"`
	Kind             string              `json:"kind,omitempty"`
	Status           ToolStatus          `json:"status"`
	RawInput         json.RawMessage     `json:"raw_input,omitempty"`
	RawOutput        json.RawMessage     `json:"raw_output,omitempty"`
	Locations        []ToolLocation      `json:"locations,omitempty"`
	Content          []ToolContentBlock  `json:"content,omitempty"`
	Diffs            []ToolDiff          `json:"diffs,omitempty"`
	Terminals        []ToolTerminalBlock `json:"terminals,omitempty"`
	SubagentID       string              `json:"subagent_id,omitempty"`
	BackgroundTaskID string              `json:"background_task_id,omitempty"`
	Meta             json.RawMessage     `json:"meta,omitempty"`
}

func (ToolUpdateBody) FrameKind() FrameKind        { return KindToolUpdate }
func (ToolUpdateBody) DefaultDirection() Direction { return DirOut }

// ToolResultBody 是工具调用终态结果帧（能力 3：完整保留多份 diff、terminal 退出状态、locations[]、图文结果与子代理/后台任务关联）。
type ToolResultBody struct {
	ToolCallID       string              `json:"tool_call_id"`
	Name             string              `json:"name,omitempty"`
	Title            string              `json:"title,omitempty"`
	Kind             string              `json:"kind,omitempty"`
	Status           ToolStatus          `json:"status"` // completed | failed | cancelled
	IsError          bool                `json:"is_error,omitempty"`
	ExitCode         *int                `json:"exit_code,omitempty"`
	Text             string              `json:"text,omitempty"`
	RawOutput        json.RawMessage     `json:"raw_output,omitempty"`
	Locations        []ToolLocation      `json:"locations,omitempty"`
	Content          []ToolContentBlock  `json:"content,omitempty"`
	Diffs            []ToolDiff          `json:"diffs,omitempty"`
	Terminals        []ToolTerminalBlock `json:"terminals,omitempty"`
	SubagentID       string              `json:"subagent_id,omitempty"`
	BackgroundTaskID string              `json:"background_task_id,omitempty"`
	Meta             json.RawMessage     `json:"meta,omitempty"`
}

func (ToolResultBody) FrameKind() FrameKind        { return KindToolResult }
func (ToolResultBody) DefaultDirection() Direction { return DirOut }

// PlanUpdateBody 是计划清单更新帧（能力 4：保留 priority 与完整 6 态；非 nil 空切片表示显式清空）。
type PlanUpdateBody struct {
	Explanation string      `json:"explanation,omitempty"`
	Entries     []PlanEntry `json:"entries"`
}

func (PlanUpdateBody) FrameKind() FrameKind        { return KindPlanUpdate }
func (PlanUpdateBody) DefaultDirection() Direction { return DirOut }

// UsageUpdateBody 是实时用量与上下文占用更新帧（能力 2：独立 ThoughtTokens；同时兼容 Codex last/total/serviceTier）。
type UsageUpdateBody struct {
	ContextUsed   int64       `json:"context_used,omitempty"`
	ContextWindow int64       `json:"context_window,omitempty"`
	TurnUsage     *TokenUsage `json:"turn_usage,omitempty"`
	LastUsage     *TokenUsage `json:"last_usage,omitempty"`
	TotalUsage    *TokenUsage `json:"total_usage,omitempty"`
	Model         string      `json:"model,omitempty"`
	Effort        string      `json:"effort,omitempty"`
	ServiceTier   string      `json:"service_tier,omitempty"`
	Timing        *StepTiming `json:"timing,omitempty"`
}

func (UsageUpdateBody) FrameKind() FrameKind        { return KindUsageUpdate }
func (UsageUpdateBody) DefaultDirection() Direction { return DirOut }

// TurnResultBody 是轮次结算帧（能力 2：独立 ThoughtTokens + 原生 stop_reason 透传）。
type TurnResultBody struct {
	Outcome          string                     `json:"outcome"`
	StopReason       string                     `json:"stop_reason,omitempty"`
	IsError          bool                       `json:"is_error,omitempty"`
	ErrorMessage     string                     `json:"error_message,omitempty"`
	Errors           []string                   `json:"errors,omitempty"`
	DurationMs       int64                      `json:"duration_ms,omitempty"`
	NumTurns         int                        `json:"num_turns,omitempty"`
	Effort           string                     `json:"effort,omitempty"`
	Usage            *TokenUsage                `json:"usage,omitempty"`
	ModelUsage       map[string]ModelUsageEntry `json:"model_usage,omitempty"`
	Timing           *StepTiming                `json:"timing,omitempty"`
	ForkMessageID    string                     `json:"fork_message_id,omitempty"`
	LocalCommand     string                     `json:"local_command,omitempty"`
	UserMessageUUIDs []string                   `json:"user_message_uuids,omitempty"`
	ContextNote      bool                       `json:"context_note,omitempty"`
}

func (TurnResultBody) FrameKind() FrameKind        { return KindTurnResult }
func (TurnResultBody) DefaultDirection() Direction { return DirOut }

// PermissionRequestBody 是动态多选项权限审批请求帧（能力 5）。
type PermissionRequestBody struct {
	RequestID      string             `json:"request_id"`
	ToolCallID     string             `json:"tool_call_id,omitempty"`
	ToolName       string             `json:"tool_name"`
	Title          string             `json:"title,omitempty"`
	Kind           string             `json:"kind,omitempty"`
	Input          json.RawMessage    `json:"input,omitempty"`
	Locations      []ToolLocation     `json:"locations,omitempty"`
	DecisionReason string             `json:"decision_reason,omitempty"`
	AgentID        string             `json:"agent_id,omitempty"`
	AgentLabel     string             `json:"agent_label,omitempty"`
	NoClarify      bool               `json:"no_clarify,omitempty"`
	Options        []PermissionOption `json:"options,omitempty"`
	RequestedPerms json.RawMessage    `json:"requested_perms,omitempty"`
	Meta           json.RawMessage    `json:"meta,omitempty"`
}

func (PermissionRequestBody) FrameKind() FrameKind        { return KindPermissionRequest }
func (PermissionRequestBody) DefaultDirection() Direction { return DirOut }

// ElicitationRequestBody 是结构化 JSON-Schema 表单或 URL 征询请求帧（能力 6）。
type ElicitationRequestBody struct {
	RequestID       string          `json:"request_id"`
	ServerName      string          `json:"server_name,omitempty"`
	Message         string          `json:"message,omitempty"`
	Mode            string          `json:"mode,omitempty"` // "form" | "url"
	URL             string          `json:"url,omitempty"`
	RequestedSchema json.RawMessage `json:"requested_schema,omitempty"`
	AgentID         string          `json:"agent_id,omitempty"`
	AgentLabel      string          `json:"agent_label,omitempty"`
	ApprovalKind    string          `json:"approval_kind,omitempty"`
	ToolName        string          `json:"tool_name,omitempty"`
	Meta            json.RawMessage `json:"meta,omitempty"`
}

func (ElicitationRequestBody) FrameKind() FrameKind        { return KindElicitationRequest }
func (ElicitationRequestBody) DefaultDirection() Direction { return DirOut }

// ElicitationCompleteBody 标志指定 elicitation 请求已完成。
type ElicitationCompleteBody struct {
	RequestID  string `json:"request_id"`
	ServerName string `json:"server_name,omitempty"`
}

func (ElicitationCompleteBody) FrameKind() FrameKind        { return KindElicitationComplete }
func (ElicitationCompleteBody) DefaultDirection() Direction { return DirOut }

// PromptCancelBody 撤回挂起的权限或征询请求。
type PromptCancelBody struct {
	RequestID string `json:"request_id"`
	Reason    string `json:"reason,omitempty"`
	AgentID   string `json:"agent_id,omitempty"`
}

func (PromptCancelBody) FrameKind() FrameKind        { return KindPromptCancel }
func (PromptCancelBody) DefaultDirection() Direction { return DirOut }

// ControlResponseBody 是对入站 ControlRequestBody 的响应帧。
type ControlResponseBody struct {
	RequestID      string            `json:"request_id"`
	OK             bool              `json:"ok"`
	Error          string            `json:"error,omitempty"`
	ErrorCode      string            `json:"error_code,omitempty"`
	PendingPrompts []json.RawMessage `json:"pending_prompts,omitzero"`
	Result         json.RawMessage   `json:"result,omitempty"`
}

func (ControlResponseBody) FrameKind() FrameKind        { return KindControlResponse }
func (ControlResponseBody) DefaultDirection() Direction { return DirOut }

// 强类型控制响应 Result 结构（配合 ControlResponseBody.Result 使用）。

// InitializeResult 是 initialize 控制请求的响应载荷。
type InitializeResult struct {
	SessionID     string         `json:"session_id,omitempty"`
	CurrentModel  string         `json:"current_model,omitempty"`
	CurrentEffort string         `json:"current_effort,omitempty"`
	Mode          ModeState      `json:"mode,omitempty"`
	ConfigOptions []ConfigOption `json:"config_options,omitempty"`
	Models        []ModelOption  `json:"models,omitempty"`
	Commands      []SlashCommand `json:"commands,omitempty"`
	Capabilities  []string       `json:"capabilities,omitempty"`
	TierName      string         `json:"tier_name,omitempty"`
	ServiceTier   string         `json:"service_tier,omitempty"`
}

// ContextUsageResult 是 get_context_usage 控制请求的响应载荷。
type ContextUsageResult struct {
	Model                string `json:"model,omitempty"`
	TotalTokens          int64  `json:"total_tokens,omitempty"`
	MaxTokens            int64  `json:"max_tokens,omitempty"`
	AutoCompactThreshold int64  `json:"auto_compact_threshold,omitempty"`
	IsAutoCompactEnabled bool   `json:"is_auto_compact_enabled,omitempty"`
}

// SettingsResult 是 get_settings 控制请求的响应载荷。
type SettingsResult struct {
	Model       string `json:"model,omitempty"`
	Effort      string `json:"effort,omitempty"`
	ServiceTier string `json:"service_tier,omitempty"`
}

// TaskOutputResult 是 get_task_output 控制请求的响应载荷。
type TaskOutputResult struct {
	Output     string `json:"output"`
	TotalBytes int64  `json:"total_bytes"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// SessionTitleResult 是 generate_session_title 控制请求的响应载荷。
type SessionTitleResult struct {
	Title string `json:"title"`
}

// NextSuggestionResult 是 generate_next_suggestion 控制请求的响应载荷。
type NextSuggestionResult struct {
	Suggestion string `json:"suggestion"`
}

// TaskStartedBody 报告子代理或后台任务启动（能力 7）。
type TaskStartedBody struct {
	TaskID         string   `json:"task_id"`
	ToolUseID      string   `json:"tool_use_id,omitempty"`
	TaskType       TaskType `json:"task_type"`
	Description    string   `json:"description,omitempty"`
	SubagentType   string   `json:"subagent_type,omitempty"`
	IsBackgrounded bool     `json:"is_backgrounded,omitempty"`
	StartedAtMs    int64    `json:"started_at_ms,omitempty"`
}

func (TaskStartedBody) FrameKind() FrameKind        { return KindTaskStarted }
func (TaskStartedBody) DefaultDirection() Direction { return DirOut }

// TaskProgressBody 报告子代理或后台任务的实时进展（能力 7）。
type TaskProgressBody struct {
	TaskID      string `json:"task_id"`
	Description string `json:"description,omitempty"`
	Progress    string `json:"progress,omitempty"`
	ToolUses    int    `json:"tool_uses,omitempty"`
	Status      string `json:"status,omitempty"`
}

func (TaskProgressBody) FrameKind() FrameKind        { return KindTaskProgress }
func (TaskProgressBody) DefaultDirection() Direction { return DirOut }

// TaskCompletedBody 报告子代理或后台任务终态（能力 7）。
type TaskCompletedBody struct {
	TaskID    string `json:"task_id"`
	Status    string `json:"status"` // completed | failed | stopped | killed
	Summary   string `json:"summary,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	EndTimeMs int64  `json:"end_time_ms,omitempty"`
}

func (TaskCompletedBody) FrameKind() FrameKind        { return KindTaskCompleted }
func (TaskCompletedBody) DefaultDirection() Direction { return DirOut }

// BackgroundTasksChangedBody 报告当前仍在运行的后台任务完整快照（能力 7）。
type BackgroundTasksChangedBody struct {
	Tasks []BackgroundTaskSummary `json:"tasks"`
}

func (BackgroundTasksChangedBody) FrameKind() FrameKind        { return KindBackgroundTasksChanged }
func (BackgroundTasksChangedBody) DefaultDirection() Direction { return DirOut }

// ConversationResetBody 标志 /clear 切换到新会话。
type ConversationResetBody struct {
	NewSessionID      string `json:"new_session_id"`
	PreviousSessionID string `json:"previous_session_id,omitempty"`
}

func (ConversationResetBody) FrameKind() FrameKind        { return KindConversationReset }
func (ConversationResetBody) DefaultDirection() Direction { return DirOut }

// SessionTitleChangedBody 报告会话标题变更。
type SessionTitleChangedBody struct {
	Title string `json:"title"`
}

func (SessionTitleChangedBody) FrameKind() FrameKind        { return KindSessionTitleChanged }
func (SessionTitleChangedBody) DefaultDirection() Direction { return DirOut }

// CommandsUpdatedBody 报告可用斜杠命令或技能清单刷新。
type CommandsUpdatedBody struct {
	Commands []SlashCommand `json:"commands"`
}

func (CommandsUpdatedBody) FrameKind() FrameKind        { return KindCommandsUpdated }
func (CommandsUpdatedBody) DefaultDirection() Direction { return DirOut }

// CompactBoundaryBody 标志上下文压缩边界。
type CompactBoundaryBody struct {
	Trigger    string `json:"trigger,omitempty"`
	PreTokens  int64  `json:"pre_tokens,omitempty"`
	PostTokens int64  `json:"post_tokens,omitempty"`
	Anchor     string `json:"anchor,omitempty"`
	HasSummary bool   `json:"has_summary,omitempty"`
}

func (CompactBoundaryBody) FrameKind() FrameKind        { return KindCompactBoundary }
func (CompactBoundaryBody) DefaultDirection() Direction { return DirOut }

// NoticeBody 承载非致命告警、重试、模型回退、API 错误、权限拒绝、写盘丢失等系统提示。
type NoticeBody struct {
	Level         string   `json:"level,omitempty"` // "info" | "warning" | "error"
	Subtype       string   `json:"subtype"`         // "notice" | "api_retry" | "model_fallback" | "api_error" | "permission_denied" | "instruction_size_warning" | "session_writes_lost"
	Message       string   `json:"message,omitempty"`
	Attempt       int      `json:"attempt,omitempty"`
	OriginalModel string   `json:"original_model,omitempty"`
	FallbackModel string   `json:"fallback_model,omitempty"`
	Trigger       string   `json:"trigger,omitempty"`
	ToolName      string   `json:"tool_name,omitempty"`
	DenialReason  string   `json:"denial_reason,omitempty"`
	ReasonCode    string   `json:"reason_code,omitempty"`
	FilePath      string   `json:"file_path,omitempty"`
	Size          int      `json:"size,omitempty"`
	Limit         int      `json:"limit,omitempty"`
	ErrorCode     string   `json:"error_code,omitempty"`
	Lost          []string `json:"lost,omitempty"`
	IsNetworkDown bool     `json:"is_network_down,omitempty"`
	IsSSLError    bool     `json:"is_ssl_error,omitempty"`
	ResetsAt      string   `json:"resets_at,omitempty"`
}

func (NoticeBody) FrameKind() FrameKind        { return KindNotice }
func (NoticeBody) DefaultDirection() Direction { return DirOut }

// RateLimitWindow 描述实时限流事件中的单个额度窗口（纯标准库结构，与 accounts.Window 字段语义同构）。
type RateLimitWindow struct {
	Remaining     *int64    `json:"remaining,omitempty"`
	Unavailable   bool      `json:"unavailable,omitempty"`
	Kind          string    `json:"kind"`
	Group         string    `json:"group"`
	Scope         string    `json:"scope,omitempty"`
	LimitID       string    `json:"limit_id,omitempty"`
	WindowMinutes int       `json:"window_minutes,omitempty"`
	Step          float64   `json:"step,omitempty"`
	Used          float64   `json:"used"`
	ResetsAt      time.Time `json:"resets_at,omitzero"`
	Severity      string    `json:"severity,omitempty"`
	Active        bool      `json:"active,omitempty"`
}

// RateLimitExtra 描述实时限流事件附带的额外用量或积分余额。
type RateLimitExtra struct {
	Enabled       bool     `json:"enabled"`
	UsedMinor     *float64 `json:"used_minor,omitempty"`
	LimitMinor    *float64 `json:"limit_minor,omitempty"`
	BalanceMinor  *float64 `json:"balance_minor,omitempty"`
	Unlimited     bool     `json:"unlimited,omitempty"`
	Currency      string   `json:"currency,omitempty"`
	Used          *float64 `json:"used,omitempty"`
	DecimalPlaces *int     `json:"decimal_places,omitempty"`
}

// RateLimitBody 承载强类型订阅额度/限流实时事件（如 Codex account/rateLimits/updated）。
type RateLimitBody struct {
	Windows      []RateLimitWindow `json:"windows,omitempty"`
	Extra        *RateLimitExtra   `json:"extra,omitempty"`
	Plan         string            `json:"plan,omitempty"`
	Blocked      *bool             `json:"blocked,omitempty"`
	BlockedUntil time.Time         `json:"blocked_until,omitzero"`
}

// IsEmpty 报告该限流帧是否不含任何有效更新字段。
func (b RateLimitBody) IsEmpty() bool {
	return len(b.Windows) == 0 && b.Extra == nil && b.Plan == "" && b.Blocked == nil
}

func (RateLimitBody) FrameKind() FrameKind        { return KindRateLimit }
func (RateLimitBody) DefaultDirection() Direction { return DirOut }

// ============================================================================
// 帧构造、校验、编码与解码
// ============================================================================

const (
	defaultFrameBufSize   = 512
	maxPooledFrameBufSize = 64 << 10
)

type pooledFrameEncoder struct {
	buf *bytes.Buffer
	enc *json.Encoder
}

var (
	newlineByte = []byte("\n")

	frameBufPool = sync.Pool{
		New: func() any {
			buf := bytes.NewBuffer(make([]byte, 0, defaultFrameBufSize))
			enc := json.NewEncoder(buf)
			enc.SetEscapeHTML(false)
			return &pooledFrameEncoder{buf: buf, enc: enc}
		},
	}
)

func getFrameEncoder() *pooledFrameEncoder {
	pe := frameBufPool.Get().(*pooledFrameEncoder)
	pe.buf.Reset()
	return pe
}

func putFrameEncoder(pe *pooledFrameEncoder) {
	if pe.buf.Cap() > maxPooledFrameBufSize {
		return
	}
	pe.buf.Reset()
	frameBufPool.Put(pe)
}

func isNilBody(body Body) bool {
	if body == nil {
		return true
	}
	rv := reflect.ValueOf(body)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

func prepareHeader(hdr Header, body Body) (Header, error) {
	if isNilBody(body) {
		return Header{}, ErrNilBody
	}
	if hdr.BusProtocol == 0 {
		hdr.BusProtocol = ProtocolVersion
	}
	if hdr.Kind == "" {
		hdr.Kind = body.FrameKind()
	} else if hdr.Kind != body.FrameKind() {
		return Header{}, fmt.Errorf("%w: header=%q body=%q", ErrKindMismatch, hdr.Kind, body.FrameKind())
	}
	if hdr.Direction == "" {
		hdr.Direction = body.DefaultDirection()
	}
	if err := hdr.Validate(); err != nil {
		return Header{}, err
	}
	syncHeaderFromBody(&hdr, body)
	return hdr, nil
}

func cloneRaw(raw []byte) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return bytes.Clone(raw)
}

// borrowedRaw 在 Decode 期间零拷贝借用输入行字节，避免为已知帧或失败帧预先复制整段 payload。
// 返回给调用方的 Frame.Payload 与 UnknownBody.Raw 仍会按需克隆一次，确保与输入缓冲解耦。
type borrowedRaw []byte

func (r *borrowedRaw) UnmarshalJSON(data []byte) error {
	if r == nil {
		return fmt.Errorf("%w: nil raw target", ErrInvalidJSON)
	}
	*r = data
	return nil
}

type decodeEnvelope struct {
	Header
	Payload borrowedRaw `json:"payload,omitempty"`
}

func encodeFrameTo(pe *pooledFrameEncoder, hdr Header, body Body) error {
	hdr, err := prepareHeader(hdr, body)
	if err != nil {
		return err
	}
	if err := pe.enc.Encode(hdr); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	b := pe.buf.Bytes()
	if len(b) < 2 || b[len(b)-1] != '\n' || b[len(b)-2] != '}' {
		return fmt.Errorf("%w: unexpected encoded header", ErrInvalidJSON)
	}
	pe.buf.Truncate(len(b) - 2)
	pe.buf.WriteString(`,"payload":`)
	payloadStart := pe.buf.Len()
	if err := pe.enc.Encode(body); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	b = pe.buf.Bytes()
	if len(b) > payloadStart && b[len(b)-1] == '\n' {
		pe.buf.Truncate(len(b) - 1)
	}
	pe.buf.WriteByte('}')
	return nil
}

// NewFrame 使用给定帧头与强类型帧体构造 Frame，自动填充 bus_protocol=3、kind、默认方向以及
// 供 host.Tracker 直接读取的帧头摘要字段。
func NewFrame(hdr Header, body Body) (Frame, error) {
	hdr, err := prepareHeader(hdr, body)
	if err != nil {
		return Frame{}, err
	}
	pe := getFrameEncoder()
	defer putFrameEncoder(pe)

	if err := pe.enc.Encode(body); err != nil {
		return Frame{}, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	payload := bytes.TrimSuffix(pe.buf.Bytes(), newlineByte)
	return Frame{Header: hdr, Payload: cloneRaw(payload)}, nil
}

// EncodeFrame 单遍构造并序列化单行紧凑 NDJSON 字节（不转义 HTML 字符，不含末尾换行）。
// 通过 sync.Pool 复用临时缓冲与 json.Encoder，避免先 json.Marshal(body) 再二次扫描 Payload。
func EncodeFrame(hdr Header, body Body) ([]byte, error) {
	pe := getFrameEncoder()
	defer putFrameEncoder(pe)

	if err := encodeFrameTo(pe, hdr, body); err != nil {
		return nil, err
	}
	return bytes.Clone(pe.buf.Bytes()), nil
}

// MarshalFrame 校验帧头并将 Frame 编码为紧凑单行 JSON（不转义 HTML 字符，不含末尾换行）。
func MarshalFrame(f Frame) ([]byte, error) {
	if err := f.Header.Validate(); err != nil {
		return nil, err
	}
	pe := getFrameEncoder()
	defer putFrameEncoder(pe)

	if err := pe.enc.Encode(f); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	return bytes.Clone(bytes.TrimSuffix(pe.buf.Bytes(), newlineByte)), nil
}

// ParseHeader 仅解析单行 NDJSON 的顶层帧头并校验 bus_protocol 与显式 harness，
// 不解码 Payload，供 host.Tracker 与流式路由高速观测。
func ParseHeader(line []byte) (Header, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Header{}, ErrInvalidJSON
	}
	var hdr Header
	if err := json.Unmarshal(trimmed, &hdr); err != nil {
		return Header{}, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if err := hdr.Validate(); err != nil {
		return Header{}, err
	}
	return hdr, nil
}

// DecodeHeaderAndBody 单遍解码帧头并按需解码强类型载荷（不克隆 Frame.Payload）。
// 仅当 needsBody != nil && needsBody(hdr.Kind) 为真时直接用借用切片解码 Body；
// 帧头合法但载荷解码失败时仍返回已校验帧头 (Frame{Header: env.Header}, nil, err)，供只需帧头降级的调用方使用。
// 如需保留原始 Payload 字节副本，请使用 Decode 或 DecodeLenient。
func DecodeHeaderAndBody(line []byte, needsBody func(FrameKind) bool) (Frame, Body, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Frame{}, nil, ErrInvalidJSON
	}
	var env decodeEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		if hdr, herr := parseHeaderBeforeBadPayload(trimmed); herr == nil {
			return Frame{Header: hdr}, nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
		return Frame{}, nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if err := env.Header.Validate(); err != nil {
		return Frame{}, nil, err
	}
	f := Frame{Header: env.Header}
	if needsBody == nil || !needsBody(env.Kind) {
		return f, nil, nil
	}
	body, err := decodeBody(env.Kind, json.RawMessage(env.Payload))
	if err != nil {
		return f, nil, err
	}
	return f, body, nil
}

// parseHeaderBeforeBadPayload 在顶层 payload 语法损坏导致 json.Unmarshal 整体失败时，
// 仅截取 payload 之前的已合法顶层字段重新解码并校验帧头，恢复帧头降级能力。
func parseHeaderBeforeBadPayload(trimmed []byte) (Header, error) {
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return Header{}, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return Header{}, ErrInvalidJSON
	}
	var skip borrowedRaw
	prevEnd := dec.InputOffset()
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return Header{}, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return Header{}, ErrInvalidJSON
		}
		if err := dec.Decode(&skip); err != nil {
			if key != "payload" {
				return Header{}, err
			}
			prefix := bytes.TrimRight(trimmed[:prevEnd], " \t\r\n,")
			pe := getFrameEncoder()
			defer putFrameEncoder(pe)
			pe.buf.Write(prefix)
			pe.buf.WriteByte('}')
			var hdr Header
			if err := json.Unmarshal(pe.buf.Bytes(), &hdr); err != nil {
				return Header{}, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
			}
			if err := hdr.Validate(); err != nil {
				return Header{}, err
			}
			return hdr, nil
		}
		prevEnd = dec.InputOffset()
	}
	return Header{}, ErrInvalidJSON
}

// Decode 严格解码单行 NDJSON 帧为 Frame 与对应的强类型 Body。
// 遇到未登记的 Kind 时返回 (frame, nil, *UnknownKindError)，调用方可通过 errors.Is(err, ErrUnknownFrameKind) 识别。
func Decode(line []byte) (Frame, Body, error) {
	return decodeFrame(line, false, true)
}

// DecodeLenient 解码单行 NDJSON 帧；遇到未知 FrameKind 时不报错，而是返回 UnknownBody 以支持前向兼容跳过。
// 帧头非法（错误 JSON、错误 bus_protocol、缺失/非法 harness、缺失 kind）或已知帧的 Payload 损坏仍返回错误。
func DecodeLenient(line []byte) (Frame, Body, error) {
	return decodeFrame(line, true, true)
}

// DecodeLenientNoPayload 同 DecodeLenient，但不为已知帧克隆 Frame.Payload（Frame.Payload 保持 nil），
// 供仅读取帧头与强类型 Body 的调用方避免整段载荷拷贝。
func DecodeLenientNoPayload(line []byte) (Frame, Body, error) {
	return decodeFrame(line, true, false)
}

func decodeFrame(line []byte, lenient, keepPayload bool) (Frame, Body, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Frame{}, nil, ErrInvalidJSON
	}
	var env decodeEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return Frame{}, nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if err := env.Header.Validate(); err != nil {
		return Frame{}, nil, err
	}
	body, err := decodeBody(env.Kind, json.RawMessage(env.Payload))
	if err != nil {
		if unk, ok := err.(*UnknownKindError); ok {
			payload := cloneRaw(env.Payload)
			var framePayload json.RawMessage
			if keepPayload {
				framePayload = payload
			}
			f := Frame{Header: env.Header, Payload: framePayload}
			if lenient {
				return f, UnknownBody{Kind: unk.Kind, Raw: payload}, nil
			}
			return f, nil, unk
		}
		if lenient {
			return Frame{}, nil, err
		}
		return Frame{Header: env.Header, Payload: cloneRaw(env.Payload)}, nil, err
	}
	if !keepPayload {
		return Frame{Header: env.Header}, body, nil
	}
	return Frame{Header: env.Header, Payload: cloneRaw(env.Payload)}, body, nil
}

// MarshalControlResult 将强类型控制响应载荷编码为 json.RawMessage。
func MarshalControlResult(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	return data, nil
}

// DecodeControlResult 将 ControlResponseBody.Result 解码到目标强类型结构中。
func DecodeControlResult(resp ControlResponseBody, dst any) error {
	if len(resp.Result) == 0 {
		return fmt.Errorf("%w: empty control result", ErrInvalidPayload)
	}
	if err := json.Unmarshal(resp.Result, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	return nil
}

type headerSyncer interface {
	syncHeader(*Header)
}

func (b UserPromptBody) syncHeader(hdr *Header) {
	if hdr.CommandUUID == "" {
		hdr.CommandUUID = b.CommandUUID
	}
	if b.ShouldQuery != nil && !*b.ShouldQuery {
		hdr.ContextNote = true
	}
}

func (b BashCommandBody) syncHeader(hdr *Header) {
	if hdr.CommandUUID == "" {
		hdr.CommandUUID = b.CommandUUID
	}
}

func (b ControlRequestBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
	if hdr.TaskID == "" {
		hdr.TaskID = b.TaskID
	}
	if hdr.CommandUUID == "" {
		hdr.CommandUUID = b.CommandUUID
	}
}

func (b PermissionResponseBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
}

func (b ElicitationResponseBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
}

func (b SessionInitBody) syncHeader(hdr *Header) {
	if hdr.SessionID == "" {
		hdr.SessionID = b.SessionID
	}
	if hdr.Mode == "" {
		hdr.Mode = pickModeLabel(b.Mode)
	}
	if b.ContextNote {
		hdr.ContextNote = true
	}
}

func (b ConfigOptionsUpdatedBody) syncHeader(hdr *Header) {
	if hdr.Mode == "" && b.Mode != nil {
		hdr.Mode = pickModeLabel(*b.Mode)
	}
}

func (b StatusUpdateBody) syncHeader(hdr *Header) {
	if hdr.LifecycleState == "" {
		hdr.LifecycleState = b.Status
	}
	if hdr.Mode == "" && b.Mode != nil {
		hdr.Mode = pickModeLabel(*b.Mode)
	}
}

func (b CommandLifecycleBody) syncHeader(hdr *Header) {
	if hdr.CommandUUID == "" {
		hdr.CommandUUID = b.CommandUUID
	}
	if hdr.LifecycleState == "" {
		hdr.LifecycleState = b.State
	}
}

func (b TurnBoundBody) syncHeader(hdr *Header) {
	if hdr.TurnID == "" {
		hdr.TurnID = b.TurnID
	}
	if hdr.CommandUUID == "" {
		hdr.CommandUUID = b.CommandUUID
	}
}

func (b ToolCallBody) syncHeader(hdr *Header) {
	if hdr.ToolCallID == "" {
		hdr.ToolCallID = b.ToolCallID
	}
}

func (b ToolUpdateBody) syncHeader(hdr *Header) {
	if hdr.ToolCallID == "" {
		hdr.ToolCallID = b.ToolCallID
	}
	if hdr.TaskID == "" {
		hdr.TaskID = b.BackgroundTaskID
	}
}

func (b ToolResultBody) syncHeader(hdr *Header) {
	if hdr.ToolCallID == "" {
		hdr.ToolCallID = b.ToolCallID
	}
	if hdr.TaskID == "" {
		hdr.TaskID = b.BackgroundTaskID
	}
}

func (b TurnResultBody) syncHeader(hdr *Header) {
	if b.ContextNote {
		hdr.ContextNote = true
	}
	if hdr.LifecycleState == "" {
		hdr.LifecycleState = b.Outcome
	}
}

func (b PermissionRequestBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
	if hdr.ToolCallID == "" {
		hdr.ToolCallID = b.ToolCallID
	}
	if hdr.PromptAgentID == "" {
		hdr.PromptAgentID = b.AgentID
	}
}

func (b ElicitationRequestBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
	if hdr.MCPServer == "" {
		hdr.MCPServer = b.ServerName
	}
	if hdr.PromptAgentID == "" {
		hdr.PromptAgentID = b.AgentID
	}
}

func (b ElicitationCompleteBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
	if hdr.MCPServer == "" {
		hdr.MCPServer = b.ServerName
	}
}

func (b PromptCancelBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
	if hdr.CancelReason == "" {
		hdr.CancelReason = b.Reason
	}
	if hdr.PromptAgentID == "" {
		hdr.PromptAgentID = b.AgentID
	}
}

func (b ControlResponseBody) syncHeader(hdr *Header) {
	if hdr.RequestID == "" {
		hdr.RequestID = b.RequestID
	}
}

func (b TaskStartedBody) syncHeader(hdr *Header) {
	if hdr.TaskID == "" {
		hdr.TaskID = b.TaskID
	}
	if hdr.ToolCallID == "" {
		hdr.ToolCallID = b.ToolUseID
	}
}

func (b TaskProgressBody) syncHeader(hdr *Header) {
	if hdr.TaskID == "" {
		hdr.TaskID = b.TaskID
	}
}

func (b TaskCompletedBody) syncHeader(hdr *Header) {
	if hdr.TaskID == "" {
		hdr.TaskID = b.TaskID
	}
	if hdr.LifecycleState == "" {
		hdr.LifecycleState = b.Status
	}
}

func (b BackgroundTasksChangedBody) syncHeader(hdr *Header) {
	n := len(b.Tasks)
	hdr.TaskCount = &n
}

func (b ConversationResetBody) syncHeader(hdr *Header) {
	if b.NewSessionID != "" {
		hdr.SessionID = b.NewSessionID
	}
}

func syncHeaderFromBody(hdr *Header, body Body) {
	if s, ok := body.(headerSyncer); ok {
		s.syncHeader(hdr)
	}
}

func pickModeLabel(m ModeState) string {
	if m.Canonical != "" {
		return m.Canonical
	}
	return m.Native
}

func decodeBody(kind FrameKind, raw json.RawMessage) (Body, error) {
	switch kind {
	case KindUserPrompt:
		return unmarshalPayload[UserPromptBody](raw)
	case KindBashCommand:
		return unmarshalPayload[BashCommandBody](raw)
	case KindControlRequest:
		return unmarshalPayload[ControlRequestBody](raw)
	case KindPermissionResponse:
		return unmarshalPayload[PermissionResponseBody](raw)
	case KindElicitationResponse:
		return unmarshalPayload[ElicitationResponseBody](raw)
	case KindSessionInit:
		return unmarshalPayload[SessionInitBody](raw)
	case KindConfigOptionsUpdated:
		return unmarshalPayload[ConfigOptionsUpdatedBody](raw)
	case KindStatusUpdate:
		return unmarshalPayload[StatusUpdateBody](raw)
	case KindCommandLifecycle:
		return unmarshalPayload[CommandLifecycleBody](raw)
	case KindTurnBound:
		return unmarshalPayload[TurnBoundBody](raw)
	case KindMessageStart:
		return unmarshalPayload[MessageStartBody](raw)
	case KindContentDelta:
		return unmarshalPayload[ContentDeltaBody](raw)
	case KindContentBlockStop:
		return unmarshalPayload[ContentBlockStopBody](raw)
	case KindAssistantMessage:
		return unmarshalPayload[AssistantMessageBody](raw)
	case KindUserReplay:
		return unmarshalPayload[UserReplayBody](raw)
	case KindToolCall:
		return unmarshalPayload[ToolCallBody](raw)
	case KindToolUpdate:
		return unmarshalPayload[ToolUpdateBody](raw)
	case KindToolResult:
		return unmarshalPayload[ToolResultBody](raw)
	case KindPlanUpdate:
		return unmarshalPayload[PlanUpdateBody](raw)
	case KindUsageUpdate:
		return unmarshalPayload[UsageUpdateBody](raw)
	case KindTurnResult:
		return unmarshalPayload[TurnResultBody](raw)
	case KindPermissionRequest:
		return unmarshalPayload[PermissionRequestBody](raw)
	case KindElicitationRequest:
		return unmarshalPayload[ElicitationRequestBody](raw)
	case KindElicitationComplete:
		return unmarshalPayload[ElicitationCompleteBody](raw)
	case KindPromptCancel:
		return unmarshalPayload[PromptCancelBody](raw)
	case KindControlResponse:
		return unmarshalPayload[ControlResponseBody](raw)
	case KindTaskStarted:
		return unmarshalPayload[TaskStartedBody](raw)
	case KindTaskProgress:
		return unmarshalPayload[TaskProgressBody](raw)
	case KindTaskCompleted:
		return unmarshalPayload[TaskCompletedBody](raw)
	case KindBackgroundTasksChanged:
		return unmarshalPayload[BackgroundTasksChangedBody](raw)
	case KindConversationReset:
		return unmarshalPayload[ConversationResetBody](raw)
	case KindSessionTitleChanged:
		return unmarshalPayload[SessionTitleChangedBody](raw)
	case KindCommandsUpdated:
		return unmarshalPayload[CommandsUpdatedBody](raw)
	case KindCompactBoundary:
		return unmarshalPayload[CompactBoundaryBody](raw)
	case KindNotice:
		return unmarshalPayload[NoticeBody](raw)
	case KindRateLimit:
		return unmarshalPayload[RateLimitBody](raw)
	default:
		return nil, &UnknownKindError{Kind: kind}
	}
}

func unmarshalPayload[T Body](raw json.RawMessage) (Body, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("%w: expected json object", ErrInvalidPayload)
	}
	var v T
	if err := json.Unmarshal(trimmed, &v); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPayload, err)
	}
	return v, nil
}
