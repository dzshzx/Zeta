// Package fastgui implements Zeta's standalone, pure-stdlib fast-GUI execution engine
// for OpenAI-compatible vision-language models driving Android MCP phone tools.
package fastgui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// Role constants for OpenAI-compatible chat messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// DisplayMode controls whether the default system prompt targets Zeta's background
// virtual display (DisplayAuto, production default) or foreground physical screen (DisplayMain).
type DisplayMode string

const (
	DisplayAuto DisplayMode = "auto"
	DisplayMain DisplayMode = "main"
)

// Default tuning constants locked by controlled ablation and red-team audits.
const (
	DefaultMaxTurns               = 45
	DefaultCompactTrigger         = 12
	DefaultKeepLastImages         = 3
	DefaultKeepLastReasoning      = 6
	DefaultMinReasoningPruneChars = 6000
	DefaultMaxImageEdge           = 1056
	DefaultMaxTokens              = 8192
	DefaultRequestTimeout         = 120 * time.Second
	DefaultToolTimeout            = 30 * time.Second
	DefaultMaxToolTimeout         = 90 * time.Second
	DefaultMaxConsecutiveTimeouts = 2
	DefaultReleaseTimeout         = 5 * time.Second
)

// Sentinel errors returned by fastgui components.
var (
	ErrEmptyConfig   = errors.New("fastgui: missing required client configuration")
	ErrBridgeTimeout = errors.New("fastgui: consecutive MCP tool timeouts exceeded threshold")
)

// APIStatusError represents a non-2xx HTTP response from the model endpoint with secrets redacted.
type APIStatusError struct {
	StatusCode int
	Body       string
}

func (e *APIStatusError) Error() string {
	return "fastgui: HTTP " + strconv.Itoa(e.StatusCode) + ": " + e.Body
}

// ToolDef describes an MCP phone tool exposed by Android.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// ContentBlock represents one text or base64 image block returned by an MCP tool.
type ContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

// ToolResult is the normalized output of a single MCP tools/call invocation.
type ToolResult struct {
	Blocks  []ContentBlock `json:"content,omitempty"`
	IsError bool           `json:"isError,omitempty"`
}

// MCPCaller abstracts Zeta's phone MCP transport (local abstract socket, bridge, or test fake).
type MCPCaller interface {
	ListTools(ctx context.Context) ([]ToolDef, error)
	CallTool(ctx context.Context, name string, args map[string]any) (ToolResult, error)
}

// OpenAITool is the OpenAI-compatible function tool wrapper.
type OpenAITool struct {
	Type     string             `json:"type"`
	Function OpenAIToolFunction `json:"function"`
}

// OpenAIToolFunction describes one callable tool in an OpenAI chat request.
type OpenAIToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters"`
}

// ImageURL represents an OpenAI multimodal image_url content payload.
type ImageURL struct {
	URL string `json:"url"`
}

// ContentPart represents a text or image_url segment inside a multimodal message.
type ContentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ToolCall represents a single model-emitted function call.
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction carries the tool name and raw JSON arguments string.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Message is one chat message serialized to an OpenAI-compatible endpoint.
// When Parts is non-empty, Parts is marshaled as the JSON "content" array; otherwise Content string is marshaled.
type Message struct {
	Role             string        `json:"role"`
	Content          string        `json:"-"`
	Parts            []ContentPart `json:"-"`
	ReasoningContent string        `json:"reasoning_content,omitempty"`
	ToolCalls        []ToolCall    `json:"tool_calls,omitempty"`
	ToolCallID       string        `json:"tool_call_id,omitempty"`
}

// MarshalJSON encodes Message using OpenAI's polymorphic "content" field.
func (m Message) MarshalJSON() ([]byte, error) {
	wire := struct {
		Role             string     `json:"role"`
		Content          any        `json:"content"`
		ReasoningContent string     `json:"reasoning_content,omitempty"`
		ToolCalls        []ToolCall `json:"tool_calls,omitempty"`
		ToolCallID       string     `json:"tool_call_id,omitempty"`
	}{
		Role:             m.Role,
		ReasoningContent: m.ReasoningContent,
		ToolCalls:        m.ToolCalls,
		ToolCallID:       m.ToolCallID,
	}
	if len(m.Parts) > 0 {
		wire.Content = m.Parts
	} else {
		wire.Content = m.Content
	}
	return json.Marshal(wire)
}

// UnmarshalJSON decodes either string or array forms of OpenAI's "content" field.
func (m *Message) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	var wire struct {
		Role             string          `json:"role"`
		Content          json.RawMessage `json:"content"`
		ReasoningContent string          `json:"reasoning_content,omitempty"`
		ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`
		ToolCallID       string          `json:"tool_call_id,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	var content string
	var parts []ContentPart
	trimmed := bytes.TrimSpace(wire.Content)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if trimmed[0] == '[' {
			if err := json.Unmarshal(trimmed, &parts); err != nil {
				return err
			}
		} else {
			if err := json.Unmarshal(trimmed, &content); err != nil {
				return err
			}
		}
	}
	m.Role = wire.Role
	m.ReasoningContent = wire.ReasoningContent
	m.ToolCalls = wire.ToolCalls
	m.ToolCallID = wire.ToolCallID
	m.Content = content
	m.Parts = parts
	return nil
}

// TokenUsage aggregates prompt, cached, completion, and reasoning token counts.
type TokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CachedTokens     int `json:"cached_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens"`
}

func (u *TokenUsage) add(o TokenUsage) {
	u.PromptTokens += o.PromptTokens
	u.CachedTokens += o.CachedTokens
	u.CompletionTokens += o.CompletionTokens
	u.ReasoningTokens += o.ReasoningTokens
}

// GuardKind identifies the category of a LoopGuard intervention.
type GuardKind string

const (
	GuardANRDialog         GuardKind = "anr_dialog"
	GuardBlackScreen       GuardKind = "black_screen"
	GuardRepeatOrUnchanged GuardKind = "repeat_or_unchanged"
	GuardRepeatAction      GuardKind = "repeat_action"
	GuardOscillation       GuardKind = "oscillation"
	GuardWaitLoop          GuardKind = "wait_loop"
)

// GuardAlert describes a detected stuck or unhealthy GUI state.
type GuardAlert struct {
	Turn    int       `json:"turn"`
	Kind    GuardKind `json:"kind"`
	Message string    `json:"message"`
}

// StepEvent reports per-turn telemetry to optional observers.
type StepEvent struct {
	Turn          int           `json:"turn"`
	ToolName      string        `json:"tool_name,omitempty"`
	ModelDuration time.Duration `json:"model_duration"`
	ToolDuration  time.Duration `json:"tool_duration"`
	IsError       bool          `json:"is_error,omitempty"`
	ImageBytes    int           `json:"image_bytes,omitempty"`
	Guard         *GuardAlert   `json:"guard,omitempty"`
}

// Config configures Executor behavior. Zero values select locked production defaults.
type Config struct {
	DisplayMode            DisplayMode
	SystemPrompt           string
	MaxTurns               int
	CompactTrigger         int
	KeepLastImages         int
	KeepLastReasoning      int
	MinReasoningPruneChars int
	MaxImageEdge           int
	ToolTimeout            time.Duration
	MaxToolTimeout         time.Duration
	MaxConsecutiveTimeouts int
	ReleaseTimeout         time.Duration
	AllowAllTools          bool
	AllowTools             []string
	KeepReasoning          bool
	DisableLoopGuard       bool
	OnStep                 func(StepEvent)
}

func (c Config) withDefaults() Config {
	if c.DisplayMode == "" {
		c.DisplayMode = DisplayAuto
	}
	if c.MaxTurns <= 0 {
		c.MaxTurns = DefaultMaxTurns
	}
	if c.CompactTrigger <= 0 {
		c.CompactTrigger = DefaultCompactTrigger
	}
	if c.KeepLastImages <= 0 {
		c.KeepLastImages = DefaultKeepLastImages
	}
	if c.KeepLastReasoning <= 0 {
		c.KeepLastReasoning = DefaultKeepLastReasoning
	}
	if c.MinReasoningPruneChars <= 0 {
		c.MinReasoningPruneChars = DefaultMinReasoningPruneChars
	}
	if c.MaxImageEdge <= 0 {
		c.MaxImageEdge = DefaultMaxImageEdge
	}
	if c.ToolTimeout <= 0 {
		c.ToolTimeout = DefaultToolTimeout
	}
	if c.MaxToolTimeout <= 0 {
		c.MaxToolTimeout = DefaultMaxToolTimeout
	}
	if c.MaxToolTimeout < c.ToolTimeout {
		c.MaxToolTimeout = c.ToolTimeout
	}
	if c.MaxConsecutiveTimeouts <= 0 {
		c.MaxConsecutiveTimeouts = DefaultMaxConsecutiveTimeouts
	}
	if c.ReleaseTimeout <= 0 {
		c.ReleaseTimeout = DefaultReleaseTimeout
	}
	return c
}

// RunResult summarizes a completed Executor.Run invocation.
type RunResult struct {
	Reply               string        `json:"reply"`
	Turns               int           `json:"turns"`
	HitMaxTurns         bool          `json:"hit_max_turns"`
	ReleasedGUI         bool          `json:"released_gui"`
	ToolCalls           int           `json:"tool_calls"`
	ToolErrors          int           `json:"tool_errors"`
	GuardTriggers       []GuardAlert  `json:"guard_triggers,omitempty"`
	BlackFrameTurns     []int         `json:"black_frame_turns,omitempty"`
	ANRDialogTurns      []int         `json:"anr_dialog_turns,omitempty"`
	ImagePruneTurns     []int         `json:"image_prune_turns,omitempty"`
	ReasoningPruneTurns []int         `json:"reasoning_prune_turns,omitempty"`
	Usage               TokenUsage    `json:"usage"`
	ModelDuration       time.Duration `json:"model_duration"`
	ToolDuration        time.Duration `json:"tool_duration"`
	WallDuration        time.Duration `json:"wall_duration"`
	Steps               []StepEvent   `json:"steps,omitempty"`
}
