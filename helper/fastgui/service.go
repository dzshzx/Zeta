package fastgui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// EndpointRuntimeConfig holds the runtime parameters for one explicit failover endpoint.
type EndpointRuntimeConfig struct {
	EndpointID      string
	EndpointName    string
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
}

// ServiceConfig configures the managed FastGUI Service runtime state for the active endpoint
// and its explicit failover pool.
type ServiceConfig struct {
	Enabled           bool
	EndpointID        string
	EndpointName      string
	BaseURL           string
	APIKey            string
	Model             string
	ReasoningEffort   string
	MaxTurns          int
	StandbyCount      int
	ConfigError       string
	FailoverEndpoints []EndpointRuntimeConfig
	FailoverCooldown  time.Duration
	Now               func() time.Time
	// RequestTimeout, MaxRetries, RetryBackoff, and HTTPClient are optional overrides (primarily for tests).
	RequestTimeout time.Duration
	MaxRetries     int
	RetryBackoff   time.Duration
	HTTPClient     *http.Client
}

type failoverSlot struct {
	cfg    EndpointRuntimeConfig
	client *Client
}

// Service manages the active FastGUI model client with gentle hot-reload, master-switch
// cancellation, graceful draining, and explicit 2B failover state machine.
// It structurally satisfies core.Drainer and Idle().
type Service struct {
	mu             sync.Mutex
	cfg            ServiceConfig
	client         *Client
	failoverSlots  []failoverSlot
	cfgGen         uint64
	failoverIdx    int
	cooldownUntil  time.Time
	failoverReason string
	runCtx         context.Context
	runCancel      context.CancelFunc
	drained        bool
	active         int
	wg             sync.WaitGroup
}

// NewService creates a managed FastGUI Service and applies cfg.
func NewService(cfg ServiceConfig) *Service {
	runCtx, runCancel := context.WithCancel(context.Background())
	s := &Service{
		runCtx:      runCtx,
		runCancel:   runCancel,
		failoverIdx: -1,
	}
	_ = s.UpdateConfig(cfg)
	return s
}

func normalizeEndpointRuntimeConfig(ep EndpointRuntimeConfig) EndpointRuntimeConfig {
	ep.EndpointID = strings.TrimSpace(ep.EndpointID)
	ep.EndpointName = strings.TrimSpace(ep.EndpointName)
	ep.BaseURL = strings.TrimRight(strings.TrimSpace(ep.BaseURL), "/")
	ep.APIKey = strings.TrimSpace(ep.APIKey)
	ep.Model = strings.TrimSpace(ep.Model)
	ep.ReasoningEffort = strings.TrimSpace(ep.ReasoningEffort)
	return ep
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
	if cfg.FailoverCooldown < 0 {
		cfg.FailoverCooldown = 0
	}
	if len(cfg.FailoverEndpoints) > 0 {
		clean := make([]EndpointRuntimeConfig, 0, len(cfg.FailoverEndpoints))
		for _, ep := range cfg.FailoverEndpoints {
			ep = normalizeEndpointRuntimeConfig(ep)
			if ep.BaseURL == "" || ep.Model == "" {
				continue
			}
			if cfg.EndpointID != "" && ep.EndpointID == cfg.EndpointID {
				continue
			}
			clean = append(clean, ep)
		}
		if len(clean) > 0 {
			cfg.FailoverEndpoints = clean
		} else {
			cfg.FailoverEndpoints = nil
		}
	} else {
		cfg.FailoverEndpoints = nil
	}
	return cfg
}

func (s *Service) nowTime(cfg ServiceConfig) time.Time {
	if cfg.Now != nil {
		return cfg.Now()
	}
	return time.Now()
}

func effectiveFailoverCooldown(cfg ServiceConfig) time.Duration {
	if cfg.FailoverCooldown > 0 {
		return cfg.FailoverCooldown
	}
	return DefaultFailoverCooldown
}

func buildEndpointClient(ep EndpointRuntimeConfig, cfg ServiceConfig) (*Client, error) {
	return NewClient(ClientConfig{
		BaseURL:         ep.BaseURL,
		APIKey:          ep.APIKey,
		Model:           ep.Model,
		ReasoningEffort: ep.ReasoningEffort,
		MaxTokens:       DefaultMaxTokens,
		RequestTimeout:  cfg.RequestTimeout,
		MaxRetries:      cfg.MaxRetries,
		RetryBackoff:    cfg.RetryBackoff,
		HTTPClient:      cfg.HTTPClient,
	})
}

func buildServiceClient(cfg ServiceConfig) (*Client, error) {
	if !cfg.Enabled || cfg.ConfigError != "" || cfg.BaseURL == "" || cfg.Model == "" {
		return nil, nil
	}
	return buildEndpointClient(EndpointRuntimeConfig{
		EndpointID:      cfg.EndpointID,
		EndpointName:    cfg.EndpointName,
		BaseURL:         cfg.BaseURL,
		APIKey:          cfg.APIKey,
		Model:           cfg.Model,
		ReasoningEffort: cfg.ReasoningEffort,
	}, cfg)
}

func buildFailoverSlots(cfg ServiceConfig) []failoverSlot {
	if !cfg.Enabled || cfg.ConfigError != "" || len(cfg.FailoverEndpoints) == 0 {
		return nil
	}
	slots := make([]failoverSlot, 0, len(cfg.FailoverEndpoints))
	for _, ep := range cfg.FailoverEndpoints {
		cl, err := buildEndpointClient(ep, cfg)
		if err != nil {
			continue
		}
		slots = append(slots, failoverSlot{cfg: ep, client: cl})
	}
	return slots
}

func closeFailoverSlots(slots []failoverSlot) {
	for _, sl := range slots {
		if sl.client != nil {
			sl.client.CloseIdleConnections()
		}
	}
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

func sameFailoverConfig(a, b ServiceConfig) bool {
	return a.Enabled == b.Enabled &&
		(a.ConfigError == "") == (b.ConfigError == "") &&
		a.RequestTimeout == b.RequestTimeout &&
		a.MaxRetries == b.MaxRetries &&
		a.RetryBackoff == b.RetryBackoff &&
		a.HTTPClient == b.HTTPClient &&
		slices.Equal(a.FailoverEndpoints, b.FailoverEndpoints)
}

func sameServiceConfig(a, b ServiceConfig) bool {
	return sameClientConfig(a, b) &&
		sameFailoverConfig(a, b) &&
		a.EndpointID == b.EndpointID &&
		a.EndpointName == b.EndpointName &&
		a.MaxTurns == b.MaxTurns &&
		a.StandbyCount == b.StandbyCount &&
		a.ConfigError == b.ConfigError &&
		a.FailoverCooldown == b.FailoverCooldown
}

// UpdateConfig hot-reloads the service configuration:
//   - Metadata-only changes (EndpointID, EndpointName, MaxTurns, StandbyCount, or changing
//     one non-empty ConfigError to another): update s.cfg in place while preserving the warm client pool.
//   - Gentle hot-reload (Enabled stays true): builds the new client outside the lock,
//     swaps s.cfg/s.client under lock without canceling in-flight tasks, and closes idle
//     connections on the replaced client outside the lock.
//   - Switching EndpointID or changing primary/failover endpoint config immediately resets failover state.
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
	if sameServiceConfig(s.cfg, next) && (s.client != nil) == wantClient {
		s.cfg.Now = next.Now
		s.mu.Unlock()
		return nil
	}
	primarySame := sameClientConfig(s.cfg, next) && (s.client != nil) == wantClient
	failoverSame := sameFailoverConfig(s.cfg, next)
	if primarySame && failoverSame {
		if s.cfg.EndpointID != next.EndpointID {
			s.failoverIdx = -1
			s.cooldownUntil = time.Time{}
			s.failoverReason = ""
			s.cfgGen++
		}
		s.cfg = next
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	var newClient *Client
	var buildErr error
	if !primarySame {
		newClient, buildErr = buildServiceClient(next)
	}
	var newSlots []failoverSlot
	if !failoverSame {
		newSlots = buildFailoverSlots(next)
	}

	s.mu.Lock()
	if s.drained {
		s.mu.Unlock()
		if newClient != nil {
			newClient.CloseIdleConnections()
		}
		closeFailoverSlots(newSlots)
		return buildErr
	}

	resetFailover := s.cfg.EndpointID != next.EndpointID || !sameClientConfig(s.cfg, next) || !sameFailoverConfig(s.cfg, next)
	var oldClient *Client
	if !primarySame {
		oldClient = s.client
		s.client = newClient
	}
	var oldSlots []failoverSlot
	if !failoverSame {
		oldSlots = s.failoverSlots
		s.failoverSlots = newSlots
	}

	var oldCancel context.CancelFunc
	if s.cfg.Enabled && !next.Enabled {
		oldCancel = s.runCancel
		s.runCtx, s.runCancel = context.WithCancel(context.Background())
	}
	s.cfg = next
	if resetFailover {
		s.failoverIdx = -1
		s.cooldownUntil = time.Time{}
		s.failoverReason = ""
		s.cfgGen++
	}
	s.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	if oldClient != nil && oldClient != newClient {
		oldClient.CloseIdleConnections()
	}
	closeFailoverSlots(oldSlots)
	return buildErr
}

func formatFailoverWarning(backupName, primaryName, reason string) string {
	bName := strings.TrimSpace(backupName)
	if bName == "" {
		bName = "备用端点"
	}
	pName := strings.TrimSpace(primaryName)
	if pName == "" {
		pName = "主用端点"
	}
	return fmt.Sprintf("已自动降级至备用端点「%s」（主端点「%s」故障：%s）", bName, pName, strings.TrimSpace(reason))
}

// Run executes a single FastGUI task against the currently active client snapshot with
// explicit 2B failover support. In-flight tasks keep using their local client across gentle
// hot-reloads and close idle connections on exit if superseded.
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

	primaryClient := s.client
	slots := make([]failoverSlot, len(s.failoverSlots))
	copy(slots, s.failoverSlots)
	svcCfg := s.cfg
	startGen := s.cfgGen
	runCtx := s.runCtx
	now := s.nowTime(svcCfg)
	inCooldown := s.failoverIdx >= 0 && s.failoverIdx < len(slots) && now.Before(s.cooldownUntil)
	activeFailoverIdx := s.failoverIdx
	activeFailoverReason := s.failoverReason
	wasDegraded := s.failoverIdx >= 0

	s.active++
	s.wg.Add(1)
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		superseded := s.client != primaryClient
		s.active--
		s.mu.Unlock()
		if superseded && primaryClient != nil {
			primaryClient.CloseIdleConnections()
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
	if opts.StandbyCount <= 0 && svcCfg.StandbyCount > 0 {
		opts.StandbyCount = svcCfg.StandbyCount
	}

	runOnSlot := func(slot failoverSlot, primaryReason string) (RunResult, error, error) {
		slotOpts := opts
		slotOpts.EndpointName = slot.cfg.EndpointName
		res, err, rawErr := NewExecutor(slot.client, caller, slotOpts).run(taskCtx, task)
		res.EndpointID = slot.cfg.EndpointID
		res.EndpointName = slot.cfg.EndpointName
		if err == nil {
			res.FailoverFrom = svcCfg.EndpointName
			res.FailoverReason = primaryReason
			warn := formatFailoverWarning(slot.cfg.EndpointName, svcCfg.EndpointName, primaryReason)
			res.Warnings = append([]string{warn}, res.Warnings...)
		}
		return res, err, rawErr
	}

	recordFailover := func(idx int, reason string) {
		s.mu.Lock()
		if s.cfgGen == startGen {
			s.failoverIdx = idx
			s.cooldownUntil = s.nowTime(svcCfg).Add(effectiveFailoverCooldown(svcCfg))
			s.failoverReason = reason
		}
		s.mu.Unlock()
	}

	clearFailover := func() {
		s.mu.Lock()
		if s.cfgGen == startGen {
			s.failoverIdx = -1
			s.cooldownUntil = time.Time{}
			s.failoverReason = ""
		}
		s.mu.Unlock()
	}

	tryFailoverSlots := func(skipIdx int, reason string) (RunResult, error, bool) {
		for i, sl := range slots {
			if i == skipIdx {
				continue
			}
			fbRes, fbErr, fbRaw := runOnSlot(sl, reason)
			if fbErr == nil {
				recordFailover(i, reason)
				return fbRes, nil, true
			}
			if taskCtx.Err() != nil || !IsFailoverableError(fbRaw) {
				return fbRes, fbErr, true
			}
		}
		return RunResult{}, nil, false
	}

	// 冷却期内直接使用当前健康降级备用，同样写入醒目 Warnings。
	if inCooldown {
		res, err, rawErr := runOnSlot(slots[activeFailoverIdx], activeFailoverReason)
		if err == nil || taskCtx.Err() != nil || !IsFailoverableError(rawErr) {
			return res, err
		}
		// 若当前降级备用也发生可故障转移错误，继续尝试其余允许的备用端点。
		if fbRes, fbErr, handled := tryFailoverSlots(activeFailoverIdx, activeFailoverReason); handled {
			return fbRes, fbErr
		}
		return res, err
	}

	// 正常态或冷却到期：先尝试主用端点。
	primaryOpts := opts
	if primaryOpts.EndpointName == "" {
		primaryOpts.EndpointName = svcCfg.EndpointName
	}
	res, err, rawErr := NewExecutor(primaryClient, caller, primaryOpts).run(taskCtx, task)
	res.EndpointID = svcCfg.EndpointID
	if res.EndpointName == "" {
		res.EndpointName = svcCfg.EndpointName
	}
	if err == nil {
		if wasDegraded {
			clearFailover()
		}
		return res, nil
	}
	if taskCtx.Err() != nil || !IsFailoverableError(rawErr) || len(slots) == 0 {
		return res, err
	}

	primaryReason := FormatAPIError(rawErr, svcCfg.APIKey)
	if fbRes, fbErr, handled := tryFailoverSlots(-1, primaryReason); handled {
		return fbRes, fbErr
	}
	return res, err
}

// Drain cancels all in-flight tasks, rebuilds runCtx/runCancel, waits for every task
// (including its defer release_gui cleanup) to complete, and closes idle HTTP connections.
func (s *Service) Drain() {
	s.mu.Lock()
	var oldClient *Client
	var oldSlots []failoverSlot
	var oldCancel context.CancelFunc
	if !s.drained {
		s.drained = true
		oldCancel = s.runCancel
		s.runCtx, s.runCancel = context.WithCancel(context.Background())
		oldClient = s.client
		s.client = nil
		oldSlots = s.failoverSlots
		s.failoverSlots = nil
	}
	s.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	s.wg.Wait()
	if oldClient != nil {
		oldClient.CloseIdleConnections()
	}
	closeFailoverSlots(oldSlots)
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
