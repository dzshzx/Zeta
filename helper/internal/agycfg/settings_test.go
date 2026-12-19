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

func TestEditSettingsSerializesConcurrentReadModifyWrite(t *testing.T) {
	home := t.TempDir()
	path := SettingsPath(home)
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
			err := EditSettings(home, func(raw []byte, _ bool) ([]byte, error) {
				m := map[string]any{}
				if err := json.Unmarshal(raw, &m); err != nil {
					return nil, err
				}
				m[key] = idx
				return json.MarshalIndent(m, "", "  ")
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
