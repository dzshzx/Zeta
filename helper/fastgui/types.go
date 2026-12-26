// Package fastgui implements Zeta's standalone, pure-stdlib fast-GUI execution engine
// for OpenAI-compatible vision-language models driving Android MCP phone tools.
package fastgui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/openaiclient"
)

// Role constants for OpenAI-compatible chat messages.
const (
	RoleSystem    = openaiclient.RoleSystem
	RoleUser      = openaiclient.RoleUser
	RoleAssistant = openaiclient.RoleAssistant
	RoleTool      = openaiclient.RoleTool
)

// DisplayMode controls whether the default system prompt targets Zeta's background
// virtual display (DisplayAuto, production default) or foreground physical screen (DisplayMain).
type DisplayMode string

const (
	DisplayAuto DisplayMode = "auto"
	DisplayMain DisplayMode = "main"
)

// RunStatus identifies the terminal outcome of an Executor.Run or Service.Run invocation.
type RunStatus string

const (
	StatusCompleted RunStatus = "completed"
	StatusNeedsUser RunStatus = "needs_user"
	StatusBlocked   RunStatus = "blocked"
	StatusMaxTurns  RunStatus = "max_turns"
	StatusCancelled RunStatus = "cancelled"
	StatusError     RunStatus = "error"
)

// Default tuning constants locked by controlled ablation and red-team audits.
const (
	DefaultMaxTurns                    = 45
	DefaultCompactTrigger              = 12
	DefaultKeepLastImages              = 3
	DefaultTreeCompactTrigger          = 10
	DefaultKeepLastTrees               = 3
	DefaultKeepLastReasoning           = 6
	DefaultMinReasoningPruneChars      = 6000
	DefaultMaxImageEdge                = 1056
	DefaultMaxTokens                   = openaiclient.DefaultMaxTokens
	DefaultRequestTimeout              = openaiclient.DefaultRequestTimeout
	DefaultFastGUIRequestTimeout       = 60 * time.Second
	DefaultFastGUIHighReasoningTimeout = 90 * time.Second
	DefaultProbeTimeout                = 40 * time.Second
	DefaultProbeMaxTokens              = 1024
	DefaultToolTimeout                 = 30 * time.Second
	DefaultMaxToolTimeout              = 90 * time.Second
	DefaultMaxConsecutiveTimeouts      = 2
	DefaultReleaseTimeout              = 5 * time.Second
	DefaultFailoverCooldown            = 15 * time.Minute
)

// Sentinel errors returned by fastgui components.
var (
	ErrEmptyConfig     = openaiclient.ErrEmptyConfig
	ErrBridgeTimeout   = errors.New("fastgui: consecutive MCP tool timeouts exceeded threshold")
	ErrServiceDrained  = errors.New("fastgui: service is shutting down")
	ErrServiceDisabled = errors.New("fastgui: service is disabled")
	ErrNotConfigured   = errors.New("fastgui: active endpoint is not configured")
)

type turnContextKey struct{}
type internalCleanupKey struct{}

// TurnFromContext returns the 1-based model turn injected by Executor.Run into
// MCPCaller.CallTool contexts, or 0 if not present.
func TurnFromContext(ctx context.Context) int {
	if ctx == nil {
		return 0
	}
	if turn, ok := ctx.Value(turnContextKey{}).(int); ok && turn > 0 {
		return turn
	}
	return 0
}

func withTurn(ctx context.Context, turn int) context.Context {
	if turn <= 0 {
		return ctx
	}
	return context.WithValue(ctx, turnContextKey{}, turn)
}

// IsInternalCleanup reports whether ctx belongs to Executor's trusted internal cleanup
// path (stopping active screen_record or fallback release_gui).
func IsInternalCleanup(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(internalCleanupKey{}).(bool)
	return v
}

func withInternalCleanup(ctx context.Context) context.Context {
	return context.WithValue(ctx, internalCleanupKey{}, true)
}

// DefaultKeepReasoning returns whether historical reasoning_content should be preserved
// by default for the given reasoningEffort setting (enabled unless explicitly "none").
func DefaultKeepReasoning(reasoningEffort string) bool {
	return !strings.EqualFold(strings.TrimSpace(reasoningEffort), "none")
}

// APIStatusError represents a non-2xx HTTP response from the model endpoint with secrets redacted.
type APIStatusError = openaiclient.APIStatusError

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
type OpenAITool = openaiclient.OpenAITool

// OpenAIToolFunction describes one callable tool in an OpenAI chat request.
type OpenAIToolFunction = openaiclient.OpenAIToolFunction

// ImageURL represents an OpenAI multimodal image_url content payload.
type ImageURL = openaiclient.ImageURL

// ContentPart represents a text or image_url segment inside a multimodal message.
type ContentPart = openaiclient.ContentPart

// ToolCall represents a single model-emitted function call.
type ToolCall = openaiclient.ToolCall

// ToolCallFunction carries the tool name and raw JSON arguments string.
type ToolCallFunction = openaiclient.ToolCallFunction

// Message is one chat message serialized to an OpenAI-compatible endpoint.
type Message = openaiclient.Message

// TokenUsage aggregates prompt, cached, completion, and reasoning token counts.
type TokenUsage = openaiclient.TokenUsage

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
	ExtraTools             []string
	SkipReleaseOnSuccess   bool
	// KeepReasoning controls whether assistant reasoning_content is retained across turns.
	// When nil, defaults to DefaultKeepReasoning(client.ReasoningEffort()) (true unless "none").
	KeepReasoning         *bool
	DisableLoopGuard      bool
	EndpointName          string
	StandbyCount          int
	ReturnFinalScreenshot bool
	OnPhase               func(turn, maxTurns int, phase, detail string)
	OnStep                func(StepEvent)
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
	if c.StandbyCount < 0 {
		c.StandbyCount = 0
	}
	c.EndpointName = strings.TrimSpace(c.EndpointName)
	return c
}

// RunResult summarizes a completed Executor.Run or Service.Run invocation.
type RunResult struct {
	Status              RunStatus     `json:"status"`
	EndpointID          string        `json:"endpoint_id,omitempty"`
	EndpointName        string        `json:"endpoint_name,omitempty"`
	FailoverFrom        string        `json:"failover_from,omitempty"`
	FailoverReason      string        `json:"failover_reason,omitempty"`
	Reply               string        `json:"reply"`
	LastObservation     string        `json:"last_observation,omitempty"`
	FinalScreenshot     *ContentBlock `json:"final_screenshot,omitempty"`
	Warnings            []string      `json:"warnings,omitempty"`
	Error               string        `json:"error,omitempty"`
	Turns               int           `json:"turns"`
	HitMaxTurns         bool          `json:"hit_max_turns"`
	ReleasedGUI         bool          `json:"released_gui"`
	ToolCalls           int           `json:"tool_calls"`
	ToolErrors          int           `json:"tool_errors"`
	GuardTriggers       []GuardAlert  `json:"guard_triggers,omitempty"`
	BlackFrameTurns     []int         `json:"black_frame_turns,omitempty"`
	ANRDialogTurns      []int         `json:"anr_dialog_turns,omitempty"`
	ImagePruneTurns     []int         `json:"image_prune_turns,omitempty"`
	TreePruneTurns      []int         `json:"tree_prune_turns,omitempty"`
	ReasoningPruneTurns []int         `json:"reasoning_prune_turns,omitempty"`
	Usage               TokenUsage    `json:"usage"`
	ModelDuration       time.Duration `json:"model_duration"`
	ToolDuration        time.Duration `json:"tool_duration"`
	WallDuration        time.Duration `json:"wall_duration"`
	Steps               []StepEvent   `json:"steps,omitempty"`
}
