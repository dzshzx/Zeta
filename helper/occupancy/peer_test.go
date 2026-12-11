package occupancy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveClaudePeerAndLiveClaudePeers(t *testing.T) {
	dir := t.TempDir()
	proc := newFakeProcTable()
	proc.add(501, &fakeProcEntry{stat: procStatInfo{State: 'S', Start: "1501"}})
	proc.add(502, &fakeProcEntry{stat: procStatInfo{State: 'S', Start: "1502"}})

	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("501.json", `{"pid":501,"procStart":"1501","sessionId":"`+testSessA+`","name":"repo-alpha","messagingSocketPath":"/run/user/1000/cc-socks/501.sock","status":"idle"}`)
	write("502.json", `{"pid":502,"procStart":"1502","sessionId":"`+testSessB+`","name":"repo-bare","messagingSocketPath":null,"status":"idle"}`)

	m := New(Config{Home: dir, ClaudeSessionsDir: dir})
	m.proc = proc

	if sid, name := m.ResolveClaudePeer(501, "1501", ""); sid != testSessA || name != "repo-alpha" {
		t.Fatalf("按 PID+procStart 反查失败：sid=%q name=%q", sid, name)
	}
	// procStart 不一致时（PID 复用）不得命中
	if sid, _ := m.ResolveClaudePeer(501, "9999", ""); sid != "" {
		t.Fatalf("procStart 不一致时不应命中，got=%q", sid)
	}
	if sid, name := m.ResolveClaudePeer(0, "", "uds:/run/user/1000/cc-socks/501.sock"); sid != testSessA || name != "repo-alpha" {
		t.Fatalf("按 socket 反查失败：sid=%q name=%q", sid, name)
	}
	live := m.LiveClaudePeers()
	if !live[testSessA] || live[testSessB] {
		t.Fatalf("LiveClaudePeers 应仅包含有 messagingSocketPath 的会话，got=%v", live)
	}
}
