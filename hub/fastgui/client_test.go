package fastgui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestClient_KeepAliveProtectedExtraBodyAndSanitizedErrors(t *testing.T) {
	var calls atomic.Int32
	var seenAuth string
	var seenBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		seenAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if n == 1 {
			// Transient 503 should retry cleanly while draining body.
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("upstream busy sk-secret-token-xyz"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok","reasoning_content":"step"}}],
			"usage":{"prompt_tokens":100,"completion_tokens":12,"prompt_tokens_details":{"cached_tokens":64},"completion_tokens_details":{"reasoning_tokens":5}}
		}`))
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		BaseURL:         srv.URL,
		APIKey:          "sk-secret-token-xyz",
		Model:           "test-model",
		ReasoningEffort: "",
		MaxTokens:       8192,
		RequestTimeout:  5 * time.Second,
		RetryBackoff:    time.Millisecond,
		ExtraBody: map[string]any{
			"enable_thinking": true,
			"model":           "HIJACKED",
			"max_tokens":      1,
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer client.CloseIdleConnections()

	resp, err := client.Chat(context.Background(), ChatRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 (1 retry on 503)", calls.Load())
	}
	if seenAuth != "Bearer sk-secret-token-xyz" {
		t.Fatalf("unexpected Authorization header")
	}
	if seenBody["model"] != "test-model" {
		t.Fatalf("ExtraBody must not override model, got %v", seenBody["model"])
	}
	if seenBody["max_tokens"] != float64(8192) {
		t.Fatalf("ExtraBody must not override max_tokens, got %v", seenBody["max_tokens"])
	}
	if _, exists := seenBody["reasoning_effort"]; exists {
		t.Fatalf("empty ReasoningEffort must be omitted from JSON")
	}
	if seenBody["enable_thinking"] != true {
		t.Fatalf("expected non-reserved ExtraBody key enable_thinking=true")
	}
	if resp.Content != "ok" || resp.ReasoningContent != "step" || resp.Usage.CachedTokens != 64 || resp.Usage.ReasoningTokens != 5 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestClient_PermanentErrorRedactsAPIKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("invalid key: sk-super-secret-999"))
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		BaseURL:      srv.URL,
		APIKey:       "sk-super-secret-999",
		Model:        "test-model",
		RetryBackoff: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = client.Chat(context.Background(), ChatRequest{
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
	})
	if err == nil {
		t.Fatalf("expected error on 401")
	}
	if strings.Contains(err.Error(), "sk-super-secret-999") {
		t.Fatalf("APIKey leaked in error message: %s", err.Error())
	}
}

type fakeTimeoutErr struct{ msg string }

func (e fakeTimeoutErr) Error() string   { return e.msg }
func (e fakeTimeoutErr) Timeout() bool   { return true }
func (e fakeTimeoutErr) Temporary() bool { return true }

func TestClient_SanitizeErrorPreservesClassificationWithoutUnwrap(t *testing.T) {
	c := &Client{apiKey: "sk-leak"}
	err := c.sanitizeError(fakeTimeoutErr{msg: "dial failed for sk-leak"})
	if strings.Contains(err.Error(), "sk-leak") {
		t.Fatalf("apiKey leaked: %s", err.Error())
	}
	if errors.Unwrap(err) != nil {
		t.Fatalf("sanitizedError must not expose raw error via Unwrap")
	}
	var te interface{ Timeout() bool }
	if !errors.As(err, &te) || !te.Timeout() {
		t.Fatalf("expected sanitizedError to preserve Timeout()=true")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected sanitizedError to match context.DeadlineExceeded")
	}
	cancelErr := c.sanitizeError(errors.Join(context.Canceled, errors.New("req sk-leak")))
	if strings.Contains(cancelErr.Error(), "sk-leak") || !errors.Is(cancelErr, context.Canceled) {
		t.Fatalf("expected sanitized canceled error matching context.Canceled, got %v", cancelErr)
	}
}

func TestClient_NegativeMaxRetriesDisablesRetriesAndNonRetryableTransport(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("busy"))
	}))
	defer srv.Close()

	client, err := NewClient(ClientConfig{
		BaseURL:      srv.URL,
		APIKey:       "k",
		Model:        "m",
		MaxRetries:   -1,
		RetryBackoff: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := client.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}}); err == nil {
		t.Fatalf("expected 503 error")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1 when MaxRetries=-1", calls.Load())
	}

	// Non-retryable scheme error
	badClient, _ := NewClient(ClientConfig{BaseURL: "ftp://example.invalid", Model: "m", RetryBackoff: time.Millisecond})
	if _, err := badClient.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}}); err == nil {
		t.Fatalf("expected unsupported protocol scheme error")
	}
	if isRetryableTransportErr(errors.New("unsupported protocol scheme \"ftp\""), context.Background()) {
		t.Fatalf("unsupported protocol scheme must not be retryable")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if isRetryableTransportErr(errors.New("timeout"), canceledCtx) {
		t.Fatalf("canceled reqCtx error must not be retryable")
	}
}

func TestTruncateUTF8_PreservesRuneBoundary(t *testing.T) {
	s := strings.Repeat("中", 200) // 600 bytes
	got := truncateUTF8(s, 400)
	if !strings.HasSuffix(got, "...") {
		t.Fatalf("expected ellipsis suffix")
	}
	if !utf8.ValidString(got) {
		t.Fatalf("truncateUTF8 broke UTF-8 sequence: %q", got)
	}
}

type failingDrainBody struct {
	readCalls atomic.Int32
	closed    atomic.Bool
}

func (b *failingDrainBody) Read(p []byte) (int, error) {
	b.readCalls.Add(1)
	return 0, errors.New("read boom")
}

func (b *failingDrainBody) Close() error {
	b.closed.Store(true)
	return nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClient_DoesNotDrainOnReadError(t *testing.T) {
	body := &failingDrainBody{}
	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       body,
				Header:     make(http.Header),
			}, nil
		}),
	}
	client, err := NewClient(ClientConfig{
		BaseURL:    "http://example.invalid",
		Model:      "m",
		MaxRetries: -1,
		HTTPClient: hc,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = client.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err == nil {
		t.Fatalf("expected read error")
	}
	if body.readCalls.Load() != 1 {
		t.Fatalf("expected body Read called once (no drain after readErr), got %d", body.readCalls.Load())
	}
	if !body.closed.Load() {
		t.Fatalf("expected response body closed")
	}
}
