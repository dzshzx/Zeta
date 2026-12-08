package helperbin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/hub/assets"
)

func TestExternalOverrideAndFallback(t *testing.T) {
	t.Cleanup(assets.ResetExternal)

	dir := t.TempDir()
	helperPath := filepath.Join(dir, "zeta-helper", "linux-arm64")
	if err := os.MkdirAll(filepath.Dir(helperPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte("from-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	assets.SetExternalDir(dir)
	got, err := Read("zeta-helper/linux-arm64")
	if err != nil {
		t.Fatalf("Read from external dir: %v", err)
	}
	if string(got) != "from-dir" {
		t.Fatalf("got %q, want from-dir", got)
	}

	overridePath := filepath.Join(t.TempDir(), "custom-helper")
	if err := os.WriteFile(overridePath, []byte("from-file"), 0o644); err != nil {
		t.Fatal(err)
	}
	assets.SetFile("zeta-helper/linux-arm64", overridePath)
	got, err = Read("zeta-helper/linux-arm64")
	if err != nil {
		t.Fatalf("Read from SetFile override: %v", err)
	}
	if string(got) != "from-file" {
		t.Fatalf("got %q, want from-file", got)
	}

	assets.ResetExternal()
	if assets.IsEmbedded() {
		if _, err := Read("zeta-helper/linux-amd64"); err != nil {
			t.Fatalf("embedded build should read zeta-helper/linux-amd64: %v", err)
		}
		return
	}
	if _, err := Read("zeta-helper/linux-amd64"); err == nil {
		t.Fatal("no_embed_assets build without external config should fail")
	}
}
