package assets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExternalDirAndFileOverride(t *testing.T) {
	t.Cleanup(ResetExternal)

	dir := t.TempDir()
	helperPath := filepath.Join(dir, "zeta-helper", "linux-arm64")
	if err := os.MkdirAll(filepath.Dir(helperPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte("from-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	SetExternalDir(dir)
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
	SetFile("zeta-helper/linux-arm64", overridePath)
	got, err = Read("zeta-helper/linux-arm64")
	if err != nil {
		t.Fatalf("Read from SetFile override: %v", err)
	}
	if string(got) != "from-file" {
		t.Fatalf("got %q, want from-file", got)
	}

	// 清除单文件映射后回退到外部目录
	SetFile("zeta-helper/linux-arm64", "")
	got, err = Read("zeta-helper/linux-arm64")
	if err != nil || string(got) != "from-dir" {
		t.Fatalf("after clear SetFile: got=%q err=%v", got, err)
	}

	// 路径穿越被拒绝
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
		if _, err := Read("zeta-helper/linux-amd64"); err != nil {
			t.Fatalf("embedded build should read zeta-helper/linux-amd64: %v", err)
		}
		return
	}
	if _, err := Read("zeta-helper/linux-amd64"); err == nil {
		t.Fatal("no_embed_assets build without external config should fail")
	}
}
