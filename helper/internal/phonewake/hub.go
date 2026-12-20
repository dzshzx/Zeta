package phonewake

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/phonemcp"
)

// HubOptions 配置主机侧唤醒中枢（监听地址、回环控制口、鉴权密钥与超时）。
type HubOptions struct {
	ListenAddr     string
	ControlAddr    string
	Token          string
	Heartbeat      time.Duration
	WakeAckTimeout time.Duration
	Logger         *log.Logger
}

var (
	// ErrAgentNotConnected 表示目标或默认手机唤醒客户端当前未在线。
	ErrAgentNotConnected = errors.New("wake agent not connected")
	// ErrWakeAckTimeout 表示等待手机唤醒客户端确认（ACK）超时。
	ErrWakeAckTimeout = errors.New("wake ack timed out")
	// ErrWakeInProgress 表示同一设备已有在途唤醒请求。
	ErrWakeInProgress = errors.New("wake already in progress")
)

type agentSession struct {
	deviceID string
	key      string
	writer   lineWriter

	ackMu  sync.Mutex
	ackCh  chan error
	closed bool
}

func (s *agentSession) writeLine(line string) error {
	return s.writer.writeLine(line)
}

func (s *agentSession) beginWake() (chan error, error) {
	s.ackMu.Lock()
	defer s.ackMu.Unlock()
	if s.closed {
		return nil, fmt.Errorf("agent disconnected: %w", ErrAgentNotConnected)
	}
	if s.ackCh != nil {
		return nil, ErrWakeInProgress
	}
	ch := make(chan error, 1)
	s.ackCh = ch
	return ch, nil
}

func (s *agentSession) finishWake(ch chan error) {
	s.ackMu.Lock()
	if s.ackCh == ch {
		s.ackCh = nil
	}
	s.ackMu.Unlock()
}

func (s *agentSession) takeAckChLocked() chan error {
	ch := s.ackCh
	s.ackCh = nil
	return ch
}

func (s *agentSession) resolveWakeLocked(err error) {
	if ch := s.takeAckChLocked(); ch != nil {
		select {
		case ch <- err:
		default:
		}
	}
}

func (s *agentSession) resolveWake(err error) {
	s.ackMu.Lock()
	s.resolveWakeLocked(err)
	s.ackMu.Unlock()
}

func (s *agentSession) close() {
	s.ackMu.Lock()
	s.closed = true
	s.resolveWakeLocked(fmt.Errorf("agent disconnected: %w", ErrAgentNotConnected))
	s.ackMu.Unlock()
	_ = s.writer.conn.Close()
}

// Hub 在远程主机侧维护手机唤醒长连并暴露仅限回环的 HTTP 控制口。
type Hub struct {
	token          string
	readTimeout    time.Duration
	wakeAckTimeout time.Duration
	logger         *log.Logger

	tcpLn   net.Listener
	ctrlLn  net.Listener
	httpSrv *http.Server

	authSem chan struct{}

	mu       sync.Mutex
	agents   map[string]*agentSession
	regOrder []string
	closing  bool
	wg       sync.WaitGroup
}

// StartHub 启动主机侧唤醒中枢；调用 Close 可优雅停止并释放监听端口。
func StartHub(opts HubOptions) (*Hub, error) {
	if strings.TrimSpace(opts.ListenAddr) == "" {
		return nil, errors.New("listen address is required")
	}
	if !fsutil.IsLoopbackAddr(opts.ControlAddr) {
		return nil, fmt.Errorf("control address must be loopback, got %q", opts.ControlAddr)
	}
	if len(opts.Token) < minTokenLen {
		return nil, fmt.Errorf("token must be at least %d bytes", minTokenLen)
	}
	hb := opts.Heartbeat
	if hb <= 0 {
		hb = DefaultHeartbeat
	}
	ackTimeout := opts.WakeAckTimeout
	if ackTimeout <= 0 {
		ackTimeout = wakeAckTimeout
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}

	lc := net.ListenConfig{KeepAlive: -1}
	tcpLn, err := lc.Listen(context.Background(), "tcp", opts.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", opts.ListenAddr, err)
	}
	ctrlLn, err := net.Listen("tcp", opts.ControlAddr)
	if err != nil {
		_ = tcpLn.Close()
		return nil, fmt.Errorf("listen control %s: %w", opts.ControlAddr, err)
	}

	h := &Hub{
		token:          opts.Token,
		readTimeout:    2*hb + 30*time.Second,
		wakeAckTimeout: ackTimeout,
		logger:         logger,
		tcpLn:          tcpLn,
		ctrlLn:         ctrlLn,
		authSem:        make(chan struct{}, 32),
		agents:         map[string]*agentSession{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.handleHealth)
	mux.HandleFunc("/wake", h.handleWakeHTTP)
	h.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	h.wg.Add(2)
	go h.acceptLoop()
	go func() {
		defer h.wg.Done()
		if err := h.httpSrv.Serve(ctrlLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			h.logger.Printf("phonewake hub: control server error: %v", err)
		}
	}()
	return h, nil
}

// ListenAddr 返回实际绑定的手机长连监听地址（便于测试使用 :0）。
func (h *Hub) ListenAddr() string { return h.tcpLn.Addr().String() }

// ControlAddr 返回实际绑定的回环控制监听地址。
func (h *Hub) ControlAddr() string { return h.ctrlLn.Addr().String() }

// ConnectedDevices 返回当前在线的设备标识列表（按最近注册顺序）。
func (h *Hub) ConnectedDevices() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.regOrder))
	for _, k := range h.regOrder {
		if s := h.agents[k]; s != nil {
			out = append(out, s.deviceID)
		}
	}
	return out
}

// Wake 向目标设备（空串表示最近在线设备）下发唤醒指令并等待确认。
func (h *Hub) Wake(ctx context.Context, wantDeviceID string, durationSec int) (string, error) {
	durationSec = ClampDurationSec(durationSec)
	sess := h.resolveAgent(wantDeviceID)
	if sess == nil {
		if strings.TrimSpace(wantDeviceID) != "" {
			return "", fmt.Errorf("wake agent %s is not connected: %w", wantDeviceID, ErrAgentNotConnected)
		}
		return "", fmt.Errorf("no wake agent connected: %w", ErrAgentNotConnected)
	}

	ackCh, err := sess.beginWake()
	if err != nil {
		return "", err
	}
	defer sess.finishWake(ackCh)

	if err := sess.writeLine(fmt.Sprintf("WAKE %d", durationSec)); err != nil {
		sess.close()
		return "", fmt.Errorf("send wake to %s: %w", sess.deviceID, err)
	}

	timer := time.NewTimer(h.wakeAckTimeout)
	defer timer.Stop()
	select {
	case err := <-ackCh:
		return sess.deviceID, err
	case <-timer.C:
		return sess.deviceID, fmt.Errorf("wake agent %s ack timed out: %w", sess.deviceID, ErrWakeAckTimeout)
	case <-ctx.Done():
		return sess.deviceID, ctx.Err()
	}
}

// Close 停止监听并关闭全部在线长连。
func (h *Hub) Close() error {
	h.mu.Lock()
	if h.closing {
		h.mu.Unlock()
		return nil
	}
	h.closing = true
	sessions := make([]*agentSession, 0, len(h.agents))
	for _, s := range h.agents {
		sessions = append(sessions, s)
	}
	h.agents = map[string]*agentSession{}
	h.regOrder = nil
	h.mu.Unlock()

	_ = h.tcpLn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = h.httpSrv.Shutdown(ctx)
	cancel()
	for _, s := range sessions {
		s.close()
	}
	h.wg.Wait()
	return nil
}

func (h *Hub) acceptLoop() {
	defer h.wg.Done()
	for {
		conn, err := h.tcpLn.Accept()
		if err != nil {
			h.mu.Lock()
			closing := h.closing
			h.mu.Unlock()
			if !closing {
				h.logger.Printf("phonewake hub: accept error: %v", err)
			}
			return
		}
		select {
		case h.authSem <- struct{}{}:
			h.wg.Add(1)
			go func(c net.Conn) {
				defer h.wg.Done()
				h.serveConn(c)
			}(conn)
		default:
			_ = conn.Close()
		}
	}
}

func (h *Hub) serveConn(conn net.Conn) {
	semReleased := false
	releaseSem := func() {
		if !semReleased {
			semReleased = true
			<-h.authSem
		}
	}
	defer releaseSem()

	nonce, err := newNonce()
	if err != nil {
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Now().Add(authTimeout))
	if _, err := io.WriteString(conn, "CHALLENGE "+nonce+"\n"); err != nil {
		_ = conn.Close()
		return
	}

	reader := bufio.NewReaderSize(conn, maxLineBytes)
	line, err := readBoundedLine(reader)
	if err != nil {
		_ = conn.Close()
		return
	}
	parts := strings.Fields(line)
	if len(parts) != 3 || parts[0] != "AUTH" {
		_, _ = io.WriteString(conn, "ERR bad auth frame\n")
		_ = conn.Close()
		return
	}
	devID, err := NormalizeDeviceID(parts[1])
	if err != nil || !verifyAuthMAC(h.token, nonce, devID, parts[2]) {
		_, _ = io.WriteString(conn, "ERR unauthorized\n")
		_ = conn.Close()
		return
	}

	sess := &agentSession{
		deviceID: devID,
		key:      phonemcp.MemoryDeviceKey(devID),
		writer:   lineWriter{conn: conn},
	}
	if _, err := io.WriteString(conn, "OK\n"); err != nil {
		_ = conn.Close()
		return
	}
	_ = conn.SetDeadline(time.Time{})
	releaseSem()

	prev := h.registerAgent(sess)
	if prev == sess {
		sess.close()
		return
	}
	if prev != nil {
		prev.close()
	}
	h.logger.Printf("phonewake hub: agent connected device_id=%s remote=%s", sess.deviceID, conn.RemoteAddr())
	defer func() {
		h.unregisterAgent(sess)
		sess.close()
		h.logger.Printf("phonewake hub: agent disconnected device_id=%s", sess.deviceID)
	}()

	for {
		_ = conn.SetReadDeadline(time.Now().Add(h.readTimeout))
		msg, err := readBoundedLine(reader)
		if err != nil {
			return
		}
		if msg == "" {
			continue
		}
		switch {
		case msg == "PING":
			if err := sess.writeLine("PONG"); err != nil {
				return
			}
		case msg == "ACK":
			sess.resolveWake(nil)
		case strings.HasPrefix(msg, "ERR "):
			sess.resolveWake(errors.New(strings.TrimSpace(strings.TrimPrefix(msg, "ERR "))))
		}
	}
}

func (h *Hub) removeRegOrderLocked(key string) {
	if i := slices.Index(h.regOrder, key); i >= 0 {
		h.regOrder = slices.Delete(h.regOrder, i, i+1)
	}
}

func (h *Hub) registerAgent(sess *agentSession) *agentSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return sess
	}
	prev := h.agents[sess.key]
	h.agents[sess.key] = sess
	h.removeRegOrderLocked(sess.key)
	h.regOrder = append(h.regOrder, sess.key)
	return prev
}

func (h *Hub) unregisterAgent(sess *agentSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.agents[sess.key] == sess {
		delete(h.agents, sess.key)
		h.removeRegOrderLocked(sess.key)
	}
}

func (h *Hub) resolveAgent(wantDeviceID string) *agentSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id := strings.TrimSpace(wantDeviceID); id != "" {
		return h.agents[phonemcp.MemoryDeviceKey(id)]
	}
	if n := len(h.regOrder); n > 0 {
		return h.agents[h.regOrder[n-1]]
	}
	return nil
}

func (h *Hub) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"connected": h.ConnectedDevices(),
	})
}

func (h *Hub) handleWakeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !verifyBearerToken(r.Header.Get("Authorization"), h.token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}
	var req struct {
		DeviceID    string `json:"device_id"`
		DurationSec int    `json:"duration_sec"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid body"})
		return
	}
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
	}
	devID, err := h.Wake(r.Context(), req.DeviceID, req.DurationSec)
	if err != nil {
		status := http.StatusBadGateway
		switch {
		case errors.Is(err, ErrAgentNotConnected):
			status = http.StatusServiceUnavailable
		case errors.Is(err, ErrWakeAckTimeout):
			status = http.StatusGatewayTimeout
		case errors.Is(err, ErrWakeInProgress):
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]any{"ok": false, "error": err.Error(), "device_id": devID})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "device_id": devID})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
