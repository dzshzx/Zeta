package harnesscfg

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestStoreRelayDefaultModelOverrideAndCatalogFallback(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	write(t, codexSettingsPath(home), "model = \"local-model\"\n")

	relayModel := "relay-model"
	s := mustHarness(NewWithOptions(home, Options{
		Relay: func(harnessdef.Harness, string) RelayOps {
			return RelayOps{
				Active: func() bool { return true },
				ReadCatalog: func(context.Context) (ModelCatalog, error) {
					return ModelCatalog{
						Relay:  "gw",
						Model:  relayModel,
						Models: []RelayModel{{ID: "relay-model"}},
					}, nil
				},
				DefaultModel: func(context.Context) (string, error) { return relayModel, nil },
				SetDefaultModel: func(_ context.Context, model string) (bool, error) {
					relayModel = strings.TrimSpace(model)
					return true, nil
				},
			}
		},
	}), "codex")

	d, err := s.Defaults(ctx)
	if err != nil || d.Model != "relay-model" {
		t.Fatalf("Defaults = %+v, err=%v", d, err)
	}
	d, err = s.SetDefaultSpeed(ctx, "fast")
	if err != nil || d.Model != "relay-model" || d.Speed != "priority" {
		t.Fatalf("SetDefaultSpeed = %+v, err=%v", d, err)
	}

	d, err = s.SetDefaultModel(ctx, "relay-model-2")
	if err != nil || d.Model != "relay-model-2" {
		t.Fatalf("SetDefaultModel = %+v, err=%v", d, err)
	}
	if raw := read(t, codexSettingsPath(home)); !strings.Contains(raw, "local-model") || strings.Contains(raw, "relay-model-2") {
		t.Fatalf("relay SetDefaultModel should not overwrite local config.toml:\n%s", raw)
	}

	d, err = s.SetDefaultModel(ctx, "")
	if err != nil || d.Model != "local-model" {
		t.Fatalf("SetDefaultModel(clear) = %+v, err=%v", d, err)
	}
	cat, err := s.ModelCatalog(ctx)
	if err != nil || cat.Relay != "gw" || cat.Model != "local-model" || len(cat.Models) != 1 {
		t.Fatalf("ModelCatalog = %+v, err=%v", cat, err)
	}
}

func TestAgyModelCatalogProbeDeduplicatesConcurrentCalls(t *testing.T) {
	home := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32

	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(_ context.Context, probeHome string) (agyparse.ModelCatalog, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-release
			}
			cat := sampleAgyCatalog()
			_ = agyparse.SaveModelCatalog(probeHome, cat)
			return cat, nil
		},
	}), "agy")

	const n = 4
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Go(func() {
			cat, err := s.ModelCatalog(context.Background())
			if err != nil {
				errs <- err
				return
			}
			if len(cat.Models) == 0 {
				errs <- errors.New("empty catalog")
			}
		})
	}
	<-started
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent ModelCatalog probed %d times, want 1", got)
	}
}

func TestAgyModelCatalogFallsBackToStaleCacheOnProbeFailure(t *testing.T) {
	home := t.TempDir()
	stale := sampleAgyCatalog()
	stale.UpdatedAt = time.Now().Add(-48 * time.Hour).Unix()
	if err := agyparse.SaveModelCatalog(home, stale); err != nil {
		t.Fatal(err)
	}

	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) {
			return agyparse.ModelCatalog{}, errors.New("probe boom")
		},
	}), "agy")

	cat, err := s.ModelCatalog(context.Background())
	if err != nil || len(cat.Models) != len(stale.Models) {
		t.Fatalf("stale fallback ModelCatalog = %+v, err=%v", cat, err)
	}
}
