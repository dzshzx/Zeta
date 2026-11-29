package hosttest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type stderrFixture struct {
	t    *testing.T
	home string
	host string
	name string
}

func newStderrFixture(t *testing.T) *stderrFixture {
	t.Helper()
	requireLinux(t)
	return &stderrFixture{
		t:    t,
		home: newTempHome(t),
		host: hostScriptPath(t),
		name: devName,
	}
}

func (f *stderrFixture) fakeClaude(script string) {
	f.t.Helper()
	writeClaudeStandIn(f.t, f.home, "", script)
}

func (f *stderrFixture) start(key string) string {
	f.t.Helper()
	return runHost(f.t, f.home, []string{"bash", f.host, "start", key, f.home, "t", "-p"}, named(f.name))
}

func (f *stderrFixture) keptDir() string {
	return filepath.Join(f.home, ".cache", f.name, "stderr")
}

func (f *stderrFixture) keptFor(key string) string {
	var found string
	waitUntil(60*time.Second, func() bool {
		entries, err := os.ReadDir(f.keptDir())
		if err != nil {
			return false
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), "-"+key+".log") {
				found = filepath.Join(f.keptDir(), e.Name())
				return true
			}
		}
		return false
	})
	return found
}

func TestStderrIsKeptWithTheExitCode(t *testing.T) {
	f := newStderrFixture(t)
	f.fakeClaude("echo 'fatal: something broke' >&2; exit 3")
	f.start("k-err")
	file := f.keptFor("k-err")
	if file == "" {
		t.Fatal("应留下标准错误输出")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "# zeta: claude 退出码 3，") {
		t.Fatalf("开头不对：%s", text)
	}
	if !strings.Contains(text, "fatal: something broke") {
		t.Fatalf("缺少 stderr 内容：%s", text)
	}
	if !strings.HasSuffix(filepath.Dir(file), "/.cache/"+f.name+"/stderr") {
		t.Fatalf("路径不对：%s", file)
	}
}

func TestExitReportCarriesCodeAndStderr(t *testing.T) {
	f := newStderrFixture(t)
	f.fakeClaude(`printf '%s\n' '出错了："引号" \ 反斜杠' >&2; exit 3`)
	started := f.start("k-exit")
	dir := filepath.Join(f.home, ".cache", f.name, "hosts", "k-exit")
	out := started
	if !strings.Contains(out, "zeta_exit") {
		if !waitUntil(60*time.Second, func() bool { return fileExists(filepath.Join(dir, "exit")) }) {
			t.Fatal("进程没有结束")
		}
		out = runHost(t, f.home, []string{"bash", f.host, "attach", "k-exit", "1"}, named(f.name))
	}
	var report map[string]any
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var o map[string]any
		if json.Unmarshal([]byte(line), &o) == nil && o["type"] == "zeta_exit" {
			if report != nil {
				t.Fatalf("多条 zeta_exit：%s", out)
			}
			report = o
		}
	}
	if report == nil {
		t.Fatalf("未找到 zeta_exit：%s", out)
	}
	if code, _ := report["code"].(float64); int(code) != 3 {
		t.Fatalf("退出码=%v，应为 3", report["code"])
	}
	b64, _ := report["stderr_base64"].(string)
	stderr, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	want := "出错了：\"引号\" \\ 反斜杠\n"
	if string(stderr) != want {
		t.Fatalf("stderr=%q，应为 %q", string(stderr), want)
	}
	if fileExists(dir) {
		t.Fatal("报完应删掉托管目录")
	}
}

func TestALateExitOfTheOldProcessStaysOutOfTheNewDirectory(t *testing.T) {
	f := newStderrFixture(t)
	gate := filepath.Join(f.home, "go")
	waiting := filepath.Join(f.home, "at-gate")
	dateScript := "#!/bin/bash\n: > '" + waiting + "'\n" +
		"while [ ! -e '" + gate + "' ] && [ -d '" + f.home + "' ]; do sleep 0.05; done\n" +
		"PATH=${PATH#*:} exec date \"$@\"\n"
	writeFile(t, filepath.Join(f.home, "bin", "date"), dateScript, 0o755)
	f.fakeClaude("echo boom >&2; " + readUntilEnd)
	f.start("k")
	dir := filepath.Join(f.home, ".cache", f.name, "hosts", "k")
	oldPid := readPidFile(t, dir)
	oldRun := parentOf(t, oldPid)
	appendText(t, filepath.Join(dir, "in"), endSession)
	if !waitUntil(60*time.Second, func() bool { return fileExists(waiting) }) {
		t.Fatal("旧进程的那段没停在留副本那一步")
	}
	f.start("k")
	newPid := readPidFile(t, dir)
	newRun := parentOf(t, newPid)
	writeFile(t, gate, "", 0o644)
	if !waitUntil(60*time.Second, func() bool { return !alive(oldRun) }) {
		t.Fatal("旧进程的那段没做完")
	}
	if fileExists(filepath.Join(dir, "exit")) {
		t.Fatal("旧进程的 exit 落进了新的托管目录")
	}
	if !alive(newPid) {
		t.Fatal("新进程应该还活着")
	}
	appendText(t, filepath.Join(dir, "in"), endSession)
	if !waitUntil(60*time.Second, func() bool { return !alive(newRun) }) {
		t.Fatal("新进程的那段没做完")
	}
}

func TestEmptyStderrLeavesNothing(t *testing.T) {
	f := newStderrFixture(t)
	f.fakeClaude("exit 0")
	f.start("k-quiet")
	f.fakeClaude("echo 'boom' >&2; exit 1")
	f.start("k-loud")
	if f.keptFor("k-loud") == "" {
		t.Fatal("k-loud 应留下 stderr")
	}
	entries, err := os.ReadDir(f.keptDir())
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, e := range entries {
		name := e.Name()
		idx := strings.LastIndex(name, "-k-")
		if idx >= 0 {
			keys = append(keys, "k-"+strings.TrimSuffix(name[idx+3:], ".log"))
		}
	}
	if !slices.Equal(keys, []string{"k-loud"}) {
		t.Fatalf("留下的副本不对：%v", keys)
	}
}

func TestOnlyTheLatestTwentyAreKept(t *testing.T) {
	f := newStderrFixture(t)
	if err := os.MkdirAll(f.keptDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	for i := range 25 {
		p := filepath.Join(f.keptDir(), fmt.Sprintf("20000101-0000%02d-old%d.log", i, i))
		writeFile(t, p, "x", 0o644)
		when := old.Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	f.fakeClaude("echo 'boom' >&2; exit 1")
	f.start("k-new")
	if f.keptFor("k-new") == "" {
		t.Fatal("k-new 应留下 stderr")
	}
	waitUntil(5*time.Second, func() bool {
		entries, _ := os.ReadDir(f.keptDir())
		return len(entries) <= 20
	})
	entries, err := os.ReadDir(f.keptDir())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 20 {
		t.Fatalf("应保留 20 份，实际 %d 份：%v", len(names), names)
	}
	hasNew := false
	for _, n := range names {
		if strings.HasSuffix(n, "-k-new.log") {
			hasNew = true
		}
		if strings.HasSuffix(n, "-old0.log") || strings.HasSuffix(n, "-old5.log") {
			t.Fatalf("最旧的副本没删：%s", n)
		}
	}
	if !hasNew {
		t.Fatalf("缺少新副本：%v", names)
	}
}

func appendText(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}
