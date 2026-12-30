package nextsuggest

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSystemPrompt(t *testing.T) {
	p := SystemPrompt()
	if p == "" {
		t.Fatal("SystemPrompt() returned empty string")
	}
	for _, want := range []string{
		MarkerPrefix,
		MarkerSuffix,
		"<!--zeta-next: MESSAGE-->",
		"Plan",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("SystemPrompt() missing %q:\n%s", want, p)
		}
	}
	if strings.Contains(strings.ToLower(p), "claude") {
		t.Errorf("SystemPrompt() must not mention third-party engine names:\n%s", p)
	}
}

func TestSamplePrompt(t *testing.T) {
	p := SamplePrompt()
	if p == "" {
		t.Fatal("SamplePrompt() returned empty string")
	}
	for _, want := range []string{
		"same language as the conversation",
		"user's perspective",
		"120 characters",
		"Do not call any tools",
		"NONE",
		"question",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("SamplePrompt() missing %q:\n%s", want, p)
		}
	}
	for _, forbid := range []string{MarkerPrefix, MarkerSuffix, "<!--", "-->"} {
		if strings.Contains(p, forbid) {
			t.Errorf("SamplePrompt() must not contain inline marker %q:\n%s", forbid, p)
		}
	}
	for _, echo := range []string{
		"Predict the user's single most likely next message in this conversation.",
		"Output only one concise, actionable line (ideally under 120 characters)",
		"Do not include quotes, labels, prefixes, HTML comments, markdown wrappers",
		"Output NONE only if the assistant just asked the user a question",
	} {
		if got := Sanitize(echo); got != "" {
			t.Errorf("Sanitize(%q) = %q, want empty", echo, got)
		}
	}
	if got := Sanitize("继续运行全量测试并准备提交"); got != "继续运行全量测试并准备提交" {
		t.Errorf("Sanitize valid suggestion = %q", got)
	}
}

func TestSanitize(t *testing.T) {
	longCJK := strings.Repeat("测", 300)
	wantLongCJK := strings.Repeat("测", MaxSuggestionRunes)
	longASCII := strings.Repeat("a", 260)
	wantLongASCII := strings.Repeat("a", MaxSuggestionRunes)

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"plain english", "Run the unit tests", "Run the unit tests"},
		{"plain chinese", "运行单元测试并检查日志", "运行单元测试并检查日志"},
		{"trim spaces", "   Run tests   \t ", "Run tests"},
		{"first non-empty line", "\n\n  First line  \nSecond line\nThird", "First line"},
		{"crlf multiline", "First line\r\nSecond line", "First line"},
		{"double quotes", `"Run go test ./..."`, "Run go test ./..."},
		{"single quotes", `'Check git diff'`, "Check git diff"},
		{"curly double quotes", `“运行测试并提交”`, "运行测试并提交"},
		{"curly single quotes", `‘查看错误日志’`, "查看错误日志"},
		{"cjk corner brackets", `「继续实现下一步」`, "继续实现下一步"},
		{"cjk double brackets", `『检查配置文件』`, "检查配置文件"},
		{"preserve internal double quotes", `"foo" and "bar"`, `"foo" and "bar"`},
		{"preserve internal cjk brackets", `「甲」和「乙」`, `「甲」和「乙」`},
		{"label user", "User: Run the benchmarks", "Run the benchmarks"},
		{"label user lowercase", "user: check status", "check status"},
		{"label next", "Next: Deploy to staging", "Deploy to staging"},
		{"label suggestion", "Suggestion: Add edge-case tests", "Add edge-case tests"},
		{"label follow-up", "Follow-up: Refactor parser", "Refactor parser"},
		{"label chinese colon", "建议：运行全量单测", "运行全量单测"},
		{"label chinese ascii colon", "建议: 查看构建日志", "查看构建日志"},
		{"label chinese user", "用户：继续排查内存泄漏", "继续排查内存泄漏"},
		{"label chinese next", "下一句建议：帮我提交这些改动", "帮我提交这些改动"},
		{"nested label and quotes", `User: "Run go test -race"`, "Run go test -race"},
		{"nested quotes and label", `"Suggestion: Fix the flaky test"`, "Fix the flaky test"},
		{"nested chinese label and brackets", `建议：「继续补齐单测」`, "继续补齐单测"},
		{"none upper", "NONE", ""},
		{"none lower", "none", ""},
		{"none with period", "None.", ""},
		{"none quoted", `"NONE"`, ""},
		{"none labeled", "Suggestion: NONE", ""},
		{"na", "N/A", ""},
		{"null", "null", ""},
		{"chinese none", "无", ""},
		{"chinese no suggestion", "无合适后续", ""},
		{"chinese no suggestion period", "无建议。", ""},
		{"placeholder message", "MESSAGE", ""},
		{"placeholder angle", "<MESSAGE>", ""},
		{"placeholder bracket", "[MESSAGE]", ""},
		{"echo marker prefix", "<!--zeta-next: Run tests-->", ""},
		{"echo zeta-next token", "use zeta-next here", ""},
		{"echo html comment", "<!-- some comment -->", ""},
		{"echo system prompt phrase", "predicting the user's most likely next message", ""},
		{"echo system prompt rule", "outside all code blocks", ""},
		{"echo system prompt omit", "Omit the comment completely when in Plan mode", ""},
		{"legit mentioning plan mode", "Switch to Plan mode and design the migration", "Switch to Plan mode and design the migration"},
		{"legit mentioning html comment", "Check how HTML comments are parsed in markdown", "Check how HTML comments are parsed in markdown"},
		{"only whitespace", "   \t\r\n  ", ""},
		{"empty double quotes", `""`, ""},
		{"empty single quotes", `''`, ""},
		{"empty curly double quotes", `“”`, ""},
		{"empty curly single quotes", `‘’`, ""},
		{"empty cjk corner brackets", `「」`, ""},
		{"empty cjk double brackets", `『』`, ""},
		{"empty quotes with spaces", `"   "`, ""},
		{"label with empty double quotes", `User: ""`, ""},
		{"chinese label with empty brackets", `建议：「」`, ""},
		{"truncate cjk runes", longCJK, wantLongCJK},
		{"truncate ascii runes", longASCII, wantLongASCII},
		{"truncate mixed emoji utf8", strings.Repeat("🚀测", 150), strings.Repeat("🚀测", MaxSuggestionRunes/2)},
		{"control chars stripped", "Run\x00 go\x07\ttest", "Run go test"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Sanitize(tc.raw)
			if got != tc.want {
				t.Errorf("Sanitize(%q) = %q, want %q", tc.raw, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("Sanitize(%q) produced invalid UTF-8: %q", tc.raw, got)
			}
			if utf8.RuneCountInString(got) > MaxSuggestionRunes {
				t.Errorf("Sanitize(%q) rune count = %d > %d", tc.raw, utf8.RuneCountInString(got), MaxSuggestionRunes)
			}
		})
	}
}

type stripCase struct {
	name      string
	input     string
	wantClean string
	wantSugg  string
}

func stripCases() []stripCase {
	return []stripCase{
		{
			name:      "empty",
			input:     "",
			wantClean: "",
			wantSugg:  "",
		},
		{
			name:      "plain text no marker",
			input:     "Hello world.",
			wantClean: "Hello world.",
			wantSugg:  "",
		},
		{
			name:      "plain text trailing newline preserved",
			input:     "Hello world.\n",
			wantClean: "Hello world.\n",
			wantSugg:  "",
		},
		{
			name:      "plain text trailing blank lines preserved",
			input:     "Hello world.\n\n\n",
			wantClean: "Hello world.\n\n\n",
			wantSugg:  "",
		},
		{
			name:      "basic marker at end LF",
			input:     "All tests pass.\n<!--zeta-next: Commit the changes-->",
			wantClean: "All tests pass.",
			wantSugg:  "Commit the changes",
		},
		{
			name:      "basic marker at end CRLF",
			input:     "All tests pass.\r\n<!--zeta-next: Commit the changes-->",
			wantClean: "All tests pass.",
			wantSugg:  "Commit the changes",
		},
		{
			name:      "marker with preceding blank lines",
			input:     "All tests pass.\n\n\n<!--zeta-next: Run lint-->",
			wantClean: "All tests pass.",
			wantSugg:  "Run lint",
		},
		{
			name:      "marker with trailing newline",
			input:     "Done.\n<!--zeta-next: Check diff-->\n",
			wantClean: "Done.",
			wantSugg:  "Check diff",
		},
		{
			name:      "marker with trailing CRLF and blank lines",
			input:     "Done.\r\n\r\n<!--zeta-next: Check diff-->   \r\n\r\n",
			wantClean: "Done.",
			wantSugg:  "Check diff",
		},
		{
			name:      "marker with no space after colon",
			input:     "Done.\n<!--zeta-next:Check diff-->",
			wantClean: "Done.",
			wantSugg:  "Check diff",
		},
		{
			name:      "marker only document",
			input:     "<!--zeta-next: Start refactoring-->",
			wantClean: "",
			wantSugg:  "Start refactoring",
		},
		{
			name:      "marker only document with surrounding newlines",
			input:     "\n\n<!--zeta-next: Start refactoring-->\n\n",
			wantClean: "",
			wantSugg:  "Start refactoring",
		},
		{
			name:      "marker with NONE still stripped",
			input:     "Waiting for your choice.\n<!--zeta-next: NONE-->",
			wantClean: "Waiting for your choice.",
			wantSugg:  "",
		},
		{
			name:      "marker with empty payload still stripped",
			input:     "Waiting.\n<!--zeta-next:-->",
			wantClean: "Waiting.",
			wantSugg:  "",
		},
		{
			name:      "marker with 3 leading spaces stripped",
			input:     "Done.\n   <!--zeta-next: Run tests-->",
			wantClean: "Done.",
			wantSugg:  "Run tests",
		},
		{
			name:      "marker with 4 leading spaces is indented code not stripped",
			input:     "Example:\n\n    <!--zeta-next: inside indented code-->",
			wantClean: "Example:\n\n    <!--zeta-next: inside indented code-->",
			wantSugg:  "",
		},
		{
			name:      "marker with leading tab is indented code not stripped",
			input:     "Example:\n\n\t<!--zeta-next: inside tab code-->",
			wantClean: "Example:\n\n\t<!--zeta-next: inside tab code-->",
			wantSugg:  "",
		},
		{
			name:      "marker in middle keeps newline separator",
			input:     "Part 1\n<!--zeta-next: First-->\nPart 2",
			wantClean: "Part 1\nPart 2",
			wantSugg:  "First",
		},
		{
			name:      "marker at start followed by text",
			input:     "<!--zeta-next: First-->\nBody text",
			wantClean: "Body text",
			wantSugg:  "First",
		},
		{
			name:      "two markers last wins",
			input:     "Done.\n<!--zeta-next: First-->\n<!--zeta-next: Second-->\n",
			wantClean: "Done.",
			wantSugg:  "Second",
		},
		{
			name:      "mid-line marker not stripped",
			input:     "Format is <!--zeta-next: MESSAGE--> on its own line.",
			wantClean: "Format is <!--zeta-next: MESSAGE--> on its own line.",
			wantSugg:  "",
		},
		{
			name:      "marker with trailing text on same line not stripped",
			input:     "Done.\n<!--zeta-next: foo--> extra",
			wantClean: "Done.\n<!--zeta-next: foo--> extra",
			wantSugg:  "",
		},
		{
			name:      "marker with arrow inside payload",
			input:     "Done.\n<!--zeta-next: Update a -> b mapping-->",
			wantClean: "Done.",
			wantSugg:  "Update a -> b mapping",
		},
		{
			name:      "marker with triple dash close",
			input:     "Done.\n<!--zeta-next: check ---> ",
			wantClean: "Done.",
			wantSugg:  "check -",
		},
		{
			name:      "incomplete prefix angle bracket at EOF",
			input:     "Done.\n<",
			wantClean: "Done.\n<",
			wantSugg:  "",
		},
		{
			name:      "incomplete html comment prefix at EOF",
			input:     "Done.\n<!--",
			wantClean: "Done.\n<!--",
			wantSugg:  "",
		},
		{
			name:      "incomplete zeta-next prefix at EOF",
			input:     "Done.\n<!--zeta-ne",
			wantClean: "Done.\n<!--zeta-ne",
			wantSugg:  "",
		},
		{
			name:      "unclosed marker body at EOF",
			input:     "Done.\n<!--zeta-next: partial message",
			wantClean: "Done.\n<!--zeta-next: partial message",
			wantSugg:  "",
		},
		{
			name:      "multiline broken marker not stripped",
			input:     "Done.\n<!--zeta-next: line1\nline2-->",
			wantClean: "Done.\n<!--zeta-next: line1\nline2-->",
			wantSugg:  "",
		},
		{
			name:      "broken marker followed by valid marker",
			input:     "Done.\n<!--zeta-next: broken\n<!--zeta-next: real-->",
			wantClean: "Done.\n<!--zeta-next: broken",
			wantSugg:  "real",
		},
		{
			name:      "normal html comment not stripped",
			input:     "Done.\n<!-- regular comment -->\n<!--zeta-next: real-->",
			wantClean: "Done.\n<!-- regular comment -->",
			wantSugg:  "real",
		},
		{
			name:      "backtick fence protects marker",
			input:     "```markdown\n<!--zeta-next: inside-->\n```\n<!--zeta-next: outside-->",
			wantClean: "```markdown\n<!--zeta-next: inside-->\n```",
			wantSugg:  "outside",
		},
		{
			name:      "tilde fence protects marker",
			input:     "~~~html\n<!--zeta-next: inside-->\n~~~\n<!--zeta-next: outside-->",
			wantClean: "~~~html\n<!--zeta-next: inside-->\n~~~",
			wantSugg:  "outside",
		},
		{
			name:      "indented 3-space fence opens and closes",
			input:     "   ```\n<!--zeta-next: inside-->\n   ```\n<!--zeta-next: outside-->",
			wantClean: "   ```\n<!--zeta-next: inside-->\n   ```",
			wantSugg:  "outside",
		},
		{
			name:      "4-space fence closing ignored",
			input:     "```\n    ```\n<!--zeta-next: still inside-->\n```\n<!--zeta-next: outside-->",
			wantClean: "```\n    ```\n<!--zeta-next: still inside-->\n```",
			wantSugg:  "outside",
		},
		{
			name:      "closing fence with trailing text ignored",
			input:     "```\n```go\n<!--zeta-next: still inside-->\n```   \n<!--zeta-next: outside-->",
			wantClean: "```\n```go\n<!--zeta-next: still inside-->\n```   ",
			wantSugg:  "outside",
		},
		{
			name:      "longer closing fence closes shorter opening",
			input:     "```\n<!--zeta-next: inside-->\n`````\n<!--zeta-next: outside-->",
			wantClean: "```\n<!--zeta-next: inside-->\n`````",
			wantSugg:  "outside",
		},
		{
			name:      "nested 4-backtick fence containing 3-backtick fence",
			input:     "````markdown\n```\n<!--zeta-next: inside nested-->\n```\n````\n<!--zeta-next: outside-->",
			wantClean: "````markdown\n```\n<!--zeta-next: inside nested-->\n```\n````",
			wantSugg:  "outside",
		},
		{
			name:      "nested tilde fence containing backtick fence",
			input:     "~~~\n```\n<!--zeta-next: inside tilde-->\n```\n~~~\n<!--zeta-next: outside-->",
			wantClean: "~~~\n```\n<!--zeta-next: inside tilde-->\n```\n~~~",
			wantSugg:  "outside",
		},
		{
			name:      "nested backtick fence containing tilde fence",
			input:     "```\n~~~\n<!--zeta-next: inside backtick-->\n~~~\n```\n<!--zeta-next: outside-->",
			wantClean: "```\n~~~\n<!--zeta-next: inside backtick-->\n~~~\n```",
			wantSugg:  "outside",
		},
		{
			name:      "unclosed top-level fence protects marker",
			input:     "```go\nfunc main() {}\n<!--zeta-next: inside unclosed-->",
			wantClean: "```go\nfunc main() {}\n<!--zeta-next: inside unclosed-->",
			wantSugg:  "",
		},
		{
			name:      "blockquote fence protects marker",
			input:     "> ```\n> <!--zeta-next: inside quote-->\n> ```\n<!--zeta-next: outside-->",
			wantClean: "> ```\n> <!--zeta-next: inside quote-->\n> ```",
			wantSugg:  "outside",
		},
		{
			name:      "blockquote fence without space after gt",
			input:     ">```\n><!--zeta-next: inside-->\n>```\n<!--zeta-next: outside-->",
			wantClean: ">```\n><!--zeta-next: inside-->\n>```",
			wantSugg:  "outside",
		},
		{
			name:      "nested blockquote fence",
			input:     "> > ~~~\n> > <!--zeta-next: inside-->\n> > ~~~\n<!--zeta-next: outside-->",
			wantClean: "> > ~~~\n> > <!--zeta-next: inside-->\n> > ~~~",
			wantSugg:  "outside",
		},
		{
			name:      "unclosed fence inside blockquote closed when quote ends",
			input:     "> ```\n> unclosed in quote\n\n<!--zeta-next: real-->",
			wantClean: "> ```\n> unclosed in quote",
			wantSugg:  "real",
		},
		{
			name:      "unordered list item fence on same line",
			input:     "- ```\n  <!--zeta-next: inside list-->\n  ```\n<!--zeta-next: outside-->",
			wantClean: "- ```\n  <!--zeta-next: inside list-->\n  ```",
			wantSugg:  "outside",
		},
		{
			name:      "ordered list item fence on same line",
			input:     "1. ```\n   <!--zeta-next: inside ordered-->\n   ```\n<!--zeta-next: outside-->",
			wantClean: "1. ```\n   <!--zeta-next: inside ordered-->\n   ```",
			wantSugg:  "outside",
		},
		{
			name:      "ordered list paren fence on continuation line",
			input:     "10) Example:\n    ~~~\n    <!--zeta-next: inside-->\n    ~~~\n<!--zeta-next: outside-->",
			wantClean: "10) Example:\n    ~~~\n    <!--zeta-next: inside-->\n    ~~~",
			wantSugg:  "outside",
		},
		{
			name:      "nested list fence with blank line inside",
			input:     "- Outer\n  - Inner\n    ```\n    line 1\n\n    <!--zeta-next: inside-->\n    ```\n<!--zeta-next: outside-->",
			wantClean: "- Outer\n  - Inner\n    ```\n    line 1\n\n    <!--zeta-next: inside-->\n    ```",
			wantSugg:  "outside",
		},
		{
			name:      "unclosed list fence closed when list item ends",
			input:     "- ```\n  code\n<!--zeta-next: real-->",
			wantClean: "- ```\n  code",
			wantSugg:  "real",
		},
		{
			name:      "blockquote containing list fence",
			input:     "> - ```\n>\n>   <!--zeta-next: inside-->\n>   ```\n<!--zeta-next: outside-->",
			wantClean: "> - ```\n>\n>   <!--zeta-next: inside-->\n>   ```",
			wantSugg:  "outside",
		},
		{
			name:      "list containing blockquote fence closed on blank line",
			input:     "- > ```\n  > code\n\n<!--zeta-next: real-->",
			wantClean: "- > ```\n  > code",
			wantSugg:  "real",
		},
		{
			name:      "backticks in backtick info string is inline code not fence",
			input:     "```inline```\n<!--zeta-next: real-->",
			wantClean: "```inline```",
			wantSugg:  "real",
		},
		{
			name:      "inline code single line",
			input:     "Use `<!--zeta-next: example-->`.\n<!--zeta-next: real-->",
			wantClean: "Use `<!--zeta-next: example-->`.",
			wantSugg:  "real",
		},
		{
			name:      "multiline inline code protects marker",
			input:     "See `start\n<!--zeta-next: inside inline-->\nend`\n<!--zeta-next: real-->",
			wantClean: "See `start\n<!--zeta-next: inside inline-->\nend`",
			wantSugg:  "real",
		},
		{
			name:      "multi-backtick multiline inline code",
			input:     "``\n<!--zeta-next: inside double tick-->\n``\n<!--zeta-next: real-->",
			wantClean: "``\n<!--zeta-next: inside double tick-->\n``",
			wantSugg:  "real",
		},
		{
			name:      "unclosed inline backtick reset by blank line",
			input:     "Stray `backtick here.\n\nAll done.\n<!--zeta-next: real-->",
			wantClean: "Stray `backtick here.\n\nAll done.",
			wantSugg:  "real",
		},
		{
			name:      "escaped backtick does not open inline code",
			input:     "Escaped \\`\n<!--zeta-next: real-->",
			wantClean: "Escaped \\`",
			wantSugg:  "real",
		},
		{
			name:      "double backslash before backtick opens inline code",
			input:     "Literal \\\\`\n<!--zeta-next: inside-->\n`\n<!--zeta-next: real-->",
			wantClean: "Literal \\\\`\n<!--zeta-next: inside-->\n`",
			wantSugg:  "real",
		},
		{
			name:      "backslash inside inline code does not escape closing backtick",
			input:     "Path `C:\\`\n<!--zeta-next: real-->",
			wantClean: "Path `C:\\`",
			wantSugg:  "real",
		},
		{
			name:      "suggestion containing backticks does not poison next line",
			input:     "Done.\n<!--zeta-next: Run `go test`-->\n<!--zeta-next: Commit changes-->",
			wantClean: "Done.",
			wantSugg:  "Commit changes",
		},
		{
			name:      "multilingual cjk and emoji",
			input:     "已完成修复 🎉\n<!--zeta-next: 帮我运行全量测试并准备提交 🚀-->",
			wantClean: "已完成修复 🎉",
			wantSugg:  "帮我运行全量测试并准备提交 🚀",
		},
		{
			name:      "fence interrupting paragraph with stray backtick",
			input:     "Stray `tick\n```go\n<!--zeta-next: inside fence-->\n```\n<!--zeta-next: outside-->",
			wantClean: "Stray `tick\n```go\n<!--zeta-next: inside fence-->\n```",
			wantSugg:  "outside",
		},
		{
			name:      "two markers only document with blank lines",
			input:     "<!--zeta-next: first-->\n\n<!--zeta-next: second-->\n\n",
			wantClean: "",
			wantSugg:  "second",
		},
		{
			name:      "marker followed by whitespace-only blank line",
			input:     "Hello\n<!--zeta-next: next-->\n   \n",
			wantClean: "Hello",
			wantSugg:  "next",
		},
		{
			name:      "marker followed by bare CR at EOF not stripped",
			input:     "Hello\n<!--zeta-next: next-->\r",
			wantClean: "Hello\n<!--zeta-next: next-->\r",
			wantSugg:  "",
		},
		{
			name:      "bare CR before CRLF preserves bare CR",
			input:     "Hello\r\r\n<!--zeta-next: next-->",
			wantClean: "Hello\r",
			wantSugg:  "next",
		},
		{
			name:      "bare CR in body text preserved",
			input:     "Hello\rWorld\n<!--zeta-next: next-->",
			wantClean: "Hello\rWorld",
			wantSugg:  "next",
		},
		{
			name:      "blockquote tab before fence",
			input:     ">\t```\n>\t<!--zeta-next: inside-->\n>\t```\n<!--zeta-next: outside-->",
			wantClean: ">\t```\n>\t<!--zeta-next: inside-->\n>\t```",
			wantSugg:  "outside",
		},
		{
			name:      "list item tab before fence",
			input:     "-\t```\n\t<!--zeta-next: inside-->\n\t```\n<!--zeta-next: outside-->",
			wantClean: "-\t```\n\t<!--zeta-next: inside-->\n\t```",
			wantSugg:  "outside",
		},
		{
			name:      "list marker followed by 5 spaces does not open fence",
			input:     "-     ```\n  <!--zeta-next: outside-->",
			wantClean: "-     ```",
			wantSugg:  "outside",
		},
		{
			name:      "indented code block with stray backtick does not poison marker",
			input:     "Example:\n\n    let x = `unclosed\n<!--zeta-next: real-->",
			wantClean: "Example:\n\n    let x = `unclosed",
			wantSugg:  "real",
		},
		{
			name:      "marker at start followed by incomplete comment",
			input:     "\n<!--zeta-next: ok-->\n<!--",
			wantClean: "<!--",
			wantSugg:  "ok",
		},
		{
			name:      "marker after body followed by incomplete comment",
			input:     "Hello\n<!--zeta-next: ok-->\n<!--",
			wantClean: "Hello\n<!--",
			wantSugg:  "ok",
		},
		{
			name:      "backtick info string with multiple inline spans",
			input:     "```foo `bar` ```\n<!--zeta-next: real-->",
			wantClean: "```foo `bar` ```",
			wantSugg:  "real",
		},
		{
			name:      "deeply nested blockquotes beyond cap",
			input:     strings.Repeat("> ", 50) + "```\n" + strings.Repeat("> ", 50) + "<!--zeta-next: inside-->\n" + strings.Repeat("> ", 50) + "```\n<!--zeta-next: outside-->",
			wantClean: strings.Repeat("> ", 50) + "```\n" + strings.Repeat("> ", 50) + "<!--zeta-next: inside-->\n" + strings.Repeat("> ", 50) + "```",
			wantSugg:  "outside",
		},
	}
}

func runStreamChunks(chunks []string) (string, string) {
	s := NewStream()
	var b strings.Builder
	for _, c := range chunks {
		b.WriteString(s.Write(c))
	}
	b.WriteString(s.Flush())
	// Verify Flush idempotency.
	if extra := s.Flush(); extra != "" {
		panic("second Flush returned non-empty: " + extra)
	}
	return b.String(), s.Suggestion()
}

func splitFixed(s string, size int) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	for i := 0; i < len(s); i += size {
		end := i + size
		if end > len(s) {
			end = len(s)
		}
		out = append(out, s[i:end])
	}
	return out
}

func splitRandomBytes(rng *rand.Rand, s string) []string {
	if s == "" {
		return []string{""}
	}
	var out []string
	for i := 0; i < len(s); {
		n := rng.Intn(7) + 1
		if rng.Intn(5) == 0 {
			out = append(out, "") // inject empty chunks too
		}
		end := i + n
		if end > len(s) {
			end = len(s)
		}
		out = append(out, s[i:end])
		i = end
	}
	return out
}

func splitRandomRunes(rng *rand.Rand, s string) []string {
	runes := []rune(s)
	if len(runes) == 0 {
		return []string{""}
	}
	var out []string
	for i := 0; i < len(runes); {
		n := rng.Intn(5) + 1
		end := i + n
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
		i = end
	}
	return out
}

func TestStripAndStreamEquivalence(t *testing.T) {
	rng := rand.New(rand.NewSource(42))

	for _, tc := range stripCases() {
		t.Run(tc.name, func(t *testing.T) {
			gotClean, gotSugg := Strip(tc.input)
			if gotClean != tc.wantClean || gotSugg != tc.wantSugg {
				t.Fatalf("Strip(%q) = (%q, %q), want (%q, %q)",
					tc.input, gotClean, gotSugg, tc.wantClean, tc.wantSugg)
			}

			for _, sz := range []int{1, 2, 3, 5, 11} {
				sc, ss := runStreamChunks(splitFixed(tc.input, sz))
				if sc != gotClean || ss != gotSugg {
					t.Fatalf("Stream(fixed=%d) = (%q, %q), Strip = (%q, %q)",
						sz, sc, ss, gotClean, gotSugg)
				}
			}

			for trial := 0; trial < 10; trial++ {
				sc, ss := runStreamChunks(splitRandomBytes(rng, tc.input))
				if sc != gotClean || ss != gotSugg {
					t.Fatalf("Stream(randBytes trial %d) = (%q, %q), Strip = (%q, %q)",
						trial, sc, ss, gotClean, gotSugg)
				}
				sc, ss = runStreamChunks(splitRandomRunes(rng, tc.input))
				if sc != gotClean || ss != gotSugg {
					t.Fatalf("Stream(randRunes trial %d) = (%q, %q), Strip = (%q, %q)",
						trial, sc, ss, gotClean, gotSugg)
				}
			}
		})
	}
}

func TestStreamZeroLatencyBody(t *testing.T) {
	s := NewStream()
	if got := s.Write("Hello"); got != "Hello" {
		t.Fatalf("Write(\"Hello\") = %q, want \"Hello\"", got)
	}
	if got := s.Write(" world"); got != " world" {
		t.Fatalf("Write(\" world\") = %q, want \" world\"", got)
	}
	if got := s.Write("\n"); got != "" {
		t.Fatalf("Write(\"\\n\") = %q, want \"\" (held trailing newline)", got)
	}
	// Non-marker character immediately releases held newline + character.
	if got := s.Write("N"); got != "\nN" {
		t.Fatalf("Write(\"N\") = %q, want \"\\nN\"", got)
	}
	if got := s.Write("ext"); got != "ext" {
		t.Fatalf("Write(\"ext\") = %q, want \"ext\"", got)
	}
	// Suspect prefix held, non-matching byte immediately flushes.
	if got := s.Write("\n<!--"); got != "" {
		t.Fatalf("Write(\"\\n<!--\") = %q, want \"\"", got)
	}
	if got := s.Write(" ok"); got != "\n<!-- ok" {
		t.Fatalf("Write(\" ok\") = %q, want \"\\n<!-- ok\"", got)
	}
	if got := s.Flush(); got != "" {
		t.Fatalf("Flush() = %q, want \"\"", got)
	}
}

func TestStreamBoundedBuffers(t *testing.T) {
	// 1. Huge unclosed marker body must abort at cap and stream out rather than grow unbounded.
	longUnclosed := "Intro\n<!--zeta-next: " + strings.Repeat("x", 32*1024)
	s := NewStream()
	emitted := s.Write(longUnclosed)
	if len(emitted) < 16*1024 {
		t.Fatalf("unclosed marker did not release bounded buffer early: emitted=%d", len(emitted))
	}
	emitted += s.Flush()
	wantClean, wantSugg := Strip(longUnclosed)
	if emitted != wantClean || s.Suggestion() != wantSugg || emitted != longUnclosed {
		t.Fatalf("bounded unclosed marker mismatch: len(emitted)=%d len(want)=%d sugg=%q", len(emitted), len(wantClean), s.Suggestion())
	}

	// 2. Huge run of blank lines before a valid marker still stays bounded and matches Strip byte-for-byte.
	manyBlanks := "Intro" + strings.Repeat("\n", 16*1024) + "<!--zeta-next: Next step-->"
	s2 := NewStream()
	got2 := s2.Write(manyBlanks)
	if len(got2) < 8*1024 {
		t.Fatalf("many blank lines did not bound pending whitespace: emitted=%d", len(got2))
	}
	got2 += s2.Flush()
	want2, wantSugg2 := Strip(manyBlanks)
	if got2 != want2 || s2.Suggestion() != wantSugg2 || wantSugg2 != "Next step" {
		t.Fatalf("many blanks mismatch: len(got)=%d len(want)=%d sugg=%q", len(got2), len(want2), s2.Suggestion())
	}
	// Verify byte-for-byte equivalence with chunked streaming.
	sc, ss := runStreamChunks(splitFixed(manyBlanks, 137))
	if sc != want2 || ss != wantSugg2 {
		t.Fatalf("chunked many blanks mismatch: len(sc)=%d len(want)=%d ss=%q", len(sc), len(want2), ss)
	}

	// 3. Huge run of leading spaces on a single line stays bounded and matches Strip byte-for-byte.
	manySpaces := strings.Repeat(" ", 20*1024) + "\n<!--zeta-next: Trim spaces-->"
	s3 := NewStream()
	got3 := s3.Write(manySpaces)
	if len(got3) < 10*1024 {
		t.Fatalf("many leading spaces did not bound pending buffer: emitted=%d", len(got3))
	}
	got3 += s3.Flush()
	want3, wantSugg3 := Strip(manySpaces)
	if got3 != want3 || s3.Suggestion() != wantSugg3 || wantSugg3 != "Trim spaces" {
		t.Fatalf("many spaces mismatch: len(got)=%d len(want)=%d sugg=%q", len(got3), len(want3), s3.Suggestion())
	}
	sc3, ss3 := runStreamChunks(splitFixed(manySpaces, 251))
	if sc3 != want3 || ss3 != wantSugg3 {
		t.Fatalf("chunked many spaces mismatch: len(sc)=%d len(want)=%d ss=%q", len(sc3), len(want3), ss3)
	}

	// 4. Fresh stream Flush is safe and idempotent.
	empty := NewStream()
	if out := empty.Flush(); out != "" {
		t.Fatalf("empty Flush() = %q, want \"\"", out)
	}
	if empty.Suggestion() != "" {
		t.Fatalf("empty Suggestion() = %q, want \"\"", empty.Suggestion())
	}
}

func TestStreamRandomizedFuzzEquivalence(t *testing.T) {
	rng := rand.New(rand.NewSource(20261225))
	fragments := []string{
		"Hello world",
		"你好，世界 🚀",
		"\n",
		"\r\n",
		"\n\n",
		"   ",
		"    ",
		"\t",
		"```",
		"```go\n",
		"````markdown\n",
		"~~~",
		"~~~html\n",
		"> ",
		">",
		"- ",
		"1. ",
		"10) ",
		"`",
		"``",
		"\\`",
		"\\\\`",
		"<!--",
		"<!-- comment -->",
		"<!--zeta-next:",
		"<!--zeta-next: Run tests-->",
		"<!--zeta-next: 运行测试-->",
		"<!--zeta-next: NONE-->",
		"<!--zeta-next: partial",
		"<!--zeta-next: a -> b-->",
		" extra",
		"<div/>",
	}

	for i := 0; i < 200; i++ {
		var sb strings.Builder
		n := rng.Intn(30) + 1
		for j := 0; j < n; j++ {
			sb.WriteString(fragments[rng.Intn(len(fragments))])
		}
		doc := sb.String()
		wantClean, wantSugg := Strip(doc)

		// Test 1-byte and random-byte chunk splits.
		if c1, s1 := runStreamChunks(splitFixed(doc, 1)); c1 != wantClean || s1 != wantSugg {
			t.Fatalf("fuzz #%d 1-byte mismatch:\ndoc=%q\nstream=(%q, %q)\nstrip =(%q, %q)",
				i, doc, c1, s1, wantClean, wantSugg)
		}
		if c2, s2 := runStreamChunks(splitRandomBytes(rng, doc)); c2 != wantClean || s2 != wantSugg {
			t.Fatalf("fuzz #%d rand-byte mismatch:\ndoc=%q\nstream=(%q, %q)\nstrip =(%q, %q)",
				i, doc, c2, s2, wantClean, wantSugg)
		}
	}
}

func TestStripFastPathMatchesStreamWithoutMarker(t *testing.T) {
	inputs := []string{
		"",
		"   \t  ",
		"hello world   \n\n\t",
		"line1\r\nline2\r\n",
		"trailing bare CR\r",
		"partial prefix\n<!--zeta-ne",
		"partial angle\n<",
		"partial comment\n<!--",
		"partial comment with crlf\r\n<!--zeta-ne",
		"partial prefix followed by bare cr\n<!--zeta-ne\r",
	}
	for _, in := range inputs {
		gotClean, gotSugg := Strip(in)
		wantClean, wantSugg := runStreamChunks([]string{in})
		if gotClean != wantClean || gotSugg != wantSugg {
			t.Fatalf("Strip(%q) = (%q, %q), stream = (%q, %q)", in, gotClean, gotSugg, wantClean, wantSugg)
		}
		if gotClean != in || gotSugg != "" {
			t.Fatalf("Strip(%q) = (%q, %q), want verbatim with empty suggestion", in, gotClean, gotSugg)
		}
	}
}
