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
	// CoreSettings 通过 Equal 方法比较值等价性（含 FastGUIEndpoints 切片）
	if !snap.Equal(snap2) {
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
		if err != nil || !cur.Equal(next) {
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
		ThinkingTranslateEnabled:         boolPtr(true),
		ThinkingTranslateBaseURL:         strPtr("https://api.example.com/v1"),
		ThinkingTranslateModel:           strPtr("gpt-4o-mini"),
		ThinkingTranslateReasoningEffort: strPtr("none"),
		ThinkingTranslateAPIKey:          strPtr(secret1),
	})
	if err != nil || !changed {
		t.Fatalf("initial Update failed: changed=%v err=%v", changed, err)
	}
	if !snap.ThinkingTranslateEnabled || snap.ThinkingTranslateBaseURL != "https://api.example.com/v1" ||
		snap.ThinkingTranslateModel != "gpt-4o-mini" || snap.ThinkingTranslateReasoningEffort != "none" || !snap.ThinkingTranslateHasKey || snap.ThinkingTranslateKeyRev != 1 {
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
	if err != nil || !readSnap.Equal(snap) || readKey != secret1 {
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
		{"reasoning effort max rejected", sessionproto.CoreSettingsPatch{ThinkingTranslateReasoningEffort: strPtr("max")}},
		{"reasoning effort unknown rejected", sessionproto.CoreSettingsPatch{ThinkingTranslateReasoningEffort: strPtr("turbo")}},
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

func TestSettingsStoreFastGUIMultiEndpointAndVersionedKeys(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	keysDir := filepath.Join(dir, "fastgui-keys")
	store := NewSettingsStore(settingsPath, "", nil)

	strPtr := func(s string) *string { return &s }
	boolPtr := func(b bool) *bool { return &b }
	intPtr := func(n int) *int { return &n }

	// 1. 新建首套端点（带密钥）：服务端生成安全 ID，首套自动激活，密钥落 0o600 版本文件，目录 0o700，绝不落 settings.json
	secretA1 := "sk-fastgui-a-v1-secret"
	snap, changed, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:            "Primary Vision",
		BaseURL:         "https://primary.example.com/v1",
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "low",
		APIKey:          strPtr(secretA1),
	})
	if err != nil || !changed {
		t.Fatalf("create first endpoint failed: changed=%v err=%v", changed, err)
	}
	if len(snap.FastGUIEndpoints) != 1 || snap.FastGUIActiveID == "" || snap.FastGUIActiveID != snap.FastGUIEndpoints[0].ID {
		t.Fatalf("first endpoint should auto-activate: %+v", snap)
	}
	epAID := snap.FastGUIEndpoints[0].ID
	if !sessionproto.ValidFastGUIEndpointID(epAID) {
		t.Fatalf("generated endpoint id invalid: %q", epAID)
	}
	if !snap.FastGUIEndpoints[0].HasKey || snap.FastGUIEndpoints[0].KeyRev != 1 {
		t.Fatalf("unexpected first endpoint key state: %+v", snap.FastGUIEndpoints[0])
	}
	rawSettings, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawSettings), secretA1) || strings.Contains(string(rawSettings), "api_key") || strings.Contains(string(rawSettings), "has_key") {
		t.Fatalf("settings.json leaked key or has_key: %s", rawSettings)
	}
	if runtime.GOOS != "windows" {
		if dfi, err := os.Stat(keysDir); err != nil || dfi.Mode().Perm() != 0o700 {
			t.Fatalf("fastgui-keys dir perm = %v err=%v, want 0700", dfi, err)
		}
		if kfi, err := os.Stat(filepath.Join(keysDir, epAID+"-v1")); err != nil || kfi.Mode().Perm() != 0o600 {
			t.Fatalf("v1 key file perm = %v err=%v, want 0600", kfi, err)
		}
	}

	// 2. 新建第二套无密钥端点（不设 activate）：保留顺序且不抢占激活项
	snap, changed, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:    "Local Ollama",
		BaseURL: "http://127.0.0.1:11434/v1",
		Model:   "qwen-vl",
	})
	if err != nil || !changed || len(snap.FastGUIEndpoints) != 2 {
		t.Fatalf("create second endpoint failed: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	epBID := snap.FastGUIEndpoints[1].ID
	if snap.FastGUIActiveID != epAID {
		t.Fatalf("second endpoint without activate should not steal active id: got %q want %q", snap.FastGUIActiveID, epAID)
	}
	if snap.FastGUIEndpoints[1].HasKey || snap.FastGUIEndpoints[1].KeyRev != 0 {
		t.Fatalf("keyless endpoint should have KeyRev=0 HasKey=false: %+v", snap.FastGUIEndpoints[1])
	}
	if snap.FastGUIStandbyCount() != 1 {
		t.Fatalf("StandbyCount = %d, want 1", snap.FastGUIStandbyCount())
	}

	// 3. 新建第三套并显式 activate=true：同步切换激活项
	snap, changed, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:            "Backup Paid",
		BaseURL:         "https://backup.example.com/v1",
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "medium",
		APIKey:          strPtr("sk-backup-1"),
		Activate:        true,
	})
	if err != nil || !changed || len(snap.FastGUIEndpoints) != 3 || snap.FastGUIActiveID != snap.FastGUIEndpoints[2].ID {
		t.Fatalf("create third activated endpoint failed: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	epCID := snap.FastGUIEndpoints[2].ID

	// 4. 通过 Update 启用总开关、设 MaxTurns 与一键切换激活项
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{
		FastGUIEnabled:  boolPtr(true),
		FastGUIActiveID: strPtr(epAID),
		FastGUIMaxTurns: intPtr(60),
	})
	if err != nil || !changed || !snap.FastGUIEnabled || snap.FastGUIActiveID != epAID || snap.FastGUIMaxTurns != 60 || !snap.FastGUIReady() {
		t.Fatalf("Update fastgui patch failed: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	// MaxTurns=0 恢复默认 45（且二次传 0 为 noop）
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{FastGUIMaxTurns: intPtr(0)})
	if err != nil || !changed || snap.FastGUIMaxTurns != 0 || snap.EffectiveFastGUIMaxTurns() != 45 {
		t.Fatalf("reset MaxTurns=0 failed: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	if _, ch2, err := store.Update(sessionproto.CoreSettingsPatch{FastGUIMaxTurns: intPtr(0)}); err != nil || ch2 {
		t.Fatalf("second MaxTurns=0 should be noop: changed=%v err=%v", ch2, err)
	}
	// 切换至不存在的 active_id 拒绝
	if _, ch, err := store.Update(sessionproto.CoreSettingsPatch{FastGUIActiveID: strPtr("fg-missing")}); err == nil || ch {
		t.Fatalf("unknown FastGUIActiveID should fail: changed=%v err=%v", ch, err)
	}
	// 传空串可清空 FastGUIActiveID
	snap, changed, err = store.Update(sessionproto.CoreSettingsPatch{FastGUIActiveID: strPtr("")})
	if err != nil || !changed || snap.FastGUIActiveID != "" || snap.FastGUIReady() {
		t.Fatalf("clearing FastGUIActiveID failed: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	// 切回 epA
	if _, _, err := store.Update(sessionproto.CoreSettingsPatch{FastGUIActiveID: strPtr(epAID)}); err != nil {
		t.Fatal(err)
	}

	// 5. ReadFastGUIConfig 原子读取激活端点配置与密钥
	cfg, err := store.ReadFastGUIConfig()
	if err != nil || !cfg.Enabled || !cfg.HasActive || cfg.Active.ID != epAID || cfg.APIKey != secretA1 || cfg.StandbyCount != 2 {
		t.Fatalf("ReadFastGUIConfig unexpected: cfg=%+v err=%v", cfg, err)
	}

	// 6. 轮换 epA 密钥：先写 v2，更新 settings.json 后删旧版 v1；写入相同密钥为 noop
	secretA2 := "sk-fastgui-a-v2-secret"
	snap, changed, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID:      epAID,
		Name:            "Primary Vision",
		BaseURL:         "https://primary.example.com/v1",
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "low",
		APIKey:          strPtr(secretA2),
	})
	if err != nil || !changed || snap.FastGUIEndpoints[0].KeyRev != 2 || !snap.FastGUIEndpoints[0].HasKey {
		t.Fatalf("rotate key failed: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	if _, err := os.Stat(filepath.Join(keysDir, epAID+"-v1")); !os.IsNotExist(err) {
		t.Fatalf("old v1 key file should be removed after rotation, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(keysDir, epAID+"-v2")); err != nil {
		t.Fatalf("new v2 key file missing: %v", err)
	}
	if _, chSame, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID:      epAID,
		Name:            "Primary Vision",
		BaseURL:         "https://primary.example.com/v1",
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "low",
		APIKey:          strPtr("  " + secretA2 + "\n"),
	}); err != nil || chSame {
		t.Fatalf("identical key edit should be noop: changed=%v err=%v", chSame, err)
	}

	// 7. 单端点独立 SameOrigin：同源路径变化省略 api_key 沿用 v2；换源站省略 api_key 拒绝
	snap, changed, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID:      epAID,
		Name:            "Primary Vision",
		BaseURL:         "HTTPS://PRIMARY.EXAMPLE.COM:443/v2",
		Model:           "qwen4-35b-a3b",
		ReasoningEffort: "low",
	})
	if err != nil || !changed || snap.FastGUIEndpoints[0].KeyRev != 2 || !snap.FastGUIEndpoints[0].HasKey {
		t.Fatalf("same-origin edit failed: changed=%v err=%v", changed, err)
	}
	if _, ch, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID: epAID,
		Name:       "Primary Vision",
		BaseURL:    "https://evil.example.com/v1",
		Model:      "qwen4-35b-a3b",
	}); err == nil || ch {
		t.Fatalf("cross-origin edit without api_key must fail: changed=%v err=%v", ch, err)
	}
	// 无密钥端点 epB（KeyRev==0）换源站且省略 api_key 允许
	if _, ch, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID: epBID,
		Name:       "Local Ollama",
		BaseURL:    "http://127.0.0.1:8080/v1",
		Model:      "qwen-vl",
	}); err != nil || !ch {
		t.Fatalf("keyless endpoint cross-origin edit should succeed: changed=%v err=%v", ch, err)
	}

	// 8. 清空密钥（KeyRev=0）：先落盘 settings.json 再顺手删 <id>-v*
	snap, changed, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID: epAID,
		Name:       "Primary Vision",
		BaseURL:    "https://other-no-key.example.com/v1",
		Model:      "qwen4-35b-a3b",
		APIKey:     strPtr(""),
	})
	if err != nil || !changed || snap.FastGUIEndpoints[0].KeyRev != 0 || snap.FastGUIEndpoints[0].HasKey {
		t.Fatalf("clear key failed: changed=%v err=%v ep=%+v", changed, err, snap.FastGUIEndpoints[0])
	}
	if _, err := os.Stat(filepath.Join(keysDir, epAID+"-v2")); !os.IsNotExist(err) {
		t.Fatalf("v2 key file should be deleted after clearing key, err=%v", err)
	}
	// KeyRev==0 为合法无密钥：ReadFastGUIConfig 成功返回空串
	cfg, err = store.ReadFastGUIConfig()
	if err != nil || cfg.APIKey != "" || cfg.Active.HasKey {
		t.Fatalf("keyless active endpoint ReadFastGUIConfig failed: cfg=%+v err=%v", cfg, err)
	}

	// 9. 删除激活项清空 FastGUIActiveID（绝不静默切向其他端点）并清理密钥；显式传已删 endpoint_id 拒复活
	if _, _, err := store.Update(sessionproto.CoreSettingsPatch{FastGUIActiveID: strPtr(epCID)}); err != nil {
		t.Fatal(err)
	}
	snap, changed, err = store.DeleteFastGUIEndpoint(epCID)
	if err != nil || !changed || snap.FastGUIActiveID != "" || len(snap.FastGUIEndpoints) != 2 {
		t.Fatalf("deleting active endpoint must clear ActiveID without silent fallback: changed=%v err=%v snap=%+v", changed, err, snap)
	}
	if _, err := os.Stat(filepath.Join(keysDir, epCID+"-v1")); !os.IsNotExist(err) {
		t.Fatalf("deleted endpoint key file should be removed, err=%v", err)
	}
	// 拒复活已删端点
	if _, ch, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID: epCID,
		Name:       "Resurrect",
		BaseURL:    "https://backup.example.com/v1",
		Model:      "qwen4-35b-a3b",
	}); err == nil || ch {
		t.Fatalf("resurrecting deleted endpoint_id must fail: changed=%v err=%v", ch, err)
	}
	if _, ch, err := store.DeleteFastGUIEndpoint(epCID); err == nil || ch {
		t.Fatalf("deleting already deleted endpoint_id must fail: changed=%v err=%v", ch, err)
	}
}

func TestSettingsStoreFastGUIKeyMissingCrashConsistencyAndPrefixSafety(t *testing.T) {
	t.Parallel()
	strPtr := func(s string) *string { return &s }

	// A. 崩溃一致性：写新密钥阶段 1 失败 / 阶段 2 写 settings.json 失败均不损坏旧版密钥与旧配置
	t.Run("versioned key write failure modes", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keysDir := filepath.Join(dir, "fastgui-keys")
		store := NewSettingsStore(settingsPath, "", nil)

		snap, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			Name:    "Prod",
			BaseURL: "https://old.example.com/v1",
			Model:   "m1",
			APIKey:  strPtr("sk-v1"),
		})
		if err != nil {
			t.Fatal(err)
		}
		epID := snap.FastGUIEndpoints[0].ID

		var notified bool
		store.OnChange(func(_, _ sessionproto.CoreSettings) { notified = true })

		// 阶段 1 写 v2 失败：不动 settings.json 与 v1
		writeErr := errors.New("disk full writing v2")
		store.writeKey = func(string, []byte, os.FileMode) error { return writeErr }
		if _, ch, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			EndpointID: epID,
			Name:       "Prod",
			BaseURL:    "https://new.example.com/v1",
			Model:      "m1",
			APIKey:     strPtr("sk-v2"),
		}); !errors.Is(err, writeErr) || ch || notified {
			t.Fatalf("phase1 failure unexpected: changed=%v notified=%v err=%v", ch, notified, err)
		}
		store.writeKey = nil

		// 阶段 2 写 settings.json 失败：自动删除刚写的 v2，旧 v1 与旧 settings.json 完整保留
		saveErr := errors.New("save settings boom")
		store.saveSettings = func(string, []byte) error { return saveErr }
		if _, ch, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			EndpointID: epID,
			Name:       "Prod",
			BaseURL:    "https://new.example.com/v1",
			Model:      "m1",
			APIKey:     strPtr("sk-v2"),
		}); !errors.Is(err, saveErr) || ch || notified {
			t.Fatalf("phase2 failure unexpected: changed=%v notified=%v err=%v", ch, notified, err)
		}
		store.saveSettings = nil

		if _, err := os.Stat(filepath.Join(keysDir, epID+"-v2")); !os.IsNotExist(err) {
			t.Fatalf("failed phase2 should remove newly written v2, err=%v", err)
		}
		if rawV1, err := os.ReadFile(filepath.Join(keysDir, epID+"-v1")); err != nil || string(rawV1) != "sk-v1" {
			t.Fatalf("v1 should remain intact: raw=%q err=%v", rawV1, err)
		}
		cfg, err := store.ReadFastGUIConfig()
		if err != nil || cfg.Active.BaseURL != "https://old.example.com/v1" || cfg.APIKey != "sk-v1" || cfg.Active.KeyRev != 1 {
			t.Fatalf("state after phase2 failure corrupted: cfg=%+v err=%v", cfg, err)
		}

		// 清空密钥阶段 2 写 settings.json 失败：绝不先删 v1
		store.saveSettings = func(string, []byte) error { return saveErr }
		if _, ch, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			EndpointID: epID,
			Name:       "Prod",
			BaseURL:    "https://old.example.com/v1",
			Model:      "m1",
			APIKey:     strPtr(""),
		}); !errors.Is(err, saveErr) || ch {
			t.Fatalf("clear key phase2 failure unexpected: changed=%v err=%v", ch, err)
		}
		store.saveSettings = nil
		if _, err := os.Stat(filepath.Join(keysDir, epID+"-v1")); err != nil {
			t.Fatalf("v1 must survive failed settings save during clear: %v", err)
		}
	})

	// B. 区分 KeyRev==0 与 KeyRev>0 密钥丢失：ReadSnapshot 仅降级该条，ReadFastGUIConfig fail-closed，且可自愈
	t.Run("missing key degrades ReadSnapshot and fails closed on ReadFastGUIConfig", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keysDir := filepath.Join(dir, "fastgui-keys")
		store := NewSettingsStore(settingsPath, "", nil)

		snap1, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			Name: "ActiveEP", BaseURL: "https://a.example.com/v1", Model: "m1", APIKey: strPtr("sk-a"),
		})
		if err != nil {
			t.Fatal(err)
		}
		snap2, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			Name: "StandbyEP", BaseURL: "https://b.example.com/v1", Model: "m2", APIKey: strPtr("sk-b"),
		})
		if err != nil {
			t.Fatal(err)
		}
		activeID := snap1.FastGUIEndpoints[0].ID
		standbyID := snap2.FastGUIEndpoints[1].ID

		// 删除激活端点的 v1 密钥文件
		if err := os.Remove(filepath.Join(keysDir, activeID+"-v1")); err != nil {
			t.Fatal(err)
		}

		// 关闭状态下（FastGUIEnabled=false），旧激活端点缺密钥不应导致 ReadFastGUIConfig 报错
		if cfgDisabled, err := store.ReadFastGUIConfig(); err != nil || cfgDisabled.Enabled {
			t.Fatalf("disabled FastGUI must not fail ReadFastGUIConfig for missing old key: cfg=%+v err=%v", cfgDisabled, err)
		}

		// 开启总开关后，ReadSnapshot 仍仅降级激活条目 HasKey=false，备用条目仍 HasKey=true
		on := true
		if _, _, err := store.Update(sessionproto.CoreSettingsPatch{FastGUIEnabled: &on}); err != nil {
			t.Fatal(err)
		}

		// ReadSnapshot 不失败，仅降级激活条目 HasKey=false，备用条目仍 HasKey=true
		snap, keyErr, err := store.ReadSnapshot()
		if err != nil || keyErr != nil {
			t.Fatalf("ReadSnapshot should degrade missing fastgui key without error: keyErr=%v err=%v", keyErr, err)
		}
		if snap.FastGUIEndpoints[0].HasKey || snap.FastGUIEndpoints[0].KeyRev != 1 {
			t.Fatalf("missing key endpoint should degrade HasKey=false while preserving KeyRev=1: %+v", snap.FastGUIEndpoints[0])
		}
		if !snap.FastGUIEndpoints[1].HasKey || snap.FastGUIEndpoints[1].KeyRev != 1 {
			t.Fatalf("unrelated standby endpoint should stay HasKey=true: %+v", snap.FastGUIEndpoints[1])
		}

		// 开启状态下，ReadFastGUIConfig 对缺失密钥的激活端点必须 fail-closed
		if _, err := store.ReadFastGUIConfig(); err == nil {
			t.Fatal("ReadFastGUIConfig must fail-closed when active endpoint key file is missing")
		}

		// 即使密钥文件丢失，旧项 KeyRev > 0 换源站省略 api_key 仍拒绝
		if _, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			EndpointID: activeID,
			Name:       "ActiveEP",
			BaseURL:    "https://other.example.com/v1",
			Model:      "m1",
		}); err == nil {
			t.Fatal("cross-origin edit without api_key must still fail when KeyRev>0 file is missing")
		}

		// 显式重填新密钥可递增至 v2 自愈
		healed, changed, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			EndpointID: activeID,
			Name:       "ActiveEP",
			BaseURL:    "https://a.example.com/v1",
			Model:      "m1",
			APIKey:     strPtr("sk-a-healed"),
		})
		if err != nil || !changed || !healed.FastGUIEndpoints[0].HasKey || healed.FastGUIEndpoints[0].KeyRev != 2 {
			t.Fatalf("self-heal key failed: changed=%v err=%v ep=%+v", changed, err, healed.FastGUIEndpoints[0])
		}
		cfg, err := store.ReadFastGUIConfig()
		if err != nil || cfg.APIKey != "sk-a-healed" {
			t.Fatalf("ReadFastGUIConfig after heal: cfg=%+v err=%v", cfg, err)
		}

		// 删除备用端点密钥文件不应影响当前激活端点的 ReadFastGUIConfig
		if err := os.Remove(filepath.Join(keysDir, standbyID+"-v1")); err != nil {
			t.Fatal(err)
		}
		cfg, err = store.ReadFastGUIConfig()
		if err != nil || cfg.APIKey != "sk-a-healed" || cfg.Settings.FastGUIEndpoints[1].HasKey {
			t.Fatalf("missing standby key should not break active ReadFastGUIConfig: cfg=%+v err=%v", cfg, err)
		}
	})

	// C. 前缀安全：删除端点 "ep" 绝不误删端点 "ep-v1" 的密钥文件 "ep-v1-v1"
	t.Run("cleanup does not delete sibling endpoint with -v prefix", func(t *testing.T) {
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		keysDir := filepath.Join(dir, "fastgui-keys")
		if err := os.MkdirAll(keysDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settingsPath, []byte(`{
  "fastgui_active_id": "ep",
  "fastgui_endpoints": [
    {"id":"ep","name":"Short","base_url":"https://a.example.com/v1","model":"m1","key_rev":1},
    {"id":"ep-v1","name":"Sibling","base_url":"https://b.example.com/v1","model":"m2","key_rev":1}
  ]
}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(keysDir, "ep-v1"), []byte("sk-short"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(keysDir, "ep-v1-v1"), []byte("sk-sibling"), 0o600); err != nil {
			t.Fatal(err)
		}
		store := NewSettingsStore(settingsPath, "", nil)
		if _, _, err := store.DeleteFastGUIEndpoint("ep"); err != nil {
			t.Fatalf("DeleteFastGUIEndpoint(ep): %v", err)
		}
		if _, err := os.Stat(filepath.Join(keysDir, "ep-v1")); !os.IsNotExist(err) {
			t.Fatalf("ep-v1 should be deleted, err=%v", err)
		}
		if got, err := os.ReadFile(filepath.Join(keysDir, "ep-v1-v1")); err != nil || string(got) != "sk-sibling" {
			t.Fatalf("sibling key ep-v1-v1 was damaged: got=%q err=%v", got, err)
		}
	})

	// D. 16 套上限、参数校验与 sanitizeStored 剔除损坏项
	t.Run("limit 16 validation and sanitizeStored", func(t *testing.T) {
		dir := t.TempDir()
		store := NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)
		for i := range sessionproto.MaxFastGUIEndpoints {
			if _, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
				Name:    "EP-" + string(rune('A'+i)),
				BaseURL: "https://api.example.com/v1",
				Model:   "m1",
			}); err != nil {
				t.Fatalf("endpoint %d failed: %v", i, err)
			}
		}
		if _, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			Name: "EP-Overflow", BaseURL: "https://api.example.com/v1", Model: "m1",
		}); err == nil {
			t.Fatal("17th endpoint must be rejected")
		}

		// 校验非法参数
		badInputs := []FastGUIEndpointInput{
			{Name: "", BaseURL: "https://a.com/v1", Model: "m1"},
			{Name: strings.Repeat("字", 81), BaseURL: "https://a.com/v1", Model: "m1"},
			{Name: "Bad\nName", BaseURL: "https://a.com/v1", Model: "m1"},
			{Name: "QueryURL", BaseURL: "https://a.com/v1?k=1", Model: "m1"},
			{Name: "FragURL", BaseURL: "https://a.com/v1#sec", Model: "m1"},
			{Name: "UserinfoURL", BaseURL: "https://u:p@a.com/v1", Model: "m1"},
			{Name: "BadModel", BaseURL: "https://a.com/v1", Model: "m 1"},
			{Name: "MaxEffort", BaseURL: "https://a.com/v1", Model: "m1", ReasoningEffort: "max"},
			{Name: "BadEffort", BaseURL: "https://a.com/v1", Model: "m1", ReasoningEffort: "ultra"},
			{Name: "BadKey", BaseURL: "https://a.com/v1", Model: "m1", APIKey: strPtr("sk bad")},
			{Name: "LongKey", BaseURL: "https://a.com/v1", Model: "m1", APIKey: strPtr(strings.Repeat("k", MaxFastGUIKeyBytes+1))},
			{EndpointID: "BAD_UPPER", Name: "BadID", BaseURL: "https://a.com/v1", Model: "m1"},
		}
		for _, in := range badInputs {
			if _, _, err := store.SaveFastGUIEndpoint(in); err == nil {
				t.Errorf("expected validation error for %+v", in)
			}
		}

		// sanitizeStored 剔除重复 ID、非法 URL（含 query/fragment）、非法 effort（含 max）、非法 max_turns 和悬空 active_id
		corruptDir := t.TempDir()
		corruptPath := filepath.Join(corruptDir, "settings.json")
		if err := os.WriteFile(corruptPath, []byte(`{
  "fastgui_enabled": true,
  "fastgui_active_id": "bad-url",
  "fastgui_max_turns": 999,
  "fastgui_endpoints": [
    {"id":"good-1","name":"Good One","base_url":"https://a.example.com/v1","model":"m1","reasoning_effort":"low"},
    {"id":"good-1","name":"Duplicate","base_url":"https://dup.example.com/v1","model":"m2"},
    {"id":"bad-url","name":"Bad Query","base_url":"https://a.example.com/v1?x=1","model":"m1"},
    {"id":"bad-frag","name":"Bad Frag","base_url":"https://a.example.com/v1#frag","model":"m1"},
    {"id":"bad-effort","name":"Bad Effort","base_url":"https://a.example.com/v1","model":"m1","reasoning_effort":"max"},
    {"id":"BAD_ID","name":"Bad ID","base_url":"https://a.example.com/v1","model":"m1"},
    {"id":"good-2","name":"Good Two","base_url":"http://127.0.0.1:8080/v1","model":"m2","reasoning_effort":"none"}
  ]
}`), 0o600); err != nil {
			t.Fatal(err)
		}
		s2 := NewSettingsStore(corruptPath, "", nil)
		got, err := s2.Read()
		if err != nil {
			t.Fatalf("Read sanitized settings failed: %v", err)
		}
		if got.FastGUIMaxTurns != 0 || got.FastGUIActiveID != "" {
			t.Fatalf("invalid max_turns and dangling active_id should be cleared: %+v", got)
		}
		if len(got.FastGUIEndpoints) != 2 || got.FastGUIEndpoints[0].ID != "good-1" || got.FastGUIEndpoints[0].Name != "Good One" || got.FastGUIEndpoints[1].ID != "good-2" {
			t.Fatalf("sanitizeStored kept unexpected endpoints: %+v", got.FastGUIEndpoints)
		}
	})

	// E. OnChange 防御克隆隔离
	t.Run("OnChange receives isolated clones", func(t *testing.T) {
		dir := t.TempDir()
		store := NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)
		var seenSecond string
		store.OnChange(func(_, next sessionproto.CoreSettings) {
			if len(next.FastGUIEndpoints) > 0 {
				next.FastGUIEndpoints[0].Name = "MutatedInListener1"
			}
		})
		store.OnChange(func(_, next sessionproto.CoreSettings) {
			if len(next.FastGUIEndpoints) > 0 {
				seenSecond = next.FastGUIEndpoints[0].Name
			}
		})
		if _, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
			Name: "Original", BaseURL: "https://a.example.com/v1", Model: "m1",
		}); err != nil {
			t.Fatal(err)
		}
		if seenSecond != "Original" {
			t.Fatalf("listener1 mutation leaked into listener2: got %q", seenSecond)
		}
	})
}

func TestSettingsStoreFastGUIFailoverPoolAndCorruptBackupKeyIsolation(t *testing.T) {
	t.Parallel()
	strPtr := func(s string) *string { return &s }

	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	keysDir := filepath.Join(dir, "fastgui-keys")
	store := NewSettingsStore(settingsPath, "", nil)

	// 1. 主端点（有密钥）
	snap, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:     "Primary",
		BaseURL:  "https://primary.example.com/v1",
		Model:    "m1",
		APIKey:   strPtr("sk-primary"),
		Activate: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	primaryID := snap.FastGUIActiveID

	// 2. 备用 B1（AllowFailover=true，正常密钥）
	snap, _, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:          "Backup OK",
		BaseURL:       "https://b1.example.com/v1",
		Model:         "m2",
		APIKey:        strPtr("sk-backup-ok"),
		AllowFailover: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b1ID := snap.FastGUIEndpoints[1].ID

	// 3. 备用 B2（AllowFailover=false，绝不能进故障转移池）
	if _, _, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:          "Backup Disabled",
		BaseURL:       "https://b2.example.com/v1",
		Model:         "m3",
		APIKey:        strPtr("sk-backup-no"),
		AllowFailover: false,
	}); err != nil {
		t.Fatal(err)
	}

	// 4. 备用 B3（AllowFailover=true，密钥文件将被删坏）
	snap, _, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:          "Backup CorruptKey",
		BaseURL:       "https://b3.example.com/v1",
		Model:         "m4",
		APIKey:        strPtr("sk-backup-bad"),
		AllowFailover: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b3ID := snap.FastGUIEndpoints[3].ID

	// 5. 备用 B4（AllowFailover=true，合法无密钥）
	snap, _, err = store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		Name:          "Backup Keyless",
		BaseURL:       "http://127.0.0.1:11434/v1",
		Model:         "m5",
		AllowFailover: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b4ID := snap.FastGUIEndpoints[4].ID

	// 启用总开关
	enabled := true
	if _, _, err := store.Update(sessionproto.CoreSettingsPatch{FastGUIEnabled: &enabled}); err != nil {
		t.Fatal(err)
	}

	// 删除 B3 的版本化密钥文件，验证仅跳过 B3，不反杀主用和其他备用
	if err := os.Remove(filepath.Join(keysDir, b3ID+"-v1")); err != nil {
		t.Fatal(err)
	}

	cfg, err := store.ReadFastGUIConfig()
	if err != nil {
		t.Fatalf("corrupt backup key must NOT fail ReadFastGUIConfig: %v", err)
	}
	if cfg.Active.ID != primaryID || cfg.APIKey != "sk-primary" {
		t.Fatalf("primary config affected by backup key failure: %+v", cfg)
	}
	if len(cfg.Failover) != 2 {
		t.Fatalf("Failover len = %d, want 2 (B1 and B4): %+v", len(cfg.Failover), cfg.Failover)
	}
	if cfg.Failover[0].Endpoint.ID != b1ID || cfg.Failover[0].APIKey != "sk-backup-ok" {
		t.Fatalf("Failover[0] unexpected: %+v", cfg.Failover[0])
	}
	if cfg.Failover[1].Endpoint.ID != b4ID || cfg.Failover[1].APIKey != "" {
		t.Fatalf("Failover[1] unexpected: %+v", cfg.Failover[1])
	}

	// 编辑 B1 关闭 AllowFailover 应返回 changed=true 并持久化
	snap, changed, err := store.SaveFastGUIEndpoint(FastGUIEndpointInput{
		EndpointID:    b1ID,
		Name:          "Backup OK",
		BaseURL:       "https://b1.example.com/v1",
		Model:         "m2",
		AllowFailover: false,
	})
	if err != nil || !changed || snap.FastGUIEndpoints[1].AllowFailover {
		t.Fatalf("turning off AllowFailover failed: changed=%v err=%v ep=%+v", changed, err, snap.FastGUIEndpoints[1])
	}
}
