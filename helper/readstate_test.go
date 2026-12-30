package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestReadStateEndToEndThroughCore(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	fakeAgyIn(t, e, []fakeagy.Turn{
		{Steps: []fakeagy.Step{{Text: "第一轮回复"}}},
		{Steps: []fakeagy.Step{{Text: "第二轮回复"}}},
		{Steps: []fakeagy.Step{{Text: "第三轮回复"}}},
	})

	c1 := startServe(t, e, testIdle)
	c2 := startServe(t, e, testIdle)
	v1 := &convView{}
	v2 := &convView{}

	// c2 同时订阅 readstate.watch 与 sessions.watch：mark_read 时只推送 readstate.update，不得触发 zeta_sessions 全量重扫。
	c2.ok("readstate.watch", "")
	initUpdate := c2.next("readstate.update")
	if initUpdate["full"] != true {
		t.Fatalf("c2 首推应为 full=true：%v", initUpdate)
	}
	c2.ok("sessions.watch", "")
	c2.next("zeta_sessions")

	// c1 打开对话并完成第一轮回复。
	c1.ok("conv.open", `"conv":"a","harness":"agy","cwd":`+quote(e.Home))
	c1.send(`{"id":10,"method":"conv.send","conv":"a","text":"你好"}`)
	finished1 := v1.until(t, c1, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	session, _ := v1.state["session"].(string)
	if session == "" {
		t.Fatalf("第一轮完成后缺少 session：%v", v1.state)
	}
	turnEnd1, err := finished1["turn_end"].(json.Number).Int64()
	if err != nil || turnEnd1 <= 0 {
		t.Fatalf("conv.turn finished 应携带正整数 turn_end：%v", finished1)
	}
	if stateEnd, _ := v1.state["turn_end"].(json.Number).Int64(); stateEnd != turnEnd1 {
		v1.until(t, c1, func(obj) bool {
			n, _ := v1.state["turn_end"].(json.Number).Int64()
			return n == turnEnd1
		})
	}

	// c2 收到第一轮未读增量推送，且 read_state.json 已原子落盘。
	delta1 := c2.next("readstate.update")
	entry1 := readStateEntryFromPush(t, delta1, session)
	if entry1.TurnEnd != turnEnd1 || entry1.SeenAt != 0 || !entry1.IsUnread() || entry1.TurnPreview != "第一轮回复" {
		t.Fatalf("第一轮 readstate.update 不符：%+v", entry1)
	}
	diskData, err := os.ReadFile(e.ReadState)
	if err != nil {
		t.Fatalf("read_state.json 未落盘：%v", err)
	}
	if len(diskData) == 0 {
		t.Fatal("read_state.json 为空")
	}

	// c1 执行 readstate.mark_read -> c2 立刻收到已读增量，且不伴随任何 zeta_sessions 推送。
	res := c1.ok("readstate.mark_read", `"session":`+quote(session)+`,"up_to":`+jsonIntString(turnEnd1))
	resBytes, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var marked sessionproto.ReadStateEntry
	if err := json.Unmarshal(resBytes, &marked); err != nil {
		t.Fatal(err)
	}
	if marked.SeenAt != turnEnd1 || marked.IsUnread() || marked.TurnPreview != "" {
		t.Fatalf("mark_read 返回值不符：%+v", marked)
	}
	deltaRead := v2.until(t, c2, func(m obj) bool {
		if m["type"] == "zeta_sessions" {
			t.Fatalf("readstate.mark_read 不得触发 SessionWatch 推送：%v", m)
		}
		return m["type"] == "readstate.update"
	})
	entryRead := readStateEntryFromPush(t, deltaRead, session)
	if entryRead.SeenAt != turnEnd1 || entryRead.IsUnread() || entryRead.TurnPreview != "" {
		t.Fatalf("c2 收到的已读增量不符：%+v", entryRead)
	}

	// 另开一个会话句柄打开同一 session 时，conv.state 应直接回填权威 turn_end。
	c2.ok("conv.open", `"conv":"b","harness":"agy","session":`+quote(session)+`,"cwd":`+quote(e.Home))
	for _, m := range c2.stashed("conv.items") {
		v2.apply(m)
	}
	for _, m := range c2.stashed("conv.state") {
		v2.apply(m)
	}
	if n, _ := v2.state["turn_end"].(json.Number).Int64(); n != turnEnd1 {
		v2.until(t, c2, func(obj) bool {
			n, _ := v2.state["turn_end"].(json.Number).Int64()
			return n == turnEnd1
		})
	}

	// 准备 transcript 供 sessions.archive / sessions.delete 正常执行。
	writeLines(t, agyPath(e, session),
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-28T07:00:00Z","content":"<USER_REQUEST>\n你好\n</USER_REQUEST>"}`,
	)

	// 第二轮回复完成 -> sessions.archive(true) 自动标记已读并推送增量。
	c1.send(`{"id":20,"method":"conv.send","conv":"a","text":"第二轮"}`)
	finished2 := v1.until(t, c1, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	turnEnd2, _ := finished2["turn_end"].(json.Number).Int64()
	if turnEnd2 <= turnEnd1 {
		t.Fatalf("第二轮 turn_end (%d) 应严格大于第一轮 (%d)", turnEnd2, turnEnd1)
	}
	v2.until(t, c2, func(m obj) bool {
		return m["type"] == "readstate.update" && readStateEntryFromPush(t, m, session).TurnEnd == turnEnd2
	})
	c1.ok("sessions.archive", `"session":`+quote(session)+`,"archived":true`)
	archDelta := v2.until(t, c2, func(m obj) bool {
		if m["type"] != "readstate.update" {
			return false
		}
		e := readStateEntryFromPush(t, m, session)
		return e.SeenAt == turnEnd2
	})
	if e := readStateEntryFromPush(t, archDelta, session); e.IsUnread() || e.TurnPreview != "" {
		t.Fatalf("归档后应清除未读与预览：%+v", e)
	}

	// 第三轮回复完成 -> 结束进程后 sessions.delete 清除 readstate 并推送 remove 增量。
	c1.send(`{"id":30,"method":"conv.send","conv":"a","text":"第三轮"}`)
	finished3 := v1.until(t, c1, func(m obj) bool { return m["type"] == "conv.turn" && m["phase"] == "finished" })
	turnEnd3, _ := finished3["turn_end"].(json.Number).Int64()
	if turnEnd3 <= turnEnd2 {
		t.Fatalf("第三轮 turn_end (%d) 应严格大于第二轮 (%d)", turnEnd3, turnEnd2)
	}
	v2.until(t, c2, func(m obj) bool {
		return m["type"] == "readstate.update" && readStateEntryFromPush(t, m, session).TurnEnd == turnEnd3
	})
	c1.ok("conv.end", `"conv":"a"`)
	for _, m := range c1.stashed("conv.state") {
		v1.apply(m)
	}
	if v1.state["process"] != false {
		v1.until(t, c1, func(obj) bool { return v1.state["process"] == false })
	}

	c1.ok("sessions.delete", `"session":`+quote(session))
	v2.until(t, c2, func(m obj) bool {
		if m["type"] != "readstate.update" {
			return false
		}
		raw, _ := json.Marshal(m["remove"])
		var rem []string
		_ = json.Unmarshal(raw, &rem)
		return len(rem) == 1 && rem[0] == session
	})

	// 确保后台清理完成，避免竞态残留托管目录。
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(e.ReadState)
		if err == nil && !strings.Contains(string(raw), session) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	raw, _ := os.ReadFile(e.ReadState)
	t.Fatalf("sessions.delete 后 read_state.json 仍残留会话 %s：%s", session, string(raw))
}

func readStateEntryFromPush(t *testing.T, m obj, session string) sessionproto.ReadStateEntry {
	t.Helper()
	raw, err := json.Marshal(m["entries"])
	if err != nil {
		t.Fatal(err)
	}
	var entries map[string]sessionproto.ReadStateEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	return entries[session]
}

func jsonIntString(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
