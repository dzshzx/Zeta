package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestEndChatStopsHostedProcessNotAttached(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeAgyIn(t, e, []fakeagy.Turn{{Steps: []fakeagy.Step{{Text: "答完了"}}}})

	useBuild(t, "5")
	a := startServe(t, e, testIdle)
	view := &convView{}
	a.send(`{"id":1,"method":"conv.open","conv":"a","harness":"agy","cwd":` + quote(e.Home) + `}`)
	view.until(t, a, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("1") })
	a.send(`{"id":2,"method":"conv.send","conv":"a","text":"第一轮"}`)
	view.until(t, a, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	session, _ := view.state["session"].(string)
	if session == "" {
		t.Fatalf("没拿到会话号：%v", view.state)
	}

	_ = a.in.Close()
	a.exited()
	useBuild(t, "9")
	b := startServe(t, e, testIdle)
	reopened := &convView{}
	b.send(`{"id":1,"method":"conv.open","conv":"x","harness":"agy","session":` + quote(session) + `,"cwd":` + quote(e.Home) + `}`)
	reopened.until(t, b, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("1") })
	if reopened.state["process"] != false || !hostedFor(e, session) {
		t.Fatalf("前提不对：核心里的对话应当没接着进程（process %v），托管进程应当还在（%v）", reopened.state["process"], hostedFor(e, session))
	}

	b.send(`{"id":2,"method":"conv.end","conv":"x"}`)
	reopened.until(t, b, func(m obj) bool { return m["type"] == "zeta_reply" && m["id"] == json.Number("2") })
	for deadline := time.Now().Add(15 * time.Second); hostedFor(e, session); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("结束对话后，本包托管、跑着这个会话的进程 15 秒内还没结束")
		}
	}
}

func hostedFor(e *env, session string) bool {
	return slices.ContainsFunc(e.HostedProcesses(), func(h conv.Hosted) bool { return h.Session == session })
}
