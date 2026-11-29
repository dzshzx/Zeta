package hosttest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	sharedSession   = "aaaaaaaa-1111-4222-8333-555555555555"
	sharedBigLine   = 300_000
	sharedIdleLimit = 2
)

type sharedFixture struct {
	t       *testing.T
	home    string
	host    string
	name    string
	mu      sync.Mutex
	clients []*sharedClient
}

func newSharedFixture(t *testing.T) *sharedFixture {
	t.Helper()
	requireLinux(t)
	home := newTempHome(t)
	writeClaudeStandIn(
		t,
		home,
		`mkdir -p "$HOME/procs"; : > "$HOME/procs/$$"; n=0`,
		`while IFS= read -r line; do case $line in *'"subtype":"end_session"'*) exit 0 ;; esac; `+
			`printf '%s\n' "$line" >> "$HOME/got"; n=$((n + 1)); `+
			`printf '{"type":"echo","n":%d}\n' "$n"; done`,
	)
	return &sharedFixture{
		t:    t,
		home: home,
		host: hostScriptPath(t),
		name: devName,
	}
}

func (f *sharedFixture) hostDir(key string) string {
	return filepath.Join(f.home, ".cache", f.name, "hosts", key)
}

func (f *sharedFixture) gotPath() string   { return filepath.Join(f.home, "got") }
func (f *sharedFixture) procsPath() string { return filepath.Join(f.home, "procs") }

func (f *sharedFixture) processCount() int {
	entries, err := os.ReadDir(f.procsPath())
	if err != nil {
		return 0
	}
	return len(entries)
}

func (f *sharedFixture) pidOf(key string) int {
	f.t.Helper()
	return readPidFile(f.t, f.hostDir(key))
}

type sharedClient struct {
	t        *testing.T
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	waitDone chan struct{}
	lines    chan map[string]any
	attached map[string]any
}

func (f *sharedFixture) openClient(args []string, env map[string]string) *sharedClient {
	f.t.Helper()
	full := append([]string{"bash", f.host}, args...)
	cmd := buildCmd(f.home, full, mergeEnv(named(f.name), env))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		f.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	c := &sharedClient{
		t:        f.t,
		cmd:      cmd,
		stdin:    stdin,
		waitDone: make(chan struct{}),
		lines:    make(chan map[string]any, 256),
	}
	f.mu.Lock()
	f.clients = append(f.clients, c)
	f.mu.Unlock()
	go func() {
		r := bufio.NewReaderSize(stdout, 64*1024)
		for {
			line, rerr := r.ReadString('\n')
			if line != "" {
				var o map[string]any
				if json.Unmarshal([]byte(strings.TrimSpace(line)), &o) == nil {
					c.lines <- o
				}
			}
			if rerr != nil {
				break
			}
		}
		_ = cmd.Wait()
		close(c.waitDone)
	}()
	c.attached = c.next(func(o map[string]any) bool { return o["type"] == "zeta_attached" })
	return c
}

func (c *sharedClient) key() string {
	k, _ := c.attached["key"].(string)
	return k
}

func (c *sharedClient) next(match func(map[string]any) bool) map[string]any {
	c.t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case o := <-c.lines:
			if match(o) {
				return o
			}
		case <-deadline:
			c.t.Fatal("一直没等到")
			return nil
		}
	}
}

func (c *sharedClient) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.stdin, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *sharedClient) leave() {
	c.t.Helper()
	_ = c.stdin.Close()
	select {
	case <-c.waitDone:
	case <-time.After(60 * time.Second):
		c.t.Fatal("接着的一方没退出")
	}
}

func (f *sharedFixture) start(key string, env map[string]string, extra ...string) *sharedClient {
	f.t.Helper()
	args := append([]string{"start", key, f.home, "t", "-p", "--resume", sharedSession}, extra...)
	return f.openClient(args, env)
}

func (f *sharedFixture) attach(key string, env map[string]string) *sharedClient {
	f.t.Helper()
	return f.openClient([]string{"attach", key, "1"}, env)
}

func jsonInt(o map[string]any, key string) int {
	v, _ := o[key].(float64)
	return int(v)
}

func TestStartingARunningSessionAgainJoinsItsProcess(t *testing.T) {
	f := newSharedFixture(t)
	a := f.start("kA", nil)
	if a.key() != "kA" {
		t.Fatalf("a.key=%q", a.key())
	}
	if !waitUntil(60*time.Second, func() bool { return f.processCount() == 1 }) {
		t.Fatal("第一个替身没起")
	}
	b := f.start("kB", nil)
	b.send(`{"type":"user","from":"b"}`)
	b.next(func(o map[string]any) bool { return o["type"] == "echo" })
	if f.processCount() != 1 {
		t.Fatalf("进程数=%d，应为 1", f.processCount())
	}
	if b.key() != "kA" {
		t.Fatalf("接上的该是 A 起的进程：%q", b.key())
	}
	if fileExists(f.hostDir("kB")) {
		t.Fatal("不该另建托管目录")
	}
	echo := a.next(func(o map[string]any) bool { return o["type"] == "echo" })
	if jsonInt(echo, "n") != 1 {
		t.Fatalf("A 也看得到：n=%v", echo["n"])
	}

	appendText(t, filepath.Join(f.hostDir("kA"), "out.jsonl"), `{"type":"system","session_id":"`+sharedSession+`"}`+"\n")
	_ = os.Remove(filepath.Join(f.hostDir("kA"), "session"))
	c := f.start("kC", nil)
	if c.key() != "kA" {
		t.Fatalf("c.key=%q，应为 kA", c.key())
	}
	if f.processCount() != 1 {
		t.Fatalf("进程数=%d，应为 1", f.processCount())
	}
	if got := jsonInt(c.attached, "from"); got != 3 {
		t.Fatalf("from=%d，应为 3", got)
	}
	f.start("kD", nil, "--fork-session")
	if !waitUntil(60*time.Second, func() bool { return f.processCount() == 2 && fileExists(f.hostDir("kD")) }) {
		t.Fatal("分支该起新进程")
	}
}

func TestTwoStartsAtOnceStartOneProcess(t *testing.T) {
	f := newSharedFixture(t)
	goCh := make(chan struct{})
	var wg sync.WaitGroup
	for i := 1; i <= 2; i++ {
		key := fmt.Sprintf("k%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-goCh
			f.start(key, nil)
		}()
	}
	close(goCh)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("并发 start 超时")
	}
	f.mu.Lock()
	keys := make(map[string]bool)
	for _, c := range f.clients {
		keys[c.key()] = true
	}
	f.mu.Unlock()
	if len(keys) != 1 {
		t.Fatalf("两个都该接着同一个：%v", keys)
	}
	if f.processCount() != 1 {
		t.Fatalf("进程数=%d，应为 1", f.processCount())
	}
}

func TestEveryAttacherSeesAllOutput(t *testing.T) {
	f := newSharedFixture(t)
	a := f.start("kA", nil)
	b := f.attach("kA", nil)
	a.send(`{"type":"user","from":"a"}`)
	for _, c := range []*sharedClient{a, b} {
		e := c.next(func(o map[string]any) bool { return o["type"] == "echo" })
		if jsonInt(e, "n") != 1 {
			t.Fatalf("n=%v，应为 1", e["n"])
		}
	}
	b.send(`{"type":"user","from":"b"}`)
	for _, c := range []*sharedClient{a, b} {
		e := c.next(func(o map[string]any) bool { return o["type"] == "echo" })
		if jsonInt(e, "n") != 2 {
			t.Fatalf("n=%v，应为 2", e["n"])
		}
	}
}

func TestBigLinesFromTwoWritersArriveWhole(t *testing.T) {
	f := newSharedFixture(t)
	a := f.start("kA", nil)
	b := f.attach("kA", nil)
	const each = 4
	goCh := make(chan struct{})
	var wg sync.WaitGroup
	for _, pair := range []struct {
		client *sharedClient
		who    string
	}{{a, "a"}, {b, "b"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-goCh
			for i := range each {
				payload := strings.Repeat(pair.who, sharedBigLine) + fmt.Sprintf("%d", i)
				pair.client.send(fmt.Sprintf(`{"type":"user","from":"%s","i":%d,"data":"%s"}`, pair.who, i, payload))
			}
		}()
	}
	close(goCh)
	wg.Wait()

	if !waitUntil(60*time.Second, func() bool {
		data, err := os.ReadFile(f.gotPath())
		if err != nil {
			return false
		}
		lines := nonEmptyLines(string(data))
		return len(lines) >= 2*each
	}) {
		t.Fatal("没收齐")
	}
	data, err := os.ReadFile(f.gotPath())
	if err != nil {
		t.Fatal(err)
	}
	var received []string
	for _, line := range nonEmptyLines(string(data)) {
		var o map[string]any
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatalf("插断了的行（%d 字节）：%v", len(line), err)
		}
		from, _ := o["from"].(string)
		received = append(received, fmt.Sprintf("%s%d", from, jsonInt(o, "i")))
	}
	slices.Sort(received)
	want := []string{"a0", "a1", "a2", "a3", "b0", "b1", "b2", "b3"}
	if !slices.Equal(want, received) {
		t.Fatalf("收到=%v，应为 %v", received, want)
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func TestTheProcessStaysWhileAnyoneIsAttached(t *testing.T) {
	f := newSharedFixture(t)
	env := map[string]string{"ZETA_IDLE_LIMIT": fmt.Sprintf("%d", sharedIdleLimit)}
	rounds := newWatchdogRounds(t, f.home)
	a := f.start("kA", env)
	b := f.attach("kA", env)
	pid := f.pidOf("kA")
	a.leave()
	f.assertSurvivesIdleRounds(rounds, "kA", pid, "还有人接着时被看门狗结束了")
	b.leave()
	if !waitUntil(60*time.Second, func() bool { return !alive(pid) }) {
		t.Fatal("最后一个离开后闲着也没结束")
	}
}

func (f *sharedFixture) assertSurvivesIdleRounds(rounds *watchdogRounds, key string, pid int, msg string) {
	f.t.Helper()
	dir := f.hostDir(key)
	before := rounds.of(dir)
	if !waitUntil(60*time.Second, func() bool { return !alive(pid) || rounds.of(dir) >= before+sharedIdleLimit+2 }) {
		f.t.Fatal("看门狗一直没数轮")
	}
	if !alive(pid) {
		f.t.Fatal(msg)
	}
}

func TestTheWatchdogUsesTheHostsIdleLimit(t *testing.T) {
	f := newSharedFixture(t)
	writeFile(t, filepath.Join(f.home, ".config", f.name, "idle-minutes"), "2\n", 0o644)
	a := f.start("kA", map[string]string{"ZETA_IDLE_LIMIT": "1000"})
	pid := f.pidOf("kA")
	a.leave()
	if !waitUntil(60*time.Second, func() bool { return !alive(pid) }) {
		t.Fatal("按这台主机设的 2 轮，闲着没人接着却一直没结束")
	}
}

func TestEveryAttacherGetsTheExitReport(t *testing.T) {
	f := newSharedFixture(t)
	a := f.start("kA", nil)
	b := f.attach("kA", nil)
	c := f.attach("kA", nil)
	b.send(strings.TrimSpace(endSession))
	for _, client := range []*sharedClient{a, b, c} {
		exit := client.next(func(o map[string]any) bool { return o["type"] == "zeta_exit" })
		if jsonInt(exit, "code") != 0 {
			t.Fatalf("code=%v，应为 0", exit["code"])
		}
	}
	if !waitUntil(60*time.Second, func() bool { return !fileExists(f.hostDir("kA")) }) {
		t.Fatal("托管目录没删")
	}
}

func TestClaudeGetsTheHostLanguageWhenItIsInstalled(t *testing.T) {
	f := newSharedFixture(t)
	writeFile(t, filepath.Join(f.home, "bin", "locale"), "#!/bin/sh\n[ \"$1\" = -a ] && printf 'C\\nC.utf8\\nPOSIX\\nzh_CN.utf8\\n'\n", 0o755)
	langOf := func(key, lang string) string {
		sess := sharedSession[:len(sharedSession)-2] + key
		f.openClient([]string{"start", key, f.home, "t", "-p", "--resume", sess}, map[string]string{"ZETA_LANG": lang})
		v, ok := envOf(f.pidOf(key), "LANG")
		if !ok {
			t.Fatalf("%s 没读到 LANG", key)
		}
		return v
	}
	if got := langOf("kA", "zh_CN.UTF-8"); got != "zh_CN.UTF-8" {
		t.Fatalf("got=%q，应为 zh_CN.UTF-8", got)
	}
	if got := langOf("kB", "fr_FR.UTF-8"); got != "C.UTF-8" {
		t.Fatalf("没装的语言环境 got=%q，应为 C.UTF-8", got)
	}
	if got := langOf("kC", "C"); got != "C.UTF-8" {
		t.Fatalf("got=%q，应为 C.UTF-8", got)
	}
}
