package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
)

func TestCliDirNameIsolationPreventsGlobalAlwaysProceed(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(agyDir, "zeta-ro"), 0o700); err != nil {
		t.Fatal(err)
	}
	// 默认 settings.json 设为 always-proceed；隔离目录 zeta-ro 设为 ask
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{"toolPermission":"always-proceed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "zeta-ro", "settings.json"), []byte(`{"toolPermission":"ask"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	opts := bridgekit.Options{Home: home, Cwd: home, Sandbox: true, CliDirName: "zeta-ro"}
	args := buildACPArgs(opts)
	if !slices.Contains(args, "--cli_dir_name") || !slices.Contains(args, "zeta-ro") || !slices.Contains(args, "--sandbox") {
		t.Fatalf("buildACPArgs 应携带 --cli_dir_name zeta-ro 与 --sandbox，got=%v", args)
	}

	b := &bridge{opts: RunOptions{Options: opts}, agyDir: agyDir}
	got := b.readAgySettings()
	if got.toolPermission == harnessdef.AgyToolAlwaysProceed {
		t.Fatalf("使用 --cli_dir_name 隔离目录时不得继承全局 always-proceed，got=%+v", got)
	}
	if got.toolPermission != "ask" {
		t.Fatalf("应读取 zeta-ro/settings.json 的 toolPermission=ask，got=%+v", got)
	}
}

func TestWorktreeRootGuardsWritesBeforeAllowAll(t *testing.T) {
	base := t.TempDir()
	wt := filepath.Join(base, "wt")
	outside := filepath.Join(base, "main")
	for _, d := range []string{wt, outside} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	escapeLink := filepath.Join(wt, "escape")
	if err := os.Symlink(outside, escapeLink); err != nil {
		t.Fatal(err)
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.opts.WorktreeRoot = wt
	b.opts.Cwd = wt
	b.allowAll = true

	send := func(id, toolCallJSON string) []map[string]any {
		out.Reset()
		acpOut.Reset()
		b.onPermissionRequest(json.RawMessage(id), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":`+toolCallJSON+`,
			"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
		}`))
		return decodeLines(t, &acpOut)
	}

	// 1. 越界写路径、父目录软链逃逸新建、多 locations 含越界、无路径写工具、kind=edit 未知工具 -> 全部在 allowAll 前拒绝
	for _, tc := range []struct {
		name, id, toolCall string
	}{
		{"outside_input_path", "1", `{"toolCallId":"t1","name":"write_file","kind":"edit","rawInput":{"Path":"` + filepath.Join(outside, "a.go") + `"}}`},
		{"symlink_escape_new_file", "2", `{"toolCallId":"t2","name":"write_file","kind":"edit","rawInput":{"Path":"` + filepath.Join(escapeLink, "sub", "new.go") + `"}}`},
		{"locations_second_escapes", "3", `{"toolCallId":"t3","name":"edit_file","kind":"edit","rawInput":{},"locations":[{"path":"` + filepath.Join(wt, "ok.go") + `"},{"path":"` + filepath.Join(outside, "bad.go") + `"}]}`},
		{"write_without_path_fail_closed", "4", `{"toolCallId":"t4","name":"write_file","kind":"edit","rawInput":{}}`},
		{"unknown_tool_with_edit_kind", "5", `{"toolCallId":"t5","name":"custom_patcher","kind":"edit","rawInput":{"target":"` + filepath.Join(outside, "x.go") + `"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replies := send(tc.id, tc.toolCall)
			if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-deny" {
				t.Fatalf("%s 应在 allowAll 之前被 WorktreeRoot 守卫拒绝，got=%v", tc.name, replies)
			}
		})
	}

	// 2. worktree 内合法写路径 -> 照常按 allowAll 放行
	replies := send("6", `{"toolCallId":"t6","name":"edit_file","kind":"edit","rawInput":{"Path":"`+filepath.Join(wt, "ok.go")+`"}}`)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-allow" {
		t.Fatalf("合法 worktree 写路径应按 allowAll 放行，got=%v", replies)
	}

	// 3. 只读工具不受 WorktreeRoot 写守卫拦截
	replies = send("7", `{"toolCallId":"t7","name":"read_file","kind":"read","rawInput":{"Path":"`+filepath.Join(outside, "readme.md")+`"}}`)
	if len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-allow" {
		t.Fatalf("只读工具不应被 WorktreeRoot 写守卫拦截，got=%v", replies)
	}
}

func TestElicitationMetaToolNameAndLocalDenyMerge(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{
		"permissions": {"deny": ["command(rm -rf *)", "mcp(linear:delete_issue)"]}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agyDir

	// 1. CliDirName == "" 且仅下发 req.DenyRules -> 保留并合并本机 settings.json 的 permissions.deny
	b.controlApplyFlagSettings("cfg-deny-only", bridgeproto.ControlRequestBody{
		RequestID: "cfg-deny-only",
		Action:    bridgeproto.ControlApplyFlagSettings,
		DenyRules: []string{"mcp__zeta-peers__*"},
	})
	acpOut.Reset()
	b.onPermissionRequest(json.RawMessage("1"), json.RawMessage(`{
		"sessionId":"s1",
		"toolCall":{"toolCallId":"tc-rm","name":"run_command","kind":"execute","rawInput":{"CommandLine":"rm -rf /tmp/x"}},
		"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
	}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 1 || replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"] != "opt-deny" {
		t.Fatalf("仅下发 req.DenyRules 时不得抹掉本机 permissions.deny，got=%v", replies)
	}

	// 2. elicitation 从 _meta.toolName 与 _meta.tool_name 提取并命中 mcp(server:tool) / mcp__server__*
	for _, tc := range []struct {
		name, payload string
	}{
		{"meta_toolName", `{"serverName":"linear","message":"del","_meta":{"toolName":"delete_issue"}}`},
		{"meta_tool_name", `{"serverName":"zeta-peers","message":"delegate","_meta":{"tool_name":"delegate_task"}}`},
	} {
		acpOut.Reset()
		b.onElicitationRequest(json.RawMessage("2"), json.RawMessage(tc.payload))
		if replies := decodeLines(t, &acpOut); len(replies) != 1 || replies[0]["result"].(map[string]any)["action"] != "decline" {
			t.Fatalf("%s 应被合并后的 deny 规则拦截，got=%v", tc.name, replies)
		}
	}

	// 3. 经 RawSettings.permissions.deny 仅下发 deny（delegation 路径）同样合并本机 deny
	b.controlApplyFlagSettings("cfg-raw-deny", bridgeproto.ControlRequestBody{
		RequestID:   "cfg-raw-deny",
		Action:      bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{"permissions":{"deny":["mcp__zeta-peers__*"]}}`),
	})
	acpOut.Reset()
	b.onElicitationRequest(json.RawMessage("3"), json.RawMessage(`{"serverName":"linear","message":"del","_meta":{"toolName":"delete_issue"}}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 1 || replies[0]["result"].(map[string]any)["action"] != "decline" {
		t.Fatalf("经 RawSettings 仅下发 deny 时不得抹掉本机 permissions.deny，got=%v", replies)
	}

	// 4. CliDirName != "" 时不合并默认 settings.json
	b.opts.CliDirName = "zeta-ro"
	b.controlApplyFlagSettings("cfg-iso", bridgeproto.ControlRequestBody{
		RequestID: "cfg-iso",
		Action:    bridgeproto.ControlApplyFlagSettings,
		DenyRules: []string{"mcp__zeta-peers__*"},
	})
	acpOut.Reset()
	b.onElicitationRequest(json.RawMessage("4"), json.RawMessage(`{"serverName":"linear","message":"del","_meta":{"toolName":"delete_issue"}}`))
	if replies := decodeLines(t, &acpOut); len(replies) != 0 {
		t.Fatalf("隔离目录 CliDirName 非空时不应合并默认 settings.json 的 deny，got=%v", replies)
	}
}

func TestReadOnlyDenyRulesBlockWritesUnderAlwaysProceed(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "settings.json"), []byte(`{
		"toolPermission": "always-proceed",
		"permissions": {"deny": ["command(rm -rf *)"]}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	b.agyDir = agyDir
	b.allowAllLocked = true
	b.controlApplyFlagSettings("cfg-ro", bridgeproto.ControlRequestBody{
		RequestID: "cfg-ro",
		Action:    bridgeproto.ControlApplyFlagSettings,
		RawSettings: json.RawMessage(`{"permissions":{"deny":[
			"write_file","write_to_file","edit_file","multi_edit_file",
			"replace_file_content","multi_replace_file_content","Write","Edit","MultiEdit",
			"mcp__zeta-peers","mcp__zeta-peers__*"
		]}}`),
	})

	send := func(id, toolCall string) string {
		acpOut.Reset()
		b.onPermissionRequest(json.RawMessage(id), json.RawMessage(`{
			"sessionId":"s1",
			"toolCall":`+toolCall+`,
			"options":[{"optionId":"opt-allow","kind":"allow_once"},{"optionId":"opt-deny","kind":"reject_once"}]
		}`))
		replies := decodeLines(t, &acpOut)
		if len(replies) != 1 {
			t.Fatalf("expected 1 reply for id=%s, got=%v", id, replies)
		}
		return replies[0]["result"].(map[string]any)["outcome"].(map[string]any)["optionId"].(string)
	}

	// 1. 具名写工具与未知 kind=edit 工具在 always-proceed 下均须在放行前硬拒
	if got := send("1", `{"toolCallId":"t1","name":"write_file","kind":"edit","rawInput":{"Path":"`+filepath.Join(home, "a.txt")+`"}}`); got != "opt-deny" {
		t.Fatalf("write_file 应被硬拒，got=%s", got)
	}
	if got := send("2", `{"toolCallId":"t2","name":"custom_patcher","kind":"edit","rawInput":{"target":"`+filepath.Join(home, "b.txt")+`"}}`); got != "opt-deny" {
		t.Fatalf("kind=edit 未知工具应被硬拒，got=%s", got)
	}
	// 2. 本机 settings.json 的 permissions.deny 仍被合并生效
	if got := send("3", `{"toolCallId":"t3","name":"run_command","kind":"execute","rawInput":{"CommandLine":"rm -rf /tmp/demo"}}`); got != "opt-deny" {
		t.Fatalf("本机 permissions.deny 命中的危险命令应被硬拒，got=%s", got)
	}
	// 3. 跨目录只读文件与普通只读命令沿用 always-proceed 自动放行、零弹窗
	if got := send("4", `{"toolCallId":"t4","name":"read_file","kind":"read","rawInput":{"Path":"`+filepath.Join(outside, "other.go")+`"}}`); got != "opt-allow" {
		t.Fatalf("跨目录 read_file 应沿用 always-proceed 放行，got=%s", got)
	}
	if got := send("5", `{"toolCallId":"t5","name":"run_command","kind":"execute","rawInput":{"CommandLine":"git status --short"}}`); got != "opt-allow" {
		t.Fatalf("普通只读命令应沿用 always-proceed 放行，got=%s", got)
	}
}
