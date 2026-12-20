package harnesscfg

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/filelock"
	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
)

func assertSettingsLockFree(t *testing.T, home string) {
	t.Helper()
	unlock, err := filelock.TryLock(agyparse.SettingsLockPath(home))
	if err != nil {
		t.Errorf("ProbeAgyModels 被调用时 settings.lock 仍被持有：%v", err)
		return
	}
	unlock()
}

func TestMutateAgySettingsReleasesLockBeforeCatalogProbeOnRace(t *testing.T) {
	home := t.TempDir()
	path := agyparse.SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"toolPermission":"request-review"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cat := sampleAgyCatalog()
	var probes atomic.Int32
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) {
			probes.Add(1)
			assertSettingsLockFree(t, home)
			return cat, nil
		},
	}), "agy")

	var firstCall atomic.Bool
	got, err := s.mutateAgySettings(context.Background(), func(raw map[string]any, loadCatalog catalogLoader) error {
		// 模拟锁外预热阶段文件尚无 orchestrator（无需目录），进锁前并发写入了 orchestrator。
		if firstCall.CompareAndSwap(false, true) {
			return os.WriteFile(path, []byte(`{"orchestrator":{"planner":"Gemini 4 Neon (High)"}}`+"\n"), 0o600)
		}
		if orch := subMap(raw, "orchestrator"); orch != nil {
			_ = loadCatalog()
		}
		raw["toolPermission"] = "strict"
		return nil
	})
	if err != nil {
		t.Fatalf("mutateAgySettings failed: %v", err)
	}
	if probes.Load() != 1 {
		t.Fatalf("probes = %d, want 1", probes.Load())
	}
	if got.ToolPermission != "strict" {
		t.Fatalf("ToolPermission = %q, want strict", got.ToolPermission)
	}
	if got.Orchestrator.PlannerModel != "gemini-4-neon" || got.Orchestrator.PlannerEffort != "high" {
		t.Fatalf("Orchestrator = %+v, want gemini-4-neon/high", got.Orchestrator)
	}
}

func TestMutateAgySettingsCatalogFailureBoundedOutsideLock(t *testing.T) {
	home := t.TempDir()
	path := agyparse.SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"orchestrator":{"planner":"Gemini 4 Neon (High)"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var probes atomic.Int32
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) {
			probes.Add(1)
			assertSettingsLockFree(t, home)
			return agyparse.ModelCatalog{}, rawError("offline")
		},
	}), "agy")

	var firstCall atomic.Bool
	got, err := s.mutateAgySettings(context.Background(), func(raw map[string]any, loadCatalog catalogLoader) error {
		// 让锁外预热返回错误而不调用 loadCatalog，迫使锁内触发哨兵并退回锁外预热。
		if firstCall.CompareAndSwap(false, true) {
			return rawError("skip warm")
		}
		_ = loadCatalog()
		raw["useG1Credits"] = true
		return nil
	})
	if err != nil {
		t.Fatalf("mutateAgySettings failed: %v", err)
	}
	if probes.Load() != 1 {
		t.Fatalf("probes = %d, want 1", probes.Load())
	}
	if !got.UseG1Credits {
		t.Fatalf("UseG1Credits = false, want true")
	}
}

func TestMutateAgySettingsConcurrentProbesNeverHoldSettingsLock(t *testing.T) {
	home := t.TempDir()
	path := agyparse.SettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"orchestrator":{"planner":"Gemini 4 Neon (High)"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cat := sampleAgyCatalog()
	probeEntered := make(chan struct{})
	releaseProbe := make(chan struct{})
	var enterOnce sync.Once
	s := mustHarness(NewWithOptions(home, Options{
		ProbeAgyModels: func(context.Context, string) (agyparse.ModelCatalog, error) {
			enterOnce.Do(func() { close(probeEntered) })
			<-releaseProbe
			return cat, nil
		},
	}), "agy")

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		pm, pe := "gemini-4-neon", "medium"
		_, err := s.UpdateAgySettings(context.Background(), AgySettingsPatch{
			Orchestrator: &AgyOrchestratorPatch{PlannerModel: &pm, PlannerEffort: &pe},
		})
		if err != nil {
			t.Errorf("update orchestrator: %v", err)
		}
	}()

	<-probeEntered
	// While ProbeAgyModels is blocked, settings.lock must be free and acquirable without blocking.
	assertSettingsLockFree(t, home)
	close(releaseProbe)
	wg.Wait()
}
