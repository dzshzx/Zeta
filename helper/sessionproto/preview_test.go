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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TurnPreviewText(tc.in, tc.limit); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
