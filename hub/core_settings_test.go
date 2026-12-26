package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
		if got, ok := binding.Current(); !ok || !got.Equal(newer) {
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
	if !ready || !got.Equal(snap1) {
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
	if !ready || !got.Equal(base) || !got.ThinkingTranslateReady() {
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

func TestCoreSettingsFastGUIEndpointsCloneAndDevicesRev(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	base := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-1",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-1", Name: "Primary", BaseURL: "https://a.example.com/v1", Model: "m1", HasKey: true, KeyRev: 1},
		},
		FastGUIMaxTurns: 50,
	}
	rev0 := h.revs.Devices
	h.ApplyCoreSettings(x.ID, base)
	rev1 := h.revs.Devices
	if rev1 <= rev0 {
		t.Fatalf("首次写入 FastGUIEndpoints 应推进 Devices rev：%d -> %d", rev0, rev1)
	}

	// 修改传入的原始切片或读取返回的切片，均不得污染中枢缓存
	base.FastGUIEndpoints[0].Name = "CallerMutated"
	got, ready := h.CoreSettings(x.ID)
	if !ready || len(got.FastGUIEndpoints) != 1 || got.FastGUIEndpoints[0].Name != "Primary" {
		t.Fatalf("外部修改原切片污染了缓存：%+v", got)
	}
	got.FastGUIEndpoints[0].Name = "ReaderMutated"
	gotAgain, _ := h.CoreSettings(x.ID)
	if gotAgain.FastGUIEndpoints[0].Name != "Primary" {
		t.Fatalf("外部修改读取副本污染了缓存：%+v", gotAgain)
	}

	// 等价快照不推进版本号
	h.ApplyCoreSettings(x.ID, gotAgain)
	if h.revs.Devices != rev1 {
		t.Fatalf("等价 FastGUI 快照不应推进 Devices rev：%d -> %d", rev1, h.revs.Devices)
	}

	// 修改端点 KeyRev 推进版本号
	next := gotAgain.Clone()
	next.FastGUIEndpoints[0].KeyRev = 2
	h.ApplyCoreSettings(x.ID, next)
	if h.revs.Devices <= rev1 {
		t.Fatalf("FastGUIEndpoint 变更应推进 Devices rev：%d -> %d", rev1, h.revs.Devices)
	}
	rev2 := h.revs.Devices

	// 仅翻转 AllowFailover 也必须推进 Devices rev
	next2 := next.Clone()
	next2.FastGUIEndpoints[0].AllowFailover = true
	h.ApplyCoreSettings(x.ID, next2)
	if h.revs.Devices <= rev2 {
		t.Fatalf("FastGUIEndpoint AllowFailover 变化应推进 Devices rev：%d -> %d", rev2, h.revs.Devices)
	}
}

func TestCoreSettingsFastGUIBeginWriteGuardAndClone(t *testing.T) {
	d := hubtest.NewDevices()
	h, _ := newHub(t, d)
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}

	// nil 与空切片 []FastGUIEndpoint{} 语义等价，不应误推进 Devices rev
	emptyNil := sessionproto.DefaultCoreSettings(sessionproto.HarnessAgy)
	emptySlice := emptyNil
	emptySlice.FastGUIEndpoints = []sessionproto.FastGUIEndpoint{}
	h.ApplyCoreSettings(x.ID, emptyNil)
	revEmpty := h.revs.Devices
	h.ApplyCoreSettings(x.ID, emptySlice)
	if h.revs.Devices != revEmpty {
		t.Fatalf("nil 与空 FastGUIEndpoints 切片等价，不应推进 Devices rev：%d -> %d", revEmpty, h.revs.Devices)
	}

	// 零值 CoreSettingsBinding 也应返回防御克隆
	var zeroBinding CoreSettingsBinding
	zeroIn := sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-z", Name: "Zero", BaseURL: "https://z.example.com/v1", Model: "m"},
		},
	}
	zeroOut, ok := zeroBinding.BeginWrite()(zeroIn)
	if !ok {
		t.Fatal("零值 binding BeginWrite 应返回 ok=true")
	}
	zeroIn.FastGUIEndpoints[0].Name = "Mutated"
	if zeroOut.FastGUIEndpoints[0].Name != "Zero" {
		t.Fatalf("零值 binding 未克隆 FastGUIEndpoints：%+v", zeroOut)
	}

	binding := h.BindCoreSettings(x.ID)
	var settingsReads atomic.Int32
	truth := sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-truth",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{ID: "ep-truth", Name: "Truth", BaseURL: "https://truth.example.com/v1", Model: "v2", ReasoningEffort: "medium", HasKey: true, KeyRev: 3},
		},
		FastGUIMaxTurns: 80,
	}
	d.Handle("system.settings", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		settingsReads.Add(1)
		return json.Marshal(truth)
	})

	// 场景 1：写操作期间有普通 BeginRead 返回旧值，写回包仍应成功覆盖
	staleReadFinish := binding.BeginRead()
	writeFinish := binding.BeginWrite()
	staleReadFinish(emptyNil)
	written := truth.Clone()
	written.FastGUIActiveID = "ep-1"
	written.FastGUIEndpoints = []sessionproto.FastGUIEndpoint{
		{ID: "ep-1", Name: "One", BaseURL: "https://one.example.com/v1", Model: "v1", HasKey: true, KeyRev: 1},
	}
	afterWrite, valid := writeFinish(written)
	if !valid || !afterWrite.Equal(written) {
		t.Fatalf("写回包未覆盖期间的普通读：valid=%v got=%+v", valid, afterWrite)
	}
	// 更早发起的普通读取晚到不得回滚已写入的 FastGUI 配置
	staleReadFinish(emptyNil)
	if cur, _ := h.CoreSettings(x.ID); !cur.Equal(written) {
		t.Fatalf("晚到的普通读回滚了 FastGUI 配置：%+v", cur)
	}

	// 场景 2：写操作在途期间收到等价的异步推送，写回包到达时不再多余触发核实回读
	writeSame := binding.BeginWrite()
	h.ReceiveCoreSettings(x.ID, written)
	settingsReads.Store(0)
	if cur, valid := writeSame(written); !valid || !cur.Equal(written) {
		t.Fatalf("等价推送后写回包结果异常：valid=%v cur=%+v", valid, cur)
	}
	if got := settingsReads.Load(); got != 0 {
		t.Fatalf("等价推送不应触发多余核实回读，实际 %d 次", got)
	}

	// 场景 3：写操作在途期间收到跨端并发推送（新状态），旧写回包到达不得覆盖新状态，且应触发后台 system.settings 核实回读
	pushed := written.Clone()
	pushed.FastGUIActiveID = "ep-pushed"
	pushed.FastGUIEndpoints = append(pushed.FastGUIEndpoints, sessionproto.FastGUIEndpoint{
		ID: "ep-pushed", Name: "Pushed", BaseURL: "https://pushed.example.com/v1", Model: "v-push", HasKey: true, KeyRev: 2,
	})
	var queued []func()
	origPost := h.post
	h.post = func(f func()) { queued = append(queued, f) }
	writeConflict := binding.BeginWrite()
	h.ReceiveCoreSettings(x.ID, pushed)
	settingsReads.Store(0)
	// 旧写回包携旧快照到达：不得回滚为 written
	if cur, valid := writeConflict(written); !valid || !cur.Equal(pushed) {
		t.Fatalf("并发冲突时旧写回包回滚了已推送的新态：valid=%v cur=%+v", valid, cur)
	}
	if settingsReads.Load() != 1 {
		t.Fatalf("并发冲突时应触发 1 次 system.settings 核实回读，实际 %d", settingsReads.Load())
	}
	h.post = origPost
	for _, fn := range queued {
		fn()
	}
	if cur, _ := h.CoreSettings(x.ID); !cur.Equal(truth) {
		t.Fatalf("核实回读后未收敛至核心真值：got=%+v want=%+v", cur, truth)
	}
}

func TestCoreSettingsFastGUINeverPersistedToLocalSettingsOrBackup(t *testing.T) {
	dir := t.TempDir()
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	h := New(s, testPorts(d), func(f func()) { f() }, func(f func()) { f() })
	x, err := h.AddHost("box", "", d.Found("box"))
	if err != nil {
		t.Fatal(err)
	}
	h.ReceiveCoreSettings(x.ID, sessionproto.CoreSettings{
		DefaultHarness:  sessionproto.HarnessAgy,
		AutoTitle:       true,
		NextSuggestion:  true,
		IdleMinutes:     10,
		FastGUIEnabled:  true,
		FastGUIActiveID: "ep-secret-check",
		FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
			{
				ID:              "ep-secret-check",
				Name:            "主力视觉",
				BaseURL:         "https://vision.example.com/v1",
				Model:           "vision-pro",
				ReasoningEffort: "low",
				HasKey:          true,
				KeyRev:          4,
			},
		},
		FastGUIMaxTurns: 75,
	})

	// 本地 zeta.json 绝不落盘任何 FastGUI 字段或密钥
	rawLocal, err := os.ReadFile(filepath.Join(dir, "zeta.json"))
	if err != nil {
		t.Fatal(err)
	}
	lowerLocal := strings.ToLower(string(rawLocal))
	for _, forbidden := range []string{"fastgui", "ep-secret-check", "vision.example.com", "vision-pro", "api_key"} {
		if strings.Contains(lowerLocal, forbidden) {
			t.Fatalf("zeta.json 不得落盘 FastGUI 字段或密钥（命中 %q）：%s", forbidden, rawLocal)
		}
	}

	// Android SettingsBackupCore 严格排除所有 FastGUI 字段与密钥
	backupPath := filepath.Join("..", "app", "src", "main", "kotlin", "com", "dzshzx", "zeta", "core", "SettingsBackupCore.kt")
	backupSrc, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("读取 SettingsBackupCore.kt 失败：%v", err)
	}
	lowerBackup := strings.ToLower(string(backupSrc))
	for _, forbidden := range []string{"fastgui", "fast_gui", "api_key", "apikey"} {
		if strings.Contains(lowerBackup, forbidden) {
			t.Fatalf("SettingsBackupCore.kt 严禁包含 FastGUI 字段或密钥（命中 %q）", forbidden)
		}
	}
}
