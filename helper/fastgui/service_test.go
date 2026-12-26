package fastgui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestService_SatisfiesDrainerAndIdle(t *testing.T) {
	var _ interface {
		Drain()
		Idle() bool
	} = (*Service)(nil)

	svc := NewService(ServiceConfig{})
	if !svc.Idle() {
		t.Fatalf("new service must start Idle() == true")
	}
	if svc.Ready() {
		t.Fatalf("disabled service must report Ready() == false")
	}
}

func TestService_GentleHotReloadKeepsInFlightAndSwitchesNewTasks(t *testing.T) {
	ep1Started := make(chan struct{})
	ep1Release := make(chan struct{})
	var ep1Calls, ep2Calls atomic.Int32

	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ep1Calls.Add(1)
		close(ep1Started)
		<-ep1Release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"from-ep1"}}]}`))
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ep2Calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"from-ep2"}}]}`))
	}))
	defer srv2.Close()

	svc := NewService(ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Endpoint 1",
		BaseURL:      srv1.URL,
		APIKey:       "k1",
		Model:        "m1",
		MaxTurns:     5,
		StandbyCount: 1,
	})
	if !svc.Ready() {
		t.Fatalf("expected Ready() == true")
	}

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	type runOut struct {
		res RunResult
		err error
	}
	t1Done := make(chan runOut, 1)
	go func() {
		res, err := svc.Run(context.Background(), caller, "task1", Config{})
		t1Done <- runOut{res: res, err: err}
	}()

	<-ep1Started
	if svc.Idle() {
		t.Fatalf("Idle() must be false while task1 is in flight")
	}

	// Gentle hot-reload: Enabled stays true while switching endpoint, key, model, MaxTurns.
	// Must NOT cancel in-flight task1!
	if err := svc.UpdateConfig(ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep2",
		EndpointName: "Endpoint 2",
		BaseURL:      srv2.URL,
		APIKey:       "k2",
		Model:        "m2",
		MaxTurns:     12,
		StandbyCount: 1,
	}); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}

	// New task2 immediately uses ep2.
	res2, err2 := svc.Run(context.Background(), caller, "task2", Config{})
	if err2 != nil {
		t.Fatalf("task2 err: %v", err2)
	}
	if res2.Status != StatusCompleted || res2.Reply != "from-ep2" || res2.EndpointName != "Endpoint 2" {
		t.Fatalf("task2 unexpected result: %+v", res2)
	}

	// Release task1: it must finish cleanly on old client ep1 without cancellation.
	close(ep1Release)
	out1 := <-t1Done
	if out1.err != nil {
		t.Fatalf("task1 should NOT be canceled by gentle hot-reload, got err=%v", out1.err)
	}
	if out1.res.Status != StatusCompleted || out1.res.Reply != "from-ep1" || out1.res.EndpointName != "Endpoint 1" {
		t.Fatalf("task1 unexpected result: %+v", out1.res)
	}
	if !svc.Idle() {
		t.Fatalf("expected Idle() == true after all tasks finish")
	}
	if ep1Calls.Load() != 1 || ep2Calls.Load() != 1 {
		t.Fatalf("calls ep1=%d ep2=%d, want 1/1", ep1Calls.Load(), ep2Calls.Load())
	}
}

func TestService_DisableCancelsInFlightAndReEnableWorks(t *testing.T) {
	reqStarted := make(chan struct{})
	stopSrv := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-reqStarted:
		default:
			close(reqStarted)
		}
		if r.Header.Get("Authorization") == "Bearer k2" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"back-online"}}]}`))
			return
		}
		select {
		case <-r.Context().Done():
		case <-stopSrv:
		}
	}))
	defer srv.Close()
	defer close(stopSrv)

	svc := NewService(ServiceConfig{
		Enabled:      true,
		EndpointName: "ep1",
		BaseURL:      srv.URL,
		APIKey:       "k1",
		Model:        "m1",
	})
	defer svc.Drain()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	done := make(chan error, 1)
	var gotRes RunResult
	go func() {
		var err error
		gotRes, err = svc.Run(context.Background(), caller, "hang", Config{})
		done <- err
	}()

	<-reqStarted
	// Disable master switch: Enabled true -> false MUST cancel runCancel and rebuild runCtx/runCancel.
	if err := svc.UpdateConfig(ServiceConfig{
		Enabled:      false,
		EndpointName: "ep1",
		BaseURL:      srv.URL,
		APIKey:       "k1",
		Model:        "m1",
	}); err != nil {
		t.Fatalf("disable UpdateConfig: %v", err)
	}

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled after disable, got %v", err)
		}
		if gotRes.Status != StatusCancelled {
			t.Fatalf("expected StatusCancelled, got %+v", gotRes)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("in-flight task did not abort after Enabled true->false")
	}

	// Re-enabling must work cleanly on the rebuilt runCtx.
	if err := svc.UpdateConfig(ServiceConfig{
		Enabled:      true,
		EndpointName: "ep1",
		BaseURL:      srv.URL,
		APIKey:       "k2",
		Model:        "m1",
	}); err != nil {
		t.Fatalf("re-enable UpdateConfig: %v", err)
	}
	res, err := svc.Run(context.Background(), caller, "after-reenable", Config{})
	if err != nil {
		t.Fatalf("run after re-enable failed: %v", err)
	}
	if res.Status != StatusCompleted || res.Reply != "back-online" {
		t.Fatalf("unexpected result after re-enable: %+v", res)
	}
}

func TestService_DrainCancelsAndWaitsForDeferReleaseGUI(t *testing.T) {
	toolStarted := make(chan struct{})
	releaseStarted := make(chan struct{})
	allowReleaseFinish := make(chan struct{})
	var releaseCompleted atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
		]}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "open_app" {
				close(toolStarted)
				<-ctx.Done()
				return ToolResult{}, ctx.Err()
			}
			if name == "release_gui" {
				close(releaseStarted)
				<-allowReleaseFinish
				releaseCompleted.Store(true)
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
			}
			return ToolResult{}, nil
		},
	}

	svc := NewService(ServiceConfig{
		Enabled:      true,
		EndpointName: "ep1",
		BaseURL:      srv.URL,
		APIKey:       "k1",
		Model:        "m1",
	})

	runDone := make(chan RunResult, 1)
	go func() {
		res, _ := svc.Run(context.Background(), caller, "open settings", Config{ReleaseTimeout: 2 * time.Second})
		runDone <- res
	}()

	<-toolStarted

	drainDone := make(chan struct{})
	go func() {
		svc.Drain()
		close(drainDone)
	}()

	// Wait until defer release_gui starts; Drain MUST NOT return yet!
	<-releaseStarted
	select {
	case <-drainDone:
		t.Fatalf("Drain() returned before defer release_gui finished!")
	case <-time.After(30 * time.Millisecond):
	}

	// Let release_gui complete; Drain() must now return promptly and Idle() must be true.
	close(allowReleaseFinish)
	select {
	case <-drainDone:
	case <-time.After(2 * time.Second):
		t.Fatalf("Drain() did not return after defer release_gui finished")
	}
	if !releaseCompleted.Load() {
		t.Fatalf("expected release_gui completed before Drain() returned")
	}
	res := <-runDone
	if res.Status != StatusCancelled || !res.ReleasedGUI {
		t.Fatalf("expected StatusCancelled & ReleasedGUI=true, got %+v", res)
	}
	if !svc.Idle() {
		t.Fatalf("expected Idle() == true after Drain()")
	}

	// Calls after Drain() must fail closed.
	_, err := svc.Run(context.Background(), caller, "after-drain", Config{})
	if !errors.Is(err, ErrServiceDrained) {
		t.Fatalf("expected ErrServiceDrained after Drain, got %v", err)
	}
}

func TestService_ConfigErrorAndConcurrentHotReloadRaceFree(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	svc := NewService(ServiceConfig{
		Enabled:      true,
		EndpointName: "broken",
		BaseURL:      srv.URL,
		Model:        "m1",
		ConfigError:  "激活端点密钥文件缺失，请重新填写或切换备用端点",
	})
	if svc.Ready() {
		t.Fatalf("ConfigError must keep Ready() == false")
	}
	res, err := svc.Run(context.Background(), &fakeMCPCaller{tools: sampleAllTools()}, "x", Config{})
	if err == nil || res.Status != StatusError || !strings.Contains(res.Error, "密钥文件缺失") {
		t.Fatalf("expected ConfigError fail-closed, got res=%+v err=%v", res, err)
	}

	// Race stress: concurrent UpdateConfig + Run + Idle + Drain.
	svc2 := NewService(ServiceConfig{
		Enabled: true,
		BaseURL: srv.URL,
		Model:   "m1",
	})
	caller := &fakeMCPCaller{tools: sampleAllTools()}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 5 {
				_ = svc2.UpdateConfig(ServiceConfig{
					Enabled:      true,
					EndpointName: "ep",
					BaseURL:      srv.URL,
					Model:        "m1",
					MaxTurns:     5 + id + j,
				})
				_, _ = svc2.Run(context.Background(), caller, "hi", Config{})
				_ = svc2.Idle()
			}
		}(i)
	}
	wg.Wait()
	svc2.Drain()
	if !svc2.Idle() {
		t.Fatalf("expected Idle() == true after race test")
	}
}

func TestService_MetadataOnlyUpdateReusesClientPool(t *testing.T) {
	var mu sync.Mutex
	var remoteAddrs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		remoteAddrs = append(remoteAddrs, r.RemoteAddr)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	baseCfg := ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Endpoint 1",
		BaseURL:      srv.URL,
		APIKey:       "k1",
		Model:        "m1",
		MaxTurns:     10,
		StandbyCount: 1,
	}
	svc := NewService(baseCfg)
	defer svc.Drain()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	if _, err := svc.Run(context.Background(), caller, "warm", Config{}); err != nil {
		t.Fatalf("warm run: %v", err)
	}

	svc.mu.Lock()
	origClient := svc.client
	svc.mu.Unlock()
	if origClient == nil {
		t.Fatalf("expected initialized client")
	}

	// Update metadata only: EndpointID, EndpointName, MaxTurns, StandbyCount.
	metaCfg := baseCfg
	metaCfg.EndpointID = "ep1-renamed"
	metaCfg.EndpointName = "Endpoint 1 Renamed"
	metaCfg.MaxTurns = 25
	metaCfg.StandbyCount = 3
	if err := svc.UpdateConfig(metaCfg); err != nil {
		t.Fatalf("metadata UpdateConfig: %v", err)
	}

	svc.mu.Lock()
	afterMetaClient := svc.client
	svc.mu.Unlock()
	if afterMetaClient != origClient {
		t.Fatalf("metadata-only UpdateConfig must reuse existing *Client instance")
	}
	gotCfg := svc.Config()
	if gotCfg.EndpointID != "ep1-renamed" || gotCfg.EndpointName != "Endpoint 1 Renamed" || gotCfg.MaxTurns != 25 || gotCfg.StandbyCount != 3 {
		t.Fatalf("metadata not updated in place: %+v", gotCfg)
	}

	res, err := svc.Run(context.Background(), caller, "reuse", Config{})
	if err != nil {
		t.Fatalf("reuse run: %v", err)
	}
	if res.EndpointName != "Endpoint 1 Renamed" {
		t.Fatalf("EndpointName = %q, want updated metadata", res.EndpointName)
	}
	mu.Lock()
	addrCount := len(remoteAddrs)
	sameConn := addrCount == 2 && remoteAddrs[0] == remoteAddrs[1]
	mu.Unlock()
	if !sameConn {
		t.Fatalf("expected Keep-Alive connection reuse across metadata update, remoteAddrs=%v", remoteAddrs)
	}

	// Changing a client-affecting field must rebuild *Client.
	clientCfg := metaCfg
	clientCfg.Model = "m2"
	if err := svc.UpdateConfig(clientCfg); err != nil {
		t.Fatalf("client UpdateConfig: %v", err)
	}
	svc.mu.Lock()
	afterModelClient := svc.client
	svc.mu.Unlock()
	if afterModelClient == origClient {
		t.Fatalf("changing Model must rebuild *Client")
	}
}
