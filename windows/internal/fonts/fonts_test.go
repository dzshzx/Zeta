package fonts

import "testing"

func TestEmbeddedMiSansVF(t *testing.T) {
	if !isEmbedded() {
		if len(misansFontData) != 0 {
			t.Fatalf("no_embed_assets 构建不应嵌入字体：len=%d", len(misansFontData))
		}
		return
	}
	if len(misansFontData) < 1<<20 || string(misansFontData[:4]) != "\x00\x01\x00\x00" {
		t.Fatalf("内嵌 MiSansVF.ttf 头或大小异常：len=%d", len(misansFontData))
	}
}
