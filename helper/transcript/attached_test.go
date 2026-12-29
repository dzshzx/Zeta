package transcript

import (
	"reflect"
	"slices"
	"testing"
)

// 附件行的写法约定：复制进来的文件写路径，引用文件写 @路径，文件夹写 [Attached folder: 路径]；
// 合法双引号路径无损往返，旧记录里的 @"路径" 也能照旧拆回。
func TestAttachedFileHeaders(t *testing.T) {
	for _, c := range []struct {
		files []string
		text  string
		want  string
	}{
		{nil, "看看", "看看"},
		{[]string{"/c/a b.png"}, "看看", "[Attached file: /c/a b.png]\n\n看看"},
		{[]string{"@/w/a b.go", "@/w/src/"}, "看看", "[Attached file: @/w/a b.go]\n[Attached folder: /w/src]\n\n看看"},
		{[]string{`/c/a "1".png`, `@/w/b "2".go`, `@/w/d "3"/`}, "引号", "[Attached file: /c/a \"1\".png]\n[Attached file: @/w/b \"2\".go]\n[Attached folder: /w/d \"3\"]\n\n引号"},
		{[]string{"@/"}, "", "[Attached folder: /]"},
	} {
		got := WithAttachedFiles(c.text, c.files)
		if got != c.want {
			t.Errorf("%q：%q，要 %q", c.files, got, c.want)
		}
		if files, text := splitAttachedFiles(got); !slices.Equal(files, c.files) || text != c.text {
			t.Errorf("%q 拆回来是 %q、%q", got, files, text)
		}
	}

	legacy := "[Attached file: @\"/work/b c.md\"]\n[Attached folder: @\"/work/dir\"]\n\n历史消息"
	gotFiles, gotText := splitAttachedFiles(legacy)
	if !slices.Equal(gotFiles, []string{"@/work/b c.md", "@/work/dir/"}) || gotText != "历史消息" {
		t.Fatalf("旧格式兼容拆解错误：files=%q text=%q", gotFiles, gotText)
	}
}

func TestReconcileUserImagesHandlesFileOnlyAndMixedHeic(t *testing.T) {
	// 1. 纯文件路径发图（未落内联/会话图）：补成 file 种类图片项
	gotOnly := ReconcileUserImages(nil, []string{"/c/a.png", "/c/doc.pdf", "@/w/ref.png", "/c/b.heic"})
	wantOnly := []Image{
		{Kind: "file", Path: "/c/a.png", Original: "/c/a.png"},
		{Kind: "file", Path: "/c/b.heic", Original: "/c/b.heic"},
	}
	if !reflect.DeepEqual(gotOnly, wantOnly) {
		t.Fatalf("纯文件补图 = %+v, want %+v", gotOnly, wantOnly)
	}

	// 2. Codex 跳过 .heic 时：2 张会话图与 [a.png, b.heic, c.jpg] 对位不移位
	gotMixed := ReconcileUserImages(
		[]Image{{Kind: "session", Ref: "0"}, {Kind: "session", Ref: "1"}},
		[]string{"/c/a.png", "/c/b.heic", "/c/c.jpg"},
	)
	wantMixed := []Image{
		{Kind: "session", Ref: "0", Original: "/c/a.png"},
		{Kind: "file", Path: "/c/b.heic", Original: "/c/b.heic"},
		{Kind: "session", Ref: "1", Original: "/c/c.jpg"},
	}
	if !reflect.DeepEqual(gotMixed, wantMixed) {
		t.Fatalf("混合 .heic 补图 = %+v, want %+v", gotMixed, wantMixed)
	}

	gotHeif := ReconcileUserImages(
		[]Image{{Kind: "session", Ref: "0"}, {Kind: "session", Ref: "1"}},
		[]string{"/c/a.png", "/c/b.heif", "/c/c.jpg"},
	)
	wantHeif := []Image{
		{Kind: "session", Ref: "0", Original: "/c/a.png"},
		{Kind: "file", Path: "/c/b.heif", Original: "/c/b.heif"},
		{Kind: "session", Ref: "1", Original: "/c/c.jpg"},
	}
	if !reflect.DeepEqual(gotHeif, wantHeif) {
		t.Fatalf("混合 .heif 补图 = %+v, want %+v", gotHeif, wantHeif)
	}
}
