package claudecfg_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 每台设备的自动压缩、自动标题存在 remoteClaude，没设过的照手机本机的那几项。
func TestDeviceSettings(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetBool("autoTitle", false); err != nil {
		t.Fatal(err)
	}
	if err := p.SetInt("autoCompactPercent", 70); err != nil {
		t.Fatal(err)
	}
	if err := p.SetStrings("remoteClaude", []string{"other/autoCompact=false"}); err != nil {
		t.Fatal(err)
	}
	d := claudecfg.DeviceSettings(p, "h1")
	if !d.AutoCompact() || d.AutoTitle() || d.CompactPercent() != 70 {
		t.Fatalf("fallbacks %v %v %v", d.AutoCompact(), d.AutoTitle(), d.CompactPercent())
	}
	if err := d.SetAutoCompact(false); err != nil {
		t.Fatal(err)
	}
	_ = d.SetCompactPercent(0)
	_ = d.SetAutoTitle(true)
	want := []string{"h1/autoCompact=false", "h1/autoCompactPercent=default", "h1/autoTitle=true", "other/autoCompact=false"}
	if got := p.StringsOr("remoteClaude", nil); !slices.Equal(got, want) {
		t.Errorf("stored %v", got)
	}
	if d.AutoCompact() || d.CompactPercent() != 0 || !d.AutoTitle() {
		t.Error("stored values not read back")
	}
}

func TestDeviceAutoCompactSync(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	d := claudecfg.DeviceSettings(p, "h1")
	if d.HasAutoCompact() {
		t.Fatal("expected HasAutoCompact=false initially")
	}
	f, tr := false, true
	if d.EffectiveAutoCompact(&f) {
		t.Error("EffectiveAutoCompact should follow explicit false from settings.json")
	}
	if !d.EffectiveAutoCompact(nil) {
		t.Error("EffectiveAutoCompact should fallback to local default true when nil")
	}
	if err := d.SyncAutoCompactFromDefaults(&f); err != nil {
		t.Fatal(err)
	}
	if !d.HasAutoCompact() || d.AutoCompact() {
		t.Fatalf("after SyncAutoCompactFromDefaults(false): has=%v on=%v", d.HasAutoCompact(), d.AutoCompact())
	}
	// 同步失败时不改写本地状态。
	if err := d.SetAutoCompactWithSync(true, func(bool) error { return errors.New("network") }); err == nil {
		t.Fatal("expected error when syncFn fails")
	}
	if d.AutoCompact() {
		t.Fatal("local AutoCompact should remain false when syncFn fails")
	}
	var synced *bool
	if err := d.SetAutoCompactWithSync(true, func(on bool) error {
		v := on
		synced = &v
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if synced == nil || !*synced || !d.AutoCompact() {
		t.Fatalf("after SetAutoCompactWithSync(true): synced=%v local=%v", synced, d.AutoCompact())
	}
	if !d.EffectiveAutoCompact(&tr) {
		t.Error("EffectiveAutoCompact should be true")
	}
}

type stubCaller func(ctx context.Context, method string, params map[string]any) (json.RawMessage, error)

func (f stubCaller) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	return f(ctx, method, params)
}

func TestReadDefaultsAndSetLocalMerge(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	dev := claudecfg.DeviceSettings(p, "h1")
	var remoteAutoCompact *bool
	core := coreapi.New(stubCaller(func(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "config.defaults.read":
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[],"effort":"high","compactWindow":0,"autoCompactEnabled":false}`), nil
		case "config.defaults.setAutoCompact":
			v := params["value"].(bool)
			remoteAutoCompact = &v
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[],"effort":"high","compactWindow":0,"autoCompactEnabled":true}`), nil
		default:
			return nil, errors.New("unexpected " + method)
		}
	}))

	got, err := claudecfg.ReadDefaults(context.Background(), core, dev, "/work")
	if err != nil {
		t.Fatalf("ReadDefaults: %v", err)
	}
	if got.Defaults.Model != "opus" || got.Local.AutoCompact || got.Local.Cwd != "/work" {
		t.Fatalf("merged defaults = %+v", got)
	}
	if dev.AutoCompact() {
		t.Fatal("ReadDefaults should sync remote autoCompactEnabled=false into local store")
	}

	on := true
	pct := 70
	local, err := claudecfg.SetLocal(context.Background(), core, dev, "/work", true, claudecfg.LocalPatch{
		AutoCompact:    &on,
		CompactPercent: &pct,
	})
	if err != nil {
		t.Fatalf("SetLocal: %v", err)
	}
	if remoteAutoCompact == nil || !*remoteAutoCompact || !local.AutoCompact || local.CompactPercent != 70 {
		t.Fatalf("after SetLocal: remote=%v local=%+v", remoteAutoCompact, local)
	}
}

func TestOrchestratorModelsAndEffortResolution(t *testing.T) {
	choices := []chat.ModelChoice{
		{Value: "default", Label: "默认"},
		{Value: "neon", Label: "Neon", Orchestrator: true},
		{Value: "gemini-3-pro", Label: "Gemini 3 Pro", ID: "g3p", EffortLevels: []string{"max", "low", "high", "unknown"}},
		{Value: "gemini-3-flash", Label: "Gemini 3 Flash", EffortLevels: []string{"low", "medium"}},
		{Value: "gemini-lite", Label: "Gemini Lite"},
	}
	orch := claudecfg.OrchestratorModels(choices)
	if len(orch) != 3 {
		t.Fatalf("expected 3 base models, got %+v", orch)
	}
	if !slices.Equal(orch[0].EffortLevels, []string{"low", "high", "max"}) || orch[0].DefaultEffort != "high" {
		t.Fatalf("pro levels = %+v", orch[0])
	}
	if orch[1].DefaultEffort != "low" {
		t.Fatalf("flash default effort = %q", orch[1].DefaultEffort)
	}
	if got := claudecfg.ResolveOrchestratorEffort(orch, "g3p", "low"); got != "low" {
		t.Fatalf("keep supported effort: %q", got)
	}
	if got := claudecfg.ResolveOrchestratorEffort(orch, "gemini-3-pro", "medium"); got != "high" {
		t.Fatalf("fallback to default effort: %q", got)
	}
	if got := claudecfg.ResolveOrchestratorEffort(orch, "gemini-lite", "high"); got != "" {
		t.Fatalf("no effort support should return empty: %q", got)
	}
}

// 几台设备的几项同时在不同 goroutine 上改：都存在同一个集合里，读改写不加锁时后写的一方会盖掉前一方。
func TestDeviceSettingsConcurrentWritesKeepEveryItem(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	const devices = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range devices {
		d := claudecfg.DeviceSettings(p, fmt.Sprintf("h%d", i))
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			if err := d.SetAutoCompact(false); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			if err := d.SetAutoTitle(false); err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	for i := range devices {
		d := claudecfg.DeviceSettings(p, fmt.Sprintf("h%d", i))
		if !d.HasAutoCompact() || d.AutoCompact() {
			t.Errorf("h%d 的自动压缩丢了", i)
		}
		if d.AutoTitle() {
			t.Errorf("h%d 的自动标题丢了", i)
		}
	}
}
