package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/proctest"
	"github.com/dzshzx/Zeta/helper/internal/ready"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

const testIdle = time.Minute

var fastWatch = sessions.WatchOptions{Debounce: 20 * time.Millisecond, Poll: time.Hour}

type serveClient struct {
	t      *testing.T
	in     *io.PipeWriter
	got    chan obj
	done   chan error
	closed chan struct{}
	stash  []obj
	seq    int
}

func startServe(t *testing.T, e *env, idle time.Duration) *serveClient {
	c := startBareServe(t, e, idle)
	c.ok("core.client", fmt.Sprintf(`"protocol":%d`, serveProtocol))
	return c
}

func startBareServe(t *testing.T, e *env, idle time.Duration) *serveClient {
	t.Helper()
	return startServeWith(t, func(in io.ReadCloser, out io.WriteCloser) error { return cmdServe(e, idle, in, out) })
}

func startServeWith(t *testing.T, serve func(io.ReadCloser, io.WriteCloser) error) *serveClient {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &serveClient{t: t, in: inW, got: make(chan obj, 100), done: make(chan error, 1), closed: make(chan struct{})}
	go func() {
		err := serve(inR, outW)
		_ = outW.Close()
		c.done <- err
		close(c.closed)
	}()
	go func() {
		dec := json.NewDecoder(outR)
		dec.UseNumber()
		for {
			var m obj
			if dec.Decode(&m) != nil {
				close(c.got)
				return
			}
			c.got <- m
		}
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		<-c.closed
		_ = outR.Close()
	})
	hostname, _ := os.Hostname()
	if hello := c.next("zeta_hello"); hello["protocol"] != json.Number(strconv.Itoa(serveProtocol)) || hello["build"] == nil || hello["version"] == nil ||
		hello["hostname"] != hostname {
		t.Fatalf("hello %v", hello)
	}
	return c
}

func (c *serveClient) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *serveClient) next(kind string) obj {
	c.t.Helper()
	return c.nextWhere(kind, func(obj) bool { return true })
}

func (c *serveClient) nextWhere(kind string, want func(obj) bool) obj {
	c.t.Helper()
	for len(c.stash) > 0 {
		m := c.stash[0]
		c.stash = c.stash[1:]
		if m["type"] == kind && want(m) {
			return m
		}
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-c.got:
			if !ok {
				c.t.Fatalf("serve 没等到 %s 就关了输出", kind)
			}
			if m["type"] == kind && want(m) {
				return m
			}
		case <-deadline:
			c.t.Fatalf("5 秒内没等到合要求的 %s", kind)
		}
	}
}

func (c *serveClient) call(method, params string) obj {
	c.t.Helper()
	c.seq++
	id := c.seq
	line := fmt.Sprintf(`{"id":%d,"method":%q`, id, method)
	if params != "" {
		line += "," + params
	}
	c.send(line + "}")
	deadline := time.After(30 * time.Second)
	for {
		select {
		case m, ok := <-c.got:
			if !ok {
				c.t.Fatalf("%s：serve 没答就关了输出", method)
			}
			if m["type"] == "zeta_reply" && fmt.Sprint(m["id"]) == fmt.Sprint(id) {
				return m
			}
			c.stash = append(c.stash, m)
		case <-deadline:
			c.t.Fatalf("%s：30 秒内没有应答", method)
		}
	}
}

func (c *serveClient) ok(method, params string) any {
	c.t.Helper()
	r := c.call(method, params)
	if r["ok"] != true {
		c.t.Fatalf("%s 没成：%v", method, r)
	}
	return r["result"]
}

func (c *serveClient) stashed(kind string) []obj {
	var out, rest []obj
	for _, m := range c.stash {
		if m["type"] == kind {
			out = append(out, m)
		} else {
			rest = append(rest, m)
		}
	}
	c.stash = rest
	return out
}

func (c *serveClient) exited() {
	c.t.Helper()
	select {
	case err := <-c.done:
		if err != nil {
			c.t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		c.t.Fatal("serve 5 秒内没有退出")
	}
}

func ids(items any) []string {
	var out []string
	for _, it := range asList(items) {
		out = append(out, asString(asObj(it)["id"]))
	}
	return out
}

func strs(v any) []string {
	var out []string
	for _, s := range asList(v) {
		out = append(out, asString(s))
	}
	return out
}

const (
	sessionA = "aaaaaaaa-0000-0000-0000-000000000001"
	sessionB = "bbbbbbbb-0000-0000-0000-000000000002"
)

func writeSession(t *testing.T, e *env, id, text string) string {
	t.Helper()
	path := codexPath(e, id)
	writeLines(t, path,
		`{"type":"session_meta","payload":{"id":"`+id+`","cwd":"/w","source":"cli"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":`+strconv.Quote(text)+`}]}}`)
	return path
}

func TestServeRepliesAndExitsWhenInputEnds(t *testing.T) {
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	c.send(`{"id":7,"method":"ping"}`)
	if r := c.next("zeta_reply"); r["id"] != json.Number("7") || r["ok"] != true {
		t.Errorf("ping %v", r)
	}
	c.send(`{"id":"x","method":"nope"}`)
	if r := c.next("zeta_reply"); r["id"] != "x" || r["ok"] != false || !strings.Contains(asString(r["error"]), "nope") {
		t.Errorf("unknown %v", r)
	}
	c.send(`not json`)
	if r := c.next("zeta_reply"); r["id"] != nil || r["ok"] != false {
		t.Errorf("bad line %v", r)
	}
	_ = c.in.Close()
	c.exited()
}

func TestServeExitsWhenTheClientGoesSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const idle = time.Minute
		client, server := net.Pipe()
		defer server.Close()
		c := startServeWith(t, func(in io.ReadCloser, out io.WriteCloser) error {
			s := &serveSession{o: newServeOut(out), core: &coreLink{conn: client, gone: make(chan struct{})}}
			go s.core.relay(s.o)
			return s.run(idle, in, out)
		})
		time.Sleep(idle - time.Second)
		c.ok("ping", "")
		time.Sleep(idle - time.Second)
		synctest.Wait()
		select {
		case <-c.done:
			t.Fatal("收到请求后没有重新计算空闲时间")
		default:
		}
		time.Sleep(time.Second)
		synctest.Wait()
		select {
		case err := <-c.done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("空闲到期后仍在运行")
		}
		if _, err := c.in.Write(nil); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("退出后输入仍未关闭：%v", err)
		}
	})
}

func TestServeWatchPushesOnlyWhatChanged(t *testing.T) {
	e := testEnv(t)
	a := writeSession(t, e, sessionA, "第一句")
	age(t, a, time.Hour)
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	c.send(`{"id":1,"method":"sessions.watch"}`)
	full := c.next("zeta_sessions")
	if full["full"] != true || !slices.Equal(ids(full["upsert"]), []string{sessionA}) {
		t.Fatalf("full %v", full)
	}

	writeSession(t, e, sessionB, "另一个")
	got := c.next("zeta_sessions")
	if got["full"] != false || !slices.Equal(ids(got["upsert"]), []string{sessionB}) || len(asList(got["remove"])) != 0 {
		t.Fatalf("new %v", got)
	}

	if _, err := harness.RenameSession(a, "新名字"); err != nil {
		t.Fatal(err)
	}
	got = c.next("zeta_sessions")
	if up := asList(got["upsert"]); len(up) != 1 || asObj(up[0])["title"] != "新名字" {
		t.Fatalf("rename %v", got)
	}

	if err := sessions.ArchiveSessions(e, []string{sessionB}, true); err != nil {
		t.Fatal(err)
	}
	got = c.next("zeta_sessions")
	if up := asList(got["upsert"]); len(up) != 1 || asObj(up[0])["id"] != sessionB || asObj(up[0])["archived"] != true {
		t.Fatalf("archive %v", got)
	}

	if _, err := harness.DeleteRecord(e, a); err != nil {
		t.Fatal(err)
	}
	got = c.next("zeta_sessions")
	if !slices.Equal(strs(got["remove"]), []string{sessionA}) || len(asList(got["upsert"])) != 0 {
		t.Fatalf("delete %v", got)
	}

	c.send(`{"id":2,"method":"sessions.watch"}`)
	got = c.next("zeta_sessions")
	if got["full"] != true || !slices.Equal(ids(got["upsert"]), []string{sessionB}) {
		t.Fatalf("again %v", got)
	}

	// 退订完成前会等最后一份推送，见 TestWatchCoalescesBurstsAndJoinsOnUnwatch。
	c.seq = 2
	c.ok("sessions.unwatch", "")
	writeSession(t, e, sessionA, "退订以后")
	c.ok("sessions.watch", "")
	if m := c.next("zeta_sessions"); m["full"] != true {
		t.Fatalf("退订后还收到增量：%v", m)
	}
}

func TestServeWatchWaitsForTheProjectsDirectory(t *testing.T) {
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	c := startServe(t, e, testIdle)
	c.send(`{"id":1,"method":"sessions.watch"}`)
	if full := c.next("zeta_sessions"); len(asList(full["upsert"])) != 0 {
		t.Fatalf("full %v", full)
	}
	writeSession(t, e, sessionA, "第一句")
	got := c.next("zeta_sessions")
	if !slices.Equal(ids(got["upsert"]), []string{sessionA}) {
		t.Fatalf("first %v", got)
	}
	path := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "02", "rollout-2026-12-02T08-00-00-"+sessionB+".jsonl")
	writeLines(t, path,
		`{"timestamp":"2026-12-02T08:00:00Z","type":"session_meta","payload":{"id":"`+sessionB+`","cwd":"/o","source":"cli"}}`,
		`{"timestamp":"2026-12-02T08:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"别处"}]}}`)
	got = c.next("zeta_sessions")
	if !slices.Equal(ids(got["upsert"]), []string{sessionB}) {
		t.Fatalf("other project %v", got)
	}
}

// 测试程序带上 testMainEnv=1 运行时就是 zeta-helper 本身：serve 拉起核心时执行的是测试程序自己（os.Executable），
// 参数 core 走到 main 里真的核心子命令。
const testMainEnv = "ZETA_HELPER_TEST_MAIN"

// testBuildEnv 给测试程序扮的 zeta-helper 指定构建序号（正式编的程序由 -ldflags 写入），交班的测试用。
const testBuildEnv = "ZETA_HELPER_TEST_BUILD"

func TestMain(m *testing.M) {
	fakeagy.MaybeRun()
	build = os.Getenv(testBuildEnv)
	if os.Getenv(testMainEnv) == "1" || (len(os.Args) > 1 && os.Args[1] == "host-run") {
		main()
	}
	os.Exit(m.Run())
}

// coreEnv 给这个测试一个临时家目录和一个短的核心目录（套接字路径有长度上限），返回 env 和这个版本核心的文件。
// 测试结束时结束还持着锁的核心。
func coreEnv(t *testing.T, name string) (*env, core.Paths) {
	t.Helper()
	e := newEnvAt(t.TempDir(), name)
	t.Cleanup(func() { proctest.KillUsing(t, e.Home) })
	t.Setenv("HOME", e.Home)
	t.Setenv("ZETA_NAME", e.Name)
	dir, err := os.MkdirTemp("", "zs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv(core.DirEnv, dir+"/core")
	t.Setenv(testMainEnv, "1")
	installTestCore(t, e)
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if pid := corePid(p); pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	return e, p
}

func inProcessCore(t *testing.T, e *env, watch sessions.WatchOptions) {
	t.Helper()
	t.Setenv("HOME", e.Home)
	t.Setenv("ZETA_NAME", e.Name)
	dir, err := os.MkdirTemp("", "zs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv(core.DirEnv, dir+"/core")
	p, err := core.Locate(e.Home, e.Name)
	if err != nil {
		t.Fatal(err)
	}
	s, err := core.Listen(p, buildInfo())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, newCoreHandler(e, watch), time.Hour) }()
	t.Cleanup(func() {
		stop()
		<-done
	})
}

// corePid 是持着锁的核心的进程号；没有核心持着锁时是 0。
func corePid(p core.Paths) int {
	f, err := os.Open(p.Lock)
	if err != nil {
		return 0
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) == nil {
		return 0
	}
	data, _ := os.ReadFile(p.Lock)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid
}

func listening(p core.Paths) bool {
	c, err := net.Dial("unix", p.Socket)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func TestServeForwardsConversationsToOneCore(t *testing.T) {
	e, p := coreEnv(t, "zeta")
	a := startServe(t, e, testIdle)
	b := startServe(t, e, testIdle)
	if !listening(p) {
		t.Fatal("握手时没有连接核心")
	}

	a.send(`{"id":1,"method":"conv.open","conv":"c1","cwd":"/w"}`)
	if s := a.next("conv.state"); s["conv"] != "c1" || s["full"] != true {
		t.Fatalf("打开后的整份状态 %v", s)
	}
	r := a.next("zeta_reply")
	if r["id"] != json.Number("1") || r["ok"] != true {
		t.Fatalf("经核心的应答 %v", r)
	}
	pid := corePid(p)
	if pid == 0 {
		t.Fatal("核心没持锁")
	}
	if sid, _, errno := syscall.RawSyscall(syscall.SYS_GETSID, uintptr(pid), 0, 0); errno != 0 || int(sid) != pid {
		t.Errorf("核心不在自己的会话里：sid %d %v", sid, errno)
	}

	b.send(`{"id":"x","method":"conv.send","conv":"c1","text":"你好"}`)
	if r := b.next("zeta_reply"); r["id"] != "x" || r["error"] != "尚未打开该对话" {
		t.Fatalf("b 经核心的应答 %v", r)
	}
	if corePid(p) != pid {
		t.Error("第二个 serve 又起了一个核心")
	}
	a.send(`{"id":2,"method":"ping"}`)
	if r := a.next("zeta_reply"); r["id"] != json.Number("2") || r["ok"] != true {
		t.Errorf("ping %v", r)
	}
	if log, err := os.ReadFile(p.Log); err != nil || !strings.Contains(string(log), "listening on "+p.Socket) {
		t.Errorf("日志 %q %v", log, err)
	}

	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	a.exited()
	b.exited()
}

func TestServeDialFailureStopsWithBlockedOutput(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	t.Setenv(core.DirEnv, "/tmp/"+strings.Repeat("d", 120))
	synctest.Test(t, func(t *testing.T) {
		r, w := io.Pipe()
		defer r.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = cmdServe(e, testIdle, io.NopCloser(strings.NewReader("")), w)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("无法连接核心且客户端不读输出时没有退出")
		}
	})
}

func TestServeReportsWhenTheCoreIsUnavailable(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	t.Setenv(core.DirEnv, "/tmp/"+strings.Repeat("d", 120))
	var buf strings.Builder
	err := cmdServe(e, testIdle, io.NopCloser(strings.NewReader("")), writeCloser{&buf})
	var hello struct {
		Protocol int
		Error    string
	}
	if err != nil || json.Unmarshal([]byte(buf.String()), &hello) != nil || hello.Protocol == serveProtocol || !strings.Contains(hello.Error, "107-byte") {
		t.Fatal(err, buf.String())
	}
}

func TestCoreSubcommandIsSingleAndExitsOnSigterm(t *testing.T) {
	_, p := coreEnv(t, "zeta")
	exe, _ := coreExecutable()
	first := exec.Command(exe, "core")
	done, err := ready.Start(first, time.Now().Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}

	second := exec.Command(exe, "core")
	if out, err := second.CombinedOutput(); err != nil {
		t.Fatalf("第二个核心：%v %s", err, out)
	}
	if corePid(p) != first.Process.Pid || !listening(p) {
		t.Fatal("第二个核心顶掉了第一个")
	}

	if err := first.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SIGTERM 后 %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM 后 5 秒没退出")
	}
	if _, err := os.Lstat(p.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("套接字文件还在：%v", err)
	}
}

func TestServeStopsWhileCompressionMarkerIsBlocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		defer server.Close()
		r, w := io.Pipe()
		defer r.Close()
		s := &serveSession{o: newServeOut(w), core: &coreLink{conn: client, gone: make(chan struct{})}}
		go s.core.relay(s.o)
		go io.Copy(io.Discard, server)
		in, send := io.Pipe()
		done := make(chan error, 1)
		go func() { done <- s.run(testIdle, in, w) }()
		if _, err := bufio.NewReader(r).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(send, `{"method":"core.client","compress":"zstd"}`+"\n"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		send.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("写入压缩标记时没有响应输入关闭")
		}
	})
}

func TestClosingServeInterruptsBlockedRelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		defer server.Close()
		r, w := io.Pipe()
		defer r.Close()
		s := &serveSession{o: newServeOut(w), core: &coreLink{conn: client, gone: make(chan struct{})}}
		go s.core.relay(s.o)
		if _, err := io.WriteString(server, "pending\n"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		done := make(chan struct{})
		go func() { s.close(w); close(done) }()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("客户端不读输出时转发协程无法退出")
		}
	})
}

func installTestCore(t *testing.T, e *env) {
	t.Helper()
	dst := filepath.Join(e.Home, ".cache", e.Name, "bin", "zeta-helper-test")
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		t.Fatal(err)
	}
	if err := fsutil.LinkExecutable(dst); err != nil {
		t.Fatal(err)
	}
	saved := coreExecutable
	coreExecutable = func() (string, error) { return dst, nil }
	t.Cleanup(func() { coreExecutable = saved })
}

func TestPublishedClientCannotUseNewCore(t *testing.T) {
	e, _ := coreEnv(t, "zeta-dev")
	c := startBareServe(t, e, testIdle)
	for _, line := range []string{`{"id":1,"method":"core.client","device":"phone","lang":"zh-Hans"}`, `{"id":2,"method":"sessions.watch"}`, `{"id":3,"method":"core.client","protocol":1}`, `{"id":4,"method":"conv.open","conv":"a"}`} {
		c.send(line)
		if r := c.next("zeta_reply"); r["ok"] != false || !strings.Contains(asString(r["error"]), "请更新 Zeta") {
			t.Fatal(r)
		}
	}
}

func TestServeRefusesCoreWithoutProtocol(t *testing.T) {
	e, p := coreEnv(t, "zeta-dev")
	s, err := core.Listen(p, core.Info{Build: 999, Protocol: core.Protocol - 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, newCoreHandler(e, fastWatch), time.Hour) }()
	var buf strings.Builder
	err = cmdServe(e, testIdle, io.NopCloser(strings.NewReader("")), writeCloser{&buf})
	cancel()
	if stop := <-done; stop != nil {
		t.Fatal(stop)
	}
	if err != nil || !strings.Contains(buf.String(), "请更新 Zeta") {
		t.Fatal(err, buf.String())
	}
}

type writeCloser struct{ io.Writer }

func (writeCloser) Close() error { return nil }
