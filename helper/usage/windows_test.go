package usage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWindowsV2ExplicitHarnessAndNoFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "context-windows.json")

	// 不存在时返回空缓存且无错。
	w, err := LoadWindows(path)
	if err != nil {
		t.Fatalf("LoadWindows missing file: %v", err)
	}

	// 空 harness 或旧 claude harness 一律拒绝，无隐式回退。
	for _, bad := range []string{"", "claude", "unknown"} {
		if err := w.LearnFor(bad, "gemini-4-neon", 512_000); err == nil {
			t.Errorf("LearnFor(%q) should fail", bad)
		}
		if _, ok := w.WindowFor(bad, "gemini-4-neon"); ok {
			t.Errorf("WindowFor(%q) should return false", bad)
		}
	}

	// 写入 agy 与 codex 显式键，落盘为 schema_version=2 包装格式。
	if err := w.LearnFor("agy", "gemini-4-neon", 1_000_000); err != nil {
		t.Fatalf("LearnFor agy: %v", err)
	}
	if err := w.LearnFor("codex", "gpt-5-codex", 256_000); err != nil {
		t.Fatalf("LearnFor codex: %v", err)
	}

	if v, ok := w.WindowFor("agy", "gemini-4-neon"); !ok || v != 1_000_000 {
		t.Fatalf("agy window = (%d, %v), want (1000000, true)", v, ok)
	}
	// 变体模型回落到同引擎基础模型窗口。
	if v, ok := w.WindowFor("agy", "gemini-4-neon-xhigh"); !ok || v != 1_000_000 {
		t.Fatalf("agy variant window = (%d, %v), want (1000000, true)", v, ok)
	}
	// 跨引擎不串台。
	if _, ok := w.WindowFor("codex", "gemini-4-neon"); ok {
		t.Fatal("agy window leaked to codex")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wf windowsFile
	if err := json.Unmarshal(data, &wf); err != nil {
		t.Fatalf("unmarshal v2 file: %v", err)
	}
	want := map[string]int64{
		"agy:gemini-4-neon": 1_000_000,
		"codex:gpt-5-codex": 256_000,
	}
	if wf.SchemaVersion != WindowsSchemaVersion || !reflect.DeepEqual(wf.Windows, want) {
		t.Fatalf("on-disk = %+v, want version=2 windows=%v", wf, want)
	}

	// 重新加载验证往返一致。
	reloaded, err := LoadWindows(path)
	if err != nil {
		t.Fatalf("reload v2: %v", err)
	}
	if v, ok := reloaded.WindowFor("codex", "gpt-5-codex"); !ok || v != 256_000 {
		t.Fatalf("reloaded codex window = (%d, %v)", v, ok)
	}

	// 旧裸扁平格式、高版本、裸键、空前缀/模型或非正窗口必须 fail-closed 返回错误。
	for _, raw := range []string{
		`{"claude-opus-5-5":1000000}`,
		`{"schema_version":1,"windows":{"agy:m":1000}}`,
		`{"schema_version":99,"windows":{"agy:m":1000}}`,
		`{"schema_version":2,"windows":{"bare-model":1000}}`,
		`{"schema_version":2,"windows":{":m":1000}}`,
		`{"schema_version":2,"windows":{"agy:":1000}}`,
		`{"schema_version":2,"windows":{"agy:m":0}}`,
	} {
		badPath := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(badPath, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadWindows(badPath); !errors.Is(err, ErrInvalidWindowsFormat) {
			t.Errorf("LoadWindows(%s) err = %v, want ErrInvalidWindowsFormat", raw, err)
		}
	}
}

func TestWindowsV2SkipsMigratedHistoricalPrefixWithoutDroppingActiveEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "context-windows.json")
	migrated := `{"schema_version":2,"windows":{"claude:claude-opus-4-6":200000,"agy:gemini-4-pro":1000000,"codex:gpt-5.4":400000}}`
	if err := os.WriteFile(path, []byte(migrated), 0o600); err != nil {
		t.Fatal(err)
	}

	w, err := LoadWindows(path)
	if err != nil {
		t.Fatalf("LoadWindows migrated v2 file failed: %v", err)
	}
	if v, ok := w.WindowFor("agy", "gemini-4-pro"); !ok || v != 1_000_000 {
		t.Fatalf("agy window = (%d, %v), want (1000000, true)", v, ok)
	}
	if v, ok := w.WindowFor("codex", "gpt-5.4"); !ok || v != 400_000 {
		t.Fatalf("codex window = (%d, %v), want (400000, true)", v, ok)
	}
	if _, ok := w.WindowFor("claude", "claude-opus-4-6"); ok {
		t.Fatal("historical claude entry must not be exposed by WindowFor")
	}
	if err := w.LearnFor("claude", "claude-opus-4-6", 200_000); err == nil {
		t.Fatal("LearnFor(claude) must still be rejected")
	}

	// 后续 LearnFor 不得因遇到历史前缀而覆盖丢失既有 codex/agy 条目。
	if err := w.LearnFor("agy", "gemini-4-flash", 512_000); err != nil {
		t.Fatalf("LearnFor agy after load: %v", err)
	}
	reloaded, err := LoadWindows(path)
	if err != nil {
		t.Fatalf("reload after LearnFor: %v", err)
	}
	for _, tc := range []struct {
		h, m string
		want int64
	}{
		{"agy", "gemini-4-pro", 1_000_000},
		{"agy", "gemini-4-flash", 512_000},
		{"codex", "gpt-5.4", 400_000},
	} {
		if v, ok := reloaded.WindowFor(tc.h, tc.m); !ok || v != tc.want {
			t.Errorf("reloaded WindowFor(%q, %q) = (%d, %v), want (%d, true)", tc.h, tc.m, v, ok, tc.want)
		}
	}

	// D13: 磁盘上归档的历史 claude: 条目在后续 LearnFor 写回后仍应完整保留。
	rawAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wf windowsFile
	if err := json.Unmarshal(rawAfter, &wf); err != nil {
		t.Fatalf("unmarshal after LearnFor: %v", err)
	}
	if got := wf.Windows["claude:claude-opus-4-6"]; got != 200_000 {
		t.Fatalf("历史 claude 条目在 LearnFor 写回后丢失: %+v", wf.Windows)
	}
}
