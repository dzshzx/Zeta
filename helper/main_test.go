package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestFileAssetWritesOnlyOriginalBytes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	data := []byte{'x', 0, 0xff, '\n'}
	path := dir + "/图 1.png"
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"file-asset", dir + "/index.html", path}, &stdout, &stderr); code != 0 || !bytes.Equal(stdout.Bytes(), data) || stderr.Len() != 0 {
		t.Fatalf("资源输出异常：退出码 %d，标准输出 %x，错误 %q", code, stdout.Bytes(), stderr.String())
	}
}

func TestFileAssetFailureCodes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if err := os.Symlink("../outside.css", dir+"/linked.css"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/file", []byte("body"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"missing.css":    "missing",
		"file/style.css": "missing",
		"linked.css":     "denied",
		"../outside.css": "denied",
	} {
		var out, stderr bytes.Buffer
		code := run([]string{"file-asset", dir + "/index.html", dir + "/" + name}, &out, &stderr)
		if code == 0 || out.Len() != 0 || strings.TrimSpace(stderr.String()) != want {
			t.Errorf("资源 %q，退出码 %d，输出 %d 字节，错误 %q", name, code, out.Len(), stderr.String())
		}
	}
}

func TestArchiveEntrySubcommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	archive := dir + "/pkg.zip"
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("a/hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("hello archive"))
	_ = zw.Close()
	_ = f.Close()

	var stdout, stderr bytes.Buffer
	if code := run([]string{"archive-entry", archive, "a/hello.txt"}, &stdout, &stderr); code != 0 || stdout.String() != "hello archive" || stderr.Len() != 0 {
		t.Fatalf("archive-entry ok: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"archive-entry", archive, "a/hello.txt", "4"}, &stdout, &stderr); code == 0 || strings.TrimSpace(stderr.String()) != "too_large" {
		t.Fatalf("archive-entry too_large: code=%d stderr=%q", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"archive-entry", archive, "missing.txt"}, &stdout, &stderr); code == 0 || strings.TrimSpace(stderr.String()) != "missing" {
		t.Fatalf("archive-entry missing: code=%d stderr=%q", code, stderr.String())
	}
}

func TestBadArgumentsPrintUsageAndExit1(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	bad := [][]string{
		{}, {"nope"}, {"list"}, {"history", "/x"}, {"session-start", "x"}, {"file-asset", "/x"}, {"archive-entry", "/x"}, {"archive-entry", "/x", "a", "bad"}, {"archive-entry", "/x", "a", "0"}, {"archive-entry", "/x", "a", "-1"}, {"serve", "x"},
	}
	for _, args := range bad {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 1 || !strings.HasPrefix(stderr.String(), "usage: session-start |") || stdout.Len() != 0 {
			t.Errorf("%q: exit %d, stderr %q, stdout %q", args, code, stderr.String(), stdout.String())
		}
	}
}

func TestRenameAppendsCompactCustomTitle(t *testing.T) {
	e := testEnv(t)
	id := "77777777-7777-7777-7777-777777777777"
	file := e.Root + "/-p/" + id + ".jsonl"
	writeFile(t, file, `{"type":"user","message":{"content":"hi"}}`)
	title, err := harness.RenameSession(file, "  新\t标题 \"q\" \\ \x01  ")
	if err != nil || title != "新 标题 \"q\" \\ \x01" {
		t.Errorf("title %q, err %v", title, err)
	}
	data, _ := os.ReadFile(file)
	want := `{"type":"user","message":{"content":"hi"}}` + "\n" +
		`{"type":"custom-title","customTitle":"新 标题 \"q\" \\ \u0001","sessionId":"` + id + `"}` + "\n"
	if string(data) != want {
		t.Errorf("file:\n%s\nwant:\n%s", data, want)
	}
	if _, err := harness.RenameSession(file, " \n "); err == nil {
		t.Error("empty title accepted")
	}
	list := sessions.LookupSessions(e, []string{id})
	if len(list) != 1 || list[0]["title"] != "新 标题 \"q\" \\ \x01" {
		t.Errorf("lookup after rename %v", list)
	}
}

func TestDeleteRemovesSessionDirWithoutFollowingLinks(t *testing.T) {
	e := testEnv(t)
	outside := t.TempDir()
	writeFile(t, outside+"/precious", "keep")
	id := "88888888-8888-8888-8888-888888888888"
	file := e.Root + "/-p/" + id + ".jsonl"
	writeLines(t, file, `{"type":"user","message":{"content":"x"}}`)
	writeFile(t, e.Root+"/-p/"+id+"/subagents/agent-a.jsonl", "{}")
	if err := os.Symlink(outside, e.Root+"/-p/"+id+"/escape"); err != nil {
		t.Fatal(err)
	}
	withDir, err := harness.DeleteRecord(e, file)
	if err != nil {
		t.Fatal(err)
	}
	without, err := harness.DeleteRecord(e, e.Root+"/-p/99999999-9999-9999-9999-999999999999.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if !withDir.Dir || without.Dir || lexists(file) || lexists(e.Root+"/-p/"+id) {
		t.Errorf("delete %+v %+v", withDir, without)
	}
	if _, err := os.Stat(outside + "/precious"); err != nil {
		t.Error("deleted through a symlink")
	}
}

func TestArchiveKeepsOnlyExistingSessions(t *testing.T) {
	e := testEnv(t)
	a, b := "aaaaaaaa-0000-0000-0000-000000000000", "bbbbbbbb-0000-0000-0000-000000000000"
	writeLines(t, e.Root+"/-p/"+a+".jsonl", `{}`)
	writeFile(t, e.Archive, "stale-id\n  "+a+"  \n")
	if err := sessions.ArchiveSessions(e, []string{b}, true); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(e.Archive); string(data) != a+"\n"+b+"\n" {
		t.Errorf("archive file %q", data)
	}
	if err := sessions.ArchiveSessions(e, []string{a}, false); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(e.Archive); string(data) != "" {
		t.Errorf("after unarchive %q", data)
	}
}

func TestArchiveConcurrentWritersKeepAll(t *testing.T) {
	e := testEnv(t)
	var ids []string
	for i := range 20 {
		id := fmt.Sprintf("%08d-0000-0000-0000-000000000000", i)
		writeLines(t, e.Root+"/-p/"+id+".jsonl", `{}`)
		ids = append(ids, id)
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			if err := sessions.ArchiveSessions(e, []string{id}, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := sessions.ArchivedSessions(e); len(got) != len(ids) {
		t.Fatalf("归档了 %d 个，文件里只有 %d 个", len(ids), len(got))
	}
}

func TestMainSubcommandsUsageSwitchAndSessionStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGENT_USAGE_DATA_DIR", home+"/usage-data")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"usage", "version"}, &stdout, &stderr); code != 0 || stdout.Len() == 0 || stderr.Len() != 0 {
		t.Fatalf("usage version: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"switch", "--json"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), `"codex"`) || stderr.Len() != 0 {
		t.Fatalf("switch --json: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	e := harness.NewEnvAt(home, "zeta")
	writeFile(t, home+"/.codex/auth.json", `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-codex-s","access_token":"tok-1"}}`)
	writeFile(t, home+"/.gemini/antigravity-cli/antigravity-oauth-token", `{"id_token_email":"u@agy.example","access_token":"tok-2"}`)

	for _, tc := range []struct {
		name  string
		tool  string
		field string
	}{
		{"claude", acctlog.ToolClaude, "session_id"},
		{"codex", acctlog.ToolCodex, "thread_id"},
		{"agy", acctlog.ToolAgy, "conversationId"},
	} {
		t.Run("session_start_"+tc.name, func(t *testing.T) {
			_, _, done := hosted(t, e, "zeta", handoffID, turnDone...)
			for _, src := range []string{"startup", "clear", "compact"} {
				stdout.Reset()
				stderr.Reset()
				payload := fmt.Sprintf(`{%q:%q,"source":%q}`, tc.field, handoffID, src)
				if code := runWithIO([]string{"session-start"}, strings.NewReader(payload), &stdout, &stderr); code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
					t.Fatalf("%s/%s: code=%d stdout=%q stderr=%q", tc.name, src, code, stdout.String(), stderr.String())
				}
				if !stillUp(done) {
					t.Fatalf("%s/%s 不应释放 Zeta 托管进程", tc.name, src)
				}
			}
			stdout.Reset()
			stderr.Reset()
			resumePayload := fmt.Sprintf(`{%q:%q,"source":"resume"}`, tc.field, handoffID)
			if code := runWithIO([]string{"session-start"}, strings.NewReader(resumePayload), &stdout, &stderr); code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
				t.Fatalf("%s/resume: code=%d stdout=%q stderr=%q", tc.name, code, stdout.String(), stderr.String())
			}
			if !exited(done) {
				t.Fatalf("%s/resume 应释放空闲的 Zeta 托管进程", tc.name)
			}
		})
	}

	entries, bad, err := acctlog.ReadSessions(home+"/usage-data", "")
	if err != nil || bad != 0 || len(entries) != 12 {
		t.Fatalf("三家工具各 4 种 source 应登记 12 条：got %d (bad=%d err=%v)", len(entries), bad, err)
	}

	blocker := home + "/not-a-dir"
	writeFile(t, blocker, "x")
	t.Setenv("AGENT_USAGE_DATA_DIR", blocker)
	stdout.Reset()
	stderr.Reset()
	if code := runWithIO([]string{"session-start"}, strings.NewReader(`{"session_id":"`+handoffID+`","source":"startup"}`), &stdout, &stderr); code != 0 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "zeta-helper session-start:") {
		t.Fatalf("登记失败行为不符：code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}
