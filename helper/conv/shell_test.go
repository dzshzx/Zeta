package conv

import (
	"encoding/json"
	"reflect"
	"testing"
)

func replayLine(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "isReplay": true, "message": map[string]any{"role": "user", "content": text}})
	return string(b)
}

// noteEvents 是 Claude Code（2.1.330 实测）对一条 shouldQuery 为假的用户消息依次出的：lifecycle queued、started，
// 带它 uuid 的 init 和 result（num_turns 0），lifecycle completed。
func noteEvents(session, id string) []string {
	ids := []string{id}
	initLine, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init", "session_id": session, "model": "claude-fake",
		"permissionMode": "default", "user_message_uuids": ids})
	result, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "num_turns": 0, "user_message_uuids": ids})
	return []string{lifecycle(id, "queued"), lifecycle(id, "started"), string(initLine), string(result), lifecycle(id, "completed")}
}

func resultFor(ids ...string) string {
	b, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "user_message_uuids": ids})
	return string(b)
}

// startShell 在新对话里发 ! 命令，返回 bash_command 的 uuid。
func startShell(h *harness, command string) (*Conversation, *fakeLink, string) {
	return startShellFor(h, "", command)
}

func startShellFor(h *harness, harnessName, command string) (*Conversation, *fakeLink, string) {
	h.t.Helper()
	openArgs := map[string]any{"conv": "a", "cwd": "/w"}
	if harnessName != "" {
		openArgs["harness"] = harnessName
	}
	h.call(1, "conv.open", openArgs)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "!" + command})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	cmds := l.lines("bash_command")
	if len(cmds) != 1 || cmds[0]["command"] != command {
		h.t.Fatalf("bash_command：%v", cmds)
	}
	return c, l, cmds[0]["uuid"].(string)
}

// ! 命令：Claude Code 回放出输出时，照终端版把命令和输出交回去：命令那行 shouldQuery 为假，只并进上下文，
// 它的 lifecycle、init 和 result 不算一轮，不改忙闲、不推一轮的起止，init 报的会话号照记；
// 输出那行是普通的用户消息，模型照它回一轮，这一轮照常开始、结束。
func TestShellCommandJoinsContext(t *testing.T) {
	h := newHarness(t)
	c, l, id := startShell(h, "echo hi")
	input, output := `<bash-input>echo hi</bash-input>`, `<bash-stdout>hi</bash-stdout><bash-stderr></bash-stderr><bash-exit-code>0</bash-exit-code>`
	// Claude Code 收下就报 started、completed，输出之后才回放；新进程在这之前没有 init
	h.feed(c, l, lifecycle(id, "started"), lifecycle(id, "completed"), replayLine(input))
	if n := len(l.lines("user")); n != 0 {
		t.Fatalf("没等到输出就交回了 %d 条", n)
	}
	h.feed(c, l, replayLine(output))
	note, ask := requireShellFollowupUsers(t, l, input, output)
	assertShellNoteIgnored(t, h, c, l, "s1", note["uuid"].(string))
	askID := ask["uuid"].(string)
	h.feed(c, l, lifecycle(askID, "queued"), lifecycle(askID, "started"), initLine("s1"))
	assertShellAskCompletes(t, h, c, l, askID, "s1", true)
}

// 命令还在跑时用户发了一条：交回上下文的消息和它并成一轮，那个 result 照常结束这一轮，记号也收掉。
func TestShellContextMergedIntoTurn(t *testing.T) {
	h := newHarness(t)
	c, l, id := startShell(h, "sleep 5")
	h.feed(c, l, lifecycle(id, "started"), lifecycle(id, "completed"), replayLine(`<bash-input>sleep 5</bash-input>`))
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "问一句"})
	h.settle(c)
	ask := l.lines("user")[0]["uuid"].(string)
	h.feed(c, l, initLine("s1"), replayLine(`<bash-stdout></bash-stdout><bash-stderr></bash-stderr>`))
	users := l.lines("user")
	if len(users) != 3 {
		t.Fatalf("发出去的：%v", users)
	}
	h.feed(c, l, answerLines("m1", "好的")...)
	h.feed(c, l, resultFor(ask, users[1]["uuid"].(string), users[2]["uuid"].(string)))
	if h.state(1, "busy") != false {
		t.Fatal("并成一轮的 result 没结束这一轮")
	}
	if turns := h.client(1).turns; turns[len(turns)-1]["outcome"] != "done" {
		t.Fatalf("一轮的起止：%v", turns)
	}
	if v, _ := c.Call(func() (any, error) { return len(c.contextNotes), nil }); v != 0 {
		t.Fatalf("并成一轮后记号没收掉：%v", v)
	}
}

// 上一条 ! 命令还没出输出时，再发 ! 由 Zeta 拦下放回输入框，不交给 Claude Code（它会答 Not run，两条的输出就配错了）。
func TestSecondShellWhileRunning(t *testing.T) {
	h := newHarness(t)
	c, l, id := startShell(h, "sleep 5")
	h.feed(c, l, lifecycle(id, "started"), lifecycle(id, "completed"), replayLine(`<bash-input>sleep 5</bash-input>`))
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "!ls"})
	h.settle(c)
	if n := len(l.lines("bash_command")); n != 1 {
		t.Fatalf("第二条也交出去了：%d 条 bash_command", n)
	}
	if recalled, _ := h.state(1, "recalled").(map[string]any); recalled["text"] != "!ls" {
		t.Fatalf("没放回输入框：%v", recalled)
	}
	h.feed(c, l, replayLine(`<bash-stdout></bash-stdout><bash-stderr></bash-stderr>`))
	h.call(1, "conv.take_recalled", map[string]any{"conv": "a"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "!ls"})
	h.settle(c)
	if n := len(l.lines("bash_command")); n != 2 {
		t.Fatalf("上一条出了输出以后还发不出去：%d 条 bash_command", n)
	}
}

// Antigravity 和 Codex 经桥接执行 ! 命令时（先回放输入输出、再报 completed），同样由 shellIntoContext
// 交回命令旁注与输出用户消息，自动激活模型回一轮，与 Claude Code 行为一致。
func TestShellCommandAutoContinuesAcrossBridges(t *testing.T) {
	for _, harnessName := range []string{"agy", "codex"} {
		t.Run(harnessName, func(t *testing.T) {
			assertBridgeShellAutoContinues(t, harnessName)
		})
	}
}

func assertBridgeShellAutoContinues(t *testing.T, harnessName string) {
	t.Helper()
	h := newHarness(t)
	c, l, id := startShellFor(h, harnessName, "echo hi")
	input, output := `<bash-input>echo hi</bash-input>`, "<bash-stdout>hi\n</bash-stdout><bash-stderr></bash-stderr>"
	// bridgekit 顺序：started -> replay input -> replay output -> completed
	h.feed(c, l, lifecycle(id, "started"), replayLine(input), replayLine(output), lifecycle(id, "completed"))
	note, ask := requireShellFollowupUsers(t, l, input, output)
	assertShellNoteIgnored(t, h, c, l, "", note["uuid"].(string))
	askID := ask["uuid"].(string)
	h.feed(c, l, lifecycle(askID, "started"), initLine("s-"+harnessName))
	assertShellAskCompletes(t, h, c, l, askID, "s-"+harnessName, false)
}

func requireShellFollowupUsers(t *testing.T, l *fakeLink, input, output string) (note, ask map[string]any) {
	t.Helper()
	users := l.lines("user")
	if len(users) != 2 {
		t.Fatalf("交回去的：%v", users)
	}
	note, ask = users[0], users[1]
	if note["shouldQuery"] != false || note["message"].(map[string]any)["content"] != input {
		t.Fatalf("命令那行：%v", note)
	}
	if _, set := ask["shouldQuery"]; set || ask["message"].(map[string]any)["content"] != output {
		t.Fatalf("输出那行：%v", ask)
	}
	return note, ask
}

func assertShellNoteIgnored(t *testing.T, h *harness, c *Conversation, l *fakeLink, session, noteID string) {
	t.Helper()
	turns, items := len(h.client(1).turns), h.texts(1)
	h.feed(c, l, noteEvents(session, noteID)...)
	if h.state(1, "busy") != false || len(h.client(1).turns) != turns || !reflect.DeepEqual(h.texts(1), items) {
		t.Fatalf("命令旁注不应触发一轮：busy=%v turns=%v", h.state(1, "busy"), h.client(1).turns[turns:])
	}
	if session != "" && h.state(1, "session") != session {
		t.Fatalf("命令旁注未记会话号：session=%v want=%q", h.state(1, "session"), session)
	}
}

func assertShellAskCompletes(t *testing.T, h *harness, c *Conversation, l *fakeLink, askID, session string, emitCompleted bool) {
	t.Helper()
	if h.state(1, "busy") != true || h.state(1, "session") != session {
		t.Fatalf("输出交回后未开始回答：busy=%v session=%v", h.state(1, "busy"), h.state(1, "session"))
	}
	h.feed(c, l, answerLines("m1", "看到了")...)
	endLines := []string{resultFor(askID)}
	if emitCompleted {
		endLines = append(endLines, lifecycle(askID, "completed"))
	}
	h.feed(c, l, endLines...)
	if h.state(1, "busy") != false {
		t.Fatal("回答完了还在忙")
	}
	if ts := h.client(1).turns; ts[len(ts)-1]["outcome"] != "done" {
		t.Fatalf("一轮的起止：%v", ts)
	}
	if got := h.texts(1); got[len(got)-1] != "answer:看到了" {
		t.Fatalf("条目：%v", got)
	}
	if v, _ := c.Call(func() (any, error) { return len(c.contextNotes), nil }); v != 0 {
		t.Fatalf("记号没收掉：%v", v)
	}
}

// 桥接跑 ! 命令期间用户又发了普通消息且该轮已经开始时，! 命令随后报 completed 不应把进行中的忙态清掉。
func TestShellCompletedDoesNotClearActiveTurnBusy(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "!sleep 5"})
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	cmdID := l.lines("bash_command")[0]["uuid"].(string)
	h.feed(c, l, lifecycle(cmdID, "started"))

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "顺便问一句"})
	h.settle(c)
	msgID := l.lines("user")[0]["uuid"].(string)
	h.feed(c, l, lifecycle(msgID, "started"), initLine("s1"))

	// ! 命令此时结束，不能误清正在进行的模型轮忙态
	h.feed(c, l, replayLine(`<bash-input>sleep 5</bash-input>`), replayLine(`<bash-stdout></bash-stdout><bash-stderr></bash-stderr>`), lifecycle(cmdID, "completed"))
	if h.state(1, "busy") != true {
		t.Fatal("! 命令结束把正在进行的回答忙态误清了")
	}
}

// 运行 ! 命令期间点击停止：命令结束后只把输入和输出按 shouldQuery=false 记入上下文、不自动续答，且复位 interruptRequested。
func TestShellInterruptedDoesNotAutoContinue(t *testing.T) {
	h := newHarness(t)
	c, l, cmdID := startShellFor(h, "agy", "sleep 5")
	h.feed(c, l, lifecycle(cmdID, "started"))
	h.call(1, "conv.interrupt", map[string]any{"conv": "a"})
	h.settle(c)

	h.feed(c, l,
		replayLine(`<bash-input>sleep 5</bash-input>`),
		replayLine(`<bash-stdout></bash-stdout><bash-stderr></bash-stderr>`),
		lifecycle(cmdID, "completed"),
	)
	users := l.lines("user")
	if len(users) != 2 || users[0]["shouldQuery"] != false || users[1]["shouldQuery"] != false {
		t.Fatalf("中断后两行都应带 shouldQuery=false：%v", users)
	}
	if h.state(1, "busy") != false {
		t.Fatal("中断的 ! 命令结束后还在忙")
	}
	// 确认 interruptRequested 已复位：随后正常问答结束应为 done 而非 stopped
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.settle(c)
	askID := l.lines("user")[2]["uuid"].(string)
	h.feed(c, l, lifecycle(askID, "started"), initLine("s-agy"))
	h.feed(c, l, answerLines("m1", "好的")...)
	h.feed(c, l, resultFor(askID))
	if ts := h.client(1).turns; ts[len(ts)-1]["outcome"] != "done" {
		t.Fatalf("后续正常轮次被残留 interruptRequested 误标：%v", ts)
	}
}

// ! 命令与排队消息先后取消（且无模型回答轮）后，对话应恢复空闲。
func TestShellAndQueuedCancelledClearsBusy(t *testing.T) {
	h := newHarness(t)
	c, l, cmdID := startShellFor(h, "codex", "sleep 5")
	h.feed(c, l, lifecycle(cmdID, "started"))
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "排队消息"})
	h.settle(c)
	queuedID := l.lines("user")[0]["uuid"].(string)
	h.feed(c, l, lifecycle(cmdID, "cancelled"), lifecycle(queuedID, "cancelled"))
	if h.state(1, "busy") != false {
		t.Fatal("! 命令与排队消息都取消后仍卡在忙态")
	}
}

// abandon 失败回滚后也清掉 turnActive，避免后续 ! 命令结束时卡在忙态。
func TestAbandonResetsTurnActiveBeforeShell(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": "agy"})
	c := h.conv(1, "a")
	_, _ = c.Call(func() (any, error) {
		c.startTurn()
		c.abandon(&outgoing{uuid: "u-fail", text: "hi"}, "boom")
		return nil, nil
	})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "!true"})
	l := h.link(0)
	h.settle(c)
	cmdID := l.lines("bash_command")[0]["uuid"].(string)
	h.feed(c, l, lifecycle(cmdID, "started"), lifecycle(cmdID, "cancelled"))
	if h.state(1, "busy") != false {
		t.Fatal("abandon 后残留 turnActive 导致 ! 命令结束卡忙")
	}
}
