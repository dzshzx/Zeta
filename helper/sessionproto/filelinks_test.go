package sessionproto

import (
	"os"
	"strings"
	"testing"
)

func TestRewriteMarkdownFileLinks(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"[最新候选 ZIP](module/release/build.zip)", "[最新候选 ZIP](file:///work/p/module/release/build.zip)"},
		{"[包](./a.zip) [说明](../README.md#L3)", "[包](file:///work/p/a.zip) [说明](file:///work/p/../README.md#L3)"},
		{"[包](a%20b+c.zip)", "[包](file:///work/p/a%20b+c.zip)"},
		{"[包](<~/下载/a (1).zip> \"标题\")", "[包](<file:///home/u/%E4%B8%8B%E8%BD%BD/a%20%281%29.zip> \"标题\")"},
		{"[`a.zip`](/tmp/a(1).zip)", "[`a.zip`](file:///tmp/a%281%29.zip)"},
		{"`[示例](a.zip)`\n```\n[示例](a.zip)\n```\n[包](a.zip)", "`[示例](a.zip)`\n```\n[示例](a.zip)\n```\n[包](file:///work/p/a.zip)"},
	} {
		if got, _ := ParseMarkdownLinks(tc.src).Rewrite("/work/p", "/home/u", nil); got != tc.want {
			t.Errorf("改写 %q 得到 %q，期望 %q", tc.src, got, tc.want)
		}
	}
}

func TestMarkdownFileLinksSkipNonFiles(t *testing.T) {
	for _, src := range []string{
		"~~~md\n[示例](a.zip)\n~~~", "![图](a.png)", "\\[示例](a.zip)", "[网址](https://example.org/a.zip)", "[网址](//example.org/a.zip)",
		"[文件](file:///tmp/a.zip#L3)", "[会话](conversation://deadbeef)", "[跳转](#标题)", "[查询](?a=b)",
		"[链接](javascript:alert(1))", "[链接](intent:open)", "[链接](data:text/plain,a)", "[链接](a%0Ab.zip)",
	} {
		if got, _ := ParseMarkdownLinks(src).Rewrite("/work", "/home/u", map[string]bool{"deadbeef": true}); got != src {
			t.Errorf("误改 %q 为 %q", src, got)
		}
	}
	const src = "[文件](out/a.zip) [家目录](~/a.zip)"
	if got, _ := ParseMarkdownLinks(src).Rewrite("", "", nil); got != src {
		t.Errorf("缺少工作目录和家目录时误改为 %q", got)
	}
}

func TestMarkdownAttachmentSyntax(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"[包][pkg]\n\n[pkg]: release/a.zip", "[包](file:///w/release/a.zip)\n\n[pkg]: release/a.zip"},
		{"[包][]\n\n[包]: release/a.zip", "[包](file:///w/release/a.zip)\n\n[包]: release/a.zip"},
		{"[**包**](a\\(2\\).zip)", "[**包**](file:///w/a%282%29.zip)"},
		{"[包](out/a(1(2)).zip)", "[包](file:///w/out/a%281%282%29%29.zip)"},
		{"[包](out/100%25%20a%.zip)", "[包](file:///w/out/100%25%20a%25.zip)"},
		{"[包](out/100%.zip)", "[包](file:///w/out/100%25.zip)"},
		{"[包](out/a&amp;b.zip)", "[包](file:///w/out/a%26b.zip)"},
		{"[](out/a.zip)", "[a.zip](file:///w/out/a.zip)"},
		{"    [示例](out/a.zip)", "    [示例](out/a.zip)"},
		{"<!-- [示例](out/a.zip) -->", "<!-- [示例](out/a.zip) -->"},
	} {
		if got, _ := ParseMarkdownLinks(tc.src).Rewrite("/w", "", nil); got != tc.want {
			t.Errorf("%q 得到 %q，期望 %q", tc.src, got, tc.want)
		}
	}
}

func TestMarkdownSourcePositions(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"[main.go:52](/repo/main.go:52)", "[main.go:52](file:///repo/main.go#L52)"},
		{"[函数](lib/a.ts:14:8)", "[函数](file:///w/lib/a.ts#L14)"},
		{"[范围](lib/a.ts:14-28)", "[范围](file:///w/lib/a.ts#L14-L28)"},
		{"[说明](README.md:12)", "[说明](file:///w/README.md#L12)"},
		{"[原名](a.txt%3A12)", "[原名](file:///w/a.txt:12)"},
		{"[原名](file:///repo/a.txt:12)", "[原名](file:///repo/a.txt#L12)"},
		{"[原名](file:///repo/a.go#L10C4-L20C8)", "[原名](file:///repo/a.go#L10-L20)"},
		{"[倒序](file:///repo/a.go#L20-L10)", "[倒序](file:///repo/a.go#L20)"},
		{"[版本](out/release:2026)", "[版本](file:///w/out/release:2026)"},
		{"[行号](src/a.go#L10)", "[行号](file:///w/src/a.go#L10)"},
		{"[行范围](src/a.go#L10-L20)", "[行范围](file:///w/src/a.go#L10-L20)"},
		{"[网页](https://example.org:8080)", "[网页](https://example.org:8080)"},
		{"[电话](tel:123)", "[电话](tel:123)"},
	} {
		if got, _ := ParseMarkdownLinks(tc.src).Rewrite("/w", "", nil); got != tc.want {
			t.Errorf("改写 %q 得到 %q，期望 %q", tc.src, got, tc.want)
		}
	}
}

func TestParseFileURL(t *testing.T) {
	okCases := []struct {
		raw       string
		wantPath  string
		wantStart int
		wantEnd   int
	}{
		{"file:///repo/a.go", "/repo/a.go", 0, 0},
		{"file:///repo/a.go#L12", "/repo/a.go", 12, 12},
		{"file:///repo/a.go#L10-L20", "/repo/a.go", 10, 20},
		{"file:///repo/a.go#L10-20", "/repo/a.go", 10, 20},
		{"file:///repo/a.go#L10C4-L20C8", "/repo/a.go", 10, 20},
		{"file:///repo/a.go#L20-L10", "/repo/a.go", 20, 20},
		{"file:///repo/a.go#L0", "/repo/a.go", 0, 0},
		{"file:///repo/a.go:52", "/repo/a.go", 52, 52},
		{"file:///repo/a.go:52:8", "/repo/a.go", 52, 52},
		{"file:///repo/a.go:10-25", "/repo/a.go", 10, 25},
		{"file:///repo/a.txt%3A12", "/repo/a.txt:12", 0, 0},
		{"file://localhost/repo/a%20b.go#L5", "/repo/a b.go", 5, 5},
	}
	for _, tc := range okCases {
		got, ok := ParseFileURL(tc.raw)
		if !ok || got.Path != tc.wantPath || got.StartLine != tc.wantStart || got.EndLine != tc.wantEnd {
			t.Errorf("ParseFileURL(%q) = (%+v, %v), want ({%q %d %d}, true)", tc.raw, got, ok, tc.wantPath, tc.wantStart, tc.wantEnd)
		}
	}
	for _, bad := range []string{"", "https://example.com/a.go", "file://otherhost/a.go", "/abs/a.go"} {
		if got, ok := ParseFileURL(bad); ok {
			t.Errorf("ParseFileURL(%q) unexpectedly succeeded: %+v", bad, got)
		}
	}
}

func TestResolveCodeLinkAndBarePaths(t *testing.T) {
	codeOK := []struct {
		code string
		want string
	}{
		{"a.go:12", "file:///w/a.go#L12"},
		{"src/a.go:10-20", "file:///w/src/a.go#L10-L20"},
		{"src/a.go:10:4", "file:///w/src/a.go#L10"},
		{"/abs/a.go#L3-L9", "file:///abs/a.go#L3-L9"},
		{"~/notes.md:5", "file:///home/u/notes.md#L5"},
		{"helper/sessionproto/filelinks.go", "file:///w/helper/sessionproto/filelinks.go"},
		{"/abs/README.md", "file:///abs/README.md"},
		{"file:///abs/a.go:8", "file:///abs/a.go#L8"},
	}
	for _, tc := range codeOK {
		got, ok := ResolveCodeLink(tc.code, "/w", "/home/u")
		if !ok || got != tc.want {
			t.Errorf("ResolveCodeLink(%q) = (%q, %v), want (%q, true)", tc.code, got, ok, tc.want)
		}
	}
	codeReject := []string{
		"", "a.go", "fmt.Println", "c.cwd", "12:30", "127.0.0.1:8080", "example.com:8080",
		"github.com/dzshzx/Zeta/a.go", "https://example.com/a.go:12", "go test ./a.go:12",
		"note:1", "v1.2:3", "foo.unknownext:12",
	}
	for _, bad := range codeReject {
		if got, ok := ResolveCodeLink(bad, "/w", "/home/u"); ok {
			t.Errorf("ResolveCodeLink(%q) unexpectedly matched %q", bad, got)
		}
	}

	// RewriteFileLinks: 行内反引号、正文裸路径、本地音视频、跳过已有链接和代码块
	src := "修改了 `a.go:12` 和 src/b.ts:14:8（详见 /abs/c.kt#L10-L20），时间 12:30，地址 example.com:8080，词 note:1。\n" +
		"![音频](out/clip.mp3)\n" +
		"```go\n// a.go:99\n```\n" +
		"[已有](src/d.go:5)"
	want := "修改了 [`a.go:12`](file:///w/a.go#L12) 和 [src/b.ts:14:8](file:///w/src/b.ts#L14)（详见 [/abs/c.kt#L10-L20](file:///abs/c.kt#L10-L20)），时间 12:30，地址 example.com:8080，词 note:1。\n" +
		"![音频](file:///w/out/clip.mp3)\n" +
		"```go\n// a.go:99\n```\n" +
		"[已有](file:///w/src/d.go#L5)"
	if got := RewriteFileLinks(src, "/w", "/home/u"); got != want {
		t.Fatalf("RewriteFileLinks:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestRewriteArtifactMarkdown(t *testing.T) {
	statCounts := map[string]int{}
	stat := func(p string) (bool, string) {
		statCounts[p]++
		switch p {
		case "/brain/chart.svg":
			return true, "v-svg"
		case "/brain/notes.md", "/brain/embed.html":
			return true, ""
		case "/brain/step1.png":
			return true, "v-step1"
		case "/work/shot.png":
			return false, "v-png"
		}
		return false, ""
	}
	src := "![图](chart.svg)\n![图2](chart.svg)\n![工作区图](shot.png)\n[代码](src/main.go:42)\n[产物](notes.md:3)\n" +
		"参考 notes.md:7 与 <agent-embed src=\"embed.html\" title=\"交互\"></agent-embed>\n" +
		"````carousel\n![步骤1](step1.png)\n<!-- slide -->\n见 src/app.go:9\n````"
	got, versions := RewriteArtifactMarkdown(src, "/brain", "/work", "/home/u", stat)
	want := "![图](file:///brain/chart.svg)\n![图2](file:///brain/chart.svg)\n![工作区图](file:///work/shot.png)\n[代码](file:///work/src/main.go#L42)\n[产物](file:///brain/notes.md#L3)\n" +
		"参考 [notes.md:7](file:///brain/notes.md#L7) 与 <agent-embed src=\"file:///brain/embed.html\" title=\"交互\"></agent-embed>\n" +
		"````carousel\n![步骤1](file:///brain/step1.png)\n<!-- slide -->\n见 [src/app.go:9](file:///work/src/app.go#L9)\n````"
	if got != want {
		t.Fatalf("RewriteArtifactMarkdown content:\ngot:  %q\nwant: %q", got, want)
	}
	if versions["/brain/chart.svg"] != "v-svg" || versions["/work/shot.png"] != "v-png" || versions["/brain/step1.png"] != "v-step1" || len(versions) != 3 {
		t.Fatalf("RewriteArtifactMarkdown versions = %+v", versions)
	}
	for p, n := range statCounts {
		if n > 1 {
			t.Errorf("路径 %q 被重复 stat 了 %d 次", p, n)
		}
	}
}

func TestAgentEmbedTitleNotRewrittenAsBareFileRef(t *testing.T) {
	viz := "\uE200visualize\uE202{\"path\":\"charts/q1.html\",\"title\":\"see app.go:10\"}\uE201"
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "bare agent-embed without src",
			src:  `<agent-embed title="see app.go:10"> 与 main.go:20`,
			want: `<agent-embed title="see app.go:10"> 与 [main.go:20](file:///w/main.go#L20)`,
		},
		{
			name: "inline agent-embed with src and title",
			src:  `见 <agent-embed src="embed.html" title="see app.go:10"></agent-embed> 与 main.go:20`,
			want: `见 <agent-embed src="file:///w/embed.html" title="see app.go:10"></agent-embed> 与 [main.go:20](file:///w/main.go#L20)`,
		},
		{
			name: "unspaced attributes falling back to text node",
			src:  `见 <agent-embed src="embed.html"title="see app.go:10"></agent-embed> 与 main.go:20`,
			want: `见 <agent-embed src="file:///w/embed.html" title="see app.go:10"></agent-embed> 与 [main.go:20](file:///w/main.go#L20)`,
		},
		{
			name: "malformed unspaced agent-embed without src",
			src:  `见 <agent-embed id="1"title="see app.go:10"> 与 main.go:20`,
			want: `见 <agent-embed id="1"title="see app.go:10"> 与 [main.go:20](file:///w/main.go#L20)`,
		},
		{
			name: "visualize marker with bare ref and markdown in title",
			src:  `见 ` + viz + ` 与 main.go:20`,
			want: `见 <agent-embed src="file:///w/charts/q1.html" title="see app.go:10" fragment="true"></agent-embed> 与 [main.go:20](file:///w/main.go#L20)`,
		},
		{
			name: "visualize marker with markdown link in title",
			src:  "\uE200visualize\uE202{\"path\":\"charts/q1.html\",\"title\":\"see [x](a.go:10)\"}\uE201",
			want: "<agent-embed src=\"file:///w/charts/q1.html\" title=\"see [x](a.go:10)\" fragment=\"true\"></agent-embed>",
		},
		{
			name: "inside carousel slide",
			src:  "````carousel\n<agent-embed title=\"see app.go:10\">\n<!-- slide -->\n见 main.go:20\n````",
			want: "````carousel\n<agent-embed title=\"see app.go:10\">\n<!-- slide -->\n见 [main.go:20](file:///w/main.go#L20)\n````",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RewriteFileLinks(tc.src, "/w", "/home/u"); got != tc.want {
				t.Errorf("RewriteFileLinks:\ngot:  %q\nwant: %q", got, tc.want)
			}
			if got, _ := ParseMarkdownLinks(tc.src).Rewrite("/w", "/home/u", nil); got != tc.want {
				t.Errorf("MarkdownLinks.Rewrite:\ngot:  %q\nwant: %q", got, tc.want)
			}
			if got, _ := RewriteArtifactMarkdown(tc.src, "/w", "", "/home/u", nil); got != tc.want {
				t.Errorf("RewriteArtifactMarkdown:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}

func TestMediaImageReferenceAndTitleEdgeCasesAndCarouselLinks(t *testing.T) {
	// 引用式媒体图带 &（此前 rawImageLabel 回退转义后切片越界 panic）
	refSrc := "![A & B & C][ref]\n\n[ref]: out/clip.mp3"
	wantRef := "![A & B & C](file:///w/out/clip.mp3)\n\n[ref]: out/clip.mp3"
	if got := RewriteFileLinks(refSrc, "/w", ""); got != wantRef {
		t.Fatalf("reference media:\ngot:  %q\nwant: %q", got, wantRef)
	}

	// 内联媒体图 title 内含 ](（此前 LastIndex 截断破坏标题）
	titleSrc := `![alt](out/clip.mp3 "see ]( here")`
	wantTitle := `![alt](file:///w/out/clip.mp3 "see ]( here")`
	if got := RewriteFileLinks(titleSrc, "/w", ""); got != wantTitle {
		t.Fatalf("media with ]( in title:\ngot:  %q\nwant: %q", got, wantTitle)
	}

	// 聊天正文中的 carousel 块：改写每页图片与代码链接，不误改嵌套代码围栏
	carSrc := "````carousel\n![预览](out/a.png)\n<!-- slide -->\n```go\n// a.go:1\n```\n详见 a.go:12\n````"
	wantCar := "````carousel\n![预览](file:///w/out/a.png)\n<!-- slide -->\n```go\n// a.go:1\n```\n详见 [a.go:12](file:///w/a.go#L12)\n````"
	if got := RewriteFileLinks(carSrc, "/w", ""); got != wantCar {
		t.Fatalf("carousel RewriteFileLinks:\ngot:  %q\nwant: %q", got, wantCar)
	}
	if got, _ := ParseMarkdownLinks(carSrc).Rewrite("/w", "", nil); got != wantCar {
		t.Fatalf("carousel MarkdownLinks.Rewrite:\ngot:  %q\nwant: %q", got, wantCar)
	}
}

func TestRepeatedFileReferenceSize(t *testing.T) {
	for _, def := range []string{"a.zip \"" + strings.Repeat("X", 4096) + "\"", strings.Repeat("x", 4096) + ".zip"} {
		src := strings.Repeat("[包][p] ", 128) + "[其他](b.zip)\n\n[p]: " + def
		got, _ := ParseMarkdownLinks(src).Rewrite("/w", "", nil)
		if !strings.Contains(got, "[其他](file:///w/b.zip)") || !strings.Contains(got, "[包](file:///w/") {
			t.Error("普通文件链接或最初的引用丢失")
		}
		if len(got) > len(src)*16 {
			t.Errorf("重复引用将 %d 字节正文展开为 %d 字节", len(src), len(got))
		}
	}
}

func TestMarkdownParentAfterSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root+"/releases/v1", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+"/releases/v1", root+"/current"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/a.png", "/releases/a.png"} {
		if err := os.WriteFile(root+name, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dest := range []string{"current/../a.png", root + "/current/../a.png", "~/current/../a.png"} {
		p := ResolveMarkdownImagePath(dest, root, root)
		data, err := os.ReadFile(p)
		if err != nil || string(data) != "/releases/a.png" {
			t.Errorf("%q 读到 %s，错误 %v", dest, data, err)
		}
		got, _ := ParseMarkdownLinks("[图]("+dest+")").Rewrite(root, root, nil)
		if got != "[图](file://"+root+"/current/../a.png)" {
			t.Errorf("复制路径被修改：%s", got)
		}
	}
}

func TestBarePathNotCutFromLongerPath(t *testing.T) {
	for _, src := range []string{
		"src/组件/index.ts:12", "src/组件v2/a.go:12", `C:\a\b.go:12`, `src/\_foo.py:12`,
	} {
		if got := rewriteBareFileRefs(src, "/w", "/h"); got != src {
			t.Errorf("%q 被切开改写成 %q", src, got)
		}
	}
	if got, want := rewriteBareFileRefs("见src/a.go:12", "/w", "/h"), "见[src/a.go:12](file:///w/src/a.go#L12)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
