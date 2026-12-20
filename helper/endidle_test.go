package main

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestEndIdleHostedLeavesBusyOnes(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fake := fakeAgyIn(t, e, []fakeagy.Turn{
		{Steps: []fakeagy.Step{{Text: "答完了"}}},
		{Steps: []fakeagy.Step{{WaitMark: "release", WaitMs: 60000}, {Text: "放开了"}}},
	})
	c := startServe(t, e, testIdle)
	view := &convView{}
	for i, conv := range []string{"a", "b"} {
		c.send(`{"id":` + strconv.Itoa(i+1) + `,"method":"conv.open","conv":"` + conv + `","harness":"agy","cwd":` + quote(e.Home) + `}`)
		view.until(t, c, func(m obj) bool { return m["type"] == "zeta_reply" && m["ok"] == true })
	}
	c.send(`{"id":3,"method":"conv.send","conv":"a","text":"第一轮"}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" && m["conv"] == "a" })
	c.send(`{"id":4,"method":"conv.send","conv":"b","text":"第二轮"}`)
	view.until(t, c, func(m obj) bool { return m["type"] == "conv.turn" && m["conv"] == "b" && m["phase"] == "started" })
	t.Cleanup(func() { _ = os.WriteFile(fake+"/marks/release", nil, 0o644) })

	busy, idle := "", ""
	for deadline := time.Now().Add(15 * time.Second); busy == "" || idle == ""; time.Sleep(50 * time.Millisecond) {
		hosted := e.HostedProcesses()
		if time.Now().After(deadline) {
			t.Fatalf("15 秒内没等到一个闲着、一个在回答的托管进程：%+v", hosted)
		}
		for _, h := range hosted {
			if h.Active() {
				busy = h.Key
			} else if h.Lines > 0 {
				idle = h.Key
			}
		}
	}

	e.EndIdleHosted()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hosted := e.HostedProcesses()
		if len(hosted) == 1 && hosted[0].Key == busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("闲着的 %s 没结束，或在回答的 %s 被结束了：%+v", idle, busy, hosted)
		}
	}
}
