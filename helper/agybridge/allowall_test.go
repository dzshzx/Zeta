package agybridge

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// 「本对话全部放行」开关的端到端测试：假 agy 每一轮先要确认一次改文件（edit_file），再问一次问题（AskUserQuestion），
// 看哪些确认交到了 Zeta 这边（can_use_tool），哪些被桥自动批准。

const allowAllSID = "33333333-4444-5555-6666-777777777777"

// writeAllowAllFakeACP 写一个假 agy：session/new、session/resume 记进 sessions.log；set_config_option 记进 config.log，
// mode 的照请求的值答回去；每一轮先发 edit_file 的确认、再发提问的确认，各读一行答复。
func writeAllowAllFakeACP(t *testing.T, dir string) (bin, sessionLog, configLog string) {
	t.Helper()
	bin = filepath.Join(dir, "fake-agy-allow-all.sh")
	sessionLog = filepath.Join(dir, "sessions.log")
	configLog = filepath.Join(dir, "config.log")
	script := `#!/usr/bin/env bash
set -euo pipefail
sid=` + allowAllSID + `
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.20"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* || "$line" == *'"method":"session/resume"'* ]]; then
    printf '%s\n' "$line" >> "` + sessionLog + `"
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"%s","configOptions":[{"id":"mode","currentValue":"default","options":[{"value":"default","name":"Default"},{"value":"accept-edits","name":"Accept edits"},{"value":"plan","name":"Plan"},{"value":"auto","name":"Auto"}]}]}}\n' "$id" "$sid"
  elif [[ "$line" == *'"method":"session/set_config_option"'* ]]; then
    printf '%s\n' "$line" >> "` + configLog + `"
    if [[ "$line" == *'"configId":"mode"'* ]]; then
      val=$(printf '%s' "$line" | sed -n 's/.*"value":"\([^"]*\)".*/\1/p')
      printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[{"id":"mode","currentValue":"%s"}]}}\n' "$id" "$val"
    else
      printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[]}}\n' "$id"
    fi
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    printf '{"jsonrpc":"2.0","id":901,"method":"session/request_permission","params":{"sessionId":"%s","toolCall":{"toolCallId":"tc-edit","title":"Edit a.go","kind":"edit","rawInput":{"Path":"a.go","Target":"old","Replacement":"new"}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}}\n' "$sid"
    IFS= read -r reply
    [[ "$reply" == *'"opt-allow"'* ]] || exit 2
    printf '{"jsonrpc":"2.0","id":902,"method":"session/request_permission","params":{"sessionId":"%s","toolCall":{"toolCallId":"tc-ask","title":"Ask","kind":"other","rawInput":{"questions":[{"question":"继续吗？","options":[{"label":"是"}]}]}},"options":[{"optionId":"opt-allow","name":"Allow","kind":"allow_once"},{"optionId":"opt-deny","name":"Deny","kind":"reject_once"}]}}\n' "$sid"
    IFS= read -r reply
    [[ "$reply" == *'"opt-allow"'* ]] || exit 3
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, sessionLog, configLog
}

// allowAllRun 是跑着的一个桥：send 往它的标准输入写一行，until 读它的输出直到 match 为真的那一行。
type allowAllRun struct {
	t    *testing.T
	in   *io.PipeWriter
	sc   *bufio.Scanner
	done chan int
}

func startAllowAllBridge(t *testing.T, home string, args ...string) *allowAllRun {
	t.Helper()
	bin, _, _ := writeAllowAllFakeACP(t, home)
	t.Setenv("HOME", home)
	t.Setenv("ZETA_AGY_BIN", bin)
	t.Setenv("GEMINI_API_KEY", "")
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	r := &allowAllRun{t: t, in: inW, sc: bufio.NewScanner(outR), done: make(chan int, 1)}
	r.sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	go func() {
		r.done <- Run(append([]string{"--cwd", home}, args...), inR, outW, io.Discard)
		_ = outW.Close()
	}()
	return r
}

func (r *allowAllRun) send(v any) {
	b, _ := json.Marshal(v)
	_, _ = r.in.Write(append(b, '\n'))
}

func (r *allowAllRun) control(id string, req map[string]any) {
	r.send(map[string]any{"type": "control_request", "request_id": id, "request": req})
}

// until 读输出直到 match 为真，返回那一行解出来的对象；输出先结束了就判失败。
func (r *allowAllRun) until(what string, match func(ev map[string]any) bool) map[string]any {
	r.t.Helper()
	for r.sc.Scan() {
		var ev map[string]any
		if json.Unmarshal(r.sc.Bytes(), &ev) == nil && match(ev) {
			return ev
		}
	}
	r.t.Fatalf("桥的输出结束了，没等到%s", what)
	return nil
}

// controlReply 等 request_id 为 id 的应答，返回其中的 response。
func (r *allowAllRun) controlReply(id string) map[string]any {
	r.t.Helper()
	ev := r.until("控制请求 "+id+" 的应答", func(ev map[string]any) bool {
		resp, _ := ev["response"].(map[string]any)
		return ev["type"] == "control_response" && resp["request_id"] == id
	})
	resp, _ := ev["response"].(map[string]any)
	body, _ := resp["response"].(map[string]any)
	return body
}

// turn 发一条消息，替用户批准交过来的每个确认，到这一轮结束；返回交过来的工具名和这一轮 system init 行。
func (r *allowAllRun) turn(uuid string) (asked []string, init map[string]any) {
	r.t.Helper()
	r.send(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": "改 a.go"}})
	r.until("一轮结束", func(ev map[string]any) bool {
		switch {
		case ev["type"] == "system" && ev["subtype"] == "init":
			init = ev
		case ev["type"] == "control_request":
			req, _ := ev["request"].(map[string]any)
			if req["subtype"] == "can_use_tool" {
				asked = append(asked, req["tool_name"].(string))
				r.send(map[string]any{"type": "control_response", "response": map[string]any{
					"subtype": "success", "request_id": ev["request_id"], "response": map[string]any{"behavior": "allow"}}})
			}
		}
		return ev["type"] == "result"
	})
	return asked, init
}

// finish 结束会话，等桥退出（读完剩下的输出，桥不会卡在写上）。
func (r *allowAllRun) finish() {
	r.t.Helper()
	r.control("end-1", map[string]any{"subtype": "end_session"})
	for r.sc.Scan() {
	}
	select {
	case code := <-r.done:
		if code != 0 {
			r.t.Fatalf("桥退出码 %d", code)
		}
	case <-time.After(10 * time.Second):
		r.t.Fatal("桥没有退出")
	}
}

func wantAllowAll(t *testing.T, where string, gotOn, gotLocked any, on, locked bool) {
	t.Helper()
	if gotOn != on || gotLocked != locked {
		t.Fatalf("%s：全部放行 = (%v, 锁定 %v)，应为 (%v, 锁定 %v)", where, gotOn, gotLocked, on, locked)
	}
}

// configModes 是桥设给 ACP 的各个 mode 值，按先后。
func configModes(t *testing.T, configLog string) []string {
	t.Helper()
	raw, err := os.ReadFile(configLog)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for line := range strings.Lines(string(raw)) {
		var req struct {
			Params struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			} `json:"params"`
		}
		if json.Unmarshal([]byte(line), &req) == nil && req.Params.ConfigID == "mode" {
			out = append(out, req.Params.Value)
		}
	}
	return out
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
		status := r.until("开关后的 status 行", func(ev map[string]any) bool { return ev["subtype"] == "status" })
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
	if got := configModes(t, filepath.Join(home, "config.log")); !slices.Equal(got, wantModes) {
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
	status := r.until("关掉后的 status 行", func(ev map[string]any) bool { return ev["subtype"] == "status" })
	wantAllowAll(t, "关掉后的 status", status["allowAll"], status["allowAllLocked"], false, false)
	r.controlReply("aa-1")
	asked, turnInit := r.turn("u-2")
	r.finish()
	if !slices.Equal(asked, []string{"edit_file", "AskUserQuestion"}) {
		t.Fatalf("关掉后交给 Zeta 的确认 = %v，应两个都有", asked)
	}
	wantAllowAll(t, "关掉后这一轮 init", turnInit["allowAll"], turnInit["allowAllLocked"], false, false)
	if raw, _ := os.ReadFile(filepath.Join(home, "sessions.log")); !strings.Contains(string(raw), `"method":"session/resume"`) {
		t.Fatalf("没有接着原会话：%s", raw)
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
	if got := configModes(t, filepath.Join(home, "config.log")); !slices.Equal(got, []string{"plan"}) {
		t.Fatalf("设给 ACP 的模式 = %v，应为 [plan]", got)
	}
}
