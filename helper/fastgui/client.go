package fastgui

import (
	"context"
	"errors"
	"strings"

	"github.com/dzshzx/Zeta/helper/openaiclient"
)

// ClientConfig configures an OpenAI-compatible persistent Keep-Alive model client.
type ClientConfig = openaiclient.ClientConfig

// ChatRequest holds a single chat-completions request payload.
type ChatRequest = openaiclient.ChatRequest

// ChatResponse holds the decoded first choice and token usage from the model endpoint.
type ChatResponse struct {
	Content          string
	ReasoningContent string
	ToolCalls        []ToolCall
	FinishReason     string
	Usage            TokenUsage
}

// Client talks to an OpenAI-compatible /chat/completions endpoint over a dedicated Keep-Alive pool.
type Client struct {
	inner           *openaiclient.Client
	reasoningEffort string
	apiKey          string
}

// NewClient constructs a Client with an isolated HTTP Keep-Alive transport.
func NewClient(cfg ClientConfig) (*Client, error) {
	inner, err := openaiclient.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{
		inner:           inner,
		reasoningEffort: strings.TrimSpace(cfg.ReasoningEffort),
		apiKey:          strings.TrimSpace(cfg.APIKey),
	}, nil
}

// ReasoningEffort returns the configured reasoning_effort value for this client.
func (c *Client) ReasoningEffort() string {
	if c == nil {
		return ""
	}
	return c.reasoningEffort
}

// CloseIdleConnections releases idle HTTP connections on the client's private transport.
func (c *Client) CloseIdleConnections() {
	if c != nil && c.inner != nil {
		c.inner.CloseIdleConnections()
	}
}

// Chat sends one non-streaming chat completion request with bounded body reads and safe retries.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	resp, err := c.inner.Chat(ctx, req)
	if err != nil {
		return ChatResponse{}, err
	}
	return ChatResponse{
		Content:          resp.Content,
		ReasoningContent: resp.ReasoningContent,
		ToolCalls:        resp.ToolCalls,
		FinishReason:     resp.FinishReason,
		Usage:            TokenUsage(resp.Usage),
	}, nil
}

// Probe validates cfg and performs a single one-shot non-streaming health check against
// the endpoint using a temporary client (MaxTokens: 1024, MaxRetries: -1, RequestTimeout: 40s).
// Thinking models that exhaust MaxTokens while producing non-empty reasoning_content are accepted.
func Probe(ctx context.Context, cfg ClientConfig) error {
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultProbeTimeout
	}
	client, err := openaiclient.NewClient(openaiclient.ClientConfig{
		BaseURL:         cfg.BaseURL,
		APIKey:          cfg.APIKey,
		Model:           cfg.Model,
		ReasoningEffort: cfg.ReasoningEffort,
		MaxTokens:       DefaultProbeMaxTokens,
		RequestTimeout:  timeout,
		MaxRetries:      -1,
		ExtraBody:       cfg.ExtraBody,
		HTTPClient:      cfg.HTTPClient,
	})
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()

	resp, err := client.Chat(ctx, openaiclient.ChatRequest{
		Messages: []openaiclient.Message{
			{Role: openaiclient.RoleSystem, Content: "Reply with OK only."},
			{Role: openaiclient.RoleUser, Content: "ping"},
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New(FormatAPIError(err, strings.TrimSpace(cfg.APIKey)))
	}
	if strings.TrimSpace(resp.Content) != "" || (resp.FinishReason == "length" && strings.TrimSpace(resp.ReasoningContent) != "") {
		return nil
	}
	return errors.New("模型返回空内容")
}
