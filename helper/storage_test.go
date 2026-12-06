package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/storage"
)

const (
	storageAliveID   = "aaaaaaaa-1111-4222-8333-444444444444"
	storageGoneID    = "dddddddd-1111-4222-8333-444444444444"
	storageGone2ID   = "eeeeeeee-1111-4222-8333-444444444444"
	storageKeptID    = "cccccccc-1111-4222-8333-444444444444"
	storageRunningID = "ffffffff-1111-4222-8333-444444444444"
	storageOldAge    = 72 * time.Hour
)

func TestSafeChildOnlyAcceptsTheExpectedLayer(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root+"/file", "x")
	writeFile(t, root+"/dir/inner", "x")
	mustSymlink(t, root+"/dir", root+"/linkdir")
	mustSymlink(t, root, root+"-link")
	cases := []struct {
		root, name string
		dir, ok    bool
	}{
		{root, "file", false, true},
		{root, "dir", true, true},
		{root, "file", true, false},          // 种类不对
		{root, "dir", false, false},          // 种类不对
		{root, "linkdir", true, false},       // 自己是符号链接
		{root + "-link", "dir", true, false}, // 根是符号链接
		{root, "..", true, false},
		{root, "dir/inner", false, false}, // 不是直接下一层
		{root, "", true, false},
		{root, "missing", false, false},
	}
	for _, c := range cases {
		if _, ok := fsutil.SafeChild(c.root, c.name, c.dir); ok != c.ok {
			t.Errorf("SafeChild(%s, %q, %v) = %v", filepath.Base(c.root), c.name, c.dir, ok)
		}
	}
}

func cleanedKeys(t *testing.T, e *env, kind string, keep ...string) map[string]bool {
	t.Helper()
	p := storage.FindPlan(harness.StorageProviders(), kind)(newStorageCtx(e, keep))
	names := map[string]bool{}
	for _, c := range p.Items {
		names[c.Name] = true
	}
	return names
}

func TestStoragePlansKeepLiveFreshAndForeignThings(t *testing.T) {
	e := testEnv(t)
	tmp := e.TmpDir
	fresh := time.Minute
	keep := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	gone := "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	newer := "cccccccc-cccc-cccc-cccc-cccccccccccc"
	withLog := "dddddddd-dddd-dddd-dddd-dddddddddddd"
	writeLines(t, e.Root+"/-p/"+withLog+".jsonl", `{"type":"user"}`)
	for _, id := range []string{keep, gone, newer, withLog} {
		writeFile(t, e.Claude+"/debug/"+id+".txt", "d")
		age(t, e.Claude+"/debug/"+id+".txt", storageOldAge)
		writeFile(t, e.Claude+"/file-history/"+id+"/f", "f")
		age(t, e.Claude+"/file-history/"+id+"/f", storageOldAge)
		age(t, e.Claude+"/file-history/"+id, storageOldAge)
	}
	age(t, e.Claude+"/debug/"+newer+".txt", fresh)
	age(t, e.Claude+"/file-history/"+newer, fresh)
	debug := cleanedKeys(t, e, "claude-debug", keep)
	if !debug[gone+".txt"] || !debug[withLog+".txt"] || debug[keep+".txt"] || debug[newer+".txt"] {
		t.Errorf("claude-debug candidates %v", debug)
	}
	residue := cleanedKeys(t, e, "claude-residue", keep)
	if !residue[gone] || residue[withLog] || residue[keep] || residue[newer] {
		t.Errorf("claude-residue candidates %v", residue)
	}
	claude := fmt.Sprintf("%s/claude-%d/-w", tmp, os.Getuid())
	for _, name := range []string{keep, gone} {
		writeFile(t, claude+"/"+name+"/x", "x")
		age(t, claude+"/"+name+"/x", storageOldAge)
		age(t, claude+"/"+name, storageOldAge)
	}
	writeFile(t, tmp+"/oldfile", "o")
	age(t, tmp+"/oldfile", storageOldAge)
	writeFile(t, tmp+"/tmux-1000/default", "s")
	age(t, tmp+"/tmux-1000/default", storageOldAge)
	age(t, tmp+"/tmux-1000", storageOldAge)
	writeFile(t, tmp+"/piped/readme", "r")
	if err := syscall.Mkfifo(tmp+"/piped/fifo", 0o600); err != nil {
		t.Fatal(err)
	}
	age(t, tmp+"/piped/readme", storageOldAge)
	age(t, tmp+"/piped", storageOldAge)
	tmpItems := cleanedKeys(t, e, "tmp", keep)
	if !tmpItems["oldfile"] || !tmpItems[gone] || tmpItems[keep] || tmpItems["tmux-1000"] || tmpItems["piped"] {
		t.Errorf("tmp candidates %v", tmpItems)
	}
}

func TestStorageResidueRemovesOnlyLeftoversOfDeletedSessions(t *testing.T) {
	e, outside, project := setupStorageFixture(t)
	body := strings.Repeat("x", 5000)

	// 还有记录的会话的东西都留着
	writeFile(t, project+"/"+storageAliveID+"/tool-results/a.txt", body)
	writeFile(t, e.Claude+"/file-history/"+storageAliveID+"/backup@v1", body)
	writeFile(t, e.Claude+"/todos/"+storageAliveID+"-agent-"+storageAliveID+".json", body)
	// 已删会话的
	writeFile(t, project+"/"+storageGoneID+"/tool-results/b.txt", body)
	writeFile(t, e.Claude+"/file-history/"+storageGoneID+"/backup@v1", body)
	writeFile(t, e.Claude+"/session-env/"+storageGoneID+"/hook-1.sh", body)
	writeFile(t, e.Claude+"/tasks/"+storageGoneID+"/1.json", body)
	writeFile(t, e.Claude+"/uploads/"+storageGoneID+"/pic.png", body)
	writeFile(t, e.Claude+"/todos/"+storageGoneID+"-agent-"+storageGoneID+".json", body)
	// 已删会话的目录里有指到外面的链接：目录删掉，外面不动
	writeFile(t, e.Claude+"/file-history/"+storageGone2ID+"/backup@v1", body)
	mustSymlink(t, outside, e.Claude+"/file-history/"+storageGone2ID+"/escape")
	// 名字像会话 id 的“目录”本身是指到外面的链接：不删
	mustSymlink(t, outside+"/"+storageGoneID, e.Claude+"/session-env/"+storageGone2ID)
	// 名字不是会话 id 的（团队任务清单）不动；keep 保护的不动
	writeFile(t, e.Claude+"/tasks/my-team/1.json", body)
	writeFile(t, e.Claude+"/session-env/"+storageKeptID+"/hook.sh", body)
	ageTree(t, e.Home, storageOldAge)
	// 刚写的不删
	writeFile(t, e.Claude+"/file-history/"+storageRunningID+"/backup@v1", body)

	residue := findKind(t, scanStorage(e, []string{storageKeptID}), "claude-residue")
	if residue.Items != 7 || residue.Freeable <= 0 {
		t.Fatalf("claude-residue scan: %+v", residue)
	}
	wantParts := []string{"file-history", "projects", "session-env", "tasks", "todos", "uploads"}
	gotParts := make([]string, len(residue.Parts))
	for i, p := range residue.Parts {
		gotParts[i] = p.Name
	}
	sort.Strings(gotParts)
	if strings.Join(gotParts, ",") != strings.Join(wantParts, ",") {
		t.Fatalf("parts = %v, want %v", gotParts, wantParts)
	}

	outcome := cleanStorage(e, "claude-residue", []string{storageKeptID})
	if outcome.Removed != 7 || outcome.Failed != 0 {
		t.Fatalf("clean claude-residue: %+v", outcome)
	}
	assertAllMissing(t, e.Claude,
		"projects/-workspace-test/"+storageGoneID,
		"file-history/"+storageGoneID,
		"session-env/"+storageGoneID,
		"tasks/"+storageGoneID,
		"uploads/"+storageGoneID,
		"todos/"+storageGoneID+"-agent-"+storageGoneID+".json",
		"file-history/"+storageGone2ID,
	)
	assertAllExist(t, e.Claude,
		"projects/-workspace-test/"+storageAliveID+".jsonl",
		"projects/-workspace-test/"+storageAliveID+"/tool-results/a.txt",
		"file-history/"+storageAliveID+"/backup@v1",
		"todos/"+storageAliveID+"-agent-"+storageAliveID+".json",
		"tasks/my-team/1.json",
		"session-env/"+storageKeptID+"/hook.sh",
		"file-history/"+storageRunningID+"/backup@v1",
	)
	assertIsSymlink(t, e.Claude+"/session-env/"+storageGone2ID)
	assertPathExists(t, outside+"/keep.txt")
	assertPathExists(t, outside+"/"+storageGoneID+"/inside.txt")
}

func TestStorageSymlinkedCategoryRootIsLeftAlone(t *testing.T) {
	e, outside, _ := setupStorageFixture(t)
	mustSymlink(t, outside, e.Claude+"/session-env")
	ageTree(t, e.Home, storageOldAge)
	ageTree(t, outside, storageOldAge)

	if outcome := cleanStorage(e, "claude-residue", nil); outcome.Removed != 0 {
		t.Fatalf("symlinked root removed %+v", outcome)
	}
	assertPathExists(t, outside+"/"+storageGoneID+"/inside.txt")
}

func TestStorageLiveSessionsProtectedEverywhere(t *testing.T) {
	e, _, project := setupStorageFixture(t)
	pid, _ := startWaitProc(t, e.Home+"/bin", "claude", "", e.Home)
	register(t, e, pid, storageRunningID, "")

	writeFile(t, e.Claude+"/session-env/"+storageRunningID+"/hook.sh", "x")
	writeFile(t, e.Claude+"/debug/"+storageRunningID+".txt", "x")
	writeFile(t, e.Claude+"/debug/"+storageGoneID+".txt", "x")
	mustSymlink(t, e.Claude+"/debug/"+storageRunningID+".txt", e.Claude+"/debug/latest")
	writeFile(t, e.Claude+"/image-cache/"+storageRunningID+"/1.png", "x")
	writeFile(t, e.Claude+"/image-cache/"+storageGoneID+"/1.png", "x")
	writeFile(t, e.Claude+"/telemetry/1p_failed_events."+storageRunningID+"."+storageAliveID+".json", "x")
	writeFile(t, e.Claude+"/telemetry/1p_failed_events."+storageGoneID+"."+storageAliveID+".json", "x")

	beforeMs := time.Now().Add(-storageOldAge).UnixMilli()
	afterMs := time.Now().UnixMilli()
	beforeSnap := fmt.Sprintf("shell-snapshots/snapshot-bash-%d-abc123.sh", beforeMs)
	afterSnap := fmt.Sprintf("shell-snapshots/snapshot-bash-%d-def456.sh", afterMs)
	writeFile(t, e.Claude+"/"+beforeSnap, "x")
	writeFile(t, e.Claude+"/"+afterSnap, "x")

	finishedPid := finishedProcessPid(t)
	startMockHost(t, e.Home+"/.cache/zeta/hosts/live-host", host.Meta{PID: pid, Harness: "claude", Cwd: e.Home}, nil, nil)
	writeFile(t, e.Home+"/.cache/zeta/hosts/live-host/out.jsonl", "x")
	t.Setenv("ZETA_HOST", "zeta/legacy-live")
	legacyPid, _ := startWaitProc(t, e.Home+"/bin", "claude", "", e.Home)
	writeFile(t, e.Home+"/.cache/zeta/hosts/legacy-live/pid", strconv.Itoa(legacyPid)+"\n")
	writeFile(t, e.Home+"/.cache/zeta/hosts/legacy-live/out.jsonl", "x")
	writeFile(t, e.Home+"/.cache/zeta/hosts/dead-host/out.jsonl", "x")
	writeFile(t, e.Home+"/.cache/zeta-dev/hosts/other/meta.json", fmt.Sprintf(`{"pid":%d,"harness":"claude"}`+"\n", finishedPid))

	writeFile(t, project+"/"+storageKeptID+".jsonl",
		fmt.Sprintf(`{"type":"user","message":{"content":"[Attached file: %s/.cache/zeta/files/abcd1234/pic.png]"}}`+"\n", e.Home))
	writeFile(t, e.Home+"/.cache/zeta/files/abcd1234/pic.png", "x")
	writeFile(t, e.Home+"/.cache/zeta/files/0f0f0f0f/old.png", "x")
	writeFile(t, e.Home+"/.cache/zeta/files/not-an-upload/x", "x")
	ageTree(t, e.Home, storageOldAge)
	writeFile(t, e.Home+"/.cache/zeta/files/12345678/just-attached.png", "x")

	assertCleanRemoved(t, e, "claude-residue", nil, 0)
	assertPathExists(t, e.Claude+"/session-env/"+storageRunningID+"/hook.sh")

	assertCleanRemoved(t, e, "claude-debug", nil, 1)
	assertPathExists(t, e.Claude+"/debug/"+storageRunningID+".txt")
	assertPathMissing(t, e.Claude+"/debug/"+storageGoneID+".txt")
	assertIsSymlink(t, e.Claude+"/debug/latest")

	assertCleanRemoved(t, e, "claude-image-cache", nil, 1)
	assertPathExists(t, e.Claude+"/image-cache/"+storageRunningID+"/1.png")

	assertCleanRemoved(t, e, "claude-telemetry", nil, 1)
	assertPathExists(t, e.Claude+"/telemetry/1p_failed_events."+storageRunningID+"."+storageAliveID+".json")

	assertCleanRemoved(t, e, "claude-snapshots", nil, 1)
	assertPathMissing(t, e.Claude+"/"+beforeSnap)
	assertPathExists(t, e.Claude+"/"+afterSnap)

	assertCleanRemoved(t, e, "zeta-hosts", nil, 1)
	assertPathExists(t, e.Home+"/.cache/zeta/hosts/live-host/out.jsonl")
	assertPathExists(t, e.Home+"/.cache/zeta/hosts/legacy-live/out.jsonl")
	assertPathMissing(t, e.Home+"/.cache/zeta/hosts/dead-host")
	assertPathExists(t, e.Home+"/.cache/zeta-dev/hosts/other/meta.json")

	assertCleanRemoved(t, e, "zeta-files", []string{storageKeptID}, 1)
	assertPathExists(t, e.Home+"/.cache/zeta/files/abcd1234/pic.png")
	assertPathMissing(t, e.Home+"/.cache/zeta/files/0f0f0f0f")
	assertPathExists(t, e.Home+"/.cache/zeta/files/not-an-upload/x")
	assertPathExists(t, e.Home+"/.cache/zeta/files/12345678/just-attached.png")
}

func TestStorageTmpKeepsInUseRecentOrSpecial(t *testing.T) {
	e, outside, _ := setupStorageFixture(t)
	tmp := e.TmpDir
	uid := os.Getuid()
	pid, _ := startWaitProc(t, e.Home+"/bin", "claude", "", e.Home)
	register(t, e, pid, storageRunningID, "")

	writeFile(t, tmp+"/old.txt", "x")
	writeFile(t, tmp+"/old-dir/a/b.txt", "x")
	mustSymlink(t, outside, tmp+"/old-dir-with-link/escape")
	writeFile(t, tmp+"/old-dir-with-link/c.txt", "x")
	mustSymlink(t, outside, tmp+"/link-to-outside")
	writeFile(t, fmt.Sprintf("%s/tmux-%d/x", tmp, uid), "x")
	if err := os.MkdirAll(tmp+"/with-fifo", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(tmp+"/with-fifo/pipe", 0o600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, tmp+"/busy/work.txt", "x")
	claudeTmp := fmt.Sprintf("%s/claude-%d", tmp, uid)
	writeFile(t, claudeTmp+"/-workspace-test/"+storageRunningID+"/tasks/1.output", "x")
	writeFile(t, claudeTmp+"/-workspace-test/"+storageGoneID+"/tasks/1.output", "x")
	writeFile(t, claudeTmp+"/-workspace-old/"+storageGone2ID+"/scratchpad/notes.md", "x")
	ageTree(t, tmp, storageOldAge)

	// 有进程把工作目录指在 busy 里：不删
	startWaitProc(t, e.Home+"/bin", "sleeper", tmp+"/busy", e.Home)
	writeFile(t, tmp+"/new.txt", "x")

	assertCleanRemoved(t, e, "tmp", nil, 5)
	assertAllMissing(t, tmp,
		"old.txt",
		"old-dir",
		"old-dir-with-link",
		fmt.Sprintf("claude-%d/-workspace-test/%s", uid, storageGoneID),
		fmt.Sprintf("claude-%d/-workspace-old", uid),
	)
	assertAllExist(t, tmp,
		"new.txt",
		fmt.Sprintf("tmux-%d/x", uid),
		"with-fifo/pipe",
		"busy/work.txt",
		fmt.Sprintf("claude-%d/-workspace-test/%s/tasks/1.output", uid, storageRunningID),
	)
	assertIsSymlink(t, tmp+"/link-to-outside")
	assertPathExists(t, outside+"/keep.txt")
}

func TestStoragePackageCachesSkipRunningTool(t *testing.T) {
	e := testEnv(t)
	writeFile(t, e.Home+"/.npm/_cacache/content-v2/sha512/aa", "x")
	writeFile(t, e.Home+"/.npm/_logs/debug.log", "x")
	writeFile(t, e.Home+"/.npm/_npx/123/node_modules/server/index.js", "x")
	writeFile(t, e.Home+"/.cache/pip/http-v2/a/b", "x")
	writeFile(t, e.Home+"/.cache/pip/wheels/c.whl", "x")
	ageTree(t, e.Home, storageOldAge)

	assertCleanRemoved(t, e, "pip", nil, 2)
	assertPathMissing(t, e.Home+"/.cache/pip/http-v2")
	assertPathExists(t, e.Home+"/.cache/pip")

	// 同 HOME 刚启动的 npm 整类不清
	_, stopNpm := startWaitProc(t, e.Home+"/bin", "npm", "", e.Home)
	busy := cleanStorage(e, "npm", nil)
	if busy.Busy == nil || *busy.Busy != "npm" {
		t.Fatalf("expected busy=npm, got %+v", busy)
	}
	assertPathExists(t, e.Home+"/.npm/_cacache/content-v2/sha512/aa")
	stopNpm()

	// 别的 HOME 下刚启动的 npm 用的不是这份缓存，不拦着
	otherHome := t.TempDir()
	startWaitProc(t, e.Home+"/bin", "npm", "", otherHome)
	assertCleanRemoved(t, e, "npm", nil, 2)
	assertPathMissing(t, e.Home+"/.npm/_cacache")
	assertPathMissing(t, e.Home+"/.npm/_logs")
	assertPathExists(t, e.Home+"/.npm/_npx/123/node_modules/server/index.js")
}

func TestStorageReportsProjectsAndOnlyCleanupSetting(t *testing.T) {
	e, _, project := setupStorageFixture(t)
	writeFile(t, e.Claude+"/settings.json", `{"cleanupPeriodDays": 7, "env": {"API_KEY": "fake-token-1"}}`)
	writeFile(t, project+"/"+storageGoneID+"/tool-results/b.txt", "x")

	report := scanStorage(e, nil)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "fake-token-1") {
		t.Fatalf("storage report leaked settings value: %s", raw)
	}
	if report.CleanupPeriodDays == nil || *report.CleanupPeriodDays != "7" {
		t.Fatalf("cleanupPeriodDays = %v", report.CleanupPeriodDays)
	}
	if len(report.Projects) != 1 || report.Projects[0].Dir != "-workspace-test" ||
		report.Projects[0].Cwd != "/workspace/test" || report.Projects[0].Sessions != 1 {
		t.Fatalf("projects = %+v", report.Projects)
	}
	for _, p := range storage.AllPlans(harness.StorageProviders()) {
		findKind(t, report, p.Key)
	}
}

func TestStorageSessionsAndClean(t *testing.T) {
	e, _, project := setupStorageFixture(t)
	writeFile(t, project+"/"+storageAliveID+"/tool-results/a.txt", strings.Repeat("y", 20000))
	writeFile(t, project+"/"+storageKeptID+".jsonl", "{}\n")
	writeFile(t, project+"/memory/MEMORY.md", "m")

	u, err := storageSessions(e, "-workspace-test", []string{storageKeptID})
	if err != nil || len(u.Sessions) != 2 || u.Rest <= 0 {
		t.Fatalf("storage sessions %+v %v", u, err)
	}
	byID := map[string]storage.SessionUsage{}
	for _, s := range u.Sessions {
		byID[s.ID] = s
	}
	if byID[storageAliveID].Bytes <= byID[storageKeptID].Bytes || !byID[storageKeptID].Live || byID[storageAliveID].Live {
		t.Fatalf("unexpected sessions %+v", u.Sessions)
	}
	if _, err := storageSessions(e, "..", nil); err == nil {
		t.Error("accepted ..")
	}
	quoteID := "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	writeLines(t, e.Root+"/-p/"+quoteID+".jsonl", `{"type":"user","cwd":"/work/\"q\""}`)
	if got := claudestore.ProjectCwd(e.Root+"/-p", []string{quoteID + ".jsonl"}); got != `/work/"q"` {
		t.Errorf("ProjectCwd %q", got)
	}
	if cleaned := cleanStorage(e, "claude-debug", nil); cleaned.Key != "claude-debug" || cleaned.Busy != nil {
		t.Errorf("clean %+v", cleaned)
	}
	if storage.Cleanable(harness.StorageProviders(), "apt") {
		t.Error("apt is cleanable")
	}
}

func setupStorageFixture(t *testing.T) (*env, string, string) {
	t.Helper()
	e := testEnv(t)
	outside := t.TempDir()
	writeFile(t, outside+"/keep.txt", "keep")
	writeFile(t, outside+"/"+storageGoneID+"/inside.txt", "keep")
	project := e.Root + "/-workspace-test"
	writeLines(t, project+"/"+storageAliveID+".jsonl",
		fmt.Sprintf(`{"type":"user","cwd":"/workspace/test","sessionId":"%s"}`, storageAliveID))
	return e, outside, project
}

func mustSymlink(t *testing.T, target, linkPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, linkPath); err != nil {
		t.Fatal(err)
	}
}

// ageTree 把 root 下所有文件、目录和符号链接本身的修改时刻拨到 ago 之前（不跟随符号链接）。
func ageTree(t *testing.T, root string, ago time.Duration) {
	t.Helper()
	when := time.Now().Add(-ago)
	var dirs []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return exec.Command("touch", "-h", "-d", fmt.Sprintf("@%d", when.Unix()), p).Run()
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		return os.Chtimes(p, when, when)
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chtimes(dirs[i], when, when); err != nil {
			t.Fatal(err)
		}
	}
}

// startWaitProc 起一个命令行带 name 的阻塞子进程，等到 /proc/<pid>/cmdline 可见后返回 pid 和停止函数。
func startWaitProc(t *testing.T, binDir, name, cwd, procHome string) (int, func()) {
	t.Helper()
	script := filepath.Join(binDir, name)
	if _, err := os.Stat(script); err != nil {
		writeFile(t, script, "#!/bin/bash\nread -r line\n")
		if err := os.Chmod(script, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(script)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = append(os.Environ(), "HOME="+procHome)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	stop := func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		<-done
	}
	t.Cleanup(stop)
	pid := cmd.Process.Pid
	waitFor(t, func() bool {
		data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		return err == nil && strings.Contains(string(data), name)
	})
	return pid, stop
}

func finishedProcessPid(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	return pid
}

func findKind(t *testing.T, report storage.Report, key string) storage.Kind {
	t.Helper()
	for _, k := range report.Kinds {
		if k.Key == key {
			return k
		}
	}
	t.Fatalf("missing kind %s", key)
	return storage.Kind{}
}

func assertCleanRemoved(t *testing.T, e *env, kind string, keep []string, want int64) {
	t.Helper()
	outcome := cleanStorage(e, kind, keep)
	if outcome.Removed != want {
		t.Fatalf("clean %s: got %+v, want removed=%d", kind, outcome, want)
	}
}

func assertPathExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("应留着 %s: %v", path, err)
	}
}

func assertPathMissing(t *testing.T, path string) {
	t.Helper()
	if lexists(path) {
		t.Errorf("应删掉 %s", path)
	}
}

func assertAllExist(t *testing.T, base string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		assertPathExists(t, filepath.Join(base, rel))
	}
}

func assertAllMissing(t *testing.T, base string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		assertPathMissing(t, filepath.Join(base, rel))
	}
}

func assertIsSymlink(t *testing.T, path string) {
	t.Helper()
	if !fsutil.IsLink(path) {
		t.Errorf("应仍是符号链接：%s", path)
	}
}
