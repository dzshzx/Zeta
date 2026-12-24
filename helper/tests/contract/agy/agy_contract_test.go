package agy_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

func updateKind(u map[string]any) string {
	return harness.Str(harness.Obj(u, "update"), "sessionUpdate")
}

func TestAgyBasicConversationAndConfigOptions(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{
		Version:  "1.6.10",
		TierName: "Google AI Ultra",
	})
	initRes := d.Initialize()
	if harness.Str(harness.Obj(initRes, "agentInfo"), "name") == "" {
		t.Fatalf("initialize missing agentInfo: %+v", initRes)
	}
	sid, newRes := d.NewSession(d.Cwd)
	if len(harness.Arr(newRes, "configOptions")) == 0 {
		t.Fatalf("session/new missing configOptions: %+v", newRes)
	}

	// 动态切换配置项（model / thought_level）
	setRes := d.Call("session/set_config_option", map[string]any{
		"sessionId": sid,
		"configId":  "thought_level",
		"value":     "xhigh",
	})
	if len(harness.Arr(setRes, "configOptions")) == 0 {
		t.Fatalf("set_config_option missing configOptions: %+v", setRes)
	}

	// 1. 基础对话与独立 thoughtTokens 用量
	res, updates := d.RunTurn(sid, "@scenario:thought_usage", nil)
	if res.Error != nil {
		t.Fatalf("prompt error: %+v", res.Error)
	}
	var gotThinking, gotText, gotThoughtTokens bool
	for _, u := range updates {
		upd := harness.Obj(u, "update")
		switch updateKind(u) {
		case "agent_thought_chunk":
			if harness.Str(harness.Obj(upd, "content"), "text") != "" {
				gotThinking = true
			}
		case "agent_message_chunk":
			if harness.Str(harness.Obj(upd, "content"), "text") != "" {
				gotText = true
			}
		case "usage_update":
			turnUsage := harness.Obj(harness.Obj(harness.Obj(upd, "_meta"), "antigravity"), "turnUsage")
			if v, ok := turnUsage["thoughtTokens"].(float64); ok && v > 0 {
				gotThoughtTokens = true
			}
		}
	}
	if !gotThinking || !gotText || !gotThoughtTokens {
		t.Fatalf("basic conversation missing fields: thinking=%v text=%v thoughtTokens=%v", gotThinking, gotText, gotThoughtTokens)
	}

	// 2. session/resume 与 session/fork 续接已存在的会话
	resumeRes := d.Call("session/resume", map[string]any{
		"sessionId":  sid,
		"cwd":        d.Cwd,
		"mcpServers": []any{},
	})
	if resumeRes == nil {
		t.Fatal("session/resume returned nil")
	}
	forkRes := d.Call("session/fork", map[string]any{
		"sessionId":  sid,
		"cwd":        d.Cwd,
		"mcpServers": []any{},
	})
	if harness.Str(forkRes, "sessionId") == "" {
		t.Fatalf("session/fork missing sessionId: %+v", forkRes)
	}
}

func TestAgyToolRichDiffTerminalAndLocations(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{})
	d.Initialize()
	sid, _ := d.NewSession(d.Cwd)

	res, updates := d.RunTurn(sid, "@scenario:tool_rich", nil)
	if res.Error != nil {
		t.Fatalf("tool_rich prompt error: %+v", res.Error)
	}

	var sawInProgress, sawCompleted, sawLocations, sawTerminal bool
	diffCount := 0
	for _, u := range updates {
		upd := harness.Obj(u, "update")
		kind := updateKind(u)
		if kind != "tool_call" && kind != "tool_call_update" {
			continue
		}
		if st := harness.Str(upd, "status"); st == "in_progress" {
			sawInProgress = true
		} else if st == "completed" {
			sawCompleted = true
		}
		if len(harness.Arr(upd, "locations")) > 0 {
			sawLocations = true
		}
		for _, rawBlock := range harness.Arr(upd, "content") {
			blk, _ := rawBlock.(map[string]any)
			switch harness.Str(blk, "type") {
			case "diff":
				if harness.Str(blk, "path") != "" && harness.Str(blk, "newText") != "" {
					diffCount++
				}
			case "terminal":
				if harness.Str(blk, "command") != "" && harness.Str(blk, "output") != "" {
					sawTerminal = true
				}
			}
		}
	}
	if !sawInProgress || !sawCompleted || !sawLocations || diffCount < 2 || !sawTerminal {
		t.Fatalf("tool_rich missing expectations: inProgress=%v completed=%v locations=%v diffs=%d terminal=%v",
			sawInProgress, sawCompleted, sawLocations, diffCount, sawTerminal)
	}
}

func TestAgyPlanSixStatesAndPriority(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{})
	d.Initialize()
	sid, _ := d.NewSession(d.Cwd)

	res, updates := d.RunTurn(sid, "@scenario:plan6", nil)
	if res.Error != nil {
		t.Fatalf("plan6 prompt error: %+v", res.Error)
	}

	var planTodos []sessionproto.Todo
	for _, u := range updates {
		if updateKind(u) != "plan" {
			continue
		}
		upd := harness.Obj(u, "update")
		entries := harness.Arr(upd, "entries")
		raw := make([]sessionproto.Todo, 0, len(entries))
		for _, item := range entries {
			m, _ := item.(map[string]any)
			raw = append(raw, sessionproto.Todo{
				Content:  harness.Str(m, "content"),
				Status:   harness.Str(m, "status"),
				Priority: harness.Str(m, "priority"),
			})
		}
		planTodos, _ = sessionproto.NormalizePlanTodos(raw)
	}

	wantStatuses := []string{
		sessionproto.TodoCompleted,
		sessionproto.TodoInProgress,
		sessionproto.TodoPending,
		sessionproto.TodoFailed,
		sessionproto.TodoCancelled,
		sessionproto.TodoSkipped,
	}
	gotStatuses := make([]string, 0, len(planTodos))
	hasPriority := false
	for _, td := range planTodos {
		gotStatuses = append(gotStatuses, td.Status)
		if td.Priority != "" {
			hasPriority = true
		}
	}
	for _, want := range wantStatuses {
		if !slices.Contains(gotStatuses, want) {
			t.Fatalf("plan6 missing status %q in %+v", want, planTodos)
		}
	}
	if !hasPriority {
		t.Fatalf("plan6 should preserve priority metadata: %+v", planTodos)
	}
}

func TestAgyPermissionAndElicitation(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{})
	d.Initialize()
	sid, _ := d.NewSession(d.Cwd)

	// 1. 多选项权限请求（通过动态 optionId 精准批准）
	var gotPermOptions []string
	var chosenOptionID string
	res, updates := d.RunTurn(sid, "@scenario:permission", func(req harness.ACPMessage) {
		if req.Method != "session/request_permission" {
			t.Fatalf("unexpected request method %q", req.Method)
		}
		p, ok := harness.ParseObj(string(req.Params))
		if !ok {
			t.Fatalf("bad permission params: %s", string(req.Params))
		}
		for _, rawOpt := range harness.Arr(p, "options") {
			opt, _ := rawOpt.(map[string]any)
			id := harness.Str(opt, "optionId")
			gotPermOptions = append(gotPermOptions, id)
			if harness.Str(opt, "kind") == "allow_always" && chosenOptionID == "" {
				chosenOptionID = id
			}
		}
		if chosenOptionID == "" && len(gotPermOptions) > 0 {
			chosenOptionID = gotPermOptions[0]
		}
		d.Reply(req.ID, map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": chosenOptionID,
			},
		})
	})
	if res.Error != nil {
		t.Fatalf("permission turn error: %+v", res.Error)
	}
	if len(gotPermOptions) < 3 || chosenOptionID == "" {
		t.Fatalf("expected multi-option permission prompt, got options=%v chosen=%q", gotPermOptions, chosenOptionID)
	}
	if !slices.ContainsFunc(updates, func(u map[string]any) bool {
		return updateKind(u) == "tool_call_update" && harness.Str(harness.Obj(u, "update"), "status") == "completed"
	}) {
		t.Fatalf("approved permission did not complete tool call: %+v", updates)
	}

	// 2. 结构化 JSON-Schema elicitation 表单
	var sawSchema bool
	res2, updates2 := d.RunTurn(sid, "@scenario:elicitation_form", func(req harness.ACPMessage) {
		if req.Method != "elicitation/create" {
			t.Fatalf("unexpected request method %q", req.Method)
		}
		p, ok := harness.ParseObj(string(req.Params))
		if !ok {
			t.Fatalf("bad elicitation params: %s", string(req.Params))
		}
		if harness.Obj(p, "requestedSchema") != nil {
			sawSchema = true
		}
		d.Reply(req.ID, map[string]any{
			"action":  "accept",
			"content": map[string]any{"env": "staging", "dryRun": true},
		})
	})
	if res2.Error != nil || !sawSchema {
		t.Fatalf("elicitation_form failed: err=%+v sawSchema=%v", res2.Error, sawSchema)
	}
	var echoed bytes.Buffer
	for _, u := range updates2 {
		if updateKind(u) == "agent_message_chunk" {
			echoed.WriteString(harness.Str(harness.Obj(harness.Obj(u, "update"), "content"), "text"))
		}
	}
	if !strings.Contains(echoed.String(), "staging") {
		t.Fatalf("elicitation response not echoed: %q", echoed.String())
	}
}

func TestAgySubagentControlAndCancel(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{})
	d.Initialize()
	sid, _ := d.NewSession(d.Cwd)

	// 1. 子代理前缀工具调用（subagentId:toolCallId）
	res, updates := d.RunTurn(sid, "@scenario:subagent", nil)
	if res.Error != nil {
		t.Fatalf("subagent turn error: %+v", res.Error)
	}
	var sawPrefixedTool bool
	for _, u := range updates {
		if updateKind(u) == "tool_call" || updateKind(u) == "tool_call_update" {
			if id := harness.Str(harness.Obj(u, "update"), "toolCallId"); strings.Contains(id, ":") {
				sawPrefixedTool = true
			}
		}
	}
	if !sawPrefixedTool {
		t.Fatalf("subagent scenario missing prefixed subagent toolCallId in %d updates", len(updates))
	}

	// 2. 自定义慢剧本 + session/cancel 取消控制
	scFile := filepath.Join(d.Home, "cancel-scenario.jsonl")
	if err := fakeagy.WriteScenarioFile(scFile, []fakeagy.Turn{
		{
			Steps: []fakeagy.Step{
				{Text: "starting...", DelayMs: 5},
				{PauseMs: 5000},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	d2 := harness.StartFakeAgy(t, fakeagy.Config{ScenarioPath: scFile})
	d2.Initialize()
	sid2, _ := d2.NewSession(d2.Cwd)

	resCh := d2.PromptAsync(sid2, "@cancel-test")
	// 等待本轮首条 agent_message_chunk 流出后再发送 session/cancel（跳过 session/new 的命令推送）
	deadline := time.After(3 * time.Second)
	for {
		select {
		case msg := <-d2.Notifications:
			if msg.Method != "session/update" {
				continue
			}
			if u, ok := harness.ParseObj(string(msg.Params)); ok && updateKind(u) == "agent_message_chunk" {
				goto sendCancel
			}
		case <-deadline:
			t.Fatal("timeout waiting for first agent_message_chunk before cancel")
		}
	}
sendCancel:
	d2.Notify("session/cancel", map[string]any{"sessionId": sid2})
	select {
	case canceled := <-resCh:
		if canceled.Error != nil {
			t.Fatalf("cancelled turn returned RPC error: %+v", canceled.Error)
		}
		var out map[string]any
		_ = json.Unmarshal(canceled.Result, &out)
		if harness.Str(out, "stopReason") != "cancelled" {
			t.Fatalf("expected stopReason=cancelled, got %s", string(canceled.Result))
		}
	case <-time.After(4 * time.Second):
		t.Fatal("session/cancel did not terminate turn in time")
	}
}

func TestLiveAgyMCPMode(t *testing.T) {
	// 1. 纯 Go fakeagy 路径：始终执行，验证 mcp add/list/remove 与 0600 权限收紧。
	t.Run("fakeagy", func(t *testing.T) {
		home := harness.InitHome(t)
		t.Setenv("HOME", home)
		path := agyparse.MCPConfigPath(home)
		for i, name := range []string{"first", "second"} {
			if i > 0 {
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var out, errBuf bytes.Buffer
			code := fakeagy.RunCLI([]string{"mcp", "add", name, "--", "echo", "ok"}, strings.NewReader(""), &out, &errBuf)
			if code != 0 {
				t.Fatalf("fakeagy mcp add %s exited %d: stderr=%s", name, code, errBuf.String())
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("MCP 配置权限应为 0600：%v %v", info, err)
			}
		}
		var listOut, listErr bytes.Buffer
		if code := fakeagy.RunCLI([]string{"mcp", "list"}, strings.NewReader(""), &listOut, &listErr); code != 0 ||
			!strings.Contains(listOut.String(), "first") || !strings.Contains(listOut.String(), "second") {
			t.Fatalf("fakeagy mcp list = (code=%d out=%q err=%q)", code, listOut.String(), listErr.String())
		}
		var rmOut, rmErr bytes.Buffer
		if code := fakeagy.RunCLI([]string{"mcp", "remove", "first"}, strings.NewReader(""), &rmOut, &rmErr); code != 0 {
			t.Fatalf("fakeagy mcp remove first exited %d: %s", code, rmErr.String())
		}
	})

	// 2. 真实 agy CLI 可选验证（仅在全量模式且本机已装 agy 时运行）。
	if testing.Short() {
		return
	}
	if _, ok := harness.LookPath("agy"); !ok && os.Getenv(harness.RequireLiveCLIEnv) != "1" {
		return
	}
	t.Run("live", func(t *testing.T) {
		bin := harness.RequireLiveCLI(t, "agy", "ZETA_AGY_VERSION")
		home := t.TempDir()
		path := agyparse.MCPConfigPath(home)
		for i, name := range []string{"first", "second"} {
			if i > 0 {
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(bin, "mcp", "add", name, "--", "echo", "ok")
			cmd.Dir = home
			cmd.Env = []string{"HOME=" + home, "PATH=" + harness.SearchPath(), "XDG_CONFIG_HOME=" + home, "XDG_RUNTIME_DIR=" + home}
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("MCP 配置权限 %v %v", info, err)
			}
		}
	})
}

func TestAgyParallel16ToolsOutOfOrder(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{})
	initRes := d.Initialize()
	if got := harness.Str(harness.Obj(initRes, "agentInfo"), "version"); got != fakeagy.DefaultVersion {
		t.Fatalf("DefaultVersion = %q, want %q", got, fakeagy.DefaultVersion)
	}
	sid, _ := d.NewSession(d.Cwd)

	res, updates := d.RunTurn(sid, "@scenario:parallel16", nil)
	if res.Error != nil {
		t.Fatalf("parallel16 prompt error: %+v", res.Error)
	}

	started := map[string]bool{}
	completed := map[string]bool{}
	for _, u := range updates {
		upd := harness.Obj(u, "update")
		id := harness.Str(upd, "toolCallId")
		switch updateKind(u) {
		case "tool_call":
			started[id] = true
		case "tool_call_update":
			if harness.Str(upd, "status") == "completed" {
				completed[id] = true
			}
		}
	}
	if len(started) != 16 || len(completed) != 16 {
		t.Fatalf("expected 16 parallel tools started/completed, got started=%d completed=%d", len(started), len(completed))
	}
}

func TestAgyPreToolUseRewriteAndMultiPromptSameCallID(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{})
	d.Initialize()
	sid, _ := d.NewSession(d.Cwd)

	// 1. PreToolUse 改写 rawInput / locations / title
	res, updates := d.RunTurn(sid, "@scenario:pretool_rewrite", nil)
	if res.Error != nil {
		t.Fatalf("pretool_rewrite prompt error: %+v", res.Error)
	}
	var sawInitial, sawRewritten bool
	for _, u := range updates {
		upd := harness.Obj(u, "update")
		switch updateKind(u) {
		case "tool_call":
			if harness.Str(harness.Obj(upd, "rawInput"), "Path") == "pkg/old.go" {
				sawInitial = true
			}
		case "tool_call_update":
			if harness.Str(upd, "status") == "completed" &&
				harness.Str(harness.Obj(upd, "rawInput"), "Path") == "pkg/rewritten.go" {
				sawRewritten = true
			}
		}
	}
	if !sawInitial || !sawRewritten {
		t.Fatalf("pretool_rewrite expectations not met: initial=%v rewritten=%v", sawInitial, sawRewritten)
	}

	// 2. 同 toolCallId 连续多轮 permission + elicitation
	permRounds := 0
	elicitRounds := 0
	res2, updates2 := d.RunTurn(sid, "@scenario:multi_prompt", func(req harness.ACPMessage) {
		switch req.Method {
		case "session/request_permission":
			permRounds++
			p, _ := harness.ParseObj(string(req.Params))
			if gotID := harness.Str(harness.Obj(p, "toolCall"), "toolCallId"); gotID != "call-multi-1" {
				t.Fatalf("round %d toolCallId = %q, want call-multi-1", permRounds, gotID)
			}
			d.Reply(req.ID, map[string]any{
				"outcome": map[string]any{"outcome": "selected", "optionId": "allow_once"},
			})
		case "elicitation/create":
			elicitRounds++
			d.Reply(req.ID, map[string]any{
				"action":  "accept",
				"content": map[string]any{"tag": "v1.6.2"},
			})
		default:
			t.Fatalf("unexpected method %q", req.Method)
		}
	})
	if res2.Error != nil || permRounds != 2 || elicitRounds != 1 {
		t.Fatalf("multi_prompt failed: err=%+v permRounds=%d elicitRounds=%d", res2.Error, permRounds, elicitRounds)
	}
	if !slices.ContainsFunc(updates2, func(u map[string]any) bool {
		return updateKind(u) == "tool_call_update" && harness.Str(harness.Obj(u, "update"), "status") == "completed"
	}) {
		t.Fatalf("multi_prompt did not complete tool call: %+v", updates2)
	}
}

func TestAgyChildAskQuestionPermissionThenElicitation(t *testing.T) {
	d := harness.StartFakeAgy(t, fakeagy.Config{Version: "1.6.4"})
	d.Initialize()
	sid, _ := d.NewSession(d.Cwd)

	const wantCallID = "11111111-2222-3333-4444-555555555555:call-ask-1"
	var sawPerm, sawElicit bool
	res, updates := d.RunTurn(sid, "@scenario:child_ask_question", func(req harness.ACPMessage) {
		p, _ := harness.ParseObj(string(req.Params))
		switch req.Method {
		case "session/request_permission":
			sawPerm = true
			if got := harness.Str(harness.Obj(p, "toolCall"), "toolCallId"); got != wantCallID {
				t.Fatalf("permission toolCallId = %q, want %q", got, wantCallID)
			}
			d.Reply(req.ID, map[string]any{
				"outcome": map[string]any{"outcome": "selected", "optionId": "allow_once"},
			})
		case "elicitation/create":
			sawElicit = true
			if got := harness.Str(p, "toolCallId"); got != wantCallID {
				t.Fatalf("elicitation toolCallId = %q, want %q", got, wantCallID)
			}
			if got := harness.Str(p, "sessionId"); got != sid {
				t.Fatalf("elicitation sessionId = %q, want %q", got, sid)
			}
			d.Reply(req.ID, map[string]any{
				"action":  "accept",
				"content": map[string]any{"q1": "prod"},
			})
		default:
			t.Fatalf("unexpected method %q", req.Method)
		}
	})
	if res.Error != nil || !sawPerm || !sawElicit {
		t.Fatalf("child_ask_question failed: err=%+v sawPerm=%v sawElicit=%v", res.Error, sawPerm, sawElicit)
	}
	if !slices.ContainsFunc(updates, func(u map[string]any) bool {
		return updateKind(u) == "agent_message_chunk" &&
			strings.Contains(harness.Str(harness.Obj(harness.Obj(u, "update"), "content"), "text"), `"q1":"prod"`)
	}) {
		t.Fatalf("child_ask_question missing echoed answer: %+v", updates)
	}
}
