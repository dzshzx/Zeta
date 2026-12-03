package conv

import (
	"encoding/json"
	"slices"
	"testing"
)

// 后台运行（定时任务、通知触发）带的权限规则在这一条之前经 apply_flag_settings 的 permissions 发给进程，叠在用户
// settings.json 的规则上；用户自己的下一条把这一层撤掉（permissions 为 null）。
func TestRunRulesGoOutAsFlagSettingsAndAreWithdrawnForTheUser(t *testing.T) {
	h := newHarness(t)
	const rules = `{"allow":["mcp__phone__report_scheduled_run"],"deny":["mcp__phone__schedule_create"]}` // 键按字母排：下面比的是重新编出来的 JSON
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "定时任务", "mode": "bypassPermissions", "rules": json.RawMessage(rules)})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	req, _ := lastRequest(t, l, "apply_flag_settings")
	if got, _ := json.Marshal(req["settings"]); string(got) != `{"permissions":`+rules+`}` {
		t.Fatalf("后台运行这一条的 apply_flag_settings：%s", got)
	}
	if got := sentKinds(l, "control_request/apply_flag_settings", "user"); !slices.Equal(got, []string{"control_request/apply_flag_settings", "user"}) {
		t.Fatalf("规则该在指令之前发：%v", got)
	}
	h.feed(c, l, initLine("s1"), resultOK)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "我自己发的"})
	h.settle(c)
	req, _ = lastRequest(t, l, "apply_flag_settings")
	if got, _ := json.Marshal(req["settings"]); string(got) != `{"permissions":null}` {
		t.Fatalf("用户自己发的这一条该撤掉规则：%s", got)
	}
}
