package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

const handoffID = "eeeeeeee-1111-4222-8333-444444444444"

type mockHost struct {
	mu        sync.Mutex
	dir       string
	key       string
	meta      host.Meta
	tracker   *host.Tracker
	ln        net.Listener
	onStop    func()
	released  bool
	snapshots int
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

func (m *mockHost) snapshotCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshots
}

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
		m.snapshots++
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

// hosted 照 host-run 在包 name 的托管目录里摆一个 agy 托管进程：身上带着这个目录的记号（hostMark）并持有 presence 锁，
// 收到 host.sock 的 release/stop 就结束进程，同时监听 host.sock 返回实时状态快照。
func hosted(t *testing.T, e *env, name, session string, lines ...string) (string, int, <-chan struct{}) {
	t.Helper()
	dir := filepath.Join(newEnvAt(e.Home, name).Hosts, "k-"+name+"-"+strconv.Itoa(len(lines)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pid, done := agyProc(t, e, session, "idle", false, harness.HostMark+"="+name+"/"+filepath.Base(dir))
	initSess := ""
	if len(lines) > 0 {
		tr := host.NewTracker("")
		for _, l := range lines {
			tr.Observe([]byte(l))
		}
		initSess = tr.Session()
	}
	startMockHost(t, dir, host.Meta{
		PID:         pid,
		Harness:     bridgeproto.HarnessAgy,
		BusProtocol: bridgeproto.ProtocolVersion,
		Session:     initSess,
		Cwd:         e.Home,
	}, lines, func() {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	})
	return dir, pid, done
}

var (
	turnOn = []string{
		`{"bus_protocol":3,"harness":"agy","dir":"out","kind":"session_init","session_id":"` + handoffID + `","payload":{"session_id":"` + handoffID + `"}}`,
	}
	turnDone = []string{
		`{"bus_protocol":3,"harness":"agy","dir":"out","kind":"session_init","session_id":"` + handoffID + `","payload":{"session_id":"` + handoffID + `"}}`,
		`{"bus_protocol":3,"harness":"agy","dir":"out","kind":"turn_result","session_id":"` + handoffID + `","payload":{"outcome":"completed"}}`,
	}
)

func TestAFreshHostedProcessIsKnownByItsStartedSession(t *testing.T) {
	e := testEnv(t)
	dir := filepath.Join(e.Hosts, "k-fresh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pid, done := agyProc(t, e, handoffID, "idle", false, harness.HostMark+"=zeta/k-fresh")
	mh := startMockHost(t, dir, host.Meta{PID: pid, Harness: bridgeproto.HarnessAgy, BusProtocol: bridgeproto.ProtocolVersion, Cwd: e.Home}, nil, func() {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	})
	if got := jsonObj(t, e.Occupancy(handoffID)); got["status"] != "idle" {
		t.Fatalf("without session in meta the fresh process is not ours yet: %v", got)
	}
	mh.setMeta(func(m *host.Meta) { m.Session = handoffID })
	if got := jsonObj(t, e.Occupancy(handoffID)); got["status"] != nil {
		t.Fatalf("our fresh process counts as elsewhere: %v", got)
	}
	if released, busy := e.ReleaseSession(handoffID); released != 1 || busy {
		t.Fatalf("released %d busy %v", released, busy)
	}
	<-done
}

func TestSessionStartHookReleasesOnResume(t *testing.T) {
	e := testEnv(t)
	_, _, done := hosted(t, e, "zeta", handoffID, turnDone...)
	run := func(input string) string {
		var buf strings.Builder
		o := fsutil.NewEmitter(&buf)
		if err := sessions.CmdSessionStartWithStderr(e, o, strings.NewReader(input), io.Discard); err != nil {
			t.Fatal(err)
		}
		o.Flush()
		return buf.String()
	}
	if out := run(`{"thread_id":"` + handoffID + `","source":"startup"}`); out != "" || !stillUp(done) {
		t.Fatalf("a startup session touched Zeta: %q", out)
	}
	if out := run(`not json`); out != "" {
		t.Fatalf("bad input printed %q", out)
	}
	if out := run(`{"thread_id":"` + handoffID + `","source":"resume"}`); out != "" || !exited(done) {
		t.Fatalf("resume did not release the idle process: %q", out)
	}
	_, _, busyDone := hosted(t, e, "zeta", handoffID, turnOn...)
	if out := run(`{"thread_id":"` + handoffID + `","source":"resume"}`); !strings.Contains(out, "systemMessage") || !stillUp(busyDone) {
		t.Fatalf("busy: %q", out)
	}
}

func TestSessionStartHookAgyBusyOutputsProtoJSON(t *testing.T) {
	e := testEnv(t)
	run := func(input string) string {
		var buf strings.Builder
		o := fsutil.NewEmitter(&buf)
		if err := sessions.CmdSessionStartWithStderr(e, o, strings.NewReader(input), io.Discard); err != nil {
			t.Fatal(err)
		}
		o.Flush()
		return buf.String()
	}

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

func TestHandoffThroughCoreDoesNotHoldTheConnection(t *testing.T) {
	old := harness.HandoffGrace()
	grace := 2 * time.Second
	if testing.Short() {
		grace = 500 * time.Millisecond
	}
	harness.SetHandoffGrace(grace)
	t.Cleanup(func() { harness.SetHandoffGrace(old) })
	e := testEnv(t)
	inProcessCore(t, e, fastWatch)
	_, _ = agyTerminal(t, e, handoffID, "idle", true)

	c := startServe(t, e, testIdle)
	c.send(`{"id":1,"method":"conv.open","conv":"a","session":"` + handoffID + `","cwd":` + quote(e.Home) + `}`)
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
