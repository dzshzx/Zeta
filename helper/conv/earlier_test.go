package conv

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestEarlierPage(t *testing.T) {
	h := newHarness(t)
	h.history = []byte(`{"type":"zeta_history","skipped":12,"anchor":"u1"}
{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"近的问题"}]}}
{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"近的回答"}]}}
`)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)

	h.mu.Lock()
	h.history = []byte(`{"type":"zeta_history","skipped":0}
{"type":"user","uuid":"u0","message":{"content":[{"type":"text","text":"早的问题"}]}}
{"type":"assistant","message":{"id":"m0","content":[{"type":"text","text":"早的回答"}]}}
`)
	before := len(h.client(1).msgs)
	h.mu.Unlock()
	h.call(1, "conv.earlier", map[string]any{"conv": "a"})
	h.settle(c)

	if got := h.historyArgs[1]; !reflect.DeepEqual(got, []string{"/f.jsonl", "12", "u1"}) {
		t.Fatalf("要页的参数：%v", got)
	}
	want := []string{"user:早的问题", "answer:早的回答", "user:近的问题", "answer:近的回答"}
	if got := h.texts(1); !reflect.DeepEqual(got, want) || h.state(1, "earlier") != float64(0) || h.state(1, "earlier_loading") != false {
		t.Fatalf("条目 %v，earlier %v，earlier_loading %v", got, h.state(1, "earlier"), h.state(1, "earlier_loading"))
	}
	// 新的一页是一次接在最前面的替换，不是整份：客户端据此保住正看着的位置
	h.mu.Lock()
	var pages []map[string]any
	for _, m := range h.client(1).msgs[before:] {
		if m["type"] == "conv.items" {
			pages = append(pages, m)
		}
	}
	h.mu.Unlock()
	if len(pages) != 1 || pages[0]["full"] != nil || pages[0]["at"] != float64(0) || pages[0]["remove"] != float64(0) || len(pages[0]["items"].([]any)) != 2 {
		t.Fatalf("推的条目：%v", pages)
	}
	if _, err := h.m.Request(1, "conv.earlier", []byte(`{"conv":"a"}`)); err != errNoEarlier {
		t.Fatalf("没有更早的了还要：%v", err)
	}
}

func TestEarlierStaleAndRest(t *testing.T) {
	h := newHarness(t)
	h.history = []byte(`{"type":"zeta_history","skipped":5,"anchor":"u1"}
{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"近的问题"}]}}
`)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.mu.Lock()
	h.history = []byte(`{"type":"zeta_history","stale":true,"skipped":0}` + "\n")
	h.mu.Unlock()
	_, err := h.m.Request(1, "conv.earlier", []byte(`{"conv":"a","rest":true}`))
	if coded, ok := err.(interface{ Code() string }); !ok || coded.Code() != "history_changed" {
		t.Fatalf("记录在别处改过：%v", err)
	}
	h.settle(c)
	if got := h.historyArgs[1]; !reflect.DeepEqual(got, []string{"/f.jsonl", "5", "u1", "all"}) {
		t.Fatalf("要剩下全部的参数：%v", got)
	}
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:近的问题"}) || h.state(1, "earlier") != float64(5) {
		t.Fatalf("没对上还是改了列表：%v，earlier %v", got, h.state(1, "earlier"))
	}
}

func waitLoaded(t *testing.T, h *harness, c *Conversation) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for h.state(1, "loading_history") != false {
		if time.Now().After(deadline) {
			t.Fatal("历史没载完")
		}
		h.settle(c)
		time.Sleep(10 * time.Millisecond)
	}
}

// 剪的期间读出来的更早一页等剪完再接上：接在剪完以后的列表前面。
func TestEarlierWaitsForRewind(t *testing.T) {
	h := newHarness(t)
	h.history = []byte(`{"type":"zeta_history","skipped":4,"anchor":"u1"}
{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"一"}]}}
{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"回答一"}]}}
`)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "二"})
	l := h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m2", "回答二")...)
	h.feed(c, l, resultOK)
	h.mu.Lock()
	h.history = []byte(`{"type":"zeta_history","skipped":0}
{"type":"user","uuid":"u0","message":{"content":[{"type":"text","text":"早的问题"}]}}
`)
	h.mu.Unlock()
	second := h.item(1, "user", "二")
	h.call(1, "conv.drop", map[string]any{"conv": "a", "target": second["id"]})
	_, id := waitRequest(t, l, "rewind_conversation", 1)

	done := make(chan error, 1)
	go func() {
		_, err := h.m.Request(1, "conv.earlier", []byte(`{"conv":"a"}`))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("剪完之前就接上了：%v", err)
	case <-time.After(100 * time.Millisecond):
	}
	h.respond(c, l, id, `{"rewound":true}`, "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	h.settle(c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:早的问题", "user:一", "answer:回答一"}) {
		t.Fatalf("条目：%v", got)
	}
	if got := h.historyArgs[len(h.historyArgs)-1]; !reflect.DeepEqual(got, []string{"/f.jsonl", "4", "u1"}) {
		t.Fatalf("要页的参数：%v", got)
	}
}

// 打开空的新对话：整份的条目是空数组，没选的思考强度是 null（和模型一样）。
func TestEmptyConversationEncoding(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, m := range h.client(1).msgs {
		if m["type"] == "conv.items" {
			if items, ok := m["items"].([]any); !ok || len(items) != 0 {
				t.Fatalf("整份的条目：%#v", m["items"])
			}
		}
	}
	if v, ok := h.client(1).state["effort"]; !ok || v != nil {
		t.Fatalf("没选的思考强度：%#v", v)
	}
}

// 打开时读会话记录失败：列表里说明原因、不再显示载入中，对话照样能用；接回的托管进程也照样接上。
func TestHistoryReadFails(t *testing.T) {
	h := newHarness(t)
	h.m.deps.History = func(...string) ([]byte, error) { return nil, errors.New("权限不够") }
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"notice:读取历史记录失败：权限不够"}) {
		t.Fatalf("条目：%v", got)
	}
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "接着"})
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"notice:读取历史记录失败：权限不够", "user:接着"}) || len(h.starts) != 1 {
		t.Fatalf("条目 %v，起过的进程 %v", got, h.starts)
	}

	h.m.Adopt([]Hosted{{Key: "k2", Session: "s2", File: "/s2.jsonl", Cwd: "/w", Lines: 3, Busy: true}})
	h.call(2, "conv.open", map[string]any{"conv": "b", "session": "s2", "cwd": "/w"})
	waitFor(t, "历史读不出来也接上托管进程", func() bool {
		return h.state(2, "loading_history") == false && h.state(2, "process") == true
	})
	h.settle(h.conv(2, "b"))
	h.mu.Lock()
	attaches := h.attaches
	h.mu.Unlock()
	if !reflect.DeepEqual(attaches, []string{"k2@4"}) || h.state(2, "busy") != true {
		t.Fatalf("接上的 %v，busy %v", attaches, h.state(2, "busy"))
	}
	if got := h.texts(2); !reflect.DeepEqual(got, []string{"notice:读取历史记录失败：权限不够"}) {
		t.Fatalf("接回的对话的条目：%v", got)
	}
}

// 更早的一页读失败：应答里带原因，列表和 earlier 都不变，不再显示载入中；之后再要能照常接上。
func TestEarlierReadFails(t *testing.T) {
	h := newHarness(t)
	h.history = []byte(`{"type":"zeta_history","skipped":12,"anchor":"u1"}
{"type":"user","uuid":"u1","message":{"content":[{"type":"text","text":"近的问题"}]}}
`)
	var fail atomic.Bool
	read := h.m.deps.History
	h.m.deps.History = func(args ...string) ([]byte, error) {
		if fail.Load() {
			return nil, errors.New("读到一半断了")
		}
		return read(args...)
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)

	fail.Store(true)
	_, err := h.m.Request(1, "conv.earlier", []byte(`{"conv":"a"}`))
	if err == nil || err.Error() != "读取更早记录失败：读到一半断了" {
		t.Fatalf("读失败的应答：%v", err)
	}
	h.settle(c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:近的问题"}) || h.state(1, "earlier") != float64(12) || h.state(1, "earlier_loading") != false {
		t.Fatalf("条目 %v，earlier %v，earlier_loading %v", got, h.state(1, "earlier"), h.state(1, "earlier_loading"))
	}

	fail.Store(false)
	h.mu.Lock()
	h.history = []byte(`{"type":"zeta_history","skipped":0}
{"type":"user","uuid":"u0","message":{"content":[{"type":"text","text":"早的问题"}]}}
`)
	h.mu.Unlock()
	h.call(1, "conv.earlier", map[string]any{"conv": "a"})
	h.settle(c)
	if got := h.texts(1); !reflect.DeepEqual(got, []string{"user:早的问题", "user:近的问题"}) || h.state(1, "earlier") != float64(0) {
		t.Fatalf("再要一次：条目 %v，earlier %v", got, h.state(1, "earlier"))
	}
}
