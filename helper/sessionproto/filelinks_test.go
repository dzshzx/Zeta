package sessionproto

import (
	"os"
	"strings"
	"testing"
)

func TestRewriteMarkdownFileLinks(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"[最新候选 ZIP](module/release/build.zip)", "[最新候选 ZIP](file:///work/p/module/release/build.zip)"},
		{"[包](./a.zip) [说明](../README.md#L3)", "[包](file:///work/p/a.zip) [说明](file:///work/p/../README.md)"},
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
		{"[main.go:52](/repo/main.go:52)", "[main.go:52](file:///repo/main.go)"},
		{"[函数](lib/a.ts:14:8)", "[函数](file:///w/lib/a.ts)"},
		{"[说明](README.md:12)", "[说明](file:///w/README.md)"},
		{"[原名](a.txt%3A12)", "[原名](file:///w/a.txt:12)"},
		{"[原名](file:///repo/a.txt:12)", "[原名](file:///repo/a.txt:12)"},
		{"[版本](out/release:2026)", "[版本](file:///w/out/release:2026)"},
		{"[行号](src/a.go#L10)", "[行号](file:///w/src/a.go)"},
		{"[网页](https://example.org:8080)", "[网页](https://example.org:8080)"},
		{"[电话](tel:123)", "[电话](tel:123)"},
	} {
		if got, _ := ParseMarkdownLinks(tc.src).Rewrite("/w", "", nil); got != tc.want {
			t.Errorf("改写 %q 得到 %q，期望 %q", tc.src, got, tc.want)
		}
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
