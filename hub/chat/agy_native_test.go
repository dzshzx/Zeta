package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// TestConvToHubAGYAll7NativeCapabilitiesZeroFieldLoss 断言 §二.1 全部 7 项 AGY 原生能力经
// conv.state / conv.items / conv.turn / conv.answer / conv.subagent_control 透传至 hub/chat 后 0 字段丢失。
func TestConvToHubAGYAll7NativeCapabilitiesZeroFieldLoss(t *testing.T) {
	link, client, conv, _ := opened(t)

	// 1. 下发携带全部 7 项 AGY 原生能力的 conv.state。
	stateJSON := `{
		"type":"conv.state",
		"conv":"w1",
		"full":true,
		"harness":"agy",
		"process":true,
		"agent_control":"thread",
		"mode":{"user":"auto","process":"auto","shown":"auto","native":"bypassPermissions"},
		"config_options":[
			{
				"id":"model",
				"category":"model",
				"name":"Model",
				"description":"Active model",
				"type":"select",
				"current_value":"gemini-4-neon",
				"options":[{"value":"gemini-4-neon","name":"Neon","description":"Fast","group":"primary"}]
			},
			{
				"id":"thought_level",
				"category":"reasoning",
				"name":"Thought",
				"type":"select",
				"current_value":"high",
				"options":[{"value":"high","name":"High"}]
			}
		],
		"stop_reason":"end_turn",
		"usage":{"total_thought_tokens":320,"turns":[{"input":100,"output":400,"thought_tokens":320}]},
		"todos":[
			{"key":"p1","content":"step 1","active_form":"running 1","status":"pending","priority":"high"},
			{"key":"p2","content":"step 2","active_form":"running 2","status":"in_progress","priority":"medium"},
			{"key":"p3","content":"step 3","active_form":"running 3","status":"completed","priority":"low"},
			{"key":"p4","content":"step 4","active_form":"running 4","status":"failed","priority":"high"},
			{"key":"p5","content":"step 5","active_form":"running 5","status":"cancelled","priority":"low"},
			{"key":"p6","content":"step 6","active_form":"running 6","status":"skipped","priority":"medium"}
		],
		"prompts":[
			{
				"kind":"permission",
				"request_id":"perm-1",
				"tool_name":"run_command",
				"input":{"command":"go test ./..."},
				"options":[
					{"option_id":"allow_once","name":"Allow once","kind":"allow_once","description":"Run once"},
					{"option_id":"allow_always","name":"Always allow","kind":"allow_always"},
					{"option_id":"reject_once","name":"Reject","kind":"reject_once"}
				],
				"locations":[{"path":"/repo/main.go","line":42}],
				"notice":"Allow command?"
			},
			{
				"kind":"elicitation",
				"request_id":"elic-1",
				"server":"mcp-demo",
				"message":"Provide deploy target",
				"url":"https://example.invalid/auth",
				"requested_schema":{"type":"object","required":["env"],"properties":{"env":{"type":"string","enum":["staging","prod"]}}},
				"fields":[{"key":"env","title":"Environment","kind":"enum","required":true,"options":[{"value":"staging","label":"Staging"}]}],
				"notice":"Form required",
				"asks_input":true
			}
		],
		"tasks":[
			{"id":"agent-1","tool_use_id":"tu-agent-1","kind":"agent","state":"running","title":"Audit"}
		]
	}`
	client.Handle(line(stateJSON))

	// 2. 下发携带独立 thought_tokens、tool terminal 块、完整 locations[]、多份 diffs[] 与实时 in_progress 的 conv.items。
	itemsJSON := `{
		"type":"conv.items",
		"conv":"w1",
		"full":true,
		"items":[
			{
				"kind":"work",
				"id":"w-item-1",
				"steps":[
					{"kind":"thinking","id":"th-1","text":"analyzing","running":false,"seconds":3,"thought_tokens":320},
					{
						"kind":"tool",
						"id":"tu-1",
						"name":"run_command",
						"status":"in_progress",
						"locations":[{"path":"/repo/a.go","line":10},{"path":"/repo/b.go","line":25}],
						"diffs":[
							{"path":"/repo/a.go","numbered":true,"added":2,"removed":1,"hunks":[{"lines":[{"kind":"added","text":"+ok","new":10}]}]},
							{"path":"/repo/b.go","created":true,"added":5,"hunks":[{"lines":[{"kind":"added","text":"+new","new":1}]}]}
						],
						"terminals":[
							{"terminal_id":"term-1","command":"go test ./...","cwd":"/repo","output":"PASS\n","output_delta":"PASS\n","running":true,"exit_code":0}
						]
					}
				]
			}
		]
	}`
	client.Handle(line(itemsJSON))

	// 3. 下发携带原生 stop_reason 的 conv.turn。
	client.Handle(line(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","stop_reason":"max_tokens","text":"Done"}`))

	u := conv.ReadSince(0, 0, true)
	s := u.State

	// 能力 1：动态 configOptions[] 与无损模式映射。
	if s.Mode.Native != "bypassPermissions" || len(s.ConfigOptions) != 2 ||
		s.ConfigOptions[0].ID != "model" || s.ConfigOptions[0].CurrentValue != "gemini-4-neon" ||
		len(s.ConfigOptions[0].Options) != 1 || s.ConfigOptions[0].Options[0].Group != "primary" {
		t.Fatalf("能力 1 config_options/mode 丢失：mode=%+v config=%+v", s.Mode, s.ConfigOptions)
	}

	// 能力 2：独立 ThoughtTokens 与原生 stop_reason。
	if s.Usage.TotalThoughtTokens != 320 || len(s.Usage.Turns) != 1 || s.Usage.Turns[0].ThoughtTokens != 320 || s.StopReason != "end_turn" {
		t.Fatalf("能力 2 usage/stop_reason 丢失：usage=%+v stop=%q", s.Usage, s.StopReason)
	}
	if len(u.Items) != 1 || len(u.Items[0].Items) != 1 || len(u.Items[0].Items[0].Steps) != 2 {
		t.Fatalf("条目缺失：%+v", u.Items)
	}
	thinkStep := u.Items[0].Items[0].Steps[0]
	if thinkStep.ThoughtTokens != 320 {
		t.Fatalf("能力 2 thinking step ThoughtTokens = %d，期望 320", thinkStep.ThoughtTokens)
	}

	// 能力 3：tool terminal 块、完整 locations[]、多份 diffs[] 与实时 in_progress。
	toolStep := u.Items[0].Items[0].Steps[1]
	if toolStep.Status != items.ToolInProgress || !toolStep.Running() {
		t.Fatalf("能力 3 in_progress 状态异常：status=%q running=%v", toolStep.Status, toolStep.Running())
	}
	if len(toolStep.Locations) != 2 || toolStep.Locations[0].Path != "/repo/a.go" || toolStep.Locations[0].Line == nil || *toolStep.Locations[0].Line != 10 {
		t.Fatalf("能力 3 locations 丢失：%+v", toolStep.Locations)
	}
	if len(toolStep.Diffs) != 2 || toolStep.Diffs[0].Path != "/repo/a.go" || toolStep.Diffs[1].Path != "/repo/b.go" || !toolStep.Diffs[1].Created {
		t.Fatalf("能力 3 多份 diffs 丢失：%+v", toolStep.Diffs)
	}
	if len(toolStep.Terminals) != 1 || toolStep.Terminals[0].TerminalID != "term-1" || toolStep.Terminals[0].Command != "go test ./..." || !toolStep.Terminals[0].Running {
		t.Fatalf("能力 3 terminals 丢失：%+v", toolStep.Terminals)
	}

	// 能力 4：plan.priority 与完整 6 态。
	wantStatuses := []string{
		sessionproto.TodoPending,
		sessionproto.TodoInProgress,
		sessionproto.TodoCompleted,
		sessionproto.TodoFailed,
		sessionproto.TodoCancelled,
		sessionproto.TodoSkipped,
	}
	if len(s.Todos) != len(wantStatuses) {
		t.Fatalf("能力 4 todos 长度 = %d，期望 %d", len(s.Todos), len(wantStatuses))
	}
	for i, want := range wantStatuses {
		if s.Todos[i].Status != want || s.Todos[i].Priority == "" {
			t.Fatalf("能力 4 todo[%d] 丢失状态或优先级：%+v", i, s.Todos[i])
		}
	}

	// 能力 5：动态多选项 request_permission + OptionID 回传。
	if len(s.Prompts) != 2 || len(s.Prompts[0].Options) != 3 || s.Prompts[0].Options[1].OptionID != "allow_always" || len(s.Prompts[0].Locations) != 1 {
		t.Fatalf("能力 5 permission options/locations 丢失：%+v", s.Prompts)
	}
	link.took()
	if err := conv.Answer(context.Background(), "perm-1", prompt.Reply{Kind: prompt.ReplyAllowAlways, OptionID: "allow_always"}); err != nil {
		t.Fatalf("Answer OptionID 失败：%v", err)
	}
	calls := link.took()
	if len(calls) != 1 || calls[0].method != "conv.answer" || !strings.Contains(calls[0].params, `"option_id":"allow_always"`) {
		t.Fatalf("能力 5 conv.answer 未透传 option_id：%v", calls)
	}

	// 能力 6：结构化 JSON-Schema elicitation。
	elic := s.Prompts[1]
	if elic.Kind != prompt.KindElicitation || elic.URL != "https://example.invalid/auth" || len(elic.Fields) != 1 {
		t.Fatalf("能力 6 elicitation 丢失：%+v", elic)
	}
	var schema map[string]any
	if err := json.Unmarshal(elic.RequestedSchema, &schema); err != nil || schema["type"] != "object" {
		t.Fatalf("能力 6 requested_schema 丢失：%s (%v)", elic.RequestedSchema, err)
	}

	// 能力 7：子代理/后台任务控制面 + Turn.StopReason。
	if !s.CanQuerySubagents() || len(s.StoppableSubagents()) != 1 || s.StoppableSubagents()[0] != "agent-1" {
		t.Fatalf("能力 7 子代理控制态异常：canQuery=%v stoppable=%v", s.CanQuerySubagents(), s.StoppableSubagents())
	}
	turnUpdate := conv.ReadSince(u.ItemSeq, 0, false)
	if len(turnUpdate.Turns) != 1 || turnUpdate.Turns[0].StopReason != "max_tokens" {
		t.Fatalf("能力 2 Turn.StopReason 丢失：%+v", turnUpdate.Turns)
	}

	// SWR Snapshot 深拷贝完整性（不丢失 7 项能力字段）。
	client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"epoch":"ep-1","digest":"dg-1","items":[{"kind":"work","id":"w-item-1","steps":[{"kind":"tool","id":"tu-1","name":"run_command","status":"in_progress","locations":[{"path":"/repo/a.go","line":10}],"diffs":[{"path":"/repo/a.go","added":1}],"terminals":[{"terminal_id":"term-1","running":true}]}]}]}`))
	snap, ok := conv.Snapshot()
	if !ok || len(snap.State.ConfigOptions) != 2 || snap.State.Mode.Native != "bypassPermissions" || snap.State.StopReason != "end_turn" ||
		len(snap.Items[0].Steps[0].Locations) != 1 || len(snap.Items[0].Steps[0].Diffs) != 1 || len(snap.Items[0].Steps[0].Terminals) != 1 {
		t.Fatalf("Snapshot 丢失 AGY 原生字段：ok=%v state=%+v items=%+v", ok, snap.State, snap.Items)
	}
}
