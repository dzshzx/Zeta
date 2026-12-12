package conv

import (
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// reloadRecord 是测试用的会话记录：真文件（核心看它变没变），读历史读出的内容另由 h.history 给。
func reloadRecord(t *testing.T, h *harness) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.m.deps.Store.SessionFile = func(session string) string {
		if session == "s1" {
			return file
		}
		return ""
	}
	return file
}

// growRecord 扮终端里又答了一轮：记录变长，读历史读出两轮。
func growRecord(t *testing.T, h *harness, file string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"type\":\"user\"}\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.history = HistoryResult{
		Skipped: 5,
		Anchor:  "u0",
		Events: []HistoryEvent{
			histUser("u1", "一"),
			histAnswer("m1", "答一"),
			histUser("u2", "二"),
			histAnswer("m2", "答二"),
		},
	}
	h.mu.Unlock()
}

// 在 Zeta 里答完一轮，终端 --resume 接走，终端里又答一轮，再在 Zeta 里接管：解开时重读历史，终端那一轮显示出来，
// 更早历史的位置跟着换。之后发消息照常 --resume 接着。
func TestHandoffShowsTurnsFromTerminal(t *testing.T) {
	h := newHarness(t)
	file := reloadRecord(t, h)
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "答一")...)
	h.feed(c, l, resultOK)
	l.emit(host.Exit{Reason: host.ReasonReleased})
	waitFor(t, "终端接走后锁上", func() bool { return h.state(1, "blocked") == true })

	growRecord(t, h, file)
	h.call(1, "conv.handoff", map[string]any{"conv": "a"})
	h.settle(c)
	want := []string{"user:一", "answer:答一", "user:二", "answer:答二"}
	if got := h.texts(1); !reflect.DeepEqual(got, want) || h.state(1, "blocked") != false {
		t.Fatalf("接管后的条目：%v，blocked %v", got, h.state(1, "blocked"))
	}
	if h.state(1, "earlier") != float64(5) {
		t.Fatalf("更早历史：%v", h.state(1, "earlier"))
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "三"})
	if len(h.starts) != 2 {
		t.Fatalf("接管后发消息该起新进程：%d", len(h.starts))
	}
}

// 锁着期间记录没变：解开时不重读，列表原样（连「转到终端」那句）。
func TestHandoffKeepsItemsWhenRecordUnchanged(t *testing.T) {
	h := newHarness(t)
	reloadRecord(t, h)
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "答一")...)
	h.feed(c, l, resultOK)
	l.emit(host.Exit{Reason: host.ReasonReleased})
	waitFor(t, "终端接走后锁上", func() bool { return h.state(1, "blocked") == true })
	h.settle(c) // 锁上和「已转到终端」的提示分两次推送，先把攒着的推完再记下原样
	before := h.texts(1)

	h.call(1, "conv.handoff", map[string]any{"conv": "a"})
	h.settle(c)
	h.mu.Lock()
	reads := len(h.historyReqs)
	h.mu.Unlock()
	if got := h.texts(1); reads != 0 || !reflect.DeepEqual(got, before) || len(got) != 3 {
		t.Fatalf("没变却重读了（读了 %d 次）：%v → %v", reads, before, got)
	}
}

// 打开时被终端占着，那边答完一轮自己退出：核心自动解开时同样重读，终端那一轮显示出来。
func TestOccupantExitShowsTurnsFromTerminal(t *testing.T) {
	old := occupantPoll
	occupantPoll = 10 * time.Millisecond
	t.Cleanup(func() { occupantPoll = old })
	h := newHarness(t)
	file := reloadRecord(t, h)
	h.history = HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "一"),
			histAnswer("m1", "答一"),
		},
	}
	var held atomic.Bool
	held.Store(true)
	busy := "busy"
	h.m.deps.Coord.Occupant = func(string) sessionproto.Occupancy {
		if held.Load() {
			return sessionproto.Occupancy{Status: &busy}
		}
		return sessionproto.Occupancy{HandsOver: true}
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	waitFor(t, "锁着、载完历史", func() bool {
		return h.state(1, "blocked") == true && h.state(1, "loading_history") == false && len(h.texts(1)) == 2
	})

	growRecord(t, h, file)
	held.Store(false)
	waitFor(t, "那边退出后解开", func() bool { return h.state(1, "blocked") == false })
	h.settle(c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:一", "answer:答一", "user:二", "answer:答二"}) {
		t.Fatalf("自动解开后的条目：%v", got)
	}
}

// 答完一轮后进程闲着收掉了，终端 --resume 接走（Zeta 不知道），在 Zeta 里发「hi」：起进程才发现被占着（held_elsewhere），
// 锁上、「hi」放回输入框。发「hi」时推过 conv.turn started，这一轮没开成也要推 finished：中枢照 started、finished 记着在不在
// 回答（chat.Conversation.Busy），只看到 started 时一直当它在忙，接管解开后聊天页一直出「已等待 N 秒」。
func TestHeldElsewhereOnSendFinishesTurn(t *testing.T) {
	h := newHarness(t)
	file := reloadRecord(t, h)
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "一"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "答一")...)
	h.feed(c, l, resultOK)
	l.emit(host.Exit{})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "hi"})
	h.link(1).emit(host.Exit{Reason: host.ReasonHeldElsewhere})
	waitFor(t, "发现被占着后锁上", func() bool { return h.state(1, "blocked") == true })
	h.settle(c)
	if h.state(1, "busy") != false || h.lastTurnPhase(1) != "finished" {
		t.Fatalf("锁上后：busy %v，最后一条 conv.turn %q", h.state(1, "busy"), h.lastTurnPhase(1))
	}

	growRecord(t, h, file)
	h.call(1, "conv.handoff", map[string]any{"conv": "a"})
	h.settle(c)
	if h.state(1, "blocked") != false || h.state(1, "busy") != false || h.lastTurnPhase(1) != "finished" {
		t.Fatalf("接管后：blocked %v，busy %v，最后一条 conv.turn %q", h.state(1, "blocked"), h.state(1, "busy"), h.lastTurnPhase(1))
	}
}

// lastTurnPhase 是客户端收到的最后一条 conv.turn 的 phase，没收到过时为空。
func (h *harness) lastTurnPhase(client int) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	turns := h.client(client).turns
	if len(turns) == 0 {
		return ""
	}
	phase, _ := turns[len(turns)-1]["phase"].(string)
	return phase
}

func TestHeldElsewhereReturnsEachMessageOnce(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	for _, text := range []string{"一", "二"} {
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": text})
	}
	c, l := h.conv(1, "a"), h.link(0)
	h.settle(c)
	l.emit(host.Exit{Reason: host.ReasonHeldElsewhere})
	waitFor(t, "等待会话被占用", func() bool { return h.state(1, "blocked") == true })
	if got, _ := h.state(1, "recalled").(map[string]any); got["text"] != "一\n二" {
		t.Fatal(got)
	}
}
