package thinktranslate

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/openaiclient"
)

const (
	// DefaultRequestTimeout is the per-request upstream timeout for thinking translations.
	DefaultRequestTimeout = 25 * time.Second
	// DefaultMaxTokens caps completion length to prevent truncating long thinking blocks.
	DefaultMaxTokens = 8192
	// DefaultMaxConcurrent caps simultaneous upstream translation calls per Service.
	DefaultMaxConcurrent = 2

	maxAutoFailedEntries = 1024
)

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
	Enabled bool
	BaseURL string
	APIKey  string
	Model   string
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
		ReasoningEffort: "",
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
	endpointChanged := next.BaseURL != old.BaseURL || next.Model != old.Model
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
	key := cacheKey(normLang, req.Text)

	s.mu.Lock()
	if s.drained || !s.cfg.Enabled || s.client == nil {
		s.mu.Unlock()
		return Result{Status: StatusDisabled}
	}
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
		s.activeFlights++
		s.wg.Add(1)
		go s.runFlight(flightCtx, f, startGen, client, normLang, req.Text)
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

	resp, err := client.Chat(flightCtx, openaiclient.ChatRequest{
		Messages: buildTranslationMessages(normLang, sourceText),
	})
	if err != nil {
		s.finishFlight(f, startGen, flightCtx, Result{Status: StatusError, Reason: err.Error()})
		return
	}
	translated := strings.TrimSpace(resp.Content)
	if translated == "" {
		s.finishFlight(f, startGen, flightCtx, Result{Status: StatusError, Reason: "empty translation response"})
		return
	}
	translated = strings.Clone(translated)
	s.finishFlight(f, startGen, flightCtx, Result{Status: StatusTranslated, Translation: translated})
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
	client, err := openaiclient.NewClient(openaiclient.ClientConfig{
		BaseURL:         cfg.BaseURL,
		APIKey:          cfg.APIKey,
		Model:           cfg.Model,
		MaxTokens:       32,
		RequestTimeout:  timeout,
		MaxRetries:      -1,
		ReasoningEffort: "",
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
		return err
	}
	if strings.TrimSpace(resp.Content) == "" {
		return errors.New("thinktranslate: model returned empty content")
	}
	return nil
}
