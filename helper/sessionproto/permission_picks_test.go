package sessionproto

import "testing"

func TestTogglePermission(t *testing.T) {
	opts := func(values ...string) (out []HarnessOption) {
		for _, v := range values {
			out = append(out, HarnessOption{Value: v, Label: "<" + v + ">"})
		}
		return out
	}
	h := HarnessInfo{
		DefaultMode:           "config",
		PermissionModeOptions: opts("config"),
		PermissionFields:      []HarnessField{{Key: "a", Options: opts("1", "2")}, {Key: "b", Options: opts("x")}},
	}
	mode := "config"
	for _, step := range []struct{ key, value, want, label string }{
		{"b", "x", "b=x", "<x>"},
		{"a", "1", "a=1,b=x", "<1> · <x>"},
		{"a", "2", "a=2,b=x", "<2> · <x>"},
		{"b", "x", "a=2", "<2>"},
		{"a", "2", "config", "<config>"},
	} {
		mode = h.TogglePermission(mode, step.key, step.value)
		if opt, ok := h.PermissionModeOption(mode); mode != step.want || !ok || opt.Label != step.label {
			t.Fatalf("选 %s=%s 后 = %q %+v，应为 %q %q", step.key, step.value, mode, opt, step.want, step.label)
		}
	}
	for _, bad := range []string{"", "a", "a=3", "c=1", "a=1,"} {
		if _, ok := h.PermissionPicks(bad); ok {
			t.Errorf("PermissionPicks(%q) 不该认", bad)
		}
	}
}
