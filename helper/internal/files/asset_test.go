package files

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteHTMLAssetConfinedToDocumentDirectory(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "site")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "index.html")
	asset := filepath.Join(dir, "a b.css")
	if err := os.WriteFile(asset, []byte("body{}"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := WriteHTMLAsset(&out, doc, asset); err != nil || out.String() != "body{}" {
		t.Fatalf("资源读取：%q %v", out.String(), err)
	}
	out.Reset()
	outside := filepath.Join(base, "other.css")
	if err := os.WriteFile(outside, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("../other.css", link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{outside, link, dir} {
		if err := WriteHTMLAsset(&out, doc, p); err == nil || out.Len() != 0 {
			t.Fatalf("不应读取 %s", p)
		}
	}
}
