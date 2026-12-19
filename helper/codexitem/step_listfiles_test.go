package codexitem

import "testing"

func TestCommandListFilesAction(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantPath string
	}{
		{
			name:     "camelCase-listFiles-relative",
			raw:      `{"type":"commandExecution","id":"c1","command":"ls helper","cwd":"/repo","commandActions":[{"type":"listFiles","path":"helper"}]}`,
			wantPath: "/repo/helper",
		},
		{
			name:     "snake_case-list_files-empty-path",
			raw:      `{"type":"commandExecution","id":"c2","command":"ls","cwd":"/repo","parsed_cmd":[{"type":"list_files"}]}`,
			wantPath: "/repo",
		},
		{
			name:     "list_files-absolute",
			raw:      `{"type":"commandExecution","id":"c3","command":"ls /etc","cwd":"/repo","commandActions":[{"type":"list_files","path":"/etc"}]}`,
			wantPath: "/etc",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			it, ok := Parse([]byte(tc.raw))
			if !ok {
				t.Fatalf("Parse failed")
			}
			steps := it.Steps()
			if len(steps) != 1 {
				t.Fatalf("got %d steps, want 1", len(steps))
			}
			if got, _ := steps[0].Input["list_path"].(string); got != tc.wantPath {
				t.Fatalf("list_path = %q, want %q (input=%v)", got, tc.wantPath, steps[0].Input)
			}
		})
	}
}
