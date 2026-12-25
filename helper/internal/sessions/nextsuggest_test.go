package sessions

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/sessionstore"
)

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
	dir := t.TempDir()
	store := sysops.NewSettingsStore(filepath.Join(dir, "settings.json"), "", nil)
	cleared := false
	store.OnChange(func(prev, next sessionproto.CoreSettings) {
		if prev.NextSuggestion && !next.NextSuggestion {
			cleared = true
		}
	})
	off := false
	if _, changed, err := store.Update(sessionproto.CoreSettingsPatch{NextSuggestion: &off}); err != nil || !changed {
		t.Fatalf("Update 失败：changed=%v err=%v", changed, err)
	}
	if !cleared {
		t.Fatal("NextSuggestion 由开转关未触发清空回调")
	}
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
