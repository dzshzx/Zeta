package core

import (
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

// maxLog：日志超过这么大时，下次拉起核心前清空（核心起不来、反复拉起时不至于一直长）。
const maxLog = 1 << 20

// DialExisting 连上已在运行的 p 那个核心，读掉它的 core_hello，返回连接和它报的 Info。
// 没人在听时直接返回错误，不拉起新核心进程。
func DialExisting(p Paths) (net.Conn, Info, error) {
	return dialBefore(p, time.Now().Add(StartWait))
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

// ConnectBefore 供交班流程传入统一期限，单次连接仍以 StartWait 为上限。
func ConnectBefore(p Paths, exe string, deadline time.Time) (net.Conn, Info, error) {
	if limit := time.Now().Add(StartWait); deadline.After(limit) {
		deadline = limit
	}
	d := net.Dialer{Deadline: deadline}
	if c, err := d.Dial("unix", p.Socket); err == nil {
		return greeted(c, deadline)
	}
	// 为重连和读取 core_hello 留出四分之一的时间。
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return nil, Info{}, os.ErrDeadlineExceeded
	}
	if err := start(p, exe, deadline.Add(-remaining/4)); err != nil {
		exit, ok := errors.AsType[*exec.ExitError](err)
		if !ok {
			return nil, Info{}, fmt.Errorf("start core (see %s): %w", p.Log, err)
		}
		if !exit.Success() {
			return nil, Info{}, fmt.Errorf("core exited (%v), see %s", err, p.Log)
		}
		// 已有核心先拿到锁并监听。
	}
	return dialBefore(p, deadline)
}

// greeted 读掉核心连上时发的 core_hello。一个字节一个字节地读到换行，不多读：之后的行由调用方自己读。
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
