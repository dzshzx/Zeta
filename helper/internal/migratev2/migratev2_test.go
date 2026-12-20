package migratev2

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fileSHA256(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func seedFullV1HostDir(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{
		"commands.json": []byte(`{
  "/work/old-claude": {"commands": [{"name": "review"}], "seq": 10},
  "agy\u0000/work/agy-app": {"commands": [{"name": "swarm"}], "seq": 20},
  "codex\u0000/work/codex-app": {"commands": [{"name": "plan"}], "seq": 30}
}`),
		"context-windows.json": []byte(`{
  "claude-opus-5": 200000,
  "agy:gemini-4-neon": 1000000,
  "codex:gpt-5.4": 400000
}`),
		"settings.json": []byte(`{
  "default_harness": "claude",
  "auto_title": true,
  "custom_extra": "keep-me"
}`),
		"idle-minutes": []byte("25\n"),
		"session-accounts.jsonl": []byte(strings.Join([]string{
			`{"ts":1790000100,"session_id":"11111111-1111-4111-8111-111111111111","account":"claude-a"}`,
			`{"ts":1790000200,"tool":"","session_id":"22222222-2222-4222-8222-222222222222","account":"claude-b"}`,
			`{"ts":1790000300,"tool":"agy","session_id":"33333333-3333-4333-8333-333333333333","account":"agy-a"}`,
			`{"ts":1790000400,"tool":"codex","session_id":"44444444-4444-4444-8444-444444444444","account":"codex-a"}`,
		}, "\n") + "\n"),
		"rate-limits.jsonl": []byte(strings.Join([]string{
			`{"ts":1790000500,"window":"seven_day","used_percentage":31.5,"resets_at":1790600000}`,
			`{"ts":1790000600,"tool":"claude","limit_id":"seven_day","used_percentage":40,"resets_at":1790600000}`,
		}, "\n") + "\n"),
	}
	for name, data := range files {
		writeTestFile(t, filepath.Join(dir, name), data)
	}
	return files
}

func TestMigrateHostEndToEndV1ToV2(t *testing.T) {
	dir := t.TempDir()
	orig := seedFullV1HostDir(t, dir)

	if err := MigrateHost(dir); err != nil {
		t.Fatalf("MigrateHost: %v", err)
	}

	// 1. commands.json 升级为显式 harness 的 v2：活跃工具入 entries，旧 Claude 项入显式 archived_entries（archived:true，绝不静默改 "agy"）。
	var cmds CommandsV2
	rawCmds, err := os.ReadFile(filepath.Join(dir, "commands.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawCmds, &cmds); err != nil {
		t.Fatal(err)
	}
	if cmds.SchemaVersion != 2 || len(cmds.Entries) != 2 || len(cmds.ArchivedEntries) != 1 {
		t.Fatalf("commands v2 = %+v", cmds)
	}
	oldClaude, ok := cmds.ArchivedEntries["claude\x00/work/old-claude"]
	if !ok || oldClaude.Harness != "claude" || oldClaude.Cwd != "/work/old-claude" || oldClaude.Seq != 10 || !oldClaude.Archived {
		t.Fatalf("旧 Claude 命令项未显式归档到 archived_entries: %+v", cmds)
	}
	if _, leaked := cmds.Entries["claude\x00/work/old-claude"]; leaked {
		t.Fatalf("旧 Claude 命令项不应出现在活跃 entries 中: %+v", cmds.Entries)
	}
	if agyEntry, ok := cmds.Entries["agy\x00/work/agy-app"]; !ok || agyEntry.Harness != "agy" || agyEntry.Seq != 20 {
		t.Fatalf("AGY 命令项异常: %+v", cmds.Entries)
	}
	if codexEntry, ok := cmds.Entries["codex\x00/work/codex-app"]; !ok || codexEntry.Harness != "codex" || codexEntry.Seq != 30 {
		t.Fatalf("Codex 命令项异常: %+v", cmds.Entries)
	}

	// 2. context-windows.json 包装为 {schema_version: 2, windows: {...}}，裸键标 "claude:"。
	var wins ContextWindowsV2
	rawWins, err := os.ReadFile(filepath.Join(dir, "context-windows.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawWins, &wins); err != nil {
		t.Fatal(err)
	}
	if wins.SchemaVersion != 2 ||
		wins.Windows["claude:claude-opus-5"] != 200000 ||
		wins.Windows["agy:gemini-4-neon"] != 1000000 ||
		wins.Windows["codex:gpt-5.4"] != 400000 {
		t.Fatalf("context-windows v2 = %+v", wins)
	}

	// 3. settings.json 吸收 idle-minutes、清理 default_harness="claude"（不改 "agy"）、保留扩展字段；idle-minutes 已清理。
	rawSettings, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settingsObj map[string]any
	if err := json.Unmarshal(rawSettings, &settingsObj); err != nil {
		t.Fatal(err)
	}
	if settingsObj["schema_version"] != float64(2) {
		t.Fatalf("settings schema_version = %v", settingsObj["schema_version"])
	}
	if _, hasDefault := settingsObj["default_harness"]; hasDefault {
		t.Fatalf("旧 default_harness=claude 应被清理而非保留/改 agy: %+v", settingsObj)
	}
	if settingsObj["idle_minutes"] != float64(25) || settingsObj["auto_title"] != true || settingsObj["custom_extra"] != "keep-me" {
		t.Fatalf("settings 字段异常: %+v", settingsObj)
	}
	if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); !os.IsNotExist(err) {
		t.Fatalf("提交后应清理旧 idle-minutes，实际 err=%v", err)
	}

	// 4. session-accounts.jsonl 与 rate-limits.jsonl 空 tool 行回填为 "claude"，不丢历史行。
	checkJSONL := func(name string, wantLines int, wantTools []string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) != wantLines {
			t.Fatalf("%s 行数 = %d, want %d", name, len(lines), wantLines)
		}
		for i, line := range lines {
			var obj map[string]any
			if err := json.Unmarshal([]byte(line), &obj); err != nil {
				t.Fatalf("%s:%d invalid json: %v", name, i+1, err)
			}
			if obj["tool"] != wantTools[i] {
				t.Fatalf("%s:%d tool = %v, want %q", name, i+1, obj["tool"], wantTools[i])
			}
		}
	}
	checkJSONL("session-accounts.jsonl", 4, []string{"claude", "claude", "agy", "codex"})
	checkJSONL("rate-limits.jsonl", 2, []string{"claude", "claude"})

	// 5. 全部升级文件及 idle-minutes 均留存不可变 .pre-v2.bak，且无 .v2.staged 残留。
	for name, wantOrig := range orig {
		bak, err := os.ReadFile(filepath.Join(dir, name+BackupSuffix))
		if err != nil {
			t.Fatalf("缺少备份 %s: %v", name+BackupSuffix, err)
		}
		if !bytes.Equal(bak, wantOrig) {
			t.Fatalf("备份 %s 内容与原文件不一致", name+BackupSuffix)
		}
		if _, err := os.Stat(filepath.Join(dir, name+StagedSuffix)); !os.IsNotExist(err) {
			t.Fatalf("不应残留暂存文件 %s", name+StagedSuffix)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, DoneMarkerFile)); err != nil {
		t.Fatalf("缺少提交标记 %s: %v", DoneMarkerFile, err)
	}
}

func TestMigrateHostMultiDirOptions(t *testing.T) {
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	cfgDir := filepath.Join(root, "config")
	cacheDir := filepath.Join(root, "cache")
	dataDir := filepath.Join(root, "data")
	claudeDir := filepath.Join(root, ".claude")
	writeTestFile(t, filepath.Join(claudeDir, "settings.json"), []byte(`{"untouched":true}`))
	claudeBefore := fileSHA256(t, filepath.Join(claudeDir, "settings.json"))

	writeTestFile(t, filepath.Join(cacheDir, "commands.json"), []byte(`{"/repo":{"commands":[],"seq":1}}`))
	writeTestFile(t, filepath.Join(cfgDir, "context-windows.json"), []byte(`{"claude-opus-5":200000}`))
	writeTestFile(t, filepath.Join(cfgDir, "idle-minutes"), []byte("15\n"))
	writeTestFile(t, filepath.Join(dataDir, "session-accounts.jsonl"), []byte(`{"ts":1,"session_id":"11111111-1111-4111-8111-111111111111","account":"claude-a"}`+"\n"))

	opts := Options{ConfigDir: cfgDir, CacheDir: cacheDir, DataDir: dataDir}
	if err := MigrateHost(stateDir, opts); err != nil {
		t.Fatalf("MigrateHost(multi-dir): %v", err)
	}
	if got := fileSHA256(t, filepath.Join(claudeDir, "settings.json")); got != claudeBefore {
		t.Fatalf("绝不应触碰 ~/.claude 原文件")
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "idle-minutes")); !os.IsNotExist(err) {
		t.Fatalf("idle-minutes 应在提交后清理")
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "settings.json")); err != nil {
		t.Fatalf("应生成 settings.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stateDir, DoneMarkerFile)); err != nil {
		t.Fatalf("应在 stateDir 写完成标记: %v", err)
	}
}

func TestMigrateHostCrashInjectionFourPointsByteIdenticalRecovery(t *testing.T) {
	// 先跑一份干净基准，记录全部目标文件、备份与提交标记的精确字节。
	refDir := t.TempDir()
	seedFullV1HostDir(t, refDir)
	if err := MigrateHost(refDir); err != nil {
		t.Fatalf("reference MigrateHost: %v", err)
	}
	checkFiles := []string{
		"commands.json",
		"context-windows.json",
		"settings.json",
		"session-accounts.jsonl",
		"rate-limits.jsonl",
		"commands.json" + BackupSuffix,
		"context-windows.json" + BackupSuffix,
		"settings.json" + BackupSuffix,
		"idle-minutes" + BackupSuffix,
		"session-accounts.jsonl" + BackupSuffix,
		"rate-limits.jsonl" + BackupSuffix,
		DoneMarkerFile,
	}
	refBytes := map[string][]byte{}
	for _, f := range checkFiles {
		b, err := os.ReadFile(filepath.Join(refDir, f))
		if err != nil {
			t.Fatalf("read ref %s: %v", f, err)
		}
		refBytes[f] = b
	}

	stages := []struct {
		name  string
		stage crashStage
		check func(t *testing.T, dir string, orig map[string][]byte)
	}{
		{
			name:  "1_after_backup",
			stage: crashAfterBackup,
			check: func(t *testing.T, dir string, orig map[string][]byte) {
				if got, _ := os.ReadFile(filepath.Join(dir, "commands.json")); !bytes.Equal(got, orig["commands.json"]) {
					t.Error("备份后崩溃不应改动原 commands.json")
				}
				if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); err != nil {
					t.Error("备份后崩溃不应提前删除 idle-minutes")
				}
			},
		},
		{
			name:  "2_after_stage",
			stage: crashAfterStage,
			check: func(t *testing.T, dir string, orig map[string][]byte) {
				if _, err := os.Stat(filepath.Join(dir, "commands.json"+StagedSuffix)); err != nil {
					t.Error("暂存后崩溃应存在 .v2.staged")
				}
				if got, _ := os.ReadFile(filepath.Join(dir, "context-windows.json")); !bytes.Equal(got, orig["context-windows.json"]) {
					t.Error("暂存后崩溃不应改动原 context-windows.json")
				}
				if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); err != nil {
					t.Error("暂存后崩溃不应提前删除 idle-minutes")
				}
			},
		},
		{
			name:  "3_after_target_rename",
			stage: crashAfterTargetRename,
			check: func(t *testing.T, dir string, _ map[string][]byte) {
				if got, _ := os.ReadFile(filepath.Join(dir, "commands.json")); !bytes.Equal(got, refBytes["commands.json"]) {
					t.Error("目标替换后崩溃时 commands.json 应已是 v2")
				}
				if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); err != nil {
					t.Error("目标替换后尚未进入提交后清理时 idle-minutes 仍存在")
				}
				if _, err := os.Stat(filepath.Join(dir, DoneMarkerFile)); !os.IsNotExist(err) {
					t.Error("目标替换后崩溃时不应已写提交日志")
				}
			},
		},
		{
			name:  "4_before_commit_log",
			stage: crashBeforeCommitLog,
			check: func(t *testing.T, dir string, _ map[string][]byte) {
				if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); !os.IsNotExist(err) {
					t.Error("提交日志前崩溃时 idle-minutes 应已清理")
				}
				if _, err := os.Stat(filepath.Join(dir, DoneMarkerFile)); !os.IsNotExist(err) {
					t.Error("提交日志前崩溃时不应存在 .migrate-v2.done")
				}
			},
		},
	}

	for _, tc := range stages {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			orig := seedFullV1HostDir(t, dir)

			injected := errors.New("injected crash: " + tc.name)
			prev := testCrashHook
			testCrashHook = func(s crashStage) error {
				if s == tc.stage {
					return injected
				}
				return nil
			}
			t.Cleanup(func() { testCrashHook = prev })

			if err := MigrateHost(dir); !errors.Is(err, injected) {
				t.Fatalf("MigrateHost err = %v, want %v", err, injected)
			}
			tc.check(t, dir, orig)

			// 清除崩溃钩子并重启迁移：恢复结果必须与干净基准字节完全等价。
			testCrashHook = nil
			if err := MigrateHost(dir); err != nil {
				t.Fatalf("recovery MigrateHost: %v", err)
			}
			for _, f := range checkFiles {
				got, err := os.ReadFile(filepath.Join(dir, f))
				if err != nil {
					t.Fatalf("recovery read %s: %v", f, err)
				}
				if !bytes.Equal(got, refBytes[f]) {
					t.Fatalf("崩溃点 %s 恢复后 %s 与干净基准字节不等:\ngot:\n%s\nwant:\n%s", tc.name, f, got, refBytes[f])
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); !os.IsNotExist(err) {
				t.Fatalf("恢复后不应残留 idle-minutes")
			}
		})
	}
}

func TestMigrateHostCrashAfterTargetRenamePreservesWindowWrites(t *testing.T) {
	dir := t.TempDir()
	orig := seedFullV1HostDir(t, dir)

	injected := errors.New("crash after rename")
	prev := testCrashHook
	testCrashHook = func(s crashStage) error {
		if s == crashAfterTargetRename {
			return injected
		}
		return nil
	}
	t.Cleanup(func() { testCrashHook = prev })

	if err := MigrateHost(dir); !errors.Is(err, injected) {
		t.Fatalf("first MigrateHost err = %v, want %v", err, injected)
	}
	testCrashHook = nil

	// 模拟崩溃窗口期新写入（目标已升为 v2，但尚未清理 idle-minutes 与写提交日志）：
	newCmds := []byte("{\n  \"schema_version\": 2,\n  \"entries\": {\n    \"agy\\u0000/work/window-new\": {\"harness\": \"agy\", \"cwd\": \"/work/window-new\", \"commands\": [], \"seq\": 99}\n  }\n}\n")
	newWins := []byte("{\n  \"schema_version\": 2,\n  \"windows\": {\n    \"agy:gemini-4-carbon\": 2000000\n  }\n}\n")
	newSettings := []byte("{\n  \"schema_version\": 2,\n  \"default_harness\": \"codex\",\n  \"idle_minutes\": 42\n}\n")
	windowAcctLine := `{"ts":1790009999,"tool":"agy","session_id":"55555555-5555-4555-8555-555555555555","account":"agy-new"}` + "\n"

	writeTestFile(t, filepath.Join(dir, "commands.json"), newCmds)
	writeTestFile(t, filepath.Join(dir, "context-windows.json"), newWins)
	writeTestFile(t, filepath.Join(dir, "settings.json"), newSettings)
	f, err := os.OpenFile(filepath.Join(dir, "session-accounts.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(windowAcctLine); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	expectedSessAccts, err := os.ReadFile(filepath.Join(dir, "session-accounts.jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	// 重启迁移：绝不能回滚或覆盖窗口期新写入。
	if err := MigrateHost(dir); err != nil {
		t.Fatalf("restart MigrateHost: %v", err)
	}

	for name, want := range map[string][]byte{
		"commands.json":          newCmds,
		"context-windows.json":   newWins,
		"settings.json":          newSettings,
		"session-accounts.jsonl": expectedSessAccts,
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("重启后覆盖/回滚了窗口期新写入 %s:\ngot:\n%s\nwant:\n%s", name, got, want)
		}
	}
	// 原 .pre-v2.bak 仍不可变保留首轮 v1 字节，遗留 idle-minutes 已清理。
	if bak, err := os.ReadFile(filepath.Join(dir, "settings.json"+BackupSuffix)); err != nil || !bytes.Equal(bak, orig["settings.json"]) {
		t.Fatalf("不可变备份被破坏: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "idle-minutes")); !os.IsNotExist(err) {
		t.Fatalf("恢复提交后应清理遗留 idle-minutes")
	}
}

func TestMigrateHostIdempotentZeroWritesInodeAndMtimeUnchanged(t *testing.T) {
	dir := t.TempDir()
	seedFullV1HostDir(t, dir)

	if err := MigrateHost(dir); err != nil {
		t.Fatalf("run 1: %v", err)
	}

	tracked := []string{
		"commands.json",
		"context-windows.json",
		"settings.json",
		"session-accounts.jsonl",
		"rate-limits.jsonl",
		"commands.json" + BackupSuffix,
		"context-windows.json" + BackupSuffix,
		"settings.json" + BackupSuffix,
		"idle-minutes" + BackupSuffix,
		"session-accounts.jsonl" + BackupSuffix,
		"rate-limits.jsonl" + BackupSuffix,
		DoneMarkerFile,
	}

	type snap struct {
		id   fileIdentity
		data []byte
	}
	capture := func() map[string]snap {
		out := make(map[string]snap, len(tracked))
		for _, name := range tracked {
			p := filepath.Join(dir, name)
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			out[name] = snap{id: statIdentity(t, p), data: data}
		}
		return out
	}

	first := capture()
	for run := 2; run <= 3; run++ {
		time.Sleep(15 * time.Millisecond)
		if err := MigrateHost(dir); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		cur := capture()
		for _, name := range tracked {
			a, b := first[name], cur[name]
			if !bytes.Equal(a.data, b.data) {
				t.Fatalf("第 %d 次运行改动了 %s 的字节内容", run, name)
			}
			if a.id != b.id {
				t.Fatalf("第 %d 次运行改动了 %s 的 inode/mtime/size: before=%+v after=%+v", run, name, a.id, b.id)
			}
		}
	}
}

func TestMigrateHostFailClosedDestructiveInputsPreserveSHA256(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, dir string)
	}{
		{
			name: "corrupt_commands_json",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{corrupt`))
			},
		},
		{
			name: "truncated_context_windows_json",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "context-windows.json"), []byte(`{"claude-opus-5": 200`))
			},
		},
		{
			name: "null_settings_json",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "settings.json"), []byte("null\n"))
			},
		},
		{
			name: "array_commands_json",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`[1, 2, 3]`))
			},
		},
		{
			name: "non_int_context_window",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "context-windows.json"), []byte(`{"claude-opus-5": "big"}`))
			},
		},
		{
			name: "corrupt_session_accounts_jsonl",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "session-accounts.jsonl"),
					[]byte("{\"ts\":1,\"session_id\":\"11111111-1111-4111-8111-111111111111\",\"account\":\"claude-a\"}\n{\"ts\":2,truncated"))
			},
		},
		{
			name: "null_line_rate_limits_jsonl",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "rate-limits.jsonl"), []byte("null\n"))
			},
		},
		{
			name: "invalid_idle_minutes",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "idle-minutes"), []byte("not-a-number\n"))
			},
		},
		{
			name: "trailing_garbage_after_json",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "context-windows.json"), []byte(`{"claude-opus-5": 200000} garbage`))
			},
		},
		{
			name: "trailing_extra_brace",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "settings.json"), []byte(`{"auto_title": true}}`))
			},
		},
		{
			name: "trailing_truncated_second_object",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{"/repo":{"commands":[],"seq":1}}{"b":`))
			},
		},
		{
			name: "higher_version_v99_commands",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{"schema_version":99,"entries":{}}`))
			},
		},
		{
			name: "higher_version_v99_context_windows",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "context-windows.json"), []byte(`{"schema_version":99,"windows":{}}`))
			},
		},
		{
			name: "higher_version_v99_settings",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "settings.json"), []byte(`{"schema_version":99}`))
			},
		},
		{
			name: "higher_version_v99_done_marker",
			mutate: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, DoneMarkerFile), []byte(`{"schema_version":99,"files":[]}`))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			seedFullV1HostDir(t, dir)
			tc.mutate(t, dir)

			before := map[string]string{}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				before[e.Name()] = fileSHA256(t, filepath.Join(dir, e.Name()))
			}

			if err := MigrateHost(dir); err == nil {
				t.Fatalf("用例 %s 应 fail-closed 返回错误，实际 nil", tc.name)
			}

			for name, wantSum := range before {
				gotSum := fileSHA256(t, filepath.Join(dir, name))
				if gotSum != wantSum {
					t.Fatalf("fail-closed 失败后原文件 %s SHA-256 发生变化: got %s, want %s", name, gotSum, wantSum)
				}
			}
		})
	}

	t.Run("read_only_dir_0500", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("chmod 0500 read-only dir check requires non-root Unix")
		}
		dir := t.TempDir()
		seedFullV1HostDir(t, dir)
		before := map[string]string{}
		for _, name := range []string{"commands.json", "context-windows.json", "settings.json", "idle-minutes", "session-accounts.jsonl", "rate-limits.jsonl"} {
			before[name] = fileSHA256(t, filepath.Join(dir, name))
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		if err := MigrateHost(dir); err == nil {
			t.Fatal("只读目录 (0500) 应 fail-closed 报错")
		}
		for name, wantSum := range before {
			if gotSum := fileSHA256(t, filepath.Join(dir, name)); gotSum != wantSum {
				t.Fatalf("只读目录失败后 %s SHA-256 变化", name)
			}
		}
	})

	t.Run("read_only_config_subdir_0500", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("chmod 0500 read-only dir check requires non-root Unix")
		}
		root := t.TempDir()
		stateDir := filepath.Join(root, "state")
		cfgDir := filepath.Join(root, "config")
		writeTestFile(t, filepath.Join(cfgDir, "context-windows.json"), []byte(`{"claude-opus-5":200000}`))
		before := fileSHA256(t, filepath.Join(cfgDir, "context-windows.json"))
		if err := os.Chmod(cfgDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(cfgDir, 0o700) })

		if err := MigrateHost(stateDir, Options{ConfigDir: cfgDir}); err == nil {
			t.Fatal("只读 ConfigDir (0500) 应 fail-closed 报错")
		}
		if got := fileSHA256(t, filepath.Join(cfgDir, "context-windows.json")); got != before {
			t.Fatal("只读 ConfigDir 失败后 context-windows.json SHA-256 变化")
		}
	})
}

func TestMigrateHostDeterministicExplicitKeyPrecedence(t *testing.T) {
	// 同时存在同名裸键与显式键时，显式键必须确定性优先，不受 Go map 随机遍历顺序影响。
	var refCmds, refWins []byte
	for i := range 20 {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{
  "/work": {"commands": [{"name": "bare"}], "seq": 1},
  "claude\u0000/work": {"commands": [{"name": "explicit"}], "seq": 2}
}`))
		writeTestFile(t, filepath.Join(dir, "context-windows.json"), []byte(`{
  "claude-opus-5": 100000,
  "claude:claude-opus-5": 200000
}`))
		if err := MigrateHost(dir); err != nil {
			t.Fatalf("iter %d: %v", i, err)
		}
		gotCmds, err := os.ReadFile(filepath.Join(dir, "commands.json"))
		if err != nil {
			t.Fatal(err)
		}
		gotWins, err := os.ReadFile(filepath.Join(dir, "context-windows.json"))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			var c CommandsV2
			if err := json.Unmarshal(gotCmds, &c); err != nil {
				t.Fatal(err)
			}
			if len(c.Entries) != 0 {
				t.Fatalf("旧 Claude 命令不应进入活跃 entries，got %+v", c.Entries)
			}
			if e := c.ArchivedEntries["claude\x00/work"]; e.Seq != 2 || !e.Archived {
				t.Fatalf("显式归档键应优先且标 archived=true，got %+v", e)
			}
			var w ContextWindowsV2
			if err := json.Unmarshal(gotWins, &w); err != nil {
				t.Fatal(err)
			}
			if w.Windows["claude:claude-opus-5"] != 200000 {
				t.Fatalf("显式模型键应优先，got %+v", w.Windows)
			}
			refCmds, refWins = gotCmds, gotWins
			continue
		}
		if !bytes.Equal(gotCmds, refCmds) {
			t.Fatalf("iter %d commands.json 出现非确定性输出", i)
		}
		if !bytes.Equal(gotWins, refWins) {
			t.Fatalf("iter %d context-windows.json 出现非确定性输出", i)
		}
	}
}

func TestMigrateHostConcurrentCallsSerialized(t *testing.T) {
	dir := t.TempDir()
	seedFullV1HostDir(t, dir)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- MigrateHost(dir)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("并发 MigrateHost 出错: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, DoneMarkerFile)); err != nil {
		t.Fatalf("缺少完成标记: %v", err)
	}
}

func TestSessionIDVectorsMatchUnifiedPattern(t *testing.T) {
	set, err := SessionIDVectors()
	if err != nil {
		t.Fatalf("SessionIDVectors: %v", err)
	}
	const wantPattern = `^[A-Za-z0-9][A-Za-z0-9_-]{7,127}$`
	if set.Pattern != wantPattern {
		t.Fatalf("vector pattern = %q, want %q", set.Pattern, wantPattern)
	}
	re, err := regexp.Compile(set.Pattern)
	if err != nil {
		t.Fatalf("compile pattern: %v", err)
	}
	if len(set.Cases) < 20 {
		t.Fatalf("expected comprehensive vector set, got %d", len(set.Cases))
	}
	for _, tc := range set.Cases {
		if got := re.MatchString(tc.ID); got != tc.Valid {
			t.Errorf("regexp(%q) [%s] = %v, want %v", tc.ID, tc.Note, got, tc.Valid)
		}
	}
}

func TestStrictInt64AndContextWindowsValidation(t *testing.T) {
	cases := []struct {
		name    string
		in      any
		want    int64
		wantErr bool
	}{
		{name: "frac_large_reject", in: json.Number("1000000000000000000.4"), wantErr: true},
		{name: "frac_tiny_reject", in: json.Number("2.00000000000000001"), wantErr: true},
		{name: "exact_2p53_plus_1", in: json.Number("9007199254740993.0"), want: 9007199254740993},
		{name: "exact_max_int64", in: json.Number("9223372036854775807.0"), want: math.MaxInt64},
		{name: "overflow_max_int64_plus_1", in: json.Number("9223372036854775808.0"), wantErr: true},
		{name: "exact_min_int64", in: json.Number("-9223372036854775808.0"), want: math.MinInt64},
		{name: "underflow_min_int64_minus_1", in: json.Number("-9223372036854775809.0"), wantErr: true},
		{name: "sci_1e18", in: json.Number("1e18"), want: 1000000000000000000},
		{name: "sci_1_5e1", in: json.Number("1.5e1"), want: 15},
		{name: "sci_huge_exp_reject", in: json.Number("1e99999999"), wantErr: true},
		{name: "sci_huge_neg_exp_reject", in: json.Number("1e-99999999"), wantErr: true},
		{name: "sci_1e20_overflow", in: json.Number("1e20"), wantErr: true},
		{name: "sci_1e30_overflow", in: json.Number("1e30"), wantErr: true},
		{name: "sci_neg_1e20_overflow", in: json.Number("-1e20"), wantErr: true},
		{name: "overlong_digits_reject", in: json.Number("1." + strings.Repeat("0", 63)), wantErr: true},
		{name: "rational_slash_reject", in: json.Number("4/2"), wantErr: true},
		{name: "hex_reject", in: json.Number("0x10"), wantErr: true},
		{name: "underscore_reject", in: json.Number("1_000"), wantErr: true},
		{name: "float_1e20_overflow", in: float64(1e20), wantErr: true},
		{name: "float_1e30_overflow", in: float64(1e30), wantErr: true},
		{name: "float_neg_1e20_overflow", in: float64(-1e20), wantErr: true},
		{name: "float_nan_reject", in: math.NaN(), wantErr: true},
		{name: "float_inf_reject", in: math.Inf(1), wantErr: true},
		{name: "float_frac_reject", in: float64(1.5), wantErr: true},
		{name: "float_ok", in: float64(42), want: 42},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := strictInt64(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("strictInt64(%v) = %d, 期望报错", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("strictInt64(%v) 意外报错: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("strictInt64(%v) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
	if _, _, err := parseSchemaVersionField(map[string]any{"schema_version": json.Number("3000000000")}, "test"); err == nil {
		t.Fatal("超出 int32 的 schema_version 应报错")
	}
	if _, _, err := parseSchemaVersionField(map[string]any{"schema_version": json.Number("-3000000000")}, "test"); err == nil {
		t.Fatal("低于 math.MinInt32 的 schema_version 应报错")
	}

	dir := t.TempDir()
	winPath := filepath.Join(dir, "context-windows.json")
	writeTestFile(t, winPath, []byte(`{"schema_version":2,"windows":{"agy:gemini-4-neon":-1}}`))
	if _, err := planContextWindows(winPath); err == nil {
		t.Fatal("v2 context-windows.json 含负窗口值应 fail-closed 报错")
	}
}

func TestCheckDoneFastRejectsV99AndDetectsResidualState(t *testing.T) {
	dir := t.TempDir()
	seedFullV1HostDir(t, dir)
	if err := MigrateHost(dir); err != nil {
		t.Fatalf("MigrateHost: %v", err)
	}
	donePath := filepath.Join(dir, DoneMarkerFile)
	dirs, err := resolveDirs(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := checkDoneFast(donePath, dirs); err != nil || !done {
		t.Fatalf("稳态快检应返回 (true, nil)，实际 (%v, %v)", done, err)
	}

	// 残留 .v2.staged 时快检必须回退冷路径。
	staged := filepath.Join(dir, "commands.json"+StagedSuffix)
	writeTestFile(t, staged, []byte("{}"))
	if done, err := checkDoneFast(donePath, dirs); err != nil || done {
		t.Fatalf("残留 staged 时应回退冷路径，实际 (%v, %v)", done, err)
	}
	_ = os.Remove(staged)

	// 遗留 idle-minutes 时快检必须回退冷路径。
	idle := filepath.Join(dir, "idle-minutes")
	writeTestFile(t, idle, []byte("10\n"))
	if done, err := checkDoneFast(donePath, dirs); err != nil || done {
		t.Fatalf("遗留 idle-minutes 时应回退冷路径，实际 (%v, %v)", done, err)
	}
	_ = os.Remove(idle)

	// 目标 JSON 头部出现 schema_version=99 时快检必须 fail-closed 报错。
	origCmds, err := os.ReadFile(filepath.Join(dir, "commands.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{"schema_version":99,"entries":{}}`))
	if done, err := checkDoneFast(donePath, dirs); err == nil || done {
		t.Fatalf("目标 v99 时快检应 fail-closed 报错，实际 (%v, %v)", done, err)
	}
	writeTestFile(t, filepath.Join(dir, "commands.json"), origCmds)

	// 存在 .migrate-v2.done 但内容损坏/v99 时必须 fail-closed 报错。
	writeTestFile(t, donePath, []byte(`{"schema_version":99,"files":[]}`))
	if done, err := checkDoneFast(donePath, dirs); err == nil || done {
		t.Fatalf("done v99 时快检应 fail-closed 报错，实际 (%v, %v)", done, err)
	}
}

func TestScanHeaderSchemaVersionIgnoresNestedValues(t *testing.T) {
	// 前 512 字节内嵌套对象与字符串均含 "schema_version": 99，但顶层为 2 时不得误触发 fail-closed。
	headObj := []byte(`{"entries":{"a":{"nested":{"schema_version":99},"note":"{\"schema_version\": 99}"}},"schema_version":2}`)
	if ver, found, valid := scanHeaderSchemaVersionWithEOF(headObj, false); !found || !valid || ver != 2 {
		t.Fatalf("嵌套对象/字符串干扰时应解析出顶层 schema_version=2，实际 (%d, %v, %v)", ver, found, valid)
	}

	// 验证经 checkJSONHeaderFast 不会误报 fail-closed。
	dir := t.TempDir()
	path := filepath.Join(dir, "commands.json")
	writeTestFile(t, path, headObj)
	if ok, err := checkJSONHeaderFast(path, true); err != nil || !ok {
		t.Fatalf("嵌套 schema_version=99 但顶层=2 不应 fail-closed，实际 (%v, %v)", ok, err)
	}

	// 嵌套数组同样应跳过，顶层 schema_version=2 正常识别。
	nestedArr := []byte(`{"entries":[{"schema_version":99},[1,{"schema_version":88}]],"schema_version":2}`)
	if ver, found, valid := scanHeaderSchemaVersionWithEOF(nestedArr, false); !found || !valid || ver != 2 {
		t.Fatalf("嵌套数组干扰时应解析出顶层 schema_version=2，实际 (%d, %v, %v)", ver, found, valid)
	}

	// 超深嵌套（>32 层）应返回 valid=false 回退冷路径。
	deepNest := []byte(`{"entries":` + strings.Repeat("[", 40) + `1` + strings.Repeat("]", 40) + `,"schema_version":2}`)
	if _, _, valid := scanHeaderSchemaVersionWithEOF(deepNest, false); valid {
		t.Fatal("超深嵌套应返回 valid=false 回退冷路径")
	}

	// 嵌套结构在前 512 字节内被截断时应回退冷路径（valid=false），绝不误报 fail-closed。
	truncated := []byte(`{"entries":{"a":{"schema_version":99,"pad":"` + string(make([]byte, 480)))
	for i := len(truncated) - 480; i < len(truncated); i++ {
		truncated[i] = 'x'
	}
	if _, _, valid := scanHeaderSchemaVersionWithEOF(truncated[:headerFastReadBytes], true); valid {
		t.Fatal("截断的嵌套对象应返回 valid=false 以回退冷路径")
	}

	// 顶层数字紧贴缓冲末尾时应回退冷路径，防止 999 被截断误读为 99。
	boundary := []byte(`{"schema_version":99`)
	if _, _, valid := scanHeaderSchemaVersionWithEOF(boundary, false); valid {
		t.Fatal("紧贴缓冲末尾的数字应返回 valid=false 以回退冷路径")
	}

	// 顶层重复 schema_version 在缓冲内应返回 valid=false 回退冷路径。
	dup := []byte(`{"schema_version":2,"schema_version":99}`)
	if _, _, valid := scanHeaderSchemaVersionWithEOF(dup, false); valid {
		t.Fatal("重复顶层 schema_version 应返回 valid=false 回退冷路径")
	}
}

func TestMigrateHostReviewFixesHeaderFallbackDupKeyAndS5(t *testing.T) {
	t.Run("under_512B_missing_schema_version_falls_back", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, DoneMarkerFile), []byte(`{"schema_version":2,"files":["commands.json","context-windows.json","settings.json"]}`))
		writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{"/work":{"commands":[],"seq":1}}`))
		writeTestFile(t, filepath.Join(dir, "context-windows.json"), []byte(`{"schema_version":2,"windows":{}}`))
		writeTestFile(t, filepath.Join(dir, "settings.json"), []byte(`{"auto_title":true}`))

		dirs, err := resolveDirs(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if done, err := checkDoneFast(filepath.Join(dir, DoneMarkerFile), dirs); err != nil || done {
			t.Fatalf("<512B 无 schema_version 的 commands.json 应回退冷路径，实际 (%v, %v)", done, err)
		}
		// settings.json requireSchemaVersion=false 时单独检查仍可返回 true
		if ok, err := checkJSONHeaderFast(filepath.Join(dir, "settings.json"), false); err != nil || !ok {
			t.Fatalf("settings.json 缺 schema_version 快检应通过，实际 (%v, %v)", ok, err)
		}
	})

	t.Run("duplicate_top_level_schema_version_fail_closed", func(t *testing.T) {
		dir := t.TempDir()
		cmdsPath := filepath.Join(dir, "commands.json")
		writeTestFile(t, cmdsPath, []byte(`{"schema_version":2,"schema_version":99,"entries":{}}`))
		writeTestFile(t, filepath.Join(dir, DoneMarkerFile), []byte(`{"schema_version":2,"files":["commands.json"]}`))
		before := fileSHA256(t, cmdsPath)
		if err := MigrateHost(dir); err == nil {
			t.Fatal("重复顶层 schema_version 应 fail-closed 报错")
		}
		if got := fileSHA256(t, cmdsPath); got != before {
			t.Fatal("fail-closed 后原文件 SHA-256 不应变化")
		}
	})

	t.Run("schema_version_after_512B_valid_v2_and_invalid_v99", func(t *testing.T) {
		pad := strings.Repeat("x", 600)
		// 合法 v2，schema_version 位于 512B 之后
		dirOK := t.TempDir()
		cmdsOK := filepath.Join(dirOK, "commands.json")
		writeTestFile(t, cmdsOK, []byte(`{"entries":{"agy\u0000/work":{"harness":"agy","cwd":"/work","commands":[{"name":"`+pad+`"}],"seq":1}},"schema_version":2}`))
		writeTestFile(t, filepath.Join(dirOK, DoneMarkerFile), []byte(`{"schema_version":2,"files":["commands.json"]}`))
		if err := MigrateHost(dirOK); err != nil {
			t.Fatalf("schema_version=2 位于 512B 之后应迁移/核验成功，实际: %v", err)
		}

		// 非法 v99，schema_version 位于 512B 之后，必须报错且原文件 SHA-256 不变
		dirBad := t.TempDir()
		cmdsBad := filepath.Join(dirBad, "commands.json")
		writeTestFile(t, cmdsBad, []byte(`{"entries":{"agy\u0000/work":{"harness":"agy","cwd":"/work","commands":[{"name":"`+pad+`"}],"seq":1}},"schema_version":99}`))
		writeTestFile(t, filepath.Join(dirBad, DoneMarkerFile), []byte(`{"schema_version":2,"files":["commands.json"]}`))
		before := fileSHA256(t, cmdsBad)
		if err := MigrateHost(dirBad); err == nil {
			t.Fatal("schema_version=99 位于 512B 之后必须 fail-closed 报错")
		}
		if got := fileSHA256(t, cmdsBad); got != before {
			t.Fatal("v99 fail-closed 后原文件 SHA-256 不应变化")
		}
	})

	t.Run("validate_commands_bucket_prefix_and_mismatch", func(t *testing.T) {
		dir := t.TempDir()
		for _, tc := range []struct {
			name string
			body string
		}{
			{"missing_sep", `{"schema_version":2,"entries":{"/work/bare":{"harness":"agy","cwd":"/work/bare","commands":[],"seq":1}}}`},
			{"mismatch", `{"schema_version":2,"entries":{"agy\u0000/work/a":{"harness":"codex","cwd":"/work/a","commands":[],"seq":1}}}`},
			{"empty_prefix", `{"schema_version":2,"entries":{"\u0000/work/a":{"harness":"agy","cwd":"/work/a","commands":[],"seq":1}}}`},
		} {
			p := filepath.Join(dir, tc.name+".json")
			writeTestFile(t, p, []byte(tc.body))
			if _, err := planCommands(p); err == nil {
				t.Errorf("%s 应被 validateCommandsBucket 拒绝", tc.name)
			}
		}
	})

	t.Run("newly_created_v2_commands_json_passes_checkDoneFast", func(t *testing.T) {
		dir := t.TempDir()
		// 迁移时未包含 commands.json，因此 .migrate-v2.done 中无 commands.json。
		writeTestFile(t, filepath.Join(dir, "settings.json"), []byte(`{"auto_title":true}`))
		if err := MigrateHost(dir); err != nil {
			t.Fatal(err)
		}
		// 迁移后新建合法 v2 commands.json（无 .v2.staged），稳态快检应放行。
		writeTestFile(t, filepath.Join(dir, "commands.json"), []byte(`{"schema_version":2,"entries":{"agy\u0000/work":{"harness":"agy","cwd":"/work","commands":[],"seq":1}}}`))
		dirs, err := resolveDirs(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if done, err := checkDoneFast(filepath.Join(dir, DoneMarkerFile), dirs); err != nil || !done {
			t.Fatalf("迁移后新建合法 v2 commands.json 应走通 checkDoneFast，实际 (%v, %v)", done, err)
		}
	})

	t.Run("checkDoneFast_rejects_symlinks", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privilege on windows")
		}
		dir := t.TempDir()
		realDone := filepath.Join(dir, "real.done")
		writeTestFile(t, realDone, []byte(`{"schema_version":2,"files":[]}`))
		doneLink := filepath.Join(dir, DoneMarkerFile)
		if err := os.Symlink(realDone, doneLink); err != nil {
			t.Fatal(err)
		}
		dirs, err := resolveDirs(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if done, err := checkDoneFast(doneLink, dirs); err == nil || done {
			t.Fatalf("符号链接 donePath 应被拒绝，实际 (%v, %v)", done, err)
		}
	})

	t.Run("cold_path_rejects_symlinks", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privilege on windows")
		}
		dir := t.TempDir()
		realFile := filepath.Join(dir, "real.json")
		writeTestFile(t, realFile, []byte(`{"auto_title":true}`))

		// readExistingFile 拒绝符号链接。
		linkFile := filepath.Join(dir, "link.json")
		if err := os.Symlink(realFile, linkFile); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := readExistingFile(linkFile); err == nil {
			t.Fatal("readExistingFile 应拒绝符号链接")
		}

		// writeImmutableBackup 拒绝符号链接，绝不覆盖目标。
		backupLink := filepath.Join(dir, "backup.pre-v2.bak")
		if err := os.Symlink(realFile, backupLink); err != nil {
			t.Fatal(err)
		}
		if err := writeImmutableBackup(backupLink, []byte("overwrite"), 0o600); err == nil {
			t.Fatal("writeImmutableBackup 应拒绝符号链接")
		}

		// buildPlan 拒绝符号链接 staged 文件。
		stagedDir := t.TempDir()
		stagedTarget := filepath.Join(stagedDir, "target.staged")
		writeTestFile(t, stagedTarget, []byte(`{}`))
		stagedLink := filepath.Join(stagedDir, "settings.json"+StagedSuffix)
		if err := os.Symlink(stagedTarget, stagedLink); err != nil {
			t.Fatal(err)
		}
		dirs, err := resolveDirs(stagedDir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := buildPlan(dirs); err == nil {
			t.Fatal("buildPlan 应拒绝符号链接 staged 文件")
		}
	})
}
