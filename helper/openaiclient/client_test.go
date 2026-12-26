package openaiclient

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

func TestValidateBaseURLAndOrigin(t *testing.T) {
	valid := []string{
		"https://api.openai.com/v1",
		"http://localhost:11434/v1",
		"HTTPS://API.Example.COM:443/v1/",
		"http://[::1]:11434/v1",
		"  https://relay.example.com/v1  ",
	}
	for _, u := range valid {
		if err := ValidateBaseURL(u); err != nil {
			t.Errorf("ValidateBaseURL(%q) unexpected error: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"   ",
		"ftp://example.com/v1",
		"file:///etc/passwd",
		"https://user:pass@api.openai.com/v1",
		"https://user@api.openai.com/v1",
		"http://",
		"http://:8080/v1",
		"not-a-url",
		"https://api.openai.com/v1 with space",
		"https://api.openai.com/\nv1",
		"https://api.openai.com/v1?api_key=sk-123",
		"https://api.openai.com/v1?",
		"https://api.openai.com/v1#frag",
		"https://api.openai.com/v1#",
		"https://api.openai.com/v1?a=1#b",
	}
	for _, u := range invalid {
		if err := ValidateBaseURL(u); !errors.Is(err, ErrInvalidBaseURL) {
			t.Errorf("ValidateBaseURL(%q) = %v, want ErrInvalidBaseURL", u, err)
		}
	}

	originCases := []struct {
		raw  string
		want string
	}{
		{"https://API.OpenAI.com/v1", "https://api.openai.com"},
		{"https://api.openai.com:443/v1/chat/completions", "https://api.openai.com"},
		{"http://localhost:80/v1", "http://localhost"},
		{"http://localhost:11434/v1", "http://localhost:11434"},
		{"http://[::1]:80/v1", "http://[::1]"},
		{"http://[::1]:11434/v1", "http://[::1]:11434"},
		{"https://[::1]:443/v1", "https://[::1]"},
	}
	for _, tc := range originCases {
		got, err := NormalizeOrigin(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("NormalizeOrigin(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}

	if !SameOrigin("https://API.example.com:443/v1", "https://api.example.com/v2") {
		t.Fatal("expected SameOrigin to normalize case and default https port")
	}
	if !SameOrigin("http://example.com:80/a", "http://example.com/b") {
		t.Fatal("expected SameOrigin to normalize default http port")
	}
	if SameOrigin("http://example.com/v1", "https://example.com/v1") {
		t.Fatal("scheme change must not be SameOrigin")
	}
	if SameOrigin("https://example.com:8443/v1", "https://example.com/v1") {
		t.Fatal("port change must not be SameOrigin")
	}
	if SameOrigin("https://a.example.com/v1", "https://b.example.com/v1") {
		t.Fatal("host change must not be SameOrigin")
	}
	if SameOrigin("ftp://example.com", "ftp://example.com") {
		t.Fatal("invalid scheme must not be SameOrigin")
	}
	if SameOrigin("https://example.com/v1?key=1", "https://example.com/v1") {
		t.Fatal("query URL must not be SameOrigin")
	}
	if SameOrigin("https://example.com/v1#frag", "https://example.com/v1") {
		t.Fatal("fragment URL must not be SameOrigin")
	}
}

func TestValidateModelAndAPIKey(t *testing.T) {
	if err := ValidateModel("gpt-4o-mini"); err != nil {
		t.Fatalf("ValidateModel valid: %v", err)
	}
	if err := ValidateModel(strings.Repeat("a", MaxModelLength)); err != nil {
		t.Fatalf("ValidateModel exact max length: %v", err)
	}
	for _, bad := range []string{"", "gpt 4o", "gpt\t4o", "gpt\n4o", "gpt\x004o", strings.Repeat("a", MaxModelLength+1)} {
		if err := ValidateModel(bad); !errors.Is(err, ErrInvalidModel) {
			t.Errorf("ValidateModel(%q) = %v, want ErrInvalidModel", bad, err)
		}
	}

	for _, okKey := range []string{"", "   ", "sk-valid-key-123", "  sk-trimmed-key  "} {
		if err := ValidateAPIKey(okKey); err != nil {
			t.Errorf("ValidateAPIKey(%q) unexpected error: %v", okKey, err)
		}
	}
	for _, badKey := range []string{"sk-has space", "sk-has\ttab", "sk-has\nnewline", "sk-has\x00nul"} {
		if err := ValidateAPIKey(badKey); !errors.Is(err, ErrInvalidAPIKey) {
			t.Errorf("ValidateAPIKey(%q) = %v, want ErrInvalidAPIKey", badKey, err)
		}
	}
}

func TestNewClient_ValidatesInputs(t *testing.T) {
	if _, err := NewClient(ClientConfig{BaseURL: "", Model: "m"}); !errors.Is(err, ErrEmptyConfig) {
		t.Fatalf("empty BaseURL: got %v, want ErrEmptyConfig", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "https://example.com", Model: ""}); !errors.Is(err, ErrEmptyConfig) {
		t.Fatalf("empty Model: got %v, want ErrEmptyConfig", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "ftp://example.com", Model: "m"}); !errors.Is(err, ErrInvalidBaseURL) {
		t.Fatalf("ftp BaseURL: got %v, want ErrInvalidBaseURL", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "https://u:p@example.com", Model: "m"}); !errors.Is(err, ErrInvalidBaseURL) {
		t.Fatalf("userinfo BaseURL: got %v, want ErrInvalidBaseURL", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "https://example.com/v1?api_key=sk-1", Model: "m"}); !errors.Is(err, ErrInvalidBaseURL) {
		t.Fatalf("query BaseURL: got %v, want ErrInvalidBaseURL", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "https://example.com/v1#frag", Model: "m"}); !errors.Is(err, ErrInvalidBaseURL) {
		t.Fatalf("fragment BaseURL: got %v, want ErrInvalidBaseURL", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "https://example.com", Model: "bad model"}); !errors.Is(err, ErrInvalidModel) {
		t.Fatalf("whitespace Model: got %v, want ErrInvalidModel", err)
	}
	if _, err := NewClient(ClientConfig{BaseURL: "https://example.com", Model: "m", APIKey: "bad key"}); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("whitespace APIKey: got %v, want ErrInvalidAPIKey", err)
	}
}

func TestClient_CrossOriginRedirectRejectedAndSameOriginAllowed(t *testing.T) {
	var targetHits atomic.Int32
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"should not reach"}}]}`))
	}))
	defer otherSrv.Close()

	var redirCalls atomic.Int32
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			redirCalls.Add(1)
			http.Redirect(w, r, otherSrv.URL+"/v1/chat/completions", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path == "/same/chat/completions" {
			http.Redirect(w, r, "/same-final", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path == "/same-final" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"same-origin-ok"}}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer redirSrv.Close()

	// Cross-origin redirect must fail without retrying and without contacting otherSrv.
	c1, err := NewClient(ClientConfig{
		BaseURL:      redirSrv.URL + "/v1",
		APIKey:       "sk-secret-redirect",
		Model:        "m",
		RetryBackoff: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer c1.CloseIdleConnections()

	_, err = c1.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if !errors.Is(err, ErrCrossOriginRedirect) {
		t.Fatalf("cross-origin redirect err = %v, want ErrCrossOriginRedirect", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("cross-origin target server received %d requests, want 0", targetHits.Load())
	}
	if redirCalls.Load() != 1 {
		t.Fatalf("cross-origin redirect should not retry, got %d calls", redirCalls.Load())
	}

	// Same-origin redirect should succeed.
	c2, err := NewClient(ClientConfig{
		BaseURL:    redirSrv.URL + "/same",
		Model:      "m",
		MaxRetries: -1,
	})
	if err != nil {
		t.Fatalf("NewClient c2: %v", err)
	}
	defer c2.CloseIdleConnections()

	resp, err := c2.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	if resp.Content != "same-origin-ok" {
		t.Fatalf("resp.Content = %q, want same-origin-ok", resp.Content)
	}
}

func TestClient_EmptyAPIKeyOmitsAuthorizationHeader(t *testing.T) {
	var hasAuth atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			hasAuth.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"ollama-ok"}}]}`))
	}))
	defer srv.Close()

	c, err := NewClient(ClientConfig{
		BaseURL:    srv.URL,
		APIKey:     "",
		Model:      "qwen2.5:7b",
		MaxRetries: -1,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer c.CloseIdleConnections()

	resp, err := c.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if hasAuth.Load() {
		t.Fatal("empty APIKey must not send Authorization header")
	}
	if resp.Content != "ollama-ok" {
		t.Fatalf("resp.Content = %q, want ollama-ok", resp.Content)
	}
}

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

func TestClient_NegativeMaxRetriesDisablesRetries(t *testing.T) {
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

	if isRetryableTransportErr(errors.New("unsupported protocol scheme \"ftp\""), context.Background()) {
		t.Fatalf("unsupported protocol scheme must not be retryable")
	}
	if isRetryableTransportErr(ErrCrossOriginRedirect, context.Background()) {
		t.Fatalf("cross-origin redirect must not be retryable")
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

func TestClient_ExtraBodyPreMarshaledSnapshotAndError(t *testing.T) {
	if _, err := NewClient(ClientConfig{
		BaseURL: "https://example.com/v1",
		Model:   "m",
		ExtraBody: map[string]any{
			"bad": make(chan int),
		},
	}); err == nil || !strings.Contains(err.Error(), "marshal extra_body") {
		t.Fatalf("expected marshal extra_body error, got %v", err)
	}

	nested := map[string]any{"flag": true}
	items := []string{"a", "b"}
	c, err := NewClient(ClientConfig{
		BaseURL: "https://example.com/v1",
		Model:   "m",
		ExtraBody: map[string]any{
			"nested": nested,
			"items":  items,
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	defer c.CloseIdleConnections()

	// 构造后修改调用方嵌套 map / slice 不得影响已冻结的请求载荷。
	nested["flag"] = false
	nested["extra"] = "mutated"
	items[0] = "MUTATED"

	payload, err := c.marshalPayload(ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatalf("marshalPayload: %v", err)
	}
	var got struct {
		Nested map[string]any `json:"nested"`
		Items  []string       `json:"items"`
	}
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if got.Nested["flag"] != true || len(got.Nested) != 1 {
		t.Fatalf("nested extra_body mutated: %+v", got.Nested)
	}
	if len(got.Items) != 2 || got.Items[0] != "a" || got.Items[1] != "b" {
		t.Fatalf("slice extra_body mutated: %+v", got.Items)
	}
}

func TestClient_RetryAfterHeaderAndContextDeadline(t *testing.T) {
	t.Run("honors numeric Retry-After on 429", func(t *testing.T) {
		var calls atomic.Int32
		var firstAt, secondAt time.Time
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			if n == 1 {
				firstAt = time.Now()
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte("rate limited"))
				return
			}
			secondAt = time.Now()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok-after-429"}}]}`))
		}))
		defer srv.Close()

		c, err := NewClient(ClientConfig{
			BaseURL:      srv.URL,
			Model:        "m",
			MaxRetries:   2,
			RetryBackoff: 500 * time.Millisecond, // Retry-After: 0 应覆盖长退避
		})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseIdleConnections()

		resp, err := c.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if resp.Content != "ok-after-429" || calls.Load() != 2 {
			t.Fatalf("unexpected resp=%+v calls=%d", resp, calls.Load())
		}
		if d := secondAt.Sub(firstAt); d >= 250*time.Millisecond {
			t.Fatalf("expected Retry-After: 0 to skip 500ms backoff, waited %v", d)
		}
	})

	t.Run("parses Retry-After integer seconds and RFC1123 capped at 10s", func(t *testing.T) {
		now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
		if d, ok := parseRetryAfter("3", now); !ok || d != 3*time.Second {
			t.Fatalf("parseRetryAfter(3) = (%v, %v), want (3s, true)", d, ok)
		}
		if d, ok := parseRetryAfter("99", now); !ok || d != 10*time.Second {
			t.Fatalf("parseRetryAfter(99) = (%v, %v), want (10s cap, true)", d, ok)
		}
		if _, ok := parseRetryAfter("-5", now); ok {
			t.Fatalf("negative Retry-After must be ignored")
		}
		httpDate := now.Add(4 * time.Second).Format(http.TimeFormat)
		if d, ok := parseRetryAfter(httpDate, now); !ok || d != 4*time.Second {
			t.Fatalf("parseRetryAfter(RFC1123 +4s) = (%v, %v), want (4s, true)", d, ok)
		}
		farDate := now.Add(60 * time.Second).Format(http.TimeFormat)
		if d, ok := parseRetryAfter(farDate, now); !ok || d != 10*time.Second {
			t.Fatalf("parseRetryAfter(RFC1123 +60s) = (%v, %v), want (10s cap, true)", d, ok)
		}
		pastDate := now.Add(-10 * time.Second).Format(http.TimeFormat)
		if d, ok := parseRetryAfter(pastDate, now); !ok || d != 0 {
			t.Fatalf("parseRetryAfter(past RFC1123) = (%v, %v), want (0, true)", d, ok)
		}
	})

	t.Run("does not wait when Retry-After exceeds ctx remaining deadline", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", "8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("busy"))
		}))
		defer srv.Close()

		c, err := NewClient(ClientConfig{
			BaseURL:      srv.URL,
			Model:        "m",
			MaxRetries:   2,
			RetryBackoff: time.Millisecond,
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err = c.Chat(ctx, ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
		if err == nil {
			t.Fatal("expected error when Retry-After exceeds ctx remaining time")
		}
		if elapsed := time.Since(start); elapsed >= 120*time.Millisecond {
			t.Fatalf("must abort promptly instead of waiting for deadline, elapsed=%v", elapsed)
		}
		if calls.Load() != 1 {
			t.Fatalf("calls = %d, want 1", calls.Load())
		}
	})
}

func TestClient_ResponseContentArrayAndReasoningFallback(t *testing.T) {
	t.Run("content array joins text blocks and skips non-text", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"choices":[{
					"finish_reason":"stop",
					"message":{
						"role":"assistant",
						"content":[
							{"type":"text","text":"你好，"},
							{"type":"image_url","image_url":{"url":"https://example.com/a.png"}},
							{"type":"text","text":"世界"}
						],
						"reasoning":"fallback thought"
					}
				}]
			}`))
		}))
		defer srv.Close()

		c, err := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m", MaxRetries: -1})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if resp.Content != "你好，世界" {
			t.Fatalf("Content = %q, want %q", resp.Content, "你好，世界")
		}
		if resp.ReasoningContent != "fallback thought" {
			t.Fatalf("ReasoningContent = %q, want %q", resp.ReasoningContent, "fallback thought")
		}
	})

	t.Run("reasoning_content wins over reasoning when both present", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"choices":[{
					"finish_reason":"stop",
					"message":{
						"role":"assistant",
						"content":"ok",
						"reasoning_content":"primary thought",
						"reasoning":"fallback thought"
					}
				}]
			}`))
		}))
		defer srv.Close()

		c, err := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m", MaxRetries: -1})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Chat(context.Background(), ChatRequest{Messages: []Message{{Role: RoleUser, Content: "hi"}}})
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if resp.ReasoningContent != "primary thought" {
			t.Fatalf("ReasoningContent = %q, want %q", resp.ReasoningContent, "primary thought")
		}
	})
}
