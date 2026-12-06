package conv

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// TestLiveAnswerImagesAsyncStatAndOverwrite 验证：
// 1. 流式输出（Streaming == true）期间绝不调用 FileVersion Stat；
// 2. 回答定稿（Streaming == false）后在后台异步 Stat（不阻塞 conv.loop）并回写带版本的 answer_images；
// 3. 同一路径被覆写后，第二轮定稿回答拿到新版本，第一轮回答保留原版本。
func TestLiveAnswerImagesAsyncStatAndOverwrite(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "square.png")
	if err := os.WriteFile(imgPath, []byte("red-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	var statCount atomic.Int32
	gate := make(chan struct{})
	var gateOnce sync.Once
	statFn := func(path string) string {
		statCount.Add(1)
		<-gate
		fi, err := os.Stat(path)
		if err != nil {
			return ""
		}
		return sessionproto.FormatFileVersion(fi.ModTime().UnixNano(), fi.Size())
	}

	h := newHarness(t)
	h.m.deps.Store.Home = dir
	h.m.deps.Store.FileVersion = statFn
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": dir})
	c := h.conv(1, "a")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "画红图"})
	l := h.link(0)
	h.feed(c, l, initLine("s1"))

	// 流式输出包含完整图片语法但尚未定稿：不应触发 Stat。
	h.feed(c, l,
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"红图如下：\n\n![红](square.png)"}}}`,
	)
	if n := statCount.Load(); n != 0 {
		t.Fatalf("流式期间不应调用 Stat，实际调用 %d 次", n)
	}

	// 定稿（content_block_stop + assistant + result）：conv.loop 不应被阻塞在 gate 上。
	h.feed(c, l,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"红图如下：\n\n![红](square.png)"}]}}`,
		resultOK,
	)
	waitFor(t, "异步 Stat 启动", func() bool { return statCount.Load() == 1 })
	// 放行 Stat 前，conv.loop 依然可立即响应调用（证明未阻塞主循环）。
	if _, err := c.Call(func() (any, error) { return nil, nil }); err != nil {
		t.Fatalf("异步 Stat 期间 conv.loop 被阻塞：%v", err)
	}
	gateOnce.Do(func() { close(gate) })
	c.bg.Wait()
	h.settle(c)

	it1 := h.item(1, "answer", "红图如下：\n\n![红](square.png)")
	ai1, _ := it1["answer_images"].(map[string]any)
	if ai1 == nil || ai1["text"] != "红图如下：" {
		t.Fatalf("第一轮 answer_images 不对：%#v", it1)
	}
	v1 := answerImageVersion(t, ai1)
	if v1 == "" {
		t.Fatal("第一轮文件版本为空")
	}

	// 覆写同一图片文件为不同大小并推进修改时间，第二轮回答再引用同一路径。
	if err := os.WriteFile(imgPath, []byte("blue-v2-longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(imgPath, future, future)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "改成蓝图"})
	h.feed(c, l,
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"text","text":"蓝图如下：\n\n![蓝](~/square.png)"}]}}`,
		resultOK,
	)
	c.bg.Wait()
	h.settle(c)

	it2 := h.item(1, "answer", "蓝图如下：\n\n![蓝](~/square.png)")
	ai2, _ := it2["answer_images"].(map[string]any)
	if ai2 == nil || ai2["text"] != "蓝图如下：" {
		t.Fatalf("第二轮 answer_images 不对：%#v", it2)
	}
	v2 := answerImageVersion(t, ai2)
	if v2 == "" || v2 == v1 {
		t.Fatalf("覆写后第二轮版本应变化：v1=%q v2=%q", v1, v2)
	}
	// 第一轮条目应保留原始 v1 版本。
	it1After := h.item(1, "answer", "红图如下：\n\n![红](square.png)")
	if got := answerImageVersion(t, it1After["answer_images"].(map[string]any)); got != v1 {
		t.Fatalf("第一轮版本不应被覆写：got=%q want=%q", got, v1)
	}
}

// TestHistoryAnswerImagesUsesPrecollectedVersions 验证读历史时已采集好的 FileVersions 会直接填入条目且不再重复 Stat。
func TestHistoryAnswerImagesUsesPrecollectedVersions(t *testing.T) {
	var statCalls atomic.Int32
	h := newHarness(t)
	h.m.deps.Store.Home = "/home/zeta"
	h.m.deps.Store.FileVersion = func(string) string {
		statCalls.Add(1)
		return "should-not-call"
	}
	h.history = HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "看看图"),
			histAnswer("m1", "结果：\n\n![图](out/a.png)"),
		},
		FileVersions: map[string]string{"/w/out/a.png": "abc-123"},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl", "cwd": "/w"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	c.bg.Wait()
	h.settle(c)

	if statCalls.Load() != 0 {
		t.Fatalf("历史已带 FileVersions 时不应再调 FileVersion，实际调用 %d 次", statCalls.Load())
	}
	it := h.item(1, "answer", "结果：\n\n![图](out/a.png)")
	ai, _ := it["answer_images"].(map[string]any)
	if ai == nil || ai["text"] != "结果：" || answerImageVersion(t, ai) != "abc-123" {
		t.Fatalf("历史 answer_images 不对：%#v", it)
	}
}

// TestSubagentAnswerImagesFileAndLive 验证子代理通道（读盘与实时流定稿）都能拆解图片并附带文件版本。
func TestSubagentAnswerImagesFileAndLive(t *testing.T) {
	fake := &fakeSubagent{reply: func(n int, _ SubagentRequest) (SubagentResult, error) {
		if n == 0 {
			return SubagentResult{
				File: "/s/subagents/agent-a1.jsonl",
				Meta: SubagentMeta{AgentID: "a1", Finished: true},
				Events: []SubagentEvent{{
					Type: "assistant",
					Message: transcript.Message{
						ID:      "sm1",
						Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "子代理图：\n\n![子](sub.png)"}}},
					},
				}},
				FileVersions: map[string]string{"/w/sub.png": "sub-v1"},
			}, nil
		}
		return SubagentResult{File: "/s/subagents/agent-a1.jsonl", Meta: SubagentMeta{AgentID: "a1", Finished: true}}, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.m.deps.Store.Home = "/home/zeta"
	h.m.deps.Store.FileVersion = func(path string) string {
		if path == "/w/live.png" {
			return "live-v2"
		}
		return ""
	}
	_, _ = c.Call(func() (any, error) {
		c.subagents.host.home = "/home/zeta"
		c.subagents.host.fileVersion = h.m.deps.Store.FileVersion
		return nil, nil
	})
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "子代理读盘结果带 answer_images", func() bool {
		items, _ := h.subagentView(1, "toolu_1")
		if len(items) != 1 {
			return false
		}
		m, _ := items[0].(map[string]any)
		ai, _ := m["answer_images"].(map[string]any)
		return ai != nil && ai["text"] == "子代理图："
	})
	items, _ := h.subagentView(1, "toolu_1")
	m0 := items[0].(map[string]any)
	if got := answerImageVersion(t, m0["answer_images"].(map[string]any)); got != "sub-v1" {
		t.Fatalf("子代理读盘版本不对：%q", got)
	}

	// 再推送一条子代理实时回答，验证异步 Stat 回写 live-v2。
	h.feed(c, l, `{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"id":"sm2","content":[{"type":"text","text":"实时图：\n\n![实时](live.png)"}]}}`)
	c.bg.Wait()
	waitFor(t, "子代理实时回答异步回写版本", func() bool {
		items, _ := h.subagentView(1, "toolu_1")
		if len(items) < 2 {
			return false
		}
		m1, _ := items[1].(map[string]any)
		ai, _ := m1["answer_images"].(map[string]any)
		return ai != nil && answerImageVersion(t, ai) == "live-v2"
	})
}

func answerImageVersion(t *testing.T, ai map[string]any) string {
	t.Helper()
	groups, _ := ai["groups"].([]any)
	if len(groups) == 0 {
		return ""
	}
	first, _ := groups[0].([]any)
	if len(first) == 0 {
		return ""
	}
	im, _ := first[0].(map[string]any)
	v, _ := im["version"].(string)
	return v
}
