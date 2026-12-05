package agystore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestArtifactsListReadAndSecurity(t *testing.T) {
	agyDir := t.TempDir()
	sessionID := "sess-1234"
	brain := filepath.Join(agyDir, "brain", sessionID)
	if err := os.MkdirAll(filepath.Join(brain, ".system_generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(brain, "report.md"), []byte("# Report\nHello"), 0o644)
	_ = os.WriteFile(filepath.Join(brain, "report.md.metadata.json"), []byte(`{"summary":"Summary text","userFacing":true,"updatedAt":"2026-01-01T00:00:00Z"}`), 0o644)
	_ = os.WriteFile(filepath.Join(brain, ".zeta_meta.json"), []byte(`{}`), 0o644)
	_ = os.WriteFile(filepath.Join(brain, ".system_generated", "secret.txt"), []byte("hidden"), 0o644)

	outside := filepath.Join(agyDir, "outside.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o644)
	_ = os.Symlink(outside, filepath.Join(brain, "escape.md"))

	list := new(ArtifactReader).List(agyDir, sessionID)
	if len(list) != 1 || list[0].Name != "report.md" || !list[0].UserFacing || list[0].Summary != "Summary text" {
		t.Fatalf("unexpected artifacts list: %+v", list)
	}

	got, err := ReadArtifact(agyDir, sessionID, "report.md")
	if err != nil || got.Content != "# Report\nHello" || got.Truncated {
		t.Fatalf("ReadArtifact: %+v err=%v", got, err)
	}
	if _, err := ReadArtifact(agyDir, sessionID, "escape.md"); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
	if _, err := ReadArtifact(agyDir, sessionID, "../outside.txt"); err == nil {
		t.Fatal("expected path traversal to be rejected")
	}
}

// 文件的大小和修改时刻都没变时，List 用上次认出的种类和预览，不再打开文件；修改时刻变了才重新读。
func TestArtifactReaderRereadsHeadOnlyWhenFileChanged(t *testing.T) {
	agyDir := t.TempDir()
	sessionID := "sess-1234"
	brain := filepath.Join(agyDir, "brain", sessionID)
	if err := os.MkdirAll(brain, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(brain, "notes.md")
	write := func(text string, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	r := new(ArtifactReader)
	preview := func() string {
		t.Helper()
		list := r.List(agyDir, sessionID)
		if len(list) != 1 || list[0].Kind != sessionproto.ArtifactMarkdown {
			t.Fatalf("产物清单不对：%+v", list)
		}
		return list[0].Preview
	}
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	write("first", at)
	if got := preview(); got != "first" {
		t.Fatalf("第一次列出的预览 = %q，要 first", got)
	}
	// 同样大小、同一个修改时刻换了内容：认不出变化，说明这一次没有打开文件
	write("other", at)
	if got := preview(); got != "first" {
		t.Fatalf("文件的大小和修改时刻没变，预览 = %q，要沿用 first", got)
	}
	write("other", at.Add(time.Second))
	if got := preview(); got != "other" {
		t.Fatalf("修改时刻变了，预览 = %q，要重新读成 other", got)
	}
}
