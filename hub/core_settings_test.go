package hub

import (
	"testing"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func TestLegacyHostSettingsAutoMigrateToCoreOnFirstPush(t *testing.T) {
	dir := t.TempDir()
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	hostID := "r-legacy1"
	if err := s.SetHosts([]sshlink.Host{{
		ID:         hostID,
		Target:     "u@box",
		Home:       "/home/u",
		DefaultCwd: "/home/u/work",
		Via:        sshlink.ViaDirect,
		HostKey:    d.HostKey(),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store().SetStrings("remoteClaude", []string{
		hostID + "/defaultHarness=agy",
		hostID + "/autoTitle=false",
		hostID + "/autoCompactPercent=70",
		hostID + "/autoCompact=false",
	}); err != nil {
		t.Fatal(err)
	}

	h := New(s, testPorts(d), func(f func()) { f() }, func(f func()) { f() })
	h.Start()

	// 尚未连上核心前，冷启动展示沿用待迁旧值
	if got := h.DefaultHarness(hostID); got != sessionproto.HarnessAgy {
		t.Fatalf("连上前兜底默认工具应为 agy，实际 %q", got)
	}
	if got := h.DefaultCwd(hostID); got != "/home/u/work" {
		t.Fatalf("连上前兜底目录应为 /home/u/work，实际 %q", got)
	}

	// 核心首次推送空设置，中枢应以 if_unset 自动上迁旧值并清理本地键
	d.PushSettings(hostID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessClaude,
		AutoTitle:      true,
		IdleMinutes:    10,
	})

	got := d.CoreSettings(hostID)
	if got.DefaultHarness != sessionproto.HarnessAgy || got.AutoTitle || got.AutoCompactPercent != 70 || got.DefaultCwd != "/home/u/work" {
		t.Fatalf("旧设置未正确上迁到核心：%+v", got)
	}
	if left := s.Store().StringsOr("remoteClaude", nil); len(left) != 0 {
		t.Fatalf("迁移后本地 remoteClaude 应清空，实际 %v", left)
	}
	if rawHosts := s.Hosts(); len(rawHosts) != 1 || rawHosts[0].DefaultCwd != "" {
		t.Fatalf("迁移后本地 remoteHosts[].cwd 应清空，实际 %+v", rawHosts)
	}
	if x, ok := h.Host(hostID); !ok || x.DefaultCwd != "/home/u/work" {
		t.Fatalf("迁移后 Hub.Host 仍应返回核心默认目录：%+v", x)
	}
}
