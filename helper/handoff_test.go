package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/host"
)

const handoffID = "eeeeeeee-1111-4222-8333-444444444444"

type mockHost struct {
	mu       sync.Mutex
	dir      string
	key      string
	meta     host.Meta
	tracker  *host.Tracker
	ln       net.Listener
	onStop   func()
	released bool
}

func startMockHost(t *testing.T, dir string, meta host.Meta, lines []string, onStop func()) *mockHost {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tr := host.NewTracker(meta.Session)
	for _, line := range lines {
		tr.Observe([]byte(line))
	}
	if tr.Session() != "" {
		meta.Session = tr.Session()
	}
	if err := host.WriteMeta(dir, meta); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(dir, host.SockFile)
	_ = os.Remove(sockPath)
	ln, err := host.ListenUnixSocket(sockPath)
	if err != nil {
		t.Fatal(err)
	}
	mh := &mockHost{
		dir:     dir,
		key:     filepath.Base(dir),
		meta:    meta,
		tracker: tr,
		ln:      ln,
		onStop:  onStop,
	}
	t.Cleanup(func() { _ = ln.Close() })
	go mh.serve()
	return mh
}

func (m *mockHost) setMeta(fn func(*host.Meta)) {
	m.mu.Lock()
	fn(&m.meta)
	metaCopy := m.meta
	m.mu.Unlock()
	_ = host.WriteMeta(m.dir, metaCopy)
}

func (m *mockHost) close() { _ = m.ln.Close() }

func (m *mockHost) serve() {
	for {
		c, err := m.ln.Accept()
		if err != nil {
			return
		}
		go m.handle(c)
	}
}

func (m *mockHost) handle(c net.Conn) {
	defer c.Close()
	raw, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return
	}
	var req struct {
		Type  string          `json:"type"`
		Patch *host.MetaPatch `json:"patch"`
	}
	if json.Unmarshal(raw, &req) != nil {
		return
	}
	switch req.Type {
	case "snapshot":
		m.mu.Lock()
		snap := m.tracker.Snapshot(m.key, m.meta, 0)
		snap.Meta = m.meta
		m.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"type": "snapshot", "snapshot": snap})
		_, _ = c.Write(append(b, '\n'))
	case "meta":
		m.mu.Lock()
		if req.Patch != nil {
			m.meta.Apply(*req.Patch)
		}
		metaCopy := m.meta
		m.mu.Unlock()
		_ = host.WriteMeta(m.dir, metaCopy)
		b, _ := json.Marshal(map[string]any{"type": "ok", "meta": metaCopy})
		_, _ = c.Write(append(b, '\n'))
	case "release", "stop":
		m.mu.Lock()
		if req.Type == "release" {
			m.released = true
		}
		onStop := m.onStop
		m.mu.Unlock()
		_, _ = c.Write([]byte(`{"type":"ok"}` + "\n"))
		if onStop != nil {
			go onStop()
		}
	}
}

// hosted 照 host-run 在包 name 的托管目录里摆一个 Claude Code：身上带着这个目录的记号（hostMark），
// 收到 host.sock 的 release/stop 就结束进程，同时监听 host.sock 返回实时状态快照。
func hosted(t *testing.T, e *env, name, session string, lines ...string) (string, int, <-chan struct{}) {
	t.Helper()
	dir := filepath.Join(newEnvAt(e.home, name).hosts, "k-"+name+"-"+strconv.Itoa(len(lines)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "ready")
	pid, done := stub(t, `: > "$1"; exec sleep 300`+"\n", ready, hostMark+"="+name+"/"+filepath.Base(dir))
	waitFile(t, ready)
	registerStatus(t, e, pid, session, "idle", "")
	initSess := ""
	if len(lines) > 0 {
		tr := host.NewTracker("")
		for _, l := range lines {
			tr.Observe([]byte(l))
		}
		initSess = tr.Session()
	}
	startMockHost(t, dir, host.Meta{
		PID:     os.Getpid(),
		Harness: "claude",
		Session: initSess,
		Cwd:     e.home,
	}, lines, func() {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	})
	return dir, pid, done
}

var (
	turnDone = []string{`{"type":"system","subtype":"init","session_id":"` + handoffID + `"}`, `{"type":"result","subtype":"success"}`}
	turnOn   = []string{`{"type":"system","subtype":"init","session_id":"` + handoffID + `"}`}
)

func TestDeskRejectsMalformedArgs(t *testing.T) {
	e := testEnv(t)
	for _, args := range [][]string{{"desk", handoffID}, {"desk", "../x", "/tmp"}, {"desk", handoffID, "/tmp", "x"}} {
		if _, err := call(t, e, args...); err == nil {
			t.Fatalf("%v was accepted", args)
		}
	}
}

// fakeTmux 换掉 tmux：记下每条命令，按 answer 作答。
func fakeTmux(t *testing.T, present bool, answer func(args []string) (string, error)) *[]string {
	t.Helper()
	var calls []string
	oldRun, oldPresent := tmuxRun, tmuxPresent
	tmuxRun = func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		return answer(args)
	}
	tmuxPresent = func() bool { return present }
	t.Cleanup(func() { tmuxRun, tmuxPresent = oldRun, oldPresent })
	return &calls
}

func TestDeskOpenStartsTheZetaSessionThenAddsWindows(t *testing.T) {
	e := testEnv(t)
	hasSession := false
	calls := fakeTmux(t, true, func(args []string) (string, error) {
		switch args[0] {
		case "list-windows":
			return "", nil
		case "has-session":
			if !hasSession {
				return "", os.ErrNotExist
			}
		case "new-session", "new-window":
			hasSession = true
			return "@7", nil
		}
		return "", nil
	})
	got := deskOpened(t, e, handoffID, "/work/a b")
	if got["window"] != "@7" {
		t.Fatalf("got %v", got)
	}
	joined := strings.Join(*calls, "\n")
	want := "new-session -d -s zeta -P -F #{window_id} -n eeeeeeee -c /work/a b '" + e.home +
		"/.cache/zeta/bin/zeta-helper' desk '" + handoffID + "' '/work/a b'"
	if !strings.Contains(joined, want) || !strings.Contains(joined, "set-option -w -t @7 @zeta_session "+handoffID) {
		t.Fatalf("calls:\n%s", joined)
	}
	deskOpened(t, e, "ffffffff-1111-4222-8333-444444444444", "/w")
	if last := strings.Join(*calls, "\n"); !strings.Contains(last, "new-window -d -t =zeta: -P -F #{window_id} -n ffffffff -c /w") {
		t.Fatalf("calls:\n%s", last)
	}
}

func TestDeskOpenLeavesAnExistingWindow(t *testing.T) {
	e := testEnv(t)
	calls := fakeTmux(t, true, func(args []string) (string, error) {
		if args[0] == "list-windows" {
			return "@1 \n@3 " + handoffID, nil
		}
		return "", nil
	})
	if got := deskOpened(t, e, handoffID, "/w"); got["window"] != "@3" {
		t.Fatalf("got %v", got)
	}
	if joined := strings.Join(*calls, "\n"); joined != "list-windows -a -F #{window_id} #{@zeta_session}" {
		t.Fatalf("calls:\n%s", joined)
	}
}

func TestRenameOwnWindowTargetsItsPane(t *testing.T) {
	calls := fakeTmux(t, true, func([]string) (string, error) { return "", nil })
	t.Setenv("TMUX_PANE", "")
	renameOwnWindow("x")
	t.Setenv("TMUX_PANE", "%5")
	renameOwnWindow("修 bug")
	if joined := strings.Join(*calls, "\n"); joined != "rename-window -t %5 修 bug" {
		t.Fatalf("calls:\n%s", joined)
	}
}

func TestTitleFollowerReadsOnlyNewLines(t *testing.T) {
	file := filepath.Join(t.TempDir(), handoffID+".jsonl")
	var f titleFollower
	if got := f.read(""); got != "" {
		t.Fatalf("no file: %q", got)
	}
	writeLines(t, file, `{"type":"user"}`, `{"type":"ai-title","aiTitle":"自动的"}`)
	if got := f.read(file); got != "自动的" {
		t.Fatalf("got %q", got)
	}
	read := f.off
	appendLine := func(line string) {
		w, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString(line)
		_ = w.Close()
	}
	appendLine(`{"type":"custom-title","customTitle":"改过的"}` + "\n" + `{"type":"custom-title","customTitle":"半行`)
	if got := f.read(file); got != "改过的" || f.off <= read {
		t.Fatalf("got %q at %d", got, f.off)
	}
	appendLine(`后半"}` + "\n")
	if got := f.read(file); got != "半行后半" {
		t.Fatalf("the half line: %q", got)
	}
	writeLines(t, file, `{"type":"ai-title","aiTitle":"重写"}`)
	if got := f.read(file); got != "重写" {
		t.Fatalf("a shorter file: %q", got)
	}
}

func TestDeskOpenWithoutTmux(t *testing.T) {
	e := testEnv(t)
	fakeTmux(t, false, func([]string) (string, error) { t.Fatal("ran tmux"); return "", nil })
	if got := deskOpened(t, e, handoffID, "/w"); got["window"] != nil {
		t.Fatalf("got %v", got)
	}
}

func TestDeskCloseKillsOnlyThoseWindows(t *testing.T) {
	calls := fakeTmux(t, true, func(args []string) (string, error) {
		if args[0] == "list-windows" {
			return "@1 " + handoffID + "\n@2 ffffffff-1111-4222-8333-444444444444", nil
		}
		return "", nil
	})
	if got := deskClose([]string{handoffID, "aaaaaaaa-1111-4222-8333-444444444444"}); got != 1 {
		t.Fatalf("got %v", got)
	}
	if joined := strings.Join(*calls, "\n"); !strings.Contains(joined, "kill-window -t @1") || strings.Contains(joined, "@2") {
		t.Fatalf("calls:\n%s", joined)
	}
}

func TestDeskGoneWhenTheSessionIsDeletedOrStale(t *testing.T) {
	e := testEnv(t)
	seen, opened := false, time.Now()
	gone := func(opened time.Time) bool { _, g := e.deskGone(handoffID, &seen, opened); return g }
	if gone(opened) {
		t.Fatal("a window opened before the record was written is gone")
	}
	if !gone(opened.Add(-deskFirstRecord - time.Minute)) {
		t.Fatal("a record that never showed up is kept")
	}
	file := filepath.Join(e.root, "-w", handoffID+".jsonl")
	writeLines(t, file, `{"type":"user"}`)
	if got, g := e.deskGone(handoffID, &seen, opened); g || !seen || got != file {
		t.Fatal("a fresh session is gone")
	}
	age(t, file, deskStale+time.Hour)
	if !gone(opened) {
		t.Fatal("a stale session is kept")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if !gone(opened) {
		t.Fatal("a deleted session is kept")
	}
}

func TestDeskTitle(t *testing.T) {
	if got := deskTitle("  一行\n两行  ", handoffID); got != "一行 两行" {
		t.Fatalf("got %q", got)
	}
	if got := deskTitle("", handoffID); got != "eeeeeeee" {
		t.Fatalf("got %q", got)
	}
}

// 刚起、还没有输出的托管进程（第一条消息之前）：按 meta.json 里记下的 session 认出它托管的会话。
func TestAFreshHostedProcessIsKnownByItsStartedSession(t *testing.T) {
	e := testEnv(t)
	dir := filepath.Join(e.hosts, "k-fresh")
	ready := filepath.Join(dir, "ready")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pid, done := stub(t, `: > "$1"; exec sleep 300`+"\n", ready, hostMark+"=zeta/k-fresh")
	waitFile(t, ready)
	registerStatus(t, e, pid, handoffID, "idle", "")
	mh := startMockHost(t, dir, host.Meta{PID: os.Getpid(), Harness: "claude", Cwd: e.home}, nil, func() {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	})
	if got := jsonObj(t, e.occupancy(handoffID)); got["status"] != "idle" {
		t.Fatalf("without session in meta the fresh process is not ours yet: %v", got)
	}
	mh.setMeta(func(m *host.Meta) { m.Session = handoffID })
	if got := jsonObj(t, e.occupancy(handoffID)); got["status"] != nil {
		t.Fatalf("our fresh process counts as elsewhere: %v", got)
	}
	if released, busy := e.releaseSession(handoffID, 0); released != 1 || busy {
		t.Fatalf("released %d busy %v", released, busy)
	}
	<-done
}

func TestSessionStartHookReleasesOnResume(t *testing.T) {
	e := testEnv(t)
	_, _, done := hosted(t, e, "zeta", handoffID, turnDone...)
	run := func(input string) string {
		var buf strings.Builder
		o := newEmitter(&buf)
		if err := cmdSessionStart(e, o, strings.NewReader(input)); err != nil {
			t.Fatal(err)
		}
		o.flush()
		return buf.String()
	}
	if out := run(`{"session_id":"` + handoffID + `","source":"startup"}`); out != "" || !stillUp(done) {
		t.Fatalf("a startup session touched Zeta: %q", out)
	}
	if out := run(`not json`); out != "" {
		t.Fatalf("bad input printed %q", out)
	}
	if out := run(`{"session_id":"` + handoffID + `","source":"resume"}`); out != "" || !exited(done) {
		t.Fatalf("resume did not release the idle process: %q", out)
	}
	_, _, busyDone := hosted(t, e, "zeta", handoffID, turnOn...)
	if out := run(`{"session_id":"` + handoffID + `","source":"resume"}`); !strings.Contains(out, "systemMessage") || !stillUp(busyDone) {
		t.Fatalf("busy: %q", out)
	}
}

func TestSessionStartHookAgyBusyOutputsProtoJSON(t *testing.T) {
	e := testEnv(t)
	run := func(input string) string {
		var buf strings.Builder
		o := newEmitter(&buf)
		if err := cmdSessionStart(e, o, strings.NewReader(input)); err != nil {
			t.Fatal(err)
		}
		o.flush()
		return buf.String()
	}

	// agy 空闲时照常释放托管进程、无输出
	_, _, idleDone := hosted(t, e, "zeta", handoffID, turnDone...)
	if out := run(`{"conversationId":"` + handoffID + `"}`); out != "" || !exited(idleDone) {
		t.Fatalf("agy idle resume did not release: %q", out)
	}

	// agy 正忙时按 protojson 契约输出 injectSteps，而不是顶层 systemMessage
	_, _, busyDone := hosted(t, e, "zeta", handoffID, turnOn...)
	out := run(`{"conversationId":"` + handoffID + `"}`)
	if !stillUp(busyDone) {
		t.Fatal("agy busy process should stay running")
	}
	var payload struct {
		SystemMessage string `json:"systemMessage"`
		InjectSteps   []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &payload); err != nil {
		t.Fatalf("agy busy output is not valid json: %v (%q)", err, out)
	}
	if payload.SystemMessage != "" {
		t.Fatalf("agy busy output must not use top-level systemMessage: %q", out)
	}
	if len(payload.InjectSteps) != 1 || !strings.Contains(payload.InjectSteps[0].SystemMessage.SystemMessage, "agy --conversation") {
		t.Fatalf("agy busy output injectSteps mismatch: %q", out)
	}
}

// 经核心接管会话：打开时输入栏锁着；接管要等终端那边退出，等的时候同一条连接上后面的请求照样先答。
// 终端那边不肯退（忽略 SIGINT），接管答 stuck，输入栏还锁着。
func TestHandoffThroughCoreDoesNotHoldTheConnection(t *testing.T) {
	old := handoffGrace.Swap(int64(2 * time.Second))
	t.Cleanup(func() { handoffGrace.Store(old) })
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	pid, _ := tui(t, true)
	registerStatus(t, e, pid, handoffID, "idle", "")

	c := startServe(t, e, testIdle)
	c.send(`{"id":1,"method":"conv.open","conv":"a","session":"` + handoffID + `","cwd":` + quote(e.home) + `}`)
	// 打开时先推整份状态，再答
	if s := c.next("conv.state"); s["blocked"] != true {
		t.Fatalf("会话被终端占着，打开时输入栏该锁着：%v", s["blocked"])
	}
	if r := c.next("zeta_reply"); r["ok"] != true {
		t.Fatalf("打开：%v", r)
	}
	c.send(`{"id":2,"method":"conv.handoff","conv":"a"}`)
	c.send(`{"id":3,"method":"conv.occupant","conv":"a"}`)
	first := c.next("zeta_reply")
	if fmt.Sprint(first["id"]) != "3" {
		t.Fatalf("接管还在等终端退出，后面的请求却排在它后面：先答的是 %v", first)
	}
	if occ := first["result"].(obj); occ["status"] != "idle" || occ["hands_over"] != true {
		t.Fatalf("占用：%v", occ)
	}
	second := c.next("zeta_reply")
	if handed := second["result"].(obj); fmt.Sprint(second["id"]) != "2" || handed["handed"] != false || handed["status"] != "stuck" {
		t.Fatalf("接管：%v", second)
	}
	c.send(`{"id":4,"method":"conv.send","conv":"a","text":"一"}`)
	if r := c.next("zeta_reply"); r["ok"] != false {
		t.Fatalf("没接过来却能发消息：%v", r)
	}
}

// deskOpened 跑 deskOpen，结果写成 {"window": 窗口 id 或 null}。
func deskOpened(t *testing.T, e *env, id, cwd string) obj {
	t.Helper()
	window, err := deskOpen(e, id, cwd)
	if err != nil {
		t.Fatal(err)
	}
	return jsonObj(t, obj{"window": window})
}
