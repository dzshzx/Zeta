package fastgui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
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
