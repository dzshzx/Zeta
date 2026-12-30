package sessions

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/sessionstore"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "host-run" {
		cfg, err := host.ParseDaemonArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cfg.Bridges = map[string]host.BridgeFunc{
			bridgeproto.HarnessAgy: testNextSuggestBridge,
		}
		os.Exit(host.RunDaemon(cfg))
	}
	os.Exit(m.Run())
}

func testNextSuggestBridge(ctx context.Context, _ []string, stdin io.Reader, stdout, _ io.Writer) int {
	w, err := bridgeproto.NewStreamWriter(stdout, bridgeproto.HarnessAgy, bridgeproto.DirOut)
	if err != nil {
		return 1
	}
	const sid = "11111111-1111-4111-8111-111111111111"
	_, _ = w.Write(bridgeproto.Header{SessionID: sid}, bridgeproto.SessionInitBody{
		Mode: bridgeproto.ModeState{Canonical: "default"},
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := bufio.NewReader(stdin)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				s := strings.TrimSpace(string(line))
				if strings.Contains(s, `"action":"end_session"`) {
					return
				}
				if strings.Contains(s, `"kind":"user_prompt"`) {
					_, _ = w.Write(bridgeproto.Header{SessionID: sid}, bridgeproto.AssistantMessageBody{
						MessageID: "msg-suggest-1",
						Blocks: []bridgeproto.ContentBlock{{
							Type: "text",
							Text: "处理完毕。\n<!--zeta-next: 下一步验证-->",
						}},
					})
					_, _ = w.Write(bridgeproto.Header{SessionID: sid}, bridgeproto.TurnResultBody{
						Outcome: bridgeproto.OutcomeCompleted,
					})
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
	case <-done:
	}
	return 0
}

func TestSessionsStripNextSuggestionAcrossHistoryExportAndSearch(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()

	// 1) AGY 会话：助手回复末尾含隐藏建议，且另一段含代码块内同名注释
	const agyID = "aaaaaaaa-0000-4000-8000-000000000001"
	agyPath := agystore.TranscriptPath(e.Agy, agyID)
	writeLinesForTest(t, agyPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\n分析构建日志\n</USER_REQUEST>"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-01T08:00:05Z","model":"gemini-4-pro","content":"构建已经通过，详见可见摘要。\n<!--zeta-next: 仅隐藏建议词XYZ-->"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:01:00Z","content":"<USER_REQUEST>\n再看看示例\n</USER_REQUEST>"}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-01T08:01:05Z","model":"gemini-4-pro","content":"示例：\n`+"```"+`html\n<!--zeta-next: 代码块内保留词-->\n`+"```"+`\n<!--zeta-next: 末尾第二隐藏词-->"}`,
	)

	// 2) Codex 会话：首轮助手注释里含某词，后轮用户消息里真正包含该词，验证搜索跳过注释并命中真实消息
	const codexID = "bbbbbbbb-0000-4000-8000-000000000002"
	codexPath := codexRolloutPath(e, codexID)
	writeLinesForTest(t, codexPath,
		`{"timestamp":"2026-11-02T09:00:00Z","type":"session_meta","payload":{"id":"`+codexID+`","cwd":"/work"}}`,
		`{"timestamp":"2026-11-02T09:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"修复 Codex 导出"}]}}`,
		`{"timestamp":"2026-11-02T09:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Codex 正文已整理完成。\n<!--zeta-next: 仅Codex隐藏词ABC 与 真实后续词-->"}]}}`,
		`{"timestamp":"2026-11-02T09:00:10Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"请展开真实后续词的细节"}]}}`,
	)

	// --- ReadHistory 验证 ---
	for _, tc := range []struct {
		name      string
		path      string
		mustHave  string
		mustStrip []string
	}{
		{"agy", agyPath, "构建已经通过，详见可见摘要。", []string{"仅隐藏建议词XYZ", "末尾第二隐藏词"}},
		{"codex", codexPath, "Codex 正文已整理完成。", []string{"仅Codex隐藏词ABC"}},
	} {
		t.Run("history_"+tc.name, func(t *testing.T) {
			res, err := ReadHistory(e, conv.HistoryRequest{File: tc.path, Cwd: "/work", NeedTitle: true})
			if err != nil {
				t.Fatalf("ReadHistory %s: %v", tc.name, err)
			}
			var joined strings.Builder
			for _, ev := range res.Events {
				if ev.Type == "assistant" && ev.Message != nil {
					for _, b := range ev.Message.Content.Blocks {
						if b.Type == "text" {
							joined.WriteString(b.Text)
							joined.WriteByte('\n')
						}
					}
				}
			}
			all := joined.String()
			if !strings.Contains(all, tc.mustHave) {
				t.Fatalf("%s 历史正文丢失：%q", tc.name, all)
			}
			for _, bad := range tc.mustStrip {
				if strings.Contains(all, bad) {
					t.Fatalf("%s 历史正文残留隐藏建议 %q：%q", tc.name, bad, all)
				}
			}
		})
	}

	// --- ExportSession / RenderExport 验证 ---
	for _, tc := range []struct {
		name      string
		path      string
		mustHave  []string
		mustStrip []string
	}{
		{"agy", agyPath, []string{"构建已经通过，详见可见摘要。", "<!--zeta-next: 代码块内保留词-->"}, []string{"仅隐藏建议词XYZ", "末尾第二隐藏词"}},
		{"codex", codexPath, []string{"Codex 正文已整理完成。"}, []string{"仅Codex隐藏词ABC"}},
	} {
		t.Run("export_"+tc.name, func(t *testing.T) {
			md, _, err := ExportSession(tc.path, "zh-Hans")
			if err != nil {
				t.Fatalf("ExportSession %s: %v", tc.name, err)
			}
			for _, want := range tc.mustHave {
				if !strings.Contains(md, want) {
					t.Fatalf("%s 导出缺少 %q：\n%s", tc.name, want, md)
				}
			}
			for _, bad := range tc.mustStrip {
				if strings.Contains(md, bad) {
					t.Fatalf("%s 导出残留隐藏建议 %q：\n%s", tc.name, bad, md)
				}
			}
		})
	}

	// 仅包含隐藏标记的文本块导出时不应生成空的助手段落标题
	mdEmpty := RenderExport("测试", []sessionstore.ExportBlock{
		{Kind: "user", Text: "你好"},
		{Kind: "text", Text: "<!--zeta-next: 纯注释-->"},
	}, nil, "en")
	if strings.Contains(mdEmpty, "纯注释") || strings.Contains(mdEmpty, "## Assistant") {
		t.Fatalf("纯注释块不应产出助手段落：\n%s", mdEmpty)
	}

	// --- SearchSessions 验证 ---
	runSearch := func(q string) []SearchMatch {
		t.Helper()
		var out []SearchMatch
		if _, err := SearchSessions(context.Background(), e, NewSummaryCache(), q, "zh-Hans", func(m SearchMatch) {
			out = append(out, m)
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// 搜仅出现在隐藏注释里的词 -> 0 命中
	for _, hiddenQuery := range []string{"仅隐藏建议词XYZ", "仅Codex隐藏词ABC", "末尾第二隐藏词"} {
		if got := runSearch(hiddenQuery); len(got) != 0 {
			t.Fatalf("搜隐藏建议词 %q 不应命中，实得 %+v", hiddenQuery, got)
		}
	}

	// 搜靠近注释的可见正文 -> 命中但 snippet 绝不露出注释
	for _, tc := range []struct {
		query string
		id    string
	}{
		{"详见可见摘要", agyID},
		{"正文已整理完成", codexID},
	} {
		got := runSearch(tc.query)
		if len(got) != 1 || got[0].ID != tc.id || got[0].Role != "assistant" {
			t.Fatalf("搜 %q 命中不符：%+v", tc.query, got)
		}
		if strings.Contains(got[0].Snippet, "zeta-next") || strings.Contains(got[0].Snippet, "<!--") {
			t.Fatalf("搜 %q 的 snippet 泄漏注释：%q", tc.query, got[0].Snippet)
		}
	}

	// 首条助手注释里含「真实后续词」但后一条用户消息里也含「真实后续词」 -> 跳过注释并命中用户消息
	gotFallback := runSearch("真实后续词")
	if len(gotFallback) != 1 || gotFallback[0].ID != codexID || gotFallback[0].Role != "user" {
		t.Fatalf("应跳过助手注释命中真实用户消息，实得 %+v", gotFallback)
	}

	// SummaryItem 也清洗预览中的残留注释
	item := SummaryItem(harness.Summary{
		ID:      agyID,
		Title:   "标题",
		Preview: "预览正文\n<!--zeta-next: 预览隐藏-->",
		Harness: sessionproto.HarnessAgy,
	}, SessionMarks{})
	if got := item["preview"]; got != "预览正文" {
		t.Fatalf("SummaryItem 未清洗 preview：%#v", got)
	}
}

func TestSettingsStoreHotToggleClearsActiveConversationSuggestion(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()
	store := sysops.NewSettingsStore(filepath.Join(e.Home, ".config", e.Name, "settings.json"), "", nil)
	convs := NewConversations(e, nil, store, PhoneHooks{}, conv.ReadStateHooks{})
	t.Cleanup(convs.Release)
	settingsH := NewSettingsHandler(store)

	sock := filepath.Join(e.TmpDir, "core.sock")
	lock := filepath.Join(e.TmpDir, "core.lock")
	server, err := core.Listen(core.Paths{Socket: sock, Lock: lock}, core.Info{Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	var m core.Mux
	m.Handle("conv.", convs)
	m.Handle("system.settings", settingsH)
	m.Handle("system.set_settings", settingsH)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, &m, time.Minute) }()
	defer func() {
		cancel()
		<-done
	}()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64<<10), 2<<20)

	send := func(v map[string]any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	state := map[string]any{}
	readUntil := func(desc string, pred func(msg map[string]any) bool) {
		t.Helper()
		for sc.Scan() {
			var msg map[string]any
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				t.Fatalf("解析消息失败（%s）：%v", desc, err)
			}
			if msg["type"] == "conv.state" {
				for k, v := range msg {
					state[k] = v
				}
			}
			if pred(msg) {
				return
			}
		}
		t.Fatalf("等待 %s 时连接中断：%v（当前 state=%v）", desc, sc.Err(), state)
	}

	// core_hello + core.client 握手
	readUntil("core_hello", func(msg map[string]any) bool { return msg["type"] == "core_hello" })
	send(map[string]any{"id": 1, "method": "core.client", "protocol": core.Protocol, "lang": "zh-Hans"})
	readUntil("core.client reply", func(msg map[string]any) bool { return msg["type"] == "zeta_reply" && msg["id"] == float64(1) })

	// 打开会话并发送一轮消息，让真实 Conversations 下的活跃会话产出 next_suggestion
	send(map[string]any{"id": 2, "method": "conv.open", "conv": "c1", "harness": sessionproto.HarnessAgy, "cwd": e.Home})
	readUntil("conv.open reply", func(msg map[string]any) bool { return msg["type"] == "zeta_reply" && msg["id"] == float64(2) })
	send(map[string]any{"id": 3, "method": "conv.send", "conv": "c1", "text": "帮我检查一下"})
	readUntil("初始 next_suggestion 推送", func(_ map[string]any) bool {
		return state["next_suggestion"] == "下一步验证" && state["process"] == true
	})

	// 通过 system.set_settings 将 next_suggestion 由开转关，验证 NewConversations 真实接线清空活跃对话建议且不杀活进程
	send(map[string]any{"id": 4, "method": "system.set_settings", "next_suggestion": false})
	readUntil("关闭后清空 next_suggestion", func(_ map[string]any) bool {
		v, ok := state["next_suggestion"]
		return ok && v == ""
	})
	if state["process"] != true {
		t.Fatalf("关闭 next_suggestion 不得杀死运行中的托管进程：state=%v", state)
	}

	// 收尾结束托管进程
	send(map[string]any{"id": 5, "method": "conv.end", "conv": "c1"})
	readUntil("conv.end 完成", func(_ map[string]any) bool { return state["process"] == false })
}

type noReadTimelineRecord struct {
	harness.Record
	t    *testing.T
	id   string
	role string
	snip string
}

func (r noReadTimelineRecord) SessionID() string { return r.id }

func (r noReadTimelineRecord) Search(harness.SearchQuery) (string, string, bool) {
	return r.role, r.snip, true
}

func (r noReadTimelineRecord) ReadTimeline() (*harness.Timeline, error) {
	r.t.Fatalf("searchRecent 命中助手消息时不应回读整份 ReadTimeline")
	return nil, nil
}

func TestSearchRecentDoesNotCallReadTimelineOnAssistantMatch(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	top := []SessionFileMeta{{
		Path: "/fake/transcript.jsonl",
		record: noReadTimelineRecord{
			t:    t,
			id:   "cccccccc-0000-4000-8000-000000000003",
			role: "assistant",
			snip: "可见正文片段",
		},
	}}
	done := SearchDone{Total: 1, Complete: true}
	var got []SearchMatch
	searchRecent(context.Background(), e, top, "可见正文", "zh-Hans", &done, func(m SearchMatch) {
		got = append(got, m)
	})
	if len(got) != 1 || got[0].Role != "assistant" || got[0].Snippet != "可见正文片段" {
		t.Fatalf("searchRecent 结果不符：%+v", got)
	}
}
