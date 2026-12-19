package claudecfg_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/claudecfg"
)

type fakeCore struct {
	mu    sync.Mutex
	calls []string
	fn    func(method string, params map[string]any) (json.RawMessage, error)
}

func (f *fakeCore) Call(_ context.Context, method string, params map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	return f.fn(method, params)
}

func TestReadDefaultsAndApplyPatchUseCoreAsSourceOfTruth(t *testing.T) {
	autoCompact := false
	cs := sessionproto.CoreSettings{
		DefaultHarness:     sessionproto.HarnessAgy,
		AutoTitle:          false,
		AutoCompactPercent: 70,
		DefaultCwd:         "/workspace/demo",
		IdleMinutes:        30,
	}
	fc := &fakeCore{
		fn: func(method string, params map[string]any) (json.RawMessage, error) {
			switch method {
			case "config.defaults.read":
				b, _ := json.Marshal(coreapi.Defaults{AutoCompactEnabled: &autoCompact})
				return b, nil
			case "config.defaults.setAutoCompact":
				v, _ := params["value"].(bool)
				autoCompact = v
				b, _ := json.Marshal(coreapi.Defaults{AutoCompactEnabled: &autoCompact})
				return b, nil
			case "system.settings":
				b, _ := json.Marshal(cs)
				return b, nil
			case "system.set_settings":
				if v, ok := params["auto_title"].(bool); ok {
					cs.AutoTitle = v
				}
				if v, ok := params["auto_compact_percent"].(int); ok {
					cs.AutoCompactPercent = v
				}
				if v, ok := params["auto_compact_percent"].(float64); ok {
					cs.AutoCompactPercent = int(v)
				}
				b, _ := json.Marshal(cs)
				return b, nil
			default:
				return nil, errors.New("unexpected method: " + method)
			}
		},
	}
	client := coreapi.New(fc)

	defaults, cs, err := claudecfg.ReadDefaults(context.Background(), client)
	if err != nil {
		t.Fatalf("ReadDefaults 失败：%v", err)
	}
	local := claudecfg.ProjectLocal(cs, defaults.AutoCompactEnabled, "/home/fallback")
	if local.AutoCompact || local.AutoTitle || local.CompactPercent != 70 || local.Cwd != "/workspace/demo" {
		t.Fatalf("ReadDefaults 投影不对：%+v", local)
	}

	on := true
	pct := 80
	title := true
	enabled, updated, err := claudecfg.ApplyPatch(context.Background(), client, claudecfg.LocalPatch{
		AutoCompact:    &on,
		CompactPercent: &pct,
		AutoTitle:      &title,
	})
	if err != nil {
		t.Fatalf("ApplyPatch 失败：%v", err)
	}
	if enabled == nil || !*enabled || updated == nil || !updated.AutoTitle || updated.AutoCompactPercent != 80 {
		t.Fatalf("ApplyPatch 返回不对：enabled=%+v core=%+v", enabled, updated)
	}
}

func TestReadDefaultsDoesNotRetryReplyError(t *testing.T) {
	fc := &fakeCore{
		fn: func(string, map[string]any) (json.RawMessage, error) {
			return nil, &hostlink.ReplyError{Message: "rejected"}
		},
	}
	_, _, err := claudecfg.ReadDefaults(context.Background(), coreapi.New(fc))
	if err == nil {
		t.Fatal("期望返回错误")
	}
	counts := map[string]int{}
	for _, m := range fc.calls {
		counts[m]++
	}
	if counts["config.defaults.read"] != 1 || counts["system.settings"] != 1 || len(fc.calls) != 2 {
		t.Fatalf("ReplyError 不应重试，实际调用 %v", fc.calls)
	}
}

func TestReadDefaultsRetriesTransientError(t *testing.T) {
	var waits []time.Duration
	t.Cleanup(claudecfg.OverrideDefaultsRetryWaitForTest(func(_ context.Context, d time.Duration) bool {
		waits = append(waits, d)
		return true
	}))
	var readCalls int
	fc := &fakeCore{
		fn: func(method string, _ map[string]any) (json.RawMessage, error) {
			switch method {
			case "config.defaults.read":
				readCalls++
				if readCalls < 3 {
					return nil, errors.New("transient io error")
				}
				return json.RawMessage(`{"model":"opus"}`), nil
			case "system.settings":
				return json.RawMessage(`{}`), nil
			default:
				return nil, errors.New("unexpected method: " + method)
			}
		},
	}
	defaults, _, err := claudecfg.ReadDefaults(context.Background(), coreapi.New(fc))
	if err != nil {
		t.Fatalf("瞬态错误重试后应成功：%v", err)
	}
	if defaults.Model != "opus" || readCalls != 3 || len(waits) != 2 {
		t.Fatalf("重试次数或结果不对：model=%q calls=%d waits=%v", defaults.Model, readCalls, waits)
	}
}
