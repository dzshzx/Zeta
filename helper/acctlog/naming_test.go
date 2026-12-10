package acctlog

import (
	"fmt"
	"testing"
)

func TestFirstSlotAndLegacyArchivedSlot(t *testing.T) {
	cases := []struct {
		prefix     string
		wantFirst  string
		wantLegacy string
	}{
		{ToolClaude, "claude-a", "claude-legacy"},
		{ToolCodex, "codex-a", "codex-legacy"},
		{ToolAgy, "agy-a", "agy-legacy"},
		{"demo", "demo-a", "demo-legacy"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := FirstSlot(c.prefix); got != c.wantFirst {
			t.Errorf("FirstSlot(%q) = %q, want %q", c.prefix, got, c.wantFirst)
		}
		if got := LegacyArchivedSlot(c.prefix); got != c.wantLegacy {
			t.Errorf("LegacyArchivedSlot(%q) = %q, want %q", c.prefix, got, c.wantLegacy)
		}
	}
}

func TestNextFreeSlot(t *testing.T) {
	prefixes := []string{ToolClaude, ToolCodex, ToolAgy, "demo"}
	for _, prefix := range prefixes {
		t.Run(prefix, func(t *testing.T) {
			if got, want := NextFreeSlot(prefix, nil), prefix+"-a"; got != want {
				t.Fatalf("NextFreeSlot(%q, nil) = %q, want %q", prefix, got, want)
			}
			// 历史裸名与 -legacy 归档名不占用 -a..-z/-27 槽位序列
			if got, want := NextFreeSlot(prefix, map[string]bool{
				prefix:                     true,
				LegacyArchivedSlot(prefix): true,
			}), prefix+"-a"; got != want {
				t.Fatalf("裸名与 legacy 不应占用首号：%q, want %q", got, want)
			}
			if got, want := NextFreeSlot(prefix, map[string]bool{prefix + "-b": true}), prefix+"-a"; got != want {
				t.Fatalf("仅占用 -b 时应返回首号：%q, want %q", got, want)
			}
			if got, want := NextFreeSlot(prefix, map[string]bool{
				prefix + "-a": true,
				prefix + "-c": true,
			}), prefix+"-b"; got != want {
				t.Fatalf("跳过已占用空档时 = %q, want %q", got, want)
			}

			// 连续分配 -a..-z（26 个），随后顺延至 -27、-28
			taken := map[string]bool{
				prefix:                     true,
				LegacyArchivedSlot(prefix): true,
			}
			for i := 0; i < 26; i++ {
				want := fmt.Sprintf("%s-%c", prefix, 'a'+i)
				got := NextFreeSlot(prefix, taken)
				if got != want {
					t.Fatalf("第 %d 个槽位 = %q, want %q", i, got, want)
				}
				taken[got] = true
			}
			if got, want := NextFreeSlot(prefix, taken), prefix+"-27"; got != want {
				t.Fatalf("字母用完后 = %q, want %q", got, want)
			}
			taken[prefix+"-27"] = true
			if got, want := NextFreeSlot(prefix, taken), prefix+"-28"; got != want {
				t.Fatalf("-27 占用后 = %q, want %q", got, want)
			}
		})
	}
}

func TestIsBarePrefix(t *testing.T) {
	tools := []string{ToolClaude, ToolCodex, ToolAgy, "demo"}
	for _, tool := range tools {
		if !IsBarePrefix(tool, tool) {
			t.Errorf("IsBarePrefix(%q, %q) = false, want true", tool, tool)
		}
		for _, nonBare := range []string{
			"",
			FirstSlot(tool),
			LegacyArchivedSlot(tool),
			tool + "-b",
			tool + "-27",
		} {
			if IsBarePrefix(tool, nonBare) {
				t.Errorf("IsBarePrefix(%q, %q) = true, want false", tool, nonBare)
			}
		}
		for _, other := range tools {
			if other != tool && IsBarePrefix(tool, other) {
				t.Errorf("IsBarePrefix(%q, %q) = true, want false", tool, other)
			}
		}
	}
	for _, name := range []string{"", ToolClaude, "demo"} {
		if IsBarePrefix("", name) {
			t.Errorf("IsBarePrefix(\"\", %q) = true, want false", name)
		}
	}
}
