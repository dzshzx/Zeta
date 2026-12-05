package buildver

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	if got := Resolve("v1.2.3"); got != "v1.2.3" {
		t.Fatalf("injected: got %q, want v1.2.3", got)
	}
	cases := []struct {
		name string
		info debug.BuildInfo
		want string
	}{
		{
			name: "main module version",
			info: debug.BuildInfo{
				Path: "github.com/dzshzx/Zeta/cmd/agent-usage",
				Main: debug.Module{Path: "github.com/dzshzx/Zeta", Version: "v0.7.42"},
			},
			want: "v0.7.42",
		},
		{
			name: "built as dep of another module",
			info: debug.BuildInfo{
				Path: "github.com/dzshzx/Zeta/cmd/agent-usage",
				Main: debug.Module{Path: "github.com/dzshzx/dotfiles/programs", Version: "(devel)"},
				Deps: []*debug.Module{
					{Path: "github.com/dzshzx/Zeta", Version: "v0.7.42-0.20261205044645-dcd1245174ff"},
				},
			},
			want: "v0.7.42-0.20261205044645-dcd1245174ff",
		},
		{
			name: "follows replace version",
			info: debug.BuildInfo{
				Path: "github.com/dzshzx/Zeta/cmd/claude-switch",
				Main: debug.Module{Path: "example.com/other", Version: "(devel)"},
				Deps: []*debug.Module{
					{
						Path:    "github.com/dzshzx/Zeta",
						Version: "v0.7.41",
						Replace: &debug.Module{Path: "github.com/dzshzx/Zeta", Version: "v0.7.42"},
					},
				},
			},
			want: "v0.7.42",
		},
		{
			name: "devel falls back to dev",
			info: debug.BuildInfo{
				Path: "github.com/dzshzx/Zeta/cmd/claude-switch",
				Main: debug.Module{Path: "github.com/dzshzx/Zeta", Version: "(devel)"},
			},
			want: "dev",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveInfo(&tc.info); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
