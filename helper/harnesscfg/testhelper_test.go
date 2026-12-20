package harnesscfg

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

type zipItem struct {
	name string
	body string
}

func makeZip(t *testing.T, items ...zipItem) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, it := range items {
		w, err := zw.Create(it.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(it.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustHarness(s *Store, name string) *Store {
	sub, err := s.ForHarness(name)
	if err != nil {
		panic(err)
	}
	return sub
}

func writePhoneToolsCache(t *testing.T, coreDir string, tools []json.RawMessage) {
	t.Helper()
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(struct {
		Tools []json.RawMessage `json:"tools"`
	}{Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coreDir, phoneToolsCacheFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}
