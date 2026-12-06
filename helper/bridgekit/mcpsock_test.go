package bridgekit

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMCPSockDiscoverAndRelay(t *testing.T) {
	var relay *MCPRelay
	var got []map[string]any
	var mu sync.Mutex
	var err error
	relay, err = StartMCPRelay("test-mcp-", new(IDSource), func(v any) {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		reqID, _ := m["request_id"].(string)
		if !relay.HandleControlResponse(reqID, json.RawMessage(`{"mcp_response":{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"tap"}]}}}`)) {
			t.Errorf("HandleControlResponse(%q) returned false", reqID)
		}
	})
	if err != nil {
		t.Fatalf("StartMCPRelay: %v", err)
	}
	defer relay.Close()

	if relay.HandleControlResponse("other-1", json.RawMessage(`{}`)) {
		t.Fatal("HandleControlResponse should ignore non-matching prefix")
	}

	clientInR, clientInW := io.Pipe()
	clientOutR, clientOutW := io.Pipe()
	sockDone := make(chan int, 1)
	go func() {
		sockDone <- RunMCPSock(relay.SockPath(), clientInR, clientOutW)
	}()

	reader := bufio.NewReader(clientOutR)

	// server/discover 应在 mcp-sock 本地直接返回 -32601，不经过 relay。
	_, _ = io.WriteString(clientInW, `{"jsonrpc":"2.0","id":1,"method":"server/discover"}`+"\n")
	discoverLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read discover reply: %v", err)
	}
	if !strings.Contains(discoverLine, "-32601") {
		t.Fatalf("expected -32601 for server/discover, got %s", discoverLine)
	}

	// 普通 MCP 请求应经 relay 包装成 control_request 并收回 mcp_response。
	_, _ = io.WriteString(clientInW, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
	listLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read list reply: %v", err)
	}
	if !strings.Contains(listLine, `"tap"`) {
		t.Fatalf("expected relayed tools/list reply, got %s", listLine)
	}

	_ = clientInW.Close()
	if code := <-sockDone; code != 0 {
		t.Fatalf("RunMCPSock exit code = %d, want 0", code)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !strings.HasPrefix(got[0]["request_id"].(string), "test-mcp-") {
		t.Fatalf("unexpected emitted relay requests: %+v", got)
	}
}

func TestMCPRelayDeniedToolsFilteringAndBlocking(t *testing.T) {
	var relay *MCPRelay
	var emitted []string
	var mu sync.Mutex
	var err error
	relay, err = StartMCPRelay("deny-mcp-", new(IDSource), func(v any) {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		reqID, _ := m["request_id"].(string)
		reqMap, _ := m["request"].(map[string]any)
		msgBytes, _ := json.Marshal(reqMap["message"])
		var msg struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(msgBytes, &msg)
		mu.Lock()
		emitted = append(emitted, msg.Method)
		mu.Unlock()
		relay.HandleReply(reqID, json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"ok_tool"},{"name":"blocked_tool"}]}}`))
	})
	if err != nil {
		t.Fatalf("StartMCPRelay: %v", err)
	}
	defer relay.Close()
	relay.SetDeniedTools([]string{"blocked_tool", "  "})

	conn, err := net.Dial("unix", relay.SockPath())
	if err != nil {
		t.Fatalf("dial unix: %v", err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)

	// tools/list 应过滤掉 blocked_tool。
	_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"))
	listLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read list reply: %v", err)
	}
	if !strings.Contains(listLine, "ok_tool") || strings.Contains(listLine, "blocked_tool") {
		t.Fatalf("denied tool filter failed: %s", listLine)
	}

	// tools/call 命中禁用表时应原地返回 isError，不向上游转发。
	_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"blocked_tool"}}` + "\n"))
	callLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read call reply: %v", err)
	}
	if !strings.Contains(callLine, `"isError":true`) || !strings.Contains(callLine, "blocked_tool") {
		t.Fatalf("expected denied tool error reply, got %s", callLine)
	}

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(emitted, []string{"tools/list"}) {
		t.Fatalf("emitted methods = %v, want [tools/list]", emitted)
	}
}

func TestExtractDeniedPhoneTools(t *testing.T) {
	got := ExtractDeniedPhoneTools([]string{
		"mcp__phone__tap",
		" mcp(phone/screen) ",
		"mcp(phone/*)",
		"mcp__phone__",
		"Bash(rm:*)",
	})
	want := []string{"tap", "screen"}
	if !slices.Equal(got, want) {
		t.Fatalf("ExtractDeniedPhoneTools = %v, want %v", got, want)
	}
}

func TestMCPRelayHandshakeTimeout(t *testing.T) {
	var relay *MCPRelay
	var err error
	callReqID := make(chan string, 1)
	relay, err = StartMCPRelay("to-mcp-", new(IDSource), func(v any) {
		b, _ := json.Marshal(v)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		reqID, _ := m["request_id"].(string)
		reqMap, _ := m["request"].(map[string]any)
		msgBytes, _ := json.Marshal(reqMap["message"])
		var msg struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(msgBytes, &msg)
		if msg.Method == "tools/call" {
			callReqID <- reqID
		}
	})
	if err != nil {
		t.Fatalf("StartMCPRelay: %v", err)
	}
	defer relay.Close()
	relay.handshakeTimeout = 60 * time.Millisecond

	conn, err := net.Dial("unix", relay.SockPath())
	if err != nil {
		t.Fatalf("dial unix: %v", err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)

	// initialize 无人回复时应在短超时内回 -32000，不阻塞建会话。
	_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n"))
	initLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read initialize timeout reply: %v", err)
	}
	if !strings.Contains(initLine, "-32000") || !strings.Contains(initLine, `"id":1`) {
		t.Fatalf("expected -32000 timeout reply for initialize, got %s", initLine)
	}

	// tools/call 不受握手短超时影响，等待超过 handshakeTimeout 后再回包仍能正常收到。
	_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"screen"}}` + "\n"))
	reqID := <-callReqID
	time.Sleep(120 * time.Millisecond)
	relay.HandleReply(reqID, json.RawMessage(`{"jsonrpc":"2.0","id":2,"result":{"ok":true}}`))
	callLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read tools/call reply: %v", err)
	}
	if !strings.Contains(callLine, `"ok":true`) {
		t.Fatalf("expected tools/call reply after handshake timeout window, got %s", callLine)
	}

	// 上游回空对象 {} 时，awaitReply 应转为 -32000 错误，不能静默丢弃导致对端卡死。
	_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"screen"}}` + "\n"))
	emptyReqID := <-callReqID
	relay.HandleReply(emptyReqID, json.RawMessage(`{}`))
	emptyLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read empty reply fallback: %v", err)
	}
	if !strings.Contains(emptyLine, "-32000") || !strings.Contains(emptyLine, `"id":3`) {
		t.Fatalf("expected -32000 fallback for empty reply, got %s", emptyLine)
	}
}
