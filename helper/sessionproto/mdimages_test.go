package sessionproto

import (
	"slices"
	"strings"
	"testing"
)

func TestSplitMarkdownImages(t *testing.T) {
	flatten := func(m *MarkdownImages) [][]string {
		if m == nil {
			return nil
		}
		out := make([][]string, len(m.Groups))
		for i, g := range m.Groups {
			row := make([]string, len(g))
			for j, im := range g {
				switch im.Kind {
				case AnswerImageInline:
					row[j] = "inline"
				case AnswerImageRemote:
					row[j] = im.URL
				default:
					row[j] = im.Path
				}
			}
			out[i] = row
		}
		return out
	}

	cases := []struct {
		name, text, cwd, home string
		wantNil               bool
		wantText              string
		wantGroups            [][]string
	}{
		{
			name:       "连续两张图合为一组",
			text:       "样图出来了：\n\n![区域汇总样图](/tmp/p/page-0.png)\n\n![蚌马区域样图](/tmp/p/page-4.png)\n",
			cwd:        "/w",
			wantText:   "样图出来了：",
			wantGroups: [][]string{{"/tmp/p/page-0.png", "/tmp/p/page-4.png"}},
		},
		{
			name:       "相对路径、家目录未展开与 file://",
			text:       "![a](out/a.png) ![b](./b.JPG) ![c](~/c.webp) ![d](file:///x/d%20e.png)",
			cwd:        "/w/",
			wantText:   "",
			wantGroups: [][]string{{"/w/out/a.png", "/w/b.JPG", "~/c.webp", "/x/d e.png"}},
		},
		{
			name:       "提供 home 时展开 ~/",
			text:       "改好了：\n\n![](~/out.png)\n\n完成。",
			cwd:        "/workspace/demo",
			home:       "/home/zeta",
			wantText:   "改好了：\n\n\n\n完成。",
			wantGroups: [][]string{{"/home/zeta/out.png"}},
		},
		{
			name:       "被正文隔开的另起一组",
			text:       "前\n![a](/a.png)\n中间\n![b](/b.png)",
			cwd:        "/w",
			wantText:   "前\n\n中间",
			wantGroups: [][]string{{"/a.png"}, {"/b.png"}},
		},
		{
			name:       "重复的只显示一次且不打断连续组",
			text:       "![](/tmp/a.png)\n![](/tmp/a.png)\n![](/tmp/b.png)\n```\n![](/tmp/code.png)\n```\n![](/tmp/c.png)",
			cwd:        "/w",
			wantText:   "\n\n\n```\n![](/tmp/code.png)\n```",
			wantGroups: [][]string{{"/tmp/a.png", "/tmp/b.png"}, {"/tmp/c.png"}},
		},
		{
			name:       "网址和 data:image",
			text:       "![x](HTTPS://example.com/x.png \"标题\") ![y](data:image/png;base64,aGk=)",
			cwd:        "/w",
			wantText:   "",
			wantGroups: [][]string{{"https://example.com/x.png", "inline"}},
		},
		{
			name:    "代码块、非图片扩展名、非法协议和普通链接返回 nil",
			text:    "```\n![code](/c.png)\n```\n![doc](/a.pdf) ![ftp](ftp://h/a.png) [链接](/a.png) ![bad](data:image/png;base64,!!!)",
			cwd:     "/w",
			wantNil: true,
		},
		{
			name:       "无 cwd 时不认相对路径",
			text:       "![a](a.png) ![b](/b.png)",
			cwd:        "",
			wantText:   "![a](a.png)",
			wantGroups: [][]string{{"/b.png"}},
		},
	}
	for _, tc := range cases {
		got := SplitMarkdownImages(tc.text, tc.cwd, tc.home)
		if tc.wantNil {
			if got != nil {
				t.Errorf("%s：预期 nil，得到 %+v", tc.name, got)
			}
			continue
		}
		if got == nil {
			t.Fatalf("%s：预期非 nil", tc.name)
		}
		if got.Text != tc.wantText || !slices.EqualFunc(flatten(got), tc.wantGroups, slices.Equal) {
			t.Errorf("%s：正文 %q（要 %q），图 %q（要 %q）", tc.name, got.Text, tc.wantText, flatten(got), tc.wantGroups)
		}
	}

	var many strings.Builder
	for i := range MaxAnswerImages + 2 {
		many.WriteString("![p](/" + strings.Repeat("x", i+1) + ".png)\n")
	}
	got := SplitMarkdownImages(many.String(), "/w", "")
	if got == nil || len(got.FilePaths()) != MaxAnswerImages || strings.Count(got.Text, "![p]") != 2 {
		t.Fatalf("超上限处理不对：got=%+v", got)
	}
}

func TestMarkdownImagesApplyVersions(t *testing.T) {
	m := SplitMarkdownImages("![a](/tmp/a.png) ![b](https://example.com/b.png)", "/w", "")
	if m == nil {
		t.Fatal("预期拆出图片")
	}
	if !slices.Equal(m.FilePaths(), []string{"/tmp/a.png"}) {
		t.Fatalf("FilePaths = %v", m.FilePaths())
	}
	v := FormatFileVersion(1700000000000000000, 1234)
	if v != "cwyvpelgpse8-ya" { // Android 的 FileImage 按同一格式拼，ChatItemJsonTest 用同一组数
		t.Fatalf("FormatFileVersion = %q", v)
	}
	if !m.ApplyVersions(map[string]string{"/tmp/a.png": v}) {
		t.Fatal("首次 ApplyVersions 应返回 true")
	}
	if m.Groups[0][0].Version != v || m.Groups[0][1].Version != "" {
		t.Fatalf("版本写入不对：%+v", m.Groups[0])
	}
	if m.ApplyVersions(map[string]string{"/tmp/a.png": v}) {
		t.Fatal("相同版本不应报告变化")
	}
}

func TestMarkdownImageTargets(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"![图](<out/a b(1).png>)", "/w/out/a b(1).png"},
		{"![图](out/a(1).png)", "/w/out/a(1).png"},
		{"![图](out/%E5%9B%BE%23a+b.png#v)", "/w/out/图#a+b.png"},
		{"![图](file://localhost/tmp/a.png?v=1)", "/tmp/a.png"},
		{"![图][x]\n\n[x]: out/s.png", "/w/out/s.png"},
		{"![图](./out//./a.png) ![重复](out/a.png)", "/w/out/a.png"},
	} {
		m := SplitMarkdownImages(tc.src, "/w", "")
		if !slices.Equal(m.FilePaths(), []string{tc.want}) || len(m.Groups) != 1 || len(m.Groups[0]) != 1 {
			t.Errorf("%q 得到 %+v，期望只有 %q", tc.src, m, tc.want)
		}
	}
}

func TestMarkdownImageExamplesAreNotLoaded(t *testing.T) {
	for _, src := range []string{
		"`![示例](out/a.png)`", "    ![示例](out/a.png)", "\\![示例](out/a.png)",
		"<!-- ![示例](out/a.png) -->", "![图](//example.org/a.png)", "![图](data:demo.png)",
		"![图](file://server/tmp/a.png)", "![图](out/%0Aa.png)",
	} {
		if m := SplitMarkdownImages(src, "/w", ""); m != nil {
			t.Errorf("%q 被误解析为 %+v", src, m)
		}
	}
}

func TestMarkdownLinkedImageKeepsClickableLabel(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"[![预览](out/a.png)](out/pkg.zip)", "[预览](file:///w/out/pkg.zip)"},
		{"[![](out/a.png)](out/pkg.zip)", "[pkg.zip](file:///w/out/pkg.zip)"},
		{"[![](out/a.png)](https://example.org/pkg)", "[example.org](https://example.org/pkg)"},
		{"[下载 ![](out/a.png)](https://example.org/pkg)", "[下载 ](https://example.org/pkg)"},
		{"[![](out/a.png)![](out/a.png)](https://example.org/pkg)", "[example.org](https://example.org/pkg)"},
		{"[![**预览**](out/a.png)](out/pkg.zip)", "[预览](file:///w/out/pkg.zip)"},
		{"[![[内链](other.zip)](out/a.png)](out/pkg.zip)", "[pkg.zip](file:///w/out/pkg.zip)"},
		{"[![预览](out/a.png)](https://example.org)", "[预览](https://example.org)"},
	} {
		m := SplitMarkdownImages(tc.src, "/w", "")
		if m == nil {
			t.Fatalf("未拆出图片：%s", tc.src)
		}
		got, _ := ParseMarkdownLinks(m.Text).Rewrite("/w", "", nil)
		if !slices.Equal(m.FilePaths(), []string{"/w/out/a.png"}) || got != tc.want {
			t.Errorf("%q 拆图后为 %+v，期望正文 %q", tc.src, m, tc.want)
		}
	}
}
