package agybridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

const allowAllSID = "33333333-4444-5555-6666-777777777777"

type allowAllRun struct {
	t           *testing.T
	h           *inProcBridge
	mu          sync.Mutex
	sessionReqs []string
	configModes []string
	done        chan struct{}
}

func startAllowAllBridge(t *testing.T, home string, args ...string) *allowAllRun {
	t.Helper()
	t.Setenv("GEMINI_API_KEY", "")
	opts := RunOptions{Options: bridgekit.ParseFlags(append([]string{"--cwd", home}, args...))}
	opts.Home = home
	if _, ok := zetaModeToACP(opts.PermissionMode); !ok {
		opts.PermissionMode = ""
	}
	h := startInProcBridgeWithOpts(t, "", opts)
	r := &allowAllRun{t: t, h: h, done: make(chan struct{})}
	go r.serveACP()
	t.Cleanup(func() {
		h.close()
		<-r.done
	})
	return r
}

func (r *allowAllRun) serveACP() {
	defer close(r.done)
	for m := range r.h.acpInCh {
		switch m.Method {
		case "session/new", "session/resume":
			r.mu.Lock()
			r.sessionReqs = append(r.sessionReqs, m.Method)
			r.mu.Unlock()
			r.h.sendACP(map[string]any{
				"jsonrpc": "2.0", "id": m.ID,
				"result": map[string]any{
					"sessionId": allowAllSID,
					"configOptions": []any{
						map[string]any{
							"id": "mode", "currentValue": "default",
							"options": []any{
								map[string]any{"value": "default", "name": "Default"},
								map[string]any{"value": "accept-edits", "name": "Accept edits"},
								map[string]any{"value": "plan", "name": "Plan"},
								map[string]any{"value": "auto", "name": "Auto"},
							},
						},
					},
				},
			})
			r.h.sendACP(acpUpdateMsg(allowAllSID, map[string]any{
				"sessionUpdate":     "available_commands_update",
				"availableCommands": []any{},
			}))
		case "session/set_config_option":
			var p struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.ConfigID == "mode" {
				r.mu.Lock()
				r.configModes = append(r.configModes, p.Value)
				r.mu.Unlock()
				r.h.sendACP(map[string]any{
					"jsonrpc": "2.0", "id": m.ID,
					"result": map[string]any{"configOptions": []any{map[string]any{"id": "mode", "currentValue": p.Value}}},
				})
			} else {
				r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"configOptions": []any{}}})
			}
		case "session/prompt":
			r.h.sendACP(map[string]any{
				"jsonrpc": "2.0", "id": 901, "method": "session/request_permission",
				"params": map[string]any{
					"sessionId": allowAllSID,
					"toolCall": map[string]any{
						"toolCallId": "tc-edit", "title": "Edit a.go", "kind": "edit",
						"rawInput": map[string]any{"Path": "a.go", "Target": "old", "Replacement": "new"},
					},
					"options": []any{
						map[string]any{"optionId": "opt-allow", "name": "Allow", "kind": "allow_once"},
						map[string]any{"optionId": "opt-deny", "name": "Deny", "kind": "reject_once"},
					},
				},
			})
			reply1, ok := <-r.h.acpInCh
			if !ok || !strings.Contains(string(reply1.Result), `"opt-allow"`) {
				return
			}
			r.h.sendACP(map[string]any{
				"jsonrpc": "2.0", "id": 902, "method": "session/request_permission",
				"params": map[string]any{
					"sessionId": allowAllSID,
					"toolCall": map[string]any{
						"toolCallId": "tc-ask", "title": "Ask", "kind": "other",
						"rawInput": map[string]any{"questions": []any{map[string]any{"question": "继续吗？", "options": []any{map[string]any{"label": "是"}}}}},
					},
					"options": []any{
						map[string]any{"optionId": "opt-allow", "name": "Allow", "kind": "allow_once"},
						map[string]any{"optionId": "opt-deny", "name": "Deny", "kind": "reject_once"},
					},
				},
			})
			reply2, ok := <-r.h.acpInCh
			if !ok || !strings.Contains(string(reply2.Result), `"opt-allow"`) {
				return
			}
			r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"stopReason": "end_turn"}})
		case "session/close":
			r.h.sendACP(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
		}
	}
}

func (r *allowAllRun) control(id string, action bridgeproto.ControlAction, fill func(*bridgeproto.ControlRequestBody)) {
	r.h.sendStdin(busControlReq(id, action, fill))
}

func (r *allowAllRun) controlReply(id string) map[string]any {
	r.t.Helper()
	ev := r.h.waitControlReply(id)
	payload := busEvPayload(ev)
	if ok, _ := payload["ok"].(bool); !ok {
		r.t.Fatalf("控制请求 %s 失败：%v", id, ev)
	}
	body, _ := payload["result"].(map[string]any)
	return body
}

func (r *allowAllRun) turn(uuid string) (asked []string, init map[string]any) {
	r.t.Helper()
	r.h.sendStdin(busUserText(uuid, "改 a.go"))
	r.h.waitOut("一轮结束", func(ev map[string]any) bool {
		switch busEvKind(ev) {
		case bridgeproto.KindSessionInit:
			init = busEvPayload(ev)
		case bridgeproto.KindPermissionRequest:
			payload := busEvPayload(ev)
			if name, _ := payload["tool_name"].(string); name != "" {
				asked = append(asked, name)
			}
			reqID, _ := payload["request_id"].(string)
			r.h.sendStdin(allowResponseLine(reqID))
		case bridgeproto.KindTurnResult:
			return true
		}
		return false
	})
	return asked, init
}

func (r *allowAllRun) finish() {
	r.t.Helper()
	r.control("end-1", bridgeproto.ControlEndSession, nil)
	r.h.waitControlReply("end-1")
	r.h.close()
	<-r.done
}

func (r *allowAllRun) modes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.configModes)
}

func (r *allowAllRun) sessions() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sessionReqs)
}

func modeMap(m map[string]any) map[string]any {
	mode, _ := m["mode"].(map[string]any)
	return mode
}

func boolVal(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func wantAllowAll(t *testing.T, where string, gotOn, gotLocked bool, on, locked bool) {
	t.Helper()
	if gotOn != on || gotLocked != locked {
		t.Fatalf("%s：全部放行 = (%v, 锁定 %v)，应为 (%v, 锁定 %v)", where, gotOn, gotLocked, on, locked)
	}
}

func TestBridgeAllowAllWithEachMode(t *testing.T) {
	for _, mode := range []string{"default", "acceptEdits", "plan", "auto"} {
		for _, on := range []bool{false, true} {
			name := mode + "/关"
			if on {
				name = mode + "/开"
			}
			t.Run(name, func(t *testing.T) { checkAllowAllWithMode(t, mode, on) })
		}
	}
}

func checkAllowAllWithMode(t *testing.T, mode string, on bool) {
	acpOf := map[string]string{"default": "default", "acceptEdits": "accept-edits", "plan": "plan", "auto": "auto"}
	home := t.TempDir()
	r := startAllowAllBridge(t, home, "--permission-mode", mode)
	r.control("init-1", bridgeproto.ControlInitialize, nil)
	init := r.controlReply("init-1")
	initMode := modeMap(init)
	if initMode["canonical"] != mode {
		t.Fatalf("initialize 报的模式 = %v，应为 %s", initMode["canonical"], mode)
	}
	wantAllowAll(t, "initialize", boolVal(initMode, "allow_all"), boolVal(initMode, "allow_all_locked"), false, false)
	if on {
		r.h.sendStdin(busSetAllowAllReq("aa-1", true))
		status := r.h.waitOut("开关后的 status 行", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindStatusUpdate })
		statusMode := modeMap(busEvPayload(status))
		wantAllowAll(t, "status", boolVal(statusMode, "allow_all"), boolVal(statusMode, "allow_all_locked"), true, false)
		if statusMode["canonical"] != mode {
			t.Fatalf("开了全部放行后模式变成了 %v，应仍是 %s", statusMode["canonical"], mode)
		}
		got := r.controlReply("aa-1")
		wantAllowAll(t, "set_allow_all 应答", boolVal(got, "allow_all"), boolVal(got, "allow_all_locked"), true, false)
	}
	asked, turnInit := r.turn("u-1")
	r.finish()

	want := []string{"edit_file", "AskUserQuestion"}
	if on {
		want = []string{"AskUserQuestion"}
	}
	if !slices.Equal(asked, want) {
		t.Fatalf("交给 Zeta 的确认 = %v，应为 %v", asked, want)
	}
	turnMode := modeMap(turnInit)
	if turnMode["canonical"] != mode {
		t.Fatalf("这一轮 init 报的模式 = %v，应为 %s", turnMode["canonical"], mode)
	}
	wantAllowAll(t, "这一轮 init", boolVal(turnMode, "allow_all"), boolVal(turnMode, "allow_all_locked"), on, false)
	// 模式只按选的设给 ACP（会话开始时是 default 就不用设），开关不把它改成 auto
	var wantModes []string
	if mode != "default" {
		wantModes = []string{acpOf[mode]}
	}
	if got := r.modes(); !slices.Equal(got, wantModes) {
		t.Fatalf("设给 ACP 的模式 = %v，应为 %v", got, wantModes)
	}
}

func TestBridgeAllowAllLockedBySettings(t *testing.T) {
	home := t.TempDir()
	settings := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"agentMode":"plan","toolPermission":"always-proceed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := startAllowAllBridge(t, home)
	r.control("init-1", bridgeproto.ControlInitialize, nil)
	init := r.controlReply("init-1")
	initMode := modeMap(init)
	if initMode["canonical"] != "plan" {
		t.Fatalf("模式应照设置里的 agentMode 为 plan，实际 %v", initMode["canonical"])
	}
	wantAllowAll(t, "initialize", boolVal(initMode, "allow_all"), boolVal(initMode, "allow_all_locked"), true, true)

	r.h.sendStdin(busSetAllowAllReq("aa-1", false))
	got := r.controlReply("aa-1")
	wantAllowAll(t, "关开关的应答", boolVal(got, "allow_all"), boolVal(got, "allow_all_locked"), true, true)

	asked, turnInit := r.turn("u-1")
	r.finish()
	if !slices.Equal(asked, []string{"AskUserQuestion"}) {
		t.Fatalf("锁定时交给 Zeta 的确认 = %v，应只有提问", asked)
	}
	turnMode := modeMap(turnInit)
	wantAllowAll(t, "这一轮 init", boolVal(turnMode, "allow_all"), boolVal(turnMode, "allow_all_locked"), true, true)
	if raw, _ := os.ReadFile(settings); string(raw) != `{"agentMode":"plan","toolPermission":"always-proceed"}` {
		t.Fatalf("桥改了设置文件：%s", raw)
	}
}

func TestBridgeAllowAllKeptOnResumeAndToggledOff(t *testing.T) {
	home := t.TempDir()
	r := startAllowAllBridge(t, home, "--resume", allowAllSID, "--permission-mode", "acceptEdits", "--allow-all")
	r.control("init-1", bridgeproto.ControlInitialize, nil)
	init := r.controlReply("init-1")
	initMode := modeMap(init)
	if initMode["canonical"] != "acceptEdits" {
		t.Fatalf("接着的会话模式 = %v，应为 acceptEdits", initMode["canonical"])
	}
	wantAllowAll(t, "接着会话后的 initialize", boolVal(initMode, "allow_all"), boolVal(initMode, "allow_all_locked"), true, false)
	if asked, _ := r.turn("u-1"); !slices.Equal(asked, []string{"AskUserQuestion"}) {
		t.Fatalf("开着时交给 Zeta 的确认 = %v，应只有提问", asked)
	}

	r.h.sendStdin(busSetAllowAllReq("aa-1", false))
	status := r.h.waitOut("关掉后的 status 行", func(ev map[string]any) bool { return busEvKind(ev) == bridgeproto.KindStatusUpdate })
	statusMode := modeMap(busEvPayload(status))
	wantAllowAll(t, "关掉后的 status", boolVal(statusMode, "allow_all"), boolVal(statusMode, "allow_all_locked"), false, false)
	r.controlReply("aa-1")
	asked, turnInit := r.turn("u-2")
	r.finish()
	if !slices.Equal(asked, []string{"edit_file", "AskUserQuestion"}) {
		t.Fatalf("关掉后交给 Zeta 的确认 = %v，应两个都有", asked)
	}
	turnMode := modeMap(turnInit)
	wantAllowAll(t, "关掉后这一轮 init", boolVal(turnMode, "allow_all"), boolVal(turnMode, "allow_all_locked"), false, false)
	if !slices.Contains(r.sessions(), "session/resume") {
		t.Fatalf("没有接着原会话：%v", r.sessions())
	}
}

func TestBridgeIgnoresUnknownLaunchMode(t *testing.T) {
	home := t.TempDir()
	settings := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"agentMode":"plan"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := startAllowAllBridge(t, home, "--permission-mode", "bypassPermissions")
	r.control("init-1", bridgeproto.ControlInitialize, nil)
	init := r.controlReply("init-1")
	initMode := modeMap(init)
	if initMode["canonical"] != "plan" {
		t.Fatalf("模式应照设置里的 agentMode 为 plan，实际 %v", initMode["canonical"])
	}
	wantAllowAll(t, "initialize", boolVal(initMode, "allow_all"), boolVal(initMode, "allow_all_locked"), false, false)
	r.finish()
	if got := r.modes(); !slices.Equal(got, []string{"plan"}) {
		t.Fatalf("设给 ACP 的模式 = %v，应为 [plan]", got)
	}
}

func TestControlSetModeAndModelFailClosedOnRPCError(t *testing.T) {
	home := t.TempDir()
	opts := RunOptions{Options: bridgekit.ParseFlags([]string{"--cwd", home})}
	opts.Home = home
	h := startInProcBridgeWithOpts(t, "", opts)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for m := range h.acpInCh {
			switch m.Method {
			case "session/new", "session/resume":
				h.sendACP(map[string]any{
					"jsonrpc": "2.0", "id": m.ID,
					"result": map[string]any{
						"sessionId": allowAllSID,
						"configOptions": []any{
							map[string]any{"id": "mode", "currentValue": "default"},
							map[string]any{"id": "model", "currentValue": "gemini-4-neon"},
						},
					},
				})
			case "session/set_config_option":
				h.sendACP(map[string]any{
					"jsonrpc": "2.0", "id": m.ID,
					"error": map[string]any{"code": -32000, "message": "config rejected"},
				})
			}
		}
	}()
	t.Cleanup(func() {
		h.close()
		<-done
	})

	h.sendStdin(busControlReq("init-err", bridgeproto.ControlInitialize, nil))
	_ = h.waitControlReply("init-err")

	// set_permission_mode 失败时必须返回 error，且不得覆盖 userMode。
	h.sendStdin(busControlReq("mode-err", bridgeproto.ControlSetPermissionMode, func(r *bridgeproto.ControlRequestBody) {
		r.Mode = "acceptEdits"
	}))
	modeResp := h.waitControlReply("mode-err")
	if modeResp["ok"] == true {
		t.Fatalf("setConfigOption(mode) 失败时应回复错误，实际：%v", modeResp)
	}
	var gotMode string
	h.b.RunOnLoop(func() { gotMode = h.b.userMode })
	if gotMode == "acceptEdits" {
		t.Fatalf("setConfigOption(mode) 失败时不得更新 b.userMode，实际：%q", gotMode)
	}

	// set_model 失败时必须返回 error。
	h.sendStdin(busControlReq("model-err", bridgeproto.ControlSetModel, func(r *bridgeproto.ControlRequestBody) {
		r.Model = "nonexistent-model"
	}))
	modelResp := h.waitControlReply("model-err")
	if modelResp["ok"] == true {
		t.Fatalf("setConfigOption(model) 失败时应回复错误，实际：%v", modelResp)
	}
}
