package sessionproto

import (
	"slices"
	"strings"
	"testing"
)

func TestWebEmbedsAndCDNAllowlist(t *testing.T) {
	viz := "\uE200visualize\uE202{\"path\":\"charts/q1.html\",\"title\":\"Q1 趋势\"}\uE201"
	e, ok := ParseVisualizeMarker(viz)
	if !ok || e.Path != "charts/q1.html" || e.Title != "Q1 趋势" || !e.Fragment {
		t.Fatalf("ParseVisualizeMarker = %+v, %v", e, ok)
	}

	tag := `<agent-embed src="file:///tmp/demo.html" title="Demo &amp; Chart" fragment="true"></agent-embed>`
	e2, ok := ParseAgentEmbedTag(tag)
	if !ok || e2.Path != "file:///tmp/demo.html" || e2.Title != "Demo & Chart" || !e2.Fragment {
		t.Fatalf("ParseAgentEmbedTag = %+v, %v", e2, ok)
	}

	src := "结果如下：\n" + viz + "\n`<agent-embed src=\"in-code.html\"></agent-embed>`\n```\n" + viz + "\n```\n<agent-embed src=\"~/dash.html\" />\n<agent-embed src=\"charts/multi.html\"\n title=\"多行\">\n</agent-embed>"
	got := NormalizeWebEmbeds(src, "/w", "/home/u")
	want := "结果如下：\n<agent-embed src=\"file:///w/charts/q1.html\" title=\"Q1 趋势\" fragment=\"true\"></agent-embed>\n" +
		"`<agent-embed src=\"in-code.html\"></agent-embed>`\n```\n" + viz + "\n```\n" +
		"<agent-embed src=\"file:///home/u/dash.html\"></agent-embed>\n" +
		"<agent-embed src=\"file:///w/charts/multi.html\" title=\"多行\"></agent-embed>"
	if got != want {
		t.Fatalf("NormalizeWebEmbeds:\ngot:  %q\nwant: %q", got, want)
	}

	// TurnPreviewText 剥离原始标记，保留 title
	if preview := TurnPreviewText("已完成 "+viz+" 请查看", 140); preview != "已完成 Q1 趋势 请查看" {
		t.Fatalf("TurnPreviewText = %q", preview)
	}
	if preview := TurnPreviewText(`结果 <agent-embed src="file:///a.html"></agent-embed> 就绪`, 140); preview != "结果 就绪" {
		t.Fatalf("TurnPreviewText(agent-embed) = %q", preview)
	}

	// WrapHTMLFragment
	full := "<!DOCTYPE html><html><body>hi</body></html>"
	if WrapHTMLFragment(full, true) != full {
		t.Fatal("full HTML should not be wrapped")
	}
	xmlHTML := "<?xml version=\"1.0\"?><!-- note --><html><body>hi</body></html>"
	if WrapHTMLFragment(xmlHTML, false) != xmlHTML {
		t.Fatal("xml+html document should not be wrapped")
	}
	scriptFragment := `<div><script>const s = "<html>";</script></div>`
	if got := WrapHTMLFragment(scriptFragment, true); got == scriptFragment || !strings.Contains(got, "<!doctype html>") {
		t.Fatalf("fragment containing <html> string in script must be wrapped: %q", got)
	}
	customTagFragment := `<html-widget>chart</html-widget>`
	if got := WrapHTMLFragment(customTagFragment, true); got == customTagFragment || !strings.Contains(got, "<!doctype html>") {
		t.Fatalf("custom <html-widget> fragment must be wrapped: %q", got)
	}
	wrappedLight := WrapHTMLFragment("<div>chart</div>", false)
	wrappedDark := WrapHTMLFragment("<div>chart</div>", true)
	if !strings.Contains(wrappedLight, "color-scheme:light") || !strings.Contains(wrappedLight, "<div>chart</div>") {
		t.Fatalf("unexpected light wrapper: %s", wrappedLight)
	}
	if !strings.Contains(wrappedDark, "color-scheme:dark") || !strings.Contains(wrappedDark, "<div>chart</div>") {
		t.Fatalf("unexpected dark wrapper: %s", wrappedDark)
	}

	// CDN allowlist
	for _, u := range []string{
		"https://cdn.jsdelivr.net/npm/chart.js",
		"https://cdnjs.cloudflare.com/ajax/libs/d3/7.9.0/d3.min.js",
		"https://unpkg.com/echarts/dist/echarts.min.js",
		"https://www.gstatic.com/charts/loader.js",
		"https://fonts.googleapis.com/css2?family=Inter",
		"https://fonts.gstatic.com/s/inter/v1/font.woff2",
		"https://CDN.JSDELIVR.NET:443/npm/foo.js",
	} {
		if !IsAllowedPreviewCDN(u) {
			t.Errorf("IsAllowedPreviewCDN(%q) = false, want true", u)
		}
	}
	for _, u := range []string{
		"http://cdn.jsdelivr.net/npm/chart.js",
		"https://evil.cdn.jsdelivr.net/a.js",
		"https://cdn.jsdelivr.net.evil.com/a.js",
		"https://cdn.jsdelivr.net:8443/a.js",
		"https://user@cdn.jsdelivr.net/a.js",
		"https://example.com/a.js",
		"javascript:alert(1)",
	} {
		if IsAllowedPreviewCDN(u) {
			t.Errorf("IsAllowedPreviewCDN(%q) = true, want false", u)
		}
	}
}

func TestSplitCarouselSlides(t *testing.T) {
	body := "![图1](/a.png)\n<!-- slide -->\n```html\n<!-- slide -->\n<div>not a split</div>\n```\n<!-- slide -->\n~~~md\n<!-- slide -->\n~~~\n\n<!-- slide -->\n   \n"
	got := SplitCarouselSlides(body)
	want := []string{
		"![图1](/a.png)",
		"```html\n<!-- slide -->\n<div>not a split</div>\n```",
		"~~~md\n<!-- slide -->\n~~~",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("SplitCarouselSlides:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestContainsASCIIFoldAndTransformOutsideCode(t *testing.T) {
	if !containsASCIIFold("AbC<AgEnT-EmBeD>", "<agent-embed") || containsASCIIFold("<agent-embe", "<agent-embed") {
		t.Fatal("containsASCIIFold prefix/case check failed")
	}
	if !containsASCIIFold("CaRoUsEl", "carousel") || containsASCIIFold("carouse", "carousel") {
		t.Fatal("containsASCIIFold letter-start check failed")
	}
	if !containsASCIIFold("", "") || containsASCIIFold("", "a") {
		t.Fatal("containsASCIIFold empty edge check failed")
	}

	src := "a\r\n`x`\r\n```go\r\na\r\n```\r\n``` `backtick`\r\na\r\n~~~\r\na\r\n~~~\r\na\r\n"
	got := TransformOutsideCode(src, func(s string) string {
		return strings.ReplaceAll(s, "a", "A")
	})
	want := "A\r\n`x`\r\n```go\r\na\r\n```\r\n``` `backtick`\r\nA\r\n~~~\r\na\r\n~~~\r\nA\r\n"
	if got != want {
		t.Fatalf("TransformOutsideCode:\ngot:  %q\nwant: %q", got, want)
	}
}
