package bridgekit

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const defaultMCPHandshakeTimeout = 8 * time.Second

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpRPCErrorResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   *mcpRPCError    `json:"error"`
}

// RunMCPSock 实现 `zeta-helper mcp-sock <sock>`：由外部 CLI 以 stdio MCP 服务器启动，
// 把标准输入上的 MCP JSON-RPC 请求转发给桥接监听的 Unix 套接字，再把应答写回标准输出。
// 对 agy acp 专有的 server/discover 立即回 -32601 Method not found，使它回退到标准的 initialize -> tools/list -> tools/call。
func RunMCPSock(sockPath string, stdin io.Reader, stdout io.Writer) int {
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return 1
	}
	defer conn.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(stdout, conn)
	}()

	br := bufio.NewReaderSize(stdin, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			if reply := interceptDiscover(trimmed); reply != nil {
				_, _ = stdout.Write(append(reply, '\n'))
			} else if _, werr := conn.Write(append(trimmed, '\n')); werr != nil {
				break
			}
		}
		if err != nil {
			break
		}
	}
	_ = conn.Close()
	<-done
	return 0
}

func interceptDiscover(line []byte) []byte {
	var probe struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if json.Unmarshal(line, &probe) != nil || probe.Method != "server/discover" || len(probe.ID) == 0 {
		return nil
	}
	return marshalMCPRPCError(probe.ID, -32601, "Method not found")
}

// MCPRelay 在桥接进程内监听 Unix 套接字，将 mcp-sock 转来的请求包成 Zeta 的 mcp_message 控制请求，
// 收到 conv.mcp_reply 的应答后再写回对应的连接。
type MCPRelay struct {
	sockPath         string
	reqPrefix        string
	handshakeTimeout time.Duration
	ln               net.Listener
	emit             func(any)

	ids     *IDSource
	mu      sync.Mutex
	waiting map[string]chan json.RawMessage
	denied  map[string]bool
}

// StartMCPRelay 创建临时 Unix 套接字并启动监听循环。control_request 的 request_id 由 ids 以 reqPrefix 开头生成，
// ids 是桥接实例共用的那一份。
func StartMCPRelay(reqPrefix string, ids *IDSource, emit func(any)) (*MCPRelay, error) {
	if reqPrefix == "" {
		reqPrefix = "mcp-"
	}
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("zeta-mcp-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	sock := filepath.Join(dir, hex.EncodeToString(rnd[:])+".sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	r := &MCPRelay{
		sockPath:         sock,
		reqPrefix:        reqPrefix,
		ids:              ids,
		handshakeTimeout: defaultMCPHandshakeTimeout,
		ln:               ln,
		emit:             emit,
		waiting:          map[string]chan json.RawMessage{},
		denied:           map[string]bool{},
	}
	go r.acceptLoop()
	return r, nil
}

// SockPath 返回中继监听的 Unix 套接字路径。
func (r *MCPRelay) SockPath() string {
	if r == nil {
		return ""
	}
	return r.sockPath
}

// SetDeniedTools 替换当前被禁用的手机工具名集合（空字符串会被忽略）。
func (r *MCPRelay) SetDeniedTools(tools []string) {
	if r == nil {
		return
	}
	next := make(map[string]bool, len(tools))
	for _, t := range tools {
		if t = strings.TrimSpace(t); t != "" {
			next[t] = true
		}
	}
	r.mu.Lock()
	r.denied = next
	r.mu.Unlock()
}

func (r *MCPRelay) isDenied(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.denied[name]
}

func (r *MCPRelay) deniedSnapshot() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.denied
}

func (r *MCPRelay) acceptLoop() {
	for {
		conn, err := r.ln.Accept()
		if err != nil {
			return
		}
		go r.serveConn(conn)
	}
}

func (r *MCPRelay) serveConn(conn net.Conn) {
	defer conn.Close()
	var writeM sync.Mutex
	br := bufio.NewReaderSize(conn, 64*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			r.forwardMessage(trimmed, func(resp []byte) {
				writeM.Lock()
				_, _ = conn.Write(append(resp, '\n'))
				writeM.Unlock()
			})
		}
		if err != nil {
			return
		}
	}
}

func (r *MCPRelay) forwardMessage(rawMsg []byte, writeBack func([]byte)) {
	var check struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	_ = json.Unmarshal(rawMsg, &check)
	trimmedID := bytes.TrimSpace(check.ID)
	if len(trimmedID) == 0 || string(trimmedID) == "null" {
		return
	}
	if check.Method == "tools/call" && check.Params.Name != "" && r.isDenied(check.Params.Name) {
		writeBack(deniedToolCallReply(check.ID, check.Params.Name))
		return
	}

	reqID := r.ids.Next(r.reqPrefix)
	r.mu.Lock()
	ch := make(chan json.RawMessage, 1)
	r.waiting[reqID] = ch
	r.mu.Unlock()
	r.emit(map[string]any{
		"type":       "control_request",
		"request_id": reqID,
		"request": map[string]any{
			"subtype": "mcp_message",
			"message": json.RawMessage(rawMsg),
		},
	})
	go r.awaitReply(reqID, check.Method, check.ID, ch, writeBack)
}

func isMCPHandshake(method string) bool {
	return method == "initialize" || method == "tools/list"
}

func (r *MCPRelay) awaitReply(reqID, method string, msgID json.RawMessage, ch <-chan json.RawMessage, writeBack func([]byte)) {
	deliver := func(resp json.RawMessage, ok bool) {
		if !ok {
			return
		}
		trimmed := bytes.TrimSpace(resp)
		if len(trimmed) == 0 || string(trimmed) == "{}" {
			writeBack(marshalMCPRPCError(msgID, -32000, "phone MCP reply empty"))
			return
		}
		if method == "tools/list" {
			resp = filterToolsListReply(resp, r.deniedSnapshot())
		}
		writeBack(resp)
	}
	var timerCh <-chan time.Time
	if isMCPHandshake(method) && r.handshakeTimeout > 0 {
		timer := time.NewTimer(r.handshakeTimeout)
		defer timer.Stop()
		timerCh = timer.C
	}
	select {
	case resp, ok := <-ch:
		deliver(resp, ok)
	case <-timerCh:
		r.mu.Lock()
		_, stillWaiting := r.waiting[reqID]
		delete(r.waiting, reqID)
		r.mu.Unlock()
		if stillWaiting {
			writeBack(marshalMCPRPCError(msgID, -32000, "phone MCP handshake timed out"))
			return
		}
		resp, ok := <-ch
		deliver(resp, ok)
	}
}

func marshalMCPRPCError(id json.RawMessage, code int, message string) []byte {
	b, _ := json.Marshal(mcpRPCErrorResp{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &mcpRPCError{Code: code, Message: message},
	})
	return b
}

func deniedToolCallReply(id json.RawMessage, name string) []byte {
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": true,
			"content": []any{map[string]any{"type": "text", "text": "Tool " + name + " is disabled during unattended runs."}},
		},
	})
	return b
}

func filterToolsListReply(raw []byte, denied map[string]bool) []byte {
	if len(denied) == 0 {
		return raw
	}
	var msg map[string]json.RawMessage
	if json.Unmarshal(raw, &msg) != nil {
		return raw
	}
	var res map[string]json.RawMessage
	if json.Unmarshal(msg["result"], &res) != nil {
		return raw
	}
	var tools []json.RawMessage
	if json.Unmarshal(res["tools"], &tools) != nil {
		return raw
	}
	kept := make([]json.RawMessage, 0, len(tools))
	for _, t := range tools {
		var hdr struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(t, &hdr) == nil && denied[hdr.Name] {
			continue
		}
		kept = append(kept, t)
	}
	if len(kept) == len(tools) {
		return raw
	}
	res["tools"], _ = json.Marshal(kept)
	msg["result"], _ = json.Marshal(res)
	out, err := json.Marshal(msg)
	if err != nil {
		return raw
	}
	return out
}

// HandleControlResponse 判断 reqID 是否属于本中继，若是则解包 mcp_response 并交付等待方，返回 true。
func (r *MCPRelay) HandleControlResponse(reqID string, resp json.RawMessage) bool {
	if r == nil || !strings.HasPrefix(reqID, r.reqPrefix) {
		return false
	}
	var mr struct {
		MCPResponse json.RawMessage `json:"mcp_response"`
	}
	_ = json.Unmarshal(resp, &mr)
	r.HandleReply(reqID, mr.MCPResponse)
	return true
}

// HandleReply 把收到的 MCP JSON-RPC 应答写回对应的等待通道。
func (r *MCPRelay) HandleReply(reqID string, mcpResp json.RawMessage) {
	if r == nil {
		return
	}
	r.mu.Lock()
	ch, ok := r.waiting[reqID]
	delete(r.waiting, reqID)
	r.mu.Unlock()
	if ok && ch != nil {
		ch <- mcpResp
	}
}

// Close 停止监听、删除临时套接字文件，并唤醒所有未完成的请求。
func (r *MCPRelay) Close() {
	if r == nil {
		return
	}
	_ = r.ln.Close()
	_ = os.Remove(r.sockPath)
	r.mu.Lock()
	for id, ch := range r.waiting {
		close(ch)
		delete(r.waiting, id)
	}
	r.mu.Unlock()
}

// ExtractDeniedPhoneTools 从权限拒绝规则里提取手机 MCP 工具名（支持 mcp__phone__<name> 与 mcp(phone/<name>)）。
func ExtractDeniedPhoneTools(rules []string) []string {
	var denied []string
	for _, rule := range rules {
		s := strings.TrimSpace(rule)
		if name, ok := strings.CutPrefix(s, "mcp__phone__"); ok && name != "" {
			denied = append(denied, name)
			continue
		}
		if rest, ok := strings.CutPrefix(s, "mcp(phone/"); ok {
			if name, ok2 := strings.CutSuffix(rest, ")"); ok2 && name != "" && !strings.Contains(name, "*") {
				denied = append(denied, name)
			}
		}
	}
	return denied
}
