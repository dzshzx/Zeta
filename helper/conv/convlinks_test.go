package conv

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestLiveConversationLinksAsyncCheckAndCombinedImages(t *testing.T) {
	const (
		idExist   = "11112222-aaaa-bbbb-cccc-1234567890ab"
		idMissing = "deadbeef-aaaa-bbbb-cccc-1234567890ab"
	)
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(imgPath, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}

	var checkCount atomic.Int32
	gate := make(chan struct{})
	var gateOnce sync.Once

	h := newHarness(t)
	t.Cleanup(func() { gateOnce.Do(func() { close(gate) }) })
	h.m.deps.Store.Home = dir
	h.m.deps.Store.FileVersion = func(string) string { return "v1" }
	h.m.deps.Store.SessionFile = func(id string) string {
		checkCount.Add(1)
		<-gate
		if id == idExist {
			return "/sessions/" + id + ".jsonl"
		}
		return ""
	}

	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": dir})
	c := h.conv(1, "a")
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "查会话"})
	l := h.link(0)
	h.feed(c, l, initLine("s1"))

	h.feed(c, l,
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"先看 <conversation://`+idMissing+`>"}}}`,
	)
	if n := checkCount.Load(); n != 0 {
		t.Fatalf("流式思考期间不应调用 SessionFile，实际 %d", n)
	}

	h.feed(c, l,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"参考 [旧话](conversation://`+idExist+`) 和 [已删](conversation://`+idMissing+`)\n\n![图](pic.png)"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":1}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"thinking","thinking":"先看 <conversation://`+idMissing+`>"},{"type":"text","text":"参考 [旧话](conversation://`+idExist+`) 和 [已删](conversation://`+idMissing+`)\n\n![图](pic.png)"}]}}`,
		resultOK,
	)

	waitFor(t, "异步会话存在性检查启动", func() bool { return checkCount.Load() >= 2 })
	if _, err := c.Call(func() (any, error) { return nil, nil }); err != nil {
		t.Fatalf("异步检查期间 conv.loop 被阻塞：%v", err)
	}
	gateOnce.Do(func() { close(gate) })
	answerText := "参考 [旧话](conversation://" + idExist + ") 和 [已删](conversation://" + idMissing + ")\n\n![图](pic.png)"
	wantRendered := "参考 [旧话](conversation://" + idExist + ") 和 已删 (deadbeef)"
	waitFor(t, "回答里的链接改写完", func() bool {
		h.settle(c)
		return h.item(1, "answer", answerText)["rendered_text"] == wantRendered
	})

	v, err := c.Call(func() (any, error) {
		for _, it := range c.r.Items {
			if it.Kind == transcript.KindWork && len(it.Steps) == 1 && it.Steps[0].Kind == transcript.StepThinking {
				return it.Steps[0].Text, nil
			}
		}
		return nil, nil
	})
	if err != nil || v != "先看 <conversation://"+idMissing+">" {
		t.Fatalf("思考步骤未保留原文：%v, %v", v, err)
	}
	ans := h.item(1, "answer", answerText)
	ai, _ := ans["answer_images"].(map[string]any)
	if ai == nil || ai["text"] != "参考 [旧话](conversation://"+idExist+") 和 [已删](conversation://"+idMissing+")" {
		t.Fatalf("回答 answer_images 不对：%#v", ans)
	}
	links, _ := ans["conversation_links"].([]any)
	if len(links) != 2 {
		t.Fatalf("conversation_links len = %d, want 2: %#v", len(links), ans)
	}
}

func TestHistoryConversationLinksUsesPrecollectedExists(t *testing.T) {
	const (
		idExist   = "11112222-aaaa-bbbb-cccc-1234567890ab"
		idMissing = "deadbeef-aaaa-bbbb-cccc-1234567890ab"
	)
	var calls atomic.Int32
	h := newHarness(t)
	h.m.deps.Store.SessionFile = func(string) string {
		calls.Add(1)
		return "/should/not/call"
	}
	h.history = HistoryResult{
		Events: []HistoryEvent{
			histUser("u1", "历史"),
			{
				Type: "assistant",
				Message: &transcript.Message{
					ID: "m1",
					Content: transcript.Content{Blocks: []transcript.Block{
						{Type: "text", Text: "见 <conversation://" + idExist + "> 与 [没了](conversation://" + idMissing + ")"},
					}},
				},
			},
		},
		SessionExists: map[string]bool{idExist: true, idMissing: false},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f.jsonl"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	c.bg.Wait()
	h.settle(c)

	if calls.Load() != 0 {
		t.Fatalf("历史已带 SessionExists 时不应再调 SessionFile，实际调用 %d 次", calls.Load())
	}
	it := h.item(1, "answer", "见 <conversation://"+idExist+"> 与 [没了](conversation://"+idMissing+")")
	want := "见 [11112222](conversation://" + idExist + ") 与 没了 (deadbeef)"
	if it["rendered_text"] != want {
		t.Fatalf("历史 rendered_text = %v, want %q", it["rendered_text"], want)
	}
}

func TestSubagentConversationLinksFileAndLive(t *testing.T) {
	const (
		idExist   = "11112222-aaaa-bbbb-cccc-1234567890ab"
		idMissing = "deadbeef-aaaa-bbbb-cccc-1234567890ab"
	)
	fake := &fakeSubagent{reply: func(n int, _ SubagentRequest) (SubagentResult, error) {
		if n == 0 {
			return SubagentResult{
				File: "/s/subagents/agent-a1.jsonl",
				Meta: SubagentMeta{AgentID: "a1", Finished: true},
				Events: []SubagentEvent{{
					Type: "assistant",
					Message: transcript.Message{
						ID:      "sm1",
						Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: "已删 [目标](conversation://" + idMissing + ")"}}},
					},
				}},
				SessionExists: map[string]bool{idMissing: false},
			}, nil
		}
		return SubagentResult{File: "/s/subagents/agent-a1.jsonl", Meta: SubagentMeta{AgentID: "a1", Finished: true}}, nil
	}}
	h, c, l := subagentHarness(t, fake)
	h.m.deps.Store.SessionFile = func(id string) string {
		if id == idExist {
			return "/s/" + id + ".jsonl"
		}
		return ""
	}
	_, _ = c.Call(func() (any, error) {
		c.subagents.host.sessionFile = h.m.deps.Store.SessionFile
		return nil, nil
	})
	h.call(1, "conv.subagent", map[string]any{"conv": "a", "tool_use_id": "toolu_1", "watch": true})
	waitFor(t, "子代理读盘结果带 rendered_text", func() bool {
		items, _ := h.subagentView(1, "toolu_1")
		if len(items) != 1 {
			return false
		}
		m, _ := items[0].(map[string]any)
		return m["rendered_text"] == "已删 目标 (deadbeef)"
	})

	h.feed(c, l, `{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"id":"sm2","content":[{"type":"text","text":"实时 [文件](out.zip) <conversation://`+idExist+`>"}]}}`)
	c.bg.Wait()
	waitFor(t, "子代理实时回答异步改写链接", func() bool {
		items, _ := h.subagentView(1, "toolu_1")
		if len(items) < 2 {
			return false
		}
		m1, _ := items[1].(map[string]any)
		return m1["rendered_text"] == "实时 [文件](file:///w/out.zip) [11112222](conversation://"+idExist+")"
	})
}

func TestMarkdownAttachmentLinkLiveAndHistory(t *testing.T) {
	const src = "[最新候选 ZIP](module/release/build_abc1234.zip)"
	const want = "[最新候选 ZIP](file:///work/project/module/release/build_abc1234.zip)"
	for _, history := range []bool{false, true} {
		h := newHarness(t)
		spec := map[string]any{"conv": "a", "cwd": "/work/project"}
		if history {
			spec["session"], spec["file"] = "s1", "/f.jsonl"
			h.history = HistoryResult{
				Events:        []HistoryEvent{histUser("u1", "打包"), histAnswer("m1", src)},
				SessionExists: map[string]bool{},
			}
		}
		h.call(1, "conv.open", spec)
		c := h.conv(1, "a")
		if history {
			waitLoaded(t, h, c)
		} else {
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "打包"})
			h.feed(c, h.link(0), initLine("s1"),
				`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"[最新候选 ZIP](module/"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"release/build_abc1234.zip)"}}}`,
				`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
				`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"`+src+`"}]}}`, resultOK)
		}
		h.settle(c)
		if got := h.item(1, "answer", src)["rendered_text"]; got != want {
			t.Errorf("history=%t，文件链接显示为 %v，期望 %s", history, got, want)
		}
	}
}

func TestSubagentMarkdownCache(t *testing.T) {
	cwd := "/first"
	s := newSubagentObserver(subagentHost{cwd: func() string { return cwd }})
	l := &subagentLog{}
	publish := func(text string) *transcript.Item {
		it := &transcript.Item{Kind: transcript.KindAnswer, ID: "a", Text: text}
		s.applyMarkdown(l, []*transcript.Item{it})
		return it
	}
	const example = "`![示例](a.png)` [网页](https://example.org)"
	publish(example)
	if len(l.answerImages) != 1 || len(l.convLinks) != 1 {
		t.Fatal("代码示例和普通网页没有缓存空结果")
	}
	if n := testing.AllocsPerRun(10, func() {
		it := transcript.Item{Kind: transcript.KindAnswer, ID: "a", Text: example}
		s.applyMarkdown(l, []*transcript.Item{&it})
	}); n != 0 {
		t.Errorf("命中缓存时每次分配 %v 次", n)
	}
	const src = "[包](a.zip) ![图](a.png)"
	for _, dir := range []string{"/first", "/second", "/first"} {
		cwd = dir
		got := publish(src)
		if got.RenderedText != "[包](file://"+dir+"/a.zip)" || !slices.Equal(got.AnswerImages.FilePaths(), []string{dir + "/a.png"}) {
			t.Fatalf("工作目录 %s 的链接或图片复用了错误的缓存：%+v", dir, got)
		}
	}
}

func TestSubagentLookupResultsBelongToCurrentLog(t *testing.T) {
	for _, mode := range []string{"merge", "reset", "file"} {
		t.Run(mode, func(t *testing.T) {
			var wg sync.WaitGroup
			posted := make(chan func(), 4)
			version, session := "old", ""
			s := newSubagentObserver(subagentHost{
				cwd: func() string { return "/work" },
				do:  func(f func()) { posted <- f }, bgAdd: wg.Add, bgDone: wg.Done,
				fileVersion: func(string) string { return version },
				sessionFile: func(string) string { return session },
			})
			l := &subagentLog{t: subagentTranscript{file: "old", loaded: true}}
			apply := func() []*transcript.Item {
				items := []*transcript.Item{
					{Kind: transcript.KindAnswer, ID: "img", Text: "![图](a.png)"},
					{Kind: transcript.KindAnswer, ID: "link", Text: "[对话](conversation://11112222-aaaa-bbbb-cccc-1234567890ab)"},
				}
				s.applyMarkdown(l, items)
				wg.Wait()
				return items
			}
			apply()
			if len(posted) != 2 {
				t.Fatalf("首次查询数 %d", len(posted))
			}
			late := []func(){<-posted, <-posted}
			switch mode {
			case "merge":
				canonical := &subagentLog{}
				mergeSubagentLog(canonical, l, "agent")
				l = canonical
			case "reset":
				applySubagentReadResult(l, 0, SubagentResult{File: "old", Reset: true})
			case "file":
				applySubagentReadResult(l, 0, SubagentResult{File: "new"})
			}
			version, session = "new", "/sessions/record.jsonl"
			apply()
			if len(posted) != 2 {
				t.Fatalf("旧查询阻止新日志重新加载，查询数 %d", len(posted))
			}
			(<-posted)()
			(<-posted)()
			for _, fn := range late {
				fn()
			}
			items := apply()
			im, links := items[0].AnswerImages, items[1].ConversationLinks
			if im == nil || len(im.Groups) != 1 || len(im.Groups[0]) != 1 || im.Groups[0][0].Version != "new" || len(links) != 1 || !links[0].Exists || len(posted) != 0 {
				t.Fatalf("旧回执污染当前缓存，图片 %+v，会话链接 %+v", im, links)
			}
		})
	}
}

func TestReloadHistoryResolvesAttachmentCwd(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1"})
	c := h.conv(1, "a")
	const src = "[包](out/pkg.zip) ![图](out/a.png)"
	_, err := c.Call(func() (any, error) {
		c.reloadHistory(&freshRecord{file: "/s.jsonl", res: HistoryResult{
			Cwd: "/work", Events: []HistoryEvent{histUser("u1", "打包"), histAnswer("m1", src)},
			FileVersions: map[string]string{"/work/out/a.png": "v1"}, SessionExists: map[string]bool{},
		}})
		c.changed()
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.settle(c)
	got := h.item(1, "answer", src)
	if got["rendered_text"] != "[包](file:///work/out/pkg.zip)" || got["answer_images"] == nil || h.state(1, "cwd") != "/work" {
		t.Errorf("解锁重读未恢复工作目录和图片：%v", got)
	}
}

func TestPlanPromptRenderedPlanKeepsInputUntouchedAndSVGSplit(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/work"})
	c := h.conv(1, "a")

	const rawInput = `{"plan":"修改 ` + "`src/main.go:12`" + ` 与 [配置](cfg.yaml:3-8)\n\uE200visualize\uE202{\"path\":\"out/c.html\"}\uE201","planFilePath":"/h/.claude/plans/x.md"}`
	line := []byte(`{"type":"control_request","request_id":"req-plan","request":{"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":` + rawInput + `}}`)
	p := prompt.Parse(line)
	if p == nil || !p.IsPlan {
		t.Fatalf("prompt.Parse failed: %+v", p)
	}
	origInput := string(p.Input)
	_, err := c.Call(func() (any, error) {
		c.enqueuePrompt(p)
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(p.Input) != origInput {
		t.Fatalf("Prompt.Input was mutated: got %s want %s", p.Input, origInput)
	}
	wantPlan := "修改 [`src/main.go:12`](file:///work/src/main.go#L12) 与 [配置](file:///work/cfg.yaml#L3-L8)\n<agent-embed src=\"file:///work/out/c.html\" fragment=\"true\"></agent-embed>"
	if p.RenderedPlan != wantPlan {
		t.Fatalf("RenderedPlan:\ngot:  %q\nwant: %q", p.RenderedPlan, wantPlan)
	}

	// 本地 .svg 纳入聊天图片拆出
	parsed := sessionproto.SplitMarkdownImages("架构图：\n\n![图](docs/arch.svg)", "/work", "")
	if parsed == nil || len(parsed.Groups) != 1 || len(parsed.Groups[0]) != 1 || parsed.Groups[0][0].Path != "/work/docs/arch.svg" {
		t.Fatalf("local svg not split: %+v", parsed)
	}
}
