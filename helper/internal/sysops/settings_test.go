package sysops

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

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
	got, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if got.IdleMinutes != 45 || !got.IdleMinutesSet {
		t.Fatalf("应自动迁移旧 idle-minutes：%#v", got)
	}
	if got.DefaultHarness != sessionproto.HarnessAgy || got.DefaultHarnessSet {
		t.Fatalf("未显式设置默认工具时应走探测推荐：%#v", got)
	}
	if !got.AutoTitle || got.AutoTitleSet {
		t.Fatalf("自动标题默认应为 true 且未显式设置：%#v", got)
	}
	if !got.NextSuggestion || got.NextSuggestionSet {
		t.Fatalf("下一句建议默认应为 true 且未显式设置：%#v", got)
	}
	if _, err := os.Stat(legacyIdle); !os.IsNotExist(err) {
		t.Fatalf("迁移后应删除旧 idle-minutes 文件：%v", err)
	}

	// IfUnset 只补未设项，不覆盖已迁移的 idle_minutes
	codex := sessionproto.HarnessCodex
	idle90 := 90
	cwd := "/workspace/demo/"
	nextOff := false
	snap, changed, err := store.Update(sessionproto.CoreSettingsPatch{
		DefaultHarness: &codex,
		NextSuggestion: &nextOff,
		IdleMinutes:    &idle90,
		DefaultCwd:     &cwd,
		IfUnset:        true,
	})
	if err != nil || !changed {
		t.Fatalf("Update IfUnset 失败：changed=%v err=%v", changed, err)
	}
	if snap.DefaultHarness != sessionproto.HarnessCodex || !snap.DefaultHarnessSet || snap.NextSuggestion || !snap.NextSuggestionSet || snap.IdleMinutes != 45 || snap.DefaultCwd != "/workspace/demo" {
		t.Fatalf("IfUnset 结果不符：%#v", snap)
	}

	// 再次 IfUnset 不应覆盖已设项，且 changed 应为 false
	agy := sessionproto.HarnessAgy
	otherCwd := "/other"
	nextOn := true
	snap2, changed2, err := store.Update(sessionproto.CoreSettingsPatch{
		DefaultHarness: &agy,
		NextSuggestion: &nextOn,
		DefaultCwd:     &otherCwd,
		IfUnset:        true,
	})
	if err != nil || changed2 {
		t.Fatalf("二次 IfUnset 不应触发写入：changed=%v err=%v", changed2, err)
	}
	if snap2.DefaultHarness != sessionproto.HarnessCodex || snap2.NextSuggestion || !snap2.NextSuggestionSet || snap2.DefaultCwd != "/workspace/demo" {
		t.Fatalf("二次 IfUnset 误改值：%#v", snap2)
	}
	// CoreSettings 必须支持直接 == / != 值比较（供 hub/core_settings.go 使用）
	if snap != snap2 {
		t.Fatalf("相同值快照比较不相等：%#v != %#v", snap, snap2)
	}
}

func TestSettingsStoreOnChangeNotifiesOutsideLock(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)
	var events [][2]bool
	store.OnChange(func(prev, next sessionproto.CoreSettings) {
		// 回调里重入 Read() 不得死锁
		cur, err := store.Read()
		if err != nil || cur != next {
			t.Errorf("回调内 Read()=%+v err=%v, want %+v", cur, err, next)
		}
		events = append(events, [2]bool{prev.NextSuggestion, next.NextSuggestion})
	})

	off := false
	if _, changed, err := store.Update(sessionproto.CoreSettingsPatch{NextSuggestion: &off}); err != nil || !changed {
		t.Fatalf("关闭失败：changed=%v err=%v", changed, err)
	}
	if _, changed, err := store.Update(sessionproto.CoreSettingsPatch{NextSuggestion: &off}); err != nil || changed {
		t.Fatalf("幂等关闭不应触发变更：changed=%v err=%v", changed, err)
	}
	on := true
	if _, changed, err := store.Update(sessionproto.CoreSettingsPatch{NextSuggestion: &on}); err != nil || !changed {
		t.Fatalf("重新开启失败：changed=%v err=%v", changed, err)
	}
	if len(events) != 2 || events[0] != [2]bool{true, false} || events[1] != [2]bool{false, true} {
		t.Fatalf("OnChange 事件不符：%v", events)
	}
}

func TestSettingsStorePreservesUnreadableSettings(t *testing.T) {
	for _, original := range []string{"", "{", "null", `{"auto_title":"bad","default_cwd":"/saved"}`} {
		t.Run(original, func(t *testing.T) {
			dir := t.TempDir()
			path, legacy := filepath.Join(dir, "settings.json"), filepath.Join(dir, "idle-minutes")
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(legacy, []byte("45"), 0600); err != nil {
				t.Fatal(err)
			}
			store := NewSettingsStore(path, legacy, nil)
			if _, err := store.Read(); err == nil {
				t.Error("读取损坏的设置未报错")
			}
			auto := false
			if _, changed, err := store.Update(sessionproto.CoreSettingsPatch{AutoTitle: &auto}); err == nil || changed {
				t.Errorf("文件损坏时仍允许更新，changed=%v err=%v", changed, err)
			}
			for file, want := range map[string]string{path: original, legacy: "45"} {
				if got, err := os.ReadFile(file); err != nil || string(got) != want {
					t.Errorf("%s 被改写，内容 %q，错误 %v", filepath.Base(file), got, err)
				}
			}
		})
	}
}

func TestSettingsStoreRejectsPipeBeforeMigration(t *testing.T) {
	for _, file := range []string{"settings.json", "idle-minutes"} {
		t.Run(file, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, file)
			if err := syscall.Mkfifo(path, 0600); err != nil {
				t.Fatal(err)
			}
			store := NewSettingsStore(filepath.Join(dir, "settings.json"), filepath.Join(dir, "idle-minutes"), nil)
			done := make(chan error, 1)
			go func() {
				n := 60
				_, _, err := store.Update(sessionproto.CoreSettingsPatch{IfUnset: true, IdleMinutes: &n})
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("未能读取已有设置却仍写入了推荐值")
				}
			case <-time.After(5 * time.Second):
				if f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
					_ = f.Close()
				}
				t.Fatal("设置读取阻塞")
			}
			if st, err := os.Stat(path); err != nil || st.Mode()&os.ModeNamedPipe == 0 {
				t.Fatal("原文件被改写")
			}
		})
	}
}
