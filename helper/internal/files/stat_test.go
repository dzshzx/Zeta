package files

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestStatFileVersionWithinSecond(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.html")
	var previous int64
	for i, text := range []string{"a", "b"} {
		if err := os.WriteFile(p, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Unix(1700000000, int64(i)*500000000)
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		st, err := StatFile(nil, p)
		if err != nil || st.Mtime == previous {
			t.Fatalf("同秒改写未更新版本：%+v %v", st, err)
		}
		previous = st.Mtime
	}
}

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
		{"data.csv", []byte("a,b\n1,2\n"), sessionproto.ArtifactCSV},
		{"data.tsv", []byte("a\tb\n1\t2\n"), sessionproto.ArtifactCSV},
		{"gbk.csv", []byte{0xd6, 0xd0, 0xce, 0xc4, ',', '1', '\n'}, sessionproto.ArtifactCSV},
		{"clip.mp3", []byte{0xff, 0xfb, 0x90, 0x00, 0x00}, sessionproto.ArtifactAudio},
		{"clip.mp4", []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, sessionproto.ArtifactVideo},
		{"pkg.zip", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, sessionproto.ArtifactArchive},
		{"pkg.tar.gz", []byte{0x1f, 0x8b, 0x08, 0x00, 0x00}, sessionproto.ArtifactArchive},
		{"sheet.xlsx", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, sessionproto.ArtifactBinary},
		{"app.apk", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, sessionproto.ArtifactBinary},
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
	var coded fsutil.CodedError
	if _, err := StatFile(nil, filepath.Join(dir, "missing.pdf")); !errors.As(err, &coded) || coded.CodeStr != "missing" {
		t.Fatalf("expected missing code, got %v", err)
	}
}
