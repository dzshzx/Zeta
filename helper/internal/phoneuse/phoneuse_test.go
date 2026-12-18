package phoneuse

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/core"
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
	_, _ = io.WriteString(conn, `{"type":"core_hello","build":1,"version":"v1"}`+"\n")
	line, err := bufio.NewReader(conn).ReadBytes('\n')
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

	provConn, _, err := core.DialExisting(p)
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

// Claude Code 结束 MCP 服务器时直接发 SIGINT，不先关标准输入。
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
	_, err := readLine(bufio.NewReaderSize(strings.NewReader(huge), 4096))
	if err == nil {
		t.Fatal("expected error for oversized line")
	}
}
