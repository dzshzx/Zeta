package conv

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestRunRulesGoOutAsFlagSettingsAndAreWithdrawnForTheUser(t *testing.T) {
	h := newHarness(t)
	const rules = `{"allow":["mcp__phone__report_scheduled_run"],"deny":["mcp__phone__schedule_create"]}`
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时任务", "mode": "bypassPermissions", "rules": json.RawMessage(rules)})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	req, _ := lastRequest(t, l, "apply_flag_settings")
	if got, _ := json.Marshal(req["raw_settings"]); string(got) != `{"permissions":`+rules+`}` {
		t.Fatalf("后台运行这一条的 apply_flag_settings：%s", got)
	}
	if got := sentKinds(l, "control_request/apply_flag_settings", "user"); !slices.Equal(got, []string{"control_request/apply_flag_settings", "user"}) {
		t.Fatalf("规则该在指令之前发：%v", got)
	}
	h.feed(c, l, initLine("s1"), resultOK)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "我自己发的"})
	h.settle(c)
	req, _ = lastRequest(t, l, "apply_flag_settings")
	if got, _ := json.Marshal(req["raw_settings"]); string(got) != `{"permissions":null}` {
		t.Fatalf("用户自己发的这一条该撤掉规则：%s", got)
	}
}
