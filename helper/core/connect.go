package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/ready"
)

// StartWait 是拨号、必要时启动核心、读取问候共用的总时限。
const StartWait = 5 * time.Second

// ErrHandshakeFailed 表示核心拒绝了握手应答但未携带协议不匹配错误码或具体错误信息。
var ErrHandshakeFailed = errors.New("core handshake rejected")

const maxLog = 1 << 20

// Handshake 在已建立的核心连接上发送 core.client（空 device + 指定协议号）完成准入握手并校验应答。
func Handshake(conn net.Conn, protocol int) error {
	req, err := json.Marshal(map[string]any{
		"id":       "handshake",
		"method":   clientMethod,
		"device":   "",
		"protocol": protocol,
	})
	if err != nil {
		return err
	}
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return err
	}
	// 逐字节读到 \n（不做预读），确保紧随握手应答同包到达的后续帧字节零丢失。
	const maxHandshakeLine = 1 << 20
	var b [1]byte
	line := make([]byte, 0, 256)
	for {
		n, err := conn.Read(b[:])
		if n > 0 && b[0] != '\n' {
			line = append(line, b[0])
			if len(line) >= maxHandshakeLine {
				return errors.New("core handshake line too long")
			}
			if err != nil {
				return err
			}
			continue
		}
		if n > 0 {
			trimmed := bytes.TrimSpace(line)
			line = line[:0]
			if matched, herr := matchHandshakeReply(trimmed); matched {
				return herr
			}
		}
		if err != nil {
			return err
		}
	}
}

func matchHandshakeReply(trimmed []byte) (bool, error) {
	if len(trimmed) == 0 {
		return false, nil
	}
	var rep struct {
		Type  string          `json:"type"`
		ID    json.RawMessage `json:"id"`
		OK    bool            `json:"ok"`
		Error string          `json:"error"`
		Code  string          `json:"code"`
	}
	if json.Unmarshal(trimmed, &rep) != nil || rep.Type != "zeta_reply" || string(bytes.TrimSpace(rep.ID)) != `"handshake"` {
		return false, nil
	}
	if rep.OK {
		return true, nil
	}
	if rep.Code == CodeProtocolMismatch {
		return true, ErrProtocolMismatch
	}
	if rep.Error != "" {
		return true, errors.New(rep.Error)
	}
	return true, ErrHandshakeFailed
}

// DialAndHandshake 连上已在运行的核心，核验协议版本为 Protocol，并发送空 device 的 core.client 完成握手。
func DialAndHandshake(p Paths) (net.Conn, Info, error) {
	return DialAndHandshakeBefore(p, time.Now().Add(StartWait))
}

// DialAndHandshakeBefore 连上已在运行的核心，核验协议版本为 Protocol，并在 deadline 前完成空 device 的 core.client 握手。
// 单次握手上限仍为 StartWait；调用方传入更短的 deadline 时按更短值生效。
func DialAndHandshakeBefore(p Paths, deadline time.Time) (net.Conn, Info, error) {
	if limit := time.Now().Add(StartWait); deadline.After(limit) {
		deadline = limit
	}
	conn, info, err := dialBefore(p, deadline)
	if err != nil {
		return nil, Info{}, err
	}
	if info.Protocol != Protocol {
		_ = conn.Close()
		return nil, info, ErrProtocolMismatch
	}
	_ = conn.SetDeadline(deadline)
	if err := Handshake(conn, Protocol); err != nil {
		_ = conn.Close()
		return nil, info, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, info, nil
}

func dialBefore(p Paths, deadline time.Time) (net.Conn, Info, error) {
	d := net.Dialer{Deadline: deadline}
	c, err := d.Dial("unix", p.Socket)
	if err != nil {
		return nil, Info{}, err
	}
	return greeted(c, deadline)
}

// Connect 连上 p 那个核心，读掉它的 core_hello，返回连接和它报的 Info。没人在听时拉起一个（exe core：新会话 setsid，
// 标准输入输出接 /dev/null，标准错误追加到 p.Log），等它听上，最多等 StartWait。几个 serve 同时拉起时由核心的锁保证只留一个，
// 其余的看到有人在听就退出，大家连上的是同一个。
func Connect(p Paths, exe string) (net.Conn, Info, error) {
	return ConnectBefore(p, exe, time.Now().Add(StartWait))
}

// ConnectBefore 供交班流程传入统一期限：首次拨号与拉起启动各自以 StartWait 为上限，
// 若拨号失败且旧核心仍在持锁排空，先在交班预算内等锁释放或新核心监听，再决定是否拉起新核心。
func ConnectBefore(p Paths, exe string, deadline time.Time) (net.Conn, Info, error) {
	dialDeadline := deadline
	if limit := time.Now().Add(StartWait); dialDeadline.After(limit) {
		dialDeadline = limit
	}
	d := net.Dialer{Deadline: dialDeadline}
	c, err := d.Dial("unix", p.Socket)
	if err == nil {
		return greeted(c, dialDeadline)
	}
	if !isDialRetryable(err) {
		return nil, Info{}, err
	}
	waitUntil := deadline
	if time.Until(deadline) > StartWait {
		waitUntil = deadline.Add(-StartWait)
	}
	if err := p.WaitForHandover(waitUntil); err != nil {
		return nil, Info{}, err
	}
	startDeadline := deadline
	if limit := time.Now().Add(StartWait); startDeadline.After(limit) {
		startDeadline = limit
	}
	d = net.Dialer{Deadline: startDeadline}
	if c, err := d.Dial("unix", p.Socket); err == nil {
		return greeted(c, startDeadline)
	}
	// 为重连和读取 core_hello 留出四分之一的时间。
	remaining := time.Until(startDeadline)
	if remaining <= 0 {
		return nil, Info{}, os.ErrDeadlineExceeded
	}
	if err := start(p, exe, startDeadline.Add(-remaining/4)); err != nil {
		exit, ok := errors.AsType[*exec.ExitError](err)
		if !ok {
			return nil, Info{}, fmt.Errorf("start core (see %s): %w", p.Log, err)
		}
		if !exit.Success() {
			return nil, Info{}, fmt.Errorf("core exited (%v), see %s", err, p.Log)
		}
		// 已有核心先拿到锁并监听。
	}
	return dialBefore(p, startDeadline)
}

func isDialRetryable(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EAGAIN)
}

func greeted(c net.Conn, deadline time.Time) (net.Conn, Info, error) {
	_ = c.SetReadDeadline(deadline)
	var line []byte
	b := make([]byte, 1)
	for len(line) < 4096 {
		if _, err := c.Read(b); err != nil {
			_ = c.Close()
			return nil, Info{}, fmt.Errorf("core said nothing: %w", err)
		}
		if b[0] == '\n' {
			break
		}
		line = append(line, b[0])
	}
	_ = c.SetReadDeadline(time.Time{})
	var hello struct {
		Type string `json:"type"`
		Info
	}
	if err := json.Unmarshal(line, &hello); err != nil || hello.Type != "core_hello" {
		_ = c.Close()
		return nil, Info{}, fmt.Errorf("core did not greet: %q", line)
	}
	return c, hello.Info, nil
}

func start(p Paths, exe string, deadline time.Time) error {
	if err := p.makeDir(); err != nil {
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	if st, err := os.Stat(p.Log); err == nil && st.Size() > maxLog {
		flags |= os.O_TRUNC
	}
	log, err := os.OpenFile(p.Log, flags, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, "core")
	cmd.Dir = "/"
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_, err = ready.Start(cmd, deadline)
	return err
}
