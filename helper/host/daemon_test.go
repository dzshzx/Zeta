package host

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	testName  = "zeta-gotest"
	waitLimit = 15 * time.Second
)

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(ok func() bool) bool {
	deadline := time.Now().Add(waitLimit)
	for time.Now().Before(deadline) {
		if ok() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ok()
}

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "proctree-leader" {
		os.Exit(runProctreeLeader())
	}
	if len(os.Args) > 1 && os.Args[1] == "host-run" {
		cfg, err := ParseDaemonArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cfg.Bridges = map[string]BridgeFunc{
			bridgeproto.HarnessAgy:   testEchoBridge,
			bridgeproto.HarnessCodex: testCodexBridge,
		}
		os.Exit(RunDaemon(cfg))
	}
	os.Exit(m.Run())
}

func testEchoBridge(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	w, err := bridgeproto.NewStreamWriter(stdout, bridgeproto.HarnessAgy, bridgeproto.DirOut)
	if err != nil {
		return 1
	}
	_, _ = w.Write(bridgeproto.Header{SessionID: "agy-sess-1"}, bridgeproto.SessionInitBody{
		Mode: bridgeproto.ModeState{Canonical: "default"},
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := bufio.NewReader(stdin)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				s := strings.TrimSpace(string(line))
				if strings.Contains(s, `"action":"end_session"`) {
					_, _ = fmt.Fprintln(stderr, "bridge bye")
					return
				}
				_, _ = w.Write(bridgeproto.Header{SessionID: "agy-sess-1"}, bridgeproto.NoticeBody{
					Subtype: "bridge_echo",
					Message: s,
				})
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
		return 0
	case <-ctx.Done():
		_, _ = fmt.Fprintln(stderr, "bridge canceled")
		return 143
	}
}

func testCodexBridge(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	badEnv := 0
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "bad-name=") {
			badEnv++
		}
	}
	writeLine := func(s string) {
		_, _ = io.WriteString(stdout, s+"\n")
	}
	helloMsg := fmt.Sprintf("args=%s|t=%s|login=%s|host=%s|bad=%d",
		strings.Join(args, " "), os.Getenv("ZETA_T"), os.Getenv("ZETA_LOGIN"), os.Getenv("ZETA_HOST"), badEnv)
	w, err := bridgeproto.NewStreamWriter(stdout, bridgeproto.HarnessCodex, bridgeproto.DirOut)
	if err != nil {
		return 1
	}
	_, _ = w.Write(bridgeproto.Header{}, bridgeproto.NoticeBody{Subtype: "hello", Message: helloMsg})
	r := bufio.NewReader(stdin)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			s := strings.TrimSpace(string(line))
			switch {
			case strings.Contains(s, `"action":"end_session"`):
				_, _ = fmt.Fprintln(stderr, "bye 再见")
				return 0
			case strings.Contains(s, `"cmd":"emit_state"`):
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","session_id":"sess-live","mode":"acceptEdits","kind":"session_init","payload":{"mode":{"canonical":"acceptEdits"}}}`)
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","ts_ms":1764928800000,"tool_call_id":"call-1","kind":"tool_call","payload":{"tool_call_id":"call-1","tool_name":"Bash","input":{"command":"sleep 1"}}}`)
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","task_id":"t-1","tool_call_id":"call-1","kind":"task_started","payload":{"task_id":"t-1","tool_use_id":"call-1","task_type":"local_bash"}}`)
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","task_count":1,"kind":"background_tasks_changed","payload":{"tasks":[{"task_id":"t-1","task_type":"local_bash"}]}}`)
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","task_id":"t-1","kind":"task_progress","payload":{"task_id":"t-1","status":"running"}}`)
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","request_id":"req-1","tool_call_id":"tu-1","kind":"permission_request","payload":{"request_id":"req-1","tool_call_id":"tu-1","tool_name":"Bash"}}`)
			case strings.Contains(s, `"cmd":"finish_turn"`):
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","task_count":0,"kind":"background_tasks_changed","payload":{"tasks":[]}}`)
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","session_id":"sess-live","lifecycle_state":"completed","kind":"turn_result","payload":{"outcome":"completed"}}`)
			case strings.Contains(s, `"cmd":"stall_stdin"`):
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","kind":"notice","payload":{"subtype":"stalled"}}`)
				<-ctx.Done()
				return 0
			case strings.Contains(s, `"cmd":"ignore_term"`):
				cmd := exec.Command("bash", "-c", `trap '' TERM; echo ready; read -r _`)
				cmd.Env = os.Environ()
				inPipe, inErr := cmd.StdinPipe()
				outPipe, outErr := cmd.StdoutPipe()
				if inErr != nil || outErr != nil || cmd.Start() != nil {
					return 1
				}
				_, _ = bufio.NewReader(outPipe).ReadString('\n')
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","kind":"notice","payload":{"subtype":"ignoring_term"}}`)
				waitErr := cmd.Wait()
				_ = inPipe.Close()
				var exitErr *exec.ExitError
				if errors.As(waitErr, &exitErr) {
					if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
						return 128 + int(ws.Signal())
					}
					return exitErr.ExitCode()
				}
				return 0
			case strings.Contains(s, `"cmd":"big_stderr"`):
				_, _ = io.WriteString(stderr, strings.Repeat("E", 70000)+"\nTAIL_MARKER\n")
				return 3
			default:
				writeLine(`{"bus_protocol":3,"harness":"codex","dir":"out","kind":"notice","payload":{"subtype":"echo"},"got":` + s + `}`)
			}
		}
		if err != nil {
			return 0
		}
	}
}

func setupDaemonTest(t *testing.T, skipLogin bool) (*Manager, string) {
	t.Helper()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".bash_profile"), "export ZETA_LOGIN=yes\necho 'login noise'\n", 0o644)
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "bin")+":"+os.Getenv("PATH"))
	t.Setenv("ZETA_NAME", testName)
	t.Setenv("ZETA_IDLE_STEP", "1")
	for _, k := range []string{"BASH_ENV", "ZETA_HOST", "ZETA_HELPER_BIN", "ZETA_STOP_GRACE", "ZETA_IDLE_LIMIT", "ANTHROPIC_BASE_URL"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	mgr := &Manager{Home: home, Name: testName, SkipLoginShell: skipLogin}
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			_ = mgr.Stop(s.Key, true)
		}
	})
	return mgr, home
}

func waitEvent(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("事件通道提前关闭")
		}
		return ev
	case <-time.After(waitLimit):
		t.Fatal("等待事件超时")
		return nil
	}
}

func TestDaemonStartAttachResume(t *testing.T) {
	mgr, home := setupDaemonTest(t, false)
	cwd := t.TempDir()

	sess, err := mgr.Start(StartOptions{
		Key:     "k1",
		Cwd:     cwd,
		Title:   "初始标题",
		Harness: bridgeproto.HarnessCodex,
		Args:    []string{"--flag", "v1"},
		Env: map[string]string{
			"ZETA_T":   "ok",
			"bad-name": "drop",
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	att, ok := waitEvent(t, sess.Events()).(Attached)
	if !ok || att.Key != "k1" || att.From != 1 || att.Joined || att.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("意外的 Attached: %#v", att)
	}

	helloLine, ok := waitEvent(t, sess.Events()).(Line)
	if !ok || helloLine.N != 1 {
		t.Fatalf("意外的首行: %#v", helloLine)
	}
	_, body, err := bridgeproto.Decode(helloLine.Data)
	if err != nil {
		t.Fatalf("解码 hello: %v", err)
	}
	nb, ok := body.(bridgeproto.NoticeBody)
	if !ok || nb.Subtype != "hello" {
		t.Fatalf("意外 hello body: %#v", body)
	}
	if !strings.Contains(nb.Message, "login=yes") || !strings.Contains(nb.Message, "t=ok") || !strings.Contains(nb.Message, "bad=0") || !strings.Contains(nb.Message, "host="+testName+"/k1") {
		t.Fatalf("环境继承异常: %q", nb.Message)
	}

	entries, err := os.ReadDir(HostDir(home, testName, "k1"))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	gotFiles := map[string]bool{}
	for _, e := range entries {
		gotFiles[e.Name()] = true
	}
	for _, want := range []string{SockFile, OutputFile, ErrFile, MetaFile} {
		if !gotFiles[want] {
			t.Fatalf("缺少托管文件 %s，实际：%v", want, gotFiles)
		}
	}
	if len(gotFiles) != 4 {
		t.Fatalf("托管目录包含多余文件：%v", gotFiles)
	}

	meta, err := ReadMeta(HostDir(home, testName, "k1"))
	if err != nil || meta.PID <= 0 || meta.Cwd != cwd || meta.Title != "初始标题" || meta.Harness != bridgeproto.HarnessCodex || meta.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("meta.json 内容异常: meta=%+v err=%v", meta, err)
	}

	sess.Send([]byte(`{"seq":1}`))
	line2, ok := waitEvent(t, sess.Events()).(Line)
	if !ok || line2.N != 2 || !strings.Contains(string(line2.Data), `"seq":1`) {
		t.Fatalf("意外的第 2 行: %#v", line2)
	}
	sess.Leave()

	sess2, err := mgr.Attach("k1", 3)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	att2, ok := waitEvent(t, sess2.Events()).(Attached)
	if !ok || att2.From != 3 {
		t.Fatalf("意外的 Attach: %#v", att2)
	}
	sess2.Send([]byte(`{"seq":2}`))
	line3, ok := waitEvent(t, sess2.Events()).(Line)
	if !ok || line3.N != 3 || !strings.Contains(string(line3.Data), `"seq":2`) {
		t.Fatalf("意外的第 3 行: %#v", line3)
	}

	if err := mgr.Stop("k1", true); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	exitEv, ok := waitEvent(t, sess2.Events()).(Exit)
	if !ok || exitEv.Code != 0 || exitEv.Reason != "" || !strings.Contains(exitEv.Stderr, "bye 再见") {
		t.Fatalf("意外的 Exit: %#v", exitEv)
	}
	if !waitUntil(func() bool {
		_, err := os.Stat(HostDir(home, testName, "k1"))
		return os.IsNotExist(err)
	}) {
		t.Fatal("退出后未清理托管目录")
	}
}

func TestDaemonJoinAndHeldElsewhere(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	cwd := t.TempDir()

	s1, err := mgr.Start(StartOptions{Key: "first", Cwd: cwd, Harness: bridgeproto.HarnessCodex, Args: []string{"--resume", "sess-join-1"}})
	if err != nil {
		t.Fatalf("Start first: %v", err)
	}
	_ = waitEvent(t, s1.Events())
	_ = waitEvent(t, s1.Events())

	effort := "low"
	if _, err := mgr.UpdateMeta("first", MetaPatch{UserEffort: &effort}); err != nil {
		t.Fatalf("UpdateMeta first: %v", err)
	}
	s2, err := mgr.Start(StartOptions{
		Key:     "second",
		Cwd:     cwd,
		Harness: bridgeproto.HarnessCodex,
		Args:    []string{"--resume", "sess-join-1"},
		OnJoin:  [][]byte{[]byte(`{"order":"on_join"}`)},
		OnJoinFor: func(meta Meta) [][]byte {
			if meta.UserEffort == "" {
				return nil
			}
			return [][]byte{[]byte(`{"order":"on_join_for","had_effort":"` + meta.UserEffort + `"}`)}
		},
	})
	if err != nil {
		t.Fatalf("Start second: %v", err)
	}
	s2.Send([]byte(`{"order":"after_join"}`))

	att2, ok := waitEvent(t, s2.Events()).(Attached)
	if !ok || !att2.Joined || att2.Key != "first" || att2.From != 2 {
		t.Fatalf("应 join 到 first 从第 2 行起，实际: %#v", att2)
	}
	l1, _ := waitEvent(t, s2.Events()).(Line)
	l2, _ := waitEvent(t, s2.Events()).(Line)
	l3, _ := waitEvent(t, s2.Events()).(Line)
	if !strings.Contains(string(l1.Data), `"on_join"`) ||
		!strings.Contains(string(l2.Data), `"had_effort":"low"`) ||
		!strings.Contains(string(l3.Data), `"after_join"`) {
		t.Fatalf("OnJoin/OnJoinFor 顺序错误: l1=%s l2=%s l3=%s", l1.Data, l2.Data, l3.Data)
	}

	s4, err := mgr.Start(StartOptions{Key: "fresh", Cwd: cwd, Harness: bridgeproto.HarnessCodex, Args: []string{"--resume", "sess-join-1"},
		Replace: func(s Snapshot) bool { return s.Key == "first" }})
	if err != nil {
		t.Fatalf("Start fresh: %v", err)
	}
	if att, ok := waitEvent(t, s4.Events()).(Attached); !ok || att.Joined || att.Key != "fresh" {
		t.Fatalf("Replace 应等旧进程退出后另起，实际: %#v", att)
	}
	if DirAlive(HostDir(mgr.home(), mgr.name(), "first")) {
		t.Fatal("旧进程还在跑")
	}

	mgr.HeldElsewhere = func(harness, session string) bool { return session == "sess-elsewhere" }
	s3, err := mgr.Start(StartOptions{Key: "third", Cwd: cwd, Harness: bridgeproto.HarnessCodex, Args: []string{"--resume", "sess-elsewhere"}})
	if err != nil {
		t.Fatalf("Start third: %v", err)
	}
	ex, ok := waitEvent(t, s3.Events()).(Exit)
	if !ok || ex.Reason != ReasonHeldElsewhere || ex.Code != 0 {
		t.Fatalf("应返回 held_elsewhere，实际: %#v", ex)
	}

	s1.Leave()
	s2.Leave()
	_ = mgr.Stop("first", true)
}

func TestDaemonLargeMessageDoesNotBlockControl(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	t.Setenv("ZETA_STOP_GRACE", "0.3")
	cwd := t.TempDir()

	s, err := mgr.Start(StartOptions{Key: "big", Cwd: cwd, Harness: bridgeproto.HarnessCodex})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())

	// 让假 CLI 进入 sleep 60 不再读 stdin
	s.Send([]byte(`{"cmd":"stall_stdin"}`))
	stalled, _ := waitEvent(t, s.Events()).(Line)
	if !strings.Contains(string(stalled.Data), `"stalled"`) {
		t.Fatalf("未进入阻塞态: %s", stalled.Data)
	}

	// 发送 2MB 大消息塞满管道写
	bigPayload := `{"data":"` + strings.Repeat("x", 2*1024*1024) + `"}`
	s.Send([]byte(bigPayload))

	// 控制请求（Snapshot、UpdateMeta、Release）必须快速响应，不被大消息阻塞
	start := time.Now()
	if _, err := mgr.Snapshot("big"); err != nil {
		t.Fatalf("Snapshot 被阻塞或失败: %v", err)
	}
	mode := "plan"
	if m, err := mgr.UpdateMeta("big", MetaPatch{UserMode: &mode}); err != nil || m.UserMode != "plan" {
		t.Fatalf("UpdateMeta 失败: meta=%+v err=%v", m, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("控制请求耗时过长: %v", time.Since(start))
	}

	if err := mgr.Release("big", true); err != nil {
		t.Fatalf("Release: %v", err)
	}
	ex, ok := waitEvent(t, s.Events()).(Exit)
	if !ok || ex.Reason != ReasonReleased {
		t.Fatalf("应收到 ReasonReleased，实际: %#v", ex)
	}
}

func TestDaemonSnapshotAndMetaAtomicUpdate(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	cwd := t.TempDir()

	staleDir := HostDir(home, testName, "stale-old")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}

	s, err := mgr.Start(StartOptions{Key: "snap1", Cwd: cwd, Title: "T1", Harness: bridgeproto.HarnessCodex})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())

	s.Send([]byte(`{"cmd":"emit_state"}`))
	for i := 0; i < 6; i++ {
		_ = waitEvent(t, s.Events())
	}

	mode := "bypassPermissions"
	allowAll := true
	dev := Device{Name: "my-phone"}
	if _, err := mgr.UpdateMeta("snap1", MetaPatch{UserMode: &mode, AllowAll: &allowAll, Client: &dev}); err != nil {
		t.Fatalf("UpdateMeta: %v", err)
	}

	snap, err := mgr.Snapshot("snap1")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if !snap.Busy || snap.Tasks != 1 || len(snap.Pending) != 1 || snap.Mode != "acceptEdits" || snap.Meta.Session != "sess-live" {
		t.Fatalf("快照状态不对: %+v", snap)
	}
	if snap.Meta.UserMode != "bypassPermissions" || !snap.Meta.AllowAll || snap.Meta.Client.Name != "my-phone" {
		t.Fatalf("快照元信息不对: %+v", snap.Meta)
	}
	if len(snap.TaskEvents) != 3 {
		t.Fatalf("期望 3 条 task_events，实际 %d", len(snap.TaskEvents))
	}
	if snap.Attachers != 1 {
		t.Fatalf("期望 attachers=1，实际 %d", snap.Attachers)
	}

	list := mgr.List()
	if len(list) != 1 || list[0].Key != "snap1" {
		t.Fatalf("List 结果异常: %+v", list)
	}
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatal("List 未清理无效旧目录")
	}

	s.Send([]byte(`{"cmd":"finish_turn"}`))
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())
	snap2, err := mgr.Snapshot("snap1")
	if err != nil {
		t.Fatalf("Snapshot2: %v", err)
	}
	if snap2.Busy || snap2.Tasks != 0 || len(snap2.Pending) != 0 {
		t.Fatalf("结束后快照未归零: %+v", snap2)
	}

	s.Leave()
	_ = mgr.Stop("snap1", true)
}

func TestIdleLoopCountsOnlyQuietTicks(t *testing.T) {
	const (
		turnStart = `{"bus_protocol":3,"harness":"codex","dir":"out","session_id":"s1","kind":"session_init","payload":{}}`
		turnEnd   = `{"bus_protocol":3,"harness":"codex","dir":"out","session_id":"s1","lifecycle_state":"completed","kind":"turn_result","payload":{"outcome":"completed"}}`
	)
	synctest.Test(t, func(t *testing.T) {
		home := t.TempDir()
		idleFile := filepath.Join(home, ".config", testName, "idle-minutes")
		writeFile(t, idleFile, "0\n", 0o644)
		d := &daemon{home: home, name: testName, tracker: NewTracker("s1"), doneCh: make(chan struct{}), idleStep: time.Minute, unopenedIdle: time.Minute}
		d.stopStarted = true  // 这里只看它决定停的时刻，不走结束进程的步骤
		defer close(d.doneCh) // 断言失败时也让 idleLoop 结束，不然气泡里留着它会让整个包崩溃
		var stopped atomic.Bool
		go func() { d.idleLoop(); stopped.Store(true) }()
		set := func(f func()) { d.mu.Lock(); f(); d.mu.Unlock() }
		alive := func(what string, after time.Duration) {
			t.Helper()
			time.Sleep(after)
			synctest.Wait()
			if stopped.Load() {
				t.Fatalf("%s时不该退出", what)
			}
		}
		alive("idle-minutes 为 0", time.Hour+time.Second) // 错开半拍，之后每分钟恰好过一拍
		writeFile(t, idleFile, "2\n", 0o644)
		set(func() { d.attachers = 1 })
		alive("有接入方", time.Hour)
		set(func() { d.attachers = 0; d.tracker.Observe([]byte(turnStart)) })
		alive("正在回答", time.Hour)
		set(func() { d.tracker.Observe([]byte(turnEnd)) })
		alive("只闲了一拍", time.Minute)
		set(func() { d.attachers = 1 })
		alive("又有人接入", time.Minute)
		set(func() { d.attachers = 0 })
		alive("重新只闲了一拍", time.Minute)
		time.Sleep(time.Minute)
		synctest.Wait()
		if !stopped.Load() {
			t.Fatal("闲满两拍没退出")
		}
	})
}

func TestIdleLoopUnopenedSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		home := t.TempDir()
		idleFile := filepath.Join(home, ".config", testName, "idle-minutes")
		writeFile(t, idleFile, "0\n", 0o644)
		d := &daemon{home: home, name: testName, tracker: NewTracker(""), written: 1, doneCh: make(chan struct{}), idleStep: time.Minute, unopenedIdle: 3 * time.Minute}
		d.stopStarted = true
		defer close(d.doneCh)
		var stopped atomic.Bool
		go func() { d.idleLoop(); stopped.Store(true) }()
		time.Sleep(time.Hour + time.Second)
		synctest.Wait()
		if stopped.Load() {
			t.Fatal("idle-minutes 为 0 时不该退出")
		}
		d.mu.Lock()
		d.attachers = 1
		d.mu.Unlock()
		writeFile(t, idleFile, "1000\n", 0o644)
		time.Sleep(time.Minute)
		d.mu.Lock()
		d.attachers = 0
		d.mu.Unlock()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if stopped.Load() {
			t.Fatal("没到 unopenedIdle 就退出了")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if !stopped.Load() {
			t.Fatal("过了 unopenedIdle 没退出")
		}
	})
}

func TestDaemonIdleExit(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	t.Setenv("ZETA_IDLE_STEP", "0.05")
	writeFile(t, filepath.Join(home, ".config", testName, "idle-minutes"), "2\n", 0o644)
	cwd := t.TempDir()

	s, err := mgr.Start(StartOptions{Key: "idle1", Cwd: cwd, Harness: bridgeproto.HarnessCodex})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())

	s.Send([]byte(`{"cmd":"emit_state"}`))
	for i := 0; i < 6; i++ {
		_ = waitEvent(t, s.Events())
	}
	s.Leave()

	s2, err := mgr.Attach("idle1", 8)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	_ = waitEvent(t, s2.Events())
	s2.Send([]byte(`{"cmd":"finish_turn"}`))
	_ = waitEvent(t, s2.Events())
	_ = waitEvent(t, s2.Events())
	s2.Leave()

	if !waitUntil(func() bool {
		_, err := os.Stat(HostDir(home, testName, "idle1"))
		return os.IsNotExist(err)
	}) {
		t.Fatal("闲置超时后未自动退出清理目录")
	}
}

func TestDaemonStderrArchive(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	cwd := t.TempDir()

	s, err := mgr.Start(StartOptions{Key: "errcase", Cwd: cwd, Harness: bridgeproto.HarnessCodex})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())
	s.Send([]byte(`{"cmd":"big_stderr"}`))

	ex, ok := waitEvent(t, s.Events()).(Exit)
	if !ok || ex.Code != 3 || !strings.Contains(ex.Stderr, "TAIL_MARKER") {
		t.Fatalf("退出事件异常: %#v", ex)
	}

	stderrDir := filepath.Join(home, ".cache", testName, "stderr")
	var archivePath string
	if !waitUntil(func() bool {
		entries, _ := os.ReadDir(stderrDir)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), "-errcase.log") {
				archivePath = filepath.Join(stderrDir, e.Name())
				return true
			}
		}
		return false
	}) {
		t.Fatal("未生成 stderr 归档文件")
	}
	data, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("ReadFile archive: %v", err)
	}
	if !strings.HasPrefix(string(data), "# zeta: codex 退出码 3") || !strings.Contains(string(data), "TAIL_MARKER") {
		t.Fatalf("归档内容异常，开头=%q", string(data[:min(80, len(data))]))
	}
	if len(data) > archiveStderrMaxBytes+200 {
		t.Fatalf("归档体积超过 64KB 上限: %d", len(data))
	}

	baseTime := time.Now().Add(time.Second)
	for i := 0; i < 24; i++ {
		tmpErr := filepath.Join(t.TempDir(), "e.log")
		_ = os.WriteFile(tmpErr, []byte("err"), 0o644)
		if err := archiveStderr(cacheRoot(home, testName), fmt.Sprintf("k%02d", i), bridgeproto.HarnessCodex, 1, tmpErr, baseTime.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(stderrDir)
	if len(entries) != maxStderrArchives {
		t.Fatalf("期望保留 %d 份 stderr 归档，实际 %d", maxStderrArchives, len(entries))
	}
}

func TestDaemonInProcessBridge(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	cwd := t.TempDir()

	s, err := mgr.Start(StartOptions{
		Key:     "agy1",
		Cwd:     cwd,
		Harness: bridgeproto.HarnessAgy,
		Args:    []string{"--model", "pro"},
	})
	if err != nil {
		t.Fatalf("Start agy bridge: %v", err)
	}
	_ = waitEvent(t, s.Events())
	initLine, ok := waitEvent(t, s.Events()).(Line)
	if !ok || !strings.Contains(string(initLine.Data), `"agy-sess-1"`) {
		t.Fatalf("未收到桥接 init: %#v", initLine)
	}
	// 桥接跑在 host-run 进程里，按进程认托管目录（occupancy.HostDirOf、accounts/agy 的进程归属）读的是它启动时的环境，
	// 所以 ZETA_HOST 必须在起 host-run 时就带上，进程里再 Setenv 在 /proc/<pid>/environ 里看不到。
	meta, err := ReadMeta(HostDir(home, testName, "agy1"))
	if err != nil {
		t.Fatal(err)
	}
	environ, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", meta.PID))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(string(environ), "\x00"), "ZETA_HOST="+testName+"/agy1") {
		t.Fatalf("host-run 进程 %d 启动时的环境里没有 ZETA_HOST", meta.PID)
	}

	s.Send([]byte(`{"hello":"bridge"}`))
	echoLine, ok := waitEvent(t, s.Events()).(Line)
	if !ok || !strings.Contains(string(echoLine.Data), `"bridge_echo"`) {
		t.Fatalf("未收到桥接 echo: %#v", echoLine)
	}

	if err := mgr.Stop("agy1", true); err != nil {
		t.Fatalf("Stop agy1: %v", err)
	}
	ex, ok := waitEvent(t, s.Events()).(Exit)
	if !ok || ex.Code != 0 || !strings.Contains(ex.Stderr, "bridge bye") {
		t.Fatalf("桥接退出异常: %#v", ex)
	}
}

func TestEnvAndLaunchRules(t *testing.T) {
	p := parseLaunchArgs([]string{"--model", "pro", "--resume", "s1"})
	if len(p.args) != 4 || p.resume != "s1" || !p.model {
		t.Fatalf("parseLaunchArgs 异常: %+v", p)
	}
	pFork := parseLaunchArgs([]string{"--resume", "s1", "--fork-session"})
	if pFork.resume != "" || !pFork.fork {
		t.Fatalf("fork-session 应清空 resume: %+v", pFork)
	}

	// resolveHostLang 校验与回退
	installed := func() ([]string, error) { return []string{"C.UTF-8", "zh_CN.utf8"}, nil }
	if got := resolveHostLang("zh_CN.UTF-8", "", installed); got != "zh_CN.UTF-8" {
		t.Fatalf("已安装 locale 应保留，实际: %s", got)
	}
	if got := resolveHostLang("ja_JP.UTF-8", "", installed); got != "C.UTF-8" {
		t.Fatalf("未安装 locale 应回退 C.UTF-8，实际: %s", got)
	}
	if got := resolveHostLang("POSIX", "", installed); got != "C.UTF-8" {
		t.Fatalf("POSIX 应回退 C.UTF-8，实际: %s", got)
	}
	locFile := filepath.Join(t.TempDir(), "locale")
	writeFile(t, locFile, "LANG=zh_CN.UTF-8\n", 0o644)
	if got := resolveHostLang("", locFile, installed); got != "zh_CN.UTF-8" {
		t.Fatalf("应从 default locale 读取，实际: %s", got)
	}
}

func TestStartRejectsUnenterableWorkDir(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	file := filepath.Join(home, "plain-file")
	writeFile(t, file, "x", 0o644)
	for _, cwd := range []string{filepath.Join(home, "missing"), file} {
		_, err := mgr.Start(StartOptions{Key: "nowd", Cwd: cwd, Harness: bridgeproto.HarnessAgy})
		if !errors.Is(err, ErrNoWorkDir) {
			t.Fatalf("%s: 期望 ErrNoWorkDir，得到 %v", cwd, err)
		}
		if _, statErr := os.Stat(HostDir(home, testName, "nowd")); !os.IsNotExist(statErr) {
			t.Fatalf("%s: 不该建托管目录：%v", cwd, statErr)
		}
	}
}

func TestBridgeChildKillReapsMarkedDescendants(t *testing.T) {
	mark := "zeta-test-reap/" + t.Name()
	pidCh := make(chan int, 1)
	waitErr := make(chan error, 1)
	bc := startBridgeChild(func(ctx context.Context, _ []string, _ io.Reader, _, _ io.Writer) int {
		// 子进程报了 ready 之后只用内建命令 read 等着，不再 exec：cmd.Start 返回时它还在 execve 里，exec 途中
		// /proc/<pid>/environ 读出来是空的，按标记找不到它。等到 ready 再交出进程号，Kill 面对的才是已经带着标记在跑的后代。
		cmd := exec.Command("bash", "-c", `trap '' TERM; echo ready; read -r _`)
		cmd.Env = append(os.Environ(), "ZETA_HOST="+mark)
		stdin, inErr := cmd.StdinPipe() // 一直不写不关，read 就一直等着
		stdout, outErr := cmd.StdoutPipe()
		if inErr != nil || outErr != nil || cmd.Start() != nil {
			pidCh <- 0
			return 1
		}
		defer stdin.Close()
		if line, _ := bufio.NewReader(stdout).ReadString('\n'); line != "ready\n" {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			pidCh <- 0
			return 1
		}
		pidCh <- cmd.Process.Pid
		<-ctx.Done()
		// 桥接只取消上下文、不自己杀子进程：子进程能结束只能是 bridgeChild.Kill 按标记发了 SIGKILL。
		waitErr <- cmd.Wait()
		return 0
	}, nil, io.Discard, mark)

	childPID := <-pidCh
	if childPID <= 0 {
		t.Fatal("未能拉起测试子进程")
	}
	t.Cleanup(func() {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
	})

	bc.Kill()
	// 等子进程被回收这一事件，不按秒数轮询 /proc。waitLimit 只是防卡死的上限：子进程没被杀掉时会一直等着不退出。
	var err error
	select {
	case err = <-waitErr:
	case <-time.After(waitLimit):
		t.Fatalf("bridgeChild.Kill 后带 ZETA_HOST=%s 的子进程没有退出：%v", mark, findMarkedPIDs(mark))
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("子进程不是被信号结束的：%v", err)
	}
	if ws, ok := exitErr.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("子进程应被 SIGKILL 结束，实际 %v", err)
	}
	bc.Wait()
	if left := findMarkedPIDs(mark); len(left) != 0 {
		t.Fatalf("bridgeChild.Kill 后仍残留带 ZETA_HOST=%s 的子进程：%v", mark, left)
	}
}

func startInProcessDaemon(t *testing.T, home, key, cwd string, stopGrace, termGrace, unopenedIdle, idleStep time.Duration) (*daemon, <-chan struct{}, *int) {
	t.Helper()
	dir := HostDir(home, testName, key)
	d, err := newDaemon(home, testName, dir, bridgeproto.HarnessCodex, DaemonConfig{
		Key:     key,
		Cwd:     cwd,
		Bridges: map[string]BridgeFunc{bridgeproto.HarnessCodex: testCodexBridge},
	})
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	if stopGrace > 0 {
		d.stopGrace = stopGrace
	}
	if termGrace > 0 {
		d.termGrace = termGrace
	}
	if unopenedIdle > 0 {
		d.unopenedIdle = unopenedIdle
	}
	if idleStep > 0 {
		d.idleStep = idleStep
	}
	ready := make(chan struct{})
	runDone := make(chan struct{})
	exitCode := new(int)
	go func() {
		*exitCode = d.run(func() { close(ready) })
		close(runDone)
	}()
	t.Cleanup(func() {
		d.requestStop(false)
		select {
		case <-runDone:
		case <-time.After(waitLimit):
			d.child.Kill()
		}
	})
	select {
	case <-ready:
	case <-runDone:
		t.Fatalf("托管进程未就绪就退出，退出码 %d", *exitCode)
	case <-time.After(waitLimit):
		t.Fatal("未收到托管进程就绪通知")
	}
	return d, runDone, exitCode
}

func TestDaemonUnopenedIdleLimit(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	idleFile := filepath.Join(home, ".config", testName, "idle-minutes")
	writeFile(t, idleFile, "0\n", 0o644)

	cwd := t.TempDir()
	d, runDone, exitCode := startInProcessDaemon(t, home, "unopened0", cwd, 10*time.Millisecond, 10*time.Millisecond, 25*time.Millisecond, 5*time.Millisecond)
	if d.unopenedIdle != 25*time.Millisecond {
		t.Fatalf("unopenedIdle = %s, want 25ms", d.unopenedIdle)
	}

	s, err := mgr.Attach("unopened0", 1)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())

	snap, err := mgr.Snapshot("unopened0")
	if err != nil || snap.Meta.Session != "" || snap.Attachers != 1 {
		t.Fatalf("断开接入方前快照异常: snap=%+v err=%v", snap, err)
	}

	s.Leave()
	writeFile(t, idleFile, "1000\n", 0o644)
	select {
	case <-runDone:
		if *exitCode != 0 {
			t.Fatalf("daemon 退出码 = %d, want 0", *exitCode)
		}
	case <-time.After(waitLimit):
		t.Fatal("未建出会话的托管进程未按 unopenedIdle 提前自动退出")
	}
	if _, err := os.Stat(HostDir(home, testName, "unopened0")); !os.IsNotExist(err) {
		t.Fatalf("托管目录未清理: %v", err)
	}
}

func TestDaemonTermGraceEscalatesToSIGKILL(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	cwd := t.TempDir()
	d, runDone, exitCode := startInProcessDaemon(t, home, "killterm", cwd, 10*time.Millisecond, 30*time.Millisecond, 0, time.Second)
	if d.unopenedIdle != unopenedIdleLimit {
		t.Fatalf("默认 unopenedIdle 应为 %s，实际 %s", unopenedIdleLimit, d.unopenedIdle)
	}

	s, err := mgr.Attach("killterm", 1)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())

	s.Send([]byte(`{"cmd":"ignore_term"}`))
	ignLine, ok := waitEvent(t, s.Events()).(Line)
	if !ok || !strings.Contains(string(ignLine.Data), `"ignoring_term"`) {
		t.Fatalf("未进入忽略 SIGTERM 状态: %#v", ignLine)
	}

	if err := mgr.Stop("killterm", false); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	ex, ok := waitEvent(t, s.Events()).(Exit)
	wantCode := 128 + int(syscall.SIGKILL)
	if !ok || ex.Code != wantCode {
		t.Fatalf("忽略 SIGTERM 后应升级为 SIGKILL(退出码 %d)，实际: %#v", wantCode, ex)
	}

	select {
	case <-runDone:
		if *exitCode != 0 {
			t.Fatalf("daemon 退出码 = %d, want 0", *exitCode)
		}
	case <-time.After(waitLimit):
		t.Fatal("等待 daemon 收尾退出超时")
	}
	if _, err := os.Stat(HostDir(home, testName, "killterm")); !os.IsNotExist(err) {
		t.Fatalf("托管目录未清理: %v", err)
	}
}

func TestStartReportsEarlyExit(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	for _, tc := range []struct{ bin, reason string }{{"true", "exit status 0"}, {"false", "exit status 1"}} {
		t.Run(tc.bin, func(t *testing.T) {
			bin, err := exec.LookPath(tc.bin)
			if err != nil {
				t.Fatalf("找不到 %s：%v", tc.bin, err)
			}
			mgr.HelperBin = bin
			_, err = mgr.Start(StartOptions{Key: "early-" + tc.bin, Cwd: home, Harness: bridgeproto.HarnessCodex})
			said, ok := errors.AsType[*locales.Error](err)
			if !ok || said.Key != "errHostExited" || said.Args["reason"] != tc.reason {
				t.Fatalf("期望 errHostExited（%s），得到 %#v", tc.reason, err)
			}
		})
	}
}

func TestLinkSendErrorsAndInputAck(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	cwd := t.TempDir()

	s, err := mgr.Start(StartOptions{Key: "ack1", Cwd: cwd, Harness: bridgeproto.HarnessCodex})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = waitEvent(t, s.Events()) // Attached
	_ = waitEvent(t, s.Events()) // init line

	seq, err := s.SendTracked([]byte(`{"seq":42}`))
	if err != nil || seq == 0 {
		t.Fatalf("SendTracked 应成功并返回非零序号: seq=%d err=%v", seq, err)
	}
	var gotAck, gotEcho bool
	for !gotAck || !gotEcho {
		ev := waitEvent(t, s.Events())
		switch e := ev.(type) {
		case InputAck:
			if e.Seq != seq || e.Err != "" {
				t.Fatalf("意外的 InputAck: %+v (want seq=%d, err='')", e, seq)
			}
			gotAck = true
		case Line:
			if strings.Contains(string(e.Data), `"seq":42`) {
				gotEcho = true
			}
		default:
			t.Fatalf("意外事件: %#v", ev)
		}
	}

	s.Leave()
	if err := s.Send([]byte(`{"after":"leave"}`)); !errors.Is(err, ErrLinkClosed) {
		t.Fatalf("Leave 后 Send 应返回 ErrLinkClosed，实际: %v", err)
	}
	if _, err := s.SendTracked([]byte(`{"after":"leave"}`)); !errors.Is(err, ErrLinkClosed) {
		t.Fatalf("Leave 后 SendTracked 应返回 ErrLinkClosed，实际: %v", err)
	}
	_ = mgr.Stop("ack1", true)
}

func TestLinkDisconnectDuringTrackedSendDoesNotPanicDaemon(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	cwd := t.TempDir()

	s, err := mgr.Start(StartOptions{Key: "ack-race", Cwd: cwd, Harness: bridgeproto.HarnessCodex})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	_ = waitEvent(t, s.Events())
	_ = waitEvent(t, s.Events())

	for round := range 8 {
		if round > 0 {
			s, err = mgr.Attach("ack-race", 1)
			if err != nil {
				t.Fatalf("第 %d 轮 Attach 失败（守护进程可能已崩溃）: %v", round, err)
			}
			_ = waitEvent(t, s.Events())
		}
		for i := range 16 {
			_, _ = s.SendTracked([]byte(`{"burst":` + strconv.Itoa(i) + `}`))
		}
		s.Leave()
	}

	check, err := mgr.Attach("ack-race", 1)
	if err != nil {
		t.Fatalf("并发断连压测后守护进程应仍存活可附着: %v", err)
	}
	_ = waitEvent(t, check.Events())
	check.Leave()
	if err := mgr.Stop("ack-race", true); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

func TestStartRejectsInvalidOrEmptyHarness(t *testing.T) {
	mgr, _ := setupDaemonTest(t, true)
	cwd := t.TempDir()
	for _, bad := range []string{"", "claude", "unknown"} {
		if _, err := mgr.Start(StartOptions{Key: "bad-h", Cwd: cwd, Harness: bad}); err == nil {
			t.Fatalf("harness=%q 应被严格拒绝", bad)
		}
	}
}

func TestDirAliveProtectsLiveV8MetaPID(t *testing.T) {
	mgr, home := setupDaemonTest(t, true)
	const liveKey = "v8-live-host"
	liveDir := HostDir(home, testName, liveKey)
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 直接启动 sleep 60：cmd.Start 返回时 execve 已完成，/proc/<pid>/environ 已稳定，
	// 避免 bash 在输出 ready 后二次 exec sleep 期间出现 /proc/<pid>/environ 短暂不可读竞态。
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(), "ZETA_HOST="+testName+"/"+liveKey)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})

	// 写入不含 bus_protocol 且无 host.sock 的旧版 v8 meta.json，模拟升级窗口期仍在运行的旧版托管目录。
	v8Meta := fmt.Sprintf(`{"pid":%d,"harness":"claude","session":"v8-sess-1","cwd":%q,"ultracode":true}`+"\n", cmd.Process.Pid, home)
	writeFile(t, filepath.Join(liveDir, MetaFile), v8Meta, 0o644)

	if !DirAlive(liveDir) {
		t.Fatal("带有效 ZETA_HOST 标记的存活 v8 meta.json PID 必须被 DirAlive 判为存活")
	}
	// List 清理残留目录时绝不能误删存活 v8 目录。
	_ = mgr.List()
	if _, err := os.Stat(liveDir); err != nil {
		t.Fatalf("存活 v8 托管目录被 List 误删: %v", err)
	}

	// 同一个存活 PID 但 ZETA_HOST 标记不匹配的目录应判为死亡并可被 List 清理。
	mismatchDir := HostDir(home, testName, "v8-wrong-mark")
	writeFile(t, filepath.Join(mismatchDir, MetaFile), v8Meta, 0o644)
	if DirAlive(mismatchDir) {
		t.Fatal("ZETA_HOST 标记不匹配的目录不应判为存活")
	}
	_ = mgr.List()
	if _, err := os.Stat(mismatchDir); !os.IsNotExist(err) {
		t.Fatalf("标记不匹配的残留目录未被 List 清理: %v", err)
	}

	// 终止进程后，v8 目录应判为死亡并被 List 清理。
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if DirAlive(liveDir) {
		t.Fatal("进程退出后 DirAlive 应返回 false")
	}
	_ = mgr.List()
	if _, err := os.Stat(liveDir); !os.IsNotExist(err) {
		t.Fatalf("已退出 v8 托管目录未被 List 清理: %v", err)
	}
}

func TestParseLaunchArgsConsumesOptionValues(t *testing.T) {
	got := parseLaunchArgs([]string{
		"--cwd", "--fork-session",
		"--resume", "sess-123",
		"--title", "--fork-session",
		"--append-system-prompt", "--model",
		"--permission-mode", "--resume",
	})
	if got.fork {
		t.Fatalf("--cwd/--title 的参数值 --fork-session 不应被误判为分支开关: %+v", got)
	}
	if got.resume != "sess-123" {
		t.Fatalf("resume = %q, want sess-123", got.resume)
	}
	if got.model {
		t.Fatalf("--append-system-prompt 的参数值 --model 不应被误判为显式模型开关: %+v", got)
	}

	forked := parseLaunchArgs([]string{"--resume", "sess-123", "--fork-session", "--model", "gpt-5.4"})
	if !forked.fork || forked.resume != "" || !forked.model {
		t.Fatalf("真实 --fork-session / --model 解析异常: %+v", forked)
	}
}
