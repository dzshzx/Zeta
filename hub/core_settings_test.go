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
	autoTitle := false
	if err := s.SetHosts([]sshlink.Host{{
		ID:             hostID,
		Target:         "u@box",
		Home:           "/home/u",
		DefaultCwd:     "/home/u/work",
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      &autoTitle,
		HostKey:        d.HostKey(),
	}}); err != nil {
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
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		IdleMinutes:    10,
	})

	got := d.CoreSettings(hostID)
	if got.DefaultHarness != sessionproto.HarnessAgy || got.AutoTitle || got.DefaultCwd != "/home/u/work" {
		t.Fatalf("旧设置未正确上迁到核心：%+v", got)
	}
	if rawHosts := s.Hosts(); len(rawHosts) != 1 || rawHosts[0].DefaultCwd != "" || rawHosts[0].DefaultHarness != "" || rawHosts[0].AutoTitle != nil {
		t.Fatalf("迁移后本地 remoteHosts[] 旧字段应清空，实际 %+v", rawHosts)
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
	autoTitle := false
	if err := s.SetHosts([]sshlink.Host{{
		ID:             hostID,
		Target:         "u@box",
		Home:           "/home/u",
		DefaultCwd:     "/home/u/legacy",
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      &autoTitle,
		HostKey:        d.HostKey(),
	}}); err != nil {
		t.Fatal(err)
	}

	h := New(s, testPorts(d), func(f func()) { f() }, func(f func()) { f() })
	// 不调用 h.Start()，模拟未在侧栏监听的设备直接被打开设备页读取或单字段修改（如改了 defaultCwd）
	d.PushSettings(hostID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		DefaultCwd:     "/home/u/new",
		IdleMinutes:    10,
	})
	h.ReceiveCoreSettings(hostID, d.CoreSettings(hostID))

	got := d.CoreSettings(hostID)
	if got.DefaultCwd != "/home/u/new" {
		t.Fatalf("已显式设置的 default_cwd 不应被旧值覆盖，实际 %q", got.DefaultCwd)
	}
	if got.DefaultHarness != sessionproto.HarnessAgy || got.AutoTitle {
		t.Fatalf("其余未迁旧字段应经 if_unset 补迁到核心，而非被提前擦除：%+v", got)
	}
	if rawHosts := s.Hosts(); len(rawHosts) != 1 || rawHosts[0].DefaultHarness != "" || rawHosts[0].AutoTitle != nil {
		t.Fatalf("补迁完成后本地 remoteHosts[] 待迁字段应清空，实际 %+v", rawHosts)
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
	autoTitle := false
	x.AutoTitle = &autoTitle
	if err := s.SetHosts([]sshlink.Host{x}); err != nil {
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
	legacy := s.LegacyHostSettings(x.ID, "", "")
	if _, ready := h.CoreSettings(x.ID); ready || legacy.AutoTitle == nil || *legacy.AutoTitle {
		t.Fatalf("旧回调覆盖了新主机或清除了待迁设置：ready=%v legacy=%+v", ready, legacy)
	}
}

func TestConcurrentReadCannotHideMigratedSettings(t *testing.T) {
	d := hubtest.NewDevices()
	h, s := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	autoTitle := false
	x.AutoTitle = &autoTitle
	if err := s.SetHosts([]sshlink.Host{x}); err != nil {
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
	binding := h.BindCoreSettings("r-1")
	old, newer := sessionproto.DefaultCoreSettings("agy"), sessionproto.DefaultCoreSettings("codex")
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

func TestCoreSettingsNextSuggestionValueComparisonAndSync(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	// 连上前兜底应默认开启 NextSuggestion
	fallback, ready := h.CoreSettings(x.ID)
	if ready || !fallback.NextSuggestion || fallback.NextSuggestionSet {
		t.Fatalf("连上前默认 CoreSettings 不符：ready=%v snap=%+v", ready, fallback)
	}

	snap1 := sessionproto.DefaultCoreSettings(sessionproto.HarnessAgy)
	snap1.NextSuggestion = false
	snap1.NextSuggestionSet = true
	rev0 := h.StateRevs().Devices
	h.ApplyCoreSettings(x.ID, snap1)
	rev1 := h.StateRevs().Devices
	if rev1 <= rev0 {
		t.Fatalf("首次应用 NextSuggestion=false 应推进 Devices rev：%d -> %d", rev0, rev1)
	}
	got, ready := h.CoreSettings(x.ID)
	if !ready || got != snap1 {
		t.Fatalf("ApplyCoreSettings 结果不对：ready=%v got=%+v want=%+v", ready, got, snap1)
	}

	// 完全相同的值再写入一次，值比较 != 为假，不应误推进 Devices rev
	h.ApplyCoreSettings(x.ID, snap1)
	if rev2 := h.StateRevs().Devices; rev2 != rev1 {
		t.Fatalf("相同 CoreSettings 不应误推进 Devices rev：%d -> %d", rev1, rev2)
	}

	// 仅切回 NextSuggestion=true，值比较 != 为真，应推进 Devices rev
	snap2 := snap1
	snap2.NextSuggestion = true
	h.ApplyCoreSettings(x.ID, snap2)
	if rev3 := h.StateRevs().Devices; rev3 <= rev1 {
		t.Fatalf("仅 NextSuggestion 变更应推进 Devices rev：%d -> %d", rev1, rev3)
	}
	if got, _ := h.CoreSettings(x.ID); !got.NextSuggestion || !got.NextSuggestionSet {
		t.Fatalf("切回 NextSuggestion=true 后缓存不对：%+v", got)
	}
}

func TestThinkingTranslateSettingsAndKeyRevBumpDevicesRev(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	base := sessionproto.CoreSettings{
		DefaultHarness:           sessionproto.HarnessAgy,
		AutoTitle:                true,
		NextSuggestion:           true,
		IdleMinutes:              10,
		ThinkingTranslateEnabled: true,
		ThinkingTranslateBaseURL: "https://api.example.com/v1",
		ThinkingTranslateModel:   "gpt-4o-mini",
		ThinkingTranslateHasKey:  true,
		ThinkingTranslateKeyRev:  1,
	}
	rev0 := h.revs.Devices
	h.ApplyCoreSettings(x.ID, base)
	rev1 := h.revs.Devices
	if rev1 <= rev0 {
		t.Fatalf("首次应用思维链翻译设置应推进 Devices rev：%d -> %d", rev0, rev1)
	}
	got, ready := h.CoreSettings(x.ID)
	if !ready || got != base || !got.ThinkingTranslateReady() {
		t.Fatalf("CoreSettings 未完整保留思维链翻译字段：ready=%v got=%+v", ready, got)
	}

	// 重复相同快照不推进版本号
	h.ApplyCoreSettings(x.ID, base)
	if h.revs.Devices != rev1 {
		t.Fatalf("相同快照不应推进 Devices rev：%d -> %d", rev1, h.revs.Devices)
	}

	// 原地轮换密钥：HasKey 保持 true，仅 KeyRev 递增时必须推进 Devices rev
	rotated := base
	rotated.ThinkingTranslateKeyRev = 2
	h.ApplyCoreSettings(x.ID, rotated)
	if h.revs.Devices <= rev1 {
		t.Fatalf("仅 ThinkingTranslateKeyRev 变化应推进 Devices rev：%d -> %d", rev1, h.revs.Devices)
	}
	got2, _ := h.CoreSettings(x.ID)
	if got2.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("ThinkingTranslateKeyRev = %d, want 2", got2.ThinkingTranslateKeyRev)
	}
}
