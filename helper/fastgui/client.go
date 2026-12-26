package fastgui

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/openaiclient"
)

// ClientConfig configures an OpenAI-compatible persistent Keep-Alive model client.
type ClientConfig = openaiclient.ClientConfig

// ChatRequest holds a single chat-completions request payload.
type ChatRequest = openaiclient.ChatRequest

// ChatResponse holds the decoded first choice and token usage from the model endpoint.
type ChatResponse = openaiclient.ChatResponse

// ProbeResult holds diagnostic metrics from a successful multimodal tool health check.
type ProbeResult struct {
	LatencyMs int64 `json:"latency_ms"`
}

// Client talks to an OpenAI-compatible /chat/completions endpoint over a dedicated Keep-Alive pool.
type Client struct {
	inner           *openaiclient.Client
	reasoningEffort string
	apiKey          string
}

// EffectiveRequestTimeout resolves the per-turn HTTP request timeout for FastGUI.
// An explicit positive override is preserved; otherwise high/xhigh reasoning uses 90s and others use 60s.
func EffectiveRequestTimeout(reasoningEffort string, override time.Duration) time.Duration {
	if override > 0 {
		return override
	}
	eff := strings.ToLower(strings.TrimSpace(reasoningEffort))
	if eff == "high" || eff == "xhigh" {
		return DefaultFastGUIHighReasoningTimeout
	}
	return DefaultFastGUIRequestTimeout
}

// NewClient constructs a Client with an isolated HTTP Keep-Alive transport.
func NewClient(cfg ClientConfig) (*Client, error) {
	cfg.RequestTimeout = EffectiveRequestTimeout(cfg.ReasoningEffort, cfg.RequestTimeout)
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
	return c.inner.Chat(ctx, req)
}

var (
	probePNGOnce sync.Once
	probePNGURL  string
)

func probeTestImageDataURL() string {
	probePNGOnce.Do(func() {
		img := image.NewRGBA(image.Rect(0, 0, 32, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				if (x+y)%2 == 0 {
					img.SetRGBA(x, y, color.RGBA{220, 230, 240, 255})
				} else {
					img.SetRGBA(x, y, color.RGBA{40, 80, 120, 255})
				}
			}
		}
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		probePNGURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	})
	return probePNGURL
}

func classifyProbeError(err error, secret string) error {
	formatted := FormatAPIError(err, secret)
	var apiErr *openaiclient.APIStatusError
	if errors.As(err, &apiErr) {
		if apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden {
			if strings.Contains(formatted, "鉴权") || strings.Contains(formatted, "权限") {
				return errors.New(formatted)
			}
			return errors.New("鉴权失败：" + formatted)
		}
		lower := strings.ToLower(apiErr.Body)
		if strings.Contains(lower, "image_url") ||
			strings.Contains(lower, "multimodal") ||
			strings.Contains(lower, "vision") ||
			strings.Contains(lower, "content array") ||
			strings.Contains(lower, "does not support image") ||
			strings.Contains(lower, "unsupported image") ||
			strings.Contains(lower, "不支持图片") ||
			strings.Contains(lower, "不支持视觉") {
			return errors.New("当前模型不支持视觉多模态输入：" + formatted)
		}
		if strings.Contains(lower, "tools") ||
			strings.Contains(lower, "tool_choice") ||
			strings.Contains(lower, "function calling") ||
			strings.Contains(lower, "does not support tool") ||
			strings.Contains(lower, "不支持工具") {
			return errors.New("当前模型不支持工具调用：" + formatted)
		}
	}
	return errors.New(formatted)
}

// Probe validates cfg and performs a single one-shot non-streaming multimodal tool health check.
func Probe(ctx context.Context, cfg ClientConfig) error {
	_, err := ProbeDetailed(ctx, cfg)
	return err
}

// ProbeDetailed validates cfg and performs a single one-shot non-streaming health check with
// a minimal 32x32 PNG data URL and one lightweight dummy tool definition, returning measured latency.
// Thinking models that exhaust MaxTokens while producing non-empty reasoning_content are accepted.
func ProbeDetailed(ctx context.Context, cfg ClientConfig) (ProbeResult, error) {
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
		return ProbeResult{}, err
	}
	defer client.CloseIdleConnections()

	start := time.Now()
	resp, err := client.Chat(ctx, openaiclient.ChatRequest{
		Messages: []openaiclient.Message{
			{Role: openaiclient.RoleSystem, Content: "Reply with OK only."},
			{
				Role: openaiclient.RoleUser,
				Parts: []openaiclient.ContentPart{
					{Type: "text", Text: "ping"},
					{Type: "image_url", ImageURL: &openaiclient.ImageURL{URL: probeTestImageDataURL()}},
				},
			},
		},
		Tools: []openaiclient.OpenAITool{
			{
				Type: "function",
				Function: openaiclient.OpenAIToolFunction{
					Name:        "ping_check",
					Description: "Lightweight connectivity probe tool.",
					Parameters: map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					},
				},
			},
		},
		ToolChoice: "auto",
	})
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		if ctx.Err() != nil {
			return ProbeResult{LatencyMs: latencyMs}, ctx.Err()
		}
		return ProbeResult{LatencyMs: latencyMs}, classifyProbeError(err, strings.TrimSpace(cfg.APIKey))
	}
	if strings.TrimSpace(resp.Content) != "" || len(resp.ToolCalls) > 0 || (resp.FinishReason == "length" && strings.TrimSpace(resp.ReasoningContent) != "") {
		return ProbeResult{LatencyMs: latencyMs}, nil
	}
	return ProbeResult{LatencyMs: latencyMs}, errors.New("模型返回空内容")
}
