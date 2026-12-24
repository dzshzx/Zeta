package sessionproto

import "testing"

func TestClassifyFile(t *testing.T) {
	pngHead := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d}
	pdfHead := []byte("%PDF-1.7\n1 0 obj\n")
	svgHead := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`)
	htmlWithSVG := []byte(`<!DOCTYPE html><html><head><title>Report</title></head><body><svg></svg></body></html>`)

	tests := []struct {
		name     string
		file     string
		head     []byte
		wantKind string
		wantMime string
	}{
		{"png magic", "photo.bin", pngHead, ArtifactImage, "image/png"},
		{"pdf magic", "report.pdf", pdfHead, ArtifactPDF, "application/pdf"},
		{"pdf magic with whitespace", "doc.bin", append([]byte("  \n"), pdfHead...), ArtifactPDF, "application/pdf"},
		{"svg by ext", "chart.svg", []byte("<svg></svg>"), ArtifactSVG, "image/svg+xml"},
		{"svg sniffed", "diagram.xml", svgHead, ArtifactSVG, "image/svg+xml"},
		{"html with inline svg", "index.html", htmlWithSVG, ArtifactHTML, "text/html; charset=utf-8"},
		{"htm ext", "page.HTM", []byte("<h1>hi</h1>"), ArtifactHTML, "text/html; charset=utf-8"},
		{"markdown", "README.md", []byte("# Hello\n"), ArtifactMarkdown, "text/markdown; charset=utf-8"},
		{"plain text", "notes.txt", []byte("hello world"), ArtifactText, "text/plain; charset=utf-8"},
		{"binary xlsx", "sales.xlsx", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, ArtifactBinary, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"commented HTML", "report.html", []byte("<!-- report --><html><svg/></html>"), ArtifactHTML, "text/html; charset=utf-8"},
		{"xml with nested svg", "doc.xml", []byte("<?xml version='1.0'?><doc><svg/></doc>"), ArtifactText, "text/plain; charset=utf-8"},
		{"commented SVG", "graph.xml", []byte("<?xml version='1.0'?><!-- graph --><svg/>"), ArtifactSVG, "image/svg+xml"},
		{"empty html", "empty.html", nil, ArtifactHTML, "text/html; charset=utf-8"},
		{"empty pdf", "empty.pdf", nil, ArtifactPDF, "application/pdf"},
		{"empty svg", "empty.svg", nil, ArtifactSVG, "image/svg+xml"},
		{"csv text", "sales.csv", []byte("a,b\n1,2\n"), ArtifactCSV, "text/csv; charset=utf-8"},
		{"tsv text", "sales.tsv", []byte("a\tb\n1\t2\n"), ArtifactCSV, "text/tab-separated-values; charset=utf-8"},
		{"empty csv", "empty.csv", nil, ArtifactCSV, "text/csv; charset=utf-8"},
		{"audio mp3", "clip.mp3", []byte{0xff, 0xfb, 0x90, 0x00, 0x00}, ArtifactAudio, "audio/mpeg"},
		{"audio m4a", "voice.m4a", []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'M', '4', 'A', ' '}, ArtifactAudio, "audio/mp4"},
		{"video mp4", "demo.mp4", []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, ArtifactVideo, "video/mp4"},
		{"video webm", "demo.webm", []byte{0x1a, 0x45, 0xdf, 0xa3, 0x00}, ArtifactVideo, "video/webm"},
		{"video 3gp", "phone.3gp", []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', '3', 'g', 'p', '4'}, ArtifactVideo, "video/3gpp"},
		{"zip archive", "bundle.zip", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, ArtifactArchive, "application/zip"},
		{"targz archive", "src.tar.gz", []byte{0x1f, 0x8b, 0x08, 0x00, 0x00}, ArtifactArchive, "application/gzip"},
		{"tgz archive", "src.tgz", []byte{0x1f, 0x8b, 0x08, 0x00, 0x00}, ArtifactArchive, "application/gzip"},
		{"binary docx not archive", "doc.docx", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, ArtifactBinary, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"binary pptx not archive", "deck.pptx", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, ArtifactBinary, "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
		{"binary apk not archive", "app.apk", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, ArtifactBinary, "application/vnd.android.package-archive"},
		{"binary jar not archive", "lib.jar", []byte{'P', 'K', 3, 4, 0, 0, 0xff}, ArtifactBinary, "application/octet-stream"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			kind, mime := ClassifyFile(tc.file, tc.head)
			if kind != tc.wantKind || mime != tc.wantMime {
				t.Fatalf("ClassifyFile(%q) = (%q, %q), want (%q, %q)", tc.file, kind, mime, tc.wantKind, tc.wantMime)
			}
		})
	}

	if k, m := ClassifyTextFile("data.TSV", []byte("a\tb")); k != ArtifactCSV || m != "text/tab-separated-values; charset=utf-8" {
		t.Fatalf("ClassifyTextFile(TSV) = (%q, %q)", k, m)
	}
	if k, m := ClassifyTextFile("graph.xml", []byte("<svg/>")); k != ArtifactSVG || m != "image/svg+xml" {
		t.Fatalf("ClassifyTextFile(inline svg) = (%q, %q)", k, m)
	}
	if k, m := ClassifyByExt("app.JS"); k != ArtifactText || m != "application/javascript; charset=utf-8" {
		t.Fatalf("ClassifyByExt(JS) = (%q, %q)", k, m)
	}
}

func TestExtractHTMLTitle(t *testing.T) {
	if got := ExtractHTMLTitle([]byte("ȺȺȺȺȺȺȺȺȺ<TiTle lang='zh'>Ⱥ 结果</TiTle>")); got != "Ⱥ 结果" {
		t.Fatalf("标题前后字符变长时提取错误：%q", got)
	}
	got := ExtractHTMLTitle([]byte(`<!doctype html><html><head><TITLE>  销售 &amp; 利润\n  对比报告  </TITLE></head></html>`))
	if got != `销售 & 利润\n 对比报告` {
		// note raw literal \n above, let's also test real newline
		t.Fatalf("unexpected title: %q", got)
	}
	got2 := ExtractHTMLTitle([]byte("<html><head><title>  销售 &amp; 利润\n  对比报告 </title></head></html>"))
	if got2 != "销售 & 利润 对比报告" {
		t.Fatalf("got %q, want %q", got2, "销售 & 利润 对比报告")
	}
	if empty := ExtractHTMLTitle([]byte("<div>no title</div>")); empty != "" {
		t.Fatalf("expected empty title, got %q", empty)
	}
}

func TestResolveHTMLAssetPath(t *testing.T) {
	base := "/home/user/reports/q1/index.html"
	okCases := []struct {
		rel  string
		want string
	}{
		{"chart.png", "/home/user/reports/q1/chart.png"},
		{"./assets/style.css?v=2#top", "/home/user/reports/q1/assets/style.css"},
		{"sub/%E5%9B%BE%201.svg", "/home/user/reports/q1/sub/图 1.svg"},
		{"a/../b/app.js", "/home/user/reports/q1/b/app.js"},
	}
	for _, tc := range okCases {
		got, ok := ResolveHTMLAssetPath(base, tc.rel)
		if !ok || got != tc.want {
			t.Fatalf("ResolveHTMLAssetPath(%q) = (%q, %v), want (%q, true)", tc.rel, got, ok, tc.want)
		}
	}

	badCases := []string{
		"",
		"../secret.txt",
		"a/../../secret.txt",
		"%2e%2e/secret.txt",
		"/etc/passwd",
		"https://cdn.example.com/a.js",
		"//cdn.example.com/a.js",
		"sub\\win.css",
		"bad\x00.js",
	}
	for _, rel := range badCases {
		if got, ok := ResolveHTMLAssetPath(base, rel); ok {
			t.Fatalf("ResolveHTMLAssetPath(%q) unexpectedly succeeded: %q", rel, got)
		}
	}
}
