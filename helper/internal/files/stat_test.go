package files

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestStatFileClassifiesFormats(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name     string
		data     []byte
		wantKind string
	}{
		{"report.html", []byte("<!doctype html><html><title>Q1</title><body>hi</body></html>"), sessionproto.ArtifactHTML},
		{"slides.pdf", []byte("%PDF-1.7\n1 0 obj\n"), sessionproto.ArtifactPDF},
		{"chart.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="5"/></svg>`), sessionproto.ArtifactSVG},
		{"notes.md", []byte("# Title\nBody"), sessionproto.ArtifactMarkdown},
		{"plain.txt", []byte("hello world"), sessionproto.ArtifactText},
		{"sheet.xlsx", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, sessionproto.ArtifactBinary},
	}

	for _, tc := range cases {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, tc.data, 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := StatFile(nil, p)
		if err != nil {
			t.Fatalf("StatFile(%s): %v", tc.name, err)
		}
		if got.Kind != tc.wantKind {
			t.Fatalf("StatFile(%s).Kind = %q, want %q", tc.name, got.Kind, tc.wantKind)
		}
		if got.Size != int64(len(tc.data)) || got.Name != tc.name {
			t.Fatalf("StatFile(%s) meta mismatch: %+v", tc.name, got)
		}
	}

	// ~ 展开
	tildeRes, err := StatFile(func(p string) string {
		if p == "~/report.html" {
			return filepath.Join(dir, "report.html")
		}
		return p
	}, "~/report.html")
	if err != nil || tildeRes.Kind != sessionproto.ArtifactHTML {
		t.Fatalf("StatFile(tilde) = %+v, %v", tildeRes, err)
	}

	// 目录
	dirRes, err := StatFile(nil, dir)
	if err != nil || !dirRes.Dir {
		t.Fatalf("StatFile(dir) = %+v, %v", dirRes, err)
	}

	// 不存在
	if _, err := StatFile(nil, filepath.Join(dir, "missing.pdf")); problemCode(err) != "missing" {
		t.Fatalf("expected missing code, got %v", err)
	}
}
