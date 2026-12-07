package host

import (
	"bytes"
	"cmp"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

// LifecycleKind 是 CLI 输出（stream-json）中影响进程与对话生命周期的帧种类。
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
	LifecycleUser
)

// LifecycleToolUse 是 assistant 消息里的一次工具调用，用于跟踪后台任务调用与 MCP 服务器映射。
type LifecycleToolUse struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
}

// LifecycleFrame 是单行 CLI stream-json 的纯内存生命周期解析结果。
// host.Tracker（托管进程快照）与 helper/conv（实时对话状态机）共用同一解析规则，保证实时消费与交班 Adopt 恢复语义同源。
type LifecycleFrame struct {
	Kind LifecycleKind

	// SessionID 是这一帧带回的新会话号（普通帧的 session_id，或 conversation_reset 的 new_conversation_id）。
	SessionID string
	// PermissionMode 是 system 帧带回的权限模式（init、status 等）。
	PermissionMode string

	// CommandUUID 与 State：command_lifecycle（started/completed/cancelled）或 system/session_state_changed（running/idle/requires_action）。
	CommandUUID string
	State       string

	// UserMessageUUIDs：init / result / session_state_changed 关联的用户消息 UUID（用于识别仅进上下文的 ! 命令）。
	UserMessageUUIDs []string
	// ContextNote 标志该 init / result 属于桥接仅进上下文的旁注帧（shouldQuery=false），不算模型回答轮。
	ContextNote bool

	// 后台任务字段：background_tasks_changed 的任务数与 ID 列表，task_started 的 TaskID/ToolUseID，task_progress 的 TaskID。
	TaskCount int
	TaskID    string
	ToolUseID string
	TaskIDs   []string

	// 待确认控制请求（control_request 的 can_use_tool / elicitation）、撤回（control_cancel_request）与完成（elicitation_complete）。
	RequestID     string
	RequestSub    string
	MCPServerName string
	AgentID       string
	CancelReason  string

	// assistant / user 消息里与生命周期相关的摘要。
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
		return f.State == "running"
	case LifecycleCommand:
		return f.State == "started"
	}
	return false
}

// EndsTurn 报告这一帧是否标志一轮回答结束；onlyContextNotes 为真表示仅进上下文的 ! 命令，不算结束一轮。
func (f LifecycleFrame) EndsTurn(onlyContextNotes bool) bool {
	return f.Kind == LifecycleResult && !onlyContextNotes
}

// IsPromptRequest 报告这一帧是否为需要用户回应的控制请求（can_use_tool 或 elicitation）。
func (f LifecycleFrame) IsPromptRequest() bool {
	return f.Kind == LifecycleControlRequest && (f.RequestSub == "can_use_tool" || f.RequestSub == "elicitation")
}

// DropsPromptID 返回这一帧按请求号直接收起的待确认请求 ID（control_cancel_request 或 elicitation_complete）。
func (f LifecycleFrame) DropsPromptID() string {
	switch f.Kind {
	case LifecycleControlCancel, LifecycleElicitationComplete:
		return f.RequestID
	}
	return ""
}

type rawLifecycleLine struct {
	Type              string               `json:"type"`
	Subtype           string               `json:"subtype"`
	SessionID         string               `json:"session_id"`
	NewConversationID string               `json:"new_conversation_id"`
	PermissionMode    string               `json:"permissionMode"`
	CommandUUID       string               `json:"command_uuid"`
	State             string               `json:"state"`
	UserMessageUUIDs  []string             `json:"user_message_uuids"`
	ContextNote       bool                 `json:"zeta_context_note"`
	TaskID            string               `json:"task_id"`
	ToolUseID         string               `json:"tool_use_id"`
	Tasks             []json.RawMessage    `json:"tasks"`
	RequestID         string               `json:"request_id"`
	Reason            string               `json:"reason"`
	ElicitationID     string               `json:"elicitation_id"`
	MCPServerName     string               `json:"mcp_server_name"`
	Request           json.RawMessage      `json:"request"`
	ParentToolUseID   string               `json:"parent_tool_use_id"`
	Timestamp         any                  `json:"timestamp"`
	Message           *rawLifecycleMessage `json:"message"`
}

type rawLifecycleMessage struct {
	Content json.RawMessage `json:"content"`
}

type rawLifecycleBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
}

type rawLifecycleControlReq struct {
	Subtype       string `json:"subtype"`
	ToolUseID     string `json:"tool_use_id"`
	MCPServerName string `json:"mcp_server_name"`
	AgentID       string `json:"agent_id"`
}

// ParseLifecycleFrame 纯内存解析单行 stream-json 中的生命周期字段。
// 高频 stream_event 行在前缀阶段即快速跳过；非 JSON 对象或不含生命周期信息的行返回 false。
func ParseLifecycleFrame(line []byte) (LifecycleFrame, bool) {
	if isStreamEventPrefix(line) {
		return LifecycleFrame{}, false
	}
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return LifecycleFrame{}, false
	}
	var raw rawLifecycleLine
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return LifecycleFrame{}, false
	}
	f := LifecycleFrame{SessionID: raw.SessionID, ContextNote: raw.ContextNote}
	switch raw.Type {
	case "system":
		parseSystemLifecycle(&f, &raw)
	case "command_lifecycle":
		f.Kind = LifecycleCommand
		f.CommandUUID = raw.CommandUUID
		f.State = raw.State
	case "result":
		f.Kind = LifecycleResult
		f.UserMessageUUIDs = raw.UserMessageUUIDs
	case "control_request":
		parseControlRequestLifecycle(&f, &raw)
	case "control_cancel_request":
		f.Kind = LifecycleControlCancel
		f.RequestID = raw.RequestID
		f.CancelReason = raw.Reason
	case "conversation_reset":
		f.Kind = LifecycleConversationReset
		f.SessionID = cmp.Or(raw.NewConversationID, raw.SessionID)
	case "assistant":
		f.Kind = LifecycleAssistant
		parseMessageLifecycle(&f, &raw, true)
	case "user":
		f.Kind = LifecycleUser
		parseMessageLifecycle(&f, &raw, false)
	}
	if f.Kind == LifecycleNone && f.SessionID == "" && f.PermissionMode == "" {
		return LifecycleFrame{}, false
	}
	return f, true
}

func parseSystemLifecycle(f *LifecycleFrame, raw *rawLifecycleLine) {
	f.PermissionMode = raw.PermissionMode
	switch raw.Subtype {
	case "init":
		f.Kind = LifecycleInit
		f.UserMessageUUIDs = raw.UserMessageUUIDs
	case "status":
		f.Kind = LifecycleSystemStatus
	case "session_state_changed":
		f.Kind = LifecycleSessionState
		f.State = raw.State
		f.UserMessageUUIDs = raw.UserMessageUUIDs
	case "background_tasks_changed":
		f.Kind = LifecycleTasksChanged
		f.TaskCount = len(raw.Tasks)
		f.TaskIDs = extractTaskIDs(raw.Tasks)
	case "task_started":
		f.Kind = LifecycleTaskStarted
		f.TaskID = raw.TaskID
		f.ToolUseID = raw.ToolUseID
	case "task_progress":
		f.Kind = LifecycleTaskProgress
		f.TaskID = raw.TaskID
	case "elicitation_complete":
		f.Kind = LifecycleElicitationComplete
		f.RequestID = raw.ElicitationID
		f.MCPServerName = raw.MCPServerName
	}
}

func parseControlRequestLifecycle(f *LifecycleFrame, raw *rawLifecycleLine) {
	f.Kind = LifecycleControlRequest
	f.RequestID = raw.RequestID
	var req rawLifecycleControlReq
	if len(raw.Request) > 0 && json.Unmarshal(raw.Request, &req) == nil {
		f.RequestSub = req.Subtype
		f.ToolUseID = req.ToolUseID
		f.MCPServerName = req.MCPServerName
		f.AgentID = req.AgentID
	}
}

func parseMessageLifecycle(f *LifecycleFrame, raw *rawLifecycleLine, assistant bool) {
	f.ParentToolUseID = raw.ParentToolUseID
	if ms, ok := parseEpochMillis(raw.Timestamp); ok && ms != 0 {
		f.TimestampMillis = ms
	}
	if raw.Message == nil {
		return
	}
	content := bytes.TrimSpace(raw.Message.Content)
	if len(content) == 0 || content[0] != '[' {
		return
	}
	var blocks []rawLifecycleBlock
	if json.Unmarshal(content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if assistant && b.Type == "tool_use" {
			f.ToolUses = append(f.ToolUses, LifecycleToolUse{ID: b.ID, Name: b.Name, Input: cloneRawOrNil(b.Input)})
		} else if !assistant && b.Type == "tool_result" && b.ToolUseID != "" {
			f.ToolResultIDs = append(f.ToolResultIDs, b.ToolUseID)
		}
	}
}

func extractTaskIDs(items []json.RawMessage) []string {
	ids := make([]string, 0, len(items))
	for _, raw := range items {
		var item struct {
			TaskID string `json:"task_id"`
		}
		if json.Unmarshal(raw, &item) == nil && item.TaskID != "" {
			ids = append(ids, item.TaskID)
		}
	}
	return ids
}

func isStreamEventPrefix(line []byte) bool {
	i := 0
	for k := 0; k < 40 && i < len(line); k++ {
		if line[i] < utf8.RuneSelf {
			i++
			continue
		}
		_, size := utf8.DecodeRune(line[i:])
		i += size
	}
	return bytes.Contains(line[:i], []byte(`"stream_event"`))
}

func mcpServerPrefix(server string) string {
	return strings.Map(func(c rune) rune {
		if c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return c
		}
		return '_'
	}, server)
}

func parseEpochMillis(v any) (int64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	s = strings.ReplaceAll(s, "Z", "+00:00")
	for _, layout := range []string{"2006-01-02T15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999Z07:00"} {
		if tm, err := time.Parse(layout, s); err == nil {
			return tm.UnixMilli(), true
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		if tm, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return tm.UnixMilli(), true
		}
	}
	return 0, false
}

func cloneRawOrNil(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	return cloneRaw(b)
}
