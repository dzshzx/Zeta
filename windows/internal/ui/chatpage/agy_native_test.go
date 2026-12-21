package chatpage

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// TestColdStartNeverDefaultsToClaude 验证 B.2 冷启动防竞态：
// 在 harness 未明确就绪前，tool() 使用 DefaultNewHarness() ("agy") 而非 "claude"，
// 且 setChatHarness 对空/无效工具名严格 fail-closed 不发 RPC。
func TestColdStartNeverDefaultsToClaude(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	p.state.Harness = ""
	p.src.Session.Harness = ""
	origConv := p.src.Conv
	p.src.Conv = nil

	if got := p.tool(); got != sessionproto.DefaultNewHarness() || got != sessionproto.HarnessAgy {
		t.Fatalf("未就绪时 tool() = %q，期望 %q", got, sessionproto.HarnessAgy)
	}
	if _, ok := p.explicitTool(); ok {
		t.Fatal("state 与 session 均为空时 explicitTool() 应为 false")
	}
	p.src.Conv = origConv

	f.link().Took()
	f.app.setChatHarness(p, "")
	f.app.setChatHarness(p, "claude")
	if got := f.sent("conv.harness"); len(got) != 0 {
		t.Fatalf("非法或空 harness 不应发送 conv.harness：%v", got)
	}
}

// TestAgyNativeUsageThoughtTokensAndStopReason 验证能力 ②：独立 ThoughtTokens 与原生 stop_reason 展示。
func TestAgyNativeUsageThoughtTokensAndStopReason(t *testing.T) {
	turn := usage.Turn{
		Tokens:        usage.Tokens{Input: 1000, Output: 500},
		ThoughtTokens: 320,
	}
	_, _, detail, _ := turnLines(1, turn, false, false)
	wantThought := locales.UsageTurnThought(usage.FormatTokens(320))
	if !strings.Contains(detail, wantThought) {
		t.Fatalf("单轮明细缺少独立思考 token %q：%q", wantThought, detail)
	}

	if got := stopReasonLabel("max_tokens"); got != locales.UsageStopReasonMaxTokens() {
		t.Fatalf("max_tokens 标签 = %q，期望 %q", got, locales.UsageStopReasonMaxTokens())
	}
	if got := stopReasonLabel("custom_reason"); got != "custom_reason" {
		t.Fatalf("未知 stop_reason 应原样保留：%q", got)
	}

	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"agy","stop_reason":"max_tokens","usage":{"total_thought_tokens":320,"turns":[{"tokens":{"input":1000,"output":500},"thought_tokens":320}]}`)
	f.click(t, locales.ComposerContextUsage())
	f.see(t, locales.ComposerThoughtTokens(), locales.UsageStopReason(), locales.UsageStopReasonMaxTokens())
}

// TestAgyNativeMultiDiffsAndInProgress 验证能力 ③：多份 diffs[] 归并进最近一轮变更与 ToolInProgress 运行态识别。
func TestAgyNativeMultiDiffsAndInProgress(t *testing.T) {
	list := []items.Item{
		{Kind: items.User, ID: "u1", Text: "修改两份文件"},
		{
			Kind: items.Work,
			ID:   "w1",
			Steps: []items.Step{
				{
					Kind:   items.Tool,
					ID:     "t-live",
					Name:   "run_command",
					Status: items.ToolInProgress,
				},
				{
					Kind:   items.Tool,
					ID:     "t-edit",
					Name:   "multi_edit_file",
					Status: items.ToolSuccess,
					Diffs: []items.Diff{
						{Path: "a.go", Added: 3, Removed: 1, Numbered: true},
						{Path: "b.go", Created: true, Added: 5, Numbered: true},
					},
				},
			},
		},
	}
	if !list[1].Steps[0].Running() {
		t.Fatal("ToolInProgress 步骤 Running() 应为 true")
	}
	if !hasLastTurnChanges(list) {
		t.Fatal("多份 Diffs 应触发 hasLastTurnChanges")
	}
	changes := collectLastTurnChanges(list)
	if len(changes) != 2 || changes[0].Path != "a.go" || changes[0].Added != 3 || changes[0].Deleted != 1 ||
		changes[1].Path != "b.go" || changes[1].Added != 5 {
		t.Fatalf("collectLastTurnChanges = %+v", changes)
	}
}

// TestAgyNativePlanSixStatesAndPriority 验证能力 ④：plan.priority + 完整 6 态（含 failed/cancelled/skipped）。
func TestAgyNativePlanSixStatesAndPriority(t *testing.T) {
	todos := []sessionproto.Todo{
		{Key: "1", Content: "待办项", Status: sessionproto.TodoPending, Priority: "low"},
		{Key: "2", Content: "进行项", ActiveForm: "正在执行", Status: sessionproto.TodoInProgress, Priority: "high"},
		{Key: "3", Content: "完成项", Status: sessionproto.TodoCompleted, Priority: "medium"},
		{Key: "4", Content: "失败项", Status: sessionproto.TodoFailed, Priority: "high"},
		{Key: "5", Content: "取消项", Status: sessionproto.TodoCancelled, Priority: "low"},
		{Key: "6", Content: "跳过项", Status: sessionproto.TodoSkipped, Priority: "medium"},
	}
	if todosAllTerminal(todos) {
		t.Fatal("含 pending/in_progress 时不应判定全部终态")
	}
	pill := inspectorPillSummary(chat.State{Todos: []sessionproto.Todo{
		{Key: "1", Content: "失败项", Status: sessionproto.TodoFailed, Priority: "high"},
	}}, 0)
	if pill.tone != widget.StatusError {
		t.Fatalf("存在失败待办时摘要胶囊色调 = %v，期望 StatusError", pill.tone)
	}
	if label, tone, ok := todoPriorityBadge("high"); !ok || label != locales.TodoPriorityHigh() || tone != widget.StatusError {
		t.Fatalf("high 优先级徽章异常：(%q, %v, %v)", label, tone, ok)
	}

	f := newWideChatFixture(t)
	f.newChat(t)
	rawTodos, _ := json.Marshal(todos)
	f.push(`"harness":"agy","todos":` + string(rawTodos))
	f.see(t, "待办项", "正在执行", "完成项", "失败项", "取消项", "跳过项",
		locales.TodoPriorityHigh(), locales.TodoPriorityMedium(), locales.TodoPriorityLow())
}

// TestAgyNativeDynamicPermissionOptionsAndLocations 验证能力 ⑤ + ③：动态多选项权限审批（OptionID）与完整 locations[]。
func TestAgyNativeDynamicPermissionOptionsAndLocations(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"agy","prompts":[{` +
		`"kind":"permission","request_id":"perm-dyn-1","tool_name":"run_command",` +
		`"title":"执行测试","input":{"CommandLine":"go test ./..."},` +
		`"locations":[{"path":"/repo/main.go","line":42}],` +
		`"options":[` +
		`{"option_id":"allow_once","name":"仅允许一次","kind":"allow_once","description":"只放行本次"},` +
		`{"option_id":"allow_session","name":"本会话始终允许","kind":"allow_always"},` +
		`{"option_id":"reject_once","name":"拒绝本次","kind":"reject_once"}` +
		`]}]`)
	f.see(t, "/repo/main.go:42", "仅允许一次", "本会话始终允许", "拒绝本次")
	f.click(t, "本会话始终允许")
	got := f.sent("conv.answer")
	if len(got) != 1 || !strings.Contains(got[0], `"kind":"select_option"`) || !strings.Contains(got[0], `"option_id":"allow_session"`) {
		t.Fatalf("动态多选项应回传 select_option + option_id：%v", got)
	}
}

// TestAgyNativeStructuredElicitationSchema 验证能力 ⑥：直接从 RequestedSchema 解析结构化 JSON-Schema 表单并支持与 URL 共存提交。
func TestAgyNativeStructuredElicitationSchema(t *testing.T) {
	rawSchema := json.RawMessage(`{
		"type":"object",
		"required":["env","retries"],
		"properties":{
			"env":{"type":"string","title":"部署环境","enum":["staging","prod"]},
			"retries":{"type":"integer","title":"重试次数","minimum":1,"maximum":5,"default":2},
			"dryRun":{"type":"boolean","title":"仅预演","default":true}
		}
	}`)
	fields := elicitFields(prompt.Prompt{Kind: prompt.KindElicitation, RequestedSchema: rawSchema})
	if len(fields) != 3 {
		t.Fatalf("解析字段数 = %d，期望 3：%+v", len(fields), fields)
	}
	if idx := slices.IndexFunc(fields, func(f prompt.Field) bool {
		return f.Key == "env" && f.Kind == prompt.FieldSingle && f.Required && len(f.Choices) == 2
	}); idx < 0 {
		t.Fatalf("缺少 env 单选字段：%+v", fields)
	}
	if idx := slices.IndexFunc(fields, func(f prompt.Field) bool {
		return f.Key == "retries" && f.Kind == prompt.FieldInteger && fieldConstraintHint(f) == "1..5"
	}); idx < 0 {
		t.Fatalf("缺少 retries 整数字段或范围提示：%+v", fields)
	}

	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"harness":"agy","prompts":[{` +
		`"kind":"elicitation","request_id":"elic-schema-1","server":"deploy-mcp",` +
		`"message":"确认发布参数","url":"https://example.invalid/docs",` +
		`"requested_schema":` + string(rawSchema) + `}]`)
	f.see(t, "部署环境 *", "重试次数 *", "1..5", locales.PromptOpenPage(), locales.PromptSubmit())
	f.click(t, "staging")
	f.click(t, locales.PromptSubmit())
	got := f.sent("conv.elicit")
	if len(got) != 1 || !strings.Contains(got[0], `"action":"accept"`) || !strings.Contains(got[0], `"env":["staging"]`) {
		t.Fatalf("结构化 JSON-Schema 表单提交异常：%v", got)
	}
}
