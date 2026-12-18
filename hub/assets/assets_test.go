package assets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExternalDirAndFileOverride(t *testing.T) {
	t.Cleanup(ResetExternal)

	dir := t.TempDir()
	licPath := filepath.Join(dir, "licenses", "Zeta")
	if err := os.MkdirAll(filepath.Dir(licPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(licPath, []byte("from-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	SetExternalDir(dir)
	got, err := Read("licenses/Zeta")
	if err != nil {
		t.Fatalf("Read from external dir: %v", err)
	}
	if string(got) != "from-dir" {
		t.Fatalf("got %q, want from-dir", got)
	}

	overridePath := filepath.Join(t.TempDir(), "custom-license")
	if err := os.WriteFile(overridePath, []byte("from-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetFile("licenses/Zeta", overridePath)
	got, err = Read("licenses/Zeta")
	if err != nil {
		t.Fatalf("Read from SetFile override: %v", err)
	}
	if string(got) != "from-file" {
		t.Fatalf("got %q, want from-file", got)
	}

	SetFile("licenses/Zeta", "")
	got, err = Read("licenses/Zeta")
	if err != nil || string(got) != "from-dir" {
		t.Fatalf("after clear SetFile: got=%q err=%v", got, err)
	}

	for _, bad := range []string{"", "../secret", "a/../../b", "/etc/passwd", `a\b`} {
		if _, err := Read(bad); err == nil {
			t.Errorf("Read(%q) should fail", bad)
		}
	}
}

func TestNoEmbedMissingReturnsError(t *testing.T) {
	t.Cleanup(ResetExternal)
	ResetExternal()
	if IsEmbedded() {
		if _, err := Read("licenses/Zeta"); err != nil {
			t.Fatalf("embedded build should read licenses/Zeta: %v", err)
		}
		if data, err := Read("mermaid/mermaid.min.js"); err != nil || len(data) == 0 {
			t.Fatalf("embedded build should read mermaid/mermaid.min.js: len=%d err=%v", len(data), err)
		}
		if data, err := Read("licenses/mermaid"); err != nil || len(data) == 0 {
			t.Fatalf("embedded build should read licenses/mermaid: len=%d err=%v", len(data), err)
		}
		return
	}
	if _, err := Read("licenses/Zeta"); err == nil {
		t.Fatal("no_embed_assets build without external config should fail")
	}
}
