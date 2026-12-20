package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestSnippetCountsCharactersAndFoldsWhitespace(t *testing.T) {
	text := strings.Repeat("前", 30) + "命中\n\n词" + strings.Repeat("后", 100)
	got := fsutil.Snippet(text, 30, 2)
	if !strings.HasPrefix(got, "…"+strings.Repeat("前", 20)+"命中 词") || !strings.HasSuffix(got, "…") {
		t.Errorf("snippet = %q", got)
	}
	if fsutil.RuneLen(got) != 1+20+2+1+1+67+1 {
		t.Errorf("snippet length %d: %q", fsutil.RuneLen(got), got)
	}
	if got := fsutil.Snippet("short hit", 6, 3); got != "short hit" {
		t.Errorf("no ellipsis: %q", got)
	}
}

func TestSearchFindsSpokenTextOnly(t *testing.T) {
	e := testEnv(t)
	session := func(n int, lines ...string) string {
		id := fmt.Sprintf("%08d-0000-0000-0000-000000000000", n)
		writeLines(t, codexPath(e, id), lines...)
		return id
	}
	inTool := session(1, `{"timestamp":"2026-12-01T08:00:00Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"needle \"q\""}}`)
	inPath := session(2, `{"timestamp":"2026-12-01T08:00:00Z","type":"session_meta","payload":{"id":"00000002-0000-0000-0000-000000000000","cwd":"/needle \"q\""}}`, `{"timestamp":"2026-12-01T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"x"}]}}`)
	quoted := session(3, `{"timestamp":"2026-12-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Say NEEDLE \"q\" please"}]}}`)
	answer := session(4, `{"timestamp":"2026-12-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Needle \"Q\" here"}]}}`)
	matches, done, err := searched(t, e, `  NEEDLE "q"  `)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]obj{}
	for _, m := range matches {
		found[asString(m["id"])] = m
	}
	if _, ok := found[inTool]; ok {
		t.Error("matched a tool result")
	}
	if _, ok := found[inPath]; ok {
		t.Error("matched a path field")
	}
	if found[quoted]["role"] != "user" || found[answer]["role"] != "assistant" {
		t.Errorf("roles: %v %v", found[quoted], found[answer])
	}
	if done.Matched != 2 || done.Scanned != 4 || !done.Complete {
		t.Errorf("done %+v", done)
	}
	if _, _, err := searched(t, e, " \t "); err == nil {
		t.Error("empty query accepted")
	}
}

func TestSearchFindsOlderSessionTitlesAndPreviews(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	for i := range harness.ListLimit {
		id := fmt.Sprintf("10000000-0000-0000-0000-%012d", i+1)
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		searchSession(t, e, "01", id, fmt.Sprintf("recent prompt %d", i), mt)
	}

	olderTitleID := "20000000-0000-0000-0000-000000000001"
	mtTitle := now.Add(-200 * time.Hour)
	searchSession(t, e, "01", olderTitleID, "first prompt", mtTitle,
		`{"timestamp":"2026-11-01T10:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"deep body hidden"}]}}`)
	_ = codexstore.Rename(codexstore.Dir(e.Home), olderTitleID, "Alpha Older Title")

	olderPreviewID := "20000000-0000-0000-0000-000000000002"
	mtPreview := now.Add(-201 * time.Hour)
	olderPreviewPath := codexPath(e, olderPreviewID)
	writeLines(t, olderPreviewPath,
		`{"timestamp":"2026-11-01T09:00:00Z","type":"session_meta","payload":{"id":"`+olderPreviewID+`","cwd":"/only-cwd-needle"}}`,
		`{"timestamp":"2026-11-01T09:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Find Older Preview Needle please"}]}}`,
		`{"timestamp":"2026-11-01T09:00:09Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"deep-only-token"}}`,
	)
	_ = os.Chtimes(olderPreviewPath, mtPreview, mtPreview)

	agyID := "33333333-0000-4000-8000-000000000099"
	agyPath := agystore.TranscriptPath(e.Agy, agyID)
	writeLines(t, agyPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\nAgy older user request\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-01T08:00:05Z","model":"gemini-4-pro","content":"Agy reply"}`,
	)
	agystore.WriteZetaMeta(e.Agy, agyID, agystore.ZetaMeta{Cwd: "/agy/only-cwd-needle", Title: "Beta Agy Older Title"})
	mtAgy := now.Add(-202 * time.Hour)
	_ = os.Chtimes(agyPath, mtAgy, mtAgy)

	topMatches, done, err := searched(t, e, "recent prompt 0")
	if err != nil {
		t.Fatal(err)
	}
	if len(topMatches) != 1 || topMatches[0]["item"] != nil || !done.Complete {
		t.Fatalf("topMatches = %v done = %+v", topMatches, done)
	}

	titleMatches, _, err := searched(t, e, "alpha older")
	if err != nil {
		t.Fatal(err)
	}
	if len(titleMatches) != 1 || titleMatches[0]["id"] != olderTitleID || titleMatches[0]["role"] != "title" || asString(titleMatches[0]["snippet"]) != "" {
		t.Fatalf("titleMatches = %v", titleMatches)
	}
	item := asObj(titleMatches[0]["item"])
	if item["id"] != olderTitleID || item["title"] != "Alpha Older Title" || item["harness"] != "codex" {
		t.Fatalf("title item = %v", item)
	}

	previewMatches, _, err := searched(t, e, "preview needle")
	if err != nil {
		t.Fatal(err)
	}
	if len(previewMatches) != 1 || previewMatches[0]["id"] != olderPreviewID || previewMatches[0]["role"] != "user" || !strings.Contains(asString(previewMatches[0]["snippet"]), "Preview Needle") {
		t.Fatalf("previewMatches = %v", previewMatches)
	}
	previewItem := asObj(previewMatches[0]["item"])
	wantReplied := time.Date(2026, 11, 1, 9, 0, 9, 0, time.UTC).UnixMilli()
	if num(t, previewItem["replied"]) != wantReplied {
		t.Fatalf("preview item replied = %v, want %d", previewItem["replied"], wantReplied)
	}

	agyMatches, _, err := searched(t, e, "beta agy")
	if err != nil {
		t.Fatal(err)
	}
	if len(agyMatches) != 1 || agyMatches[0]["id"] != agyID || agyMatches[0]["role"] != "title" {
		t.Fatalf("agyMatches = %v", agyMatches)
	}
	if agyItem := asObj(agyMatches[0]["item"]); agyItem["harness"] != "agy" || agyItem["title"] != "Beta Agy Older Title" {
		t.Fatalf("agyItem = %v", agyItem)
	}

	if m, _, err := searched(t, e, "only-cwd-needle"); err != nil || len(m) != 0 {
		t.Fatalf("older cwd matched: %v %v", m, err)
	}
	if m, _, err := searched(t, e, "deep-only-token"); err != nil || len(m) != 0 {
		t.Fatalf("older deep body matched: %v %v", m, err)
	}
}

func TestSearchDeduplicatesAcrossProjectDirs(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	dupID := "44444444-0000-0000-0000-000000000001"
	searchSession(t, e, "02", dupID, "newer project copy dupneedle", now.Add(-1*time.Minute))
	searchSession(t, e, "01", dupID, "older project copy staleword", now.Add(-200*time.Hour))

	for i := range harness.ListLimit - 1 {
		id := fmt.Sprintf("44444444-0000-0000-0001-%012d", i+1)
		searchSession(t, e, "01", id, "filler", now.Add(-time.Duration(i+2)*time.Minute))
	}

	matches, done, err := searched(t, e, "dupneedle")
	if err != nil {
		t.Fatal(err)
	}
	if done.Total != harness.ListLimit || len(matches) != 1 || matches[0]["id"] != dupID || matches[0]["item"] != nil {
		t.Fatalf("dedup dupneedle matches=%v done=%+v", matches, done)
	}
	if stale, _, err := searched(t, e, "staleword"); err != nil || len(stale) != 0 {
		t.Fatalf("stale duplicate leaked into older scan: %v %v", stale, err)
	}
}

func TestSearchCacheInvalidationAndConcurrency(t *testing.T) {
	e := testEnv(t)
	cache := sessions.NewSummaryCache()
	now := time.Now()
	for i := range harness.ListLimit {
		id := fmt.Sprintf("55555555-0000-0000-0000-%012d", i+1)
		searchSession(t, e, "01", id, "filler", now.Add(-time.Duration(i+1)*time.Minute))
	}
	oldID := "55555555-0000-0000-0001-000000000001"
	mt := now.Add(-150 * time.Hour)
	searchSession(t, e, "01", oldID, "cached older prompt", mt)
	_ = codexstore.Rename(codexstore.Dir(e.Home), oldID, "First Cached Title")

	if m, _, err := searchedWithCache(t, e, cache, "first cached"); err != nil || len(m) != 1 {
		t.Fatalf("initial search: %v %v", m, err)
	}

	_ = codexstore.Rename(codexstore.Dir(e.Home), oldID, "Second Updated Title")
	if m, _, err := searchedWithCache(t, e, cache, "second updated"); err != nil || len(m) != 1 {
		t.Fatalf("cache did not invalidate: %v %v", m, err)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, _, err := searchedWithCache(t, e, cache, "second updated")
			if err != nil || len(m) != 1 {
				t.Errorf("concurrent search: %v %v", m, err)
			}
		}()
	}
	wg.Wait()
}

// searchSession 写一份 Codex 会话记录：一句用户的话 text，修改时刻 mt。
func searchSession(t *testing.T, e *env, day, id, text string, mt time.Time, extra ...string) string {
	t.Helper()
	p := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", day, "rollout-2026-12-"+day+"T08-00-00-"+id+".jsonl")
	ts := mt.UTC().Format(time.RFC3339)
	lines := append([]string{
		fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":%q}]}}`, ts, text),
	}, extra...)
	writeLines(t, p, lines...)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSearchRecentSessionsComeFirst(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	recentID := "77777777-0000-0000-0000-000000000001"
	searchSession(t, e, "01", recentID, "the body says commonword here", now.Add(-time.Minute))
	for i := 1; i < harness.ListLimit; i++ {
		searchSession(t, e, "01", fmt.Sprintf("77777777-0000-0000-0001-%012d", i), "filler", now.Add(-time.Duration(i+1)*time.Minute))
	}
	for i := range harness.DefaultSearchLimit + 5 {
		oldID := fmt.Sprintf("77777777-0000-0000-0002-%012d", i)
		searchSession(t, e, "01", oldID, "old prompt", now.Add(-time.Duration(200+i)*time.Hour))
		_ = codexstore.Rename(codexstore.Dir(e.Home), oldID, fmt.Sprintf("Commonword title %d", i))
	}
	matches, done, err := searched(t, e, "commonword")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 || matches[0]["id"] != recentID || matches[0]["item"] != nil {
		var ids []any
		for _, m := range matches[:min(len(matches), 3)] {
			ids = append(ids, m["id"])
		}
		t.Fatalf("最近会话的正文命中应排在最前、不带 item，前几个命中：%v", ids)
	}
	if done.Matched != harness.DefaultSearchLimit || len(matches) != harness.DefaultSearchLimit || done.Complete {
		t.Fatalf("命中个数到上限就停：%d 个，done %+v", len(matches), done)
	}
}

func TestSearchUsesTheListedSessions(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	dupID := "88888888-0000-0000-0000-000000000001"
	searchSession(t, e, "02", dupID, "dup copy a", now.Add(-time.Minute))
	searchSession(t, e, "01", dupID, "dup copy b", now.Add(-2*time.Minute))
	// 两个副本只占一个位置，补足其余 99 个普通会话。
	for i := 1; i < harness.ListLimit; i++ {
		searchSession(t, e, "01", fmt.Sprintf("88888888-0000-0000-0001-%012d", i), "filler", now.Add(-time.Duration(i+2)*time.Minute))
	}
	edgeID := "88888888-0000-0000-0002-000000000001"
	searchSession(t, e, "01", edgeID, "edgeword in the first prompt", now.Add(-time.Duration(harness.ListLimit+5)*time.Minute))
	pinnedID := "88888888-0000-0000-0003-000000000001"
	searchSession(t, e, "01", pinnedID, "pinned first prompt", now.Add(-300*time.Hour),
		`{"timestamp":"2026-11-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"pinnedbodyword deep in the reply"}]}}`)
	if err := sessions.PinSessions(e, []string{pinnedID}, true); err != nil {
		t.Fatal(err)
	}

	listed := map[string]bool{}
	for _, p := range sessions.ListedFiles(e) {
		listed[harness.SessionIDOfPath(p)] = true
	}
	if listed[edgeID] || !listed[pinnedID] {
		t.Fatalf("前提不对：列表里 edge %v pinned %v", listed[edgeID], listed[pinnedID])
	}

	edge, _, err := searched(t, e, "edgeword")
	if err != nil {
		t.Fatal(err)
	}
	if len(edge) != 1 || edge[0]["id"] != edgeID || asObj(edge[0]["item"])["id"] != edgeID {
		t.Fatalf("不在列表里的会话命中应带 item：%v", edge)
	}
	pinned, _, err := searched(t, e, "pinnedbodyword")
	if err != nil {
		t.Fatal(err)
	}
	if len(pinned) != 1 || pinned[0]["id"] != pinnedID || pinned[0]["item"] != nil {
		t.Fatalf("置顶在列表里的会话应找正文、不带 item：%v", pinned)
	}
}

func TestSearchAllowsToolResultInUserText(t *testing.T) {
	e := testEnv(t)
	userMentionsID := "40000000-0000-0000-0000-000000000002"
	writeLines(t, codexPath(e, userMentionsID),
		`{"timestamp":"2026-12-01T08:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"please inspect \"tool_result\" parsing for alpha99"}]}}`,
	)
	if matches, _, err := searched(t, e, "alpha99"); err != nil || len(matches) != 1 || matches[0]["id"] != userMentionsID {
		t.Fatalf("user text mentioning tool_result should match: err=%v matches=%+v", err, matches)
	}
}
