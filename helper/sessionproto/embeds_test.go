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
}

func TestStripIncompleteEmbedTail(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "plain_text_fast_path",
			src:  "普通流式回复第一行\n第二行正常内容",
			want: "普通流式回复第一行\n第二行正常内容",
		},
		{
			name: "mixed_case_unclosed_embed_stripped",
			src:  "前文\n<AGENT-EMBED src=\"demo.html\"",
			want: "前文\n",
		},
		{
			name: "mixed_case_closed_embed_preserved",
			src:  "前文 <Agent-Embed src=\"demo.html\"></AGENT-EMBED>",
			want: "前文 <Agent-Embed src=\"demo.html\"></AGENT-EMBED>",
		},
		{
			name: "closed_then_unclosed_embed",
			src:  "<agent-embed src=\"a.html\" /> 后缀 <agent-embed src=\"b",
			want: "<agent-embed src=\"a.html\" /> 后缀 ",
		},
		{
			name: "visualize_closed_preserved",
			src:  "完成 \uE200visualize\uE202{\"path\":\"a.html\"}\uE201",
			want: "完成 \uE200visualize\uE202{\"path\":\"a.html\"}\uE201",
		},
		{
			name: "visualize_unclosed_stripped",
			src:  "生成中 \uE200visualize\uE202{\"path\":\"a",
			want: "生成中 ",
		},
		{
			name: "short_tilde_run_is_not_a_fence",
			src:  "~/reports/demo 已生成\n~~旧版~~\n<agent-embed src=\"demo",
			want: "~/reports/demo 已生成\n~~旧版~~\n",
		},
		{
			name: "unclosed_embed_inside_code_kept",
			src:  "~~~html\n~~~\n`<agent-embed src=\"a`\n```html\n<agent-embed src=\"b",
			want: "~~~html\n~~~\n`<agent-embed src=\"a`\n```html\n<agent-embed src=\"b",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StripIncompleteEmbedTail(tc.src); got != tc.want {
				t.Fatalf("StripIncompleteEmbedTail(%q) = %q, want %q", tc.src, got, tc.want)
			}
		})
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
	if !ContainsASCIIFold("AbC<AgEnT-EmBeD>", "<agent-embed") || ContainsASCIIFold("<agent-embe", "<agent-embed") {
		t.Fatal("ContainsASCIIFold prefix/case check failed")
	}
	if !ContainsASCIIFold("CaRoUsEl", "carousel") || ContainsASCIIFold("carouse", "carousel") {
		t.Fatal("ContainsASCIIFold letter-start check failed")
	}
	if !ContainsASCIIFold("", "") || ContainsASCIIFold("", "a") {
		t.Fatal("ContainsASCIIFold empty edge check failed")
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

func TestStripIncompleteEmbedTailKeepsTextAfterUnclosedTag(t *testing.T) {
	for src, want := range map[string]string{
		`a <agent-embed src="a.html`:               "a ",
		`a <agent-embed src="a.html"></agent-`:     "a ",
		"a <agent-embed src=\"a.html\">\n\n接着写的正文": "a <agent-embed src=\"a.html\">\n\n接着写的正文",
	} {
		if got := StripIncompleteEmbedTail(src); got != want {
			t.Errorf("%q → %q, want %q", src, got, want)
		}
	}
}
