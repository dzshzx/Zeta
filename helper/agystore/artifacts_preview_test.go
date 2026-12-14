package agystore

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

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
