package agybridge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestToACPPromptBlocksHeicAndHeifMimeTypes(t *testing.T) {
	dir := t.TempDir()
	heicPath := filepath.Join(dir, "photo.heic")
	heifPath := filepath.Join(dir, "photo.heif")
	if err := os.WriteFile(heicPath, []byte("heic-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(heifPath, []byte("heif-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	blocks := toACPPromptBlocks([]bridgeproto.ContentBlock{
		{Type: "image", Ref: heicPath},
		{Type: "image", Ref: heifPath},
	})
	if len(blocks) != 2 {
		t.Fatalf("blocks len = %d, want 2: %#v", len(blocks), blocks)
	}
	if blocks[0]["type"] != "image" || blocks[0]["mimeType"] != "image/heic" {
		t.Fatalf("blocks[0] = %#v, want image/heic", blocks[0])
	}
	if blocks[1]["type"] != "image" || blocks[1]["mimeType"] != "image/heif" {
		t.Fatalf("blocks[1] = %#v, want image/heif", blocks[1])
	}
}
