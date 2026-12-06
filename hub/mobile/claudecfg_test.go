package mobile

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// addDevice 加一台假设备，核心的请求交给 answer。
// addAnswering 加一台设备，它的核心照 answer 应答。
func addAnswering(t *testing.T, c *Core, d *hubtest.Devices, answer func(hubtest.Call) (json.RawMessage, error)) string {
	t.Helper()
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(answer)
	}
	return addDevice(t, c, d)
}

// 自动压缩、压缩时机、自动标题存在客户端本地，各台各设；没设过时是默认值，改了重新读取是新的。
func TestClaudeLocalSettings(t *testing.T) {
	c, d := newCore(t)
	id := addAnswering(t, c, d, func(hubtest.Call) (json.RawMessage, error) { return nil, nil })
	got := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id})
	if !got.AutoCompact || !got.AutoTitle || got.CompactPercent != 0 || len(got.CompactPercents) == 0 || got.Cwd == "" {
		t.Fatalf("默认 %+v", got)
	}
	got = call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "autoTitle": false, "compactPercent": 70})
	if got.AutoTitle || got.CompactPercent != 70 || !got.AutoCompact {
		t.Fatalf("改后 %+v", got)
	}
	if again := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); again.AutoTitle || again.CompactPercent != 70 {
		t.Fatalf("读回 %+v", again)
	}
	raw, _ := json.Marshal(map[string]any{"backend": "gone"})
	if out := string(c.Call("claudecfg.local", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("没有的设备答 %s", out)
	}
}

// 有生效中转时是中转报的具体 ID；没有时要 Claude Code 的清单，假连接起不来时用常用的别名。
func TestClaudeModelChoices(t *testing.T) {
	c, d := newCore(t)
	relay := true
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		if call.Method == "config.models.read" && relay {
			return json.RawMessage(`{"relay":"r","model":"m1","models":[{"id":"m1","displayName":"M One"}]}`), nil
		}
		if call.Method == "config.models.read" {
			return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
		}
		return nil, nil
	})
	got := call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id})
	if got.Source != "relay" || len(got.Models) != 1 || got.Models[0].Label != "M One" || got.Models[0].ID != "m1" {
		t.Fatalf("中转 %+v", got)
	}
	relay = false
	got = call[modelChoices](t, c, "claudecfg.models", map[string]string{"backend": id})
	if got.Source != "harness" || len(got.Models) == 0 || got.Models[0].Value != "fable" {
		t.Fatalf("Claude Code %+v", got)
	}
	if len(got.OrchestratorModels) == 0 {
		t.Fatalf("expected orchestratorModels populated: %+v", got)
	}
}

func TestClaudeDefaultsMergeAndAutoCompactSync(t *testing.T) {
	c, d := newCore(t)
	failSet := false
	synced := false
	id := addAnswering(t, c, d, func(call hubtest.Call) (json.RawMessage, error) {
		switch call.Method {
		case "config.defaults.read":
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[],"effort":"","compactWindow":0,"autoCompactEnabled":false}`), nil
		case "config.defaults.setAutoCompact":
			if failSet {
				return nil, errors.New("remote write failed")
			}
			synced = true
			return json.RawMessage(`{"model":"opus","permissionMode":"default","efforts":[],"effort":"","compactWindow":0,"autoCompactEnabled":true}`), nil
		default:
			return nil, nil
		}
	})
	merged := call[cfg.DeviceDefaults](t, c, "claudecfg.defaults", map[string]string{"backend": id, "harness": "claude"})
	if merged.Defaults.Model != "opus" || merged.Local.AutoCompact {
		t.Fatalf("merged defaults = %+v", merged)
	}
	// 远端同步失败时本地不改写。
	failSet = true
	raw, _ := json.Marshal(map[string]any{"backend": id, "harness": "claude", "autoCompact": true})
	if out := string(c.Call("claudecfg.setlocal", raw)); !strings.Contains(out, `"error"`) {
		t.Fatalf("expected sync error, got %s", out)
	}
	if afterFail := call[claudeLocal](t, c, "claudecfg.local", map[string]string{"backend": id}); afterFail.AutoCompact {
		t.Fatalf("local autoCompact should stay false after sync failure: %+v", afterFail)
	}
	// 远端同步成功后本地更新。
	failSet = false
	afterOK := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "harness": "claude", "autoCompact": true})
	if !synced || !afterOK.AutoCompact {
		t.Fatalf("expected synced=true and autoCompact=true, got synced=%v local=%+v", synced, afterOK)
	}
	// 未指定 harness 时（如备份导入/离线写入）仅写本地，不触发远端同步。
	failSet = true
	localOnly := call[claudeLocal](t, c, "claudecfg.setlocal", map[string]any{"backend": id, "autoCompact": false})
	if localOnly.AutoCompact {
		t.Fatalf("local-only setlocal should update local without remote sync: %+v", localOnly)
	}
}
