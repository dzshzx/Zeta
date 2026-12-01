package conv

import (
	"encoding/json"
	"reflect"
	"testing"
)

// hookResponse 是 Claude Code 2.1.333 输出里的一行 hook_response（字段照真实输出，stdout 是 hook 输出的原文）。
func hookResponse(name, stdout string) string {
	b, _ := json.Marshal(map[string]any{"type": "system", "subtype": "hook_response", "hook_id": "h", "hook_name": name,
		"hook_event": "SessionStart", "output": stdout, "stdout": stdout, "stderr": "", "exit_code": 0, "outcome": "success",
		"session_id": "s1"})
	return string(b)
}

// hookContextOutput 是给了附加上下文的 hook 的输出。
func hookContextOutput(text string) string {
	b, _ := json.Marshal(map[string]any{"systemMessage": "给用户看的一句",
		"hookSpecificOutput": map[string]any{"hookEventName": "SessionStart", "additionalContext": text}})
	return string(b)
}

// shown 是客户端 1 的列表：用户消息和回答照 texts，hook 附加上下文的提示写成 hook:原文。
func (h *harness) shown() []string {
	out := h.texts(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, it := range h.client(1).items {
		if m := it.(map[string]any); m["code"] == "noticeHookContext" {
			args, _ := m["args"].(map[string]any)
			out[i] = "hook:" + args["text"].(string)
			if args["event"] != "SessionStart" || m["text"] != nil && m["text"] != "" {
				h.t.Errorf("提示的事件名或文字不对：%v", m)
			}
		}
	}
	return out
}

func (h *harness) expectShown(want ...string) {
	h.t.Helper()
	if got := h.shown(); !reflect.DeepEqual(got, want) {
		h.t.Fatalf("条目 %v，应为 %v", got, want)
	}
}

// 进程在跑时 SessionStart hook 的附加上下文同读历史时一样显示：排在这一轮的用户消息后面，几个 hook 的合成一条、按到的先后；
// 纯文本输出、只有 systemMessage 的、没输出的、别的 hook 事件都不显示。
func TestHookContextShownAfterUserMessage(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	other, _ := json.Marshal(map[string]any{"type": "system", "subtype": "hook_response", "hook_event": "UserPromptSubmit",
		"stdout": hookContextOutput("别的事件")})
	h.feed(c, l,
		`{"type":"system","subtype":"hook_started","hook_id":"h","hook_name":"SessionStart:startup","hook_event":"SessionStart"}`,
		hookResponse("SessionStart:startup", ""),
		hookResponse("SessionStart:startup", "纯文本\n"),
		hookResponse("SessionStart:startup", `{"systemMessage":"只有这一句"}`),
		hookResponse("SessionStart:startup", hookContextOutput("后跑完的先到")),
		hookResponse("SessionStart:startup", hookContextOutput("先跑完的后到")),
		string(other))
	h.expectShown("user:一")
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:一", "hook:后跑完的先到\n先跑完的后到")
	h.feed(c, l, answerLines("m1", "回答")...)
	h.feed(c, l, resultOK)
	// 同一个进程的下一轮：没有新的 hook 输出，不再显示
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:一", "hook:后跑完的先到\n先跑完的后到", "answer:回答", "user:二")
}

// 只起进程、还没发消息时（conv.prepare）先攒着，列表不变；等第一条消息那一轮开始才显示。
func TestHookContextWaitsForFirstMessage(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, hookResponse("SessionStart:startup", hookContextOutput("仓库信息")))
	h.expectShown()
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:一", "hook:仓库信息")
}

// 接着会话再起进程时 hook 多半给同样的内容：会话里已经有过的一段不再显示，新的一段照常显示。
// 没等到下一轮进程就结束的那次不算有过。
func TestHookContextNotRepeatedOnResume(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, hookResponse("SessionStart:startup", hookContextOutput("甲")),
		hookResponse("SessionStart:startup", hookContextOutput("固定")), initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:甲\n固定")
	l.events.Exit(Exit{Code: 0})
	h.settle(c)

	// 起了进程、hook 给了新的一段，但没等到下一轮就结束：这一段没写进会话记录
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	l = h.link(1)
	h.feed(c, l, hookResponse("SessionStart:resume", hookContextOutput("乙")))
	l.events.Exit(Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l = h.link(2)
	h.feed(c, l, hookResponse("SessionStart:resume", hookContextOutput("乙")),
		hookResponse("SessionStart:resume", hookContextOutput("固定")), initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:甲\n固定", "user:二", "hook:乙")
	l.events.Exit(Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	l = h.link(3)
	h.feed(c, l, hookResponse("SessionStart:resume", hookContextOutput("甲")),
		hookResponse("SessionStart:resume", hookContextOutput("固定")), initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:甲\n固定", "user:二", "hook:乙", "user:三")
}

// 打开已有的会话：记录里有过的各段由读历史的一方报来（hook_seen，含没载入的更早部分里的），接着起进程时同样不再显示。
func TestHookContextSeenInHistory(t *testing.T) {
	h := newHarness(t)
	seen, _ := json.Marshal([]string{HookContextKey("更早一页里的"), HookContextKey("仓库信息")})
	h.history = []byte(`{"type":"zeta_history","skipped":12,"anchor":"u0","hook_seen":` + string(seen) + `}
{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"旧问题"}]}}
{"type":"system","subtype":"hook_context","hook_event":"SessionStart","text":"仓库信息"}
`)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "新问题"})
	l := h.link(0)
	h.feed(c, l, hookResponse("SessionStart:resume", hookContextOutput("更早一页里的")),
		hookResponse("SessionStart:resume", hookContextOutput("仓库信息")),
		hookResponse("SessionStart:resume", hookContextOutput("这次新给的")), initLine("s1"))
	h.expectShown("user:旧问题", "hook:仓库信息", "user:新问题", "hook:这次新给的")
}

// 历史还没载完就发了消息（定时任务）：一轮开头到了也先不显示，载完才知道哪些是记录里有过的，只显示新的一段。
func TestHookContextWaitsForHistory(t *testing.T) {
	h := newHarness(t)
	seen, _ := json.Marshal([]string{HookContextKey("仓库信息")})
	h.history = []byte(`{"type":"zeta_history","skipped":0,"hook_seen":` + string(seen) + `}
{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"旧问题"}]}}
{"type":"system","subtype":"hook_context","hook_event":"SessionStart","text":"仓库信息"}
`)
	h.historyHold = make(chan struct{})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "新问题"})
	l := h.link(0)
	h.feed(c, l, hookResponse("SessionStart:resume", hookContextOutput("仓库信息")),
		hookResponse("SessionStart:resume", hookContextOutput("这次新给的")), initLine("s1"))
	h.expectShown("user:新问题")
	close(h.historyHold)
	waitLoaded(t, h, c)
	h.expectShown("user:旧问题", "hook:仓库信息", "user:新问题", "hook:这次新给的")
}

// 同一次里几个 hook 给了同样的一段：Claude Code 各写一遍（helper/tests/contract/hookcontext），这里也各显示一遍；
// 之后再给才不显示。
func TestHookContextSameTextInOneRun(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, hookResponse("SessionStart:startup", hookContextOutput("重复")),
		hookResponse("SessionStart:startup", hookContextOutput("重复")), initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:重复\n重复")
	l.events.Exit(Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, h.link(1), hookResponse("SessionStart:resume", hookContextOutput("重复")), initLine("s1"))
	h.expectShown("user:一", "hook:重复\n重复", "user:二")
}

// /clear 换了新会话：原会话里还没轮到显示的不带过去，新会话的记录是空的，/clear 之后 hook 再给的同样内容照常显示。
func TestHookContextAfterClear(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, hookResponse("SessionStart:startup", hookContextOutput("仓库信息")), initLine("s1"), resultOK)
	l.events.Exit(Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/clear"})
	l = h.link(1)
	h.feed(c, l, hookResponse("SessionStart:resume", hookContextOutput("原会话里没轮到的")),
		`{"type":"conversation_reset","new_conversation_id":"s2"}`,
		hookResponse("SessionStart:clear", hookContextOutput("仓库信息")), initLine("s2"), resultOK)
	h.expectShown("user:一", "hook:仓库信息", "user:/clear", "notice:上下文已清空，下面是新的会话", "hook:仓库信息")
}

// 压缩之后 hook 再给同样的一段，Claude Code 会重新写，这里也重新显示：同读历史时一样排在压缩后的下一条用户消息后面
// （各行的先后照 Claude Code 2.1.333 的输出：压缩时的 hook_response 排在那一轮的 init 和压缩标记之前）。
func TestHookContextShownAgainAfterCompact(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, hookResponse("SessionStart:startup", hookContextOutput("仓库信息")), initLine("s1"), resultOK)
	hooks := func() (n int, last string) {
		shown := h.shown()
		for _, s := range shown {
			if s == "hook:仓库信息" {
				n++
			}
		}
		return n, shown[len(shown)-1]
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/compact"})
	h.feed(c, l, `{"type":"system","subtype":"status","status":"compacting"}`,
		hookResponse("SessionStart:compact", hookContextOutput("仓库信息")),
		`{"type":"system","subtype":"status","status":null}`, initLine("s1"),
		`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"manual","pre_tokens":100,"post_tokens":10}}`,
		resultOK)
	if n, _ := hooks(); n != 1 {
		t.Fatalf("压缩那一轮里就显示了：%v", h.shown())
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, l, initLine("s1"))
	if n, last := hooks(); n != 2 || last != "hook:仓库信息" {
		t.Fatalf("压缩后的下一轮没有重新显示在用户消息后面：%v", h.shown())
	}
}

// 分支出的会话带着原会话的记录：原会话里有过的一段，分支起进程时不再显示。
func TestHookContextSeenInFork(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	a, l := h.conv(1, "a"), h.link(0)
	h.feed(a, l, hookResponse("SessionStart:startup", hookContextOutput("仓库信息")), initLine("s1"))
	h.feed(a, l, answerLines("m1", "回答")...)
	h.feed(a, l, resultOK)
	items := h.client(1).items
	b := h.forkFrom(items[len(items)-1].(map[string]any)["id"])
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "二"})
	lb := h.link(1)
	h.feed(b, lb, hookResponse("SessionStart:fork", hookContextOutput("仓库信息")),
		hookResponse("SessionStart:fork", hookContextOutput("分支后新给的")), initLine("s2"))
	var hooks []string
	_, _ = b.Call(func() (any, error) {
		for _, it := range b.r.Items {
			if it.Code == "noticeHookContext" {
				hooks = append(hooks, it.Args["text"].(string))
			}
		}
		return nil, nil
	})
	if !reflect.DeepEqual(hooks, []string{"仓库信息", "分支后新给的"}) {
		t.Fatalf("分支里的 hook 提示：%v", hooks)
	}
}
