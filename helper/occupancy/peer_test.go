package occupancy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestResolveClaudePeerAndLiveClaudePeers(t *testing.T) {
	dir := t.TempDir()
	proc := newFakeProcTable()
	proc.add(501, &fakeProcEntry{stat: procStatInfo{State: 'S', Start: "1501"}})
	proc.add(502, &fakeProcEntry{stat: procStatInfo{State: 'S', Start: "1502"}})
	proc.add(503, &fakeProcEntry{stat: procStatInfo{State: 'S', Start: "1503"}})

	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("501.json", `{"pid":501,"procStart":"1501","sessionId":"`+testSessA+`","name":"repo-alpha","peerProtocol":1,"messagingSocketPath":"/run/user/1000/cc-socks/501.sock","status":"idle"}`)
	write("502.json", `{"pid":502,"procStart":"1502","sessionId":"`+testSessB+`","name":"repo-bare","messagingSocketPath":null,"status":"idle"}`)
	// 缺少 peerProtocol 的旧版进程不得计入原生可达在线列表
	write("503.json", `{"pid":503,"procStart":"1503","sessionId":"33333333-3333-4333-8333-333333333333","name":"repo-old","messagingSocketPath":"/run/user/1000/cc-socks/503.sock","status":"idle"}`)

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
	if !live[testSessA] || live[testSessB] || live["33333333-3333-4333-8333-333333333333"] {
		t.Fatalf("LiveClaudePeers 应仅包含有 messagingSocketPath 且 peerProtocol>=1 的会话，got=%v", live)
	}

	// 无头委派子会话（ZETA_DELEGATED=1）必须从顶层对等发现（LiveClaudePeers 与 PeerOccupancy）中过滤掉
	proc.add(504, &fakeProcEntry{
		stat: procStatInfo{State: 'S', Start: "1504"},
		env:  map[string]string{sessionproto.DelegatedMark: "1"},
	})
	const delSess = "44444444-4444-4444-8444-444444444444"
	write("504.json", `{"pid":504,"procStart":"1504","sessionId":"`+delSess+`","name":"delegated-child","peerProtocol":1,"messagingSocketPath":"/run/user/1000/cc-socks/504.sock","status":"idle"}`)
	live2 := m.LiveClaudePeers()
	if live2[delSess] {
		t.Fatalf("无头委派子会话 %s 不得泄漏进 LiveClaudePeers", delSess)
	}
	liveOcc, extOcc := m.PeerOccupancy()
	if liveOcc[delSess] || extOcc[delSess] {
		t.Fatalf("无头委派子会话 %s 不得泄漏进 PeerOccupancy: live=%v ext=%v", delSess, liveOcc, extOcc)
	}
}
