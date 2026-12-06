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
)

// 「本对话全部放行」开关测试：内存管道假 ACP 每一轮先要确认一次改文件（edit_file），再问一次问题（AskUserQuestion），
// 验证哪些确认交到了 Zeta（can_use_tool），哪些被桥自动批准，且零子进程开销。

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

func (r *allowAllRun) control(id string, req map[string]any) {
	r.h.sendStdin(map[string]any{"type": "control_request", "request_id": id, "request": req})
}

func (r *allowAllRun) controlReply(id string) map[string]any {
	r.t.Helper()
	ev := r.h.waitControlReply(id)
	resp, _ := ev["response"].(map[string]any)
	body, _ := resp["response"].(map[string]any)
	return body
}

// turn 发一条消息，替用户批准交过来的每个确认，到这一轮结束；返回交过来的工具名和这一轮 system init 行。
func (r *allowAllRun) turn(uuid string) (asked []string, init map[string]any) {
	r.t.Helper()
	r.h.sendStdin(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": "改 a.go"}})
	r.h.waitOut("一轮结束", func(ev map[string]any) bool {
		switch {
		case ev["type"] == "system" && ev["subtype"] == "init":
			init = ev
		case ev["type"] == "control_request":
			req, _ := ev["request"].(map[string]any)
			if req["subtype"] == "can_use_tool" {
				asked = append(asked, req["tool_name"].(string))
				reqID, _ := ev["request_id"].(string)
				r.h.sendStdin(allowResponseLine(reqID))
			}
		}
		return ev["type"] == "result"
	})
	return asked, init
}

func (r *allowAllRun) finish() {
	r.t.Helper()
	r.control("end-1", map[string]any{"subtype": "end_session"})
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

func wantAllowAll(t *testing.T, where string, gotOn, gotLocked any, on, locked bool) {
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

// checkAllowAllWithMode 用模式 mode 起桥，on 时用 set_allow_all 开全部放行，跑一轮看哪些确认交给了 Zeta、模式设给 ACP 的是什么。
func checkAllowAllWithMode(t *testing.T, mode string, on bool) {
	acpOf := map[string]string{"default": "default", "acceptEdits": "accept-edits", "plan": "plan", "auto": "auto"}
	home := t.TempDir()
	r := startAllowAllBridge(t, home, "--permission-mode", mode)
	r.control("init-1", map[string]any{"subtype": "initialize"})
	init := r.controlReply("init-1")
	if init["current_permission_mode"] != mode {
		t.Fatalf("initialize 报的模式 = %v，应为 %s", init["current_permission_mode"], mode)
	}
	wantAllowAll(t, "initialize", init["allow_all"], init["allow_all_locked"], false, false)
	if on {
		r.control("aa-1", map[string]any{"subtype": "set_allow_all", "allow_all": true})
		status := r.h.waitOut("开关后的 status 行", func(ev map[string]any) bool { return ev["subtype"] == "status" })
		wantAllowAll(t, "status", status["allowAll"], status["allowAllLocked"], true, false)
		if status["permissionMode"] != mode {
			t.Fatalf("开了全部放行后模式变成了 %v，应仍是 %s", status["permissionMode"], mode)
		}
		got := r.controlReply("aa-1")
		wantAllowAll(t, "set_allow_all 应答", got["allow_all"], got["allow_all_locked"], true, false)
	}
	asked, turnInit := r.turn("u-1")
	r.finish()

	want := []string{"edit_file", "AskUserQuestion"}
	if on {
		want = []string{"AskUserQuestion"} // 提问照常交给用户
	}
	if !slices.Equal(asked, want) {
		t.Fatalf("交给 Zeta 的确认 = %v，应为 %v", asked, want)
	}
	if turnInit["permissionMode"] != mode {
		t.Fatalf("这一轮 init 报的模式 = %v，应为 %s", turnInit["permissionMode"], mode)
	}
	wantAllowAll(t, "这一轮 init", turnInit["allowAll"], turnInit["allowAllLocked"], on, false)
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
	r.control("init-1", map[string]any{"subtype": "initialize"})
	init := r.controlReply("init-1")
	if init["current_permission_mode"] != "plan" {
		t.Fatalf("模式应照设置里的 agentMode 为 plan，实际 %v", init["current_permission_mode"])
	}
	wantAllowAll(t, "initialize", init["allow_all"], init["allow_all_locked"], true, true)

	// 锁定时关不掉
	r.control("aa-1", map[string]any{"subtype": "set_allow_all", "allow_all": false})
	got := r.controlReply("aa-1")
	wantAllowAll(t, "关开关的应答", got["allow_all"], got["allow_all_locked"], true, true)

	asked, turnInit := r.turn("u-1")
	r.finish()
	if !slices.Equal(asked, []string{"AskUserQuestion"}) {
		t.Fatalf("锁定时交给 Zeta 的确认 = %v，应只有提问", asked)
	}
	wantAllowAll(t, "这一轮 init", turnInit["allowAll"], turnInit["allowAllLocked"], true, true)
	if raw, _ := os.ReadFile(settings); string(raw) != `{"agentMode":"plan","toolPermission":"always-proceed"}` {
		t.Fatalf("桥改了设置文件：%s", raw)
	}
}

func TestBridgeAllowAllKeptOnResumeAndToggledOff(t *testing.T) {
	home := t.TempDir()
	r := startAllowAllBridge(t, home, "--resume", allowAllSID, "--permission-mode", "acceptEdits", "--allow-all")
	r.control("init-1", map[string]any{"subtype": "initialize"})
	init := r.controlReply("init-1")
	if init["current_permission_mode"] != "acceptEdits" {
		t.Fatalf("接着的会话模式 = %v，应为 acceptEdits", init["current_permission_mode"])
	}
	wantAllowAll(t, "接着会话后的 initialize", init["allow_all"], init["allow_all_locked"], true, false)
	if asked, _ := r.turn("u-1"); !slices.Equal(asked, []string{"AskUserQuestion"}) {
		t.Fatalf("开着时交给 Zeta 的确认 = %v，应只有提问", asked)
	}

	r.control("aa-1", map[string]any{"subtype": "set_allow_all", "allow_all": false})
	status := r.h.waitOut("关掉后的 status 行", func(ev map[string]any) bool { return ev["subtype"] == "status" })
	wantAllowAll(t, "关掉后的 status", status["allowAll"], status["allowAllLocked"], false, false)
	r.controlReply("aa-1")
	asked, turnInit := r.turn("u-2")
	r.finish()
	if !slices.Equal(asked, []string{"edit_file", "AskUserQuestion"}) {
		t.Fatalf("关掉后交给 Zeta 的确认 = %v，应两个都有", asked)
	}
	wantAllowAll(t, "关掉后这一轮 init", turnInit["allowAll"], turnInit["allowAllLocked"], false, false)
	if !slices.Contains(r.sessions(), "session/resume") {
		t.Fatalf("没有接着原会话：%v", r.sessions())
	}
}

// 起桥时给了 agy 没有的模式（例如旧的 bypassPermissions）：不交给 agy，按设置里的默认模式起。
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
	r.control("init-1", map[string]any{"subtype": "initialize"})
	init := r.controlReply("init-1")
	if init["current_permission_mode"] != "plan" {
		t.Fatalf("模式应照设置里的 agentMode 为 plan，实际 %v", init["current_permission_mode"])
	}
	wantAllowAll(t, "initialize", init["allow_all"], init["allow_all_locked"], false, false)
	r.finish()
	if got := r.modes(); !slices.Equal(got, []string{"plan"}) {
		t.Fatalf("设给 ACP 的模式 = %v，应为 [plan]", got)
	}
}
