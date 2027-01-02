package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/prompt"
)

func TestMatchesPermRules(t *testing.T) {
	cases := []struct {
		name  string
		tool  string
		input string
		rules []string
		want  bool
	}{
		{
			name:  "带参数模式的拒绝规则不误杀同工具其他调用",
			tool:  "run_command",
			input: `{"CommandLine":"ls -la"}`,
			rules: []string{"run_command(rm -rf *)"},
			want:  false,
		},
		{
			name:  "带参数模式的拒绝规则精确命中目标命令",
			tool:  "run_command",
			input: `{"CommandLine":"rm -rf /tmp/foo"}`,
			rules: []string{"run_command(rm -rf *)"},
			want:  true,
		},
		{
			name:  "裸工具名匹配全部调用",
			tool:  "run_command",
			input: `{"CommandLine":"echo hi"}`,
			rules: []string{"run_command"},
			want:  true,
		},
		{
			name:  "工具通配匹配全部调用",
			tool:  "run_command",
			input: `{"CommandLine":"echo hi"}`,
			rules: []string{"run_command(*)"},
			want:  true,
		},
		{
			name:  "agy 原生 command 前缀通配命中",
			tool:  "run_command",
			input: `{"CommandLine":"git status"}`,
			rules: []string{"command(git:*)"},
			want:  true,
		},
		{
			name:  "agy 原生 command 前缀通配不误杀相邻前缀",
			tool:  "run_command",
			input: `{"CommandLine":"gitk"}`,
			rules: []string{"command(git:*)"},
			want:  false,
		},
		{
			name:  "agy 原生 command 精确匹配不误杀其他命令",
			tool:  "run_command",
			input: `{"CommandLine":"git push"}`,
			rules: []string{"command(git status)"},
			want:  false,
		},
		{
			name:  "agy 原生 command 通配",
			tool:  "run_command",
			input: `{"CommandLine":"whoami"}`,
			rules: []string{"command(*)"},
			want:  true,
		},
		{
			name:  "agy 原生 mcp 精确匹配 server/tool",
			tool:  "mcp__github__create_issue",
			input: `{}`,
			rules: []string{"mcp(github/create_issue)"},
			want:  true,
		},
		{
			name:  "agy 原生 mcp 不误杀同 server 其他工具",
			tool:  "mcp__github__list_issues",
			input: `{}`,
			rules: []string{"mcp(github/create_issue)"},
			want:  false,
		},
		{
			name:  "agy 原生 mcp 服务器级通配",
			tool:  "mcp__github__list_issues",
			input: `{}`,
			rules: []string{"mcp(github/*)"},
			want:  true,
		},
		{
			name:  "agy 原生 mcp 全量通配不匹配内置工具",
			tool:  "run_command",
			input: `{"CommandLine":"ls"}`,
			rules: []string{"mcp(*)"},
			want:  false,
		},
		{
			name:  "agy 原生 write_file 路径通配命中 edit_file",
			tool:  "edit_file",
			input: `{"Path":"/etc/hosts"}`,
			rules: []string{"write_file(/etc/*)"},
			want:  true,
		},
		{
			name:  "agy 原生 write_file 路径通配不误杀其他路径",
			tool:  "edit_file",
			input: `{"Path":"/tmp/a.go"}`,
			rules: []string{"write_file(/etc/*)"},
			want:  false,
		},
		{
			name:  "agy 原生 read_file 路径通配命中",
			tool:  "read_file",
			input: `{"Path":"/app/.env"}`,
			rules: []string{"read_file(*.env)"},
			want:  true,
		},
		{
			name:  "agy 原生 read_url 命中",
			tool:  "read_url_content",
			input: `{"Url":"https://example.com/docs"}`,
			rules: []string{"read_url(*example.com*)"},
			want:  true,
		},
		{
			name:  "agy 原生 unsandboxed 仅匹配非沙箱命令",
			tool:  "run_command",
			input: `{"CommandLine":"ls","unsandboxed":true}`,
			rules: []string{"unsandboxed(*)"},
			want:  true,
		},
		{
			name:  "agy 原生 unsandboxed 不误杀普通命令",
			tool:  "run_command",
			input: `{"CommandLine":"ls"}`,
			rules: []string{"unsandboxed(*)"},
			want:  false,
		},
		{
			name:  "未归一化 mcp 工具名支持服务通配符",
			tool:  "mcp_github_create_issue",
			input: `{}`,
			rules: []string{"mcp(git*)"},
			want:  true,
		},
		{
			name:  "未归一化 mcp 工具名支持全通配符",
			tool:  "mcp_github_create_issue",
			input: `{}`,
			rules: []string{"mcp(*/*)"},
			want:  true,
		},
		{
			name:  "畸形规则不匹配",
			tool:  "run_command",
			input: `{"CommandLine":"ls"}`,
			rules: []string{"run_command(ls"},
			want:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := lazyPermInput{raw: json.RawMessage(tc.input)}
			got := matchesParsedPermRules(tc.tool, &in, bridgekit.ParsePermRules(tc.rules))
			if got != tc.want {
				t.Fatalf("matchesParsedPermRules(%q, %s, %v) = %v, want %v", tc.tool, tc.input, tc.rules, got, tc.want)
			}
		})
	}
}

func TestPermissionAllowDenyAndWithdraw(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)

	b.controlApplyFlagSettings("cfg-1", bridgeproto.ControlRequestBody{
		RequestID: "cfg-1",
		Action:    bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{
			"permissions": {
				"allow": ["command(git status)", "mcp(phone/report_scheduled_run)"],
				"deny": ["command(rm -rf *)", "mcp(phone/create_scheduled_task)"]
			}
		}`),
	})
	out.Reset()
	acpOut.Reset()

	b.onPermissionRequest(json.RawMessage("1"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-1","name":"run_command","kind":"execute","rawInput":{"CommandLine":"git status"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if out.Len() != 0 {
		t.Fatalf("allow 规则命中时不应转发确认给用户：%s", out.String())
	}
	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-allow" {
		t.Fatalf("allow 规则未自动选择 opt-allow：%v", replies)
	}
	acpOut.Reset()

	b.onPermissionRequest(json.RawMessage("2"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-2","name":"run_command","kind":"execute","rawInput":{"CommandLine":"rm -rf /tmp/x"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if out.Len() != 0 {
		t.Fatalf("deny 规则命中时不应转发确认给用户：%s", out.String())
	}
	replies = decodeLines(t, &acpOut)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-deny" {
		t.Fatalf("deny 规则未自动选择 opt-deny：%v", replies)
	}
	acpOut.Reset()

	// 未命中 allow 也未命中 deny（即使是同一个工具 run_command）：必须交由用户确认
	b.onPermissionRequest(json.RawMessage("3"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-3","name":"run_command","kind":"execute","rawInput":{"CommandLine":"echo ok"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if acpOut.Len() != 0 {
		t.Fatalf("未命中规则的调用不应自动回复 ACP：%s", acpOut.String())
	}
	if len(b.prompts.Snapshot()) != 1 {
		t.Fatalf("未命中规则的调用应登记为待确认，当前 %d", len(b.prompts.Snapshot()))
	}
	b.prompts.DrainAll()
	out.Reset()

	b.controlApplyFlagSettings("cfg-2", bridgeproto.ControlRequestBody{
		RequestID:   "cfg-2",
		Action:      bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{"permissions":null}`),
	})
	out.Reset()
	acpOut.Reset()
	b.onPermissionRequest(json.RawMessage("4"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-4","name":"run_command","kind":"execute","rawInput":{"CommandLine":"git status"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if acpOut.Len() != 0 || len(b.prompts.Snapshot()) != 1 {
		t.Fatalf("撤回规则后应恢复人工确认：acpOut=%s prompts=%d", acpOut.String(), len(b.prompts.Snapshot()))
	}
}

func TestAllowAllExemptsExitPlanMode(t *testing.T) {
	for _, tool := range []string{"exit_plan_mode", "ExitPlanMode"} {
		t.Run(tool, func(t *testing.T) {
			var out, acpOut bytes.Buffer
			b := newTestBridge(&out, &acpOut)
			b.allowAll = true

			b.onPermissionRequest(json.RawMessage("10"), json.RawMessage(`{
				"sessionId":"s1",
				"toolCall":{"toolCallId":"tc-plan","name":"`+tool+`","kind":"other","rawInput":{"plan":"# 方案"}},
				"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
			}`))
			if acpOut.Len() != 0 {
				t.Fatalf("allowAll 开启时 %s 不得自动放行：%s", tool, acpOut.String())
			}
			snap := b.prompts.Snapshot()
			if len(snap) != 1 {
				t.Fatalf("allowAll 开启时 %s 应交由用户审阅，prompts=%d", tool, len(snap))
			}
			p := prompt.Parse(snap[0])
			if p == nil || !p.IsPlan {
				t.Fatalf("发给客户端的请求应识别为计划审批：%+v", p)
			}
		})
	}
}

func TestAskQuestionRoundTripThroughBridgeAndPrompt(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.allowAll = true

	b.onPermissionRequest(json.RawMessage("20"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{
			"toolCallId":"tc-ask",
			"name":"ask_question",
			"kind":"other",
			"rawInput":{"questions":[{"question":"选择模式？","options":["快速","完整"],"is_multi_select":true}]}
		},
		"options":[{"optionId":"opt-allow","name":"Submit","kind":"allow_once"},{"optionId":"opt-deny","name":"Cancel","kind":"reject_once"}]
	}`))
	snap := b.prompts.Snapshot()
	if acpOut.Len() != 0 || len(snap) != 1 {
		t.Fatalf("ask_question 应交由用户回答：acpOut=%s prompts=%d", acpOut.String(), len(snap))
	}

	p := prompt.Parse(snap[0])
	if p == nil || len(p.Questions) != 1 || !p.Questions[0].MultiSelect || len(p.Questions[0].Options) != 2 {
		t.Fatalf("prompt.Parse 未正确解析 agy ask_question：%+v", p)
	}
	resp, err := p.RespondBus(prompt.Reply{
		Kind:    prompt.ReplyAnswer,
		Answers: map[string]string{"选择模式？": "快速, 完整"},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.handlePermissionResponse(resp)

	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 {
		t.Fatalf("got %d ACP replies, want 1", len(replies))
	}
	res := replies[0]["result"].(map[string]any)
	meta := res["_meta"].(map[string]any)
	updated := meta["updatedInput"].(map[string]any)
	answers := updated["answers"].(map[string]any)
	if answers["选择模式？"] != "快速, 完整" {
		t.Fatalf("updatedInput.answers = %v, want 快速, 完整", answers)
	}
}

func TestAgy161PermissionAndInferenceParity(t *testing.T) {
	// 1) list_resources / read_resource 命中 mcp(server/*) 规则，File/domain 命中对应通配规则
	rules := bridgekit.ParsePermRules([]string{
		"mcp(docs/*)",
		"read_file(/workspace/*)",
		"search_web(example.com)",
	})
	for _, c := range []struct {
		name, tool string
		input      string
	}{
		{"list_resources", "list_resources", `{"ServerName":"docs"}`},
		{"read_resource", "read_resource", `{"ServerName":"docs","Uri":"doc://1"}`},
		{"read_file File", "read_file", `{"File":"/workspace/a.go"}`},
		{"search_web domain", "search_web", `{"domain":"example.com"}`},
	} {
		in := lazyPermInput{raw: json.RawMessage(c.input)}
		if !matchesParsedPermRules(c.tool, &in, rules) {
			t.Errorf("%s 应命中权限规则：tool=%s input=%s", c.name, c.tool, c.input)
		}
	}

	// 2) onPermissionRequest 在 rawInput 为空时使用 locations[0].path 兜底参与路径权限匹配
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.allowedTools = bridgekit.ParsePermRules([]string{"read_file(/workspace/*)"})
	b.onPermissionRequest(json.RawMessage("30"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-loc","kind":"read","locations":[{"path":"/workspace/a.go"}]},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 1 {
		t.Fatalf("locations 兜底路径应自动放行，收到 ACP 回复 %d 条", len(replies))
	}

	// 3) inferFromInputKeysFor 识别批量 edit_file（Path+Edits）与大写 Query 的 search_web
	if got := inferFromInputKeysFor(map[string]any{"Path": "/w/a.go", "Edits": []any{}}, "edit", "", ""); got != "edit_file" {
		t.Errorf("批量 edit_file 推断 = %q, want edit_file", got)
	}
	if got := inferFromInputKeysFor(map[string]any{"Query": "golang"}, "fetch", "", ""); got != "search_web" {
		t.Errorf("大写 Query search_web 推断 = %q, want search_web", got)
	}
}

func TestUploadedFilesCacheAutoAllowsReadOnlyAndBlocksSymlinkEscape(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ZETA_NAME", "zeta-test")
	filesDir := home + "/.cache/zeta-test/files/ab12cd34"
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	goodImg := filesDir + "/shot.png"
	if err := os.WriteFile(goodImg, []byte("PNGDATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	secret := home + "/secret.key"
	if err := os.WriteFile(secret, []byte("NOPE"), 0o600); err != nil {
		t.Fatal(err)
	}
	escapeLink := filesDir + "/escape.png"
	if err := os.Symlink(secret, escapeLink); err != nil {
		t.Fatal(err)
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.home = home

	// 1. allowAll=false 时读取上传缓存目录下的真实文件应自动放行 allow_once
	b.onPermissionRequest(json.RawMessage("41"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-up-ok","name":"read_file","kind":"read","rawInput":{"Path":"`+goodImg+`"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 1 {
		t.Fatalf("上传缓存目录内的真实文件应自动批准 read_file，实际回复 %d 条", len(replies))
	}

	// 2. 写入工具绝不自动放行
	acpOut.Reset()
	out.Reset()
	b.onPermissionRequest(json.RawMessage("42"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-up-write","name":"write_file","kind":"edit","rawInput":{"Path":"`+goodImg+`"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 0 {
		t.Fatalf("写入上传缓存目录不应自动批准，实际回复 %d 条", len(replies))
	}

	// 3. 指向目录外的软链逃逸绝不自动放行
	acpOut.Reset()
	out.Reset()
	b.onPermissionRequest(json.RawMessage("43"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-up-esc","name":"read_file","kind":"read","rawInput":{"Path":"`+escapeLink+`"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 0 {
		t.Fatalf("软链逃逸路径不应自动批准，实际回复 %d 条", len(replies))
	}

	// 4. toACPPromptBlocks 直接从 Ref 读取原图字节，不存在时安全跳过
	blocks := toACPPromptBlocks([]bridgeproto.ContentBlock{
		{Type: "image", Ref: goodImg},
		{Type: "image", Ref: filesDir + "/missing.png"},
		{Type: "text", Text: "看图"},
	})
	if len(blocks) != 2 || blocks[0]["type"] != "image" || blocks[0]["mimeType"] != "image/png" || blocks[1]["type"] != "text" {
		t.Fatalf("toACPPromptBlocks Ref 解析错误：%v", blocks)
	}
}

func TestHandlePermissionResponseDenyIgnoresNonRejectOptionID(t *testing.T) {
	opts := []acpPermOpt{
		{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
		{OptionID: "allow_always", Name: "Allow always", Kind: "allow_always"},
		{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
		{OptionID: "conflict", Name: "Conflict A", Kind: "allow_once"},
		{OptionID: "conflict", Name: "Conflict B", Kind: "reject_once"},
	}
	for _, tc := range []struct {
		name        string
		resp        bridgeproto.PermissionResponseBody
		wantOutcome string
		wantOptID   string
	}{
		{
			name:        "deny_ignores_allow_always",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r1", Behavior: "deny", OptionID: "allow_always", Message: "no"},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "deny_ignores_allow_once_with_interrupt",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r2", Behavior: "deny", OptionID: "allow_once", Interrupt: true},
			wantOutcome: "cancelled",
		},
		{
			name:        "deny_ignores_conflicting_option_id",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r3", Behavior: "deny", OptionID: "conflict"},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "deny_allows_valid_reject_option_id_without_updated_input",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r4", Behavior: "deny", OptionID: "reject_once", UpdatedInput: json.RawMessage(`{"x":1}`), SetMode: "bypassPermissions"},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "deny_trims_whitespace_around_reject_option_id",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r5", Behavior: "deny", OptionID: " reject_once "},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "allow_trims_whitespace_around_option_id",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r6", Behavior: "allow", OptionID: " allow_once "},
			wantOutcome: "selected",
			wantOptID:   "allow_once",
		},
		{
			name:        "allow_with_reject_option_id_fails_closed_without_set_mode",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r7", Behavior: "allow", OptionID: " reject_once ", SetMode: "bypassPermissions", UpdatedInput: json.RawMessage(`{"x":1}`)},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "unknown_option_id_fails_closed",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r8", Behavior: "allow", OptionID: "does_not_exist", SetMode: "bypassPermissions"},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "conflicting_option_id_fails_closed",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r9", Behavior: "", Outcome: "selected", OptionID: "conflict", SetMode: "bypassPermissions"},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
		{
			name:        "selected_reject_option_without_behavior_clears_meta",
			resp:        bridgeproto.PermissionResponseBody{RequestID: "r10", Behavior: "", Outcome: "selected", OptionID: " reject_once ", SetMode: "bypassPermissions", UpdatedInput: json.RawMessage(`{"x":1}`)},
			wantOutcome: "selected",
			wantOptID:   "reject_once",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, acpOut bytes.Buffer
			b := newTestBridge(&out, &acpOut)
			b.prompts.Register(tc.resp.RequestID, nil, pendingPrompt{
				rpcID:   json.RawMessage("99"),
				kind:    "permission",
				options: opts,
			})
			b.handlePermissionResponse(tc.resp)
			replies := decodeLines(t, &acpOut)
			if len(replies) != 1 {
				t.Fatalf("got %d ACP replies, want 1", len(replies))
			}
			res := replies[0]["result"].(map[string]any)
			outcome := res["outcome"].(map[string]any)
			if outcome["outcome"] != tc.wantOutcome {
				t.Fatalf("outcome = %v, want %q", outcome, tc.wantOutcome)
			}
			if tc.wantOptID != "" && outcome["optionId"] != tc.wantOptID {
				t.Fatalf("optionId = %v, want %q", outcome["optionId"], tc.wantOptID)
			}
			if tc.wantOptID == "" {
				if _, exists := outcome["optionId"]; exists {
					t.Fatalf("cancelled outcome must not include optionId: %v", outcome)
				}
			}
			if meta, ok := res["_meta"].(map[string]any); ok {
				if _, leaked := meta["updatedInput"]; leaked {
					t.Fatalf("deny reply must not forward updatedInput: %v", meta)
				}
			}
		})
	}
}

func TestMatchAnswerOptionTrimsAndSkipsEmptyID(t *testing.T) {
	opts := []acpPermOpt{
		{OptionID: "  opt-ws  ", Name: "Custom", Kind: "allow_once"},
		{OptionID: "", Name: "EmptyID", Kind: "reject_once"},
		{OptionID: "allow_always", Name: "Always", Kind: "allow_always"},
	}
	if got := matchAnswerOption(opts, json.RawMessage(`{"answers":{"q":"opt-ws"}}`)); got != "opt-ws" {
		t.Fatalf("matchAnswerOption 含首尾空白 optionId 应匹配并返回规整 ID，got=%q want=%q", got, "opt-ws")
	}
	if got := matchAnswerOption(opts, json.RawMessage(`{"answers":{"q":"EmptyID"}}`)); got != "" {
		t.Fatalf("matchAnswerOption 必须跳过空 optionId 选项，got=%q want empty", got)
	}
	if got := matchAnswerOption(opts, json.RawMessage(`{"answers":{"q":"Custom"}}`)); got != "opt-ws" {
		t.Fatalf("matchAnswerOption 按 Name 命中时也应返回规整 ID，got=%q want=%q", got, "opt-ws")
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.prompts.Register("r-ans-ws", nil, pendingPrompt{
		rpcID:   json.RawMessage("100"),
		kind:    "permission",
		options: opts,
	})
	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID:    "r-ans-ws",
		Behavior:     "allow",
		UpdatedInput: json.RawMessage(`{"answers":{"q":"opt-ws"}}`),
	})
	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 {
		t.Fatalf("got %d ACP replies, want 1", len(replies))
	}
	outcome := replies[0]["result"].(map[string]any)["outcome"].(map[string]any)
	if outcome["optionId"] != "opt-ws" {
		t.Fatalf("handlePermissionResponse 答案命中含空白 optionId 应回传规整 ID，got=%v want=opt-ws", outcome["optionId"])
	}
}

func TestHandlePermissionResponseAllowNoMatchFailsClosed(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.prompts.Register("r-no-allow", nil, pendingPrompt{
		rpcID: json.RawMessage("101"),
		kind:  "permission",
		options: []acpPermOpt{
			{OptionID: "reject_only", Name: "Reject", Kind: "reject_once"},
			{OptionID: "mystery", Name: "Mystery", Kind: "unknown_kind"},
		},
	})
	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID: "r-no-allow",
		Behavior:  "allow",
		SetMode:   "bypassPermissions",
	})
	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 {
		t.Fatalf("got %d ACP replies, want 1", len(replies))
	}
	outcome := replies[0]["result"].(map[string]any)["outcome"].(map[string]any)
	if outcome["outcome"] != "selected" || outcome["optionId"] != "reject_only" {
		t.Fatalf("无可用允许选项时必须 fail-closed 拒绝而非回退 options[0]: %v", outcome)
	}
}

func TestHandlePermissionResponseElicitQuestionDenyWithSelected(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.prompts.Register("r-elicit-deny", nil, pendingPrompt{
		rpcID: json.RawMessage("102"),
		kind:  "permission",
		elicitQuestions: &elicitQuestionMap{
			questions: []elicitMappedQuestion{{key: "choice", question: "Pick one?"}},
		},
	})
	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID:    "r-elicit-deny",
		Behavior:     "deny",
		Outcome:      "selected",
		UpdatedInput: json.RawMessage(`{"answers":{"Pick one?":"yes"}}`),
	})
	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 {
		t.Fatalf("got %d ACP replies, want 1", len(replies))
	}
	res := replies[0]["result"].(map[string]any)
	if res["action"] != "decline" {
		t.Fatalf("Behavior=deny 且 Outcome=selected 必须走 decline 而非 accept: %v", res)
	}
}

func TestElicitationServerLevelMCPDenyRules(t *testing.T) {
	cases := []struct {
		name     string
		rules    []string
		server   string
		wantDecl bool
	}{
		{"exact_server_rule", []string{"mcp(github)"}, "github", true},
		{"server_wildcard_tool_rule", []string{"mcp(github/*)"}, "github", true},
		{"global_mcp_wildcard", []string{"mcp(*)"}, "github", true},
		{"specific_tool_rule_does_not_block_server_elicit", []string{"mcp(github/create_issue)"}, "github", false},
		{"other_server_rule_does_not_block", []string{"mcp(linear)"}, "github", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, acpOut bytes.Buffer
			b := newTestBridge(&out, &acpOut)
			b.deniedTools = bridgekit.ParsePermRules(tc.rules)
			params, _ := json.Marshal(map[string]any{
				"serverName": tc.server,
				"message":    "need info",
			})
			b.onElicitationRequest(json.RawMessage("201"), params)
			replies := decodeLines(t, &acpOut)
			if tc.wantDecl {
				if len(replies) != 1 || replies[0]["result"].(map[string]any)["action"] != "decline" {
					t.Fatalf("rule %v should decline elicitation for %q, got replies=%v", tc.rules, tc.server, replies)
				}
			} else if len(replies) != 0 {
				t.Fatalf("rule %v must not decline server-level elicitation for %q, got replies=%v", tc.rules, tc.server, replies)
			}
		})
	}
}

func TestAnsweredPromptsEmitCancelAndClearTracker(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)

	// 1. 问答型 elicitation（无 tool_call_id 的 ask_question）
	qParams, _ := json.Marshal(map[string]any{
		"mode": "form",
		"requestedSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"q1": map[string]any{
					"type":  "string",
					"title": "采用哪一档？",
					"oneOf": []map[string]any{{"const": "a", "title": "方案 A"}},
				},
			},
		},
	})
	b.onElicitationRequest(json.RawMessage("1"), qParams)

	// 2. 普通权限确认（带子代理 agentID，且工具尚未结束无 tool_result）
	const subAgentID = "11111111-1111-1111-1111-111111111111"
	pParams, _ := json.Marshal(map[string]any{
		"sessionId": "s1",
		"toolCall": map[string]any{
			"toolCallId": subAgentID + ":call-1",
			"title":      "run_command",
			"rawInput":   map[string]any{"CommandLine": "sleep 60"},
		},
		"options": []map[string]any{{"optionId": "allow_once", "name": "Allow", "kind": "allow_once"}},
	})
	b.onPermissionRequest(json.RawMessage("2"), pParams)

	// 3. 普通表单 elicitation
	eParams, _ := json.Marshal(map[string]any{
		"serverName": "srv",
		"message":    "确认参数",
		"mode":       "form",
	})
	b.onElicitationRequest(json.RawMessage("3"), eParams)

	pending := b.prompts.Pending()
	if len(pending) != 3 {
		t.Fatalf("pending = %d, want 3", len(pending))
	}
	qID, pID, eID := pending[0].ReqID, pending[1].ReqID, pending[2].ReqID

	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID:    qID,
		Behavior:     "allow",
		UpdatedInput: json.RawMessage(`{"answers":{"采用哪一档？":"方案 A"}}`),
	})
	b.handlePermissionResponse(bridgeproto.PermissionResponseBody{
		RequestID: pID,
		Behavior:  "allow",
		OptionID:  "allow_once",
	})
	b.handleElicitationResponse(bridgeproto.ElicitationResponseBody{
		RequestID: eID,
		Action:    "accept",
		Content:   json.RawMessage(`{"ok":true}`),
	})

	tr := host.NewTracker("s1")
	cancelled := map[string]string{}
	for _, raw := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		if len(raw) == 0 {
			continue
		}
		tr.Observe(raw)
		if _, body, err := bridgeproto.Decode(raw); err == nil {
			if c, ok := body.(bridgeproto.PromptCancelBody); ok {
				cancelled[c.RequestID] = c.AgentID
			}
		}
	}
	for id, wantAgent := range map[string]string{qID: "", pID: subAgentID, eID: ""} {
		gotAgent, ok := cancelled[id]
		if !ok || gotAgent != wantAgent {
			t.Fatalf("prompt_cancel[%s] = (%q, %v), want (%q, true); all=%v", id, gotAgent, ok, wantAgent, cancelled)
		}
	}
	if snap := tr.Snapshot("k", host.Meta{Harness: bridgeproto.HarnessAgy}, 0); len(snap.Pending) != 0 {
		t.Fatalf("全部回答后 host.Tracker 不应滞留 Pending，实际 %d 条", len(snap.Pending))
	}
}
