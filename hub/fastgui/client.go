package fastgui

import (
	"context"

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
	inner *openaiclient.Client
}

// NewClient constructs a Client with an isolated HTTP Keep-Alive transport.
func NewClient(cfg ClientConfig) (*Client, error) {
	inner, err := openaiclient.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{inner: inner}, nil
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
