package agycfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestSettingsLockPath(t *testing.T) {
	if got := SettingsLockPath(""); got != "/.local/state/zeta-agy-accounts/settings.lock" {
		t.Fatalf("SettingsLockPath(\"\") = %q", got)
	}
	if got := SettingsLockPath("/home/demo"); got != "/home/demo/.local/state/zeta-agy-accounts/settings.lock" {
		t.Fatalf("SettingsLockPath(/home/demo) = %q", got)
	}
}

func TestWithSettingsLockSerializesConcurrentReadModifyWrite(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := "k" + strconv.Itoa(idx)
			err := WithSettingsLock(home, func() error {
				raw, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				m := map[string]any{}
				if err := json.Unmarshal(raw, &m); err != nil {
					return err
				}
				m[key] = idx
				buf, err := json.MarshalIndent(m, "", "  ")
				if err != nil {
					return err
				}
				return os.WriteFile(path, append(buf, '\n'), 0o600)
			})
			if err != nil {
				t.Errorf("worker %d: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != workers {
		t.Fatalf("并发写入丢失字段：got %d keys (%v), want %d", len(m), m, workers)
	}
}
