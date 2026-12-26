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

	"github.com/dzshzx/Zeta/helper/openaiclient"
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

func TestClient_NegativeMaxRetriesAndSchemeValidation(t *testing.T) {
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

	if _, err := NewClient(ClientConfig{BaseURL: "ftp://example.invalid", Model: "m"}); !errors.Is(err, openaiclient.ErrInvalidBaseURL) {
		t.Fatalf("expected ErrInvalidBaseURL for ftp scheme, got %v", err)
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

func TestProbe_ContentLengthReasoningEffortAndRedactedErrors(t *testing.T) {
	t.Run("normal content succeeds and enforces max_tokens=1024 and reasoning_effort", func(t *testing.T) {
		var seenBody map[string]any
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}]}`))
		}))
		defer srv.Close()

		err := Probe(context.Background(), ClientConfig{
			BaseURL:         srv.URL,
			APIKey:          "sk-probe-secret-123",
			Model:           "vision-model",
			ReasoningEffort: "low",
			MaxTokens:       8192, // Probe must override to 1024
		})
		if err != nil {
			t.Fatalf("Probe failed: %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("calls = %d, want 1", calls.Load())
		}
		if seenBody["max_tokens"] != float64(1024) {
			t.Fatalf("Probe max_tokens = %v, want 1024", seenBody["max_tokens"])
		}
		if seenBody["reasoning_effort"] != "low" {
			t.Fatalf("Probe reasoning_effort = %v, want low", seenBody["reasoning_effort"])
		}
		msgs, _ := seenBody["messages"].([]any)
		rawMsgs, _ := json.Marshal(msgs)
		if !strings.Contains(string(rawMsgs), "Reply with OK only.") {
			t.Fatalf("Probe missing required prompt: %s", string(rawMsgs))
		}
	})

	t.Run("finish_reason=length with non-empty reasoning_content succeeds", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning_content":"Thinking about OK..."}}]}`))
		}))
		defer srv.Close()

		if err := Probe(context.Background(), ClientConfig{
			BaseURL:         srv.URL,
			Model:           "thinking-model",
			ReasoningEffort: "high",
		}); err != nil {
			t.Fatalf("Probe should succeed when finish_reason=length and reasoning_content non-empty: %v", err)
		}
	})

	t.Run("empty content without length+reasoning fails", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body string
		}{
			{"stop empty", `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"   ","reasoning_content":"ignored"}}]}`},
			{"length empty reasoning", `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning_content":"   "}}]}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()
				if err := Probe(context.Background(), ClientConfig{BaseURL: srv.URL, Model: "m"}); err == nil {
					t.Fatalf("expected Probe error for %s", tc.name)
				}
			})
		}
	})

	t.Run("no retries on 503 and discards HTML error body", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("<html><body>503 proxy error sk-probe-secret-999</body></html>"))
		}))
		defer srv.Close()

		err := Probe(context.Background(), ClientConfig{
			BaseURL: srv.URL,
			APIKey:  "sk-probe-secret-999",
			Model:   "m",
		})
		if err == nil {
			t.Fatalf("expected Probe error on 503")
		}
		if calls.Load() != 1 {
			t.Fatalf("Probe must use MaxRetries=-1 (1 attempt), got %d", calls.Load())
		}
		if strings.Contains(err.Error(), "<html>") || strings.Contains(err.Error(), "sk-probe-secret-999") {
			t.Fatalf("Probe error leaked HTML or secret: %q", err.Error())
		}
		if !strings.Contains(err.Error(), "HTTP 503") {
			t.Fatalf("expected formatted HTTP 503 error, got %q", err.Error())
		}
	})
}

func TestClient_TieredRequestTimeoutAndProbeDetailed(t *testing.T) {
	if got := EffectiveRequestTimeout("", 0); got != 60*time.Second {
		t.Fatalf("default timeout = %v, want 60s", got)
	}
	if got := EffectiveRequestTimeout("medium", 0); got != 60*time.Second {
		t.Fatalf("medium timeout = %v, want 60s", got)
	}
	if got := EffectiveRequestTimeout("high", 0); got != 90*time.Second {
		t.Fatalf("high timeout = %v, want 90s", got)
	}
	if got := EffectiveRequestTimeout("xhigh", 0); got != 90*time.Second {
		t.Fatalf("xhigh timeout = %v, want 90s", got)
	}
	if got := EffectiveRequestTimeout("high", 3*time.Second); got != 3*time.Second {
		t.Fatalf("custom RequestTimeout must be preserved, got %v", got)
	}

	t.Run("ProbeDetailed sends 32x32 PNG and dummy tool and reports latency", func(t *testing.T) {
		var seenBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&seenBody); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			time.Sleep(5 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}]}`))
		}))
		defer srv.Close()

		pr, err := ProbeDetailed(context.Background(), ClientConfig{
			BaseURL: srv.URL,
			Model:   "vision-model",
		})
		if err != nil {
			t.Fatalf("ProbeDetailed: %v", err)
		}
		if pr.LatencyMs < 1 {
			t.Fatalf("expected LatencyMs >= 1, got %d", pr.LatencyMs)
		}
		rawMsgs, _ := json.Marshal(seenBody["messages"])
		if !strings.Contains(string(rawMsgs), "data:image/png;base64,") {
			t.Fatalf("ProbeDetailed must send PNG image_url data URL: %s", rawMsgs)
		}
		tools, _ := seenBody["tools"].([]any)
		if len(tools) != 1 {
			t.Fatalf("ProbeDetailed must send 1 dummy tool, got %d", len(tools))
		}
	})

	t.Run("ProbeDetailed classifies auth, vision, and tool errors", func(t *testing.T) {
		cases := []struct {
			name     string
			status   int
			body     string
			wantText string
		}{
			{"auth", http.StatusUnauthorized, `{"error":{"message":"invalid api key"}}`, "鉴权"},
			{"vision", http.StatusBadRequest, `{"error":{"message":"model does not support image_url input"}}`, "视觉"},
			{"tool", http.StatusBadRequest, `{"error":{"message":"tools parameter is not supported"}}`, "工具"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()
				_, err := ProbeDetailed(context.Background(), ClientConfig{BaseURL: srv.URL, Model: "m"})
				if err == nil || !strings.Contains(err.Error(), tc.wantText) {
					t.Fatalf("%s: expected error containing %q, got %v", tc.name, tc.wantText, err)
				}
			})
		}
	})
}
