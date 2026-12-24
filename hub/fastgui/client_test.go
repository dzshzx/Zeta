package fastgui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
