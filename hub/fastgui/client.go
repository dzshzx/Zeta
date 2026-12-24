package fastgui

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxResponseBodyBytes = 16 << 20 // 16 MiB cap to prevent unbounded memory growth
	maxDrainBytes        = 64 << 10 // drain up to 64 KiB so Keep-Alive connections can be reused
	defaultMaxRetries    = 2
)

var reservedRequestKeys = map[string]bool{
	"model":            true,
	"messages":         true,
	"tools":            true,
	"tool_choice":      true,
	"max_tokens":       true,
	"stream":           true,
	"reasoning_effort": true,
}

// ClientConfig configures an OpenAI-compatible persistent Keep-Alive model client.
type ClientConfig struct {
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
	MaxTokens       int
	RequestTimeout  time.Duration
	// MaxRetries controls retry attempts for transient errors.
	// Zero defaults to defaultMaxRetries (2); negative explicitly disables retries.
	MaxRetries   int
	RetryBackoff time.Duration
	ExtraBody    map[string]any
	HTTPClient   *http.Client
}

// ChatRequest holds a single chat-completions request payload.
type ChatRequest struct {
	Messages   []Message
	Tools      []OpenAITool
	ToolChoice string
}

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
	endpoint        string
	apiKey          string
	model           string
	reasoningEffort string
	maxTokens       int
	requestTimeout  time.Duration
	maxRetries      int
	retryBackoff    time.Duration
	extraBody       map[string]any
	httpClient      *http.Client
	transport       *http.Transport
}

// NewClient constructs a Client with an isolated HTTP Keep-Alive transport.
func NewClient(cfg ClientConfig) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	model := strings.TrimSpace(cfg.Model)
	if base == "" || model == "" {
		return nil, ErrEmptyConfig
	}
	endpoint := base
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	reqTimeout := cfg.RequestTimeout
	if reqTimeout <= 0 {
		reqTimeout = DefaultRequestTimeout
	}
	maxRetries := cfg.MaxRetries
	if maxRetries == 0 {
		maxRetries = defaultMaxRetries
	} else if maxRetries < 0 {
		maxRetries = 0
	}
	retryBackoff := cfg.RetryBackoff
	if retryBackoff <= 0 {
		retryBackoff = 350 * time.Millisecond
	}

	var extra map[string]any
	if len(cfg.ExtraBody) > 0 {
		extra = make(map[string]any, len(cfg.ExtraBody))
		for k, v := range cfg.ExtraBody {
			if !reservedRequestKeys[k] {
				extra[k] = deepCopyValue(v)
			}
		}
	}

	var hc *http.Client
	var tr *http.Transport
	if cfg.HTTPClient != nil {
		hc = cfg.HTTPClient
	} else {
		tr = &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   15 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: reqTimeout,
		}
		hc = &http.Client{Transport: tr}
	}

	return &Client{
		endpoint:        endpoint,
		apiKey:          cfg.APIKey,
		model:           model,
		reasoningEffort: strings.TrimSpace(cfg.ReasoningEffort),
		maxTokens:       maxTokens,
		requestTimeout:  reqTimeout,
		maxRetries:      maxRetries,
		retryBackoff:    retryBackoff,
		extraBody:       extra,
		httpClient:      hc,
		transport:       tr,
	}, nil
}

// CloseIdleConnections releases idle HTTP connections on the client's private transport.
func (c *Client) CloseIdleConnections() {
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}

// Chat sends one non-streaming chat completion request with bounded body reads and safe retries.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	payload, err := c.marshalPayload(req)
	if err != nil {
		return ChatResponse{}, err
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			backoff := c.retryBackoff * time.Duration(attempt)
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ChatResponse{}, ctx.Err()
			case <-timer.C:
			}
		}

		resp, retryable, callErr := c.chatOnce(ctx, payload)
		if callErr == nil {
			return resp, nil
		}
		lastErr = callErr
		if !retryable || ctx.Err() != nil {
			return ChatResponse{}, lastErr
		}
	}
	return ChatResponse{}, lastErr
}

func (c *Client) marshalPayload(req ChatRequest) ([]byte, error) {
	body := make(map[string]any, 8+len(c.extraBody))
	for k, v := range c.extraBody {
		body[k] = v
	}
	body["model"] = c.model
	body["messages"] = req.Messages
	body["max_tokens"] = c.maxTokens
	body["stream"] = false
	if c.reasoningEffort != "" {
		body["reasoning_effort"] = c.reasoningEffort
	}
	if len(req.Tools) > 0 {
		body["tools"] = req.Tools
		if req.ToolChoice != "" {
			body["tool_choice"] = req.ToolChoice
		} else {
			body["tool_choice"] = "auto"
		}
	}
	return json.Marshal(body)
}

func (c *Client) chatOnce(ctx context.Context, payload []byte) (ChatResponse, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return ChatResponse{}, false, c.sanitizeError(err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return ChatResponse{}, false, ctx.Err()
		}
		return ChatResponse{}, isRetryableTransportErr(err, reqCtx), c.sanitizeError(err)
	}
	shouldDrain := false
	defer func() {
		if shouldDrain {
			_, _ = io.CopyN(io.Discard, httpResp.Body, maxDrainBytes)
		}
		_ = httpResp.Body.Close()
	}()

	raw, readErr := io.ReadAll(io.LimitReader(httpResp.Body, maxResponseBodyBytes+1))
	if readErr != nil {
		if ctx.Err() != nil {
			return ChatResponse{}, false, ctx.Err()
		}
		return ChatResponse{}, isRetryableTransportErr(readErr, reqCtx), c.sanitizeError(readErr)
	}
	if len(raw) > maxResponseBodyBytes {
		return ChatResponse{}, false, errors.New("fastgui: model response exceeded 16 MiB limit")
	}
	shouldDrain = true

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		snippet := truncateUTF8(c.redact(strings.TrimSpace(string(raw))), 400)
		apiErr := &APIStatusError{StatusCode: httpResp.StatusCode, Body: snippet}
		return ChatResponse{}, isRetryableStatus(httpResp.StatusCode), apiErr
	}

	var decoded struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          string     `json:"content"`
				ReasoningContent string     `json:"reasoning_content"`
				ToolCalls        []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionTokensDetails struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return ChatResponse{}, false, fmt.Errorf("fastgui: decode chat response: %w", err)
	}
	if len(decoded.Choices) == 0 {
		return ChatResponse{}, false, errors.New("fastgui: model response contained no choices")
	}

	ch := decoded.Choices[0]
	return ChatResponse{
		Content:          ch.Message.Content,
		ReasoningContent: ch.Message.ReasoningContent,
		ToolCalls:        ch.Message.ToolCalls,
		FinishReason:     ch.FinishReason,
		Usage: TokenUsage{
			PromptTokens:     decoded.Usage.PromptTokens,
			CachedTokens:     decoded.Usage.PromptTokensDetails.CachedTokens,
			CompletionTokens: decoded.Usage.CompletionTokens,
			ReasoningTokens:  decoded.Usage.CompletionTokensDetails.ReasoningTokens,
		},
	}, false, nil
}

func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isRetryableTransportErr(err error, reqCtx context.Context) bool {
	if err == nil || reqCtx.Err() != nil {
		return false
	}
	var tlsCertErr *tls.CertificateVerificationError
	if errors.As(err, &tlsCertErr) {
		return false
	}
	var unkAuthErr x509.UnknownAuthorityError
	if errors.As(err, &unkAuthErr) {
		return false
	}
	var certInvErr x509.CertificateInvalidError
	if errors.As(err, &certInvErr) {
		return false
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return false
	}
	if strings.Contains(err.Error(), "unsupported protocol scheme") {
		return false
	}
	return true
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func (c *Client) redact(s string) string {
	if c.apiKey == "" {
		return s
	}
	return strings.ReplaceAll(s, c.apiKey, "[REDACTED]")
}

type sanitizedError struct {
	msg        string
	isTimeout  bool
	isCanceled bool
}

func (e *sanitizedError) Error() string { return e.msg }
func (e *sanitizedError) Timeout() bool { return e.isTimeout }
func (e *sanitizedError) Is(target error) bool {
	switch target {
	case context.DeadlineExceeded:
		return e.isTimeout
	case context.Canceled:
		return e.isCanceled
	default:
		return false
	}
}

func (c *Client) sanitizeError(err error) error {
	if err == nil || c.apiKey == "" {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, c.apiKey) {
		return err
	}
	var netErr net.Error
	isTimeout := errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout())
	isCanceled := errors.Is(err, context.Canceled)
	return &sanitizedError{
		msg:        strings.ReplaceAll(msg, c.apiKey, "[REDACTED]"),
		isTimeout:  isTimeout,
		isCanceled: isCanceled,
	}
}
