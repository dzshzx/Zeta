package codexstore

import (
	"database/sql"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

const testUnavailableBase64 = "iVBORw0KGgoAAAANSUhEUgAAAHgAAAAYAQAAAAAZ6wQlAAAAiElEQVR42r2QKw7CQBiEv/2rScDVsSeAHoEbcBdM7QbB4zYcoQ5biaxAYBqWYEjIMojyPACMmsk3YjJOfMn4d749nJrYfHL37K/3K18Ox9s0SwGD0eVYMw1RPU0wIMczXxYZHWdHJIXNlazCgD4xOrxBlw+DwmtRt+dTBZJU6iUDyN/73I//uQNz3zV8D3vRdAAAAABJRU5ErkJggg=="
const testUnavailableDataURL = "data:image/png;base64," + testUnavailableBase64

func createRolloutImagesDB(t *testing.T, codexDir string) *sql.DB {
	t.Helper()
	dir := filepath.Join(codexDir, "rollout-images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "images_1.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schema := `
PRAGMA auto_vacuum = FULL;
CREATE TABLE IF NOT EXISTS images (
    digest TEXT PRIMARY KEY NOT NULL,
    bytes BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS image_owners (
    thread_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    digest TEXT NOT NULL REFERENCES images(digest),
    PRIMARY KEY (thread_id, session_id, digest)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS image_owners_by_digest ON image_owners(digest);
CREATE TRIGGER IF NOT EXISTS delete_unowned_image AFTER DELETE ON image_owners
WHEN NOT EXISTS (SELECT 1 FROM image_owners WHERE digest = OLD.digest)
BEGIN
    DELETE FROM images WHERE digest = OLD.digest;
END;`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return db
}

func insertRolloutImage(t *testing.T, db *sql.DB, threadID, sessionID, digest string, payload []byte) {
	t.Helper()
	if _, err := db.Exec(`INSERT OR IGNORE INTO images(digest, bytes) VALUES(?, ?)`, digest, payload); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO image_owners(thread_id, session_id, digest) VALUES(?, ?, ?)`, threadID, sessionID, digest); err != nil {
		t.Fatal(err)
	}
}

func TestReadSessionImageHydratesExternalizedBlobs(t *testing.T) {
	codexDir := filepath.Join(t.TempDir(), ".codex")
	sid := testSID1
	sessID := "019c8e12-9999-7000-8000-000000000001"
	otherSID := testSID2

	dUser := strings.Repeat("a", 64)
	dSecond := strings.Repeat("b", 64)
	dGen := strings.Repeat("c", 64)
	dOther := strings.Repeat("d", 64)
	dMissing := strings.Repeat("e", 64)

	rawUser := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	rawSecond := []byte{0xff, 0xd8, 0xff, 0xe0, 9, 8, 7, 6}
	rawGen := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 5, 6, 7, 8}
	rawOther := []byte("secret-other-session-image")

	db := createRolloutImagesDB(t, codexDir)
	insertRolloutImage(t, db, sid, sessID, dUser, rawUser)
	insertRolloutImage(t, db, sid, sessID, dSecond, rawSecond)
	insertRolloutImage(t, db, sid, sessID, dGen, rawGen)
	insertRolloutImage(t, db, otherSID, otherSID, dOther, rawOther)
	db.Close()

	path := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T01-00-00-"+sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-23T01:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sessID + `","cwd":"/repo","cli_version":"0.180.0","history_mode":"paginated"}}`,
		// line 1: user message with externalized PNG
		`{"ordinal":1,"timestamp":"2026-12-23T01:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"` + testUnavailableDataURL + `"}]},"images":[{"pointer":"/payload/content/0/image_url","digest":"` + dUser + `","prefix":"data:image/png;base64,","dimensions":[100,80]}]}`,
		// line 2: imageGeneration with bare base64 prefix=""
		`{"ordinal":2,"timestamp":"2026-12-23T01:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"ImageGeneration","id":"ig-1","status":"completed","result":"` + testUnavailableBase64 + `"}},"images":[{"pointer":"/payload/item/result","digest":"` + dGen + `","prefix":""}]}`,
		// line 3: multi-image where index 0 is missing and index 1 is valid JPEG (index alignment preserved)
		`{"ordinal":3,"timestamp":"2026-12-23T01:00:03Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"` + testUnavailableDataURL + `"},{"type":"input_image","image_url":"` + testUnavailableDataURL + `"}]},"images":[{"pointer":"/payload/content/0/image_url","digest":"` + dMissing + `","prefix":"data:image/png;base64,"},{"pointer":"/payload/content/1/image_url","digest":"` + dSecond + `","prefix":"data:image/jpeg;base64,"}]}`,
		// line 4: unauthorized cross-session digest must be rejected (not leaked, not placeholder)
		`{"ordinal":4,"timestamp":"2026-12-23T01:00:04Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"` + testUnavailableDataURL + `"}]},"images":[{"pointer":"/payload/content/0/image_url","digest":"` + dOther + `","prefix":"data:image/png;base64,"}]}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. User message image hydrated from SQLite
	mt, data, err := ReadSessionImage(path, "1.0")
	if err != nil || mt != "image/png" || data != base64.StdEncoding.EncodeToString(rawUser) {
		t.Fatalf("line 1.0 = (%q, %q, %v), want image/png real bytes", mt, data, err)
	}

	// 2. Generated image hydrated from SQLite
	mt, data, err = ReadSessionImage(path, "2.0")
	if err != nil || mt != "image/png" || data != base64.StdEncoding.EncodeToString(rawGen) {
		t.Fatalf("line 2.0 = (%q, %q, %v), want image/png real bytes", mt, data, err)
	}

	// 3. Missing blob fails instead of returning placeholder; sibling index 1 still resolves
	if _, _, err := ReadSessionImage(path, "3.0"); err == nil {
		t.Fatal("line 3.0 missing blob should return error, not placeholder")
	}
	mt, data, err = ReadSessionImage(path, "3.1")
	if err != nil || mt != "image/jpeg" || data != base64.StdEncoding.EncodeToString(rawSecond) {
		t.Fatalf("line 3.1 = (%q, %q, %v), want image/jpeg real bytes", mt, data, err)
	}

	// 4. Unauthorized digest owned by another thread must fail
	if _, _, err := ReadSessionImage(path, "4.0"); err == nil {
		t.Fatal("line 4.0 unowned digest must be rejected")
	}
}

func TestDeleteSessionCleansRolloutImageOwners(t *testing.T) {
	codexDir := filepath.Join(t.TempDir(), ".codex")
	sid1 := testSID1
	sid2 := testSID2
	dOnly1 := strings.Repeat("1", 64)
	dShared := strings.Repeat("2", 64)

	db := createRolloutImagesDB(t, codexDir)
	insertRolloutImage(t, db, sid1, sid1, dOnly1, []byte("only-1"))
	insertRolloutImage(t, db, sid1, sid1, dShared, []byte("shared"))
	insertRolloutImage(t, db, sid2, sid2, dShared, []byte("shared"))
	db.Close()

	p1 := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T01-00-00-"+sid1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, []byte(`{"ordinal":0,"timestamp":"2026-12-23T01:00:00Z","type":"session_meta","payload":{"id":"`+sid1+`","session_id":"`+sid1+`"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if had, err := Delete(codexDir, sid1); err != nil || !had {
		t.Fatalf("Delete(%s) = (%v, %v)", sid1, had, err)
	}

	checkDB, err := sql.Open("sqlite", filepath.Join(codexDir, "rollout-images", "images_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()

	var cnt int
	if err := checkDB.QueryRow(`SELECT COUNT(*) FROM images WHERE digest = ?`, dOnly1).Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("exclusive image should be reclaimed by trigger: count=%d err=%v", cnt, err)
	}
	if err := checkDB.QueryRow(`SELECT COUNT(*) FROM images WHERE digest = ?`, dShared).Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("shared image still owned by sid2 must remain: count=%d err=%v", cnt, err)
	}
}

func TestRolloutImageDBRefusesSymlinkAndInvalidMetadata(t *testing.T) {
	outside := t.TempDir()
	db := createRolloutImagesDB(t, outside)
	d := strings.Repeat("f", 64)
	insertRolloutImage(t, db, testSID1, testSID1, d, []byte("secret"))
	db.Close()

	codexDir := filepath.Join(t.TempDir(), ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "rollout-images"), filepath.Join(codexDir, "rollout-images")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T01-00-00-"+testSID1+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-23T01:00:00Z","type":"session_meta","payload":{"id":"` + testSID1 + `","session_id":"` + testSID1 + `"}}`,
		`{"ordinal":1,"timestamp":"2026-12-23T01:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"` + testUnavailableDataURL + `"}]},"images":[{"pointer":"/payload/content/0/image_url","digest":"` + d + `","prefix":"data:image/png;base64,"}]}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadSessionImage(path, "1.0"); err == nil {
		t.Fatal("symlink rollout-images directory must be refused")
	}
}

func TestSummarizeTimelineAndSearchDeliveredPrompts(t *testing.T) {
	codexDir := filepath.Join(t.TempDir(), ".codex")
	sid := testSID1
	path := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T02-00-00-"+sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	cronOut := "Automation: Daily check\\nAutomation ID: a1\\nAutomation memory: /private/mem.md\\nLast run: 2026-12-22\\n\\n检查线上告警并汇总"
	lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-23T02:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","cwd":"/repo","cli_version":"0.180.0","history_mode":"paginated"}}`,
		// steer 委派不能成为会话开篇摘要
		`{"ordinal":1,"timestamp":"2026-12-23T02:00:01Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FunctionCallOutput","id":"f0","name":"send_message_to_thread","namespace":"codex_app","kind":"delegation","is_steer":true,"output":"这是中途插话"}}}`,
		// 真正的定时任务开篇提示
		`{"ordinal":2,"timestamp":"2026-12-23T02:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FunctionCallOutput","id":"f1","name":"automation_run","namespace":"agent","kind":"automation","output":"` + cronOut + `"}}}`,
		// 普通 toolResult 不得当用户消息或摘要
		`{"ordinal":3,"timestamp":"2026-12-23T02:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FunctionCallOutput","id":"f2","name":"create_thread","namespace":"codex_app","kind":"toolResult","output":"ignored tool result"}}}`,
		`{"ordinal":4,"timestamp":"2026-12-23T02:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"今日无告警"}]}}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sum, ok, err := Summarize(codexDir, path)
	if err != nil || !ok {
		t.Fatalf("Summarize = (%+v, %v, %v)", sum, ok, err)
	}
	if sum.Preview != "检查线上告警并汇总" {
		t.Fatalf("Preview = %q, want %q", sum.Preview, "检查线上告警并汇总")
	}

	tl, err := ReadTimeline(path)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	var userTexts []string
	for _, ev := range tl.Events {
		if ev.Type == "user" && ev.Message != nil {
			userTexts = append(userTexts, ev.Message.Content.Flatten())
		}
	}
	if len(userTexts) != 2 || userTexts[0] != "这是中途插话" || userTexts[1] != "检查线上告警并汇总" {
		t.Fatalf("timeline user messages = %q, want [这是中途插话 检查线上告警并汇总]", userTexts)
	}

	role, snippet, found := SearchTranscript(t.Context(), path, "线上告警")
	if !found || role != "user" || !strings.Contains(snippet, "线上告警") {
		t.Fatalf("SearchTranscript = (%q, %q, %v)", role, snippet, found)
	}
}

func TestDeleteSubagentPreservesParentSharedSessionImages(t *testing.T) {
	codexDir := filepath.Join(t.TempDir(), ".codex")
	parentID := testSID1
	childID := testSID2
	dParent := strings.Repeat("3", 64)
	dChild := strings.Repeat("4", 64)

	db := createRolloutImagesDB(t, codexDir)
	insertRolloutImage(t, db, parentID, parentID, dParent, []byte("parent-img"))
	insertRolloutImage(t, db, childID, parentID, dChild, []byte("child-img"))
	db.Close()

	childPath := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T01-00-00-"+childID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(childPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childPath, []byte(`{"ordinal":0,"timestamp":"2026-12-23T01:00:00Z","type":"session_meta","payload":{"id":"`+childID+`","session_id":"`+parentID+`"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if had, err := Delete(codexDir, childID); err != nil || !had {
		t.Fatalf("Delete(child) = (%v, %v)", had, err)
	}

	checkDB, err := sql.Open("sqlite", filepath.Join(codexDir, "rollout-images", "images_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()

	var cnt int
	if err := checkDB.QueryRow(`SELECT COUNT(*) FROM images WHERE digest = ?`, dChild).Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("child exclusive image should be deleted: count=%d err=%v", cnt, err)
	}
	if err := checkDB.QueryRow(`SELECT COUNT(*) FROM images WHERE digest = ?`, dParent).Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("parent image sharing session_id must NOT be deleted: count=%d err=%v", cnt, err)
	}

	// 反过来删除父线程时也不得误删共享同一 session_id 的存活子线程图片。
	insertRolloutImage(t, checkDB, childID, parentID, dChild, []byte("child-img-2"))
	parentPath := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T01-00-01-"+parentID+".jsonl")
	if err := os.WriteFile(parentPath, []byte(`{"ordinal":0,"timestamp":"2026-12-23T01:00:01Z","type":"session_meta","payload":{"id":"`+parentID+`","session_id":"`+parentID+`"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if had, err := Delete(codexDir, parentID); err != nil || !had {
		t.Fatalf("Delete(parent) = (%v, %v)", had, err)
	}
	if err := checkDB.QueryRow(`SELECT COUNT(*) FROM images WHERE digest = ?`, dParent).Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("parent image should be deleted: count=%d err=%v", cnt, err)
	}
	if err := checkDB.QueryRow(`SELECT COUNT(*) FROM images WHERE digest = ?`, dChild).Scan(&cnt); err != nil || cnt != 1 {
		t.Fatalf("live child image sharing parent session_id must remain: count=%d err=%v", cnt, err)
	}
}

func TestRolloutImagePointerRejectsNonCanonicalArrayIndices(t *testing.T) {
	codexDir := filepath.Join(t.TempDir(), ".codex")
	sid := testSID1
	dValid := strings.Repeat("a", 64)
	dMissing := strings.Repeat("b", 64)
	rawImg := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 7, 7, 7, 7}

	db := createRolloutImagesDB(t, codexDir)
	insertRolloutImage(t, db, sid, sid, dValid, rawImg)
	db.Close()

	path := filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-2026-12-23T01-00-00-"+sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`{"ordinal":0,"timestamp":"2026-12-23T01:00:00Z","type":"session_meta","payload":{"id":"` + sid + `","session_id":"` + sid + `"}}`,
		// 后续非规范指针 /00 与 /+0 不得绕过 seenPtr 覆盖已水合的 0 号图片
		`{"ordinal":1,"timestamp":"2026-12-23T01:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"` + testUnavailableDataURL + `"}]},"images":[{"pointer":"/payload/content/0/image_url","digest":"` + dValid + `","prefix":"data:image/png;base64,"},{"pointer":"/payload/content/00/image_url","digest":"` + dMissing + `","prefix":"data:image/png;base64,"},{"pointer":"/payload/content/+0/image_url","digest":"` + dMissing + `","prefix":"data:image/png;base64,"}]}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mt, data, err := ReadSessionImage(path, "1.0")
	if err != nil || mt != "image/png" || data != base64.StdEncoding.EncodeToString(rawImg) {
		t.Fatalf("non-canonical alias corrupted hydrated image: (%q, %q, %v)", mt, data, err)
	}
}

func TestDeleteRolloutImageOwnersDoesNotCreateMissingDB(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rollout-images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	missingDB := filepath.Join(dir, "images_1.sqlite")
	deleteRolloutImageOwners(missingDB, []string{testSID1})
	if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
		t.Fatalf("deleteRolloutImageOwners 不得在库文件已缺失时新建空库: err=%v", err)
	}
}

func TestThreadEventRecognizesDeliveredPrompts(t *testing.T) {
	cronOut := "Automation: Daily\\nAutomation ID: a1\\nAutomation memory: /mem.md\\nLast run: 2026-12-22\\n\\n检查定时任务"
	autoLine := []byte(`{"ordinal":1,"timestamp":"2026-12-23T02:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FunctionCallOutput","id":"f1","name":"automation_run","namespace":"agent","kind":"automation","output":"` + cronOut + `"}}}`)
	if ev := ThreadEvent(autoLine); !ev.User || ev.At == 0 {
		t.Fatalf("automation FunctionCallOutput 应触发 UserEvent: %+v", ev)
	}
	delegLine := []byte(`{"ordinal":2,"timestamp":"2026-12-23T02:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"functionCallOutput","id":"f2","name":"create_thread","namespace":"codex_app","kind":"delegation","output":"<codex_delegation><source_thread_id>t0</source_thread_id><input>查日志</input></codex_delegation>"}}}`)
	if ev := ThreadEvent(delegLine); !ev.User || ev.At == 0 {
		t.Fatalf("delegation functionCallOutput 应触发 UserEvent: %+v", ev)
	}
	toolLine := []byte(`{"ordinal":3,"timestamp":"2026-12-23T02:00:04Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FunctionCallOutput","id":"f3","name":"create_thread","namespace":"codex_app","kind":"toolResult","output":"ignored"}}}`)
	if ev := ThreadEvent(toolLine); ev.User || ev.At != 0 {
		t.Fatalf("普通 toolResult 不得触发 ThreadEvent: %+v", ev)
	}
}
