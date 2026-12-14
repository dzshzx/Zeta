package conv

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestSyncPartialProjectionMatchesFullCursor(t *testing.T) {
	opts := Options{ImageRefs: true, LeanSteps: true}
	raw := []*transcript.Item{
		{Kind: transcript.KindAnswer, ID: "before", Text: "前"},
		{Kind: transcript.KindUser, ID: "change", Images: []transcript.Image{{Key: "k", Data: "YWJj"}}},
		{Kind: transcript.KindAnswer, ID: "after", Text: "后"},
	}
	c := Conversation{r: &transcript.Reducer{Items: raw}}
	partial := itemsMsgFor(opts, &itemsMsg{At: 1, Remove: 1, Items: raw[1:2]})
	full := &itemsMsg{Full: true, Items: itemsFor(opts, raw)}
	// 给出站副本加标记，防止用原始条目重新计算仍恰巧得到同一摘要。
	partial.Items[0].Text = "发出的内容"
	full.Items[1] = partial.Items[0]
	c.attachSyncCursor(opts, partial)
	c.itemHashes = nil
	c.attachSyncCursor(opts, full)
	if partial.Epoch != full.Epoch || partial.Digest != full.Digest || partial.PrevDigest != full.PrevDigest {
		t.Fatal("局部替换与全量快照的游标不一致")
	}
}

func TestPrefixDigestsMatchFullHash(t *testing.T) {
	hashes := [][16]byte{{1}, {2}, {3}, {4}, {5}}
	var buf []byte
	var want, prev string
	for i := 0; i <= len(hashes); i++ {
		if i > 0 {
			buf = append(buf, hashes[i-1][:]...)
			sum := sha256.Sum256(buf)
			prev, want = want, hex.EncodeToString(sum[:16])
		}
		if got, before := prefixDigests(hashes[:i]); got != want || before != prev {
			t.Fatalf("%d 条记录的摘要 = (%q, %q)，期望 (%q, %q)", i, got, before, want, prev)
		}
	}
}

func syncMsgsOfType(cl *fakeClient, msgType string) []map[string]any {
	var out []map[string]any
	for _, m := range cl.msgs {
		if m["type"] == msgType {
			out = append(out, m)
		}
	}
	return out
}

func syncCursorFromClient(t *testing.T, cl *fakeClient) sessionproto.SyncHint {
	t.Helper()
	itemMsgs := syncMsgsOfType(cl, "conv.items")
	var epoch, digest, prevDigest string
	for i := len(itemMsgs) - 1; i >= 0; i-- {
		if e, _ := itemMsgs[i]["epoch"].(string); e != "" {
			epoch = e
			digest, _ = itemMsgs[i]["digest"].(string)
			prevDigest, _ = itemMsgs[i]["prev_digest"].(string)
			break
		}
	}
	if epoch == "" {
		stateMsgs := syncMsgsOfType(cl, "conv.state")
		for i := len(stateMsgs) - 1; i >= 0; i-- {
			if e, _ := stateMsgs[i]["items_epoch"].(string); e != "" {
				epoch = e
				digest, _ = stateMsgs[i]["items_digest"].(string)
				prevDigest, _ = stateMsgs[i]["items_prev_digest"].(string)
				break
			}
		}
	}
	earlier := 0
	if v, ok := cl.state["earlier"].(float64); ok {
		earlier = int(v)
	}
	return sessionproto.SyncHint{
		Epoch:      epoch,
		Count:      len(cl.items),
		Digest:     digest,
		PrevDigest: prevDigest,
		Earlier:    earlier,
	}
}

func seedFakeClientItems(cl *fakeClient, items []any) {
	b, _ := json.Marshal(items)
	var cp []any
	_ = json.Unmarshal(b, &cp)
	cl.items = cp
}

func msgJSONBytes(msg any) int {
	b, _ := json.Marshal(msg)
	return len(b)
}

func TestSyncUnchangedZeroConvItems(t *testing.T) {
	hist := HistoryResult{
		Skipped: 5,
		Anchor:  "u0",
		Events: []HistoryEvent{
			histUser("u1", "第一问："+strings.Repeat("x", 120)),
			histAnswer("m1", "第一答："+strings.Repeat("y", 240)),
			histUser("u2", "第二问"),
			histAnswer("m2", "第二答："+strings.Repeat("z", 180)),
		},
	}

	h1 := newHarness(t)
	h1.history = hist
	h1.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c1 := h1.conv(1, "a")
	waitLoaded(t, h1, c1)

	itemMsgs1 := syncMsgsOfType(h1.client(1), "conv.items")
	if len(itemMsgs1) == 0 {
		t.Fatal("首次打开未推送 conv.items")
	}
	lastItemsMsg := itemMsgs1[len(itemMsgs1)-1]
	fullBytes := msgJSONBytes(lastItemsMsg)
	hint := syncCursorFromClient(t, h1.client(1))
	if hint.Epoch == "" || hint.Digest == "" || hint.PrevDigest == "" || hint.Count != 4 || hint.Earlier != 5 {
		t.Fatalf("同步游标不完整：%+v", hint)
	}

	// 同核心在内存关闭后重开（模拟同一对话重开或跨客户端）
	h1.call(1, "conv.close", map[string]any{"conv": "a"})
	beforeMsgs := len(h1.client(1).msgs)
	h1.call(1, "conv.open", map[string]any{
		"conv": "a2", "session": "s1", "file": "/f.jsonl", "cwd": "/w",
		"sync": hint,
	})
	c1Reopen := h1.conv(1, "a2")
	h1.settle(c1Reopen)

	after := h1.client(1).msgs[beforeMsgs:]
	var convItemsCount int
	var unchangedState map[string]any
	for _, m := range after {
		switch m["type"] {
		case "conv.items":
			convItemsCount++
		case "conv.state":
			if m["items_sync"] == "unchanged" {
				unchangedState = m
			}
		}
	}
	if convItemsCount != 0 {
		t.Fatalf("未变化重开不应下发 conv.items，实际 %d 条", convItemsCount)
	}
	if unchangedState == nil {
		t.Fatal("未变化重开未在 conv.state 上带 items_sync=unchanged")
	}
	if unchangedState["items_epoch"] != hint.Epoch || unchangedState["items_digest"] != hint.Digest || unchangedState["items_prev_digest"] != hint.PrevDigest {
		t.Fatalf("unchanged 元数据不一致：%v vs %+v", unchangedState, hint)
	}

	// 模拟 30s 闲置回收 / 核心重启后从磁盘重读同一历史：epoch 必须确定性一致，依然 0 条 conv.items
	h2 := newHarness(t)
	h2.history = hist
	seedFakeClientItems(h2.client(1), h1.client(1).items)
	h2.call(1, "conv.open", map[string]any{
		"conv": "b", "session": "s1", "file": "/f.jsonl", "cwd": "/w",
		"sync": hint,
	})
	c2 := h2.conv(1, "b")
	waitLoaded(t, h2, c2)
	if items2 := syncMsgsOfType(h2.client(1), "conv.items"); len(items2) != 0 {
		t.Fatalf("重建管理器后相同历史仍应跳过 conv.items，实际收到 %d 条", len(items2))
	}
	t.Logf("unchanged skip bytes saved: full_conv_items=%dB vs conv.items_sent=0B (state_delta=%dB)",
		fullBytes, msgJSONBytes(unchangedState))
}

func TestSyncTailAppend(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一问"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, append(answerLines("m1", "第一答"), resultOK)...)
	hint := syncCursorFromClient(t, h.client(1))
	if hint.Count != 2 || hint.Epoch == "" || hint.Digest == "" {
		t.Fatalf("初始游标异常：%+v", hint)
	}

	// 客户端 1 切走，客户端 2 持有并发生第二轮追加
	h.call(2, "conv.open", map[string]any{"conv": "bg", "session": "s1", "cwd": "/w"})
	h.call(1, "conv.close", map[string]any{"conv": "a"})
	h.call(2, "conv.send", map[string]any{"conv": "bg", "text": "第二问：" + strings.Repeat("d", 100)})
	h.feed(c, l, append(answerLines("m2", "第二答："+strings.Repeat("e", 100)), resultOK)...)

	// 另开第 3 个不带 sync hint 的客户端作为全量基线对比字节数
	h.call(3, "conv.open", map[string]any{"conv": "full-ref", "session": "s1", "cwd": "/w"})
	fullItemMsgs := syncMsgsOfType(h.client(3), "conv.items")
	fullRefBytes := msgJSONBytes(fullItemMsgs[len(fullItemMsgs)-1])

	before := len(h.client(1).msgs)
	h.call(1, "conv.open", map[string]any{
		"conv": "a2", "session": "s1", "cwd": "/w",
		"sync": hint,
	})
	h.settle(c)

	var deltaItems []map[string]any
	for _, m := range h.client(1).msgs[before:] {
		if m["type"] == "conv.items" {
			deltaItems = append(deltaItems, m)
		}
	}
	if len(deltaItems) != 1 {
		t.Fatalf("尾部追加期望只发 1 条 conv.items，实际 %d", len(deltaItems))
	}
	d := deltaItems[0]
	if d["full"] == true {
		t.Fatalf("尾部追加不应回退 Full: true：%v", d)
	}
	if int(d["at"].(float64)) != 2 || int(d["remove"].(float64)) != 0 {
		t.Fatalf("期望 at=2 remove=0，实际 at=%v remove=%v", d["at"], d["remove"])
	}
	if items, _ := d["items"].([]any); len(items) != 2 {
		t.Fatalf("期望只下发追加的 2 条，实际 %d 条", len(items))
	}
	if d["epoch"] != hint.Epoch || d["digest"] == hint.Digest {
		t.Fatalf("增量返回应保持 epoch 且更新 digest：got=%v hint=%+v", d, hint)
	}
	newHint := syncCursorFromClient(t, h.client(1))
	if newHint.Count != 4 || newHint.Digest == hint.Digest || newHint.PrevDigest == "" {
		t.Fatalf("续传后游标应更新：%+v", newHint)
	}
	deltaBytes := msgJSONBytes(d)
	if deltaBytes >= fullRefBytes {
		t.Fatalf("尾部增量字节应明显小于整份快照：delta=%dB full=%dB", deltaBytes, fullRefBytes)
	}
	t.Logf("tail append bytes saved: full_conv_items=%dB vs delta_conv_items=%dB (saved=%dB, %.1f%%)",
		fullRefBytes, deltaBytes, fullRefBytes-deltaBytes, 100*float64(fullRefBytes-deltaBytes)/float64(fullRefBytes))
}

func TestSyncTailMutateAndAppend(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一问"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l,
		initLine("s1"),
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"半句"}}}`,
	)
	hint := syncCursorFromClient(t, h.client(1))
	if hint.Count != 2 || hint.PrevDigest == "" {
		t.Fatalf("流式半截游标异常：%+v", hint)
	}

	h.call(2, "conv.open", map[string]any{"conv": "bg", "session": "s1", "cwd": "/w"})
	h.call(1, "conv.close", map[string]any{"conv": "a"})

	// 客户端 1 离开期间：尾部条目标记更新完成 + 再追加一轮
	h.feed(c, l,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"完成"}}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"半句完成"}]}}`,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
		resultOK,
	)
	h.call(2, "conv.send", map[string]any{"conv": "bg", "text": "后续问题"})
	h.feed(c, l, append(answerLines("m2", "后续回答"), resultOK)...)

	before := len(h.client(1).msgs)
	h.call(1, "conv.open", map[string]any{
		"conv": "a2", "session": "s1", "cwd": "/w",
		"sync": hint,
	})
	h.settle(c)

	var deltaItems []map[string]any
	for _, m := range h.client(1).msgs[before:] {
		if m["type"] == "conv.items" {
			deltaItems = append(deltaItems, m)
		}
	}
	if len(deltaItems) != 1 {
		t.Fatalf("尾部修改+追加期望只发 1 条 conv.items，实际 %d", len(deltaItems))
	}
	d := deltaItems[0]
	if d["full"] == true {
		t.Fatalf("尾部修改+追加不应回退 Full: true：%v", d)
	}
	if int(d["at"].(float64)) != 1 || int(d["remove"].(float64)) != 1 {
		t.Fatalf("期望 at=1 remove=1，实际 at=%v remove=%v", d["at"], d["remove"])
	}
	if items, _ := d["items"].([]any); len(items) != 3 {
		t.Fatalf("期望替换 1 条并附带追加 2 条共 3 条，实际 %d 条", len(items))
	}
}

func TestSyncEpochInvalidationFallback(t *testing.T) {
	t.Run("drop_rewinds_epoch", func(t *testing.T) {
		h := newHarness(t)
		h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w"})
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一问"})
		c, l := h.conv(1, "a"), h.link(0)
		h.feed(c, l, initLine("s1"), `{"type":"user","uuid":"u1"}`)
		h.feed(c, l, append(answerLines("m1", "第一答"), resultOK)...)
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二问"})
		h.feed(c, l, `{"type":"user","uuid":"u2"}`)
		h.feed(c, l, append(answerLines("m2", "第二答"), resultOK)...)
		hint := syncCursorFromClient(t, h.client(1))

		targetID := h.client(1).items[2].(map[string]any)["id"].(string)
		h.call(2, "conv.open", map[string]any{"conv": "bg", "session": "s1", "cwd": "/w"})
		h.call(1, "conv.close", map[string]any{"conv": "a"})

		h.call(2, "conv.drop", map[string]any{"conv": "bg", "target": targetID})
		reqs := l.lines("control_request/rewind_conversation")
		if len(reqs) == 0 {
			t.Fatal("未发出 rewind_conversation 请求")
		}
		l.emit(host.Line{Data: mustJSON(t, map[string]any{
			"type": "control_response",
			"response": map[string]any{
				"subtype":    "success",
				"request_id": reqs[len(reqs)-1]["request_id"],
				"response":   map[string]any{"rewound": true},
			},
		})})
		h.settle(c)

		before := len(h.client(1).msgs)
		h.call(1, "conv.open", map[string]any{"conv": "a2", "session": "s1", "cwd": "/w", "sync": hint})
		h.settle(c)

		var gotFull bool
		for _, m := range h.client(1).msgs[before:] {
			if m["type"] == "conv.items" && m["full"] == true {
				gotFull = true
				if m["epoch"] == hint.Epoch {
					t.Fatalf("drop 后 epoch 必须变化：old=%s new=%v", hint.Epoch, m["epoch"])
				}
			}
		}
		if !gotFull {
			t.Fatal("drop 后带旧 hint 打开必须回退 Full: true")
		}
	})

	t.Run("apply_earlier_changes_epoch", func(t *testing.T) {
		h := newHarness(t)
		h.history = HistoryResult{
			Skipped: 2,
			Anchor:  "u1",
			Events:  []HistoryEvent{histUser("u1", "近一"), histAnswer("m1", "近答")},
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
		c := h.conv(1, "a")
		waitLoaded(t, h, c)
		hint := syncCursorFromClient(t, h.client(1))

		h.history = HistoryResult{
			Skipped: 0,
			Anchor:  "",
			Events:  []HistoryEvent{histUser("u0", "早一"), histAnswer("m0", "早答")},
		}
		h.call(2, "conv.open", map[string]any{"conv": "bg", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
		h.call(1, "conv.close", map[string]any{"conv": "a"})
		h.call(2, "conv.earlier", map[string]any{"conv": "bg"})
		waitLoaded(t, h, c)

		before := len(h.client(1).msgs)
		h.call(1, "conv.open", map[string]any{"conv": "a2", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "sync": hint})
		h.settle(c)
		var gotFull bool
		for _, m := range h.client(1).msgs[before:] {
			if m["type"] == "conv.items" && m["full"] == true {
				gotFull = true
			}
		}
		if !gotFull {
			t.Fatal("applyEarlier 后带旧 hint 打开必须回退 Full: true")
		}
	})

	t.Run("reload_history_and_external_disk_prune", func(t *testing.T) {
		h := newHarness(t)
		h.history = HistoryResult{
			Events: []HistoryEvent{
				histUser("u1", "第一问"), histAnswer("m1", "第一答"),
				histUser("u2", "第二问"), histAnswer("m2", "第二答"),
			},
		}
		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
		c := h.conv(1, "a")
		waitLoaded(t, h, c)
		hint := syncCursorFromClient(t, h.client(1))

		// 在对话内存调用 reloadHistory
		_, err := c.Call(func() (any, error) {
			c.reloadHistory(&freshRecord{
				file: "/f.jsonl",
				res: HistoryResult{
					Events: h.history.Events,
				},
			})
			c.flush()
			return nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		h.call(1, "conv.close", map[string]any{"conv": "a"})
		before := len(h.client(1).msgs)
		h.call(1, "conv.open", map[string]any{"conv": "a2", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "sync": hint})
		h.settle(c)
		var gotFull bool
		for _, m := range h.client(1).msgs[before:] {
			if m["type"] == "conv.items" && m["full"] == true {
				gotFull = true
			}
		}
		if !gotFull {
			t.Fatal("reloadHistory 后必须递增 epochGen 并回退 Full: true")
		}

		// 重建核心并修改磁盘上的第 2 项（长度不变但内容改写 / 外部裁剪）
		hDisk := newHarness(t)
		hDisk.history = HistoryResult{
			Events: []HistoryEvent{
				histUser("u1", "第一问"), histAnswer("m1", "第一答"),
				histUser("u2", "被外部改写的问题"), histAnswer("m2", "第二答"),
			},
		}
		hDisk.call(1, "conv.open", map[string]any{"conv": "b", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "sync": hint})
		waitLoaded(t, hDisk, hDisk.conv(1, "b"))
		msgs := syncMsgsOfType(hDisk.client(1), "conv.items")
		if len(msgs) != 1 || msgs[0]["full"] != true {
			t.Fatalf("磁盘被外部篡改时前缀摘要失配应回退 Full: true，实际 %v", msgs)
		}
	})
}

func TestSyncDeferredLoadingHistoryNoBlanking(t *testing.T) {
	baseHist := HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "历史一"),
			histAnswer("m1", "答一"),
		},
	}

	// 先跑一遍拿真实游标
	hSeed := newHarness(t)
	hSeed.history = baseHist
	hSeed.call(1, "conv.open", map[string]any{"conv": "s", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	waitLoaded(t, hSeed, hSeed.conv(1, "s"))
	hint := syncCursorFromClient(t, hSeed.client(1))

	t.Run("unchanged_history_never_emits_conv_items", func(t *testing.T) {
		h := newHarness(t)
		h.history = baseHist
		h.historyHold = make(chan struct{})
		seedFakeClientItems(h.client(1), hSeed.client(1).items)

		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "sync": hint})
		c := h.conv(1, "a")

		// 历史未载完时，只发了 loading_history=true 的 conv.state，绝不能下发空 conv.items
		if h.state(1, "loading_history") != true {
			close(h.historyHold)
			t.Fatalf("期望 loading_history=true，实际 %v", h.state(1, "loading_history"))
		}
		if len(syncMsgsOfType(h.client(1), "conv.items")) != 0 {
			close(h.historyHold)
			t.Fatalf("加载历史期间带 hint 不得发送空 conv.items，实际：%v", syncMsgsOfType(h.client(1), "conv.items"))
		}

		close(h.historyHold)
		waitFor(t, "历史载完", func() bool {
			v, _ := c.Call(func() (any, error) { return !c.loadingHistory, nil })
			return v == true
		})
		// 等待防抖推送完成
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if h.state(1, "loading_history") == false && h.state(1, "items_sync") == "unchanged" {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		h.settle(c)

		if len(syncMsgsOfType(h.client(1), "conv.items")) != 0 {
			t.Fatalf("历史未变化时全程应发送 0 条 conv.items，实际：%v", syncMsgsOfType(h.client(1), "conv.items"))
		}
		if h.state(1, "loading_history") != false || h.state(1, "items_sync") != "unchanged" || h.state(1, "items_epoch") != hint.Epoch {
			t.Fatalf("历史载完后未发送 unchanged 状态：state=%v", h.client(1).state)
		}
	})

	t.Run("appended_history_emits_tail_delta_after_load", func(t *testing.T) {
		h := newHarness(t)
		h.history = HistoryResult{
			Events: []HistoryEvent{
				histUser("u1", "历史一"),
				histAnswer("m1", "答一"),
				histUser("u2", "新增二"),
				histAnswer("m2", "新增答二"),
			},
		}
		h.historyHold = make(chan struct{})
		seedFakeClientItems(h.client(1), hSeed.client(1).items)

		h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w", "sync": hint})
		c := h.conv(1, "a")
		if len(syncMsgsOfType(h.client(1), "conv.items")) != 0 {
			close(h.historyHold)
			t.Fatal("加载历史期间不得下发空 conv.items")
		}

		close(h.historyHold)
		waitFor(t, "历史载完", func() bool {
			v, _ := c.Call(func() (any, error) { return !c.loadingHistory, nil })
			return v == true
		})
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if h.state(1, "loading_history") == false && len(syncMsgsOfType(h.client(1), "conv.items")) == 1 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		h.settle(c)

		msgs := syncMsgsOfType(h.client(1), "conv.items")
		if len(msgs) != 1 {
			t.Fatalf("期望加载完成后仅发 1 条增量 conv.items，实际 %d", len(msgs))
		}
		m := msgs[0]
		if m["full"] == true || int(m["at"].(float64)) != 2 || int(m["remove"].(float64)) != 0 {
			t.Fatalf("期望 at=2 remove=0 增量，实际 %v", m)
		}
	})
}
