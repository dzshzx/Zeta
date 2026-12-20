package phonewake

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AgentOptions 配置 Android root 侧极轻量唤醒客户端。
type AgentOptions struct {
	ServerAddr string
	Token      string
	DeviceID   string
	Package    string
	Heartbeat  time.Duration
	Dial       func(ctx context.Context, addr string) (net.Conn, error)
	Wake       func(ctx context.Context, pkg string, durationSec int) error
	Logger     *log.Logger
	MinBackoff time.Duration
	MaxBackoff time.Duration
}

// RunAgent 常驻出站连接唤醒中枢，直至 ctx 取消。
// 空闲时阻塞在 TCP 读调用上（不持 WakeLock），低频发 PING 维持链路，收到 WAKE 后触发固定广播。
func RunAgent(ctx context.Context, opts AgentOptions) error {
	if strings.TrimSpace(opts.ServerAddr) == "" {
		return errors.New("server address is required")
	}
	if len(opts.Token) < minTokenLen {
		return fmt.Errorf("token must be at least %d bytes", minTokenLen)
	}
	if err := ValidatePackage(opts.Package); err != nil {
		return err
	}
	devID, err := NormalizeDeviceID(opts.DeviceID)
	if err != nil {
		return err
	}
	hb := opts.Heartbeat
	if hb <= 0 {
		hb = DefaultHeartbeat
	}
	dial := opts.Dial
	if dial == nil {
		dial = func(dctx context.Context, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 60 * time.Second}
			return d.DialContext(dctx, "tcp", addr)
		}
	}
	wakeFn := opts.Wake
	if wakeFn == nil {
		wakeFn = broadcastWakeZeta
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	minBackoff := opts.MinBackoff
	if minBackoff <= 0 {
		minBackoff = time.Second
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = 30 * time.Second
	}

	backoff := minBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		connectedAt := time.Now()
		err := runAgentSession(ctx, opts.ServerAddr, opts.Token, devID, opts.Package, hb, dial, wakeFn, logger)
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(connectedAt) >= 30*time.Second {
			backoff = minBackoff
		}
		if err != nil {
			logger.Printf("phonewake agent: session ended: %v (retry in %v)", err, backoff)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func runAgentSession(
	ctx context.Context,
	serverAddr, token, devID, pkg string,
	heartbeat time.Duration,
	dial func(context.Context, string) (net.Conn, error),
	wakeFn func(context.Context, string, int) error,
	logger *log.Logger,
) error {
	conn, err := dial(ctx, serverAddr)
	if err != nil {
		return fmt.Errorf("dial %s: %w", serverAddr, err)
	}
	defer conn.Close()

	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()

	_ = conn.SetDeadline(time.Now().Add(authTimeout))
	reader := bufio.NewReaderSize(conn, maxLineBytes)
	line, err := readBoundedLine(reader)
	if err != nil {
		return fmt.Errorf("read challenge: %w", err)
	}
	parts := strings.Fields(line)
	if len(parts) != 2 || parts[0] != "CHALLENGE" {
		return fmt.Errorf("unexpected greeting %q", line)
	}
	mac := computeAuthMAC(token, parts[1], devID)
	if _, err := io.WriteString(conn, fmt.Sprintf("AUTH %s %s\n", devID, mac)); err != nil {
		return fmt.Errorf("write auth: %w", err)
	}
	reply, err := readBoundedLine(reader)
	if err != nil {
		return fmt.Errorf("read auth reply: %w", err)
	}
	if reply != "OK" {
		return fmt.Errorf("auth rejected: %s", reply)
	}
	_ = conn.SetDeadline(time.Time{})
	logger.Printf("phonewake agent: connected server=%s device_id=%s", serverAddr, devID)

	var writeMu sync.Mutex
	writeLine := func(s string) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err := io.WriteString(conn, s+"\n")
		return err
	}

	sessCtx, cancelSess := context.WithCancel(ctx)
	defer cancelSess()

	var pingWG sync.WaitGroup
	pingWG.Add(1)
	go func() {
		defer pingWG.Done()
		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-sessCtx.Done():
				return
			case <-ticker.C:
				if err := writeLine("PING"); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	defer pingWG.Wait()

	readTimeout := 2*heartbeat + 30*time.Second
	for {
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		msg, err := readBoundedLine(reader)
		if err != nil {
			cancelSess()
			return err
		}
		if msg == "" || msg == "PONG" {
			continue
		}
		if strings.HasPrefix(msg, "WAKE") {
			sec := DefaultWakeDurationSec
			if fields := strings.Fields(msg); len(fields) >= 2 {
				if parsed, perr := parseDurationArg(fields[1]); perr == nil {
					sec = parsed
				}
			}
			wctx, wcancel := context.WithTimeout(sessCtx, 10*time.Second)
			werr := wakeFn(wctx, pkg, sec)
			wcancel()
			if werr != nil {
				logger.Printf("phonewake agent: wake failed: %v", werr)
				if err := writeLine("ERR " + singleLine(werr.Error())); err != nil {
					cancelSess()
					return err
				}
				continue
			}
			logger.Printf("phonewake agent: woke %s for %ds", pkg, sec)
			if err := writeLine("ACK"); err != nil {
				cancelSess()
				return err
			}
		}
	}
}

var wakeCmdPath = "/system/bin/cmd"

func broadcastWakeZeta(ctx context.Context, pkg string, durationSec int) error {
	args := []string{
		"activity", "broadcast",
		"-n", pkg + "/" + wakeReceiverClass,
		"-a", wakeBroadcastAct,
		"--ei", "duration_sec", strconv.Itoa(ClampDurationSec(durationSec)),
	}
	cmd := exec.CommandContext(ctx, wakeCmdPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func singleLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		return s[:200]
	}
	return s
}
