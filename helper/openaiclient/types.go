// Package openaiclient provides a zero-dependency, pure-stdlib non-streaming HTTP client
// for OpenAI-compatible /chat/completions endpoints, along with neutral endpoint/credential
// validation and cross-origin redirect protection.
package openaiclient

import (
	"bytes"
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

// Default client tuning values.
const (
	DefaultMaxTokens      = 8192
	DefaultRequestTimeout = 120 * time.Second
)

// Sentinel errors returned by openaiclient validation and transport routines.
var (
	ErrEmptyConfig         = errors.New("openaiclient: missing required client configuration")
	ErrInvalidBaseURL      = errors.New("openaiclient: base URL must use http or https with a host and no userinfo, query, or fragment")
	ErrInvalidModel        = errors.New("openaiclient: model must be non-empty, <=200 bytes, and free of whitespace or control characters")
	ErrInvalidAPIKey       = errors.New("openaiclient: API key must not contain whitespace or control characters")
	ErrCrossOriginRedirect = errors.New("openaiclient: cross-origin redirect rejected")
	ErrTooManyRedirects    = errors.New("openaiclient: too many redirects")
)

// APIStatusError represents a non-2xx HTTP response from the model endpoint with secrets redacted.
type APIStatusError struct {
	StatusCode int
	Body       string
}

func (e *APIStatusError) Error() string {
	return "openaiclient: HTTP " + strconv.Itoa(e.StatusCode) + ": " + e.Body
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

// Add accumulates token counts from o into u.
func (u *TokenUsage) Add(o TokenUsage) {
	u.PromptTokens += o.PromptTokens
	u.CachedTokens += o.CachedTokens
	u.CompletionTokens += o.CompletionTokens
	u.ReasoningTokens += o.ReasoningTokens
}
