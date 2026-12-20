package conv

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
)

func collectHook(t *testing.T, c *Conversation, event, name, stdout string) {
	t.Helper()
	if _, err := c.Call(func() (any, error) {
		if c.proc != nil {
			c.proc.collectHookContext(event, name, stdout)
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func hookContextOutput(text string) string {
	b, _ := json.Marshal(map[string]any{"systemMessage": "给用户看的一句",
		"hookSpecificOutput": map[string]any{"hookEventName": "SessionStart", "additionalContext": text}})
	return string(b)
}

func (h *harness) shown() []string {
	out := h.texts(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, it := range h.client(1).items {
		m := it.(map[string]any)
		if m["kind"] != "work" {
			continue
		}
		for _, raw := range m["steps"].([]any) {
			step := raw.(map[string]any)
			if step["result_code"] != "noticeHookContext" {
				continue
			}
			args := step["result_args"].(map[string]any)
			out[i] = "hook:" + args["text"].(string)
			if args["event"] != "SessionStart" || m["text"] != nil {
				h.t.Errorf("附加上下文必须留在步骤里：%v", m)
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

func TestHookContextShownAfterUserMessage(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:startup", "")
	collectHook(t, c, "SessionStart", "SessionStart:startup", "纯文本\n")
	collectHook(t, c, "SessionStart", "SessionStart:startup", `{"systemMessage":"只有这一句"}`)
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("后跑完的先到"))
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("先跑完的后到"))
	collectHook(t, c, "UserPromptSubmit", "UserPromptSubmit", hookContextOutput("别的事件"))
	h.expectShown("user:一")
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:一", "hook:后跑完的先到\n先跑完的后到")
	h.feed(c, l, answerLines("m1", "回答")...)
	h.feed(c, l, resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:一", "hook:后跑完的先到\n先跑完的后到", "answer:回答", "user:二")
}

func TestHookContextWaitsForFirstMessage(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	c, l := h.conv(1, "a"), h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("仓库信息"))
	h.expectShown()
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:一", "hook:仓库信息")
}

func TestHookContextNotRepeatedOnResume(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("甲"))
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("固定"))
	h.feed(c, l, initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:甲\n固定")
	l.emit(host.Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.prepare", map[string]any{"conv": "a"})
	l = h.link(1)
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("乙"))
	l.emit(host.Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l = h.link(2)
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("乙"))
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("固定"))
	h.feed(c, l, initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:甲\n固定", "user:二", "hook:乙")
	l.emit(host.Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	l = h.link(3)
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("甲"))
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("固定"))
	h.feed(c, l, initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:甲\n固定", "user:二", "hook:乙", "user:三")
}

func TestHookContextSeenInHistory(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		Skipped:  12,
		Anchor:   "u0",
		HookSeen: []string{HookContextKey("更早一页里的"), HookContextKey("仓库信息")},
		Events: []HistoryEvent{
			histUser("u1", "旧问题"),
			histHook("SessionStart", "仓库信息"),
		},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "新问题"})
	l := h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("更早一页里的"))
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("仓库信息"))
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("这次新给的"))
	h.feed(c, l, initLine("s1"))
	h.expectShown("user:旧问题", "hook:仓库信息", "user:新问题", "hook:这次新给的")
}

func TestHookContextWaitsForHistory(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		HookSeen: []string{HookContextKey("仓库信息")},
		Events: []HistoryEvent{
			histUser("u1", "旧问题"),
			histHook("SessionStart", "仓库信息"),
		},
	}
	h.historyHold = make(chan struct{})
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	wait := h.sendWhileLoading("新问题")
	close(h.historyHold)
	if _, err := wait(); err != nil {
		t.Fatal(err)
	}
	waitLoaded(t, h, c)
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("仓库信息"))
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("这次新给的"))
	h.feed(c, h.link(0), initLine("s1"))
	h.expectShown("user:旧问题", "hook:仓库信息", "user:新问题", "hook:这次新给的")
}

// 同一批次和恢复会话时重复注入的内容都只保留一份。
func TestHookContextSameTextInOneRun(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("重复"))
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("重复"))
	h.feed(c, l, initLine("s1"), resultOK)
	h.expectShown("user:一", "hook:重复")
	l.emit(host.Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("重复"))
	h.feed(c, h.link(1), initLine("s1"))
	h.expectShown("user:一", "hook:重复", "user:二")
}

func TestHookContextAfterClear(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("仓库信息"))
	h.feed(c, l, initLine("s1"), resultOK)
	l.emit(host.Exit{Code: 0})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/clear"})
	l = h.link(1)
	collectHook(t, c, "SessionStart", "SessionStart:resume", hookContextOutput("原会话里没轮到的"))
	h.feed(c, l, busOut("agy", bridgeproto.ConversationResetBody{NewSessionID: "s2"}))
	collectHook(t, c, "SessionStart", "SessionStart:clear", hookContextOutput("仓库信息"))
	h.feed(c, l, initLine("s2"), resultOK)
	h.expectShown("user:一", "hook:仓库信息", "user:/clear", "notice:上下文已清空，下面是新的对话", "hook:仓库信息")
}

// 压缩之后 hook 再给同样的一段，Claude Code 会重新写，这里也重新显示：同读历史时一样排在压缩后的下一条用户消息后面
// （各行的先后照 Claude Code 2.1.333 的输出：压缩时的 hook_response 排在那一轮的 init 和压缩标记之前）。
func TestHookContextShownAgainAfterCompact(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	collectHook(t, c, "SessionStart", "SessionStart:startup", hookContextOutput("仓库信息"))
	h.feed(c, l, initLine("s1"), resultOK)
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
	h.feed(c, l, busOut("agy", bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusCompacting}))
	collectHook(t, c, "SessionStart", "SessionStart:compact", hookContextOutput("仓库信息"))
	h.feed(c, l,
		busOut("agy", bridgeproto.StatusUpdateBody{Status: bridgeproto.StatusIdle}),
		initLine("s1"),
		busOut("agy", bridgeproto.CompactBoundaryBody{Trigger: "manual", PreTokens: 100, PostTokens: 10}),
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

func TestHookContextSeenInFork(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	a, l := h.conv(1, "a"), h.link(0)
	collectHook(t, a, "SessionStart", "SessionStart:startup", hookContextOutput("仓库信息"))
	h.feed(a, l, initLine("s1"))
	h.feed(a, l, answerLines("m1", "回答")...)
	h.feed(a, l, resultOK)
	items := h.client(1).items
	b := h.forkFrom(items[len(items)-1].(map[string]any)["id"])
	h.call(1, "conv.send", map[string]any{"conv": "b", "text": "二"})
	lb := h.link(1)
	collectHook(t, b, "SessionStart", "SessionStart:fork", hookContextOutput("仓库信息"))
	collectHook(t, b, "SessionStart", "SessionStart:fork", hookContextOutput("分支后新给的"))
	h.feed(b, lb, initLine("s2"))
	var hooks []string
	_, _ = b.Call(func() (any, error) {
		for _, it := range b.r.Items {
			for _, step := range it.Steps {
				if step.ResultCode == "noticeHookContext" {
					hooks = append(hooks, step.ResultArgs["text"].(string))
				}
			}
		}
		return nil, nil
	})
	if !reflect.DeepEqual(hooks, []string{"仓库信息", "分支后新给的"}) {
		t.Fatalf("分支里的 hook 提示：%v", hooks)
	}
}
