package locales

import "testing"

func TestSpacedAndSpaceWide(t *testing.T) {
	if got := Spaced("work-pc", "", "的", "Zeta", "中"); got != "work-pc 的 Zeta 中" {
		t.Fatalf("Spaced = %q", got)
	}
	for _, tc := range []struct{ in, want string }{
		{"work-pc的终端中", "work-pc 的终端中"},
		{"100.64.0.9的终端中", "100.64.0.9 的终端中"},
		{"小米 17的VS Code中", "小米 17 的 VS Code 中"},
		{"对话正在work-pc 的终端中运行", "对话正在 work-pc 的终端中运行"},
		{"in a terminal on work-pc", "in a terminal on work-pc"},
		{"", ""},
	} {
		if got := SpaceWide(tc.in); got != tc.want {
			t.Errorf("SpaceWide(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
