package sysops

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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

func TestSettingsStoreThinkingTranslateKeyIsolationAndOriginGuard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	keyPath := filepath.Join(dir, "thinking-translate-key")
	store := NewSettingsStore(settingsPath, "", nil)

	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }

	// 1. 初始保存配置与密钥：密钥单独落 0o600 文件，绝不进 settings.json
	secret1 := "sk-first-secret-111111"
	snap, changed, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateEnabled: boolPtr(true),
		ThinkingTranslateBaseURL: strPtr("https://api.example.com/v1"),
		ThinkingTranslateModel:   strPtr("gpt-4o-mini"),
		ThinkingTranslateAPIKey:  strPtr(secret1),
	})
	if err != nil || !changed {
		t.Fatalf("initial Update failed: changed=%v err=%v", changed, err)
	}
	if !snap.ThinkingTranslateEnabled || snap.ThinkingTranslateBaseURL != "https://api.example.com/v1" ||
		snap.ThinkingTranslateModel != "gpt-4o-mini" || !snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 1 {
		t.Fatalf("unexpected initial snap: %#v", snap)
	}
	if !snap.ThinkingTranslateReady() {
		t.Fatal("expected ThinkingTranslateReady() == true")
	}

	rawSettings, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawSettings), secret1) || strings.Contains(string(rawSettings), "thinking_translate_api_key") {
		t.Fatalf("settings.json must never contain API key: %s", rawSettings)
	}
	fi, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode = %o, want 0600", fi.Mode().Perm())
	}
	readSnap, readKey, err := store.ReadThinkingTranslateConfig()
	if err != nil || readSnap != snap || readKey != secret1 {
		t.Fatalf("ReadThinkingTranslateConfig = (%#v, %q, %v)", readSnap, readKey, err)
	}

	// 2. 原地轮换密钥（HasKey 保持 true）：递增 ThinkingTranslateKeyRev 且 changed=true
	secret2 := "sk-second-secret-222222"
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr(secret2),
	})
	if err != nil || !changed || !snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("key rotation failed: snap=%#v changed=%v err=%v", snap, changed, err)
	}

	// 写入相同密钥：不递增 KeyRev，changed=false
	snapSame, changedSame, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr("  " + secret2 + "\n"),
	})
	if err != nil || changedSame || snapSame.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("identical key should be noop: snap=%#v changed=%v err=%v", snapSame, changedSame, err)
	}

	// 3. IfUnset 不覆盖已存非空密钥
	snapIfUnset, changedIfUnset, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr("sk-should-not-overwrite"),
		IfUnset:                 true,
	})
	if err != nil || changedIfUnset || snapIfUnset.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("IfUnset overwrote existing key: snap=%#v changed=%v err=%v", snapIfUnset, changedIfUnset, err)
	}
	if _, gotKey, err := store.ReadThinkingTranslateConfig(); err != nil || gotKey != secret2 {
		t.Fatalf("key after IfUnset = %q, want %q (err=%v)", gotKey, secret2, err)
	}

	// 4. 同源站路径/大小写/默认端口变化，允许省略 api_key 沿用旧密钥
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateBaseURL: strPtr("HTTPS://API.EXAMPLE.COM:443/v2"),
	})
	if err != nil || !changed || !snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 2 {
		t.Fatalf("same-origin update failed: snap=%#v changed=%v err=%v", snap, changed, err)
	}

	// 5. 换源站（不同主机或不同 scheme）且省略 api_key（nil）时拒绝保存，且不改写磁盘
	for _, crossURL := range []string{
		"https://evil.example.com/v1",
		"http://api.example.com/v1",
		"https://api.example.com:8443/v1",
	} {
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr(crossURL),
		}); err == nil || ch {
			t.Fatalf("cross-origin update to %q without api_key should fail (changed=%v)", crossURL, ch)
		}
	}
	if afterSnap, afterKey, err := store.ReadThinkingTranslateConfig(); err != nil ||
		afterSnap.ThinkingTranslateBaseURL != "HTTPS://API.EXAMPLE.COM:443/v2" || afterKey != secret2 {
		t.Fatalf("failed cross-origin update mutated state: snap=%#v key=%q err=%v", afterSnap, afterKey, err)
	}

	// 6. 换源站并显式传新密钥：允许保存，先换密钥再写 settings.json，KeyRev 递增
	secret3 := "sk-third-secret-333333"
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateBaseURL: strPtr("https://new-provider.example.com/v1"),
		ThinkingTranslateAPIKey:  strPtr(secret3),
	})
	if err != nil || !changed || !snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 3 {
		t.Fatalf("cross-origin update with new key failed: snap=%#v changed=%v err=%v", snap, changed, err)
	}
	if _, gotKey, err := store.ReadThinkingTranslateConfig(); err != nil || gotKey != secret3 {
		t.Fatalf("key after cross-origin rotate = %q, want %q", gotKey, secret3)
	}

	// 7. 换源站并显式传 "" 清空旧密钥：允许保存，删除密钥文件，HasKey=false，KeyRev 递增
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateBaseURL: strPtr("http://127.0.0.1:11434/v1"),
		ThinkingTranslateAPIKey:  strPtr(""),
	})
	if err != nil || !changed || snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 4 {
		t.Fatalf("cross-origin clear key failed: snap=%#v changed=%v err=%v", snap, changed, err)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("key file should be deleted after clear, err=%v", err)
	}

	// 再次清空不存在的密钥文件：noop
	snapNoop, changedNoop, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr(""),
	})
	if err != nil || changedNoop || snapNoop.ThinkingTranslateKeyRev != 4 {
		t.Fatalf("second clear should be noop: snap=%#v changed=%v err=%v", snapNoop, changedNoop, err)
	}

	// 8. 无已存密钥时换源站且省略 api_key：允许
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateBaseURL: strPtr("http://127.0.0.1:8080/v1"),
	})
	if err != nil || !changed || snap.ThinkingTranslateHasKey {
		t.Fatalf("cross-origin without stored key should succeed: snap=%#v changed=%v err=%v", snap, changed, err)
	}

	// 9. 无已存密钥时 IfUnset 允许首次写入密钥
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr("sk-ifunset-first"),
		IfUnset:                 true,
	})
	if err != nil || !changed || !snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 5 {
		t.Fatalf("IfUnset initial key write failed: snap=%#v changed=%v err=%v", snap, changed, err)
	}
}

func TestSettingsStoreThinkingTranslateValidationAndKeyFileLimits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	keyPath := filepath.Join(dir, "thinking-translate-key")
	store := NewSettingsStore(settingsPath, "", nil)
	strPtr := func(s string) *string { return &s }

	badPatches := []struct {
		name  string
		patch sessionproto.CoreSettingsPatch
	}{
		{"url with userinfo", sessionproto.CoreSettingsPatch{ThinkingTranslateBaseURL: strPtr("https://user:pass@api.example.com/v1")}},
		{"ftp scheme", sessionproto.CoreSettingsPatch{ThinkingTranslateBaseURL: strPtr("ftp://api.example.com/v1")}},
		{"file scheme", sessionproto.CoreSettingsPatch{ThinkingTranslateBaseURL: strPtr("file:///etc/passwd")}},
		{"empty host", sessionproto.CoreSettingsPatch{ThinkingTranslateBaseURL: strPtr("https:///v1")}},
		{"model with space", sessionproto.CoreSettingsPatch{ThinkingTranslateModel: strPtr("gpt 4")}},
		{"model too long", sessionproto.CoreSettingsPatch{ThinkingTranslateModel: strPtr(strings.Repeat("a", 201))}},
		{"model with control char", sessionproto.CoreSettingsPatch{ThinkingTranslateModel: strPtr("gpt-4\nmini")}},
		{"api key with space", sessionproto.CoreSettingsPatch{ThinkingTranslateAPIKey: strPtr("sk-abc def")}},
		{"api key with newline", sessionproto.CoreSettingsPatch{ThinkingTranslateAPIKey: strPtr("sk-abc\ndef")}},
		{"api key over 64KiB", sessionproto.CoreSettingsPatch{ThinkingTranslateAPIKey: strPtr(strings.Repeat("k", (64<<10)+1))}},
	}
	for _, tc := range badPatches {
		t.Run(tc.name, func(t *testing.T) {
			if _, ch, err := store.Update(tc.patch); err == nil || ch {
				t.Fatalf("expected validation error for %s, got changed=%v err=%v", tc.name, ch, err)
			}
		})
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("invalid patches should not create key file: %v", err)
	}

	// 恰好 64 KiB 的密钥可正常写入并读回
	exactDir := t.TempDir()
	exactStore := NewSettingsStore(filepath.Join(exactDir, "settings.json"), "", nil)
	exactKey := strings.Repeat("k", 64<<10)
	if snap, ch, err := exactStore.Update(sessionproto.CoreSettingsPatch{ThinkingTranslateAPIKey: strPtr(exactKey)}); err != nil || !ch || !snap.ThinkingTranslateHasKey {
		t.Fatalf("exact 64KiB key update failed: snap=%#v changed=%v err=%v", snap, ch, err)
	}
	if _, gotKey, err := exactStore.ReadThinkingTranslateConfig(); err != nil || gotKey != exactKey {
		t.Fatalf("exact 64KiB key read back failed: len=%d err=%v", len(gotKey), err)
	}

	// 超过 64 KiB 的密钥文件拒绝读取
	oversizedDir := t.TempDir()
	oversizedStore := NewSettingsStore(filepath.Join(oversizedDir, "settings.json"), "", nil)
	if err := os.WriteFile(filepath.Join(oversizedDir, "thinking-translate-key"), make([]byte, (64<<10)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := oversizedStore.Read(); !errors.Is(err, fsutil.ErrFileTooLarge) {
		t.Fatalf("Read with oversized key file err = %v, want ErrFileTooLarge", err)
	}

	// 密钥文件是命名管道时非阻塞拒绝
	if runtime.GOOS != "windows" {
		fifoDir := t.TempDir()
		fifoKey := filepath.Join(fifoDir, "thinking-translate-key")
		if err := syscall.Mkfifo(fifoKey, 0o600); err != nil {
			t.Fatal(err)
		}
		fifoStore := NewSettingsStore(filepath.Join(fifoDir, "settings.json"), "", nil)
		done := make(chan error, 1)
		go func() {
			_, err := fifoStore.Read()
			done <- err
		}()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("Read with FIFO key file should fail")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Read with FIFO key file blocked")
		}
	}

	// 孤儿密钥文件（磁盘有密钥但 settings.json 无 BaseURL）：首次设置 BaseURL 省略 api_key 必须拒绝
	orphanDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(orphanDir, "thinking-translate-key"), []byte("sk-orphan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	orphanStore := NewSettingsStore(filepath.Join(orphanDir, "settings.json"), "", nil)
	if _, ch, err := orphanStore.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateBaseURL: strPtr("https://api.example.com/v1"),
	}); err == nil || ch {
		t.Fatalf("orphan key file + new BaseURL without api_key must be rejected: changed=%v err=%v", ch, err)
	}

	// 密钥路径为非空目录时，读取拦截（非普通文件）
	dirKeyPath := filepath.Join(t.TempDir(), "settings.json")
	dirKeyFile := filepath.Join(filepath.Dir(dirKeyPath), "thinking-translate-key")
	if err := os.MkdirAll(filepath.Join(dirKeyFile, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	dirKeyStore := NewSettingsStore(dirKeyPath, "", nil)
	if _, err := dirKeyStore.Read(); err == nil {
		t.Fatal("Read with directory key path should fail")
	}
}

func TestSettingsStoreDoubleWriteRollback(t *testing.T) {
	t.Parallel()
	strPtr := func(s string) *string { return &s }

	// (a1) 第一阶段写密钥失败时，不得改写 settings.json 且不触发 onChange
	t.Run("phase1 write failure leaves settings untouched", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keyPath := filepath.Join(dir, "thinking-translate-key")
		store := NewSettingsStore(settingsPath, "", nil)
		if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://old.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr("sk-old\n"),
		}); err != nil {
			t.Fatal(err)
		}
		var notified bool
		store.OnChange(func(_, _ sessionproto.CoreSettings) { notified = true })
		writeErr := errors.New("injected key write failure")
		store.writeKey = func(string, []byte, os.FileMode) error { return writeErr }
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://new.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr("sk-new"),
		}); !errors.Is(err, writeErr) || ch {
			t.Fatalf("expected injected write error, got changed=%v err=%v", ch, err)
		}
		if notified {
			t.Fatal("onChange must not fire on phase1 write failure")
		}
		raw, _ := os.ReadFile(settingsPath)
		if strings.Contains(string(raw), "https://new.example.com/v1") {
			t.Fatalf("settings.json mutated on phase1 write failure: %s", raw)
		}
		gotKey, _ := os.ReadFile(keyPath)
		if string(gotKey) != "sk-old" {
			t.Fatalf("key file mutated on phase1 write failure: %q", gotKey)
		}
	})

	// (a2) 第一阶段删密钥失败时，不得改写 settings.json 且不触发 onChange
	t.Run("phase1 delete failure leaves settings untouched", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		store := NewSettingsStore(settingsPath, "", nil)
		if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://old.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr("sk-old"),
		}); err != nil {
			t.Fatal(err)
		}
		var notified bool
		store.OnChange(func(_, _ sessionproto.CoreSettings) { notified = true })
		delErr := errors.New("injected key delete failure")
		store.removeKey = func(string) error { return delErr }
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://new.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr(""),
		}); !errors.Is(err, delErr) || ch {
			t.Fatalf("expected injected delete error, got changed=%v err=%v", ch, err)
		}
		if notified {
			t.Fatal("onChange must not fire on phase1 delete failure")
		}
		raw, _ := os.ReadFile(settingsPath)
		if strings.Contains(string(raw), "https://new.example.com/v1") {
			t.Fatalf("settings.json mutated on phase1 delete failure: %s", raw)
		}
	})

	// (b1) 第二阶段 saveLocked 失败：覆写已有密钥时必须恢复原字节内容（含尾换行）且不触发 onChange
	t.Run("phase2 save failure rolls back overwritten key", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keyPath := filepath.Join(dir, "thinking-translate-key")
		store := NewSettingsStore(settingsPath, "", nil)
		if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://old.example.com/v1"),
		}); err != nil {
			t.Fatal(err)
		}
		origBytes := []byte("sk-orig-exact\n")
		if err := os.WriteFile(keyPath, origBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		var notified bool
		store.OnChange(func(_, _ sessionproto.CoreSettings) { notified = true })
		saveErr := errors.New("injected save failure")
		store.saveSettings = func(string, []byte) error { return saveErr }
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://new.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr("sk-new-should-rollback"),
		}); !errors.Is(err, saveErr) || ch {
			t.Fatalf("expected save failure, got changed=%v err=%v", ch, err)
		}
		if notified {
			t.Fatal("onChange must not fire on phase2 save failure")
		}
		gotKey, err := os.ReadFile(keyPath)
		if err != nil || string(gotKey) != string(origBytes) {
			t.Fatalf("key file not rolled back to original bytes: got=%q err=%v want=%q", gotKey, err, origBytes)
		}
		raw, _ := os.ReadFile(settingsPath)
		if strings.Contains(string(raw), "https://new.example.com/v1") {
			t.Fatalf("settings.json should still contain old URL: %s", raw)
		}
	})

	// (b2) 第二阶段 saveLocked 失败：原本不存在密钥文件时必须删除新建密钥文件
	t.Run("phase2 save failure removes newly created key", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keyPath := filepath.Join(dir, "thinking-translate-key")
		store := NewSettingsStore(settingsPath, "", nil)
		saveErr := errors.New("injected save failure")
		store.saveSettings = func(string, []byte) error { return saveErr }
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://new.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr("sk-created"),
		}); !errors.Is(err, saveErr) || ch {
			t.Fatalf("expected save failure, got changed=%v err=%v", ch, err)
		}
		if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
			t.Fatalf("newly created key file should be removed on rollback, err=%v", err)
		}
	})

	// (b3) 第二阶段 saveLocked 失败：删除已有密钥后必须恢复原密钥文件
	t.Run("phase2 save failure restores deleted key", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keyPath := filepath.Join(dir, "thinking-translate-key")
		store := NewSettingsStore(settingsPath, "", nil)
		if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://old.example.com/v1"),
		}); err != nil {
			t.Fatal(err)
		}
		origBytes := []byte("sk-to-restore\n")
		if err := os.WriteFile(keyPath, origBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		saveErr := errors.New("injected save failure")
		store.saveSettings = func(string, []byte) error { return saveErr }
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateBaseURL: strPtr("https://new.example.com/v1"),
			ThinkingTranslateAPIKey:  strPtr(""),
		}); !errors.Is(err, saveErr) || ch {
			t.Fatalf("expected save failure, got changed=%v err=%v", ch, err)
		}
		gotKey, err := os.ReadFile(keyPath)
		if err != nil || string(gotKey) != string(origBytes) {
			t.Fatalf("deleted key file not restored on rollback: got=%q err=%v", gotKey, err)
		}
	})

	// (b4) 回滚本身也失败时，通过 errors.Join 同时返回原始保存错误与回滚错误
	t.Run("phase2 rollback failure joins both errors", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		store := NewSettingsStore(settingsPath, "", nil)
		saveErr := errors.New("injected save failure")
		rollbackErr := errors.New("injected rollback remove failure")
		store.saveSettings = func(string, []byte) error { return saveErr }
		store.removeKey = func(string) error { return rollbackErr }
		if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
			ThinkingTranslateAPIKey: strPtr("sk-new"),
		}); !errors.Is(err, saveErr) || !errors.Is(err, rollbackErr) || ch {
			t.Fatalf("expected joined saveErr and rollbackErr, got changed=%v err=%v", ch, err)
		}
	})
}

func TestSettingsStoreReadFallbackAndKeySelfHeal(t *testing.T) {
	t.Parallel()
	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }
	intPtr := func(n int) *int { return &n }

	// (a1) settings.json 损坏时 Read() 仍返回默认快照（非零值）
	corruptDir := t.TempDir()
	corruptPath := filepath.Join(corruptDir, "settings.json")
	if err := os.WriteFile(corruptPath, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	corruptStore := NewSettingsStore(corruptPath, "", func() string { return sessionproto.HarnessCodex })
	snap, err := corruptStore.Read()
	if err == nil {
		t.Fatal("expected error reading corrupted settings.json")
	}
	if !snap.AutoTitle || !snap.NextSuggestion || snap.IdleMinutes != sessionproto.DefaultIdleMinutes || snap.DefaultHarness != sessionproto.HarnessCodex {
		t.Fatalf("corrupted settings.json Read() returned zero/bad fallback snapshot: %#v", snap)
	}

	// (a2) thinking-translate-key 超长时 Read() 仍返回已读到的 settings.json 快照且 HasKey=false
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	keyPath := filepath.Join(dir, "thinking-translate-key")
	store := NewSettingsStore(settingsPath, "", nil)
	if _, _, err := store.Update(sessionproto.CoreSettingsPatch{
		AutoTitle:                boolPtr(true),
		NextSuggestion:           boolPtr(true),
		IdleMinutes:              intPtr(30),
		ThinkingTranslateBaseURL: strPtr("https://api.example.com/v1"),
		ThinkingTranslateModel:   strPtr("gpt-4o-mini"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, make([]byte, (64<<10)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	snapKeyErr, err := store.Read()
	if err == nil {
		t.Fatal("expected error reading oversized key file")
	}
	if !snapKeyErr.AutoTitle || !snapKeyErr.NextSuggestion || snapKeyErr.IdleMinutes != 30 ||
		snapKeyErr.ThinkingTranslateBaseURL != "https://api.example.com/v1" || snapKeyErr.ThinkingTranslateHasKey {
		t.Fatalf("oversized key file Read() returned bad fallback snapshot: %#v", snapKeyErr)
	}

	// (b1) 密钥文件超长/损坏时，修改无关主机设置（IdleMinutes/AutoTitle）不得被阻断
	snapUnrelated, changed, err := store.Update(sessionproto.CoreSettingsPatch{
		IdleMinutes: intPtr(45),
		AutoTitle:   boolPtr(false),
	})
	if err != nil || !changed {
		t.Fatalf("unrelated settings update blocked by corrupt key file: changed=%v err=%v", changed, err)
	}
	if snapUnrelated.IdleMinutes != 45 || snapUnrelated.AutoTitle || snapUnrelated.ThinkingTranslateHasKey {
		t.Fatalf("unexpected snap after unrelated update: %#v", snapUnrelated)
	}

	// (c) 密钥文件超长/损坏时，换源站且未显式提供 api_key 仍必须拒绝保存
	if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateBaseURL: strPtr("https://evil.example.com/v1"),
	}); err == nil || ch {
		t.Fatalf("cross-origin update without api_key must be rejected even with corrupt key file: changed=%v err=%v", ch, err)
	}

	// (b2) 密钥文件超长/损坏时，显式传空串可删除自愈
	snapCleared, ch, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr(""),
	})
	if err != nil || !ch || snapCleared.ThinkingTranslateHasKey {
		t.Fatalf("clear corrupt key file failed: snap=%#v changed=%v err=%v", snapCleared, ch, err)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("corrupt key file should be removed after clear, err=%v", err)
	}

	// (b3) 再次写入超长密钥后，显式传新合法密钥可覆写自愈
	if err := os.WriteFile(keyPath, make([]byte, (64<<10)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	snapHealed, ch, err := store.Update(sessionproto.CoreSettingsPatch{
		ThinkingTranslateAPIKey: strPtr("sk-healed-key"),
	})
	if err != nil || !ch || !snapHealed.ThinkingTranslateHasKey {
		t.Fatalf("overwrite corrupt key file failed: snap=%#v changed=%v err=%v", snapHealed, ch, err)
	}
	if _, gotKey, err := store.ReadThinkingTranslateConfig(); err != nil || gotKey != "sk-healed-key" {
		t.Fatalf("healed key read back = (%q, %v), want sk-healed-key", gotKey, err)
	}
}
