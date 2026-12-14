package bridgekit

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func TestRPCClientJSONRPC2FlagAndBidirectional(t *testing.T) {
	for _, jsonrpc2 := range []bool{true, false} {
		name := "without_jsonrpc2"
		if jsonrpc2 {
			name = "with_jsonrpc2"
		}
		t.Run(name, func(t *testing.T) {
			runRPCBidirectionalCase(t, jsonrpc2)
		})
	}
}

func runRPCBidirectionalCase(t *testing.T, jsonrpc2 bool) {
	t.Helper()
	srvR, cliW := io.Pipe()
	cliR, srvW := io.Pipe()
	t.Cleanup(func() {
		_ = cliW.Close()
		_ = srvW.Close()
		_ = srvR.Close()
		_ = cliR.Close()
	})

	notifyCh := make(chan string, 1)
	reqCh := make(chan RPCMessage, 1)
	c := NewClient(cliW, cliR, ClientConfig{
		Name:     "test-peer",
		JSONRPC2: jsonrpc2,
		OnNotify: func(method string, params json.RawMessage) {
			notifyCh <- method + ":" + string(params)
		},
		OnRequest: func(id json.RawMessage, method string, params json.RawMessage) {
			reqCh <- RPCMessage{ID: id, Method: method, Params: params}
		},
	})
	defer c.Close()

	rd := bufio.NewReader(srvR)
	assertClientCallRoundTrip(t, c, rd, srvW, jsonrpc2)
	assertClientNotifyNilParams(t, c, rd)
	assertServerNotifyAndRequest(t, c, rd, srvW, notifyCh, reqCh, jsonrpc2)
}

func assertClientCallRoundTrip(t *testing.T, c *Client, rd *bufio.Reader, srvW io.Writer, jsonrpc2 bool) {
	t.Helper()
	callDone := make(chan json.RawMessage, 1)
	callErr := make(chan error, 1)
	go func() {
		res, err := c.Call("ping", map[string]any{"v": 1})
		callDone <- res
		callErr <- err
	}()
	line, err := rd.ReadString('\n')
	if err != nil {
		t.Fatalf("read call: %v", err)
	}
	if strings.Contains(line, `"jsonrpc":"2.0"`) != jsonrpc2 {
		t.Fatalf("line=%q jsonrpc2=%v", line, jsonrpc2)
	}
	var got RPCMessage
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	_, _ = io.WriteString(srvW, `{"id":`+string(got.ID)+`,"result":{"pong":true}}`+"\n")
	if err := <-callErr; err != nil {
		t.Fatalf("Call err: %v", err)
	}
	if res := string(<-callDone); !strings.Contains(res, `"pong":true`) {
		t.Fatalf("Call result = %s", res)
	}
}

func assertClientNotifyNilParams(t *testing.T, c *Client, rd *bufio.Reader) {
	t.Helper()
	nlineCh := make(chan string, 1)
	go func() {
		l, _ := rd.ReadString('\n')
		nlineCh <- l
	}()
	if err := c.Notify("initialized", nil); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	nline := <-nlineCh
	if strings.Contains(nline, `"params"`) || !strings.Contains(nline, `"method":"initialized"`) {
		t.Fatalf("unexpected notify line: %s", nline)
	}
}

func assertServerNotifyAndRequest(t *testing.T, c *Client, rd *bufio.Reader, srvW io.Writer, notifyCh <-chan string, reqCh <-chan RPCMessage, jsonrpc2 bool) {
	t.Helper()
	_, _ = io.WriteString(srvW, `{"method":"evt/note","params":{"k":2}}`+"\n")
	select {
	case gotN := <-notifyCh:
		if gotN != `evt/note:{"k":2}` {
			t.Fatalf("notify = %q", gotN)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting notify")
	}

	rlineCh := make(chan string, 1)
	go func() {
		l, _ := rd.ReadString('\n')
		rlineCh <- l
	}()
	_, _ = io.WriteString(srvW, `{"id":"srv-1","method":"ask","params":{"q":"ok"}}`+"\n")
	select {
	case req := <-reqCh:
		if IDKey(req.ID) != "s:srv-1" || req.Method != "ask" {
			t.Fatalf("unexpected req: %+v", req)
		}
		if err := c.Reply(req.ID, map[string]any{"ans": "yes"}); err != nil {
			t.Fatalf("Reply: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting request")
	}
	rline := <-rlineCh
	if !strings.Contains(rline, `"id":"srv-1"`) || !strings.Contains(rline, `"ans":"yes"`) {
		t.Fatalf("unexpected reply line: %s", rline)
	}
	if strings.Contains(rline, `"jsonrpc":"2.0"`) != jsonrpc2 {
		t.Fatalf("reply jsonrpc2 mismatch: %s", rline)
	}
}

func TestRPCClientTimeoutLateHandlerAndRecovery(t *testing.T) {
	synctest.Test(t, testRPCClientTimeoutLateHandlerAndRecovery)
}

func testRPCClientTimeoutLateHandlerAndRecovery(t *testing.T) {
	srvR, cliW := io.Pipe()
	cliR, srvW := io.Pipe()
	t.Cleanup(func() {
		_ = cliW.Close()
		_ = srvW.Close()
		_ = srvR.Close()
		_ = cliR.Close()
	})

	c := NewClient(cliW, cliR, ClientConfig{
		Name:     "mock-rpc",
		JSONRPC2: true,
		DefaultTimeout: func(method string) time.Duration {
			if method == "slow/op" {
				return 40 * time.Millisecond
			}
			return 0
		},
	})
	defer c.Close()

	rd := bufio.NewReader(srvR)
	lateCh := make(chan RPCMessage, 1)

	reqLineCh := make(chan string, 1)
	go func() {
		line, _ := rd.ReadString('\n')
		reqLineCh <- line
	}()

	_, err := c.CallWithTimeout("slow/open", map[string]any{"a": 1}, 40*time.Millisecond, func(m RPCMessage) {
		lateCh <- m
	})
	if err == nil || !strings.Contains(err.Error(), "mock-rpc slow/open timed out") {
		t.Fatalf("want timeout error, got %v", err)
	}
	var req RPCMessage
	if err := json.Unmarshal([]byte(<-reqLineCh), &req); err != nil {
		t.Fatalf("unmarshal req: %v", err)
	}

	_, _ = io.WriteString(srvW, `{"jsonrpc":"2.0","id":`+string(req.ID)+`,"result":{"sessionId":"late-1"}}`+"\n")
	select {
	case m := <-lateCh:
		if !strings.Contains(string(m.Result), `"late-1"`) {
			t.Fatalf("unexpected late result: %s", m.Result)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("late handler was not invoked")
	}

	go func() {
		line, _ := rd.ReadString('\n')
		reqLineCh <- line
	}()
	if _, err := c.Call("slow/op", nil); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want default timeout error, got %v", err)
	}
	var slowReq RPCMessage
	_ = json.Unmarshal([]byte(<-reqLineCh), &slowReq)
	_, _ = io.WriteString(srvW, `{"jsonrpc":"2.0","id":`+string(slowReq.ID)+`,"result":{}}`+"\n")

	go func() {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		var m RPCMessage
		if json.Unmarshal([]byte(line), &m) == nil {
			_, _ = io.WriteString(srvW, `{"jsonrpc":"2.0","id":`+string(m.ID)+`,"result":{"ok":true}}`+"\n")
		}
	}()
	raw, err := c.Call("fast/op", map[string]any{})
	if err != nil || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("subsequent call failed: raw=%s err=%v", raw, err)
	}
}

func TestRPCClientPeerExitFailsPendingAndSubsequentCalls(t *testing.T) {
	srvR, cliW := io.Pipe()
	cliR, srvW := io.Pipe()
	c := NewClient(cliW, cliR, ClientConfig{Name: "codex app-server"})

	errCh := make(chan error, 1)
	go func() {
		_, err := c.Call("turn/start", map[string]any{"threadId": "t1"})
		errCh <- err
	}()
	line, err := bufio.NewReader(srvR).ReadString('\n')
	if err != nil || !strings.Contains(line, `"method":"turn/start"`) {
		t.Fatalf("read req: %q %v", line, err)
	}
	_ = srvW.Close()

	select {
	case err := <-errCh:
		if err == nil || err.Error() != "codex app-server exited" {
			t.Fatalf("want exit error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pending call did not unblock on peer exit")
	}
	<-c.Done()
	if _, err := c.Call("ping", nil); err == nil {
		t.Fatal("Call after exit must fail")
	}
	if err := c.Notify("ping", nil); err == nil {
		t.Fatal("Notify after exit must fail")
	}
	_ = cliW.Close()
	_ = srvR.Close()
}

func TestStartClientCloseKillsStubbornProcessGroup(t *testing.T) {
	tmp := t.TempDir()
	childPIDFile := filepath.Join(tmp, "child.pid")
	readyFile := filepath.Join(tmp, "ready")

	// 忽略 SIGTERM 并派生同样忽略 SIGTERM 的孙进程，输出一行通知就绪；Close 必须通过 Setpgid 把整个进程组强杀。
	script := `trap '' TERM
(trap '' TERM; exec sleep 60) &
child_pid=$!
printf '%s\n' "$child_pid" > "` + childPIDFile + `"
printf '{"method":"ready"}\n'
touch "` + readyFile + `"
wait`

	readyCh := make(chan struct{}, 1)
	c, err := StartClient(StartConfig{
		Bin:  "bash",
		Args: []string{"-c", script},
		Cwd:  tmp,
		Client: ClientConfig{
			Name:       "stubborn",
			CloseGrace: 60 * time.Millisecond,
			KillWait:   2 * time.Second,
			OnNotify: func(method string, _ json.RawMessage) {
				if method == "ready" {
					select {
					case readyCh <- struct{}{}:
					default:
					}
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("StartClient: %v", err)
	}

	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		c.Close()
		t.Fatal("stubborn script did not signal ready")
	}

	rawChildPID, err := os.ReadFile(childPIDFile)
	if err != nil {
		c.Close()
		t.Fatalf("read child pid: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(rawChildPID)))
	if err != nil || childPID <= 0 {
		c.Close()
		t.Fatalf("bad child pid %q: %v", rawChildPID, err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
	})

	// 并发调用 Close 必须幂等且全部阻塞到清理完成
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Close()
		}()
	}
	wg.Wait()

	select {
	case <-c.Done():
	default:
		t.Fatal("Close returned before readLoop and process exited")
	}
	// 孙进程虽不在直接子进程 Wait 范围内，但已收到 -pgid 的 SIGKILL，内核回收后应不可存活
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(childPID, 0); err != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("grandchild process %d survived process-group kill", childPID)
}

func TestRPCClientCallOrderedRepliesInWireOrder(t *testing.T) {
	srvR, cliW := io.Pipe()
	cliR, srvW := io.Pipe()
	t.Cleanup(func() {
		_ = cliW.Close()
		_ = srvW.Close()
		_ = srvR.Close()
		_ = cliR.Close()
	})
	var (
		mu  sync.Mutex
		log []string
	)
	record := func(s string) {
		mu.Lock()
		log = append(log, s)
		mu.Unlock()
	}
	notified := make(chan struct{})
	c := NewClient(cliW, cliR, ClientConfig{
		Name: "ordered",
		OnNotify: func(method string, _ json.RawMessage) {
			record("notify:" + method)
			close(notified)
		},
	})
	defer c.Close()

	go func() {
		line, err := bufio.NewReader(srvR).ReadString('\n')
		if err != nil {
			return
		}
		var m RPCMessage
		if json.Unmarshal([]byte(line), &m) == nil {
			// 应答与通知背靠背写出，模拟子进程连续输出。
			_, _ = io.WriteString(srvW, `{"id":`+string(m.ID)+`,"result":{"stopReason":"end_turn"}}`+"\n"+`{"method":"after/reply"}`+"\n")
		}
	}()
	var calls int
	raw, err := c.CallOrdered("session/prompt", nil, func(raw json.RawMessage, err error) {
		calls++
		if err != nil || !strings.Contains(string(raw), "end_turn") {
			t.Errorf("onReply 收到 raw=%s err=%v", raw, err)
		}
		record("reply")
	})
	if err != nil || !strings.Contains(string(raw), "end_turn") {
		t.Fatalf("CallOrdered 返回 raw=%s err=%v", raw, err)
	}
	if calls != 1 {
		t.Fatalf("onReply 调用 %d 次，期望 1 次", calls)
	}
	<-notified
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(log, ",") != "reply,notify:after/reply" {
		t.Fatalf("回调顺序 = %v，期望应答在后续通知之前", log)
	}
}

func TestRPCClientCallOrderedFailurePathsCallOnReplyOnce(t *testing.T) {
	synctest.Test(t, testRPCClientCallOrderedFailurePathsCallOnReplyOnce)
}

func testRPCClientCallOrderedFailurePathsCallOnReplyOnce(t *testing.T) {
	srvR, cliW := io.Pipe()
	cliR, srvW := io.Pipe()
	c := NewClient(cliW, cliR, ClientConfig{
		Name: "ordered",
		DefaultTimeout: func(method string) time.Duration {
			return map[string]time.Duration{"slow": 20 * time.Millisecond}[method]
		},
	})
	t.Cleanup(func() {
		_ = cliW.Close()
		_ = srvR.Close()
		c.Close()
	})
	rd := bufio.NewReader(srvR)
	callOnce := func(method string) ([]error, error) {
		var got []error
		_, err := c.CallOrdered(method, nil, func(_ json.RawMessage, err error) { got = append(got, err) })
		return got, err
	}
	check := func(what string, err error, got []error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s：返回错误 %v，期望含 %q", what, err, want)
		}
		if len(got) != 1 || got[0] == nil || got[0].Error() != err.Error() {
			t.Fatalf("%s：onReply 收到 %v，期望恰好一次且错误相同", what, got)
		}
	}

	// 同一个服务端协程依次读两条请求：第一条（slow）不回，第二条读到后关掉输出，模拟子进程退出。
	go func() {
		_, _ = rd.ReadString('\n')
		_, _ = rd.ReadString('\n')
		_ = srvW.Close()
	}()
	got, err := callOnce("slow")
	check("超时", err, got, "timed out")

	got, err = callOnce("session/prompt")
	check("子进程退出", err, got, "ordered exited")

	<-c.Done()
	got, err = callOnce("session/prompt")
	check("退出后再调用", err, got, "ordered exited")
}

func TestClientOnCloseRunsOnceBeforeCloseReturns(t *testing.T) {
	srvR, cliW := io.Pipe()
	t.Cleanup(func() {
		_ = cliW.Close()
		_ = srvR.Close()
	})
	var calls atomic.Int32
	c := NewClient(cliW, nil, ClientConfig{
		OnClose: func() {
			calls.Add(1)
		},
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Close()
			if calls.Load() != 1 {
				t.Errorf("OnClose calls = %d after Close returned, want 1", calls.Load())
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("final OnClose calls = %d, want 1", calls.Load())
	}
}

func TestMergeEnvDeduplicatesOverrides(t *testing.T) {
	got := mergeEnv(
		[]string{"PATH=/usr/bin", "NO_PROXY=corp.local", "BROWSER=firefox"},
		[]string{"NO_PROXY=corp.local,127.0.0.1,localhost", "EXTRA=1"},
	)
	var noProxyCount, browserCount int
	var noProxyVal string
	for _, kv := range got {
		if strings.HasPrefix(kv, "NO_PROXY=") {
			noProxyCount++
			noProxyVal = strings.TrimPrefix(kv, "NO_PROXY=")
		}
		if kv == "BROWSER=firefox" {
			browserCount++
		}
	}
	if noProxyCount != 1 || noProxyVal != "corp.local,127.0.0.1,localhost" {
		t.Fatalf("NO_PROXY count=%d val=%q (env=%v)", noProxyCount, noProxyVal, got)
	}
	if browserCount != 1 {
		t.Fatalf("untouched key missing: env=%v", got)
	}
}
