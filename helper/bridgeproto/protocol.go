// Package bridgeproto 定义 Zeta 强类型中性 NDJSON 总线协议（bus_protocol: 2）。
//
// 本包仅依赖 Go 标准库，零依赖具体 CLI 桥接、存储或迁移实现，供 agybridge、codexbridge、
// host 与 conv 共同使用：
//   - 每条 NDJSON 帧都包含可直接被 host.Tracker 快速观测的扁平 Header，以及强类型 Payload；
//   - 强制携带 bus_protocol: 2 与显式 harness（无空值回退）；
//   - 无损承载 Antigravity（ACP）全部 7 项原生能力及 Codex 全部事件与审批/控制语义；
//   - 支持 out.jsonl 持久化写入、按序号续接以及崩溃截断尾行恢复。
package bridgeproto

import (
	"errors"
	"fmt"
	"strings"
)

// ProtocolVersion 是当前强类型中性总线协议版本号（写入每帧的 bus_protocol 字段）。
const ProtocolVersion = 2

// 显式工具标识（无空值回退）。
const (
	HarnessAgy   = "agy"
	HarnessCodex = "codex"
)

// Direction 标识总线帧的流向：入站（host/conv -> bridge）或出站（bridge -> host/conv）。
type Direction string

const (
	DirIn  Direction = "in"
	DirOut Direction = "out"
)

// FrameKind 是总线帧的强类型种类判别符。
type FrameKind string

// 入站帧（host/conv -> bridge）。
const (
	KindUserPrompt          FrameKind = "user_prompt"
	KindBashCommand         FrameKind = "bash_command"
	KindControlRequest      FrameKind = "control_request"
	KindPermissionResponse  FrameKind = "permission_response"
	KindElicitationResponse FrameKind = "elicitation_response"
)

// 出站帧（bridge -> host/conv）。
const (
	KindSessionInit            FrameKind = "session_init"
	KindConfigOptionsUpdated   FrameKind = "config_options_updated"
	KindStatusUpdate           FrameKind = "status_update"
	KindCommandLifecycle       FrameKind = "command_lifecycle"
	KindTurnBound              FrameKind = "turn_bound"
	KindMessageStart           FrameKind = "message_start"
	KindContentDelta           FrameKind = "content_delta"
	KindContentBlockStop       FrameKind = "content_block_stop"
	KindAssistantMessage       FrameKind = "assistant_message"
	KindUserReplay             FrameKind = "user_replay"
	KindToolCall               FrameKind = "tool_call"
	KindToolUpdate             FrameKind = "tool_update"
	KindToolResult             FrameKind = "tool_result"
	KindPlanUpdate             FrameKind = "plan_update"
	KindUsageUpdate            FrameKind = "usage_update"
	KindTurnResult             FrameKind = "turn_result"
	KindPermissionRequest      FrameKind = "permission_request"
	KindElicitationRequest     FrameKind = "elicitation_request"
	KindElicitationComplete    FrameKind = "elicitation_complete"
	KindPromptCancel           FrameKind = "prompt_cancel"
	KindControlResponse        FrameKind = "control_response"
	KindTaskStarted            FrameKind = "task_started"
	KindTaskProgress           FrameKind = "task_progress"
	KindTaskCompleted          FrameKind = "task_completed"
	KindBackgroundTasksChanged FrameKind = "background_tasks_changed"
	KindConversationReset      FrameKind = "conversation_reset"
	KindSessionTitleChanged    FrameKind = "session_title_changed"
	KindCommandsUpdated        FrameKind = "commands_updated"
	KindCompactBoundary        FrameKind = "compact_boundary"
	KindNotice                 FrameKind = "notice"
	KindRateLimit              FrameKind = "rate_limit"
)

// 协议校验与编解码哨兵错误。
var (
	ErrInvalidJSON         = errors.New("bridgeproto: invalid json")
	ErrUnsupportedProtocol = errors.New("bridgeproto: unsupported bus_protocol")
	ErrMissingHarness      = errors.New("bridgeproto: missing harness")
	ErrInvalidHarness      = errors.New("bridgeproto: invalid harness")
	ErrMissingKind         = errors.New("bridgeproto: missing kind")
	ErrUnknownFrameKind    = errors.New("bridgeproto: unknown frame kind")
	ErrInvalidPayload      = errors.New("bridgeproto: invalid payload")
	ErrNilBody             = errors.New("bridgeproto: nil frame body")
	ErrKindMismatch        = errors.New("bridgeproto: header kind does not match body")
)

// UnknownKindError 在解码器遇到未登记的 FrameKind 时返回，支持 errors.Is(err, ErrUnknownFrameKind)。
type UnknownKindError struct {
	Kind FrameKind
}

func (e *UnknownKindError) Error() string {
	return fmt.Sprintf("%v: %q", ErrUnknownFrameKind, e.Kind)
}

func (e *UnknownKindError) Unwrap() error {
	return ErrUnknownFrameKind
}

// ValidateHarness 严格校验 harness 字段；空值或未知工具直接报错，不做静默回退。
func ValidateHarness(harness string) error {
	if strings.TrimSpace(harness) == "" {
		return ErrMissingHarness
	}
	switch harness {
	case HarnessAgy, HarnessCodex:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidHarness, harness)
	}
}

// Header 是每条 NDJSON 总线帧的顶层扁平帧头。
// host.Tracker 可通过 ParseHeader 直接观测会话号、忙闲边界、模式、待确认请求与后台任务计数，
// 无需解码大体积 Payload（如 diff、图片、流式正文）。
type Header struct {
	BusProtocol   int       `json:"bus_protocol"`
	Harness       string    `json:"harness"`
	Direction     Direction `json:"dir,omitempty"`
	Seq           uint64    `json:"seq,omitempty"`
	TimestampMs   int64     `json:"ts_ms,omitempty"`
	SessionID     string    `json:"session_id,omitempty"`
	TurnID        string    `json:"turn_id,omitempty"`
	ParentAgentID string    `json:"parent_agent_id,omitempty"`
	Kind          FrameKind `json:"kind"`

	// 以下为同步自 Payload 的轻量观测摘要，供 host.Tracker 零开销读取。
	RequestID      string `json:"request_id,omitempty"`
	CommandUUID    string `json:"command_uuid,omitempty"`
	LifecycleState string `json:"lifecycle_state,omitempty"`
	ContextNote    bool   `json:"context_note,omitempty"`
	Mode           string `json:"mode,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	ToolCallID     string `json:"tool_call_id,omitempty"`
	TaskCount      *int   `json:"task_count,omitempty"`
	CancelReason   string `json:"cancel_reason,omitempty"`
	PromptAgentID  string `json:"prompt_agent_id,omitempty"`
	MCPServer      string `json:"mcp_server,omitempty"`
}

// Validate 校验帧头必需字段（bus_protocol == 2、显式合法 harness 与非空 kind）。
func (h Header) Validate() error {
	if h.BusProtocol != ProtocolVersion {
		return fmt.Errorf("%w: got %d, want %d", ErrUnsupportedProtocol, h.BusProtocol, ProtocolVersion)
	}
	if err := ValidateHarness(h.Harness); err != nil {
		return err
	}
	if h.Kind == "" {
		return ErrMissingKind
	}
	return nil
}

// IsHighFrequencyDelta 报告该帧是否为高频增量帧，host.Tracker 可直接跳过。
func (h Header) IsHighFrequencyDelta() bool {
	return h.Kind == KindContentDelta
}

// StartsTurn 报告该帧是否标志一轮回答开始；旁注帧（ContextNote）不算一轮。
func (h Header) StartsTurn() bool {
	if h.ContextNote {
		return false
	}
	switch h.Kind {
	case KindSessionInit:
		return true
	case KindCommandLifecycle:
		return h.LifecycleState == LifecycleStarted
	case KindStatusUpdate:
		return h.LifecycleState == StatusRunning
	default:
		return false
	}
}

// EndsTurn 报告该帧是否标志一轮回答结束；旁注帧（ContextNote）不算结束一轮。
func (h Header) EndsTurn() bool {
	return h.Kind == KindTurnResult && !h.ContextNote
}

// IsPromptRequest 报告该帧是否为需要用户回应的交互确认帧（权限审批或表单/URL 征询）。
func (h Header) IsPromptRequest() bool {
	return h.Kind == KindPermissionRequest || h.Kind == KindElicitationRequest
}

// DropsPromptID 返回该帧按请求号直接撤回或完成的确认请求 ID。
func (h Header) DropsPromptID() string {
	switch h.Kind {
	case KindPromptCancel, KindElicitationComplete:
		return h.RequestID
	default:
		return ""
	}
}

// ACPModeToCanonical 将 ACP 原生模式名无损映射为 Zeta 规范模式名。
// 已知映射：accept-edits -> acceptEdits；其余已知或未来新增的原生模式原样保留，不丢失。
func ACPModeToCanonical(native string) string {
	switch strings.TrimSpace(native) {
	case "accept-edits":
		return "acceptEdits"
	default:
		return strings.TrimSpace(native)
	}
}

// CanonicalModeToACP 将 Zeta 规范模式名无损映射回 ACP 原生模式名。
// 空串映射为 "default"，"acceptEdits" 映射为 "accept-edits"，其余模式名原样透传。
func CanonicalModeToACP(canonical string) string {
	switch strings.TrimSpace(canonical) {
	case "":
		return "default"
	case "acceptEdits":
		return "accept-edits"
	default:
		return strings.TrimSpace(canonical)
	}
}
