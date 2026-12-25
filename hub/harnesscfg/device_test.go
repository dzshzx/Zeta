package harnesscfg_test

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
	"github.com/dzshzx/Zeta/hub/harnesscfg"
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
	cs := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      false,
		NextSuggestion: false,
		DefaultCwd:     "/workspace/demo",
		IdleMinutes:    30,
	}
	fc := &fakeCore{
		fn: func(method string, params map[string]any) (json.RawMessage, error) {
			switch method {
			case "config.defaults.read":
				b, _ := json.Marshal(coreapi.Defaults{Model: "gemini-4-neon"})
				return b, nil
			case "system.settings":
				b, _ := json.Marshal(cs)
				return b, nil
			case "system.set_settings":
				if v, ok := params["auto_title"].(bool); ok {
					cs.AutoTitle = v
					cs.AutoTitleSet = true
				}
				if v, ok := params["next_suggestion"].(bool); ok {
					cs.NextSuggestion = v
					cs.NextSuggestionSet = true
				}
				b, _ := json.Marshal(cs)
				return b, nil
			default:
				return nil, errors.New("unexpected method: " + method)
			}
		},
	}
	client := coreapi.New(fc)

	defaults, cs, err := harnesscfg.ReadDefaults(context.Background(), client)
	if err != nil {
		t.Fatalf("ReadDefaults 失败：%v", err)
	}
	if defaults.Model != "gemini-4-neon" {
		t.Fatalf("defaults.Model = %q", defaults.Model)
	}
	local := harnesscfg.ProjectLocal(cs, "/home/fallback")
	if local.AutoTitle || local.NextSuggestion || local.Cwd != "/workspace/demo" {
		t.Fatalf("ReadDefaults 投影不对：%+v", local)
	}

	title := true
	updated, err := harnesscfg.ApplyPatch(context.Background(), client, harnesscfg.LocalPatch{
		AutoTitle: &title,
	})
	if err != nil {
		t.Fatalf("ApplyPatch(AutoTitle) 失败：%v", err)
	}
	if updated == nil || !updated.AutoTitle || updated.NextSuggestion {
		t.Fatalf("ApplyPatch(AutoTitle) 返回不对：core=%+v", updated)
	}

	suggest := true
	updated, err = harnesscfg.ApplyPatch(context.Background(), client, harnesscfg.LocalPatch{
		NextSuggestion: &suggest,
	})
	if err != nil {
		t.Fatalf("ApplyPatch(NextSuggestion) 失败：%v", err)
	}
	if updated == nil || !updated.NextSuggestion || !updated.AutoTitle {
		t.Fatalf("ApplyPatch(NextSuggestion) 返回不对：core=%+v", updated)
	}

	noop, err := harnesscfg.ApplyPatch(context.Background(), client, harnesscfg.LocalPatch{})
	if err != nil || noop != nil {
		t.Fatalf("空 LocalPatch 应直接返回 nil, nil：got (%+v, %v)", noop, err)
	}
}

func TestReadDefaultsDoesNotRetryReplyError(t *testing.T) {
	fc := &fakeCore{
		fn: func(string, map[string]any) (json.RawMessage, error) {
			return nil, &hostlink.ReplyError{Message: "rejected"}
		},
	}
	_, _, err := harnesscfg.ReadDefaults(context.Background(), coreapi.New(fc))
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
	t.Cleanup(harnesscfg.OverrideDefaultsRetryWaitForTest(func(_ context.Context, d time.Duration) bool {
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
				return json.RawMessage(`{"model":"gemini-4-neon"}`), nil
			case "system.settings":
				return json.RawMessage(`{}`), nil
			default:
				return nil, errors.New("unexpected method: " + method)
			}
		},
	}
	defaults, _, err := harnesscfg.ReadDefaults(context.Background(), coreapi.New(fc))
	if err != nil {
		t.Fatalf("瞬态错误重试后应成功：%v", err)
	}
	if defaults.Model != "gemini-4-neon" || readCalls != 3 || len(waits) != 2 {
		t.Fatalf("重试次数或结果不对：model=%q calls=%d waits=%v", defaults.Model, readCalls, waits)
	}
}
