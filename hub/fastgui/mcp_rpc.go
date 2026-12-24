package fastgui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxRPCLineBytes    = 16 << 20
	mcpProtocolVersion = "2024-11-05"
	cancelWriteGrace   = 50 * time.Millisecond
)

// ErrRPCClosed is returned when a JSON-RPC MCP transport closes before delivering a reply.
var ErrRPCClosed = errors.New("fastgui: MCP JSON-RPC transport closed")

// JSONRPCMCPClient implements MCPCaller over any NDJSON io.ReadWriteCloser
// (such as Zeta's localabstract phone bridge or phone-mcp stdio pipe) with
// non-blocking per-call context timeouts via a dedicated reader goroutine.
type JSONRPCMCPClient struct {
	rwc      io.ReadWriteCloser
	writeSem chan struct{}
	pendMu   sync.Mutex
	pending  map[int64]chan rpcEnvelope
	nextID   atomic.Int64
	done     chan struct{}
	readErr  error
	closeMu  sync.Once
	cancelWg sync.WaitGroup
}

type rpcEnvelope struct {
	ID     int64           `json:"id,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// NewJSONRPCMCPClient wraps rwc and starts its background line reader.
// Callers must invoke Close when finished to stop the reader goroutine.
func NewJSONRPCMCPClient(rwc io.ReadWriteCloser) *JSONRPCMCPClient {
	c := &JSONRPCMCPClient{
		rwc:      rwc,
		writeSem: make(chan struct{}, 1),
		pending:  make(map[int64]chan rpcEnvelope),
		done:     make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Close closes the underlying transport and waits for the background reader and
// any in-flight cancellation notifications to exit.
func (c *JSONRPCMCPClient) Close() error {
	var err error
	c.closeMu.Do(func() {
		err = c.rwc.Close()
	})
	<-c.done
	c.cancelWg.Wait()
	return err
}

// Initialize performs the standard MCP initialize + notifications/initialized handshake.
func (c *JSONRPCMCPClient) Initialize(ctx context.Context, clientName, clientVersion string) error {
	if clientName == "" {
		clientName = "zeta-fastgui"
	}
	if clientVersion == "" {
		clientVersion = "1.0"
	}
	_, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    clientName,
			"version": clientVersion,
		},
	})
	if err != nil {
		return err
	}
	return c.notify(ctx, "notifications/initialized", map[string]any{})
}

// ListTools queries tools/list over the JSON-RPC transport.
func (c *JSONRPCMCPClient) ListTools(ctx context.Context) ([]ToolDef, error) {
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var res struct {
		Tools []ToolDef `json:"tools"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("fastgui: decode tools/list: %w", err)
	}
	return res.Tools, nil
}

// CallTool invokes tools/call over the JSON-RPC transport honoring ctx cancellation/timeout.
func (c *JSONRPCMCPClient) CallTool(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return ToolResult{}, err
	}
	var out ToolResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return ToolResult{}, fmt.Errorf("fastgui: decode tools/call %s: %w", name, err)
	}
	return out, nil
}

func (c *JSONRPCMCPClient) writeMessage(ctx context.Context, msg map[string]any) error {
	line, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	select {
	case c.writeSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return c.closedErr(c.readErr)
	}
	defer func() { <-c.writeSem }()

	if wd, ok := c.rwc.(interface{ SetWriteDeadline(time.Time) error }); ok {
		if dl, hasDL := ctx.Deadline(); hasDL {
			_ = wd.SetWriteDeadline(dl)
			defer func() { _ = wd.SetWriteDeadline(time.Time{}) }()
		}
	}
	_, wErr := c.rwc.Write(line)
	return wErr
}

func (c *JSONRPCMCPClient) closedErr(err error) error {
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRPCClosed, err)
	}
	return ErrRPCClosed
}

func (c *JSONRPCMCPClient) notify(ctx context.Context, method string, params any) error {
	return c.writeMessage(ctx, map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *JSONRPCMCPClient) sendCancel(requestID int64, cause error) {
	c.pendMu.Lock()
	select {
	case <-c.done:
		c.pendMu.Unlock()
		return
	default:
		c.cancelWg.Add(1)
	}
	c.pendMu.Unlock()

	reason := "request cancelled"
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		reason = "request timed out"
	case errors.Is(cause, context.Canceled):
		reason = "request cancelled"
	case cause != nil:
		reason = cause.Error()
	}
	sent := make(chan struct{})
	go func() {
		defer c.cancelWg.Done()
		defer close(sent)
		cancelCtx, cancel := context.WithTimeout(context.Background(), cancelWriteGrace)
		defer cancel()
		_ = c.notify(cancelCtx, "notifications/cancelled", map[string]any{
			"requestId": requestID,
			"reason":    reason,
		})
	}()
	timer := time.NewTimer(cancelWriteGrace)
	defer timer.Stop()
	select {
	case <-sent:
	case <-c.done:
	case <-timer.C:
	}
}

func (c *JSONRPCMCPClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id := c.nextID.Add(1)
	ch := make(chan rpcEnvelope, 1)

	c.pendMu.Lock()
	select {
	case <-c.done:
		err := c.readErr
		c.pendMu.Unlock()
		return nil, c.closedErr(err)
	default:
		c.pending[id] = ch
	}
	c.pendMu.Unlock()

	cleanup := func() {
		c.pendMu.Lock()
		delete(c.pending, id)
		c.pendMu.Unlock()
	}

	if err := c.writeMessage(ctx, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		cleanup()
		select {
		case <-c.done:
			return nil, c.closedErr(err)
		default:
			return nil, err
		}
	}

	select {
	case env, ok := <-ch:
		if !ok {
			return nil, c.closedErr(c.readErr)
		}
		if env.Error != nil {
			return nil, fmt.Errorf("fastgui: MCP error %d: %s", env.Error.Code, env.Error.Message)
		}
		return env.Result, nil
	case <-ctx.Done():
		cleanup()
		c.sendCancel(id, ctx.Err())
		return nil, ctx.Err()
	case <-c.done:
		cleanup()
		return nil, c.closedErr(c.readErr)
	}
}

func (c *JSONRPCMCPClient) readLoop() {
	defer func() {
		c.pendMu.Lock()
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		close(c.done)
		c.pendMu.Unlock()
	}()

	scanner := bufio.NewScanner(c.rwc)
	scanner.Buffer(make([]byte, 64*1024), maxRPCLineBytes)
	for scanner.Scan() {
		raw := scanner.Bytes()
		if len(raw) == 0 {
			continue
		}
		var env rpcEnvelope
		if err := json.Unmarshal(raw, &env); err != nil || env.ID == 0 {
			continue
		}
		c.pendMu.Lock()
		ch, ok := c.pending[env.ID]
		if ok {
			delete(c.pending, env.ID)
		}
		c.pendMu.Unlock()
		if ok {
			ch <- env
		}
	}
	c.readErr = scanner.Err()
}
