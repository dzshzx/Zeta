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
			in:    "## 分析现状\n\n用户反馈 **Antigravity** 的中文思考在步骤结束后被藏起来了。\n\n- 先看 `ChatItems.kt`\n- 再看 `work.go`\n\n---\n}",
			limit: MaxThinkingExcerptRunes,
			want:  "分析现状 用户反馈 Antigravity 的中文思考在步骤结束后被藏起来了。 先看 ChatItems.kt 再看 work.go",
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
			if got := joinPreviewLines([]string{tc.in}, tc.limit, cleanThinkingLine); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	if got := joinPreviewLines([]string{"", "第一段思考：核对工具流分组。", "   \n---\n", "第二段思考：补充折叠预览。"}, MaxThinkingExcerptRunes, cleanThinkingLine); got != "第一段思考：核对工具流分组。 第二段思考：补充折叠预览。" {
		t.Fatalf("joinPreviewLines got %q", got)
	}
}

func TestThinkingPreviewLineMarkdownAndSentences(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"blank", "   \n\t  ", ""},
		{"fence only", "```kotlin\n```", ""},
		{"fences dividers and table rule", "~~~\n---\n***\n___\n- - -\n| --- | :--- |", ""},
		{
			"quote heading link and inline marks",
			"> ### **检查** `[QueueStrip.kt](file:///a)` 和 __ChatItems.kt__ 里的 `wait_mode` 字段",
			"检查 QueueStrip.kt 和 ChatItems.kt 里的 wait_mode 字段",
		},
		{"image alt text", "1. 查看![流程图](https://example.com/flow.png)确认节点状态", "查看流程图确认节点状态"},
		{"ordered list and spaces", "  1) 先检查配置项，  再核对默认选项", "先检查配置项， 再核对默认选项"},
		{"nested quote then plus list", "> > + 处理 + 号列表前缀与引用嵌套", "处理 + 号列表前缀与引用嵌套"},
		{"dash list", "- 保留无序列表中的普通文本内容", "保留无序列表中的普通文本内容"},
		{"star list", "* 保留星号列表中的普通文本内容", "保留星号列表中的普通文本内容"},
		{"plus list", "+ 保留加号列表中的普通文本内容", "保留加号列表中的普通文本内容"},
		{"bold list item", "- **加粗列表项**", "加粗列表项"},
		{
			"code inside a fence stays readable",
			"首先确认 SettingsBackupCore 的规范化行为是否覆盖全部三种模式\n---\n```kotlin\nval mode = BusySendModes.AFTER_STEP\n```\n~~~",
			"val mode = BusySendModes.AFTER_STEP",
		},
		{
			"ends with a fence",
			"检查 SettingsBackupCore 的规范化行为是否覆盖旧别名\n```",
			"检查 SettingsBackupCore 的规范化行为是否覆盖旧别名",
		},
		{"table row", "改动如下：\n| 文件 | 用途 |\n| --- | :---: |\n| `preview.go` | **清洗** 思考摘要 |", "preview.go · 清洗 思考摘要"},
		{"table row still being written", "| 文件 | 用途 |\n| --- | --- |\n| `preview.go` | 清洗思考摘要", "| preview.go | 清洗思考摘要"},
		{
			"last line too short",
			"先检查 SettingsScreen 里的下拉框选项顺序是否正确\n再看一眼",
			"先检查 SettingsScreen 里的下拉框选项顺序是否正确",
		},
		{"twelve runes are enough", "上一行完整的思考过程描述\n刚好十二个字符的一行内容", "刚好十二个字符的一行内容"},
		{"emoji counts as one rune", "上一行已经写清楚了接下来的步骤\n🔍1234567890", "上一行已经写清楚了接下来的步骤"},
		{"repeated punctuation", "之前的说明。怎么了！？", "怎么了！"},
		{"spaces between sentences", "前文！  中间一句。\t 还没说完", "中间一句。"},
		{"version number does not end a sentence", "Note. Check v1.2!\tShort.", "Check v1.2!"},
		{"fifteen rune tail", "保留上句。🔍12345678901234", "保留上句。"},
		{"sixteen rune tail", "保留上句。🔍123456789012345", "🔍123456789012345"},
		{"exclamation", "这一步必须保持单行截断不换行！再试试", "这一步必须保持单行截断不换行！"},
		{"question", "为什么这里需要处理 can_cancel？因为", "为什么这里需要处理 can_cancel？"},
		{"file names and !important", "Inspect ChatItems.kt and v1.2 for !important rules. Short", "Inspect ChatItems.kt and v1.2 for !important rules."},
		{"file name in the last sentence", "First sentence here. Check QueueStrip.kt next and verify the layout", "Check QueueStrip.kt next and verify the layout"},
		{"unbroken long line is clipped", strings.Repeat("想", 500), strings.Repeat("想", MaxThinkingPreviewRunes-1) + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ThinkingPreviewLine(tc.in); got != tc.want {
				t.Errorf("ThinkingPreviewLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestClipRunesKeepsClustersWhole(t *testing.T) {
	const family = "👨‍👩‍👧"
	cases := []struct {
		name, in string
		limit    int
		want     string
	}{
		{"cjk", "一二三四五", 4, "一二三…"},
		{"joined emoji", "看" + family + "好了", 5, "看…"},
		{"joined emoji fits", "看" + family + "好了", 7, "看" + family + "…"},
		{"skin tone", "行👍🏽好的", 3, "行…"},
		{"variation selector", "爱❤️你们", 3, "爱…"},
		{"combining mark", "cafe\u0301 ok", 5, "caf…"},
		{"flag", "去🇨🇳🇯🇵玩", 5, "去🇨🇳…"},
		{"one cluster longer than the limit", family + "啊", 3, "👨\u200d…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClipRunes(tc.in, tc.limit); got != tc.want {
				t.Errorf("ClipRunes(%q, %d) = %q, want %q", tc.in, tc.limit, got, tc.want)
			}
		})
	}
}

func TestThinkingPreviewExcerptKeepsTablesAndLinksReadable(t *testing.T) {
	in := "见 [说明](https://example.com/a)：\n\n| 文件 | 用途 |\n|---|---|\n| `a.go` | 入口 |\n\n```go\nrun()\n```"
	if got, want := joinPreviewLines([]string{in}, MaxThinkingExcerptRunes, cleanThinkingLine), "见 说明： 文件 · 用途 a.go · 入口 run()"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
