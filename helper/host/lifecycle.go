package host

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

// LifecycleKind 是强类型中性总线（bus_protocol: 2）中影响进程与对话生命周期的帧种类。
type LifecycleKind uint8

const (
	LifecycleNone LifecycleKind = iota
	LifecycleInit
	LifecycleSystemStatus
	LifecycleSessionState
	LifecycleTasksChanged
	LifecycleTaskStarted
	LifecycleTaskProgress
	LifecycleElicitationComplete
	LifecycleCommand
	LifecycleResult
	LifecycleControlRequest
	LifecycleControlCancel
	LifecycleConversationReset
	LifecycleAssistant
	LifecycleToolUpdate
	LifecycleUser
)

// LifecycleToolUse 是一次工具调用摘要，用于跟踪后台任务调用与 MCP 服务器映射。
type LifecycleToolUse struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
}

// LifecycleFrame 是单行 bridgeproto v2 总线帧的纯内存生命周期解析结果。
// host.Tracker（托管进程快照）与 helper/conv（实时对话状态机）共用同一解析规则，保证实时消费与交班恢复语义同源。
type LifecycleFrame struct {
	Kind LifecycleKind

	// Harness 是显式工具标识（agy / codex）。
	Harness string
	// SessionID 是这一帧带回的新会话号（session_id 或 conversation_reset 的 new_session_id）。
	SessionID string
	// PermissionMode 是帧头带回的权限模式（session_init、config_options_updated、status_update 等）。
	PermissionMode string

	// CommandUUID 与 State：command_lifecycle（started/completed/cancelled）或 status_update（running/idle/requires_action 等）。
	CommandUUID string
	State       string

	// UserMessageUUIDs：session_init / turn_result / status_update 关联的用户消息 UUID。
	UserMessageUUIDs []string
	// ContextNote 标志该帧属于桥接仅进上下文的旁注帧，不算模型回答轮。
	ContextNote bool

	// 后台任务字段：background_tasks_changed 的任务数与 ID 列表，task_started 的 TaskID/ToolUseID，task_progress 的 TaskID。
	TaskCount int
	TaskID    string
	ToolUseID string
	TaskIDs   []string

	// 待确认交互请求（permission_request / elicitation_request）、撤回（prompt_cancel）与完成（elicitation_complete）。
	RequestID     string
	RequestSub    string
	MCPServerName string
	AgentID       string
	CancelReason  string

	// 工具调用与工具结果摘要。
	ParentToolUseID string
	TimestampMillis int64
	ToolUses        []LifecycleToolUse
	ToolResultIDs   []string
}

// StartsTurn 报告这一帧是否标志一轮回答开始；onlyContextNotes 为真表示该帧只对应仅进上下文的 ! 命令，不算一轮。
func (f LifecycleFrame) StartsTurn(onlyContextNotes bool) bool {
	if onlyContextNotes {
		return false
	}
	switch f.Kind {
	case LifecycleInit:
		return true
	case LifecycleSessionState:
		return f.State == bridgeproto.StatusRunning
	case LifecycleCommand:
		return f.State == bridgeproto.LifecycleStarted
	}
	return false
}

// EndsTurn 报告这一帧是否标志一轮回答结束；onlyContextNotes 为真表示该帧只对应仅进上下文的 ! 命令，不算结束一轮。
func (f LifecycleFrame) EndsTurn(onlyContextNotes bool) bool {
	return f.Kind == LifecycleResult && !onlyContextNotes
}

// IsPromptRequest 报告这一帧是否为需要用户回应的交互请求（permission 或 elicitation）。
func (f LifecycleFrame) IsPromptRequest() bool {
	return f.Kind == LifecycleControlRequest && (f.RequestSub == "permission" || f.RequestSub == "elicitation")
}

// DropsPromptID 返回这一帧按请求号直接收起的待确认请求 ID（prompt_cancel 或 elicitation_complete）。
func (f LifecycleFrame) DropsPromptID() string {
	switch f.Kind {
	case LifecycleControlCancel, LifecycleElicitationComplete:
		return f.RequestID
	}
	return ""
}

// ParseLifecycleFrame 严格按 bridgeproto v2 单遍解码单行总线输出并提取生命周期字段。
// 拒绝一切非 v2 帧（含旧版 v8 stream-json）；高频 content_delta 帧零负载跳过。
// 仅在需要载荷字段的帧类型上直接解码借用载荷，若 payload 解码失败仍回退帧头保留生命周期转换。
func ParseLifecycleFrame(line []byte) (LifecycleFrame, bool) {
	f, body, err := bridgeproto.DecodeHeaderAndBody(line, lifecycleNeedsBody)
	if f.Kind == "" || f.IsHighFrequencyDelta() {
		return LifecycleFrame{}, false
	}
	if err != nil {
		return LifecycleFromFrame(f, nil)
	}
	return LifecycleFromFrame(f, body)
}

func lifecycleNeedsBody(kind bridgeproto.FrameKind) bool {
	switch kind {
	case bridgeproto.KindSessionInit,
		bridgeproto.KindStatusUpdate,
		bridgeproto.KindTurnResult,
		bridgeproto.KindConversationReset,
		bridgeproto.KindBackgroundTasksChanged,
		bridgeproto.KindToolCall,
		bridgeproto.KindToolUpdate,
		bridgeproto.KindAssistantMessage,
		bridgeproto.KindUserReplay:
		return true
	}
	return false
}

// LifecycleFromFrame 从已解码的 bridgeproto v2 帧与载荷中提取生命周期字段，避免调用方重复解析 JSON。
func LifecycleFromFrame(frame bridgeproto.Frame, body bridgeproto.Body) (LifecycleFrame, bool) {
	hdr := frame.Header
	if hdr.IsHighFrequencyDelta() {
		return LifecycleFrame{}, false
	}

	f := LifecycleFrame{
		Harness:         hdr.Harness,
		SessionID:       hdr.SessionID,
		PermissionMode:  hdr.Mode,
		CommandUUID:     hdr.CommandUUID,
		State:           hdr.LifecycleState,
		ContextNote:     hdr.ContextNote,
		TaskID:          hdr.TaskID,
		ToolUseID:       hdr.ToolCallID,
		RequestID:       hdr.RequestID,
		MCPServerName:   hdr.MCPServer,
		AgentID:         hdr.PromptAgentID,
		CancelReason:    hdr.CancelReason,
		ParentToolUseID: hdr.ParentAgentID,
		TimestampMillis: hdr.TimestampMs,
	}

	switch hdr.Kind {
	case bridgeproto.KindSessionInit:
		f.Kind = LifecycleInit
		if b, ok := body.(bridgeproto.SessionInitBody); ok {
			f.UserMessageUUIDs = b.UserMessageUUIDs
			if f.PermissionMode == "" {
				f.PermissionMode = cmp.Or(b.Mode.Canonical, b.Mode.Native)
			}
		}
	case bridgeproto.KindConfigOptionsUpdated:
		f.Kind = LifecycleSystemStatus
	case bridgeproto.KindStatusUpdate:
		if hdr.LifecycleState != "" {
			f.Kind = LifecycleSessionState
		} else {
			f.Kind = LifecycleSystemStatus
		}
		if b, ok := body.(bridgeproto.StatusUpdateBody); ok {
			f.UserMessageUUIDs = b.UserMessageUUIDs
			if f.State == "" && b.Status != "" {
				f.State = b.Status
				f.Kind = LifecycleSessionState
			}
		}
	case bridgeproto.KindCommandLifecycle:
		f.Kind = LifecycleCommand
	case bridgeproto.KindTurnResult:
		f.Kind = LifecycleResult
		if b, ok := body.(bridgeproto.TurnResultBody); ok {
			f.UserMessageUUIDs = b.UserMessageUUIDs
		}
	case bridgeproto.KindPermissionRequest:
		f.Kind = LifecycleControlRequest
		f.RequestSub = "permission"
	case bridgeproto.KindElicitationRequest:
		f.Kind = LifecycleControlRequest
		f.RequestSub = "elicitation"
	case bridgeproto.KindElicitationComplete:
		f.Kind = LifecycleElicitationComplete
	case bridgeproto.KindPromptCancel:
		f.Kind = LifecycleControlCancel
	case bridgeproto.KindConversationReset:
		f.Kind = LifecycleConversationReset
		if f.SessionID == "" {
			if b, ok := body.(bridgeproto.ConversationResetBody); ok {
				f.SessionID = b.NewSessionID
			}
		}
	case bridgeproto.KindBackgroundTasksChanged:
		f.Kind = LifecycleTasksChanged
		if hdr.TaskCount != nil {
			f.TaskCount = *hdr.TaskCount
		}
		if b, ok := body.(bridgeproto.BackgroundTasksChangedBody); ok {
			f.TaskCount = len(b.Tasks)
			ids := make([]string, 0, len(b.Tasks))
			for _, item := range b.Tasks {
				if item.TaskID != "" {
					ids = append(ids, item.TaskID)
				}
			}
			f.TaskIDs = ids
		}
	case bridgeproto.KindTaskStarted:
		f.Kind = LifecycleTaskStarted
	case bridgeproto.KindTaskProgress:
		f.Kind = LifecycleTaskProgress
	case bridgeproto.KindToolCall:
		f.Kind = LifecycleAssistant
		if b, ok := body.(bridgeproto.ToolCallBody); ok {
			f.ToolUses = []LifecycleToolUse{{
				ID:    b.ToolCallID,
				Name:  b.Name,
				Input: cloneRawOrNil(b.RawInput),
			}}
		}
	case bridgeproto.KindToolUpdate:
		f.Kind = LifecycleToolUpdate
		if b, ok := body.(bridgeproto.ToolUpdateBody); ok && b.ToolCallID != "" {
			f.ToolUses = []LifecycleToolUse{{
				ID:    b.ToolCallID,
				Name:  b.Name,
				Input: cloneRawOrNil(b.RawInput),
			}}
		}
	case bridgeproto.KindAssistantMessage:
		f.Kind = LifecycleAssistant
		if b, ok := body.(bridgeproto.AssistantMessageBody); ok {
			for _, blk := range b.Blocks {
				if blk.Type == "tool_use" && blk.ToolID != "" {
					f.ToolUses = append(f.ToolUses, LifecycleToolUse{
						ID:    blk.ToolID,
						Name:  blk.ToolName,
						Input: cloneRawOrNil(blk.Input),
					})
				}
			}
		}
	case bridgeproto.KindToolResult:
		f.Kind = LifecycleUser
		if hdr.ToolCallID != "" {
			f.ToolResultIDs = []string{hdr.ToolCallID}
		}
	case bridgeproto.KindUserReplay:
		f.Kind = LifecycleUser
		if b, ok := body.(bridgeproto.UserReplayBody); ok {
			for _, blk := range b.Blocks {
				if blk.Type == "tool_result" && blk.ToolID != "" {
					f.ToolResultIDs = append(f.ToolResultIDs, blk.ToolID)
				}
			}
		}
	}

	if f.Kind == LifecycleNone && f.SessionID == "" && f.PermissionMode == "" {
		return LifecycleFrame{}, false
	}
	return f, true
}

func mcpServerPrefix(server string) string {
	return strings.Map(func(c rune) rune {
		if c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return c
		}
		return '_'
	}, server)
}

func cloneRawOrNil(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	return cloneRaw(b)
}
