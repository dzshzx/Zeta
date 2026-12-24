package fastgui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestJSONRPCMCPClient_InitializeListCallAndTimeout(t *testing.T) {
	cConn, sConn := net.Pipe()
	client := NewJSONRPCMCPClient(cConn)
	defer func() {
		_ = client.Close()
		_ = sConn.Close()
	}()

	// Fake NDJSON MCP server in background goroutine.
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		sc := bufio.NewScanner(sConn)
		for sc.Scan() {
			var req struct {
				ID     int64          `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if err := json.Unmarshal(sc.Bytes(), &req); err != nil || req.ID == 0 {
				continue
			}
			var resp any
			switch req.Method {
			case "initialize":
				resp = map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"protocolVersion": mcpProtocolVersion}}
			case "tools/list":
				resp = map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
					"tools": []map[string]any{{"name": "screen", "description": "look"}},
				}}
			case "tools/call":
				if req.Params["name"] == "hang" {
					// Intentionally never reply to test non-blocking context timeout.
					continue
				}
				resp = map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": "hello"}},
				}}
			}
			if resp != nil {
				b, _ := json.Marshal(resp)
				_, _ = sConn.Write(append(b, '\n'))
			}
		}
	}()

	ctx := context.Background()
	if err := client.Initialize(ctx, "test", "1.0"); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	tools, err := client.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "screen" {
		t.Fatalf("ListTools = %+v, err=%v", tools, err)
	}
	res, err := client.CallTool(ctx, "screen", map[string]any{"observe_mode": "tree"})
	if err != nil || len(res.Blocks) != 1 || res.Blocks[0].Text != "hello" {
		t.Fatalf("CallTool = %+v, err=%v", res, err)
	}

	// Dead/hung bridge tool call MUST return DeadlineExceeded cleanly instead of blocking forever.
	tCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_, err = client.CallTool(tCtx, "hang", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded on hung tool, got %v", err)
	}

	_ = client.Close()
	_ = sConn.Close()
	<-srvDone
}

func TestJSONRPCMCPClient_ClosedErrWrapsCause(t *testing.T) {
	cConn, sConn := net.Pipe()
	client := NewJSONRPCMCPClient(cConn)
	_ = sConn.Close()
	_ = client.Close()

	cause := errors.New("broken pipe")
	wrapped := client.closedErr(cause)
	if !errors.Is(wrapped, ErrRPCClosed) || !errors.Is(wrapped, cause) {
		t.Fatalf("closedErr must wrap both ErrRPCClosed and cause, got %v", wrapped)
	}
	_, err := client.CallTool(context.Background(), "screen", nil)
	if !errors.Is(err, ErrRPCClosed) {
		t.Fatalf("expected ErrRPCClosed after Close, got %v", err)
	}
}

func TestJSONRPCMCPClient_SendsCancelledNotificationOnTimeoutAndCancel(t *testing.T) {
	cConn, sConn := net.Pipe()
	client := NewJSONRPCMCPClient(cConn)
	defer func() {
		_ = client.Close()
		_ = sConn.Close()
	}()

	type cancelEvent struct {
		requestID int64
		reason    string
	}
	cancelledCh := make(chan cancelEvent, 4)
	orderCh := make(chan string, 8)
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		sc := bufio.NewScanner(sConn)
		for sc.Scan() {
			var msg struct {
				ID     int64          `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
				continue
			}
			if msg.ID == 0 {
				if msg.Method == "notifications/cancelled" {
					reqID, _ := msg.Params["requestId"].(float64)
					reason, _ := msg.Params["reason"].(string)
					orderCh <- "cancelled"
					cancelledCh <- cancelEvent{requestID: int64(reqID), reason: reason}
				}
				continue
			}
			name, _ := msg.Params["name"].(string)
			orderCh <- name
			if name == "hang" {
				continue
			}
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": "released"}},
				},
			})
			_, _ = sConn.Write(append(resp, '\n'))
		}
	}()

	// 1. Timeout sends notifications/cancelled BEFORE CallTool returns, so follow-up release_gui arrives after it.
	tCtx, tCancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	_, err := client.CallTool(tCtx, "hang", nil)
	tCancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	ev := <-cancelledCh
	if ev.requestID != 1 || ev.reason != "request timed out" {
		t.Fatalf("unexpected cancel notification on timeout: %+v", ev)
	}

	res, err := client.CallTool(context.Background(), "release_gui", map[string]any{"close_background": false})
	if err != nil || len(res.Blocks) == 0 || res.Blocks[0].Text != "released" {
		t.Fatalf("release_gui after cancelled timeout failed: %+v, err=%v", res, err)
	}
	// Verify wire ordering: hang -> cancelled -> release_gui.
	gotOrder := []string{<-orderCh, <-orderCh, <-orderCh}
	if gotOrder[0] != "hang" || gotOrder[1] != "cancelled" || gotOrder[2] != "release_gui" {
		t.Fatalf("expected wire order [hang cancelled release_gui], got %v", gotOrder)
	}

	// 2. Explicit context cancellation sends notifications/cancelled with "request cancelled".
	cCtx, cCancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cCancel()
	}()
	_, err = client.CallTool(cCtx, "hang", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected Canceled, got %v", err)
	}
	ev2 := <-cancelledCh
	if ev2.requestID != 3 || ev2.reason != "request cancelled" {
		t.Fatalf("unexpected cancel notification on cancel: %+v", ev2)
	}

	_ = client.Close()
	_ = sConn.Close()
	<-srvDone
}

func TestJSONRPCMCPClient_CancelWriteDoesNotBlockWhenPeerWedged(t *testing.T) {
	cConn, sConn := net.Pipe()
	client := NewJSONRPCMCPClient(cConn)

	// Read only the first request, then intentionally stop reading sConn (wedged peer).
	firstRead := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		_, _ = sConn.Read(buf)
		close(firstRead)
	}()

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := client.CallTool(ctx, "hang", nil)
	<-firstRead
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("CallTool blocked too long on wedged peer cancel write: %s", elapsed)
	}
	// Close must unblock the background cancel write cleanly with zero goroutine leak.
	_ = client.Close()
	_ = sConn.Close()
}

func TestJSONRPCMCPClient_ConcurrentCancelAndCloseRaceFree(t *testing.T) {
	for range 20 {
		cConn, sConn := net.Pipe()
		client := NewJSONRPCMCPClient(cConn)
		go func() {
			buf := make([]byte, 4096)
			for {
				if _, err := sConn.Read(buf); err != nil {
					return
				}
			}
		}()

		ctx, cancel := context.WithCancel(context.Background())
		callDone := make(chan struct{})
		go func() {
			defer close(callDone)
			_, _ = client.CallTool(ctx, "hang", nil)
		}()
		time.Sleep(time.Millisecond)
		// Race cancel and Close concurrently; -race must report zero WaitGroup/data races.
		cancel()
		_ = client.Close()
		<-callDone
		_ = sConn.Close()
	}
}

type blockingWriteRWC struct {
	closed     chan struct{}
	closeOnce  sync.Once
	writeCount atomic.Int32
}

func newBlockingWriteRWC() *blockingWriteRWC {
	return &blockingWriteRWC{closed: make(chan struct{})}
}

func (b *blockingWriteRWC) Read(_ []byte) (int, error) {
	<-b.closed
	return 0, io.EOF
}

func (b *blockingWriteRWC) Write(p []byte) (int, error) {
	// Allow the first call's request frame through, then block on the cancel frame until Close.
	if b.writeCount.Add(1) == 1 {
		return len(p), nil
	}
	<-b.closed
	return 0, io.ErrClosedPipe
}

func (b *blockingWriteRWC) Close() error {
	b.closeOnce.Do(func() { close(b.closed) })
	return nil
}

func TestJSONRPCMCPClient_FollowUpCallHonorsTimeoutWhenCancelWriteWedged(t *testing.T) {
	// 1. net.Pipe (supports SetWriteDeadline): cancel write aborts at grace and releases writeSem.
	cConn, sConn := net.Pipe()
	client := NewJSONRPCMCPClient(cConn)
	firstRead := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		_, _ = sConn.Read(buf)
		close(firstRead)
	}()

	hangCtx, hangCancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	_, err := client.CallTool(hangCtx, "hang", nil)
	hangCancel()
	<-firstRead
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on hang, got %v", err)
	}

	relStart := time.Now()
	relCtx, relCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	_, relErr := client.CallTool(relCtx, "release_gui", map[string]any{"close_background": false})
	relCancel()
	if relErr == nil {
		t.Fatal("expected follow-up release_gui on wedged pipe to fail with timeout/deadline")
	}
	if elapsed := time.Since(relStart); elapsed > 400*time.Millisecond {
		t.Fatalf("follow-up release_gui ignored ctx timeout on net.Pipe: %s", elapsed)
	}
	_ = client.Close()
	_ = sConn.Close()

	// 2. Non-deadline io.ReadWriteCloser (e.g., raw stdio pipe): stuck cancel write holds writeSem,
	//    yet follow-up CallTool(relCtx) still exits promptly on relCtx.Done().
	raw := newBlockingWriteRWC()
	client2 := NewJSONRPCMCPClient(raw)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 30*time.Millisecond)
	_, err2 := client2.CallTool(ctx2, "hang", nil)
	cancel2()
	if !errors.Is(err2, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on raw pipe hang, got %v", err2)
	}

	relStart2 := time.Now()
	relCtx2, relCancel2 := context.WithTimeout(context.Background(), 80*time.Millisecond)
	_, relErr2 := client2.CallTool(relCtx2, "release_gui", map[string]any{"close_background": false})
	relCancel2()
	if !errors.Is(relErr2, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded for follow-up release_gui on raw pipe, got %v", relErr2)
	}
	if elapsed := time.Since(relStart2); elapsed > 400*time.Millisecond {
		t.Fatalf("follow-up release_gui deadlocked on writeSem: %s", elapsed)
	}
	_ = client2.Close()
}
