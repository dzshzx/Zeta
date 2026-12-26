package thinktranslate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/openaiclient"
	"github.com/dzshzx/Zeta/helper/redact"
)

const (
	// DefaultRequestTimeout is the per-request upstream timeout for thinking translations.
	DefaultRequestTimeout = 40 * time.Second
	// DefaultMaxTokens caps completion length to prevent truncating long thinking segments.
	DefaultMaxTokens = 8192
	// DefaultProbeMaxTokens caps Probe completions for default/low/medium/none reasoning effort.
	DefaultProbeMaxTokens = 1024
	// DefaultHighEffortProbeMaxTokens caps Probe completions for high/xhigh reasoning effort.
	DefaultHighEffortProbeMaxTokens = 2048
	// DefaultMaxConcurrent caps simultaneous upstream translation calls per Service.
	DefaultMaxConcurrent = 3

	maxAutoFailedEntries = 1024
	maxErrorDetailRunes  = 180
)

var logf = log.Printf

// Status describes the outcome of a Translate call.
type Status string

const (
	StatusTranslated Status = "translated"
	StatusSkipped    Status = "skipped"
	StatusDisabled   Status = "disabled"
	StatusTooLong    Status = "too_long"
	StatusError      Status = "error"
)

// Config configures the thinking translation Service.
type Config struct {
	Enabled         bool
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
	// RequestTimeout optionally overrides DefaultRequestTimeout (primarily for tests).
	RequestTimeout time.Duration
	// HTTPClient optionally overrides the HTTP client (primarily for tests).
	HTTPClient *http.Client
}

// Request carries one thinking-block translation request.
type Request struct {
	Text   string
	Lang   string
	Manual bool
}

// Result is the wire-ready response returned by Translate.
type Result struct {
	Status      Status `json:"status"`
	Translation string `json:"translation,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type flight struct {
	key           [32]byte
	gen           uint64
	hasAutoCaller bool
	waiters       int
	cancel        context.CancelFunc
	done          chan struct{}
	res           Result
	finished      bool
}

// Service manages shared thinking-block translation with bounded LRU caching,
// generation-fenced singleflight deduplication, concurrency limiting, and hot reload.
type Service struct {
	mu sync.Mutex

	cfg       Config
	client    *openaiclient.Client
	gen       uint64
	genCtx    context.Context
	genCancel context.CancelFunc

	drained bool

	cache           *lruCache
	autoFailed      map[[32]byte]struct{}
	autoFailedOrder [][32]byte
	flights         map[[32]byte]*flight

	sem           chan struct{}
	wg            sync.WaitGroup
	activeFlights int
}

// NewService constructs a Service with the initial configuration.
// If cfg is incomplete or invalid, the Service starts in the disabled/unready state
// until a valid configuration is applied via UpdateConfig.
func NewService(cfg Config) *Service {
	genCtx, genCancel := context.WithCancel(context.Background())
	s := &Service{
		genCtx:     genCtx,
		genCancel:  genCancel,
		cache:      newLRUCache(DefaultMaxCacheEntries, DefaultMaxCacheBytes),
		autoFailed: make(map[[32]byte]struct{}),
		flights:    make(map[[32]byte]*flight),
		sem:        make(chan struct{}, DefaultMaxConcurrent),
	}
	_ = s.UpdateConfig(cfg)
	return s
}

func normalizeConfig(cfg Config) Config {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.ReasoningEffort = strings.TrimSpace(cfg.ReasoningEffort)
	return cfg
}

func buildClient(cfg Config) (*openaiclient.Client, error) {
	if !cfg.Enabled || cfg.BaseURL == "" || cfg.Model == "" {
		return nil, nil
	}
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	return openaiclient.NewClient(openaiclient.ClientConfig{
		BaseURL:         cfg.BaseURL,
		APIKey:          cfg.APIKey,
		Model:           cfg.Model,
		MaxTokens:       DefaultMaxTokens,
		RequestTimeout:  timeout,
		MaxRetries:      -1,
		ReasoningEffort: cfg.ReasoningEffort,
		ExtraBody:       nil,
		HTTPClient:      cfg.HTTPClient,
	})
}

// UpdateConfig hot-reloads the translation configuration:
//   - Changing BaseURL or Model cancels in-flight requests and clears both LRU cache and auto-fail markers.
//   - Changing or clearing APIKey cancels in-flight requests and clears auto-fail markers (preserving cache).
//   - Disabling only cancels in-flight requests and preserves cache for the same endpoint/model.
//
// Replaced or disabled HTTP clients have CloseIdleConnections called outside the lock.
func (s *Service) UpdateConfig(raw Config) error {
	next := normalizeConfig(raw)
	wantClient := next.Enabled && next.BaseURL != "" && next.Model != ""

	s.mu.Lock()
	if s.drained || (next == s.cfg && (s.client != nil) == wantClient) {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	newClient, buildErr := buildClient(next)

	s.mu.Lock()
	if s.drained {
		s.mu.Unlock()
		if newClient != nil {
			newClient.CloseIdleConnections()
		}
		return buildErr
	}

	old := s.cfg
	endpointChanged := next.BaseURL != old.BaseURL || next.Model != old.Model || next.ReasoningEffort != old.ReasoningEffort
	keyChanged := next.APIKey != old.APIKey
	enabledChanged := next.Enabled != old.Enabled
	disabledNow := old.Enabled && !next.Enabled
	transportChanged := next.HTTPClient != old.HTTPClient || next.RequestTimeout != old.RequestTimeout

	if !endpointChanged && !keyChanged && !enabledChanged && !transportChanged && (s.client != nil) == (newClient != nil) {
		s.mu.Unlock()
		if newClient != nil {
			newClient.CloseIdleConnections()
		}
		return buildErr
	}

	oldClient := s.client
	oldCancel := s.genCancel

	if endpointChanged {
		s.cache.Clear()
		s.clearAutoFailedLocked()
	} else if keyChanged {
		s.clearAutoFailedLocked()
	}

	if endpointChanged || keyChanged || disabledNow || transportChanged || buildErr != nil {
		s.gen++
		if oldCancel != nil {
			oldCancel()
		}
		s.genCtx, s.genCancel = context.WithCancel(context.Background())
		s.flights = make(map[[32]byte]*flight)
	}

	s.cfg = next
	s.client = newClient
	s.mu.Unlock()

	if oldClient != nil && oldClient != newClient {
		oldClient.CloseIdleConnections()
	}
	return buildErr
}

// Translate translates one thinking block according to the active configuration,
// heuristic rules, LRU cache, auto-fail markers, singleflight deduplication, and
// concurrency limit.
func (s *Service) Translate(ctx context.Context, req Request) Result {
	normLang := NormalizeTargetLang(req.Lang)

	s.mu.Lock()
	disabled := s.drained || !s.cfg.Enabled || s.client == nil
	s.mu.Unlock()
	if disabled {
		return Result{Status: StatusDisabled}
	}
	if status, skip := CheckHeuristic(req.Text, normLang, req.Manual); skip {
		return Result{Status: status}
	}

	s.mu.Lock()
	if s.drained || !s.cfg.Enabled || s.client == nil {
		s.mu.Unlock()
		return Result{Status: StatusDisabled}
	}
	effort := s.cfg.ReasoningEffort
	key := cacheKey(normLang, effort, req.Text)
	if cached, ok := s.cache.Get(key); ok {
		s.mu.Unlock()
		return Result{Status: StatusTranslated, Translation: cached}
	}
	if !req.Manual {
		if _, failed := s.autoFailed[key]; failed {
			s.mu.Unlock()
			return Result{Status: StatusError, Reason: "auto translation previously failed"}
		}
	}
	if ctx.Err() != nil {
		s.mu.Unlock()
		return Result{Status: StatusError, Reason: "canceled"}
	}

	f, inFlight := s.flights[key]
	if inFlight {
		f.waiters++
		if !req.Manual {
			f.hasAutoCaller = true
		}
	} else {
		flightCtx, flightCancel := context.WithCancel(s.genCtx)
		f = &flight{
			key:           key,
			gen:           s.gen,
			hasAutoCaller: !req.Manual,
			waiters:       1,
			cancel:        flightCancel,
			done:          make(chan struct{}),
		}
		s.flights[key] = f
		startGen := s.gen
		client := s.client
		apiKey := s.cfg.APIKey
		s.activeFlights++
		s.wg.Add(1)
		go s.runFlight(flightCtx, f, startGen, client, effort, apiKey, normLang, req.Text)
	}
	s.mu.Unlock()

	select {
	case <-f.done:
		s.releaseWaiter(f)
		return f.res
	case <-ctx.Done():
		s.releaseWaiter(f)
		return Result{Status: StatusError, Reason: "canceled"}
	}
}

func (s *Service) releaseWaiter(f *flight) {
	s.mu.Lock()
	f.waiters--
	if f.waiters == 0 && !f.finished {
		f.cancel()
		if s.gen == f.gen && s.flights[f.key] == f {
			delete(s.flights, f.key)
		}
	}
	s.mu.Unlock()
}

func (s *Service) runFlight(
	flightCtx context.Context,
	f *flight,
	startGen uint64,
	client *openaiclient.Client,
	reasoningEffort string,
	apiKey string,
	normLang string,
	sourceText string,
) {
	defer func() {
		f.cancel()
		s.mu.Lock()
		superseded := s.gen != startGen
		s.activeFlights--
		s.mu.Unlock()
		if superseded && client != nil {
			client.CloseIdleConnections()
		}
		s.wg.Done()
	}()

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-flightCtx.Done():
		s.finishFlight(f, startGen, flightCtx, Result{Status: StatusError, Reason: "canceled"})
		return
	}

	started := time.Now()
	sourceRunes := utf8.RuneCountInString(sourceText)
	resp, err := client.Chat(flightCtx, openaiclient.ChatRequest{
		Messages: buildTranslationMessages(normLang, sourceText),
	})
	elapsedMs := time.Since(started).Milliseconds()
	if err != nil {
		reason := formatErrorReason(err, apiKey)
		if flightCtx.Err() == nil {
			logFailure(sourceRunes, elapsedMs, "", openaiclient.TokenUsage{}, reasoningEffort, reason)
		}
		s.finishFlight(f, startGen, flightCtx, Result{Status: StatusError, Reason: reason})
		return
	}
	if resp.FinishReason == "length" {
		reason := "translation truncated (finish_reason=length)"
		logFailure(sourceRunes, elapsedMs, resp.FinishReason, resp.Usage, reasoningEffort, reason)
		s.finishFlight(f, startGen, flightCtx, Result{Status: StatusError, Reason: reason})
		return
	}
	translated := strings.TrimSpace(resp.Content)
	if translated == "" {
		reason := "empty translation response"
		logFailure(sourceRunes, elapsedMs, resp.FinishReason, resp.Usage, reasoningEffort, reason)
		s.finishFlight(f, startGen, flightCtx, Result{Status: StatusError, Reason: reason})
		return
	}
	translated = strings.Clone(translated)
	s.finishFlight(f, startGen, flightCtx, Result{Status: StatusTranslated, Translation: translated})
}

func logFailure(runes int, elapsedMs int64, finishReason string, usage openaiclient.TokenUsage, effort, reason string) {
	if finishReason == "" {
		finishReason = "-"
	}
	if effort == "" {
		effort = "default"
	}
	logf(
		"thinktranslate failed: runes=%d elapsed_ms=%d finish_reason=%s effort=%s ptok=%d ctok=%d rtok=%d reason=%s",
		runes,
		elapsedMs,
		finishReason,
		effort,
		usage.PromptTokens,
		usage.CompletionTokens,
		usage.ReasoningTokens,
		reason,
	)
}

func (s *Service) finishFlight(f *flight, startGen uint64, flightCtx context.Context, res Result) {
	s.mu.Lock()
	f.res = res
	f.finished = true
	if s.gen == startGen {
		if s.flights[f.key] == f {
			delete(s.flights, f.key)
		}
		switch res.Status {
		case StatusTranslated:
			s.cache.Put(f.key, res.Translation)
			delete(s.autoFailed, f.key)
		case StatusError:
			if f.hasAutoCaller && flightCtx.Err() == nil {
				s.markAutoFailedLocked(f.key)
			}
		}
	}
	close(f.done)
	s.mu.Unlock()
}

func (s *Service) markAutoFailedLocked(key [32]byte) {
	if _, exists := s.autoFailed[key]; exists {
		return
	}
	for len(s.autoFailed) >= maxAutoFailedEntries && len(s.autoFailedOrder) > 0 {
		oldest := s.autoFailedOrder[0]
		s.autoFailedOrder = s.autoFailedOrder[1:]
		delete(s.autoFailed, oldest)
	}
	s.autoFailed[key] = struct{}{}
	s.autoFailedOrder = append(s.autoFailedOrder, key)
}

func (s *Service) clearAutoFailedLocked() {
	clear(s.autoFailed)
	s.autoFailedOrder = nil
}

// Drain cancels all in-flight translation requests, waits for every decoupled
// singleflight goroutine to exit, and closes idle HTTP connections.
func (s *Service) Drain() {
	s.mu.Lock()
	var client *openaiclient.Client
	if !s.drained {
		s.drained = true
		s.gen++
		if s.genCancel != nil {
			s.genCancel()
		}
		s.flights = make(map[[32]byte]*flight)
		client = s.client
		s.client = nil
	}
	s.mu.Unlock()

	s.wg.Wait()
	if client != nil {
		client.CloseIdleConnections()
	}
}

// Idle reports whether there are currently no active in-flight translation goroutines.
func (s *Service) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeFlights == 0
}

// CacheStats returns the current number of cached translations and their total byte size.
func (s *Service) CacheStats() (entries int, bytes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.Len(), s.cache.Bytes()
}

// Probe validates cfg and performs a minimal one-shot non-streaming chat completion
// against the configured endpoint, closing idle connections before returning.
func Probe(ctx context.Context, raw Config) error {
	cfg := normalizeConfig(raw)
	timeout := cfg.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	maxTokens := DefaultProbeMaxTokens
	if cfg.ReasoningEffort == "high" || cfg.ReasoningEffort == "xhigh" {
		maxTokens = DefaultHighEffortProbeMaxTokens
	}
	client, err := openaiclient.NewClient(openaiclient.ClientConfig{
		BaseURL:         cfg.BaseURL,
		APIKey:          cfg.APIKey,
		Model:           cfg.Model,
		ReasoningEffort: cfg.ReasoningEffort,
		MaxTokens:       maxTokens,
		RequestTimeout:  timeout,
		MaxRetries:      -1,
		ExtraBody:       nil,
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
		return &probeError{msg: formatErrorReason(err, cfg.APIKey), cause: err}
	}
	if strings.TrimSpace(resp.Content) == "" {
		if resp.FinishReason == "length" {
			return errors.New("输出被截断：模型可能消耗过多思考 token，建议将思考强度设为关闭思考或更低档位")
		}
		return errors.New("thinktranslate: model returned empty content")
	}
	return nil
}

type probeError struct {
	msg   string
	cause error
}

func (e *probeError) Error() string { return e.msg }
func (e *probeError) Unwrap() error { return e.cause }

func formatErrorReason(err error, secret string) string {
	if err == nil {
		return ""
	}
	var apiErr *openaiclient.APIStatusError
	if errors.As(err, &apiErr) {
		reason := httpStatusReason(apiErr.StatusCode)
		if detail := sanitizeErrorSnippet(extractJSONErrorDetail(apiErr.Body), secret, maxErrorDetailRunes); detail != "" {
			return fmt.Sprintf("HTTP %d（%s：%s）", apiErr.StatusCode, reason, detail)
		}
		return fmt.Sprintf("HTTP %d（%s）", apiErr.StatusCode, reason)
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "请求已取消"
	case errors.Is(err, context.DeadlineExceeded):
		return "上游请求超时"
	case errors.Is(err, openaiclient.ErrCrossOriginRedirect):
		return "拒绝跨源重定向"
	case errors.Is(err, openaiclient.ErrTooManyRedirects):
		return "重定向次数过多"
	default:
		return sanitizeErrorSnippet(err.Error(), secret, maxErrorDetailRunes)
	}
}

func httpStatusReason(code int) string {
	switch code {
	case http.StatusBadRequest:
		return "请求参数无效"
	case http.StatusUnauthorized:
		return "认证失败，请检查 API Key"
	case http.StatusForbidden:
		return "无访问权限"
	case http.StatusNotFound:
		return "接口地址或模型不存在"
	case http.StatusTooManyRequests:
		return "请求频率或额度受限"
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "上游服务暂不可用"
	default:
		return "上游返回异常"
	}
}

func extractJSONErrorDetail(body string) string {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") {
		return ""
	}
	var parsed struct {
		Error *struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Code    any    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return ""
	}
	var code, msg string
	if parsed.Error != nil {
		code = jsonScalarString(parsed.Error.Code)
		msg = strings.TrimSpace(parsed.Error.Message)
	}
	if code == "" {
		code = jsonScalarString(parsed.Code)
	}
	if msg == "" {
		msg = strings.TrimSpace(parsed.Message)
	}
	switch {
	case code != "" && msg != "":
		return code + ": " + msg
	case msg != "":
		return msg
	default:
		return code
	}
}

func jsonScalarString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strings.TrimSpace(fmt.Sprintf("%.0f", x))
	default:
		return ""
	}
}

func sanitizeErrorSnippet(raw, secret string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = openaiclient.RedactSecret(s, secret)
	s = redact.Text(s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	cut := byteIndexAfterRunes(s, maxRunes)
	return s[:cut] + "…"
}
