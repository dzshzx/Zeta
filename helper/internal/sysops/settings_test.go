package sysops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSettingsStoreMigratesLegacyIdleAndSupportsIfUnset(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	legacyIdle := filepath.Join(dir, "idle-minutes")
	if err := os.WriteFile(legacyIdle, []byte("45\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewSettingsStore(settingsPath, legacyIdle, func() string { return sessionproto.HarnessAgy })
	got := store.Read()
	if got.IdleMinutes != 45 || !got.IdleMinutesSet {
		t.Fatalf("应自动迁移旧 idle-minutes：%#v", got)
	}
	if got.DefaultHarness != sessionproto.HarnessAgy || got.DefaultHarnessSet {
		t.Fatalf("未显式设置默认工具时应走探测推荐：%#v", got)
	}
	if !got.AutoTitle || got.AutoTitleSet {
		t.Fatalf("自动标题默认应为 true 且未显式设置：%#v", got)
	}
	if _, err := os.Stat(legacyIdle); !os.IsNotExist(err) {
		t.Fatalf("迁移后应删除旧 idle-minutes 文件：%v", err)
	}

	// IfUnset 只补未设项，不覆盖已迁移的 idle_minutes
	codex := sessionproto.HarnessCodex
	idle90 := 90
	cwd := "/workspace/demo/"
	snap, changed, err := store.Update(sessionproto.CoreSettingsPatch{
		DefaultHarness: &codex,
		IdleMinutes:    &idle90,
		DefaultCwd:     &cwd,
		IfUnset:        true,
	})
	if err != nil || !changed {
		t.Fatalf("Update IfUnset 失败：changed=%v err=%v", changed, err)
	}
	if snap.DefaultHarness != sessionproto.HarnessCodex || !snap.DefaultHarnessSet || snap.IdleMinutes != 45 || snap.DefaultCwd != "/workspace/demo" {
		t.Fatalf("IfUnset 结果不符：%#v", snap)
	}

	// 再次 IfUnset 不应覆盖已设项，且 changed 应为 false
	claude := sessionproto.HarnessClaude
	otherCwd := "/other"
	snap2, changed2, err := store.Update(sessionproto.CoreSettingsPatch{
		DefaultHarness: &claude,
		DefaultCwd:     &otherCwd,
		IfUnset:        true,
	})
	if err != nil || changed2 {
		t.Fatalf("二次 IfUnset 不应触发写入：changed=%v err=%v", changed2, err)
	}
	if snap2.DefaultHarness != sessionproto.HarnessCodex || snap2.DefaultCwd != "/workspace/demo" {
		t.Fatalf("二次 IfUnset 误改值：%#v", snap2)
	}
}
