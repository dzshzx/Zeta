package harnessdef

import "testing"

func TestCodexManagedDaemonCmdline(t *testing.T) {
	cases := []struct {
		argv []string
		want bool
	}{
		{[]string{"/opt/codex/bin/codex", "app-server", "--remote-control", "--listen", "unix://", "--managed-daemon"}, true},
		{[]string{"/opt/codex/bin/codex", "app-server", "daemon", "pid-update-loop"}, true},
		{[]string{"codex", "app-server", "--listen", "stdio://"}, false},
		{[]string{"codex", "resume", "daemon"}, false},
		{[]string{"/path/to/zeta-helper", "host-run", "--harness", "codex", "--", "app-server", "--managed-daemon"}, false},
		{nil, false},
	}
	for _, tc := range cases {
		if got := IsCodexManagedDaemonCmdline(tc.argv); got != tc.want {
			t.Errorf("IsCodexManagedDaemonCmdline(%v) = %v, want %v", tc.argv, got, tc.want)
		}
	}
}
