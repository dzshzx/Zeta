package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// 每条消息按发的人的权限模式跑，走一遍真链路（serve、核心、host-run、假 Claude）：同一个对话里依次是后台运行
// （定时任务带的完全放行）、用户（没选过，用 Claude Code 设置里的默认）、后台运行、用户（在输入栏选了自动接受编辑）。
// 假 Claude 每轮开头 init 报的权限模式依次就是这四样，控制请求没有出错，settings.json 的默认没被改。
func TestEachMessageRunsInItsSendersModeThroughCore(t *testing.T) {
	e0, _ := coreEnv(t)
	e := newEnvAt(e0.Home, "zeta-dev")
	t.Setenv("ZETA_NAME", e.Name)
	fakeClaudeIn(t, e, `{"steps":[{"text":"后台跑第一次"}]}
{"steps":[{"text":"你自己发的"}]}
{"steps":[{"text":"后台跑第二次"}]}
{"steps":[{"text":"又是你自己发的"}]}`)
	// Claude Code 的默认：和这里用到的另外两样都不同，分得出是不是照它跑的
	settings := filepath.Join(e.Claude, "settings.json")
	const defaults = `{"permissions":{"defaultMode":"plan"}}`
	writeFile(t, settings, defaults)

	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("1") })
	turn := func(id, request string) {
		t.Helper()
		c.send(request)
		finished := view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
		if finished["outcome"] != "done" {
			t.Fatalf("第 %s 条的结局：%v", id, finished)
		}
	}
	turn("1", `{"id":2,"method":"conv.send","conv":"a","text":"fake-mode-run","mode":"bypassPermissions"}`)
	session := view.state["session"]
	turn("2", `{"id":3,"method":"conv.send","conv":"a","text":"fake-mode-mine"}`)
	turn("3", `{"id":4,"method":"conv.send","conv":"a","text":"fake-mode-run","mode":"bypassPermissions"}`)
	c.send(`{"id":5,"method":"conv.mode","conv":"a","value":"acceptEdits"}`)
	turn("4", `{"id":6,"method":"conv.send","conv":"a","text":"fake-mode-mine-2"}`)
	if view.state["session"] != session {
		t.Fatalf("四轮该是同一个会话：%v，后来 %v", session, view.state["session"])
	}

	key, _ := view.state["host_key"].(string)
	modes, errors := initModes(t, filepath.Join(e.Hosts, key, "out.jsonl"))
	if want := []string{"bypassPermissions", "plan", "bypassPermissions", "acceptEdits"}; !slices.Equal(modes, want) {
		t.Fatalf("每轮开头的权限模式 %v，该是 %v", modes, want)
	}
	if len(errors) != 0 {
		t.Fatalf("控制请求出错：%v", errors)
	}
	if got := fsutil.ReadText(settings); got != defaults {
		t.Fatalf("settings.json 被改成了 %s", got)
	}
}

// initModes 读托管进程的输出 path：每轮开头 init 报的权限模式，和出错的控制应答（假 Claude 不查订阅额度那条除外）。
func initModes(t *testing.T, path string) (modes, errors []string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var ev struct {
			Type           string `json:"type"`
			Subtype        string `json:"subtype"`
			PermissionMode string `json:"permissionMode"`
			Response       struct {
				Subtype string `json:"subtype"`
				Error   string `json:"error"`
			} `json:"response"`
		}
		if json.Unmarshal(lines.Bytes(), &ev) != nil {
			continue
		}
		switch {
		case ev.Type == "system" && ev.Subtype == "init":
			modes = append(modes, ev.PermissionMode)
		case ev.Type == "control_response" && ev.Response.Subtype == "error" && ev.Response.Error != "假 Claude 不查订阅额度":
			errors = append(errors, ev.Response.Error)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return modes, errors
}
