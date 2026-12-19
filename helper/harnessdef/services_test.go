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
	if !IsCodexManagedDaemonProcess([]string{"codex", "app-server", "--managed-daemon"}) {
		t.Error("IsCodexManagedDaemonProcess should match --managed-daemon")
	}
	if IsCodexManagedDaemonProcess([]string{"codex", "app-server", "daemon", "restart"}) {
		t.Error("IsCodexManagedDaemonProcess should not match daemon restart")
	}
	if !IsCodexAppServerCmdline([]string{"codex", "app-server", "--listen", "stdio://"}) {
		t.Error("IsCodexAppServerCmdline should match codex app-server")
	}
	if !IsCodexAppServerCmdline([]string{"codex", "-C", "/work", "app-server", "--managed-daemon"}) {
		t.Error("IsCodexAppServerCmdline should match codex -C /work app-server")
	}
	if IsCodexAppServerCmdline([]string{"codex", "resume", "--last", "app-server"}) {
		t.Error("IsCodexAppServerCmdline should not match app-server as non-subcommand arg")
	}
	if IsCodexAppServerCmdline([]string{"codex", "-C", "app-server", "resume", "--last"}) {
		t.Error("IsCodexAppServerCmdline should not match app-server as flag value")
	}
	if IsCodexAppServerCmdline([]string{"bash", "-c", "codex app-server"}) {
		t.Error("IsCodexAppServerCmdline should not match non-codex binary")
	}
}
