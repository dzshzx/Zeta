package transcript

import (
	"slices"
	"testing"
)

// 附件行的写法是和 Claude Code 约定的：复制进来的文件写路径，引用的写成 @"路径"；读记录时照样拆回来。
func TestAttachedFileHeaders(t *testing.T) {
	for _, c := range []struct {
		files []string
		text  string
		want  string
	}{
		{nil, "看看", "看看"},
		{[]string{"/c/a b.png"}, "看看", "[Attached file: /c/a b.png]\n\n看看"},
		{[]string{"@/w/a b.go", "@/w/src/"}, "看看", "[Attached file: @\"/w/a b.go\"]\n[Attached folder: @\"/w/src\"]\n\n看看"},
		{[]string{"@/"}, "", "[Attached folder: @\"/\"]"},
	} {
		got := WithAttachedFiles(c.text, c.files)
		if got != c.want {
			t.Errorf("%q：%q，要 %q", c.files, got, c.want)
		}
		if files, text := splitAttachedFiles(got); !slices.Equal(files, c.files) || text != c.text {
			t.Errorf("%q 拆回来是 %q、%q", got, files, text)
		}
	}
}
