package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
)

// 核心上做完就答的方法（oneshots.go、endelsewhere.go）：经 serve 发到核心。

func startOneShots(t *testing.T) (*env, *serveClient) {
	t.Helper()
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	return e, startServe(t, e, testIdle)
}

// result 是 ok 给的 result（一个对象）。
func result(c *serveClient, method, params string) obj {
	c.t.Helper()
	return asObj(c.ok(method, params))
}

// refused 发请求，要它出错，给出 code。
func refused(c *serveClient, method, params string) string {
	c.t.Helper()
	r := c.call(method, params)
	if r["ok"] != false || r["error"] == "" {
		c.t.Fatalf("%s %s 该出错：%v", method, params, r)
	}
	return asString(r["code"])
}

func quoted(s string) string { return strconv.Quote(s) }

func TestStorageMethodsOverServe(t *testing.T) {
	e, c := startOneShots(t)
	outside := t.TempDir()
	writeFile(t, outside+"/x.jsonl", "{}\n")
	if err := os.MkdirAll(e.Root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, e.Root+"/escape"); err != nil {
		t.Fatal(err)
	}
	writeSession(t, e, sessionA, "你好")
	writeFile(t, e.Claude+"/settings.json", `{"cleanupPeriodDays": 7}`)
	debug := e.Claude + "/debug/dddddddd-dddd-dddd-dddd-dddddddddddd.txt"
	writeFile(t, debug, strings.Repeat("d", 5000))
	age(t, debug, 2*time.Hour)
	keep := `"keep":["` + sessionA + `"]`

	report := result(c, "storage.scan", keep)
	var keys []string
	for _, k := range asList(report["kinds"]) {
		keys = append(keys, asString(asObj(k)["key"]))
	}
	plans := storage.AllPlans(harness.StorageProviders())
	if len(keys) != len(plans) || keys[0] != plans[0].Key || num(t, report["cleanupPeriodDays"]) != 7 {
		t.Fatalf("scan %v", report)
	}
	projects := asList(report["projects"])
	if len(projects) != 1 || asObj(projects[0])["dir"] != "-w" || asObj(projects[0])["cwd"] != "/w" || num(t, asObj(projects[0])["sessions"]) != 1 {
		t.Fatalf("projects %v", projects)
	}
	usage := result(c, "storage.sessions", `"project":"-w",`+keep)
	sessions := asList(usage["sessions"])
	if len(sessions) != 1 || asObj(sessions[0])["id"] != sessionA || asObj(sessions[0])["live"] != true {
		t.Fatalf("storage.sessions %v", usage)
	}
	cleaned := result(c, "storage.clean", `"kind":"claude-debug"`)
	if cleaned["key"] != "claude-debug" || num(t, cleaned["removed"]) != 1 || cleaned["busy"] != nil {
		t.Fatalf("clean %v", cleaned)
	}
	if _, err := os.Stat(debug); !os.IsNotExist(err) {
		t.Fatalf("没删掉：%v", err)
	}
	refused(c, "storage.clean", `"kind":"apt"`)
	refused(c, "storage.clean", `"kind":"nope"`)
	refused(c, "storage.clean", `"kind":"tmp","keep":["../x"]`)
	refused(c, "storage.sessions", `"project":".."`)
	refused(c, "storage.sessions", `"project":"../../`+filepath.Base(outside)+`"`)
	refused(c, "storage.sessions", `"project":"escape"`)
	refused(c, "storage.scan", `"keep":["x y"]`)
	refused(c, "storage.scan", `"keep":["$(id)"]`)
	if _, err := os.Stat(outside + "/x.jsonl"); err != nil {
		t.Fatalf("外部文件不应受影响：%v", err)
	}
}

func TestFileMethodsOverServe(t *testing.T) {
	_, c := startOneShots(t)
	dir := t.TempDir()
	writeFile(t, dir+"/b.txt", "你好\n")
	writeFile(t, dir+"/sub/x", "x")
	if err := os.Symlink(dir+"/gone", dir+"/broken"); err != nil {
		t.Fatal(err)
	}
	l := result(c, "files.ls", `"path":`+quoted(dir+"/sub/.."))
	var names []string
	for _, it := range asList(l["entries"]) {
		names = append(names, asString(asObj(it)["name"]))
	}
	if l["path"] != dir || num(t, l["total"]) != 3 || !slices.Equal(names, []string{"sub", "b.txt", "broken"}) {
		t.Fatalf("ls %v", l)
	}
	if broken := asObj(asList(l["entries"])[2]); broken["kind"] != "link" || broken["broken"] != true {
		t.Fatalf("断了的链接 %v", broken)
	}
	if code := refused(c, "files.ls", `"path":`+quoted(dir+"/missing")); code != "missing" {
		t.Fatalf("ls missing：code %q", code)
	}
	if code := refused(c, "files.ls", `"path":`+quoted(dir+"/b.txt")); code != "not_dir" {
		t.Fatalf("ls 文件：code %q", code)
	}
	refused(c, "files.ls", `"path":"relative"`)

	if got := result(c, "files.read", `"path":`+quoted(dir+"/b.txt")); got["text"] != "你好\n" || num(t, got["size"]) != 7 || got["truncated"] != false {
		t.Fatalf("read %v", got)
	}
	if got := result(c, "files.read", `"path":`+quoted(dir+"/b.txt")+`,"bytes":3`); got["text"] != "你" || got["truncated"] != true {
		t.Fatalf("read 前 3 字节 %v", got)
	}
	if code := refused(c, "files.read", `"path":`+quoted(dir+"/sub")); code != "not_file" {
		t.Fatalf("read 目录：code %q", code)
	}
	if code := refused(c, "files.read", `"path":`+quoted(dir+"/missing")); code != "missing" {
		t.Fatalf("read missing：code %q", code)
	}

	png := []byte("\x89PNG\r\n\x1a\nfake")
	if err := os.WriteFile(dir+"/p.png", png, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := result(c, "images.file", `"path":`+quoted(dir+"/p.png")); got["media_type"] != "image/png" || got["data"] != base64.StdEncoding.EncodeToString(png) {
		t.Fatalf("images.file %v", got)
	}
	refused(c, "images.file", `"path":`+quoted(dir+"/b.txt"))
}

// TestFilesLsDirsOnly 覆盖 dirs_only 的先过滤再排序截断，以及指向目录的符号链接、指向文件的符号链接、失效符号链接与子命令 ls 不变。
func TestFilesLsDirsOnly(t *testing.T) {
	_, c := startOneShots(t)
	dir := t.TempDir()
	targetDir := t.TempDir()
	writeFile(t, dir+"/plain.txt", "x")
	if err := os.Mkdir(dir+"/zebra", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir+"/.hidden", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetDir, dir+"/link-dir"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"/plain.txt", dir+"/link-file"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir+"/gone", dir+"/broken"); err != nil {
		t.Fatal(err)
	}
	// 放超过 files.MaxList 个普通文件，确保 dirs_only 是先过滤再截断、文件夹一个不丢
	for i := range files.MaxList + 50 {
		writeFile(t, filepath.Join(dir, fmt.Sprintf("f-%04d.txt", i)), "")
	}

	l := result(c, "files.ls", `"path":`+quoted(dir)+`,"dirs_only":true`)
	entries := asList(l["entries"])
	var names []string
	for _, it := range entries {
		names = append(names, asString(asObj(it)["name"]))
	}
	if num(t, l["total"]) != 3 || l["truncated"] != false || !slices.Equal(names, []string{".hidden", "link-dir", "zebra"}) {
		t.Fatalf("dirs_only 结果不对：total=%v truncated=%v names=%v", l["total"], l["truncated"], names)
	}
	link := asObj(entries[1])
	if link["kind"] != "link" || link["dir"] != true || link["target"] != targetDir || link["broken"] == true {
		t.Fatalf("指向目录的符号链接不对：%v", link)
	}

	// 不带 dirs_only 仍返回全部项并截断到 files.MaxList
	full := result(c, "files.ls", `"path":`+quoted(dir))
	if num(t, full["total"]) != files.MaxList+56 || full["truncated"] != true || len(asList(full["entries"])) != files.MaxList {
		t.Fatalf("默认 files.ls 不对：total=%v truncated=%v len=%d", full["total"], full["truncated"], len(asList(full["entries"])))
	}

	// 子命令 ls 不受 dirs_only 影响，仍包含普通文件
	var buf bytes.Buffer
	o := fsutil.NewEmitter(&buf)
	files.CmdLs(o, dir)
	o.Flush()
	if !strings.Contains(buf.String(), `"name":"f-0000.txt"`) {
		t.Fatalf("CmdLs 应保留普通文件")
	}
}

func TestFilesLsDirsOnlyTruncatesOverMaxList(t *testing.T) {
	dir := t.TempDir()
	for i := range files.MaxList + 5 {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("d-%04d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l, err := files.ListPath(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if l.Total != files.MaxList+5 || !l.Truncated || len(l.Entries) != files.MaxList {
		t.Fatalf("dirs_only 超过上限时结果不对：total=%d truncated=%v len=%d", l.Total, l.Truncated, len(l.Entries))
	}
	if l.Entries[0].Name != "d-0000" || l.Entries[files.MaxList-1].Name != fmt.Sprintf("d-%04d", files.MaxList-1) {
		t.Fatalf("dirs_only 排序不对：first=%s last=%s", l.Entries[0].Name, l.Entries[files.MaxList-1].Name)
	}
}

// sessions.end_elsewhere 不管那边闲不闲都结束；别的会话的不动。
func TestEndElsewhereOverServe(t *testing.T) {
	e, c := startOneShots(t)
	const id = "aaaaaaaa-1111-4222-8333-444444444444"
	busy, busyDone := fakeClaude(t, false)
	register(t, e, busy, id, "", `,"status":"busy"`)
	other, otherDone := fakeClaude(t, false)
	register(t, e, other, "bbbbbbbb-1111-4222-8333-444444444444", "")

	if got := result(c, "sessions.end_elsewhere", `"session":"`+id+`"`); num(t, got["ended"]) != 1 {
		t.Fatalf("end_elsewhere %v", got)
	}
	if !exited(busyDone) {
		t.Fatal("忙着的那个没结束")
	}
	if !stillUp(otherDone) {
		t.Fatal("别的会话的进程被结束了")
	}
	refused(c, "sessions.end_elsewhere", `"session":"../x"`)
}
