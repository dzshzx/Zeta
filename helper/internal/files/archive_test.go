package files

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func buildTestZip(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "sample.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name string, mode os.FileMode, body []byte) {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Unix(1700000000, 0)}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) > 0 {
			if _, err := w.Write(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("src/", os.ModeDir|0o755, nil)
	add("src/main.go", 0o644, []byte("package main\n"))
	add("data.csv", 0o644, []byte("a,b\n1,2\n"))
	add("bomb.txt", 0o644, bytes.Repeat([]byte("A"), 4096))
	// 恶意穿越条目与符号链接：必须被忽略/拒绝
	add("../evil.txt", 0o644, []byte("evil"))
	add(`..\win-evil.txt`, 0o644, []byte("evil"))
	add(`C:\evil.txt`, 0o644, []byte("evil"))
	add(`C:/evil2.txt`, 0o644, []byte("evil"))
	add(`./C:/evil3.txt`, 0o644, []byte("evil"))
	add("/etc/passwd", 0o644, []byte("root"))
	add("src/link.go", os.ModeSymlink|0o777, []byte("/etc/passwd"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func buildTestTar(t *testing.T, dir, name string, gzipped bool) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	var w *gzip.Writer
	var tw *tar.Writer
	if gzipped {
		w = gzip.NewWriter(f)
		tw = tar.NewWriter(w)
	} else {
		tw = tar.NewWriter(f)
	}
	writeEntry := func(hdr *tar.Header, body []byte) {
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if len(body) > 0 {
			if _, err := tw.Write(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeEntry(&tar.Header{Name: "docs/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: time.Unix(1700000000, 0)}, nil)
	writeEntry(&tar.Header{Name: "./docs/readme.md", Typeflag: tar.TypeReg, Size: 7, Mode: 0o644, ModTime: time.Unix(1700000000, 0)}, []byte("# Hello"))
	writeEntry(&tar.Header{Name: "big.bin", Typeflag: tar.TypeReg, Size: 4096, Mode: 0o644}, bytes.Repeat([]byte("B"), 4096))
	writeEntry(&tar.Header{Name: "../escape.txt", Typeflag: tar.TypeReg, Size: 4, Mode: 0o644}, []byte("nope"))
	writeEntry(&tar.Header{Name: "docs/sym", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd", Mode: 0o777}, nil)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if w != nil {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestListAndExtractZipArchive(t *testing.T) {
	dir := t.TempDir()
	zipPath := buildTestZip(t, dir)

	listing, err := ListArchive(context.Background(), nil, zipPath)
	if err != nil {
		t.Fatalf("ListArchive(zip): %v", err)
	}
	if listing.Format != "zip" || listing.Truncated || listing.Total != 4 || len(listing.Entries) != 4 {
		t.Fatalf("unexpected zip listing: %+v", listing)
	}
	// 目录在前
	if !listing.Entries[0].Dir || listing.Entries[0].Path != "src" {
		t.Fatalf("expected dir first, got %+v", listing.Entries[0])
	}
	byPath := map[string]sessionproto.ArchiveEntry{}
	for _, e := range listing.Entries {
		byPath[e.Path] = e
	}
	if byPath["src/main.go"].Kind != sessionproto.ArtifactText || byPath["data.csv"].Kind != sessionproto.ArtifactCSV {
		t.Fatalf("entry kinds wrong: %+v", byPath)
	}
	if _, bad := byPath["../evil.txt"]; bad {
		t.Fatal("zip-slip entry leaked")
	}
	if _, bad := byPath["src/link.go"]; bad {
		t.Fatal("symlink entry leaked")
	}

	// 正常流式读取
	var out bytes.Buffer
	if err := WriteArchiveEntry(&out, nil, zipPath, "src/main.go", 1024); err != nil || out.String() != "package main\n" {
		t.Fatalf("WriteArchiveEntry(src/main.go): %q %v", out.String(), err)
	}
	// zip-bomb 限制
	out.Reset()
	if err := WriteArchiveEntry(&out, nil, zipPath, "bomb.txt", 128); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("expected ErrArchiveTooLarge, got %v", err)
	}
	// 路径穿越、盘符路径、目录、符号链接、缺失条目拒绝
	for _, bad := range []string{"../evil.txt", `..\win-evil.txt`, `C:\evil.txt`, `C:/evil2.txt`, `./C:/evil3.txt`, "/etc/passwd", "src", "src/", "src/link.go", "missing.txt"} {
		out.Reset()
		if err := WriteArchiveEntry(&out, nil, zipPath, bad, 1024); err == nil {
			t.Errorf("WriteArchiveEntry(%q) should fail", bad)
		}
	}

	// .xlsx / .apk 不可被识别为压缩包
	for _, name := range []string{"sheet.xlsx", "app.apk"} {
		raw, _ := os.ReadFile(zipPath)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ListArchive(context.Background(), nil, p); err == nil {
			t.Errorf("ListArchive(%s) should reject non-archive container", name)
		}
	}
}

func TestListAndExtractTarAndTarGzArchives(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name    string
		gzipped bool
		format  string
	}{
		{"bundle.tar.gz", true, "tar.gz"},
		{"bundle.tgz", true, "tar.gz"},
		{"bundle.tar", false, "tar"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := buildTestTar(t, dir, tc.name, tc.gzipped)
			listing, err := ListArchive(context.Background(), nil, p)
			if err != nil {
				t.Fatalf("ListArchive(%s): %v", tc.name, err)
			}
			if listing.Format != tc.format || len(listing.Entries) != 3 {
				t.Fatalf("unexpected listing: %+v", listing)
			}
			if !listing.Entries[0].Dir || listing.Entries[0].Path != "docs" {
				t.Fatalf("expected docs dir first: %+v", listing.Entries)
			}
			var out bytes.Buffer
			if err := WriteArchiveEntry(&out, nil, p, "docs/readme.md", 1024); err != nil || out.String() != "# Hello" {
				t.Fatalf("WriteArchiveEntry: %q %v", out.String(), err)
			}
			out.Reset()
			if err := WriteArchiveEntry(&out, nil, p, "big.bin", 128); !errors.Is(err, ErrArchiveTooLarge) {
				t.Fatalf("expected ErrArchiveTooLarge, got %v", err)
			}
			for _, bad := range []string{"../escape.txt", "docs/sym", "docs/"} {
				out.Reset()
				if err := WriteArchiveEntry(&out, nil, p, bad, 1024); err == nil {
					t.Errorf("WriteArchiveEntry(%q) should fail", bad)
				}
			}
		})
	}
}

func TestArchiveHardeningCorruptBombTruncationAndContext(t *testing.T) {
	dir := t.TempDir()

	// 1. copyLimited 直接命中 limit+1 防护路径
	var out bytes.Buffer
	if err := copyLimited(&out, bytes.NewReader(bytes.Repeat([]byte("Z"), 20)), 16); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("copyLimited over limit: got %v, want ErrArchiveTooLarge", err)
	}
	out.Reset()
	if err := copyLimited(&out, bytes.NewReader(bytes.Repeat([]byte("Z"), 16)), 16); err != nil || out.Len() != 16 {
		t.Fatalf("copyLimited exact limit: len=%d err=%v", out.Len(), err)
	}

	// 2. 损坏的 zip 与截断的 tar.gz 返回干净错误
	corruptZip := filepath.Join(dir, "corrupt.zip")
	if err := os.WriteFile(corruptZip, []byte{'P', 'K', 3, 4, 0xff, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ListArchive(context.Background(), nil, corruptZip); err == nil {
		t.Fatal("expected error for corrupt zip")
	}
	truncatedTgz := filepath.Join(dir, "trunc.tar.gz")
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	_, _ = gzw.Write(bytes.Repeat([]byte("x"), 1024))
	_ = gzw.Close()
	if err := os.WriteFile(truncatedTgz, gzBuf.Bytes()[:len(gzBuf.Bytes())/2], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ListArchive(context.Background(), nil, truncatedTgz); err == nil {
		t.Fatal("expected error for truncated tar.gz")
	}

	// 3. listTarArchive / writeTarEntryLimited 解压扫描上限与 ctx 取消防护
	tgz := buildTestTar(t, dir, "ctx.tar.gz", true)
	if _, _, err := listTarArchive(context.Background(), tgz, true, 64); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("listTarArchive scan limit: got %v, want ErrArchiveTooLarge", err)
	}
	out.Reset()
	if err := writeTarEntryLimited(&out, tgz, "missing.txt", true, 1024, 64); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("writeTarEntryLimited scan limit: got %v, want ErrArchiveTooLarge", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListArchive(canceled, nil, tgz); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListArchive canceled: got %v, want context.Canceled", err)
	}

	// 4. MaxArchiveEntries 截断标志
	bigZip := filepath.Join(dir, "many.zip")
	f, err := os.Create(bigZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	const wantTotal = MaxArchiveEntries + 5
	for i := range wantTotal {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("f%05d.txt", i), Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	listing, err := ListArchive(context.Background(), nil, bigZip)
	if err != nil {
		t.Fatalf("ListArchive(many): %v", err)
	}
	if !listing.Truncated || listing.Total != wantTotal || len(listing.Entries) != MaxArchiveEntries {
		t.Fatalf("expected truncated listing: truncated=%v total=%d len=%d", listing.Truncated, listing.Total, len(listing.Entries))
	}

	// 5. 大小写不敏感路径排序与盘符路径拦截
	sortZip := filepath.Join(dir, "sort.zip")
	sf, err := os.Create(sortZip)
	if err != nil {
		t.Fatal(err)
	}
	szw := zip.NewWriter(sf)
	for _, name := range []string{"b.txt", "a.txt", "A.txt", "Dir/", "dir/"} {
		if _, err := szw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	_ = szw.Close()
	_ = sf.Close()
	sortListing, err := ListArchive(context.Background(), nil, sortZip)
	if err != nil {
		t.Fatalf("ListArchive(sort): %v", err)
	}
	var gotPaths []string
	for _, e := range sortListing.Entries {
		gotPaths = append(gotPaths, e.Path)
	}
	wantPaths := []string{"Dir", "dir", "A.txt", "a.txt", "b.txt"}
	if fmt.Sprint(gotPaths) != fmt.Sprint(wantPaths) {
		t.Fatalf("sorted paths = %v, want %v", gotPaths, wantPaths)
	}
	for _, bad := range []string{`C:\a`, `c:/a`, `./C:/a`, `././c:\a`, `.//C:/a`, `a/../b`, ``} {
		if _, _, ok := cleanArchiveEntryPath(bad); ok {
			t.Errorf("cleanArchiveEntryPath(%q) should be rejected", bad)
		}
	}
}

func TestArchiveGBKNamesRoundTrip(t *testing.T) {
	name := filepath.Join(t.TempDir(), "gbk.zip")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	// “中文.txt” 与第二个字节是反斜杠的 “誠.txt”
	for _, raw := range []string{"\xd6\xd0\xce\xc4.txt", "\xd5\x5c.txt"} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: raw, NonUTF8: true})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, "ok")
	}
	if err := errors.Join(zw.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	list, err := ListArchive(context.Background(), nil, name)
	if err != nil || len(list.Entries) != 2 {
		t.Fatalf("entries = %+v, err = %v", list.Entries, err)
	}
	for _, e := range list.Entries {
		if e.Path != "中文.txt" && e.Path != "誠.txt" {
			t.Errorf("名字没解出来：%q", e.Path)
		}
		var out bytes.Buffer
		if err := WriteArchiveEntry(&out, nil, name, e.Path, 0); err != nil || out.String() != "ok" {
			t.Errorf("取 %q：%q %v", e.Path, out.String(), err)
		}
	}
}

func TestListTarKeepsEntriesReadBeforeScanLimit(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, size := range []int{4, 4096, 4} {
		_ = tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("f%d-%d", size, buf.Len()), Typeflag: tar.TypeReg, Size: int64(size), Mode: 0o644})
		_, _ = tw.Write(bytes.Repeat([]byte("x"), size))
		_ = gz.Flush()
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "big.tar.gz")
	if err := os.WriteFile(name, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, total, err := listTarArchive(context.Background(), name, true, 2048)
	if !errors.Is(err, ErrArchiveTooLarge) || len(entries) != 2 || total != 2 {
		t.Fatalf("entries=%d total=%d err=%v", len(entries), total, err)
	}
}
