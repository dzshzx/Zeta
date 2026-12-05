package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

func TestSnippetCountsCharactersAndFoldsWhitespace(t *testing.T) {
	text := strings.Repeat("前", 30) + "命中\n\n词" + strings.Repeat("后", 100)
	got := snippet(text, 30, 2)
	if !strings.HasPrefix(got, "…"+strings.Repeat("前", 20)+"命中 词") || !strings.HasSuffix(got, "…") {
		t.Errorf("snippet = %q", got)
	}
	// 取第 10 到第 102 个字：前 20 字、命中 2 字、两个换行折成一个空格、词、后 67 字，两头各一个省略号
	if runeLen(got) != 1+20+2+1+1+67+1 {
		t.Errorf("snippet length %d: %q", runeLen(got), got)
	}
	if got := snippet("short hit", 6, 3); got != "short hit" {
		t.Errorf("no ellipsis: %q", got)
	}
}

func TestSearchFindsSpokenTextOnly(t *testing.T) {
	e := testEnv(t)
	session := func(n int, lines ...string) string {
		id := fmt.Sprintf("%08d-0000-0000-0000-000000000000", n)
		writeLines(t, e.root+"/-p/"+id+".jsonl", lines...)
		return id
	}
	inTool := session(1, `{"type":"user","message":{"content":[{"type":"tool_result","content":"needle \"q\""}]}}`)
	inPath := session(2, `{"type":"user","message":{"content":"x"},"cwd":"/needle \"q\""}`)
	quoted := session(3, `{"type":"user","message":{"content":"[Attached file: /very/long/path/needle \"Q\".txt]\nSay NEEDLE \"q\" please"}}`)
	queued := session(4, `{"type":"attachment","attachment":{"type":"queued_command","prompt":"插话 needle \"q\""}}`)
	answer := session(5, `{"type":"assistant","message":{"content":[{"type":"text","text":"Needle \"Q\" here"}]}}`)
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
	if got := asString(found[quoted]["snippet"]); got != `附件 needle "Q".txt Say NEEDLE "q" please` {
		t.Errorf("attachment snippet %q", got)
	}
	if found[queued]["role"] != "user" || found[answer]["role"] != "assistant" {
		t.Errorf("roles: %v %v", found[queued], found[answer])
	}
	if done.Matched != 3 || done.Scanned != 5 || !done.Complete {
		t.Errorf("done %+v", done)
	}
	if _, _, err := searched(t, e, " \t "); err == nil {
		t.Error("empty query accepted")
	}
}

func TestSearchFindsOlderSessionTitlesAndPreviews(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	for i := range listLimit {
		id := fmt.Sprintf("10000000-0000-0000-0000-%012d", i+1)
		p := e.root + "/-p/" + id + ".jsonl"
		writeLines(t, p, fmt.Sprintf(`{"type":"user","cwd":"/recent","message":{"content":"recent prompt %d"}}`, i))
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	olderTitleID := "20000000-0000-0000-0000-000000000001"
	olderTitlePath := e.root + "/-p/" + olderTitleID + ".jsonl"
	writeLines(t, olderTitlePath,
		`{"type":"user","timestamp":"2026-11-01T10:00:00Z","cwd":"/cwd-should-not-match","message":{"content":"first prompt"}}`,
		`{"type":"assistant","timestamp":"2026-11-01T10:00:05Z","message":{"content":[{"type":"text","text":"deep body hidden"}]}}`,
		`{"type":"custom-title","customTitle":"Alpha Older Title"}`,
	)
	mtTitle := now.Add(-200 * time.Hour)
	_ = os.Chtimes(olderTitlePath, mtTitle, mtTitle)

	olderPreviewID := "20000000-0000-0000-0000-000000000002"
	olderPreviewPath := e.root + "/-p/" + olderPreviewID + ".jsonl"
	writeLines(t, olderPreviewPath,
		`{"type":"user","timestamp":"2026-11-01T09:00:00Z","cwd":"/only-cwd-needle","message":{"content":"Find Older Preview Needle please"}}`,
		`{"type":"assistant","timestamp":"2026-11-01T09:00:09Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"deep-only-token"}]}}`,
		strings.Repeat(`{"type":"progress","data":"pad"}`+"\n", 2500)+`{"type":"system","subtype":"turn_duration"}`,
	)
	mtPreview := now.Add(-201 * time.Hour)
	_ = os.Chtimes(olderPreviewPath, mtPreview, mtPreview)

	agyID := "33333333-0000-4000-8000-000000000099"
	agyPath := agystore.TranscriptPath(e.agy, agyID)
	writeLines(t, agyPath,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\nAgy older user request\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-01T08:00:05Z","model":"gemini-4-pro","content":"Agy reply"}`,
	)
	agystore.WriteZetaMeta(e.agy, agyID, agystore.ZetaMeta{Cwd: "/agy/only-cwd-needle", Title: "Beta Agy Older Title"})
	mtAgy := now.Add(-202 * time.Hour)
	_ = os.Chtimes(agyPath, mtAgy, mtAgy)

	// Top-100 match must not include item.
	topMatches, done, err := searched(t, e, "recent prompt 0")
	if err != nil {
		t.Fatal(err)
	}
	if len(topMatches) != 1 || topMatches[0]["item"] != nil || !done.Complete {
		t.Fatalf("topMatches = %v done = %+v", topMatches, done)
	}

	// Older Claude title match carries item without snippet.
	titleMatches, _, err := searched(t, e, "alpha older")
	if err != nil {
		t.Fatal(err)
	}
	if len(titleMatches) != 1 || titleMatches[0]["id"] != olderTitleID || titleMatches[0]["role"] != "title" || asString(titleMatches[0]["snippet"]) != "" {
		t.Fatalf("titleMatches = %v", titleMatches)
	}
	item := asObj(titleMatches[0]["item"])
	if item["id"] != olderTitleID || item["title"] != "Alpha Older Title" || item["harness"] != "claude" {
		t.Fatalf("title item = %v", item)
	}

	// Older Claude preview match returns snippet & exact replied timestamp via summarizeAfter.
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

	// Older Agy title match carries harness=agy item.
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

	// Older sessions do NOT match cwd or deep assistant body lines.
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
	newerDup := e.root + "/-p-new/" + dupID + ".jsonl"
	olderDup := e.root + "/-p-old/" + dupID + ".jsonl"
	writeLines(t, newerDup, `{"type":"user","message":{"content":"newer project copy dupneedle"}}`)
	writeLines(t, olderDup, `{"type":"user","message":{"content":"older project copy staleword"}}`)
	_ = os.Chtimes(newerDup, now.Add(-1*time.Minute), now.Add(-1*time.Minute))
	_ = os.Chtimes(olderDup, now.Add(-200*time.Hour), now.Add(-200*time.Hour))

	for i := range listLimit - 1 {
		id := fmt.Sprintf("44444444-0000-0000-0001-%012d", i+1)
		p := e.root + "/-p-fill/" + id + ".jsonl"
		writeLines(t, p, `{"type":"user","message":{"content":"filler"}}`)
		mt := now.Add(-time.Duration(i+2) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	matches, done, err := searched(t, e, "dupneedle")
	if err != nil {
		t.Fatal(err)
	}
	if done.Total != listLimit || len(matches) != 1 || matches[0]["id"] != dupID || matches[0]["item"] != nil {
		t.Fatalf("dedup dupneedle matches=%v done=%+v", matches, done)
	}
	if stale, _, err := searched(t, e, "staleword"); err != nil || len(stale) != 0 {
		t.Fatalf("stale duplicate leaked into older scan: %v %v", stale, err)
	}
}

func TestSearchCacheInvalidationAndConcurrency(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	for i := range listLimit {
		id := fmt.Sprintf("55555555-0000-0000-0000-%012d", i+1)
		p := e.root + "/-p/" + id + ".jsonl"
		writeLines(t, p, `{"type":"user","message":{"content":"filler"}}`)
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	oldID := "55555555-0000-0000-0001-000000000001"
	oldPath := e.root + "/-p/" + oldID + ".jsonl"
	writeLines(t, oldPath,
		`{"type":"user","message":{"content":"cached older prompt"}}`,
		`{"type":"custom-title","customTitle":"First Cached Title"}`,
	)
	mt := now.Add(-150 * time.Hour)
	_ = os.Chtimes(oldPath, mt, mt)

	if m, _, err := searched(t, e, "first cached"); err != nil || len(m) != 1 {
		t.Fatalf("initial search: %v %v", m, err)
	}

	// Same size/mtime should hit cache; changing size + mtime invalidates it.
	writeLines(t, oldPath,
		`{"type":"user","message":{"content":"cached older prompt"}}`,
		`{"type":"custom-title","customTitle":"Second Updated Title"}`,
	)
	mt2 := mt.Add(2 * time.Second)
	_ = os.Chtimes(oldPath, mt2, mt2)
	if m, _, err := searched(t, e, "second updated"); err != nil || len(m) != 1 {
		t.Fatalf("cache did not invalidate: %v %v", m, err)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, _, err := searched(t, e, "second updated")
			if err != nil || len(m) != 1 {
				t.Errorf("concurrent search: %v %v", m, err)
			}
		}()
	}
	wg.Wait()
}

func TestSearchOlderTitlesNotStarvedBySlowTopSession(t *testing.T) {
	e := testEnv(t)
	e.searchTime = 120 * time.Millisecond
	now := time.Now()

	fifoPath := e.root + "/-p/66666666-0000-0000-0000-000000000001.jsonl"
	if err := os.MkdirAll(e.root+"/-p", 0o755); err != nil {
		t.Fatal(err)
	}
	_, closed := endlessRecord(t, fifoPath)
	_ = os.Chtimes(fifoPath, now, now)

	for i := 1; i < listLimit; i++ {
		id := fmt.Sprintf("66666666-0000-0000-0001-%012d", i)
		p := e.root + "/-p/" + id + ".jsonl"
		writeLines(t, p, `{"type":"user","message":{"content":"filler"}}`)
		mt := now.Add(-time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	olderID := "66666666-0000-0000-0002-000000000001"
	olderPath := e.root + "/-p/" + olderID + ".jsonl"
	writeLines(t, olderPath,
		`{"type":"user","message":{"content":"old"}}`,
		`{"type":"custom-title","customTitle":"Unstarved Older Title"}`,
	)
	mtOld := now.Add(-200 * time.Hour)
	_ = os.Chtimes(olderPath, mtOld, mtOld)

	matches, done, err := searched(t, e, "unstarved older")
	if err != nil {
		t.Fatal(err)
	}
	receive(t, closed, "搜索超时后放开无限记录")
	if len(matches) != 1 || matches[0]["id"] != olderID || done.Complete {
		t.Fatalf("matches=%v done=%+v (expected unstarved older hit and incomplete top FIFO timeout)", matches, done)
	}
}

func TestSearchSummaryCacheHasReplyShortCircuit(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	for i := range listLimit {
		id := fmt.Sprintf("77777777-0000-0000-0000-%012d", i+1)
		p := e.root + "/-p/" + id + ".jsonl"
		writeLines(t, p, `{"type":"user","message":{"content":"filler"}}`)
		mt := now.Add(-time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	// 短记录：尾部就有回答，summaryCache.get 一次即标记 hasReply=true。
	shortID := "77777777-0000-0000-0001-000000000001"
	shortPath := e.root + "/-p/" + shortID + ".jsonl"
	writeLines(t, shortPath,
		`{"type":"user","timestamp":"2026-11-02T10:00:00Z","message":{"content":"short older session"}}`,
		`{"type":"assistant","timestamp":"2026-11-02T10:00:08Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}`,
		`{"type":"custom-title","customTitle":"Short Replied Title"}`,
	)
	_ = os.Chtimes(shortPath, now.Add(-200*time.Hour), now.Add(-200*time.Hour))

	// 长记录：回答落在头尾 64KB 之外，未命中时不补齐，命中后由 ensureReply 补齐并置 hasReply=true。
	longID := "77777777-0000-0000-0001-000000000002"
	longPath := e.root + "/-p/" + longID + ".jsonl"
	writeLines(t, longPath,
		`{"type":"user","timestamp":"2026-11-02T09:00:00Z","message":{"content":"long older session"}}`,
		`{"type":"assistant","timestamp":"2026-11-02T09:00:07Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}`,
		strings.Repeat(`{"type":"progress","data":"pad"}`+"\n", 2500)+`{"type":"custom-title","customTitle":"Long Replied Title"}`,
	)
	_ = os.Chtimes(longPath, now.Add(-201*time.Hour), now.Add(-201*time.Hour))

	// 先搜短记录，顺带扫过长记录（长记录未命中）：验证短记录直接 hasReply=true，长记录 hasReply=false。
	m1, _, err := searched(t, e, "short replied")
	if err != nil || len(m1) != 1 {
		t.Fatalf("short search = %v, %v", m1, err)
	}
	wantShortReplied := time.Date(2026, 11, 2, 10, 0, 8, 0, time.UTC).UnixMilli()
	if got := num(t, asObj(m1[0]["item"])["replied"]); got != wantShortReplied {
		t.Fatalf("short replied = %d, want %d", got, wantShortReplied)
	}
	e.summaries.mu.RLock()
	shortEntry := e.summaries.entries[shortPath]
	longEntryBefore := e.summaries.entries[longPath]
	e.summaries.mu.RUnlock()
	if !shortEntry.hasReply || shortEntry.s.replied != wantShortReplied {
		t.Fatalf("short cache entry = %+v, want hasReply=true replied=%d", shortEntry, wantShortReplied)
	}
	if longEntryBefore.hasReply {
		t.Fatalf("unmatched long cache entry should not have hasReply yet: %+v", longEntryBefore)
	}

	// 再搜长记录：命中后 ensureReply 补齐精确 replied 并缓存 hasReply=true。
	m2, _, err := searched(t, e, "long replied")
	if err != nil || len(m2) != 1 {
		t.Fatalf("long search = %v, %v", m2, err)
	}
	wantLongReplied := time.Date(2026, 11, 2, 9, 0, 7, 0, time.UTC).UnixMilli()
	if got := num(t, asObj(m2[0]["item"])["replied"]); got != wantLongReplied {
		t.Fatalf("long replied = %d, want %d", got, wantLongReplied)
	}
	e.summaries.mu.RLock()
	longEntryAfter := e.summaries.entries[longPath]
	e.summaries.mu.RUnlock()
	if !longEntryAfter.hasReply || longEntryAfter.s.replied != wantLongReplied {
		t.Fatalf("long cache entry after hit = %+v, want hasReply=true replied=%d", longEntryAfter, wantLongReplied)
	}
}

// searchSession 写一份 Claude Code 的会话记录：一句用户的话 text，修改时刻 mt。
func searchSession(t *testing.T, e *env, dir, id, text string, mt time.Time, extra ...string) string {
	t.Helper()
	p := e.root + "/" + dir + "/" + id + ".jsonl"
	writeLines(t, p, append([]string{fmt.Sprintf(`{"type":"user","message":{"content":%q}}`, text)}, extra...)...)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
	return p
}

// 侧栏里的最近会话先找：旧会话里标题命中的个数够到上限时，最近会话正文里的命中照样在。
func TestSearchRecentSessionsComeFirst(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	recentID := "77777777-0000-0000-0000-000000000001"
	searchSession(t, e, "-p", recentID, "the body says commonword here", now.Add(-time.Minute))
	for i := 1; i < listLimit; i++ {
		searchSession(t, e, "-p", fmt.Sprintf("77777777-0000-0000-0001-%012d", i), "filler", now.Add(-time.Duration(i+1)*time.Minute))
	}
	for i := range searchLimit + 5 {
		searchSession(t, e, "-p", fmt.Sprintf("77777777-0000-0000-0002-%012d", i), "old prompt", now.Add(-time.Duration(200+i)*time.Hour),
			fmt.Sprintf(`{"type":"custom-title","customTitle":"Commonword title %d"}`, i))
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
	if done.Matched != searchLimit || len(matches) != searchLimit || done.Complete {
		t.Fatalf("命中个数到上限就停：%d 个，done %+v", len(matches), done)
	}
}

// 「在不在侧栏里」和会话列表（listedFiles）用同一套：同一会话号有几份记录时列表少列了的会话，命中时带 item；
// 置顶了却不在最新 listLimit 个里的会话在列表里，正文照样找、命中不带 item。
func TestSearchUsesTheListedSessions(t *testing.T) {
	e := testEnv(t)
	now := time.Now()
	dupID := "88888888-0000-0000-0000-000000000001"
	searchSession(t, e, "-a", dupID, "dup copy a", now.Add(-time.Minute))
	searchSession(t, e, "-b", dupID, "dup copy b", now.Add(-2*time.Minute))
	for i := 1; i < listLimit-1; i++ {
		searchSession(t, e, "-p", fmt.Sprintf("88888888-0000-0000-0001-%012d", i), "filler", now.Add(-time.Duration(i+2)*time.Minute))
	}
	// 按会话算是第 listLimit 个，按记录份数算是第 listLimit+1 份：列表里没有它
	edgeID := "88888888-0000-0000-0002-000000000001"
	searchSession(t, e, "-p", edgeID, "edgeword in the first prompt", now.Add(-time.Duration(listLimit+5)*time.Minute))
	pinnedID := "88888888-0000-0000-0003-000000000001"
	searchSession(t, e, "-p", pinnedID, "pinned first prompt", now.Add(-300*time.Hour),
		`{"type":"assistant","message":{"content":[{"type":"text","text":"pinnedbodyword deep in the reply"}]}}`)
	if err := pinSessions(e, []string{pinnedID}, true); err != nil {
		t.Fatal(err)
	}

	listed := map[string]bool{}
	for _, p := range listedFiles(e, e.pinnedSessions()) {
		listed[sessionIDOfPath(p)] = true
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

// 旧 agy 会话的概要缓存只在它自己在共用摘要库里那一行变了时失效：别的会话在跑、库跟着变时照用缓存，
// 它自己的标题在库里改了时照样读到新的。
func TestAgySummaryCacheFollowsItsOwnSummaryRow(t *testing.T) {
	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Skip("CI 环境未安装 sqlite3，跳过 SQLite 集成测试")
		}
		t.Fatalf("本机缺少 sqlite3：%v", err)
	}
	e := testEnv(t)
	const idA, idB = "99999999-0000-4000-8000-00000000000a", "99999999-0000-4000-8000-00000000000b"
	pathA := agystore.TranscriptPath(e.agy, idA)
	mt := time.Now().Add(-300 * time.Hour)
	writeA := func(word string) {
		writeLines(t, pathA, `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-01T08:00:00Z","content":"<USER_REQUEST>\nhello `+word+`\n</USER_REQUEST>"}`)
		if err := os.Chtimes(pathA, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	writeA("alpha")
	db := filepath.Join(e.agy, "conversation_summaries.db")
	sql := func(stmt string) {
		t.Helper()
		if out, err := exec.Command(sqliteBin, db, stmt).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3：%v %s", err, out)
		}
	}
	sql(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text NOT NULL DEFAULT "", preview text NOT NULL DEFAULT "",
  step_count integer NOT NULL DEFAULT 0, last_modified_time datetime NOT NULL, workspace_uris text NOT NULL, status text NOT NULL DEFAULT "",
  parent_conversation_id text NOT NULL DEFAULT "", not_fully_idle numeric NOT NULL DEFAULT false, killed numeric NOT NULL DEFAULT false, last_user_input_time datetime NOT NULL);
INSERT INTO conversation_summaries (conversation_id, title, preview, step_count, last_modified_time, workspace_uris, status, parent_conversation_id, not_fully_idle, last_user_input_time) VALUES
  ('` + idA + `','First Title','',1,'2026-11-01 08:00:00+00:00','[]','CASCADE_RUN_STATUS_IDLE','',0,'2026-11-01 08:00:00+00:00'),
  ('` + idB + `','Busy','',1,'2026-11-01 09:00:00+00:00','[]','CASCADE_RUN_STATUS_RUNNING','',1,'2026-11-01 09:00:00+00:00');`)

	c := newSummaryCache()
	get := func() summary {
		t.Helper()
		s, ok := c.get(sortedSessionFiles([]string{pathA})[0], map[string]map[string]string{})
		if !ok {
			t.Fatal("概要读不出")
		}
		return s
	}
	if s := get(); s.title != "First Title" || !strings.Contains(s.preview, "alpha") {
		t.Fatalf("第一次：title %q preview %q", s.title, s.preview)
	}
	// 记录换了内容但大小、修改时刻都没变：缓存没失效时照旧给 alpha，借此看出有没有重新概要
	writeA("omega")
	sql(`UPDATE conversation_summaries SET step_count = 2, last_modified_time = '2026-11-01 09:30:00+00:00' WHERE conversation_id = '` + idB + `';`)
	if s := get(); !strings.Contains(s.preview, "alpha") {
		t.Fatalf("别的会话那一行变了，不该重新概要：preview %q", s.preview)
	}
	sql(`UPDATE conversation_summaries SET title = 'Second Title' WHERE conversation_id = '` + idA + `';`)
	if s := get(); s.title != "Second Title" {
		t.Fatalf("自己那一行变了应读到新标题：title %q", s.title)
	}
}

func TestSearchAppliesRewindCutAndAllowsToolResultInUserText(t *testing.T) {
	e := testEnv(t)
	rewoundID := "40000000-0000-0000-0000-000000000001"
	writeLines(t, e.root+"/-p/"+rewoundID+".jsonl",
		`{"type":"user","uuid":"u1","message":{"content":"keep this intro"}}`,
		`{"type":"user","uuid":"u2","message":{"content":"obsolete secretphrase"}}`,
		`{"type":"assistant","uuid":"a2","message":{"content":[{"type":"text","text":"reply to obsolete secretphrase"}]}}`,
		`{"type":"last-prompt","explicit":true,"rewound":true,"cutUuid":"u2","leafUuid":"u1"}`,
		`{"type":"user","uuid":"u3","message":{"content":"fresh replacement"}}`,
	)
	if matches, _, err := searched(t, e, "secretphrase"); err != nil || len(matches) != 0 {
		t.Fatalf("rewound text should not match: err=%v matches=%+v", err, matches)
	}
	if matches, _, err := searched(t, e, "replacement"); err != nil || len(matches) != 1 || matches[0]["id"] != rewoundID {
		t.Fatalf("post-rewind text should match: err=%v matches=%+v", err, matches)
	}

	userMentionsID := "40000000-0000-0000-0000-000000000002"
	writeLines(t, e.root+"/-p/"+userMentionsID+".jsonl",
		`{"type":"user","uuid":"u1","message":{"content":"please inspect \"tool_result\" parsing for alpha99"}}`,
	)
	if matches, _, err := searched(t, e, "alpha99"); err != nil || len(matches) != 1 || matches[0]["id"] != userMentionsID {
		t.Fatalf("user text mentioning tool_result should match: err=%v matches=%+v", err, matches)
	}
}
