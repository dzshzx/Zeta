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

func TestReceiveCoreSettingsBeforeWatchMigratesRemainingLegacyFields(t *testing.T) {
	dir := t.TempDir()
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	hostID := "r-unwatched"
	if err := s.SetHosts([]sshlink.Host{{
		ID:         hostID,
		Target:     "u@box",
		Home:       "/home/u",
		DefaultCwd: "/home/u/legacy",
		Via:        sshlink.ViaDirect,
		HostKey:    d.HostKey(),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store().SetStrings("remoteClaude", []string{
		hostID + "/defaultHarness=agy",
		hostID + "/autoTitle=false",
		hostID + "/autoCompactPercent=65",
	}); err != nil {
		t.Fatal(err)
	}

	h := New(s, testPorts(d), func(f func()) { f() }, func(f func()) { f() })
	// 不调用 h.Start()，模拟未在侧栏监听的设备直接被打开设备页读取或单字段修改（如改了 defaultCwd）
	d.PushSettings(hostID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessClaude,
		AutoTitle:      true,
		DefaultCwd:     "/home/u/new",
		IdleMinutes:    10,
	})
	h.ReceiveCoreSettings(hostID, d.CoreSettings(hostID))

	got := d.CoreSettings(hostID)
	if got.DefaultCwd != "/home/u/new" {
		t.Fatalf("已显式设置的 default_cwd 不应被旧值覆盖，实际 %q", got.DefaultCwd)
	}
	if got.DefaultHarness != sessionproto.HarnessAgy || got.AutoTitle || got.AutoCompactPercent != 65 {
		t.Fatalf("其余未迁旧字段应经 if_unset 补迁到核心，而非被提前擦除：%+v", got)
	}
	if left := s.Store().StringsOr("remoteClaude", nil); len(left) != 0 {
		t.Fatalf("补迁完成后本地 remoteClaude 应清空，实际 %v", left)
	}

	// 更改主机连接目标后应失效旧主机的核心设置缓存
	x, _ := h.Host(hostID)
	x.Target = "u@other-box"
	if err := h.UpdateHost(x); err != nil {
		t.Fatal(err)
	}
	if _, ready := h.CoreSettings(hostID); ready {
		t.Fatalf("更改连接目标后 CoreSettings ready 应为 false")
	}
}

func TestStaleMigrationCannotClearReplacementHostSettings(t *testing.T) {
	d := hubtest.NewDevices()
	h, s := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store().SetStrings("remoteClaude", []string{x.ID + "/autoTitle=false"}); err != nil {
		t.Fatal(err)
	}
	delete(h.coreSettings, x.ID)
	var queued []func()
	post := h.post
	h.post = func(f func()) { queued = append(queued, f) }
	h.ReceiveCoreSettings(x.ID, sessionproto.DefaultCoreSettings(""))
	if len(queued) == 0 || d.CoreSettings(x.ID).AutoTitle {
		t.Fatal("原主机尚未完成迁移写入")
	}
	h.post = post
	x.Target = "other-box"
	if err := h.UpdateHost(x); err != nil {
		t.Fatal(err)
	}
	for _, apply := range queued {
		apply()
	}
	if _, ready := h.CoreSettings(x.ID); ready || len(s.Store().StringsOr("remoteClaude", nil)) == 0 {
		t.Fatal("旧回调覆盖了新主机或清除了待迁设置")
	}
}

func TestConcurrentReadCannotHideMigratedSettings(t *testing.T) {
	d := hubtest.NewDevices()
	h, s := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Store().SetStrings("remoteClaude", []string{x.ID + "/autoTitle=false"}); err != nil {
		t.Fatal(err)
	}
	h.unwatch(x.ID)
	delete(h.coreSettings, x.ID)
	var queued []func()
	post := h.post
	h.post = func(f func()) { queued = append(queued, f) }
	binding := h.BindCoreSettings(x.ID)
	first, second := binding.BeginRead(), binding.BeginRead()
	old := sessionproto.DefaultCoreSettings("")
	first(old)
	second(old)
	h.post = post
	for _, apply := range queued {
		apply()
	}
	if got, ready := binding.Current(); !ready || got.AutoTitle || d.CoreSettings(x.ID).AutoTitle {
		t.Fatalf("迁移被并发读取遮蔽，缓存 %+v", got)
	}
}

func TestOverlappingSettingsReadsPreferLatestRequest(t *testing.T) {
	h, _ := newHub(t, hubtest.NewDevices())
	binding := h.BindCoreSettings(settings.Local)
	old, newer := sessionproto.DefaultCoreSettings("claude"), sessionproto.DefaultCoreSettings("codex")
	for _, oldFirst := range []bool{true, false} {
		first, second := binding.BeginRead(), binding.BeginRead()
		if oldFirst {
			first(old)
			second(newer)
		} else {
			second(newer)
			first(old)
		}
		if got, ok := binding.Current(); !ok || got != newer {
			t.Fatalf("旧读取先返回=%t，得到 %+v", oldFirst, got)
		}
	}
}
