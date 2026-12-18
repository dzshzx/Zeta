package agystore

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func ReadArtifact(agyDir, sessionID, name string) (ArtifactContent, error) {
	return ReadArtifactWithContext(agyDir, sessionID, name, "", "")
}

func TestArtifactsHTMLPDFSVG(t *testing.T) {
	agyDir := t.TempDir()
	sid := "11111111-1111-1111-1111-111111111111"
	brain := filepath.Join(agyDir, "brain", sid)
	if err := os.MkdirAll(brain, 0o755); err != nil {
		t.Fatal(err)
	}

	htmlBody := "<!doctype html><html><head><title>经营对比报告</title></head><body><h1>Hi</h1></body></html>"
	pdfBody := "%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"
	svgBody := `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16"/></svg>`

	for name, body := range map[string]string{
		"report.html": htmlBody,
		"slides.pdf":  pdfBody,
		"chart.svg":   svgBody,
		"export.xlsx": "PK\x03\x04\x00\x00\xff",
	} {
		if err := os.WriteFile(filepath.Join(brain, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var reader ArtifactReader
	list := reader.List(agyDir, sid)
	byName := map[string]ArtifactInfo{}
	for _, a := range list {
		byName[a.Name] = a
	}

	htmlArt := byName["report.html"]
	if htmlArt.Kind != sessionproto.ArtifactHTML || htmlArt.Group != sessionproto.ArtifactGroupDocument || htmlArt.Preview != "经营对比报告" {
		t.Fatalf("unexpected html artifact: %+v", htmlArt)
	}
	pdfArt := byName["slides.pdf"]
	if pdfArt.Kind != sessionproto.ArtifactPDF || pdfArt.Group != sessionproto.ArtifactGroupDocument {
		t.Fatalf("unexpected pdf artifact: %+v", pdfArt)
	}
	svgArt := byName["chart.svg"]
	if svgArt.Kind != sessionproto.ArtifactSVG || svgArt.Group != sessionproto.ArtifactGroupImage || svgArt.Image == nil {
		t.Fatalf("unexpected svg artifact: %+v", svgArt)
	}
	xlsxArt := byName["export.xlsx"]
	if xlsxArt.Kind != sessionproto.ArtifactBinary || xlsxArt.Group != sessionproto.ArtifactGroupOther {
		t.Fatalf("unexpected xlsx artifact: %+v", xlsxArt)
	}

	// ReadArtifact 读取 HTML 正文，不读 PDF 正文
	htmlContent, err := ReadArtifact(agyDir, sid, "report.html")
	if err != nil || htmlContent.Kind != sessionproto.ArtifactHTML || htmlContent.Content != htmlBody {
		t.Fatalf("ReadArtifact(html) = %+v, %v", htmlContent, err)
	}
	pdfContent, err := ReadArtifact(agyDir, sid, "slides.pdf")
	if err != nil || pdfContent.Kind != sessionproto.ArtifactPDF || pdfContent.Content != "" {
		t.Fatalf("ReadArtifact(pdf) = %+v, %v", pdfContent, err)
	}

	// ReadSessionImage 支持读取 SVG 产物
	mediaType, b64, err := ReadSessionImage(agyDir, sid, svgArt.Image.Ref)
	if err != nil || mediaType != "image/svg+xml" {
		t.Fatalf("ReadSessionImage(svg) = %q, %v", mediaType, err)
	}
	decoded, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || string(decoded) != svgBody {
		t.Fatalf("svg payload mismatch: %q, %v", string(decoded), err)
	}
}

func TestReadArtifactMarkdownRewritesLinksAndImageVersionsAndCSV(t *testing.T) {
	agyDir := t.TempDir()
	cwd := t.TempDir()
	sid := "22222222-2222-2222-2222-222222222222"
	brain := filepath.Join(agyDir, "brain", sid)
	if err := os.MkdirAll(brain, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brain, "diag.svg"), []byte("<svg></svg>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, "shot.png"), []byte("\x89PNG\r\n\x1a\nxxxx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brain, "table.csv"), []byte("k,v\na,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	md := "# 报告\n![图](diag.svg)\n![截图](shot.png)\n详见 `src/app.go:18` 与 [源码](src/main.go:10-20)"
	if err := os.WriteFile(filepath.Join(brain, "report.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}

	var reader ArtifactReader
	byName := map[string]ArtifactInfo{}
	for _, a := range reader.List(agyDir, sid) {
		byName[a.Name] = a
	}
	if byName["table.csv"].Kind != sessionproto.ArtifactCSV || byName["table.csv"].Group != sessionproto.ArtifactGroupDocument {
		t.Fatalf("unexpected csv artifact: %+v", byName["table.csv"])
	}
	csvContent, err := ReadArtifactWithContext(agyDir, sid, "table.csv", cwd, "")
	if err != nil || csvContent.Kind != sessionproto.ArtifactCSV || csvContent.Content != "k,v\na,1\n" {
		t.Fatalf("ReadArtifact(csv) = %+v, %v", csvContent, err)
	}

	mdContent, err := ReadArtifactWithContext(agyDir, sid, "report.md", cwd, "")
	if err != nil {
		t.Fatalf("ReadArtifactWithContext(md): %v", err)
	}
	realBrain, _ := filepath.EvalSymlinks(brain)
	wantSVG := filepath.Join(realBrain, "diag.svg")
	wantPNG := filepath.Join(cwd, "shot.png")
	if mdContent.ImageVersions[wantSVG] == "" || mdContent.ImageVersions[wantPNG] == "" {
		t.Fatalf("missing image versions: %+v", mdContent.ImageVersions)
	}
	if wantSub := "![图](file://" + wantSVG + ")"; !containsString(mdContent.Content, wantSub) {
		t.Fatalf("missing rewritten brain svg %q in %q", wantSub, mdContent.Content)
	}
	if wantSub := "[`src/app.go:18`](file://" + cwd + "/src/app.go#L18)"; !containsString(mdContent.Content, wantSub) {
		t.Fatalf("missing rewritten backtick link %q in %q", wantSub, mdContent.Content)
	}
	if wantSub := "[源码](file://" + cwd + "/src/main.go#L10-L20)"; !containsString(mdContent.Content, wantSub) {
		t.Fatalf("missing rewritten range link %q in %q", wantSub, mdContent.Content)
	}
}

func containsString(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
