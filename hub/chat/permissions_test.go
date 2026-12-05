package chat

import (
	"slices"
	"testing"
)

func TestPermissionModesIncludeDontAsk(t *testing.T) {
	modes := PermissionModesFor("claude")
	var vals []string
	for _, m := range modes {
		vals = append(vals, m.Value)
		if m.Label() == "" {
			t.Errorf("权限模式 %s 缺少显示名称", m.Value)
		}
	}
	if !slices.Contains(vals, "dontAsk") {
		t.Fatalf("Claude 权限模式列表缺少 dontAsk：%v", vals)
	}
}

func TestNormalizePermissionMode(t *testing.T) {
	if got := NormalizePermissionMode("manual"); got != "default" {
		t.Fatalf("NormalizePermissionMode(manual) = %q，期望 default", got)
	}
	for _, m := range []string{"default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"} {
		if got := NormalizePermissionMode(m); got != m {
			t.Fatalf("NormalizePermissionMode(%q) = %q", m, got)
		}
	}
}
