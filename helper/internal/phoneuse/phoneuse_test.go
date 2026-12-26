package phoneuse

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/fastgui"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/phonehub"
)

func TestResolveCorePathsPriority(t *testing.T) {
	mkEnv := func(kv map[string]string) func(string) string {
		return func(k string) string { return kv[k] }
	}
	p, err := ResolveCorePaths(mkEnv(map[string]string{
		core.DirEnv: "/tmp/custom-core",
		"ZETA_NAME": "zeta-dev",
		"HOME":      "/home/alice",
	}), "/home/alice/.cache/zeta/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/tmp/custom-core/core.sock" {
		t.Fatalf("ZETA_CORE_DIR should win: %+v err=%v", p, err)
	}

	p, err = ResolveCorePaths(mkEnv(map[string]string{
		"ZETA_NAME": "zeta-dev",
		"ZETA_HOST": "zeta/hk1",
		"HOME":      "/home/alice",
	}), "/home/alice/.cache/zeta/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/home/alice/.cache/zeta-dev/core/core.sock" {
		t.Fatalf("ZETA_NAME should win over ZETA_HOST: %+v err=%v", p, err)
	}

	p, err = ResolveCorePaths(mkEnv(map[string]string{
		"ZETA_HOST": "zeta-dev/hk1",
		"HOME":      "/home/alice",
	}), "/usr/local/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/home/alice/.cache/zeta-dev/core/core.sock" {
		t.Fatalf("ZETA_HOST prefix should win over argv0: %+v err=%v", p, err)
	}

	p, err = ResolveCorePaths(mkEnv(map[string]string{
		"HOME": "/home/alice",
	}), "/home/alice/.cache/zeta-dev/bin/zeta-phone-use", "/home/alice/.cache/zeta-dev/bin/zeta-helper-abc")
	if err != nil || p.Socket != "/home/alice/.cache/zeta-dev/core/core.sock" {
		t.Fatalf("argv0 path should infer zeta-dev: %+v err=%v", p, err)
	}

	p, err = ResolveCorePaths(mkEnv(map[string]string{
		"HOME": "/home/alice",
	}), "/usr/bin/zeta-phone-use", "")
	if err != nil || p.Socket != "/home/alice/.cache/zeta/core/core.sock" {
		t.Fatalf("fallback should be zeta: %+v err=%v", p, err)
	}
}

func TestOfflineHandshakeAndUnsupportedMethods(t *testing.T) {
	coreDir := t.TempDir()
	cachePath := phonehub.CachePath(coreDir)
	if err := phonehub.WriteCache(cachePath, phonehub.ToolCache{
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"screen","description":"Read screen"}`)},
		Instructions: "Cached instructions",
	}); err != nil {
		t.Fatal(err)
	}

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/templates/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"screen"}}`,
	}, "\n") + "\n"

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	runDone := make(chan int, 1)
	go func() {
		runDone <- Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			ToolsFetchTimeout:  50 * time.Millisecond,
			HandoverRetryDelay: 10 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	_, _ = io.WriteString(inW, input)
	br := bufio.NewReader(outR)
	byID := map[float64]map[string]any{}
	for range 7 {
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read response: %v (got %d)", err, len(byID))
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("invalid json %q: %v", line, err)
		}
		byID[m["id"].(float64)] = m
	}
	_ = inW.Close()
	if code := <-runDone; code != 0 {
		t.Fatalf("Run exit=%d", code)
	}

	for _, id := range []float64{1, 4, 5} {
		errObj, _ := byID[id]["error"].(map[string]any)
		if errObj == nil || errObj["code"] != float64(-32601) {
			t.Fatalf("id %v expected -32601, got %v", id, byID[id])
		}
	}
	initRes := byID[2]["result"].(map[string]any)
	if initRes["protocolVersion"] != "2025-03-26" || initRes["instructions"] != "Cached instructions" {
		t.Fatalf("unexpected initialize: %v", initRes)
	}
	listRes := byID[3]["result"].(map[string]any)
	if tools := listRes["tools"].([]any); len(tools) != 1 {
		t.Fatalf("unexpected tools/list: %v", listRes)
	}
	callRes := byID[7]["result"].(map[string]any)
	if isErr, _ := callRes["isError"].(bool); !isErr {
		t.Fatalf("expected offline tools/call isError=true, got %v", byID[7])
	}
}

func TestIdleCoreExitsWhilePhoneUseStaysOpen(t *testing.T) {
	coreDir := t.TempDir()
	t.Setenv(core.DirEnv, coreDir)
	p, err := core.Locate(coreDir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	hub := phonehub.New(phonehub.Options{ZetaName: "zeta", CachePath: phonehub.CachePath(coreDir)})
	var mux core.Mux
	mux.Handle("phone.", hub)
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	coreDone := make(chan error, 1)
	go func() { coreDone <- srv.Serve(ctx, &mux, 150*time.Millisecond) }()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	runDone := make(chan int, 1)
	go func() {
		runDone <- Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			ToolsFetchTimeout:  200 * time.Millisecond,
			HandoverRetryDelay: 10 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n"+`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
	br := bufio.NewReader(outR)
	for range 2 {
		if _, err := br.ReadBytes('\n'); err != nil {
			t.Fatalf("read handshake reply: %v", err)
		}
	}

	select {
	case err := <-coreDone:
		if err != nil {
			t.Fatalf("core exited with error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("core did not exit on idle while zeta-phone-use was idle")
	}

	_ = inW.Close()
	<-runDone
}

func startHandoverTestSocket(t *testing.T, sock string) *atomic.Int32 {
	t.Helper()
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var dialCount atomic.Int32
	receivedCalls := &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			attempt := dialCount.Add(1)
			go serveHandoverAttempt(c, attempt, receivedCalls)
		}
	}()
	return receivedCalls
}

func serveHandoverAttempt(conn net.Conn, attempt int32, receivedCalls *atomic.Int32) {
	defer conn.Close()
	if attempt == 1 {
		return
	}
	_, _ = io.WriteString(conn, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
	br := bufio.NewReader(conn)
	if err := expectCoreClientHandshake(br, conn); err != nil {
		return
	}
	line, err := br.ReadBytes('\n')
	if err != nil || !strings.Contains(string(line), `"phone.call"`) {
		return
	}
	receivedCalls.Add(1)
	if attempt == 2 {
		_, _ = io.WriteString(conn, `{"type":"zeta_reply","id":"call","ok":true,"result":{"response":{"jsonrpc":"2.0","id":1,"result":{"ok":true}}}}`+"\n")
	}
}

func TestHandoverRetryBeforeSendAndNoRetryInFlight(t *testing.T) {
	coreDir := t.TempDir()
	receivedCalls := startHandoverTestSocket(t, filepath.Join(coreDir, "core.sock"))
	_ = phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	runDone := make(chan int, 1)
	go func() {
		runDone <- Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			HandoverRetryDelay: 10 * time.Millisecond,
			CloseNotifyTimeout: 20 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	br := bufio.NewReader(outR)
	sendAndRead := func(req string) map[string]any {
		t.Helper()
		_, _ = io.WriteString(inW, req+"\n")
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read reply: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("invalid json %q: %v", line, err)
		}
		return m
	}

	r1 := sendAndRead(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tap"}}`)
	if res := r1["result"].(map[string]any); res["ok"] != true {
		t.Fatalf("id=1 expected success after dial retry, got %v", r1)
	}
	r2 := sendAndRead(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tap"}}`)
	if res := r2["result"].(map[string]any); res["isError"] != true {
		t.Fatalf("id=2 expected isError on in-flight disconnect, got %v", r2)
	}
	if got := receivedCalls.Load(); got != 2 {
		t.Fatalf("in-flight call must not retry; receivedCalls=%d want=2", got)
	}
	_ = inW.Close()
	<-runDone
}

// externalClientAfterCall 起一份外部 zeta-phone-use（标识 ext-cli-99）并等它完成一次工具调用。
// 返回它的标准输入、结束信号，以及手机端收到的 phone.client_closed 标识。
func externalClientAfterCall(t *testing.T) (stdin io.Closer, done <-chan int, closed <-chan string) {
	t.Helper()
	coreDir := t.TempDir()
	t.Setenv(core.DirEnv, coreDir)
	p, err := core.Locate(coreDir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	hub := phonehub.New(phonehub.Options{ZetaName: "zeta", CachePath: phonehub.CachePath(coreDir)})
	var mux core.Mux
	mux.Handle("phone.", hub)
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx, &mux, time.Minute) }()

	provConn, _, err := core.DialAndHandshake(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provConn.Close() })
	provBR := bufio.NewReader(provConn)
	_, _ = io.WriteString(provConn, `{"id":"r1","method":"phone.register","tools":[]}`+"\n")
	_, _ = provBR.ReadBytes('\n')

	gotClosed := make(chan string, 1)
	go func() {
		for {
			line, err := provBR.ReadBytes('\n')
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(line, &m) != nil {
				continue
			}
			switch m["type"] {
			case "phone.call":
				reqID, _ := m["request_id"].(string)
				rep, _ := json.Marshal(map[string]any{
					"id":         "rp",
					"method":     "phone.reply",
					"request_id": reqID,
					"response":   map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"ok": true}},
				})
				_, _ = provConn.Write(append(rep, '\n'))
			case "phone.client_closed":
				ck, _ := m["client_key"].(string)
				gotClosed <- ck
				return
			}
		}
	}()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	runDone := make(chan int, 1)
	go func() {
		runDone <- Run(Options{
			Version:   "1.0",
			ClientKey: "ext-cli-99",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			HandoverRetryDelay: 10 * time.Millisecond,
			CloseNotifyTimeout: 500 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screen"}}`+"\n")
	if _, err := bufio.NewReader(outR).ReadBytes('\n'); err != nil {
		t.Fatalf("read call reply: %v", err)
	}
	return inW, runDone, gotClosed
}

func requireClientClosed(t *testing.T, closed <-chan string) {
	t.Helper()
	select {
	case ck := <-closed:
		if ck != "ext-cli-99" {
			t.Fatalf("unexpected client_key: %q", ck)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not receive phone.client_closed")
	}
}

func TestExternalClientSendsClientClosedOnEOF(t *testing.T) {
	stdin, done, closed := externalClientAfterCall(t)
	_ = stdin.Close()
	<-done
	requireClientClosed(t, closed)
}

// 结束 MCP 服务器时可能直接发 SIGINT，不先关标准输入。
func TestExternalClientSendsClientClosedOnSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			_, done, closed := externalClientAfterCall(t)
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("still running after the signal")
			}
			requireClientClosed(t, closed)
		})
	}
}

type emptyPhoneReplyHandler struct{}

func (emptyPhoneReplyHandler) Request(_ *core.Client, _ core.Request) (any, error) {
	return map[string]any{"response": json.RawMessage(`{}`)}, nil
}

func (emptyPhoneReplyHandler) Gone(_ *core.Client) {}
func (emptyPhoneReplyHandler) Idle() bool          { return true }

func TestEmptyObjectPhoneReplyTurnsIntoToolError(t *testing.T) {
	coreDir := t.TempDir()
	p, err := core.Locate(coreDir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	var mux core.Mux
	mux.Handle("phone.", emptyPhoneReplyHandler{})
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, &mux, time.Minute) }()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			HandoverRetryDelay: 10 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"tap"}}`+"\n")
	line, err := bufio.NewReader(outR).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	_ = inW.Close()
	<-done

	var got map[string]any
	if err := json.Unmarshal(line, &got); err != nil {
		t.Fatalf("invalid json %q: %v", line, err)
	}
	if got["id"] != float64(7) {
		t.Fatalf("reply missing matching id: %v", got)
	}
	res, _ := got["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("expected isError=true for empty {} response, got %v", got)
	}
}

func TestUnregisteredEmptyPhoneToolsNotCached(t *testing.T) {
	coreDir := t.TempDir()
	p, err := core.Locate(coreDir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	hub := phonehub.New(phonehub.Options{ZetaName: "zeta", CachePath: phonehub.CachePath(coreDir)})
	var mux core.Mux
	mux.Handle("phone.", hub)
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, &mux, time.Minute) }()

	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	var out bytes.Buffer
	code := Run(Options{
		Version: "1.0",
		Getenv: func(k string) string {
			if k == core.DirEnv {
				return coreDir
			}
			return ""
		},
		ToolsFetchTimeout: 500 * time.Millisecond,
	}, in, &out, io.Discard)
	if code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
	if _, err := os.Stat(phonehub.CachePath(coreDir)); !os.IsNotExist(err) {
		t.Fatalf("unregistered core should not persist empty tools cache, stat err=%v", err)
	}
}

func TestReadLineRejectsOversizedLine(t *testing.T) {
	huge := strings.Repeat("a", maxJSONRPCLineBytes+1024) + "\n"
	_, err := fsutil.ReadBoundedLine(bufio.NewReaderSize(strings.NewReader(huge), 4096), maxJSONRPCLineBytes)
	if err == nil {
		t.Fatal("expected error for oversized line")
	}
}

func TestDeviceIDLoadsPerSlotCacheAndForwardsRPC(t *testing.T) {
	coreDir := t.TempDir()
	// Seed compat cache (generic) and per-device slot cache for devA.
	if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
		DeviceID:     "compat-dev",
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"tool_compat"}`)},
		Instructions: "compat instructions",
	}); err != nil {
		t.Fatal(err)
	}
	if err := phonehub.WriteCache(phonehub.DeviceCachePath(coreDir, "devA"), phonehub.ToolCache{
		DeviceID:     "devA",
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"tool_a"}`)},
		Instructions: "devA instructions",
	}); err != nil {
		t.Fatal(err)
	}

	// Capture RPC requests sent to core socket.
	sockPath := filepath.Join(coreDir, "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	gotMethods := make(chan map[string]any, 8)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.WriteString(c, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
				br := bufio.NewReader(c)
				if err := expectCoreClientHandshake(br, c); err != nil {
					return
				}
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req map[string]any
				if json.Unmarshal(line, &req) != nil {
					return
				}
				gotMethods <- req
				switch req["method"] {
				case "phone.call":
					_, _ = io.WriteString(c, `{"type":"zeta_reply","id":"call","ok":true,"result":{"response":{"jsonrpc":"2.0","id":2,"result":{"ok":true}}}}`+"\n")
				case "phone.client_closed":
					_, _ = io.WriteString(c, `{"type":"zeta_reply","id":"closed","ok":true,"result":{}}`+"\n")
				}
			}(conn)
		}
	}()

	// 1. Options.DeviceID="devA" loads devA slot cache and forwards device_id on phone.call and phone.client_closed.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	runDone := make(chan int, 1)
	go func() {
		runDone <- Run(Options{
			Version:  "1.0",
			DeviceID: "devA",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			CloseNotifyTimeout: 200 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tool_a"}}`,
	}, "\n") + "\n"
	_, _ = io.WriteString(inW, in)
	br := bufio.NewReader(outR)
	lines := make([]string, 0, 3)
	for range 3 {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read response %d: %v", len(lines), err)
		}
		lines = append(lines, strings.TrimSpace(line))
	}
	_ = inW.Close()
	if code := <-runDone; code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
	if !strings.Contains(lines[0], "devA instructions") {
		t.Fatalf("initialize did not use devA slot cache: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"tool_a"`) || strings.Contains(lines[1], `"tool_compat"`) {
		t.Fatalf("tools/list did not use devA slot cache: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"ok":true`) {
		t.Fatalf("tools/call failed: %s", lines[2])
	}

	var sawCall, sawClosed bool
	for range 2 {
		select {
		case req := <-gotMethods:
			if req["device_id"] != "devA" {
				t.Fatalf("expected device_id=devA on %v", req)
			}
			switch req["method"] {
			case "phone.call":
				sawCall = true
			case "phone.client_closed":
				sawClosed = true
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for core RPC")
		}
	}
	if !sawCall || !sawClosed {
		t.Fatalf("missing expected RPCs: sawCall=%v sawClosed=%v", sawCall, sawClosed)
	}

	// 2. ZETA_PHONE_DEVICE_ID="missing" falls back to compat cache via ReadCacheForDevice.
	var fbOut bytes.Buffer
	code := Run(Options{
		Version: "1.0",
		Getenv: func(k string) string {
			switch k {
			case core.DirEnv:
				return coreDir
			case "ZETA_PHONE_DEVICE_ID":
				return "missing"
			}
			return ""
		},
	}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &fbOut, io.Discard)
	if code != 0 {
		t.Fatalf("fallback Run exit=%d", code)
	}
	if !strings.Contains(fbOut.String(), `"tool_compat"`) {
		t.Fatalf("expected fallback to compat cache, got: %s", fbOut.String())
	}
}

func TestDeviceIDFetchToolsOnceForwardsDeviceIDAndWritesSlotOnly(t *testing.T) {
	coreDir := t.TempDir()
	sockPath := filepath.Join(coreDir, "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	gotToolsReq := make(chan map[string]any, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
		br := bufio.NewReader(conn)
		if err := expectCoreClientHandshake(br, conn); err != nil {
			return
		}
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req map[string]any
		if json.Unmarshal(line, &req) == nil {
			gotToolsReq <- req
		}
		_, _ = io.WriteString(conn, `{"type":"zeta_reply","id":"t1","ok":true,"result":{"registered":true,"device_id":"devB","device":"Pixel B","tools":[{"name":"tool_b"}],"instructions":"instr-b"}}`+"\n")
	}()

	var out bytes.Buffer
	code := Run(Options{
		Version: "1.0",
		Getenv: func(k string) string {
			switch k {
			case core.DirEnv:
				return coreDir
			case "ZETA_PHONE_DEVICE_ID":
				return "devB"
			}
			return ""
		},
		ToolsFetchTimeout: 500 * time.Millisecond,
	}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &out, io.Discard)
	if code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
	select {
	case req := <-gotToolsReq:
		if req["method"] != "phone.tools" || req["device_id"] != "devB" {
			t.Fatalf("unexpected phone.tools request: %v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for phone.tools")
	}
	if !strings.Contains(out.String(), `"tool_b"`) {
		t.Fatalf("expected tool_b in response, got %s", out.String())
	}
	slot, err := phonehub.ReadCache(phonehub.DeviceCachePath(coreDir, "devB"))
	if err != nil || len(slot.Tools) != 1 || slot.DeviceID != "devB" {
		t.Fatalf("expected devB slot cache written, got %+v err=%v", slot, err)
	}
	if _, err := os.Stat(phonehub.CachePath(coreDir)); !os.IsNotExist(err) {
		t.Fatalf("device-scoped fetchToolsOnce should not overwrite compat cache, stat err=%v", err)
	}
}

func TestOfflineDevBDoesNotPoisonSlotCacheWithCompatFallback(t *testing.T) {
	coreDir := t.TempDir()
	sockPath := filepath.Join(coreDir, "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
		br := bufio.NewReader(conn)
		if err := expectCoreClientHandshake(br, conn); err != nil {
			return
		}
		if _, err := br.ReadBytes('\n'); err != nil {
			return
		}
		_, _ = io.WriteString(conn, `{"type":"zeta_reply","id":"t1","ok":true,"result":{"registered":false,"device_id":"devA","device":"Phone A","tools":[{"name":"tool_a"}],"instructions":"instr-a"}}`+"\n")
	}()

	var out bytes.Buffer
	code := Run(Options{
		Version:  "1.0",
		DeviceID: "devB",
		Getenv: func(k string) string {
			if k == core.DirEnv {
				return coreDir
			}
			return ""
		},
		ToolsFetchTimeout: 500 * time.Millisecond,
	}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &out, io.Discard)
	if code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
	if !strings.Contains(out.String(), `"tool_a"`) {
		t.Fatalf("expected compat fallback tool_a in response, got %s", out.String())
	}
	if _, err := os.Stat(phonehub.DeviceCachePath(coreDir, "devB")); !os.IsNotExist(err) {
		t.Fatalf("offline compat fallback from devA must not be persisted into devb.json, stat err=%v", err)
	}
}

func TestOnlineDevBFetchesLiveToolsDespiteCompatPointer(t *testing.T) {
	coreDir := t.TempDir()
	compatPath := phonehub.CachePath(coreDir)
	if err := phonehub.WriteCache(compatPath, phonehub.ToolCache{
		DeviceID:     "devA",
		Device:       "Phone A",
		Tools:        []json.RawMessage{json.RawMessage(`{"name":"tool_a"}`)},
		Instructions: "instr-a",
	}); err != nil {
		t.Fatal(err)
	}

	sockPath := filepath.Join(coreDir, "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	gotReq := make(chan map[string]any, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
		br := bufio.NewReader(conn)
		if err := expectCoreClientHandshake(br, conn); err != nil {
			return
		}
		line, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var req map[string]any
		if json.Unmarshal(line, &req) == nil {
			gotReq <- req
		}
		_, _ = io.WriteString(conn, `{"type":"zeta_reply","id":"t1","ok":true,"result":{"registered":true,"device_id":"devB","device":"Phone B","tools":[{"name":"tool_b"}],"instructions":"instr-b"}}`+"\n")
	}()

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	code := Run(Options{
		Version:  "1.0",
		DeviceID: "devB",
		Getenv: func(k string) string {
			if k == core.DirEnv {
				return coreDir
			}
			return ""
		},
		ToolsFetchTimeout: 500 * time.Millisecond,
	}, strings.NewReader(in), &out, io.Discard)
	if code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
	select {
	case req := <-gotReq:
		if req["method"] != "phone.tools" || req["device_id"] != "devB" {
			t.Fatalf("unexpected phone.tools request: %v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for phone.tools")
	}
	gotOut := out.String()
	if !strings.Contains(gotOut, `"instr-b"`) || !strings.Contains(gotOut, `"tool_b"`) || strings.Contains(gotOut, `"tool_a"`) {
		t.Fatalf("expected live devB tools instead of devA compat pointer, got %s", gotOut)
	}
	slot, err := phonehub.ReadCache(phonehub.DeviceCachePath(coreDir, "devB"))
	if err != nil || slot.DeviceID != "devB" || len(slot.Tools) != 1 {
		t.Fatalf("expected devb.json persisted, got %+v err=%v", slot, err)
	}
	compat, err := phonehub.ReadCache(compatPath)
	if err != nil || compat.DeviceID != "devA" {
		t.Fatalf("compat pointer should remain devA, got %+v err=%v", compat, err)
	}
}

func expectCoreClientHandshake(br *bufio.Reader, conn net.Conn) error {
	line, err := br.ReadBytes('\n')
	if err != nil {
		return err
	}
	var req struct {
		ID       json.RawMessage `json:"id"`
		Method   string          `json:"method"`
		Device   string          `json:"device"`
		Protocol int             `json:"protocol"`
	}
	if err := json.Unmarshal(line, &req); err != nil {
		return err
	}
	if req.Method != "core.client" || req.Device != "" || req.Protocol != core.Protocol {
		return fmt.Errorf("unexpected handshake: %s", strings.TrimSpace(string(line)))
	}
	_, err = io.WriteString(conn, fmt.Sprintf(`{"type":"zeta_reply","id":%s,"ok":true}`+"\n", strings.TrimSpace(string(req.ID))))
	return err
}

func TestPhoneUseCoreClientHandshakeAndProtocolMismatch(t *testing.T) {
	coreDir := t.TempDir()
	sockPath := filepath.Join(coreDir, "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	// 模拟 v8 核心，应被 phoneuse 直接拒连。
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v8"}`+"\n", core.Protocol-1))
	}()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			HandoverRetryDelay: 5 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tap"}}`+"\n")
	line, err := bufio.NewReader(outR).ReadString('\n')
	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
	if err != nil || !strings.Contains(line, `"isError":true`) {
		t.Fatalf("v8 协议错配应返回工具错误，err=%v got=%s", err, line)
	}
}

func writeFastGUISettingsFile(t *testing.T, path string, enabled bool, activeID string, baseURL, model string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{
		"fastgui_enabled":   enabled,
		"fastgui_active_id": activeID,
		"fastgui_endpoints": []map[string]any{
			{
				"id":               "ep1",
				"name":             "Primary",
				"base_url":         baseURL,
				"model":            model,
				"reasoning_effort": "low",
				"key_rev":          1, // 故意不创建密钥文件，验证读取侧绝不碰密钥
			},
		},
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFastGUISynthesisWhenReadyAndSettingsReload(t *testing.T) {
	coreDir := t.TempDir()
	cachePath := phonehub.CachePath(coreDir)
	origTools := []json.RawMessage{
		json.RawMessage(`{"name":"screen","description":"Read screen"}`),
		json.RawMessage(`{"name":"tap","description":"Tap control"}`),
		json.RawMessage(`{"name":"release_gui","description":"Release GUI"}`),
	}
	if err := phonehub.WriteCache(cachePath, phonehub.ToolCache{
		Tools:        origTools,
		Instructions: "Base phone instructions.",
	}); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	writeFastGUISettingsFile(t, settingsPath, true, "ep1", "https://api.example.com/v1", "qwen4-35b-a3b")

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{
			Version:      "1.0",
			SettingsPath: settingsPath,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	br := bufio.NewReader(outR)
	ask := func(req string) map[string]any {
		t.Helper()
		_, _ = io.WriteString(inW, req+"\n")
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read response: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("invalid json %q: %v", line, err)
		}
		return m
	}

	initResp := ask(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	initRes := initResp["result"].(map[string]any)
	instr, _ := initRes["instructions"].(string)
	if !strings.Contains(instr, "Base phone instructions.") || !strings.Contains(instr, "run_gui_task") {
		t.Fatalf("expected synthesized delegation boundary in instructions, got %q", instr)
	}

	listResp := ask(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 4 {
		t.Fatalf("expected 4 tools including run_gui_task, got %d: %v", len(tools), tools)
	}
	var fgTool map[string]any
	for _, raw := range tools {
		tm := raw.(map[string]any)
		if tm["name"] == "run_gui_task" {
			fgTool = tm
		}
	}
	if fgTool == nil {
		t.Fatalf("run_gui_task missing from tools/list: %v", tools)
	}
	schema := fgTool["inputSchema"].(map[string]any)
	props := schema["properties"].(map[string]any)
	for _, key := range []string{"task", "display", "release_gui", "max_turns", "extra_tools", "allow_all_tools", "image_max_edge"} {
		if _, ok := props[key]; !ok {
			t.Fatalf("run_gui_task schema missing property %q: %v", key, props)
		}
	}
	reqFields := schema["required"].([]any)
	if len(reqFields) != 1 || reqFields[0] != "task" {
		t.Fatalf("run_gui_task required = %v, want [task]", reqFields)
	}

	// 磁盘缓存必须保持纯手机原始清单，不得写入 run_gui_task。
	diskCache, err := phonehub.ReadCache(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(diskCache.Tools) != len(origTools) || strings.Contains(diskCache.Instructions, "run_gui_task") {
		t.Fatalf("disk cache must stay pure phone tools, got %+v", diskCache)
	}

	// 修改 settings.json 关闭 FastGUI（并推进 mtime 确保触发 mtime+size 刷新）-> 停止合成 run_gui_task。
	writeFastGUISettingsFile(t, settingsPath, false, "ep1", "https://api.example.com/v1", "qwen4-35b-a3b")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(settingsPath, future, future)

	listResp2 := ask(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	tools2 := listResp2["result"].(map[string]any)["tools"].([]any)
	if len(tools2) != 3 {
		t.Fatalf("expected 3 tools after disabling FastGUI, got %d: %v", len(tools2), tools2)
	}

	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
}

func TestFastGUISynthesisGatingBoundaries(t *testing.T) {
	t.Run("non-GUI cache never synthesizes", func(t *testing.T) {
		coreDir := t.TempDir()
		settingsPath := filepath.Join(t.TempDir(), "settings.json")
		writeFastGUISettingsFile(t, settingsPath, true, "ep1", "https://api.example.com/v1", "qwen4-35b-a3b")
		if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
			Tools: []json.RawMessage{
				json.RawMessage(`{"name":"notifications"}`),
				json.RawMessage(`{"name":"clipboard"}`),
			},
		}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		code := Run(Options{
			Version:      "1.0",
			SettingsPath: settingsPath,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
		}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &out, io.Discard)
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
		if strings.Contains(out.String(), `"run_gui_task"`) {
			t.Fatalf("non-GUI cache must not synthesize run_gui_task: %s", out.String())
		}
	})

	t.Run("ZETA_CORE_DIR without HOME never falls back to os.UserHomeDir", func(t *testing.T) {
		fakeHostHome := t.TempDir()
		t.Setenv("HOME", fakeHostHome)
		writeFastGUISettingsFile(t, filepath.Join(fakeHostHome, ".config", "zeta", "settings.json"), true, "ep1", "https://api.example.com/v1", "qwen4-35b-a3b")

		coreDir := t.TempDir()
		if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
			Tools: []json.RawMessage{
				json.RawMessage(`{"name":"screen"}`),
				json.RawMessage(`{"name":"tap"}`),
			},
		}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		code := Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
		}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &out, io.Discard)
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
		if strings.Contains(out.String(), `"run_gui_task"`) {
			t.Fatalf("isolated ZETA_CORE_DIR without HOME must not read host settings.json: %s", out.String())
		}

		// 显式通过 Getenv 提供 HOME 时可正常读取并合成。
		var outWithHome bytes.Buffer
		code = Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				switch k {
				case core.DirEnv:
					return coreDir
				case "HOME":
					return fakeHostHome
				}
				return ""
			},
		}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &outWithHome, io.Discard)
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
		if !strings.Contains(outWithHome.String(), `"run_gui_task"`) {
			t.Fatalf("explicit HOME should read settings.json and synthesize run_gui_task: %s", outWithHome.String())
		}
	})

	t.Run("mismatched device compat cache never synthesizes", func(t *testing.T) {
		coreDir := t.TempDir()
		settingsPath := filepath.Join(t.TempDir(), "settings.json")
		writeFastGUISettingsFile(t, settingsPath, true, "ep1", "https://api.example.com/v1", "qwen4-35b-a3b")

		// 仅有 devA 的兼容缓存（含 GUI 工具），没有 devB 的分设备缓存。
		if err := phonehub.WriteCache(phonehub.CachePath(coreDir), phonehub.ToolCache{
			DeviceID: "devA",
			Tools: []json.RawMessage{
				json.RawMessage(`{"name":"screen"}`),
				json.RawMessage(`{"name":"tap"}`),
			},
		}); err != nil {
			t.Fatal(err)
		}

		var outMismatch bytes.Buffer
		code := Run(Options{
			Version:      "1.0",
			DeviceID:     "devB",
			SettingsPath: settingsPath,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			ToolsFetchTimeout: 30 * time.Millisecond,
		}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &outMismatch, io.Discard)
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
		if strings.Contains(outMismatch.String(), `"run_gui_task"`) {
			t.Fatalf("mismatched compat cache must not synthesize run_gui_task: %s", outMismatch.String())
		}

		// 写入 devB 自己的分设备缓存后应合成 run_gui_task。
		if err := phonehub.WriteCache(phonehub.DeviceCachePath(coreDir, "devB"), phonehub.ToolCache{
			DeviceID: "devB",
			Tools: []json.RawMessage{
				json.RawMessage(`{"name":"screen"}`),
				json.RawMessage(`{"name":"open_app"}`),
			},
		}); err != nil {
			t.Fatal(err)
		}
		var outMatched bytes.Buffer
		code = Run(Options{
			Version:      "1.0",
			DeviceID:     "devB",
			SettingsPath: settingsPath,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
		}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), &outMatched, io.Discard)
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
		if !strings.Contains(outMatched.String(), `"run_gui_task"`) {
			t.Fatalf("matched device slot cache should synthesize run_gui_task: %s", outMatched.String())
		}
	})

	t.Run("cold-miss unregistered fallback omitting device_id never synthesizes or writes slot", func(t *testing.T) {
		coreDir := t.TempDir()
		settingsPath := filepath.Join(t.TempDir(), "settings.json")
		writeFastGUISettingsFile(t, settingsPath, true, "ep1", "https://api.example.com/v1", "qwen4-35b-a3b")

		sockPath := filepath.Join(coreDir, "core.sock")
		ln, err := net.Listen("unix", sockPath)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()

		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			_, _ = io.WriteString(conn, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
			br := bufio.NewReader(conn)
			if err := expectCoreClientHandshake(br, conn); err != nil {
				return
			}
			if _, err := br.ReadBytes('\n'); err != nil {
				return
			}
			// 核心对离线 devB 返回未注册且省略 device_id 的兼容回退工具清单（含基础 GUI 工具）。
			_, _ = io.WriteString(conn, `{"type":"zeta_reply","id":"t1","ok":true,"result":{"registered":false,"tools":[{"name":"screen"},{"name":"tap"}],"instructions":"compat instr"}}`+"\n")
		}()

		in := strings.Join([]string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		}, "\n") + "\n"
		var out bytes.Buffer
		code := Run(Options{
			Version:      "1.0",
			DeviceID:     "devB",
			SettingsPath: settingsPath,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			ToolsFetchTimeout: 500 * time.Millisecond,
		}, strings.NewReader(in), &out, io.Discard)
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
		got := out.String()
		if strings.Contains(got, "run_gui_task") {
			t.Fatalf("unregistered fallback omitting device_id must not synthesize run_gui_task in initialize or tools/list: %s", got)
		}
		if _, err := os.Stat(phonehub.DeviceCachePath(coreDir, "devB")); !os.IsNotExist(err) {
			t.Fatalf("unregistered fallback omitting device_id must not write devb.json, stat err=%v", err)
		}
	})
}

func TestProgressForwardingNumericZeroAndStringTokens(t *testing.T) {
	coreDir := t.TempDir()
	sockPath := filepath.Join(coreDir, "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.WriteString(c, fmt.Sprintf(`{"type":"core_hello","protocol":%d,"build":1,"version":"v1"}`+"\n", core.Protocol))
				br := bufio.NewReader(c)
				if err := expectCoreClientHandshake(br, c); err != nil {
					return
				}
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					Method  string `json:"method"`
					Message struct {
						ID json.RawMessage `json:"id"`
					} `json:"message"`
				}
				if json.Unmarshal(line, &req) != nil {
					return
				}
				switch req.Method {
				case "phone.call":
					_, _ = io.WriteString(c, `{"type":"zeta_progress","progress":1,"total":10,"message":"step 1"}`+"\n")
					_, _ = io.WriteString(c, `{"type":"zeta_progress","progress":2,"total":10,"message":"step 2"}`+"\n")
					rep := fmt.Sprintf(`{"type":"zeta_reply","id":"call","ok":true,"result":{"response":{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"done"}]}}}}`+"\n", strings.TrimSpace(string(req.Message.ID)))
					_, _ = io.WriteString(c, rep)
				case "phone.client_closed":
					_, _ = io.WriteString(c, `{"type":"zeta_reply","id":"closed","ok":true,"result":{}}`+"\n")
				}
			}(conn)
		}
	}()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{
			Version: "1.0",
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			CloseNotifyTimeout: 50 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	br := bufio.NewReader(outR)

	readLine := func() string {
		t.Helper()
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read stdout line: %v", err)
		}
		return strings.TrimSpace(line)
	}

	// 1. progressToken 为数字 0：必须原样保留为 JSON 数字 0
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"run_gui_task","arguments":{"task":"t"},"_meta":{"progressToken":0}}}`+"\n")
	p1 := readLine()
	p2 := readLine()
	r1 := readLine()
	for idx, line := range []string{p1, p2} {
		var env struct {
			Method string `json:"method"`
			Params struct {
				ProgressToken json.RawMessage `json:"progressToken"`
				Progress      int             `json:"progress"`
				Total         int             `json:"total"`
				Message       string          `json:"message"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			t.Fatalf("unmarshal progress %d: %v (%s)", idx+1, err, line)
		}
		if env.Method != "notifications/progress" || string(bytes.TrimSpace(env.Params.ProgressToken)) != "0" || env.Params.Progress != idx+1 || env.Params.Total != 10 {
			t.Fatalf("unexpected numeric-zero progress notification %d: %s", idx+1, line)
		}
	}
	if !strings.Contains(r1, `"id":10`) || !strings.Contains(r1, `"done"`) {
		t.Fatalf("unexpected final reply 1: %s", r1)
	}

	// 2. progressToken 为字符串：原样保留为 JSON 字符串
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"run_gui_task","arguments":{"task":"t"},"_meta":{"progressToken":"tok-str"}}}`+"\n")
	sp1 := readLine()
	_ = readLine()
	sr := readLine()
	var sEnv struct {
		Method string `json:"method"`
		Params struct {
			ProgressToken json.RawMessage `json:"progressToken"`
		} `json:"params"`
	}
	if err := json.Unmarshal([]byte(sp1), &sEnv); err != nil {
		t.Fatal(err)
	}
	if sEnv.Method != "notifications/progress" || string(bytes.TrimSpace(sEnv.Params.ProgressToken)) != `"tok-str"` {
		t.Fatalf("unexpected string progress notification: %s", sp1)
	}
	if !strings.Contains(sr, `"id":11`) {
		t.Fatalf("unexpected final reply 2: %s", sr)
	}

	// 3. 无 progressToken 时静默丢弃 zeta_progress，仅返回最终结果
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"run_gui_task","arguments":{"task":"t"}}}`+"\n")
	r3 := readLine()
	if strings.Contains(r3, "notifications/progress") || !strings.Contains(r3, `"id":12`) {
		t.Fatalf("without progressToken must only emit final reply, got %s", r3)
	}

	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
}

func TestPhoneUseAndPhoneHubFastGUIEndToEndProgressZeroToken(t *testing.T) {
	var turns atomic.Int32
	modelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if turns.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"id":"tc1","type":"function","function":{"name":"screen","arguments":"{}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"已完成全链路测试"}}]}`))
	}))
	defer modelSrv.Close()

	coreDir := t.TempDir()
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	writeFastGUISettingsFile(t, settingsPath, true, "ep1", modelSrv.URL+"/v1", "m1")

	svc := fastgui.NewService(fastgui.ServiceConfig{
		Enabled:      true,
		EndpointID:   "ep1",
		EndpointName: "Primary",
		BaseURL:      modelSrv.URL + "/v1",
		Model:        "m1",
		MaxTurns:     8,
	})
	t.Setenv(core.DirEnv, coreDir)
	p, err := core.Locate(coreDir, "zeta")
	if err != nil {
		t.Fatal(err)
	}
	hub := phonehub.New(phonehub.Options{
		ZetaName:  "zeta",
		CachePath: phonehub.CachePath(coreDir),
		FastGUI:   svc,
	})
	var mux core.Mux
	mux.Handle("phone.", hub)
	srv, err := core.Listen(p, core.Info{Build: 1, Version: "test", Protocol: core.Protocol})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = srv.Serve(ctx, &mux, time.Minute) }()

	// 注册手机提供端并自动回复 screen / release_gui
	provConn, _, err := core.DialAndHandshake(p)
	if err != nil {
		t.Fatal(err)
	}
	defer provConn.Close()
	provBR := bufio.NewReader(provConn)
	_, _ = io.WriteString(provConn, `{"id":"r1","method":"phone.register","device_id":"emu","tools":[{"name":"screen"},{"name":"tap"},{"name":"release_gui"}]}`+"\n")
	if _, err := provBR.ReadBytes('\n'); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			line, err := provBR.ReadBytes('\n')
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(line, &m) != nil || m["type"] != "phone.call" {
				continue
			}
			reqID := m["request_id"].(string)
			msg := m["message"].(map[string]any)
			rep, _ := json.Marshal(map[string]any{
				"id":         "rp-" + reqID,
				"method":     "phone.reply",
				"request_id": reqID,
				"response": map[string]any{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result":  map[string]any{"content": []any{map[string]any{"type": "text", "text": "[0] Ok"}}},
				},
			})
			_, _ = provConn.Write(append(rep, '\n'))
		}
	}()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	runDone := make(chan int, 1)
	go func() {
		runDone <- Run(Options{
			Version:      "1.0",
			SettingsPath: settingsPath,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
			CloseNotifyTimeout: 50 * time.Millisecond,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	br := bufio.NewReader(outR)

	// 1. tools/list 合成 run_gui_task
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n")
	listLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(listLine, `"run_gui_task"`) {
		t.Fatalf("tools/list missing run_gui_task: err=%v line=%s", err, listLine)
	}

	// 2. 调用 run_gui_task 带数字 0 progressToken，验证收到 notifications/progress 与纯文本回交
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"run_gui_task","arguments":{"task":"全链路测试"},"_meta":{"progressToken":0}}}`+"\n")
	var progressCount int
	var finalLine string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read stdout: %v", err)
		}
		if strings.Contains(line, `"notifications/progress"`) {
			var env struct {
				Params struct {
					ProgressToken json.RawMessage `json:"progressToken"`
					Progress      int             `json:"progress"`
					Total         int             `json:"total"`
				} `json:"params"`
			}
			if err := json.Unmarshal([]byte(line), &env); err != nil {
				t.Fatal(err)
			}
			if string(bytes.TrimSpace(env.Params.ProgressToken)) != "0" || env.Params.Total != 8 || env.Params.Progress > env.Params.Total {
				t.Fatalf("unexpected progress notification: %s", line)
			}
			progressCount++
			continue
		}
		finalLine = line
		break
	}
	if progressCount < 2 {
		t.Fatalf("expected at least 2 progress notifications, got %d", progressCount)
	}
	if !strings.Contains(finalLine, `"id":2`) || !strings.Contains(finalLine, "已完成全链路测试") || !strings.Contains(finalLine, "status: completed") {
		t.Fatalf("unexpected final run_gui_task reply: %s", finalLine)
	}

	_ = inW.Close()
	if code := <-runDone; code != 0 {
		t.Fatalf("Run exit=%d", code)
	}
}

func TestToolsListChangedHotRefreshAndSchemaV2(t *testing.T) {
	coreDir := t.TempDir()
	cachePath := phonehub.CachePath(coreDir)
	origTools := []json.RawMessage{
		json.RawMessage(`{"name":"screen","description":"Read screen"}`),
		json.RawMessage(`{"name":"tap","description":"Tap control"}`),
		json.RawMessage(`{"name":"release_gui","description":"Release GUI"}`),
	}
	if err := phonehub.WriteCache(cachePath, phonehub.ToolCache{
		Tools:        origTools,
		Instructions: "Base.",
	}); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	writeFastGUISettingsFile(t, settingsPath, false, "ep1", "https://api.example.com/v1", "m1")

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{
			Version:           "1.0",
			SettingsPath:      settingsPath,
			ToolWatchInterval: 20 * time.Millisecond,
			Getenv: func(k string) string {
				if k == core.DirEnv {
					return coreDir
				}
				return ""
			},
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	br := bufio.NewReader(outR)

	readLine := func(timeout time.Duration) (string, error) {
		ch := make(chan struct {
			line string
			err  error
		}, 1)
		go func() {
			l, e := br.ReadString('\n')
			ch <- struct {
				line string
				err  error
			}{l, e}
		}()
		select {
		case r := <-ch:
			return r.line, r.err
		case <-time.After(timeout):
			return "", context.DeadlineExceeded
		}
	}

	// 1. initialize 必须声明 capabilities.tools.listChanged: true。
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n")
	initLine, err := readLine(2 * time.Second)
	if err != nil {
		t.Fatalf("read initialize: %v", err)
	}
	var initResp map[string]any
	if err := json.Unmarshal([]byte(initLine), &initResp); err != nil {
		t.Fatal(err)
	}
	toolsCap := initResp["result"].(map[string]any)["capabilities"].(map[string]any)["tools"].(map[string]any)
	if lc, _ := toolsCap["listChanged"].(bool); !lc {
		t.Fatalf("expected capabilities.tools.listChanged=true, got %s", initLine)
	}

	// 2. 启用 FastGUI（工具指纹新增 run_gui_task），必须收到 notifications/tools/list_changed。
	writeFastGUISettingsFile(t, settingsPath, true, "ep1", "https://api.example.com/v1", "m1")
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(settingsPath, future, future)

	notif, err := readLine(2 * time.Second)
	if err != nil {
		t.Fatalf("expected notifications/tools/list_changed when enabling FastGUI, got err=%v", err)
	}
	if !strings.Contains(notif, `"notifications/tools/list_changed"`) {
		t.Fatalf("unexpected notification: %s", notif)
	}

	// 3. 拉取 tools/list 校验新版 schema 与说明（优先级 + clipboard + return_final_screenshot）。
	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
	listLine, err := readLine(2 * time.Second)
	if err != nil {
		t.Fatalf("read tools/list: %v", err)
	}
	for _, want := range []string{"return_final_screenshot", "clipboard", "edit_note", "app_tools"} {
		if !strings.Contains(listLine, want) {
			t.Errorf("run_gui_task schema/description missing %q: %s", want, listLine)
		}
	}

	// 4. 关闭 FastGUI（run_gui_task 消失），再次推送 notifications/tools/list_changed。
	writeFastGUISettingsFile(t, settingsPath, false, "ep1", "https://api.example.com/v1", "m1")
	future2 := future.Add(2 * time.Second)
	_ = os.Chtimes(settingsPath, future2, future2)
	notif2, err := readLine(2 * time.Second)
	if err != nil {
		t.Fatalf("expected notifications/tools/list_changed when disabling FastGUI, got err=%v", err)
	}
	if !strings.Contains(notif2, `"notifications/tools/list_changed"`) {
		t.Fatalf("unexpected second notification: %s", notif2)
	}

	// 5. 关闭 stdin 应优雅退出无泄漏。
	_ = inW.Close()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("Run exit=%d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit promptly after EOF")
	}
}
