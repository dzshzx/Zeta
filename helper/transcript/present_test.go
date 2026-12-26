package transcript

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func rawJSON(s string) json.RawMessage { return json.RawMessage(s) }

type presentCase struct {
	label          string
	name           string
	input          string
	lang           string
	wantIcon       ToolIcon
	wantTitle      string
	wantDetail     string
	detailContains string
	wantPhone      string
}

func runPresentCases(t *testing.T, cases []presentCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			p := PresentTool(tc.name, rawJSON(tc.input), tc.lang)
			if p.Icon != tc.wantIcon {
				t.Errorf("icon = %q, want %q", p.Icon, tc.wantIcon)
			}
			if p.Title != tc.wantTitle {
				t.Errorf("title = %q, want %q", p.Title, tc.wantTitle)
			}
			if p.PhoneTool != tc.wantPhone {
				t.Errorf("phone_tool = %q, want %q", p.PhoneTool, tc.wantPhone)
			}
			if tc.wantDetail != "" && p.Detail != tc.wantDetail {
				t.Errorf("detail = %q, want %q", p.Detail, tc.wantDetail)
			}
			if tc.detailContains != "" && !strings.Contains(p.Detail, tc.detailContains) {
				t.Errorf("detail = %q, want substring %q", p.Detail, tc.detailContains)
			}
		})
	}
}

func TestPresentNativeTools(t *testing.T) {
	longCmd := strings.Repeat("a", 85)
	runPresentCases(t, []presentCase{
		{"cmd-desc", "run_command", `{"description":"跑单元测试","command":"go test ./..."}`, "zh-Hans", IconTerminal, "跑单元测试", "go test ./...", "", ""},
		{"cmd-first-line", "run_command", `{"command":"\n  ls -la\nsecond line"}`, "zh-Hans", IconTerminal, "ls -la", "\n  ls -la\nsecond line", "", ""},
		{"cmd-trunc", "run_command", `{"command":"` + longCmd + `"}`, "en", IconTerminal, strings.Repeat("a", 80) + "…", longCmd, "", ""},
		{"cmd-empty-zh", "run_command", `{}`, "zh-Hans", IconTerminal, "执行命令", "", "", ""},
		{"cmd-empty-en", "run_command", `{}`, "en", IconTerminal, "Run command", "", "", ""},
		{"read-zh", "read_file", `{"file_path":"/workspace/app/Main.kt"}`, "zh-Hans", IconCode, "读取 Main.kt", "/workspace/app/Main.kt", "", ""},
		{"read-doc-zh", "read_file", `{"file_path":"/workspace/README.md"}`, "zh-Hans", IconFile, "读取 README.md", "/workspace/README.md", "", ""},
		{"read-video-zh", "read_file", `{"file_path":"/tmp/Screenrecorder.mp4"}`, "zh-Hans", IconVideo, "读取 Screenrecorder.mp4", "/tmp/Screenrecorder.mp4", "", ""},
		{"read-dir-en", "read_file", `{"file_path":"/workspace/dir/"}`, "en", IconFile, "Read dir", "/workspace/dir/", "", ""},
		{"read-image", "read_file", `{"file_path":"/workspace/shots/Chat-Light.PNG"}`, "zh-Hans", IconImage, "读取 Chat-Light.PNG", "/workspace/shots/Chat-Light.PNG", "", ""},
		{"write-en", "write_file", `{"file_path":"/a/b.go","content":"package a"}`, "en", IconEdit, "Write b.go", "/a/b.go\n\npackage a", "", ""},
		{"edit-zh", "edit_file", `{"file_path":"/a/b.go","old_string":"old","new_string":"new"}`, "zh-Hans", IconEdit, "编辑 b.go", "/a/b.go\n\n- old\n+ new", "", ""},
		{"patch-en", "apply_patch", `{"path":"/w/demo.go"}`, "en", IconEdit, "Edit demo.go", "/w/demo.go", "", ""},
		{"grep-zh", "grep_search", `{"pattern":"PresentTool"}`, "zh-Hans", IconSearch, "搜索 PresentTool", "", `"pattern"`, ""},
		{"glob-en", "find_by_name", `{"pattern":"**/*.go"}`, "en", IconSearch, "Find files **/*.go", "", `"pattern"`, ""},
		{"websearch-en", "search_web", `{"query":"golang myers diff"}`, "en", IconGlobe, "Search the web: golang myers diff", "golang myers diff", "", ""},
		{"webfetch-zh", "read_url_content", `{"url":"https://go.dev/doc/effective_go"}`, "zh-Hans", IconGlobe, "读取网页 go.dev", "https://go.dev/doc/effective_go", "", ""},
		{"agent-zh", "invoke_subagent", `{"description":"审查代码","prompt":"check helper/"}`, "zh-Hans", IconAgent, "子代理：审查代码", "check helper/", "", ""},
		{"spawn-en", "spawn_agent", `{"prompt":"investigate"}`, "en", IconAgent, "Subagent: investigate", "investigate", "", ""},
		{"ask-en", "ask_question", `{"questions":[]}`, "en", IconQuestion, "Ask you a question", "", `"questions"`, ""},
		{"plan-zh", "exit_plan_mode", `{"plan":"1. step one"}`, "zh-Hans", IconChecklist, "提交计划", "1. step one", "", ""},
		{"plan-json-en", "exit_plan_mode", `{"other":true}`, "en", IconChecklist, "Submit plan", "", `"other": true`, ""},
		{"workflow-desc", "run_workflow", `{"Description":"run(() => a && b)\nnext()"}`, "zh-Hans", IconSparkle, "运行工作流", "run(() => a && b)\nnext()", "", ""},
		{"json-not-escaped", "mcp__demo__run", `{"skill":"x","args":"a => b"}`, "zh-Hans", IconPuzzle, "demo · run", "", "a => b", ""},
	})
	if got := PresentLook("run_command", rawJSON(`{}`), "zh-Hans").Title; got != "执行命令" {
		t.Fatalf("PresentLook fallback = %q", got)
	}
	for _, tc := range []struct {
		name, input, want string
	}{
		{"read_file", `{"file_path":"/workspace/app/Main.kt"}`, "/workspace/app/Main.kt"},
		{"write_file", `{"file_path":"/a/b.go","content":"package a"}`, "/a/b.go"},
		{"edit_file", `{"file_path":"/a/b.go","old_string":"old","new_string":"new"}`, "/a/b.go"},
		{"apply_patch", `{"path":"/w/demo.go"}`, "/w/demo.go"},
		{"read_file", `{"Path":"/workspace/app/Main.kt"}`, "/workspace/app/Main.kt"},
		{"write_file", `{"Path":"/workspace/New.kt","Content":"package app\n"}`, "/workspace/New.kt"},
		{"edit_file", `{"Path":"/workspace/Main.kt","Target":"a","Replacement":"b"}`, "/workspace/Main.kt"},
		{"run_command", `{"command":"ls"}`, ""},
		{"grep_search", `{"pattern":"foo","path":"/workspace"}`, ""},
	} {
		if got := PresentLook(tc.name, rawJSON(tc.input), "zh-Hans").Path; got != tc.want {
			t.Errorf("PresentLook(%s).Path = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPresentStepsTools(t *testing.T) {
	runPresentCases(t, []presentCase{
		{"steps-1-en", "update_steps", `{"steps":[{"title":"a"}]}`, "en", IconChecklist, "Update checklist (1)", "[ ] a", "", ""},
		{"steps-2-en", "update_steps", `{"steps":[{"title":"a"},{"title":"b"}]}`, "en", IconChecklist, "Update checklist (2)", "[ ] a\n[ ] b", "", ""},
		{"steps-2-zh", "update_steps", `{"steps":[{"title":"a"},{"title":"b"}]}`, "zh-Hans", IconChecklist, "更新步骤清单（2 项）", "[ ] a\n[ ] b", "", ""},
		{"steps-empty-zh", "update_steps", `{}`, "zh-Hans", IconChecklist, "更新步骤清单", "", "", ""},
		{"plan-2-en", "update_plan", `{"steps":[{"title":"a"},{"title":"b"}]}`, "en", IconChecklist, "Update checklist (2)", "[ ] a\n[ ] b", "", ""},
	})
}

func TestPresentAntigravityTools(t *testing.T) {
	runPresentCases(t, []presentCase{
		{"run_command", "run_command", `{"CommandLine":"go test ./...","toolSummary":"Run unit tests"}`, "zh-Hans", IconTerminal, "Run unit tests", "go test ./...", "", ""},
		{"read_file", "read_file", `{"Path":"/workspace/app/Main.kt"}`, "zh-Hans", IconCode, "读取 Main.kt", "/workspace/app/Main.kt", "", ""},
		{"view_file-image", "read_file", `{"Path":"/workspace/shots/a.webp"}`, "en", IconImage, "Read a.webp", "/workspace/shots/a.webp", "", ""},
		{"list_dir", "list_dir", `{"DirectoryPath":"/workspace/helper"}`, "en", IconFolder, "List directory helper", "/workspace/helper", "", ""},
		{"write_file", "write_file", `{"Path":"/workspace/New.kt","Content":"package app\n"}`, "zh-Hans", IconEdit, "写入 New.kt", "/workspace/New.kt\n\npackage app\n", "", ""},
		{"edit_file", "edit_file", `{"Path":"/workspace/Main.kt","Target":"val a = 1","Replacement":"val a = 2"}`, "zh-Hans", IconEdit, "编辑 Main.kt", "/workspace/Main.kt\n\n- val a = 1\n+ val a = 2", "", ""},
		{"edit_file-batch", "edit_file", `{"Path":"/workspace/Main.kt","Edits":[{"Target":"a = 1","Replacement":"a = 2"},{"Target":"b = 3","Replacement":"b = 4"}]}`, "zh-Hans", IconEdit, "编辑 Main.kt", "/workspace/Main.kt\n\n- a = 1\n+ a = 2\n\n- b = 3\n+ b = 4", "", ""},
		{"grep_search", "grep_search", `{"Query":"setHarness"}`, "zh-Hans", IconSearch, "搜索 setHarness", "", `"Query"`, ""},
		{"find_by_name-dir", "find_by_name", `{"SearchDirectory":"/workspace/helper"}`, "zh-Hans", IconSearch, "查找文件 helper", "", `"SearchDirectory"`, ""},
		{"search_web", "search_web", `{"query":"kotlin","domain":"kotlinlang.org"}`, "en", IconGlobe, "Search the web: kotlin", "kotlin\nkotlinlang.org", "", ""},
		{"read_url_content", "read_url_content", `{"Url":"https://example.com/a/b"}`, "en", IconGlobe, "Fetch example.com", "https://example.com/a/b", "", ""},
		{"invoke_subagent", "invoke_subagent", `{"Role":"Code Reviewer","TypeName":"research","Prompt":"audit diff"}`, "zh-Hans", IconAgent, "子代理：Code Reviewer", "audit diff", "", ""},
		{"ask_question", "ask_question", `{"questions":[]}`, "zh-Hans", IconQuestion, "向你提问", "", `"questions"`, ""},
		{"exit_plan_mode", "exit_plan_mode", `{"plan":"plan body"}`, "en", IconChecklist, "Submit plan", "plan body", "", ""},
		{"update_steps", "update_steps", `{"steps":[{"title":"第一步","status":"done"},{"title":"第二步","status":"in_progress"},{"title":"第三步","status":"pending"}]}`, "zh-Hans", IconChecklist, "更新步骤清单（3 项）", "[x] 第一步\n[~] 第二步\n[ ] 第三步", "", ""},
		{"update_steps-extra-statuses", "update_steps", `{"steps":[{"content":"跳过项","status":"skipped"},{"title":"失败项","status":"failed"},{"title":"取消项","status":"cancelled"},{"title":"进行中","status":"in-progress"}]}`, "zh-Hans", IconChecklist, "更新步骤清单（4 项）", "[-] 跳过项\n[!] 失败项\n[-] 取消项\n[~] 进行中", "", ""},
		{"update_steps-empty", "update_steps", `{}`, "en", IconChecklist, "Update checklist", "", "", ""},
		{"manage_task", "manage_task", `{"Action":"status","TaskId":"bg-1"}`, "zh-Hans", IconTimer, "后台任务：status bg-1", "", `"TaskId"`, ""},
		{"command_status-empty", "command_status", `{}`, "en", IconTimer, "Manage background task", "", "", ""},
		{"define_subagent", "define_subagent", `{"Name":"auditor","Description":"review code"}`, "en", IconAgent, "Subagent: auditor", "review code", "", ""},
		{"swarm-title", "swarm", `{"title":"重构"}`, "zh-Hans", IconAgent, "协同代理 · 重构", "", `"title"`, ""},
		{"swarm-add-zh", "swarm", `{"action":"add","name":"alpha","brief":"run tests"}`, "zh-Hans", IconAgent, "协同代理 · add alpha", "", `"brief"`, ""},
		{"swarm-kill-en", "swarm", `{"action":"kill","name":"beta"}`, "en", IconAgent, "Swarm · kill beta", "", `"action"`, ""},
		{"swarm-status", "swarm", `{"action":"status"}`, "zh-Hans", IconAgent, "协同代理 · status", "", `"action"`, ""},
		{"swarm-empty", "swarm", `{}`, "en", IconAgent, "Swarm", "", "", ""},
		{"post-message-zh", "post_message", `{"text":"@coordinator done"}`, "zh-Hans", IconAgent, "发帖到消息板 · @coordinator done", "@coordinator done", "", ""},
		{"post-message-channel-en", "post_message", `{"channel":"notes","text":"check #1"}`, "en", IconAgent, "Post to board · #notes", "#notes\n\ncheck #1", "", ""},
		{"post-message-empty-en", "post_message", `{}`, "en", IconAgent, "Post to board", "", "", ""},
		{"read-board-zero-zh", "read_board", `{"since":0}`, "zh-Hans", IconAgent, "读取消息板", "", `"since"`, ""},
		{"read-board-since-zh", "read_board", `{"since":4}`, "zh-Hans", IconAgent, "读取消息板（#4 起）", "", `"since"`, ""},
		{"read-board-since-channel-en", "read_board", `{"since":2,"channel":"notes"}`, "en", IconAgent, "Read board (from #2) · #notes", "", `"channel"`, ""},
		{"read-board-empty-en", "read_board", `{}`, "en", IconAgent, "Read board", "", "", ""},
		{"swarm-wait-zh", "swarm_wait", `{}`, "zh-Hans", IconTimer, "等待协同代理", "", "", ""},
		{"swarm-wait-en", "swarm_wait", `{"reason":"await workers"}`, "en", IconTimer, "Wait for swarm · await workers", "", `"reason"`, ""},
		{"schedule", "schedule", `{"DurationSeconds":60}`, "zh-Hans", IconTimer, "定时提醒", "", `"DurationSeconds"`, ""},
		{"send_message", "send_message", `{"Recipient":"a1"}`, "en", IconAgent, "Send agent message", "", `"Recipient"`, ""},
		{"send_message-body", "send_message", `{"Recipient":"a1","Message":"Report ready"}`, "zh-Hans", IconAgent, "发送代理消息", "Report ready", "", ""},
		{"run_workflow", "run_workflow", `{"Description":"fan out reviews"}`, "zh-Hans", IconSparkle, "运行工作流", "fan out reviews", "", ""},
		{"read_resource", "read_resource", `{"ServerName":"docs","Uri":"doc://1"}`, "en", IconPuzzle, "MCP resource · docs", "", `"ServerName"`, ""},
		{"call_mcp_tool", "call_mcp_tool", `{"ServerName":"github","ToolName":"list_prs"}`, "en", IconPuzzle, "github · list_prs", "", `"ToolName"`, ""},
		{"call_mcp_tool-empty", "call_mcp_tool", `{}`, "en", IconPuzzle, "Tool", "", "", ""},
	})
}

func TestPhoneToolsAndMCPFallback(t *testing.T) {
	for _, name := range []string{"mcp__zeta-phone-use__tap", "mcp__zeta_phone_use__tap", "mcp__phone__tap"} {
		if tool, ok := PhoneToolSuffix(name); !ok || tool != "tap" {
			t.Fatalf("PhoneToolSuffix(%q) = (%q, %v)", name, tool, ok)
		}
	}
	for _, empty := range []string{"mcp__zeta-phone-use__", "mcp__zeta_phone_use__", "mcp__phone__"} {
		if _, ok := PhoneToolSuffix(empty); ok {
			t.Fatalf("empty phone suffix %q should not match", empty)
		}
	}
	if _, ok := PhoneToolSuffix("mcp__github__issue"); ok {
		t.Fatalf("non-phone mcp tool should not match")
	}

	runPresentCases(t, []presentCase{
		{"zeta-phone-use-shell-zh", "mcp__zeta-phone-use__shell", `{"command":"pm list packages"}`, "zh-Hans", IconTerminal, "手机 · 命令行", "pm list packages", "", "shell"},
		{"zeta-phone-use-codex-tap", "mcp__zeta_phone_use__tap", `{"match":"确定"}`, "zh-Hans", IconTap, "手机 · 点按", "", `"match"`, "tap"},
		{"call-mcp-zeta-phone-use-uri", "call_mcp_tool", `{"ServerName":"zeta-phone-use","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`, "zh-Hans", IconLink, "手机 · 打开应用", "", `"ServerName"`, "open_app"},
		{"call-mcp-zeta-phone-use-shell", "call_mcp_tool", `{"ServerName":"zeta-phone-use","ToolName":"shell","Arguments":{"command":"id"}}`, "en", IconTerminal, "Phone · Shell", "id", "", "shell"},
		{"phone-shell-zh", "mcp__phone__shell", `{"command":"pm list packages"}`, "zh-Hans", IconTerminal, "手机 · 命令行", "pm list packages", "", "shell"},
		{"phone-shell-en", "mcp__phone__shell", `{"command":"getprop"}`, "en", IconTerminal, "Phone · Shell", "getprop", "", "shell"},
		{"phone-tap", "mcp__phone__tap", `{"match":"确定"}`, "zh-Hans", IconTap, "手机 · 点按", "", `"match"`, "tap"},
		{"phone-long-press", "mcp__phone__long_press", `{"node":2}`, "en", IconTap, "Phone · Long press", "", `"node"`, "long_press"},
		{"phone-swipe", "mcp__phone__swipe", `{}`, "zh-Hans", IconSwipe, "手机 · 滑动", "", "", "swipe"},
		{"phone-scroll", "mcp__phone__scroll", `{"direction":"down"}`, "zh-Hans", IconSwipe, "手机 · 滚动", "", `"direction"`, "scroll"},
		{"phone-wait", "mcp__phone__wait", `{"seconds":2}`, "en", IconTimer, "Phone · Wait", "", `"seconds"`, "wait"},
		{"phone-open-app", "mcp__phone__open_app", `{"package":"com.demo"}`, "zh-Hans", IconPhone, "手机 · 打开应用", "", `"package"`, "open_app"},
		{"phone-open-uri", "mcp__phone__open_app", `{"uri":"https://example.com"}`, "zh-Hans", IconLink, "手机 · 打开应用", "", `"uri"`, "open_app"},
		{"phone-browser", "mcp__phone__browser", `{"action":"open"}`, "en", IconGlobe, "Phone · Browser", "", `"action"`, "browser"},
		{"phone-screen", "mcp__phone__screen", `{}`, "zh-Hans", IconPhone, "手机 · 读取屏幕", "", "", "screen"},
		{"call-mcp-phone-uri", "call_mcp_tool", `{"ServerName":"phone","ToolName":"open_app","Arguments":{"uri":"tel:10086"}}`, "zh-Hans", IconLink, "手机 · 打开应用", "", `"ServerName"`, "open_app"},
		{"call-mcp-phone-shell", "call_mcp_tool", `{"ServerName":"phone","ToolName":"shell","Arguments":{"command":"id"}}`, "en", IconTerminal, "Phone · Shell", "id", "", "shell"},
		{"phone-unknown-fallback", "mcp__zeta-phone-use__custom_future", `{}`, "zh-Hans", IconPhone, "手机 · custom_future", "", "", "custom_future"},
		{"mcp-double-underscore", "mcp__github__create_issue", `{"title":"bug"}`, "zh-Hans", IconPuzzle, "github · create_issue", "", `"title"`, ""},
		{"mcp-command-keeps-json", "mcp__ide__dispatch", `{"command":"format","target":"file.go"}`, "zh-Hans", IconPuzzle, "ide · dispatch", "", `"command": "format"`, ""},
		{"generic-custom", "CustomTool", `{"k":1}`, "zh-Hans", IconWrench, "CustomTool", "", `"k"`, ""},
		{"generic-command-only", "custom_shell", `{"command":"git push --force"}`, "zh-Hans", IconWrench, "custom_shell", "$ git push --force", "", ""},
		{"generic-command-extra", "custom_shell", `{"command":"rm -rf build","cwd":"/tmp"}`, "zh-Hans", IconWrench, "custom_shell", "$ rm -rf build\n\n{\n  \"cwd\": \"/tmp\"\n}", "", ""},
		{"generic-blank", "   ", ``, "en", IconWrench, "Tool", "", "", ""},
	})
}

func TestStepPresentAndJSON(t *testing.T) {
	thinking := Step{Kind: StepThinking, ID: "t1", Text: "hmm"}
	if got := thinking.Present("zh-Hans"); !reflect.DeepEqual(got, ToolPresentation{}) {
		t.Fatalf("thinking step presentation = %+v, want zero", got)
	}
	toolStep := Step{
		Kind:  StepTool,
		ID:    "u1",
		Name:  "mcp__phone__tap",
		Input: rawJSON(`{"match":"确定"}`),
	}
	got := toolStep.Present("zh-Hans")
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["icon"] != "tap" || decoded["title"] != "手机 · 点按" || decoded["phone_tool"] != "tap" {
		t.Fatalf("unexpected json: %s", b)
	}
	nonPhone, err := json.Marshal(PresentTool("Read", rawJSON(`{"file_path":"/a.go"}`), "en"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(nonPhone), "phone_tool") {
		t.Fatalf("non-phone presentation should omit phone_tool: %s", nonPhone)
	}
}

func TestSwarmLaunchMark(t *testing.T) {
	for input, want := range map[string]bool{`{"action":"add","name":"a"}`: true, `{"action":"kill","name":"a"}`: false, `{"action":"title","title":"x"}`: false} {
		if got := PresentLook("swarm", json.RawMessage(input), "").Swarm; got != want {
			t.Errorf("%s：%v，要 %v", input, got, want)
		}
	}
}

func TestPresentToolAndCompactPhoneInputPreserveBigIntegers(t *testing.T) {
	const (
		bigPos = "9007199254740993"
		bigNeg = "-9007199254740993"
		maxU64 = "18446744073709551615"
	)
	raw := rawJSON(`{"id":` + bigPos + `,"neg":` + bigNeg + `,"u64":` + maxU64 + `,"nested":{"seq":` + bigPos + `}}`)
	got := PresentTool("mcp__demo__query", raw, "zh-Hans")
	for _, want := range []string{bigPos, bigNeg, maxU64} {
		if !strings.Contains(got.Detail, want) {
			t.Fatalf("PresentTool 丢失大整数精度，缺少 %s：\n%s", want, got.Detail)
		}
	}
	if strings.Contains(got.Detail, "9007199254740992") || strings.Contains(got.Detail, "e+") {
		t.Fatalf("PresentTool 不应经 float64 改写大整数：\n%s", got.Detail)
	}

	// CompactPhoneInput 在触发字段裁剪重序列化时也须保留大整数原样。
	longText := strings.Repeat("a", maxCompactFieldBytes+64)
	phoneRaw := rawJSON(`{"id":` + bigPos + `,"text":"` + longText + `"}`)
	compacted := string(CompactPhoneInput(phoneRaw))
	if !strings.Contains(compacted, bigPos) || strings.Contains(compacted, "9007199254740992") || strings.Contains(compacted, "e+") {
		t.Fatalf("CompactPhoneInput 丢失大整数精度：%s", compacted)
	}
}

func TestIntArgFloat64Validation(t *testing.T) {
	cases := []struct {
		name   string
		val    any
		want   int64
		wantOK bool
	}{
		{"普通整数浮点", float64(42), 42, true},
		{"负整数浮点", float64(-3), -3, true},
		{"最小 int64 边界", float64(-0x1p63), math.MinInt64, true},
		{"低于最小 int64 边界", math.Nextafter(-0x1p63, math.Inf(-1)), 0, false},
		{"达到 2^63 溢出", float64(0x1p63), 0, false},
		{"非整数浮点", 3.5, 0, false},
		{"NaN", math.NaN(), 0, false},
		{"正无穷", math.Inf(1), 0, false},
		{"负无穷", math.Inf(-1), 0, false},
	}
	for _, tc := range cases {
		got, ok := intArg(map[string]any{"n": tc.val}, "n")
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("%s：got (%d, %v), want (%d, %v)", tc.name, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestPresentPhoneReleaseGui(t *testing.T) {
	cases := []struct {
		name  string
		tool  string
		input string
	}{
		{"mcp_hyphen", "mcp__zeta-phone-use__release_gui", `{}`},
		{"mcp_underscore", "mcp__zeta_phone_use__release_gui", `{}`},
		{"call_mcp_tool", "call_mcp_tool", `{"ServerName":"zeta-phone-use","ToolName":"release_gui","Arguments":{}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zh := PresentTool(tc.tool, json.RawMessage(tc.input), "zh-Hans")
			if zh.Title != "手机 · 释放屏幕" || zh.TitleCode != "chatToolPhoneReleaseGui" {
				t.Fatalf("zh title/code = (%q, %q), want (手机 · 释放屏幕, chatToolPhoneReleaseGui)", zh.Title, zh.TitleCode)
			}
			if zh.Icon != IconPhone || zh.Act != ActPhone || zh.PhoneTool != "release_gui" {
				t.Fatalf("unexpected look: %+v", zh.Look)
			}
			en := PresentTool(tc.tool, json.RawMessage(tc.input), "en")
			if en.Title != "Phone · Release screen" || en.TitleIn("en") != "Phone · Release screen" {
				t.Fatalf("en title = %q, want Phone · Release screen", en.Title)
			}
		})
	}
}

func TestPresentPhoneRunGuiTask(t *testing.T) {
	exact40 := strings.Repeat("测", 40)
	over40 := strings.Repeat("测", 45)
	cases := []struct {
		label      string
		name       string
		input      string
		wantZh     string
		wantEn     string
		wantCode   string
		wantNested bool
	}{
		{
			label:    "empty-input",
			name:     "mcp__zeta-phone-use__run_gui_task",
			input:    `{}`,
			wantZh:   "手机 · 快速操作",
			wantEn:   "Phone · Quick action",
			wantCode: "chatToolPhoneRunGuiTask",
		},
		{
			label:    "blank-task",
			name:     "mcp__zeta-phone-use__run_gui_task",
			input:    `{"task":"  \r\n \t \n  "}`,
			wantZh:   "手机 · 快速操作",
			wantEn:   "Phone · Quick action",
			wantCode: "chatToolPhoneRunGuiTask",
		},
		{
			label:    "single-line",
			name:     "mcp__zeta-phone-use__run_gui_task",
			input:    `{"task":"打开设置并关闭蓝牙"}`,
			wantZh:   "手机 · 快速操作 · 打开设置并关闭蓝牙",
			wantEn:   "Phone · Quick action · 打开设置并关闭蓝牙",
			wantCode: "chatToolTitleWith",
		},
		{
			label:    "codex-underscore-multiline",
			name:     "mcp__zeta_phone_use__run_gui_task",
			input:    `{"task":"\n  \r\n  打开微信查看未读消息  \r\n然后返回桌面"}`,
			wantZh:   "手机 · 快速操作 · 打开微信查看未读消息",
			wantEn:   "Phone · Quick action · 打开微信查看未读消息",
			wantCode: "chatToolTitleWith",
		},
		{
			label:    "exact-40-runes-no-trunc",
			name:     "mcp__zeta-phone-use__run_gui_task",
			input:    `{"task":"` + exact40 + `\n第二行"}`,
			wantZh:   "手机 · 快速操作 · " + exact40,
			wantEn:   "Phone · Quick action · " + exact40,
			wantCode: "chatToolTitleWith",
		},
		{
			label:    "over-40-runes-truncated",
			name:     "mcp__zeta-phone-use__run_gui_task",
			input:    `{"task":"` + over40 + `\n忽略第二行"}`,
			wantZh:   "手机 · 快速操作 · " + exact40 + "…",
			wantEn:   "Phone · Quick action · " + exact40 + "…",
			wantCode: "chatToolTitleWith",
		},
		{
			label:      "call-mcp-tool-nested-args",
			name:       "call_mcp_tool",
			input:      `{"ServerName":"zeta-phone-use","ToolName":"run_gui_task","Arguments":{"task":"查明天北京天气\n并截图","display":"auto"}}`,
			wantZh:     "手机 · 快速操作 · 查明天北京天气",
			wantEn:     "Phone · Quick action · 查明天北京天气",
			wantCode:   "chatToolTitleWith",
			wantNested: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			zh := PresentTool(tc.name, json.RawMessage(tc.input), "zh-Hans")
			if zh.Title != tc.wantZh || zh.TitleCode != tc.wantCode {
				t.Fatalf("zh title/code = (%q, %q), want (%q, %q)", zh.Title, zh.TitleCode, tc.wantZh, tc.wantCode)
			}
			if zh.Icon != IconSparkle {
				t.Fatalf("icon = %q, want %q", zh.Icon, IconSparkle)
			}
			if zh.Act != "" {
				t.Fatalf("act = %q, want empty (independent card)", zh.Act)
			}
			if zh.PhoneTool != "run_gui_task" {
				t.Fatalf("phone_tool = %q, want run_gui_task", zh.PhoneTool)
			}
			if tc.wantNested && zh.PhoneArgs == nil {
				t.Fatal("call_mcp_tool should populate PhoneArgs")
			}
			if !tc.wantNested && zh.PhoneArgs != nil {
				t.Fatalf("direct tool should not populate PhoneArgs, got %v", zh.PhoneArgs)
			}

			// 校验 Look JSON 往返后多语言出字与直接调用一致。
			rawLook, err := json.Marshal(zh.Look)
			if err != nil {
				t.Fatal(err)
			}
			var decoded Look
			if err := json.Unmarshal(rawLook, &decoded); err != nil {
				t.Fatal(err)
			}
			if gotZh := decoded.TitleIn("zh-Hans"); gotZh != tc.wantZh {
				t.Fatalf("round-trip zh = %q, want %q", gotZh, tc.wantZh)
			}
			if gotEn := decoded.TitleIn("en"); gotEn != tc.wantEn {
				t.Fatalf("round-trip en = %q, want %q", gotEn, tc.wantEn)
			}

			en := PresentTool(tc.name, json.RawMessage(tc.input), "en")
			if en.Title != tc.wantEn {
				t.Fatalf("en title = %q, want %q", en.Title, tc.wantEn)
			}
		})
	}
}
