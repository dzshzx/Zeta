package sessionproto

import (
	"strings"
	"testing"
)

func TestTurnPreviewText(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		limit int
		want  string
	}{
		{
			name:  "strip markdown",
			in:    "### 修复完成\n\n- 修改了 **[notify.go](file:///a/notify.go)** 的 `Alert`\n> 已验证通过\n```go\nfmt.Println()\n```\n---\n![截图](a.png) 全部就绪",
			limit: 140,
			want:  "修复完成 修改了 notify.go 的 Alert 已验证通过 fmt.Println() 截图 全部就绪",
		},
		{
			name:  "truncate with ellipsis",
			in:    strings.Repeat("测", 12),
			limit: 10,
			want:  strings.Repeat("测", 9) + "…",
		},
		{
			name:  "only fence and dividers",
			in:    "```\n---\n   \n```",
			limit: 140,
			want:  "",
		},
		{
			name:  "exact limit not clipped",
			in:    "12345",
			limit: 5,
			want:  "12345",
		},
		{
			name:  "limit one",
			in:    "你好",
			limit: 1,
			want:  "…",
		},
		{
			name:  "ordered list and long multiline early stop",
			in:    "12. 第一项\n3) 第二项\n" + strings.Repeat("后续行内容\n", 500),
			limit: 12,
			want:  "第一项 第二项 后续行…",
		},
		{
			name:  "nested quote with heading and list",
			in:    "> ### 结论\n> - 第一项\n> > 细节",
			limit: 140,
			want:  "结论 第一项 细节",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TurnPreviewText(tc.in, tc.limit); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
