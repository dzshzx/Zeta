package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestBadArgumentsPrintUsageAndExit1(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	bad := [][]string{
		{}, {"nope"}, {"list"}, {"history", "/x"}, {"session-start", "x"}, {"desk", "x", "/w"}, {"file-image"},
		{"ls", "rel"}, {"read", "/x", "-1"}, {"read", "/x", "１"}, {"serve", "x"}, {"core-takeover", "x"},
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
	file := e.root + "/-p/" + id + ".jsonl"
	writeFile(t, file, `{"type":"user","message":{"content":"hi"}}`) // 末尾没有换行
	title, err := renameSession(file, "  新\t标题 \"q\" \\ \x01  ")
	if err != nil || title != "新 标题 \"q\" \\ \x01" {
		t.Errorf("title %q, err %v", title, err)
	}
	data, _ := os.ReadFile(file)
	want := `{"type":"user","message":{"content":"hi"}}` + "\n" +
		`{"type":"custom-title","customTitle":"新 标题 \"q\" \\ \u0001","sessionId":"` + id + `"}` + "\n"
	if string(data) != want {
		t.Errorf("file:\n%s\nwant:\n%s", data, want)
	}
	if _, err := renameSession(file, " \n "); err == nil {
		t.Error("empty title accepted")
	}
	list := lookupSessions(e, []string{id})
	if len(list) != 1 || list[0]["title"] != "新 标题 \"q\" \\ \x01" {
		t.Errorf("lookup after rename %v", list)
	}
}

func TestDeleteRemovesSessionDirWithoutFollowingLinks(t *testing.T) {
	e := testEnv(t)
	outside := t.TempDir()
	writeFile(t, outside+"/precious", "keep")
	id := "88888888-8888-8888-8888-888888888888"
	file := e.root + "/-p/" + id + ".jsonl"
	writeLines(t, file, `{"type":"user","message":{"content":"x"}}`)
	writeFile(t, e.root+"/-p/"+id+"/subagents/agent-a.jsonl", "{}")
	if err := os.Symlink(outside, e.root+"/-p/"+id+"/escape"); err != nil {
		t.Fatal(err)
	}
	withDir, err := deleteRecord(e, file)
	if err != nil {
		t.Fatal(err)
	}
	without, err := deleteRecord(e, e.root+"/-p/99999999-9999-9999-9999-999999999999.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if !withDir.Dir || without.Dir || lexists(file) || lexists(e.root+"/-p/"+id) {
		t.Errorf("delete %+v %+v", withDir, without)
	}
	if _, err := os.Stat(outside + "/precious"); err != nil {
		t.Error("deleted through a symlink")
	}
}

func TestArchiveKeepsOnlyExistingSessions(t *testing.T) {
	e := testEnv(t)
	a, b := "aaaaaaaa-0000-0000-0000-000000000000", "bbbbbbbb-0000-0000-0000-000000000000"
	writeLines(t, e.root+"/-p/"+a+".jsonl", `{}`)
	writeFile(t, e.archive, "stale-id\n  "+a+"  \n")
	if err := archiveSessions(e, []string{b}, true); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(e.archive); string(data) != a+"\n"+b+"\n" {
		t.Errorf("archive file %q", data)
	}
	// 取消归档时顺手清掉记录已经不在的（b 没有记录文件）
	if err := archiveSessions(e, []string{a}, false); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(e.archive); string(data) != "" {
		t.Errorf("after unarchive %q", data)
	}
}

// 几处同时改归档（核心里几个客户端）一个一个来，谁归档的都不丢。
func TestArchiveConcurrentWritersKeepAll(t *testing.T) {
	e := testEnv(t)
	var ids []string
	for i := range 20 {
		id := fmt.Sprintf("%08d-0000-0000-0000-000000000000", i)
		writeLines(t, e.root+"/-p/"+id+".jsonl", `{}`)
		ids = append(ids, id)
	}
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() {
			if err := archiveSessions(e, []string{id}, true); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := e.archivedSessions(); len(got) != len(ids) {
		t.Fatalf("归档了 %d 个，文件里只有 %d 个", len(ids), len(got))
	}
}
