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
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 每台设备的自动压缩、压缩时机与自动标题按设备存在 remoteClaude，未设置时返回默认值，不读取顶层键。
func TestDeviceSettings(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.SetBool("autoCompact", false); err != nil {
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
	if !d.AutoCompact() || !d.AutoTitle() || d.CompactPercent() != 0 {
		t.Fatalf("defaults %v %v %v", d.AutoCompact(), d.AutoTitle(), d.CompactPercent())
	}
	if claudecfg.DeviceSettings(p, "other").AutoCompact() {
		t.Fatal("other/autoCompact=false not read")
	}
	if err := d.SetCompactPercent(70); err != nil {
		t.Fatal(err)
	}
	if d.CompactPercent() != 70 {
		t.Fatalf("stored compactPercent = %d, want 70", d.CompactPercent())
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
	if err := d.SetAutoTitle(false); err != nil {
		t.Fatal(err)
	}
	if d.AutoTitle() {
		t.Error("autoTitle=false not read back")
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

	// MatchOrchestratorModel 两轮匹配：精确匹配优先，其次剥离思考强度变体后缀
	variantModels := []claudecfg.OrchestratorModel{
		{Value: "gemini-4-neon", Label: "Gemini 4 Neon", ID: "gemini-4-neon", EffortLevels: []string{"low", "medium", "high", "xhigh"}},
		{Value: "gpt-oss-120b", Label: "GPT-OSS 120B", ID: "gpt-oss-120b", EffortLevels: []string{"low", "high"}},
		{Value: "gpt-oss-120b-medium", Label: "GPT-OSS 120B (Medium)", ID: "gpt-oss-120b-medium"},
	}
	if got := claudecfg.MatchOrchestratorModel(variantModels, "gemini-4-neon-xhigh"); got == nil || got.Value != "gemini-4-neon" {
		t.Fatalf("variant target should match base model: %+v", got)
	}
	if got := claudecfg.MatchOrchestratorModel(variantModels, "gpt-oss-120b-medium"); got == nil || got.Value != "gpt-oss-120b-medium" {
		t.Fatalf("exact match should take precedence over variant stripping: %+v", got)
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

func TestReadDefaultsRetriesTransientErrorsWithBackoff(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	dev := claudecfg.DeviceSettings(p, "h1")
	var waited []time.Duration
	restore := claudecfg.OverrideDefaultsRetryWaitForTest(func(_ context.Context, d time.Duration) bool {
		waited = append(waited, d)
		return true
	})
	defer restore()

	calls := 0
	core := coreapi.New(stubCaller(func(_ context.Context, method string, _ map[string]any) (json.RawMessage, error) {
		if method != "config.defaults.read" {
			return nil, errors.New("unexpected " + method)
		}
		calls++
		if calls < 3 {
			return nil, errors.New("temporary dial reset")
		}
		return json.RawMessage(`{"model":"sonnet","permissionMode":"default","efforts":[],"effort":"medium","compactWindow":0}`), nil
	}))

	got, err := claudecfg.ReadDefaults(context.Background(), core, dev, "/work")
	if err != nil {
		t.Fatalf("ReadDefaults 应在重试后成功: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
	wantWaited := []time.Duration{300 * time.Millisecond, 800 * time.Millisecond}
	if !slices.Equal(waited, wantWaited) {
		t.Fatalf("waited = %v, want %v", waited, wantWaited)
	}
	if got.Defaults.Model != "sonnet" {
		t.Fatalf("model = %q, want sonnet", got.Defaults.Model)
	}

	// 连续 3 次瞬态失败时不再无限重试，返回最后一次错误。
	waited = nil
	calls = 0
	coreFail := coreapi.New(stubCaller(func(_ context.Context, _ string, _ map[string]any) (json.RawMessage, error) {
		calls++
		return nil, fmt.Errorf("transient #%d", calls)
	}))
	_, err = claudecfg.ReadDefaults(context.Background(), coreFail, dev, "/work")
	if err == nil || err.Error() != "transient #3" {
		t.Fatalf("err = %v, want transient #3", err)
	}
	if calls != 3 || !slices.Equal(waited, wantWaited) {
		t.Fatalf("exhausted retries calls=%d waited=%v", calls, waited)
	}
}

func TestReadDefaultsDoesNotRetryPermanentOrCancelledErrors(t *testing.T) {
	p, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	dev := claudecfg.DeviceSettings(p, "h1")
	var waited []time.Duration
	restore := claudecfg.OverrideDefaultsRetryWaitForTest(func(_ context.Context, d time.Duration) bool {
		waited = append(waited, d)
		return true
	})
	defer restore()

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name string
		ctx  context.Context
		err  error
	}{
		{"reply", context.Background(), &hostlink.ReplyError{Message: "bad json"}},
		{"noresult", context.Background(), coreapi.ErrNoResult},
		{"hostkey", context.Background(), &sshlink.HostKeyChangedError{Seen: "abc"}},
		{"passphrase", context.Background(), sshlink.ErrPassphraseMissing},
		{"canceled", canceledCtx, errors.New("canceled")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			waited = nil
			calls := 0
			core := coreapi.New(stubCaller(func(_ context.Context, _ string, _ map[string]any) (json.RawMessage, error) {
				calls++
				return nil, tc.err
			}))
			_, err := claudecfg.ReadDefaults(tc.ctx, core, dev, "/work")
			if err == nil {
				t.Fatal("expected error")
			}
			if calls != 1 || len(waited) != 0 {
				t.Fatalf("should not retry %s: calls=%d waited=%v", tc.name, calls, waited)
			}
		})
	}
}
