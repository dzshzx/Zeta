package fastgui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ServiceConfig configures the managed FastGUI Service runtime state for the active endpoint.
type ServiceConfig struct {
	Enabled         bool
	EndpointID      string
	EndpointName    string
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
	MaxTurns        int
	StandbyCount    int
	ConfigError     string
	// RequestTimeout, MaxRetries, RetryBackoff, and HTTPClient are optional overrides (primarily for tests).
	RequestTimeout time.Duration
	MaxRetries     int
	RetryBackoff   time.Duration
	HTTPClient     *http.Client
}

// Service manages the active FastGUI model client with gentle hot-reload, master-switch
// cancellation, and graceful draining. It structurally satisfies core.Drainer and Idle().
type Service struct {
	mu        sync.Mutex
	cfg       ServiceConfig
	client    *Client
	runCtx    context.Context
	runCancel context.CancelFunc
	drained   bool
	active    int
	wg        sync.WaitGroup
}

// NewService creates a managed FastGUI Service and applies cfg.
func NewService(cfg ServiceConfig) *Service {
	runCtx, runCancel := context.WithCancel(context.Background())
	s := &Service{
		runCtx:    runCtx,
		runCancel: runCancel,
	}
	_ = s.UpdateConfig(cfg)
	return s
}

func normalizeServiceConfig(cfg ServiceConfig) ServiceConfig {
	cfg.EndpointID = strings.TrimSpace(cfg.EndpointID)
	cfg.EndpointName = strings.TrimSpace(cfg.EndpointName)
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.ReasoningEffort = strings.TrimSpace(cfg.ReasoningEffort)
	cfg.ConfigError = strings.TrimSpace(cfg.ConfigError)
	if cfg.MaxTurns < 0 {
		cfg.MaxTurns = 0
	}
	if cfg.StandbyCount < 0 {
		cfg.StandbyCount = 0
	}
	return cfg
}

func buildServiceClient(cfg ServiceConfig) (*Client, error) {
	if !cfg.Enabled || cfg.ConfigError != "" || cfg.BaseURL == "" || cfg.Model == "" {
		return nil, nil
	}
	return NewClient(ClientConfig{
		BaseURL:         cfg.BaseURL,
		APIKey:          cfg.APIKey,
		Model:           cfg.Model,
		ReasoningEffort: cfg.ReasoningEffort,
		MaxTokens:       DefaultMaxTokens,
		RequestTimeout:  cfg.RequestTimeout,
		MaxRetries:      cfg.MaxRetries,
		RetryBackoff:    cfg.RetryBackoff,
		HTTPClient:      cfg.HTTPClient,
	})
}

func sameClientConfig(a, b ServiceConfig) bool {
	return a.Enabled == b.Enabled &&
		(a.ConfigError == "") == (b.ConfigError == "") &&
		a.BaseURL == b.BaseURL &&
		a.APIKey == b.APIKey &&
		a.Model == b.Model &&
		a.ReasoningEffort == b.ReasoningEffort &&
		a.RequestTimeout == b.RequestTimeout &&
		a.MaxRetries == b.MaxRetries &&
		a.RetryBackoff == b.RetryBackoff &&
		a.HTTPClient == b.HTTPClient
}

// UpdateConfig hot-reloads the service configuration:
//   - Metadata-only changes (EndpointID, EndpointName, MaxTurns, StandbyCount, or changing
//     one non-empty ConfigError to another): update s.cfg in place while preserving the warm client pool.
//   - Gentle hot-reload (Enabled stays true): builds the new client outside the lock,
//     swaps s.cfg/s.client under lock without canceling in-flight tasks, and closes idle
//     connections on the replaced client outside the lock.
//   - Disabling the master switch (Enabled: true -> false): cancels the single runCancel
//     and creates a fresh runCtx/runCancel pair so re-enabling works cleanly.
func (s *Service) UpdateConfig(raw ServiceConfig) error {
	next := normalizeServiceConfig(raw)
	wantClient := next.Enabled && next.ConfigError == "" && next.BaseURL != "" && next.Model != ""

	s.mu.Lock()
	if s.drained {
		s.mu.Unlock()
		return nil
	}
	if next == s.cfg && (s.client != nil) == wantClient {
		s.mu.Unlock()
		return nil
	}
	if sameClientConfig(s.cfg, next) && (s.client != nil) == wantClient {
		s.cfg = next
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	newClient, buildErr := buildServiceClient(next)

	s.mu.Lock()
	if s.drained {
		s.mu.Unlock()
		if newClient != nil {
			newClient.CloseIdleConnections()
		}
		return buildErr
	}
	if sameClientConfig(s.cfg, next) && (s.client != nil) == (newClient != nil) {
		s.cfg = next
		s.mu.Unlock()
		if newClient != nil {
			newClient.CloseIdleConnections()
		}
		return buildErr
	}

	oldClient := s.client
	var oldCancel context.CancelFunc
	if s.cfg.Enabled && !next.Enabled {
		oldCancel = s.runCancel
		s.runCtx, s.runCancel = context.WithCancel(context.Background())
	}
	s.cfg = next
	s.client = newClient
	s.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	if oldClient != nil && oldClient != newClient {
		oldClient.CloseIdleConnections()
	}
	return buildErr
}

// Run executes a single FastGUI task against the currently active client snapshot.
// In-flight tasks keep using their local client across gentle hot-reloads and close
// idle connections on exit if superseded.
func (s *Service) Run(ctx context.Context, caller MCPCaller, task string, opts Config) (RunResult, error) {
	s.mu.Lock()
	if s.drained {
		s.mu.Unlock()
		return RunResult{Status: StatusError, Error: ErrServiceDrained.Error()}, ErrServiceDrained
	}
	if !s.cfg.Enabled {
		s.mu.Unlock()
		return RunResult{Status: StatusError, Error: ErrServiceDisabled.Error()}, ErrServiceDisabled
	}
	if s.cfg.ConfigError != "" {
		msg := sanitizeErrorSnippet(s.cfg.ConfigError, s.cfg.APIKey, maxErrorDetailRunes)
		ep := s.cfg.EndpointName
		s.mu.Unlock()
		return RunResult{Status: StatusError, EndpointName: ep, Error: msg}, errors.New(msg)
	}
	if s.client == nil {
		ep := s.cfg.EndpointName
		s.mu.Unlock()
		return RunResult{Status: StatusError, EndpointName: ep, Error: ErrNotConfigured.Error()}, ErrNotConfigured
	}
	if caller == nil {
		ep := s.cfg.EndpointName
		s.mu.Unlock()
		return RunResult{Status: StatusError, EndpointName: ep, Error: ErrEmptyConfig.Error()}, ErrEmptyConfig
	}
	if ctx.Err() != nil {
		ep := s.cfg.EndpointName
		s.mu.Unlock()
		return RunResult{Status: StatusCancelled, EndpointName: ep}, ctx.Err()
	}

	client := s.client
	svcCfg := s.cfg
	runCtx := s.runCtx
	s.active++
	s.wg.Add(1)
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		superseded := s.client != client
		s.active--
		s.mu.Unlock()
		if superseded && client != nil {
			client.CloseIdleConnections()
		}
		s.wg.Done()
	}()

	taskCtx, taskCancel := context.WithCancel(ctx)
	stopLink := context.AfterFunc(runCtx, taskCancel)
	if runCtx.Err() != nil {
		taskCancel()
	}
	defer func() {
		stopLink()
		taskCancel()
	}()

	if opts.MaxTurns <= 0 && svcCfg.MaxTurns > 0 {
		opts.MaxTurns = svcCfg.MaxTurns
	}
	if opts.EndpointName == "" {
		opts.EndpointName = svcCfg.EndpointName
	}
	if opts.StandbyCount <= 0 && svcCfg.StandbyCount > 0 {
		opts.StandbyCount = svcCfg.StandbyCount
	}

	return NewExecutor(client, caller, opts).Run(taskCtx, task)
}

// Drain cancels all in-flight tasks, rebuilds runCtx/runCancel, waits for every task
// (including its defer release_gui cleanup) to complete, and closes idle HTTP connections.
func (s *Service) Drain() {
	s.mu.Lock()
	var oldClient *Client
	var oldCancel context.CancelFunc
	if !s.drained {
		s.drained = true
		oldCancel = s.runCancel
		s.runCtx, s.runCancel = context.WithCancel(context.Background())
		oldClient = s.client
		s.client = nil
	}
	s.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	s.wg.Wait()
	if oldClient != nil {
		oldClient.CloseIdleConnections()
	}
}

// Idle reports whether there are currently no in-flight FastGUI tasks.
func (s *Service) Idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active == 0
}

// Ready reports whether the service is enabled, not drained, and has a valid active client.
func (s *Service) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.drained && s.cfg.Enabled && s.client != nil
}

// Config returns a snapshot of the current ServiceConfig.
func (s *Service) Config() ServiceConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}
