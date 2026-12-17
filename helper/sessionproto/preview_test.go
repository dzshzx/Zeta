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
			name:  "number ending a sentence is not a list marker",
			in:    "结果是\n2026.\n3)",
			limit: 140,
			want:  "结果是 2026. 3)",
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

func TestThinkingPreviewLineChineseAndMarkers(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty and markers only",
			in:   "  \n> ---\n# \n- \n* \n+ \n1. \n1) \n**  **\n===\n}\n……\n：",
			want: "",
		},
		{
			name: "nested quote list heading and inline markdown",
			in:   "> - ### **先检查** `[ChatItems.kt](file:///a)` 和 `work.go` 的折叠区",
			want: "先检查 ChatItems.kt 和 work.go 的折叠区",
		},
		{
			name: "skip multiple short trailing bullets to find substantive Chinese line",
			in:   "先核对双端折叠卡片的渲染逻辑，确保工具组不被切碎。\n要看：\n- work.go\n- preview.go\n}",
			want: "先核对双端折叠卡片的渲染逻辑，确保工具组不被切碎。",
		},
		{
			name: "chinese multi-sentence keeps latest substantive sentence",
			in:   "先核对模型。接下来开始补充对应的单元测试与双端验证用例。",
			want: "接下来开始补充对应的单元测试与双端验证用例。",
		},
		{
			name: "chinese short trailing fragment falls back to previous sentence",
			in:   "先核对工作组折叠态的展示逻辑。接下来看测试",
			want: "先核对工作组折叠态的展示逻辑。",
		},
		{
			name: "single short line preserved",
			in:   "先看文件",
			want: "先看文件",
		},
		{
			name: "trailing blank lines trimmed",
			in:   "先检查中文思考预览的提取逻辑是否稳定。\n\n\n\n\n",
			want: "先检查中文思考预览的提取逻辑是否稳定。",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ThinkingPreviewLine(tc.in); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestThinkingPreviewExcerpt(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		limit int
		want  string
	}{
		{
			name:  "empty and punctuation only",
			in:    "```\n---\n}\n……\n```",
			limit: MaxThinkingExcerptRunes,
			want:  "",
		},
		{
			name:  "chinese multi paragraph strips markdown and keeps head",
			in:    "## 分析现状\n\n用户反馈 **Claude Code** 的中文思考在步骤结束后被藏起来了。\n\n- 先看 `ChatItems.kt`\n- 再看 `work.go`\n\n---\n}",
			limit: MaxThinkingExcerptRunes,
			want:  "分析现状 用户反馈 Claude Code 的中文思考在步骤结束后被藏起来了。 先看 ChatItems.kt 再看 work.go",
		},
		{
			name:  "clipped to limit with ellipsis",
			in:    "第一段中文思考说明了核心原因，随后展开详细排查过程。\n" + strings.Repeat("后续思考内容", 80),
			limit: 18,
			want:  "第一段中文思考说明了核心原因，随后…",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ThinkingPreviewExcerpt(tc.in, tc.limit); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	if got := ThinkingStepsExcerpt([]string{"", "第一段思考：核对工具流分组。", "   \n---\n", "第二段思考：补充折叠预览。"}, MaxThinkingExcerptRunes); got != "第一段思考：核对工具流分组。 第二段思考：补充折叠预览。" {
		t.Fatalf("ThinkingStepsExcerpt got %q", got)
	}
}
