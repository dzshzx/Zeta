package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// hostedArgs 是对话 view 背后托管的那个 Claude Code（这里是假 Claude）进程的命令行参数：按 conv.state 的 host_key
// 找托管目录，读它记的进程号，再读 /proc 里的命令行。
func hostedArgs(t *testing.T, e *env, view *convView) []string {
	t.Helper()
	key, _ := view.state["host_key"].(string)
	if key == "" {
		t.Fatalf("状态里没有 host_key：%v", view.state)
	}
	meta, err := host.ReadMeta(filepath.Join(e.Hosts, key))
	if err != nil || meta.PID <= 0 {
		t.Fatalf("托管目录 %s 里没有有效进程号: %+v err=%v", key, meta, err)
	}
	argv, ok := fsutil.ProcArgv(meta.PID)
	if !ok {
		t.Fatalf("读不到托管进程 %d 的命令行", meta.PID)
	}
	args := make([]string, len(argv))
	for i, a := range argv {
		args[i] = string(a)
	}
	return args
}

func wantModel(t *testing.T, args []string, model string) {
	t.Helper()
	if i := slices.Index(args, "--model"); i < 0 || i+1 >= len(args) || args[i+1] != model {
		t.Fatalf("起进程的参数里没有 --model %s：%v", model, args)
	}
}

func TestModelChoiceNotAwaitedStillPrecedesTheSend(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeClaudeIn(t, e, `{"steps":[{"text":"好"}]}`)
	c := startServe(t, e, testIdle)
	view := &convView{}
	c.send(`{"id":1,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("1") })
	c.send(`{"id":2,"method":"conv.model","conv":"a","value":"sonnet"}`)
	c.send(`{"id":3,"method":"conv.send","conv":"a","text":"你好"}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	wantModel(t, hostedArgs(t, e, view), "sonnet")
}

func TestModelChoiceSurvivesHandover(t *testing.T) {
	e, p := coreEnv(t, "zeta-dev")
	fakeClaudeIn(t, e, `{"steps":[{"text":"好"}]}`)

	useBuild(t, "5")
	a := startServe(t, e, testIdle)
	before := &convView{}
	a.send(`{"id":1,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `}`)
	before.until(t, a, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("1") })
	a.send(`{"id":2,"method":"conv.model","conv":"a","value":"sonnet"}`)
	before.until(t, a, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("2") })
	key, _ := before.state["key"].(string)
	old := corePid(p)

	useBuild(t, "9")
	b := startServe(t, e, testIdle)
	view := &convView{}
	if r := b.call("conv.open", `"conv":"a","key":`+quote(key)+`,"cwd":`+quote(e.Home)); r["code"] != "conversation_gone" {
		t.Fatalf("按旧 key 重开：%v", r)
	}
	a.exited()
	if pid := corePid(p); pid == old || pid == 0 {
		t.Fatalf("核心没换：旧 %d，现在 %d", old, pid)
	}
	b.send(`{"id":2,"method":"conv.open","conv":"a","cwd":` + quote(e.Home) + `,"choices":{"model":"sonnet"}}`)
	view.until(t, b, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("2") })
	if view.state["model"] != "sonnet" {
		t.Fatalf("新开的对话的模型：%v", view.state["model"])
	}
	b.send(`{"id":3,"method":"conv.send","conv":"a","text":"你好"}`)
	view.until(t, b, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	wantModel(t, hostedArgs(t, e, view), "sonnet")
}
