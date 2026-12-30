package agystore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/testfs"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

func TestToolIDPairingInTimeline(t *testing.T) {
	agyDir := t.TempDir()
	id := "11111111-2222-3333-4444-555555555555"
	path := writeTestTranscript(t, agyDir, id,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T07:00:01Z","model":"gemini-4-pro","tool_calls":[{"id":"call-1","name":"run_command","args":{"CommandLine":"echo 1"}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T07:00:02Z","tool_call_id":"call-1","output":"1"}`,
	)
	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) < 3 {
		t.Fatalf("got %d events, want >= 3", len(tl.Events))
	}
	useID := tl.Events[1].Message.Content.Blocks[0].ID
	resID := tl.Events[2].Message.Content.Blocks[0].ToolUseID

	if useID != "call-1" || resID != "call-1" {
		t.Errorf("paired ids mismatch: use=%v res=%v", useID, resID)
	}
}

func TestDeleteSessionCascade(t *testing.T) {
	agyDir := t.TempDir()
	id := "22222222-2222-2222-2222-222222222222"
	paths := []string{
		filepath.Join(agyDir, "conversations", id+".pb"),
		filepath.Join(agyDir, "annotations", id+".pbtxt"),
		filepath.Join(agyDir, "brain", id, "notes.md"),
	}
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if hadBrain, err := Delete(agyDir, id); err != nil || !hadBrain {
		t.Fatalf("Delete: hadBrain=%v err=%v", hadBrain, err)
	}
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted", p)
		}
	}
}

func TestIsAgySessionCmdline(t *testing.T) {
	cases := []struct {
		argv []string
		want bool
	}{
		{[]string{"/usr/local/bin/agy"}, true},
		{[]string{"agy", "acp", "--process-per-session"}, true},
		{[]string{"zeta-helper", "host-run", "--harness", "agy", "--"}, true},
		{[]string{"zeta-helper", "host-run", "--harness=agy"}, true},
		{[]string{"zeta-helper", "host-run", "--harness", "codex"}, false},
		{[]string{"agy", "usage", "--json"}, false},
		{[]string{"agy", "usage"}, false},
		{[]string{"agy", "models"}, false},
		{[]string{"agy", "mcp", "list"}, false},
		{[]string{"agy", "login", "--no-browser"}, false},
		{[]string{"agy", "login"}, false},
		{[]string{"agy", "acp", "--login"}, false},
		// 1.6.0：附着共享 server 的终端和 Agent View 是用户能退出的进程，共享 server 与管理它的命令不是
		{[]string{"agy", "--server"}, true},
		{[]string{"agy", "--no-server"}, true},
		{[]string{"agy", "agentview"}, true},
		{[]string{"/usr/local/bin/agy", "--log-file=/h/.gemini/antigravity-cli/daemon/cli-server.log", "server", "run"}, false},
		{[]string{"agy", "--add-dir", "/w", "server"}, false},
		{[]string{"agy", "server", "restart", "--wait"}, false},
		{[]string{"agy", "--log-file", "/l", "usage", "--json"}, false},
		{[]string{"agy", "conversations", "list"}, false},
		{[]string{"/b/agy", "--bg-updater", "--app_data_dir=antigravity-cli", "--gemini_dir=.gemini"}, false},
		// 远程控制的常驻进程不会随换号重启，算作还在运行的 agy；status/stop/pair/unpair（1.6.1）是短命令
		{[]string{"agy", "remote-control", "run"}, true},
		{[]string{"agy", "remote-control", "start"}, true},
		{[]string{"agy", "remote-control", "run", "--help"}, false},
		{[]string{"agy", "remote-control", "--log-file", "/tmp/rc.log", "status"}, false},
		{[]string{"agy", "remote-control", "status"}, false},
		{[]string{"agy", "remote-control", "stop"}, false},
		{[]string{"agy", "remote-control", "pair", "--no-qr"}, false},
		{[]string{"agy", "remote-control", "unpair", "1"}, false},
		{[]string{"agy", "remote-control", "--help"}, false},
		{[]string{"agy", "--", "login"}, true},
		// 全局参数的值和提问不是子命令
		{[]string{"agy", "--add-dir", "server"}, true},
		{[]string{"agy", "-i", "usage"}, true},
		{[]string{"agy", "-p", "server"}, false},
		{[]string{"agy", "--print", "hi"}, false},
		{[]string{"agy", "--prompt=hi"}, false},
		{[]string{"agy", "--prompt-interactive", "hi"}, true},
		{[]string{"agy", "--model", "m", "acp", "--login"}, false},
	}
	for _, tc := range cases {
		if got := IsAgySessionCmdline(tc.argv); got != tc.want {
			t.Errorf("IsAgySessionCmdline(%q) = %v, want %v", tc.argv, got, tc.want)
		}
	}
}

// 命令行取自 agy 1.6.0 实测：后台 server 的全局参数在子命令前面，前台的没有 run。
func TestSharedServerCommand(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		at   int
		ok   bool
	}{
		{[]string{"/b/agy", "--add-dir=/w", "--log-file=/l", "server", "run"}, 3, true},
		{[]string{"agy", "server"}, 1, true},
		{[]string{"agy", "--add-dir", "/w", "server", "run"}, 3, true},
		{[]string{"agy", "server", "--log-file", "/tmp/s.log", "run"}, 1, true},
		{[]string{"agy", "server", "run", "--help"}, 1, false},
		{[]string{"agy", "server", "status"}, 1, false},
		{[]string{"agy", "server", "restart", "--force"}, 1, false},
		{[]string{"agy", "server", "--help"}, 1, false},
		{[]string{"agy", "server", "-h"}, 1, false},
		{[]string{"agy", "--server"}, 0, false},
		{[]string{"agy", "agentview"}, 0, false},
		{[]string{"agy", "--add-dir", "server"}, 0, false},
		{[]string{"nginx", "server", "run"}, 0, false},
		{nil, 0, false},
	} {
		if at, ok := SharedServerCommand(tc.argv); at != tc.at || ok != tc.ok {
			t.Errorf("SharedServerCommand(%q) = %d, %v，应为 %d, %v", tc.argv, at, ok, tc.at, tc.ok)
		}
	}
}

func TestTimelineParityItemsNormalizedToolsAndUsage(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "proj")
	testfs.PinProjectRoot(t, ws)
	plugCfg := filepath.Join(ws, ".agents", "plugins", "demo_plug", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(plugCfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugCfg, []byte(`{"mcpServers":{"phone_ws_helper":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	agyDir := Dir(home)
	id := "44444444-5555-6666-7777-888888888888"
	path := writeTestTranscript(t, agyDir, id,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-08T10:00:00Z","content":"<user_information>\nCommand Working Directory: `+ws+`\n</user_information>\n<USER_REQUEST>检查设备</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T10:00:01Z","model":"gemini-4-pro","thinking":"先查设备再读文件","input_tokens":-10,"cache_read_tokens":2000,"output_tokens":0,"thought_tokens":80,"tool_calls":[{"id":"c1","name":"call_mcp_tool","args":{"ServerName":"\"phone\"","ToolName":"\"shell\"","Arguments":"\"{\\\"command\\\":\\\"id\\\"}\""}},{"id":"c2","name":"mcp_phone_ws_helper_find_device","args":{"q":"\"pixel\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-08T10:00:02Z","tool_call_id":"c1","content":"uid=1000"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"ERROR","created_at":"2026-12-08T10:00:03Z","tool_call_id":"c2","output":"device offline"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T10:00:04Z","model":"gemini-4-pro","content":"设备检查结束。","input_tokens":500,"cache_read_tokens":1000,"output_tokens":120,"thought_tokens":30}`,
	)

	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	r := transcript.New("h-")
	tr := usage.New()
	for _, ev := range tl.Events {
		conv.ApplyHistoryEventUsage(tr, ev)
		if ev.Type == "assistant" && ev.Message != nil {
			r.ApplyAssistantAt(*ev.Message, true, ev.Timestamp)
		} else if ev.Type == "user" && ev.Message != nil {
			r.ApplyUser(*ev.Message, true, transcript.UserOptions{UUID: ev.UUID, At: ev.Timestamp})
		}
	}
	r.FinishTurn(false)
	tr.FinishHistory()

	if len(r.Items) != 3 {
		t.Fatalf("items len = %d, want 3 (user + work + answer): %#v", len(r.Items), r.Items)
	}
	if r.Items[0].Kind != transcript.KindUser || r.Items[0].Text != "检查设备" {
		t.Fatalf("item[0] = %#v", r.Items[0])
	}
	work := r.Items[1]
	if work.Kind != transcript.KindWork || len(work.Steps) != 3 {
		t.Fatalf("item[1] work = %#v", work)
	}
	if work.Steps[0].Kind != transcript.StepThinking || work.Steps[0].Text != "先查设备再读文件" {
		t.Fatalf("step[0] thinking = %#v", work.Steps[0])
	}
	if work.Steps[1].Name != "mcp__phone__shell" || work.Steps[1].Status != transcript.ToolSuccess || work.Steps[1].Result != "uid=1000" {
		t.Fatalf("step[1] shell = %#v", work.Steps[1])
	}
	var shellIn map[string]any
	if err := json.Unmarshal(work.Steps[1].Input, &shellIn); err != nil {
		t.Fatalf("unmarshal shell input: %v", err)
	}
	if argsMap, ok := shellIn["Arguments"].(map[string]any); !ok || argsMap["command"] != "id" {
		t.Fatalf("shell Arguments not unpacked to object: %#v", shellIn)
	}
	if work.Steps[2].Name != "mcp__phone_ws_helper__find_device" || work.Steps[2].Status != transcript.ToolFailed || work.Steps[2].Result != "device offline" {
		t.Fatalf("step[2] ws helper = %#v", work.Steps[2])
	}
	if r.Items[2].Kind != transcript.KindAnswer || r.Items[2].Text != "设备检查结束。" {
		t.Fatalf("item[2] answer = %#v", r.Items[2])
	}

	snap := tr.Snapshot(nil)
	wantTotal := usage.Tokens{Input: 500, Output: 200, CacheRead: 3000, CacheWrite: 0}
	if snap.Total != wantTotal {
		t.Fatalf("usage Total = %+v, want %+v", snap.Total, wantTotal)
	}
}

func TestDecodeToolArgsAndUnpackMCPArgumentsEdges(t *testing.T) {
	if got := DecodeToolArgs(nil); len(got) != 0 {
		t.Fatalf("DecodeToolArgs(nil) = %#v, want empty map", got)
	}

	decoded := DecodeToolArgs(map[string]any{
		"Empty":    "",
		"MultiTok": "10 20",
		"Nested":   `{"k":"v","n":2}`,
		"Arr":      `["a","b"]`,
		"RawInt":   42,
		"Plain":    "hello world",
	})
	if decoded["Empty"] != "" || decoded["MultiTok"] != "10 20" || decoded["RawInt"] != 42 || decoded["Plain"] != "hello world" {
		t.Fatalf("DecodeToolArgs boundary mismatch: %#v", decoded)
	}
	if nested, ok := decoded["Nested"].(map[string]any); !ok || nested["k"] != "v" {
		t.Fatalf("Nested = %#v", decoded["Nested"])
	}
	if arr, ok := decoded["Arr"].([]any); !ok || !reflect.DeepEqual(arr, []any{"a", "b"}) {
		t.Fatalf("Arr = %#v", decoded["Arr"])
	}

	cases := []struct {
		name  string
		input map[string]any
		want  any
	}{
		{"spaced_json_object", map[string]any{"Arguments": "  {\"command\":\"id\"}  "}, map[string]any{"command": "id"}},
		{"already_object", map[string]any{"Arguments": map[string]any{"a": "b"}}, map[string]any{"a": "b"}},
		{"array_string_kept", map[string]any{"Arguments": "[1,2]"}, "[1,2]"},
		{"malformed_json_kept", map[string]any{"Arguments": "{bad"}, "{bad"},
		{"empty_string_kept", map[string]any{"Arguments": ""}, ""},
		{"plain_string_kept", map[string]any{"Arguments": "plain"}, "plain"},
		{"non_string_kept", map[string]any{"Arguments": 123}, 123},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unpackMCPArguments(tc.input)
			if !reflect.DeepEqual(tc.input["Arguments"], tc.want) {
				t.Fatalf("Arguments = %#v, want %#v", tc.input["Arguments"], tc.want)
			}
		})
	}
}

func TestReadTimelinePreservesBigIntegersInToolInput(t *testing.T) {
	const (
		big1 = "9007199254740993"
		big2 = "18446744073709551615"
	)
	line := `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-18T00:00:00Z","tool_calls":[` +
		`{"id":"c1","name":"mcp_demo_query","args":{"raw_num":` + big1 + `,"quoted_num":"` + big2 + `"}},` +
		`{"id":"c2","name":"call_mcp_tool","args":{"ServerName":"\"demo\"","ToolName":"\"query\"","Arguments":"\"{\\\"id\\\":` + big1 + `}\""}}` +
		`]}`
	var st rawStep
	if err := json.Unmarshal([]byte(line), &st); err != nil {
		t.Fatalf("unmarshal rawStep: %v", err)
	}
	msg, _ := plannerMessageFor(st, "s-big", &mcpNameResolver{})
	if len(msg.Content.Blocks) != 2 {
		t.Fatalf("blocks = %+v", msg.Content.Blocks)
	}
	d0 := transcript.PresentTool(msg.Content.Blocks[0].Name, msg.Content.Blocks[0].Input, "zh-Hans").Detail
	if !strings.Contains(d0, big1) || !strings.Contains(d0, big2) || strings.Contains(d0, "9007199254740992") {
		t.Fatalf("Antigravity 工具参数丢失大整数精度：raw=%s detail=%s", msg.Content.Blocks[0].Input, d0)
	}
	d1 := transcript.PresentTool(msg.Content.Blocks[1].Name, msg.Content.Blocks[1].Input, "zh-Hans").Detail
	if !strings.Contains(d1, big1) || strings.Contains(d1, "9007199254740992") {
		t.Fatalf("Antigravity call_mcp_tool 参数丢失大整数精度：raw=%s detail=%s", msg.Content.Blocks[1].Input, d1)
	}
}

func TestSharedServerSessions(t *testing.T) {
	real := t.TempDir()
	for _, dir := range []string{"presence", "conversations"} {
		if err := os.MkdirAll(filepath.Join(real, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 家目录经符号链接进来时，/proc/<pid>/fd 里是解析后的路径
	link := filepath.Join(t.TempDir(), "agy")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	const (
		attached = "11111111-2222-4333-8444-555555555555"
		running  = "66666666-2222-4333-8444-555555555555"
		idle     = "77777777-2222-4333-8444-555555555555"
	)
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	targets := []string{
		filepath.Join(resolved, "conversations", running+".db"),
		filepath.Join(resolved, "conversations", running+".db"),
		filepath.Join(resolved, "conversations", running+".db-wal"),
		filepath.Join(resolved, "conversations", idle+".db"),
		filepath.Join(resolved, "conversations", attached+".db"),
		filepath.Join(resolved, "presence", attached+".lock") + " (deleted)",
		filepath.Join(resolved, "conversation_summaries.db"),
		"/elsewhere/conversations/" + running + ".db",
		"socket:[1]",
	}
	gotAttached, gotUnattached := SharedServerSessions(targets, fsutil.ResolvedPrefix(link, "presence"), fsutil.ResolvedPrefix(link, "conversations"), func(id string) bool { return id != idle })
	if !slices.Equal(gotAttached, []string{attached}) || !slices.Equal(gotUnattached, []string{running}) {
		t.Fatalf("SharedServerSessions = %v, %v", gotAttached, gotUnattached)
	}
	if !IsSharedServer([]string{"agy", "remote-control", "run"}, []string{"socket:[1]", SharedServerLock(link) + " (deleted)"}, SharedServerLock(link)) {
		t.Fatal("持有已删掉的 server 锁也是共享 server")
	}
}
