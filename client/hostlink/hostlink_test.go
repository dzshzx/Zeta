package hostlink

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/client/sshtest"
)

type box struct {
	server *sshtest.Server
	links  *sshlink.Links
	host   sshlink.Host
	shell  Shell
}

func newBox(t *testing.T) *box {
	t.Helper()
	key := sshtest.NewKey(t)
	server := sshtest.Start(t, t.TempDir(), key.PublicKey())
	h := sshlink.Host{ID: "r-test", Target: "zeta@127.0.0.1:" + strconv.Itoa(server.Port), Home: server.Home,
		DefaultCwd: server.Home, HostKey: sshlink.EncodeHostKey(server.HostKey.PublicKey())}
	links := sshlink.NewLinks(sshlink.KeyAuth{Signer: key}, time.Minute)
	return &box{server: server, links: links, host: h, shell: NewDirectShell(links, h, testName, "")}
}

func (b *box) file(t *testing.T, rel, text string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(b.server.Home, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRemoteCommandQuotesForBash(t *testing.T) {
	t.Parallel()
	got := RemoteCommand(`echo 'a b' "$HOME"`, "zeta", "Asia/Shanghai", true)
	want := `exec env ZETA_NAME='zeta' TZ='Asia/Shanghai' ZETA_LANG="$LANG" LANG=C.UTF-8 TERM=dumb bash -lc 'PATH="$PATH:$HOME/.local/bin"; echo '\''a b'\'' "$HOME"'`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := RemoteCommand("true", "zeta", "UTC", false); got != `exec env ZETA_NAME='zeta' TZ='UTC' ZETA_LANG="$LANG" LANG=C.UTF-8 TERM=dumb bash -c 'true'` {
		t.Errorf("plain %s", got)
	}
}

func TestShellRunsInTheRemoteEnvironment(t *testing.T) {
	b := newBox(t)
	b.shell = NewDirectShell(b.links, b.host, testName, "UTC")
	b.file(t, ".local/bin/only-in-login", "#!/bin/sh\necho found\n", 0o755)
	r, err := b.shell.Run(t.Context(), `echo "$ZETA_NAME $TZ $LANG $ZETA_LANG"; only-in-login; echo 'it''s'`, nil, 10*time.Second, false)
	if err != nil || r.Stdout != testName+" UTC C.UTF-8 C.UTF-8\nfound\nits\n" || r.Code != 0 {
		t.Errorf("login: %v %+v", err, r)
	}
	r, _ = b.shell.Run(t.Context(), "only-in-login", nil, 10*time.Second, true)
	if r.Code != 127 {
		t.Errorf("plain shell found ~/.local/bin: %+v", r)
	}
}

func TestPosixZone(t *testing.T) {
	t.Parallel()
	for offset, want := range map[int]string{8 * 3600: "<+08>-8", -5 * 3600: "<-05>5", 5*3600 + 1800: "<+0530>-5:30", 0: "<+00>-0"} {
		if got := posixZone(time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", offset))); got != want {
			t.Errorf("offset %d: %s, want %s", offset, got, want)
		}
	}
}

func TestEnsureInstallsOnceByContentHash(t *testing.T) {
	b := newBox(t)
	program := testHelper(t)
	oldest := b.file(t, ".cache/"+testName+"/bin/zeta-helper-0123456789abcdef", "oldest", 0o755)
	older := b.file(t, ".cache/"+testName+"/bin/zeta-helper-fedcba9876543210", "older", 0o755)
	for path, age := range map[string]time.Duration{oldest: 2 * time.Hour, older: time.Hour} {
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	other := b.file(t, ".cache/"+testName+"/bin/other-0123456789abcdef", "other program", 0o755)
	if r, err := program.EnsureContext(t.Context(), b.shell); err != nil || r.Code != 0 {
		t.Fatalf("ensure: %v %+v", err, r)
	}
	if r, err := b.shell.Run(t.Context(), program.Command(testName, "help"), nil, 30*time.Second, true); err != nil || r.Code != 1 ||
		!strings.HasPrefix(r.Stderr, "usage: ") {
		t.Fatalf("装上的跑不起来：%v %+v", err, r)
	}
	installed := filepath.Join(b.server.Home, program.RelativePath(testName))
	info, err := os.Stat(installed)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("installed %v %v", info, err)
	}
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Error("the oldest version was kept")
	}
	if _, err := os.Stat(older); err != nil {
		t.Error("the newer old version was removed")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("another program's version was removed")
	}
	if link, _ := os.Readlink(filepath.Join(b.server.Home, ".cache/"+testName+"/bin/zeta-helper")); link != "zeta-helper-"+program.Version {
		t.Errorf("link %q", link)
	}
	before := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(installed, before, before); err != nil {
		t.Fatal(err)
	}
	if r, err := program.EnsureContext(t.Context(), b.shell); err != nil || r.Code != 0 {
		t.Fatalf("ensure again: %v %+v", err, r)
	}
	if after, _ := os.Stat(installed); !after.ModTime().Equal(before) {
		t.Error("installed again")
	}
}

type counting struct {
	Transport
	sent atomic.Int64
}

func (c *counting) Run(ctx context.Context, command string, stdin []byte, timeout time.Duration, plain bool) (sshlink.Result, error) {
	c.sent.Add(int64(len(stdin)))
	return c.Transport.Run(ctx, command, stdin, timeout, plain)
}

func downloads(t *testing.T, content func(arch string) []byte) (func(arch string) string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		data := content(strings.TrimPrefix(r.URL.Path, "/"))
		if data == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(site.Close)
	return func(arch string) string { return site.URL + "/" + arch }, &hits
}

func (b *box) installedOnly(t *testing.T, program *Program) {
	t.Helper()
	if r, err := b.shell.Run(t.Context(), program.Command(testName, "help"), nil, 30*time.Second, true); err != nil || r.Code != 1 ||
		!strings.HasPrefix(r.Stderr, "usage: ") {
		t.Fatalf("装上的跑不起来：%v %+v", err, r)
	}
	entries, err := os.ReadDir(filepath.Join(b.server.Home, ".cache", testName, "bin"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := installedNames(ZetaHelper + "-" + program.Version); !slices.Equal(names, want) {
		t.Errorf("bin 目录里是 %q，要 %q", names, want)
	}
}

func TestEnsureDownloadsOnTheHost(t *testing.T) {
	b := newBox(t)
	link := &counting{Transport: b.shell.Transport}
	shell := NewShellWithTransport(link, testName)
	program := testHelper(t)
	bins := map[string][]byte{}
	for _, arch := range Arches {
		bins[arch] = packedHelperBytes(t, arch)
	}
	var hits *atomic.Int32
	program.Download, hits = downloads(t, func(arch string) []byte { return bins[arch] })
	if r, err := program.EnsureContext(t.Context(), shell); err != nil || r.Code != 0 {
		t.Fatalf("ensure: %v %+v", err, r)
	}
	b.installedOnly(t, program)
	if hits.Load() != 1 || link.sent.Load() != 0 {
		t.Errorf("下载了 %d 次、这一头传了 %d 字节，要下载 1 次、不传", hits.Load(), link.sent.Load())
	}
}

func TestEnsureUploadsWhenDownloadFails(t *testing.T) {
	unreachable := func(string) string { return "http://127.0.0.1:1/zeta-helper.gz" }
	smallBins := map[string][]byte{"arm64": installBinary, "amd64": installBinary}
	cases := map[string]func(t *testing.T) func(arch string) string{
		"没有这个文件": func(t *testing.T) func(string) string {
			url, _ := downloads(t, func(string) []byte { return nil })
			return url
		},
		"不是这一份": func(t *testing.T) func(string) string {
			url, _ := downloads(t, func(string) []byte { return packed(t, []byte("别的程序")) })
			return url
		},
		"不是压缩过的": func(t *testing.T) func(string) string {
			url, _ := downloads(t, func(string) []byte { return installBinary })
			return url
		},
		"连不上": func(*testing.T) func(string) string { return unreachable },
	}
	wantSent := int64(len(packed(t, installBinary)))
	for name, download := range cases {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			link := &counting{Transport: b.shell.Transport}
			program := NewProgram(installFixture.Name, smallBins)
			program.Download = download(t)
			if r, err := program.EnsureContext(t.Context(), NewShellWithTransport(link, testName)); err != nil || r.Code != 0 {
				t.Fatalf("ensure: %v %+v", err, r)
			}
			if r, err := b.shell.Run(t.Context(), program.Command(testName, "check"), nil, 30*time.Second, true); err != nil || r.Code != 0 ||
				strings.TrimSpace(r.Stdout) != "ok" {
				t.Fatalf("装上的跑不起来：%v %+v", err, r)
			}
			entries, err := os.ReadDir(filepath.Join(b.server.Home, ".cache", testName, "bin"))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			if want := installedNames(ZetaHelper + "-" + program.Version); !slices.Equal(names, want) {
				t.Errorf("bin 目录里是 %q，要 %q", names, want)
			}
			if link.sent.Load() != wantSent {
				t.Errorf("传了 %d 字节，要 %d 字节", link.sent.Load(), wantSent)
			}
		})
	}
}

func TestConcurrentEnsureInstallsOnce(t *testing.T) {
	b := newBox(t)
	link := &counting{Transport: b.shell.Transport}
	shell := NewShellWithTransport(link, testName)
	program := testHelper(t)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if r, err := program.EnsureContext(t.Context(), shell); err != nil || r.Code != 0 {
				t.Errorf("ensure: %v %+v", err, r)
			}
		})
	}
	wg.Wait()
	b.installedOnly(t, program)
	if once := int64(len(packedHelperBytes(t, runtime.GOARCH))); link.sent.Load() != once {
		t.Errorf("传了 %d 字节，要只传一次的 %d 字节", link.sent.Load(), once)
	}
}

func TestOpenServeErrorsAreExplained(t *testing.T) {
	b := newBox(t)
	odd := NewProgram("odd-helper", map[string][]byte{"arm64": []byte("x")})
	if _, err := OpenServe(t.Context(), b.shell, odd); err == nil || !strings.Contains(err.Error(), "没有这台机器") {
		t.Errorf("arch: %v", err)
	}
	b.server.Close()
	if _, err := OpenServe(t.Context(), b.shell, testHelper(t)); err == nil || !strings.HasPrefix(err.Error(), "连不上 zeta@127.0.0.1:") {
		t.Errorf("offline: %v", err)
	}
}

func TestProgramVersion(t *testing.T) {
	t.Parallel()
	// 两份程序先 arm64 后 amd64 接起来的 SHA-256，取前 16 位。各版本的客户端都按这个名字认装好的那份：改了算法，新旧客户端
	// 在同一台上会各装各的
	p := NewProgram("zeta-helper", map[string][]byte{"arm64": []byte("a"), "amd64": []byte("b")})
	if p.Version != "fb8e20fc2e4c3f24" || p.RelativePath(testName) != ".cache/"+testName+"/bin/zeta-helper-fb8e20fc2e4c3f24" {
		t.Errorf("version %s", p.Version)
	}
}

type events struct {
	mu       sync.Mutex
	updates  []SessionsUpdate
	problems []string
	changed  chan struct{}
}

func newEvents() *events { return &events{changed: make(chan struct{}, 100)} }

func (e *events) update(u SessionsUpdate) {
	e.mu.Lock()
	e.updates = append(e.updates, u)
	e.mu.Unlock()
	e.changed <- struct{}{}
}

func (e *events) problem(why string) {
	e.mu.Lock()
	e.problems = append(e.problems, why)
	e.mu.Unlock()
	e.changed <- struct{}{}
}

func (e *events) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		e.mu.Lock()
		ok := cond()
		e.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-e.changed:
		case <-deadline:
			t.Fatalf("timed out waiting for %s: updates %+v, problems %q", what, e.updates, e.problems)
		}
	}
}

func TestServeReconnectsAfterTheLinkDrops(t *testing.T) {
	b := newBox(t)
	program := testHelper(t)
	ev := newEvents()
	s := StartServe(ServeOptions{
		Open:          func(ctx context.Context) (*sshlink.Process, error) { return OpenServe(ctx, b.shell, program) },
		Subscriptions: []string{"sessions.watch"},
		Message: func(kind string, line []byte) {
			if u, err := ParseSessions(line, "r-test"); err == nil && kind == "zeta_sessions" {
				ev.update(u)
			}
		},
		Problem: ev.problem,
		Backoff: func(int) time.Duration { return 10 * time.Millisecond },
	})
	ev.waitFor(t, "the first list", func() bool { return len(ev.updates) == 1 })
	b.server.DropAll()
	ev.waitFor(t, "the second list", func() bool { return len(ev.updates) == 2 })
	if !ev.updates[1].Full || len(ev.problems) < 3 || !strings.HasPrefix(ev.problems[1], "连接断了") || ev.problems[len(ev.problems)-1] != "" {
		t.Errorf("updates %+v, problems %q", ev.updates, ev.problems)
	}
	_ = s.Close()
	ev.mu.Lock()
	count := len(ev.problems)
	ev.mu.Unlock()
	b.server.DropAll()
	<-s.loopDone
	ev.mu.Lock()
	defer ev.mu.Unlock()
	if len(ev.problems) != count {
		t.Errorf("called back after Close: %q", ev.problems)
	}
}

func TestServeStopsWhenItNeverConnected(t *testing.T) {
	b := newBox(t)
	program := testHelper(t)
	b.server.Close()
	ev := newEvents()
	opens := 0
	s := StartServe(ServeOptions{
		Open: func(ctx context.Context) (*sshlink.Process, error) {
			opens++
			return OpenServe(ctx, b.shell, program)
		},
		Message: func(string, []byte) {},
		Problem: ev.problem,
		Backoff: func(int) time.Duration { return time.Millisecond },
	})
	ev.waitFor(t, "the problem", func() bool { return len(ev.problems) == 1 })
	<-s.loopDone
	if opens != 1 || !strings.HasPrefix(ev.problems[0], "连不上 ") {
		t.Errorf("opens %d, problems %q", opens, ev.problems)
	}
}

func TestServeRetryInitialRetriesUntilConnected(t *testing.T) {
	b := newBox(t)
	ev := newEvents()
	var opens atomic.Int32
	s := StartServe(ServeOptions{
		RetryInitial: true,
		Open: func(context.Context) (*sshlink.Process, error) {
			if opens.Add(1) < 3 {
				return nil, errors.New("network unreachable")
			}
			return b.shell.StartPlain(t.Context(), `echo '{"type":"zeta_hello","protocol":`+strconv.Itoa(Protocol)+`}'; cat`)
		},
		Message: func(string, []byte) {},
		Problem: ev.problem,
		Backoff: func(int) time.Duration { return time.Millisecond },
	})
	defer s.Close()
	ev.waitFor(t, "connected after initial retries", func() bool {
		return len(ev.problems) >= 3 && ev.problems[len(ev.problems)-1] == ""
	})
	if got := opens.Load(); got < 3 {
		t.Fatalf("RetryInitial 应持续重试直到连上，opens=%d problems=%q", got, ev.problems)
	}
}

func TestServeRetriesOnceWhenKickedDuringInitialConnect(t *testing.T) {
	b := newBox(t)
	ev := newEvents()
	firstAttemptEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	var opens atomic.Int32
	s := StartServe(ServeOptions{
		Open: func(context.Context) (*sshlink.Process, error) {
			if opens.Add(1) == 1 {
				close(firstAttemptEntered)
				<-releaseFirst
				return nil, errors.New("old network failed")
			}
			return b.shell.StartPlain(t.Context(), `echo '{"type":"zeta_hello","protocol":`+strconv.Itoa(Protocol)+`}'; cat`)
		},
		Message: func(string, []byte) {},
		Problem: ev.problem,
		Backoff: func(int) time.Duration { return time.Hour },
	})
	defer s.Close()
	<-firstAttemptEntered
	s.Kick()
	close(releaseFirst)
	ev.waitFor(t, "connected after kick during initial connect", func() bool {
		return len(ev.problems) >= 2 && ev.problems[len(ev.problems)-1] == ""
	})
	if got := opens.Load(); got != 2 {
		t.Fatalf("首拨途中收到 Kick 应在新网络重拨一次，opens=%d problems=%q", got, ev.problems)
	}
}

func TestServePingsAndRefusesOtherProtocols(t *testing.T) {
	b := newBox(t)
	ev := newEvents()
	s := StartServe(ServeOptions{
		Open: func(context.Context) (*sshlink.Process, error) {
			return b.shell.StartPlain(t.Context(), `echo '{"type":"zeta_hello","protocol":`+strconv.Itoa(Protocol)+`}'; cat > "$HOME/requests"`)
		},
		Subscriptions: []string{"sessions.watch"},
		Message:       func(string, []byte) {},
		Problem:       ev.problem,
		Ping:          20 * time.Millisecond,
	})
	defer s.Close()
	requests := filepath.Join(b.server.Home, "requests")
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, _ := os.ReadFile(requests)
		if strings.Count(string(data), `"method":"ping"`) >= 2 {
			if !strings.HasPrefix(string(data), `{"device":"","id":1,"method":"core.client","protocol":`+strconv.Itoa(Protocol)+`}`+"\n"+`{"id":2,"method":"sessions.watch"}`+"\n") {
				t.Errorf("requests %s", data)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no pings: %s", data)
		}
		time.Sleep(20 * time.Millisecond)
	}

	other := newEvents()
	StartServe(ServeOptions{
		Open: func(context.Context) (*sshlink.Process, error) {
			return b.shell.StartPlain(t.Context(), `echo '{"type":"zeta_hello","protocol":99}'; cat`)
		},
		Message: func(string, []byte) {},
		Problem: other.problem,
	})
	other.waitFor(t, "the refusal", func() bool { return len(other.problems) == 1 })
	if !strings.Contains(other.problems[0], "请更新 Zeta") {
		t.Errorf("problems %q", other.problems)
	}
}

func TestReconnectDelay(t *testing.T) {
	t.Parallel()
	want := map[int]time.Duration{0: 0, 1: time.Second, 4: 8 * time.Second, 5: 15 * time.Second, 24: 30 * time.Second, 25: time.Minute}
	for attempt, d := range want {
		if got := ReconnectDelay(attempt); got != d {
			t.Errorf("attempt %d: %v", attempt, got)
		}
	}
}

func TestSessionsDecodeOddFields(t *testing.T) {
	t.Parallel()
	u, err := ParseSessions([]byte(`{"type":"zeta_sessions","full":false,"upsert":[{"id":"a","file":"/f","cwd":null,"updated":5},{"id":"b","file":"/g","cwd":7},{"file":"/x"},{"id":"c","file":"/h","cwd":"/w/","pinned":true}],"remove":["z"]}`), "r-1")
	if err != nil || len(u.Upsert) != 3 || u.Upsert[0].Cwd != "" || u.Upsert[1].Cwd != "7" || u.Upsert[2].Place() != "w" || u.Remove[0] != "z" || u.Upsert[0].Updated != 5 ||
		u.Upsert[0].Pinned || !u.Upsert[2].Pinned {
		t.Errorf("%+v %v", u, err)
	}
	if (Session{Cwd: ""}).Place() != "/" || (Session{Title: " ", Preview: "p"}).Label() != "p" {
		t.Error("place or label")
	}
}

func TestParseActivity(t *testing.T) {
	t.Parallel()
	got, err := ParseActivity([]byte(`{"type":"conv.activity","sessions":{"s1":{"activity":"answering","tasks":2,"turn_end":5},"s2":{"turn_end":9}}}`))
	if err != nil || got["s1"] != (Activity{State: "answering", Tasks: 2, TurnEnd: 5}) || got["s2"] != (Activity{TurnEnd: 9}) {
		t.Errorf("%v %+v", err, got)
	}
	if got, err := ParseActivity([]byte(`{"type":"conv.activity","sessions":{}}`)); err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty: %v %v", err, got)
	}
}

func TestSessionsDecodeLive(t *testing.T) {
	t.Parallel()
	u, err := ParseSessions([]byte(`{"upsert":[{"id":"a","file":"/f"},{"id":"b","file":"/g","live":true},{"id":"c","file":"/h","live":false}]}`), "r-1")
	if err != nil || len(u.Upsert) != 3 || u.Upsert[0].Ended || u.Upsert[1].Ended || !u.Upsert[2].Ended {
		t.Errorf("%+v %v", u, err)
	}
}

func TestSessionsDecodeHarness(t *testing.T) {
	t.Parallel()
	u, err := ParseSessions([]byte(`{"upsert":[{"id":"a","file":"/f"},{"id":"b","file":"/g","harness":"agy"},{"id":"c","file":"/h","harness":"claude"},{"id":"d","file":"/i","harness":" AGY "}]}`), "r-1")
	if err != nil || len(u.Upsert) != 4 {
		t.Fatalf("%+v %v", u, err)
	}
	if u.Upsert[0].Harness != "" || u.Upsert[1].Harness != "agy" || u.Upsert[2].Harness != "claude" || u.Upsert[3].Harness != " AGY " {
		t.Errorf("harness: %q %q %q %q", u.Upsert[0].Harness, u.Upsert[1].Harness, u.Upsert[2].Harness, u.Upsert[3].Harness)
	}
}

func TestShellRunLimitsTheRemoteCommand(t *testing.T) {
	b := newBox(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	r, err := b.shell.Run(t.Context(), "echo $$ > "+sshlink.Quote(pidFile)+"; exec sleep 30", nil, 200*time.Millisecond, true)
	if err != nil || !r.TimedOut {
		t.Errorf("run %v %+v", err, r)
	}
	sshtest.WaitGone(t, pidFile)
}
